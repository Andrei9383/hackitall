package spice

import (
	"math"
	"sort"

	"hackitall/bot/internal/core"
)

// Auction policy (team/strategy.md 4.2): value every store, cap the bid by value and by cash, use the rivals'
// public cash and free slots, bid late on the server clock, never end without a store.

// bidState is what we remember about our bidding in one round.
type bidState struct {
	amount  int64 // our last bid
	highAt  int64 // the high bid we saw when we sent it
	pending bool  // sent, result not seen yet
	ok      bool  // the server accepted it
	dead    bool  // the server told us this round is over for us
	early   bool  // the insurance bid was used
	fresh   bool  // refused: wait for a broadcast with a different high bid before bidding again
	retries int   // network / rate-limit retries in a row
}

func (s *Spice) bid(id int64) *bidState {
	b := s.bids[id]
	if b == nil {
		b = &bidState{}
		s.bids[id] = b
	}
	return b
}

// believedLeading: our accepted bid has not been beaten as far as the last broadcast shows.
func believedLeading(o *core.Obs, r *core.Round, b *bidState) bool {
	if r.Leader == o.Me && o.Me != "" {
		return true
	}
	if b == nil || !(b.ok || b.pending) {
		return false
	}
	return r.HighBid < b.amount || (r.HighBid == b.amount && r.Leader == "")
}

type rivalInfo struct {
	known   bool  // the public standings are available
	slots   int   // free store slots of all rivals
	maxCash int64 // the richest rival that can still buy
}

func rivals(o *core.Obs) rivalInfo {
	var ri rivalInfo
	maxS := maxStores(o)
	anyCash := false
	for _, t := range o.Teams {
		if t.Name == o.Me {
			continue
		}
		ri.known = true
		if free := maxS - t.Stores; free > 0 {
			ri.slots += free
			if t.Balance > ri.maxCash {
				ri.maxCash = t.Balance
			}
		}
		if t.Balance > 0 {
			anyCash = true
		}
	}
	if !anyCash {
		ri.known = false // balances not delivered: do not conclude that nobody can bid
	}
	return ri
}

// auctionView is the state of the sale shared by every round's decision in one call.
type auctionView struct {
	closed    map[int64]bool // stores whose round is over
	toCome    int            // stores not on sale yet
	need      int            // slots we still want to fill (not counting rounds we lead)
	holding   int            // stores owned + rounds we lead
	committed int64          // cash our leading bids would take
	desperate bool
	wc        int64
	ri        rivalInfo
	values    []float64 // V of everything still for sale, descending
}

func (s *Spice) auctionView(o *core.Obs, ix *index) auctionView {
	v := auctionView{closed: map[int64]bool{}, ri: rivals(o), wc: s.m.workingCapital(ix)}
	for _, r := range o.Closed {
		v.closed[r.StoreID] = true
	}
	open := map[int64]bool{}
	leading := 0
	for i := range o.Open {
		r := &o.Open[i]
		open[r.StoreID] = true
		if b := s.bids[r.ID]; believedLeading(o, r, b) {
			leading++
			amt := r.HighBid
			if b != nil && b.amount > amt {
				amt = b.amount
			}
			v.committed += amt
		}
	}
	for i := range o.Stores {
		st := &o.Stores[i]
		if st.Owner != "" || v.closed[st.ID] {
			continue
		}
		if !open[st.ID] {
			v.toCome++
		}
		v.values = append(v.values, s.m.storeValue(ix, st, v.closed))
	}
	sort.Sort(sort.Reverse(sort.Float64Slice(v.values)))
	v.holding = len(ix.owned) + leading
	v.need = maxStores(o) - len(ix.owned)
	// Chances left besides the round at hand: stores to come plus the other rounds open now.
	v.desperate = v.holding == 0 && v.toCome+len(o.Open)-1 <= s.p.DNQSafetyRounds
	v.desperate = s.guardDesperate(o, &v) // card #49 rule 1
	return v
}

// bidCap is the most we would pay for the store of round r right now.
func (s *Spice) bidCap(o *core.Obs, ix *index, v *auctionView, r *core.Round) int64 {
	st := ix.store[r.StoreID]
	if st == nil {
		return 0
	}
	free := o.Balance - v.committed
	var cap float64
	if v.desperate {
		// Survival: everything except the first contracts (and at least half the cash if that leaves nothing).
		cap = math.Max(float64(free-v.wc), float64(free)/2)
	} else {
		val := s.m.storeValue(ix, st, v.closed)
		cap = s.p.Alpha * val
		// Wanted = among the best of what is still for sale, more easily as chances run out.
		if n := len(v.values); n > 0 {
			top := int(math.Ceil(float64(v.need) * s.p.Greed))
			if top < 1 {
				top = 1
			}
			if top < n && val < v.values[top-1] {
				cap *= s.p.BargainFactor
			}
		}
		// More stores to come than every house can still take: later rounds will be cheap.
		if v.ri.known && v.toCome >= v.ri.slots+v.need-v.holding+len(ix.owned) {
			cap *= s.p.CollapseFactor
		}
		budget := float64(free - v.wc*int64(v.holding+1))
		if v.holding == 0 && v.need >= 2 {
			budget = s.p.FirstStoreBudgetFrac * float64(free-2*v.wc)
		}
		cap = math.Min(cap, budget)
	}
	cap = s.guardCap(o, ix, v, r, st, cap) // card #49 rule 3
	if v.ri.known {
		// Nobody can bid more than its cash: one credit above the richest rival with a free slot always wins.
		cap = math.Min(cap, float64(v.ri.maxCash+1))
		if v.ri.slots == 0 {
			cap = math.Min(cap, float64(minValidBid(o, r)))
		}
	}
	if o.Set.MaxBid > 0 {
		cap = math.Min(cap, float64(o.Set.MaxBid))
	}
	cap = math.Min(cap, float64(free))
	if cap < 0 {
		return 0
	}
	return int64(cap)
}

func minValidBid(o *core.Obs, r *core.Round) int64 {
	b := r.HighBid + 1
	if o.Set.MinBid > b {
		b = o.Set.MinBid
	}
	if b < 1 {
		b = 1
	}
	return b
}

func cooldownMs(o *core.Obs) int64 {
	if o.Set.BidCooldownMs > 0 {
		return o.Set.BidCooldownMs
	}
	return 500
}

// auction returns the bids to send now and when to be called again. The wake-up time is returned on every
// call: the driver keeps only the latest one.
func (s *Spice) auction(o *core.Obs, ix *index) (acts []core.Action, wake int64) {
	if len(o.Open) == 0 || len(o.Stores) == 0 {
		return nil, 0
	}
	v := s.auctionView(o, ix)
	s.guardObserve(o, ix, &v) // card #49 rule 3
	if v.holding >= maxStores(o) {
		return nil, 0
	}
	now, cool := o.NowMs, cooldownMs(o)

	// Candidate rounds, best store first. Obs slices are read-only: sort a copy.
	type cand struct {
		r   core.Round
		cap int64
		val float64
	}
	var open []cand
	for _, r := range o.Open {
		b := s.bids[r.ID]
		if (b != nil && b.dead) || believedLeading(o, &r, b) {
			continue
		}
		if r.EndsAtMs > 0 && now >= r.EndsAtMs {
			continue
		}
		val := 0.0
		if st := ix.store[r.StoreID]; st != nil {
			val = s.m.storeValue(ix, st, v.closed)
		}
		open = append(open, cand{r: r, val: val})
	}
	sort.SliceStable(open, func(a, b int) bool {
		if open[a].val != open[b].val {
			return open[a].val > open[b].val
		}
		return open[a].r.ID < open[b].r.ID
	})
	// Targets: as many rounds as we have free slots, the best stores first. Each cap is computed as if the
	// better targets were won at their caps, so the set is affordable in any closing order and a cap does
	// not depend on which bid happens to be sent first.
	var cands []cand
	plan := v
	for _, c := range open {
		if plan.holding >= maxStores(o) {
			break
		}
		c.cap = s.bidCap(o, ix, &plan, &c.r)
		if c.cap < minValidBid(o, &c.r) || s.guardVeto(o, &plan, &c.r, c.val) { // card #49 rule 2
			continue
		}
		cands = append(cands, c)
		plan.committed += c.cap
		plan.holding++
		plan.desperate = false
	}

	setWake := func(t int64) {
		if t > now && (wake == 0 || t < wake) {
			wake = t
		}
	}
	sent := false
	for i, c := range cands {
		r, b := c.r, s.bid(c.r.ID)
		if b.pending {
			continue // wait for the result: never stack bids on one round
		}
		// One bid per cooldown for the whole team: with several rounds open, the best store bids last
		// (closest to the deadline), the others one cooldown earlier each.
		fire := r.EndsAtMs - s.p.SnipeLeadMs - int64(i)*(cool+50)
		late := v.desperate || r.EndsAtMs == 0 || now >= fire
		early := !late && s.p.EarlyBidFrac > 0 && !b.early
		safe := !late && !early && s.guardFailsafe(o, &v, &r) // card #49 rule 1 failsafe
		if !late && !early && !safe {
			setWake(fire)
			continue
		}
		// After a refusal or after being outbid, bid again only on fresh information.
		if b.fresh {
			if r.HighBid == b.highAt {
				if !late {
					setWake(fire)
				}
				continue
			}
			b.fresh = false
		}
		if sent || now < s.nextBidMs {
			setWake(maxInt64(s.nextBidMs, now+1))
			continue
		}
		base := minValidBid(o, &r)
		amount := base + int64(math.Round(s.p.SnipeShade*float64(c.cap-base)))
		switch {
		case safe:
			amount = base
		case early:
			amount = maxInt64(base, int64(s.p.EarlyBidFrac*float64(c.cap)))
		case v.desperate && b.amount > 0:
			amount = c.cap // outbid with our back to the wall: everything
		case v.ri.known && v.ri.slots == 0:
			amount = base // nobody else can buy
		default:
			amount = s.guardAmount(o, ix, &v, &r, c.cap, amount) // card #49 rule 3
		}
		if amount > c.cap {
			amount = c.cap
		}
		if amount < base {
			continue
		}
		acts = append(acts, core.Action{Kind: core.Bid, Round: r.ID, Amount: amount, Tag: "bid"})
		b.amount, b.highAt, b.pending, b.ok = amount, r.HighBid, true, false
		if early {
			b.early = true
			setWake(fire)
		}
		if safe {
			setWake(fire) // outbid later: the normal snipe still comes
		}
		s.nextBidMs = now + cool
		s.rep["bids"]++
		sent = true
		v.committed += amount
		v.holding++
		if v.holding >= maxStores(o) {
			break
		}
	}
	return acts, wake
}

// bidResult digests the server's answer to one of our bids.
func (s *Spice) bidResult(o *core.Obs, r core.Result) {
	b := s.bid(r.Action.Round)
	b.pending = false
	if r.OK {
		b.ok, b.retries = true, 0
		return
	}
	b.ok = false
	s.rep["bids_refused"]++
	switch r.Code {
	case "BID_TOO_LOW":
		b.fresh = true // someone is above us: wait for a broadcast with the new high bid
	case "RATE_LIMITED", "BID_RATE_LIMITED":
		wait := r.RetryMs
		if wait <= 0 {
			wait = cooldownMs(o)
		}
		s.nextBidMs = maxInt64(s.nextBidMs, o.NowMs+wait)
		b.retries++
		if b.retries > 3 {
			b.dead = true
		}
	case "NETWORK":
		b.retries++
		if b.retries > 2 {
			b.dead = true
		}
	case "ALREADY_LEADING":
		b.ok = true
	default: // ROUND_EXPIRED, NO_OPEN_ROUND, STORE_LIMIT_REACHED, INSUFFICIENT_FUNDS, WRONG_PHASE, ...
		b.dead = true
	}
}

func maxInt64(a, b int64) int64 {
	if a > b {
		return a
	}
	return b
}
