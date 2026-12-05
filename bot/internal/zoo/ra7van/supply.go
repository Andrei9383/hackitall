package ra7van

import (
	"fmt"
	"math"
	"sort"

	"hackitall/bot/internal/core"
)

// supply.py: opening ladder, per-tick deficit orders, queue and overflow cancellation.

type pending struct {
	store, supplier int64
	qty             int
	offered         int64
	duration        int
	submit          int64
	tag             string
}

func (p pending) endTick() int64 { return p.submit + int64(p.duration) }

type supply struct {
	p        *Params
	w        *world
	est      *estimators
	pend     []pending
	maxDur   int // 0 = unknown
	pLo, pHi int64
	overflow map[int64]int
	acts     *[]core.Action
	nTag     int

	contestedUntil map[int64]int64 // v2 queue-aware supply: drill -> tick until which it counts as crowded
}

func newSupply(p *Params, w *world, est *estimators, acts *[]core.Action) *supply {
	return &supply{p: p, w: w, est: est, overflow: map[int64]int{}, acts: acts, contestedUntil: map[int64]int64{}}
}

// probeDuration (supply.py:41-63): the contract-length limit the driver learned from its own refused probe.
func (s *supply) probeDuration() {
	x := s.w.set.MaxContractDur
	if x > 0 {
		s.maxDur = x
		s.pLo, s.pHi = s.pRange(x)
		return
	}
	s.maxDur = max(2, int(float64(s.p.AssumedPlayingTicks)*0.1))
	s.pLo, s.pHi = int64(s.p.AssumedPlayingTicks), int64(s.p.AssumedPlayingTicks)
}

func (s *supply) pRange(x int) (int64, int64) { // supply.py:65-71
	lo, hi := int64(10*x), int64(10*x+9)
	if !s.p.CodeV2 && float64(x) >= float64(s.p.AssumedPlayingTicks)*0.6 { // v2: no 'limit = whole game' case
		lo, hi = int64(x), int64(x)
	}
	return lo, hi
}

func (s *supply) ensureEndEstimate() { // supply.py:73-80
	if s.pHi != 0 && s.w.tick >= s.pHi-1 {
		step := s.maxDur
		if step == 0 {
			step = 10
		}
		s.pLo, s.pHi = s.w.tick+1, s.w.tick+int64(step)
	}
}

func (s *supply) horizonEnd() int64 {
	if s.pHi != 0 {
		return s.pHi
	}
	return int64(s.p.AssumedPlayingTicks)
}

// inflow (supply.py:87-97).
func (s *supply) inflow(sid int64, tau int64) int {
	tot := 0
	for _, c := range s.w.contracts {
		if c.StoreID != sid {
			continue
		}
		if c.Status == core.Active && c.EndTick >= tau {
			tot += c.Qty
		} else if c.Status == core.Queued && c.EndTick >= tau && tau >= s.w.tick+2 {
			// v2 queue_aware_supply: after a second missed activation a queued contract no longer counts
			if !s.p.QueueAwareSupply || s.w.tick-(c.EndTick-int64(c.Duration)) < 2 {
				tot += c.Qty
			}
		}
	}
	for _, p := range s.pend {
		if p.store == sid && p.endTick() >= tau && tau >= p.submit+2 {
			tot += p.qty
		}
	}
	return tot
}

// reconcile (supply.py:103-121): a pending submission leaves once its contract shows (matched by tag) or after 2 ticks.
func (s *supply) reconcile() {
	seen := map[string]bool{}
	for _, c := range s.w.contracts {
		if c.Tag != "" {
			seen[c.Tag] = true
		}
	}
	keep := s.pend[:0]
	for _, p := range s.pend {
		if seen[p.tag] || s.w.tick-p.submit >= 2 {
			continue
		}
		keep = append(keep, p)
	}
	s.pend = keep
}

func (s *supply) queuedOn(supplier int64) int {
	q := 0
	for _, c := range s.w.contracts {
		if c.Status == core.Queued && c.SupplierID == supplier {
			q += c.Qty
		}
	}
	for _, p := range s.pend {
		if p.supplier == supplier {
			q += p.qty
		}
	}
	return q
}

// unitCost (supply.py:129-135).
func (s *supply) unitCost() float64 {
	qty, cost := 0, 0.0
	for _, c := range s.w.contracts {
		if c.Status == core.Active {
			qty += c.Qty
			cost += float64(c.Qty) * float64(c.Price) * float64(c.Duration) / float64(max(1, c.Duration-1))
		}
	}
	if qty > 0 {
		return cost / float64(qty)
	}
	if c := s.w.cMin(); c != 0 {
		return float64(c)
	}
	return 1
}

type pick struct {
	sup     core.Supplier
	qty     int
	offered int64
}

// chooseSuppliers (supply.py:138-175).
func (s *supply) chooseSuppliers(qty int, opening bool, rotate int) []pick {
	byPrice := append([]core.Supplier(nil), s.w.sups...)
	sort.SliceStable(byPrice, func(i, j int) bool {
		if byPrice[i].Price != byPrice[j].Price {
			return byPrice[i].Price < byPrice[j].Price
		}
		return free(&byPrice[i]) > free(&byPrice[j])
	})
	sups := byPrice
	if rotate != 0 && len(byPrice) > 0 {
		cheap := float64(byPrice[0].Price)
		var near, rest []core.Supplier
		for _, sp := range byPrice {
			if float64(sp.Price) <= cheap*(1+s.p.OpeningSpreadPct) {
				near = append(near, sp)
			} else {
				rest = append(rest, sp)
			}
		}
		if len(near) > 1 {
			r := rotate % len(near)
			near = append(append([]core.Supplier(nil), near[r:]...), near[:r]...)
			sups = append(near, rest...)
		}
	}
	var out []pick
	left := qty
	for _, sp := range sups {
		i := 0
		for k := range byPrice {
			if byPrice[k].ID == sp.ID {
				i = k
				break
			}
		}
		if left <= 0 {
			break
		}
		fr := free(&sp) - s.queuedOn(sp.ID)
		crowded := s.p.QueueAwareSupply && s.isContested(sp.ID)
		if crowded {
			fr = int(float64(fr) * 0.5) // one of our contracts just got stuck here: a hidden queue ahead of us
		}
		if opening {
			fr = int(float64(fr) * 0.35)
		} else {
			fr = int(float64(fr) / s.p.CapacitySafety)
		}
		fr = int(float64(fr)*0.9) - 2
		if fr <= 0 {
			continue
		}
		part := min(left, fr)
		if part < max(3, int(0.15*float64(qty))) && part < left {
			continue
		}
		offered := sp.Price
		contested := opening || float64(free(&sp)) < 0.35*float64(sp.Capacity) || crowded
		premium := s.p.SupplierPremium
		if s.p.SupplierPremiumFrac > 0 { // v2: a share of the listed price, at least 1
			premium = max(1, int64(pyRound(s.p.SupplierPremiumFrac*float64(sp.Price))))
		}
		if contested && premium > 0 {
			nxt := sp.Price + premium
			for _, x := range byPrice[i+1:] {
				if x.Price > sp.Price {
					nxt = x.Price
					break
				}
			}
			offered = min(sp.Price+premium, nxt+s.p.MaxPremiumOverNext)
			offered = max(offered, sp.Price)
		}
		out = append(out, pick{sp, part, offered})
		// the pending entry of this part counts in queuedOn for the next supplier only after submit; theirs too
		left -= part
	}
	return out
}

func (s *supply) isContested(id int64) bool {
	t, ok := s.contestedUntil[id]
	return ok && t >= s.w.tick
}

// minCash: cash kept free (v2: a share of the starting cash). No fallback to the balance when StartingBalance is
// 0, unlike reserveNeeded: upstream's Supply.min_cash (supply.py:81-83 @4847a8f) has none either, so we mirror it.
func (s *supply) minCash() int64 {
	if s.p.MinCashReserveFrac > 0 {
		return int64(s.p.MinCashReserveFrac * float64(s.w.set.StartingBalance))
	}
	return s.p.MinCashReserve
}

func pyFloorDiv(a, b int64) int64 {
	q := a / b
	if (a%b != 0) && ((a < 0) != (b < 0)) {
		q--
	}
	return q
}

// submit (supply.py:177-211).
func (s *supply) submit(sid int64, sp core.Supplier, qty int, offered int64, duration int, reason string) bool {
	if qty <= 0 || duration < 2 {
		return false
	}
	cost := int64(qty) * offered * int64(duration)
	avail := s.w.balance - s.minCash()
	if cost > avail {
		d2 := int(pyFloorDiv(avail, max(1, int64(qty)*offered)))
		if d2 >= max(2, s.p.LadderMinDuration) || (d2 >= 2 && duration < s.p.LadderMinDuration) {
			duration = min(duration, d2)
		} else {
			duration = min(duration, max(2, s.p.LadderMinDuration))
			qty = int(pyFloorDiv(avail, max(1, offered*int64(duration))))
		}
		if qty <= 0 || duration < 2 {
			return false
		}
		cost = int64(qty) * offered * int64(duration)
	}
	s.nTag++
	tag := fmt.Sprintf("r7-%d-%d", s.w.tick, s.nTag)
	*s.acts = append(*s.acts, core.Action{Kind: core.Sign, Supplier: sp.ID, Store: sid, Qty: qty, Price: offered,
		Dur: duration, Tag: tag})
	s.pend = append(s.pend, pending{sid, sp.ID, qty, offered, duration, s.w.tick, tag})
	s.w.balance -= cost
	return true
}

// refused: their synchronous POST returned an error (the contract never existed).
func (s *supply) refused(r core.Result) {
	for i, p := range s.pend {
		if p.tag == r.Action.Tag {
			s.pend = append(s.pend[:i], s.pend[i+1:]...)
			break
		}
	}
	if r.Code == "DURATION_LIMIT" && r.Limit > 0 {
		s.maxDur = r.Limit
	}
}

func (s *supply) durationNow() int { // supply.py:213-215
	x := s.maxDur
	if x == 0 {
		x = max(2, int(float64(s.p.AssumedPlayingTicks)*0.1))
	}
	return max(0, min(x, int(s.horizonEnd()-s.w.tick)))
}

func (s *supply) order(sid int64, qty int, reason string, opening bool, duration int, rotate int) int {
	d := duration
	if d < 0 {
		d = s.durationNow()
	}
	if d < 2 || qty <= 0 {
		return 0
	}
	placed := 0
	for _, pk := range s.chooseSuppliers(qty, opening, rotate) {
		if s.submit(sid, pk.sup, pk.qty, pk.offered, d, reason) {
			placed += pk.qty
		}
	}
	return placed
}

// opening (supply.py:229-275), at tick 0.
func (s *supply) opening(prices map[int64]int64) {
	mine := s.w.myStoreIDs()
	if len(mine) == 0 {
		return
	}
	s.probeDuration()
	X := s.maxDur
	if X == 0 {
		X = 10
	}
	tranches := max(1, s.p.OpeningTranches)
	dFloor := min(X, max(s.p.LadderMinDuration, ceilDiv(X, 3)))
	if s.p.OpeningDFloor > 0 { // ra7van-scrim: shorter opening tranches when the cash is short
		dFloor = min(X, s.p.OpeningDFloor)
	}
	durations := make([]int, tranches)
	for j := 0; j < tranches; j++ {
		durations[j] = min(X, max(dFloor, ceilDiv(X*(4-j), 4)))
	}
	totals := map[int64]int{}
	sumTotals := 0
	R, cmin := s.est.reservation(), s.w.cMin()
	for _, sid := range mine {
		shelf := s.w.stores[sid].shelf
		if shelf == 0 {
			shelf = 1_000_000
		}
		p := prices[sid]
		if p == 0 {
			p = int64((R + float64(cmin)) / 2)
		}
		demand := s.est.willingFor(sid, float64(int64(float64(p)*s.p.OpeningPriceFactor)), 1, nil)
		totals[sid] = min(int(float64(demand)*(1+s.p.DemandBuffer))+1, shelf)
		sumTotals += totals[sid]
	}
	unit := float64(cmin + s.p.SupplierPremium)
	if cmin == 0 {
		unit = float64(1 + s.p.SupplierPremium)
	}
	if s.p.SupplierPremiumFrac > 0 {
		unit = float64(max(cmin, 1)) * (1 + s.p.SupplierPremiumFrac)
	}
	avail := math.Max(0, float64(s.w.balance-s.minCash()))
	costOf := func(ds []int) float64 {
		sum := 0
		for _, d := range ds {
			sum += d
		}
		return float64(sumTotals) * unit * float64(sum) / float64(len(ds))
	}
	scale := 1.0
	if c := costOf(durations); c > 0 {
		scale = math.Min(1, avail/c)
	}
	if scale < 1.0 && s.p.OpeningCashFloorDuration > 0 { // v3: cash-limited opening, a lower contract floor
		dFloor = min(X, max(s.p.LadderMinDuration, s.p.OpeningCashFloorDuration))
	}
	if scale < 1.0 {
		mx := 0
		for _, d := range durations {
			mx = max(mx, d)
		}
		dscale := math.Max(float64(dFloor)/float64(mx), scale)
		for j, d := range durations {
			durations[j] = max(dFloor, int(float64(d)*dscale))
		}
		scale = 1.0
		if c := costOf(durations); c > 0 {
			scale = math.Min(1, avail/c)
		}
	}
	for _, sid := range mine {
		total := max(1, int(float64(totals[sid])*scale))
		per := max(1, total/tranches)
		for j, d := range durations {
			q := per
			if j == tranches-1 {
				q = total - per*(tranches-1)
			}
			s.order(sid, q, "opening", true, int(min(int64(d), s.horizonEnd())), j)
		}
	}
}

func ceilDiv(a, b int) int { return (a + b - 1) / b } // Python -(-a // b) for a, b > 0

// planTick (supply.py:278-314).
func (s *supply) planTick(prices map[int64]int64, forecasts map[int64]int) {
	t := s.w.tick
	s.ensureEndEstimate()
	s.reconcile()
	s.handleQueued()
	for _, sid := range s.w.myStoreIDs() {
		m := s.w.mine[sid]
		inv := m.Stock
		shelf := m.Shelf
		if shelf == 0 {
			shelf = s.w.stores[sid].shelf
		}
		if shelf == 0 {
			shelf = 1_000_000
		}
		dHat := max(0, forecasts[sid])
		in1, in2 := s.inflow(sid, t+1), s.inflow(sid, t+2)
		excess1 := inv + in1 - shelf
		if float64(excess1) > math.Max(float64(s.p.OverflowCancelMinUnits), s.p.OverflowCancelFrac*float64(shelf)) {
			s.overflow[sid]++
		} else {
			s.overflow[sid] = 0
		}
		if s.overflow[sid] >= s.p.OverflowCancelTicks {
			s.cancelForOverflow(sid, excess1)
		}
		projInv1 := max(0, inv+min(in1, shelf-inv)-dHat)
		targetStock := math.Min(s.p.StockTargetTicks*float64(dHat), math.Max(0, float64(shelf-dHat))*0.6)
		desired := float64(dHat)*(1+s.p.DemandBuffer) + (targetStock-float64(projInv1))/3.0
		desired = math.Min(desired, float64(shelf)-math.Max(0, math.Min(float64(projInv1), targetStock)))
		need := desired - float64(in2)
		if s.horizonEnd()-t <= 1 {
			continue
		}
		if need >= math.Max(3, 0.06*float64(dHat)) {
			s.order(sid, int(need), "deficit", false, -1, 0)
		}
	}
}

// handleQueued (supply.py:316-334).
func (s *supply) handleQueued() {
	t := s.w.tick
	for i := range s.w.contracts {
		c := &s.w.contracts[i]
		if c.Status != core.Queued {
			continue
		}
		waited := t - (c.EndTick - int64(c.Duration))
		if s.p.QueueAwareSupply {
			s.contestedUntil[c.SupplierID] = t + int64(s.p.ContestedTicks)
		}
		patience := max(int64(s.p.QueuedPatienceTicks),
			int64(s.p.QueuedWaitFrac*float64(cancelPct)/100.0*float64(c.Duration)))
		if s.p.QueueAwareSupply { // cancel on the second missed activation, buy elsewhere with the refund
			patience = int64(s.p.QueuedPatienceTicks)
		}
		if waited <= patience || c.EndTick-t <= 1 {
			continue
		}
		if sp := s.w.supplier(c.SupplierID); sp != nil && free(sp) >= c.Qty {
			continue
		}
		*s.acts = append(*s.acts, core.Action{Kind: core.Cancel, Contract: c.ID, Tag: "r7-cancel-queued"})
		c.Status = "CANCELLED"
		if s.p.QueueAwareSupply { // the refund is credited now; this tick's planning uses it
			s.w.balance += int64(float64(int64(c.Qty)*c.Price*int64(c.Duration)) * (1 - float64(cancelPct)/100.0))
		}
	}
}

// cancelForOverflow (supply.py:336-353).
func (s *supply) cancelForOverflow(sid int64, excess int) {
	t := s.w.tick
	pen := float64(cancelPct) / 100.0
	best, bestNet := -1, 0.0
	for i := range s.w.contracts {
		c := &s.w.contracts[i]
		if c.StoreID != sid || c.Status != core.Active || c.EndTick <= t+2 {
			continue
		}
		left := float64(c.EndTick - t)
		start := c.StartTick
		if start < 0 {
			start = t
		}
		refundTicks := math.Max(0, float64(int64(c.Duration)-(t-start)))
		avoided := float64(min(c.Qty, excess)) * float64(c.Price) * left
		penalty := pen * float64(c.Qty) * float64(c.Price) * refundTicks
		rebuy := float64(max(0, c.Qty-excess)) * float64(c.Price) * left * 0.06
		if s.p.CodeV2 { // v2: the replacement's activation lag, one tick of a contract of the current length
			rebuy = float64(max(0, c.Qty-excess)) * float64(c.Price) * left / float64(max(2, s.durationNow()))
		}
		net := avoided - penalty - rebuy
		if net > bestNet {
			best, bestNet = i, net
		}
	}
	if best < 0 {
		return
	}
	c := &s.w.contracts[best]
	*s.acts = append(*s.acts, core.Action{Kind: core.Cancel, Contract: c.ID, Tag: "r7-cancel-overflow"})
	c.Status = "CANCELLED"
	s.overflow[sid] = 0
}
