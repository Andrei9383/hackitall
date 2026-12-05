package spice

import (
	"math"

	"hackitall/bot/internal/core"
)

// Card #131: a dominant store. On the organizers' map m3 (bot/maps/trial/m3.json) one store serves a 1,040-people
// zone alone and every other store at most 70 people: whoever buys it scores ~6M, everyone else < 0.8M. Main lost
// it two ways: with no store, the first-store budget (FirstStoreBudgetFrac of the cash for two stores) stopped it
// at ~47k; and in 6 of 16 games both slots were already filled with small stores when it came up.
//
// Dominance of the best unsold store: rho = its profit per tick (v2Pi: marginal customers, shelf-capped) / the
// best other unsold store's. Only the best unsold store can have rho > 1. Everything here reads the stores'
// zones and populations, nothing about the rivals; with every switch off the auction is main's, bit for bit.
//
//   DomLiftMax (v2Worth's first-store budget, two or more free slots): the dominant store's share of the cash for
//   the free slots rises from FirstStoreBudgetFrac (rho <= DomRatioLo) to DomLiftMax (rho >= DomRatioHi),
//   linearly between: a graded lift by value ratio, not a cliff. While it is unsold, any other store gets at most
//   1 - that share, so the cash for it is still there when it comes up. No DNQ risk: a lifted bid on the dominant
//   store is paid only if it wins a store, and the endgame / desperate paths of bidCap still override both.
//
//   DomKeepRatio (the candidate loop, next to guard rule 2): holding a store with one free slot left, no bid on
//   another store while an unsold store with rho >= DomKeepRatio is still to come. Never with no store owned.
//
//   DomFullBid (the decisive bid): on the best unsold store, at least base + t x (cap - base), t the same ramp.
//   Auction v2's optimizer predicts the rivals' bids from the room's price per customer, learned on stores 15-50x
//   smaller: early in the sale it expected ~5k bids on the m3 store and sent 39-40k, then lost it to 42-49k.
//
//   DomFirstLeadMs (the snipe time): on that store, if rho >= DomLeadRatio (3, as DomKeepRatio: strong dominance
//   only; the m3 super-store is at rho 18), while no bid round trip is known, fire at least this early.
//   The cash kept for the dominant store makes it often our first bid of the sale, and a first bid uses a 60 ms
//   one-way prior: from a 150-300 ms network it arrived 19-43 ms late (6 of 64 diverse-room games on m3).

// domRamp: 0 at rho <= DomRatioLo, 1 at rho >= DomRatioHi, linear between.
func (s *Spice) domRamp(rho float64) float64 {
	lo, hi := s.p.DomRatioLo, s.p.DomRatioHi
	switch {
	case rho >= hi:
		return 1
	case rho <= lo:
		return 0
	}
	return (rho - lo) / (hi - lo)
}

// domShare: the first-store share for a store of dominance rho.
func (s *Spice) domShare(rho float64) float64 {
	base := s.p.FirstStoreBudgetFrac
	if s.p.DomLiftMax <= base {
		return base
	}
	return base + s.domRamp(rho)*(s.p.DomLiftMax-base)
}

// domAmount is the DomFullBid hook on the decisive bid (auction v2, after v2Amount and sealFloor): on the best
// unsold store, at least base + t x (cap - base), t = domRamp(rho), within cap.
func (s *Spice) domAmount(o *core.Obs, ix *index, v *auctionView, r *core.Round, base, cap, amount int64) int64 {
	if !s.p.DomFullBid || v.desperate || cap <= base {
		return amount
	}
	top, rho := s.domTop(o, ix, v)
	if top != r.StoreID {
		return amount
	}
	t := s.domRamp(rho)
	if t <= 0 {
		return amount
	}
	floor := base + int64(math.Round(t*float64(cap-base)))
	if floor > cap {
		floor = cap
	}
	if floor > amount {
		s.guardMark("dom_bid", r.ID)
		return floor
	}
	return amount
}

// domRho: dominance of a store of profit top over the best alternative's profit alt.
func domRho(top, alt float64) float64 {
	switch {
	case alt > 0:
		return top / alt
	case top > 0:
		return math.Inf(1)
	}
	return 1
}

// domSlot is the DomLiftMax hook in v2Worth (k >= 2 free slots): the first-store share frac and whether the slot
// cap applies (apply: main's applySlotCap), for the store st of profit piNow, given the best and second-best
// alternatives' profits (every other unsold store).
func (s *Spice) domSlot(st *core.Store, piNow, best, second, frac float64, apply bool) (float64, bool) {
	if piNow >= best { // the best unsold store
		if f := s.domShare(domRho(piNow, best)); apply && f > frac {
			s.guardMark("dom_lift", st.ID)
			return f, true
		}
		return frac, apply
	}
	f := s.domShare(domRho(best, math.Max(piNow, second)))
	if f <= s.p.FirstStoreBudgetFrac {
		return frac, apply
	}
	// Another store dominates: keep its share for it, also where main has no slot cap (guaranteed leftovers).
	keep := 1 - f
	if apply {
		keep = math.Min(frac, keep)
	}
	s.guardMark("dom_reserve", st.ID)
	return keep, true
}

// domLead is the DomFirstLeadMs hook on the snipe time: the lead for round r (lead = main's).
func (s *Spice) domLead(o *core.Obs, ix *index, v *auctionView, r *core.Round, lead int64) int64 {
	if s.p.DomFirstLeadMs <= lead || s.rttMs > 0 {
		return lead
	}
	if top, rho := s.domTop(o, ix, v); top != r.StoreID || rho < s.p.DomLeadRatio || s.domRamp(rho) <= 0 {
		return lead
	}
	s.guardMark("dom_lead", r.ID)
	return s.p.DomFirstLeadMs
}

// domTop: the best unsold store (not ours, not closed) and its dominance rho over the best other one.
func (s *Spice) domTop(o *core.Obs, ix *index, v *auctionView) (int64, float64) {
	var top int64
	best, second, n := math.Inf(-1), 0.0, 0
	for i := range o.Stores {
		x := &o.Stores[i]
		if x.Owner != "" || v.closed[x.ID] || v.ourStores[x.ID] {
			continue
		}
		n++
		pi := s.v2Pi(ix, v, x)
		switch {
		case pi > best:
			if n > 1 {
				second = math.Max(second, best)
			}
			best, top = pi, x.ID
		case pi > second:
			second = pi
		}
	}
	if n < 2 {
		return top, 1
	}
	return top, domRho(best, second)
}

// domKeep is the DomKeepRatio hook in the candidate loop: true = no bid on round r (the last free slot is kept
// for a dominant store still to come).
func (s *Spice) domKeep(o *core.Obs, ix *index, v *auctionView, r *core.Round) bool {
	if s.p.DomKeepRatio <= 0 || v.desperate || len(ix.owned) == 0 || v.holding == 0 || maxStores(o)-v.holding != 1 {
		return false
	}
	top, rho := s.domTop(o, ix, v)
	if top == 0 || top == r.StoreID || rho < s.p.DomKeepRatio {
		return false
	}
	for i := range o.Open {
		if o.Open[i].StoreID == top {
			return false // on sale now: its own round decides
		}
	}
	s.guardMark("dom_keep", r.ID)
	return true
}

// domObserve (report only): the dominance of the best unsold store at the first auction call (the map's) and the
// highest seen during the sale.
func (s *Spice) domObserve(o *core.Obs, ix *index, v *auctionView) {
	if s.p.DomLiftMax <= 0 && s.p.DomKeepRatio <= 0 && !s.p.DomFullBid && s.p.DomFirstLeadMs <= 0 {
		return
	}
	_, rho := s.domTop(o, ix, v)
	if math.IsInf(rho, 1) {
		rho = 1000
	}
	if _, ok := s.rep["dom_rho0"]; !ok {
		s.rep["dom_rho0"] = rho
	}
	if rho > s.rep["dom_rho_max"] {
		s.rep["dom_rho_max"] = rho
	}
}
