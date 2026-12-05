package spice

import (
	"math"
	"sort"

	"hackitall/bot/internal/core"
)

// World model v2 (card #59): what every store's public rating and every house's public revenue reveal.
//
//   - N4a rating scales: at tick 1 nobody has stock yet (deliveries start at tick 2), so every store with
//     willing demand drops by exactly target x stockoutPenaltyScale. A store alone in all its zones (no price
//     term) that served everyone rises by exactly (1 - target) x fulfillmentRewardScale. The most frequent
//     value over the stores is the hidden setting (stores serving part of their demand scatter, the exact
//     value repeats).
//   - N4b rival prices: a house with one store (or two, assumed at one price) sold revenue = p x willing(p)
//     to customers we can count from the public ratings; inverting that gives its price.

// publicState is what we remember of the public feed between ticks.
type publicState struct {
	prevTick   int64
	prevRating map[int64]float64 // every store's rating at prevTick
	prevRev    map[string]int64  // every house's cumulative revenue at prevTick

	penSamples    []float64
	rewardSamples []float64

	inferred  map[int64]float64 // rival store -> price inferred from its house's revenue (EWMA)
	dumpTicks int               // ticks a rival was inferred to sell below our unit cost
}

func newPublicState() *publicState {
	return &publicState{prevTick: -1, prevRating: map[int64]float64{}, prevRev: map[string]int64{},
		inferred: map[int64]float64{}}
}

// fulfillReward is fulfillmentRewardScale: measured, else the default.
func (m *model) fulfillReward() float64 {
	if m.rewardScale > 0 {
		return m.rewardScale
	}
	return prior(m.p.RewardScalePrior, core.DefFulfillReward)
}

// stockoutPen is stockoutPenaltyScale: measured, else the default.
func (m *model) stockoutPen() float64 {
	if m.penScale > 0 {
		return m.penScale
	}
	return prior(m.p.PenScalePrior, core.DefStockoutPenalty)
}

// ratingDeltaScale is the price term's scale (not calibrated: the default).
func (m *model) ratingDeltaScale() float64 {
	return prior(m.p.DeltaScalePrior, core.DefRatingDeltaScale)
}

// fulDelta is the fulfillment term of the rating change with the calibrated scales.
func (m *model) fulDelta(willing, sold int) float64 {
	return core.FulfillmentDelta(willing, sold, core.DefFulfillmentTarget, m.fulfillReward(), m.stockoutPen())
}

// observePublic digests the public part of a completed tick: rating scales and rivals' prices. It must run
// once per tick, before our own stores are observed (they use the scales).
func (m *model) observePublic(ix *index) {
	if !m.p.PublicCalibrate && !m.p.ScaleCalibrate && !m.p.RewardCalibrate {
		return
	}
	if m.pub == nil {
		m.pub = newPublicState()
	}
	ps, o := m.pub, ix.o
	if o.Phase == core.Playing && ps.prevTick >= 0 && o.Tick == ps.prevTick+1 {
		m.calibrateScales(ix)
		if m.p.PublicCalibrate { // ScaleCalibrate alone (card #83): the scales only
			m.inferRivalPrices(ix)
		}
	}
	ps.prevTick = o.Tick
	for k := range ps.prevRating {
		delete(ps.prevRating, k)
	}
	for i := range o.Stores {
		if st := &o.Stores[i]; st.Owner != "" {
			ps.prevRating[st.ID] = st.Rating
		}
	}
	for k := range ps.prevRev {
		delete(ps.prevRev, k)
	}
	for _, tm := range o.Teams {
		ps.prevRev[tm.Name] = tm.Revenue
	}
}

// soleSeller: every zone of the store has no other owned store (no price term for it).
func soleSeller(ix *index, st *core.Store) bool {
	if !st.ZonesKnown || len(st.Zones) == 0 {
		return false
	}
	for _, zid := range st.Zones {
		z := ix.zone[zid]
		if z == nil {
			return false
		}
		for _, sid := range z.Stores {
			if r := ix.store[sid]; sid != st.ID && r != nil && r.Owner != "" {
				return false
			}
		}
	}
	return true
}

func (m *model) calibrateScales(ix *index) {
	ps, o := m.pub, ix.o
	target := core.DefFulfillmentTarget
	for i := range o.Stores {
		st := &o.Stores[i]
		prev, ok := ps.prevRating[st.ID]
		if st.Owner == "" || !ok {
			continue
		}
		dr := st.Rating - prev
		switch {
		case o.Tick == 1 && dr < -1e-4 && st.Rating > core.DefMinRating+1e-9:
			// Empty shelves everywhere at tick 1: fulfillment 0 -> dr = -target x penalty scale.
			ps.penSamples = appendCapped(ps.penSamples, -dr/target, 64)
		case o.Tick >= 2 && dr > 1e-4 && st.Rating < core.DefMaxRating-1e-9 && prev > core.DefMinRating+1e-9 &&
			soleSeller(ix, st):
			ps.rewardSamples = appendCapped(ps.rewardSamples, dr/(1-target), 64)
		}
	}
	if v, n := modeOf(ps.penSamples); n >= 1 && v > 0 && v <= 1 && (n >= 2 || len(ps.penSamples) == 1) {
		m.penScale = v
	}
	if m.p.RewardCalibrate && o.Tick >= 2 {
		m.rewardFromLoneSellers(ix) // card #83 (learn.go)
	}
	if v, n := modeOf(ps.rewardSamples); n >= 3 && v > 0 && v <= 1 {
		m.rewardScale = v
	}
}

func appendCapped(a []float64, v float64, n int) []float64 {
	a = append(a, v)
	if len(a) > n {
		a = a[len(a)-n:]
	}
	return a
}

// modeOf is the most frequent value (to 1e-6) and its count; ties go to the larger value (a store serving
// only part of its demand scatters below the exact reward, never above it).
func modeOf(a []float64) (float64, int) {
	if len(a) == 0 {
		return 0, 0
	}
	keys := make([]int64, len(a))
	for i, v := range a {
		keys[i] = int64(math.Round(v * 1e6))
	}
	sort.Slice(keys, func(i, j int) bool { return keys[i] < keys[j] })
	best, bestN := keys[0], 0
	for i := 0; i < len(keys); {
		j := i
		for j < len(keys) && keys[j] == keys[i] {
			j++
		}
		if j-i >= bestN {
			best, bestN = keys[i], j-i
		}
		i = j
	}
	return float64(best) / 1e6, bestN
}

// rivalCustomers are the customers one store had at the shopping just done, per zone (from the ratings before it).
func (m *model) rivalCustomers(ix *index, st *core.Store) []zc {
	ps := m.pub
	var per []zc
	for _, zid := range st.Zones {
		z := ix.zone[zid]
		if z == nil {
			continue
		}
		sum := 0.0
		for _, sid := range z.Stores {
			if r := ix.store[sid]; r != nil && r.Owner != "" {
				sum += ps.prevRating[sid]
			}
		}
		per = append(per, zc{zid, core.Customers(z.Population, ps.prevRating[st.ID], sum)})
	}
	return per
}

// inferRivalPrices: for each rival house with one or two stores, the price p whose revenue p x willing(p)
// matches what its revenue grew by. Two prices give the same revenue (either side of R/2): the rival's rating
// change picks the side (price term above or below the fulfillment bonus), else the one closest to the last
// estimate, else the upper one (a seller's best price is above R/2).
func (m *model) inferRivalPrices(ix *index) {
	ps, o := m.pub, ix.o
	r := m.reservation(ix)
	hi := int64(math.Ceil(r)) - 1
	if r <= 0 || hi < 2 {
		return
	}
	stores := map[string][]*core.Store{}
	for i := range o.Stores {
		st := &o.Stores[i]
		if st.Owner == "" || st.Owner == o.Me || !st.ZonesKnown {
			continue
		}
		if _, ok := ps.prevRating[st.ID]; !ok {
			continue
		}
		stores[st.Owner] = append(stores[st.Owner], st)
	}
	cost := m.unitCost(ix)
	for _, tm := range o.Teams {
		sts := stores[tm.Name]
		prev, ok := ps.prevRev[tm.Name]
		if !ok || len(sts) == 0 || len(sts) > 2 || tm.Stores != len(sts) {
			continue
		}
		dRev := float64(tm.Revenue - prev)
		if dRev <= 0 {
			continue
		}
		var pers [][]zc
		for _, st := range sts {
			pers = append(pers, m.rivalCustomers(ix, st))
		}
		revAt := func(p int64) float64 {
			n := 0
			for _, per := range pers {
				n += m.willing(ix, per, p)
			}
			return float64(p) * float64(n)
		}
		step := int64(1)
		if hi > 2000 {
			step = hi/1000 + 1
		}
		pm, top := int64(1), -1.0
		for p := int64(1); p <= hi; p += step {
			if v := revAt(p); v > top {
				pm, top = p, v
			}
		}
		if top <= 0 || dRev > 1.15*top {
			continue // more revenue than the demand line allows: our dpc / R is off, no inference
		}
		root := func(lo, hi int64) (int64, float64) {
			bp, be := int64(-1), math.Inf(1)
			for p := lo; p <= hi; p += step {
				if e := math.Abs(revAt(p) - dRev); e < be {
					bp, be = p, e
				}
			}
			return bp, be
		}
		low, _ := root(1, pm)
		up, _ := root(pm, hi)
		pick := up
		st0 := sts[0]
		dR := st0.Rating - ps.prevRating[st0.ID]
		if dR < -0.01 {
			// Steep rating drop likely means partial stockout: revenue = p * sold < p * willing(p), so roots are biased.
			continue
		}
		term := dR - (1-core.DefFulfillmentTarget)*m.fulfillReward()
		inside := st0.Rating > core.DefMinRating+1e-9 && st0.Rating < core.DefMaxRating-1e-9 && !soleSeller(ix, st0)
		switch {
		case inside && term > 1e-4:
			// Positive price term means p < zoneAvg, NOT necessarily p < R/2! Estimate p from zoneAvg * (1 - term/scale)
			// and pick whichever revenue root is closer.
			estZone := m.p.PriorAvgFrac * r
			if last, ok := ps.inferred[st0.ID]; ok && last > 0 {
				estZone = math.Max(estZone, last)
			}
			pEst := estZone * (1 - term/m.ratingDeltaScale())
			if math.Abs(float64(low)-pEst) < math.Abs(float64(up)-pEst) {
				pick = low
			}
		case inside && term < -1e-4:
			pick = up
		default:
			if last, ok := ps.inferred[st0.ID]; ok && math.Abs(float64(low)-last) < math.Abs(float64(up)-last) {
				pick = low
			}
		}
		if pick <= 0 {
			continue
		}
		for _, st := range sts {
			if last, ok := ps.inferred[st.ID]; ok {
				ps.inferred[st.ID] = last + 0.5*(float64(pick)-last)
			} else {
				ps.inferred[st.ID] = float64(pick)
			}
		}
		if cost > 0 && float64(pick) < cost {
			ps.dumpTicks++
		}
	}
}

// rivalStorePrice is the price we believe a rival store charges: its public price (UsePublicPrice), else
// (unless publicOnly) the one inferred from its revenue (PublicCalibrate); 0 = unknown.
func (m *model) rivalStorePrice(st *core.Store, publicOnly bool) float64 {
	if m.p.UsePublicPrice && st.PublicPrice > 0 {
		return float64(st.PublicPrice)
	}
	if !publicOnly && m.p.PublicCalibrate && m.pub != nil {
		return m.pub.inferred[st.ID]
	}
	return 0
}

// zoneRivalPrice is the units-weighted average price of the other houses' stores in a zone, when every one
// of them has a known price, and the units they sell at it (0, false = some price unknown).
func (m *model) zoneRivalPrice(ix *index, z *core.Zone, rating func(int64) float64, exclude int64, publicOnly bool) (avg, units float64, ok bool) {
	r := m.reservation(ix)
	if r <= 0 {
		return 0, 0, false
	}
	sum := 0.0
	for _, sid := range z.Stores {
		if st := ix.store[sid]; st != nil && st.Owner != "" {
			sum += rating(sid)
		}
	}
	var num float64
	n := 0
	for _, sid := range z.Stores {
		st := ix.store[sid]
		if sid == exclude || st == nil || st.Owner == "" || st.Owner == ix.o.Me || ix.isMine(sid) {
			continue
		}
		p := m.rivalStorePrice(st, publicOnly)
		if p <= 0 {
			return 0, 0, false
		}
		n++
		q := float64(core.WillingDemand(core.Customers(z.Population, rating(sid), sum), m.dpc, int64(math.Round(p)), r))
		if m.p.PhantomPriceGuard && st.PublicPrice > 0 && float64(st.PublicPrice) == p {
			q *= m.soldFrac(ix, st.Owner, r) // card #97: a posted price weighs what its house really sold
		}
		num += q * p
		units += q
	}
	if n == 0 {
		return 0, 0, false
	}
	if units <= 0 {
		return 0, 0, true // every rival priced out of the market: none of them sells
	}
	return num / units, units, true
}

// isMine: one of our stores (the private feed may know it before the public one).
func (ix *index) isMine(id int64) bool {
	i := sort.Search(len(ix.owned), func(i int) bool { return ix.owned[i] >= id })
	return i < len(ix.owned) && ix.owned[i] == id
}

// salesState (card #97 PhantomPriceGuard): every house's revenue change over the last tick, from the public
// leaderboard, and per tick the share of its posted prices' revenue it really made.
type salesState struct {
	init    bool
	tick    int64
	prevRev map[string]int64
	delta   map[string]int64 // revenue made in the last tick; absent = unknown
	frac    map[string]float64
	fracAt  int64
}

// observeSales records the houses' revenue changes (once per tick; a no-op unless PhantomPriceGuard).
func (m *model) observeSales(ix *index) {
	if !m.p.PhantomPriceGuard || !m.p.UsePublicPrice {
		return
	}
	ss, o := &m.sales, ix.o
	if ss.prevRev == nil {
		ss.prevRev, ss.delta, ss.frac = map[string]int64{}, map[string]int64{}, map[string]float64{}
	}
	consecutive := ss.init && o.Phase == core.Playing && o.Tick == ss.tick+1
	for k := range ss.delta {
		delete(ss.delta, k)
	}
	for _, t := range o.Teams {
		if prev, ok := ss.prevRev[t.Name]; ok && consecutive && t.Revenue >= prev {
			ss.delta[t.Name] = t.Revenue - prev
		}
		ss.prevRev[t.Name] = t.Revenue
	}
	ss.init, ss.tick, ss.fracAt = true, o.Tick, -1
}

// soldFrac is min(1, house's revenue last tick / the revenue its stores' posted prices would have made from
// their willing demand at the public ratings): 1 when unknown. A house posting prices on empty shelves (a
// phantom price) gets ~0, so its prices drop out of the zone average as they do in the engine's.
func (m *model) soldFrac(ix *index, owner string, r float64) float64 {
	ss := &m.sales
	if ss.delta == nil {
		return 1
	}
	if ss.fracAt != ix.o.Tick {
		for k := range ss.frac {
			delete(ss.frac, k)
		}
		ss.fracAt = ix.o.Tick
	}
	if f, ok := ss.frac[owner]; ok {
		return f
	}
	f := 1.0
	if got, ok := ss.delta[owner]; ok && r > 0 {
		pred := 0.0
		for i := range ix.o.Stores {
			st := &ix.o.Stores[i]
			if st.Owner != owner || st.PublicPrice <= 0 {
				continue
			}
			for _, zid := range st.Zones {
				z := ix.zone[zid]
				if z == nil {
					continue
				}
				sum := 0.0
				for _, sid := range z.Stores {
					if x := ix.store[sid]; x != nil && x.Owner != "" {
						sum += x.Rating
					}
				}
				pred += float64(st.PublicPrice) * float64(core.WillingDemand(core.Customers(z.Population, st.Rating, sum), m.dpc, st.PublicPrice, r))
			}
		}
		if pred > 0 {
			f = math.Min(1, math.Max(0, float64(got)/pred))
		}
	}
	ss.frac[owner] = f
	return f
}
