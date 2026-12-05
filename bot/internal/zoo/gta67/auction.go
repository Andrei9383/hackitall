package gta67

import (
	"math"
	"sort"

	"hackitall/bot/internal/core"
)

// auctionCall: every call digests the broadcast like their state.Apply + profiler hooks (game/state.go:81-113);
// bids go out only on the ticker polls (timer calls), as in their auctionLoop (spice.go:165-193).
func (s *Strategy) auctionCall(o *core.Obs) ([]core.Action, int64) {
	s.observeRounds(o)
	if s.p.AucRivalBudget && (s.cashAt == 0 || o.NowMs-s.cashAt > 2000) { // refreshRivalCash (auction.go:36-42, :455-470)
		s.cashAt = o.NowMs
		s.cashBy = make(map[string]int64, len(o.Teams))
		for _, t := range o.Teams {
			s.cashBy[t.Name] = t.Balance
		}
	}
	if s.p.AucMarket { // auction.go:49-51: value every open store once, for the market rate
		for _, r := range o.Open {
			if _, ok := s.relBy[r.StoreID]; !ok {
				s.maxBidFloat(o, r)
			}
		}
	}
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

// maybeBid is spice.go:231-283 (a34e81f), auction.go:58-125 (2638b41).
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
	final := left <= cooldown+s.p.LastShotMarginMs
	if s.p.AucTiming { // auction.go:80-86
		var skip bool
		if final, skip = shotPlan(left, cooldown, s.rttMs, s.p.AucFinalMs); skip {
			return core.Action{}, false
		}
	}
	maxBid := s.maxBid(o, a)
	if maxBid <= a.HighBid {
		return core.Action{}, false
	}
	amount := shotAmount(a.HighBid, final, s.p)
	if amount < o.Set.MinBid {
		amount = o.Set.MinBid
	}
	if amount > maxBid {
		amount = maxBid
	}
	if amount <= a.HighBid {
		return core.Action{}, false
	}
	pad := int64(50)
	if s.p.AucTiming {
		pad = 10 // auction.go:111-115
	}
	s.nextBidAt = now + cooldown + pad
	s.inFlight, s.inRound, s.inAmount, s.sentAt = true, a.ID, amount, now
	s.rep["bids"]++
	if final {
		s.rep["last_shots"]++
		s.rep["last_shot_left_ms"] += float64(left)
	}
	return core.Action{Kind: core.Bid, Round: a.ID, Amount: amount, Tag: "gta"}, true
}

// stepAmount: high + BidStep x high; on the last realistic shot (left <= cooldown + LastShotMarginMs) at least
// high + LastShotJump x high + step (spice.go:256-266).
func stepAmount(high, left, cooldown int64, p Params) int64 {
	return shotAmount(high, left <= cooldown+p.LastShotMarginMs, p)
}

// shotAmount: the same with the final-shot decision made by the caller (2638b41 auction.go:91-101).
func shotAmount(high int64, final bool, p Params) int64 {
	step := int64(float64(high) * p.BidStep)
	if step < 1 {
		step = 1
	}
	amount := high + step
	if final {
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
		t := s.poll(o.NowMs, at)
		if s.p.AucTiming { // a poll in the skip zone bids nothing: wake at the first poll of the final shot
			if _, skip := shotPlan(r.EndsAtMs-t, cool, s.rttMs, s.p.AucFinalMs); skip {
				t = s.poll(o.NowMs, r.EndsAtMs-finalMs(s.rttMs, s.p.AucFinalMs))
			}
		}
		if t >= r.EndsAtMs {
			continue
		}
		if wake == 0 || t < wake {
			wake = t
		}
	}
	return wake
}

// poll: the first tick of the bot's 100 ms grid at or after notBefore, strictly after now.
func (s *Strategy) poll(now, notBefore int64) int64 {
	t := max(now+1, notBefore)
	per := s.p.pollMs()
	k := (t - s.phase + per - 1) / per
	return s.phase + k*per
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
	resDur := reserveDur(s.p.InitDuration, D, s.p.AucReserveDurFrac) // b0f2f92 auction.go:258
	wc := func(u float64) float64 {
		return u * e.cMin * float64(resDur) * s.p.ReserveSafety
	}
	reserve := wc(uStore) + float64(slotsLeft-1)*wc(uAvg)
	if s.p.AucKeepWon { // b0f2f92 auction.go:263-265
		reserve += float64(wins[o.Me]) * wc(uAvg)
	}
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
	rel = shrinkRel(rel, s.p.AucShrink) // auction.go:281-282
	if _, ok := s.relBy[a.StoreID]; !ok {
		s.relBy[a.StoreID] = rel // first valuation only (setRel, auction.go:414-423)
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
	ramp := dnqRamp(wins[o.Me], closed, nStores, s.p.AucDNQFrac, s.p.AucDNQRamp) // auction.go:322-323
	q *= ramp
	if s.p.AucTwoPhase && !panicDNQ && !(wins[o.Me] == 0 && ramp > 1) { // b0f2f92 auction.go:329-335
		rank, ok := 0.0, false
		if allKnown {
			rank, ok = storeRanks(o)[a.StoreID]
		}
		if !ok {
			rank = relRank(s.relBy, a.StoreID, rel)
		}
		f := phaseFactor(wins[o.Me], slotsLeft, closed, nStores, rank, s.p)
		if f < 1 {
			s.rep["two_phase_cuts"]++
		}
		q *= f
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
	bid = math.Min(bid, s.p.ValueCap*value)

	// auction.go:337-349: the market cap, then the rival-cash cap.
	if s.p.AucMarket && !panicDNQ && ramp <= 1 {
		rate, n := s.marketRate(o)
		if s.p.AucMarketMemory { // b0f2f92 auction.go:353-355
			rate, n = withMarketPrior(rate, n, s.p.MarketPriorFrac, s.p.MarketPriorGames, s.startBalance(o.Balance), s.p.AucMarketMin-1)
		}
		if n >= s.p.AucMarketMin {
			s.rep["market_cap_checks"]++
			if c := math.Max(float64(o.Set.MinBid), s.p.AucMarketMult*rate*rel); c < bid {
				bid = c
				s.rep["market_cap_binds"]++
			}
		}
	}
	if s.p.AucRivalBudget {
		if c, ok := rivalBudgetCap(s.cashBy, wins, capStores, o.Me); ok {
			if cb := math.Max(float64(o.Set.MinBid), float64(c+1)); cb < bid {
				bid = cb
				s.rep["rival_cap_binds"]++
			}
		}
	}
	return bid
}

// ---- auction v2 helpers (2638b41 auction.go:397-549) ----

// observeRTT: EWMA 0.7 / 0.3 of the bid round trips (auction.go:397-406).
func (s *Strategy) observeRTT(ms int64) {
	if ms < 0 {
		ms = 0
	}
	if s.rttMs == 0 {
		s.rttMs = float64(ms)
	} else {
		s.rttMs = 0.7*s.rttMs + 0.3*float64(ms)
	}
}

// finalMs: the final-shot threshold max(AucFinalMs, 2 x RTT) (auction.go:475-478).
func finalMs(rttMs float64, aucFinalMs int64) int64 {
	f := float64(aucFinalMs)
	if 2*rttMs > f {
		f = 2 * rttMs
	}
	return int64(math.Floor(f))
}

// shotPlan is auction.go:474-483: final shot inside max(AucFinalMs, 2 x RTT); skip a bid whose cooldown would still
// run when the final shot is due.
func shotPlan(left, cooldown int64, rttMs float64, aucFinalMs int64) (final, skip bool) {
	f := float64(aucFinalMs)
	if 2*rttMs > f {
		f = 2 * rttMs
	}
	if float64(left) <= f {
		return true, false
	}
	return false, float64(left-cooldown) < f
}

// shrinkRel is auction.go:486-491.
func shrinkRel(rel, k float64) float64 {
	if k >= 1 || rel <= 0 {
		return rel
	}
	return 1 + k*(rel-1)
}

// dnqRamp is auction.go:495-505.
func dnqRamp(myWins, closed, nStores int, frac, ramp float64) float64 {
	if frac <= 0 || myWins > 0 || nStores <= 0 {
		return 1
	}
	start := frac * float64(nStores)
	if float64(closed) < start {
		return 1
	}
	span := math.Max(1, float64(nStores)-start)
	return 1 + ramp*math.Min(1, (float64(closed)-start)/span)
}

// marketRate is auction.go:509-531 over the closed rounds: the median of price / rel over rounds won by someone
// else (the leader at close, game/state.go:103-105) whose store we valued.
func (s *Strategy) marketRate(o *core.Obs) (float64, int) {
	var r []float64
	for _, c := range o.Closed {
		if c.Leader == "" || c.Leader == o.Me {
			continue
		}
		v, ok := s.relBy[c.StoreID]
		if !ok || v <= 0 || c.HighBid <= 0 {
			continue
		}
		r = append(r, float64(c.HighBid)/v)
	}
	return median(r)
}

func median(r []float64) (float64, int) {
	if len(r) == 0 {
		return 0, 0
	}
	sort.Float64s(r)
	m := r[len(r)/2]
	if len(r)%2 == 0 {
		m = (r[len(r)/2-1] + r[len(r)/2]) / 2
	}
	return m, len(r)
}

// rivalBudgetCap is auction.go:535-549: the cash of the richest other team below the store cap; ok = false
// without leaderboard data.
func rivalBudgetCap(cash map[string]int64, wins map[string]int, capStores int, me string) (int64, bool) {
	if len(cash) == 0 {
		return 0, false
	}
	var best int64
	for team, c := range cash {
		if team == me || wins[team] >= capStores {
			continue
		}
		if c > best {
			best = c
		}
	}
	return best, true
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

// startBalance remembers the first positive balance it is given (aucState.startBalance, b0f2f92 auction.go:414-422);
// like theirs it is first called by the market cap.
func (s *Strategy) startBalance(bal int64) int64 {
	if s.startBal == 0 && bal > 0 {
		s.startBal = bal
	}
	return s.startBal
}

// storeRanks: each store's rank on the map, the fraction of stores with a strictly higher static score (sum over
// its zones of population / stores in the zone); b0f2f92 auction.go:578-605. Theirs reads zones[].storeIds; here
// the caller uses it only when every store's zones are known.
func storeRanks(o *core.Obs) map[int64]float64 {
	members := map[int64]int{}
	for _, st := range o.Stores {
		for _, z := range st.Zones {
			members[z]++
		}
	}
	pop := map[int64]int{}
	for _, z := range o.Zones {
		pop[z.ID] = z.Population
	}
	score := map[int64]float64{}
	for _, st := range o.Stores {
		for _, z := range st.Zones {
			score[st.ID] += float64(pop[z]) / float64(members[z])
		}
	}
	out := map[int64]float64{}
	if len(score) == 0 || len(o.Stores) == 0 {
		return out
	}
	for _, st := range o.Stores {
		higher := 0
		for _, x := range o.Stores {
			if score[x.ID] > score[st.ID] {
				higher++
			}
		}
		out[st.ID] = float64(higher) / float64(len(o.Stores))
	}
	return out
}

// relRank is the fallback rank: the fraction of the stores valued so far with a higher score (auction.go:607-622).
func relRank(rels map[int64]float64, store int64, rel float64) float64 {
	n, higher := 0, 0
	for id, r := range rels {
		if id == store {
			continue
		}
		n++
		if r > rel {
			higher++
		}
	}
	if n == 0 {
		return 0
	}
	return float64(higher) / float64(n)
}

// phaseFactor is the two-phase rule (auction.go:624-639): no store yet, full bids only on the top AucTopFrac of
// the map, AucOffTop elsewhere; one store and a slot left, AucSecondMult until AucSecondLate of the rounds closed.
func phaseFactor(myWins, slotsLeft, closed, nStores int, rank float64, p Params) float64 {
	if myWins == 0 {
		if rank < p.AucTopFrac {
			return 1
		}
		return p.AucOffTop
	}
	if slotsLeft > 0 && nStores > 0 && float64(closed) < p.AucSecondLate*float64(nStores) {
		return p.AucSecondMult
	}
	return 1
}

// withMarketPrior blends the live market rate with earlier games' (scaled by our starting cash), counting the
// memory as weight closed rounds (auction.go:641-650). games = 0: no memory file yet.
func withMarketPrior(rate float64, n int, priorFrac float64, games int, startBal int64, weight int) (float64, int) {
	if games == 0 || priorFrac <= 0 || startBal <= 0 || weight <= 0 {
		return rate, n
	}
	prior := priorFrac * float64(startBal)
	return (prior*float64(weight) + rate*float64(n)) / float64(weight+n), n + weight
}

// reserveDur: ticks of first stock the auction keeps cash for (auction.go:652-659).
func reserveDur(initDur, D int, frac float64) int {
	if frac <= 0 {
		return initDur
	}
	return max(initDur, int(math.Ceil(frac*float64(D))))
}
