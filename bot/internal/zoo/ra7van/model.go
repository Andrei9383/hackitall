package ra7van

import "math"

// model.py: the engine's formulas and the forward simulator of the MPC.

// rule parameters as they assume them (model.py:15-27, RuleParams defaults; never updated: the pricing engine's
// copy keeps dpc = assumed_dpc even after the estimators calibrate, bot.py:56-60).
const (
	ruleTarget  = 0.8
	ruleReward  = 0.02
	rulePenalty = 0.05
	ruleDelta   = 0.05
	ruleRMin    = 0.5
	ruleRMax    = 5.0
	cancelPct   = 20
)

func jround(x float64) int { return int(math.Floor(x + 0.5)) }

// pyRound is Python 3's round(): half to even.
func pyRound(x float64) int { return int(math.RoundToEven(x)) }

func fulfillmentDelta(demanded, sold int) float64 { // model.py:29-35
	if demanded <= 0 {
		return 0
	}
	f := float64(sold) / float64(demanded)
	if f >= ruleTarget {
		return (f - ruleTarget) * ruleReward
	}
	return -(ruleTarget - f) * rulePenalty
}

const maxFulfillmentBonus = (1.0 - ruleTarget) * ruleReward // model.py:37-39
const toleranceBand = maxFulfillmentBonus / ruleDelta       // model.py:41-44 (0.08)

// customersSplit (model.py:47-54).
func customersSplit(pop int, ratings []float64, out []int) []int {
	out = out[:0]
	total := 0.0
	for _, r := range ratings {
		total += r
	}
	n := len(ratings)
	for _, r := range ratings {
		if total > 0 {
			out = append(out, jround(float64(pop)*r/total))
		} else {
			out = append(out, pop/n)
		}
	}
	return out
}

func demandFraction(price, reservation float64) float64 { // model.py:57-60
	if reservation <= 0 {
		return 1
	}
	return math.Max(0, 1-price/reservation)
}

func willingUnits(pool int, price, reservation float64) int { // model.py:63-64
	return jround(float64(pool) * demandFraction(price, reservation))
}

// simStore (model.py:110-124). Rival policies other than "fixed" are never used by the pricing engine.
type simStore struct {
	sid      int64
	zones    []int // indices into the simulation's zones
	rating   float64
	price    float64
	fill     float64
	ours     bool
	unitCost float64
	reactive float64
	floor    float64
	capUnits int
	hasCap   bool
}

// simulate (model.py:133-224): `horizon` ticks of the zones in zonePop with the stores given (copied).
// over / capOver: per-tick price and unit cap of store `target` (index), the last value repeated.
// Returns the summed and last-tick profit of every store.
type simWork struct {
	st        []simStore
	members   [][]int
	lastAvg   []float64
	hasAvg    []bool
	willing   []int
	soldTot   []int
	priceDel  []float64
	zw        [][2]int // per (store, zone slot): willing
	zwStart   []int
	ratings   []float64
	cust      []int
	saleStore [][]int
	saleUnits [][]int
	profit    []float64
	lastProf  []float64
}

func simulate(stores []simStore, zonePop []int, dpc, reservation float64, horizon int, target int,
	over []float64, capOver []int, w *simWork) {
	n, nz := len(stores), len(zonePop)
	w.st = append(w.st[:0], stores...)
	st := w.st
	if cap(w.members) < nz {
		w.members = make([][]int, nz)
		w.saleStore = make([][]int, nz)
		w.saleUnits = make([][]int, nz)
	}
	w.members = w.members[:nz]
	w.saleStore = w.saleStore[:nz]
	w.saleUnits = w.saleUnits[:nz]
	for z := range w.members {
		w.members[z] = w.members[z][:0]
	}
	w.zwStart = resizeInt(w.zwStart, n+1)
	slots := 0
	for i := range st {
		w.zwStart[i] = slots
		for _, z := range st[i].zones {
			w.members[z] = append(w.members[z], i)
			slots++
		}
	}
	w.zwStart[n] = slots
	if cap(w.zw) < slots {
		w.zw = make([][2]int, slots)
	}
	w.zw = w.zw[:slots]
	w.lastAvg = resizeF(w.lastAvg, nz)
	w.hasAvg = resizeB(w.hasAvg, nz)
	for z := range w.hasAvg {
		w.hasAvg[z] = false
	}
	w.willing = resizeInt(w.willing, n)
	w.soldTot = resizeInt(w.soldTot, n)
	w.priceDel = resizeF(w.priceDel, n)
	w.profit = resizeF(w.profit, n)
	w.lastProf = resizeF(w.lastProf, n)
	for i := 0; i < n; i++ {
		w.profit[i], w.lastProf[i] = 0, 0
	}
	tol := toleranceBand
	for t := 0; t < horizon; t++ {
		if over != nil {
			st[target].price = over[min(t, len(over)-1)]
		}
		if capOver != nil {
			st[target].capUnits, st[target].hasCap = capOver[min(t, len(capOver)-1)], true
		}
		// reactive rivals (model.py:166-176)
		for i := range st {
			s := &st[i]
			if s.ours || s.reactive <= 0 {
				continue
			}
			sum, k := 0.0, 0
			for _, z := range s.zones {
				if w.hasAvg[z] {
					sum += w.lastAvg[z]
					k++
				}
			}
			if k == 0 {
				continue
			}
			a := sum / float64(k)
			if s.price > a*(1.0+tol*0.5) {
				tgt := math.Max(s.floor, a*(1.0-0.02))
				s.price = s.price + s.reactive*(tgt-s.price)
			}
		}
		// shopping (model.py:177-205)
		for i := 0; i < n; i++ {
			w.willing[i] = 0
		}
		for z, mem := range w.members {
			if len(mem) == 0 {
				continue
			}
			w.ratings = w.ratings[:0]
			for _, m := range mem {
				w.ratings = append(w.ratings, st[m].rating)
			}
			w.cust = customersSplit(zonePop[z], w.ratings, w.cust)
			for j, m := range mem {
				pool := jround(float64(w.cust[j]) * dpc)
				wu := willingUnits(pool, st[m].price, reservation)
				// slot of zone z for store m
				for k := w.zwStart[m]; k < w.zwStart[m+1]; k++ {
					if st[m].zones[k-w.zwStart[m]] == z {
						w.zw[k] = [2]int{z, wu}
					}
				}
				w.willing[m] += wu
			}
		}
		for z := range w.saleStore {
			w.saleStore[z] = w.saleStore[z][:0]
			w.saleUnits[z] = w.saleUnits[z][:0]
		}
		for i := range st {
			s := &st[i]
			sold := 0
			wtot := w.willing[i]
			scale := 1.0
			if s.hasCap && wtot > s.capUnits {
				if wtot > 0 {
					scale = float64(s.capUnits) / float64(wtot)
				} else {
					scale = 0
				}
			}
			for k := w.zwStart[i]; k < w.zwStart[i+1]; k++ {
				z, wu := w.zw[k][0], w.zw[k][1]
				eff := s.fill * scale
				var sz int
				if eff < 1.0 {
					sz = int(float64(wu) * eff)
				} else {
					sz = wu
				}
				if sz > 0 {
					w.saleStore[z] = append(w.saleStore[z], i)
					w.saleUnits[z] = append(w.saleUnits[z], sz)
				}
				sold += sz
			}
			var prof float64
			if s.ours {
				prof = float64(sold) * (s.price - s.unitCost)
			} else {
				prof = float64(sold) * s.price
			}
			w.profit[i] += prof
			w.lastProf[i] = prof
			w.soldTot[i] = sold
		}
		// ratings (model.py:206-222)
		for i := 0; i < n; i++ {
			w.priceDel[i] = 0
		}
		for z := range w.saleStore {
			ss, us := w.saleStore[z], w.saleUnits[z]
			if len(ss) < 2 { // one store per zone entry: distinct sellers < 2
				continue
			}
			units, val := 0, 0.0
			for j, i := range ss {
				units += us[j]
				val += float64(us[j]) * st[i].price
			}
			avg := val / float64(units)
			w.lastAvg[z], w.hasAvg[z] = avg, true
			if avg == 0 {
				continue
			}
			for j, i := range ss {
				w.priceDel[i] += (float64(us[j]) / float64(w.soldTot[i])) * (avg - st[i].price) / avg * ruleDelta
			}
		}
		for i := range st {
			s := &st[i]
			fd := fulfillmentDelta(w.willing[i], w.soldTot[i])
			s.rating = math.Min(ruleRMax, math.Max(ruleRMin, s.rating+fd+w.priceDel[i]))
		}
	}
}

func resizeInt(s []int, n int) []int {
	if cap(s) < n {
		return make([]int, n)
	}
	return s[:n]
}

func resizeF(s []float64, n int) []float64 {
	if cap(s) < n {
		return make([]float64, n)
	}
	return s[:n]
}

func resizeB(s []bool, n int) []bool {
	if cap(s) < n {
		return make([]bool, n)
	}
	return s[:n]
}
