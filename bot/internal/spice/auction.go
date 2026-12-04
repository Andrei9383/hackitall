package spice

import (
	"math"
	"sort"

	"hackitall/bot/internal/core"
)

// Auction policy (card #19). Valuation, the price path and the stopping rule are in auction_value.go; this
// file turns the cap into bids:
//   - which rounds to bid on (the best stores first, never more than the free slots, never over-committed);
//   - the amount: the bid that maximizes P(win) x (cap - bid) against the competing bids of the last rounds
//     (fixed shading, SnipeShade / RecoveryShade, until enough rounds closed);
//   - the timing, robust to latency and to short rounds: the first bid at EndsAt - lead - one bid gap, so that
//     if it is refused a recovery bid still fits before EndsAt - lead; lead follows our measured round trip,
//     is at most half the round, and widens for the rest of the game after a bid arrived too late;
//   - never DNQ: holding nothing, the DP's DNQ penalty raises the cap as chances run out; "urgent" (chances
//     barely cover the rivals that need a store) bids the cap; "desperate" bids everything at the opening.

// bidState is what we remember about our bidding in one round.
type bidState struct {
	amount  int64 // our last bid
	pending bool  // sent, result not seen yet
	ok      bool  // the server accepted our last bid
	dead    bool  // the server told us this round is over for us
	refused int64 // the highest amount refused as too low: the high bid is at least this
	sentAt  int64 // NowMs when the pending bid was sent (round-trip estimate)
	bids    int   // bids sent in this round
	retries int   // network / rate-limit retries in a row
	counted bool  // the closed round was counted as a win or a loss

	cap             int64 // decision at the last bid (report)
	theta, cus, val float64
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
	known      bool  // the public standings are available
	slots      int   // free store slots of all rivals
	cashSlots  int   // free store slots of ACTIVE rivals that can still pay the minimum bid (live demand)
	maxCash    int64 // the richest rival that can still buy (active or not: an idle house may still wake up)
	contenders int   // active rivals with no store and at least our cash: each must buy one and can match us
}

// rivals reads the public standings. active(name) tells whether a rival has shown it bids (see markActive).
func rivals(o *core.Obs, active func(string) bool) rivalInfo {
	var ri rivalInfo
	maxS := maxStores(o)
	minBid := max(1, o.Set.MinBid)
	anyCash := false
	for _, t := range o.Teams {
		if t.Name == o.Me {
			continue
		}
		ri.known = true
		act := active == nil || active(t.Name)
		if free := maxS - t.Stores; free > 0 {
			ri.slots += free
			if t.Balance >= minBid && act {
				ri.cashSlots += free
			}
			if t.Stores == 0 && t.Balance >= o.Balance && act {
				ri.contenders++
			}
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
	ours      map[int64]bool // stores we own or lead
	toCome    int            // stores not on sale yet
	held      int            // stores owned + rounds we lead
	committed int64          // cash our leading bids would take
	desperate bool           // all-in at once: no store and (almost) no chance left
	urgent    bool           // no store and the chances left barely cover the rivals that need one: bid the cap
	wc        int64          // working capital per store
	ri        rivalInfo
	pp        pricePath
	st        stopping
	sigma     float64   // live scarcity: active rival slots with cash / stores left
	rivalBids []float64 // highest competing bids of the last rounds we did not win, for an average store
}

func (s *Spice) auctionView(o *core.Obs, ix *index) auctionView {
	s.markActive(o)
	v := auctionView{closed: map[int64]bool{}, ours: map[int64]bool{}, ri: rivals(o, s.isActive(o)),
		wc: s.m.workingCapital(ix)}
	for _, r := range o.Closed {
		v.closed[r.StoreID] = true
	}
	for _, id := range ix.owned {
		v.ours[id] = true
	}
	open := map[int64]bool{}
	leading := 0
	for i := range o.Open {
		r := &o.Open[i]
		open[r.StoreID] = true
		if b := s.bids[r.ID]; believedLeading(o, r, b) {
			leading++
			v.ours[r.StoreID] = true
			amt := r.HighBid
			if b != nil && b.amount > amt {
				amt = b.amount
			}
			v.committed += amt
		}
	}
	allKnown := true
	var future []*core.Store
	for i := range o.Stores {
		st := &o.Stores[i]
		if !st.ZonesKnown {
			allKnown = false
		}
		if st.Owner == "" && !v.closed[st.ID] && !open[st.ID] {
			v.toCome++
			future = append(future, st)
		}
	}
	v.held = len(ix.owned) + leading

	// Chances besides the round at hand: stores to come plus the other rounds open now.
	chances := v.toCome + max(0, len(o.Open)-1)

	// Never DNQ. Active rivals with no store and at least our cash (contenders) must each buy one and can match
	// any bid of ours. Urgent: the chances left barely cover them plus a safety margin: bid our cap (the DP's
	// DNQ penalty already raised it) instead of the room price. Desperate: fewer chances than the margin or
	// than the contenders: everything we can afford, at once.
	v.urgent = v.held == 0 && chances <= s.p.DNQSafetyRounds+v.ri.contenders
	v.desperate = v.held == 0 && (chances <= s.p.DNQSafetyRounds || chances < v.ri.contenders)

	// The stopping problem: values of the stores to come, the price path, the chance to win an attempt.
	if allKnown {
		for _, st := range future {
			val, _ := s.m.valueOf(ix, st, v.closed, v.ours)
			v.st.vals = append(v.st.vals, val)
		}
	} else {
		// Unseen stores look like the ones seen so far (any owner): an empirical distribution of V.
		for i := range o.Stores {
			if st := &o.Stores[i]; st.ZonesKnown && len(st.Zones) > 0 && !v.ours[st.ID] {
				val, _ := s.m.valueOf(ix, st, v.closed, v.ours)
				v.st.vals = append(v.st.vals, val)
			}
		}
		neutral := float64(max(1, s.m.valueTicks(o)-2)) * s.m.neutralCustomers(ix) *
			s.m.profitPerCustomer(ix, s.m.monopolyPrice(ix)) * s.p.ValueRealization
		for len(v.st.vals) < 3 {
			v.st.vals = append(v.st.vals, neutral)
		}
	}
	vbar := median(v.st.vals)
	value := func(id int64) float64 {
		if st := ix.store[id]; st != nil && st.ZonesKnown && len(st.Zones) > 0 {
			val, _ := s.m.valueOf(ix, st, v.closed, v.ours)
			return val
		}
		return 0
	}
	v.pp = s.roomPrices(o, v.ri, vbar, value)
	v.st.qual = make([]float64, len(v.st.vals))
	for k, x := range v.st.vals {
		v.st.qual[k] = v.pp.qual(x)
	}
	v.st.bound = v.pp.bound
	s.futurePath(o, &v, chances)
	v.rivalBids = competingBids(o, v.pp, value)
	v.st.penalty = s.p.DNQPenalty * startingBalance(o)
	return v
}

// futurePath fills the DP's stage prices and win chances from the LIVE scarcity of the room, not from the round
// index: sigma = free slots of active rivals with cash / stores left. Each future sale fills min(1, sigma) of
// a rival slot. While sigma < 1 the room's learned trend applies (selective patience pays, a collapse is
// credible); when sigma >= 1 stores run out before the demand does: no decay, and the price rises with
// (sigma_j / sigma_0)^PriceScarcityElasticity, at most x ScarcityRiseCap (the DNQ war of the last rounds).
func (s *Spice) futurePath(o *core.Obs, v *auctionView, chances int) {
	m := max(1, maxStores(o)-v.held)
	v.st.prices = make([]float64, chances+1)
	v.st.ws = make([]float64, chances+1)
	base := s.p.WinProbBase * math.Pow(s.p.LossDecay, float64(s.losses))
	minP := math.Max(1, float64(o.Set.MinBid))
	slots, left := float64(v.ri.cashSlots), float64(chances+1)
	if !v.ri.known {
		slots = left // no standings: assume a balanced room
	}
	sigma0 := slots / left
	trend := 1.0
	for j := 1; j <= chances; j++ {
		slots = math.Max(0, slots-math.Min(1, slots/left))
		left--
		sigma := slots / math.Max(1, left)
		if sigma < 1 {
			trend *= v.pp.delta
		}
		p := minP
		if sigma0 > 0 {
			// Rivals bid by their values, not their whole cash: the war of the last rounds lifts the price
			// level by ScarcityRiseCap at most.
			rise := math.Min(s.p.ScarcityRiseCap, math.Pow(sigma/sigma0, s.p.PriceScarcityElasticity))
			p = math.Max(minP, v.pp.recent*trend*rise)
		}
		v.st.prices[j] = p
		v.st.ws[j] = math.Min(1, math.Max(0.05, base*math.Min(1, left/math.Max(1, slots+float64(m)))))
	}
	v.sigma = sigma0
}

// markActive remembers every rival that showed it bids: it led or won a round, or holds a store.
func (s *Spice) markActive(o *core.Obs) {
	if s.active == nil {
		s.active = map[string]bool{}
	}
	for _, r := range o.Closed {
		if r.Winner != "" {
			s.active[r.Winner] = true
		}
		if r.Leader != "" {
			s.active[r.Leader] = true
		}
	}
	for _, r := range o.Open {
		if r.Leader != "" {
			s.active[r.Leader] = true
		}
	}
	for _, t := range o.Teams {
		if t.Stores > 0 {
			s.active[t.Name] = true
		}
	}
}

// isActive: a rival counts as demand unless it has neither led nor won anything once InactiveAfterFrac of the
// stores were auctioned (an absent or idle house keeps its cash forever and must not be read as demand).
func (s *Spice) isActive(o *core.Obs) func(string) bool {
	early := float64(len(o.Closed)) < s.p.InactiveAfterFrac*float64(len(o.Stores))
	return func(name string) bool { return early || s.active[name] }
}

// decide is the bid cap for the store of round r given the view (which may include planned wins).
func (s *Spice) decide(o *core.Obs, ix *index, v *auctionView, r *core.Round) decision {
	st := ix.store[r.StoreID]
	if st == nil {
		return decision{}
	}
	var d decision
	d.val, d.cust = s.m.valueOf(ix, st, v.closed, v.ours)
	free := o.Balance - v.committed
	lo := minValidBid(o, r)
	m := maxStores(o) - v.held
	if m <= 0 {
		return d
	}
	var cap float64
	if v.desperate {
		// Survival: everything except the first contracts of one store.
		cap = float64(free - v.wc)
	} else {
		hi := free - v.wc*int64(v.held+1)
		spend := float64(free - v.wc*int64(v.held+m))
		var c int64
		c, d.theta = v.st.decide(d.val, lo, hi, v.held, m, spend)
		cap = float64(c)
	}
	if v.ri.known {
		// Nobody can bid more than its cash: one credit above the richest rival with a free slot always wins.
		cap = math.Min(cap, float64(v.ri.maxCash+1))
		if v.ri.slots == 0 {
			cap = math.Min(cap, float64(lo))
		}
	}
	if o.Set.MaxBid > 0 {
		cap = math.Min(cap, float64(o.Set.MaxBid))
	}
	cap = math.Min(cap, float64(free))
	if cap > 0 {
		d.cap = int64(cap)
	}
	return d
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

// timing of the bids, from the measured round trip.
type timing struct {
	lead    int64 // the last bid goes at EndsAt − lead
	gap     int64 // time between two bids of ours: cooldown or round trip, plus a margin
	oneWay  int64 // a bid sent later than EndsAt − oneWay cannot arrive in time
	cooldwn int64
}

func (s *Spice) timing(o *core.Obs) timing {
	cool := cooldownMs(o)
	rtt := s.rttMs
	lead := max(s.p.SnipeLeadMs, int64(s.p.LeadRTTMult*float64(rtt))+s.p.LeadMarginMs) + s.extraLeadMs
	gap := max(cool, rtt) + s.p.LeadMarginMs
	oneWay := rtt / 2
	if rtt <= 0 {
		oneWay = s.p.SnipeLeadMs / 4
	}
	// Short rounds: the last bid never waits for the second half of the round (it must still arrive; the
	// first bid then goes at the opening). Every constant here scales with the round, none assumes 10 s.
	if o.Set.RoundSeconds > 0 {
		half := int64(o.Set.RoundSeconds) * 500
		lead = max(min(lead, half), oneWay+s.p.LeadMarginMs)
	}
	return timing{lead: lead, gap: gap, oneWay: max(1, oneWay), cooldwn: cool}
}

// auction returns the bids to send now and when to be called again. The wake-up time is returned on every
// call: the driver keeps only the latest one.
func (s *Spice) auction(o *core.Obs, ix *index) (acts []core.Action, wake int64) {
	if len(o.Stores) == 0 {
		return nil, 0
	}
	s.countClosed(o)
	if len(o.Open) == 0 {
		return nil, 0
	}
	v := s.auctionView(o, ix)
	if v.held >= maxStores(o) {
		return nil, 0
	}
	now, tm := o.NowMs, s.timing(o)

	// Candidate rounds, best store first. Obs slices are read-only: sort a copy.
	type cand struct {
		r core.Round
		d decision
	}
	var open []cand
	for _, r := range o.Open {
		b := s.bids[r.ID]
		if (b != nil && b.dead) || believedLeading(o, &r, b) {
			continue
		}
		if r.EndsAtMs > 0 && now >= r.EndsAtMs-tm.oneWay {
			continue
		}
		val := 0.0
		if st := ix.store[r.StoreID]; st != nil {
			val, _ = s.m.valueOf(ix, st, v.closed, v.ours)
		}
		open = append(open, cand{r: r, d: decision{val: val}})
	}
	sort.SliceStable(open, func(a, b int) bool {
		if open[a].d.val != open[b].d.val {
			return open[a].d.val > open[b].d.val
		}
		return open[a].r.ID < open[b].r.ID
	})
	// Targets: as many rounds as we have free slots, the best stores first. Each cap is computed as if the
	// better targets were won at their caps, so the set is affordable in any closing order.
	var cands []cand
	plan := v
	plan.ours = map[int64]bool{}
	for k, x := range v.ours {
		plan.ours[k] = x
	}
	for _, c := range open {
		if plan.held >= maxStores(o) {
			break
		}
		c.d = s.decide(o, ix, &plan, &c.r)
		if c.d.cap < minValidBid(o, &c.r) {
			continue
		}
		cands = append(cands, c)
		plan.committed += c.d.cap
		plan.held++
		plan.ours[c.r.StoreID] = true
		plan.desperate, plan.urgent = false, false
	}

	setWake := func(t int64) {
		if t > now && (wake == 0 || t < wake) {
			wake = t
		}
	}
	// Rounds we skip now may become worth a bid later (prices, rivals' cash): look again at the first-bid time.
	for _, c := range open {
		if c.r.EndsAtMs > 0 {
			setWake(c.r.EndsAtMs - tm.lead - tm.gap)
		}
	}
	sent := false
	for i, c := range cands {
		r, b := c.r, s.bid(c.r.ID)
		if b.pending {
			continue // wait for the result: never stack bids on one round
		}
		deadline := r.EndsAtMs - tm.lead
		// With several rounds open, the best store bids last, the others one gap earlier each.
		first := deadline - tm.gap*int64(1+i)
		if b.bids == 0 && !v.desperate && r.EndsAtMs > 0 && now < first {
			setWake(first)
			continue
		}
		// We led and were outbid: an ascending fight. Only with our back to the wall unless OutbidRecovery
		// (two houses with the same cap just raise each other to it). A refused bid (we never led) is always
		// answered: the rival jumped after the last broadcast and the deadline is near.
		if b.bids > 0 && b.refused < b.amount && !s.p.OutbidRecovery && !v.urgent {
			continue
		}
		if sent || now < s.nextBidMs {
			setWake(max(s.nextBidMs, now+1))
			continue
		}
		floor := max(minValidBid(o, &r), b.refused+1)
		cap := c.d.cap
		var amount int64
		switch {
		case v.desperate:
			amount = cap // our back to the wall: everything, at once
		case v.ri.known && v.ri.slots == 0:
			amount = floor // nobody else can buy
		case v.urgent:
			amount = cap
		default:
			// First-price bid against the room's competing bids: maximize P(win) x (cap - amount), the
			// surplus over the value of waiting. After a refusal or being outbid the competing bid is known to
			// be at least the high bid (or the refused amount): condition on it.
			hi := int64(0)
			if b.bids > 0 {
				hi = max(r.HighBid, b.refused)
				s.rep["recoveries"]++
			}
			if a, ok := shadeBid(v.rivalBids, v.pp.qual(c.d.val), float64(hi), floor, cap); ok && s.p.ShadeFromBids {
				amount = a
				break
			}
			// Too few closed rounds to know the room: fixed shading.
			if b.bids == 0 {
				base := max(floor, int64(s.p.PriceMarkup*math.Max(float64(r.HighBid), v.pp.at(0, c.d.val))))
				amount = base + int64(math.Round(s.p.SnipeShade*float64(cap-base)))
			} else {
				amount = hi + max(1, int64(math.Ceil(s.p.RecoveryShade*float64(cap-hi))))
			}
		}
		amount = min(amount, cap)
		if amount < floor {
			continue
		}
		acts = append(acts, core.Action{Kind: core.Bid, Round: r.ID, Amount: amount, Tag: "bid"})
		b.amount, b.pending, b.ok, b.sentAt = amount, true, false, now
		b.bids++
		b.cap, b.theta, b.cus, b.val = cap, c.d.theta, c.d.cust, c.d.val
		s.nextBidMs = now + tm.cooldwn
		s.rep["bids"]++
		s.rep["lead_ms"] = float64(tm.lead)
		if v.urgent && !v.desperate {
			s.rep["bids_urgent"]++
		}
		if v.desperate {
			s.rep["bids_desperate"]++
		}
		sent = true
		setWake(now + tm.cooldwn)
	}
	return acts, wake
}

// countClosed counts every closed round we bid on once: a win (report) or a loss (lowers the chance we give
// our future attempts).
func (s *Spice) countClosed(o *core.Obs) {
	for _, r := range o.Closed {
		b := s.bids[r.ID]
		if b == nil || b.counted || b.bids == 0 {
			continue
		}
		b.counted = true
		if r.Winner == o.Me && o.Me != "" {
			s.rep["wins"]++
			price := r.PricePaid
			if price <= 0 {
				price = b.amount
			}
			s.rep["win_price"] += float64(price)
			s.rep["win_cap"] += float64(b.cap)
			s.rep["win_theta"] += b.theta
			s.rep["win_customers"] += b.cus
			s.rep["win_value"] += b.val
			s.rep["win_round"] += float64(len(o.Closed))
			continue
		}
		s.losses++
	}
}

// bidResult digests the server's answer to one of our bids.
func (s *Spice) bidResult(o *core.Obs, r core.Result) {
	b := s.bid(r.Action.Round)
	if b.pending && b.sentAt > 0 && o.NowMs > b.sentAt {
		// Round trip, biased upwards so that jitter does not make our bids late.
		sample := o.NowMs - b.sentAt
		switch {
		case s.rttMs == 0:
			s.rttMs = sample
		case sample > s.rttMs:
			s.rttMs = (s.rttMs + 3*sample) / 4
		default:
			s.rttMs = (3*s.rttMs + sample) / 4
		}
		s.rep["rtt_ms"] = float64(s.rttMs)
	}
	b.pending = false
	if r.OK {
		b.ok, b.retries = true, 0
		return
	}
	b.ok = false
	s.rep["bids_refused"]++
	switch r.Code {
	case "BID_TOO_LOW":
		b.refused = max(b.refused, r.Action.Amount) // someone is at or above it
	case "RATE_LIMITED", "BID_RATE_LIMITED":
		wait := r.RetryMs
		if wait <= 0 {
			wait = cooldownMs(o)
		}
		s.nextBidMs = max(s.nextBidMs, o.NowMs+wait)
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
	case "ROUND_EXPIRED", "NO_OPEN_ROUND":
		// Too late: bid earlier for the rest of the game.
		b.dead = true
		s.rep["bids_expired"]++
		s.extraLeadMs = min(s.extraLeadMs+s.p.LeadMarginMs, 4*max(s.p.SnipeLeadMs, s.p.LeadMarginMs))
	default: // STORE_LIMIT_REACHED, INSUFFICIENT_FUNDS, WRONG_PHASE, ...
		b.dead = true
	}
}

// maxInt64 is used by supply.go.
func maxInt64(a, b int64) int64 { return max(a, b) }
