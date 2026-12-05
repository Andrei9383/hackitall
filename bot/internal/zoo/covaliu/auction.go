package covaliu

import (
	"hash/fnv"
	"math"
	"sort"
)

// Port of covaliu's spicebot/internal/strat/auction.go @ d9ff9a4 (line numbers below are theirs). The only
// change: the token share 0.05 (line 299) is Params.TokenFrac (default 0.05) so perturbed copies can move it.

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
	WeakTeams     map[string]bool  // never filled live unless --intel: Neighbor is OFF anyway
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

// bidAmount is BidAmountOpts (auction.go:165-320) with the AuctionOpts taken from Params.
func (b *brain) bidAmount(v auctionView) int64 {
	c := &b.Cfg
	maxStores := maxStoresOf(v)
	if v.MyStores >= maxStores || v.Leader == v.Me {
		return 0
	}
	need := maxStores - v.MyStores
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
	weakOwned := 0 // 8a00ea1 auction.go:232-239: Neighbor waits until weak teams own NeighborMin stores
	if c.NeighborMin > 0 {
		for _, s := range v.Stores {
			if s != nil && s.Owner != "" && v.WeakTeams[s.Owner] {
				weakOwned++
			}
		}
	}
	if c.Neighbor && len(v.Remaining) > 0 && weakOwned >= c.NeighborMin {
		weakW := c.WeakW
		if weakW <= 0 {
			weakW = 0.1
		}
		weight := func(id int64) float64 {
			s := v.Stores[id]
			switch {
			case left[id] || s == nil:
				return 1
			case s.Owner == "":
				return 0
			case v.WeakTeams[s.Owner]:
				return weakW
			}
			return 1
		}
		value = func(sid int64) float64 { return storeValueW(v.Stores, v.Zones, sid, weight) }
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
	if len(v.Participants) > 0 && v.RoundsLeft > 0 {
		others := 0
		for _, p := range v.Participants {
			if p != v.Me {
				others += max(0, maxStores-v.Owned[p])
			}
		}
		if ratio := float64(others) / float64(v.RoundsLeft); ratio > c.ScarceRatio {
			skipQ, shareBase, shareHi = c.ScarceSkip, c.ScarceShareBase, c.ScarceShareHi
		}
	}

	othersWithout := 0
	for _, p := range v.Participants {
		if p != v.Me && v.Owned[p] == 0 {
			othersWithout++
		}
	}
	failsafeRounds := int(math.Ceil(c.FailsafeFrac * float64(max(v.TotalStores, 1))))
	failsafe := v.MyStores == 0 && (v.RoundsLeft <= max(3, failsafeRounds) ||
		(len(v.Participants) > 0 && v.RoundsLeft <= othersWithout+c.FailsafeMargin))
	if failsafe && c.ExactFailsafe && sure {
		return G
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
		W = float64(spend) * share
		if quant < skipQ && v.RoundsLeft > need*6 {
			W = float64(spend) * c.TokenFrac
			skipBid = true
		}
	}
	if W > float64(v.Balance) {
		W = float64(v.Balance)
	}
	amt := int64(math.Max(float64(v.HighBid+1), c.Alpha*W))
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

// sureWin (auction.go:326-333): bidding `amount` now cannot be beaten (>= G and affordable).
func sureWin(v auctionView, amount int64) bool {
	G, ok := guaranteedBid(v, maxStoresOf(v))
	return ok && amount >= G && amount <= v.Balance
}
