package spice

import (
	"math"

	"hackitall/bot/internal/core"
)

// Card #148: top1SealedCap. On the trial server's t40c (G3) the store with the most customers (392, against 286 for
// the third best: pi_1/pi_3 1.37) went to one sealed 70,400 = 0.8 x (100k - 12k) about 200 ms before the end
// (ph0en1x "bench"), in 97-99 % of our replays; spice's first-store budget (FirstStoreBudgetFrac 0.50 of the cash
// for two stores) stops at ~43k and #131's dominance ramp starts at pi_1/pi_2 1.25 (t40c: 1.02-1.23). Paying 72k+
// on a flat top destroys the pair (G2: 463 vs 610 customers); only a standout top with a cheap second store pays
// (t40c: 392 + 198 = 590 against 449-465).
//
// Top1Frac > 0 (0 = off: the auction is the base's, bit for bit). Holding no store with two slots (k = 2), on the
// best unsold store (rank 0 by v2Pi), when all of:
//
//  1. standout: pi_1 / pi_3 >= Top1Standout (pi_3 = the third-best unsold store, this one included);
//  2. slot-2 affordability: the cheapest predicted price of an acceptable second store (an alternative with
//     pi >= Top1AccFrac x pi_3; its price is v2Worth's: the I18 ladder's ladderAltPrice when on, else the top
//     rival's predicted bid, the minimum bid for a guaranteed leftover) <= Top1Slot2Frac x (free - 2 wc);
//  3. room heat (what the room showed, never who): >= K distinct rivals won or led a round at >= Top1HeatFrac x
//     the starting cash (K = Top1HeatK, one more in rooms of >= 15 houses), and >= 2 rivals with a free slot still
//     hold >= Top1HeatCash x the starting cash;
//
// v2Worth's slot-cap share for that store rises from FirstStoreBudgetFrac (or #131's lift, when larger) to Top1Frac,
// and the decisive bid is at least min(cap, Top1FloorFrac x the starting cash). The slot cap only ever LOWERS
// v2Worth's avail, which keeps the reserve for slot 2 (the cheapest alternative's price) and the working capital;
// #131's reserve for a dominant store elsewhere is untouched (the rule acts only on the best unsold store). The
// desperate / endgame paths of bidCap still override it.

// top1Eval is the gate evaluated for one store (report and tests).
type top1Eval struct {
	top, standout, afford, heat bool
	ratio, cost2, budget2       float64
	nacc                        int // report: acceptable alternatives predicted at <= 0.17 x (free - 2 wc)
	cheap                       int // closed rounds of an acceptable store sold within the post-top budget, or unsold
	left, g                     int // report: stores left (on sale or to come), guaranteed leftovers
}

func (e top1Eval) on() bool { return e.top && e.standout && e.afford && e.heat }

// top1Applies: the rule may act at all (switch on, two slots, no store held or led, starting cash known).
func (s *Spice) top1Applies(o *core.Obs, ix *index, v *auctionView) bool {
	return s.p.Top1Frac > 0 && maxStores(o) == 2 && v.holding == 0 && len(ix.owned) == 0 && !v.desperate &&
		o.Set.StartingBalance > 0
}

// top1Gate evaluates the three conditions for store st of profit piNow, given every other unsold store's profit
// (altPi, ascending: v2Worth's order) and predicted price (altPrice, same order), and our spendable cash.
func (s *Spice) top1Gate(o *core.Obs, v *auctionView, piNow float64, altPi, altPrice []float64, free int64) top1Eval {
	var e top1Eval
	n := len(altPi)
	if n < 2 || piNow < altPi[n-1] || piNow <= 0 {
		return e // not the best unsold store, or fewer than three stores left (endgame paths decide)
	}
	e.top = true
	pi3 := altPi[n-2]
	e.ratio = domRho(piNow, pi3)
	e.standout = e.ratio >= s.p.Top1Standout
	e.budget2 = s.p.Top1Slot2Frac * float64(free-2*v.wc)
	e.cost2 = math.Inf(1)
	tight := 0.17 * float64(free-2*v.wc) // what is left for slot 2 after a ~72k top store (report only)
	for i := 0; i < n; i++ {
		if altPi[i] >= s.p.Top1AccFrac*pi3 {
			if altPrice[i] < e.cost2 {
				e.cost2 = altPrice[i]
			}
			if altPrice[i] <= tight {
				e.nacc++
			}
		}
	}
	e.afford = e.budget2 > 0 && e.cost2 <= e.budget2
	e.heat = s.top1Heat(o, v)
	return e
}

// top1CheapGate is the observed side of condition 2 (Top1CheapN > 0): the sale so far must show at least
// Top1CheapN closed rounds of an acceptable store (expected customers when last open >= Top1AccFrac x those of
// the third-best unsold store, third) that went unsold or sold within what a top store won at the floor leaves
// for slot 2 (free - 2 wc - Top1FloorFrac x the starting cash). The ladder's predicted prices alone did not tell
// a room that leaves cheap second stores (the trial field) from one that buys them all at 15-30k (the vanilla
// bots of trialfield-sunday-v2). The count is always reported; it gates only with Top1CheapN > 0.
func (s *Spice) top1CheapGate(o *core.Obs, ix *index, v *auctionView, e top1Eval, third *core.Store, free int64) top1Eval {
	if s.gd == nil || s.gd.v2 == nil || third == nil {
		if s.p.Top1CheapN > 0 {
			e.afford = false
		}
		return e
	}
	w := s.gd.v2
	q3 := s.m.expectedCustomers(ix, third, v.closed)
	budget := float64(free-2*v.wc) - s.p.Top1FloorFrac*float64(o.Set.StartingBalance)
	for i := range o.Closed {
		r := &o.Closed[i]
		if q := w.q[r.StoreID]; q <= 0 || q < s.p.Top1AccFrac*q3 {
			continue
		}
		price := r.PricePaid
		if price <= 0 && r.Winner != "" && r.Winner == r.Leader {
			price = r.HighBid
		}
		if r.Winner == "" || (price > 0 && float64(price) <= budget) {
			e.cheap++
		}
	}
	if s.p.Top1CheapN > 0 && e.cheap < s.p.Top1CheapN {
		e.afford = false
	}
	return e
}

// top1Heat is condition 3: what the closed and open rounds showed (winners, prices, leaders) and the public cash.
func (s *Spice) top1Heat(o *core.Obs, v *auctionView) bool {
	sb := float64(o.Set.StartingBalance)
	if sb <= 0 || !v.ri.known {
		return false
	}
	thr := s.p.Top1HeatFrac * sb
	hot := map[string]bool{}
	mark := func(name string, bid int64) {
		if name != "" && name != o.Me && float64(bid) >= thr {
			hot[name] = true
		}
	}
	for i := range o.Closed {
		r := &o.Closed[i]
		paid := r.PricePaid
		if paid <= 0 && r.Winner != "" && r.Winner == r.Leader {
			paid = r.HighBid
		}
		mark(r.Winner, paid)
		mark(r.Leader, r.HighBid)
	}
	for i := range o.Open {
		mark(o.Open[i].Leader, o.Open[i].HighBid)
	}
	if s.gd != nil && s.gd.v2 != nil { // auction v2's log of who led each round, and at what
		for _, m := range s.gd.v2.leaders {
			for name, bid := range m {
				mark(name, bid)
			}
		}
	}
	k := s.p.Top1HeatK
	if len(o.Teams) >= 15 {
		k++
	}
	if len(hot) < k {
		return false
	}
	rich := 0
	maxS := maxStores(o)
	for i := range o.Teams {
		t := &o.Teams[i]
		if bidder(o, t) && maxS-t.Stores > 0 && float64(t.Balance) >= s.p.Top1HeatCash*sb {
			rich++
		}
	}
	return rich >= 2
}

// top1Mark counts the gate's conditions once per store in the report (aguard_top1_*).
func (s *Spice) top1Mark(st *core.Store, e top1Eval) {
	if !e.top {
		return
	}
	s.guardMark("top1_top", st.ID)
	if e.budget2 > 0 && !math.IsInf(e.cost2, 1) {
		// the slot-2 test's margin: cost / budget, the lowest seen in the game
		if x, ok := s.rep["top1_cost2_ratio"]; !ok || e.cost2/e.budget2 < x {
			s.rep["top1_cost2_ratio"] = e.cost2 / e.budget2
		}
	}
	if e.standout {
		s.guardMark("top1_standout", st.ID)
	}
	if e.afford {
		s.guardMark("top1_afford", st.ID)
	}
	if e.heat {
		s.guardMark("top1_heat", st.ID)
	}
	if e.on() {
		s.guardMark("top1_on", st.ID)
	}
}

// top1Amount is the sealed floor on the decisive bid (auction v2, after #131's domAmount): on a store whose gate is
// on, at least min(cap, Top1FloorFrac x the starting cash).
func (s *Spice) top1Amount(o *core.Obs, ix *index, v *auctionView, r *core.Round, cap, amount int64) int64 {
	if !s.top1Applies(o, ix, v) {
		return amount
	}
	st := ix.store[r.StoreID]
	if st == nil {
		return amount
	}
	if _, _, on := s.v2WorthGate(o, ix, v, st); !on {
		return amount
	}
	if e := s.guardState().top1Last; e.on() { // report only: the state of the sale when the rule bids
		s.rep["top1_on_left"], s.rep["top1_on_g"], s.rep["top1_on_nacc"] = float64(e.left), float64(e.g), float64(e.nacc)
		s.rep["top1_on_closed"] = float64(len(o.Closed))
		s.rep["top1_on_cheap"] = float64(e.cheap)
	}
	floor := int64(math.Ceil(s.p.Top1FloorFrac * float64(o.Set.StartingBalance)))
	if floor > cap {
		floor = cap
	}
	if floor > amount {
		s.guardMark("top1_floor", r.ID)
		amount = floor
	}
	g := s.guardState()
	if g.top1 == nil {
		g.top1 = map[int64]int64{}
	}
	g.top1[r.ID] = amount
	return amount
}

// top1Observe (report only): the outcome of every round the rule bid on: won (and the price), or lost (and the
// winner's price).
func (s *Spice) top1Observe(o *core.Obs) {
	if s.p.Top1Frac <= 0 || s.gd == nil || len(s.gd.top1) == 0 {
		return
	}
	g := s.gd
	for i := range o.Closed {
		r := &o.Closed[i]
		amt, ok := g.top1[r.ID]
		if !ok {
			continue
		}
		delete(g.top1, r.ID)
		price := r.PricePaid
		if price <= 0 {
			price = r.HighBid
		}
		s.rep["top1_bid"] += float64(amt)
		if r.Winner == o.Me {
			s.rep["top1_won"]++
			s.rep["top1_paid"] += float64(price)
		} else {
			s.rep["top1_lost"]++
			s.rep["top1_lost_price"] += float64(price)
		}
	}
}
