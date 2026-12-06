package vortex

import (
	"math"
	"sort"

	"hackitall/bot/internal/core"
)

const maxLegalPrice = 1_000_000

type plan struct {
	per    []zc
	pool   int
	rivals int
	rating float64
	dCdr   float64
	avg    float64
	price  int64
	sales  int
	stock  int
	shelf  int
	known  bool
	vRate  float64
	ref    float64
}

func (v *Vortex) shieldPrice(ix *index) int64 {
	r := v.m.reservation(ix)
	if r <= 0 {
		return maxLegalPrice
	}
	p := int64(math.Ceil(2.0*r)) + 1
	if p > maxLegalPrice {
		p = maxLegalPrice
	}
	return p
}

func (v *Vortex) shieldFrom(ix *index) int64 {
	r := v.m.reservation(ix)
	if r <= 0 {
		return maxLegalPrice
	}
	return int64(math.Ceil(r))
}

func (v *Vortex) shieldOwned(ix *index) []core.Action {
	var acts []core.Action
	for _, id := range ix.owned {
		if v.currentPrice(ix, id) >= 0 {
			continue
		}
		if a, ok := v.setPrice(ix, id, maxLegalPrice, "shield"); ok {
			acts = append(acts, a)
		}
	}
	return acts
}

func (v *Vortex) currentPrice(ix *index, id int64) int64 {
	if p, ok := v.pendPrice[id]; ok {
		return p
	}
	if my := ix.mine[id]; my != nil && my.Price >= 0 {
		return my.Price
	}
	if p, ok := v.accPrice[id]; ok {
		return p
	}
	return -1
}

func (v *Vortex) setPrice(ix *index, id, want int64, tag string) (core.Action, bool) {
	if want == v.currentPrice(ix, id) || v.priceFails[id] >= 3 {
		return core.Action{}, false
	}
	v.pendPrice[id] = want
	return core.Action{Kind: core.SetPrice, Store: id, Price: want, Tag: tag}, true
}

func clampPrice(p int64, reservation float64) int64 {
	if top := int64(math.Ceil(reservation)) - 1; p > top {
		p = top
	}
	if p < 1 {
		p = 1
	}
	return p
}

// zview is one zone of a store as the price search sees it.
type zview struct {
	zone       int64
	pop        int
	pool       int
	rivalVol   float64
	rivalPrice float64
	rivalSumR  float64 // sum of all other owned stores' ratings in this zone (for Bellman DP)

	ownIDs   []int64
	ownCusts []int
	ownVol   float64
	ownPrice float64
}

type search struct {
	r        float64
	carry    float64
	cost     float64
	dpc      float64
	rating   float64
	h        float64
	vPerM    float64
	vRate    float64
	rivalAvg float64
	zones    []zview
	avail    int
	due2     int
	due3     int
	shelf    int
	lo, hi   int64
	shield   bool
	w, take  []int

	ref    float64
	ful    float64
	reward float64
	pen    float64
	scale  float64
	cshare float64

	// Exact Bellman continuation value V_{t+1}(r) on grid [MinRating .. MaxRating]
	bellV    []float64
	bellStep float64
	repW     float64
}

func (sr *search) bellLookup(r float64) float64 {
	if len(sr.bellV) < 2 {
		return 0
	}
	if math.IsNaN(r) || !(sr.bellStep > 0) { // card #172 crash guard: a NaN rating would index bellV at MinInt
		return sr.bellV[0]
	}
	if r <= core.DefMinRating {
		return sr.bellV[0]
	}
	if r >= core.DefMaxRating {
		return sr.bellV[len(sr.bellV)-1]
	}
	f := (r - core.DefMinRating) / sr.bellStep
	i := int(f)
	if i >= len(sr.bellV)-1 {
		return sr.bellV[len(sr.bellV)-1]
	}
	if i < 0 {
		return sr.bellV[0]
	}
	t := f - float64(i)
	return sr.bellV[i]*(1-t) + sr.bellV[i+1]*t
}

// solveBellman computes exact 1D backward-induction value function V_{t+1}(r) over rating r in [0.5, 5.0]
// for horizon H = min(ticksLeft-1, BellmanHorizon). Takes <0.08 ms and is cached across ticks.
func (v *Vortex) solveBellman(sr *search, t *track, tick int64, left int) {
	if !v.p.UseBellmanPricing || left <= 1 || sr.r <= sr.cost || len(sr.zones) == 0 {
		sr.bellV = nil
		return
	}
	// Check cache validity
	if len(t.bellNextV) > 0 && tick-t.bellTick < int64(v.p.BellmanRefresh) &&
		math.Abs(sr.rivalAvg-t.bellRival) <= 0.025*math.Max(1, t.bellRival) &&
		math.Abs(sr.cost-t.bellCost) <= 0.5 &&
		math.Abs(sr.r-t.bellRev) <= 0.5 &&
		left > 45 {
		sr.bellV = t.bellNextV
		sr.bellStep = v.p.BellmanStep
		return
	}

	step := v.p.BellmanStep
	if step < 0.05 {
		step = 0.1
	}
	nGrid := int(math.Round((core.DefMaxRating-core.DefMinRating)/step)) + 1
	H := left - 1
	if H > v.p.BellmanHorizon {
		H = v.p.BellmanHorizon
	}
	if H <= 0 {
		sr.bellV = nil
		return
	}

	// Build candidate integer prices (coarse enough for ultra-fast DP, dense around [lo, hi])
	lo, hi := sr.lo, sr.hi
	if hi < lo {
		sr.bellV = nil
		return
	}
	pStep := int64(1)
	if hi-lo > 40 {
		pStep = (hi - lo) / 36
		if pStep < 1 {
			pStep = 1
		}
	}
	var prices []int64
	for p := lo; p <= hi; p += pStep {
		prices = append(prices, p)
	}
	if len(prices) == 0 || prices[len(prices)-1] != hi {
		prices = append(prices, hi)
	}
	nP := len(prices)

	// Precompute (immediate profit, next rating index/frac) for every (grid r, candidate price p)
	prof := make([]float64, nGrid*nP)
	nextR := make([]float64, nGrid*nP)

	for gi := 0; gi < nGrid; gi++ {
		rVal := core.DefMinRating + float64(gi)*step
		if gi == nGrid-1 {
			rVal = core.DefMaxRating
		}
		// Customers per zone at rating rVal
		var zPools [4]float64
		nZ := len(sr.zones)
		if nZ > 4 {
			nZ = 4
		}
		for zi := 0; zi < nZ; zi++ {
			z := &sr.zones[zi]
			sum := rVal + z.rivalSumR
			if sum > 0 {
				zPools[zi] = float64(z.pop) * (rVal / sum) * sr.dpc
			}
		}
		for pi, p := range prices {
			pF := float64(p)
			frac := math.Max(0, 1-pF/sr.r)
			totSold := 0.0
			var take [4]float64
			for zi := 0; zi < nZ; zi++ {
				q := zPools[zi] * frac
				take[zi] = q
				totSold += q
			}
			// Shelf cap
			scaleS := 1.0
			if sr.shelf > 0 && totSold > float64(sr.shelf) {
				scaleS = float64(sr.shelf) / totSold
				totSold = float64(sr.shelf)
			}
			idx := gi*nP + pi
			prof[idx] = totSold * (pF - sr.cost)

			// Rating transition: fulfillment + price term
			dr := sr.ful
			if scaleS < 1.0 {
				// Partial fulfillment if shelf bound
				if scaleS >= core.DefFulfillmentTarget {
					dr = (scaleS - core.DefFulfillmentTarget) * sr.reward
				} else {
					dr = -(core.DefFulfillmentTarget - scaleS) * sr.pen
				}
			}
			if totSold > 0 {
				for zi := 0; zi < nZ; zi++ {
					q := take[zi] * scaleS
					z := &sr.zones[zi]
					if q <= 0 || (z.rivalVol <= 0 && z.ownVol <= 0) {
						continue
					}
					rp := sr.rivalAvg
					if z.rivalPrice > 0 {
						rp = z.rivalPrice
					}
					avg := (z.rivalVol*rp + z.ownVol*z.ownPrice + q*pF) / (z.rivalVol + z.ownVol + q)
					if avg > 0 {
						dr += (q / totSold) * ((avg - pF) / avg) * sr.scale
					}
				}
			}
			nr := rVal + dr
			if nr > core.DefMaxRating {
				nr = core.DefMaxRating
			}
			if nr < core.DefMinRating {
				nr = core.DefMinRating
			}
			nextR[idx] = nr
		}
	}

	// Backward induction for H steps
	vCur := make([]float64, nGrid)
	vNext := make([]float64, nGrid)
	invStep := 1.0 / step
	const (
		defaultGamma = 0.9992
	)
	gamma := v.p.BellmanGamma
	if gamma <= 0 || gamma > 1 {
		gamma = defaultGamma
	}

	for stepT := 0; stepT < H; stepT++ {
		for gi := 0; gi < nGrid; gi++ {
			best := -1e18
			baseIdx := gi * nP
			for pi := 0; pi < nP; pi++ {
				nr := nextR[baseIdx+pi]
				f := (nr - core.DefMinRating) * invStep
				loI := int(f)
				var cont float64
				if loI >= nGrid-1 {
					cont = vNext[nGrid-1]
				} else if loI < 0 {
					cont = vNext[0]
				} else {
					w := f - float64(loI)
					cont = vNext[loI]*(1-w) + vNext[loI+1]*w
				}
				val := prof[baseIdx+pi] + gamma*cont
				if val > best {
					best = val
				}
			}
			vCur[gi] = best
		}
		copy(vNext, vCur)
	}

	// Cache V_{t+1}(r) (subtract baseline at MinRating to keep numbers small & well-conditioned)
	base0 := vNext[0]
	for gi := range vNext {
		vNext[gi] -= base0
	}
	t.bellTick = tick
	t.bellRival = sr.rivalAvg
	t.bellCost = sr.cost
	t.bellRev = sr.r
	t.bellLeft = left
	t.bellNextV = append(t.bellNextV[:0], vNext...)
	sr.bellV = t.bellNextV
	sr.bellStep = step
}

func (v *Vortex) newSearch(o *core.Obs, ix *index, id int64, pl *plan) *search {
	t := v.m.track(id)
	r, c := v.m.reservation(ix), v.m.unitCost(ix)
	left := v.m.ticksLeft(o)
	// When T is soft-estimated and SoftEndgamePrice is off, keep horizon long
	if _, known, soft := v.m.horizon(o); soft && !known && !v.p.SoftEndgamePrice && left < 120 {
		left = 120
	}
	sr := &search{
		r: r, carry: c, cost: c, dpc: v.m.dpc, rating: pl.rating, avail: -1, shelf: pl.shelf,
		reward: v.m.fulfillReward(), pen: v.m.stockoutPen(), scale: v.m.ratingDeltaScale(),
		ref: pl.ref, repW: v.p.RepWeight,
	}
	sr.ful = (1 - core.DefFulfillmentTarget) * sr.reward
	last := v.m.lastTick(o)
	if last && ix.minPrice > 0 {
		sr.carry = float64(ix.minPrice)
	}
	sr.shield = !last
	h := float64(left - 1)
	if capH := float64(v.p.BellmanHorizon); h > capH {
		h = capH
	}
	if left > 1 && h > 0 {
		sr.h = h
	}
	sr.vPerM = v.p.RepWeight * pl.dCdr

	sr.rivalAvg = t.rivalAvg
	if sr.rivalAvg <= 0 {
		sr.rivalAvg = v.p.PriorAvgFrac * r
	}
	st := ix.store[id]
	ratingOf := func(sid int64) float64 {
		if sid == id {
			return pl.rating
		}
		if my := ix.mine[sid]; my != nil && my.Rating > 0 {
			return my.Rating
		}
		if x := ix.store[sid]; x != nil {
			return x.Rating
		}
		return 0
	}

	pubNum, pubPool := 0.0, 0.0
	activeRivalsTotal := 0
	for _, z := range pl.per {
		zv := zview{zone: z.zone, pool: core.JavaRound(float64(z.cust) * v.m.dpc)}
		zn := ix.zone[z.zone]
		if zn == nil || st == nil || r <= 0 {
			sr.zones = append(sr.zones, zv)
			continue
		}
		zv.pop = zn.Population
		sum := 0.0
		rivSumR := 0.0
		activeRivR := 0.0
		for _, sid := range zn.Stores {
			x := ix.store[sid]
			if sid == id || ix.isMine(sid) || (x != nil && x.Owner != "") {
				rr := ratingOf(sid)
				sum += rr
				if sid != id {
					rivSumR += rr
				}
			}
		}
		zv.rivalSumR = rivSumR
		for _, sid := range zn.Stores {
			x := ix.store[sid]
			switch {
			case sid == id:
			case ix.isMine(sid):
				c2 := core.Customers(zn.Population, ratingOf(sid), sum)
				zv.ownIDs = append(zv.ownIDs, sid)
				zv.ownCusts = append(zv.ownCusts, c2)
			case x != nil && x.Owner != "":
				if !v.m.isRivalStoreInactive(x) {
					activeRivR += ratingOf(sid)
					activeRivalsTotal++
				}
			}
		}
		if activeRivR > 0 && !t.noComp && sum > 0 {
			rp := sr.rivalAvg
			pubUnits, pubOK := 0.0, false
			var zp float64
			if zp, pubUnits, pubOK = v.m.zonePublicRivalPrice(ix, zn, ratingOf, id); pubOK {
				zv.rivalPrice, rp = zp, zp
				if zp > 0 {
					pubNum += float64(zv.pool) * zp
					pubPool += float64(zv.pool)
				}
			}
			if pubOK {
				zv.rivalVol = pubUnits
			} else {
				activeCust := float64(zn.Population) * (activeRivR / sum)
				zv.rivalVol = activeCust * v.m.dpc * math.Max(0.02, 1-rp/r)
			}
		}
		v.refreshOwn(sr, &zv)
		sr.zones = append(sr.zones, zv)
	}
	if pubPool > 0 {
		sr.rivalAvg = pubNum / pubPool
	}
	pl.avg = sr.rivalAvg
	sort.Slice(sr.zones, func(a, b int) bool { return sr.zones[a].zone < sr.zones[b].zone })
	sr.w, sr.take = make([]int, len(sr.zones)), make([]int, len(sr.zones))
	tot, con := 0.0, 0.0
	for _, z := range sr.zones {
		tot += float64(z.pool)
		if z.rivalVol > 0 {
			con += float64(z.pool)
		}
	}
	if tot > 0 {
		sr.cshare = con / tot
	}

	sr.hi = int64(math.Ceil(r)) - 1
	sr.lo = 1
	if activeRivalsTotal > 0 && !t.noComp {
		floor := math.Max(sr.carry*(1+v.p.MinMargin), sr.rivalAvg*(1-v.p.MaxUndercut))
		sr.lo = int64(math.Ceil(floor))
	}
	if sr.lo < 1 {
		sr.lo = 1
	}
	if sr.lo > sr.hi {
		sr.lo = sr.hi
	}

	// Solve (or load cached) exact Bellman value function for this store!
	v.solveBellman(sr, t, o.Tick, left)
	return sr
}

func (v *Vortex) refreshOwn(sr *search, zv *zview) {
	zv.ownVol, zv.ownPrice = 0, 0
	if len(zv.ownIDs) == 0 || sr.r <= 0 {
		return
	}
	num := 0.0
	for i, o2 := range zv.ownIDs {
		p2, ok := v.assume[o2]
		if !ok || p2 <= 0 || float64(p2) >= sr.r {
			continue
		}
		u := float64(core.WillingDemand(zv.ownCusts[i], sr.dpc, p2, sr.r))
		zv.ownVol += u
		num += u * float64(p2)
	}
	if zv.ownVol > 0 {
		zv.ownPrice = num / zv.ownVol
	}
}

func (sr *search) margin(p float64) float64 {
	if sr.r <= 0 {
		return 0
	}
	return math.Max(0, sr.dpc*math.Max(0, 1-p/sr.r)*(p-sr.cost))
}

func (sr *search) ratingDelta(p int64, willing, sold int) float64 {
	d := core.FulfillmentDelta(willing, sold, core.DefFulfillmentTarget, sr.reward, sr.pen)
	if sold > 0 {
		for i, z := range sr.zones {
			q := float64(sr.take[i])
			if q == 0 || (z.rivalVol <= 0 && z.ownVol <= 0) {
				continue
			}
			rp := sr.rivalAvg
			if z.rivalPrice > 0 {
				rp = z.rivalPrice
			}
			avg := (z.rivalVol*rp + z.ownVol*z.ownPrice + q*float64(p)) / (z.rivalVol + z.ownVol + q)
			if avg <= 0 {
				continue
			}
			d += q / float64(sold) * (avg - float64(p)) / avg * sr.scale
		}
	}
	return d
}

func (sr *search) eval(p int64, shield bool) (score float64, willing, sold int) {
	if !shield {
		frac := 1.0
		if sr.r > 0 {
			frac = math.Max(0, 1-float64(p)/sr.r)
		}
		for i, z := range sr.zones {
			w := core.JavaRound(float64(z.pool) * frac)
			if w > z.pool {
				w = z.pool
			}
			sr.w[i] = w
			willing += w
		}
		stock := willing
		if sr.avail >= 0 && sr.avail < stock {
			stock = sr.avail
		}
		allocUnits(stock, sr.w, sr.take)
		for _, q := range sr.take {
			sold += q
		}
	}
	score = float64(sold) * (float64(p) - sr.carry)
	if sr.avail >= 0 && sr.shelf > 0 {
		if lost := sr.avail - sold + sr.due2 - sr.shelf; lost > 0 {
			score -= float64(lost) * sr.carry
		}
		if sr.due3 > 0 {
			s2 := minInt(sr.shelf, sr.avail-sold+sr.due2)
			if s2 -= sold; s2 < 0 {
				s2 = 0
			}
			if lost := s2 + sr.due3 - sr.shelf; lost > 0 {
				score -= 0.5 * float64(lost) * sr.carry
			}
		}
	}
	if sr.h <= 0 || willing == 0 {
		return score, willing, sold
	}
	d := sr.ratingDelta(p, willing, sold)
	nextR := math.Min(core.DefMaxRating, math.Max(core.DefMinRating, sr.rating+d))
	if len(sr.bellV) >= 2 {
		// Exact Bellman continuation value difference!
		score += sr.repW * (sr.bellLookup(nextR) - sr.bellLookup(sr.rating))
	} else if sr.vRate > 0 {
		gain := nextR - sr.rating
		if gain < 0 && sold == willing && sr.rating >= core.DefMaxRating-0.05 {
			lin := -gain * sr.h
			g := sr.ful
			if sr.rivalAvg > 0 && sr.ref > sr.rivalAvg*1.02 {
				g += sr.scale * sr.cshare * (sr.rivalAvg - sr.ref) / sr.rivalAvg
			}
			if g > 1e-4 {
				lin = math.Min(lin, gain*gain/(2*g))
			}
			score -= sr.vRate * lin
		} else {
			score += sr.vRate * gain * sr.h
		}
	}
	return score, willing, sold
}

func (sr *search) span() (lo, hi, step int64) {
	lo, hi, step = sr.lo, sr.hi, 1
	if sr.avail >= 0 && sr.shelf > 0 && lo > 1 {
		if _, _, sold := sr.eval(lo, false); sr.avail-sold+sr.due2 > sr.shelf {
			lo = 1
		}
	}
	if n := hi - lo + 1; n > 240 {
		step = n/120 + 1
	}
	return lo, hi, step
}

func (sr *search) scan(lo, hi, step int64, try func(int64), cur func() int64) {
	for p := lo; p <= hi; p += step {
		try(p)
	}
	if step > 1 {
		if c := cur(); c > 0 {
			for p := maxInt64(lo, c-step); p <= minInt64(hi, c+step); p++ {
				try(p)
			}
		}
	}
}

func (sr *search) best() (price int64, shield bool) {
	bestScore := math.Inf(-1)
	price = -1
	bestSold := 0
	lo, hi, step := sr.span()
	sr.scan(lo, hi, step, func(p int64) {
		if sc, w, sold := sr.eval(p, false); w > 0 && sc > bestScore {
			bestScore, price, bestSold = sc, p, sold
		}
	}, func() int64 { return price })
	short := sr.avail >= 0 && bestSold >= sr.avail
	if price < 0 || (sr.shield && short) {
		if sc, _, _ := sr.eval(0, true); price < 0 || sc > bestScore {
			return 0, true
		}
	}
	return price, false
}

func (v *Vortex) planPrice(o *core.Obs, ix *index, id int64, pl *plan) {
	r := v.m.reservation(ix)
	if r <= 0 {
		pl.price = v.shieldPrice(ix)
		return
	}
	t := v.m.track(id)
	if t.refTick != o.Tick {
		t.refTick, t.refStart = o.Tick, t.ref
	}
	sr := v.newSearch(o, ix, id, pl)
	sr.shield = false
	ref := t.refStart
	if ref <= 0 {
		ref = v.m.monopolyPrice(ix)
	}
	price := int64(-1)
	iters := 4
	if len(sr.bellV) >= 2 {
		iters = 1 // Bellman value function doesn't need ref fixed-point iteration
	}
	for i := 0; i < iters; i++ {
		sr.vRate, sr.ref = sr.vPerM*sr.margin(ref), ref
		p, _ := sr.best()
		if p < 0 || p == price {
			break
		}
		price = p
		ref = (ref + float64(p)) / 2
	}
	if price < 0 {
		price = clampPrice(int64(math.Round(v.m.monopolyPrice(ix))), r)
	}
	t.ref = ref
	pl.vRate, pl.ref = sr.vRate, sr.ref
	pl.price = clampPrice(price, r)
	pl.sales = v.m.willing(ix, pl.per, pl.price)
}

func (v *Vortex) plans(o *core.Obs, ix *index) map[int64]*plan {
	out := map[int64]*plan{}
	for k := range v.assume {
		delete(v.assume, k)
	}
	for _, id := range ix.owned {
		pl := &plan{rating: core.DefInitialRating}
		if st := ix.store[id]; st != nil {
			pl.rating, pl.shelf = st.Rating, st.Shelf
		}
		if my := ix.mine[id]; my != nil {
			pl.known, pl.stock, pl.rating = true, my.Stock, my.Rating
			if my.Shelf > 0 {
				pl.shelf = my.Shelf
			}
		}
		if pl.rating <= 0 {
			pl.rating = core.DefInitialRating
		}
		if st := ix.store[id]; st != nil && len(st.Zones) > 0 {
			pl.per, _, pl.dCdr, pl.rivals = v.m.customers(ix, st, pl.rating)
		} else {
			pl.per = []zc{{-1, int(math.Round(v.m.neutralCustomers(ix)))}}
		}
		pl.pool = v.m.pool(pl.per)
		v.planPrice(o, ix, id, pl)
		v.assume[id] = pl.price
		out[id] = pl
	}
	for _, g := range v.ownGroups(ix) {
		for _, id := range g {
			if pl := out[id]; pl != nil {
				v.planPrice(o, ix, id, pl)
				v.assume[id] = pl.price
			}
		}
	}
	return out
}

func (v *Vortex) ownGroups(ix *index) [][]int64 {
	if len(ix.owned) < 2 {
		return nil
	}
	parent := map[int64]int64{}
	var find func(int64) int64
	find = func(a int64) int64 {
		if p, ok := parent[a]; ok && p != a {
			r := find(p)
			parent[a] = r
			return r
		}
		return a
	}
	for _, id := range ix.owned {
		parent[id] = id
	}
	for _, z := range ix.o.Zones {
		first := int64(-1)
		for _, sid := range z.Stores {
			if !ix.isMine(sid) {
				continue
			}
			if first < 0 {
				first = sid
				continue
			}
			if a, b := find(first), find(sid); a != b {
				if a < b {
					parent[b] = a
				} else {
					parent[a] = b
				}
			}
		}
	}
	byRoot := map[int64][]int64{}
	for _, id := range ix.owned {
		r := find(id)
		byRoot[r] = append(byRoot[r], id)
	}
	var out [][]int64
	for _, id := range ix.owned {
		if g := byRoot[id]; len(g) >= 2 && g[0] == id {
			out = append(out, g)
		}
	}
	return out
}

func (v *Vortex) finalSearch(o *core.Obs, ix *index, id int64, pl *plan) (*search, int) {
	avail := pl.stock + v.dueNext(o, id)
	if pl.shelf > 0 && avail > pl.shelf {
		avail = pl.shelf
	}
	if avail <= 0 || v.m.reservation(ix) <= 0 {
		return nil, avail
	}
	sr := v.newSearch(o, ix, id, pl)
	sr.avail, sr.due2, sr.due3, sr.vRate, sr.ref = avail, v.dueAfter(o, id), v.dueThird(o, id), pl.vRate, pl.ref
	// Anti-deadlock: if cash is critically low and we have stock on the shelf, NEVER shield (sell to generate cash!).
	if v.p.LowCashNoShield > 0 && o.Balance < v.p.LowCashNoShield && avail > 0 {
		sr.shield = false
	}
	// Card #175 cash-shield deadlock: shielding only pays while more stock is on its way. With low cash and no
	// units coming for this store (no active, queued or just-signed contract), the shelf can never grow, so a shield
	// would hold the stock (and the game) forever: sell it instead (x-s40g12 game 17: 60 units at the shield price
	// and 245 cash from tick 6 to tick 110).
	if v.p.StarveNoShield > 0 && avail > 0 && o.Balance < v.p.StarveNoShield && !v.incoming(o, id) {
		sr.shield = false
		v.rep["starve_unshield"]++
	}
	return sr, avail
}

func (v *Vortex) finishPrice(o *core.Obs, ix *index, id int64, pl *plan, sr *search, avail int, price int64, shield bool) int64 {
	r := v.m.reservation(ix)
	t := v.m.track(id)
	if n := v.p.NoSaleRescue; n > 0 && t.noSale >= n {
		if safe := clampPrice(int64(math.Round(v.m.monopolyPrice(ix))), r); shield || price > safe {
			price, shield = safe, false
		}
	}
	// NoSaleDescent
	floor := ix.minPrice + 1
	if t.descentFrom > 0 && t.descentFrom > floor && t.noSale >= 1 {
		c := floor + int64(math.Floor(0.8*float64(t.descentFrom-floor)))
		if c < t.descentFrom && (shield || price > c) {
			price, shield = c, false
		}
	}
	if shield {
		return v.shieldPrice(ix)
	}

	probed := false
	if !v.m.calibrated && v.p.ProbeTicks > 0 && v.p.ProbeSpread > 0 {
		if t.probeTick == o.Tick && t.probePrice > 0 {
			price, probed = t.probePrice, true
		} else if t.probes < v.p.ProbeTicks {
			f := 1 - v.p.ProbeSpread
			if t.probes%2 == 1 {
				f = 1 + v.p.ProbeSpread
			}
			if cand := clampPrice(int64(math.Round(float64(price)*f)), r); v.m.willing(ix, pl.per, cand) < avail {
				price, probed = cand, true
				t.probes++
				t.probeTick, t.probePrice = o.Tick, cand
			}
		}
	}

	// Active Cap-Edge Probing: when pinned at rating 5.0 for CapProbeInterval ticks and below monopoly price,
	// step up +1/+2 to un-censor rivalAvg (catches rising field prices in late game!).
	if !probed && v.p.CapProbeEnabled && !v.m.lastTick(o) && sr.cshare > 0 &&
		pl.rating >= core.DefMaxRating-1e-9 && t.capTicks >= v.p.CapProbeInterval &&
		o.Tick-t.capProbeTick >= int64(v.p.CapProbeInterval) {
		mono := int64(math.Round(v.m.monopolyPrice(ix)))
		step := t.capProbeStep
		if step < 1 {
			step = 1
		}
		cand := price + step
		if cand > mono {
			cand = mono
		}
		if cand > price && cand <= sr.hi && v.m.willing(ix, pl.per, cand) < avail {
			price = cand
			t.capProbeTick = o.Tick
			t.capProbePrice = cand
			v.rep["cap_probes"]++
		}
	}
	return clampPrice(price, r)
}

func (v *Vortex) jointPrices(o *core.Obs, ix *index, plans map[int64]*plan, group []int64) map[int64]int64 {
	type member struct {
		id     int64
		pl     *plan
		sr     *search
		avail  int
		price  int64
		shield bool
	}
	out := map[int64]int64{}
	var ms []*member
	for _, id := range group {
		pl := plans[id]
		if pl == nil {
			continue
		}
		sr, avail := v.finalSearch(o, ix, id, pl)
		if sr == nil {
			out[id] = maxLegalPrice
			v.assume[id] = out[id]
			continue
		}
		ms = append(ms, &member{id: id, pl: pl, sr: sr, avail: avail})
	}
	refresh := func() {
		for _, m := range ms {
			for i := range m.sr.zones {
				v.refreshOwn(m.sr, &m.sr.zones[i])
			}
		}
	}
	refresh()
	for _, m := range ms {
		m.price, m.shield = m.sr.best()
		if m.shield {
			v.assume[m.id] = v.shieldPrice(ix)
		} else {
			v.assume[m.id] = m.price
		}
	}
	total := func() float64 {
		refresh()
		sum := 0.0
		for _, m := range ms {
			if !m.shield {
				sc, _, _ := m.sr.eval(m.price, false)
				sum += sc
			}
		}
		return sum
	}
	for pass := 0; pass < 3; pass++ {
		changed := false
		for _, a := range ms {
			if a.shield {
				continue
			}
			start := a.price
			bestP, bestS := a.price, total()
			lo, hi, step := a.sr.span()
			a.sr.scan(lo, hi, step, func(p int64) {
				scA, w, _ := a.sr.eval(p, false)
				if w <= 0 {
					return
				}
				a.price, v.assume[a.id] = p, p
				sum := 0.0
				for _, m := range ms {
					if m.shield {
						continue
					}
					if m == a {
						sum += scA
						continue
					}
					for i := range m.sr.zones {
						v.refreshOwn(m.sr, &m.sr.zones[i])
					}
					sc, _, _ := m.sr.eval(m.price, false)
					sum += sc
				}
				if sum > bestS+1e-9 {
					bestS, bestP = sum, p
				}
			}, func() int64 { return bestP })
			a.price, v.assume[a.id] = bestP, bestP
			changed = changed || bestP != start
		}
		if !changed {
			break
		}
	}
	refresh()
	for _, m := range ms {
		out[m.id] = v.finishPrice(o, ix, m.id, m.pl, m.sr, m.avail, m.price, m.shield)
	}
	return out
}

func (v *Vortex) pricing(o *core.Obs, ix *index, plans map[int64]*plan) []core.Action {
	joint := map[int64]int64{}
	for _, g := range v.ownGroups(ix) {
		for id, p := range v.jointPrices(o, ix, plans, g) {
			joint[id] = p
		}
	}
	var acts []core.Action
	for _, id := range ix.owned {
		pl := plans[id]
		if pl == nil {
			continue
		}
		price, ok := joint[id]
		if !ok {
			sr, avail := v.finalSearch(o, ix, id, pl)
			if sr == nil {
				price = maxLegalPrice
			} else {
				p, sh := sr.best()
				price = v.finishPrice(o, ix, id, pl, sr, avail, p, sh)
			}
		}
		if a, ok := v.setPrice(ix, id, price, "price"); ok {
			acts = append(acts, a)
		}
	}
	return acts
}

func allocUnits(stock int, demand, out []int) {
	var total int64
	for i, d := range demand {
		total += int64(d)
		out[i] = 0
	}
	if total == 0 || stock <= 0 {
		return
	}
	avail := int64(stock)
	if avail > total {
		avail = total
	}
	if avail == total {
		copy(out, demand)
		return
	}
	left := avail
	var rem [8]int64
	rems := rem[:0]
	for i, d := range demand {
		num := avail * int64(d)
		out[i] = int(num / total)
		left -= int64(out[i])
		rems = append(rems, num%total)
	}
	for ; left > 0; left-- {
		bi := -1
		for i, r := range rems {
			if r >= 0 && (bi < 0 || r > rems[bi]) {
				bi = i
			}
		}
		if bi < 0 {
			break
		}
		out[bi]++
		rems[bi] = -1
	}
}
