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
	amount   int64 // our last bid
	highAt   int64 // the high bid we saw when we sent it
	floor    int64 // highest bid proven too low by BID_TOO_LOW
	sentAtMs int64 // o.NowMs when the in-flight bid was sent (RTT measurement)
	endsAtMs int64 // deadline of the round when we sent the bid
	lowHits  int   // consecutive BID_TOO_LOW refusals on this round
	pending  bool  // sent, result not seen yet
	ok       bool  // the server accepted it
	dead     bool  // the server told us this round is over for us
	early    bool  // the insurance bid was used
	retries  int   // network / rate-limit retries in a row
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
	closed       map[int64]bool // stores whose round is over
	ourStores    map[int64]bool // stores owned by us or in rounds we currently lead
	ownedInZone  map[int64]int  // zone -> count of ourStores serving it
	unknownZones bool           // some store on the map still lacks ZonesKnown
	toCome       int            // stores not on sale yet
	need         int            // slots we still want to fill (not counting rounds we lead)
	holding      int            // stores owned + rounds we lead
	committed    int64          // cash our leading bids would take
	desperate    bool
	wc           int64
	neutralCust  float64 // map-wide average expected customers per owned store
	ri           rivalInfo
	values       []float64 // marginal V of everything still for sale, descending
}

// marginalCustomers is the expected customers added to OUR team by buying st, accounting for stores we already
// own or lead in st's zones (cancels overlapping already-owned shares, discounts contested overlap for concave
// rating share, and rewards completing a 100% zone monopoly). When we own/lead 0 stores in st's zones, this is
// identical to model.expectedCustomers.
func (s *Spice) marginalCustomers(ix *index, v *auctionView, st *core.Store) float64 {
	if !st.ZonesKnown || len(st.Zones) == 0 {
		return v.neutralCust
	}
	prob := s.m.ownProb(ix.o)
	total := 0.0
	for _, zid := range st.Zones {
		z := ix.zone[zid]
		if z == nil {
			continue
		}
		ours := v.ownedInZone[zid]
		if v.ourStores[st.ID] && ours > 0 {
			ours-- // do not double-count st itself if evaluating a store already in ourStores
		}
		rivals := 0.0
		for _, sid := range z.Stores {
			if sid == st.ID || v.ourStores[sid] {
				continue
			}
			r := ix.store[sid]
			switch {
			case r == nil:
			case r.Owner != "":
				rivals++
			case v.closed[sid]: // sold to nobody: no customers
			default:
				rivals += prob
			}
		}
		if v.unknownZones {
			rivals = math.Max(rivals, s.p.AssumedZoneRivals*prob)
		}
		if ours == 0 {
			total += float64(z.Population) / (1 + rivals)
			continue
		}
		// If we skip st, a rival may buy it with probability prob; if we buy st, rivals stay at rivals.
		rivalsWithout := rivals + prob
		withoutShare := float64(ours) / (float64(ours) + rivalsWithout)
		withShare := float64(ours+1) / (float64(ours+1) + rivals)
		gain := withShare - withoutShare
		if gain <= 0 {
			continue
		}
		if rivals == 0 && !v.unknownZones {
			gain *= 1 + s.p.MonopolyBonus
		} else if rivals > 0 {
			gain *= s.p.OverlapDiscount
		}
		total += float64(z.Population) * gain
	}
	return total
}

func (s *Spice) auctionStoreValueFromCust(ix *index, cust float64, shelf int) float64 {
	t, _ := s.m.totalTicks(ix.o)
	if s.p.AuctionRefTicks > 0 && t > s.p.AuctionRefTicks {
		t = s.p.AuctionRefTicks
	}
	sell := t - 2 // nothing can be on the shelf before tick 2
	if sell < 1 {
		sell = 1
	}
	var val float64
	if s.p.AuctionShelfCap && shelf > 0 {
		val = float64(sell) * s.m.storeProfitPerTick(ix, cust, shelf) * s.p.ValueRealization // card #60 N3b
	} else {
		val = float64(sell) * cust * s.m.profitPerCustomer(ix, s.m.monopolyPrice(ix)) * s.p.ValueRealization
	}
	if s.p.AuctionRefTicks > 0 && ix.o.Set.StartingBalance > 0 && ix.o.Set.StartingBalance != 100_000 {
		// Scale the reference-tick cap proportionally if starting cash differs from 100k.
		val *= float64(ix.o.Set.StartingBalance) / 100_000.0
	}
	return val
}

func (s *Spice) auctionStoreValue(ix *index, v *auctionView, st *core.Store) float64 {
	return s.auctionStoreValueFromCust(ix, s.marginalCustomers(ix, v, st), st.Shelf)
}

func (s *Spice) auctionView(o *core.Obs, ix *index) auctionView {
	v := auctionView{
		closed:      map[int64]bool{},
		ourStores:   map[int64]bool{},
		ownedInZone: map[int64]int{},
		ri:          rivals(o),
		wc:          s.m.workingCapital(ix),
		neutralCust: s.m.neutralCustomers(ix),
	}
	for _, r := range o.Closed {
		v.closed[r.StoreID] = true
	}
	addOurStore := func(sid int64) {
		if v.ourStores[sid] {
			return
		}
		v.ourStores[sid] = true
		if st := ix.store[sid]; st != nil && st.ZonesKnown {
			for _, zid := range st.Zones {
				v.ownedInZone[zid]++
			}
		}
	}
	for _, sid := range ix.owned {
		addOurStore(sid)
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
			addOurStore(r.StoreID)
		}
	}
	for i := range o.Stores {
		if !o.Stores[i].ZonesKnown {
			v.unknownZones = true
			break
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
		v.values = append(v.values, s.auctionStoreValue(ix, &v, st))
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
	switch {
	case v.desperate:
		// Survival: everything except the first contracts (and at least half the cash if that leaves nothing).
		cap = math.Max(float64(free-v.wc), float64(free)/2)
	case s.p.AuctionOptV2:
		// Card #60 N3: opportunity-cost cap; replaces Alpha/Greed/BargainFactor/CollapseFactor and rule 3.
		cap = s.v2Cap(o, ix, v, r, st)
		if v.holding == 0 && chancesLeft(o, v) <= s.p.DNQSafetyRounds+2 {
			// The end of the sale with no store: never below main's cap (with rule 3), never skip the round.
			cap = math.Max(cap, s.guardCap(o, ix, v, r, st, s.legacyCap(o, ix, v, st, free)))
			if base := effectiveBase(o, r, s.bids[r.ID]); base <= free-v.wc {
				cap = math.Max(cap, float64(base))
			}
		}
	default:
		cap = s.guardCap(o, ix, v, r, st, s.legacyCap(o, ix, v, st, free)) // card #49 rule 3
	}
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

// legacyCap is main's cap (before rule 3 and the cash limits): Alpha x V, bargains and collapse discounted,
// within the budget that keeps working capital and the first store's share.
func (s *Spice) legacyCap(o *core.Obs, ix *index, v *auctionView, st *core.Store, free int64) float64 {
	mc := s.marginalCustomers(ix, v, st)
	val := s.auctionStoreValueFromCust(ix, mc, st.Shelf)
	// T-invariant cap (uses min(T, AuctionRefTicks)): binds on V(T) in short games and preserves
	// store-quality discrimination when T is large (e.g. --ticks 500).
	cap := s.p.Alpha * val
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
	return math.Min(cap, budget)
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

// effectiveSnipeLead returns how many ms before deadline to fire the decisive bid, adapting to measured
// one-way RTT only when network latency threatens the deadline, and widening after N consecutive
// ROUND_EXPIRED misses (never widening on BID_TOO_LOW, which arrived on time).
func (s *Spice) effectiveSnipeLead(o *core.Obs, cool int64) int64 {
	if s.p.HiddenWindowSnipe {
		return s.hiddenSnipeLead(o)
	}
	lead := s.p.SnipeLeadMs
	if s.rttMs > 0 && s.p.SnipeRTTMult > 0 {
		// One-way latency is ~0.5 * RTT; only widen past SnipeLeadMs when one-way latency + safety
		// margin exceeds our base lead (avoids exposing normal-RTT snipes to the 250ms poll).
		rttLead := int64(math.Round(0.5*s.rttMs*s.p.SnipeRTTMult)) + 150
		if rttLead > lead {
			lead = rttLead
		}
	}
	if s.p.SnipeFailsafeN > 0 && s.snipeMisses >= s.p.SnipeFailsafeN {
		steps := int64(s.snipeMisses - s.p.SnipeFailsafeN + 1)
		lead += steps * 150
	}
	maxLead := int64(2500)
	if o.Set.RoundSeconds > 0 {
		if half := int64(o.Set.RoundSeconds) * 500; half < maxLead {
			maxLead = half
		}
	}
	if lead > maxLead {
		lead = maxLead
	}
	if lead < s.p.SnipeLeadMs && s.p.SnipeLeadMs <= maxLead {
		lead = s.p.SnipeLeadMs
	}
	return lead
}

// hiddenSnipeLead (card #60, N2): the lead that makes the server accept the decisive bid about HiddenTargetMs
// before the deadline: after the last broadcast poll (~250 ms before it), so no rival sees our bid in time to
// answer it, and well before the deadline. One-way latency = RTT/2 once a bid result measured it, else a prior
// (60 ms, 25 ms in 2-3 s arena rounds). Genuine ROUND_EXPIRED misses still widen it (SnipeFailsafeN).
func (s *Spice) hiddenSnipeLead(o *core.Obs) int64 {
	oneWay := 60.0
	if o.Set.RoundSeconds > 0 && o.Set.RoundSeconds <= 3 {
		oneWay = 25
	}
	if s.rttMs > 0 {
		oneWay = 0.5 * s.rttMs
	}
	lead := int64(math.Round(oneWay*s.p.SnipeRTTMult)) + s.p.HiddenTargetMs
	if s.p.SnipeFailsafeN > 0 && s.snipeMisses >= s.p.SnipeFailsafeN {
		lead += int64(s.snipeMisses-s.p.SnipeFailsafeN+1) * 150
	}
	maxLead := int64(2500)
	if o.Set.RoundSeconds > 0 {
		if half := int64(o.Set.RoundSeconds) * 500; half < maxLead {
			maxLead = half
		}
	}
	if lead > maxLead {
		lead = maxLead
	}
	if lead < 120 {
		lead = 120
	}
	return lead
}

// effectiveBase is the smallest bid that can still beat both the broadcast high bid and any
// BID_TOO_LOW floor we already observed on this round.
func effectiveBase(o *core.Obs, r *core.Round, b *bidState) int64 {
	base := minValidBid(o, r)
	if b != nil && b.floor+1 > base {
		base = b.floor + 1
	}
	return base
}

// auction returns the bids to send now and when to be called again. The wake-up time is returned on every
// call: the driver keeps only the latest one.
func (s *Spice) auction(o *core.Obs, ix *index) (acts []core.Action, wake int64) {
	if len(o.Open) == 0 || len(o.Stores) == 0 {
		return nil, 0
	}
	v := s.auctionView(o, ix)
	if s.p.DrainBids {
		s.drainObserve(o) // card #79
	}
	s.guardObserve(o, ix, &v) // card #49 rule 3
	if s.p.AuctionOptV2 {
		s.v2Observe(o, ix, &v) // card #60
	}
	if v.holding >= maxStores(o) {
		return nil, 0
	}
	now, cool := o.NowMs, cooldownMs(o)
	lead := s.effectiveSnipeLead(o, cool)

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
			val = s.auctionStoreValue(ix, &v, st)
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
		if c.cap < effectiveBase(o, &c.r, s.bids[c.r.ID]) || s.guardVeto(o, &plan, &c.r, c.val) { // card #49 rule 2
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
	lastStore := v.toCome+len(o.Open)-1 <= 0
	sent := false
	if s.p.DrainBids { // card #79: an early floor on a store a visible bidder will win
		a, w, ok := s.drainAct(o, ix, &v, now, cool)
		setWake(w)
		if ok {
			acts, sent = append(acts, a), true
		}
	}
	for i, c := range cands {
		r, b := c.r, s.bid(c.r.ID)
		if b.pending {
			continue // wait for the result: never stack bids on one round
		}
		base := effectiveBase(o, &r, b)
		if base > c.cap {
			continue
		}
		// One bid per cooldown for the whole team: with several rounds open, the best store bids last
		// (closest to the deadline), the others one cooldown earlier each.
		fire := r.EndsAtMs - lead - int64(i)*(cool+50)
		var late bool
		if v.desperate {
			// Survival: never lead early at half-cap (sniper trap). On the final store or once any rival
			// has bid, claim immediately at full cap; otherwise wait for a retry-safe desperate window.
			if lastStore || r.HighBid > 0 || b.lowHits > 0 || r.EndsAtMs == 0 {
				late = true
			} else {
				fireDesp := r.EndsAtMs - maxInt64(lead, cool+600) - int64(i)*(cool+50)
				if now >= fireDesp {
					late = true
				} else {
					setWake(fireDesp)
					continue
				}
			}
		} else {
			late = r.EndsAtMs == 0 || now >= fire || b.lowHits > 0
		}
		early := !late && s.p.EarlyBidFrac > 0 && !b.early
		safe := !late && !early && s.guardFailsafe(o, &v, &r) // card #49 rule 1 failsafe
		if !late && !early && !safe {
			setWake(fire)
			continue
		}
		if sent || now < s.nextBidMs {
			setWake(maxInt64(s.nextBidMs, now+1))
			continue
		}
		shade := s.p.SnipeShade
		if b.lowHits == 1 && shade < 0.8 {
			shade = 0.8 // aggressive recovery after BID_TOO_LOW without waiting for a broadcast
		}
		amount := base + int64(math.Round(shade*float64(c.cap-base)))
		switch {
		case v.ri.known && v.ri.slots == 0:
			amount = base // nobody else can buy
		case safe:
			amount = base // card #49 rule 1 failsafe: the minimum, at once
		case early:
			amount = maxInt64(base, int64(s.p.EarlyBidFrac*float64(c.cap)))
		case v.desperate:
			amount = c.cap // never leave room between our desperate bid and our cap for a late sniper
		case b.lowHits >= 2:
			amount = c.cap // final recovery shot after repeated BID_TOO_LOW
		case s.p.AuctionOptV2:
			amount = s.v2Amount(o, ix, &v, &r, b, base, c.cap, amount) // card #60 N4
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
		b.amount, b.highAt, b.sentAtMs, b.endsAtMs = amount, r.HighBid, now, r.EndsAtMs
		b.pending, b.ok = true, false
		if early {
			b.early = true
			setWake(fire)
		}
		if safe {
			setWake(fire) // outbid later: the normal snipe still comes
		}
		if s.p.SnipeFailsafeN > 0 && s.snipeMisses >= s.p.SnipeFailsafeN {
			s.rep["snipe_failsafe"]++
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
	if s.p.DrainBids {
		defer s.drainResult(r) // card #79
	}
	b := s.bid(r.Action.Round)
	b.pending = false
	if b.sentAtMs > 0 && o.NowMs >= b.sentAtMs {
		rtt := float64(o.NowMs - b.sentAtMs)
		if rtt <= 2000 {
			if s.rttMs == 0 {
				s.rttMs = rtt
			} else {
				s.rttMs = 0.7*s.rttMs + 0.3*rtt
			}
			s.rep["bid_rtt_ms"] = s.rttMs
		}
	}
	if r.OK {
		b.ok, b.retries, b.lowHits = true, 0, 0
		s.snipeMisses = 0
		return
	}
	b.ok = false
	s.rep["bids_refused"]++
	switch r.Code {
	case "BID_TOO_LOW":
		// Do not freeze waiting for a broadcast: we already know the true high bid is >= b.amount.
		// Note: BID_TOO_LOW arrived before deadline, so it does NOT increment snipeMisses.
		if b.amount > b.floor {
			b.floor = b.amount
		}
		b.lowHits++
		if b.lowHits >= 3 {
			b.dead = true
		}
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
		s.snipeMisses = 0
	case "ROUND_EXPIRED", "NO_OPEN_ROUND", "ROUND_CLOSED":
		b.dead = true
		s.snipeMisses++
		s.rep["snipe_expired"]++
	default: // STORE_LIMIT_REACHED, INSUFFICIENT_FUNDS, WRONG_PHASE, ...
		b.dead = true
	}
}

func maxInt64(a, b int64) int64 {
	if a > b {
		return a
	}
	return b
}
