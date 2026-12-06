package spice

import (
	"math"
	"sort"

	"hackitall/bot/internal/core"
)

// Card #166: stop overpaying for the non-premium store, on top of card #159 (c159-w5).
//
// pb20 (practice game 20's field, team/reports/trial/pb20.md): spice pays its own bid (first price) and buys 78 % of
// its stores in rounds >= 30, where the late sealed bidders are back; in rounds 11-25 the room leaves one-zone stores
// at 0-2k (1.1-1.5 a game go unsold per 5 rounds, c159-w5 bid logs) while the premium stores still clear at 70-90k.
// The top-3 houses of the real game 20 paid 0.8-7.4k for their partner store; spice paid ~24k (Fable's sim: a cheap
// one-zone partner first is worth ~+160k when the room is hot).
//
// (b) PartnerCapFrac > 0: the cheap partner. Holding no store with two slots (sequential rounds), on a decent
// non-premium store (v2Pi >= PartnerShare x the map's median v2Pi and < the premium threshold of card #159) while
// premium stores are still to come, once the premium closes are hot (>= PartnerHeatN of the last PartnerWindow
// premium closes went to a rival at >= ConcHeatFrac x the starting cash: the evidence that the premium tier will not
// get cheap; cold fields such as Sunday40 never show it, and there slot 1 stays free for two cheap two-zone stores):
// bid x = max(1.12 x the visible high + 25, PartnerFloorFrac x the starting cash) at the usual snipe time if
// x <= PartnerCapFrac x the starting cash, else pass. Losing such a round costs nothing.
// Slot 2 after the partner: card #159's gate may act holding that one store (concApplies), with free cash >=
// PartnerFreeFrac x the starting cash, the bid's cash being free - PartnerReserveWC x wc (at most ConcFrac x free).
//
// (a) ShadeMult > 0: shading on non-premium stores. The decisive bid is at most ShadeMult x the ShadeQ quantile of
// what rivals paid per expected customer on the last ShadeK closes of stores of similar size (expected customers
// within ShadeBand), times this store's expected customers, once >= ShadeMinN such closes were seen; only where
// losing the store is cheap to replace (at least the free slots + ShadeSpare comparable stores, v2Pi >= 0.8 x this
// one's, still to sell), never on the desperate / endgame path, never on a premium store (#159 keeps its bid).
//
// Every switch at 0: the auction is c159's, bit for bit.

// partnerHeat: whether the last PartnerWindow premium closes hold >= PartnerHeatN hot ones.
func (s *Spice) partnerHeat(c *concRoom) bool {
	hot := 0
	for i, h := range c.hist {
		if i >= s.p.PartnerWindow {
			break
		}
		if h {
			hot++
		}
	}
	return hot >= s.p.PartnerHeatN
}

// partnerCap: the cap of the cheap-partner rule for round r (ok = false: the rule does not apply).
func (s *Spice) partnerCap(o *core.Obs, ix *index, v *auctionView, r *core.Round) (int64, bool) {
	sb := o.Set.StartingBalance
	if s.p.PartnerCapFrac <= 0 || maxStores(o) != 2 || len(o.Open) > 1 || v.holding != 0 || len(ix.owned) != 0 ||
		v.desperate || sb <= 0 || !v.ri.known {
		return 0, false
	}
	st := ix.store[r.StoreID]
	if st == nil || !st.ZonesKnown {
		return 0, false
	}
	c := s.concRoomState(o, ix, v)
	if c.thr <= 0 || c.med <= 0 || c.k < 1 || !s.partnerHeat(c) {
		return 0, false
	}
	if float64(c.rich) < s.p.PartnerRichPer*float64(c.k) {
		return 0, false // the rich rivals will not outlast the premium stores: later ones get cheap (Sunday40)
	}
	pi := s.v2Pi(ix, v, st)
	if pi >= c.thr || pi < s.p.PartnerShare*c.med {
		return 0, false
	}
	if len(st.Zones) >= 2 { // card #170 (fix 1): a two-zone store is #168's premium, never an 8k partner
		s.guardMark("c170_2z", r.ID)
		if s.p.Fix170&1 != 0 {
			return 0, false
		}
	}
	if chancesLeft(o, v) <= s.p.DNQSafetyRounds+2 { // card #170 (fix 16): the no-store endgame is bidCap's
		s.guardMark("c170_endgame", r.ID)
		if s.p.Fix170&16 != 0 {
			return 0, false
		}
	}
	cp := int64(s.p.PartnerCapFrac * float64(sb))
	if s.p.Fix170&16 != 0 && o.Set.MaxBid > 0 && cp > o.Set.MaxBid {
		cp = o.Set.MaxBid
	}
	if free := o.Balance - v.committed - v.wc; cp > free {
		cp = free
	}
	if cp <= 0 {
		return 0, false
	}
	s.guardMark("partner_gate", r.ID)
	return cp, true
}

// partnerAmount: the partner bid, 0 = pass (the store is not cheap).
func (s *Spice) partnerAmount(o *core.Obs, r *core.Round, base, cap int64) int64 {
	x := int64(math.Round(1.12*float64(r.HighBid))) + 25
	if f := int64(s.p.PartnerFloorFrac * float64(o.Set.StartingBalance)); f > x {
		x = f
	}
	if x < base {
		x = base
	}
	if x > cap {
		s.guardMark("partner_pass", r.ID)
		return 0
	}
	g := s.guardState()
	if s.p.Fix170&2 != 0 { // card #170: no exact 3,000 (or 1.12 x high + 25) for a sniper to beat by 1
		if g.partnerJit == nil {
			g.partnerJit = map[int64]int64{}
		}
		j, ok := g.partnerJit[r.ID]
		if !ok {
			j = 1 + int64(s.rng.Intn(int(math.Max(19, 0.002*float64(o.Set.StartingBalance)))))
			g.partnerJit[r.ID] = j
		}
		if x += j; x > cap {
			x = cap
		}
	}
	if g.partnerBid == nil {
		g.partnerBid = map[int64]int64{}
	}
	g.partnerBid[r.ID] = x
	return x
}

// partnerSlot2: card #159's gate may act on the second slot: after a partner won through the rule, or (Slot2HeatN
// > 0, neon's slot-2 sniper-breaker) holding any non-premium store, with free cash >= PartnerFreeFrac x start.
func (s *Spice) partnerSlot2(o *core.Obs, ix *index, v *auctionView) bool {
	if v.holding != 1 || len(ix.owned) != 1 || s.p.ConcFrac <= 0 ||
		float64(o.Balance-v.committed) < s.p.PartnerFreeFrac*float64(o.Set.StartingBalance) {
		return false
	}
	if s.p.PartnerCapFrac > 0 && s.gd != nil && s.gd.partnerHeld {
		return true
	}
	if s.p.Slot2HeatN <= 0 || (s.gd != nil && s.gd.concHeld) {
		return false
	}
	c := s.concRoomState(o, ix, v)
	st := ix.store[ix.owned[0]]
	return st != nil && c.thr > 0 && s.v2Pi(ix, v, st) < c.thr // the store held is not premium
}

// slot2Heat: the heat the slot-2 gate needs (the partner's evidence after a partner, else Slot2HeatN).
func (s *Spice) slot2Heat(c *concRoom) bool {
	if s.p.PartnerCapFrac > 0 && s.gd != nil && s.gd.partnerHeld {
		return s.partnerHeat(c)
	}
	hot := 0
	for i, h := range c.hist {
		if i >= s.p.PartnerWindow {
			break
		}
		if h {
			hot++
		}
	}
	return s.p.Slot2HeatN > 0 && hot >= s.p.Slot2HeatN
}

// partnerAvail: v2Worth's cash for the premium store on slot 2 after the partner (gate on).
func (s *Spice) partnerAvail(v *auctionView, free int64) float64 {
	return math.Min(float64(free)-s.p.PartnerReserveWC*float64(v.wc), s.p.ConcFrac*float64(free))
}

// partnerObserve: the outcome of the partner bids, and (a)'s history of what rivals paid per expected customer.
func (s *Spice) partnerObserve(o *core.Obs, ix *index, v *auctionView) {
	if s.p.PartnerCapFrac <= 0 && s.p.ShadeMult <= 0 {
		return
	}
	g := s.guardState()
	if g.shadeDone == nil {
		g.shadeDone = map[int64]bool{}
		g.shadeQ = map[int64]float64{}
	}
	for i := range o.Open { // expected customers when the round is open (before it closes: the store is gone)
		if st := ix.store[o.Open[i].StoreID]; st != nil {
			if q := s.m.expectedCustomers(ix, st, v.closed); q > 0 {
				g.shadeQ[st.ID] = q
			}
		}
	}
	for i := range o.Closed {
		r := &o.Closed[i]
		if g.shadeDone[r.ID] {
			continue
		}
		g.shadeDone[r.ID] = true
		price := r.PricePaid
		if price <= 0 && r.Winner != "" && r.Winner == r.Leader {
			price = r.HighBid
		}
		if amt, ok := g.partnerBid[r.ID]; ok {
			s.rep["partner_bid"] += float64(amt)
			if r.Winner == o.Me {
				g.partnerHeld = true
				s.rep["partner_won"]++
				s.rep["partner_paid"] += float64(price)
			} else {
				s.rep["partner_lost"]++
			}
		}
		if r.Winner == "" || r.Winner == o.Me || price <= 0 {
			continue
		}
		q := g.shadeQ[r.StoreID]
		if q <= 0 {
			continue
		}
		g.shadeHist = append(g.shadeHist, shadeObs{q: q, ppc: float64(price) / q})
	}
}

type shadeObs struct{ q, ppc float64 }

// shadeEst: (a)'s clearing estimate for a store of q expected customers (ok = false: not enough evidence).
func (s *Spice) shadeEst(q float64) (float64, bool) {
	if s.gd == nil || q <= 0 {
		return 0, false
	}
	var xs []float64
	h := s.gd.shadeHist
	for i := len(h) - 1; i >= 0 && len(xs) < s.p.ShadeK; i-- {
		if math.Abs(h[i].q-q) <= s.p.ShadeBand*q {
			xs = append(xs, h[i].ppc)
		}
	}
	if len(xs) < s.p.ShadeMinN || len(xs) == 0 {
		return 0, false
	}
	sort.Float64s(xs)
	return s.p.ShadeMult * xs[int(math.Round(s.p.ShadeQ*float64(len(xs)-1)))] * q, true
}

// shadeAmount is (a), on the decisive bid (auction v2, after #159's concAmount).
func (s *Spice) shadeAmount(o *core.Obs, ix *index, v *auctionView, r *core.Round, base, amount int64) int64 {
	if s.p.ShadeMult <= 0 || v.desperate || amount <= base || o.Set.StartingBalance <= 0 {
		return amount
	}
	if chancesLeft(o, v) <= s.p.DNQSafetyRounds+2 {
		return amount
	}
	st := ix.store[r.StoreID]
	if st == nil || !st.ZonesKnown {
		return amount
	}
	c := s.concRoomState(o, ix, v)
	pi := s.v2Pi(ix, v, st)
	if c.thr <= 0 || pi >= c.thr {
		return amount // premium: #159's bid (or the base's) stays
	}
	comp := 0
	for i := range o.Stores {
		x := &o.Stores[i]
		if x.ID == st.ID || x.Owner != "" || v.closed[x.ID] || v.ourStores[x.ID] {
			continue
		}
		if s.v2Pi(ix, v, x) >= 0.8*pi {
			comp++
		}
	}
	if comp < maxStores(o)-v.holding+s.p.ShadeSpare {
		return amount
	}
	est, ok := s.shadeEst(s.m.expectedCustomers(ix, st, v.closed))
	if !ok {
		return amount
	}
	cut := int64(math.Ceil(est))
	if cut < base {
		cut = base
	}
	if cut < amount {
		s.guardMark("shade", r.ID)
		s.rep["shade_cut"] += float64(amount - cut)
		return cut
	}
	return amount
}
