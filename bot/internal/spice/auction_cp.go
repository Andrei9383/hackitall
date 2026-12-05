package spice

import (
	"slices"

	"hackitall/bot/internal/core"
)

// Card #135 (spec: team/reports/trial/counterplays.md, Sunday policy item 4; results: team/reports/trial/auction-cp.md).
// Both rules are off by default (CheapPartnerFrac 0, Slot2Fill false): then the auction is main's, bit for bit.
//
//   CheapPartnerFrac (cheap partner, holding no store): in the scrimmage on the 24-store map (12 houses), every
//   house kept its cash for the six two-zone stores and five one-zone stores closed unsold, one of them with 203
//   customers, while the top stores went for 64-86k. With more than DNQSafetyRounds other rounds left, a round on
//   which no rival stands at or above L = CheapPartnerFrac x (free cash - 2 wc) when we look, and whose store is
//   worth at least CheapPartnerTol x the second-best store still for sale, is wanted: slot discipline does not
//   veto it and its cap is L (the sealed-bid optimizer picks the amount within it). Winning it leaves one slot and
//   nearly all the cash for the dearest store (with a store held the cap is the cash minus working capital).
//   Rounds bid under this rule do not count in our win rate on contested rounds (v2room.omega): a cheap bid that
//   loses says nothing about our normal bids. It cannot cost a store: it only adds bids while we hold none, never
//   in the failsafe or desperate windows (they open with DNQSafetyRounds or fewer rounds left).
//
//   Slot2Fill (the last free slot, spec item 3): after a dear first store (or a desperate one at the end of the
//   sale) spice holds out for a better store that it cannot pay any more, while the rounds nobody bids on close
//   unsold (diverse-finals40, seed 135006: 85.8k for store 1, 14k left, five one-zone stores unsold, one store at
//   the end). With one free slot and no rival standing on the round when we look, the round is wanted at the
//   minimum bid unless a better store still to come is affordable: priced as v2Worth prices alternatives (the
//   left-1-F weakest stores still for sale are guaranteed leftovers at the minimum bid, every other one costs the
//   top rival's predicted bid) within our budget for the slot, cash minus working capital for both stores. Only
//   while that budget is at most Slot2FillWC working capitals: with more cash (after a lifted first store, 20-35k)
//   the predicted prices were too pessimistic and the rule took weak stores early that the normal rules would
//   have replaced by better ones later (scrimmage rooms, card #135 report).

// cheapPartnerLimit: L, the most the rule pays.
func (s *Spice) cheapPartnerLimit(o *core.Obs, v *auctionView) float64 {
	return s.p.CheapPartnerFrac * float64(o.Balance-v.committed-2*v.wc)
}

// cheapPartnerOK: the round of a store worth val qualifies for the cheap-partner rule (whether or not slot
// discipline already wants it).
func (s *Spice) cheapPartnerOK(o *core.Obs, v *auctionView, r *core.Round, val float64) bool {
	if s.p.CheapPartnerFrac <= 0 || !s.p.AuctionOptV2 || v.holding != 0 || v.desperate || maxStores(o) < 2 {
		return false
	}
	if chancesLeft(o, v) <= s.p.DNQSafetyRounds {
		return false
	}
	limit := s.cheapPartnerLimit(o, v)
	if limit < float64(minValidBid(o, r)) {
		return false // a rival stands at or above L, or L is below the minimum bid
	}
	second := 0.0
	switch n := len(v.values); {
	case n >= 2:
		second = v.values[1]
	case n == 1:
		second = v.values[0]
	}
	return val > 0 && val >= s.p.CheapPartnerTol*second
}

// cheapPartnerCap is the hook in bidCap (auction v2), after topLift: a qualifying round that slot discipline does
// not want gets L as its cap.
func (s *Spice) cheapPartnerCap(o *core.Obs, ix *index, v *auctionView, r *core.Round, st *core.Store, cap float64) float64 {
	if s.p.CheapPartnerFrac <= 0 {
		return cap
	}
	val := s.auctionStoreValue(ix, v, st)
	if !s.cheapPartnerOK(o, v, r, val) || s.guardWanted(o, v, val) {
		return cap
	}
	s.guardMark("cpartner", r.ID)
	return s.cheapPartnerLimit(o, v)
}

// cheapPartnerRound: the cheap-partner rule set the cap of this round at some point (report and win-rate filter).
func (s *Spice) cheapPartnerRound(id int64) bool {
	if s.gd == nil {
		return false
	}
	return s.gd.events["cpartner"][id]
}

// slot2FillOK: the last free slot may take this round at the minimum bid (Slot2Fill).
func (s *Spice) slot2FillOK(o *core.Obs, ix *index, v *auctionView, r *core.Round) bool {
	if !s.p.Slot2Fill || !s.p.AuctionOptV2 || v.holding < 1 || maxStores(o)-v.holding != 1 {
		return false
	}
	if r.Leader != "" && r.Leader != o.Me {
		return false // contested: the normal rules decide
	}
	st := ix.store[r.StoreID]
	if st == nil {
		return false
	}
	budget := float64(o.Balance - v.committed - v.wc*int64(v.holding+1))
	if float64(minValidBid(o, r)) > budget {
		return false
	}
	if s.p.Slot2FillWC > 0 && budget > s.p.Slot2FillWC*float64(v.wc) {
		return false // cash enough to wait: the normal rules decide
	}
	H, pi := s.v2Horizon(o), s.v2Pi(ix, v, st)
	left, F, ok := guardSlots(o, v)
	if !ok {
		left, F = v.toCome+len(o.Open), v.toCome+len(o.Open)
	}
	minBid := float64(maxInt64(o.Set.MinBid, 1))
	type alt struct {
		st *core.Store
		pi float64
	}
	var alts []alt
	for i := range o.Stores {
		x := &o.Stores[i]
		if x.ID == st.ID || x.Owner != "" || v.closed[x.ID] || v.ourStores[x.ID] {
			continue
		}
		alts = append(alts, alt{x, s.v2Pi(ix, v, x)})
	}
	slices.SortStableFunc(alts, func(a, b alt) int {
		switch {
		case a.pi < b.pi:
			return -1
		case a.pi > b.pi:
			return 1
		}
		return 0
	})
	g := left - 1 - F
	for i, a := range alts {
		if a.pi <= pi {
			continue
		}
		price := minBid
		if i >= g {
			if rs := s.v2Rivals(o, ix, v, a.st, H, a.pi, false); len(rs) > 0 && rs[0].bid > price {
				price = rs[0].bid
			}
		}
		if price <= budget {
			return false // a better store we can still pay: wait for it
		}
	}
	return true
}

// slot2FillCap is the hook in bidCap (auction v2), after cheapPartnerCap: a round the last slot may take gets at
// least the minimum bid as its cap, and only that when slot discipline does not want it.
func (s *Spice) slot2FillCap(o *core.Obs, ix *index, v *auctionView, r *core.Round, st *core.Store, cap float64) float64 {
	if !s.p.Slot2Fill || !s.slot2FillOK(o, ix, v, r) {
		return cap
	}
	base := float64(minValidBid(o, r))
	if cap >= base && s.guardWanted(o, v, s.auctionStoreValue(ix, v, st)) {
		return cap
	}
	s.guardMark("slot2fill", r.ID)
	return base
}
