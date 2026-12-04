package spice

import (
	"fmt"
	"math"
	"sort"

	"hackitall/bot/internal/core"
)

// Supply policy (team/strategy.md 4.4): sign at tick 0, keep a rolling flow of contracts that matches
// expected sales plus a small buffer, never queue blind, cancel at endTick-1 when it pays, end contracts at T.
//
// Card #21 (supply tactics):
//   - the cancel penalty is not readable: it is measured from the cash our own cancels return (balance change
//     between two settled ticks, minus our revenue, plus our signs). Until then a single small "probe" cancel
//     is decided on the prior; every other cancel waits for the measured value;
//   - every cancel is an economic decision at that penalty: endTick-1 returns (1-pen) x remaining ticks for the
//     last delivery, which is worth the replacement unit cost (or the stock value at the end of the game);
//     a QUEUED contract is refunded (1-pen) x its whole duration whenever it is cancelled, so waiting costs
//     nothing but locked cash: it is cancelled only when it can no longer deliver (or cash is short);
//   - a queued contract stops counting as supply once it missed its first activation: the replacement goes to
//     another drill, and the drill that queued us gets a higher offer next time (bounded) or is avoided;
//   - offers are dynamic: +premium only on drills cheaper than the clearing price (estimated from the room's
//     demand), more at tick 0 when everyone signs at once, never above the profitable price;
//   - pebble defence: never take a drill's whole visible free capacity in one contract; split large orders;
//   - end of game: the last contracts end at T+1 (their refund value counts in the score) when pen < 50 %.

// probeDur exceeds any duration cap the server can have (playingTicks is at most 100,000), so the probe is
// always refused, without charge, with a message that names the cap.
const probeDur = 1_000_000

const probeTag = "probe"

type probeState struct {
	pending  bool
	attempts int
	tick     int64 // the tick of the last attempt
}

// supplyX is the supply state added by card #21.
type supplyX struct {
	lastCancel map[int64]int64 // store -> tick of its last endTick-1 cancel (diagnostics)

	// actions sent whose result has not arrived (a settled tick has none)
	inflight     int
	inflightCost int64 // prepaid cost of the Signs among them
	lastSend     int64

	// penalty calibration
	win        calWindow
	pendCancel map[int64]cancelInfo // contract -> terms of a cancel in flight
	penLo      int                  // the penalty (percent) is within [penLo, penHi]
	penHi      int
	penSamples int
	probeTick  int64 // tick of the uncalibrated probe cancel; -1 = none in flight
	calSeen    int64 // tick+1 of the last calibration step

	// offers
	bump     map[int64]int64 // supplier -> learned premium
	bumpTick map[int64]int64 // supplier -> tick of the last miss (or decay step)
	avoidN   map[int64]int   // supplier -> misses in a row (avoidance doubles)
	missSeen map[int64]bool  // contracts whose missed activation was already counted

	queueCancels map[int64][]int64 // store -> ticks of early (not doomed) queued cancels
}

// calWindow: what happened between two tick calls.
type calWindow struct {
	valid    bool
	tick     int64
	bal, rev int64
	signCost int64        // accepted Signs
	cancels  []cancelInfo // accepted Cancels
}

type cancelInfo struct {
	price      int64
	qty, dur   int
	start, end int64 // start -1 = queued
	tick       int64 // the tick it was sent in
}

func (x *supplyX) init() {
	if x.pendCancel != nil {
		return
	}
	x.lastCancel = map[int64]int64{}
	x.pendCancel = map[int64]cancelInfo{}
	x.penLo, x.penHi = 0, 100
	x.probeTick = -1
	x.bump, x.bumpTick, x.avoidN = map[int64]int64{}, map[int64]int64{}, map[int64]int{}
	x.missSeen = map[int64]bool{}
	x.queueCancels = map[int64][]int64{}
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
	missed   bool // queued and its first activation has passed: an option, not supply
}

// lastDelivery is the last tick the contract delivers on, given that we cancel at endTick-1 when it pays.
func (s *Spice) lastDelivery(l *live) int64 {
	if s.p.CancelLast && cancelLastPays(l.duration, s.m.penPct) {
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
		missed := start < 0 && o.Tick > c.EndTick-int64(c.Duration)
		out = append(out, live{c.ID, c.SupplierID, c.StoreID, c.Qty, c.Price, c.Duration, start, c.EndTick, missed})
	}
	if len(s.sent) > 0 {
		// The server's list may already contain them under an unknown tag (after a restart tags are lost):
		// only add the ones it cannot contain, i.e. when no untagged queued twin exists.
		for _, a := range s.sent {
			if seen[a.Tag] || s.twin(o, a) {
				continue
			}
			out = append(out, live{0, a.Supplier, a.Store, a.Qty, a.Price, a.Dur, -1, o.Tick + int64(a.Dur), false})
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
	s.sx.init()
	s.calTick(o)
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
			acts := []core.Action{{Kind: core.Sign, Supplier: sup.ID, Store: ix.owned[0], Qty: 1,
				Price: sup.Price, Dur: probeDur, Tag: probeTag}}
			s.noteSent(o, acts)
			return acts
		}
	}
	s.supplyDone = true

	var acts []core.Action
	acts = append(acts, s.cancels(o, ix, plans)...)
	acts = append(acts, s.signs(o, ix, plans)...)
	s.noteSent(o, acts)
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

// ---------------------------------------------------------------- penalty calibration

// noteSent counts the contract actions in flight and remembers the terms of each cancel.
func (s *Spice) noteSent(o *core.Obs, acts []core.Action) {
	x := &s.sx
	for _, a := range acts {
		switch a.Kind {
		case core.Sign:
			x.inflight++
			x.lastSend = o.Tick
			if a.Tag != probeTag {
				x.inflightCost += a.Price * int64(a.Qty) * int64(a.Dur)
			}
		case core.Cancel:
			x.inflight++
			x.lastSend = o.Tick
			for i := range o.Contracts {
				if c := &o.Contracts[i]; c.ID == a.Contract {
					start := c.StartTick
					if c.Status != core.Active {
						start = -1
					}
					x.pendCancel[c.ID] = cancelInfo{c.Price, c.Qty, c.Duration, start, c.EndTick, o.Tick}
				}
			}
		}
	}
}

// supplyResult digests the result of a Sign or Cancel (called from results).
func (s *Spice) supplyResult(r core.Result) {
	x := &s.sx
	x.init()
	a := r.Action
	if x.inflight > 0 {
		x.inflight--
	}
	switch a.Kind {
	case core.Sign:
		if a.Tag == probeTag {
			return
		}
		cost := a.Price * int64(a.Qty) * int64(a.Dur)
		if x.inflightCost -= cost; x.inflightCost < 0 {
			x.inflightCost = 0
		}
		if r.OK {
			x.win.signCost += cost
		}
	case core.Cancel:
		info, ok := x.pendCancel[a.Contract]
		delete(x.pendCancel, a.Contract)
		if r.OK && ok {
			x.win.cancels = append(x.win.cancels, info)
		}
	}
}

// myRevenue is our cumulative revenue as the last broadcast reports it.
func myRevenue(o *core.Obs) (int64, bool) {
	if o.Me == "" {
		return 0, false
	}
	for i := range o.Teams {
		if o.Teams[i].Name == o.Me {
			return o.Teams[i].Revenue, true
		}
	}
	return 0, false
}

// calTick closes the calibration window at each tick call: between two consecutive settled ticks the
// balance changed by revenue - signs + refunds, so the refunds of the cancels in between are known exactly.
func (s *Spice) calTick(o *core.Obs) {
	x := &s.sx
	if o.Why != core.WhyTick || x.calSeen == o.Tick+1 {
		return
	}
	x.calSeen = o.Tick + 1
	if x.inflight > 0 && o.Tick-x.lastSend >= 3 {
		x.inflight, x.inflightCost = 0, 0 // results that never came: do not block forever
	}
	if x.probeTick >= 0 && o.Tick-x.probeTick > 4 {
		x.probeTick = -1 // the probe gave no clean sample: another one may go
	}
	rev, ok := myRevenue(o)
	w := &x.win
	if w.valid && ok && o.Tick == w.tick+1 && x.inflight == 0 && len(w.cancels) > 0 {
		s.calibrate((o.Balance-w.bal)-(rev-w.rev)+w.signCost, w.cancels)
	}
	*w = calWindow{valid: ok && x.inflight == 0, tick: o.Tick, bal: o.Balance, rev: rev}
}

// penMatches is the range of penalties (percent) under which the cancels refund `refunds` in total.
func penMatches(refunds int64, cs []cancelInfo, shift int64) (lo, hi int) {
	lo, hi = -1, -1
	for _, c := range cs {
		if shift > 0 && c.tick+shift >= c.end {
			return // it would have ended (or expired) by then: the cancel could not have been accepted
		}
	}
	tol := int64(len(cs)) // each refund rounds by at most one credit
	for pen := 0; pen <= 100; pen++ {
		var sum int64
		for _, c := range cs {
			sum += core.Refund(c.price, c.qty, c.dur, c.start, c.end, c.tick+shift, pen)
		}
		if d := sum - refunds; d <= tol && d >= -tol {
			if lo < 0 {
				lo = pen
			}
			hi = pen
		}
	}
	return lo, hi
}

func (s *Spice) calibrate(refunds int64, cs []cancelInfo) {
	x := &s.sx
	lo, hi := penMatches(refunds, cs, 0)
	if lo < 0 {
		s.rep["pen_reject"]++
		return
	}
	// A cancel that reached the server one tick late refunds less: if that reading also fits and gives
	// another penalty, the sample is ambiguous.
	if lo2, hi2 := penMatches(refunds, cs, 1); lo2 >= 0 && (hi2 < lo || lo2 > hi) {
		s.rep["pen_reject"]++
		return
	}
	if lo > x.penHi || hi < x.penLo {
		x.penLo, x.penHi = lo, hi // contradicts what we had: trust the latest
	} else {
		x.penLo, x.penHi = maxInt(lo, x.penLo), minInt(hi, x.penHi)
	}
	x.penSamples++
	x.probeTick = -1
	s.m.penPct = (x.penLo + x.penHi) / 2
	s.rep["pen_est"] = float64(s.m.penPct)
	if s.penKnown() {
		s.rep["pen_known"] = 1
	}
}

// penKnown: the measured range is narrow enough to decide on.
func (s *Spice) penKnown() bool {
	return s.sx.penSamples > 0 && s.sx.penHi-s.sx.penLo <= 10
}

// ---------------------------------------------------------------- offers

// clearingPrice: the listed price of the drill where the room's demand is covered when every house buys
// from the cheapest drills first. Drills cheaper than it are contested.
func (s *Spice) clearingPrice(o *core.Obs, ix *index) int64 {
	pop := 0
	for i := range o.Zones {
		z := &o.Zones[i]
		for _, sid := range z.Stores {
			if st := ix.store[sid]; st != nil && st.Owner != "" {
				pop += z.Population
				break
			}
		}
	}
	if pop == 0 {
		pop = ix.totalPop
	}
	demand := float64(pop) * s.m.dpc * s.p.RoomDemandFrac
	sups := append([]core.Supplier(nil), o.Suppliers...)
	sort.SliceStable(sups, func(a, b int) bool { return sups[a].Price < sups[b].Price })
	cum := 0.0
	for _, sp := range sups {
		cum += float64(sp.Capacity)
		if cum >= demand {
			return sp.Price
		}
	}
	return sups[len(sups)-1].Price
}

// offer for a drill this tick (before the profitability cap).
func (s *Spice) offer(o *core.Obs, sp *core.Supplier, pc int64) int64 {
	x := &s.sx
	if b := x.bump[sp.ID]; b > 0 && o.Tick-x.bumpTick[sp.ID] >= int64(s.p.PremDecayTicks) {
		x.bump[sp.ID], x.bumpTick[sp.ID] = b-1, o.Tick
		if x.bump[sp.ID] == 0 {
			x.avoidN[sp.ID] = 0
		}
	}
	prem := s.p.UncontestedPremium
	free := s.freeCancel()
	if sp.Price <= pc {
		prem = maxInt64(prem, s.p.OfferPremium)
		if !free && sp.Price < pc && sp.Capacity > 0 && float64(sp.Used) >= s.p.BusyUtil*float64(sp.Capacity) {
			// A busy contested drill: the crowd there offers +1/+2.
			prem = maxInt64(prem, minInt64(s.p.BusyPremium, pc-sp.Price))
		}
	}
	if sp.Price < pc && o.Tick == 0 {
		// Everyone signs at tick 0: outbid the +0/+1/+2 crowd, but never pay more than the clearing drill.
		prem = maxInt64(prem, minInt64(s.p.Tick0Premium, pc-sp.Price))
	}
	if !free {
		prem = maxInt64(prem, x.bump[sp.ID])
	}
	if prem > s.p.MaxPremium {
		prem = s.p.MaxPremium
	}
	return sp.Price + prem
}

// maxOffer: the highest offer at which a unit still sells at a profit at the planned price.
func (s *Spice) maxOffer(pl *plan, d int) int64 {
	if pl == nil || pl.price <= 0 {
		return math.MaxInt32
	}
	return int64(math.Floor(float64(pl.price) / (s.m.costFactor(d) * (1 + s.p.MinMargin))))
}

// noteMiss: our contract at this drill missed its first activation. Offer more next time (bounded by
// MaxPremium; the drill order then prefers a cheaper alternative) and avoid the drill for a while.
func (s *Spice) noteMiss(o *core.Obs, c *core.Contract) {
	x := &s.sx
	if x.missSeen[c.ID] {
		return
	}
	x.missSeen[c.ID] = true
	var listed int64 = -1
	for i := range o.Suppliers {
		if o.Suppliers[i].ID == c.SupplierID {
			listed = o.Suppliers[i].Price
		}
	}
	if listed > 0 {
		if prem := c.Price - listed; prem >= x.bump[c.SupplierID] && prem < s.p.MaxPremium {
			// Step toward the clearing price (bisection): a wide gap to the next tier is worth a big step.
			next := prem + 1
			if half := (prem + s.clearingPrice(o, newIndex(o)) - listed + 1) / 2; half > next {
				next = half
			}
			x.bump[c.SupplierID] = minInt64(next, s.p.MaxPremium)
			s.rep["offer_escalations"]++
		}
	}
	x.bumpTick[c.SupplierID] = o.Tick
	n := x.avoidN[c.SupplierID]
	if n > 4 {
		n = 4
	}
	s.avoid[c.SupplierID] = o.Tick + int64(s.p.AvoidTicks)<<n
	x.avoidN[c.SupplierID]++
}

// ---------------------------------------------------------------- cancels

// freeCancel: the measured penalty is so low that a queued contract is a free option (cancel and re-sign).
func (s *Spice) freeCancel() bool {
	return s.penKnown() && s.sx.penHi <= s.p.FreeCancelPct
}

// penDecide is the penalty a cancel is decided on, and whether it is measured.
func (s *Spice) penDecide() (int, bool) {
	if s.penKnown() {
		return s.m.penPct, true
	}
	return s.p.PenaltyPrior, false
}

// cancels: queued contracts that can no longer deliver (or block needed cash), and ACTIVE contracts at
// endTick-1 when the refund beats the last delivery.
func (s *Spice) cancels(o *core.Obs, ix *index, plans map[int64]*plan) []core.Action {
	x := &s.sx
	pen, known := s.penDecide()
	total, knownT := s.m.totalTicks(o)
	repCost := s.m.unitCost(ix)
	cash := o.Balance - s.p.CashReserve - x.inflightCost

	var acts []core.Action
	cancel := func(c *core.Contract, why string, refund int64) {
		s.cancelSent[c.ID] = true
		s.cancelTries[c.ID]++
		s.cancelPenalty[c.ID] = float64(refund) * float64(s.m.penPct) / math.Max(1, float64(100-s.m.penPct))
		s.rep["cancel_"+why]++
		acts = append(acts, core.Action{Kind: core.Cancel, Contract: c.ID, Tag: why})
	}
	type cand struct {
		c      *core.Contract
		refund int64
		value  float64
	}
	var last []cand
	for i := range o.Contracts {
		c := &o.Contracts[i]
		if s.cancelSent[c.ID] || s.cancelTries[c.ID] >= 1 { // a refused cancel is final: never resent
			continue
		}
		switch {
		case c.Tag == probeTag:
			cancel(c, "probe", 0)
		case c.Status == core.Queued:
			submit := c.EndTick - int64(c.Duration)
			if o.Tick <= submit {
				continue // its first activation is still ahead
			}
			s.noteMiss(o, c)
			refund := core.Refund(c.Price, c.Qty, c.Duration, -1, c.EndTick, o.Tick, pen)
			if refund <= 0 || (x.penSamples > 0 && x.penLo >= 100) {
				continue // nothing comes back: keep the option
			}
			if o.Tick >= c.EndTick-2 || s.freeCancel() {
				// Activating next tick it would deliver once at most, for its whole duration: worthless.
				cancel(c, "queued", refund)
				continue
			}
			// Cash locked in a queue while the store runs dry and cannot be resupplied elsewhere.
			pl := plans[c.StoreID]
			if pl != nil && pl.known && pl.stock < pl.sales && s.activeFlow(o, c.StoreID, o.Tick+2) < pl.sales &&
				cash < int64(pl.sales)*c.Price*3 && s.queueCancelOK(c.StoreID, o.Tick) {
				s.sx.queueCancels[c.StoreID] = append(s.sx.queueCancels[c.StoreID], o.Tick)
				cancel(c, "cash", refund)
				cash += refund
			}
		case c.Status == core.Active && s.p.CancelLast && c.Duration >= 3 && o.Tick == c.EndTick-1:
			pl := plans[c.StoreID]
			if pl == nil || !pl.known {
				continue
			}
			// Saturation guard: give up this ACTIVE capacity only when the stock and the other ACTIVE contracts
			// already cover the next tick (the replacement was signed at endTick-2 and is active).
			due := s.dueNext(o, c.StoreID)
			if pl.stock+due-c.Qty < pl.sales {
				s.rep["guard_kept"]++
				continue
			}
			// What the last delivery is worth: units that fit on the shelf, at the replacement cost (or, when
			// the game ends with it, at the stock value).
			without := pl.stock + due - c.Qty
			if pl.shelf > 0 && without > pl.shelf {
				without = pl.shelf
			}
			units := c.Qty
			if pl.shelf > 0 && pl.shelf-without < units {
				units = maxInt(0, pl.shelf-without)
			}
			// Replacing it costs at least what this contract costs per delivered unit (same drill, same terms).
			per := math.Max(repCost, float64(c.Price)*s.m.costFactor(c.Duration))
			if knownT && int(c.EndTick) >= total {
				per = float64(ix.minPrice)
			}
			refund := core.Refund(c.Price, c.Qty, c.Duration, c.StartTick, c.EndTick, o.Tick, pen)
			if float64(refund) > float64(units)*per {
				last = append(last, cand{c, refund, float64(units) * per})
			}
		}
	}
	if len(last) > 0 && !known {
		// The penalty is unknown: one probe, the smallest contract we would cancel anyway; the rest deliver.
		if x.probeTick >= 0 || x.penSamples > 0 {
			last = nil
		} else {
			best := 0
			for i := range last {
				if last[i].c.Qty < last[best].c.Qty {
					best = i
				}
			}
			last = last[best : best+1]
			x.probeTick = o.Tick
			s.rep["pen_probes"]++
		}
	}
	for _, cd := range last {
		cancel(cd.c, "last", cd.refund)
		x.lastCancel[cd.c.StoreID] = o.Tick
	}
	return acts
}

// activeFlow: units our ACTIVE contracts deliver to a store at tick t.
func (s *Spice) activeFlow(o *core.Obs, store int64, t int64) int {
	n := 0
	for i := range o.Contracts {
		c := &o.Contracts[i]
		if c.StoreID == store && c.Status == core.Active && c.EndTick >= t && !s.cancelSent[c.ID] {
			n += c.Qty
		}
	}
	return n
}

func (s *Spice) queueCancelOK(store, tick int64) bool {
	n := 0
	for _, t := range s.sx.queueCancels[store] {
		if tick-t < 10 {
			n++
		}
	}
	return n < s.p.MaxQueueCancels
}

// ---------------------------------------------------------------- signs

// drill is a supplier with this tick's offer.
type drill struct {
	sp        *core.Supplier
	offer     int64
	contested bool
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
			if !l.missed && s.lastDelivery(l) >= t2 {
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
		if !s.p.CancelLast || !cancelLastPays(3, s.m.penPct) {
			buf = (buf + 1) / 2 // a 3-tick contract delivers twice without the cancel
		}
		if buf < s.p.MinTranche {
			buf = 0
		}
		// Never overflow: at tick+2 the deliveries land on the shelf before anyone buys (engine order).
		if pl.shelf > 0 {
			room := pl.shelf - int(stockAfter) - flow2 // deliveries land before the shopping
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

	pc := s.clearingPrice(o, ix)
	drills := make([]drill, 0, len(o.Suppliers))
	for i := range o.Suppliers {
		sp := &o.Suppliers[i]
		drills = append(drills, drill{sp, s.offer(o, sp, pc), sp.Price < pc})
	}
	sort.SliceStable(drills, func(a, b int) bool {
		da, db := &drills[a], &drills[b]
		if da.offer != db.offer {
			return da.offer < db.offer
		}
		if da.contested != db.contested {
			return !da.contested
		}
		fa, fb := da.sp.Capacity-da.sp.Used, db.sp.Capacity-db.sp.Used
		if fa != fb {
			return fa > fb
		}
		return da.sp.ID < db.sp.ID
	})
	alloc := map[int64]int{}
	cash := o.Balance - s.p.CashReserve - s.sx.inflightCost // never count on cash already committed

	var acts []core.Action
	for wi, w := range wants {
		pl := plans[w.id]
		budget := cash / int64(len(wants)-wi)
		signed := 0
		place := func(need, maxDur int) int {
			for di := 0; di < len(drills) && need > 0 && signed < s.p.MaxTranches; di++ {
				dr := &drills[di]
				sup := dr.sp
				if s.avoid[sup.ID] > o.Tick {
					continue
				}
				free := sup.Capacity - sup.Used - alloc[sup.ID]
				// Pebble defence: leave a margin of the visible free capacity.
				usable := free - int(math.Ceil(s.p.FreeSlack*float64(free)))
				qty := need
				if qty > usable {
					qty = usable
				}
				if qty < 1 || (qty < s.p.MinTranche && qty < need) {
					continue
				}
				d := s.m.planDur(o)
				if maxDur > 0 && d > maxDur {
					d = maxDur
				}
				offer := dr.offer
				if mo := s.maxOffer(pl, d); offer > mo {
					offer = mo
				}
				if offer < sup.Price {
					continue // not profitable at this drill
				}
				for qty > 0 && signed < s.p.MaxTranches && budget > 0 {
					q := qty
					if q > s.p.TrancheQty+s.p.TrancheQty/2 {
						q = s.p.TrancheQty
					}
					a, cost, ok := s.contract(o, sup, w.id, q, offer, budget, pl, total, known, maxDur)
					if !ok {
						break
					}
					acts = append(acts, a)
					alloc[sup.ID] += a.Qty
					budget -= cost
					cash -= cost
					need -= a.Qty
					qty -= a.Qty
					signed++
					if a.Qty < q {
						break // the budget ran out
					}
				}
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
			if tr.starved >= s.p.BlindAfterTicks && len(drills) > 0 && need > 0 {
				big := drills[0].sp
				bigOffer := drills[0].offer
				for i := range drills {
					if drills[i].sp.Capacity > big.Capacity {
						big, bigOffer = drills[i].sp, drills[i].offer
					}
				}
				if need > big.Capacity {
					need = big.Capacity
				}
				offer := bigOffer + 2
				if mo := s.maxOffer(pl, s.m.planDur(o)); offer > mo {
					offer = mo
				}
				if offer >= big.Price {
					if a, cost, ok := s.contract(o, big, w.id, need, offer, budget, pl, total, known, 0); ok {
						acts = append(acts, a)
						cash -= cost
						s.rep["blind_signs"]++
						tr.starved = 0
					}
				}
			}
		}
	}
	s.sent = append(s.sent, acts...)
	return acts
}

// contract sizes one Sign: the longest duration allowed, cut to the end of the game (or one tick past it,
// when the refund value of the overrun is worth its price) and to the cash at hand (shorter first, then smaller).
func (s *Spice) contract(o *core.Obs, sup *core.Supplier, store int64, qty int, offer, budget int64,
	pl *plan, total int, known bool, maxDur int) (core.Action, int64, bool) {
	d := s.m.planDur(o)
	if maxDur > 0 && d > maxDur {
		d = maxDur
	}
	if known {
		left := total - int(o.Tick)
		if d >= left {
			d = left
			// Ending at T+1 instead of T keeps the contract live at the end: its refund value, (1 - pen) x 2
			// ticks, counts in the score for the price of one more tick (and the last delivery is kept).
			if cap := s.m.maxDur(o); s.p.EndOverrun && left >= 2 && 2*(100-s.m.penPct) > 100 &&
				(cap == 0 || left+1 <= cap) && (maxDur == 0 || left+1 <= maxDur) {
				d = left + 1
			}
		}
	}
	if d < 2 || qty < 1 || offer < 1 {
		return core.Action{}, 0, false // a one-tick contract never delivers (rule R1)
	}
	if d == 2 && float64(pl.price) < 2*float64(offer)+1 {
		return core.Action{}, 0, false // two ticks paid for one delivery: only if the sale covers it
	}
	if cost := offer * int64(qty) * int64(d); cost > budget {
		// Short of cash: shorter first (down to MinCashDur: a 3-tick contract locks as much cash per unit
		// of flow as a 4- or 5-tick one but delivers at a much higher unit cost), then smaller.
		floor := minInt(maxInt(s.p.MinCashDur, 3), d)
		if d2 := int(budget / (offer * int64(qty))); d2 >= floor {
			d = d2
		} else {
			d = floor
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

// stockoutCause names the report counter of a stockout tick (diagnostics only).
func (s *Spice) stockoutCause(o *core.Obs, store int64) string {
	total, known := s.m.totalTicks(o)
	switch {
	case o.Tick <= 20:
		return "so_start"
	case known && int(o.Tick) >= total-5:
		return "so_end"
	}
	for i := range o.Contracts {
		c := &o.Contracts[i]
		if c.StoreID == store && c.Status == core.Queued {
			return "so_queued"
		}
	}
	if t, ok := s.sx.lastCancel[store]; ok && o.Tick-t <= 2 {
		return "so_lastcancel"
	}
	return "so_other"
}

func maxInt(a, b int) int {
	if a > b {
		return a
	}
	return b
}

func minInt(a, b int) int {
	if a < b {
		return a
	}
	return b
}

func minInt64(a, b int64) int64 {
	if a < b {
		return a
	}
	return b
}
