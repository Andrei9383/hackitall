package gta67

import (
	"math"

	"hackitall/bot/internal/core"
)

// auctionCall: every call digests the broadcast like their state.Apply + profiler hooks (game/state.go:81-113);
// bids go out only on the ticker polls (timer calls), as in their auctionLoop (spice.go:165-193).
func (s *Strategy) auctionCall(o *core.Obs) ([]core.Action, int64) {
	s.observeRounds(o)
	var acts []core.Action
	// setOpeningPrices (spice.go:218-229): every owned store at the API maximum until stock arrives.
	for _, m := range o.Mine {
		acts = append(acts, s.setPrice(m.ID, 1_000_000)...)
	}
	if o.Why == core.WhyTimer && !s.inFlight {
		for _, r := range o.Open {
			if a, ok := s.maybeBid(o, r); ok {
				acts = append(acts, a)
				break // the HTTP call blocks the loop until it returns
			}
		}
	}
	return acts, s.nextWake(o)
}

// observeRounds feeds the profiler from the rounds as the event stream shows them.
func (s *Strategy) observeRounds(o *core.Obs) {
	for _, r := range o.Open {
		left := r.EndsAtMs - o.NowMs
		s.prof.seen(left)
		old, seen := s.lastHigh[r.ID]
		if r.Leader != "" && (!seen || r.HighBid > old) {
			s.prof.bid(r.Leader, r.ID, r.HighBid, old, left)
		}
		s.lastHigh[r.ID] = r.HighBid
		// their s.roundMs grows on every poll where they do not lead (spice.go:240-243)
		if r.Leader != o.Me && left > s.roundMs {
			s.roundMs = left
		}
	}
	for ; s.nClosed < len(o.Closed); s.nClosed++ {
		c := o.Closed[s.nClosed]
		old, seen := s.lastHigh[c.ID]
		if c.Leader != "" && (!seen || c.HighBid > old) {
			s.prof.bid(c.Leader, c.ID, c.HighBid, old, c.EndsAtMs-o.NowMs)
		}
		s.prof.closedRound(c.ID, c.Leader)
		delete(s.lastHigh, c.ID)
	}
}

func cooldownMs(o *core.Obs) int64 {
	if o.Set.BidCooldownMs > 0 {
		return o.Set.BidCooldownMs
	}
	return 500
}

// snipeWindow is spice.go:830-836: a fraction of the round, at least one cooldown + the last-shot margin + 100 ms.
func snipeWindow(roundMs, cooldown int64, p Params) int64 {
	floor := cooldown + p.LastShotMarginMs + 100
	if w := int64(float64(roundMs) * p.SnipeFrac); w > floor {
		return w
	}
	return floor
}

// maybeBid is spice.go:231-283.
func (s *Strategy) maybeBid(o *core.Obs, a core.Round) (core.Action, bool) {
	if a.Leader == o.Me || s.myBid[a.ID] > a.HighBid {
		return core.Action{}, false
	}
	now := o.NowMs
	left := a.EndsAtMs - now
	if left > s.roundMs {
		s.roundMs = left
	}
	cooldown := cooldownMs(o)
	if left > snipeWindow(s.roundMs, cooldown, s.p) || left <= 0 || now < s.nextBidAt {
		return core.Action{}, false
	}
	maxBid := s.maxBid(o, a)
	if maxBid <= a.HighBid {
		return core.Action{}, false
	}
	amount := stepAmount(a.HighBid, left, cooldown, s.p)
	if amount < o.Set.MinBid {
		amount = o.Set.MinBid
	}
	if amount > maxBid {
		amount = maxBid
	}
	if amount <= a.HighBid {
		return core.Action{}, false
	}
	s.nextBidAt = now + cooldown + 50
	s.inFlight, s.inRound, s.inAmount = true, a.ID, amount
	s.rep["bids"]++
	if left <= cooldown+s.p.LastShotMarginMs {
		s.rep["last_shots"]++
	}
	return core.Action{Kind: core.Bid, Round: a.ID, Amount: amount, Tag: "gta"}, true
}

// stepAmount: high + BidStep x high; on the last realistic shot (left <= cooldown + LastShotMarginMs) at least
// high + LastShotJump x high + step (spice.go:256-266).
func stepAmount(high, left, cooldown int64, p Params) int64 {
	step := int64(float64(high) * p.BidStep)
	if step < 1 {
		step = 1
	}
	amount := high + step
	if left <= cooldown+p.LastShotMarginMs {
		if jump := high + int64(float64(high)*p.LastShotJump) + step; jump > amount {
			amount = jump
		}
	}
	return amount
}

// nextWake: the next ticker poll at which a bid could go out (none while a bid is in flight or while leading:
// the next broadcast calls us anyway).
func (s *Strategy) nextWake(o *core.Obs) int64 {
	if s.inFlight {
		return 0
	}
	cool := cooldownMs(o)
	var wake int64
	for _, r := range o.Open {
		if r.Leader == o.Me || s.myBid[r.ID] > r.HighBid || r.EndsAtMs <= o.NowMs {
			continue
		}
		at := max(r.EndsAtMs-snipeWindow(s.roundMs, cool, s.p), s.nextBidAt)
		if at >= r.EndsAtMs {
			continue
		}
		if t := s.poll(o.NowMs, at); wake == 0 || t < wake {
			wake = t
		}
	}
	return wake
}

// poll: the first tick of the bot's 100 ms grid at or after notBefore, strictly after now.
func (s *Strategy) poll(now, notBefore int64) int64 {
	t := max(now+1, notBefore)
	k := (t - s.phase + s.p.PollMs - 1) / s.p.PollMs
	return s.phase + k*s.p.PollMs
}

// ---- the bid ceiling: maxBid / maxBidFloat (spice.go:286-490) ----

func (s *Strategy) maxBid(o *core.Obs, a core.Round) int64 {
	bid := s.maxBidFloat(o, a)
	if math.IsNaN(bid) || math.IsInf(bid, 0) || bid <= 0 {
		return 0
	}
	out := int64(bid)
	if o.Set.MaxBid > 0 && out > o.Set.MaxBid {
		out = o.Set.MaxBid
	}
	if out < o.Set.MinBid {
		return 0
	}
	return out
}

func (s *Strategy) maxBidFloat(o *core.Obs, a core.Round) float64 {
	capStores := o.Set.MaxStores
	if capStores <= 0 {
		capStores = 1
	}
	// Wins so far per team: the leader when the round closed (game/state.go:101-102).
	wins := map[string]int{}
	closedStore := map[int64]string{}
	for _, c := range o.Closed {
		closedStore[c.StoreID] = c.Leader
		if c.Leader != "" {
			wins[c.Leader]++
		}
	}
	leadingElsewhere := 0
	for _, r := range o.Open {
		if r.ID != a.ID && r.Leader == o.Me {
			leadingElsewhere++
		}
	}
	slotsLeft := capStores - wins[o.Me] - leadingElsewhere
	if slotsLeft <= 0 {
		return 0
	}
	nTeams := len(o.Teams)
	nStores := len(o.Stores)
	if nTeams == 0 || nStores == 0 {
		return 0
	}
	ownable := math.Min(float64(nStores), float64(nTeams*capStores))
	fOwn := ownable / float64(nStores)

	pop := map[int64]float64{}
	totalPop := 0.0
	for _, z := range o.Zones {
		pop[z.ID] = float64(z.Population)
		totalPop += float64(z.Population)
	}
	byID := map[int64]*core.Store{}
	allKnown := true
	for i := range o.Stores {
		byID[o.Stores[i].ID] = &o.Stores[i]
		if !o.Stores[i].ZonesKnown {
			allKnown = false
		}
	}
	// Stores seen in an auction event so far (snap.StoreZones): closed rounds and open ones.
	seen := map[int64]bool{}
	for _, c := range o.Closed {
		seen[c.StoreID] = true
	}
	for _, r := range o.Open {
		seen[r.StoreID] = true
	}
	memberships, seenStores := 0, 0
	membersSeen := map[int64]int{}
	ownedSeen := map[int64]int{}
	for id := range seen {
		st := byID[id]
		if st == nil || !st.ZonesKnown || len(st.Zones) == 0 {
			continue
		}
		seenStores++
		memberships += len(st.Zones)
		if id == a.StoreID {
			continue
		}
		for _, z := range st.Zones {
			membersSeen[z]++
			if closedStore[id] != "" {
				ownedSeen[z]++
			}
		}
	}
	avgMembers := 0.0
	if seenStores > 0 && len(o.Zones) > 0 {
		avgMembers = float64(nStores) * float64(memberships) / float64(seenStores) / float64(len(o.Zones))
	}
	// zones[].storeIds: exact store counts when the map is known (spice.go:374, 1055-1063).
	known := map[int64]int{}
	if allKnown {
		for _, z := range o.Zones {
			known[z.ID] = len(z.Stores)
		}
	}
	var zones []int64
	shelf := 0
	if st := byID[a.StoreID]; st != nil {
		shelf = st.Shelf
		if st.ZonesKnown {
			zones = st.Zones
		}
	}
	cust := 0.0
	soloZones := 0
	for _, z := range zones {
		unseen := math.Max(0, avgMembers-1-float64(membersSeen[z]))
		if n, ok := known[z]; ok {
			unseen = math.Max(0, float64(n-1-membersSeen[z]))
		}
		rivals := float64(ownedSeen[z]) + unseen*fOwn
		if s.p.Style != "B" && float64(seenStores) < float64(nStores)*s.p.EarlyPessimismFrac {
			rivals = float64(ownedSeen[z]) + unseen // winner's curse: pessimistic early
		}
		if rivals < 0.5 {
			soloZones++
		}
		cust += pop[z] / (1 + rivals)
	}
	avgCust := totalPop / ownable

	closed := len(closedStore)
	remaining := nStores - closed
	full := 0
	for _, n := range wins {
		if n >= capStores {
			full++
		}
	}
	panicDNQ := wins[o.Me] == 0 && remaining <= (nTeams-full)+1

	T := s.auctionTicks(o)
	D := int(math.Max(2, math.Floor(float64(T)*s.p.DurationFraction)))
	e := s.econ(o.Suppliers, D, T)
	units := func(c float64, shelf int) float64 {
		u := c * e.unitsPC
		if shelf > 0 && u > float64(shelf) {
			u = float64(shelf)
		}
		return u
	}
	uStore := units(cust, shelf)
	uAvg := units(avgCust, 0)
	wc := func(u float64) float64 {
		return u * e.cMin * float64(s.p.InitDuration) * s.p.ReserveSafety
	}
	reserve := wc(uStore) + float64(slotsLeft-1)*wc(uAvg)
	bal := float64(o.Balance)
	budget := bal - reserve
	if panicDNQ && bal > 0 {
		survival := math.Min(bal, math.Max(float64(o.Set.MinBid), bal*0.25))
		if budget < survival {
			budget = survival
		}
	}
	if budget <= 0 {
		return 0
	}
	perSlot := budget / float64(slotsLeft)
	rel := 0.0
	if uAvg > 0 {
		rel = uStore / uAvg
	} else if avgCust > 0 {
		rel = cust / avgCust
	}
	var q float64
	switch s.p.Style {
	case "A":
		switch {
		case rel >= s.p.AHighRel:
			q = s.p.AHigh
		case rel >= s.p.AMidRel:
			q = s.p.AMid
		default:
			q = s.p.ALow
		}
	case "B":
		q = s.p.BEarly * rel
		if float64(seenStores) >= float64(nStores)*s.p.BLateFrac {
			q = rel
		}
		if len(zones) > 0 && soloZones == len(zones) {
			q *= s.p.BSolo
		}
	default:
		q = math.Max(s.p.CMin, math.Min(s.p.CMax, rel))
	}
	sharks := 0
	for _, t := range o.Teams {
		if t.Name != o.Me && s.prof.label(t.Name, capStores) == "shark" {
			sharks++
		}
	}
	if float64(sharks) > s.rep["sharks_max"] {
		s.rep["sharks_max"] = float64(sharks)
	}
	q *= storeFactor(rel, sharks, slotsLeft, remaining, s.p)
	if panicDNQ {
		q = math.Max(q, 1.0)
	}
	bid := perSlot * q * s.p.BidAggression
	if slotsLeft > 1 {
		bid = math.Min(bid, budget*s.p.BudgetCap)
	} else {
		bid = math.Min(bid, budget)
	}
	if panicDNQ && float64(o.Set.MinBid) <= budget {
		bid = math.Max(bid, float64(o.Set.MinBid))
	}
	value := uStore * (e.pStar - e.cEff) * math.Max(0, float64(T-2))
	return math.Min(bid, s.p.ValueCap*value)
}

// storeFactor is spice.go:840-849.
func storeFactor(rel float64, sharks, slotsLeft, roundsLeft int, p Params) float64 {
	f := 1.0
	if sharks > 0 && rel >= p.AHighRel {
		f *= p.SharkAvoid
	}
	if rel < 1 && roundsLeft > 2*slotsLeft {
		f *= p.Picky
	}
	return f
}

// auctionTicks: gameLength(0) (spice.go:153-161): --playing-ticks if given, else --expected-ticks.
func (s *Strategy) auctionTicks(o *core.Obs) int64 {
	if s.p.PlayingTicks > 0 {
		return s.p.PlayingTicks
	}
	if s.p.UseTicksHint && o.Set.PlayingTicks > 0 {
		return int64(o.Set.PlayingTicks)
	}
	return s.p.ExpectedTicks
}
