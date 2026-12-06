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

// penProbeTag marks the tiny 2-tick contract signed at tick 0 only to measure the cancel penalty (card #56).
const penProbeTag = "penprobe"

// isProbe: a contract (or Sign) that is never supply.
func isProbe(tag string) bool { return tag == probeTag || tag == penProbeTag }

// penProbe is the tick-0 penalty probe: sign a tiny contract, cancel it as soon as its id is known, and read
// the penalty from the balance change between the cancel and its result (exact in sim and live, where the
// driver refreshes the balance after a cancel); the calTick window stays the fallback.
type penProbe struct {
	sent, done bool
	cancelTick int64 // -1 = no cancel in flight
	cancelID   int64
	direct     bool // nothing else touched the balance since the cancel went out
	bal, rev   int64
	revOK      bool
	info       cancelInfo
}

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

	// card #56
	pp        penProbe
	cancelWhy map[int64]string // contract -> why it was cancelled (telemetry split)
	renewHold map[int64]bool   // contract -> renewed on its own freed slot at endTick-1, not replaced at endTick-2
	freedTick int64            // the tick freedCap/freedOffer are valid for

	// card #97 StuckQueueGuard: per drill, queued units that do not fit its free capacity (stuckDrills)
	stuck        map[int64]bool
	prevQueued   map[int64]int
	prevUsed     map[int64]int
	prevFree     map[int64]int
	stuckTick    int64
	stuckInit    bool
	freedCap     map[int64]int    // supplier -> capacity our endTick-1 cancels freed this tick
	freedOffer   map[int64]int64  // supplier -> the offer of the cancelled contract
	freedTags    map[string]int64 // Sign tag -> supplier, for Signs placed on a freed slot
	freedSigned  map[int64]int    // supplier -> freed-slot renewals accepted
	freedLoss    map[int64]int    // supplier -> freed-slot renewals that queued anyway
	overflowTick map[int64]int64  // store -> tick of its last overflow cancel

	// card #95
	offSrc   map[int64][2]string // supplier -> what set this tick's premium: with / without the learned one (telemetry)
	offBase  map[int64]int64     // supplier -> this tick's offer without the learned premium (PremEvidence)
	premTag  map[string]string   // Sign tag -> what set its premium, until its result (telemetry)
	missTick map[int64]int64     // supplier -> tick of our last missed activation there (PremEvidence)
	block    map[int64]int       // supplier -> units that got ahead of us at that miss, at least (PremEvidence)
	signFree map[string]freeAt   // Sign tag -> what was free for it at the drill when it was signed (PremEvidence)

	// card #101
	swDone, swOn bool // PremSwitch: decided (at the first supply call with drills), and the map is scarce

	// card #153 TightSupply
	tightBump map[int64]int64  // supplier -> learned tight premium (raised at a miss there, decays when clean)
	tightTick map[int64]int64  // supplier -> tick of the last miss (or decay step) there
	tightMiss map[int64]int64  // supplier -> tick of our last missed activation there (keeps it tight)
	tightTags map[string]int64 // Sign tag -> tick, for Signs placed on a tight drill

	// card #163 TightFix
	avoidAt    map[int64]int64 // supplier -> tick its avoidance spell last doubled (once per tick)
	tightDec   map[int64]int   // supplier -> its adaptive decay period (TightDecayMax; 0 = TightDecayTicks)
	tightLastP map[int64]int64 // supplier -> the offer of our last tight miss below the cap there
}

// freeAt: the free capacity a Sign saw at its drill (visible free minus what we placed there before it).
type freeAt struct {
	free int
	tick int64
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
	x.pp.cancelTick = -1
	x.cancelWhy, x.renewHold = map[int64]string{}, map[int64]bool{}
	x.freedTick, x.freedCap, x.freedOffer = -1, map[int64]int{}, map[int64]int64{}
	x.freedTags, x.freedSigned, x.freedLoss = map[string]int64{}, map[int64]int{}, map[int64]int{}
	x.overflowTick = map[int64]int64{}
	x.offSrc, x.offBase, x.premTag = map[int64][2]string{}, map[int64]int64{}, map[string]string{}
	x.missTick, x.block, x.signFree = map[int64]int64{}, map[int64]int{}, map[string]freeAt{}
	x.tightBump, x.tightTick, x.tightMiss, x.tightTags = map[int64]int64{}, map[int64]int64{}, map[int64]int64{}, map[string]int64{}
	x.avoidAt, x.tightDec, x.tightLastP = map[int64]int64{}, map[int64]int{}, map[int64]int64{}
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
		if s.cancelSent[c.ID] || isProbe(c.Tag) {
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
			if seen[a.Tag] || isProbe(a.Tag) || s.twin(o, a) {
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

	var pre []core.Action
	if a, ok := s.penProbeSign(o, ix); ok {
		pre = []core.Action{a}
		s.noteSent(o, pre) // its cost is committed before the real contracts are sized
	}
	// 1. The duration cap. One probe per tick, three in all; without an answer we use the fallback
	// duration (a refusal of a real contract also names the cap).
	if s.m.maxDur(o) == 0 {
		if s.probe.pending {
			return pre
		}
		if s.probe.attempts < 3 && (s.probe.attempts == 0 || s.probe.tick != o.Tick) {
			sup := cheapest(o)
			s.probe = probeState{pending: true, attempts: s.probe.attempts + 1, tick: o.Tick}
			acts := []core.Action{{Kind: core.Sign, Supplier: sup.ID, Store: ix.owned[0], Qty: 1,
				Price: sup.Price, Dur: probeDur, Tag: probeTag}}
			s.noteSent(o, acts)
			return append(pre, acts...)
		}
	}
	s.supplyDone = true

	var acts []core.Action
	acts = append(acts, s.cancels(o, ix, plans)...)
	acts = append(acts, s.signs(o, ix, plans)...)
	s.noteSent(o, acts)
	return append(pre, acts...)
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

// ---------------------------------------------------------------- tick-0 penalty probe (card #56)

// penProbeSign: at tick 0 (or 1), one tiny 2-tick contract on the most-free uncontested drill whose
// cancel measures the penalty without consuming capacity on the cheapest contested drill: its prepaid
// cost is at least 200 credits, so one percent of penalty moves the refund by at least 2 credits.
func (s *Spice) penProbeSign(o *core.Obs, ix *index) (core.Action, bool) {
	x := &s.sx
	if !s.p.Tick0PenProbe || x.pp.sent || x.penSamples > 0 || o.Tick > 1 || o.Balance <= 5000 || len(ix.owned) == 0 {
		return core.Action{}, false
	}
	x.pp.sent = true
	// Pick the uncontested drill with the most free capacity (tie-break: highest price so qty is tiny)
	// so the probe never eats capacity on the cheapest drill everyone fights over at tick 0.
	var sup *core.Supplier
	for i := range o.Suppliers {
		sp := &o.Suppliers[i]
		if sp.Price <= 0 || sp.Capacity-sp.Used < 1 {
			continue
		}
		if sup == nil || sp.Price > sup.Price || (sp.Price == sup.Price && sp.Capacity-sp.Used > sup.Capacity-sup.Used) {
			sup = sp
		}
	}
	if sup == nil {
		return core.Action{}, false
	}
	qty := int((200 + 2*sup.Price - 1) / (2 * sup.Price))
	if qty < 1 {
		qty = 1
	}
	if sup.Capacity > 0 && qty > sup.Capacity-sup.Used {
		return core.Action{}, false
	}
	s.rep["pen_probe_signs"]++
	return core.Action{Kind: core.Sign, Supplier: sup.ID, Store: ix.owned[0], Qty: qty, Price: sup.Price, Dur: 2,
		Tag: penProbeTag}, true
}

// penProbeCancel cancels the probe contract as soon as the server lists it under its real id (at once in
// sim; live sees the id with the next contracts event). It remembers the balance to read the refund from.
func (s *Spice) penProbeCancel(o *core.Obs) []core.Action {
	x := &s.sx
	x.init()
	if !x.pp.sent || x.pp.done || x.pp.cancelTick >= 0 {
		return nil
	}
	for i := range o.Contracts {
		c := &o.Contracts[i]
		if c.Tag != penProbeTag || c.ID <= 0 || s.cancelSent[c.ID] || s.cancelTries[c.ID] >= 1 {
			continue
		}
		if o.Tick >= c.EndTick {
			x.pp.done = true
			return nil
		}
		start := c.StartTick
		if c.Status != core.Active {
			start = -1
		}
		pp := &x.pp
		pp.cancelTick, pp.cancelID = o.Tick, c.ID
		pp.info = cancelInfo{c.Price, c.Qty, c.Duration, start, c.EndTick, o.Tick}
		pp.direct = x.inflight == 0
		pp.bal = o.Balance
		pp.rev, pp.revOK = myRevenue(o)
		if x.probeTick < 0 {
			x.probeTick = o.Tick // no endTick-1 bet on the prior while this one is out
		}
		s.cancelSent[c.ID] = true
		s.cancelTries[c.ID]++
		x.cancelWhy[c.ID] = "penprobe"
		s.rep["cancel_penprobe"]++
		return []core.Action{{Kind: core.Cancel, Contract: c.ID, Tag: "penprobe"}}
	}
	return nil
}

// penProbeResult reads the penalty from the probe cancel's result: the balance moved by exactly its refund
// (plus our revenue if a tick passed). A sample that does not add up is left to the calTick window.
func (s *Spice) penProbeResult(o *core.Obs, r core.Result) {
	x := &s.sx
	x.init()
	a := r.Action
	switch {
	case a.Kind == core.Sign && a.Tag == penProbeTag:
		if !r.OK {
			x.pp.done = true
		}
	case a.Kind == core.Cancel && x.pp.cancelTick >= 0 && a.Contract == x.pp.cancelID:
		pp := &x.pp
		pp.done, pp.cancelTick = true, -1
		if !r.OK || !pp.direct {
			return
		}
		rev, ok := myRevenue(o)
		if ok != pp.revOK {
			return
		}
		before := x.penSamples
		s.calibrate((o.Balance-pp.bal)-(rev-pp.rev), []cancelInfo{pp.info})
		if x.penSamples > before {
			s.rep["pen_probe_direct"]++
			s.rep["pen_probe_tick"] = float64(o.Tick)
		}
	}
}

// cancelBucket is the telemetry split of the cancel penalty.
func cancelBucket(why string) string {
	switch why {
	case "last":
		return "last"
	case "queued", "cash":
		return "queued"
	case "overflow":
		return "overflow"
	}
	return "probe"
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
			x.pp.direct = false // a Sign in flight with the probe cancel: the balance mixes both
		case core.Cancel:
			x.inflight++
			x.lastSend = o.Tick
			if a.Contract != x.pp.cancelID {
				x.pp.direct = false
			}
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

// servedPop: the population of the zones some house serves (a store there has an owner); all of it before
// anyone owns a store.
func servedPop(o *core.Obs, ix *index) int {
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
	return pop
}

// clearingPrice: the listed price of the drill where the room's demand is covered when every house buys
// from the cheapest drills first. Drills cheaper than it are contested.
func (s *Spice) clearingPrice(o *core.Obs, ix *index) int64 {
	demand := float64(servedPop(o, ix)) * s.m.dpc * s.p.RoomDemandFrac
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

// premSwitch (card #101, PremSwitch) decides once, at the first supply call that sees the drills, whether supply
// is the binding constraint of this map: then the Scarce* premiums are in force for the whole game.
//   - scarce: the drills' total capacity is below what the served population buys at the monopoly price over the
//     clearing drill's cost, p* = (R + pc) / 2, i.e. pop x dpc x (R - pc) / (2R): even a room that sells at the
//     monopoly price wants more than all the drills make, so every unit is fought over;
//   - sliver: the clearing drill is further above the cheapest drill than below the reservation price
//     (pc - min > R - pc): the room's demand overflows the cheap capacity onto drills where little margin is left,
//     so losing the race for the cheap capacity costs more than the margin of what remains.
func (s *Spice) premSwitch(o *core.Obs, ix *index, pc int64) {
	x := &s.sx
	if x.swDone || len(o.Suppliers) == 0 {
		return
	}
	x.swDone = true
	capTot := 0
	for i := range o.Suppliers {
		capTot += o.Suppliers[i].Capacity
	}
	r := s.m.reservation(ix)
	if r <= 0 {
		return
	}
	dMono := float64(servedPop(o, ix)) * s.m.dpc * math.Max(0, r-float64(pc)) / (2 * r)
	scarce := float64(capTot) < dMono
	sliver := float64(pc-ix.minPrice) > r-float64(pc)
	x.swOn = scarce || sliver
	s.rep["premium_switch_capdemand"] = float64(capTot) / math.Max(1, dMono)
	s.rep["premium_switch_sliverratio"] = float64(pc-ix.minPrice) / math.Max(1, r-float64(pc))
	if scarce {
		s.rep["premium_switch_scarce"] = 1
	}
	if sliver {
		s.rep["premium_switch_sliver"] = 1
	}
}

// The premium sizes in force: the params', or the Scarce* ones on a map PremSwitch flagged (card #101).
func (s *Spice) offerPrem() int64 {
	if s.sx.swOn {
		return s.p.ScarceOfferPremium
	}
	return s.p.OfferPremium
}

func (s *Spice) busyPrem() int64 {
	if s.sx.swOn {
		return s.p.ScarceBusyPremium
	}
	return s.p.BusyPremium
}

func (s *Spice) maxPrem() int64 {
	if s.sx.swOn {
		return s.p.ScarceMaxPremium
	}
	return s.p.MaxPremium
}

// ---------------------------------------------------------------- tight cheap drills (card #153)

// tight (TightSupply): a drill listed below the clearing price pc that is nearly full (used >= TightUtil x capacity)
// or where a contract of ours missed its first activation within TightMissTicks. Never on a map PremSwitch flagged.
func (s *Spice) tight(o *core.Obs, sp *core.Supplier, pc int64) bool {
	if !s.p.TightSupply || s.sx.swOn || sp.Price >= pc || sp.Capacity <= 0 {
		return false
	}
	if float64(sp.Used) >= s.p.TightUtil*float64(sp.Capacity) {
		return true
	}
	t, ok := s.sx.tightMiss[sp.ID]
	return ok && o.Tick-t <= int64(s.p.TightMissTicks)
}

// tightOffer: the offer on a tight drill: listed + max(TightBumpStart while the drill is at TightUtil, the learned
// tight premium), at least base (the other rules' offer without their learned premium), at most pc - 1, never below
// the list price. The learned premium steps down by one every TightDecayTicks ticks without a miss.
func (s *Spice) tightOffer(o *core.Obs, sp *core.Supplier, pc, base int64) int64 {
	x := &s.sx
	if b := x.tightBump[sp.ID]; !s.p.TightFix && b > 0 && o.Tick-x.tightTick[sp.ID] >= int64(s.p.TightDecayTicks) {
		x.tightBump[sp.ID], x.tightTick[sp.ID] = b-1, o.Tick
		if b == 1 {
			x.avoidN[sp.ID] = 0 // clean again: the next miss at the cap avoids for AvoidTicks, not a doubled spell
		}
	}
	var prem int64
	if float64(sp.Used) >= s.p.TightUtil*float64(sp.Capacity) {
		prem = s.p.TightBumpStart
	}
	if b := x.tightBump[sp.ID]; b > prem {
		prem = b
	}
	off := sp.Price + prem
	if base > off {
		off = base
	}
	if off > pc-1 {
		off = pc - 1
	}
	if off < sp.Price {
		off = sp.Price
	}
	return off
}

// tightNoteMiss: a contract signed on a tight drill (tagged), or with TightFix any contract at a drill listed below
// pc, missed its first activation. Below the cap (pc - 1) the drill's tight premium rises over the missed offer and
// the drill stays in use (true: no avoidance, no learned bump); at the cap, false: noteMiss avoids the drill as
// before. noteMiss runs only with drills in view (supply returns early without them), so pc is defined.
func (s *Spice) tightNoteMiss(o *core.Obs, c *core.Contract, listed int64, tagged bool) bool {
	x := &s.sx
	pc := s.clearingPrice(o, newIndex(o))
	if !tagged {
		if x.swOn || listed <= 0 || listed >= pc {
			return false // card #163: not a cheap drill: the old path
		}
		s.rep["tight_miss_untagged"]++
	}
	x.tightMiss[c.SupplierID] = o.Tick
	if listed <= 0 || c.Price >= pc-1 {
		s.rep["tight_miss_cap"]++
		return false
	}
	if s.p.TightFix && s.p.TightDecayMax > s.p.TightDecayTicks {
		// Card #163 adaptive decay: missed again at the offer the decay brought us back to: a rival holds it.
		if p, ok := x.tightLastP[c.SupplierID]; ok && p == c.Price {
			x.tightDec[c.SupplierID] = int(minInt64(2*s.tightPeriod(c.SupplierID), int64(s.p.TightDecayMax)))
			s.rep["tight_decay_slow"]++
		}
		x.tightLastP[c.SupplierID] = c.Price
	}
	next := c.Price - listed + s.p.TightBumpStep
	if next > pc-1-listed {
		next = pc - 1 - listed
	}
	if next > x.tightBump[c.SupplierID] {
		x.tightBump[c.SupplierID] = next
		s.rep["tight_escalations"]++
	}
	x.tightTick[c.SupplierID] = o.Tick
	s.rep["tight_miss"]++
	return true
}

// tightPeriod: the drill's decay period: TightDecayTicks, or longer after repeated misses at one offer there
// (card #163, TightDecayMax).
func (s *Spice) tightPeriod(id int64) int64 {
	if d := s.sx.tightDec[id]; d > s.p.TightDecayTicks && s.p.TightDecayMax > s.p.TightDecayTicks {
		return int64(d)
	}
	return int64(s.p.TightDecayTicks)
}

// tightDecay (card #163, TightFix), every drill at every call, tight or not: the doubling count of the drill's
// avoidance returns to zero TightMissTicks ticks after its last spell ended; the tight premium steps down by one per
// decay period elapsed since its last miss (or step); the adaptive period returns to TightDecayTicks after
// TightMissTicks + period ticks without a tight miss.
func (s *Spice) tightDecay(o *core.Obs, sp *core.Supplier) {
	x := &s.sx
	id := sp.ID
	s.avoidReset(o, id)
	d := s.tightPeriod(id)
	if b := x.tightBump[id]; b > 0 {
		if steps := (o.Tick - x.tightTick[id]) / d; steps > 0 {
			x.tightBump[id] = maxInt64(0, b-steps)
			x.tightTick[id] += steps * d
		}
	}
	if _, ok := x.tightLastP[id]; ok && o.Tick-x.tightMiss[id] > int64(s.p.TightMissTicks)+d {
		delete(x.tightLastP, id)
		delete(x.tightDec, id)
	}
}

// avoidReset (card #163, TightFix): the doubling count of a drill's avoidance returns to zero TightMissTicks ticks
// after its last spell ended without a new miss there.
func (s *Spice) avoidReset(o *core.Obs, id int64) {
	if s.sx.avoidN[id] > 0 && o.Tick >= s.avoid[id]+int64(s.p.TightMissTicks) {
		s.sx.avoidN[id] = 0
	}
}

// tightQty: the next tranche of qty units on a tight drill: qty split into equal parts of at most TightTrancheQty.
func (s *Spice) tightQty(qty int) int {
	n := (qty + s.p.TightTrancheQty - 1) / s.p.TightTrancheQty
	if n <= 1 {
		return qty
	}
	return (qty + n - 1) / n
}

// offer for a drill this tick (before the profitability cap). It also leaves, for this tick, the offer
// without the learned premium (x.offBase) and what set each (x.offSrc, telemetry).
//
// Card #95: the tick-0 premium has its own cap (Tick0Premium, never above the clearing drill); MaxPremium bounds
// the other premiums. Same offers as before whenever Tick0Premium <= MaxPremium (the defaults: 2 <= 6).
func (s *Spice) offer(o *core.Obs, sp *core.Supplier, pc int64) int64 {
	x := &s.sx
	if s.p.PremEvidence {
		if x.bump[sp.ID] > 0 && o.Tick-x.missTick[sp.ID] >= int64(s.p.PremDecayTicks) {
			x.bump[sp.ID] = 0 // no miss here for PremDecayTicks: the crowd that queued us is gone
			x.avoidN[sp.ID] = 0
		}
	} else if b := x.bump[sp.ID]; b > 0 && o.Tick-x.bumpTick[sp.ID] >= int64(s.p.PremDecayTicks) {
		x.bump[sp.ID], x.bumpTick[sp.ID] = b-1, o.Tick
		if x.bump[sp.ID] == 0 {
			x.avoidN[sp.ID] = 0
		}
	}
	prem, src := s.p.UncontestedPremium, "unc"
	up := func(v int64, why string) {
		if v > prem {
			prem, src = v, why
		}
	}
	free := s.freeCancel()
	if sp.Price <= pc {
		up(s.offerPrem(), "offer")
		if !free && sp.Price < pc && sp.Capacity > 0 && float64(sp.Used) >= s.p.BusyUtil*float64(sp.Capacity) {
			// A busy contested drill: the crowd there offers +1/+2.
			up(minInt64(s.busyPrem(), pc-sp.Price), "busy")
		}
	}
	var t0 int64
	if sp.Price < pc && o.Tick == 0 {
		// Everyone signs at tick 0: outbid the +0/+1/+2 crowd, but never pay more than the clearing drill.
		t0 = minInt64(s.p.Tick0Premium, pc-sp.Price)
	}
	if !free && s.p.QueuedVisibility && s.queuedAhead(sp) > 0 {
		// The game shows demand queued here: the drill is busy whatever the clearing price says.
		up(s.busyPrem(), "queued")
	}
	base, baseSrc := prem, src
	if !free {
		up(x.bump[sp.ID], "bump")
	}
	if mp := s.maxPrem(); prem > mp {
		prem = mp
	}
	if mp := s.maxPrem(); base > mp {
		base = mp
	}
	if t0 > 0 && t0 >= prem {
		prem, src = t0, "t0"
	}
	if t0 > 0 && t0 >= base {
		base, baseSrc = t0, "t0"
	}
	x.offSrc[sp.ID] = [2]string{src, baseSrc}
	x.offBase[sp.ID] = sp.Price + base
	return sp.Price + prem
}

// bumpNeeded (PremEvidence): a contract of q units at this drill needs the learned premium only when it would not
// fit beside the demand that got ahead of us at our last miss here; placed = units we already sign there this call.
func (s *Spice) bumpNeeded(sp *core.Supplier, q, placed int) bool {
	vis := sp.Capacity - sp.Used
	if s.p.QueuedVisibility && sp.Queued > 0 {
		vis -= s.queuedAhead(sp) // card #97 StuckQueueGuard: units proven too big for the free capacity are not ahead
	}
	return q > vis-placed-s.sx.block[sp.ID]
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
	if sup, ok := x.freedTags[c.Tag]; ok && c.Tag != "" {
		x.freedLoss[sup]++ // a freed-slot renewal that queued: someone was waiting for that slot
	}
	var listed int64 = -1
	var capacity int
	for i := range o.Suppliers {
		if o.Suppliers[i].ID == c.SupplierID {
			listed, capacity = o.Suppliers[i].Price, o.Suppliers[i].Capacity
		}
	}
	if listed > 0 && c.Price > listed {
		paid := float64(c.Price-listed) * float64(c.Qty) * float64(c.Duration)
		s.rep["premium_miss"] += paid // card #95 telemetry: the premium did not buy the activation
		if c.EndTick == int64(c.Duration) {
			s.rep["premium_miss_t0"] += paid
		}
	}
	if s.p.PremEvidence {
		// What got ahead of us: more than what was free for this contract, minus its quantity. Unknown (tag lost
		// after a restart): assume the whole drill, i.e. every contract there needs the premium.
		x.missTick[c.SupplierID] = o.Tick
		x.block[c.SupplierID] = capacity
		if f, ok := x.signFree[c.Tag]; ok && c.Tag != "" {
			x.block[c.SupplierID] = maxInt(1, f.free-c.Qty+1)
			delete(x.signFree, c.Tag)
		}
	}
	tagged := false
	if _, ok := x.tightTags[c.Tag]; ok && c.Tag != "" && s.p.TightSupply {
		delete(x.tightTags, c.Tag)
		tagged = true
	}
	if tagged || (s.p.TightSupply && s.p.TightFix) {
		// Card #153: signed on a tight drill: raise its tight premium instead of avoiding it (below the cap).
		// Card #163 (TightFix): any contract at a drill listed below pc, signed as tight or not.
		if s.tightNoteMiss(o, c, listed, tagged) {
			return
		}
	}
	if listed > 0 {
		if prem := c.Price - listed; prem >= x.bump[c.SupplierID] && prem < s.maxPrem() {
			// Step toward the clearing price (bisection): a wide gap to the next tier is worth a big step.
			next := prem + 1
			if half := (prem + s.clearingPrice(o, newIndex(o)) - listed + 1) / 2; half > next {
				next = half
			}
			x.bump[c.SupplierID] = minInt64(next, s.maxPrem())
			s.rep["offer_escalations"]++
		}
	}
	x.bumpTick[c.SupplierID] = o.Tick
	if s.p.TightSupply && s.p.TightFix {
		// Card #163: several of our contracts there missing on one tick (tight tranches, a restart's queue) are one
		// piece of evidence: the spell doubles once.
		if t, ok := x.avoidAt[c.SupplierID]; ok && t == o.Tick {
			return
		}
		x.avoidAt[c.SupplierID] = o.Tick
		s.avoidReset(o, c.SupplierID) // also when no supply call ran since (signs resets it every call)
	}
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

	if x.freedTick != o.Tick {
		x.freedTick = o.Tick
		for k := range x.freedCap {
			delete(x.freedCap, k)
		}
		for k := range x.freedOffer {
			delete(x.freedOffer, k)
		}
	}
	acts := s.penProbeCancel(o)
	cancel := func(c *core.Contract, why string, refund int64) {
		s.cancelSent[c.ID] = true
		s.cancelTries[c.ID]++
		s.cancelPenalty[c.ID] = float64(refund) * float64(s.m.penPct) / math.Max(1, float64(100-s.m.penPct))
		x.cancelWhy[c.ID] = why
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
		case c.Tag == penProbeTag:
			// penProbeCancel's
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
			// Card #56 (N7): every tick it waits is a paid tick it will never deliver. Once the waste exceeds
			// what the cancel costs (penalty x duration ticks of price), a re-sign elsewhere beats any late start.
			if w := o.Tick - submit; s.p.ExactQueueCancel && known && pen < 95 &&
				float64(w) > float64(pen)/100*float64(c.Duration) {
				s.rep["queue_exact"]++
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
		if s.p.FreedSlotRenew {
			// The cancel frees its capacity at once (ContractService): a Sign in the same call can take it.
			x.freedCap[cd.c.SupplierID] += cd.c.Qty
			x.freedOffer[cd.c.SupplierID] = maxInt64(x.freedOffer[cd.c.SupplierID], cd.c.Price)
			if x.renewHold[cd.c.ID] {
				s.rep["freed_renewals"]++
			}
		}
		delete(x.renewHold, cd.c.ID)
	}
	if s.p.ActiveOverflowCancel && known {
		s.overflowCancels(o, ix, plans, pen, cancel) // appends through cancel
	}
	return acts
}

// overflowCancels (card #56): the shelf is (nearly) full and our ACTIVE contracts keep delivering more than
// the store sells: the surplus is destroyed every tick for the rest of their lives. Cancel the smallest
// tranche when the units it would destroy are worth more than its penalty, if the next tick stays covered;
// at most one per store per tick.
func (s *Spice) overflowCancels(o *core.Obs, ix *index, plans map[int64]*plan, pen int,
	cancel func(*core.Contract, string, int64)) {
	x := &s.sx
	for _, id := range ix.owned {
		pl := plans[id]
		if pl == nil || !pl.known || pl.shelf <= 0 || pl.sales <= 0 || x.overflowTick[id] == o.Tick {
			continue
		}
		qHat, _, _ := s.m.demandEst(s.m.track(id), pl)
		if pl.stock < pl.shelf-int(math.Ceil(qHat)) {
			continue
		}
		af := s.activeFlow(o, id, o.Tick+2)
		if float64(af) <= qHat*1.05 {
			continue
		}
		e := float64(af) - qHat
		due := s.dueNext(o, id)
		var best *core.Contract
		for i := range o.Contracts {
			c := &o.Contracts[i]
			if c.StoreID != id || c.Status != core.Active || s.cancelSent[c.ID] || s.cancelTries[c.ID] >= 1 || isProbe(c.Tag) {
				continue
			}
			lastDel := c.EndTick
			if s.p.CancelLast && cancelLastPays(c.Duration, pen) {
				lastDel--
			}
			if lastDel-o.Tick < 4 || pl.stock+due-c.Qty < pl.sales {
				continue
			}
			if math.Min(e, float64(c.Qty)) <= (float64(pen)/100+0.02)*float64(c.Qty) {
				continue
			}
			if best == nil || c.Qty < best.Qty {
				best = c
			}
		}
		if best == nil {
			continue
		}
		refund := core.Refund(best.Price, best.Qty, best.Duration, best.StartTick, best.EndTick, o.Tick, pen)
		if refund <= 0 {
			continue
		}
		x.overflowTick[id] = o.Tick
		cancel(best, "overflow", refund)
	}
}

// activeFlow: units our ACTIVE contracts deliver to a store at tick t.
func (s *Spice) activeFlow(o *core.Obs, store int64, t int64) int {
	n := 0
	for i := range o.Contracts {
		c := &o.Contracts[i]
		if c.StoreID == store && c.Status == core.Active && c.EndTick >= t && !s.cancelSent[c.ID] && !isProbe(c.Tag) {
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
	base      int64     // card #95: the offer without the learned premium
	src       [2]string // what set offer / base (telemetry)
	tight     bool      // card #153: a nearly full drill below the clearing price (TightSupply)
}

// signs: new contracts for the stores whose flow at tick+2 (the first tick a contract signed now can
// deliver) is below what we want.
//
// Card #56 (OverflowSizing): the lasting flow (long contracts) is sized on qLo, a low estimate of what the
// store really sells (realized sales, not the plan: cap harvesting and probes sell less), with no permanent
// margin; the gap to a buffer that always leaves the shelf room for a high tick of deliveries is closed
// symmetrically by short top-ups (a surplus shrinks the lasting flow instead), and no contract is signed
// whose projected shelf trajectory overflows.
func (s *Spice) signs(o *core.Obs, ix *index, plans map[int64]*plan) []core.Action {
	x := &s.sx
	lives := s.liveContracts(o)
	t2 := o.Tick + 2
	total, known := s.endgame(o)
	pen := s.m.penPct
	freedNow := x.freedTick == o.Tick

	pc := s.clearingPrice(o, ix)
	if s.p.PremSwitch {
		s.premSwitch(o, ix, pc) // once: before the first offers
	}
	drills := make([]drill, 0, len(o.Suppliers))
	for i := range o.Suppliers {
		sp := &o.Suppliers[i]
		off := s.offer(o, sp, pc)
		base, src := x.offBase[sp.ID], x.offSrc[sp.ID]
		if s.p.TightSupply && s.p.TightFix {
			s.tightDecay(o, sp)
		}
		tight := s.tight(o, sp, pc)
		if tight {
			// Card #153: the tight premium replaces the learned one (never above pc - 1).
			off = s.tightOffer(o, sp, pc, base)
			base, src = off, [2]string{"tight", "tight"}
		}
		if freedNow && x.freedCap[sp.ID] > 0 {
			if f := x.freedOffer[sp.ID]; f > off {
				off, src[0] = f, "freed" // keep our place on the slot we just freed
			}
			if f := x.freedOffer[sp.ID]; f > base {
				base, src[1] = f, "freed"
			}
		}
		contested := sp.Price < pc || (s.p.QueuedVisibility && s.queuedAhead(sp) > 0)
		drills = append(drills, drill{sp, off, contested, base, src, tight})
	}
	if s.p.TightSupply {
		for tag, t := range x.tightTags {
			if t < o.Tick-5 {
				delete(x.tightTags, tag) // activated (or long settled): no miss will read it
			}
		}
	}
	if s.p.PremEvidence {
		for tag, f := range x.signFree {
			if f.tick < o.Tick-3 {
				delete(x.signFree, tag) // activated (or long settled): no miss will read it
			}
		}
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
	// Card #163 (TightFix): under a short duration cap, tight orders are not split (contract count).
	shortCap := s.p.TightSupply && s.p.TightFix && s.m.maxDur(o) > 0 && s.m.maxDur(o) < s.p.TightMinDur
	if shortCap {
		s.rep["tight_short_cap"] = 1
	}
	alloc := map[int64]int{}
	// usable: the free capacity we may take at a drill: what is visible (less the demand queued ahead of us
	// when the game shows it, plus what our own cancels freed this tick) minus the pebble margin.
	usableOf := func(sp *core.Supplier) int {
		vis := sp.Capacity - sp.Used
		freed := 0
		if freedNow {
			freed = x.freedCap[sp.ID]
		}
		if s.p.QueuedVisibility && sp.Queued > 0 {
			if q := s.queuedAhead(sp); q > 0 || freed > 0 {
				vis -= sp.Queued // capacity we free may fit what was stuck: count the whole queue then
			}
		}
		free := vis + freed - alloc[sp.ID]
		return free - int(math.Ceil(s.p.FreeSlack*float64(maxInt(0, free-freed))))
	}

	type want struct {
		id       int64
		need     int // lasting flow to add, units per tick
		buf      int // buffer top-up (one-off units; per tick over shortDur with OverflowSizing)
		one      int // OverflowSizing, lean shelf: one-off buffer units from a 3-tick contract
		flow     int
		shortDur int
		qLo, s1  float64 // projection: sales assumed, stock after the next tick
		mine     []live  // the store's live contracts (and what this call signs for it)
	}
	var wants []want
	for _, id := range ix.owned {
		pl := plans[id]
		if pl == nil || pl.sales <= 0 {
			continue
		}
		tr := s.m.track(id)
		due1 := 0
		var mine []live
		for i := range lives {
			l := &lives[i]
			if l.store != id {
				continue
			}
			mine = append(mine, *l)
			if l.start >= 0 && l.end > o.Tick {
				due1 += l.qty
			}
		}
		q := float64(pl.sales)
		avail1 := float64(pl.stock + due1) // after the next tick's delivery, before its shopping
		if pl.shelf > 0 && avail1 > float64(pl.shelf) {
			avail1 = float64(pl.shelf)
		}

		// Freed-slot renewal: a contract we cancel at endTick-1 next tick, whose cheap drill is full, is renewed
		// on its own freed capacity then (zero queue) instead of on a dearer drill now; the shelf covers the gap.
		holds, qRenew := map[int64]bool{}, 0
		if s.p.FreedSlotRenew && s.p.CancelLast && s.penKnown() {
			for i := range mine {
				l := &mine[i]
				if l.start < 0 || l.id <= 0 || l.end != o.Tick+2 || l.duration < 3 || !cancelLastPays(l.duration, pen) {
					continue
				}
				if s.freedHold(o, pl, l, drills, usableOf, avail1-q) {
					holds[l.id] = true
					x.renewHold[l.id] = true
					qRenew += l.qty
					s.rep["freed_holds"]++
				}
			}
		}
		flow2 := 0
		for i := range mine {
			l := &mine[i]
			if !l.missed && (s.lastDelivery(l) >= t2 || holds[l.id]) {
				flow2 += l.qty
			}
		}

		var need, buf, one int
		var stockAfter float64
		shortDur := 3
		qLo := q
		if s.p.OverflowSizing {
			qHat, _, _ := s.m.demandEst(tr, pl)
			qLo = qHat
			stockAfter = math.Max(0, avail1-qHat)
			buffer := s.p.BufferTicks*qHat + float64(qRenew)
			if pl.shelf > 0 {
				buffer = math.Min(buffer, math.Max(0, float64(pl.shelf)-qHat-2))
			}
			// No chronic +5% SupplyMargin on long contracts (the short buf contract tops up lean shelves);
			// drain excess above 1*buffer (not 2*buffer, which is unreachable whenever shelf <= 3*q).
			target := qHat - math.Max(0, stockAfter-buffer)/s.p.BufferAdjustTicks
			need = int(math.Ceil(target)) - flow2
			buf = int(math.Ceil(buffer - stockAfter))
			if extra := flow2 + maxInt(need, 0) - int(math.Ceil(qHat)); extra > 0 {
				buf -= extra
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
		} else {
			stockAfter = math.Max(0, avail1-q) // after the next tick's delivery and shopping
			buffer := s.p.BufferTicks * q
			// The lasting flow: expected sales plus a margin, less when the shelf holds far more than the buffer.
			target := q*(1+s.p.SupplyMargin) - math.Max(0, stockAfter-2*buffer)/s.p.BufferAdjustTicks
			need = int(math.Ceil(target)) - flow2
			// The buffer itself comes from one short contract, so it does not become a permanent surplus.
			buf = int(math.Ceil(buffer - stockAfter))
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
			if buf > 0 {
				room -= buf
			}
			if one > room {
				one = room
			}
		}
		if flow2 > 0 || pl.stock > 0 {
			tr.starved = 0
		}
		if need < s.p.MinTranche && flow2 > 0 {
			need = 0
		}
		if need <= 0 && buf <= 0 && one <= 0 {
			continue
		}
		wants = append(wants, want{id, need, buf, one, flow2, shortDur, qLo, math.Max(0, avail1-qLo), mine})
	}
	if len(wants) == 0 {
		return nil
	}

	cash := o.Balance - s.p.CashReserve - s.sx.inflightCost // never count on cash already committed
	// A high measured penalty at the start (or unmeasured penalty with low post-auction cash on tick 0):
	// a queued long contract could trap all working capital and bankrupt us. Keep contracts short and partial
	// until the penalty is known safe or at least one active contract is delivering.
	hasActive := false
	for i := range o.Contracts {
		if o.Contracts[i].Status == core.Active && !isProbe(o.Contracts[i].Tag) {
			hasActive = true
			break
		}
	}
	lowCashT0 := s.p.HighPenGuard && s.p.LowCashT0 && o.Tick == 0 && !s.penKnown() && o.Set.StartingBalance > 0 &&
		o.Balance < o.Set.StartingBalance*30/100
	protect := (s.p.Tick0PenProbe && s.penKnown() && s.m.penPct >= 40 && (o.Tick <= 1 || (s.p.HighPenGuard && !hasActive))) || lowCashT0
	if protect {
		cash = cash * 55 / 100
		s.rep["pen_protect"]++
	}

	var acts []core.Action
	for wi := range wants {
		w := &wants[wi]
		pl := plans[w.id]
		budget := cash / int64(len(wants)-wi)
		signed := 0
		signedT := 0 // card #153: tranches on tight drills (TightMaxTranches), the rest count against MaxTranches
		room := func(tight bool) bool {
			if tight {
				return signedT < s.p.TightMaxTranches
			}
			return signed-signedT < s.p.MaxTranches
		}
		place := func(need, maxDur int) int {
			if protect && (maxDur == 0 || maxDur > shortMax) {
				maxDur = shortMax
			}
			stop := false
			for di := 0; di < len(drills) && need > 0 && (room(false) || (s.p.TightSupply && room(true))) && !stop; di++ {
				dr := &drills[di]
				sup := dr.sp
				if !room(dr.tight) {
					continue
				}
				if s.avoid[sup.ID] > o.Tick {
					if sup.Price < pc {
						s.rep["cheap_skip_avoid"]++
					}
					continue
				}
				// Pebble defence: leave a margin of the visible free capacity.
				usable := usableOf(sup)
				qty := need
				if qty > usable {
					qty = usable
				}
				if qty < 1 || (qty < s.p.MinTranche && qty < need) {
					if sup.Price < pc {
						s.rep["cheap_skip_full"]++
					}
					continue
				}
				if sup.Price < pc && qty < need {
					s.rep["cheap_partial"]++
				}
				d := s.m.planDur(o)
				if maxDur > 0 && d > maxDur {
					d = maxDur
				}
				offer := dr.offer
				mo := s.maxOffer(pl, d)
				if offer > mo {
					offer = mo
				}
				if offer < sup.Price {
					continue // not profitable at this drill
				}
				for qty > 0 && room(dr.tight) && budget > 0 {
					q := qty
					if dr.tight && !shortCap {
						q = s.tightQty(qty) // card #153: small equal tranches fit a fragmented free capacity
					} else if q > s.p.TrancheQty+s.p.TrancheQty/2 {
						q = s.p.TrancheQty
					}
					off, src := offer, dr.src[0]
					if s.p.PremEvidence && dr.base < dr.offer && !s.bumpNeeded(sup, q, alloc[sup.ID]) {
						// Card #95: it fits beside the crowd that queued us here: no learned premium.
						off, src = minInt64(dr.base, mo), dr.src[1]
					}
					a, cost, ok := s.contract(o, sup, w.id, q, off, budget, pl, total, known, maxDur)
					if !ok {
						break
					}
					if s.p.OverflowSizing && pl.shelf > 0 {
						// Hard room cap: the shelf trajectory with this contract must not overflow.
						if allowed := s.roomQty(o, pl.shelf, w.s1, w.qLo, w.mine, a.Qty, a.Dur); allowed < a.Qty {
							s.rep["overflow_trims"]++
							stop = true
							if allowed < 1 || (allowed < s.p.MinTranche && allowed < need) {
								break
							}
							if a, cost, ok = s.contract(o, sup, w.id, allowed, off, budget, pl, total, known, maxDur); !ok {
								break
							}
						}
					}
					if freedNow && x.freedCap[sup.ID] > 0 {
						x.freedTags[a.Tag] = sup.ID
					}
					x.premTag[a.Tag] = src
					if s.p.PremEvidence {
						x.signFree[a.Tag] = freeAt{sup.Capacity - sup.Used - alloc[sup.ID], o.Tick}
					}
					if dr.tight {
						x.tightTags[a.Tag] = o.Tick
						signedT++
						s.rep["tight_signs"]++
					}
					acts = append(acts, a)
					w.mine = append(w.mine, live{0, sup.ID, w.id, a.Qty, a.Price, a.Dur, -1, o.Tick + int64(a.Dur), false})
					alloc[sup.ID] += a.Qty
					budget -= cost
					cash -= cost
					need -= a.Qty
					qty -= a.Qty
					signed++
					if a.Qty < q || stop {
						break // the budget (or the shelf) ran out
					}
				}
			}
			return need
		}
		need := place(w.need, 0)
		if w.buf > 0 {
			if s.p.OverflowSizing {
				place(w.buf, w.shortDur)
			} else {
				place(w.buf, 3)
			}
		}
		if w.one > 0 {
			place(w.one, 3)
		}
		tr := s.m.track(w.id)
		if signed == 0 && w.flow == 0 && pl.stock == 0 {
			// No drill shows room. After a few empty ticks, queue at the biggest drill with a better offer.
			if tr.starvedTick != o.Tick {
				tr.starved, tr.starvedTick = tr.starved+1, o.Tick
			}
			if need <= 0 {
				need = maxInt(w.buf, w.one)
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
				blindDur := 0
				if protect {
					blindDur = shortMax
				}
				if offer >= big.Price {
					if a, cost, ok := s.contract(o, big, w.id, need, offer, budget, pl, total, known, blindDur); ok {
						x.premTag[a.Tag] = "blind"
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

// shortMax is the longest "short" contract (top-ups; tick-0 protection at a high penalty).
const shortMax = 8

// endgame is the game length contracts are cut to, and whether there is one. With the length hidden,
// SoftEndgame takes the length the duration cap implies (cap / 10 %) until the game outlives it.
func (s *Spice) endgame(o *core.Obs) (int, bool) {
	t, known := s.m.totalTicks(o)
	if known || !s.p.SoftEndgame {
		return t, known
	}
	if d := s.m.maxDur(o); d > 0 {
		if est := int(math.Round(float64(d) / core.DefMaxDurFraction)); int(o.Tick) < est {
			return est, true
		}
	}
	return t, false
}

// freedHold decides, at endTick-2 of an ACTIVE contract we cancel at endTick-1, whether to renew it on the
// capacity that cancel frees instead of signing a replacement now. after = stock after the next tick.
func (s *Spice) freedHold(o *core.Obs, pl *plan, l *live, drills []drill, usableOf func(*core.Supplier) int, after float64) bool {
	if pl.shelf > 0 && after < float64(pl.sales) {
		return false // the shelf cannot cover the one-tick gap
	}
	var supA *core.Supplier
	bestB := int64(-1)
	for i := range drills {
		sp := drills[i].sp
		if sp.ID == l.supplier {
			supA = sp
		}
		if s.avoid[sp.ID] > o.Tick || usableOf(sp) < l.qty {
			continue
		}
		if sp.Price <= l.price {
			return false // an equally cheap drill has room: overlap-renew as usual
		}
		if bestB < 0 || drills[i].offer < bestB {
			bestB = drills[i].offer
		}
	}
	if supA == nil {
		return false
	}
	a := float64(l.price)
	margin := math.Max(0, float64(pl.price)-a)
	d := math.Max(1, float64(s.m.planDur(o)))
	risk := s.pLose(supA) * (float64(s.m.penPct)/100*a + margin/d)
	return bestB < 0 || (float64(bestB)-a)*1.02 > risk
}

// pLose: the chance that a freed slot goes to someone queued at that drill (prior, then what we saw).
func (s *Spice) pLose(sp *core.Supplier) float64 {
	x := &s.sx
	p := (s.p.FreedSlotPLose*4 + float64(x.freedLoss[sp.ID])) / (4 + float64(x.freedSigned[sp.ID]))
	if s.p.QueuedVisibility && sp.Queued > 0 {
		// The freed slot is what a stuck contract may fit: StuckQueueGuard does not apply here.
		p = math.Max(p, 0.9)
	}
	return math.Min(1, p)
}

// delivers: the live contract delivers at tick t (ACTIVE from the next tick, a fresh Sign from submit+2,
// until its last delivery; a missed queued contract is an option, not supply).
func (s *Spice) delivers(o *core.Obs, l *live, t int64) bool {
	if l.missed {
		return false
	}
	first := o.Tick + 1
	if l.start < 0 {
		first = l.end - int64(l.duration) + 2
	}
	return t >= first && t <= s.lastDelivery(l)
}

// roomQty: the largest quantity up to qty of a contract of dur ticks signed now that does not add to the
// projected overflow of the shelf over the next ticks (deliveries land before the shopping, sales qLo).
func (s *Spice) roomQty(o *core.Obs, shelf int, s1, qLo float64, ls []live, qty, dur int) int {
	cand := live{start: -1, end: o.Tick + int64(dur), duration: dur}
	lastC := s.lastDelivery(&cand)
	horizon := minInt64(o.Tick+int64(dur), o.Tick+15)
	if horizon < o.Tick+2 || qty < 1 {
		return qty
	}
	h := float64(shelf)
	base := make([]float64, 0, horizon-o.Tick)
	for t := o.Tick + 2; t <= horizon; t++ {
		d := 0.0
		for i := range ls {
			if s.delivers(o, &ls[i], t) {
				d += float64(ls[i].qty)
			}
		}
		base = append(base, d)
	}
	over := func(x int) float64 {
		st, sum := s1, 0.0
		for i, d := range base {
			if o.Tick+2+int64(i) <= lastC {
				d += float64(x)
			}
			if v := st + d - h; v > 0 {
				sum += v
			}
			st = math.Max(0, math.Min(h, st+d)-qLo)
		}
		return sum
	}
	b0 := over(0)
	if over(qty) <= b0+1e-9 {
		return qty
	}
	lo, hi := 0, qty
	for hi-lo > 1 {
		mid := (lo + hi) / 2
		if over(mid) <= b0+1e-9 {
			lo = mid
		} else {
			hi = mid
		}
	}
	return lo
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

// queuedAhead is the queued demand at a drill that can take its free capacity before our contracts: what the
// game shows, less (StuckQueueGuard) contracts that demonstrably do not fit it (card #97, see stuckDrills).
func (s *Spice) queuedAhead(sp *core.Supplier) int {
	if !s.p.StuckQueueGuard || sp.Queued <= 0 || !s.sx.stuck[sp.ID] {
		return sp.Queued
	}
	return 0
}

// stuckDrills (StuckQueueGuard, once per tick): a drill whose queued total is unchanged since the previous
// tick, whose ACTIVE load did not grow (nothing activated) although capacity was free then, and whose free
// capacity did not grow either, holds only contracts larger than that free capacity: the queue skips a
// contract that does not fit whole (SimulationEngine.processSupplierQueue), so they cannot take it from us.
func (s *Spice) stuckDrills(o *core.Obs) {
	x := &s.sx
	if !s.p.StuckQueueGuard || !s.p.QueuedVisibility {
		return
	}
	if x.stuck == nil {
		x.stuck, x.prevQueued, x.prevUsed, x.prevFree = map[int64]bool{}, map[int64]int{}, map[int64]int{}, map[int64]int{}
	}
	consecutive := x.stuckInit && o.Tick == x.stuckTick+1
	for i := range o.Suppliers {
		sp := &o.Suppliers[i]
		free := sp.Capacity - sp.Used
		pq, seen := x.prevQueued[sp.ID]
		was := x.stuck[sp.ID]
		x.stuck[sp.ID] = consecutive && seen && sp.Queued > 0 && sp.Queued == pq && sp.Used <= x.prevUsed[sp.ID] &&
			x.prevFree[sp.ID] > 0 && free <= x.prevFree[sp.ID]
		if x.stuck[sp.ID] {
			s.rep["stuck_queue_ticks"]++
			if !was {
				s.rep["stuck_queue_units"] += float64(sp.Queued)
			}
		}
		x.prevQueued[sp.ID], x.prevUsed[sp.ID], x.prevFree[sp.ID] = sp.Queued, sp.Used, free
	}
	x.stuckTick, x.stuckInit = o.Tick, true
}
