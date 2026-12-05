package spice

import (
	"math"

	"hackitall/bot/internal/core"
)

// Card #86: one per-rival contest model for the auction, on top of card #78's ladder. Each part has its own
// parameter; with all of them at their defaults (off) spice bids exactly as without this file.
//
//	(a) Liveness (LiveRounds K > 0, LiveFactor). A rival that, for K closed rounds, had a free slot and the minimum
//	    bid in cash and was never seen leading or winning any round is dormant: in the sealed-bid optimizer
//	    (v2Amount) its chance of contesting the round on sale is multiplied by LiveFactor. Its first bid seen
//	    restores it for good, and a rival seen bidding once is never dormant (a sniper looks dead until the last
//	    0.5 s). Only the price of the store on sale changes: the ladder and rule 2 still count a dormant rival as a
//	    buyer of the stores to come (it may be saving its cash for one of them, part b).
//	(b) One-shot top buyers (TopBuyers, TopBuyerCash, TopBuyerShare). A rival that still holds TopBuyerCash of the
//	    starting cash may spend most of it on one top store. The evidence is the room's: rivals' wins made with
//	    that much cash at more than TopBuyerShare of it ("big" wins, share s = their median). With n such rivals
//	    holding a free slot and M ~ Binomial(n, p) of them top buyers (p = big wins / (wins made that fresh + 1)),
//	    the j-th best store still for sale (expected customers) goes to one of them at s x its cash with
//	    probability P(M >= j); its ladder price becomes that mixture (never lower than the ladder's). So the
//	    ladder's alternatives are priced by the depletion of those buyers, not by the room's median. Ladder only
//	    (LadderPrice > 0): ladderAltPrice. TopBuyers 2: rule 2 agrees (guardReach): a store to come whose price so
//	    computed is above our ceiling is out of reach, else v2Cap's raise is vetoed by "a better store is coming".
//	(c) Hold the top-2 targets (HoldLosses N > 0, HoldRatio, HoldBudgetFrac, HoldMu). After N rounds we bid on went
//	    to a rival at HoldRatio x our last bid or more, while some rival with a free slot still has the cash to pay
//	    the median of those prices (L), a store on sale that is among our two best by profit per tick of what is
//	    still for sale gets cap max(cap, min((1+HoldMu) x L, H x pi, the HoldBudgetFrac budget)), and the decisive
//	    bid is at least that much. Rival-agnostic: it reads only closed rounds' prices against our own bids.
//	    HoldByWinners: the rival that can still pay L must be one of those that won those rounds (a rival that
//	    paid L once and has less than L left cannot take the next target at L).

type contest struct {
	done      map[int64]bool           // closed rounds digested
	openAt    map[int64]map[string]tst // round -> rivals' stores and cash while it was open
	seen      map[string]bool          // rivals seen leading or winning a round
	elig      map[string]int           // rival -> closed rounds it could have bid on (free slot, min bid) while unseen
	freshWins int                      // rivals' wins made with at least TopBuyerCash of the starting cash
	big       []float64                // price / cash-before of those above TopBuyerShare
	bigBy     map[string]bool          // rivals that made such a win
	losses    []float64                // prices of rounds we bid on and lost at >= HoldRatio x our last bid
	lossBy    map[string]bool          // the rivals that won those rounds
}

func (s *Spice) contestActive() bool {
	return s.p.LiveRounds > 0 || s.p.TopBuyers > 0 || s.p.HoldLosses > 0
}

func (s *Spice) contestState() *contest {
	if s.ct == nil {
		s.ct = &contest{done: map[int64]bool{}, openAt: map[int64]map[string]tst{}, seen: map[string]bool{},
			elig: map[string]int{}, bigBy: map[string]bool{}, lossBy: map[string]bool{}}
	}
	return s.ct
}

// contestObserve is the hook at the start of each auction call (after ladderObserve): rivals' state while each
// round is open, who was seen bidding, and the closed rounds digested.
func (s *Spice) contestObserve(o *core.Obs) {
	if !s.contestActive() {
		return
	}
	c := s.contestState()
	for i := range o.Open {
		r := &o.Open[i]
		m := make(map[string]tst, len(o.Teams))
		for j := range o.Teams {
			if t := &o.Teams[j]; t.Name != o.Me {
				m[t.Name] = tst{t.Stores, t.Balance}
			}
		}
		c.openAt[r.ID] = m
		if r.Leader != "" && r.Leader != o.Me {
			c.seen[r.Leader] = true
		}
	}
	maxS := maxStores(o)
	minBid := maxInt64(o.Set.MinBid, 1)
	sb := float64(o.Set.StartingBalance)
	for i := range o.Closed {
		r := &o.Closed[i]
		if c.done[r.ID] {
			continue
		}
		c.done[r.ID] = true
		for _, n := range []string{r.Leader, r.Winner} {
			if n != "" && n != o.Me {
				c.seen[n] = true
			}
		}
		before, ok := c.openAt[r.ID]
		if !ok {
			continue // never seen open: nobody's state at the time
		}
		for n, t := range before {
			if !c.seen[n] && maxS-t.stores > 0 && t.cash >= minBid {
				c.elig[n]++
			}
		}
		name, price := r.Winner, r.PricePaid
		if price <= 0 && name != "" && name == r.Leader {
			price = r.HighBid
		}
		if name == "" || name == o.Me || price <= 0 {
			continue
		}
		if b := s.bids[r.ID]; b != nil && b.amount > 0 && float64(price) >= s.p.HoldRatio*float64(b.amount) {
			c.losses = append(c.losses, float64(price))
			c.lossBy[name] = true
		}
		if t, ok := before[name]; ok && sb > 0 && float64(t.cash) >= s.p.TopBuyerCash*sb {
			c.freshWins++
			if float64(price) > s.p.TopBuyerShare*float64(t.cash) {
				c.big = append(c.big, float64(price)/float64(t.cash))
				c.bigBy[name] = true
			}
		}
	}
}

// ---- (a) liveness ----

// dormant: the rival had a free slot and the minimum bid in cash for LiveRounds closed rounds and was never seen
// leading or winning one.
func (s *Spice) dormant(name string) bool {
	if s.p.LiveRounds <= 0 || s.ct == nil {
		return false
	}
	return !s.ct.seen[name] && s.ct.elig[name] >= s.p.LiveRounds
}

// ---- (b) one-shot top buyers ----

// topBuyerAdjust raises the ladder prices of the best stores still for sale (in place) by the chance that a rival
// holding most of its starting cash buys them at the share the room's big wins showed.
func (s *Spice) topBuyerAdjust(o *core.Obs, ix *index, v *auctionView, prices map[int64]float64) {
	if s.p.TopBuyers == 0 || s.ct == nil || len(s.ct.big) == 0 || o.Set.StartingBalance <= 0 || !v.ri.known {
		return
	}
	c := s.ct
	sb := float64(o.Set.StartingBalance)
	share := median(c.big)
	p := math.Min(1, float64(len(c.big))/float64(c.freshWins+1))
	maxS := maxStores(o)
	var cash []float64 // rivals that may still make a big win, richest first
	for i := range o.Teams {
		t := &o.Teams[i]
		if !bidder(o, t) || maxS-t.Stores <= 0 || c.bigBy[t.Name] || float64(t.Balance) < s.p.TopBuyerCash*sb {
			continue
		}
		cash = append(cash, float64(t.Balance))
	}
	if len(cash) == 0 {
		return
	}
	sortDesc(cash)
	type st struct {
		id int64
		q  float64
	}
	var sts []st
	for i := range o.Stores {
		x := &o.Stores[i]
		if x.Owner != "" || v.closed[x.ID] || v.ourStores[x.ID] {
			continue
		}
		if _, ok := prices[x.ID]; !ok {
			continue
		}
		sts = append(sts, st{x.ID, s.m.expectedCustomers(ix, x, v.closed)})
	}
	sortStoresByQ := func(a, b int) bool {
		if sts[a].q != sts[b].q {
			return sts[a].q > sts[b].q
		}
		return sts[a].id < sts[b].id
	}
	insertionSort(len(sts), sortStoresByQ, func(a, b int) { sts[a], sts[b] = sts[b], sts[a] })
	surv := binomSurvival(len(cash), p)
	for j := 0; j < len(cash) && j < len(sts); j++ {
		w := surv[j+1] // P(M >= j+1)
		bigBid := share * cash[j]
		old := prices[sts[j].id]
		if mix := w*bigBid + (1-w)*old; mix > old {
			prices[sts[j].id] = mix
			s.rep["c86_topbuyer"]++
		}
	}
}

// binomSurvival: out[j] = P(M >= j) for M ~ Binomial(n, p), j = 0..n.
func binomSurvival(n int, p float64) []float64 {
	pmf := make([]float64, n+1)
	pmf[0] = 1
	for i := 0; i < n; i++ { // add one trial
		for j := i + 1; j >= 0; j-- {
			x := pmf[j] * (1 - p)
			if j > 0 {
				x += pmf[j-1] * p
			}
			pmf[j] = x
		}
	}
	out := make([]float64, n+2)
	for j := n; j >= 0; j-- {
		out[j] = out[j+1] + pmf[j]
	}
	return out[:n+1]
}

func sortDesc(xs []float64) {
	insertionSort(len(xs), func(a, b int) bool { return xs[a] > xs[b] }, func(a, b int) { xs[a], xs[b] = xs[b], xs[a] })
}

// insertionSort: stable, for the handful of rivals and stores involved.
func insertionSort(n int, less func(a, b int) bool, swap func(a, b int)) {
	for i := 1; i < n; i++ {
		for j := i; j > 0 && less(j, j-1); j-- {
			swap(j, j-1)
		}
	}
}

// ---- (c) hold the top-2 targets ----

// holdLevel: the price level the hold defends store st at, and whether the hold applies to it now.
func (s *Spice) holdLevel(o *core.Obs, ix *index, v *auctionView, st *core.Store) (float64, bool) {
	if s.p.HoldLosses <= 0 || s.ct == nil || len(s.ct.losses) < s.p.HoldLosses || v.desperate {
		return 0, false
	}
	L := median(s.ct.losses)
	if v.ri.known {
		maxS, rich := maxStores(o), false
		for i := range o.Teams {
			t := &o.Teams[i]
			if bidder(o, t) && maxS-t.Stores > 0 && float64(t.Balance) >= L && (!s.p.HoldByWinners || s.ct.lossBy[t.Name]) {
				rich = true
				break
			}
		}
		if !rich {
			return 0, false // the rivals that paid that much are spent
		}
	}
	piNow := s.v2Pi(ix, v, st)
	better := 0
	for i := range o.Stores {
		x := &o.Stores[i]
		if x.ID == st.ID || x.Owner != "" || v.closed[x.ID] || v.ourStores[x.ID] {
			continue
		}
		if s.v2Pi(ix, v, x) > piNow {
			if better++; better >= 2 {
				return 0, false
			}
		}
	}
	return (1 + s.p.HoldMu) * L, true
}

// holdCap is the hook in bidCap after v2Cap: a held target's cap rises to the hold level, within its value over
// the horizon and the HoldBudgetFrac budget.
func (s *Spice) holdCap(o *core.Obs, ix *index, v *auctionView, st *core.Store, cap float64) float64 {
	level, ok := s.holdLevel(o, ix, v, st)
	if !ok {
		return cap
	}
	free := o.Balance - v.committed
	k := maxStores(o) - v.holding
	minBid := maxInt64(o.Set.MinBid, 1)
	budget := float64(free - v.wc*int64(v.holding+1))
	if k >= 2 {
		budget = math.Min(budget-float64(int64(k-1)*(v.wc+minBid)), s.p.HoldBudgetFrac*float64(free-int64(v.holding+k)*v.wc))
	}
	target := math.Min(level, math.Min(s.v2Horizon(o)*s.v2Pi(ix, v, st), budget))
	if target <= cap {
		return cap
	}
	s.rep["c86_hold"]++
	return target
}

// holdAmount is the hook on the decisive bid: at least the hold level (within cap) on a held target.
func (s *Spice) holdAmount(o *core.Obs, ix *index, v *auctionView, r *core.Round, cap, amount int64) int64 {
	if s.p.HoldLosses <= 0 {
		return amount
	}
	st := ix.store[r.StoreID]
	if st == nil {
		return amount
	}
	level, ok := s.holdLevel(o, ix, v, st)
	if !ok {
		return amount
	}
	want := int64(math.Ceil(level)) + 1 + int64(s.rng.Intn(19)) // never tie a copy of ourselves
	if want > cap {
		want = cap
	}
	if want > amount {
		s.rep["c86_hold_bid"]++
		return want
	}
	return amount
}
