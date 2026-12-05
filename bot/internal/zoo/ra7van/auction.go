package ra7van

import (
	"math"
	"sort"

	"hackitall/bot/internal/core"
)

// auction.py: store valuation (zone-completion synergy), budgeting and synchronized sniping.

type roundPlan struct {
	round, store int64
	endsAt       int64
	cap, amount  int64
	done         bool
	attempts     int
	inFlight     bool
	nextAt       int64 // local ms of the next attempt (0 = none planned)
	// v3 (v3.go)
	sentAt  int64   // local ms of the bid in flight (its measured round trip feeds the send-lead estimator)
	sendSrv float64 // > 0: server time of the first send (the local time is re-read from the clock while waiting)
	bargain bool
	v2      bool    // amount_v2: the amount is set at the snipe from the visible high
	m       float64 // ... as high x (1 + m)
	floor   int64   // ... and at least this when nobody has bid yet
}

type auction struct {
	p   *Params
	w   *world
	est *estimators

	offsets       []float64
	plans         map[int64]*roundPlan
	seen          map[int64]core.Round // latest state per round (open)
	closedDone    map[int64]bool
	lastBid       int64 // local ms of the last bid attempt (0 = none)
	balances      map[string]int64
	participants  []string
	lastChange    map[int64]int64
	rivalFracs    map[string][]float64
	roundBalances map[int64]map[string]int64
	lateOverbids  int
	rep           map[string]float64
	consensus     map[int64]float64 // v2: consensusScore cache
	consensusN    int
	// v3 (v3.go)
	clock     *clockSync
	dr        *deadlineRtt
	roundHist map[int64][]histPt
	lateJumps []float64
	bigPrices []float64
}

func newAuction(p *Params, w *world, est *estimators, rep map[string]float64) *auction {
	return &auction{p: p, w: w, est: est, plans: map[int64]*roundPlan{}, seen: map[int64]core.Round{},
		closedDone: map[int64]bool{}, balances: map[string]int64{}, lastChange: map[int64]int64{},
		rivalFracs: map[string][]float64{}, roundBalances: map[int64]map[string]int64{}, rep: rep,
		clock: newClockSync(p.ClockDriftV3), dr: &deadlineRtt{reserve: amReserveMin}, roundHist: map[int64][]histPt{}}
}

func (a *auction) capStores() int {
	if a.w.set.MaxStores > 0 {
		return a.w.set.MaxStores
	}
	return 2
}

func (a *auction) roundMs() float64 {
	if a.w.set.RoundSeconds > 0 {
		return float64(a.w.set.RoundSeconds) * 1000
	}
	return 10_000
}

func (a *auction) cooldownMs() float64 {
	if a.w.set.BidCooldownMs > 0 {
		return float64(a.w.set.BidCooldownMs)
	}
	return 500
}

func (a *auction) minBid() int64 {
	if a.w.set.MinBid > 0 {
		return a.w.set.MinBid
	}
	return 1
}

// serverOffset (auction.py:118-124): local - server, the 10th percentile of the last 30 samples.
func (a *auction) serverOffset() float64 {
	xs := a.offsets
	if len(xs) > 30 {
		xs = xs[len(xs)-30:]
	}
	if len(xs) == 0 {
		return 0
	}
	s := append([]float64(nil), xs...)
	sort.Float64s(s)
	return s[max(0, int(float64(len(s))*0.1))]
}

func (a *auction) observeBid(rid int64, leader string, amount int64) { // auction.py:83-93
	if leader == "" || leader == a.w.me || amount <= 0 {
		return
	}
	bal := a.roundBalances[rid][leader]
	if bal == 0 {
		return
	}
	fr := math.Min(1.0, float64(amount)/float64(bal))
	xs := append(a.rivalFracs[leader], math.Round(fr*1e4)/1e4)
	if len(xs) > 60 {
		xs = xs[len(xs)-60:]
	}
	a.rivalFracs[leader] = xs
}

func (a *auction) rivalCapEstimate(team string, balance int64) int64 { // auction.py:95-100
	xs := a.rivalFracs[team]
	if !a.p.RivalBidModel || len(xs) < a.p.RivalModelMinSamples {
		return balance
	}
	s := append([]float64(nil), xs...)
	sort.Float64s(s)
	q := s[min(len(s)-1, int(0.9*float64(len(s))))]
	return int64(float64(balance) * math.Min(1.0, q*a.p.RivalBidSafety))
}

// refreshBalances (auction.py:225-233): GET /leaderboard, teams not classified.
func (a *auction) refreshBalances() {
	a.balances = map[string]int64{}
	a.participants = a.participants[:0]
	for _, t := range a.w.teams {
		if t.Class == "" || t.Class == "NONE" {
			a.balances[t.Name] = t.Balance
			a.participants = append(a.participants, t.Name)
		}
	}
	if b, ok := a.balances[a.w.me]; ok {
		a.w.balance = b
	}
}

func (a *auction) closedStores() map[int64]bool {
	out := map[int64]bool{}
	for _, r := range a.w.closed {
		out[r.StoreID] = true
	}
	return out
}

func (a *auction) pendingStores(current int64) map[int64]bool { // auction.py:211-214
	closed := a.closedStores()
	out := map[int64]bool{}
	for _, sid := range a.w.storeIDs {
		if a.w.stores[sid].owner == "" && !closed[sid] && sid != current {
			out[sid] = true
		}
	}
	return out
}

func (a *auction) competingSlots() int { // auction.py:216-223
	c := a.capStores()
	slots := 0
	for _, team := range a.participants {
		owned := a.w.storesOf(team)
		b, ok := a.balances[team]
		if !ok {
			b = 1
		}
		if owned < c && b > 0 {
			slots += c - owned
		}
	}
	return slots
}

// weights (auction.py:127-150).
func (a *auction) weights(hypo map[int64]bool, current int64) map[int64]float64 {
	pend := a.pendingStores(current)
	slots := a.competingSlots()
	pOwned := 1.0
	if len(pend) > 0 {
		pOwned = math.Min(1.0, float64(slots)/float64(max(1, len(pend))))
	}
	unsold := map[int64]bool{}
	for _, r := range a.w.closed {
		if r.Outcome == "NO_BIDS" || r.Outcome == "NO_WINNER" || (r.Leader == "" && r.Winner == "") {
			unsold[r.StoreID] = true
		}
	}
	w := make(map[int64]float64, len(a.w.stores))
	for _, sid := range a.w.storeIDs {
		s := a.w.stores[sid]
		switch {
		case hypo[sid] || s.owner == a.w.me:
			w[sid] = 1.0
		case s.owner != "":
			w[sid] = a.p.WeakRivalWeight
			if a.p.WeakCashWeight < 1.0 { // v2: little cash left for supply => weaker competitor
				bal, ok := a.balances[s.owner]
				if !ok {
					bal = 1_000_000_000
				}
				if bal < a.reserveNeeded(1) {
					w[sid] = a.p.WeakCashWeight
				}
			}
		case unsold[sid]:
			w[sid] = 0
		case sid == current:
			w[sid] = 1.0
		case pend[sid]:
			w[sid] = pOwned
		default:
			w[sid] = 0
		}
	}
	return w
}

// value (auction.py:152-169).
func (a *auction) value(ours map[int64]bool, wts map[int64]float64) float64 {
	if a.p.ValuationV2 {
		return a.valueV2(ours, wts)
	}
	total := 0.0
	cmf := a.p.CompetitiveMarginFactor
	for _, zid := range a.w.zoneIDs {
		z := a.w.zones[zid]
		mine := 0
		for _, s := range z.stores {
			if ours[s] {
				mine++
			}
		}
		if mine == 0 {
			continue
		}
		den := a.hiddenWeight(zid)
		for _, s := range z.stores {
			den += wts[s]
		}
		if den <= 0 {
			continue
		}
		share := float64(mine) / den
		mono := true
		rivalW := 0.0
		for _, s := range z.stores {
			if !ours[s] {
				if wts[s] > 1e-9 {
					mono = false
				}
				rivalW += wts[s]
			}
		}
		factor := 1.0
		if !mono {
			factor = cmf + (1-cmf)*math.Max(0, 1-rivalW)
		}
		total += float64(z.pop) * math.Min(1, share) * factor
	}
	return total
}

// valueV2 (_value_v2 @4847a8f): share = (ours / total weight) ** ShareExponent, split over our stores of the zone,
// each store capped by what its shelf sells per tick (shelf / (dpc x buy fraction)).
func (a *auction) valueV2(ours map[int64]bool, wts map[int64]float64) float64 {
	per := map[int64]float64{}
	var order []int64
	for _, sid := range a.w.storeIDs {
		if ours[sid] {
			per[sid] = 0
			order = append(order, sid)
		}
	}
	cmf := a.p.CompetitiveMarginFactor
	for _, zid := range a.w.zoneIDs {
		z := a.w.zones[zid]
		var mine []int64
		for _, s := range z.stores {
			if ours[s] {
				mine = append(mine, s)
			}
		}
		if len(mine) == 0 {
			continue
		}
		den := a.hiddenWeight(zid)
		for _, s := range z.stores {
			den += wts[s]
		}
		if den <= 0 {
			continue
		}
		share := math.Min(1.0, math.Pow(float64(len(mine))/den, a.p.ShareExponent))
		mono, rivalW := true, 0.0
		for _, s := range z.stores {
			if !ours[s] {
				if wts[s] > 1e-9 {
					mono = false
				}
				rivalW += wts[s]
			}
		}
		factor := 1.0
		if !mono {
			factor = cmf + (1-cmf)*math.Max(0, 1-rivalW)
		}
		for _, s := range mine {
			per[s] += float64(z.pop) * share * factor / float64(len(mine))
		}
	}
	total := 0.0
	if !a.p.ShelfCapValue {
		for _, sid := range order {
			total += per[sid]
		}
		return total
	}
	R := a.est.reservation()
	u := float64(a.w.cMin())
	if u == 0 {
		u = 1
	}
	buy := 0.35
	if R > 0 {
		buy = math.Max(0.05, (R-u)/(2*R))
	}
	for _, sid := range order {
		cust := per[sid]
		capv := cust
		if sh := a.w.stores[sid].shelf; sh > 0 {
			capv = float64(sh) / (a.est.dpc * buy)
		}
		total += math.Min(cust, capv)
	}
	return total
}

// hiddenWeight (_hidden_weight @4847a8f, CodeV2): while some stores' zones are unknown, each zone is assumed to
// have the average number of members and the missing ones count as competitors.
func (a *auction) hiddenWeight(zid int64) float64 {
	if !a.p.CodeV2 || len(a.w.zones) == 0 || a.w.membershipCoverage() >= 0.999 {
		return 0
	}
	known, links := 0, 0
	for _, sid := range a.w.storeIDs {
		if n := len(a.w.stores[sid].zones); n > 0 {
			known++
			links += n
		}
	}
	perStore := 1.2
	if known > 0 {
		perStore = float64(links) / float64(known)
	}
	expected := float64(len(a.w.stores)) * perStore / float64(len(a.w.zones))
	return math.Max(0, expected-float64(len(a.w.zones[zid].stores)))
}

// denialBonus (_denial_bonus @a42526e): the last free store of a zone whose other stores all belong to ONE rival.
func (a *auction) denialBonus(sid int64) float64 {
	bonus := 0.0
	cmf := a.p.CompetitiveMarginFactor
	for _, zid := range a.w.stores[sid].zones {
		z := a.w.zones[zid]
		if z == nil {
			continue
		}
		owners := map[string]bool{}
		others := 0
		for _, x := range z.stores {
			if x == sid {
				continue
			}
			others++
			owners[a.w.stores[x].owner] = true
		}
		if others > 0 && len(owners) == 1 && !owners[""] && !owners[a.w.me] {
			bonus += a.p.DenialWeight * float64(z.pop) * (1 - cmf)
		}
	}
	return bonus
}

// consensusScore (_consensus_score @a42526e): what a 'sort by shelf + population' bot thinks a store is worth,
// the mean of its percentiles by shelf and by reachable population. Cached per store count, as theirs.
func (a *auction) consensusScore(sid int64) float64 {
	// Keyed on the store count only, like upstream (auction.py:268-279 @4847a8f): zones learned later from rounds
	// (learnRoundZones) do not refresh it, so under hidden storeIds stale pop=0 stays. Mirrors their bug on purpose.
	if a.consensus == nil || a.consensusN != len(a.w.stores) {
		shelf, pop := map[int64]float64{}, map[int64]float64{}
		var sv, pv []float64
		for _, k := range a.w.storeIDs {
			st := a.w.stores[k]
			shelf[k] = float64(st.shelf)
			p := 0.0
			for _, z := range st.zones {
				if zz := a.w.zones[z]; zz != nil {
					p += float64(zz.pop)
				}
			}
			pop[k] = p
			sv, pv = append(sv, shelf[k]), append(pv, p)
		}
		a.consensus = map[int64]float64{}
		for _, k := range a.w.storeIDs {
			a.consensus[k] = (percentile(shelf[k], sv) + percentile(pop[k], pv)) / 2 // sorter weights 1 + 1
		}
		a.consensusN = len(a.w.stores)
	}
	if v, ok := a.consensus[sid]; ok {
		return v
	}
	return 0.5
}

func percentile(v float64, pool []float64) float64 {
	if len(pool) == 0 {
		return 0.5
	}
	below, equal := 0, 0
	for _, x := range pool {
		if x < v {
			below++
		} else if x == v {
			equal++
		}
	}
	return (float64(below) + 0.5*float64(equal)) / float64(len(pool))
}

// predictedRivalBid (_predicted_rival_bid @a42526e): the highest bid expected from an eligible rival.
func (a *auction) predictedRivalBid(must bool) int64 {
	cs := a.capStores()
	var best int64
	for _, team := range a.sortedBalanceTeams() {
		bal := a.balances[team]
		if team == a.w.me || a.w.storesOf(team) >= cs {
			continue
		}
		xs := a.rivalFracs[team]
		frac := a.p.RivalPriorFrac
		if !must && len(xs) >= a.p.RivalModelMinSamples {
			s := append([]float64(nil), xs...)
			sort.Float64s(s)
			frac = s[min(len(s)-1, int(0.9*float64(len(s))))]
		}
		best = max(best, int64(float64(bal)*math.Min(1.0, frac*a.p.RivalBidSafety)))
	}
	return best
}

func (a *auction) sortedBalanceTeams() []string {
	out := make([]string, 0, len(a.balances))
	for t := range a.balances {
		out = append(out, t)
	}
	sort.Strings(out)
	return out
}

func with(base map[int64]bool, ids ...int64) map[int64]bool {
	out := make(map[int64]bool, len(base)+len(ids))
	for k, v := range base {
		out[k] = v
	}
	for _, id := range ids {
		out[id] = true
	}
	return out
}

// marginalValues (auction.py:171-201).
func (a *auction) marginalValues(current int64) map[int64]float64 {
	held := map[int64]bool{}
	for _, sid := range a.w.storeIDs {
		if a.w.stores[sid].owner == a.w.me {
			held[sid] = true
		}
	}
	c := a.capStores()
	cands := a.pendingStores(current)
	if current != 0 {
		cands[current] = true
	}
	var cl []int64
	for _, sid := range a.w.storeIDs {
		if cands[sid] {
			cl = append(cl, sid)
		}
	}
	out := map[int64]float64{}
	base := a.value(held, a.weights(held, current))
	single := map[int64]float64{}
	vOf := func(j int64) float64 {
		if v, ok := single[j]; ok {
			return v
		}
		h := with(held, j)
		v := a.value(h, a.weights(h, current)) - base
		single[j] = v
		return v
	}
	for _, i := range cl {
		vi := vOf(i)
		bonus := 0.0
		if len(held)+1 < c {
			for _, j := range cl {
				if j == i || !shareZone(a.w.stores[i].zones, a.w.stores[j].zones) {
					continue
				}
				h := with(held, i, j)
				vij := a.value(h, a.weights(h, current)) - base
				if syn := vij - vi - vOf(j); syn > 0 {
					bonus = math.Max(bonus, a.p.PairCompletionProb*syn)
				}
			}
		}
		if a.p.DenialWeight > 0 {
			bonus += a.denialBonus(i)
		}
		out[i] = vi + bonus
	}
	return out
}

func shareZone(a, b []int64) bool {
	for _, x := range a {
		for _, y := range b {
			if x == y {
				return true
			}
		}
	}
	return false
}

// reserveNeeded (auction.py:236-247).
func (a *auction) reserveNeeded(n int) int64 {
	R := a.est.reservation()
	u := float64(a.w.cMin())
	if u == 0 {
		u = 1
	}
	pStar := (R + u) / 2
	est := 0.0
	if len(a.w.zones) > 0 && len(a.w.stores) > 0 {
		pop := 0
		for _, z := range a.w.zones {
			pop += z.pop
		}
		avgCust := float64(pop) / float64(len(a.w.stores))
		est = avgCust * a.est.dpc * math.Max(0, 1-pStar/R) * 1.3
	}
	minPer := a.p.ReserveMinPerStore
	b0 := a.w.set.StartingBalance
	if b0 == 0 {
		b0 = a.w.balance
	}
	if a.p.ReserveMinFrac > 0 { // v2: relative to the starting cash
		minPer = int64(a.p.ReserveMinFrac * float64(b0))
	}
	if a.p.ReserveV2 { // v3 fix: one shortest useful contract at a realistic demand, at most 20 % of b0
		per := max(int64(a.p.ReserveMinFrac*float64(b0)), int64(est/1.3*u*reserveBootTicksV2))
		if b0 > 0 {
			return min(per*int64(n), int64(reserveMaxFracV2*float64(b0)))
		}
		return per * int64(n)
	}
	per := max(minPer, int64(est*u*float64(a.p.ReserveBootTicks)))
	if a.p.ReserveMaxFrac > 0 && b0 > 0 { // v2: never more than this share of the starting cash
		return min(per*int64(n), int64(a.p.ReserveMaxFrac*float64(b0)))
	}
	return per * int64(n)
}

// decide (auction.py:249-313): the plan for a round seen for the first time.
func (a *auction) decide(r core.Round) *roundPlan {
	sid := r.StoreID
	if a.w.stores[sid] == nil {
		return nil
	}
	held := a.w.storesOf(a.w.me)
	need := a.capStores() - held
	if need <= 0 {
		return nil
	}
	mv := a.marginalValues(sid)
	myV := mv[sid]
	var others []float64
	for k, v := range mv {
		if k != sid {
			others = append(others, v)
		}
	}
	sort.Sort(sort.Reverse(sort.Float64Slice(others)))
	pendingAfter := len(others)
	slots := max(0, a.competingSlots()-need)
	scarcity := float64(slots) / float64(max(1, pendingAfter))
	alt := 0.0
	if len(others) > 0 {
		q := 1.0 - math.Min(0.9, 0.5*scarcity)
		idx := min(len(others)-1, max(0, int((1-q)*float64(len(others)))))
		alt = others[idx]
	}
	must := pendingAfter < need || (pendingAfter <= need+1 && scarcity >= 1.0)
	progress := float64(len(a.w.closed)) / float64(max(1, len(a.w.stores)))
	if held == 0 && progress >= a.p.UrgentAfterProgress { // v2: never end the auction with zero stores
		must = true
	}
	ratio := 10.0
	if alt > 1e-9 {
		ratio = myV / alt
	}
	balance := a.w.balance
	if balance == 0 {
		balance = a.w.set.StartingBalance
	}
	free := balance - a.reserveNeeded(held+need)
	if free <= 0 {
		if must {
			free = max(0, balance-a.reserveNeeded(held+1))
		} else {
			free = 0
		}
	}
	if free <= 0 && a.p.CodeV2 { // v2: auction_skip no_free_budget
		a.rep["auction_skip_no_budget"]++
		return nil
	}
	var cashCap int64
	if need >= 2 {
		share := a.p.FirstStoreBudgetShare + a.p.GreatStoreBonusShare*math.Max(0, math.Min(1, ratio-1))
		cashCap = int64(float64(free) * math.Min(0.85, share))
	} else {
		cashCap = free
	}
	if myV <= 0 {
		if !a.p.CodeV2 || (a.w.membershipCoverage() >= 0.999 && len(a.w.stores[sid].zones) > 0) {
			return nil
		}
		myV, ratio = 1.0, 1.0 // v2: an unknown store is an average store, not skipped
		if alt > 0 {
			myV = math.Max(1e-6, alt)
		}
	}
	threshold := a.p.MinValueRatioToBid + a.p.PatienceBonus*math.Max(0, 1-progress/0.6) // v2: patience
	if !must && ratio < threshold {
		if a.p.BargainBids && need >= a.capStores() && ratio >= a.p.BargainMinRatio { // v3
			return a.bargainPlan(r.ID, sid, r.EndsAtMs, free, balance, ratio)
		}
		a.rep["auction_skip"]++
		return nil
	}
	b0 := a.w.set.StartingBalance
	if b0 == 0 {
		b0 = balance
	}
	bigRule, bigStore := false, false
	if a.p.BigStoreBudget && need >= 1 && !must { // v3 fix: one big + one cheap
		if c, big, ok := a.bigStoreCap(sid, need, free, b0, cashCap); ok {
			cashCap, bigRule, bigStore = c, true, big
		}
	}
	capv := cashCap
	if !must && !(bigRule && bigStore) {
		capv = int64(float64(cashCap) * math.Max(0.3, math.Min(1, ratio)))
	}
	if bigRule && capv <= 0 {
		a.rep["auction_skip_keep_for_big"]++
		return nil
	}
	if a.p.ArbitrageStrength > 0 && !must { // v2: value arbitrage against the 'sort and snipe' crowd
		ids := make([]int64, 0, len(mv))
		for k := range mv {
			ids = append(ids, k)
		}
		sort.Slice(ids, func(i, j int) bool { return ids[i] < ids[j] })
		vs, cs := make([]float64, len(ids)), make([]float64, len(ids))
		for i, k := range ids {
			vs[i], cs[i] = mv[k], a.consensusScore(k)
		}
		arb := math.Max(0.6, math.Min(1.4, 1+a.p.ArbitrageStrength*(percentile(myV, vs)-percentile(a.consensusScore(sid), cs))))
		if a.p.BigStoreBudget && a.isBig(sid) {
			arb = math.Max(1, arb) // v3 fix: the crowd rating a top store highly is no reason to pay less
		}
		lim := capv
		if free > 0 {
			lim = free
		}
		capv = min(int64(float64(capv)*arb), lim)
	}
	cs := a.capStores()
	var rivalMax int64
	for team, bal := range a.balances {
		if team == a.w.me || a.w.storesOf(team) >= cs {
			continue
		}
		if must {
			rivalMax = max(rivalMax, bal)
		} else {
			rivalMax = max(rivalMax, a.rivalCapEstimate(team, bal))
		}
	}
	capv = min(capv, rivalMax+a.p.BidIncrement)
	mb := a.minBid()
	if free > 0 || must {
		capv = max(capv, mb)
	} else {
		capv = 0
	}
	capv = min(capv, balance)
	if capv < mb {
		return nil
	}
	comp := 1.0
	if !must {
		comp = math.Min(1.0, 0.35+scarcity)
	}
	amount := max(mb, int64(float64(capv)*a.p.BidAggressiveness*comp))
	if a.p.SmartAmount { // v2: what beats the expected best rival bid, not a share of our cap
		amount = max(mb, min(capv, a.predictedRivalBid(must)+a.p.BidIncrement))
	}
	pl := &roundPlan{round: r.ID, store: sid, endsAt: r.EndsAtMs, cap: capv, amount: amount}
	if a.p.AmountV2 { // v3 fix: the amount is decided at the snipe from the visible high
		vals := make([]float64, 0, len(mv))
		for _, v := range mv {
			vals = append(vals, v)
		}
		pl.v2, pl.m, pl.amount = true, a.amountMargin(), mb
		if must || percentile(myV, vals) >= abTopQuality {
			pl.m = math.Min(amountMMax, pl.m*amountMustMult)
			pl.floor = int64(float64(capv) * amountFlr)
		}
	}
	return pl
}

// onAuction digests the rounds in the Obs (on_auction_event, auction.py:316-359). now = local ms.
func (a *auction) onAuction(o *core.Obs) {
	now := o.NowMs
	for _, r := range o.Open {
		prev, ok := a.seen[r.ID]
		a.seen[r.ID] = r
		if a.p.AmountV2 && (!ok || prev.HighBid != r.HighBid || prev.Leader != r.Leader) {
			a.roundHist[r.ID] = append(a.roundHist[r.ID], histPt{float64(now), r.HighBid, r.Leader})
		}
		if !ok {
			if r.Leader == "" && r.HighBid == 0 {
				start := float64(r.EndsAtMs) - a.roundMs()
				if off := float64(now) - start; off > -60_000 && off < 60_000 {
					a.offsets = append(a.offsets, off)
					a.clock.add(float64(now), start)
				}
			}
			a.refreshBalances()
			rb := make(map[string]int64, len(a.balances))
			for k, v := range a.balances {
				rb[k] = v
			}
			a.roundBalances[r.ID] = rb
			a.observeBid(r.ID, r.Leader, r.HighBid)
			if pl := a.decide(r); pl != nil {
				a.plans[r.ID] = pl
				rtt := a.p.RTTMs
				margin := a.p.SnipeMarginMs
				if a.p.BidLeadHiMs > 0 {
					// trial imitation: one lead per round, the same for every seat (the six Razvan houses bid
					// together), uniform on [BidLeadLoMs, BidLeadHiMs] from the round id
					h := uint64(r.ID)*0x9E3779B97F4A7C15 + 0x632BE59BD9B4E019
					h ^= h >> 31
					h *= 0xBF58476D1CE4E5B9
					h ^= h >> 29
					margin = a.p.BidLeadLoMs + (a.p.BidLeadHiMs-a.p.BidLeadLoMs)*float64(h%10_000)/10_000
				}
				if a.p.AdaptiveMargin && a.p.BidLeadHiMs == 0 {
					pl.sendSrv = float64(pl.endsAt) - a.sendLeadMs(float64(pl.endsAt), float64(now))
					pl.nextAt = a.sendAt(pl.sendSrv, float64(now))
				} else {
					pl.nextAt = int64(float64(pl.endsAt) + a.serverOffsetAt(float64(now)) - rtt - margin)
				}
				a.rep["plans"]++
			}
		} else if prev.HighBid != r.HighBid {
			a.lastChange[r.ID] = now
			a.observeBid(r.ID, r.Leader, r.HighBid)
		}
	}
	for _, r := range o.Closed {
		if a.closedDone[r.ID] {
			continue
		}
		a.closedDone[r.ID] = true
		lc, ok := a.lastChange[r.ID]
		late := 700.0
		if a.p.CodeV2 { // v2: max(700, 3 x pollIntervalMs)
			poll := float64(a.w.set.PollIntervalMs)
			if poll == 0 {
				poll = 250
			}
			late = math.Max(700, 3*poll)
		}
		if ok && r.EndsAtMs != 0 && float64(lc)-a.serverOffset() > float64(r.EndsAtMs)-late {
			a.lateOverbids++
			a.p.BidAggressiveness = math.Min(1.0, a.p.BidAggressiveness+0.05)
		}
		leader, high := r.Leader, r.HighBid
		if leader == "" {
			leader, high = r.Winner, r.PricePaid
		}
		a.observeBid(r.ID, leader, high)
		if a.p.AmountV2 {
			a.recordJump(r.ID, r.EndsAtMs, high, leader, float64(now))
		}
		if a.p.BigStoreBudget {
			a.recordBigPrice(r.StoreID, high, leader)
		}
		if pl := a.plans[r.ID]; pl != nil {
			if !pl.done && pl.attempts == 0 && pl.nextAt != 0 && !pl.inFlight { // woke after the close
				a.rep["snipe_missed"]++
				if a.p.ClockDriftV3 && a.p.AdaptiveMargin {
					a.dr.onBid(0, true)
				}
			}
			pl.done = true
		}
	}
}

// snipe: due attempts of the plans (_snipe, auction.py:380-429); returns bids and the next wake-up.
func (a *auction) snipe(o *core.Obs, acts *[]core.Action) int64 {
	now := o.NowMs
	open := map[int64]core.Round{}
	for _, r := range o.Open {
		open[r.ID] = r
	}
	var wake int64
	ids := make([]int64, 0, len(a.plans))
	for id := range a.plans {
		ids = append(ids, id)
	}
	sort.Slice(ids, func(i, j int) bool { return ids[i] < ids[j] })
	cd := a.cooldownMs()
	for _, id := range ids {
		pl := a.plans[id]
		if pl.done || pl.inFlight || pl.nextAt == 0 {
			continue
		}
		if pl.sendSrv > 0 && pl.attempts == 0 { // the clock is re-read while waiting
			pl.nextAt = a.sendAt(pl.sendSrv, float64(now))
		}
		if now < pl.nextAt {
			if wake == 0 || pl.nextAt < wake {
				wake = pl.nextAt
			}
			continue
		}
		st, ok := open[id]
		if !ok || pl.attempts >= 3 || st.Leader == a.w.me {
			pl.done = true
			continue
		}
		if a.lastBid != 0 && float64(now-a.lastBid) < cd { // _attempt sleeps out the cooldown
			pl.nextAt = a.lastBid + int64(cd) + 2
			if wake == 0 || pl.nextAt < wake {
				wake = pl.nextAt
			}
			continue
		}
		amount := max(pl.amount, st.HighBid+a.p.BidIncrement)
		if pl.v2 {
			amount = a.snipeAmount(pl, st.HighBid)
		}
		if amount > pl.cap {
			a.rep["bid_skip_over_cap"]++
			pl.done = true
			continue
		}
		pl.attempts++
		pl.inFlight = true
		pl.nextAt = 0
		pl.sentAt = now
		a.lastBid = now
		*acts = append(*acts, core.Action{Kind: core.Bid, Round: id, Amount: amount, Tag: "r7-bid"})
		a.rep["bids"]++
	}
	return wake
}

// result: the answer to a bid (the branches after _attempt, auction.py:399-427).
func (a *auction) result(o *core.Obs, r core.Result) {
	pl := a.plans[r.Action.Round]
	if pl == nil || !pl.inFlight {
		return
	}
	pl.inFlight = false
	if a.p.AdaptiveMargin {
		a.dr.onBid(float64(o.NowMs-pl.sentAt), r.Code == "ROUND_EXPIRED") // the measured bid round trip
	}
	if r.OK {
		pl.done = true
		return
	}
	now := float64(o.NowMs)
	off := a.serverOffsetAt(now)
	rtt := a.p.RTTMs
	left := float64(pl.endsAt) - (now - off)
	cd := a.cooldownMs()
	switch r.Code {
	case "BID_TOO_LOW":
		if left < cd+rtt+a.p.SnipeMinLeadMs {
			pl.done = true
			return
		}
		pl.amount = pl.cap
		pl.nextAt = o.NowMs
	case "RATE_LIMITED":
		wait := float64(r.RetryMs)
		if wait == 0 {
			wait = cd
		}
		if left < wait+rtt+a.p.SnipeMinLeadMs {
			pl.done = true
			return
		}
		a.lastBid = int64(now + wait - cd)
		pl.nextAt = o.NowMs
	case "ROUND_EXPIRED":
		if !a.p.AdaptiveMargin {
			a.p.SnipeMarginMs = math.Min(600, a.p.SnipeMarginMs+60)
		}
		pl.done = true
	case "INSUFFICIENT_FUNDS":
		a.refreshBalances()
		pl.cap = min(pl.cap, a.w.balance)
		pl.amount = min(pl.amount, pl.cap)
		high := a.seen[pl.round].HighBid
		if pl.amount <= high {
			pl.done = true
			return
		}
		pl.nextAt = o.NowMs
	default:
		pl.done = true
	}
	if pl.attempts >= 3 {
		pl.done = true
	}
}
