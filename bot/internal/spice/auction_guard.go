package spice

import (
	"math"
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
