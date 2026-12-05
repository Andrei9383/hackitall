package spice

import (
	"hackitall/bot/internal/core"
)

// Card #135 (spec: team/reports/trial/counterplays.md, Sunday policy item 4; results: team/reports/trial/auction-cp.md).
// Off by default (CheapPartnerFrac 0): then the auction is main's, bit for bit.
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
