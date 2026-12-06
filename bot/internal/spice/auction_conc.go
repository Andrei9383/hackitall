package spice

import (
	"math"
	"sort"

	"hackitall/bot/internal/core"
)

// Card #159: concentrate on a premium store when the room clears premium stores above our split cap and rich
// rivals with a free slot outnumber the premium stores left.
//
// Practice games 13 and 20 (maps practice-base-*): every two-zone store of the top tier cleared at 70-92k
// (0.70-0.92 x the starting cash), from round 1 to round 39, to ten different houses; spice's first-store budget
// (FirstStoreBudgetFrac 0.50 of free - 2 wc, ~42k) wins none of them. On Sunday40 (games 7, 12) the same split
// budget was right: there the premium tier is wide and later premium stores went for 15-50k. What tells the two
// apart is observable: how much the room paid for the premium stores that closed, and how many rich rivals with a
// free slot are left against the premium stores still to sell (a split bid wins none when every one of those can
// go to a rival that pays more).
//
// ConcFrac > 0 (0 = off: the auction is the base's, bit for bit). Holding no store with two or more slots, on a
// premium store (v2Pi >= ConcPremMult x the median v2Pi of the map's stores, and >= ConcTopFrac x the best unsold
// store's), when both:
//
//  1. heat: among the last ConcWindow closed rounds of premium stores, >= ConcHeatN were won by a rival at
//     >= ConcHeatFrac x the starting cash;
//  2. scarcity: rivals with a free slot holding >= ConcRichFrac x the starting cash >= ConcRichPer x the premium
//     stores left (this one included);
//
// then (a) premium alternatives are priced at the room's clearing level (the ConcFloorQ quantile of those hot
// prices) in v2Worth's opportunity cost, (b) the slot cap is replaced by: free - ConcReserveWC x wc - the cheapest
// alternative's price (at most ConcLeftMax x the starting cash), at most ConcFrac x free; (c) the decisive bid
// is at least min(cap, the clearing level + 1); and (d) once such a store is won, the next slot's cash keeps
// ConcReserveWC x wc per free slot instead of the base's wc per store held + 1, premium alternatives cost the
// room's hot level and alternatives above our cash carry no opportunity cost (pb13hot: after a rule win spice never
// bid again while seven stores went unsold, 83 of 200 games ended with one store: every store it could afford was
// worth < 0 against the cheap premium stores the ladder expected). Rule 2 (wait for a better store) stays: switching
// it off after a rule win took the first affordable store (s40-g12 -20 %, pb13 -16 %). Losing such a round costs nothing; winning one leaves a free slot
// and the reserve for a leftover store. The desperate / endgame paths of bidCap still override it.

// concEval is the gate for one store.
type concEval struct {
	prem, heat, scarce bool
	pi, thr, best      float64
	k, rich, hot, seen int     // premium stores left, rich rivals with a free slot, hot / premium closes in the window
	level              float64 // clearing level of the hot premium closes (0 = none)
}

func (e concEval) on() bool { return e.prem && e.heat && e.scarce }

// concRoom is the store-independent part of the gate, cached per auction call.
type concRoom struct {
	key        [6]int64
	thr, best  float64
	maxCash    float64 // the most cash among rival bidders with a free slot (none can pay more)
	k, rich    int
	hot, seen  int
	level      float64
	heat, scar bool
	med        float64 // card #166: the median v2Pi of the map's stores
	hist       []bool  // card #166: premium closes, newest first (up to 16): hot = won by a rival at >= ConcHeatFrac x start
}

// concApplies: the rule may act at all (switch on, two or more slots, no store held or led, starting cash and
// standings known).
func (s *Spice) concApplies(o *core.Obs, ix *index, v *auctionView) bool {
	// maxStores 2 only (the slot logic is two stores); one round open at a time (parallel rounds: committing ~88k
	// to one candidate starves the others, keep the base policy).
	return s.p.ConcFrac > 0 && maxStores(o) == 2 && len(o.Open) <= 1 &&
		((v.holding == 0 && len(ix.owned) == 0) || s.partnerSlot2(o, ix, v)) && // card #166: slot 2 after the partner
		!v.desperate && o.Set.StartingBalance > 0 && v.ri.known
}

// concRoomState computes (or reads from the cache) the room's side of the gate.
func (s *Spice) concRoomState(o *core.Obs, ix *index, v *auctionView) *concRoom {
	g := s.guardState()
	var bal, held int64 // the standings: a new broadcast at the same clock reading is a new state
	for i := range o.Teams {
		bal += o.Teams[i].Balance
		held += int64(o.Teams[i].Stores)
	}
	key := [6]int64{o.NowMs, int64(len(o.Closed)), firstOpen(o), int64(v.holding), bal, held}
	if g.conc != nil && g.conc.key == key {
		return g.conc
	}
	c := &concRoom{key: key}
	g.conc = c
	sb := float64(o.Set.StartingBalance)
	pis := make([]float64, 0, len(o.Stores))
	pi := make(map[int64]float64, len(o.Stores))
	for i := range o.Stores {
		x := &o.Stores[i]
		p := s.v2Pi(ix, v, x)
		pi[x.ID] = p
		pis = append(pis, p)
	}
	c.med = median(pis)
	c.thr = s.p.ConcPremMult * c.med
	if c.thr <= 0 {
		return c
	}
	for i := range o.Stores {
		x := &o.Stores[i]
		if x.Owner != "" || v.closed[x.ID] || v.ourStores[x.ID] {
			continue
		}
		if p := pi[x.ID]; p >= c.thr {
			c.k++
			c.best = math.Max(c.best, p)
		}
	}
	maxS := maxStores(o)
	for i := range o.Teams {
		t := &o.Teams[i]
		if bidder(o, t) && maxS-t.Stores > 0 {
			c.maxCash = math.Max(c.maxCash, float64(t.Balance))
			if float64(t.Balance) >= s.p.ConcRichFrac*sb {
				c.rich++
			}
		}
	}
	c.scar = c.k > 0 && float64(c.rich) >= s.p.ConcRichPer*float64(c.k)
	// The last ConcWindow closed rounds of premium stores, newest first (ConcHeatTopK > 0: only the K best stores of
	// the map count, so cold closes of lesser premium stores do not break a streak on the top ones).
	winThr := c.thr
	if k := s.p.ConcHeatTopK; k > 0 && k <= len(pis) {
		sorted := append([]float64(nil), pis...)
		sort.Sort(sort.Reverse(sort.Float64Slice(sorted)))
		winThr = math.Max(winThr, sorted[k-1])
	}
	var hotP []float64
	for i := len(o.Closed) - 1; i >= 0 && c.seen < s.p.ConcWindow; i-- {
		r := &o.Closed[i]
		if pi[r.StoreID] < winThr {
			continue
		}
		c.seen++
		price := r.PricePaid
		if price <= 0 && r.Winner != "" && r.Winner == r.Leader {
			price = r.HighBid
		}
		if r.Winner != "" && r.Winner != o.Me && float64(price) >= s.p.ConcHeatFrac*sb && s.concSnipe(r.ID, price) {
			c.hot++
			hotP = append(hotP, float64(price))
		}
	}
	c.heat = c.hot >= s.p.ConcHeatN
	if s.p.PartnerCapFrac > 0 || s.p.Slot2HeatN > 0 { // card #166: the partner / slot-2 rules' own window
		for i := len(o.Closed) - 1; i >= 0 && len(c.hist) < 16; i-- {
			r := &o.Closed[i]
			if pi[r.StoreID] < c.thr {
				continue
			}
			price := r.PricePaid
			if price <= 0 && r.Winner != "" && r.Winner == r.Leader {
				price = r.HighBid
			}
			c.hist = append(c.hist, r.Winner != "" && r.Winner != o.Me && float64(price) >= s.p.ConcHeatFrac*sb)
		}
	}
	if len(hotP) > 0 {
		sort.Float64s(hotP)
		c.level = hotP[int(math.Round(s.p.ConcFloorQ*float64(len(hotP)-1)))]
	}
	return c
}

// concGate evaluates the gate for store st of profit piNow (zero value when the rule cannot act).
func (s *Spice) concGate(o *core.Obs, ix *index, v *auctionView, st *core.Store, piNow float64) concEval {
	var e concEval
	if !s.concApplies(o, ix, v) || st == nil {
		return e
	}
	c := s.concRoomState(o, ix, v)
	e = concEval{heat: c.heat, scarce: c.scar, pi: piNow, thr: c.thr, best: c.best, k: c.k, rich: c.rich,
		hot: c.hot, seen: c.seen, level: c.level}
	e.prem = c.thr > 0 && piNow >= c.thr && piNow >= s.p.ConcTopFrac*c.best
	if !e.heat && s.partnerSlot2(o, ix, v) && s.slot2Heat(c) {
		e.heat = true // card #166: the partner was bought on this evidence; slot 2 is for the premium store
	}
	return e
}

// concMark counts the gate's conditions once per store in the report (aguard_conc_*).
func (s *Spice) concMark(st *core.Store, e concEval) {
	if !e.prem {
		return
	}
	s.guardMark("conc_prem", st.ID)
	if e.heat {
		s.guardMark("conc_heat", st.ID)
	}
	if e.scarce {
		s.guardMark("conc_scarce", st.ID)
	}
	if e.on() {
		s.guardMark("conc_on", st.ID)
	}
}

// concAvail is (b): the cash v2Worth may spend on a premium store whose gate is on, given the cheapest
// alternative's price (the reserve for the next slot).
func (s *Spice) concAvail(o *core.Obs, v *auctionView, free int64, cheapest float64) float64 {
	left := math.Min(math.Max(0, cheapest), s.p.ConcLeftMax*float64(o.Set.StartingBalance))
	a := float64(free) - s.p.ConcReserveWC*float64(v.wc) - left
	return math.Min(a, s.p.ConcFrac*float64(free))
}

// concSlot2 (d): after a store won through the rule, the next slot's cash keeps ConcReserveWC x wc, not the base's
// wc per store held + 1 (with ~10-15k left that was 0: one-store endings in 19 of 32 pb13 games).
func (s *Spice) concSlot2(o *core.Obs, v *auctionView, free int64, k int, avail float64) float64 {
	if s.p.ConcFrac <= 0 || !s.concHeldNow(o, v) || v.holding < 1 || k < 1 || v.desperate {
		return avail
	}
	a := float64(free) - s.p.ConcReserveWC*float64(v.wc)*float64(k)
	if a > avail {
		s.guardMark("conc_slot2", firstOpen(o))
		return a
	}
	return avail
}

// concAltLevel (a): the profit threshold and price at which premium alternatives are priced in v2Worth's
// opportunity cost: the gate's level when it is on for the store (holding none), and after a store won through the
// rule the room's hot level (the ladder priced the premium stores still to come at 5-10k where the room paid 70-84k:
// every store we could still afford came out worth < 0, pb20). (+Inf, 0) otherwise.
func (s *Spice) concAltLevel(o *core.Obs, ix *index, v *auctionView, ce concEval) (float64, float64) {
	if ce.on() && ce.level > 0 {
		return ce.thr, ce.level
	}
	if !s.concHeldNow(o, v) || v.holding < 1 || v.desperate || o.Set.StartingBalance <= 0 || !v.ri.known {
		return math.Inf(1), 0
	}
	c := s.concRoomState(o, ix, v)
	if c.thr <= 0 || c.level <= 0 {
		return math.Inf(1), 0
	}
	return c.thr, c.level
}

// concReach (d): after a store won through the rule, the most we can pay for another store (alternatives above it
// have no surplus for us: with ~10k left, the opportunity cost of the big stores made every store we could afford
// worth < 0 and spice never bid again); +Inf otherwise.
func (s *Spice) concReach(o *core.Obs, v *auctionView, k int) float64 {
	if s.p.ConcFrac <= 0 || !s.concHeldNow(o, v) || v.holding < 1 || k < 1 || v.desperate {
		return math.Inf(1)
	}
	return float64(o.Balance-v.committed) - s.p.ConcReserveWC*float64(v.wc)*float64(k)
}

// concAmount is (c), on the decisive bid (auction v2, after #148's top1Amount): at least min(cap, level + 1).
func (s *Spice) concAmount(o *core.Obs, ix *index, v *auctionView, r *core.Round, cap, amount int64) int64 {
	if s.harvSwept(r) || !s.concApplies(o, ix, v) {
		return amount
	}
	st := ix.store[r.StoreID]
	if st == nil {
		return amount
	}
	e := s.concGate(o, ix, v, st, s.v2Pi(ix, v, st))
	if !e.on() {
		return amount
	}
	if s.gd != nil && s.gd.harv != nil && s.gd.harv.swept[r.ID] {
		s.guardMark("c170_swept_conc", r.ID) // card #170 (fix 8 off): #159 acts on a 1b sweep round
	}
	floor := int64(math.Ceil(e.level)) + 1 + s.concJitter(o, r.ID)
	if e.level <= 0 || floor > cap {
		floor = cap
	}
	if floor > amount {
		s.guardMark("conc_floor", r.ID)
		amount = floor
	}
	// Never more than live demand needs: no rival with a free slot can pay more than its cash (GPT's replay of the
	// real tapes: late lots with few rich rivals left).
	if c := s.concRoomState(o, ix, v); c.maxCash > 0 {
		if lim := int64(c.maxCash) + 1; amount > lim {
			s.guardMark("conc_capped", r.ID)
			amount = lim
		}
	}
	g := s.guardState()
	if g.concBid == nil {
		g.concBid = map[int64]int64{}
	}
	g.concBid[r.ID] = amount
	return amount
}

// concHeldNow: we hold a store won through the rule. After a restart mid-auction (a new process: the guard state is
// gone, and the reconnect may not replay o.Closed) it is inferred from what the bot can see: it first saw the
// auction already under way and holds a store it paid >= ConcHeatFrac x the starting cash for (the balance only
// moves through the auction before PLAYING). A bot that saw the auction from the start never infers it, so a store
// bought at that price without the rule changes nothing.
func (s *Spice) concHeldNow(o *core.Obs, v *auctionView) bool {
	g := s.gd
	if g == nil {
		return false
	}
	if g.concHeld {
		return true
	}
	sb := o.Set.StartingBalance
	return g.concLate && v.holding >= 1 && sb > 0 && float64(sb-o.Balance) >= s.p.ConcHeatFrac*float64(sb)
}

// concLead (card #159, neon A5): the decisive ~85k bid with no RTT measured yet (the rule's bid can be spice's first
// bid of the auction) fires DomFirstLeadMs before the deadline, as #131's dominant-store bid does.
func (s *Spice) concLead(o *core.Obs, ix *index, v *auctionView, r *core.Round, lead int64) int64 {
	if s.rttMs > 0 || s.p.DomFirstLeadMs <= lead || s.harvSwept(r) || !s.concApplies(o, ix, v) {
		return lead
	}
	st := ix.store[r.StoreID]
	if st == nil || !s.concGate(o, ix, v, st, s.v2Pi(ix, v, st)).on() {
		return lead
	}
	s.guardMark("conc_lead", r.ID)
	return s.p.DomFirstLeadMs
}

// concJitter (neon A2): a random increment of up to ConcJitterFrac x the starting cash on the floor, drawn once per
// round from the strategy's seeded source, so two copies of the rule do not tie and a rival at level + 2 does not
// win every time.
func (s *Spice) concJitter(o *core.Obs, round int64) int64 {
	n := int64(s.p.ConcJitterFrac * float64(o.Set.StartingBalance))
	if n <= 0 {
		return 0
	}
	g := s.guardState()
	if g.concJit == nil {
		g.concJit = map[int64]int64{}
	}
	j, ok := g.concJit[round]
	if !ok {
		j = s.rng.Int63n(n + 1)
		g.concJit[round] = j
	}
	return j
}

// concObserve (report only): the outcome of every round the rule bid on. It also notes whether this process first
// saw the auction already under way (a restart: concHeldNow).
func (s *Spice) concObserve(o *core.Obs) {
	if s.p.ConcFrac <= 0 {
		return
	}
	if g := s.guardState(); !g.concInit {
		g.concInit = true
		held := 0
		for i := range o.Stores {
			if o.Stores[i].Owner == o.Me {
				held++
			}
		}
		g.concLate = held > 0 || len(o.Closed) > 0
	}
	if s.p.ConcSnipeHeat { // card #169: what the room showed before each close
		g := s.gd
		if g.concSeen == nil {
			g.concSeen = map[int64]int64{}
		}
		for i := range o.Open {
			r := &o.Open[i]
			if r.EndsAtMs > 0 && float64(r.EndsAtMs-o.NowMs) < s.p.ConcSnipeAnswerMs {
				continue // too late to answer what we see now
			}
			if seen, ok := g.concSeen[r.ID]; !ok || r.HighBid > seen {
				g.concSeen[r.ID] = r.HighBid
			}
		}
	}
	if len(s.gd.concBid) == 0 {
		return
	}
	g := s.gd
	for i := range o.Closed {
		r := &o.Closed[i]
		amt, ok := g.concBid[r.ID]
		if !ok {
			continue
		}
		delete(g.concBid, r.ID)
		price := r.PricePaid
		if price <= 0 {
			price = r.HighBid
		}
		s.rep["conc_bid"] += float64(amt)
		if r.Winner == o.Me {
			g.concHeld = true
			s.rep["conc_won"]++
			s.rep["conc_paid"] += float64(price)
		} else {
			s.rep["conc_lost"]++
			s.rep["conc_lost_price"] += float64(price)
		}
	}
}

// concSnipe (card #169): with ConcSnipeHeat, a hot close counts only when it was a late sealed snipe: we saw the round
// open with >= ConcSnipeAnswerMs to go, and its highest bid by then was < ConcSnipeSeen x the price paid. A round never seen open (a restart) does not
// count. Without ConcSnipeHeat every hot close counts (#159).
func (s *Spice) concSnipe(round, price int64) bool {
	if !s.p.ConcSnipeHeat {
		return true
	}
	if s.gd == nil || s.gd.concSeen == nil {
		return false
	}
	seen, ok := s.gd.concSeen[round]
	return ok && float64(seen) < s.p.ConcSnipeSeen*float64(price)
}
