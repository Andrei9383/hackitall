package vanillageminiv2

import (
	"math"
	"sort"

	"hackitall/bot/internal/core"
)

type storeEval struct {
	storeID     int64
	estCust     float64
	qualRatio   float64
	grossProfit int64
	isSuper     bool
	isOverlap   bool
	completesM  bool
}

type evalCtx struct {
	wi         *worldIndex
	resPrice   float64
	minCost    int64
	effCost    float64
	pProfit    int64
	T          int
	effTicks   int
	unitMargin float64
	avgCust    float64
}

func (s *Strategy) newEvalCtx(o *core.Obs) *evalCtx {
	wi := s.worldIdx(o)
	wi.ensureAuction(o)
	resPrice, minCost := s.reservationPrice(o)
	maxDur := s.effectiveMaxDur(o)
	effCost := float64(minCost+1) * s.effUnitCostMult(maxDur)
	pProfit := int64(math.Round((resPrice + effCost) / 2.0))
	if pProfit <= minCost {
		pProfit = minCost + 1
	}
	T := s.effectivePlayingTicks(o)
	unitMargin := float64(pProfit) - effCost
	if unitMargin < 1 {
		unitMargin = 1
	}
	return &evalCtx{
		wi:         wi,
		resPrice:   resPrice,
		minCost:    minCost,
		effCost:    effCost,
		pProfit:    pProfit,
		T:          T,
		effTicks:   maxInt(1, T-2),
		unitMargin: unitMargin,
		avgCust:    wi.mapAvgCust / math.Max(0.25, wi.buyProb),
	}
}

func (s *Strategy) evaluateStore(o *core.Obs, storeID int64) storeEval {
	return s.evaluateStoreCtx(o, storeID, s.newEvalCtx(o))
}

func (s *Strategy) evaluateStoreCtx(o *core.Obs, storeID int64, ctx *evalCtx) storeEval {
	wi := ctx.wi
	var cbuf [4]int
	var zbuf [4]int64
	custs, zids, hasRivals := s.estimateCustomersWithIdx(o, storeID, true, wi, cbuf[:0], zbuf[:0])
	totalCust := 0
	for _, c := range custs {
		totalCust += c
	}

	T := ctx.T
	isOverlap := false
	completesMonopoly := false
	effCust := 0.0
	for i, c := range custs {
		mult := 1.0
		if i < len(zids) && zids[i] > 0 && wi.ownedZones[zids[i]] > 0 {
			z := wi.zoneByID[zids[i]]
			if wi.mapFull && len(z.Stores) > 0 && wi.ownedZones[zids[i]]+1 >= len(z.Stores) {
				completesMonopoly = true
				mult = 1.08
			} else {
				// Cannibalization penalty: owning 2 stores in same contested zone reduces rating upside.
				isOverlap = true
				if T >= 120 {
					mult = 0.88
				} else {
					mult = 0.94
				}
			}
		}
		effCust += float64(c) * mult
	}

	estUnits := s.willingForCusts(custs, ctx.pProfit, ctx.resPrice)
	if totalCust > 0 && effCust != float64(totalCust) {
		estUnits = int(math.Round(float64(estUnits) * (effCust / float64(totalCust))))
	}
	shelf := 0
	if st, ok := wi.storeByID[storeID]; ok {
		shelf = st.Shelf
	}
	if shelf > 0 && estUnits > shelf {
		estUnits = shelf
	}
	if estUnits <= 0 {
		estUnits = 10
	}

	// In longer games, active rating growth gives ~15-30% extra average customer share in contested zones.
	ratingUpside := 1.0
	if hasRivals && T >= 100 {
		ratingUpside = 1.0 + math.Min(0.28, float64(T-80)/800.0)
	}
	grossProfit := int64(math.Round(float64(estUnits) * ctx.unitMargin * float64(ctx.effTicks) * ratingUpside))

	// Normalize qualRatio against expected customers of an average OWNED store (adjusted for buyProb!).
	qualRatio := effCust / math.Max(1.0, ctx.avgCust)
	isSuper := qualRatio >= 1.25 || (len(zids) >= 2 && qualRatio >= 1.12)
	// Require a higher bar to treat an overlapping store as a must-buy super-store (prefer fresh zones!).
	if isOverlap && !completesMonopoly && qualRatio < 1.45 {
		isSuper = false
	}

	return storeEval{
		storeID:     storeID,
		estCust:     effCust,
		qualRatio:   qualRatio,
		grossProfit: grossProfit,
		isSuper:     isSuper,
		isOverlap:   isOverlap,
		completesM:  completesMonopoly,
	}
}

func (s *Strategy) workingCapitalReserve(o *core.Obs, maxStores int) int64 {
	// Because we adapt tick-0 contract duration down to 3-5 ticks when cash-constrained,
	// we only need enough cash reserve to fund a 4-tick ramp-up for our stores.
	resPrice, minCost := s.reservationPrice(o)
	pProfit := int64(math.Round((resPrice + float64(minCost)) / 2.0))
	avgCust := int(math.Round(mapAvgCustomers(o) * 1.3))
	estQtyPerStore := core.WillingDemand(avgCust, s.estD, pProfit, resPrice)
	if estQtyPerStore < 30 {
		estQtyPerStore = 30
	}
	rampTicks := int64(minInt(4, maxInt(3, s.effectiveMaxDur(o))))
	needed := int64(estQtyPerStore) * int64(maxStores) * (minCost + 2) * rampTicks

	floorRes := int64(float64(s.startingBalance) * 0.12)
	capRes := int64(float64(s.startingBalance) * 0.24)
	if needed < floorRes {
		needed = floorRes
	}
	if needed > capRes {
		needed = capRes
	}
	return needed
}

func (s *Strategy) handleAuction(o *core.Obs) ([]core.Action, int64) {
	var actions []core.Action

	// Immediately price any won store so it can never sell for 0.
	resPrice, minCost := s.reservationPrice(o)
	initPrice := int64(math.Round((resPrice + float64(minCost)) / 2.0))
	if initPrice < 1 {
		initPrice = 1
	}
	for _, ms := range o.Mine {
		if ms.Price <= 0 {
			actions = append(actions, core.Action{
				Kind:  core.SetPrice,
				Store: ms.ID,
				Price: initPrice,
				Tag:   "init-price",
			})
			s.pricesSent++
		}
	}

	maxStores := o.Set.MaxStores
	if maxStores <= 0 {
		maxStores = 2
	}
	owned := len(o.Mine)
	if owned >= maxStores || len(o.Open) == 0 {
		return actions, 0
	}

	minBid := o.Set.MinBid
	if minBid <= 0 {
		minBid = 1
	}
	maxBidLimit := o.Set.MaxBid
	if maxBidLimit <= 0 {
		maxBidLimit = 1_000_000
	}

	leadingCount := 0
	var leadingCommit int64
	for _, r := range o.Open {
		if r.Open && r.Leader == o.Me && o.Me != "" {
			leadingCount++
			leadingCommit += r.HighBid
		}
	}
	slotsLeft := maxStores - owned - leadingCount
	if slotsLeft <= 0 {
		return actions, 0
	}

	unopened := len(o.Stores) - len(o.Closed) - len(o.Open)
	if unopened < 0 {
		unopened = 0
	}

	// Measure rival demand, zero-store teams, and cash ceilings from public leaderboard.
	rivalOpenSlots := 0
	zeroStoreRivals := 0
	var maxRivalCash int64
	for _, t := range o.Teams {
		if t.Name == o.Me {
			continue
		}
		if t.Stores < maxStores && t.Balance >= minBid {
			rivalOpenSlots += maxStores - t.Stores
			if t.Stores == 0 {
				zeroStoreRivals++
			}
			if t.Balance > maxRivalCash {
				maxRivalCash = t.Balance
			}
		}
	}

	// Track closed rounds: detect when another late sniper beat our bid & compute median clearing price.
	var closedPrices []int64
	for i := s.closedTracked; i < len(o.Closed); i++ {
		cr := o.Closed[i]
		if s.myBidRounds[cr.ID] && cr.Winner != o.Me {
			s.lateSnipersSeen++
		}
	}
	s.closedTracked = len(o.Closed)
	for _, cr := range o.Closed {
		if cr.Winner != "" && cr.PricePaid > 0 {
			closedPrices = append(closedPrices, cr.PricePaid)
		}
	}
	var medianClosed int64
	if len(closedPrices) > 0 {
		sort.Slice(closedPrices, func(i, j int) bool { return closedPrices[i] < closedPrices[j] })
		medianClosed = closedPrices[len(closedPrices)/2]
	}

	// Scarcity ratio: >1 means fewer stores than total team slots; <1 means surplus map (many stores go unsold!).
	scarcity := float64(rivalOpenSlots+slotsLeft) / float64(maxInt(1, unopened+len(o.Open)))

	// Anti-DNQ check: stay patient in passive rooms, but widen urgency immediately if competing
	// against other late snipers so we never pile up into the final 3 stores and DNQ!
	despThresh := 3
	if s.lateSnipersSeen > 0 {
		despThresh = maxInt(3, minInt(zeroStoreRivals+1, maxInt(4, len(o.Stores)/3)))
	}
	desperate := owned == 0 && leadingCount == 0 && len(o.Stores) > 0 && unopened <= despThresh
	urgent := owned+leadingCount < maxStores && (unopened <= slotsLeft+2 || (s.lateSnipersSeen > 0 && scarcity >= 1.2 && unopened <= maxInt(slotsLeft+3, zeroStoreRivals+1)))

	reserve := s.workingCapitalReserve(o, maxStores)
	if desperate {
		reserve = int64(float64(s.startingBalance) * 0.08)
	}
	availBudget := o.Balance - leadingCommit - reserve
	if availBudget < minBid {
		if desperate && o.Balance-leadingCommit >= minBid {
			availBudget = o.Balance - leadingCommit
		} else {
			return actions, 0
		}
	}

	// When MapVisible is true, rank all remaining unowned stores so we know exact opportunity cost.
	evCtx := s.newEvalCtx(o)
	mapFull := evCtx.wi.mapFull
	var unopenedProfits []int64
	if mapFull {
		openSet := make(map[int64]bool, len(o.Open))
		for _, r := range o.Open {
			openSet[r.StoreID] = true
		}
		closedSet := make(map[int64]bool, len(o.Closed))
		for _, r := range o.Closed {
			closedSet[r.StoreID] = true
		}
		for _, st := range o.Stores {
			if st.Owner == "" && !openSet[st.ID] && !closedSet[st.ID] {
				ev := s.evaluateStoreCtx(o, st.ID, evCtx)
				unopenedProfits = append(unopenedProfits, ev.grossProfit)
			}
		}
		sort.Slice(unopenedProfits, func(i, j int) bool { return unopenedProfits[i] > unopenedProfits[j] })
	}

	type candidate struct {
		round      core.Round
		eval       storeEval
		maxWilling int64
		need       int64
		surplus    int64
	}

	// Determine how many rounds in this open batch we might want to bid on (for ZONE_PARALLEL timing).
	var eligible []candidate
	for _, r := range o.Open {
		if !r.Open || (r.Leader == o.Me && o.Me != "") {
			continue
		}
		ev := s.evaluateStoreCtx(o, r.StoreID, evCtx)

		// Selective patience: skip weak stores early so we save slots for multi-zone super-stores!
		if !desperate && !urgent {
			if mapFull {
				betterCount := 0
				for _, up := range unopenedProfits {
					if up > int64(float64(ev.grossProfit)*1.08) {
						betterCount++
					}
				}
				if betterCount >= slotsLeft+3 && !ev.isSuper && unopened >= slotsLeft+4 {
					continue
				}
			} else {
				if !ev.isSuper {
					if ev.qualRatio < 0.92 && unopened >= slotsLeft+4 {
						continue
					}
					if ev.qualRatio < 1.12 && slotsLeft >= 2 && unopened >= 10 {
						continue
					}
					if ev.qualRatio < 1.05 && unopened >= 8 {
						continue
					}
				}
			}
		}

		share := s.params.BidProfitShare
		if ev.isSuper {
			share = s.params.SuperStoreShare
		} else if !desperate && !urgent && unopened >= slotsLeft+4 {
			share *= 0.65
		}

		val := int64(math.Round(float64(ev.grossProfit) * share))
		if desperate {
			val = int64(math.Round(float64(ev.grossProfit) * 0.85))
			if val < availBudget*3/4 {
				val = availBudget * 3 / 4
			}
		}

		perStoreBudget := availBudget
		if slotsLeft > 1 {
			if ev.isSuper && ev.qualRatio >= 1.45 {
				perStoreBudget = int64(float64(availBudget) * 0.65)
			} else if ev.isSuper {
				perStoreBudget = int64(float64(availBudget) * 0.58)
			} else {
				perStoreBudget = int64(float64(availBudget) * 0.48)
			}
		}

		maxWilling := minInt64(val, perStoreBudget)

		// Early-auction whale discipline: if an early round (many stores still unopened) has a huge
		// opening bid (e.g. >= 22% of starting balance) and isn't an extreme top-tier mega-store,
		// let the whale overpay instead of blowing our budget on round 1!
		if !desperate && !urgent && unopened >= maxInt(10, len(o.Stores)/2) && r.HighBid >= s.startingBalance*22/100 {
			megaThreshold := 1.60
			if s.effectivePlayingTicks(o) < 120 {
				megaThreshold = 1.90
			}
			if ev.qualRatio < megaThreshold {
				continue
			}
		}

		// On surplus maps (more stores than total open slots across all teams), NEVER fight an early
		// whale/ref bid of 30k-70k when plenty of uncontested stores remain for cheap!
		if scarcity < 0.85 && unopened >= maxInt(6, slotsLeft*3) && !desperate {
			balScale := math.Max(0.5, float64(s.startingBalance)/100_000.0)
			surplusCap := int64(math.Round(4500.0 * balScale))
			if ev.isSuper {
				surplusCap = int64(math.Round(9500.0 * balScale))
			}
			if medianClosed > 0 {
				mult := int64(4)
				if ev.isSuper {
					mult = 6
				}
				surplusCap = maxInt64(surplusCap, medianClosed*mult+2500)
			}
			if maxWilling > surplusCap {
				maxWilling = surplusCap
			}
		}

		if maxWilling > o.Balance-leadingCommit {
			maxWilling = o.Balance - leadingCommit
		}
		if maxWilling > maxBidLimit {
			maxWilling = maxBidLimit
		}
		need := r.HighBid + 1
		if need < minBid {
			need = minBid
		}
		if need > maxWilling {
			continue
		}

		eligible = append(eligible, candidate{
			round:      r,
			eval:       ev,
			maxWilling: maxWilling,
			need:       need,
			surplus:    ev.grossProfit - need,
		})
	}

	if len(eligible) == 0 {
		return actions, 0
	}

	// Rank eligible rounds: highest economic surplus first.
	sort.Slice(eligible, func(i, j int) bool {
		if eligible[i].surplus != eligible[j].surplus {
			return eligible[i].surplus > eligible[j].surplus
		}
		return eligible[i].round.ID < eligible[j].round.ID
	})

	cooldown := s.bidCooldownMs(o)
	snipeLead := s.params.SnipeLeadMs
	if s.rttMeasured {
		snipeLead = s.estOneWayMs + s.snipeMarginMs
	} else if s.snipeMarginMs > 55 {
		snipeLead = s.estOneWayMs + s.snipeMarginMs
	}
	if snipeLead < 80 {
		snipeLead = 80
	}
	// In ZONE_PARALLEL, if we want k slots from this batch, start early enough to fire k bids separated by cooldown.
	plannedBids := 1
	if len(o.Open) > 1 && slotsLeft > 1 && len(eligible) > 1 {
		plannedBids = minInt(slotsLeft, len(eligible))
	} else if len(o.Open) == 1 && s.lateSnipersSeen >= 2 && (eligible[0].eval.isSuper || desperate) && o.Set.RoundSeconds >= 4 {
		// In shark-infested sequential rooms, allow 2-stage snipe on super/desperate rounds.
		plannedBids = 2
	}
	effectiveLead := snipeLead + int64(plannedBids-1)*(cooldown+70)
	if o.Set.RoundSeconds > 0 {
		maxLead := int64(o.Set.RoundSeconds) * 550
		if effectiveLead > maxLead {
			effectiveLead = maxLead
		}
	}

	var ready []candidate
	var wakeAt int64
	for _, cand := range eligible {
		r := cand.round
		if r.EndsAtMs > 0 && o.NowMs > 0 {
			bidTime := r.EndsAtMs - effectiveLead
			if o.NowMs < bidTime {
				if wakeAt == 0 || bidTime < wakeAt {
					wakeAt = bidTime
				}
				continue
			}
			if o.NowMs >= r.EndsAtMs {
				continue
			}
		}
		ready = append(ready, cand)
	}

	if len(ready) == 0 {
		return actions, wakeAt
	}

	// Check bid cooldown.
	nextAllowed := s.bidCooldownUntil
	if s.lastBidMs > 0 && s.lastBidMs+cooldown > nextAllowed {
		nextAllowed = s.lastBidMs + cooldown
	}
	if o.NowMs > 0 && nextAllowed > o.NowMs {
		if wakeAt == 0 || nextAllowed < wakeAt {
			wakeAt = nextAllowed
		}
		return actions, wakeAt
	}

	best := ready[0]
	// Compute decisive snipe jump to beat simultaneous snipers without grossly overpaying.
	// IMPORTANT: never bloat a 50-credit round to 10,000 just because round 1 had a whale!
	var jump int64
	if best.eval.isSuper {
		jump = maxInt64(250, best.round.HighBid/6)
		// Only scale gently with current HighBid (not with unrelated past outlier rounds).
		if best.round.HighBid > 0 {
			roomJump := (best.maxWilling - best.round.HighBid) / 18
			if roomJump > jump {
				jump = minInt64(roomJump, best.round.HighBid/3+500)
			}
		}
	} else if desperate {
		jump = maxInt64(350, best.round.HighBid/5)
	} else {
		jump = maxInt64(120, best.round.HighBid/10)
	}

	// If competing against other late snipers, step harder + add deterministic seed jitter to break ties.
	if s.lateSnipersSeen > 0 {
		extraScale := minInt64(int64(s.lateSnipersSeen), 4)
		room := best.maxWilling - best.round.HighBid
		if room > 0 {
			compJump := (room * extraScale) / 24
			if compJump > jump {
				jump = minInt64(compJump, room/2)
			}
		}
		jump += s.rng.Int63n(180) + 40
	}

	amt := best.round.HighBid + jump
	if amt < best.need {
		amt = best.need
	}
	if amt > best.maxWilling {
		amt = best.maxWilling
	}
	if maxRivalCash > 0 && amt > maxRivalCash+1 && best.need <= maxRivalCash+1 {
		amt = maxRivalCash + 1
	}

	// Never repeat an identical refused bid on the same callback.
	if o.Why == core.WhyResults && best.round.ID == s.lastBidRound && amt == s.lastBidAmount {
		return actions, wakeAt
	}

	actions = append(actions, core.Action{
		Kind:   core.Bid,
		Round:  best.round.ID,
		Amount: amt,
		Tag:    "snipe-v2",
	})
	s.bidsSent++
	s.lastBidMs = o.NowMs
	s.bidInFlightAt = o.NowMs
	s.lastBidRound = best.round.ID
	s.lastBidAmount = amt
	s.myBidRounds[best.round.ID] = true

	// Schedule follow-up wake-up after cooldown for parallel batches or 2-stage snipes.
	if o.NowMs > 0 && ((len(ready) > 1 && slotsLeft > 1) || plannedBids > 1) {
		nextWake := o.NowMs + cooldown + 20
		if best.round.EndsAtMs == 0 || nextWake < best.round.EndsAtMs-snipeLead/2 {
			if wakeAt == 0 || nextWake < wakeAt {
				wakeAt = nextWake
			}
		}
	}

	return actions, wakeAt
}
