package spice

import (
	"math"

	"hackitall/bot/internal/core"
)

// Card #79 (C3 of the 2026-12-05 web research): budget drain, or price enforcement. On the open round of a store
// that a rich rival is predicted to win well above our own cap, bid a floor early (more than DrainMinLeftFrac of
// the round left, never near the deadline) and never above DrainCapFrac x our cap. A rival that raises the
// visible high pays at least the floor: what it pays above its usual price is off its score and its working
// capital. If nobody raises, we own the store at no more than our cap (the "stuck" case, reported).
//
// Only rivals seen raising the visible high are drained. A rival whose wins come from bids nobody saw before the
// close (a sealed late snipe) pays its own bid whatever the floor, so draining it only risks the stuck case.
// Detected from observed bid timing, never from names: per rival, rounds it was seen leading with more than
// drainSeenMs left (visible) and rounds it won without ever being seen leading that early (late).

const drainSeenMs = 1000

type drainState struct {
	seen    map[int64]map[string]bool // round -> rivals seen leading it with more than drainSeenMs left
	done    map[int64]bool            // closed rounds digested
	visible map[string]int            // rival -> rounds it was seen leading early
	late    map[string]int            // rival -> rounds it won without being seen leading early
	bid     map[int64]int64           // round -> our drain bid on it
	skipped map[int64]bool            // rounds whose skip reason was reported
}

func (s *Spice) drainState() *drainState {
	if s.dr == nil {
		s.dr = &drainState{seen: map[int64]map[string]bool{}, done: map[int64]bool{}, visible: map[string]int{},
			late: map[string]int{}, bid: map[int64]int64{}}
	}
	return s.dr
}

// drainVisible: the rival raises the visible high (an English-style bidder), not a sealed late sniper.
func (d *drainState) drainVisible(name string) bool {
	v, l := d.visible[name], d.late[name]
	return v > 0 && l < v
}

// drainObserve records who leads what early and digests the closed rounds. It runs before guardObserve and
// v2Observe: a drained round we lost was never one we wanted, so it must not count as a lost contested round
// in auction v2's win rate.
func (s *Spice) drainObserve(o *core.Obs) {
	d := s.drainState()
	for i := range o.Open {
		r := &o.Open[i]
		if r.Leader == "" || r.Leader == o.Me || r.EndsAtMs <= 0 || r.EndsAtMs-o.NowMs <= drainSeenMs {
			continue
		}
		m := d.seen[r.ID]
		if m == nil {
			m = map[string]bool{}
			d.seen[r.ID] = m
		}
		m[r.Leader] = true
	}
	for i := range o.Closed {
		r := &o.Closed[i]
		if d.done[r.ID] {
			continue
		}
		d.done[r.ID] = true
		for name := range d.seen[r.ID] {
			d.visible[name]++
		}
		if w := r.Winner; w != "" && w != o.Me && !d.seen[r.ID][w] {
			d.late[w]++
		}
		amt := d.bid[r.ID]
		if amt <= 0 {
			continue
		}
		b := s.bids[r.ID]
		ours := b != nil && b.amount == amt // the drain bid was our last bid on the round
		switch {
		case r.Winner == o.Me && ours:
			s.rep["drain_stuck"]++
			s.rep["drain_stuck_paid"] += float64(amt)
		case r.Winner != o.Me:
			s.rep["drain_outbid"]++
			if ours {
				b.amount = 0 // not a contested round we wanted (v2Observe's win rate)
			}
		}
	}
}

// drainAct returns the drain bid to send now, if any, and when to look again (cooldown).
func (s *Spice) drainAct(o *core.Obs, ix *index, v *auctionView, now, cool int64) (act core.Action, wake int64, ok bool) {
	if v.desperate || v.holding >= maxStores(o) || o.Set.RoundSeconds <= 0 || !s.p.AuctionOptV2 {
		return act, 0, false
	}
	d := s.drainState()
	minLeft := s.p.DrainMinLeftFrac * float64(o.Set.RoundSeconds) * 1000
	for i := range o.Open {
		r := &o.Open[i]
		if d.bid[r.ID] > 0 || r.EndsAtMs <= 0 || float64(r.EndsAtMs-now) <= minLeft {
			continue
		}
		b := s.bids[r.ID]
		if (b != nil && (b.pending || b.dead)) || believedLeading(o, r, b) {
			continue
		}
		st := ix.store[r.StoreID]
		if st == nil {
			continue
		}
		oppCap := s.bidCap(o, ix, v, r) // what we would pay for it in this slot
		cap := oppCap                   // the floor's ceiling
		if s.p.DrainStandalone {
			// The store's own worth (H x pi, within the cash that fills the other slots), not the opportunity
			// cost of the slot: drains far more rounds, and owns them more often (measured as "stuck").
			_, avail := s.v2Worth(o, ix, v, st)
			sa := math.Min(s.v2Horizon(o)*s.v2Pi(ix, v, st), avail)
			sa = math.Min(sa, float64(o.Balance-v.committed))
			if v.ri.known {
				sa = math.Min(sa, float64(v.ri.maxCash+1))
			}
			if int64(sa) > cap {
				cap = int64(sa)
			}
		}
		base := effectiveBase(o, r, b)
		if cap < base {
			s.drainSkip(r.ID, "drain_skip_cap")
			continue
		}
		if !s.p.DrainStandalone && s.guardVeto(o, v, r, s.auctionStoreValue(ix, v, st)) {
			s.drainSkip(r.ID, "drain_skip_veto")
			continue // a store we would not take in this slot: never risk owning it
		}
		rs := s.v2Rivals(o, ix, v, st, s.v2Horizon(o), s.v2Pi(ix, v, st))
		if len(rs) == 0 {
			continue
		}
		top := rs[0]
		if top.bid < s.p.DrainEdge*float64(oppCap) {
			s.drainSkip(r.ID, "drain_skip_ours")
			continue // a round we may win ourselves: a floor would only raise our own price
		}
		if !d.drainVisible(top.name) {
			s.drainSkip(r.ID, "drain_skip_sealed")
			continue // a sealed late sniper (or no history): the floor does not change what it pays
		}
		floor := int64(math.Min(s.p.DrainFrac*top.bid, s.p.DrainCapFrac*float64(cap)))
		if floor < base || top.cash < s.p.DrainRichMult*float64(floor) {
			s.drainSkip(r.ID, "drain_skip_poor")
			continue
		}
		if now < s.nextBidMs {
			if wake == 0 || s.nextBidMs < wake {
				wake = s.nextBidMs
			}
			continue
		}
		b = s.bid(r.ID)
		b.amount, b.highAt, b.sentAtMs, b.endsAtMs = floor, r.HighBid, now, r.EndsAtMs
		b.pending, b.ok = true, false
		s.nextBidMs = now + cool
		d.bid[r.ID] = floor
		s.rep["drain_bids"]++
		s.rep["bids"]++
		s.rep["drain:"+st.Name] = float64(floor)
		return core.Action{Kind: core.Bid, Round: r.ID, Amount: floor, Tag: "drain"}, 0, true
	}
	return act, wake, false
}

// drainSkip counts once per round why it was not drained (report).
func (s *Spice) drainSkip(round int64, why string) {
	d := s.drainState()
	if d.skipped == nil {
		d.skipped = map[int64]bool{}
	}
	if !d.skipped[round] {
		d.skipped[round] = true
		s.rep[why]++
	}
}

// drainResult undoes what a refused drain bid would otherwise trigger: BID_TOO_LOW counts toward the recovery
// snipe (lowHits fires our normal bid at once) and, at three, gives up the round. A drain bid that arrived too
// low only tells us a rival raised, which is what the drain is for.
func (s *Spice) drainResult(r core.Result) {
	if r.OK || r.Action.Tag != "drain" || s.dr == nil || s.dr.bid[r.Action.Round] != r.Action.Amount {
		return
	}
	if b := s.bids[r.Action.Round]; b != nil && r.Code == "BID_TOO_LOW" {
		b.lowHits = 0
		b.dead = false
	}
}
