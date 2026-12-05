package spice

import (
	"math"
	"sort"

	"hackitall/bot/internal/core"
)

// The world model: what the map and the engine's rules imply for one store, plus the few hidden
// settings calibrated from our own sales and rating changes (team/strategy.md 4.1).

// index is a per-call lookup over an observation.
type index struct {
	o        *core.Obs
	store    map[int64]*core.Store
	zone     map[int64]*core.Zone
	mine     map[int64]*core.MyStore
	avgPrice float64 // average listed supplier price
	minPrice int64   // cheapest listed supplier price
	maxPrice int64
	totalPop int
	owned    []int64 // our stores, sorted by id
}

func newIndex(o *core.Obs) *index {
	ix := &index{o: o, store: map[int64]*core.Store{}, zone: map[int64]*core.Zone{}, mine: map[int64]*core.MyStore{}}
	for i := range o.Stores {
		ix.store[o.Stores[i].ID] = &o.Stores[i]
		if o.Me != "" && o.Stores[i].Owner == o.Me {
			ix.owned = append(ix.owned, o.Stores[i].ID)
		}
	}
	for i := range o.Zones {
		ix.zone[o.Zones[i].ID] = &o.Zones[i]
		ix.totalPop += o.Zones[i].Population
	}
	for i := range o.Mine {
		ix.mine[o.Mine[i].ID] = &o.Mine[i]
		if _, ok := ix.store[o.Mine[i].ID]; !ok || ix.store[o.Mine[i].ID].Owner != o.Me {
			ix.owned = append(ix.owned, o.Mine[i].ID) // the private feed knows before the public one
		}
	}
	sort.Slice(ix.owned, func(a, b int) bool { return ix.owned[a] < ix.owned[b] })
	ix.owned = dedup(ix.owned)
	var sum int64
	for i, s := range o.Suppliers {
		sum += s.Price
		if i == 0 || s.Price < ix.minPrice {
			ix.minPrice = s.Price
		}
		if s.Price > ix.maxPrice {
			ix.maxPrice = s.Price
		}
	}
	if n := len(o.Suppliers); n > 0 {
		ix.avgPrice = float64(sum) / float64(n)
	}
	return ix
}

func dedup(a []int64) []int64 {
	out := a[:0]
	for i, v := range a {
		if i == 0 || v != a[i-1] {
			out = append(out, v)
		}
	}
	return out
}

// zc is the customers one zone sends to a store.
type zc struct {
	zone int64
	cust int
}

type sample struct{ price, perCustomer float64 }

// track is what we remember about one of our stores between ticks.
type track struct {
	havePrev   bool
	prevStock  int     // shelf stock after the previous tick
	prevRating float64 // rating after the previous tick
	dueNext    int     // units our ACTIVE contracts deliver at the next tick
	priceNext  int64   // the price in force at the next shopping
	custNext   []zc    // customers expected at the next shopping
	rivalsNext int     // other owned stores in our zones at the next shopping

	avg      float64 // sales-weighted zone average price as our rating change implies it; 0 = not measured
	rivalAvg float64 // the other stores' average price: avg with our own units backed out; 0 = not measured
	ref      float64 // the price a rating point is valued at (fixed point of the plan price)
	refStart float64 // ref as it was when the current tick began
	refTick  int64
	noComp   bool // last tick our price had no effect on the rating (no second seller)
	noSale   int  // consecutive ticks with stock left, a selling price and nothing sold
	probes   int  // probe prices used so far
	starved  int  // consecutive ticks without stock, incoming supply or visible capacity

	probeTick   int64 // the tick the current probe price was chosen for
	probePrice  int64
	starvedTick int64

	// card #56: realized sales on clean selling ticks (no shield, no stockout), against what the plan predicted
	predNext  float64   // the plan's sales for the next shopping (set by remember)
	salesHist []int     // last salesHistN realized sales
	predHist  []float64 // the plan's prediction for each of them
	salesEWMA float64
	predEWMA  float64
	custLast  int // customers at the last recorded tick
}

const (
	salesHistN = 10
	salesAlpha = 0.3
	custJump   = 0.15 // customers changed by more than this since the last recorded tick: trust the plan
)

// recordSales keeps one clean selling tick: realized sales against the plan's prediction.
func (t *track) recordSales(sold int, pred float64, cust int) {
	if pred <= 0 {
		return
	}
	if len(t.salesHist) == 0 {
		t.salesEWMA, t.predEWMA = float64(sold), pred
	} else {
		t.salesEWMA += salesAlpha * (float64(sold) - t.salesEWMA)
		t.predEWMA += salesAlpha * (pred - t.predEWMA)
	}
	t.salesHist = append(t.salesHist, sold)
	t.predHist = append(t.predHist, pred)
	if n := len(t.salesHist); n > salesHistN {
		t.salesHist = t.salesHist[n-salesHistN:]
		t.predHist = t.predHist[n-salesHistN:]
	}
	t.custLast = cust
}

// demandEst: the sales to size supply on. qHat is the best estimate, qLo the lasting flow worth committing
// (long contracts), qHi a high estimate (shelf headroom). Without a usable history (no clean ticks yet, the
// rating still climbing, customers jumped) all three are the plan's sales: never under-order while growing.
func (m *model) demandEst(t *track, pl *plan) (qHat, qLo, qHi float64) {
	qPlan := float64(pl.sales)
	if qPlan <= 0 || !m.p.OverflowSizing {
		return qPlan, qPlan, qPlan
	}
	n := len(t.salesHist)
	cust := 0
	for _, c := range pl.per {
		cust += c.cust
	}
	jump := t.custLast > 0 && math.Abs(float64(cust-t.custLast)) > custJump*float64(t.custLast)
	climbing := pl.rating < core.DefMaxRating-0.1 && n < 3
	if n == 0 || climbing || jump || t.predEWMA <= 0 {
		return qPlan, qPlan, qPlan
	}
	ratio := t.salesEWMA / t.predEWMA
	qHat = qPlan
	switch {
	case ratio < 1:
		// Only shrink supply far below plan when the shelf is already filling up; on a lean shelf
		// shrinking below plan creates a tight-stock -> higher-price -> lower-sales feedback loop (k=2).
		floor := 0.88
		if pl.shelf > 0 && float64(pl.stock) >= 0.55*float64(pl.shelf) {
			floor = 0.50
		}
		qHat = qPlan * math.Max(ratio, floor)
	case ratio > 1.05:
		qHat = qPlan * math.Min(ratio, 1.5) // selling more than planned: follow the growth
	}
	if n < 3 {
		return qHat, qHat * 0.96, math.Max(qHat, qPlan)
	}
	rs := make([]float64, 0, n)
	for i := range t.salesHist {
		rs = append(rs, float64(t.salesHist[i])/t.predHist[i])
	}
	sort.Float64s(rs)
	p20 := rs[int(math.Floor(0.2*float64(n-1)))]
	p80 := rs[int(math.Ceil(0.8*float64(n-1)))]
	return qHat, math.Min(qHat, qPlan*p20), math.Max(qHat, qPlan*p80)
}

type model struct {
	p *Params

	dpc        float64 // demand per customer
	resv       float64 // calibrated reservation price; 0 = k default x average listed price
	calibrated bool
	samples    []sample

	learnedMaxDur int // from a DURATION_LIMIT refusal
	tracks        map[int64]*track

	penPct int // cancel penalty (percent) used for planning: the prior until calibrated (supply.go)
}

func newModel(p *Params) *model {
	return &model{p: p, dpc: core.DefDemandPerCustomer, tracks: map[int64]*track{}, penPct: p.PenaltyPrior}
}

func (m *model) track(id int64) *track {
	t := m.tracks[id]
	if t == nil {
		t = &track{priceNext: -1, probeTick: -1, starvedTick: -1, refTick: -1}
		m.tracks[id] = t
	}
	return t
}

// reservation price: where willing demand reaches zero.
func (m *model) reservation(ix *index) float64 {
	if m.resv > 0 {
		return m.resv
	}
	return core.DefElasticityK * ix.avgPrice
}

// maxDur is the longest contract the server accepts, 0 if not known yet.
func (m *model) maxDur(o *core.Obs) int {
	if o.Set.MaxContractDur > 0 {
		return o.Set.MaxContractDur
	}
	return m.learnedMaxDur
}

// totalTicks is the game length and whether it is known (hint or derived from the duration cap).
func (m *model) totalTicks(o *core.Obs) (int, bool) {
	if o.Set.PlayingTicks > 0 {
		return o.Set.PlayingTicks, true
	}
	if d := m.maxDur(o); d > 0 {
		// cap = floor(T x 0.1) by default: T is within [10 cap, 10 cap + 9]; take the low end (never plan past it).
		return int(math.Round(float64(d) / core.DefMaxDurFraction)), false
	}
	return m.p.DefaultTicks, false
}

func (m *model) ticksLeft(o *core.Obs) int {
	t, _ := m.totalTicks(o)
	left := t - int(o.Tick)
	if left < 0 {
		left = 0
	}
	return left
}

// planDur is the contract length we plan with right now.
func (m *model) planDur(o *core.Obs) int {
	d := m.maxDur(o)
	if d <= 0 {
		d = m.p.FallbackDur
	}
	if m.p.DurCap > 0 && d > m.p.DurCap {
		d = m.p.DurCap
	}
	if t, known := m.totalTicks(o); known {
		if left := t - int(o.Tick); d > left {
			d = left
		}
	}
	return d
}

// costFactor: credits paid per delivered unit, per credit of offered price (rules R1, R2), with the
// endTick-1 cancel only when it pays at the cancel penalty we believe in.
func (m *model) costFactor(d int) float64 {
	switch {
	case d >= 3 && m.p.CancelLast && cancelLastPays(d, m.penPct):
		return (float64(d) - 2*(1-float64(m.penPct)/100)) / float64(d-2)
	case d >= 2:
		return float64(d) / float64(d-1)
	}
	return 2
}

// cancelLastPays: cancelling after endTick-1 returns 2 x (1 - pen) ticks of price for one delivery; the
// delivery costs d/(d-1) ticks of price when bought without the trick. Worth it when 2(1-pen)(d-1) > d.
func cancelLastPays(d, penPct int) bool {
	return d >= 3 && 2*float64(100-penPct)*float64(d-1) > 100*float64(d)
}

// offerFor is what we offer a supplier.
func (m *model) offerFor(s *core.Supplier) int64 {
	return s.Price + m.p.OfferPremium
}

// unitCost is the effective cost of a unit on the shelf: the cheapest drill that has room.
func (m *model) unitCost(ix *index) float64 {
	o := ix.o
	if len(o.Suppliers) == 0 {
		return 0
	}
	best := int64(-1)
	for i := range o.Suppliers {
		s := &o.Suppliers[i]
		if s.Capacity-s.Used < m.p.MinTranche {
			continue
		}
		if best < 0 || s.Price < best {
			best = s.Price
		}
	}
	if best < 0 {
		best = ix.minPrice
	}
	// The usual contract length, not the one the end of the game forces: the cost of the stock we sell.
	d := m.maxDur(o)
	if d <= 0 {
		d = m.p.FallbackDur
	}
	if m.p.DurCap > 0 && d > m.p.DurCap {
		d = m.p.DurCap
	}
	return float64(best+m.p.OfferPremium) * m.costFactor(d)
}

// monopolyPrice p* = (R + c) / 2.
func (m *model) monopolyPrice(ix *index) float64 {
	return (m.reservation(ix) + m.unitCost(ix)) / 2
}

// profitPerCustomer per tick at price p.
func (m *model) profitPerCustomer(ix *index, p float64) float64 {
	r := m.reservation(ix)
	if r <= 0 {
		return 0
	}
	return m.dpc * math.Max(0, 1-p/r) * (p - m.unitCost(ix))
}

// storeProfitPerTick (card #60, N3b): the profit per tick of a store with cust customers and a shelf of shelf
// units, at its best price. Unconstrained, the monopoly price p* = (r + c) / 2 sells q* = P (1 - p*/r) units
// (P = cust x demand per customer). A store sells at most its shelf per tick: when q* > shelf, profit
// (p - c) min(q(p), shelf) is highest where q(p) = shelf, at p = r (1 - shelf/P) (>= p*). With
// AuctionShelfCap off or the shelf unknown (0) it is cust x profitPerCustomer(p*), as before.
func (m *model) storeProfitPerTick(ix *index, cust float64, shelf int) float64 {
	r, c := m.reservation(ix), m.unitCost(ix)
	if r <= 0 || cust <= 0 {
		return 0
	}
	p := (r + c) / 2
	if !m.p.AuctionShelfCap || shelf <= 0 {
		return cust * m.profitPerCustomer(ix, p) // bit-identical to main
	}
	pool := cust * m.dpc
	q := pool * math.Max(0, 1-p/r)
	if q <= float64(shelf) {
		return q * math.Max(0, p-c)
	}
	bind := r * (1 - float64(shelf)/pool)
	bind = math.Min(math.Max(bind, p), r)
	return float64(shelf) * math.Max(0, bind-c)
}

// customers of a store at the given rating: per zone, total, the derivative of the total with respect to the
// rating, and the number of other owned stores it shares zones with.
func (m *model) customers(ix *index, st *core.Store, rating float64) (per []zc, total int, dCdr float64, rivals int) {
	seen := map[int64]bool{}
	for _, zid := range st.Zones {
		z := ix.zone[zid]
		if z == nil {
			continue
		}
		others := 0.0
		for _, sid := range z.Stores {
			if sid == st.ID {
				continue
			}
			if r := ix.store[sid]; r != nil && r.Owner != "" {
				others += r.Rating
				if !seen[sid] {
					seen[sid] = true
					rivals++
				}
			}
		}
		c := core.Customers(z.Population, rating, rating+others)
		per = append(per, zc{zid, c})
		total += c
		if sum := rating + others; sum > 0 {
			dCdr += float64(z.Population) * others / (sum * sum)
		}
	}
	return
}

// pool is the demand of a set of customers at price 0, rounded per zone as the engine does.
func (m *model) pool(per []zc) int {
	n := 0
	for _, c := range per {
		n += core.JavaRound(float64(c.cust) * m.dpc)
	}
	return n
}

// willing demand of a set of customers at an integer price.
func (m *model) willing(ix *index, per []zc, price int64) int {
	r := m.reservation(ix)
	n := 0
	for _, c := range per {
		n += core.WillingDemand(c.cust, m.dpc, price, r)
	}
	return n
}

// ownProb is the chance that a store not auctioned yet ends up owned: free slots over stores.
func (m *model) ownProb(o *core.Obs) float64 {
	if len(o.Teams) == 0 || len(o.Stores) == 0 {
		return 1
	}
	return math.Min(1, float64(len(o.Teams)*maxStores(o))/float64(len(o.Stores)))
}

func maxStores(o *core.Obs) int {
	if o.Set.MaxStores > 0 {
		return o.Set.MaxStores
	}
	return 2
}

// neutralCustomers is what an average owned store gets: every zone's population is shared by its owned stores.
func (m *model) neutralCustomers(ix *index) float64 {
	o := ix.o
	if len(o.Stores) == 0 {
		return 0
	}
	owned := float64(len(o.Stores)) * m.ownProb(o)
	if owned < 1 {
		owned = 1
	}
	return float64(ix.totalPop) / owned
}

// expectedCustomers of a store we might buy, at equal ratings, under the expected ownership of its zones.
// closed = stores whose round is over (their Owner is final).
func (m *model) expectedCustomers(ix *index, st *core.Store, closed map[int64]bool) float64 {
	if !st.ZonesKnown || len(st.Zones) == 0 {
		return m.neutralCustomers(ix)
	}
	prob := m.ownProb(ix.o)
	total := 0.0
	for _, zid := range st.Zones {
		z := ix.zone[zid]
		if z == nil {
			continue
		}
		rivals, unknown := 0.0, false
		for _, sid := range z.Stores {
			if sid == st.ID {
				continue
			}
			r := ix.store[sid]
			switch {
			case r == nil:
			case r.Owner != "":
				rivals++
			case closed[sid]: // sold to nobody: no customers
			default:
				rivals += prob
			}
		}
		for i := range ix.o.Stores {
			if !ix.o.Stores[i].ZonesKnown {
				unknown = true
				break
			}
		}
		if unknown {
			// Members we have not seen yet may still appear in this zone.
			rivals = math.Max(rivals, m.p.AssumedZoneRivals*prob)
		}
		total += float64(z.Population) / (1 + rivals)
	}
	return total
}

// storeValue V: the profit a store should make over the rest of the game (strategy.md 4.1).
func (m *model) storeValue(ix *index, st *core.Store, closed map[int64]bool) float64 {
	t, _ := m.totalTicks(ix.o)
	sell := t - 2 // nothing can be on the shelf before tick 2
	if sell < 1 {
		sell = 1
	}
	return float64(sell) * m.expectedCustomers(ix, st, closed) * m.profitPerCustomer(ix, m.monopolyPrice(ix)) * m.p.ValueRealization
}

// workingCapital: cash to keep per store for its first contracts.
func (m *model) workingCapital(ix *index) int64 {
	if len(ix.o.Suppliers) == 0 {
		return 0
	}
	p := m.monopolyPrice(ix)
	r := m.reservation(ix)
	units := m.neutralCustomers(ix) * m.dpc * math.Max(0, 1-p/r) * 1.5 // flow plus the first buffer
	return int64(math.Ceil(units * float64(ix.minPrice+m.p.OfferPremium) * float64(m.p.WorkingCapitalTicks)))
}

// observe digests a completed tick for one of our stores: sales, demand calibration, zone average price.
// It returns units sold and units destroyed by overflow (for the report).
func (m *model) observe(ix *index, id int64, stock int, shelf int, rating float64, shieldFrom int64) (sold, destroyed int, stockedOut bool) {
	t := m.track(id)
	if !t.havePrev {
		return 0, 0, false
	}
	avail := t.prevStock + t.dueNext
	if shelf > 0 && avail > shelf {
		destroyed = avail - shelf
		avail = shelf
	}
	sold = avail - stock
	if sold < 0 {
		sold = 0 // a delivery we did not expect (e.g. a contract activated late)
	}
	price := t.priceNext
	custTotal := 0
	for _, c := range t.custNext {
		custTotal += c.cust
	}
	if price >= shieldFrom && sold == 0 && avail > 0 && stock == avail && custTotal > 0 &&
		avail >= m.defaultWilling(ix, t.custNext) {
		// Held at the shield with a full tick of demand on the shelf by the default demand line: as below,
		// the model is likely wrong (engine #20: 400 units held at 500 for 340 ticks).
		m.noSaleTick(t)
	}
	if price < 0 || price >= shieldFrom {
		return sold, destroyed, false
	}
	limited := stock == 0 // the shelf ran dry: demand was at least what we sold
	stockedOut = limited && m.willing(ix, t.custNext, price) > sold
	// Nothing sold at a price the model calls a selling price, stock left over: the model is wrong (engine
	// #20: a demand line fitted too steep put the reservation price above the real one, and zero-sale samples
	// cannot correct a fit that rejects flat data; a rivals' average estimated below our cost made every
	// selling price look worse than not selling, and without sales it is never measured again). After
	// NoSaleRescue such ticks both are relearned from the defaults (finalPrice also caps the price).
	if !limited && sold == 0 && stock == avail && custTotal > 0 {
		m.noSaleTick(t)
	} else if sold > 0 {
		t.noSale = 0
	}
	if !limited && custTotal > 0 {
		m.addSample(ix, float64(price), float64(sold)/float64(custTotal))
	}
	// The shelf ran dry on more units than the model thought anyone wanted: demand is at least that. Raise
	// the demand per customer so the next contracts and prices follow; with stock left again, real samples
	// replace this lower bound.
	if r := m.reservation(ix); limited && custTotal > 0 && float64(price) < r {
		if floor := float64(sold) / float64(custTotal) / (1 - float64(price)/r); floor > m.dpc {
			m.dpc = math.Min(floor*(1+m.p.SupplyMargin), 50)
		}
	}

	// Rating change = fulfillment term + price term. With stock left the fulfillment term is exactly the
	// bonus for serving everyone; the rest is 0.05 x (zone average - price) / zone average.
	if sold > 0 && rating > core.DefMinRating+1e-9 && rating < core.DefMaxRating-1e-9 {
		ful := (1 - core.DefFulfillmentTarget) * core.DefFulfillReward
		if limited {
			ful = core.FulfillmentDelta(m.willing(ix, t.custNext, price), sold,
				core.DefFulfillmentTarget, core.DefFulfillReward, core.DefStockoutPenalty)
		}
		x := (rating - t.prevRating - ful) / core.DefRatingDeltaScale
		switch {
		case math.Abs(x) < 1e-6 && t.avg > 0 && math.Abs(float64(price)-t.avg) <= math.Max(1, 0.02*t.avg) && t.rivalsNext > 0:
			// No price effect, but our price is (about) the zone average we expected: a rival selling at
			// our price looks exactly like having no rival. Ambiguous: keep what we believed (concluding
			// "monopoly" made spice jump to p*, take a rating hit and oscillate).
		case math.Abs(x) < 1e-6:
			t.noComp = t.rivalsNext == 0 || !limited
		case x < 0.9 && x > -1000 && !limited:
			// The engine does not bound the price term: a rival dumping at 1 makes x very negative, and it
			// is real information (the zone average fell), not noise.
			t.noComp = false
			est := float64(price) / (1 - x)
			if t.avg <= 0 {
				t.avg = est
			} else {
				t.avg += m.p.AvgSmooth * (est - t.avg)
			}
			if ra := m.rivalAverage(ix, id, t, price, sold, x); ra > 0 {
				if t.rivalAvg <= 0 {
					t.rivalAvg = ra
				} else {
					t.rivalAvg += m.p.AvgSmooth * (ra - t.rivalAvg)
				}
			}
		}
	}
	return sold, destroyed, stockedOut
}

// noSaleTick counts a tick of stock and no sale; every NoSaleRescue of them the demand line and the
// rivals' average restart from the defaults.
func (m *model) noSaleTick(t *track) {
	t.noSale++
	if n := m.p.NoSaleRescue; n > 0 && t.noSale%n == 0 {
		m.resv, m.samples = 0, nil
		t.rivalAvg, t.avg = 0, 0
	}
}

// defaultWilling is the willing demand at the monopoly price of the default demand line (k default x the
// average listed price), whatever the calibration says.
func (m *model) defaultWilling(ix *index, per []zc) int {
	r := core.DefElasticityK * ix.avgPrice
	if r <= 0 {
		return 0
	}
	p := int64(math.Round((r + m.unitCost(ix)) / 2))
	n := 0
	for _, c := range per {
		n += core.WillingDemand(c.cust, core.DefDemandPerCustomer, p, r)
	}
	return n
}

// addSample keeps one (price, units per customer) point and refits the demand line
// units per customer = dpc x (1 - price / reservation).
func (m *model) addSample(ix *index, price, perCustomer float64) {
	m.samples = append(m.samples, sample{price, perCustomer})
	if len(m.samples) > 24 {
		m.samples = m.samples[len(m.samples)-24:]
	}
	var n, sx, sy, sxx, sxy float64
	lo, hi := math.Inf(1), math.Inf(-1)
	for _, s := range m.samples {
		n++
		sx += s.price
		sy += s.perCustomer
		sxx += s.price * s.price
		sxy += s.price * s.perCustomer
		lo, hi = math.Min(lo, s.price), math.Max(hi, s.price)
	}
	den := n*sxx - sx*sx
	if n < 2 || hi-lo < 2 || den <= 0 {
		return
	}
	b := (n*sxy - sx*sy) / den
	a := (sy - b*sx) / n
	if b >= 0 || a <= 0.05 || a > 50 {
		return
	}
	r := -a / b
	if r <= float64(ix.maxPrice) || r > 50*math.Max(1, ix.avgPrice) {
		return
	}
	m.dpc, m.resv, m.calibrated = a, r, true
}

// rivalAverage is the other stores' average price that explains a measured price term x (rating units /
// scale) for our price p and sales: per zone the engine averages over every unit sold there, ours included,
// so x = sum over zones of (our units there / our units) x (1 - p / average), with
// average = (rival units x rival price + our units x p) / (rival units + our units). Rival units come from
// their share of the zone's customers at their price. 0 = no solution (no contested zone, or x out of reach).
func (m *model) rivalAverage(ix *index, id int64, t *track, price int64, sold int, x float64) float64 {
	r := m.reservation(ix)
	if sold <= 0 || r <= 0 || price <= 0 {
		return 0
	}
	type zq struct{ q, nr float64 }
	var zs []zq
	total := 0.0
	for _, c := range t.custNext {
		q := float64(core.WillingDemand(c.cust, m.dpc, price, r))
		nr := 0.0
		if z := ix.zone[c.zone]; z != nil {
			for _, sid := range z.Stores {
				if st := ix.store[sid]; sid != id && st != nil && st.Owner != "" {
					nr = math.Max(0, float64(z.Population-c.cust))
					break
				}
			}
		}
		zs = append(zs, zq{q, nr})
		total += q
	}
	if total <= 0 {
		return 0
	}
	p := float64(price)
	a := t.rivalAvg
	if a <= 0 {
		a = float64(price) / math.Max(0.1, 1-x)
	}
	vol := make([]float64, len(zs))
	for iter := 0; iter < 3; iter++ {
		reach := 0.0
		for i, z := range zs {
			vol[i] = m.p.RivalVolFactor * z.nr * m.dpc * math.Max(0.02, 1-a/r)
			if vol[i] > 0 && z.q > 0 {
				reach += z.q / total
			}
		}
		if reach == 0 || x >= reach-1e-9 {
			return 0
		}
		f := func(a float64) float64 {
			sum := 0.0
			for i, z := range zs {
				if vol[i] <= 0 || z.q <= 0 {
					continue
				}
				avg := (vol[i]*a + z.q*p) / (vol[i] + z.q)
				sum += z.q / total * (1 - p/avg)
			}
			return sum
		}
		lo, hi := 0.01, 50*r
		if f(lo) > x {
			a = lo
			continue
		}
		for k := 0; k < 50; k++ {
			mid := (lo + hi) / 2
			if f(mid) < x {
				lo = mid
			} else {
				hi = mid
			}
		}
		a = (lo + hi) / 2
	}
	return a
}
