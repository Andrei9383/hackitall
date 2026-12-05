package spice

import (
	"math"
	"sort"

	"hackitall/bot/internal/core"
)

// Pricing policy (team/strategy.md 4.3, card #20): per store and per tick, the integer price that maximizes
// this tick's profit plus the value of the rating change it causes, both computed as the engine computes them
// (willing demand per zone with its rounding, the shelf split over zones, fulfillment and price terms, the
// rating clamped to its limits). The shield (nobody willing, stock carried) is one more candidate.

// plan is what we expect of one of our stores at the next shopping, before stock limits.
type plan struct {
	per    []zc    // customers per zone
	pool   int     // their demand at price 0
	rivals int     // other owned stores in our zones
	rating float64 // our rating
	dCdr   float64 // customers gained per rating point
	avg    float64 // the rivals' average price we assume
	model  float64 // the price the search gives without stock limits
	price  int64   // the same, as the integer we would send
	sales  int     // willing demand at that price
	stock  int     // on the shelf now
	shelf  int
	known  bool    // private store state is available (stock is real)
	vRate  float64 // value of one rating point held for one tick, credits (0 = rating does not pay)
}

// shieldPrice is at or above the reservation price with room for a wrong k: nobody is willing, so an empty
// shelf costs no rating (rule R6).
func (s *Spice) shieldPrice(ix *index) int64 {
	r := s.m.reservation(ix)
	if r <= 0 {
		return 1_000_000
	}
	p := int64(math.Ceil(s.p.ShieldFactor*r)) + s.p.ShieldMargin
	if p > 1_000_000 {
		p = 1_000_000
	}
	return p
}

// shieldFrom is the lowest price at which nobody buys.
func (s *Spice) shieldFrom(ix *index) int64 {
	r := s.m.reservation(ix)
	if r <= 0 {
		return 1_000_000
	}
	return int64(math.Ceil(r))
}

// plans builds the plan of every store we own.
func (s *Spice) plans(o *core.Obs, ix *index) map[int64]*plan {
	out := map[int64]*plan{}
	for _, id := range ix.owned {
		pl := &plan{rating: core.DefInitialRating}
		st := ix.store[id]
		if st != nil {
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
		if st != nil && len(st.Zones) > 0 {
			pl.per, _, pl.dCdr, pl.rivals = s.m.customers(ix, st, pl.rating)
		} else {
			// Zones not known: an average store, no reputation math.
			pl.per = []zc{{-1, int(math.Round(s.m.neutralCustomers(ix)))}}
		}
		pl.pool = s.m.pool(pl.per)
		s.planPrice(o, ix, id, pl)
		out[id] = pl
	}
	return out
}

// zview is one zone of a store as the price search sees it.
type zview struct {
	zone     int64
	pool     int     // our customers' demand at price 0
	rivalVol float64 // units the zone's other stores sell at the rivals' average price; 0 = no price term
}

// search is what stays fixed while the candidate prices of one store are compared.
type search struct {
	r        float64 // reservation price
	carry    float64 // value of a unit kept on the shelf: the cost of replacing it (cheapest drill on the last tick)
	cost     float64 // unit cost of the stock we will sell later (margin of the customers a rating point brings)
	dpc      float64
	rating   float64
	h        float64 // ticks a rating change lasts; 0 = rating does not matter
	toCap    bool    // a gain lasts only until the rating would have reached its cap (RepTimeToCap)
	vPerM    float64 // customers gained per rating point x RepWeight
	vRate    float64 // value of one rating point for one tick = vPerM x margin per customer at the reference price
	rivalAvg float64
	zones    []zview
	avail    int // units on the shelf at the next shopping
	due2     int // units arriving at the shopping after it (beyond the shelf they are destroyed)
	due3     int // units arriving one shopping later (card #56: a light penalty on that overflow too)
	shelf    int
	lo, hi   int64 // candidate prices
	shield   bool  // the shield is a candidate (not on the last tick)
	w, take  []int
}

// newSearch prepares the search for one store; avail < 0 = no stock limit (the plan).
func (s *Spice) newSearch(o *core.Obs, ix *index, id int64, pl *plan) *search {
	t := s.m.track(id)
	r, c := s.m.reservation(ix), s.m.unitCost(ix)
	left := s.m.ticksLeft(o)
	sr := &search{r: r, carry: c, cost: c, dpc: s.m.dpc, rating: pl.rating, avail: -1, shelf: pl.shelf,
		toCap: s.p.RepTimeToCap}
	last := left <= 1
	if last && ix.minPrice > 0 {
		sr.carry = float64(ix.minPrice) // what a unit left on the shelf adds to the score at the end
	}
	sr.shield = !last
	// A rating point is credited with the ticks left, at most RepHorizonGame of the game and RepHorizonCap.
	h := float64(left - 1)
	if cap := float64(s.p.RepHorizonCap); h > cap {
		h = cap
	}
	if total, _ := s.m.totalTicks(o); s.p.RepHorizonGame > 0 && h > s.p.RepHorizonGame*float64(total) {
		h = s.p.RepHorizonGame * float64(total)
	}
	if left > 1 && h > 0 {
		sr.h = h
	}
	sr.vPerM = s.p.RepWeight * pl.dCdr

	sr.rivalAvg = t.rivalAvg
	if sr.rivalAvg <= 0 {
		sr.rivalAvg = s.p.PriorAvgFrac * r
	}
	pl.avg = sr.rivalAvg
	contested := pl.rivals > 0 && !t.noComp
	st := ix.store[id]
	for _, z := range pl.per {
		v := zview{zone: z.zone, pool: core.JavaRound(float64(z.cust) * s.m.dpc)}
		if zn := ix.zone[z.zone]; contested && zn != nil && st != nil && r > 0 {
			others := false
			for _, sid := range zn.Stores {
				if o2 := ix.store[sid]; sid != id && o2 != nil && o2.Owner != "" {
					others = true
					break
				}
			}
			if nr := zn.Population - z.cust; others && nr > 0 {
				v.rivalVol = s.p.RivalVolFactor * float64(nr) * s.m.dpc * math.Max(0.02, 1-sr.rivalAvg/r)
			}
		}
		sr.zones = append(sr.zones, v)
	}
	sort.Slice(sr.zones, func(a, b int) bool { return sr.zones[a].zone < sr.zones[b].zone })
	sr.w, sr.take = make([]int, len(sr.zones)), make([]int, len(sr.zones))

	sr.hi = int64(math.Ceil(r)) - 1
	sr.lo = 1
	if contested {
		// Guards against a wrong model: not below cost plus a margin, not deeper than MaxUndercut under the
		// rivals' average (unless units would otherwise be destroyed: see best).
		floor := math.Max(sr.carry*(1+s.p.MinMargin), sr.rivalAvg*(1-s.p.MaxUndercut))
		sr.lo = int64(math.Ceil(floor))
	}
	if sr.lo < 1 {
		sr.lo = 1
	}
	if sr.lo > sr.hi {
		sr.lo = sr.hi
	}
	return sr
}

// margin per customer per tick at price p.
func (sr *search) margin(p float64) float64 {
	if sr.r <= 0 {
		return 0
	}
	return math.Max(0, sr.dpc*math.Max(0, 1-p/sr.r)*(p-sr.cost))
}

// eval scores one candidate price (shield = nobody willing): this tick's profit, minus the units destroyed
// at the next delivery, plus the value of the rating change. It returns the score, willing demand and sales.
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
			// Assume the same sales at the next shopping: what is left then meets the deliveries after it.
			s2 := sr.avail - sold + sr.due2
			if s2 > sr.shelf {
				s2 = sr.shelf
			}
			if s2 -= sold; s2 < 0 {
				s2 = 0
			}
			if lost := s2 + sr.due3 - sr.shelf; lost > 0 {
				score -= 0.5 * float64(lost) * sr.carry
			}
		}
	}
	if sr.h <= 0 || sr.vRate <= 0 || willing == 0 {
		return score, willing, sold
	}
	d := core.FulfillmentDelta(willing, sold, core.DefFulfillmentTarget, core.DefFulfillReward, core.DefStockoutPenalty)
	if sold > 0 {
		for i, z := range sr.zones {
			q := float64(sr.take[i])
			if q == 0 || z.rivalVol <= 0 {
				continue
			}
			// The zone's sales-weighted average includes our own units at p.
			avg := (z.rivalVol*sr.rivalAvg + q*float64(p)) / (z.rivalVol + q)
			if avg > 0 {
				d += q / float64(sold) * (avg - float64(p)) / avg * core.DefRatingDeltaScale
			}
		}
	}
	gain := math.Min(core.DefMaxRating, math.Max(core.DefMinRating, sr.rating+d)) - sr.rating
	if gain > 0 && sr.toCap {
		// A gain lasts the horizon, or until the rating would have reached its cap anyway.
		score += sr.vRate * math.Min(gain*sr.h, core.DefMaxRating-sr.rating)
	} else {
		score += sr.vRate * gain * sr.h
	}
	return score, willing, sold
}

// best is the candidate with the highest score; shield = the shield wins. A price nobody is willing to pay
// is never chosen as such: the shield price does that with room for a wrong reservation price.
func (sr *search) best() (price int64, shield bool) {
	bestScore := math.Inf(-1)
	price = -1
	bestSold := 0
	try := func(p int64) {
		if sc, w, sold := sr.eval(p, false); w > 0 && sc > bestScore {
			bestScore, price, bestSold = sc, p, sold
		}
	}
	scan := func(lo, hi, step int64) {
		for p := lo; p <= hi; p += step {
			try(p)
		}
	}
	lo := sr.lo
	if sr.avail >= 0 && sr.shelf > 0 && lo > 1 {
		// Units that would be destroyed at the next delivery are worth selling below the guards.
		if _, _, sold := sr.eval(lo, false); sr.avail-sold+sr.due2 > sr.shelf {
			lo = 1
		}
	}
	if n := sr.hi - lo + 1; n > 240 {
		// A wide price range (expensive goods): coarse grid, then every price around the best.
		step := n/120 + 1
		scan(lo, sr.hi, step)
		if price > 0 {
			c := price
			scan(maxI64(lo, c-step), minI64(sr.hi, c+step), 1)
		}
	} else {
		scan(lo, sr.hi, 1)
	}
	// The shield keeps scarce units for the next tick: only when the best price sells all of them. With stock
	// left over it would only stop the store selling to spare its rating, and nothing then corrects a too low
	// estimate of the rivals' average (no sale, no measurement): a store froze for the rest of a 500-tick
	// engine game.
	short := sr.avail >= 0 && bestSold >= sr.avail
	if price < 0 || (sr.shield && short) {
		if sc, _, _ := sr.eval(0, true); price < 0 || sc > bestScore {
			return 0, true
		}
	}
	return price, false
}

func maxI64(a, b int64) int64 {
	if a > b {
		return a
	}
	return b
}

func minI64(a, b int64) int64 {
	if a < b {
		return a
	}
	return b
}

// allocUnits splits stock over the zones' demand as the engine does: proportional whole units, the rest to
// the largest remainders (ties to the first zone).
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

// planPrice fills the plan's price: the search without stock limits. The value of a rating point uses the
// margin at the price we will actually charge, found as a fixed point from last tick's.
func (s *Spice) planPrice(o *core.Obs, ix *index, id int64, pl *plan) {
	r := s.m.reservation(ix)
	if r <= 0 {
		pl.model, pl.price = 0, s.shieldPrice(ix)
		return
	}
	t := s.m.track(id)
	if t.refTick != o.Tick {
		t.refTick, t.refStart = o.Tick, t.ref
	}
	sr := s.newSearch(o, ix, id, pl)
	sr.shield = false
	ref := t.refStart
	if ref <= 0 {
		ref = s.m.monopolyPrice(ix)
	}
	price := int64(-1)
	for i := 0; i < 4; i++ {
		sr.vRate = sr.vPerM * sr.margin(ref)
		p, _ := sr.best()
		if p < 0 {
			break
		}
		if p == price {
			break
		}
		price = p
		ref = (ref + float64(p)) / 2
	}
	if price < 0 {
		price = clampPrice(int64(math.Round(s.m.monopolyPrice(ix))), r)
	}
	t.ref = ref
	pl.vRate = sr.vRate
	pl.model = float64(price)
	pl.price = clampPrice(price, r)
	pl.sales = s.m.willing(ix, pl.per, pl.price)
}

// clampPrice keeps a selling price an integer in [1, below the reservation price].
func clampPrice(p int64, reservation float64) int64 {
	if top := int64(math.Ceil(reservation)) - 1; p > top {
		p = top
	}
	if p < 1 {
		p = 1
	}
	return p
}

// dueNext is what our ACTIVE contracts deliver to a store at the next tick.
func (s *Spice) dueNext(o *core.Obs, store int64) int {
	n := 0
	for i := range o.Contracts {
		c := &o.Contracts[i]
		if c.StoreID == store && c.Status == core.Active && c.EndTick > o.Tick && !s.cancelSent[c.ID] && !isProbe(c.Tag) {
			n += c.Qty
		}
	}
	return n
}

// dueAfter is what arrives at a store the tick after the next one: ACTIVE contracts still delivering then
// (not the last delivery we cancel at endTick-1) and the contracts signed this tick.
func (s *Spice) dueAfter(o *core.Obs, store int64) int {
	n := 0
	t2 := o.Tick + 2
	for i := range o.Contracts {
		c := &o.Contracts[i]
		if c.StoreID != store || c.Status != core.Active || s.cancelSent[c.ID] || isProbe(c.Tag) {
			continue
		}
		last := c.EndTick
		if s.p.CancelLast && c.Duration >= 3 {
			last--
		}
		if last >= t2 {
			n += c.Qty
		}
	}
	for i := range s.sent {
		if a := &s.sent[i]; a.Kind == core.Sign && a.Store == store && a.Dur >= 2 && !isProbe(a.Tag) {
			n += a.Qty
		}
	}
	return n
}

// dueThird is what arrives at a store at tick+3: ACTIVE contracts still delivering then and the contracts
// signed this tick that last that long (card #56, pricing lookahead).
func (s *Spice) dueThird(o *core.Obs, store int64) int {
	n := 0
	t3 := o.Tick + 3
	last := func(end int64, dur int) int64 {
		if s.p.CancelLast && dur >= 3 {
			return end - 1
		}
		return end
	}
	for i := range o.Contracts {
		c := &o.Contracts[i]
		if c.StoreID != store || c.Status != core.Active || s.cancelSent[c.ID] || isProbe(c.Tag) {
			continue
		}
		if last(c.EndTick, c.Duration) >= t3 {
			n += c.Qty
		}
	}
	for i := range s.sent {
		if a := &s.sent[i]; a.Kind == core.Sign && a.Store == store && !isProbe(a.Tag) &&
			last(o.Tick+int64(a.Dur), a.Dur) >= t3 {
			n += a.Qty
		}
	}
	return n
}

// finalPrice is the price for the next shopping given what will be on the shelf.
func (s *Spice) finalPrice(o *core.Obs, ix *index, id int64, pl *plan) int64 {
	r := s.m.reservation(ix)
	avail := pl.stock + s.dueNext(o, id)
	if pl.shelf > 0 && avail > pl.shelf {
		avail = pl.shelf
	}
	if avail <= 0 || r <= 0 {
		return s.shieldPrice(ix)
	}
	sr := s.newSearch(o, ix, id, pl)
	sr.avail, sr.due2, sr.vRate = avail, s.dueAfter(o, id), pl.vRate
	if s.p.OverflowSizing {
		sr.due3 = s.dueThird(o, id)
	}
	price, shield := sr.best()
	t := s.m.track(id)
	if n := s.p.NoSaleRescue; n > 0 && t.noSale >= n {
		// Ticks of stock and no sale: sell at the default line's monopoly price at most until a sale resets it.
		if safe := clampPrice(int64(math.Round(s.m.monopolyPrice(ix))), r); shield || price > safe {
			price, shield = safe, false
		}
	}
	if shield {
		return s.shieldPrice(ix)
	}

	// Two probe prices early, to measure the demand line (only useful while stock is not the limit).
	if !s.m.calibrated && s.p.ProbeTicks > 0 && s.p.ProbeSpread > 0 {
		if t.probeTick == o.Tick && t.probePrice > 0 {
			price = t.probePrice
		} else if t.probes < s.p.ProbeTicks {
			f := 1 - s.p.ProbeSpread
			if t.probes%2 == 1 {
				f = 1 + s.p.ProbeSpread
			}
			if cand := clampPrice(int64(math.Round(float64(price)*f)), r); s.m.willing(ix, pl.per, cand) < avail {
				price = cand
				t.probes++
				t.probeTick, t.probePrice = o.Tick, cand
			}
		}
	}
	return clampPrice(price, r)
}

// pricing returns the SetPrice actions for this call: only for prices that change.
func (s *Spice) pricing(o *core.Obs, ix *index, plans map[int64]*plan) []core.Action {
	var acts []core.Action
	for _, id := range ix.owned {
		pl := plans[id]
		if pl == nil {
			continue
		}
		if a, ok := s.setPrice(ix, id, s.finalPrice(o, ix, id, pl), "price"); ok {
			acts = append(acts, a)
		}
	}
	return acts
}

// currentPrice is the price in force for a store as far as we know (-1 = none).
func (s *Spice) currentPrice(ix *index, id int64) int64 {
	if p, ok := s.pendPrice[id]; ok {
		return p
	}
	if my := ix.mine[id]; my != nil && my.Price >= 0 {
		return my.Price
	}
	if p, ok := s.accPrice[id]; ok {
		return p
	}
	return -1
}

// setPrice builds a SetPrice unless that price is already in force or on its way.
func (s *Spice) setPrice(ix *index, id, want int64, tag string) (core.Action, bool) {
	if want == s.currentPrice(ix, id) || s.priceFails[id] >= 3 {
		return core.Action{}, false
	}
	s.pendPrice[id] = want
	return core.Action{Kind: core.SetPrice, Store: id, Price: want, Tag: tag}, true
}

// shieldOwned prices every store we own and have never priced at the shield price: a store must never
// reach PLAYING without a price (it would sell for free).
func (s *Spice) shieldOwned(ix *index) []core.Action {
	var acts []core.Action
	for _, id := range ix.owned {
		if s.currentPrice(ix, id) >= 0 {
			continue
		}
		if a, ok := s.setPrice(ix, id, s.shieldPrice(ix), "shield"); ok {
			acts = append(acts, a)
		}
	}
	return acts
}
