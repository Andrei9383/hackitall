package ra7van

import "math"

// estimators.py: demand per customer and k from our own sales, zone average prices from our rating changes,
// rival prices and service from theirs.

type saleObs struct {
	pools []int // customers per zone
	price float64
	sold  int
	bound bool
}

type rivalEst struct {
	price    float64
	hasPrice bool
	dark     bool
}

type estimators struct {
	p          *Params
	w          *world
	obs        []saleObs
	dpc, k     float64
	calibrated bool
	zoneAvg    map[int64]float64
	rival      map[int64]*rivalEst
	teamFill   map[string]float64
}

func newEstimators(p *Params, w *world) *estimators {
	return &estimators{p: p, w: w, dpc: p.AssumedDpc, k: p.AssumedK, zoneAvg: map[int64]float64{},
		rival: map[int64]*rivalEst{}, teamFill: map[string]float64{}}
}

func (e *estimators) reservation() float64 { return e.k * e.w.avgWholesale() }

type zc struct {
	zone int64
	cust int
}

// customersByZone (estimators.py:66-78).
func (e *estimators) customersByZone(sid int64, ratings map[int64]float64) []zc {
	st := e.w.stores[sid]
	var out []zc
	var rs []float64
	var cust []int
	for _, zid := range st.zones { // sorted
		members := e.w.zoneOwnedMembers(zid)
		idx := -1
		rs = rs[:0]
		for i, m := range members {
			if m == sid {
				idx = i
			}
			r, ok := ratings[m]
			if !ok {
				r = e.w.stores[m].rating
			}
			rs = append(rs, r)
		}
		if idx < 0 {
			continue
		}
		cust = customersSplit(e.w.zones[zid].pop, rs, cust)
		out = append(out, zc{zid, cust[idx]})
	}
	return out
}

// willingFor (estimators.py:80-83); ratings nil = ratingsAt(t).
func (e *estimators) willingFor(sid int64, price float64, t int64, ratings map[int64]float64) int {
	if ratings == nil {
		ratings = e.w.ratingsAt(t)
	}
	R := e.reservation()
	n := 0
	for _, c := range e.customersByZone(sid, ratings) {
		n += willingUnits(jround(float64(c.cust)*e.dpc), price, R)
	}
	return n
}

// updateAfterTick (estimators.py:86-108).
func (e *estimators) updateAfterTick(t int64, delivered map[int64]int) {
	invNow, invPrev := e.w.invHist[t], e.w.invHist[t-1]
	prices := e.w.priceHist[t]
	sold := map[int64]int{}
	for _, sid := range e.w.myStoreIDs() {
		now, ok := invNow[sid]
		if !ok {
			continue
		}
		s := max(0, invPrev[sid]+delivered[sid]-now)
		sold[sid] = s
		price, ok := prices[sid]
		if !ok {
			price = e.w.myPrices[sid]
		}
		cz := e.customersByZone(sid, e.w.ratingsAt(t))
		if len(cz) == 0 || price >= e.p.FreezePrice {
			continue
		}
		pools := make([]int, len(cz))
		for i, c := range cz {
			pools[i] = c.cust
		}
		e.obs = append(e.obs, saleObs{pools, float64(price), s, now == 0})
	}
	if len(e.obs) > 400 {
		e.obs = e.obs[len(e.obs)-400:]
	}
	e.fitDemand()
	e.updateZoneAvgs(t, sold)
	e.updateRivals(t)
}

// fitDemand (estimators.py:110-148).
func (e *estimators) fitDemand() {
	var xs []saleObs
	for _, o := range e.obs {
		if !o.bound && o.sold > 0 {
			xs = append(xs, o)
		}
	}
	if len(xs) < 3 {
		return
	}
	var scc, scp, spp, scy, spy float64
	prices := map[int]bool{}
	for _, o := range xs {
		C := 0.0
		for _, p := range o.pools {
			C += float64(p)
		}
		x1, x2, y := C, -C*o.price, float64(o.sold)
		scc += x1 * x1
		scp += x1 * x2
		spp += x2 * x2
		scy += x1 * y
		spy += x2 * y
		prices[pyRound(o.price)] = true
	}
	W := e.w.avgWholesale()
	det := scc*spp - scp*scp
	if len(prices) >= 2 && math.Abs(det) > 1e-9 {
		a := (scy*spp - scp*spy) / det
		b := (scc*spy - scp*scy) / det
		if a > 0.05 && b > 1e-6 {
			R := a / b
			k := e.k
			if W > 0 {
				k = R / W
			}
			if k >= 1.0 && k <= 12.0 && a >= 0.1 && a <= 10.0 {
				if e.calibrated {
					e.dpc = 0.7*e.dpc + 0.3*a
					e.k = 0.7*e.k + 0.3*k
				} else {
					e.dpc, e.k = a, k
				}
				e.calibrated = true
				return
			}
		}
	}
	num, den := 0.0, 0.0
	for _, o := range xs {
		num += float64(o.sold)
		C := 0.0
		for _, p := range o.pools {
			C += float64(p)
		}
		den += C * math.Max(1e-6, 1.0-o.price/e.reservation())
	}
	if den > 0 {
		if a := num / den; a >= 0.1 && a <= 10.0 {
			e.dpc = 0.8*e.dpc + 0.2*a
		}
	}
}

// updateZoneAvgs (estimators.py:150-186).
func (e *estimators) updateZoneAvgs(t int64, sold map[int64]int) {
	rp, rn := e.w.ratingHist[t-1], e.w.ratingHist[t]
	if len(rp) == 0 || len(rn) == 0 {
		return
	}
	priceMap, invNow := e.w.priceHist[t], e.w.invHist[t]
	for _, sid := range e.w.myStoreIDs() {
		s, ok := sold[sid]
		if !ok || s <= 0 {
			continue
		}
		r0, ok0 := rp[sid]
		r1, ok1 := rn[sid]
		if !ok0 || !ok1 || invNow[sid] <= 0 {
			continue
		}
		if r1 >= ruleRMax-1e-9 || r1 <= ruleRMin+1e-9 {
			continue
		}
		price := float64(priceMap[sid])
		if price <= 0 {
			continue
		}
		willing := max(e.willingFor(sid, price, t, nil), s)
		F := fulfillmentDelta(willing, s)
		pr := (r1 - r0) - F
		var zones []int64
		for _, c := range e.customersByZone(sid, e.w.ratingsAt(t)) {
			zones = append(zones, c.zone)
		}
		x := pr / ruleDelta
		if x >= 0.999 {
			continue
		}
		if math.Abs(pr) < 1e-7 {
			othersSold := false
			for _, z := range zones {
				for _, m := range e.w.zoneOwnedMembers(z) {
					if m != sid && e.teamRevenueDelta(e.w.stores[m].owner, t) > 0 {
						othersSold = true
					}
				}
			}
			if !othersSold {
				continue
			}
		}
		avg := price / (1.0 - x)
		for _, z := range zones {
			if old, ok := e.zoneAvg[z]; ok {
				e.zoneAvg[z] = 0.5*old + 0.5*avg
			} else {
				e.zoneAvg[z] = avg
			}
		}
	}
}

func (e *estimators) teamRevenueDelta(team string, t int64) int64 {
	if team == "" {
		return 0
	}
	a, ok1 := e.w.lbHist[t][team]
	b, ok2 := e.w.lbHist[t-1][team]
	if !ok1 || !ok2 {
		return 0
	}
	return a.revenue - b.revenue
}

// updateRivals (estimators.py:197-247).
func (e *estimators) updateRivals(t int64) {
	rp, rn := e.w.ratingHist[t-1], e.w.ratingHist[t]
	if len(rp) == 0 || len(rn) == 0 {
		return
	}
	mine := map[int64]bool{}
	for _, sid := range e.w.myStoreIDs() {
		mine[sid] = true
	}
	relevantSet := map[int64]bool{}
	for sid := range mine {
		for _, z := range e.w.stores[sid].zones {
			for _, m := range e.w.zoneOwnedMembers(z) {
				if !mine[m] {
					relevantSet[m] = true
				}
			}
		}
	}
	var relevant []int64
	for _, sid := range e.w.storeIDs {
		if relevantSet[sid] {
			relevant = append(relevant, sid)
		}
	}
	R := e.reservation()
	for _, j := range relevant {
		r0, ok0 := rp[j]
		r1, ok1 := rn[j]
		if !ok0 || !ok1 {
			continue
		}
		est := e.rival[j]
		if est == nil {
			est = &rivalEst{}
			e.rival[j] = est
		}
		sum, k := 0.0, 0
		for _, z := range e.w.stores[j].zones {
			if a, ok := e.zoneAvg[z]; ok {
				sum += a
				k++
			}
		}
		if k == 0 {
			continue
		}
		avg := sum / float64(k)
		dr := r1 - r0
		clamped := r1 >= ruleRMax-1e-9 || r1 <= ruleRMin+1e-9
		if math.Abs(dr) < 1e-9 && !clamped {
			est.dark = true
			continue
		}
		est.dark = false
		if clamped {
			continue
		}
		fill, ok := e.teamFill[e.w.stores[j].owner]
		if !ok {
			fill = 1.0
		}
		F := maxFulfillmentBonus
		if fill < 0.999 {
			F = fulfillmentDelta(1000, int(1000*fill))
		}
		p := avg * (1.0 - (dr-F)/ruleDelta)
		p = math.Min(math.Max(p, 0.0), R*1.2)
		if est.hasPrice {
			est.price = 0.6*est.price + 0.4*p
		} else {
			est.price, est.hasPrice = p, true
		}
	}
	// pass 2: team service level from public revenue
	byTeam := map[string]bool{}
	var teams []string
	for _, j := range relevant {
		if tm := e.w.stores[j].owner; tm != "" && !byTeam[tm] {
			byTeam[tm] = true
			teams = append(teams, tm)
		}
	}
	for _, team := range teams {
		rev := e.teamRevenueDelta(team, t)
		expected, known := 0.0, true
		for _, j := range e.w.storeIDs {
			if e.w.stores[j].owner != team {
				continue
			}
			r := e.rival[j]
			if r == nil || !r.hasPrice {
				known = false
				break
			}
			expected += r.price * float64(e.willingFor(j, r.price, t, nil))
		}
		if known && expected > 1 {
			fill := math.Max(0, math.Min(1, float64(rev)/expected))
			old, ok := e.teamFill[team]
			if !ok {
				old = 1.0
			}
			e.teamFill[team] = 0.6*old + 0.4*fill
		}
	}
}

// rivalView (estimators.py:249-257): (price, fill, dark).
func (e *estimators) rivalView(j int64) (float64, float64, bool) {
	R := e.reservation()
	fill, ok := e.teamFill[e.w.stores[j].owner]
	if !ok {
		fill = 1.0
	}
	r := e.rival[j]
	if r == nil || !r.hasPrice {
		sum, k := 0.0, 0
		for _, z := range e.w.stores[j].zones {
			if a, ok := e.zoneAvg[z]; ok {
				sum += a
				k++
			}
		}
		p := (R + float64(e.w.cMin())) / 2.0
		if k > 0 {
			p = sum / float64(k)
		}
		return p, fill, r != nil && r.dark
	}
	return r.price, fill, r.dark
}
