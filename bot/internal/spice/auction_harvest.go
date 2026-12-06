package spice

import (
	"math"

	"hackitall/bot/internal/core"
)

// Card #168 (neon turn 7, rule 1): stop handing premium stores to cheap sealed anchors.
//
// In the exploit rooms (3 barbell-gap seats, bot/params/zoo/exploit-rooms.json) the bid log shows spice bidding
// 3-21 credits on two-zone stores while holding ~100k: v2Best models an unseen rival as bidding w.p. 3 / stores
// left, so G(b) is flat on [1, ~20k] and (worth - b) x G(b) peaks at b = 1. A sealed rival anchoring at 2k then
// takes the store (a second two-zone store for barbell, its 2x2-zone win). The store was in our plan (we bid on
// it, at most the cap), so paying a few thousand for it is within what spice already accepts.
//
//  (1a) HarvFloorLo > 0: on a premium store (two or more zones, or v2Pi >= ConcPremMult x the map's median when the
//       zones are not known), the decisive (sealed) bid is at least min(cap, F + jitter), F =
//       clamp(max(HarvFloorLo x start, HarvFloorMul x the dearest cheap rival win seen), HarvFloorLo, HarvFloorHi
//       x start); a cheap win is a premium store won by a rival at <= HarvFloorHi x the starting cash. Jitter:
//       1 + rand(max(19, 0.002 x start)), once per round. Only on the late (sealed) path: never early, so we never
//       lead early and get ALREADY_LEADING.
//  (1b) HarvSweep: when rule 2 (guardVeto) would skip a good premium store (v2Pi >= HarvGoodFrac x the median v2Pi
//       of the premium stores still for sale) whose standing bid is <= HarvFloorHi x the starting cash, bid
//       anyway, capped at F + jitter: a loss costs nothing, a win is a premium store for ~3k.
//  (1c) HarvPatience: holding one store of two, skip a non-premium store while premium stores better than it are
//       still to come and fewer rivals with a free slot than such premium stores hold our spendable cash.
//
// All off by default (HarvFloorLo 0, HarvSweep / HarvPatience false): the auction is the base's, bit for bit.

type harvState struct {
	jit   map[int64]int64 // round -> the floor's random increment
	swept map[int64]bool  // rounds bid only because of 1b (the bid is the capped floor)
}

func (s *Spice) harv() *harvState {
	g := s.guardState()
	if g.harv == nil {
		g.harv = &harvState{jit: map[int64]int64{}, swept: map[int64]bool{}}
	}
	return g.harv
}

// harvPremium: a two-zone (or better) store; without known zones, a store well above the map's median.
func (s *Spice) harvPremium(o *core.Obs, ix *index, v *auctionView, st *core.Store) bool {
	if st.ZonesKnown || len(st.Zones) > 0 {
		return len(st.Zones) >= 2
	}
	pis := make([]float64, 0, len(o.Stores))
	for i := range o.Stores {
		pis = append(pis, s.v2Pi(ix, v, &o.Stores[i]))
	}
	m := median(pis)
	return m > 0 && s.v2Pi(ix, v, st) >= s.p.ConcPremMult*m
}

// harvFloor is F (0 when 1a / 1b cannot apply).
func (s *Spice) harvFloor(o *core.Obs, ix *index, v *auctionView) float64 {
	sb := float64(o.Set.StartingBalance)
	if sb <= 0 || s.p.HarvFloorLo <= 0 {
		return 0
	}
	lo, hi := s.p.HarvFloorLo*sb, math.Max(s.p.HarvFloorLo, s.p.HarvFloorHi)*sb
	cheap := 0.0
	for i := range o.Closed {
		r := &o.Closed[i]
		if r.Winner == "" || r.Winner == o.Me || r.PricePaid <= 0 || float64(r.PricePaid) > hi {
			continue
		}
		if st := ix.store[r.StoreID]; st != nil && s.harvPremium(o, ix, v, st) {
			cheap = math.Max(cheap, float64(r.PricePaid))
		}
	}
	return math.Min(hi, math.Max(lo, s.p.HarvFloorMul*cheap))
}

func (s *Spice) harvJitter(o *core.Obs, round int64) int64 {
	h := s.harv()
	if j, ok := h.jit[round]; ok {
		return j
	}
	n := int(math.Max(19, 0.002*float64(o.Set.StartingBalance)))
	j := 1 + int64(s.rng.Intn(n))
	h.jit[round] = j
	return j
}

// harvSwept (card #170, fix 8): round r is bid only because of 1b (its cap is the floor): #159's gate stays out.
func (s *Spice) harvSwept(r *core.Round) bool {
	return s.p.Fix170&8 != 0 && s.gd != nil && s.gd.harv != nil && s.gd.harv.swept[r.ID]
}

func (s *Spice) harvOff(o *core.Obs, v *auctionView) bool {
	return v.desperate || (v.ri.known && v.ri.slots == 0) || o.Set.StartingBalance <= 0
}

// harvAmount (1a, and the swept rounds of 1b): the decisive bid's floor. Called on the sealed (late) path only.
func (s *Spice) harvAmount(o *core.Obs, ix *index, v *auctionView, r *core.Round, cap, amount int64) int64 {
	if s.p.HarvFloorLo <= 0 || s.harvOff(o, v) {
		return amount
	}
	st := ix.store[r.StoreID]
	if st == nil || !s.harvPremium(o, ix, v, st) {
		return amount
	}
	f := s.harvFloor(o, ix, v)
	if f <= 0 {
		return amount
	}
	if amount > int64(math.Ceil(f))+int64(math.Max(19, 0.002*float64(o.Set.StartingBalance))) {
		return amount // above any floor: no draw (the random stream stays the base's)
	}
	floor := int64(math.Ceil(f)) + s.harvJitter(o, r.ID)
	if floor > cap {
		floor = cap
	}
	if floor > amount {
		s.guardMark("harv_floor", r.ID)
		s.rep["harv_floor"]++
		if s.harv().swept[r.ID] {
			s.rep["harv_sweep_bid"]++
		}
		amount = floor
	}
	return amount
}

// harvVeto replaces guardVeto in the candidate loop: rule 2's veto, minus 1b's cheap sweeps, plus 1c's patience.
// It may lower *cap (1b: the sweep bids at most the floor).
func (s *Spice) harvVeto(o *core.Obs, ix *index, v *auctionView, r *core.Round, val float64, cap *int64) bool {
	veto := s.guardVeto(o, v, r, val)
	if !s.p.HarvSweep && !s.p.HarvPatience {
		return veto
	}
	if s.p.Fix170&8 != 0 && s.gd != nil && s.gd.harv != nil {
		delete(s.gd.harv.swept, r.ID) // card #170: swept is this call's verdict (harvSwept reads it)
	}
	st := ix.store[r.StoreID]
	if st == nil || s.harvOff(o, v) {
		return veto
	}
	if veto && s.p.HarvSweep && s.p.HarvFloorLo > 0 {
		sb := float64(o.Set.StartingBalance)
		hi := math.Max(s.p.HarvFloorLo, s.p.HarvFloorHi) * sb
		if float64(r.HighBid) <= hi && s.harvGood(o, ix, v, st) {
			if f := s.harvFloor(o, ix, v); f > 0 {
				c := int64(math.Ceil(f)) + s.harvJitter(o, r.ID)
				if c > *cap {
					c = *cap
				}
				if c >= effectiveBase(o, r, s.bids[r.ID]) {
					*cap = c
					s.harv().swept[r.ID] = true
					s.guardMark("harv_sweep", r.ID)
					return false
				}
			}
		}
	}
	if !veto && s.p.HarvPatience && s.harvWait(o, ix, v, st) {
		s.guardMark("harv_patience", r.ID)
		return true
	}
	return veto
}

// harvGood (1b): a premium store with v2Pi >= HarvGoodFrac x the median v2Pi of the premium stores still for sale.
func (s *Spice) harvGood(o *core.Obs, ix *index, v *auctionView, st *core.Store) bool {
	if !s.harvPremium(o, ix, v, st) {
		return false
	}
	var pis []float64
	for i := range o.Stores {
		x := &o.Stores[i]
		if x.Owner != "" || v.closed[x.ID] || (v.ourStores[x.ID] && x.ID != st.ID) {
			continue
		}
		if s.harvPremium(o, ix, v, x) {
			pis = append(pis, s.v2Pi(ix, v, x))
		}
	}
	m := median(pis)
	return m > 0 && s.v2Pi(ix, v, st) >= s.p.HarvGoodFrac*m
}

// harvWait (1c): holding one store of two (none of them planned), the store on sale is not premium, and the premium
// stores still to come that beat it outnumber the rivals with a free slot who hold our spendable cash.
func (s *Spice) harvWait(o *core.Obs, ix *index, v *auctionView, st *core.Store) bool {
	if maxStores(o) != 2 || v.holding != 1 || len(ix.owned) != 1 || !v.ri.known || s.harvPremium(o, ix, v, st) {
		return false
	}
	pi := s.v2Pi(ix, v, st)
	k := 0
	for i := range o.Stores {
		x := &o.Stores[i]
		if x.ID == st.ID || x.Owner != "" || v.closed[x.ID] || v.ourStores[x.ID] {
			continue
		}
		if s.harvPremium(o, ix, v, x) && s.v2Pi(ix, v, x) > pi {
			k++
		}
	}
	if k == 0 || chancesLeft(o, v) < 2 {
		return false
	}
	spend := o.Balance - v.committed - 2*v.wc
	if spend <= 0 {
		return false
	}
	rich, slots := 0, 0
	for i := range o.Teams {
		t := &o.Teams[i]
		if !bidder(o, t) || t.Stores >= 2 || t.Balance < spend {
			continue
		}
		rich++
		slots += int(min(int64(2-t.Stores), t.Balance/spend)) // card #170 (fix 4): two free slots, twice our cash
	}
	if rich < k && slots >= k {
		s.guardMark("c170_slots", firstOpen(o))
		if s.p.Fix170&4 != 0 {
			return false
		}
	}
	return rich < k
}
