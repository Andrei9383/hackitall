package vortex

import (
	"fmt"
	"math"
	"sort"

	"hackitall/bot/internal/core"
)

const (
	probeDur    = 1_000_000
	probeTag    = "probe"
	penProbeTag = "penprobe"
)

func isProbe(tag string) bool { return tag == probeTag || tag == penProbeTag }

type probeState struct {
	pending  bool
	attempts int
	tick     int64
}

type cancelInfo struct {
	price      int64
	qty, dur   int
	start, end int64
	tick       int64
}

type calWindow struct {
	valid    bool
	tick     int64
	bal, rev int64
	signCost int64
	cancels  []cancelInfo
}

type penProbe struct {
	sent, done bool
	cancelTick int64
	cancelID   int64
	direct     bool
	bal, rev   int64
	revOK      bool
	info       cancelInfo
}

type supplyX struct {
	inflight     int
	inflightCost int64
	lastSend     int64

	win        calWindow
	pendCancel map[int64]cancelInfo
	penLo      int
	penHi      int
	penSamples int
	probeTick  int64
	calSeen    int64

	bump         map[int64]int64
	bumpTick     map[int64]int64
	avoidN       map[int64]int
	missSeen     map[int64]bool
	queueCancels map[int64][]int64
	overflowTick map[int64]int64

	pp penProbe

	swDone, swOn bool

	// Fixed tight-drill micro-tranche state (no exponential lockout bug!)
	tightBump  map[int64]int64
	tightTick  map[int64]int64
	tightMiss  map[int64]int64
	tightTags  map[string]int64
	missAvoid  map[int64]int64 // per-tick dedup so 5 micro-tranche misses in 1 tick only count as 1 avoid step!
	tightDec   map[int64]int   // card #174 TightAdaptiveDecay: per-drill adaptive decay period
	tightLastP map[int64]int64 // card #174 TightAdaptiveDecay: last missed offer on this drill

	// Card #174 FreedSlot: capacity and offer freed by our own Active cancels this tick
	freedTick  int64
	freedCap   map[int64]int
	freedOffer map[int64]int64
}

func (x *supplyX) init() {
	if x.pendCancel != nil {
		return
	}
	x.pendCancel = map[int64]cancelInfo{}
	x.penLo, x.penHi = 0, 100
	x.probeTick = -1
	x.bump, x.bumpTick, x.avoidN = map[int64]int64{}, map[int64]int64{}, map[int64]int{}
	x.missSeen = map[int64]bool{}
	x.queueCancels = map[int64][]int64{}
	x.overflowTick = map[int64]int64{}
	x.pp.cancelTick = -1
	x.tightBump, x.tightTick, x.tightMiss, x.tightTags = map[int64]int64{}, map[int64]int64{}, map[int64]int64{}, map[string]int64{}
	x.missAvoid = map[int64]int64{}
	x.tightDec, x.tightLastP = map[int64]int{}, map[int64]int64{}
	x.freedTick = -1
	x.freedCap, x.freedOffer = map[int64]int{}, map[int64]int64{}
}

type live struct {
	id       int64
	supplier int64
	store    int64
	qty      int
	price    int64
	duration int
	start    int64
	end      int64
	missed   bool
}

func (v *Vortex) lastDelivery(l *live) int64 {
	if v.p.CancelLast && cancelLastPays(l.duration, v.m.penPct) {
		return l.end - 1
	}
	return l.end
}

func (v *Vortex) dueNext(o *core.Obs, store int64) int {
	n := 0
	for i := range o.Contracts {
		c := &o.Contracts[i]
		if c.StoreID == store && c.Status == core.Active && c.EndTick > o.Tick && !v.cancelSent[c.ID] && !isProbe(c.Tag) {
			n += c.Qty
		}
	}
	return n
}

// incoming reports whether any units are still to arrive at the store: an active or queued contract (not being
// cancelled) or a contract signed this tick (card #175).
func (v *Vortex) incoming(o *core.Obs, store int64) bool {
	for i := range o.Contracts {
		c := &o.Contracts[i]
		if c.StoreID == store && (c.Status == core.Active || c.Status == core.Queued) && c.EndTick > o.Tick &&
			!v.cancelSent[c.ID] && !isProbe(c.Tag) {
			return true
		}
	}
	for i := range v.sent {
		if a := &v.sent[i]; a.Kind == core.Sign && a.Store == store && !isProbe(a.Tag) {
			return true
		}
	}
	return false
}

func (v *Vortex) dueAfter(o *core.Obs, store int64) int {
	n := 0
	t2 := o.Tick + 2
	for i := range o.Contracts {
		c := &o.Contracts[i]
		if c.StoreID != store || c.Status != core.Active || v.cancelSent[c.ID] || isProbe(c.Tag) {
			continue
		}
		last := c.EndTick
		if v.p.CancelLast && c.Duration >= 3 {
			last--
		}
		if last >= t2 {
			n += c.Qty
		}
	}
	for i := range v.sent {
		if a := &v.sent[i]; a.Kind == core.Sign && a.Store == store && a.Dur >= 2 && !isProbe(a.Tag) {
			n += a.Qty
		}
	}
	return n
}

func (v *Vortex) dueThird(o *core.Obs, store int64) int {
	n := 0
	t3 := o.Tick + 3
	last := func(end int64, dur int) int64 {
		if v.p.CancelLast && dur >= 3 {
			return end - 1
		}
		return end
	}
	for i := range o.Contracts {
		c := &o.Contracts[i]
		if c.StoreID != store || c.Status != core.Active || v.cancelSent[c.ID] || isProbe(c.Tag) {
			continue
		}
		if last(c.EndTick, c.Duration) >= t3 {
			n += c.Qty
		}
	}
	for i := range v.sent {
		if a := &v.sent[i]; a.Kind == core.Sign && a.Store == store && !isProbe(a.Tag) &&
			last(o.Tick+int64(a.Dur), a.Dur) >= t3 {
			n += a.Qty
		}
	}
	return n
}

func (v *Vortex) liveContracts(o *core.Obs) []live {
	var out []live
	seen := map[string]bool{}
	for i := range o.Contracts {
		c := &o.Contracts[i]
		if c.Tag != "" {
			seen[c.Tag] = true
		}
		if v.cancelSent[c.ID] || isProbe(c.Tag) {
			continue
		}
		start := c.StartTick
		if c.Status != core.Active {
			start = -1
		}
		missed := start < 0 && o.Tick > c.EndTick-int64(c.Duration)
		out = append(out, live{c.ID, c.SupplierID, c.StoreID, c.Qty, c.Price, c.Duration, start, c.EndTick, missed})
	}
	for _, a := range v.sent {
		if seen[a.Tag] || isProbe(a.Tag) {
			continue
		}
		out = append(out, live{0, a.Supplier, a.Store, a.Qty, a.Price, a.Dur, -1, o.Tick + int64(a.Dur), false})
	}
	return out
}

func (v *Vortex) supply(o *core.Obs, ix *index, plans map[int64]*plan) []core.Action {
	if len(o.Suppliers) == 0 || len(ix.owned) == 0 {
		return nil
	}
	v.sx.init()
	v.calTick(o)
	v.supplyRuns++
	if v.supplyRuns > 4 {
		v.supplyDone = true
		return nil
	}
	v.redo = false

	var pre []core.Action
	if a, ok := v.penProbeSign(o, ix); ok {
		pre = []core.Action{a}
		v.noteSent(o, pre)
	}
	if v.m.maxDur(o) == 0 {
		if v.probe.pending {
			return pre
		}
		if v.probe.attempts < 3 && (v.probe.attempts == 0 || v.probe.tick != o.Tick) {
			sup := cheapest(o)
			v.probe = probeState{pending: true, attempts: v.probe.attempts + 1, tick: o.Tick}
			acts := []core.Action{{Kind: core.Sign, Supplier: sup.ID, Store: ix.owned[0], Qty: 1,
				Price: sup.Price, Dur: probeDur, Tag: probeTag}}
			v.noteSent(o, acts)
			return append(pre, acts...)
		}
	}
	v.supplyDone = true

	var acts []core.Action
	acts = append(acts, v.cancels(o, ix, plans)...)
	acts = append(acts, v.signs(o, ix, plans)...)
	v.noteSent(o, acts)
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

func (v *Vortex) penProbeSign(o *core.Obs, ix *index) (core.Action, bool) {
	x := &v.sx
	if x.pp.sent || x.penSamples > 0 || o.Tick > 1 || o.Balance <= 3500 || len(ix.owned) == 0 {
		return core.Action{}, false
	}
	x.pp.sent = true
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
	return core.Action{Kind: core.Sign, Supplier: sup.ID, Store: ix.owned[0], Qty: qty, Price: sup.Price, Dur: 2, Tag: penProbeTag}, true
}

func (v *Vortex) penProbeCancel(o *core.Obs) []core.Action {
	x := &v.sx
	x.init()
	if !x.pp.sent || x.pp.done || x.pp.cancelTick >= 0 {
		return nil
	}
	for i := range o.Contracts {
		c := &o.Contracts[i]
		if c.Tag != penProbeTag || c.ID <= 0 || v.cancelSent[c.ID] || v.cancelTries[c.ID] >= 1 {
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
			x.probeTick = o.Tick
		}
		v.cancelSent[c.ID] = true
		v.cancelTries[c.ID]++
		return []core.Action{{Kind: core.Cancel, Contract: c.ID, Tag: "penprobe"}}
	}
	return nil
}

func (v *Vortex) penProbeResult(o *core.Obs, r core.Result) {
	x := &v.sx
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
		v.calibrate((o.Balance-pp.bal)-(rev-pp.rev), []cancelInfo{pp.info})
	}
}

func (v *Vortex) noteSent(o *core.Obs, acts []core.Action) {
	x := &v.sx
	for _, a := range acts {
		switch a.Kind {
		case core.Sign:
			x.inflight++
			x.lastSend = o.Tick
			if a.Tag != probeTag {
				x.inflightCost += a.Price * int64(a.Qty) * int64(a.Dur)
			}
			x.pp.direct = false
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

func (v *Vortex) supplyResult(r core.Result) {
	x := &v.sx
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

func (v *Vortex) calTick(o *core.Obs) {
	x := &v.sx
	if o.Why != core.WhyTick || x.calSeen == o.Tick+1 {
		return
	}
	x.calSeen = o.Tick + 1
	if x.inflight > 0 && o.Tick-x.lastSend >= 3 {
		x.inflight, x.inflightCost = 0, 0
	}
	if x.probeTick >= 0 && o.Tick-x.probeTick > 4 {
		x.probeTick = -1
	}
	rev, ok := myRevenue(o)
	w := &x.win
	if w.valid && ok && o.Tick == w.tick+1 && x.inflight == 0 && len(w.cancels) > 0 {
		v.calibrate((o.Balance-w.bal)-(rev-w.rev)+w.signCost, w.cancels)
	}
	*w = calWindow{valid: ok && x.inflight == 0, tick: o.Tick, bal: o.Balance, rev: rev}
}

func penMatches(refunds int64, cs []cancelInfo, shift int64) (lo, hi int) {
	lo, hi = -1, -1
	for _, c := range cs {
		if shift > 0 && c.tick+shift >= c.end {
			return
		}
	}
	tol := int64(len(cs))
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

func (v *Vortex) calibrate(refunds int64, cs []cancelInfo) {
	x := &v.sx
	lo, hi := penMatches(refunds, cs, 0)
	if lo < 0 {
		return
	}
	if lo2, hi2 := penMatches(refunds, cs, 1); lo2 >= 0 && (hi2 < lo || lo2 > hi) {
		return
	}
	if lo > x.penHi || hi < x.penLo {
		x.penLo, x.penHi = lo, hi
	} else {
		x.penLo, x.penHi = maxInt(lo, x.penLo), minInt(hi, x.penHi)
	}
	x.penSamples++
	x.probeTick = -1
	v.m.penPct = (x.penLo + x.penHi) / 2
}

func (v *Vortex) penKnown() bool {
	return v.sx.penSamples > 0 && v.sx.penHi-v.sx.penLo <= 10
}

func (v *Vortex) freeCancel() bool {
	return v.penKnown() && v.sx.penHi <= v.p.FreeCancelPct
}

func (v *Vortex) penDecide() (int, bool) {
	if v.penKnown() {
		return v.m.penPct, true
	}
	return v.p.PenaltyPrior, false
}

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

func (v *Vortex) clearingPrice(o *core.Obs, ix *index) int64 {
	demand := float64(servedPop(o, ix)) * v.m.dpc * v.p.RoomDemandFrac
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

func (v *Vortex) premSwitch(o *core.Obs, ix *index, pc int64) {
	x := &v.sx
	if x.swDone || len(o.Suppliers) == 0 {
		return
	}
	x.swDone = true
	capTot := 0
	for i := range o.Suppliers {
		capTot += o.Suppliers[i].Capacity
	}
	r := v.m.reservation(ix)
	if r <= 0 {
		return
	}
	dMono := float64(servedPop(o, ix)) * v.m.dpc * math.Max(0, r-float64(pc)) / (2 * r)
	scarce := float64(capTot) < dMono
	sliver := float64(pc-ix.minPrice) > r-float64(pc)
	x.swOn = scarce || sliver
}

func (v *Vortex) maxPrem() int64 {
	if v.sx.swOn {
		return v.p.ScarceMaxPrem
	}
	return v.p.MaxPremium
}

func (v *Vortex) isTight(o *core.Obs, sp *core.Supplier, pc int64) bool {
	if !v.p.TightSupply || v.sx.swOn || sp.Price >= pc || sp.Capacity <= 0 {
		return false
	}
	if float64(sp.Used) >= v.p.TightUtil*float64(sp.Capacity) {
		return true
	}
	t, ok := v.sx.tightMiss[sp.ID]
	return ok && o.Tick-t <= 8
}

func (v *Vortex) tightPeriod(id int64) int64 {
	d := int64(v.p.TightDecayTicks)
	if d < 1 {
		d = 2
	}
	if v.p.TightAdaptiveDecay > v.p.TightDecayTicks {
		if ad := int64(v.sx.tightDec[id]); ad > d {
			return ad
		}
	}
	return d
}

func (v *Vortex) tightDecayAll(o *core.Obs, sp *core.Supplier) {
	x := &v.sx
	id := sp.ID
	if x.avoidN[id] > 0 && o.Tick >= v.avoid[id]+10 {
		x.avoidN[id] = 0
	}
	d := v.tightPeriod(id)
	if b := x.tightBump[id]; b > 0 {
		if steps := (o.Tick - x.tightTick[id]) / d; steps > 0 {
			x.tightBump[id] = maxInt64(0, b-steps)
			x.tightTick[id] += steps * d
		}
	}
	if v.p.TightAdaptiveDecay > v.p.TightDecayTicks {
		if _, ok := x.tightLastP[id]; ok && o.Tick-x.tightMiss[id] > 10+d {
			delete(x.tightLastP, id)
			delete(x.tightDec, id)
		}
	}
}

func (v *Vortex) tightOffer(o *core.Obs, sp *core.Supplier, pc, base int64) int64 {
	x := &v.sx
	off := sp.Price + x.tightBump[sp.ID]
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

func (v *Vortex) tightQty(qty int) int {
	if v.p.TightTrancheQty <= 0 {
		return qty
	}
	n := (qty + v.p.TightTrancheQty - 1) / v.p.TightTrancheQty
	if n <= 1 {
		return qty
	}
	return (qty + n - 1) / n
}

func (v *Vortex) offer(o *core.Obs, sp *core.Supplier, pc int64) int64 {
	x := &v.sx
	if b := x.bump[sp.ID]; b > 0 && o.Tick-x.bumpTick[sp.ID] >= 10 {
		x.bump[sp.ID], x.bumpTick[sp.ID] = b-1, o.Tick
		if x.bump[sp.ID] == 0 {
			x.avoidN[sp.ID] = 0
		}
	}
	var prem int64
	free := v.freeCancel()
	if v.sx.swOn && sp.Price <= pc {
		if v.p.ScarceOfferPrem > prem {
			prem = v.p.ScarceOfferPrem
		}
		if !free && sp.Price < pc && sp.Capacity > 0 && float64(sp.Used) >= 0.6*float64(sp.Capacity) {
			bp := minInt64(v.p.ScarceBusyPrem, pc-sp.Price)
			if bp > prem {
				prem = bp
			}
		}
	}
	if !free && x.bump[sp.ID] > prem {
		prem = x.bump[sp.ID]
	}
	if mp := v.maxPrem(); prem > mp {
		prem = mp
	}
	if sp.Price < pc && o.Tick == 0 {
		t0Cap := v.p.Tick0Premium
		if v.p.SmartBoot && o.Balance < 10000 && t0Cap > 2 {
			t0Cap = 2
		}
		t0 := minInt64(t0Cap, pc-sp.Price)
		if t0 > prem {
			prem = t0
		}
	}
	return sp.Price + prem
}

func (v *Vortex) noteMiss(o *core.Obs, c *core.Contract) {
	x := &v.sx
	if x.missSeen[c.ID] {
		return
	}
	x.missSeen[c.ID] = true
	var listed int64 = -1
	for i := range o.Suppliers {
		if o.Suppliers[i].ID == c.SupplierID {
			listed = o.Suppliers[i].Price
			break
		}
	}
	if v.p.TightSupply && !x.swOn && listed > 0 {
		tagged := false
		if c.Tag != "" {
			if _, ok := x.tightTags[c.Tag]; ok {
				tagged = true
				delete(x.tightTags, c.Tag)
			}
		}
		pc := v.clearingPrice(o, newIndex(o))
		if tagged || listed < pc {
			x.tightMiss[c.SupplierID] = o.Tick
			if c.Price < pc-1 {
				if v.p.TightAdaptiveDecay > v.p.TightDecayTicks {
					if lp, ok := x.tightLastP[c.SupplierID]; ok && lp == c.Price {
						nextDec := int(minInt64(2*v.tightPeriod(c.SupplierID), int64(v.p.TightAdaptiveDecay)))
						x.tightDec[c.SupplierID] = nextDec
					}
					x.tightLastP[c.SupplierID] = c.Price
				}
				next := minInt64(c.Price-listed+1, pc-1-listed)
				if next > x.tightBump[c.SupplierID] {
					x.tightBump[c.SupplierID] = next
				}
				x.tightTick[c.SupplierID] = o.Tick
				return // stay on the tight cheap drill at higher offer without avoiding!
			}
		}
	}
	if listed > 0 {
		if prem := c.Price - listed; prem >= x.bump[c.SupplierID] && prem < v.maxPrem() {
			next := prem + 1
			if half := (prem + v.clearingPrice(o, newIndex(o)) - listed + 1) / 2; half > next {
				next = half
			}
			x.bump[c.SupplierID] = minInt64(next, v.maxPrem())
		}
	}
	x.bumpTick[c.SupplierID] = o.Tick
	// Fixed per-tick dedup + hard cap on avoid duration (fixes spice's 48-tick lockout bug!)
	if x.missAvoid[c.SupplierID] == o.Tick {
		return
	}
	x.missAvoid[c.SupplierID] = o.Tick
	n := x.avoidN[c.SupplierID]
	if n > 2 {
		n = 2
	}
	dur := int64(v.p.AvoidTicks) << n
	if dur > int64(v.p.MaxAvoidTicks) {
		dur = int64(v.p.MaxAvoidTicks)
	}
	v.avoid[c.SupplierID] = o.Tick + dur
	x.avoidN[c.SupplierID]++
}

func (v *Vortex) activeFlow(o *core.Obs, store, t int64) int {
	n := 0
	for i := range o.Contracts {
		c := &o.Contracts[i]
		if c.StoreID == store && c.Status == core.Active && c.EndTick >= t && !v.cancelSent[c.ID] && !isProbe(c.Tag) {
			n += c.Qty
		}
	}
	return n
}

func (v *Vortex) queueCancelOK(store, tick int64) bool {
	n := 0
	for _, t := range v.sx.queueCancels[store] {
		if tick-t < 10 {
			n++
		}
	}
	return n < 2
}

func (v *Vortex) cancels(o *core.Obs, ix *index, plans map[int64]*plan) []core.Action {
	x := &v.sx
	pen, known := v.penDecide()
	total, knownT := v.m.totalTicks(o)
	repCost := v.m.unitCost(ix)
	cash := o.Balance - v.p.CashReserve - x.inflightCost

	if v.p.FreedSlot {
		x.freedTick = o.Tick
		for k := range x.freedCap {
			delete(x.freedCap, k)
		}
		for k := range x.freedOffer {
			delete(x.freedOffer, k)
		}
	}
	acts := v.penProbeCancel(o)
	cancel := func(c *core.Contract, why string, refund int64) {
		v.cancelSent[c.ID] = true
		v.cancelTries[c.ID]++
		v.cancelPenalty[c.ID] = float64(refund) * float64(v.m.penPct) / math.Max(1, float64(100-v.m.penPct))
		v.rep["cancel_"+why]++
		if v.p.FreedSlot && c.Status == core.Active {
			x.freedCap[c.SupplierID] += c.Qty
			if c.Price > x.freedOffer[c.SupplierID] {
				x.freedOffer[c.SupplierID] = c.Price
			}
		}
		acts = append(acts, core.Action{Kind: core.Cancel, Contract: c.ID, Tag: why})
	}
	type cand struct {
		c      *core.Contract
		refund int64
	}
	var last []cand
	for i := range o.Contracts {
		c := &o.Contracts[i]
		if v.cancelSent[c.ID] || v.cancelTries[c.ID] >= 1 {
			continue
		}
		switch {
		case c.Tag == penProbeTag:
		case c.Tag == probeTag:
			cancel(c, "probe", 0)
		case c.Status == core.Queued:
			submit := c.EndTick - int64(c.Duration)
			if o.Tick <= submit {
				continue
			}
			v.noteMiss(o, c)
			refund := core.Refund(c.Price, c.Qty, c.Duration, -1, c.EndTick, o.Tick, pen)
			if refund <= 0 || (x.penSamples > 0 && x.penLo >= 100) {
				continue
			}
			if o.Tick >= c.EndTick-2 || v.freeCancel() {
				cancel(c, "queued", refund)
				continue
			}
			pl := plans[c.StoreID]
			if pl != nil && pl.known && pl.stock < pl.sales && v.activeFlow(o, c.StoreID, o.Tick+2) < pl.sales &&
				cash < int64(pl.sales)*c.Price*3 && v.queueCancelOK(c.StoreID, o.Tick) {
				x.queueCancels[c.StoreID] = append(x.queueCancels[c.StoreID], o.Tick)
				cancel(c, "cash", refund)
				cash += refund
			}
		case c.Status == core.Active && v.p.CancelLast && c.Duration >= 3 && o.Tick == c.EndTick-1:
			pl := plans[c.StoreID]
			if pl == nil || !pl.known {
				continue
			}
			due := v.dueNext(o, c.StoreID)
			if pl.stock+due-c.Qty < pl.sales {
				continue
			}
			without := pl.stock + due - c.Qty
			if pl.shelf > 0 && without > pl.shelf {
				without = pl.shelf
			}
			units := c.Qty
			if pl.shelf > 0 && pl.shelf-without < units {
				units = maxInt(0, pl.shelf-without)
			}
			per := math.Max(repCost, float64(c.Price)*v.m.costFactor(c.Duration))
			if knownT && int(c.EndTick) >= total {
				per = float64(ix.minPrice)
			}
			refund := core.Refund(c.Price, c.Qty, c.Duration, c.StartTick, c.EndTick, o.Tick, pen)
			if float64(refund) > float64(units)*per {
				last = append(last, cand{c, refund})
			}
		}
	}
	if len(last) > 0 && !known {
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
		}
	}
	for _, cd := range last {
		cancel(cd.c, "last", cd.refund)
	}
	if v.p.OverflowCancel && known {
		v.overflowCancels(o, ix, plans, pen, cancel)
	}
	return acts
}

func (v *Vortex) overflowCancels(o *core.Obs, ix *index, plans map[int64]*plan, pen int, cancel func(*core.Contract, string, int64)) {
	x := &v.sx
	for _, id := range ix.owned {
		pl := plans[id]
		if pl == nil || !pl.known || pl.shelf <= 0 || pl.sales <= 0 || x.overflowTick[id] == o.Tick {
			continue
		}
		qHat, _, _ := v.m.demandEst(v.m.track(id), pl)
		af := v.activeFlow(o, id, o.Tick+2)
		if float64(af) <= qHat*1.12 {
			continue
		}
		if !v.p.ProactiveOverflow {
			if pl.stock < pl.shelf-int(math.Ceil(qHat)) {
				continue
			}
		} else {
			// Project stock over the next 3 ticks; trigger if projected overflow occurs even before shelf is full.
			st := float64(pl.stock)
			projOver := 0.0
			for dt := int64(1); dt <= 3; dt++ {
				flow := float64(v.activeFlow(o, id, o.Tick+dt))
				if st+flow > float64(pl.shelf) {
					projOver += st + flow - float64(pl.shelf)
					st = float64(pl.shelf)
				} else {
					st += flow
				}
				st = math.Max(0, st-qHat)
			}
			if projOver <= 0 && pl.stock < pl.shelf-int(math.Ceil(qHat)) {
				continue
			}
		}
		excess := float64(af) - qHat
		due := v.dueNext(o, id)
		var best *core.Contract
		for i := range o.Contracts {
			c := &o.Contracts[i]
			if c.StoreID != id || c.Status != core.Active || v.cancelSent[c.ID] || v.cancelTries[c.ID] >= 1 || isProbe(c.Tag) {
				continue
			}
			lastDel := c.EndTick
			if v.p.CancelLast && cancelLastPays(c.Duration, pen) {
				lastDel--
			}
			remTicks := lastDel - o.Tick
			if remTicks < 5 || pl.stock+due-c.Qty < pl.sales {
				continue
			}
			// Only cancel if overflow cost strictly beats 1.15 * cancel penalty
			if math.Min(excess, float64(c.Qty)) <= (float64(pen)/100.0*1.15+0.03)*float64(c.Qty) {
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

type drill struct {
	sp        *core.Supplier
	offer     int64
	contested bool
	tight     bool
}

func (v *Vortex) endgameCutoff(o *core.Obs) (int, bool) {
	t, known, soft := v.m.horizon(o)
	if known {
		return t, true
	}
	if soft && v.p.SoftEndgameSup && v.m.maxDur(o) > 0 && int(o.Tick) < t {
		return t, true
	}
	return t, false
}

func (v *Vortex) signs(o *core.Obs, ix *index, plans map[int64]*plan) []core.Action {
	x := &v.sx
	lives := v.liveContracts(o)
	t2 := o.Tick + 2
	total, knownEnd := v.endgameCutoff(o)

	pc := v.clearingPrice(o, ix)
	v.premSwitch(o, ix, pc)
	freedNow := v.p.FreedSlot && x.freedTick == o.Tick

	drills := make([]drill, 0, len(o.Suppliers))
	for i := range o.Suppliers {
		sp := &o.Suppliers[i]
		if v.p.TightSupply {
			v.tightDecayAll(o, sp)
		}
		off := v.offer(o, sp, pc)
		tight := v.isTight(o, sp, pc) && v.m.maxDur(o) > 10
		if tight {
			off = v.tightOffer(o, sp, pc, off)
		}
		if freedNow && x.freedCap[sp.ID] > 0 {
			if f := x.freedOffer[sp.ID]; f > off && f <= pc {
				off = f
			}
		}
		contested := sp.Price < pc || sp.Queued > 0
		drills = append(drills, drill{sp, off, contested, tight})
	}
	if v.p.TightSupply {
		for tag, t := range x.tightTags {
			if t < o.Tick-5 {
				delete(x.tightTags, tag)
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

	alloc := map[int64]int{}
	usableOf := func(sp *core.Supplier) int {
		vis := sp.Capacity - sp.Used
		freed := 0
		if freedNow {
			freed = x.freedCap[sp.ID]
		}
		if sp.Queued > 0 {
			vis -= sp.Queued
		}
		free := vis + freed - alloc[sp.ID]
		return free - int(math.Ceil(v.p.FreeSlack*float64(maxInt(0, free-freed))))
	}

	topUpDur := v.p.TopUpDur
	if v.p.BufTopUpDur > 0 {
		topUpDur = v.p.BufTopUpDur
	}
	if topUpDur < 3 {
		topUpDur = 3
	}
	if capD := v.m.maxDur(o); capD > 0 && topUpDur > capD {
		topUpDur = capD
	}

	type want struct {
		id       int64
		need     int
		buf      int
		flow     int
		shortDur int
		qLo, s1  float64
		mine     []live
	}
	var wants []want
	for _, id := range ix.owned {
		pl := plans[id]
		if pl == nil || pl.sales <= 0 {
			continue
		}
		tr := v.m.track(id)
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
		qHat, _, _ := v.m.demandEst(tr, pl)
		avail1 := float64(pl.stock + due1)
		if pl.shelf > 0 && avail1 > float64(pl.shelf) {
			avail1 = float64(pl.shelf)
		}
		flow2 := 0
		for i := range mine {
			l := &mine[i]
			if !l.missed && v.lastDelivery(l) >= t2 {
				flow2 += l.qty
			}
		}
		stockAfter := math.Max(0, avail1-qHat)
		buffer := v.p.BufferTicks * qHat
		if pl.shelf > 0 {
			buffer = math.Min(buffer, math.Max(0, float64(pl.shelf)-qHat-2))
		}
		if (v.p.BufPipeFix || v.p.EndStockDrain) && knownEnd {
			drainWin := 8
			if v.p.EndStockDrain {
				drainWin = 12
			}
			if left := total - int(o.Tick); left <= drainWin {
				scale := float64(maxInt(0, left-2)) / float64(drainWin-2)
				buffer *= scale
			}
		}
		target := qHat - math.Max(0, stockAfter-buffer)/v.p.BufferAdjust
		if v.p.EndStockDrain && knownEnd {
			if left := total - int(o.Tick); left >= 2 && left <= 12 {
				// Avoid signing more total units than remaining game demand!
				remDeliv := 0.0
				for tau := t2; tau <= int64(total); tau++ {
					for i := range mine {
						if v.delivers(o, &mine[i], tau) {
							remDeliv += float64(mine[i].qty)
						}
					}
				}
				remDem := float64(left-1) * qHat
				if stockAfter+remDeliv >= remDem {
					target = 0
				}
			}
		}
		need := int(math.Ceil(target)) - flow2
		// Scale buf across delivery ticks of topUpDur (if topUpDur=5 with cancelLast -> 3 deliveries)
		deliv := topUpDur - 1
		if v.p.CancelLast && cancelLastPays(topUpDur, v.m.penPct) {
			deliv = topUpDur - 2
		}
		if deliv < 1 {
			deliv = 1
		}
		var buf int
		if v.p.BufPipeFix {
			// Sum ONLY positive committed excess flow over qHat across the next deliv ticks (no fake expiry cliff!).
			pipeExtra := 0.0
			addFlow := float64(maxInt(need, 0))
			for dt := 0; dt < deliv; dt++ {
				tau := t2 + int64(dt)
				fl := addFlow
				for i := range mine {
					if v.delivers(o, &mine[i], tau) {
						fl += float64(mine[i].qty)
					}
				}
				if fl > qHat {
					pipeExtra += fl - qHat
				}
			}
			gap := buffer - stockAfter - pipeExtra
			if gap > 0.22*buffer {
				buf = int(math.Ceil(gap))
				buf = (buf + deliv - 1) / deliv
			}
			if left := total - int(o.Tick); knownEnd && left <= 4 {
				buf = 0
			}
		} else {
			buf = int(math.Ceil(buffer - stockAfter))
			if extra := flow2 + maxInt(need, 0) - int(math.Ceil(qHat)); extra > 0 {
				buf -= extra
			}
			if left := total - int(o.Tick); knownEnd && left <= 4 {
				buf = 0
			}
			if buf > 0 {
				buf = (buf + deliv - 1) / deliv
			}
		}
		if buf < v.p.MinTranche {
			buf = 0
		}
		if v.p.MaxDumpTicks > 0 && pl.price > 0 && float64(pl.price) < v.m.unitCost(ix) {
			buf = 0 // do not sign 5-tick buffer top-ups while deliberately draining shelf during a crush!
		}
		if pl.shelf > 0 {
			room := pl.shelf - int(stockAfter) - flow2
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
		if flow2 > 0 || pl.stock > 0 {
			tr.starved = 0
		}
		if need < v.p.MinTranche && flow2 > 0 {
			need = 0
		}
		if need <= 0 && buf <= 0 {
			continue
		}
		wants = append(wants, want{id, need, buf, flow2, topUpDur, qHat, stockAfter, mine})
	}
	if len(wants) == 0 {
		return nil
	}

	cash := o.Balance - v.p.CashReserve - x.inflightCost
	hasActive := false
	for i := range o.Contracts {
		if o.Contracts[i].Status == core.Active && !isProbe(o.Contracts[i].Tag) {
			hasActive = true
			break
		}
	}
	// High-penalty guard only when penalty is MEASURED >= 40%.
	highPen := v.penKnown() && v.m.penPct >= 40 && (o.Tick <= 1 || !hasActive)
	// Low-cash bootstrap: when we spent heavily in auction (e.g. cash < 15k at tick 0-2),
	// use short 5-7 tick contracts with up to 90% of cash so we get FULL shelves on tick 2
	// and immediately generate +6k..12k revenue/tick!
	bootDur := 0
	smartBootFocus := false
	if highPen {
		cash = cash * 55 / 100
		bootDur = 6
	} else if v.p.SmartBoot && o.Tick <= 3 && !hasActive && len(drills) > 0 {
		minOff := drills[0].offer
		if minOff < 1 {
			minOff = 1
		}
		totNeed := 0
		for i := range wants {
			if wants[i].need > 0 {
				totNeed += wants[i].need
			}
		}
		if totNeed > 0 && cash < int64(totNeed)*minOff*6 {
			// Low cash! Sort smallest need first so we fully fund Store 1 instead of deadlocking both stores.
			sort.SliceStable(wants, func(a, b int) bool {
				na, nb := wants[a].need, wants[b].need
				if na != nb {
					return na < nb
				}
				return wants[a].id < wants[b].id
			})
			firstNeed := maxInt(wants[0].need, 1)
			bootDur = 2
			for _, d := range []int{6, 5, 4, 3, 2} {
				if cash >= int64(float64(firstNeed)*0.75)*minOff*int64(d) {
					bootDur = d
					break
				}
			}
			smartBootFocus = true
		} else if v.p.LowCashBootstrap && o.Tick <= 2 && o.Set.StartingBalance > 0 &&
			o.Balance < o.Set.StartingBalance*22/100 {
			bootDur = 6
		}
	} else if v.p.LowCashBootstrap && o.Tick <= 2 && !hasActive && o.Set.StartingBalance > 0 &&
		o.Balance < o.Set.StartingBalance*22/100 {
		bootDur = 6
	}

	var acts []core.Action
	for wi := range wants {
		w := &wants[wi]
		pl := plans[w.id]
		budget := cash / int64(len(wants)-wi)
		if smartBootFocus {
			budget = cash // fund priority store fully first; leftover cash flows to next store
		}
		signed := 0
		signedT := 0
		roomOK := func(tight bool) bool {
			if tight {
				return signedT < v.p.TightMaxTranches
			}
			return signed-signedT < v.p.MaxTranches
		}
		place := func(need, maxDur int) int {
			if bootDur > 0 && (maxDur == 0 || maxDur > bootDur) {
				maxDur = bootDur
			}
			stop := false
			for di := 0; di < len(drills) && need > 0 && (roomOK(false) || (v.p.TightSupply && roomOK(true))) && !stop; di++ {
				dr := &drills[di]
				sup := dr.sp
				if !roomOK(dr.tight) || v.avoid[sup.ID] > o.Tick {
					continue
				}
				usable := usableOf(sup)
				qty := minInt(need, usable)
				if qty < 1 || (qty < v.p.MinTranche && qty < need) {
					continue
				}
				d := v.m.planDur(o)
				if maxDur > 0 && d > maxDur {
					d = maxDur
				}
				offer := dr.offer
				if pl != nil && pl.price > 0 {
					effP := float64(pl.price)
					if v.p.DumpFloorFrac > 0 && (v.p.Bellman2D || v.p.RivalDrain > 0) {
						if mono := v.m.monopolyPrice(ix); mono > effP {
							effP = mono
						}
					}
					mo := int64(math.Floor(effP / (v.m.costFactor(d) * (1 + v.p.MinMargin))))
					if offer > mo {
						offer = mo
					}
				}
				if offer < sup.Price {
					continue
				}
				for qty > 0 && roomOK(dr.tight) && budget > 0 {
					q := qty
					if dr.tight {
						q = v.tightQty(qty)
					} else if q > v.p.TrancheQty+v.p.TrancheQty/2 {
						q = v.p.TrancheQty
					}
					a, cost, ok := v.contract(o, sup, w.id, q, offer, budget, pl, total, knownEnd, maxDur)
					if !ok {
						break
					}
					if pl.shelf > 0 {
						if allowed := v.roomQty(o, pl.shelf, w.s1, w.qLo, w.mine, a.Qty, a.Dur); allowed < a.Qty {
							stop = true
							if allowed < 1 || (allowed < v.p.MinTranche && allowed < need) {
								break
							}
							if a, cost, ok = v.contract(o, sup, w.id, allowed, offer, budget, pl, total, knownEnd, maxDur); !ok {
								break
							}
						}
					}
					if dr.tight {
						x.tightTags[a.Tag] = o.Tick
						signedT++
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
						break
					}
				}
			}
			return need
		}
		needMaxDur := 0
		if v.p.DumpFloorFrac > 0 && v.p.MaxDumpTicks == 0 && (v.p.Bellman2D || v.p.RivalDrain > 0) && pl != nil && pl.price > 0 &&
			float64(pl.price) < v.m.unitCost(ix)*1.15 {
			needMaxDur = 10
		}
		need := place(w.need, needMaxDur)
		if w.buf > 0 {
			place(w.buf, w.shortDur)
		}
		tr := v.m.track(w.id)
		if signed == 0 && w.flow == 0 && pl.stock == 0 {
			if tr.starvedTick != o.Tick {
				tr.starved, tr.starvedTick = tr.starved+1, o.Tick
			}
			if need <= 0 {
				need = w.buf
			}
			if tr.starved >= v.p.BlindAfterTicks && len(drills) > 0 && need > 0 {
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
				if pl != nil && pl.price > 0 {
					mo := int64(math.Floor(float64(pl.price) / (v.m.costFactor(v.m.planDur(o)) * (1 + v.p.MinMargin))))
					if offer > mo {
						offer = mo
					}
				}
				if offer >= big.Price {
					if a, cost, ok := v.contract(o, big, w.id, need, offer, budget, pl, total, knownEnd, bootDur); ok {
						acts = append(acts, a)
						cash -= cost
						tr.starved = 0
					}
				}
			}
		}
	}
	v.sent = append(v.sent, acts...)
	return acts
}

func (v *Vortex) delivers(o *core.Obs, l *live, t int64) bool {
	if l.missed {
		return false
	}
	first := o.Tick + 1
	if l.start < 0 {
		first = l.end - int64(l.duration) + 2
	}
	return t >= first && t <= v.lastDelivery(l)
}

func (v *Vortex) roomQty(o *core.Obs, shelf int, s1, qLo float64, ls []live, qty, dur int) int {
	cand := live{start: -1, end: o.Tick + int64(dur), duration: dur}
	lastC := v.lastDelivery(&cand)
	horizon := minInt64(o.Tick+int64(dur), o.Tick+15)
	if horizon < o.Tick+2 || qty < 1 {
		return qty
	}
	h := float64(shelf)
	base := make([]float64, 0, horizon-o.Tick)
	for t := o.Tick + 2; t <= horizon; t++ {
		d := 0.0
		for i := range ls {
			if v.delivers(o, &ls[i], t) {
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
			if val := st + d - h; val > 0 {
				sum += val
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

func (v *Vortex) contract(o *core.Obs, sup *core.Supplier, store int64, qty int, offer, budget int64,
	pl *plan, total int, knownEnd bool, maxDur int) (core.Action, int64, bool) {
	d := v.m.planDur(o)
	if maxDur > 0 && d > maxDur {
		d = maxDur
	}
	if knownEnd {
		left := total - int(o.Tick)
		if d >= left {
			d = left
			if capD := v.m.maxDur(o); v.p.EndOverrun && left >= 2 && 2*(100-v.m.penPct) > 100 &&
				(capD == 0 || left+1 <= capD) && (maxDur == 0 || left+1 <= maxDur) {
				d = left + 1
			}
		}
	}
	if d < 2 || qty < 1 || offer < 1 {
		return core.Action{}, 0, false
	}
	if d == 2 && pl != nil && float64(pl.price) < 2*float64(offer)+1 {
		if !(v.p.SmartBoot && o.Tick <= 3 && o.Balance < 10000 && float64(pl.price) > float64(offer)) {
			return core.Action{}, 0, false
		}
	}
	if cost := offer * int64(qty) * int64(d); cost > budget {
		floor := minInt(5, d)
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
	v.seq++
	return core.Action{Kind: core.Sign, Supplier: sup.ID, Store: store, Qty: qty, Price: offer, Dur: d,
		Tag: fmt.Sprintf("v%d-t%d-%d", store, o.Tick, v.seq)}, offer * int64(qty) * int64(d), true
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

func maxInt64(a, b int64) int64 {
	if a > b {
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
