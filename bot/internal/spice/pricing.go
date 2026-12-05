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
	ref    float64 // the reference price vRate was computed at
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

// emptyPrice is the price of a store with nothing on the shelf: the shield, or (ZeroStockMaxShield) the
// highest legal price, at which nobody is willing whatever the real k (no stockout rating hit).
func (s *Spice) emptyPrice(ix *index) int64 {
	if s.p.ZeroStockMaxShield {
		return maxLegalPrice
	}
	return s.shieldPrice(ix)
}

const maxLegalPrice = 1_000_000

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
	for k := range s.assume {
		delete(s.assume, k)
	}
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
		s.assume[id] = pl.price
		out[id] = pl
	}
	// Stores sharing a zone (JointOwnZones): plan again, each now seeing the other's planned price.
	for _, g := range s.ownGroups(ix) {
		for _, id := range g {
			if pl := out[id]; pl != nil {
				s.planPrice(o, ix, id, pl)
				s.assume[id] = pl.price
			}
		}
	}
	if s.p.DumpShield {
		// Card #107: a store held at the dump shield last tick buys nothing new (no sales planned) until it sells.
		for id, pl := range out {
			if s.m.track(id).dsRun > 0 {
				pl.sales = 0
			}
		}
	}
	return out
}

// ownGroups are the sets of two or more of our stores linked by shared zones (JointOwnZones), by id.
func (s *Spice) ownGroups(ix *index) [][]int64 {
	if !s.p.JointOwnZones || len(ix.owned) < 2 {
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
	for _, id := range ix.owned { // ix.owned is sorted: groups come out in id order, members too
		if g := byRoot[id]; len(g) >= 2 && g[0] == id {
			out = append(out, g)
		}
	}
	return out
}

// assumedPrice is the price we expect one of our stores to charge at the next shopping (plan or joint search).
func (s *Spice) assumedPrice(ix *index, id int64) int64 {
	if p, ok := s.assume[id]; ok {
		return p
	}
	return s.currentPrice(ix, id)
}

// zview is one zone of a store as the price search sees it.
type zview struct {
	zone       int64
	pool       int     // our customers' demand at price 0
	rivalVol   float64 // units the zone's other stores sell at the rivals' average price; 0 = no price term
	rivalPrice float64 // the zone's rivals' average price when their public prices give it; 0 = use search.rivalAvg

	// JointOwnZones: our other stores in the zone (part of the average, not rivals).
	ownIDs   []int64
	ownCusts []int
	ownVol   float64 // their units at ownPrice
	ownPrice float64

	rivN, rivRating float64 // other houses' stores in the zone and the sum of their ratings
	dcdr            float64 // our customers gained here per rating point (from other houses)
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

	// card #59
	ref     float64 // the reference price of vRate (AsymCapDip's refill drift)
	ful     float64 // rating bonus for serving everyone: (1 - target) x reward scale
	reward  float64 // fulfillmentRewardScale, stockoutPenaltyScale, ratingDeltaScale (calibrated)
	pen     float64
	scale   float64
	asym    bool    // AsymCapDip
	drainW  float64 // RivalDrainWeight
	dcdrSum float64
	cshare  float64 // share of our pool in zones where another house sells
	lastD   float64 // the rating change of the last eval (EdgeRiding)

	// card #107 (DumpShield)
	dump       bool // the shield is a candidate with stock to spare (rivals' average below our cost)
	dumpChosen bool // best() chose the shield only because of dump
}

// newSearch prepares the search for one store; avail < 0 = no stock limit (the plan).
func (s *Spice) newSearch(o *core.Obs, ix *index, id int64, pl *plan) *search {
	t := s.m.track(id)
	r, c := s.m.reservation(ix), s.m.unitCost(ix)
	left := s.m.ticksLeft(o)
	sr := &search{r: r, carry: c, cost: c, dpc: s.m.dpc, rating: pl.rating, avail: -1, shelf: pl.shelf,
		toCap: s.p.RepTimeToCap, reward: s.m.fulfillReward(), pen: s.m.stockoutPen(), scale: s.m.ratingDeltaScale(),
		asym: s.p.AsymCapDip, drainW: s.p.RivalDrainWeight, ref: pl.ref}
	sr.ful = (1 - core.DefFulfillmentTarget) * sr.reward
	last := s.m.lastTick(o) // never on an estimated game length (SoftHiddenHorizon)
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
		if inf := s.inferredRivalAvg(ix, pl); inf > 0 {
			sr.rivalAvg = inf // the rivals' prices their revenue implies (PublicCalibrate): better than a prior
		}
	}
	contested := pl.rivals > 0 && !t.noComp
	st := ix.store[id]
	rating := func(sid int64) float64 {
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
	for _, z := range pl.per {
		v := zview{zone: z.zone, pool: core.JavaRound(float64(z.cust) * s.m.dpc)}
		zn := ix.zone[z.zone]
		if zn == nil || st == nil || r <= 0 {
			sr.zones = append(sr.zones, v)
			continue
		}
		// Compute rival ratings/volumes; with JointOwnZones, our other stores in the zone are part of the
		// zone's average at their own price rather than treated as rivals.
		sum := 0.0
		for _, sid := range zn.Stores {
			if x := ix.store[sid]; sid == id || (s.p.JointOwnZones && ix.isMine(sid)) || (x != nil && x.Owner != "") {
				sum += rating(sid)
			}
		}
		rest := zn.Population - z.cust
		for _, sid := range zn.Stores {
			x := ix.store[sid]
			switch {
			case sid == id:
			case s.p.JointOwnZones && ix.isMine(sid):
				c2 := core.Customers(zn.Population, rating(sid), sum)
				rest -= c2
				v.ownIDs = append(v.ownIDs, sid)
				v.ownCusts = append(v.ownCusts, c2)
			case x != nil && x.Owner != "":
				v.rivN++
				v.rivRating += rating(sid)
			}
		}
		if sum > 0 {
			v.dcdr = float64(zn.Population) * v.rivRating / (sum * sum)
		}
		if contested && v.rivN > 0 && rest > 0 {
			rp := sr.rivalAvg
			pubUnits, pubOK := 0.0, false
			if s.p.UsePublicPrice {
				var zp float64
				if zp, pubUnits, pubOK = s.m.zoneRivalPrice(ix, zn, rating, id, true); pubOK {
					v.rivalPrice, rp = zp, zp
					if zp > 0 {
						pubNum += float64(v.pool) * zp
						pubPool += float64(v.pool)
					}
				}
			}
			switch {
			case pubOK:
				v.rivalVol = s.p.RivalVolFactor * pubUnits // 0 when every rival prices itself out
			default:
				v.rivalVol = s.p.RivalVolFactor * float64(rest) * s.m.dpc * math.Max(0.02, 1-rp/r)
			}
		}
		s.refreshOwn(sr, &v)
		sr.zones = append(sr.zones, v)
	}
	if pubPool > 0 {
		sr.rivalAvg = pubNum / pubPool // the rivals' public prices: exact, not estimated
	}
	pl.avg = sr.rivalAvg
	sort.Slice(sr.zones, func(a, b int) bool { return sr.zones[a].zone < sr.zones[b].zone })
	sr.w, sr.take = make([]int, len(sr.zones)), make([]int, len(sr.zones))
	tot, con := 0.0, 0.0
	for _, z := range sr.zones {
		sr.dcdrSum += z.dcdr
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

// refreshOwn sets a zone's units and average price of our other stores from the prices we assume for them.
func (s *Spice) refreshOwn(sr *search, v *zview) {
	v.ownVol, v.ownPrice = 0, 0
	if len(v.ownIDs) == 0 || sr.r <= 0 {
		return
	}
	num := 0.0
	for i, o2 := range v.ownIDs {
		p2, ok := s.assume[o2]
		if !ok || p2 <= 0 || float64(p2) >= sr.r {
			continue // not selling (shield, empty shelf, no price): no units in the average
		}
		u := float64(core.WillingDemand(v.ownCusts[i], sr.dpc, p2, sr.r))
		v.ownVol += u
		num += u * float64(p2)
	}
	if v.ownVol > 0 {
		v.ownPrice = num / v.ownVol
	}
}

// inferredRivalAvg is the rivals' average price over our zones from their inferred prices (pool-weighted);
// 0 = some zone has a rival of unknown price.
func (s *Spice) inferredRivalAvg(ix *index, pl *plan) float64 {
	if !s.p.PublicCalibrate {
		return 0
	}
	rating := func(sid int64) float64 {
		if x := ix.store[sid]; x != nil {
			return x.Rating
		}
		return 0
	}
	num, den := 0.0, 0.0
	for _, z := range pl.per {
		zn := ix.zone[z.zone]
		if zn == nil {
			continue
		}
		p, units, ok := s.m.zoneRivalPrice(ix, zn, rating, -1, false)
		if !ok {
			return 0
		}
		if units > 0 {
			num += float64(z.cust) * p
			den += float64(z.cust)
		}
	}
	if den <= 0 {
		return 0
	}
	return num / den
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
	d, drain := sr.ratingDelta(p, willing, sold)
	gain := math.Min(core.DefMaxRating, math.Max(core.DefMinRating, sr.rating+d)) - sr.rating
	switch {
	case gain > 0 && sr.toCap:
		// A gain lasts the horizon, or until the rating would have reached its cap anyway.
		score += sr.vRate * math.Min(gain*sr.h, core.DefMaxRating-sr.rating)
	case gain < 0 && sr.asym && sold == willing && sr.rating >= core.DefMaxRating-0.05:
		// At the cap, a dip caused by the price alone (everyone served) refills at the normal drift g: it
		// costs the area of the refill, gain^2 / 2g, never more than the linear value. Stockouts stay linear.
		lin := -gain * sr.h
		if g := sr.refillDrift(); g > 1e-4 {
			lin = math.Min(lin, gain*gain/(2*g))
		}
		score -= sr.vRate * lin
	default:
		score += sr.vRate * gain * sr.h
	}
	if drain > 0 {
		score += sr.vRate * drain * sr.h
	}
	return score, willing, sold
}

// ratingDelta is the rating change at price p (fulfillment + price terms, before the clamp) and, with
// RivalDrainWeight, the rivals' rating loss our price causes, as the equivalent own rating gain.
func (sr *search) ratingDelta(p int64, willing, sold int) (d, drain float64) {
	d = core.FulfillmentDelta(willing, sold, core.DefFulfillmentTarget, sr.reward, sr.pen)
	if sold > 0 {
		for i, z := range sr.zones {
			q := float64(sr.take[i])
			if q == 0 || (z.rivalVol <= 0 && z.ownVol <= 0) {
				continue // one seller only: no price term (our other store makes two sellers)
			}
			rp := sr.rivalAvg
			if z.rivalPrice > 0 {
				rp = z.rivalPrice
			}
			// The zone's sales-weighted average includes our own units at p and our other stores' units.
			avg := (z.rivalVol*rp + z.ownVol*z.ownPrice + q*float64(p)) / (z.rivalVol + z.ownVol + q)
			if avg <= 0 {
				continue
			}
			d += q / float64(sold) * (avg - float64(p)) / avg * sr.scale
			if sr.drainW > 0 && z.rivalVol > 0 && z.rivN > 0 && sr.dcdrSum > 0 && float64(p) < rp {
				// The rivals' units are priced against the same average: below it we pull their rating down.
				// Their rating sum falling by n x drop moves as many customers to us as our rating rising by
				// drop x rating / their average rating.
				rivR := z.rivRating / z.rivN
				if rivR > core.DefMinRating+0.15 {
					base := clampRating(rivR + sr.ful)
					drop := base - clampRating(rivR+sr.ful+sr.scale*(avg-rp)/avg)
					if drop > 0 {
						drain += z.dcdr / sr.dcdrSum * drop * sr.rating / rivR
					}
				}
			}
		}
	}
	drain = sr.drainW * math.Min(drain, sr.scale)
	sr.lastD = d
	return d, drain
}

// refillDrift is the rating drift at the reference price with everyone served: the fulfillment bonus, plus
// the price term when the reference is above the rivals' average (then lower); conservative below it.
func (sr *search) refillDrift() float64 {
	g := sr.ful
	if sr.rivalAvg > 0 && sr.ref > sr.rivalAvg*1.02 {
		g += sr.scale * sr.cshare * (sr.rivalAvg - sr.ref) / sr.rivalAvg
	}
	return g
}

func clampRating(r float64) float64 {
	return math.Min(core.DefMaxRating, math.Max(core.DefMinRating, r))
}

// best is the candidate with the highest score; shield = the shield wins. A price nobody is willing to pay
// is never chosen as such: the shield price does that with room for a wrong reservation price.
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
	// The shield keeps scarce units for the next tick: only when the best price sells all of them. With stock
	// left over it would only stop the store selling to spare its rating, and nothing then corrects a too low
	// estimate of the rivals' average (no sale, no measurement): a store froze for the rest of a 500-tick
	// engine game.
	short := sr.avail >= 0 && bestSold >= sr.avail
	// Card #107 (DumpShield): rivals selling below our cost make every selling price cost rating; the shield
	// is then weighed even with stock to spare (finalSearch caps the run and the next sale measures again).
	if price < 0 || (sr.shield && (short || sr.dump)) {
		if sc, _, _ := sr.eval(0, true); price < 0 || sc > bestScore {
			sr.dumpChosen = price >= 0 && sr.dump
			return 0, true
		}
	}
	return price, false
}

// dumpedAvg (card #107) is the rivals' average price over the zones where they sell (pool-weighted, the
// zone's public price when known); false = no contested zone.
func (sr *search) dumpedAvg() (float64, bool) {
	num, den := 0.0, 0.0
	for _, z := range sr.zones {
		if z.rivalVol <= 0 || z.pool <= 0 {
			continue
		}
		rp := sr.rivalAvg
		if z.rivalPrice > 0 {
			rp = z.rivalPrice
		}
		num += float64(z.pool) * rp
		den += float64(z.pool)
	}
	if den <= 0 {
		return 0, false
	}
	return num / den, true
}

// span is the candidate range and the step of its coarse pass.
func (sr *search) span() (lo, hi, step int64) {
	lo, hi, step = sr.lo, sr.hi, 1
	if sr.avail >= 0 && sr.shelf > 0 && lo > 1 {
		// Units that would be destroyed at the next delivery are worth selling below the guards.
		if _, _, sold := sr.eval(lo, false); sr.avail-sold+sr.due2 > sr.shelf {
			lo = 1
		}
	}
	if n := hi - lo + 1; n > 240 {
		step = n/120 + 1 // a wide price range (expensive goods): coarse grid, then every price around the best
	}
	return lo, hi, step
}

// scan tries every candidate of [lo, hi] (a coarse grid when step > 1, then every price around cur()).
func (sr *search) scan(lo, hi, step int64, try func(int64), cur func() int64) {
	for p := lo; p <= hi; p += step {
		try(p)
	}
	if step > 1 {
		if c := cur(); c > 0 {
			for p := maxI64(lo, c-step); p <= minI64(hi, c+step); p++ {
				try(p)
			}
		}
	}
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
		sr.vRate, sr.ref = sr.vPerM*sr.margin(ref), ref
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
	pl.vRate, pl.ref = sr.vRate, sr.ref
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

// finalSearch is the stock-limited search of a store; nil = nothing on the shelf (or no demand line).
func (s *Spice) finalSearch(o *core.Obs, ix *index, id int64, pl *plan) (*search, int) {
	avail := pl.stock + s.dueNext(o, id)
	if pl.shelf > 0 && avail > pl.shelf {
		avail = pl.shelf
	}
	if avail <= 0 || s.m.reservation(ix) <= 0 {
		return nil, avail
	}
	sr := s.newSearch(o, ix, id, pl)
	sr.avail, sr.due2, sr.vRate, sr.ref = avail, s.dueAfter(o, id), pl.vRate, pl.ref
	if s.p.OverflowSizing {
		sr.due3 = s.dueThird(o, id)
	}
	if s.p.DumpShield && sr.shield {
		t := s.m.track(id)
		if a, ok := sr.dumpedAvg(); ok && a < s.p.DumpShieldFrac*sr.cost {
			// Rivals sell below our cost. Dumps end: the rating a sale loses now is worth the margin of the
			// market as it was before it (the plan's reference price then, not the dumped one). While the run
			// of shield ticks is under its cap the shield is a candidate even with stock to spare; the eval
			// chooses. (No price below the usual floor: the search's own overflow rule is the only way down,
			// a store selling at 1 to buy rating went broke under a rival that never stops, card #107.)
			if t.dsRef > sr.ref {
				sr.vRate = sr.vPerM * sr.margin(t.dsRef)
			}
			sr.dump = t.dsRun < s.p.DumpShieldMaxRun
		} else {
			t.dsRef = sr.ref
		}
	}
	return sr, avail
}

// noStockPrice is the price of a store finalSearch has no search for.
func (s *Spice) noStockPrice(ix *index) int64 {
	if s.m.reservation(ix) <= 0 {
		return s.shieldPrice(ix)
	}
	return s.emptyPrice(ix)
}

// finalPrice is the price for the next shopping given what will be on the shelf.
func (s *Spice) finalPrice(o *core.Obs, ix *index, id int64, pl *plan) int64 {
	sr, avail := s.finalSearch(o, ix, id, pl)
	if sr == nil {
		return s.noStockPrice(ix)
	}
	price, shield := sr.best()
	return s.finishPrice(o, ix, id, pl, sr, avail, price, shield)
}

// finishPrice applies to the search's choice the rescue after ticks without a sale, the shield, the probes
// and edge riding.
func (s *Spice) finishPrice(o *core.Obs, ix *index, id int64, pl *plan, sr *search, avail int, price int64, shield bool) int64 {
	r := s.m.reservation(ix)
	t := s.m.track(id)
	if n := s.p.NoSaleRescue; n > 0 && t.noSale >= n {
		// Ticks of stock and no sale: sell at the default line's monopoly price at most until a sale resets it.
		if safe := clampPrice(int64(math.Round(s.m.monopolyPrice(ix))), r); shield || price > safe {
			price, shield = safe, false
		}
	}
	price, shield = s.noSaleCap(ix, t, price, shield) // card #83
	if shield {
		if s.p.DumpShield {
			t.dsWant = sr.dumpChosen // card #107
		}
		return s.shieldPrice(ix)
	}

	probed := false
	// Two probe prices early, to measure the demand line (only useful while stock is not the limit).
	if !s.m.calibrated && s.p.ProbeTicks > 0 && s.p.ProbeSpread > 0 {
		if t.probeTick == o.Tick && t.probePrice > 0 {
			price, probed = t.probePrice, true
		} else if t.probes < s.p.ProbeTicks {
			f := 1 - s.p.ProbeSpread
			if t.probes%2 == 1 {
				f = 1 + s.p.ProbeSpread
			}
			if cand := clampPrice(int64(math.Round(float64(price)*f)), r); s.m.willing(ix, pl.per, cand) < avail {
				price, probed = cand, true
				t.probes++
				t.probeTick, t.probePrice = o.Tick, cand
			}
		}
	}
	// After a stockout the model did not expect (StockoutInvertCal): one price 15% above the one that ran
	// dry, for a sample with stock left over.
	if !probed && t.upProbe > 0 && !s.m.lastTick(o) {
		if cand := clampPrice(int64(math.Round(float64(t.upProbe)*1.15)), r); cand > price {
			price = cand
		}
		t.probeTick, t.probePrice, t.upProbe = o.Tick, price, 0
		probed = true
	} else if !probed && t.probeTick == o.Tick && t.probePrice > 0 {
		price, probed = t.probePrice, true // the up-probe chosen earlier this tick
	}
	if !probed {
		price = s.edgeRide(o, ix, id, pl, sr, avail, price)
	}
	price, _ = s.noSaleCap(ix, t, price, false) // card #83: no probe above a price nobody bought at
	return clampPrice(price, r)
}

// edgeSafety is the rating drift edge riding keeps at the cap (so the rating stays pinned).
const edgeSafety = 0.001

// edgeRide (EdgeRiding): with the rating pinned at the cap, the price that keeps it there can still rise:
// up to the model's edge (the highest price whose rating change stays >= +edgeSafety), and after 3 pinned
// ticks one unit above the last price, to find the edge the model does not see. A dip just below the cap
// measures the rivals' average exactly (observe) and freezes the +1 steps for 4 ticks. Never above the
// monopoly price, never a price that runs out of stock, never on the last tick.
func (s *Spice) edgeRide(o *core.Obs, ix *index, id int64, pl *plan, sr *search, avail int, price int64) int64 {
	t := s.m.track(id)
	if !s.p.EdgeRiding || s.m.lastTick(o) || t.capTicks < 2 || pl.rating < core.DefMaxRating-1e-9 ||
		sr.cshare <= 0 || sr.h <= 0 || avail <= 0 {
		return price
	}
	if t.edgeTick == o.Tick {
		return maxI64(price, t.edgePrice)
	}
	top := minI64(sr.hi, int64(math.Round(s.m.monopolyPrice(ix))))
	fits := func(p int64) bool {
		_, w, sold := sr.eval(p, false)
		return w > 0 && sold == w && w <= avail
	}
	cand := price
	for p := price + 1; p <= top; p++ {
		if !fits(p) || sr.lastD < edgeSafety {
			break
		}
		cand = p
	}
	if o.Tick-t.dipTick > 4 && t.capTicks >= 3 && t.lastSell > 0 {
		if step := t.lastSell + 1; step > cand && step <= top && fits(step) {
			cand = step
		}
	}
	t.edgeTick, t.edgePrice = o.Tick, cand
	return cand
}

// jointPrices (JointOwnZones) prices a group of our stores that share zones: each store's price moves the
// zone average the other's rating is judged against, so the group maximizes the sum of their scores by
// coordinate descent (3 passes, stores in id order). Stores without stock or at the shield stay fixed.
func (s *Spice) jointPrices(o *core.Obs, ix *index, plans map[int64]*plan, group []int64) map[int64]int64 {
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
		sr, avail := s.finalSearch(o, ix, id, pl)
		if sr == nil {
			out[id] = s.noStockPrice(ix)
			s.assume[id] = out[id]
			continue
		}
		ms = append(ms, &member{id: id, pl: pl, sr: sr, avail: avail})
	}
	refresh := func() {
		for _, m := range ms {
			for i := range m.sr.zones {
				s.refreshOwn(m.sr, &m.sr.zones[i])
			}
		}
	}
	refresh() // the empty stores above are not selling
	for _, m := range ms {
		m.price, m.shield = m.sr.best()
		if m.shield {
			s.assume[m.id] = s.shieldPrice(ix)
		} else {
			s.assume[m.id] = m.price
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
				a.price, s.assume[a.id] = p, p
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
						s.refreshOwn(m.sr, &m.sr.zones[i])
					}
					sc, _, _ := m.sr.eval(m.price, false)
					sum += sc
				}
				if sum > bestS+1e-9 {
					bestS, bestP = sum, p
				}
			}, func() int64 { return bestP })
			a.price, s.assume[a.id] = bestP, bestP
			changed = changed || bestP != start
		}
		if !changed {
			break
		}
	}
	refresh()
	for _, m := range ms {
		out[m.id] = s.finishPrice(o, ix, m.id, m.pl, m.sr, m.avail, m.price, m.shield)
	}
	return out
}

// pricing returns the SetPrice actions for this call: only for prices that change.
func (s *Spice) pricing(o *core.Obs, ix *index, plans map[int64]*plan) []core.Action {
	if s.p.DumpShield {
		for _, id := range ix.owned {
			s.m.track(id).dsWant = false // card #107: finishPrice sets it when it returns the dump shield
		}
	}
	joint := map[int64]int64{}
	for _, g := range s.ownGroups(ix) {
		for id, p := range s.jointPrices(o, ix, plans, g) {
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
			price = s.finalPrice(o, ix, id, pl)
		}
		if a, ok := s.setPrice(ix, id, price, "price"); ok {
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
		if a, ok := s.setPrice(ix, id, s.emptyPrice(ix), "shield"); ok { // no stock before PLAYING
			acts = append(acts, a)
		}
	}
	return acts
}
