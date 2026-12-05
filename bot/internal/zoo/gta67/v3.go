package gta67

import (
	"math"
	"sort"

	"hackitall/bot/internal/core"
)

// ---- b0f2f92 (card #119): Ana's pricing and the anti-queue supply helpers ----

// rivalSignals / rivalSheet are learn/rivals.go at b0f2f92: guesses from public observations of consecutive ticks.
type rivalSignals struct {
	PriceAggressive bool
	StockoutLikely  bool
	HeavyBuyer      bool
}

type rivalStat struct {
	owner  string
	rating float64
}

type rivalSheet struct {
	teams   map[string]rivalSignals
	tick    int64
	ratings map[int64]rivalStat
	board   map[string]core.Team
	used    map[int64]int
}

// observe is RivalSheet.Observe (rivals.go:21-27): zones and ratings from the tick's zone-stats, the board from the
// leaderboard, the suppliers' used capacity from GET /suppliers.
func (s *rivalSheet) observe(o *core.Obs, sups []core.Supplier) {
	if s.teams != nil && o.Tick <= s.tick {
		return
	}
	*s = s.next(o, sups)
}

// next is rivals.go:30-87.
func (s rivalSheet) next(o *core.Obs, sups []core.Supplier) rivalSheet {
	tick, ours := o.Tick, o.Me
	adjacent := s.teams != nil && tick == s.tick+1
	n := rivalSheet{tick: tick, teams: map[string]rivalSignals{}, ratings: map[int64]rivalStat{},
		board: map[string]core.Team{}, used: map[int64]int{}}
	capacityUp := false
	for _, sp := range sups {
		n.used[sp.ID] = sp.Used
		if prior, ok := s.used[sp.ID]; ok && sp.Used > prior {
			capacityUp = true
		}
	}
	for _, e := range o.Teams {
		n.board[e.Name] = e
		if e.Name == "" || e.Name == ours {
			continue
		}
		prev, seen := s.board[e.Name]
		n.teams[e.Name] = rivalSignals{HeavyBuyer: adjacent && seen && capacityUp && e.Balance < prev.Balance}
	}
	byID := map[int64]*core.Store{}
	for i := range o.Stores {
		byID[o.Stores[i].ID] = &o.Stores[i]
	}
	for _, z := range o.Zones {
		var zone []rivalStat
		var ids []int64
		for _, id := range z.Stores {
			if st := byID[id]; st != nil {
				zone = append(zone, rivalStat{owner: st.Owner, rating: st.Rating})
				ids = append(ids, id)
			}
		}
		var ownDelta float64
		ownCount := 0
		for i, st := range zone {
			n.ratings[ids[i]] = st
			if prev, ok := s.ratings[ids[i]]; ok && st.owner == ours && prev.owner == ours {
				ownDelta += st.rating - prev.rating
				ownCount++
			}
		}
		for i, st := range zone {
			team := st.owner
			if team == "" || team == ours {
				continue
			}
			r := n.teams[team]
			prev, seen := s.ratings[ids[i]]
			now, have := n.board[team]
			old, had := s.board[team]
			if adjacent && have && had && seen && prev.owner == team {
				delta := st.rating - prev.rating
				stalled := delta < 0 && now.Revenue == old.Revenue
				r.StockoutLikely = r.StockoutLikely || stalled
				if ownCount > 0 {
					gaining := delta > 0 && delta > ownDelta/float64(ownCount) && now.Revenue > old.Revenue
					r.PriceAggressive = r.PriceAggressive || gaining || (stalled && s.teams[team].PriceAggressive)
				}
			}
			n.teams[team] = r
		}
	}
	return n
}

// waiting: rivals that are both price-aggressive and likely out of stock (pricing.go:69-77).
func (s *rivalSheet) waiting() map[string]bool {
	out := map[string]bool{}
	for team, r := range s.teams {
		if r.PriceAggressive && r.StockoutLikely {
			out[team] = true
		}
	}
	return out
}

// competitivePrice is pricing.go:59-106 (b0f2f92): the undercut price, read against the zone, with Ana's weights.
func (s *Strategy) competitivePrice(o *core.Obs, st core.MyStore, e econ, t, T int64, inStock, shared bool) float64 {
	p := e.pStar
	if s.p.Style == "C" && shared {
		p = e.pStar * (1 - s.p.Undercut)
	}
	remaining := 1.0
	if T > 1 {
		remaining = math.Max(0, math.Min(1, float64(T-t)/float64(T-1)))
	}
	var waiting map[string]bool
	if s.p.PrcRivalSheet {
		waiting = s.rivals.waiting()
	}
	weight := 1.0
	if s.p.PrcScaleUndercut || s.p.PrcSolo || len(waiting) > 0 {
		share, known := sharedDemandShare(o, st.ID, waiting)
		if known && share == 0 {
			weight = 0
		}
		if s.p.PrcScaleUndercut && s.p.Style == "C" {
			if known {
				weight = share
			}
			weight *= remaining
		}
	}
	if weight == 0 {
		s.mult[st.ID] = 1
		s.prevRating[st.ID] = st.Rating
		s.rep["price_solo_ticks"]++
		return e.pStar
	}
	signal := inStock
	if s.p.PrcDamped && remaining <= s.p.PrcLateFraction && st.Rating < s.prevRating[st.ID] {
		signal = false
	}
	p = s.readZonePrice(o, st, p, e.cEff, e.R, signal, shared)
	if weight < 1 {
		p = e.pStar + (p-e.pStar)*weight
	}
	return p
}

// sharedDemandShare: the share of this store's customers in zones with a rival not in waiting (pricing.go:181-212).
func sharedDemandShare(o *core.Obs, id int64, waiting map[string]bool) (float64, bool) {
	byID := map[int64]*core.Store{}
	for i := range o.Stores {
		byID[o.Stores[i].ID] = &o.Stores[i]
	}
	var total, competitive float64
	for _, z := range o.Zones {
		var own, sum float64
		rival := false
		for _, sid := range z.Stores {
			st := byID[sid]
			if st == nil || st.Owner == "" {
				continue
			}
			sum += st.Rating
			if sid == id {
				own = st.Rating
			}
			if st.Owner != o.Me && !waiting[st.Owner] {
				rival = true
			}
		}
		if sum <= 0 || own <= 0 {
			continue
		}
		c := float64(z.Population) * own / sum
		total += c
		if rival {
			competitive += c
		}
	}
	if total == 0 {
		return 0, false
	}
	return competitive / total, true
}

// cheapestEffective is cheapestFree ranked by the price we would offer (supply.go:177-200).
func cheapestEffective(sups []core.Supplier, ordered map[int64]int, want int, contested map[int64]bool, premium float64) *core.Supplier {
	eff := func(sp core.Supplier) float64 {
		if contested[sp.ID] {
			return math.Ceil(float64(sp.Price) * (1 + premium))
		}
		return float64(sp.Price)
	}
	free := func(sp core.Supplier) int { return sp.Capacity - sp.Used - ordered[sp.ID] }
	sorted := append([]core.Supplier{}, sups...)
	sort.SliceStable(sorted, func(i, j int) bool {
		if ei, ej := eff(sorted[i]), eff(sorted[j]); ei != ej {
			return ei < ej
		}
		return free(sorted[i]) > free(sorted[j])
	})
	for i := range sorted {
		if free(sorted[i]) >= want {
			return &sorted[i]
		}
	}
	return nil
}

// recentlyStuck: suppliers where one of our contracts got stuck QUEUED in the last mem ticks (supply.go:203-214).
func recentlyStuck(stuckAt map[int64]int64, t int64, mem int) map[int64]bool {
	out := map[int64]bool{}
	if mem <= 0 {
		return out
	}
	for id, at := range stuckAt {
		if t-at <= int64(mem) {
			out[id] = true
		}
	}
	return out
}

// withQueued counts queued demand as used capacity (supply.go:218-225). Queued is -1 when the game hides it
// (their QueuedQuantity is then 0).
func withQueued(sups []core.Supplier) []core.Supplier {
	out := append([]core.Supplier(nil), sups...)
	for i := range out {
		out[i].Used = min(out[i].Capacity, out[i].Used+max(0, out[i].Queued))
	}
	return out
}

// stuckRate: share of our recent orders that got stuck (supply.go:228-233).
func stuckRate(stuck, submitted float64) float64 {
	if submitted < 0.5 {
		return 0
	}
	return math.Min(1, stuck/submitted)
}

// adaptPremium: +20% while more than 15% of orders get stuck, -10% under 5%, in [base/4, max] (supply.go:238-252).
func adaptPremium(cur, stuckEMA, subEMA, base, maxP float64) float64 {
	if maxP <= 0 {
		maxP = 0.5
	}
	if cur <= 0 {
		cur = base
	}
	switch r := stuckRate(stuckEMA, subEMA); {
	case r > 0.15:
		cur *= 1.2
	case r < 0.05:
		cur *= 0.9
	}
	return math.Max(base/4, math.Min(maxP, cur))
}

// shareOfFree: order only part of a supplier's free capacity, at least 1 (supply.go:256-261).
func shareOfFree(free int, share float64) int {
	if share <= 0 || share >= 1 {
		return free
	}
	return max(1, min(free, int(float64(free)*share)))
}

// tickAllowance splits what is left of the tick's stock budget over the stores still to order (supply.go:400-408).
func tickAllowance(left float64, storesLeft int) float64 {
	if left <= 0 {
		return 0
	}
	if storesLeft <= 1 {
		return left
	}
	return left / float64(storesLeft)
}

// overflowVictim: with the shelf at least frac full, the store's ACTIVE contract with the most ticks still to deliver
// (more than 2) (supply.go:413-429).
func overflowVictim(cs []core.Contract, store int64, inv, shelf int, frac float64, t int64, skip map[int64]bool) (int64, bool) {
	if frac <= 0 || shelf <= 0 || float64(inv) < frac*float64(shelf) {
		return 0, false
	}
	var best int64
	bestLeft := int64(2)
	found := false
	for _, c := range cs {
		if c.StoreID != store || c.Status != core.Active || skip[c.ID] {
			continue
		}
		if left := c.EndTick - t; left > bestLeft {
			best, bestLeft, found = c.ID, left, true
		}
	}
	return best, found
}
