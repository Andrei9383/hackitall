package spice

import (
	"math"

	"hackitall/bot/internal/core"
)

// Card #100: spice's auction after a rival buys good stores early (zoo `rusher`, card #99). Four switches, each
// off by default (then the auction is main's, bit for bit):
//
//   RoomLiveOnly (lead 1b): the room's price per customer is the median over the wins of the rivals that can
//   still bid; a house that filled its slots (or spent its cash) early no longer sets the price of the stores
//   to come. Fallback to every win while fewer than roomLiveMin of those are live.
//
//   EndgameKeep (lead 2): bidCap's no-store endgame ("never below the standing high" in the DNQSafetyRounds+2
//   rounds before the desperate window) is kept within the first-store budget for a store that is worse than
//   one still to come. Replay of likely g120 (seed 99700): 70.8k for an 82-customer store with 130-232-customer
//   stores still to come, and nothing left for the second slot.
//
//   SealFloorMu (lead 3): with no store and two contested rounds lost in a row (v2room.lossRun), the decisive
//   bid on a wanted store is at least (1+mu) x the standing high, within the cap. g120 r17: 38,254 on a
//   standing 38,248 with a cap of 44,289, lost to 42,669.
//
//   TopLiftFrac (from the 4-rusher replays): with no store, a rival already standing at or above our cap on a
//   wanted store means the first-store budget, not the store's worth, stops us. The cap may then rise to
//   (1+GuardMu) x the standing bid, within TopLiftFrac x the cash for two stores and the store's worth. The
//   standing bid is what the room shows: nothing here depends on who bids or how it raises.

// roomLiveMin: live wins needed before RoomLiveOnly replaces the room's median.
const roomLiveMin = 3

// canStillBid: rival `name` has a free slot and, when balances are known, the minimum bid in cash.
func canStillBid(o *core.Obs, v *auctionView, name string) bool {
	t := teamByName(o, name)
	if t == nil || !bidder(o, t) || maxStores(o)-t.Stores <= 0 {
		return false
	}
	return !v.ri.known || t.Balance >= maxInt64(o.Set.MinBid, 1)
}

// v2RoomMedian is the room's price per customer used by v2Rivals, v2Worth and the ladder.
func (s *Spice) v2RoomMedian(o *core.Obs, v *auctionView, w *v2room) float64 {
	if !s.p.RoomLiveOnly || len(w.roomBy) != len(w.room) {
		return median(w.room)
	}
	var live []float64
	for i, x := range w.room {
		if canStillBid(o, v, w.roomBy[i]) {
			live = append(live, x)
		}
	}
	if len(live) < roomLiveMin {
		return median(w.room)
	}
	return median(live)
}

// weakerThanToCome: some store not on sale yet would earn us more per tick than st.
func (s *Spice) weakerThanToCome(o *core.Obs, ix *index, v *auctionView, st *core.Store) bool {
	open := map[int64]bool{}
	for i := range o.Open {
		open[o.Open[i].StoreID] = true
	}
	pi := s.v2Pi(ix, v, st)
	for i := range o.Stores {
		x := &o.Stores[i]
		if x.ID == st.ID || x.Owner != "" || v.closed[x.ID] || v.ourStores[x.ID] || open[x.ID] {
			continue
		}
		if s.v2Pi(ix, v, x) > pi {
			return true
		}
	}
	return false
}

// endgameFloorOK is the EndgameKeep test on bidCap's no-store endgame floor: may the cap rise to base?
func (s *Spice) endgameFloorOK(o *core.Obs, ix *index, v *auctionView, st *core.Store, base, free int64) bool {
	if !s.p.EndgameKeep || maxStores(o) < 2 {
		return true
	}
	if float64(base) <= s.p.FirstStoreBudgetFrac*float64(free-2*v.wc) {
		return true
	}
	if s.weakerThanToCome(o, ix, v, st) {
		s.rep["arush_keep"]++
		return false
	}
	return true
}

// topLift is the TopLiftFrac hook in bidCap (auction v2), after v2Cap.
func (s *Spice) topLift(o *core.Obs, ix *index, v *auctionView, r *core.Round, st *core.Store, cap float64, free int64) float64 {
	if s.p.TopLiftFrac <= 0 || v.holding != 0 || v.desperate || maxStores(o) < 2 {
		return cap
	}
	if r.Leader == "" || r.Leader == o.Me || float64(r.HighBid) < cap {
		return cap
	}
	if !s.guardWanted(o, v, s.auctionStoreValue(ix, v, st)) {
		return cap
	}
	worth, _ := s.v2Worth(o, ix, v, st)
	lift := math.Min((1+s.p.GuardMu)*float64(r.HighBid+1), s.p.TopLiftFrac*float64(free-2*v.wc))
	lift = math.Min(lift, worth)
	if lift <= cap {
		return cap
	}
	s.guardMark("toplift", r.ID)
	return lift
}

// sealFloor is the SealFloorMu hook on the decisive bid (auction v2), after v2Amount.
func (s *Spice) sealFloor(o *core.Obs, ix *index, v *auctionView, r *core.Round, cap, amount int64) int64 {
	if s.p.SealFloorMu <= 0 || v.holding != 0 || v.desperate || r.Leader == "" || r.Leader == o.Me {
		return amount
	}
	if s.v2State().lossRun < 2 {
		return amount
	}
	st := ix.store[r.StoreID]
	if st == nil || !s.guardWanted(o, v, s.auctionStoreValue(ix, v, st)) {
		return amount
	}
	floor := int64(math.Ceil((1 + s.p.SealFloorMu) * float64(r.HighBid)))
	if floor > cap {
		floor = cap
	}
	if floor > amount {
		s.guardMark("sealfloor", r.ID)
		return floor
	}
	return amount
}
