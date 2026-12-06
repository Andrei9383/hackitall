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
	zone         int64
	pop          int
	pool         int
	rivalVol     float64
	rivalPrice   float64
	rivalSumR    float64 // sum of all other owned stores' ratings in this zone (for Bellman DP)
	actRivSumR   float64 // card #174: sum of ACTIVE rival stores' ratings in this zone
	deadSumR     float64 // card #174: rivalSumR - actRivSumR (inactive rivals + our other stores)
	actRivN      float64 // card #174: count of active rival stores
	actRivWeight float64 // card #174: avg zone-volume weight w_j in (0,1] of active rivals in this zone
	dcdr         float64 // card #174: marginal customers per rating point in this zone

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

	// Card #174: 2D Bellman V_{t+1}(r_us, r_riv) + rival drain
	bell2DV      []float64
	bell2DNR     int
	bell2DNRv    int
	bell2DStepR  float64
	bell2DStepRv float64
	curRivR      float64
	drainW       float64
	rivReact     float64
	dcdrSum      float64
	allowDump    bool
	dumpCap      int // card #174 MaxDumpTicks: cap dump volume inside solveBellman2D so DP sees stock-conserving crush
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

func (sr *search) bell2DLookup(rUs, rRiv float64) float64 {
	nR, nRv := sr.bell2DNR, sr.bell2DNRv
	if nR < 2 || nRv < 2 || len(sr.bell2DV) < nR*nRv || !(sr.bell2DStepR > 0) || !(sr.bell2DStepRv > 0) {
		return 0
	}
	if math.IsNaN(rUs) {
		rUs = core.DefMinRating
	}
	if math.IsNaN(rRiv) {
		rRiv = core.DefMinRating
	}
	fR := (rUs - core.DefMinRating) / sr.bell2DStepR
	if fR < 0 {
		fR = 0
	}
	if fR > float64(nR-1) {
		fR = float64(nR - 1)
	}
	i0 := int(fR)
	if i0 >= nR-1 {
		i0 = nR - 2
	}
	wR := fR - float64(i0)

	fRv := (rRiv - core.DefMinRating) / sr.bell2DStepRv
	if fRv < 0 {
		fRv = 0
	}
	if fRv > float64(nRv-1) {
		fRv = float64(nRv - 1)
	}
	j0 := int(fRv)
	if j0 >= nRv-1 {
		j0 = nRv - 2
	}
	wRv := fRv - float64(j0)

	v00 := sr.bell2DV[i0*nRv+j0]
	v01 := sr.bell2DV[i0*nRv+j0+1]
	v10 := sr.bell2DV[(i0+1)*nRv+j0]
	v11 := sr.bell2DV[(i0+1)*nRv+j0+1]
	return (v00*(1-wRv)+v01*wRv)*(1-wR) + (v10*(1-wRv)+v11*wRv)*wR
}

// buildHorizonSteps constructs a multi-scale backward step schedule summing to H:
// far-future ticks use 4-tick / 2-tick macro steps, nearest 60 ticks use exact 1-tick steps.
func buildHorizonSteps(H int) []int {
	if H <= 0 {
		return nil
	}
	if H > 700 {
		H = 700
	}
	exact := minInt(H, 60)
	rem := H - exact
	mid := minInt(rem, 120)
	far := rem - mid
	var steps []int
	for far >= 4 {
		steps = append(steps, 4)
		far -= 4
	}
	if far > 0 {
		steps = append(steps, far)
	}
	for mid >= 2 {
		steps = append(steps, 2)
		mid -= 2
	}
	if mid > 0 {
		steps = append(steps, mid)
	}
	for i := 0; i < exact; i++ {
		steps = append(steps, 1)
	}
	return steps
}

// solveBellman2D solves exact 2D backward-induction V_{t+1}(r_us, r_riv) over our rating and active rivals' avg rating.
func (v *Vortex) solveBellman2D(sr *search, t *track, tick int64, left int) {
	if left <= 1 || sr.r <= sr.cost || len(sr.zones) == 0 || sr.curRivR <= 0 {
		sr.bell2DV = nil
		return
	}
	refresh := int64(v.p.BellmanRefresh)
	if refresh < 6 {
		refresh = 6
	}
	if left <= 45 {
		refresh = 1
	}
	if len(t.bell2DNextV) > 0 && tick-t.bellTick < refresh &&
		math.Abs(sr.rivalAvg-t.bellRival) <= 0.025*math.Max(1, t.bellRival) &&
		math.Abs(sr.cost-t.bellCost) <= 0.5 &&
		math.Abs(sr.r-t.bellRev) <= 0.5 &&
		math.Abs(sr.curRivR-t.bell2DRivR) <= 0.25 &&
		t.bell2DLo == sr.lo &&
		math.Abs(sr.drainW-t.bell2DEffDrain) <= 0.08 &&
		left > 45 {
		sr.bell2DV = t.bell2DNextV
		sr.bell2DNR = t.bell2DNR
		sr.bell2DNRv = t.bell2DNRv
		sr.bell2DStepR = t.bell2DStepR
		sr.bell2DStepRv = t.bell2DStepRv
		return
	}

	const (
		nR  = 13 // step 0.375 over [0.5, 5.0]
		nRv = 10 // step 0.5 over [0.5, 5.0]
	)
	stepR := (core.DefMaxRating - core.DefMinRating) / float64(nR-1)
	stepRv := (core.DefMaxRating - core.DefMinRating) / float64(nRv-1)
	invStepR := 1.0 / stepR
	invStepRv := 1.0 / stepRv

	lo, hi := sr.lo, sr.hi
	if hi < lo {
		sr.bell2DV = nil
		return
	}
	// Candidate prices: dense around competitive-to-monopoly band + low crush prices if allowDump
	var prices []int64
	addP := func(p int64) {
		if p < lo || p > hi {
			return
		}
		if len(prices) == 0 || prices[len(prices)-1] != p {
			prices = append(prices, p)
		}
	}
	compLo := int64(math.Ceil(math.Max(sr.carry*(1+v.p.MinMargin), sr.rivalAvg*(1-v.p.MaxUndercut))))
	if compLo < lo {
		compLo = lo
	}
	if compLo > hi {
		compLo = hi
	}
	if lo < compLo {
		// Low crush ladder from lo up to compLo (include lo, lo+1, lo+2 explicitly for sharp crush choice)
		addP(lo)
		if lo+1 < compLo {
			addP(lo + 1)
		}
		if lo+2 < compLo {
			addP(lo + 2)
		}
		span := compLo - lo
		step := span / 5
		if step < 1 {
			step = 1
		}
		for p := lo + step; p < compLo; p += step {
			addP(p)
		}
	}
	// Main band [compLo .. hi] (at most 21 points)
	pStep := int64(1)
	if hi-compLo > 20 {
		pStep = (hi - compLo) / 18
		if pStep < 1 {
			pStep = 1
		}
	}
	for p := compLo; p <= hi; p += pStep {
		addP(p)
	}
	addP(hi)
	nP := len(prices)
	if nP == 0 {
		sr.bell2DV = nil
		return
	}

	nS := nR * nRv
	prof := make([]float64, nS*nP)
	drUsArr := make([]float64, nS*nP)
	drRivArr := make([]float64, nS*nP)

	nZ := len(sr.zones)
	if nZ > 4 {
		nZ = 4
	}
	drainMult := sr.drainW
	if drainMult < 0 {
		drainMult = 0
	}
	react := sr.rivReact

	for gi := 0; gi < nR; gi++ {
		rUs := core.DefMinRating + float64(gi)*stepR
		if gi == nR-1 {
			rUs = core.DefMaxRating
		}
		for rvi := 0; rvi < nRv; rvi++ {
			rRiv := core.DefMinRating + float64(rvi)*stepRv
			if rvi == nRv-1 {
				rRiv = core.DefMaxRating
			}
			scaleRiv := rRiv / sr.curRivR
			var ourPools [4]float64
			var rivPools [4]float64
			for zi := 0; zi < nZ; zi++ {
				z := &sr.zones[zi]
				rivR := z.actRivSumR * scaleRiv
				sum := rUs + z.deadSumR + rivR
				if sum > 0 {
					ourPools[zi] = float64(z.pop) * (rUs / sum) * sr.dpc
					rivPools[zi] = float64(z.pop) * (rivR / sum) * sr.dpc
				}
			}
			sIdx := gi*nRv + rvi
			for pi, p := range prices {
				pF := float64(p)
				frac := math.Max(0, 1-pF/sr.r)
				totSold := 0.0
				var take [4]float64
				for zi := 0; zi < nZ; zi++ {
					q := ourPools[zi] * frac
					take[zi] = q
					totSold += q
				}
				scaleS := 1.0
				effCap := float64(sr.shelf)
				if sr.dumpCap > 0 && pF < sr.cost && (effCap <= 0 || float64(sr.dumpCap) < effCap) {
					effCap = float64(sr.dumpCap)
				}
				if effCap > 0 && totSold > effCap {
					scaleS = effCap / totSold
					totSold = effCap
				}
				idx := sIdx*nP + pi
				prof[idx] = totSold * (pF - sr.cost)

				drU := sr.ful
				if scaleS < 1.0 {
					if scaleS >= core.DefFulfillmentTarget {
						drU = (scaleS - core.DefFulfillmentTarget) * sr.reward
					} else {
						drU = -(core.DefFulfillmentTarget - scaleS) * sr.pen
					}
				}
				drRNum, drRDen := 0.0, 0.0
				for zi := 0; zi < nZ; zi++ {
					z := &sr.zones[zi]
					q := take[zi] * scaleS
					rp := sr.rivalAvg
					if z.rivalPrice > 0 {
						rp = z.rivalPrice
					}
					if react > 0 && pF < rp {
						rp = rp - react*(rp-pF)
					}
					rv := 0.0
					if z.actRivSumR > 0 && rp > 0 {
						rv = rivPools[zi] * math.Max(0.02, 1-rp/sr.r)
					}
					if q > 0 && (rv > 0 || z.ownVol > 0) {
						avg := (rv*rp + z.ownVol*z.ownPrice + q*pF) / (rv + z.ownVol + q)
						if avg > 0 {
							drU += (q / totSold) * ((avg - pF) / avg) * sr.scale
							if rv > 0 && z.actRivSumR > 0 {
								pt := z.actRivWeight * ((avg - rp) / avg) * sr.scale
								if pt < 0 {
									pt *= drainMult
								}
								w := float64(z.pop)
								drRNum += w * (sr.ful + pt)
								drRDen += w
							}
						}
					} else if z.actRivSumR > 0 {
						w := float64(z.pop)
						drRNum += w * sr.ful
						drRDen += w
					}
				}
				drUsArr[idx] = drU
				if drRDen > 0 {
					drRivArr[idx] = drRNum / drRDen
				} else {
					drRivArr[idx] = sr.ful
				}
			}
		}
	}

	H := left - 1
	var steps []int
	if v.p.ExactBellman {
		steps = buildHorizonSteps(H)
	} else {
		if H > v.p.BellmanHorizon {
			H = v.p.BellmanHorizon
		}
		steps = buildHorizonSteps(H)
	}
	gamma := v.p.BellmanGamma
	if v.p.ExactBellman {
		gamma = 1.0
	} else if gamma <= 0 || gamma > 1 {
		gamma = 0.9992
	}

	vCur := make([]float64, nS)
	vNext := make([]float64, nS)

	for _, dt := range steps {
		dtF := float64(dt)
		gStep := math.Pow(gamma, dtF)
		for gi := 0; gi < nR; gi++ {
			rUs := core.DefMinRating + float64(gi)*stepR
			if gi == nR-1 {
				rUs = core.DefMaxRating
			}
			for rvi := 0; rvi < nRv; rvi++ {
				rRiv := core.DefMinRating + float64(rvi)*stepRv
				if rvi == nRv-1 {
					rRiv = core.DefMaxRating
				}
				sIdx := gi*nRv + rvi
				baseIdx := sIdx * nP
				best := -1e18
				for pi := 0; pi < nP; pi++ {
					idx := baseIdx + pi
					nrU := rUs + dtF*drUsArr[idx]
					if nrU > core.DefMaxRating {
						nrU = core.DefMaxRating
					} else if nrU < core.DefMinRating {
						nrU = core.DefMinRating
					}
					nrV := rRiv + dtF*drRivArr[idx]
					if nrV > core.DefMaxRating {
						nrV = core.DefMaxRating
					} else if nrV < core.DefMinRating {
						nrV = core.DefMinRating
					}
					fU := (nrU - core.DefMinRating) * invStepR
					i0 := int(fU)
					if i0 >= nR-1 {
						i0 = nR - 2
					} else if i0 < 0 {
						i0 = 0
					}
					wU := fU - float64(i0)
					fV := (nrV - core.DefMinRating) * invStepRv
					j0 := int(fV)
					if j0 >= nRv-1 {
						j0 = nRv - 2
					} else if j0 < 0 {
						j0 = 0
					}
					wV := fV - float64(j0)
					v00 := vNext[i0*nRv+j0]
					v01 := vNext[i0*nRv+j0+1]
					v10 := vNext[(i0+1)*nRv+j0]
					v11 := vNext[(i0+1)*nRv+j0+1]
					cont := (v00*(1-wV)+v01*wV)*(1-wU) + (v10*(1-wV)+v11*wV)*wU
					val := dtF*prof[idx] + gStep*cont
					if val > best {
						best = val
					}
				}
				vCur[sIdx] = best
			}
		}
		copy(vNext, vCur)
	}

	base0 := vNext[0]
	for i := range vNext {
		vNext[i] -= base0
	}
	t.bellTick = tick
	t.bellRival = sr.rivalAvg
	t.bellCost = sr.cost
	t.bellRev = sr.r
	t.bellLeft = left
	t.bell2DRivR = sr.curRivR
	t.bell2DLo = sr.lo
	t.bell2DEffDrain = sr.drainW
	t.bell2DNR = nR
	t.bell2DNRv = nRv
	t.bell2DStepR = stepR
	t.bell2DStepRv = stepRv
	t.bell2DNextV = append(t.bell2DNextV[:0], vNext...)
	sr.bell2DV = t.bell2DNextV
	sr.bell2DNR = nR
	sr.bell2DNRv = nRv
	sr.bell2DStepR = stepR
	sr.bell2DStepRv = stepRv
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
	if !v.p.ExactBellman && H > v.p.BellmanHorizon {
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
	if v.p.ExactBellman {
		gamma = 1.0
	} else if gamma <= 0 || gamma > 1 {
		gamma = defaultGamma
	}

	if v.p.ExactBellman {
		steps := buildHorizonSteps(H)
		for _, dt := range steps {
			dtF := float64(dt)
			gStep := math.Pow(gamma, dtF)
			for gi := 0; gi < nGrid; gi++ {
				rVal := core.DefMinRating + float64(gi)*step
				if gi == nGrid-1 {
					rVal = core.DefMaxRating
				}
				best := -1e18
				baseIdx := gi * nP
				for pi := 0; pi < nP; pi++ {
					dr := nextR[baseIdx+pi] - rVal
					nr := rVal + dtF*dr
					if nr > core.DefMaxRating {
						nr = core.DefMaxRating
					} else if nr < core.DefMinRating {
						nr = core.DefMinRating
					}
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
					val := dtF*prof[baseIdx+pi] + gStep*cont
					if val > best {
						best = val
					}
				}
				vCur[gi] = best
			}
			copy(vNext, vCur)
		}
	} else {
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
	repW := v.p.RepWeight
	if v.p.ExactBellman && (v.p.UseBellmanPricing || v.p.Bellman2D) {
		repW = 1.0
	}
	if v.p.CashShadow > 0 && o.Balance < 15000 {
		frac := float64(maxInt64(0, o.Balance)) / 15000.0
		minW := 1.0 / (1.0 + v.p.CashShadow)
		repW *= minW + (1.0-minW)*frac
	}
	drainW := v.p.RivalDrain
	if v.p.Bellman2D && drainW <= 0 {
		drainW = 1.0
	}
	if v.p.Bellman2D && v.p.MaxDumpTicks > 0 {
		if !t.effDrainInit {
			t.effDrain = 1.0
			t.effDrainInit = true
		}
		drainW *= t.effDrain
	}
	sr := &search{
		r: r, carry: c, cost: c, dpc: v.m.dpc, rating: pl.rating, avail: -1, shelf: pl.shelf,
		reward: v.m.fulfillReward(), pen: v.m.stockoutPen(), scale: v.m.ratingDeltaScale(),
		ref: pl.ref, repW: repW, drainW: drainW, rivReact: v.p.BellmanRivalReact,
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
	rivRWeightedNum, rivRWeightedDen := 0.0, 0.0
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
		activeRivN := 0.0
		actWNum := 0.0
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
					rr := ratingOf(sid)
					activeRivR += rr
					activeRivN++
					activeRivalsTotal++
					// Compute rival store's volume weight in this zone (1.0 for 1-zone, pop_z / sum_pop for multi-zone)
					wJ := 1.0
					if len(x.Zones) > 1 {
						totP := 0.0
						for _, oz := range x.Zones {
							if ozn := ix.zone[oz]; ozn != nil {
								totP += float64(ozn.Population)
							}
						}
						if totP > 0 {
							wJ = float64(zn.Population) / totP
						}
					}
					actWNum += rr * wJ
				}
			}
		}
		zv.actRivSumR = activeRivR
		zv.deadSumR = math.Max(0, rivSumR-activeRivR)
		zv.actRivN = activeRivN
		if activeRivR > 0 {
			zv.actRivWeight = actWNum / activeRivR
			rivRWeightedNum += float64(zn.Population) * (activeRivR / activeRivN)
			rivRWeightedDen += float64(zn.Population)
		}
		if sum > 0 && activeRivR > 0 {
			zv.dcdr = float64(zn.Population) * activeRivR / (sum * sum)
			sr.dcdrSum += zv.dcdr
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
	if rivRWeightedDen > 0 {
		sr.curRivR = rivRWeightedNum / rivRWeightedDen
	}
	if activeRivalsTotal > 0 && !t.noComp {
		floor := math.Max(sr.carry*(1+v.p.MinMargin), sr.rivalAvg*(1-v.p.MaxUndercut))
		if v.p.Bellman2D && v.p.MaxDumpTicks > 0 {
			// Allow slightly wider profitable pin undercut (down to max(1.05*cost, 0.70*rivalAvg)) so 2-zone rivals can stay pinned!
			pinFloor := math.Max(sr.carry*1.05, sr.rivalAvg*0.70)
			if pinFloor < floor {
				floor = pinFloor
			}
		}
		sr.lo = int64(math.Ceil(floor))
		dumpOK := v.p.DumpFloorFrac > 0 && (v.p.Bellman2D || v.p.RivalDrain > 0) &&
			left >= 60 && o.Tick >= 3 && o.Balance >= 25000
		if dumpOK && v.p.MaxDumpTicks > 0 {
			// Never self-crush a sibling store of ours sharing a zone!
			ownOverlap := false
			for _, z := range sr.zones {
				if len(z.ownIDs) > 0 {
					ownOverlap = true
					break
				}
			}
			// Surgical stock-conserving dump guards:
			if v.p.DumpSlideStop {
				if n := len(t.dumpRivHist); n >= 6 {
					// Sliding 5-tick marginal drop check: stop immediately once rivals flatten out!
					if t.dumpRivHist[n-6]-t.dumpRivHist[n-1] < 0.045 {
						t.dumpAborted = true
					}
				}
			} else if t.dumpTicks >= 8 && t.dumpStartRivR > 0 {
				avgDrop := (t.dumpStartRivR - sr.curRivR) / float64(t.dumpTicks)
				if avgDrop < 0.012 {
					t.dumpAborted = true
				}
			}
			effMaxDump := v.p.MaxDumpTicks
			minLeft := 160
			minBal := int64(35000)
			minRivR := 0.85
			if v.p.DumpSlideStop {
				estT, _, _ := v.m.horizon(o)
				scaleT := math.Max(0.55, math.Min(1.5, float64(estT)/500.0))
				effMaxDump = int(math.Round(float64(v.p.MaxDumpTicks) * scaleT))
				minLeft = maxInt(120, estT*32/100)
				minBal = 20000
				minRivR = 0.72
			}
			allowOwn := !ownOverlap || v.p.DumpOwnSync
			dumpOK = allowOwn && !t.dumpAborted && t.dumpTicks < effMaxDump &&
				left >= minLeft && o.Tick >= 6 && o.Balance >= minBal &&
				sr.rivalAvg >= sr.carry*1.35 && sr.curRivR >= minRivR && sr.drainW >= 0.25
			if dumpOK {
				// Analytical pre-check: verify p=1 with steady-state dumpCap actually drains rivals at >= 0.010/tick!
				pinP := clampPrice(int64(math.Round(math.Max(sr.carry*1.15, sr.rivalAvg*0.90))), r)
				dcapF := float64(maxInt(60, v.m.willing(ix, pl.per, pinP)))
				if v.p.DumpCapMult > 0 {
					dcapF *= v.p.DumpCapMult
					if pl.shelf > 0 && dcapF > 0.85*float64(pl.shelf) {
						dcapF = 0.85 * float64(pl.shelf)
					}
				}
				dcap := dcapF
				totW := 0.0
				for _, z := range sr.zones {
					totW += float64(z.pool) * math.Max(0, 1-1.0/r)
				}
				scD := 1.0
				if totW > dcap && totW > 0 {
					scD = dcap / totW
				}
				drN, drD := 0.0, 0.0
				for _, z := range sr.zones {
					if z.actRivSumR <= 0 || z.rivalVol <= 0 {
						continue
					}
					q := float64(z.pool) * math.Max(0, 1-1.0/r) * scD
					rp := sr.rivalAvg
					if z.rivalPrice > 0 {
						rp = z.rivalPrice
					}
					avg := (z.rivalVol*rp + q*1.0) / (z.rivalVol + q)
					if avg > 0 {
						drN += float64(z.pop) * (sr.ful + z.actRivWeight*sr.scale*(avg-rp)/avg)
						drD += float64(z.pop)
					}
				}
				if drD <= 0 || drN/drD > -0.010 {
					dumpOK = false
				}
			}
			if dumpOK && t.dumpStartRivR == 0 {
				t.dumpStartRivR = sr.curRivR
			}
		}
		if dumpOK {
			dumpLo := int64(math.Ceil(sr.carry * v.p.DumpFloorFrac))
			if dumpLo < 1 {
				dumpLo = 1
			}
			if dumpLo < sr.lo {
				sr.lo = dumpLo
				sr.allowDump = true
			}
		}
	}
	if sr.lo < 1 {
		sr.lo = 1
	}
	if sr.lo > sr.hi {
		sr.lo = sr.hi
	}
	if v.p.MaxDumpTicks > 0 && sr.allowDump {
		// Cap dump volume in DP to steady-state pin demand * DumpCapMult (clamped to 0.85*shelf) so supply never overflows!
		pinP := clampPrice(int64(math.Round(math.Max(sr.carry*1.15, sr.rivalAvg*0.90))), r)
		dcap := v.m.willing(ix, pl.per, pinP)
		if v.p.DumpCapMult > 0 {
			dcap = int(math.Round(float64(dcap) * v.p.DumpCapMult))
			if pl.shelf > 0 {
				if lim := int(math.Floor(0.85 * float64(pl.shelf))); dcap > lim {
					dcap = lim
				}
			}
		}
		if dcap < 60 {
			dcap = 60
		}
		sr.dumpCap = dcap
	}

	// Solve (or load cached) exact Bellman value function for this store!
	if v.p.Bellman2D && sr.curRivR > 0 && !t.noComp {
		v.solveBellman2D(sr, t, o.Tick, left)
	} else {
		v.solveBellman(sr, t, o.Tick, left)
	}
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
	if sr.h <= 0 {
		return score, willing, sold
	}
	if willing == 0 {
		if len(sr.bell2DV) > 0 && sr.curRivR > 0 {
			nextRivR := math.Min(core.DefMaxRating, sr.curRivR+sr.ful)
			score += sr.repW * (sr.bell2DLookup(sr.rating, nextRivR) - sr.bell2DLookup(sr.rating, sr.curRivR))
		}
		return score, willing, sold
	}
	d := sr.ratingDelta(p, willing, sold)
	nextR := math.Min(core.DefMaxRating, math.Max(core.DefMinRating, sr.rating+d))
	if len(sr.bell2DV) > 0 && sr.curRivR > 0 {
		// Exact 2D Bellman continuation value difference over (r_us, r_riv)!
		drRNum, drRDen := 0.0, 0.0
		drainMult := sr.drainW
		if drainMult < 0 {
			drainMult = 0
		}
		pF := float64(p)
		for i, z := range sr.zones {
			if z.actRivSumR <= 0 {
				continue
			}
			w := float64(z.pop)
			q := float64(sr.take[i])
			rp := sr.rivalAvg
			if z.rivalPrice > 0 {
				rp = z.rivalPrice
			}
			if sr.rivReact > 0 && pF < rp {
				rp = rp - sr.rivReact*(rp-pF)
			}
			if q > 0 && z.rivalVol > 0 {
				avg := (z.rivalVol*rp + z.ownVol*z.ownPrice + q*pF) / (z.rivalVol + z.ownVol + q)
				if avg > 0 {
					pt := z.actRivWeight * ((avg - rp) / avg) * sr.scale
					if pt < 0 {
						pt *= drainMult
					}
					drRNum += w * (sr.ful + pt)
					drRDen += w
					continue
				}
			}
			drRNum += w * sr.ful
			drRDen += w
		}
		drRiv := sr.ful
		if drRDen > 0 {
			drRiv = drRNum / drRDen
		}
		nextRivR := math.Min(core.DefMaxRating, math.Max(core.DefMinRating, sr.curRivR+drRiv))
		score += sr.repW * (sr.bell2DLookup(nextR, nextRivR) - sr.bell2DLookup(sr.rating, sr.curRivR))
	} else if len(sr.bellV) >= 2 {
		// Exact Bellman continuation value difference!
		score += sr.repW * (sr.bellLookup(nextR) - sr.bellLookup(sr.rating))
		if sr.drainW > 0 && sold > 0 && sr.dcdrSum > 0 && sr.vRate > 0 {
			drain := 0.0
			pF := float64(p)
			for i, z := range sr.zones {
				q := float64(sr.take[i])
				if q <= 0 || z.rivalVol <= 0 || z.actRivN <= 0 {
					continue
				}
				rp := sr.rivalAvg
				if z.rivalPrice > 0 {
					rp = z.rivalPrice
				}
				if pF >= rp {
					continue
				}
				rivR := z.actRivSumR / z.actRivN
				if rivR <= core.DefMinRating+0.15 {
					continue
				}
				avg := (z.rivalVol*rp + z.ownVol*z.ownPrice + q*pF) / (z.rivalVol + z.ownVol + q)
				if avg <= 0 {
					continue
				}
				base := math.Min(core.DefMaxRating, math.Max(core.DefMinRating, rivR+sr.ful))
				after := math.Min(core.DefMaxRating, math.Max(core.DefMinRating, rivR+sr.ful+z.actRivWeight*sr.scale*(avg-rp)/avg))
				if drop := base - after; drop > 0 {
					drain += z.dcdr / sr.dcdrSum * drop * sr.rating / rivR
				}
			}
			if drain > 0 {
				score += sr.vRate * sr.drainW * drain * sr.h
			}
		}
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
	if len(sr.bellV) >= 2 || len(sr.bell2DV) > 0 {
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
	if v.p.MaxDumpTicks > 0 && sr.allowDump && float64(pl.price) < sr.cost {
		// Stock-conserving dump: size supply for steady-state pin volume * DumpCapMult (clamped to 0.85*shelf)
		pinP := clampPrice(int64(math.Round(math.Max(sr.carry*1.15, sr.rivalAvg*0.90))), r)
		sales := v.m.willing(ix, pl.per, pinP)
		if v.p.DumpCapMult > 0 {
			sales = int(math.Round(float64(sales) * v.p.DumpCapMult))
			if pl.shelf > 0 {
				if lim := int(math.Floor(0.85 * float64(pl.shelf))); sales > lim {
					sales = lim
				}
			}
		}
		pl.sales = sales
	} else {
		pl.sales = v.m.willing(ix, pl.per, pl.price)
	}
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
	// Card #174 DeadlockBreak: guarded on sr.shield still true (never double-stacks with #175 StarveNoShield).
	// Immediate breakout when starved (<2000 cash, no incoming contract for this store if StarveNoShield is off),
	// plus fallback after >=8 consecutive shielded ticks with stock when no deliveries are arriving anywhere and cash cannot refill.
	if v.p.DeadlockBreak && sr.shield && avail > 0 && sr.due2 == 0 {
		if v.p.StarveNoShield == 0 && o.Balance < 2000 && !v.storeHasIncoming(o, id) {
			sr.shield = false
			v.rep["deadlock_breaks"]++
		} else if v.m.track(id).shieldRun >= 8 && !v.hasAnyIncoming(o) {
			gap := pl.sales - avail
			if gap < 10 {
				gap = 10
			}
			minP := ix.minPrice
			if minP < 1 {
				minP = 1
			}
			minNeedCash := int64(gap)*minP*2 + v.p.CashReserve
			if o.Balance < minNeedCash {
				sr.shield = false
				v.rep["deadlock_breaks"]++
			}
		}
	}
	return sr, avail
}

func (v *Vortex) storeHasIncoming(o *core.Obs, id int64) bool {
	for i := range o.Contracts {
		c := &o.Contracts[i]
		if c.StoreID != id || v.cancelSent[c.ID] || isProbe(c.Tag) {
			continue
		}
		if c.Status == core.Active && c.EndTick > o.Tick+1 {
			return true
		}
		if c.Status == core.Queued && o.Tick <= c.EndTick-int64(c.Duration) {
			return true
		}
	}
	for i := range v.sent {
		if a := &v.sent[i]; a.Kind == core.Sign && a.Store == id && !isProbe(a.Tag) && a.Dur >= 2 {
			return true
		}
	}
	return false
}

func (v *Vortex) hasAnyIncoming(o *core.Obs) bool {
	for i := range o.Contracts {
		c := &o.Contracts[i]
		if v.cancelSent[c.ID] || isProbe(c.Tag) {
			continue
		}
		if c.Status == core.Active && c.EndTick > o.Tick+1 {
			return true
		}
		if c.Status == core.Queued && o.Tick <= c.EndTick-int64(c.Duration) {
			return true
		}
	}
	for i := range v.sent {
		if a := &v.sent[i]; a.Kind == core.Sign && !isProbe(a.Tag) && a.Dur >= 2 {
			return true
		}
	}
	return false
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
	capReady := t.capTicks >= v.p.CapProbeInterval && o.Tick-t.capProbeTick >= int64(v.p.CapProbeInterval)
	if v.p.FastCapProbe && t.capProbeFast && t.capTicks >= 1 && o.Tick-t.capProbeTick >= 1 {
		capReady = true
	}
	if !probed && v.p.CapProbeEnabled && !v.m.lastTick(o) && sr.cshare > 0 &&
		pl.rating >= core.DefMaxRating-1e-9 && capReady {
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
	finalP := clampPrice(price, r)
	// Record predicted rival rating change for online rival-drain calibration on next tick (crushable rivals only)
	if v.p.Bellman2D && v.p.MaxDumpTicks > 0 && sr != nil && sr.curRivR > 0 && float64(finalP) < sr.rivalAvg-0.5 {
		crushR := v.m.storeCrushableRivR(ix, id)
		if crushR > core.DefMinRating+0.20 {
			_, _, sold := sr.eval(finalP, false)
			if sold > 0 {
				drN, drD := 0.0, 0.0
				pF := float64(finalP)
				for i, z := range sr.zones {
					if z.actRivSumR <= 0 || z.rivalVol <= 0 {
						continue
					}
					q := float64(sr.take[i])
					rp := sr.rivalAvg
					if z.rivalPrice > 0 {
						rp = z.rivalPrice
					}
					if q > 0 {
						avg := (z.rivalVol*rp + z.ownVol*z.ownPrice + q*pF) / (z.rivalVol + z.ownVol + q)
						if avg > 0 {
							drN += float64(z.pop) * (sr.ful + z.actRivWeight*sr.scale*(avg-rp)/avg)
							drD += float64(z.pop)
						}
					}
				}
				if drD > 0 {
					t.prevRivR = crushR
					t.prevPredDrRiv = drN / drD
					t.prevUndercut = true
				}
			}
		}
	}
	return finalP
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
	// Card #174 DumpOwnSync: for sibling stores sharing a zone, forbid asymmetric below-cost dumping
	// (prevent self-crush!) and instead evaluate synchronized (p, p) dumping when all siblings can dump.
	if v.p.DumpOwnSync && len(ms) >= 2 {
		allDump := true
		for _, m := range ms {
			if m.shield || !m.sr.allowDump {
				allDump = false
				break
			}
		}
		if !allDump {
			// Raise any sibling's lo to normal floor so one sibling can never unilaterally dump on the other!
			for _, m := range ms {
				if m.sr.allowDump {
					floor := math.Max(m.sr.carry*(1+v.p.MinMargin), m.sr.rivalAvg*(1-v.p.MaxUndercut))
					if nf := int64(math.Ceil(floor)); nf > m.sr.lo && nf <= m.sr.hi {
						m.sr.lo = nf
						m.sr.allowDump = false
					}
				}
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
	if v.p.DumpOwnSync && len(ms) >= 2 {
		allDump := true
		lo, hi := int64(1), int64(maxLegalPrice)
		for _, m := range ms {
			if m.shield || !m.sr.allowDump {
				allDump = false
				break
			}
			if m.sr.lo > lo {
				lo = m.sr.lo
			}
			if m.sr.hi < hi {
				hi = m.sr.hi
			}
		}
		if allDump && lo <= hi {
			bestSyncS := total()
			bestSyncP := int64(-1)
			saved := make([]int64, len(ms))
			for i, m := range ms {
				saved[i] = m.price
			}
			for _, p := range []int64{lo, lo + 1, lo + 2, lo + 4, lo + 8} {
				if p < lo || p > hi {
					continue
				}
				for _, m := range ms {
					m.price, v.assume[m.id] = p, p
				}
				if sc := total(); sc > bestSyncS+1e-9 {
					bestSyncS, bestSyncP = sc, p
				}
			}
			if bestSyncP > 0 {
				for _, m := range ms {
					m.price, v.assume[m.id] = bestSyncP, bestSyncP
				}
			} else {
				for i, m := range ms {
					m.price, v.assume[m.id] = saved[i], saved[i]
				}
			}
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
