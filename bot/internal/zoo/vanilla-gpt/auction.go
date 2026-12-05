package vanillagpt

import (
	"math"
	"sort"

	"hackitall/bot/internal/core"
)

type bidAttempt struct {
	amount, seenHigh int64
	accepted         bool
	retry            bool
}

type storeValue struct {
	profit float64
	units  float64
}

func (s *strategy) auction(o *core.Obs) ([]core.Action, int64) {
	average, cheapest, capacity := wholesale(o)
	reservation := positive(average*core.DefElasticityK, 60.0)
	var actions []core.Action
	if s.priceTick != o.Tick {
		s.priceTick = o.Tick
		clear(s.priced)
	}
	for _, store := range o.Mine {
		if store.Price <= 0 && s.priced[store.ID] == 0 {
			price := retailPrice((reservation + float64(cheapest)) / 2)
			actions = append(actions, core.Action{Kind: core.SetPrice, Store: store.ID, Price: price})
			s.priced[store.ID] = price
		}
	}
	for _, result := range o.Results {
		if result.Action.Kind != core.Bid {
			continue
		}
		attempt, exists := s.bids[result.Action.Round]
		if !exists || attempt.amount != result.Action.Amount {
			continue
		}
		attempt.accepted = result.OK || result.Code == "ALREADY_LEADING"
		attempt.retry = result.RetryMs > 0
		s.bids[result.Action.Round] = attempt
		if result.RetryMs > 0 {
			s.nextBid = max(s.nextBid, o.NowMs+result.RetryMs)
		}
	}

	storeCap := positive(o.Set.MaxStores, 2)
	owned := make(map[int64]bool)
	for _, store := range o.Mine {
		owned[store.ID] = true
	}
	for _, store := range o.Stores {
		if o.Me != "" && store.Owner == o.Me {
			owned[store.ID] = true
		}
	}
	committed := int64(0)
	for _, round := range o.Open {
		if s.leading(o, round) {
			committed += max(round.HighBid, s.bids[round.ID].amount)
			owned[round.StoreID] = true
		}
	}
	if len(owned) >= storeCap || len(o.Open) == 0 {
		return actions, 0
	}

	closed := make(map[int64]bool, len(o.Closed))
	for _, round := range o.Closed {
		closed[round.StoreID] = true
		delete(s.bids, round.ID)
	}
	minBid := positive(o.Set.MinBid, int64(1))
	maxBid := positive(o.Set.MaxBid, int64(1_000_000))
	cooldown := positive(o.Set.BidCooldownMs, int64(500))
	poll := positive(o.Set.PollIntervalMs, int64(250))
	roundMs := 1000 * int64(positive(o.Set.RoundSeconds, 10))
	lead := positive(s.params.BidLeadMs, min(int64(900), max(int64(425), poll+175)))
	lead = min(lead, max(int64(240), roundMs/2))
	spacing := cooldown + 25

	values, typical := auctionValues(o, owned, closed, reservation, average, capacity)
	remaining := max(len(o.Open), len(o.Stores)-len(closed))
	progress := float64(len(closed)) / float64(max(1, len(o.Stores)-1))
	qualified := len(owned) > 0
	urgent := !qualified && remaining <= max(2, len(o.Stores)/6)
	noTrading := o.Set.MaxContractDur == 1 || (o.Set.MaxContractDur == 0 && o.Set.PlayingTicks > 0 &&
		float64(o.Set.PlayingTicks)*core.DefMaxDurFraction < 2)
	if noTrading && qualified {
		return actions, 0
	}
	cash := max(int64(0), o.Balance-committed)
	starting := positive(o.Set.StartingBalance, o.Balance)
	if cash <= 0 {
		return actions, 0
	}

	open := append([]core.Round(nil), o.Open...)
	sort.Slice(open, func(i, j int) bool {
		a, b := values[open[i].StoreID], values[open[j].StoreID]
		if a.profit != b.profit {
			return a.profit > b.profit
		}
		if open[i].EndsAtMs != open[j].EndsAtMs {
			return open[i].EndsAtMs < open[j].EndsAtMs
		}
		return open[i].ID < open[j].ID
	})
	var wake int64
	for rank, round := range open {
		if s.leading(o, round) || closed[round.StoreID] || round.EndsAtMs-o.NowMs <= 55 {
			continue
		}
		value, known := values[round.StoreID]
		if !known {
			value = typical
		}
		threshold := typical.profit * bounded(1.48-0.90*progress, 0.58, 1.48)
		if qualified {
			threshold = typical.profit * bounded(1.30-0.75*progress, 0.55, 1.30)
		}
		if !noTrading && value.profit < threshold && !urgent && remaining > storeCap-len(owned) {
			continue
		}

		reserve := int64(2.2 * positive(float64(cheapest), reservation/3) * value.units)
		reserve = max(reserve, starting/12)
		portfolio := int64(float64(starting)*s.params.BidBudget) - (starting - o.Balance) - committed
		economic := int64(value.profit * float64(max(0, forecastLength(o)-2)) * 0.70)
		if !qualified {
			economic = max(economic, minBid)
			if urgent {
				economic = max(economic, starting/3)
			}
		}
		limit := min(maxBid, economic, cash-reserve, portfolio)
		if noTrading {
			// A one-tick contract expires before activation. Seek a cheap
			// qualification, letting more contested rounds pass early.
			limit = min(maxBid, cash, max(minBid, int64(float64(starting)*math.Pow(progress, 2)*0.45)))
		}
		if !qualified {
			limit = max(limit, min(minBid, min(cash, maxBid)))
		}

		required := max(minBid, round.HighBid+1)
		previous, attempted := s.bids[round.ID]
		if attempted && round.HighBid <= previous.seenHigh {
			if !previous.retry {
				continue
			}
			required = max(required, previous.amount+1)
		}
		if required > limit {
			continue
		}

		// In a parallel batch, schedule bids for the best eligible stores first.
		bidAt := round.EndsAtMs - lead
		if o.Set.Parallel || len(open) > 1 {
			freeSlots := storeCap - len(owned)
			bidAt -= int64(max(0, freeSlots-1-rank)) * spacing
		}
		bidAt = max(bidAt, s.nextBid)
		if bidAt > o.NowMs {
			if bidAt < round.EndsAtMs-55 && (wake == 0 || bidAt < wake) {
				wake = bidAt
			}
			continue
		}

		amount := required
		if round.HighBid > 0 {
			// Small jumps give a stale snapshot room for an intervening bid.
			jump := max(int64(1), min(max(int64(1), minBid/8), round.HighBid/40))
			jump = max(jump, min(round.HighBid/45, starting/160))
			if urgent {
				jump = max(jump, min(round.HighBid/6, starting/45))
			}
			amount = min(limit, max(required, round.HighBid+jump))
		}
		s.bids[round.ID] = bidAttempt{amount: amount, seenHigh: round.HighBid}
		s.nextBid = o.NowMs + spacing
		actions = append([]core.Action{{Kind: core.Bid, Round: round.ID, Amount: amount}}, actions...)
		return actions, s.nextBid
	}
	return actions, wake
}

func (s *strategy) leading(o *core.Obs, round core.Round) bool {
	if o.Me != "" && round.Leader == o.Me {
		return true
	}
	attempt := s.bids[round.ID]
	return attempt.accepted && round.HighBid < attempt.amount
}

func auctionValues(o *core.Obs, ours, closed map[int64]bool, reservation, average float64, capacity int) (map[int64]storeValue, storeValue) {
	storeZones := zoneMembership(o)
	total := max(1, len(o.Stores))
	teamCount := len(o.Teams)
	expectedOwners := total
	if teamCount > 0 {
		expectedOwners = min(total, max(1, teamCount*positive(o.Set.MaxStores, 2)))
	}
	ownership := float64(expectedOwners) / float64(total)
	unseen, knownEdges, knownStores := 0, 0, 0
	var meanShelf float64
	var shelves int
	for _, store := range o.Stores {
		if store.Shelf > 0 {
			meanShelf += float64(store.Shelf)
			shelves++
		}
		if store.ZonesKnown || len(storeZones[store.ID]) != 0 {
			knownStores++
			knownEdges += len(storeZones[store.ID])
		} else if store.Owner == "" && !closed[store.ID] {
			unseen++
		}
	}
	meanShelf /= float64(max(1, shelves))
	edgePrior := (4*1.5 + float64(knownEdges)) / float64(4+knownStores)
	initialRating := core.DefInitialRating
	for _, store := range o.Stores {
		if store.Rating > 0 {
			initialRating = store.Rating
			break
		}
	}
	zoneRivals := make(map[int64]float64, len(o.Zones))
	zoneOurs := make(map[int64]float64, len(o.Zones))
	for _, store := range o.Stores {
		for _, zone := range storeZones[store.ID] {
			switch {
			case ours[store.ID]:
				zoneOurs[zone] += positive(store.Rating, initialRating)
			case store.Owner != "":
				zoneRivals[zone] += positive(store.Rating, initialRating)
			case !closed[store.ID]:
				zoneRivals[zone] += ownership * initialRating
			}
		}
	}

	wholesaleCost := positive(average, reservation/3) * 1.05
	typicalPool := 0.0
	populations := make(map[int64]int, len(o.Zones))
	for _, zone := range o.Zones {
		populations[zone.ID] = zone.Population
		typicalPool += float64(zone.Population) / float64(expectedOwners)
		zoneRivals[zone.ID] += float64(unseen) * ownership * initialRating *
			min(1, edgePrior/float64(max(1, len(o.Zones))))
	}
	supplyLimit := math.Inf(1)
	if capacity > 0 {
		supplyLimit = float64(capacity) * min(1.0, 1.85/float64(expectedOwners))
	}
	evaluate := func(customers, shelf float64) storeValue {
		pool := customers * core.DefDemandPerCustomer
		if pool <= 0 {
			return storeValue{}
		}
		ceiling := min(supplyLimit, positive(shelf, pool))
		price := max((reservation+wholesaleCost)/2, reservation*(1-ceiling/pool))
		units := max(0, min(ceiling, pool*(1-price/reservation)))
		return storeValue{profit: units * max(0, price-wholesaleCost), units: units}
	}
	typical := evaluate(typicalPool, meanShelf)
	values := make(map[int64]storeValue, total)
	for _, store := range o.Stores {
		if ours[store.ID] || closed[store.ID] {
			continue
		}
		members := storeZones[store.ID]
		if len(members) == 0 && !store.ZonesKnown {
			values[store.ID] = evaluate(typicalPool, positive(float64(store.Shelf), meanShelf))
			continue
		}
		var customers float64
		rating := positive(store.Rating, initialRating)
		for _, id := range members {
			rivals := zoneRivals[id]
			if store.Owner == "" {
				rivals = max(0, rivals-ownership*initialRating)
			}
			already := zoneOurs[id]
			share := rating / (already + rivals + rating)
			// An overlapping holding dilutes demand we already own. Keep a
			// diversification value for a second shelf and a separate price.
			if already > 0 {
				share *= 0.25 + 0.75*rivals/(already+rivals)
			}
			customers += share * float64(populations[id])
		}
		values[store.ID] = evaluate(customers, positive(float64(store.Shelf), meanShelf))
	}
	return values, typical
}

func zoneMembership(o *core.Obs) map[int64][]int64 {
	members := make(map[int64][]int64, len(o.Stores))
	for _, store := range o.Stores {
		members[store.ID] = append([]int64(nil), store.Zones...)
	}
	for _, zone := range o.Zones {
		for _, id := range zone.Stores {
			known := false
			for _, existing := range members[id] {
				known = known || existing == zone.ID
			}
			if !known {
				members[id] = append(members[id], zone.ID)
			}
		}
	}
	return members
}
