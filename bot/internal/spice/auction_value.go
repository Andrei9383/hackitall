package spice

import (
	"math"
	"sort"

	"hackitall/bot/internal/core"
)

// What a store is worth to us and what waiting for a better one is worth (card #19).
//
// The auction is a budget-allocation problem: with ~100k of cash and at most a few slots, buy the stores that
// bring the most customers. Three pieces:
//   - V: the profit a store adds for OUR team over the rest of the game (marginal customers: a second store
//     in a zone we already serve only adds the share it takes from rivals);
//   - the room's price path, learned from the closed rounds and bounded by the rivals' public cash;
//   - an optimal-stopping DP over the stores still to come: W(n, m) = what n future rounds are worth with m
//     slots to fill. Buy now at b iff V − b + W_buy(n, m−1) ≥ W_skip(n, m). Ending with no store (DNQ) is a
//     terminal penalty, so the value of waiting falls smoothly as chances run out.

// Bounds of the learned price trend per round (ratio of medians of the last closed prices).
// Prices in this auction do not rise in expectation (bidders only lose cash and slots): a trend above 1
// would make every future store look unaffordable and the policy would overpay now.
const (
	trendMin    = 0.85
	trendMax    = 1.0
	trendWindow = 12 // sales used for the trend
	trendPrior  = 4  // weight of the priors (PriceTrend, PriceValueElasticity), in sales
	betaMax     = 1.5
)

// valueTicks is the game length used to value stores: the known length, else (blind during the auction)
// BlindTicks. Undervaluing in a long game loses the auction (DNQ, bad stores); overvaluing in a short one
// only overpays: when unsure, assume a long game.
func (m *model) valueTicks(o *core.Obs) int {
	if o.Set.PlayingTicks > 0 || m.maxDur(o) > 0 {
		t, _ := m.totalTicks(o)
		return t
	}
	return m.p.BlindTicks
}

// zoneShare is the customers we get from a zone of population pop where we have `ours` stores and rivals
// (expected) `rivals` stores, at equal ratings.
func zoneShare(pop float64, ours, rivals float64) float64 {
	if ours <= 0 {
		return 0
	}
	return pop * ours / (ours + rivals)
}

// marginalCustomers of a store for our team: our customers with it minus without it, at equal ratings and the
// expected ownership of the zones' other stores. ours = stores we own or are about to own (leading bids).
func (m *model) marginalCustomers(ix *index, st *core.Store, closed map[int64]bool, ours map[int64]bool) float64 {
	if !st.ZonesKnown || len(st.Zones) == 0 {
		return m.neutralCustomers(ix)
	}
	prob := m.ownProb(ix.o)
	unknown := false
	for i := range ix.o.Stores {
		if !ix.o.Stores[i].ZonesKnown {
			unknown = true
			break
		}
	}
	total := 0.0
	for _, zid := range st.Zones {
		z := ix.zone[zid]
		if z == nil {
			continue
		}
		mine, rivals := 0.0, 0.0
		for _, sid := range z.Stores {
			if sid == st.ID {
				continue
			}
			r := ix.store[sid]
			switch {
			case ours[sid]:
				mine++
			case r == nil:
			case r.Owner != "":
				rivals++
			case closed[sid]: // sold to nobody: no customers
			default:
				rivals += prob
			}
		}
		if unknown {
			// Members we have not seen yet may still appear in this zone.
			rivals = math.Max(rivals, m.p.AssumedZoneRivals*prob-mine)
		}
		pop := float64(z.Population)
		total += zoneShare(pop, mine+1, rivals) - zoneShare(pop, mine, rivals)
	}
	return total
}

// valueOf V: the profit the store adds for us over the rest of the game, and the customers it adds.
func (m *model) valueOf(ix *index, st *core.Store, closed, ours map[int64]bool) (v, cust float64) {
	sell := m.valueTicks(ix.o) - 2 // nothing can be on the shelf before tick 2
	if sell < 1 {
		sell = 1
	}
	cust = m.marginalCustomers(ix, st, closed, ours)
	return float64(sell) * cust * m.profitPerCustomer(ix, m.monopolyPrice(ix)) * m.p.ValueRealization, cust
}

// pricePath is the room's expected price for a store j rounds ahead: a level, a trend per round and a quality
// factor (V / vbar)^beta (better stores clear higher), bounded by the rivals' cash.
type pricePath struct {
	recent float64 // price level of an average store now (median of the last closed prices, quality-adjusted)
	delta  float64 // trend per round
	beta   float64 // elasticity of the price to the store's value
	vbar   float64 // the value of an average store (median of the sample)
	bound  float64 // nobody can pay more than the richest rival with a free slot (+1); 0 = unknown
}

// qual is the price factor of a store worth v.
func (pp pricePath) qual(v float64) float64 {
	if pp.vbar <= 0 || v <= 0 || pp.beta == 0 {
		return 1
	}
	return math.Pow(v/pp.vbar, pp.beta)
}

// at is the expected price of a store worth v, j rounds ahead.
func (pp pricePath) at(j int, v float64) float64 {
	p := pp.recent * math.Pow(pp.delta, float64(j)) * pp.qual(v)
	if pp.bound > 0 && p > pp.bound {
		p = pp.bound
	}
	return p
}

func median(a []float64) float64 {
	if len(a) == 0 {
		return 0
	}
	b := append([]float64(nil), a...)
	sort.Float64s(b)
	if n := len(b); n%2 == 1 {
		return b[n/2]
	} else {
		return (b[n/2-1] + b[n/2]) / 2
	}
}

func startingBalance(o *core.Obs) float64 {
	if o.Set.StartingBalance > 0 {
		return float64(o.Set.StartingBalance)
	}
	if o.Balance > 0 {
		return float64(o.Balance)
	}
	return 100_000
}

// roomPrices learns the price path from the closed rounds that had a winner:
// log(price) = level + log(delta) x round + beta x log(V / vbar), fitted by least squares over the last
// trendWindow sales, each coefficient shrunk towards its prior (PriceTrend, PriceValueElasticity) while there
// are few sales. The level is the median of the last 3 quality-adjusted prices. value(storeID) is our V of a
// sold store (0 = unknown).
func (s *Spice) roomPrices(o *core.Obs, ri rivalInfo, vbar float64, value func(int64) float64) pricePath {
	var prices, at, lv []float64
	for i, r := range o.Closed {
		if r.Winner == "" {
			continue
		}
		p := r.PricePaid
		if p <= 0 {
			p = r.HighBid
		}
		if p > 0 {
			v := value(r.StoreID)
			if v <= 0 || vbar <= 0 {
				v = vbar
			}
			prices = append(prices, float64(p))
			at = append(at, float64(i))
			if vbar > 0 {
				lv = append(lv, math.Log(v/vbar))
			} else {
				lv = append(lv, 0)
			}
		}
	}
	pp := pricePath{recent: s.p.PriorPriceFrac * startingBalance(o), delta: s.p.PriceTrend,
		beta: s.p.PriceValueElasticity, vbar: vbar}
	if n := len(prices); n > 0 {
		k := max(0, n-trendWindow)
		if b, c, ok := fitPrices(at[k:], lv[k:], prices[k:]); ok {
			m := float64(n - k)
			pp.delta = (trendPrior*s.p.PriceTrend + m*math.Exp(b)) / (trendPrior + m)
			pp.beta = (trendPrior*s.p.PriceValueElasticity + m*c) / (trendPrior + m)
		}
		pp.delta = math.Min(trendMax, math.Max(trendMin, pp.delta))
		pp.beta = math.Min(betaMax, math.Max(0, pp.beta))
		var lvl []float64
		for i := max(0, n-3); i < n; i++ {
			lvl = append(lvl, prices[i]/math.Exp(pp.beta*lv[i]))
		}
		pp.recent = median(lvl)
	}
	if ri.known {
		pp.bound = float64(ri.maxCash + 1)
		if ri.slots == 0 {
			pp.bound = math.Max(1, float64(o.Set.MinBid))
		}
	}
	if min := float64(o.Set.MinBid); pp.recent < min {
		pp.recent = min
	}
	return pp
}

// fitPrices: least squares log(y) = a + b x + c z; ok = false with fewer than 4 points or a degenerate design.
// With no spread in z, c is 0 and only the trend is fitted.
func fitPrices(x, z, y []float64) (b, c float64, ok bool) {
	n := float64(len(x))
	if len(x) < 4 {
		return 0, 0, false
	}
	var mx, mz, my float64
	ly := make([]float64, len(y))
	for i := range x {
		ly[i] = math.Log(math.Max(1, y[i]))
		mx += x[i] / n
		mz += z[i] / n
		my += ly[i] / n
	}
	var sxx, szz, sxz, sxy, szy float64
	for i := range x {
		dx, dz, dy := x[i]-mx, z[i]-mz, ly[i]-my
		sxx += dx * dx
		szz += dz * dz
		sxz += dx * dz
		sxy += dx * dy
		szy += dz * dy
	}
	if sxx <= 0 {
		return 0, 0, false
	}
	if det := sxx*szz - sxz*sxz; szz > 1e-9 && det > 1e-9*sxx*szz {
		return (szz*sxy - sxz*szy) / det, (sxx*szy - sxz*sxy) / det, true
	}
	return sxy / sxx, 0, true
}

// stopping is everything the DP needs, computed once per decision.
type stopping struct {
	vals    []float64 // empirical distribution of V for a store not seen yet
	qual    []float64 // price factor of each sampled store
	prices  []float64 // prices[j] = expected price of an average store j rounds ahead (j = 1..n)
	bound   float64   // no price above this (richest rival + 1); 0 = none
	ws      []float64 // ws[j] = chance an attempt j rounds ahead at the room price succeeds
	penalty float64   // cost of ending without any store (only when we hold none)
}

// Budget grid of the stopping table: W is tabulated at budgetSteps+1 levels between 0 and the cash we may
// spend, and interpolated linearly in between.
const budgetSteps = 16

// table is W(n, mm, B) for mm = 0..m slots to fill and a budget B on the grid 0..spend: the value of the n
// future rounds. A store bought at price p costs p of the budget, so the plans compete on the same cash: one
// top store paid nearly the whole budget leaves only the stores the rest can still buy, two mid stores split
// it. At stage j a sampled store k (value V_k, price p_jk) is affordable if p_jk <= B, and
// W_j(mm, B) = W_{j+1}(mm, B) + w_j · mean_k max(0, V_k − p_jk + W_{j+1}(mm−1, B − p_jk) − W_{j+1}(mm, B)).
// holdNone: ending with all m slots empty (no store at all) costs the DNQ penalty.
func (st *stopping) table(m int, spend float64, holdNone bool) [][]float64 {
	if m < 0 {
		m = 0
	}
	next := make([][]float64, m+1)
	cur := make([][]float64, m+1)
	for mm := range next {
		next[mm] = make([]float64, budgetSteps+1)
		cur[mm] = make([]float64, budgetSteps+1)
	}
	if holdNone && m > 0 {
		for g := range next[m] {
			next[m][g] = -st.penalty
		}
	}
	if m == 0 || len(st.vals) == 0 || spend <= 0 {
		return next
	}
	step := spend / budgetSteps
	inv := 1 / float64(len(st.vals))
	ps := make([]float64, len(st.vals))
	for j := len(st.prices) - 1; j >= 1; j-- {
		pj, w := st.prices[j], 1.0
		if j < len(st.ws) {
			w = st.ws[j]
		}
		for k := range st.vals {
			p := pj
			if k < len(st.qual) {
				p *= st.qual[k]
			}
			if st.bound > 0 && p > st.bound {
				p = st.bound
			}
			ps[k] = p
		}
		for mm := 1; mm <= m; mm++ {
			for g := 0; g <= budgetSteps; g++ {
				budget, cont := step*float64(g), next[mm][g]
				sum := 0.0
				for k, v := range st.vals {
					p := ps[k]
					if p > budget {
						continue
					}
					if x := v - p + interp(next[mm-1], (budget-p)/step) - cont; x > 0 {
						sum += x
					}
				}
				cur[mm][g] = cont + w*sum*inv
			}
		}
		next, cur = cur, next
	}
	return next
}

// interp reads a tabulated row at a fractional grid position (clamped to the grid).
func interp(row []float64, x float64) float64 {
	if x <= 0 {
		return row[0]
	}
	last := len(row) - 1
	if x >= float64(last) {
		return row[last]
	}
	i := int(x)
	f := x - float64(i)
	return row[i]*(1-f) + row[i+1]*f
}

// wait is W(n, m) with the whole budget `spend` still to use.
func (st *stopping) wait(m int, spend float64, holdNone bool) float64 {
	if m <= 0 {
		return 0
	}
	return st.table(m, spend, holdNone)[m][budgetSteps]
}

// decision is the outcome of valuing one round.
type decision struct {
	cap   int64   // the most we pay; 0 = do not buy
	val   float64 // V of the store
	cust  float64 // marginal customers it brings
	theta float64 // value of waiting given up by buying at cap: W_skip − W_buy(cap)
}

// decide computes the bid cap for a store worth val, by the stopping rule, on a grid of bids between lo and hi
// refined by bisection: the largest b with V − b + W(m−1, spend − b) >= W(m, spend). held = stores we hold
// (owned + leading), m = slots still to fill, spend = cash we may still put into the auction for all m slots
// (working capital of every store we would end with excluded).
func (st *stopping) decide(val float64, lo, hi int64, held, m int, spend float64) (int64, float64) {
	if hi < lo || m <= 0 {
		return 0, 0
	}
	if spend < 0 {
		spend = 0
	}
	t := st.table(m, spend, held == 0)
	skip := t[m][budgetSteps]
	gain := func(b int64) (bool, float64) {
		buy := 0.0
		if m > 1 && spend > 0 {
			buy = interp(t[m-1], (spend-float64(b))/spend*budgetSteps)
		}
		return val-float64(b)+buy >= skip, skip - buy
	}
	ok, theta := gain(lo)
	if !ok {
		return 0, theta
	}
	const grid = 12
	best, bad := lo, int64(-1)
	for i := 1; i <= grid; i++ {
		b := lo + (hi-lo)*int64(i)/grid
		if b <= best {
			continue
		}
		if g, th := gain(b); g {
			best, theta = b, th
		} else {
			bad = b
			break
		}
	}
	for bad > best+1 && bad-best > (hi-lo)/512+1 {
		mid := (best + bad) / 2
		if g, th := gain(mid); g {
			best, theta = mid, th
		} else {
			bad = mid
		}
	}
	return best, theta
}

// Bid shading from the room's competing bids.
const (
	bidWindow  = 16 // closed rounds used
	minBidObs  = 4  // fewer observations: fixed shading
	shadeSteps = 32
)

// competingBids: the highest competing bid of each of the last bidWindow closed rounds that we did not win
// (its price; 0 when nobody bought), divided by the store's quality factor (an average-store equivalent).
func competingBids(o *core.Obs, pp pricePath, value func(int64) float64) []float64 {
	var xs []float64
	for i := len(o.Closed) - 1; i >= 0 && len(xs) < bidWindow; i-- {
		r := o.Closed[i]
		if r.Winner != "" && r.Winner == o.Me {
			continue // our own price is only an upper bound of the competition
		}
		p := 0.0
		if r.Winner != "" {
			p = float64(r.PricePaid)
			if p <= 0 {
				p = float64(r.HighBid)
			}
		}
		q := 1.0
		if v := value(r.StoreID); v > 0 {
			q = pp.qual(v)
		}
		xs = append(xs, p/q)
	}
	return xs
}

// shadeBid picks the bid in [lo, cap] that maximizes P(competing bid < bid | competing bid >= above) x
// (cap - bid), the competing bid of a store with price factor q being q x a draw of xs. ok = false with too few
// observations above `above`.
func shadeBid(xs []float64, q, above float64, lo, cap int64) (int64, bool) {
	if cap < lo {
		return 0, false
	}
	var ys []float64
	for _, x := range xs {
		if y := x * q; y >= above {
			ys = append(ys, y)
		}
	}
	if len(ys) < minBidObs {
		return 0, false
	}
	sort.Float64s(ys)
	try := func(a int64, best *int64, bestScore *float64) {
		if a < lo || a > cap {
			return
		}
		n := sort.SearchFloat64s(ys, float64(a)) // competing bids strictly below a
		if score := float64(n) / float64(len(ys)) * float64(cap-a); score > *bestScore {
			*best, *bestScore = a, score
		}
	}
	best, bestScore := cap, 0.0
	for _, y := range ys {
		try(int64(math.Floor(y))+1, &best, &bestScore) // just above an observed bid
	}
	for i := 0; i <= shadeSteps; i++ {
		try(lo+(cap-lo)*int64(i)/shadeSteps, &best, &bestScore)
	}
	return best, true
}
