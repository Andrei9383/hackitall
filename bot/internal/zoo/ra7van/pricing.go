package ra7van

import (
	"math"
	"sort"
)

// pricing.py: freeze / calibration perturbation / MPC / endgame / overflow dump.

type pricing struct {
	p        *Params
	w        *world
	est      *estimators
	sup      *supply
	adaptH   float64
	costMs   float64 // modelled CPython time of the current decision
	work     simWork
	nDecided int
	hSum     float64
}

func newPricing(p *Params, w *world, est *estimators, sup *supply) *pricing {
	return &pricing{p: p, w: w, est: est, sup: sup, adaptH: float64(min(p.MpcHorizonStart, p.MpcHorizonMax))}
}

func (pr *pricing) budgetMs() float64 { // pricing.py:23-27
	if pr.p.MpcBudgetAuto && pr.w.set.TickMs > 0 {
		b := pr.p.MpcBudgetFrac*float64(pr.w.set.TickMs) - 4.0*pr.p.RTTMs
		return math.Max(120, math.Min(1500, b))
	}
	return pr.p.MpcTimeBudgetMs
}

func staticOpt(u, R float64) int64 { return int64(pyRound((R + u) / 2.0)) }

// decide (pricing.py:30-47, 49-104): price and next-tick demand forecast per store.
func (pr *pricing) decide() (map[int64]int64, map[int64]int) {
	pr.costMs = 0
	prices, forecasts := map[int64]int64{}, map[int64]int{}
	pr.decide1(prices, forecasts)
	if pr.p.MpcFullHorizon {
		budget := pr.budgetMs()
		if pr.costMs > budget {
			pr.adaptH = math.Max(40, pr.adaptH*0.8)
		} else if pr.costMs < 0.5*budget {
			pr.adaptH = math.Min(float64(pr.p.MpcHorizonMax), pr.adaptH*1.1)
		}
	}
	return prices, forecasts
}

func (pr *pricing) decide1(prices map[int64]int64, forecasts map[int64]int) {
	t := pr.w.tick
	ratings := pr.w.currentRatings()
	u := pr.sup.unitCost()
	R := pr.est.reservation()
	end := pr.sup.horizonEnd()
	freeze := pr.p.FreezePrice
	for _, sid := range pr.w.myStoreIDs() {
		m := pr.w.mine[sid]
		inv := m.Stock
		shelf := m.Shelf
		if shelf == 0 {
			shelf = pr.w.stores[sid].shelf
		}
		if shelf == 0 {
			shelf = 1_000_000
		}
		in1 := pr.sup.inflow(sid, t+1)
		avail := inv + max(0, min(in1, shelf-inv))
		in2 := pr.sup.inflow(sid, t+2)
		if avail <= 0 {
			prices[sid] = freeze
			forecasts[sid] = pr.est.willingFor(sid, float64(staticOpt(u, R)), t+1, ratings)
			continue
		}
		remaining := end - t
		endgame := int64(pr.p.EndgameTicks)
		if pr.p.EndgameFrac > 0 { // v2: a share of the game, at least 5 ticks
			endgame = max(5, int64(pr.p.EndgameFrac*float64(end)))
		}
		var p int64
		if remaining <= endgame {
			p = pr.endgamePrice(sid, avail, u, R, remaining, ratings)
		} else {
			var caps []int
			if pr.p.MpcStockAware {
				cur, ok := pr.w.myPrices[sid]
				wCur := 0
				if ok && cur != 0 && cur < freeze {
					wCur = pr.est.willingFor(sid, float64(cur), t+1, ratings)
				}
				cap2 := min(shelf, max(0, avail-wCur)+max(0, in2))
				caps = []int{avail, max(cap2, 0), shelf}
			}
			p = pr.mpcPrice(sid, u, R, remaining, ratings, caps)
			if !pr.est.calibrated && t < 20 && p < freeze {
				k := (t + sid) % 3
				p = int64(pyRound(float64(p) * [3]float64{0.94, 1.0, 1.06}[k]))
			}
		}
		if pr.p.RatingContest && p < freeze && remaining > endgame { // v3 fix: contested-zone rating
			p = pr.contestPrice(sid, p, avail, u, t, end, ratings)
		}
		// overflow guard (pricing.py:85-95)
		if p < freeze && remaining > endgame {
			wp := pr.est.willingFor(sid, float64(p), t+1, ratings)
			leftover := max(0, avail-wp)
			excess := leftover + in2 - shelf
			if float64(excess) > 0.15*float64(shelf) {
				lo := math.Max(1.0, math.Max(u*1.1, 0.85*float64(p)))
				if p2 := pr.priceForVolume(sid, wp+excess, ratings, lo); p2 < p {
					p = p2
				}
			}
		}
		p = max(1, min(p, freeze))
		prices[sid] = p
		if p < freeze {
			forecasts[sid] = min(pr.est.willingFor(sid, float64(p), t+1, ratings), shelf)
		} else {
			forecasts[sid] = 0
		}
	}
}

func (pr *pricing) priceForVolume(sid int64, volume int, ratings map[int64]float64, lo float64) int64 { // 109-117
	R := pr.est.reservation()
	best := int64(R)
	for p := int64(R); p >= int64(lo); p-- {
		if pr.est.willingFor(sid, float64(p), pr.w.tick+1, ratings) >= volume {
			best = p
			break
		}
		best = p
	}
	return max(int64(lo), best)
}

func (pr *pricing) priceForVolumeMax(sid int64, volume int, ratings map[int64]float64) (int64, bool) { // 119-125
	R := pr.est.reservation()
	for p := int64(1); p < int64(R)+2; p++ {
		if pr.est.willingFor(sid, float64(p), pr.w.tick+1, ratings) <= volume {
			return p, true
		}
	}
	return 0, false
}

// endgamePrice (pricing.py:127-143).
func (pr *pricing) endgamePrice(sid int64, avail int, u, R float64, remaining int64, ratings map[int64]float64) int64 {
	pLo := pr.sup.pLo
	if pLo == 0 {
		pLo = pr.sup.horizonEnd()
	}
	mightEnd := pr.w.tick+1 >= pLo || remaining <= 2
	unitValue := u
	if mightEnd {
		unitValue = float64(pr.w.cMin())
		remaining = 1
	}
	bestP, bestV, found := int64(0), -1e18, false
	lo := max(1, int64(unitValue*0.8))
	for p := lo; p <= int64(R); p++ {
		w := pr.est.willingFor(sid, float64(p), pr.w.tick+1, ratings)
		sold := w
		if remaining <= 2 {
			sold = min(w, avail)
		}
		v := (float64(p) - unitValue) * float64(sold)
		if v > bestV {
			bestV, bestP, found = v, p, true
		}
	}
	if !found || bestP == 0 {
		return staticOpt(u, R)
	}
	return bestP
}

// buildSim (pricing.py:145-171). Returns the stores (target first is not guaranteed: index returned) and populations.
func (pr *pricing) buildSim(sid int64, u float64, ratings map[int64]float64) ([]simStore, []int, int) {
	zs := pr.w.stores[sid].zones // sorted: their set iterates small ints in order
	zIdx := map[int64]int{}
	pops := make([]int, len(zs))
	for i, z := range zs {
		zIdx[z] = i
		pops[i] = pr.w.zones[z].pop
	}
	R := pr.est.reservation()
	var stores []simStore
	seen := map[int64]bool{}
	target := -1
	for _, z := range zs {
		for _, m := range pr.w.zoneOwnedMembers(z) {
			if seen[m] {
				continue
			}
			seen[m] = true
			var mz []int
			for _, x := range pr.w.stores[m].zones {
				if i, ok := zIdx[x]; ok {
					mz = append(mz, i)
				}
			}
			rt, ok := ratings[m]
			if !ok {
				rt = 3.0
			}
			if pr.w.stores[m].owner == pr.w.me {
				price, ok := pr.w.myPrices[m]
				if !ok {
					price = staticOpt(u, R)
				}
				if price >= pr.p.FreezePrice {
					price = staticOpt(u, R)
				}
				s := simStore{sid: m, zones: mz, rating: rt, price: float64(price), fill: 1, ours: true, unitCost: u}
				if sh := pr.w.stores[m].shelf; sh > 0 {
					s.capUnits, s.hasCap = sh, true
				}
				if m == sid {
					target = len(stores)
				}
				stores = append(stores, s)
			} else {
				rp, fill, dark := pr.est.rivalView(m)
				if dark {
					rp = R * 2
				}
				stores = append(stores, simStore{sid: m, zones: mz, rating: rt, price: rp,
					fill: math.Max(0, math.Min(1, fill)), floor: math.Max(float64(pr.w.cMin())*1.05, 1.0)})
			}
		}
	}
	return stores, pops, target
}

// mpcPrice (pricing.py:173-252).
func (pr *pricing) mpcPrice(sid int64, u, R float64, remaining int64, ratings map[int64]float64, caps []int) int64 {
	stores, pops, target := pr.buildSim(sid, u, ratings)
	var H int
	if pr.p.MpcFullHorizon {
		H = max(5, min(pr.p.MpcHorizonMax, int(remaining), int(pr.adaptH)))
	} else {
		H = max(5, min(pr.p.MpcHorizon, int(remaining)))
	}
	pr.nDecided++
	pr.hSum += float64(H)
	tail := float64(max(0, int(remaining)-H))
	lo := math.Max(1.0, u*pr.p.PriceFloorMarkup)
	hi := math.Max(lo+1, R*pr.p.PriceCeilingFrac)
	n := max(4, pr.p.MpcGrid)
	if pr.p.MpcRefine {
		n = max(5, n/2)
	}
	step := (hi - lo) / float64(n-1)
	var cands []int64
	for i := 0; i < n; i++ {
		cands = append(cands, int64(pyRound(lo+(hi-lo)*float64(i)/float64(n-1))))
	}
	cur, hasCur := pr.w.myPrices[sid]
	hasCur = hasCur && cur != 0
	if hasCur && lo <= float64(cur) && float64(cur) <= hi {
		cands = append(cands, cur)
	}
	if shelf := pr.w.stores[sid].shelf; shelf > 0 {
		if pc, ok := pr.priceForVolumeMax(sid, shelf, ratings); ok && pc != 0 && lo <= float64(pc) && float64(pc) <= hi {
			cands = append(cands, pc, pc+1, pc+2)
		}
	}
	freeze := pr.p.FreezePrice
	if pr.p.DefendFreeze {
		cands = append(cands, freeze)
	}
	if target < 0 { // cannot happen: our store is owned and in its own zones
		return staticOpt(u, R)
	}
	perSim := float64(H) * (pr.p.MpcUsBase + pr.p.MpcUsPerStore*float64(len(stores))) / 1000.0

	evaluate := func(price int64) float64 {
		total := 0.0
		scen := [2][2]float64{{0.0, 1 - pr.p.RivalReactivity}, {0.6, pr.p.RivalReactivity}}
		for _, sc := range scen {
			reactive, weight := sc[0], sc[1]
			if weight <= 0 {
				continue
			}
			ss := make([]simStore, len(stores))
			copy(ss, stores)
			for i := range ss {
				if !ss[i].ours {
					ss[i].reactive = reactive
				}
			}
			simPrice := float64(price)
			if price >= freeze {
				simPrice = R * 2
			}
			ss[target].price = simPrice
			var over []float64
			if price >= freeze {
				over = make([]float64, 11)
				for i := 0; i < 10; i++ {
					over[i] = R * 2
				}
				over[10] = float64(staticOpt(u, R))
			}
			simulate(ss, pops, pr.p.AssumedDpc, R, H, target, over, caps, &pr.work)
			pr.costMs += perSim
			val, tv := 0.0, 0.0
			for i := range ss {
				if ss[i].ours { // our store + our other stores in these zones
					val += pr.work.profit[i]
					tv += pr.work.lastProf[i]
				}
			}
			total += weight * (val + pr.p.MpcTerminalWeight*tv*tail)
		}
		return total
	}
	cache := map[int64]float64{}
	ev := func(c int64) {
		if _, ok := cache[c]; !ok {
			cache[c] = evaluate(c)
		}
	}
	for _, c := range cands {
		ev(c)
	}
	if pr.p.MpcRefine {
		top, topV, ok := int64(0), 0.0, false
		keys := sortedKeys(cache)
		for _, c := range keys {
			if c < freeze && (!ok || cache[c] > topV) {
				top, topV, ok = c, cache[c], true
			}
		}
		if ok {
			for _, d := range []float64{-2 * step / 3, -step / 3, step / 3, 2 * step / 3} {
				c := int64(pyRound(float64(top) + d))
				if lo <= float64(c) && float64(c) <= hi {
					ev(c)
				}
			}
		}
	}
	// scored.sort(reverse=True): highest value, ties to the higher price
	bestP, bestV, first := int64(0), 0.0, true
	for c, v := range cache {
		if first || v > bestV || (v == bestV && c > bestP) {
			bestP, bestV, first = c, v, false
		}
	}
	if hasCur && cur < freeze {
		if curV, ok := cache[cur]; ok {
			hold := bestV <= curV*(1+pr.p.PriceChangeMinGain)+1e-9
			if pr.p.PriceHoldTicks > 0 { // v3: hold only when the gain is under a fraction of one tick's profit
				hold = bestV-curV <= pr.p.PriceHoldTicks*math.Abs(curV)/float64(max(1, remaining))+1e-9
			}
			if hold {
				bestP = cur
			}
		}
	}
	return bestP
}

func sortedKeys(m map[int64]float64) []int64 {
	out := make([]int64, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Slice(out, func(i, j int) bool { return out[i] < out[j] })
	return out
}
