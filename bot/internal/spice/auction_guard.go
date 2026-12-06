package spice

import (
	"math"
	"slices"
	"sort"

	"hackitall/bot/internal/core"
)

// Auction guard (card #49): three structural rules on top of the auction policy (auction.go), each behind its
// own parameter; with every one off the bot bids exactly as without this file.
//
//  1. Slot-aware panic (GuardSlotPanic, GuardSlotMargin, GuardFailsafeRounds). With S = stores left (on sale
//     now or to come) and F = rivals' free slots, a house that bids on every remaining round always gets
//     max(0, S-F) stores: each round goes to it, or to a rival (S-1, F-1), or to nobody only if nobody bid.
//     So with no store, panic (bid most of the cash) only when S-F < GuardSlotMargin; otherwise bid
//     normally, and in the last rounds put the minimum bid at once on every round nobody has bid on, so that a
//     missed snipe cannot leave a round unsold (the only way S-F shrinks).
//  2. Slot discipline (GuardDiscipline, GuardWantTol, GuardDisciplineSlack). Do not take a store that is not
//     among the best (free slots) of what is still for sale while the slots can be filled later anyway:
//     L = S-1-F stores no rival can take even if this one goes unsold; veto if L >= free slots - slack, or if our
//     spendable cash beats every rival that still has a free slot. Never at the risk of ending with no store.
//  3. Room price (GuardRoomPrice, GuardMu, GuardAlphaMax, GuardCompTol). The top rival bid for the store on
//     sale is predicted from what the room showed: the bid standing on it now, and per rival with a free slot
//     the most it led or won at on a store of comparable quality, bounded by its cash (guardPredict). For a
//     wanted store the cap rises to (1+GuardMu) x that, at most GuardAlphaMax x V and the cash budget
//     (guardBudget), and the decisive bid is at least that much when the cap allows. The rise ignores
//     BargainFactor and CollapseFactor: when prices collapse, rule 2 makes us picky; it is not a reason to halve
//     the best store's cap.
//  Rules 2 and 3 judge "wanted" against what we can hope to win (GuardReach): a store to come that a rival with
//  a free slot has shown it would outbid us on is left out of "the best still for sale" (guardReach).

type guard struct {
	q      map[int64]float64          // store -> expected customers when its round was last seen open
	done   map[int64]bool             // closed rounds already digested
	shown  map[string]map[int64]int64 // rival -> store -> highest bid it led or won at
	events map[string]map[int64]bool  // report: rounds where a rule acted

	reach    []float64 // V of the stores for sale we can hope to win, descending (guardReach)
	reachKey [3]int64  // the call it was computed for: clock, closed rounds, first open round

	wanted map[int64]bool // rounds judged wanted by rule 2 while open (GuardLossLimit)
	losses int            // wanted rounds we bid on that went to a rival

	v2 *v2room // card #60 (auction v2): what the room pays per customer, our win rate

	top1     map[int64]int64 // card #148: round -> our decisive bid while the top-1 gate was on (report only)
	top1Last top1Eval        // card #148: the gate's last evaluation (report only)

	conc     *concRoom       // card #159: the room's side of the concentrate gate (cache per auction call)
	concBid  map[int64]int64 // card #159: round -> our decisive bid while the gate was on
	concHeld bool            // card #159: we won a store through the rule (the next slot's reserve shrinks)

	partnerBid  map[int64]int64   // card #166: round -> our cheap-partner bid
	partnerJit  map[int64]int64   // card #170 (fix 2): round -> the partner bid's random increment
	partnerHeld bool              // card #166: we won a store through the cheap-partner rule
	shadeDone   map[int64]bool    // card #166: closed rounds digested for the shading history
	shadeQ      map[int64]float64 // card #166: store -> expected customers while its round was open
	shadeHist   []shadeObs        // card #166: rivals' price per expected customer, oldest first
	concInit    bool              // card #159: concObserve has seen the auction once
	concLate    bool              // card #159: ... and it was already under way (a restart)
	concJit     map[int64]int64   // card #159: the floor's random increment per round
	concSeen    map[int64]int64   // card #169: round -> the highest bid we saw while it was open

	harv *harvState // card #168 (auction_harvest.go)
}

func (s *Spice) guardState() *guard {
	if s.gd == nil {
		s.gd = &guard{q: map[int64]float64{}, done: map[int64]bool{}, shown: map[string]map[int64]int64{},
			events: map[string]map[int64]bool{}, wanted: map[int64]bool{}}
	}
	return s.gd
}

// show records that a rival led (or won) the round of a store at this bid.
func (g *guard) show(o *core.Obs, name string, store, bid int64) {
	if name == "" || name == o.Me || bid <= 0 {
		return
	}
	m := g.shown[name]
	if m == nil {
		m = map[int64]int64{}
		g.shown[name] = m
	}
	if bid > m[store] {
		m[store] = bid
	}
}

// comparable: the highest bid a rival showed on a store whose expected customers are within [lo, hi].
func (g *guard) comparable(name string, lo, hi float64) int64 {
	top := int64(0)
	for sid, bid := range g.shown[name] {
		if qs := g.q[sid]; qs >= lo && qs <= hi && bid > top {
			top = bid
		}
	}
	return top
}

// guardMark counts a rule's action once per round in the report (aguard_<what>).
func (s *Spice) guardMark(what string, round int64) {
	g := s.guardState()
	m := g.events[what]
	if m == nil {
		m = map[int64]bool{}
		g.events[what] = m
	}
	if !m[round] {
		m[round] = true
		s.rep["aguard_"+what]++
	}
}

// bidder: a rival that may still bid (not classified out of the game).
func bidder(o *core.Obs, t *core.Team) bool {
	return t.Name != o.Me && t.Class != "DNS" && t.Class != "DSQ"
}

// guardSlots: stores left (on sale now or to come) and the free slots of the rivals that can still pay the
// minimum bid. ok = false when the public standings are not known (then the rules fall back to main).
func guardSlots(o *core.Obs, v *auctionView) (left, free int, ok bool) {
	if !v.ri.known {
		return 0, 0, false
	}
	maxS := maxStores(o)
	minBid := maxInt64(o.Set.MinBid, 1)
	for i := range o.Teams {
		t := &o.Teams[i]
		if !bidder(o, t) || t.Balance < minBid {
			continue
		}
		if f := maxS - t.Stores; f > 0 {
			free += f
		}
	}
	return v.toCome + len(o.Open), free, true
}

// chancesLeft: rounds besides the one at hand.
func chancesLeft(o *core.Obs, v *auctionView) int { return v.toCome + len(o.Open) - 1 }

func firstOpen(o *core.Obs) int64 {
	if len(o.Open) == 0 {
		return 0
	}
	return o.Open[0].ID
}

// ---- rule 1 ----

// guardDesperate is the hook in auctionView: it can only clear the desperate flag, never set it.
func (s *Spice) guardDesperate(o *core.Obs, v *auctionView) bool {
	if !s.p.GuardSlotPanic || !v.desperate {
		return v.desperate
	}
	left, free, ok := guardSlots(o, v)
	if !ok || left-free < s.p.GuardSlotMargin {
		return true
	}
	s.guardMark("calm", firstOpen(o))
	return false
}

// guardFailsafe: with no store and at most GuardFailsafeRounds other rounds left, a round nobody has bid on gets
// the minimum valid bid at once. Leading early cannot cost the guarantee: a rival that outbids us uses one of
// its free slots (S-F unchanged) and we can still bid again; a round nobody else bids on is ours. What it can
// cost: a rival bidding late, between the minimum and the snipe we would have sent, takes this store.
func (s *Spice) guardFailsafe(o *core.Obs, v *auctionView, r *core.Round) bool {
	if s.p.GuardFailsafeRounds <= 0 || v.holding != 0 || v.desperate || r.HighBid > 0 || r.Leader != "" {
		return false
	}
	if chancesLeft(o, v) > s.p.GuardFailsafeRounds {
		return false
	}
	s.guardMark("failsafe", r.ID)
	return true
}

// ---- rule 2 ----

// guardWanted: the store is among the best (free slots) of what is still for sale, within GuardWantTol; with
// GuardReach, among the best of what we can hope to win.
func (s *Spice) guardWanted(o *core.Obs, v *auctionView, val float64) bool {
	k := maxStores(o) - v.holding
	if k <= 0 {
		return false
	}
	values := v.values
	if g := s.gd; g != nil && g.reach != nil && g.reachKey == reachKey(o) {
		values = g.reach
	}
	if len(values) <= k {
		return true
	}
	return val >= (1-s.p.GuardWantTol)*values[k-1]
}

func reachKey(o *core.Obs) [3]int64 { return [3]int64{o.NowMs, int64(len(o.Closed)), firstOpen(o)} }

// guardReach: the values of the stores for sale that we can hope to win, descending. A store still to come is
// out of reach when a rival with a free slot has shown, on a store of comparable quality, a bid (bounded by
// its cash) above the most we would pay for it; that rival then has one slot and that much cash less, so
// four rivals ready to pay 88k take the best eight stores, not every good store. The rounds on sale now are
// always in: rule 3 judges them on the bids standing on them.
func (s *Spice) guardReach(o *core.Obs, ix *index, v *auctionView) []float64 {
	g := s.gd
	open := map[int64]bool{}
	for i := range o.Open {
		open[o.Open[i].StoreID] = true
	}
	type cand struct {
		val, q float64
		open   bool
	}
	var cs []cand
	for i := range o.Stores {
		st := &o.Stores[i]
		if st.Owner != "" || v.closed[st.ID] {
			continue
		}
		cs = append(cs, cand{s.auctionStoreValue(ix, v, st), s.m.expectedCustomers(ix, st, v.closed), open[st.ID]})
	}
	sort.SliceStable(cs, func(a, b int) bool { return cs[a].val > cs[b].val })
	type riv struct {
		name  string
		slots int
		cash  float64
	}
	var rs []riv
	maxS := maxStores(o)
	for i := range o.Teams {
		t := &o.Teams[i]
		if !bidder(o, t) || maxS-t.Stores <= 0 || len(g.shown[t.Name]) == 0 {
			continue
		}
		cash := math.Inf(1)
		if v.ri.known {
			cash = float64(t.Balance)
		}
		rs = append(rs, riv{t.Name, maxS - t.Stores, cash})
	}
	alpha := s.p.Alpha
	if s.p.GuardRoomPrice && s.p.GuardAlphaMax > alpha {
		alpha = s.p.GuardAlphaMax
	}
	out := make([]float64, 0, len(cs))
	for _, c := range cs {
		if c.open || c.q <= 0 {
			out = append(out, c.val)
			continue
		}
		ceil := math.Min(alpha*c.val, s.guardBudget(o, v, c.val))
		lo, hi := c.q/(1+s.p.GuardCompTol), c.q*(1+s.p.GuardCompTol)
		bi, bb := -1, 0.0
		for i := range rs {
			if rs[i].slots <= 0 {
				continue
			}
			if b := math.Min(rs[i].cash, float64(g.comparable(rs[i].name, lo, hi))); b > ceil && b > bb {
				bi, bb = i, b
			}
		}
		if bi < 0 {
			out = append(out, c.val)
			continue
		}
		rs[bi].slots--
		rs[bi].cash -= bb
	}
	return out
}

// guardVeto is the hook in the candidate loop: true = do not bid on this round.
//
// Round 3 (each behind its parameter):
//   - GuardHeldStrict: with a store held, veto only when L >= free slots (no slack, no cash argument). Invariant:
//     after every veto, bidding on every remaining round still yields at least our free slots (a round that
//     goes unsold lowers L by one and is re-checked at the next round), so the second slot is never at risk.
//   - GuardEndReserve: with no store, silent in the last max(DNQSafetyRounds, GuardFailsafeRounds) +
//     GuardEndReserve rounds. Invariant: at least GuardEndReserve rounds are bid at the normal cap (main's,
//     plus rule 3's raise) before #47's desperate window, which opens with DNQSafetyRounds rounds left.
//   - GuardLossLimit: silent for the rest of the sale once that many wanted rounds we bid on went to a rival:
//     the room beats our bids on the stores we wait for, so waiting no longer pays.
func (s *Spice) guardVeto(o *core.Obs, v *auctionView, r *core.Round, val float64) bool {
	if !s.p.GuardDiscipline || v.desperate {
		return false
	}
	if s.cheapPartnerOK(o, v, r, val) || (s.p.Slot2Fill && s.slot2FillOK(o, newIndex(o), v, r)) { // card #135
		return false
	}
	if s.guardWanted(o, v, val) {
		if s.p.GuardLossLimit > 0 {
			s.guardState().wanted[r.ID] = true
		}
		return false
	}
	if s.p.GuardLossLimit > 0 && s.guardState().losses >= s.p.GuardLossLimit {
		return false
	}
	end := s.p.DNQSafetyRounds
	if s.p.GuardFailsafeRounds > end {
		end = s.p.GuardFailsafeRounds
	}
	if v.holding == 0 && chancesLeft(o, v) <= end+s.p.GuardEndReserve {
		return false // the end of the sale with no store: a store first, at a normal price
	}
	left, free, ok := guardSlots(o, v)
	if !ok {
		return false
	}
	later := left - 1 - free // stores no rival can take, even if this one goes unsold
	if v.holding == 0 && later < 1 {
		return false
	}
	k := maxStores(o) - v.holding
	strict := s.p.GuardHeldStrict && v.holding > 0
	slack := s.p.GuardDisciplineSlack
	if strict {
		slack = 0
	}
	safe := later >= k-slack
	if !safe && !strict {
		spend := o.Balance - v.committed - v.wc*int64(v.holding+1)
		safe = spend > v.ri.maxCash
	}
	if safe {
		s.guardMark("veto", r.ID)
	}
	return safe
}

// ---- rule 3 ----

// guardObserve is the hook at the start of each auction call: it records the customers of the store on sale
// and who leads at what, and digests the rounds that closed since the previous call.
func (s *Spice) guardObserve(o *core.Obs, ix *index, v *auctionView) {
	if !s.p.GuardRoomPrice && !s.p.GuardDiscipline {
		return
	}
	g := s.guardState()
	defer func() {
		if s.p.GuardReach {
			g.reach, g.reachKey = s.guardReach(o, ix, v), reachKey(o)
		}
	}()
	for i := range o.Open {
		r := &o.Open[i]
		if st := ix.store[r.StoreID]; st != nil {
			if q := s.m.expectedCustomers(ix, st, v.closed); q > 0 {
				g.q[r.StoreID] = q
			}
		}
		g.show(o, r.Leader, r.StoreID, r.HighBid)
	}
	for i := range o.Closed {
		r := &o.Closed[i]
		if g.done[r.ID] {
			continue
		}
		g.done[r.ID] = true
		if g.wanted[r.ID] && r.Winner != "" && r.Winner != o.Me {
			if b := s.bids[r.ID]; b != nil && b.amount > 0 {
				g.losses++
				s.rep["aguard_lost"]++
			}
		}
		if _, ok := g.q[r.StoreID]; !ok {
			if st := ix.store[r.StoreID]; st != nil {
				g.q[r.StoreID] = s.m.expectedCustomers(ix, st, v.closed)
			}
		}
		// The final high bid (on FALLBACK the payer's price is not public, but the high bid was offered).
		g.show(o, r.Leader, r.StoreID, r.HighBid)
		if r.PricePaid > 0 {
			g.show(o, r.Winner, r.StoreID, r.PricePaid)
		}
	}
}

// guardPredict: the top bid a rival that can still buy may put on store st: the bid standing on it now, and
// for every rival with a free slot the most it led or won at on a store of comparable quality (expected
// customers within GuardCompTol), bounded by its cash. Bids on stores of another class are not extrapolated:
// the room pays far less per customer for the big stores than for the small ones.
func (s *Spice) guardPredict(o *core.Obs, ix *index, v *auctionView, r *core.Round, st *core.Store) float64 {
	best := 0.0
	if r.Leader != "" && r.Leader != o.Me {
		best = float64(r.HighBid)
	}
	g := s.gd
	if g == nil {
		return best
	}
	q := s.m.expectedCustomers(ix, st, v.closed)
	if q <= 0 {
		return best
	}
	lo, hi := q/(1+s.p.GuardCompTol), q*(1+s.p.GuardCompTol)
	maxS := maxStores(o)
	for i := range o.Teams {
		t := &o.Teams[i]
		if !bidder(o, t) || maxS-t.Stores <= 0 {
			continue
		}
		b := float64(g.comparable(t.Name, lo, hi))
		if v.ri.known && b > float64(t.Balance) {
			b = float64(t.Balance)
		}
		best = math.Max(best, b)
	}
	return best
}

// guardBudget: free cash minus working capital for every store we will own and the minimum price of the
// slots that would still be free; while another slot is free, this store's share of it is its value over
// the value of the best stores left for the other slots (at least FirstStoreBudgetFrac, main's share).
func (s *Spice) guardBudget(o *core.Obs, v *auctionView, val float64) float64 {
	after := maxStores(o) - v.holding - 1
	if after < 0 {
		after = 0
	}
	minBid := maxInt64(o.Set.MinBid, 1)
	b := float64(o.Balance - v.committed - v.wc*int64(v.holding+1) - int64(after)*(v.wc+minBid))
	if after == 0 {
		return b
	}
	others, n, skipped := 0.0, 0, false
	for _, x := range v.values {
		if !skipped && x == val {
			skipped = true // this store
			continue
		}
		if n == after {
			break
		}
		others += x
		n++
	}
	share := 1.0
	if val+others > 0 {
		share = val / (val + others)
	}
	return b * math.Max(share, s.p.FirstStoreBudgetFrac)
}

// guardCap is the hook in bidCap, after main's cap and before the cash limits (rivals' cash, MaxBid, free cash).
func (s *Spice) guardCap(o *core.Obs, ix *index, v *auctionView, r *core.Round, st *core.Store, cap float64) float64 {
	if !s.p.GuardRoomPrice || v.desperate {
		return cap
	}
	val := s.auctionStoreValue(ix, v, st)
	if !s.guardWanted(o, v, val) {
		return cap
	}
	pred := s.guardPredict(o, ix, v, r, st)
	if pred <= 0 {
		return cap
	}
	raise := math.Min((1+s.p.GuardMu)*pred, s.p.GuardAlphaMax*val)
	raise = math.Min(raise, s.guardBudget(o, v, val))
	if raise <= cap {
		return cap
	}
	s.guardMark("raise", r.ID)
	return raise
}

// guardAmount is the hook on the decisive bid: at least (1+GuardMu) x the predicted top rival bid, within cap.
func (s *Spice) guardAmount(o *core.Obs, ix *index, v *auctionView, r *core.Round, cap, amount int64) int64 {
	if !s.p.GuardRoomPrice || v.desperate || (v.ri.known && v.ri.slots == 0) {
		return amount
	}
	st := ix.store[r.StoreID]
	if st == nil || !s.guardWanted(o, v, s.auctionStoreValue(ix, v, st)) {
		return amount
	}
	want := int64(math.Ceil((1 + s.p.GuardMu) * s.guardPredict(o, ix, v, r, st)))
	if want > cap {
		want = cap
	}
	if want > amount {
		return want
	}
	return amount
}

// ---- card #60: auction v2 (opportunity-cost cap N3 and sealed-bid optimizer N4) ----

// v2room is what the room showed in the sale so far.
type v2room struct {
	done        map[int64]bool             // closed rounds digested
	q           map[int64]float64          // store -> expected customers when its round was last seen open
	earlyHigh   map[int64]int64            // round -> highest bid seen with more than half the round left
	earlyLeader map[int64]string           // round -> who led at earlyHigh
	leaders     map[int64]map[string]int64 // round -> rival -> highest bid it was seen leading at
	ppc         map[string][]float64       // rival -> price paid (or final high bid) per expected customer
	room        []float64                  // the same over every rival, whale blowouts left out
	roomBy      []string                   // the winner of each room entry (card #100 RoomLiveOnly)
	omega       float64                    // our win rate on contested rounds we bid on (EWMA)
	lossRun     int                        // contested rounds lost in a row
}

func (s *Spice) v2State() *v2room {
	g := s.guardState()
	if g.v2 == nil {
		g.v2 = &v2room{done: map[int64]bool{}, q: map[int64]float64{}, earlyHigh: map[int64]int64{},
			earlyLeader: map[int64]string{}, leaders: map[int64]map[string]int64{}, ppc: map[string][]float64{},
			omega: s.p.WinProbPrior}
	}
	return g.v2
}

func median(xs []float64) float64 {
	if len(xs) == 0 {
		return 0
	}
	c := append([]float64(nil), xs...)
	sort.Float64s(c)
	n := len(c)
	if n%2 == 1 {
		return c[n/2]
	}
	return (c[n/2-1] + c[n/2]) / 2
}

// v2Observe is the hook at the start of each auction call (AuctionOptV2): it records who leads what and when,
// and digests the rounds that closed: price per customer per rival and for the room, and our win rate.
func (s *Spice) v2Observe(o *core.Obs, ix *index, v *auctionView) {
	w := s.v2State()
	half := int64(o.Set.RoundSeconds) * 500
	for i := range o.Open {
		r := &o.Open[i]
		if st := ix.store[r.StoreID]; st != nil {
			if q := s.m.expectedCustomers(ix, st, v.closed); q > 0 {
				w.q[r.StoreID] = q
			}
		}
		if r.Leader == "" || r.HighBid <= 0 {
			continue
		}
		m := w.leaders[r.ID]
		if m == nil {
			m = map[string]int64{}
			w.leaders[r.ID] = m
		}
		if r.HighBid > m[r.Leader] {
			m[r.Leader] = r.HighBid
		}
		if half > 0 && r.EndsAtMs > 0 && r.EndsAtMs-o.NowMs > half && r.HighBid > w.earlyHigh[r.ID] {
			w.earlyHigh[r.ID], w.earlyLeader[r.ID] = r.HighBid, r.Leader
		}
	}
	maxS := maxStores(o)
	for i := range o.Closed {
		r := &o.Closed[i]
		if w.done[r.ID] {
			continue
		}
		w.done[r.ID] = true
		// Our win rate on contested rounds we bid on.
		if b := s.bids[r.ID]; b != nil && b.amount > 0 && r.Winner != "" && !s.cheapPartnerRound(r.ID) { // card #135
			contested := r.Winner != o.Me || b.highAt > 0
			for name := range w.leaders[r.ID] {
				if name != o.Me {
					contested = true
				}
			}
			if contested {
				if r.Winner == o.Me {
					w.omega, w.lossRun = 0.8*w.omega+0.2, 0
				} else {
					w.omega *= 0.8
					w.lossRun++
					if w.lossRun >= 2 {
						w.omega *= 0.65 // the room is hotter than we thought
					}
				}
				w.omega = math.Min(0.85, math.Max(0.25, w.omega))
			}
		}
		name, bid := r.Winner, r.PricePaid
		if bid <= 0 && r.Winner != "" && r.Winner == r.Leader {
			bid = r.HighBid
		}
		if name == "" || name == o.Me || bid <= 0 {
			continue
		}
		q := w.q[r.StoreID]
		if q <= 0 {
			if st := ix.store[r.StoreID]; st != nil {
				q = s.m.expectedCustomers(ix, st, v.closed)
			}
		}
		if q <= 0 {
			continue
		}
		ppc := float64(bid) / q
		w.ppc[name] = append(w.ppc[name], ppc)
		// A passive early whale: one rival far above the room, placed with more than half the round left and
		// nobody near it. Not what the room pays, unless that rival can still do it again (a free slot).
		second := int64(0)
		for n, x := range w.leaders[r.ID] {
			if n != name && x > second {
				second = x
			}
		}
		whale := o.Set.StartingBalance > 0 && float64(bid) > 0.25*float64(o.Set.StartingBalance) &&
			w.earlyLeader[r.ID] == name && w.earlyHigh[r.ID] >= bid && float64(second) < 0.6*float64(bid)
		if whale {
			if t := teamByName(o, name); t == nil || maxS-t.Stores <= 0 {
				s.rep["av2_whale"]++
				continue
			}
		}
		w.room = append(w.room, ppc)
		w.roomBy = append(w.roomBy, name)
	}
}

func teamByName(o *core.Obs, name string) *core.Team {
	for i := range o.Teams {
		if o.Teams[i].Name == name {
			return &o.Teams[i]
		}
	}
	return nil
}

// v2Horizon: ticks of profit a store is worth: the game length when given (within [30, 300]), else AuctionHorizon.
func (s *Spice) v2Horizon(o *core.Obs) float64 {
	if t := o.Set.PlayingTicks; t > 0 {
		return math.Min(300, math.Max(30, float64(t)))
	}
	return s.p.AuctionHorizon
}

// v2Pi: our expected profit per tick from the store (marginal customers, shelf-capped).
func (s *Spice) v2Pi(ix *index, v *auctionView, st *core.Store) float64 {
	return s.m.storeProfitPerTick(ix, s.marginalCustomers(ix, v, st), st.Shelf) * s.p.ValueRealization
}

// rivalBid is one rival's predicted bid on a store.
type rivalBid struct {
	name string
	bid  float64 // predicted bid, within its cash
	cash float64
	seen bool // it has a price history of its own
}

// v2Rivals: the predicted bid of every rival that can still buy, on store st (descending). A rival's price per
// customer is its own median, else the room's; before any round closed, 0.35 x H x pi (at most 0.45 x the
// starting cash). amt: the caller is the decisive bid (v2Best), not the price of an alternative store (the cap);
// only ladderFitScope tells the two apart (card #113).
func (s *Spice) v2Rivals(o *core.Obs, ix *index, v *auctionView, st *core.Store, H, pi float64, amt bool) []rivalBid {
	w := s.v2State()
	q := s.m.expectedCustomers(ix, st, v.closed)
	room := s.v2RoomMedian(o, v, w)
	prior := 0.35 * H * pi
	if sb := o.Set.StartingBalance; sb > 0 {
		prior = math.Min(prior, 0.45*float64(sb))
	}
	maxS := maxStores(o)
	minBid := maxInt64(o.Set.MinBid, 1)
	var out []rivalBid
	for i := range o.Teams {
		t := &o.Teams[i]
		if !bidder(o, t) || maxS-t.Stores <= 0 {
			continue
		}
		cash := math.Inf(1)
		if v.ri.known {
			if t.Balance < minBid {
				continue
			}
			cash = float64(t.Balance)
		}
		rb := rivalBid{name: t.Name, cash: cash}
		if b, seen, ok := s.ladderRivalBid(t, w.ppc[t.Name], room, q, amt); ok { // card #78 C2
			rb.bid, rb.seen = math.Min(b, cash), seen
			out = append(out, rb)
			continue
		}
		switch own := w.ppc[t.Name]; {
		case len(own) > 0 && q > 0:
			rb.bid, rb.seen = median(own)*q, true
		case room > 0 && q > 0:
			rb.bid = room * q
		default:
			rb.bid = prior
		}
		rb.bid = math.Min(rb.bid, cash)
		out = append(out, rb)
	}
	sort.SliceStable(out, func(a, b int) bool { return out[a].bid > out[b].bid })
	return out
}

// v2Cap (N3) is the order-independent opportunity-cost cap: H x pi of this store minus the surplus of the k-th
// best alternative (k = our free slots) that buying it would cost us, within the cash that still fills the
// other slots. Alternatives: every store still for sale but this one. With S stores left and F rivals' free
// slots, the g = S-1-F alternatives of lowest pi are guaranteed leftovers (at the minimum bid); every other
// one costs the top rival's predicted bid and is won with probability omega (our measured win rate).
func (s *Spice) v2Cap(o *core.Obs, ix *index, v *auctionView, r *core.Round, st *core.Store) float64 {
	worth, avail := s.v2Worth(o, ix, v, st)
	return math.Min(worth, avail)
}

// v2Worth: what store st is worth to us now (H x pi minus the displaced alternative's surplus), and the cash
// we may spend on it while still filling the other slots.
func (s *Spice) v2Worth(o *core.Obs, ix *index, v *auctionView, st *core.Store) (worth, avail float64) {
	worth, avail, _ = s.v2WorthGate(o, ix, v, st)
	return worth, avail
}

// v2WorthGate is v2Worth, plus whether card #148's top-1 gate is on for st (always false with Top1Frac 0).
func (s *Spice) v2WorthGate(o *core.Obs, ix *index, v *auctionView, st *core.Store) (worth, avail float64, top1 bool) {
	H := s.v2Horizon(o)
	piNow := s.v2Pi(ix, v, st)
	left, F, ok := guardSlots(o, v)
	if !ok {
		left, F = v.toCome+len(o.Open), v.toCome+len(o.Open) // standings unknown: no guaranteed leftovers
	}
	minBid := float64(maxInt64(o.Set.MinBid, 1))
	type alt struct {
		st           *core.Store
		pi, price, w float64
	}
	var alts []alt
	for i := range o.Stores {
		x := &o.Stores[i]
		if x.ID == st.ID || x.Owner != "" || v.closed[x.ID] || v.ourStores[x.ID] {
			continue
		}
		alts = append(alts, alt{st: x, pi: s.v2Pi(ix, v, x)})
	}
	slices.SortStableFunc(alts, func(a, b alt) int {
		if a.pi < b.pi {
			return -1
		}
		if a.pi > b.pi {
			return 1
		}
		return 0
	})
	g := left - 1 - F
	if g < 0 {
		g = 0
	}
	// Precompute rival per-customer medians once for all non-leftover alternatives (avoids sorting
	// rival slices inside the per-alternative loop).
	type rivalMed struct {
		ppc    float64
		hasOwn bool
		cash   float64
	}
	var rivalMeds []rivalMed
	var room float64
	if len(alts) > g {
		w := s.v2State()
		room = s.v2RoomMedian(o, v, w)
		maxS := maxStores(o)
		minBidI := maxInt64(o.Set.MinBid, 1)
		rivalMeds = make([]rivalMed, 0, len(o.Teams))
		for i := range o.Teams {
			t := &o.Teams[i]
			if !bidder(o, t) || maxS-t.Stores <= 0 {
				continue
			}
			cash := math.Inf(1)
			if v.ri.known {
				if t.Balance < minBidI {
					continue
				}
				cash = float64(t.Balance)
			}
			rm := rivalMed{cash: cash}
			if own := w.ppc[t.Name]; len(own) > 0 {
				rm.ppc = median(own)
				rm.hasOwn = true
			}
			rivalMeds = append(rivalMeds, rm)
		}
	}
	sb := o.Set.StartingBalance
	var ce concEval // card #159 (zero value with ConcFrac 0)
	altThr, altLvl := math.Inf(1), 0.0
	if s.p.ConcFrac > 0 {
		ce = s.concGate(o, ix, v, st, piNow)
		altThr, altLvl = s.concAltLevel(o, ix, v, ce)
	}
	for i := range alts {
		a := &alts[i]
		a.price, a.w = minBid, 1
		if i < g {
			continue // a guaranteed leftover: the minimum bid
		}
		a.w = 1 // full opportunity cost of the reference alternative (no uncancelled H*pi leakage)

		if p, ok := s.ladderAltPrice(o, ix, v, a.st); ok {
			a.price = math.Max(minBid, p) // card #78 C1
		} else if s.ladderModelNow().rival != 0 {
			// card #78 C2: the rival model lives in v2Rivals
			if rs := s.v2Rivals(o, ix, v, a.st, H, a.pi, false); len(rs) > 0 { // an alternative's price: the cap
				a.price = math.Max(minBid, rs[0].bid)
			}
		} else if len(rivalMeds) > 0 {
			q := s.m.expectedCustomers(ix, a.st, v.closed)
			prior := 0.35 * H * a.pi
			if sb > 0 {
				prior = math.Min(prior, 0.45*float64(sb))
			}
			topBid := 0.0
			for j, rv := range rivalMeds {
				var bid float64
				switch {
				case rv.hasOwn && q > 0:
					bid = rv.ppc * q
				case room > 0 && q > 0:
					bid = room * q
				default:
					bid = prior
				}
				bid = math.Min(bid, rv.cash)
				if j == 0 || bid > topBid {
					topBid = bid
				}
			}
			a.price = math.Max(minBid, topBid)
		}
		if a.pi >= altThr {
			a.price = math.Max(a.price, altLvl) // card #159: a premium alternative costs what the room pays
		}
	}
	k := maxStores(o) - v.holding
	if k < 1 {
		k = 1
	}
	surplus := make([]float64, len(alts))
	reach := s.concReach(o, v, k) // card #159 (d): +Inf unless a store was won through the rule
	for i, a := range alts {
		surplus[i] = math.Max(0, H*a.pi-a.price)
		if a.price > reach {
			surplus[i] = 0 // out of our cash: not an alternative
		}
	}
	sort.Sort(sort.Reverse(sort.Float64Slice(surplus)))
	// Reference alternative: stay selective for top stores while scaling down gracefully as stores run out.
	omega := s.v2State().omega
	if omega < 0.35 {
		omega = 0.35
	}
	kRef := k
	if k == 1 && s.p.ConcFrac > 0 && ce.on() && s.partnerSlot2(o, ix, v) {
		// card #166: slot 2 after the partner is the premium plan's slot 1: the reference alternative is the one of
		// two slots at the lowest win rate (the partner's cheap win raised omega, and k = 1 halved the rank: worth
		// 60-76k against premium stores clearing at 80k, pb20 game 16).
		kRef, omega = 2, 0.35
	}
	refRank := int(math.Ceil(float64(kRef) * math.Max(1.0, 1.0/omega)))
	if refRank < k {
		refRank = k
	}
	sk := 0.0
	if len(surplus) > 0 {
		if refRank <= len(surplus) {
			sk = surplus[refRank-1]
		} else {
			sk = surplus[len(surplus)-1]
		}
	}
	worth = H*piNow - sk
	if g == 0 && len(alts) <= maxInt(k+2, s.p.DNQSafetyRounds+2) {
		// Tight endgame: never under-value below half standalone H*piNow when alternatives are nearly gone.
		worth = math.Max(worth, 0.5*H*piNow)
	}
	// Cash that still fills the other k-1 slots with competitive stores (not just the single cheapest leftover),
	// bounded by FirstStoreBudgetFrac while multiple slots remain so we never blow all cash on store #1.
	prices := make([]float64, len(alts))
	for i, a := range alts {
		prices[i] = a.price
	}
	sort.Float64s(prices)
	reserve := 0.0
	for i := 0; i < k-1 && i < len(prices); i++ {
		reserve += prices[i]
	}
	free := o.Balance - v.committed
	// Card #125, 3+ slots: at the end of the sale, holding a store, the reserve for our further slots (the
	// cheapest alternatives at the top rival's predicted bid: ~30k each against flat bidders) left the next store
	// a negative budget and we ended with one store. With few stores left, buy the next one with all spendable cash.
	slotEnd := s.p.SlotEndRounds > 0 && maxStores(o) > 2 && v.holding >= 1 && k >= 2 &&
		chancesLeft(o, v) <= s.p.SlotEndRounds
	if slotEnd {
		reserve = 0
	}
	avail = float64(free-v.wc*int64(v.holding+1)) - reserve - float64(k-1)*float64(v.wc)
	applySlotCap := k >= 2 && g < k-1
	if s.p.Slot1BudgetGuard {
		applySlotCap = k >= 2 && (g < k-1 || (g <= 2 && left > k+2))
	}
	if slotEnd {
		applySlotCap = false
	}
	frac := s.p.FirstStoreBudgetFrac
	if s.p.DomLiftMax > 0 && k >= 2 && !slotEnd { // card #131
		best, second := 0.0, 0.0 // alts are sorted by pi, ascending
		if n := len(alts); n > 0 {
			best = alts[n-1].pi
			if n > 1 {
				second = alts[n-2].pi
			}
		}
		frac, applySlotCap = s.domSlot(st, piNow, best, second, frac, applySlotCap)
	}
	if !slotEnd && s.top1Applies(o, ix, v) { // card #148
		altPi, altPrice := make([]float64, len(alts)), make([]float64, len(alts))
		for i, a := range alts {
			altPi[i], altPrice[i] = a.pi, a.price
		}
		e := s.top1Gate(o, v, piNow, altPi, altPrice, free)
		e.left, e.g = left, g
		if n := len(alts); e.top && n >= 2 {
			e = s.top1CheapGate(o, ix, v, e, alts[n-2].st, free)
		}
		if s.p.Top1MinG > 0 && g < s.p.Top1MinG { // slot 2 by the room's size: guaranteed leftovers
			e.afford = false
		}
		s.top1Mark(st, e)
		s.guardState().top1Last = e // report only (top1Amount)
		if top1 = e.on(); top1 && applySlotCap && s.p.Top1Frac > frac {
			frac = s.p.Top1Frac
		}
	}
	avail = s.concSlot2(o, v, free, k, avail) // card #159 (d)
	if s.p.ConcFrac > 0 && ce.prem {          // card #159
		s.concMark(st, ce)
		if ce.on() && k >= 2 && len(prices) > 0 {
			eff := avail
			if applySlotCap {
				eff = math.Min(eff, frac*float64(free-int64(v.holding+k)*v.wc))
			}
			if a := s.concAvail(o, v, free, prices[0]); a > eff {
				s.guardMark("conc_lift", st.ID)
				avail, applySlotCap = a, false
			}
		} else if ce.on() && k == 1 && s.partnerSlot2(o, ix, v) { // card #166: slot 2 after the cheap partner
			if a := s.partnerAvail(v, free); a > avail {
				s.guardMark("conc_lift2", st.ID)
				avail = a
			}
		}
	}
	if applySlotCap {
		// When we still need another store, keep at least (1 - FirstStoreBudgetFrac) of spendable cash.
		slotCap := frac * float64(free-int64(v.holding+k)*v.wc)
		if slotCap < avail {
			avail = slotCap
		}
	}
	return worth, avail, top1
}

// normCDF is the standard normal distribution function.
func normCDF(z float64) float64 { return 0.5 * math.Erfc(-z/math.Sqrt2) }

// v2Amount (N4): the first-price sealed-bid bid in [base, cap] that maximizes (W - b + bonus) x G(b), W = what the
// store is worth to us (v2Worth, at least cap: cap may be cut by cash, not by worth), G = the
// chance every contesting rival bids below b. Rival r's bid is log-normal around its prediction (sigma =
// SealedBidSigma), truncated at its cash; the leader cannot raise. Only the top min(6, n) predicted rivals
// contest a round, and one without a price history of its own bids with probability min(1, 3 / stores left).
func (s *Spice) v2Amount(o *core.Obs, ix *index, v *auctionView, r *core.Round, b *bidState, base, cap, legacy int64) int64 {
	st := ix.store[r.StoreID]
	if st == nil || v.desperate || (v.ri.known && v.ri.slots == 0) || cap < base {
		return legacy
	}
	best := s.v2Best(o, ix, v, r, st, base, cap)
	if b != nil && b.lowHits > 0 && legacy > best {
		best = legacy // after BID_TOO_LOW the rival is above our guess: step up toward the cap
	}
	if best < cap-20 {
		best += 1 + int64(s.rng.Intn(19)) // never tie a copy of ourselves
	}
	if best > cap {
		best = cap
	}
	if best < base {
		best = base
	}
	s.rep["av2_bids"]++
	return best
}

// v2Best is v2Amount's sealed-bid optimizer (card #60 N4) without the BID_TOO_LOW step-up, the anti-tie jitter and
// the clamps: the amount maximising (worth - bid + bonus) x P(win). Pure (no random draw, no report): card #96
// also asks it at round open what the snipe would be.
func (s *Spice) v2Best(o *core.Obs, ix *index, v *auctionView, r *core.Round, st *core.Store, base, cap int64) int64 {
	H := s.v2Horizon(o)
	worth, _ := s.v2Worth(o, ix, v, st)
	worth = math.Max(worth, float64(cap))
	rs := s.v2Rivals(o, ix, v, st, H, s.v2Pi(ix, v, st), true) // the decisive bid
	var contest []rivalBid
	for _, x := range rs {
		if x.name == r.Leader || x.cash < float64(base) {
			continue // the leader cannot raise; a rival without the cash cannot bid
		}
		contest = append(contest, x)
	}
	if len(contest) > 6 {
		contest = contest[:6]
	}
	part := 1.0
	if left := v.toCome + len(o.Open); left > 0 {
		part = math.Min(1, 3/float64(left))
		if s.p.RankAwarePart {
			rank := 0
			piNow := s.v2Pi(ix, v, st)
			for i := range o.Stores {
				x := &o.Stores[i]
				if x.ID != st.ID && x.Owner == "" && !v.closed[x.ID] && !v.ourStores[x.ID] {
					if s.v2Pi(ix, v, x) > piNow {
						rank++
					}
				}
			}
			part = math.Max(part, math.Min(1, 1.5/float64(rank+2)))
		}
	}
	sigma := s.p.SealedBidSigma
	G := func(bid float64) float64 {
		p := 1.0
		for _, x := range contest {
			f := 1.0
			if bid <= x.cash {
				f = normCDF((math.Log(bid) - math.Log(math.Max(1, x.bid))) / sigma)
			}
			if !x.seen {
				f = 1 - part*(1-f)
			}
			p *= f
		}
		return p
	}
	cands := []int64{base, cap}
	if len(contest) > 0 {
		if t := int64(contest[0].bid) + 1; t > base && t < cap {
			cands = append(cands, t)
		}
	}
	const steps = 64
	for i := 1; i < steps-1; i++ {
		cands = append(cands, base+(cap-base)*int64(i)/(steps-1))
	}
	bonus := math.Max(1, 0.01*float64(cap))
	best, bestV := base, -1.0
	for _, c := range cands {
		if val := (worth - float64(c) + bonus) * G(float64(c)); val > bestV || (val == bestV && c < best) {
			best, bestV = c, val
		}
	}
	return best
}
