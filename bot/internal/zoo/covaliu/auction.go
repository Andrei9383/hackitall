package covaliu

import (
	"hash/fnv"
	"math"
	"sort"
)

// Port of covaliu's spicebot/internal/strat/auction.go (@ d9ff9a4 for the helpers, @ 13e49ff for BidAmountOpts and
// the knobs added since; line numbers are theirs) and strat/auction_plan.go @ 13e49ff. The only change: the token
// share 0.05 (auction.go:470 @13e49ff) is Params.TokenFrac (default 0.05) so perturbed copies can move it.

// auctionView is their AuctionView (types.go:124-149): what the brain sees when it decides a round.
type auctionView struct {
	StoreID       int64
	HighBid       int64
	Leader        string
	Me            string
	Balance       int64
	MyStores      int
	RoundsLeft    int // including this one
	TotalStores   int
	Remaining     []int64 // stores not yet auctioned, including this one
	Owned         map[string]int
	Participants  []string
	Zones         []zoneInfo
	Stores        map[int64]*storeInfo
	Params        gameParams
	RivalBalances map[string]int64 // empty = unknown
	WeakTeams     map[string]bool  // live: intel from earlier rounds, else the in-auction detection (LiveWeak)
}

// storeValue (auction.go:54-64): counts(id) says whether a store of the zone takes a share (nil = all do).
func storeValue(stores map[int64]*storeInfo, zones []zoneInfo, sid int64, counts func(int64) bool) float64 {
	if counts == nil {
		return storeValueW(stores, zones, sid, nil)
	}
	return storeValueW(stores, zones, sid, func(id int64) float64 {
		if counts(id) {
			return 1
		}
		return 0
	})
}

// storeValueW (auction.go:69-112): expected customers per tick if every store of its zones were owned with
// equal ratings, capped by what the shelf can turn over (shelf / 1.5 / 0.75).
func storeValueW(stores map[int64]*storeInfo, zones []zoneInfo, sid int64, weight func(int64) float64) float64 {
	st := stores[sid]
	if st == nil {
		return 0
	}
	v := 0.0
	for _, zid := range st.Zones {
		for i := range zones {
			if zones[i].ID == zid {
				n := float64(len(zones[i].Stores))
				if weight != nil {
					n = 1
					for _, x := range zones[i].Stores {
						if x != sid {
							n += weight(x)
						}
					}
				}
				if n < 1 {
					n = 1
				}
				v += float64(zones[i].Pop) / n
			}
		}
	}
	if v == 0 { // zones unknown: assume an average store
		tot, cnt := 0.0, 0
		for i := range zones {
			tot += float64(zones[i].Pop)
		}
		cnt = len(stores)
		if cnt > 0 {
			v = tot / float64(cnt)
		}
	}
	if st.Shelf > 0 {
		maxTurn := float64(st.Shelf) / 1.5 / 0.75
		v = math.Min(v, maxTurn)
	}
	return v
}

// guaranteedBid (auction.go:117-147): the smallest bid nobody else can beat = max(balance of every rival that
// may still win a store, high bid) + 1. ok=false when balances are unknown or one such rival is missing.
func guaranteedBid(v auctionView, maxStores int) (int64, bool) {
	if len(v.RivalBalances) == 0 {
		return 0, false
	}
	top := v.HighBid
	check := func(team string) bool {
		if team == v.Me || v.Owned[team] >= maxStores {
			return true
		}
		b, ok := v.RivalBalances[team]
		if !ok {
			return false
		}
		if b > top {
			top = b
		}
		return true
	}
	if len(v.Participants) > 0 {
		for _, p := range v.Participants {
			if !check(p) {
				return 0, false
			}
		}
	} else {
		for p := range v.RivalBalances {
			check(p)
		}
	}
	return top + 1, true
}

// jitterFor (auction.go:149-156): 1..maxJ from an FNV-32a hash of the team name.
func jitterFor(name string, maxJ int64) int64 {
	if maxJ <= 0 {
		return 0
	}
	h := fnv.New32a()
	h.Write([]byte(name))
	return 1 + int64(h.Sum32()%uint32(maxJ))
}

func maxStoresOf(v auctionView) int {
	if v.Params.MaxStoresPerTeam <= 0 {
		return 2
	}
	return v.Params.MaxStoresPerTeam
}

// bidAmount is BidAmountOpts (strat/auction.go:223-491 @13e49ff) with the AuctionOpts taken from Params. Line
// numbers in this function are theirs at 13e49ff.
func (b *brain) bidAmount(v auctionView) int64 {
	c := &b.Cfg
	maxStores := maxStoresOf(v)
	myMax := maxStores // 228-231
	if c.MaxWant > 0 && c.MaxWant < myMax {
		myMax = c.MaxWant
	}
	if v.MyStores >= myMax || v.Leader == v.Me {
		return 0
	}
	need := myMax - v.MyStores
	spend := v.Balance - c.AuctionReserve
	if spend < 0 {
		spend = 0
	}

	var counts func(int64) bool
	left := make(map[int64]bool, len(v.Remaining))
	for _, id := range v.Remaining {
		left[id] = true
	}
	if c.SoldOnly && len(v.Remaining) > 0 {
		counts = func(id int64) bool {
			if left[id] {
				return true
			}
			s := v.Stores[id]
			return s == nil || s.Owner != ""
		}
	}
	value := func(sid int64) float64 { return storeValue(v.Stores, v.Zones, sid, counts) }
	if c.InferWeak { // 256-263 (IgnoreWeakList is a test switch of theirs: not ported)
		v.WeakTeams = inferWeak(v, v.WeakTeams)
	}
	weakOwned := 0 // 264-271: Neighbor waits until weak teams own NeighborMin stores
	if c.NeighborMin > 0 {
		for _, s := range v.Stores {
			if s != nil && s.Owner != "" && v.WeakTeams[s.Owner] {
				weakOwned++
			}
		}
	}
	neighborOn := c.Neighbor && len(v.Remaining) > 0 && weakOwned >= c.NeighborMin // 272-295
	if neighborOn || (c.ExpectSold && len(v.Remaining) > 0) {
		weakW := c.WeakW
		if weakW <= 0 {
			weakW = 0.1
		}
		leftW := func(int64) float64 { return 1 }
		if c.ExpectSold {
			leftW = sellProb(v, left, c.ExpectPrior)
		}
		weight := func(id int64) float64 {
			s := v.Stores[id]
			switch {
			case left[id] || s == nil:
				return leftW(id)
			case s.Owner == "":
				return 0
			case neighborOn && v.WeakTeams[s.Owner]:
				return weakW
			}
			return 1
		}
		value = func(sid int64) float64 { return storeValueW(v.Stores, v.Zones, sid, weight) }
	}
	if c.Monopoly > 0 && v.MyStores > 0 { // 296-332
		base := value
		value = func(sid int64) float64 {
			x := base(sid)
			st := v.Stores[sid]
			if st == nil {
				return x
			}
			for _, zid := range st.Zones {
				for i := range v.Zones {
					if v.Zones[i].ID != zid {
						continue
					}
					ours, rivals := 0, 0
					for _, y := range v.Zones[i].Stores {
						if y == sid {
							continue
						}
						s := v.Stores[y]
						switch {
						case s != nil && s.Owner == v.Me:
							ours++
						case left[y] || s == nil || s.Owner != "":
							rivals++
						}
					}
					if ours > 0 {
						x += c.Monopoly * float64(v.Zones[i].Pop) / float64(1+rivals)
					}
				}
			}
			return x
		}
	}
	if c.MultiZone > 0 { // 333-342
		base := value
		value = func(sid int64) float64 {
			x := base(sid)
			if st := v.Stores[sid]; st != nil && len(st.Zones) >= 2 {
				x *= 1 + c.MultiZone
			}
			return x
		}
	}
	val := value(v.StoreID)
	var vals []float64
	better := 0
	for _, sid := range v.Remaining {
		x := value(sid)
		vals = append(vals, x)
		if sid != v.StoreID && (x > val || (x == val && sid < v.StoreID)) {
			better++
		}
	}
	if len(vals) == 0 {
		vals = []float64{val}
	}
	mean := 0.0
	for _, x := range vals {
		mean += x
	}
	mean /= float64(len(vals))
	q := 1.0
	if mean > 0 {
		q = val / mean
	}
	sort.Float64s(vals)
	rank := sort.SearchFloat64s(vals, val)
	quant := float64(rank) / float64(len(vals))

	G, known := guaranteedBid(v, maxStores)
	sure := known && G <= v.Balance

	skipQ, shareBase, shareHi := c.SkipQuantile, c.ShareBase, c.ShareHi
	// HardScarce (0b07128, auction.go:399-408 @c4d3c06): with kappa = teams x maxStores / stores >= HardScarceK the
	// scarce profile bids harder, alpha rises and the failsafe starts earlier.
	alpha, failFrac := c.Alpha, c.FailsafeFrac
	scShareBase, scShareHi := c.ScarceShareBase, c.ScarceShareHi
	if c.HardScarceK > 0 && v.TotalStores > 0 && len(v.Participants) > 0 &&
		float64(len(v.Participants)*maxStores)/float64(v.TotalStores) >= c.HardScarceK {
		scShareBase, scShareHi = orDef(c.HardShareBase, 0.5), orDef(c.HardShareHi, 0.65)
		alpha, failFrac = orDef(c.HardAlpha, 0.9), orDef(c.HardFailsafeFrac, 0.35)
	}
	if len(v.Participants) > 0 && v.RoundsLeft > 0 {
		others := 0
		for _, p := range v.Participants {
			if p != v.Me {
				others += max(0, maxStores-v.Owned[p])
			}
		}
		if ratio := float64(others) / float64(v.RoundsLeft); ratio > c.ScarceRatio {
			skipQ, shareBase, shareHi = c.ScarceSkip, scShareBase, scShareHi
		}
	}

	othersWithout := 0
	for _, p := range v.Participants {
		if p != v.Me && v.Owned[p] == 0 {
			othersWithout++
		}
	}
	failsafeRounds := int(math.Ceil(failFrac * float64(max(v.TotalStores, 1))))
	failsafe := v.MyStores == 0 && (v.RoundsLeft <= max(3, failsafeRounds) ||
		(len(v.Participants) > 0 && v.RoundsLeft <= othersWithout+c.FailsafeMargin))
	if failsafe && c.ExactFailsafe && sure {
		return G
	}
	if c.LateOnly > 0 && !failsafe && float64(v.RoundsLeft) > c.LateOnly*float64(max(v.TotalStores, 1)) { // 403-405
		return 0
	}
	patient := c.AdaptivePatience && selectiveField(v, c) // 406

	if c.ZonePlan > 0 && !failsafe { // 408-434
		if zid, best := zonePlan(v, left, need, value); zid != 0 {
			if !inZone(v, v.StoreID, zid) {
				skip := c.ZonePlanSkip
				if skip <= 0 {
					skip = 1.5
				}
				if val < skip*best {
					return 0
				}
			} else {
				W := c.ZonePlan * float64(spend)
				if sure && float64(G) <= W {
					return G
				}
				amt := int64(max(float64(v.HighBid+1), W)) + jitterFor(v.Me, c.Jitter)
				amt = min(amt, v.Balance)
				if c.ExactCap && known {
					amt = min(amt, G)
				}
				if amt <= v.HighBid || amt < 1 {
					return 0
				}
				return amt
			}
		}
	}

	if !failsafe && c.GuarFrac > 0 && sure && float64(G)*float64(need) <= c.GuarFrac*float64(spend) {
		if better < need {
			return G
		}
		return 0
	}

	var W float64
	skipBid := false
	switch {
	case failsafe:
		W = float64(v.Balance - c.FailsafeKeep)
	case need == 1 && v.RoundsLeft <= 2:
		W = float64(spend)
	default:
		share := shareBase * q
		if need == 2 {
			share = math.Max(c.ShareLo, math.Min(shareHi, share))
		} else {
			share = math.Max(2*c.ShareLo, math.Min(1, 2*share))
		}
		if patient && c.PatienceShare > 0 {
			share *= c.PatienceShare
		}
		W = float64(spend) * share
		if quant < skipQ && v.RoundsLeft > need*6 {
			if c.NoTokenBid || patient || (c.TokenSecondOnly && v.MyStores == 0) || (c.TokenMinQ > 0 && q < c.TokenMinQ) { // 497 @c4d3c06
				return 0
			}
			W = float64(spend) * c.TokenFrac // their literal 0.05 (470)
			skipBid = true
		}
	}
	if W > float64(v.Balance) {
		W = float64(v.Balance)
	}
	amt := int64(math.Max(float64(v.HighBid+1), alpha*W))
	if float64(amt) > W || amt > v.Balance || amt < 1 {
		return 0
	}
	if !skipBid || c.JitterSkip {
		amt += jitterFor(v.Me, c.Jitter)
	}
	if amt > v.Balance {
		amt = v.Balance
	}
	if c.ExactCap && known && amt > G {
		amt = G
	}
	return amt
}

// selectiveField (strat/auction.go:496-531 @13e49ff): many stores unsold, or sold cheaply, so far.
func selectiveField(v auctionView, c *Params) bool {
	minObs, uThr, pThr := c.PatienceMin, c.PatienceU, c.PatienceP
	if minObs <= 0 {
		minObs = 4
	}
	if uThr <= 0 {
		uThr = 0.3
	}
	if pThr <= 0 {
		pThr = 0.1
	}
	closed := v.TotalStores - v.RoundsLeft
	if closed < minObs || closed <= 0 {
		return false
	}
	sold := 0
	for _, s := range v.Stores {
		if s != nil && s.Owner != "" {
			sold++
		}
	}
	if float64(closed-sold)/float64(closed) >= uThr {
		return true
	}
	start := v.Params.StartingBalance
	if sold == 0 || start <= 0 || len(v.RivalBalances) == 0 {
		return false
	}
	spent := start - v.Balance
	for team, bal := range v.RivalBalances {
		if team != v.Me {
			spent += max(0, start-bal)
		}
	}
	return float64(spent)/float64(sold) <= pThr*float64(start)
}

// inferWeak (strat/auction.go:548-572 @13e49ff): known plus the rivals whose auction spending matches the
// organizers' reference bot (1-2 per store, or 0.3 / 0.51 x the starting balance for one / two stores, +-1 %).
func inferWeak(v auctionView, known map[string]bool) map[string]bool {
	start := v.Params.StartingBalance
	if start <= 0 || len(v.RivalBalances) == 0 {
		return known
	}
	out := make(map[string]bool, len(known)+4)
	for k, x := range known {
		out[k] = x
	}
	near := func(spent int64, frac float64) bool {
		return math.Abs(float64(spent)-frac*float64(start)) <= 0.01*float64(start)
	}
	for team, bal := range v.RivalBalances {
		n := v.Owned[team]
		if team == v.Me || n == 0 {
			continue
		}
		spent := start - bal
		if spent <= int64(2*n) || (n == 1 && near(spent, 0.3)) || (n == 2 && near(spent, 0.51)) {
			out[team] = true
		}
	}
	return out
}

// sellProb (strat/auction.go:577-616 @13e49ff, ExpectSold): the observed chance that a store still to be auctioned
// sells, per half (base value at or above the median, or below), with `prior` virtual sales per half (0 = 3).
func sellProb(v auctionView, left map[int64]bool, prior float64) func(int64) float64 {
	if prior <= 0 {
		prior = 3
	}
	base := map[int64]float64{}
	var all []float64
	for id := range v.Stores {
		x := storeValue(v.Stores, v.Zones, id, nil)
		base[id] = x
		all = append(all, x)
	}
	if len(all) == 0 {
		return func(int64) float64 { return 1 }
	}
	sort.Float64s(all)
	med := all[len(all)/2]
	var sold, closed [2]float64
	for id, s := range v.Stores {
		if left[id] || s == nil {
			continue
		}
		h := 0
		if base[id] >= med {
			h = 1
		}
		closed[h]++
		if s.Owner != "" {
			sold[h]++
		}
	}
	var p [2]float64
	for h := range p {
		p[h] = (sold[h] + prior) / (closed[h] + prior)
	}
	return func(id int64) float64 {
		if base[id] >= med {
			return p[1]
		}
		return p[0]
	}
}

// zonePlan (strat/auction_plan.go:12-44 @13e49ff): with one slot left, the most populous zone where we own a store,
// no rival owns one and some store is still to be auctioned (0 = none), and the best value among those stores.
func zonePlan(v auctionView, left map[int64]bool, need int, value func(int64) float64) (zone int64, best float64) {
	if need != 1 || v.MyStores == 0 {
		return 0, 0
	}
	bestPop := -1
	for i := range v.Zones {
		z := &v.Zones[i]
		mine, rival := false, false
		var open []int64
		for _, sid := range z.Stores {
			s := v.Stores[sid]
			switch {
			case s != nil && s.Owner == v.Me:
				mine = true
			case s != nil && s.Owner != "":
				rival = true
			case left[sid]:
				open = append(open, sid)
			}
		}
		if !mine || rival || len(open) == 0 || z.Pop <= bestPop {
			continue
		}
		bestPop, zone = z.Pop, z.ID
		best = 0
		for _, sid := range open {
			best = max(best, value(sid))
		}
	}
	return zone, best
}

// inZone (strat/auction_plan.go:47-54 @13e49ff).
func inZone(v auctionView, sid, zid int64) bool {
	if s := v.Stores[sid]; s != nil {
		for _, z := range s.Zones {
			if z == zid {
				return true
			}
		}
	}
	return false
}

// sureWin (auction.go:326-333): bidding `amount` now cannot be beaten (>= G and affordable).
func sureWin(v auctionView, amount int64) bool {
	G, ok := guaranteedBid(v, maxStoresOf(v))
	return ok && amount >= G && amount <= v.Balance
}

func orDef(x, def float64) float64 {
	if x > 0 {
		return x
	}
	return def
}
