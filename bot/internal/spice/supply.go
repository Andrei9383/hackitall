package spice

import (
	"fmt"
	"math"
	"sort"

	"hackitall/bot/internal/core"
)

// Supply policy (team/strategy.md 4.4): sign at tick 0, keep a rolling flow of contracts that matches
// expected sales plus a small buffer, never queue blind, cancel at endTick-1, end contracts at T.

// probeDur exceeds any duration cap the server can have (playingTicks is at most 100,000), so the probe is
// always refused, without charge, with a message that names the cap.
const probeDur = 1_000_000

const probeTag = "probe"

type probeState struct {
	pending  bool
	attempts int
	tick     int64 // the tick of the last attempt
}

// live is a contract that will (or may) still deliver.
type live struct {
	id       int64
	supplier int64
	store    int64
	qty      int
	price    int64
	duration int
	start    int64 // -1 = queued
	end      int64
}

// lastDelivery is the last tick the contract delivers on, given that we cancel at endTick-1 when allowed.
func (s *Spice) lastDelivery(l *live) int64 {
	if s.p.CancelLast && l.duration >= 3 {
		return l.end - 1
	}
	return l.end
}

// liveContracts lists our contracts: what the server reports plus the Signs sent this tick that it does
// not report yet (matched by tag), minus the ones we are cancelling.
func (s *Spice) liveContracts(o *core.Obs) []live {
	var out []live
	seen := map[string]bool{}
	for i := range o.Contracts {
		c := &o.Contracts[i]
		if c.Tag != "" {
			seen[c.Tag] = true
		}
		if s.cancelSent[c.ID] || c.Tag == probeTag {
			continue
		}
		start := c.StartTick
		if c.Status != core.Active {
			start = -1
		}
		out = append(out, live{c.ID, c.SupplierID, c.StoreID, c.Qty, c.Price, c.Duration, start, c.EndTick})
	}
	if len(s.sent) > 0 {
		// The server's list may already contain them under an unknown tag (after a restart tags are lost):
		// only add the ones it cannot contain, i.e. when no untagged queued twin exists.
		for _, a := range s.sent {
			if seen[a.Tag] || s.twin(o, a) {
				continue
			}
			out = append(out, live{0, a.Supplier, a.Store, a.Qty, a.Price, a.Dur, -1, o.Tick + int64(a.Dur)})
		}
	}
	return out
}

// twin: the server already lists an untagged contract identical to this Sign.
func (s *Spice) twin(o *core.Obs, a core.Action) bool {
	for i := range o.Contracts {
		c := &o.Contracts[i]
		if c.Tag == "" && c.SupplierID == a.Supplier && c.StoreID == a.Store && c.Qty == a.Qty &&
			c.Price == a.Price && c.Duration == a.Dur && c.EndTick == o.Tick+int64(a.Dur) {
			return true
		}
	}
	return false
}

// supply returns the contract actions for this call.
func (s *Spice) supply(o *core.Obs, ix *index, plans map[int64]*plan) []core.Action {
	if len(o.Suppliers) == 0 || len(ix.owned) == 0 {
		return nil
	}
	s.supplyRuns++
	if s.supplyRuns > 4 {
		s.supplyDone = true
		return nil // never loop on refusals within one tick
	}
	s.redo = false

	// 1. The duration cap. One probe per tick, three in all; without an answer we use the fallback
	// duration (a refusal of a real contract also names the cap).
	if s.m.maxDur(o) == 0 {
		if s.probe.pending {
			return nil
		}
		if s.probe.attempts < 3 && (s.probe.attempts == 0 || s.probe.tick != o.Tick) {
			sup := cheapest(o)
			s.probe = probeState{pending: true, attempts: s.probe.attempts + 1, tick: o.Tick}
			return []core.Action{{Kind: core.Sign, Supplier: sup.ID, Store: ix.owned[0], Qty: 1,
				Price: sup.Price, Dur: probeDur, Tag: probeTag}}
		}
	}
	s.supplyDone = true

	var acts []core.Action
	acts = append(acts, s.cancels(o, ix, plans)...)
	acts = append(acts, s.signs(o, ix, plans)...)
	return acts
}

func cheapest(o *core.Obs) *core.Supplier {
	best := &o.Suppliers[0]
	for i := range o.Suppliers {
		if o.Suppliers[i].Price < best.Price {
			best = &o.Suppliers[i]
		}
	}
	return best
}

// cancels: queued contracts that are no longer worth waiting for, and ACTIVE contracts at endTick-1.
func (s *Spice) cancels(o *core.Obs, ix *index, plans map[int64]*plan) []core.Action {
	var acts []core.Action
	keep := float64(100-core.DefCancelPenaltyPct) / 100
	for i := range o.Contracts {
		c := &o.Contracts[i]
		if s.cancelSent[c.ID] || s.cancelTries[c.ID] >= 2 {
			continue
		}
		cancel, why := false, ""
		switch {
		case c.Tag == probeTag:
			cancel, why = true, "probe"
		case c.Status == core.Queued:
			waited := o.Tick - (c.EndTick - int64(c.Duration))
			if waited >= 1 { // it missed at least one activation
				left := c.Duration - int(waited) - 1 // deliveries if it activates at the next tick
				if left <= 0 || float64(left)*s.p.QueueValueFactor < keep*float64(c.Duration) {
					cancel, why = true, "queued"
					s.avoid[c.SupplierID] = o.Tick + int64(s.p.AvoidTicks)
				}
			}
		case c.Status == core.Active && s.p.CancelLast && c.Duration >= 3 && o.Tick == c.EndTick-1:
			// Rule R2: two ticks are refunded for the one delivery left. Only when the shelf covers the tick.
			pl := plans[c.StoreID]
			if pl != nil && pl.known && pl.stock+s.dueNext(o, c.StoreID)-c.Qty >= pl.sales {
				cancel, why = true, "last"
			}
		}
		if !cancel {
			continue
		}
		s.cancelSent[c.ID] = true
		s.cancelTries[c.ID]++
		start := c.StartTick
		if c.Status != core.Active {
			start = -1
		}
		refund := core.Refund(c.Price, c.Qty, c.Duration, start, c.EndTick, o.Tick, core.DefCancelPenaltyPct)
		s.cancelPenalty[c.ID] = float64(refund) * (1/keep - 1)
		acts = append(acts, core.Action{Kind: core.Cancel, Contract: c.ID, Tag: why})
	}
	return acts
}

// signs: new contracts for the stores whose flow at tick+2 (the first tick a contract signed now can
// deliver) is below what we want.
func (s *Spice) signs(o *core.Obs, ix *index, plans map[int64]*plan) []core.Action {
	lives := s.liveContracts(o)
	t2 := o.Tick + 2
	total, known := s.m.totalTicks(o)

	type want struct {
		id   int64
		need int // lasting flow to add, units per tick
		buf  int // one-off buffer top-up, units
		flow int
	}
	var wants []want
	for _, id := range ix.owned {
		pl := plans[id]
		if pl == nil || pl.sales <= 0 {
			continue
		}
		due1, flow2 := 0, 0
		for i := range lives {
			l := &lives[i]
			if l.store != id {
				continue
			}
			if l.start >= 0 && l.end > o.Tick {
				due1 += l.qty
			}
			if s.lastDelivery(l) >= t2 {
				flow2 += l.qty
			}
		}
		q := float64(pl.sales)
		stockAfter := float64(pl.stock + due1) // after the next tick's delivery and shopping
		if pl.shelf > 0 && stockAfter > float64(pl.shelf) {
			stockAfter = float64(pl.shelf)
		}
		stockAfter = math.Max(0, stockAfter-q)
		buffer := s.p.BufferTicks * q
		// The lasting flow: expected sales plus a margin, less when the shelf holds far more than the buffer.
		target := q*(1+s.p.SupplyMargin) - math.Max(0, stockAfter-2*buffer)/s.p.BufferAdjustTicks
		need := int(math.Ceil(target)) - flow2
		// The buffer itself comes from one short contract, so it does not become a permanent surplus.
		buf := int(math.Ceil(buffer - stockAfter))
		if extra := flow2 + maxInt(need, 0) - pl.sales; extra > 0 {
			buf -= extra // what the flow at tick+2 already adds beyond sales
		}
		if left := total - int(o.Tick); known && left <= 4 {
			buf = 0 // no buffer for a game that is ending
		}
		if !s.p.CancelLast {
			buf = (buf + 1) / 2 // a 3-tick contract delivers twice without the cancel
		}
		if buf < s.p.MinTranche {
			buf = 0
		}
		// Never overflow: the shelf after tick+2 must hold what arrives.
		if pl.shelf > 0 {
			room := pl.shelf - int(stockAfter) - flow2 + pl.sales
			if need > room {
				need = room
			}
			if need > 0 {
				room -= need
			}
			if buf > room {
				buf = room
			}
		}
		tr := s.m.track(id)
		if flow2 > 0 || pl.stock > 0 {
			tr.starved = 0
		}
		if need < s.p.MinTranche && flow2 > 0 {
			need = 0
		}
		if need <= 0 && buf <= 0 {
			continue
		}
		wants = append(wants, want{id, need, buf, flow2})
	}
	if len(wants) == 0 {
		return nil
	}

	sups := append([]core.Supplier(nil), o.Suppliers...) // Obs is read-only: sort a copy
	sort.SliceStable(sups, func(a, b int) bool {
		if sups[a].Price != sups[b].Price {
			return sups[a].Price < sups[b].Price
		}
		return sups[a].ID < sups[b].ID
	})
	alloc := map[int64]int{}
	cash := o.Balance - s.p.CashReserve

	var acts []core.Action
	for wi, w := range wants {
		pl := plans[w.id]
		budget := cash / int64(len(wants)-wi)
		signed := 0
		place := func(need, maxDur int) int {
			for si := 0; si < len(sups) && need > 0 && signed < s.p.MaxTranches; si++ {
				sup := &sups[si]
				if s.avoid[sup.ID] > o.Tick {
					continue
				}
				free := sup.Capacity - sup.Used - alloc[sup.ID]
				qty := need
				if qty > free {
					qty = free
				}
				if qty < 1 || (qty < s.p.MinTranche && qty < need) {
					continue
				}
				a, cost, ok := s.contract(o, sup, w.id, qty, s.m.offerFor(sup), budget, pl, total, known, maxDur)
				if !ok {
					continue
				}
				acts = append(acts, a)
				alloc[sup.ID] += a.Qty
				budget -= cost
				cash -= cost
				need -= a.Qty
				signed++
			}
			return need
		}
		need := place(w.need, 0)
		if w.buf > 0 {
			place(w.buf, 3)
		}
		tr := s.m.track(w.id)
		if signed == 0 && w.flow == 0 && pl.stock == 0 {
			// No drill shows room. After a few empty ticks, queue at the biggest drill with a better offer.
			if tr.starvedTick != o.Tick {
				tr.starved, tr.starvedTick = tr.starved+1, o.Tick
			}
			if need <= 0 {
				need = w.buf
			}
			if tr.starved >= s.p.BlindAfterTicks && len(sups) > 0 && need > 0 {
				big := &sups[0]
				for i := range sups {
					if sups[i].Capacity > big.Capacity {
						big = &sups[i]
					}
				}
				if need > big.Capacity {
					need = big.Capacity
				}
				if a, cost, ok := s.contract(o, big, w.id, need, s.m.offerFor(big)+2, budget, pl, total, known, 0); ok {
					acts = append(acts, a)
					cash -= cost
					s.rep["blind_signs"]++
					tr.starved = 0
				}
			}
		}
	}
	s.sent = append(s.sent, acts...)
	return acts
}

// contract sizes one Sign: the longest duration allowed, cut to the end of the game and to the cash at hand
// (shorter first, then smaller).
func (s *Spice) contract(o *core.Obs, sup *core.Supplier, store int64, qty int, offer, budget int64,
	pl *plan, total int, known bool, maxDur int) (core.Action, int64, bool) {
	d := s.m.planDur(o)
	if maxDur > 0 && d > maxDur {
		d = maxDur
	}
	if known {
		if left := total - int(o.Tick); d > left {
			d = left
		}
	}
	if d < 2 || qty < 1 || offer < 1 {
		return core.Action{}, 0, false // a one-tick contract never delivers (rule R1)
	}
	if d == 2 && float64(pl.price) < 2*float64(offer)+1 {
		return core.Action{}, 0, false // two ticks paid for one delivery: only if the sale covers it
	}
	if cost := offer * int64(qty) * int64(d); cost > budget {
		if d2 := int(budget / (offer * int64(qty))); d2 >= 3 {
			d = d2
		} else {
			if d > 3 {
				d = 3
			}
			qty = int(budget / (offer * int64(d)))
		}
	}
	if qty < 1 {
		return core.Action{}, 0, false
	}
	s.seq++
	return core.Action{Kind: core.Sign, Supplier: sup.ID, Store: store, Qty: qty, Price: offer, Dur: d,
		Tag: fmt.Sprintf("s%d-t%d-%d", store, o.Tick, s.seq)}, offer * int64(qty) * int64(d), true
}

func maxInt(a, b int) int {
	if a > b {
		return a
	}
	return b
}
