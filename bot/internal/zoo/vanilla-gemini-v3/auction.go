package vanillageminiv3

import (
	"math"
	"sort"

	"hackitall/bot/internal/core"
)

type storeEval struct {
	storeID     int64
	estCust     float64
	rawCust     float64
	qualRatio   float64
	grossProfit int64
	isSuper     bool
	isMega      bool
	isOverlap   bool
	completesM  bool
	nZones      int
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
				isOverlap = true
				if T >= 120 {
					mult = 0.87
				} else {
					mult = 0.93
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

	ratingUpside := 1.0
	if hasRivals && T >= 100 {
		ratingUpside = 1.0 + math.Min(0.28, float64(T-80)/800.0)
	}
	grossProfit := int64(math.Round(float64(estUnits) * ctx.unitMargin * float64(ctx.effTicks) * ratingUpside))

	qualRatio := effCust / math.Max(1.0, ctx.avgCust)
	isSuper := qualRatio >= 1.24 || (len(zids) >= 2 && qualRatio >= 1.10)
	isMega := qualRatio >= 1.50 || (len(zids) >= 2 && qualRatio >= 1.38)
	if isOverlap && !completesMonopoly && qualRatio < 1.45 {
		isSuper = false
		isMega = false
	}

	return storeEval{
		storeID:     storeID,
		estCust:     effCust,
		rawCust:     float64(totalCust),
		qualRatio:   qualRatio,
		grossProfit: grossProfit,
		isSuper:     isSuper,
		isMega:      isMega,
		isOverlap:   isOverlap,
		completesM:  completesMonopoly,
		nZones:      len(zids),
	}
}

func (s *Strategy) workingCapitalReserve(o *core.Obs, maxStores int) int64 {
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

func (s *Strategy) handleAuction(o *core.Obs, resEv resultEvents) ([]core.Action, int64) {
	var actions []core.Action

	// Immediately price any won store at high safe price (1,000,000 if zeroStockMax, else initPrice)
	// so it never sells for 0 and never stocks out at tick 1 even if k=4.0!
	resPrice, minCost := s.reservationPrice(o)
	initPrice := int64(math.Round((resPrice + float64(minCost)) / 2.0))
	if s.params.zeroStockMaxEnabled() {
		initPrice = 1_000_000
	} else if initPrice < 1 {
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

	// Track last seen high bid (and early high bid before the final snipe window) to distinguish
	// late snipers from passive early whales (like ref's 30% round-1 bid) on BOTH 10s finals and 2s arena!
	earlyCutoff := int64(1200)
	if o.Set.RoundSeconds > 0 {
		earlyCutoff = minInt64(1200, maxInt64(350, int64(o.Set.RoundSeconds)*300))
	}
	for _, r := range o.Open {
		if r.HighBid > s.roundLastHighBid[r.ID] {
			s.roundLastHighBid[r.ID] = r.HighBid
		}
		if r.EndsAtMs > 0 && o.NowMs > 0 && r.EndsAtMs-o.NowMs > earlyCutoff {
			if r.HighBid > s.roundEarlyHighBid[r.ID] {
				s.roundEarlyHighBid[r.ID] = r.HighBid
			}
		}
	}

	// Track newly closed rounds: detect late snipers & compute empirical clearing price per customer!
	for i := s.closedTracked; i < len(o.Closed); i++ {
		cr := o.Closed[i]
		if s.myBidRounds[cr.ID] && cr.Winner != o.Me {
			s.lateSnipersSeen++
		} else if cr.Winner != "" && cr.Winner != o.Me && cr.PricePaid > s.roundLastHighBid[cr.ID]+50 {
			// Someone sniped late after our last poll!
			s.lateSnipersSeen++
		}
	}
	s.closedTracked = len(o.Closed)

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

	// Measure rival demand, zero-store teams, and cash ceilings.
	rivalOpenSlots := 0
	zeroStoreRivals := 0
	var maxRivalCash int64
	var maxZeroStoreCash int64
	for _, t := range o.Teams {
		if t.Name == o.Me {
			continue
		}
		if t.Stores < maxStores && t.Balance >= minBid {
			rivalOpenSlots += maxStores - t.Stores
			if t.Stores == 0 {
				zeroStoreRivals++
				if t.Balance > maxZeroStoreCash {
					maxZeroStoreCash = t.Balance
				}
			}
			if t.Balance > maxRivalCash {
				maxRivalCash = t.Balance
			}
		}
	}

	// Compute robust market clearing prices from closed sold rounds (excluding early whale blowouts!).
	evCtx := s.newEvalCtx(o)
	var closedPrices []int64
	var paidPerCusts []float64
	for i, cr := range o.Closed {
		if cr.Winner != "" && cr.PricePaid > 0 {
			closedPrices = append(closedPrices, cr.PricePaid)
			evClosed := s.evaluateStoreCtx(o, cr.StoreID, evCtx)
			// Any high bid (>=18% startingBalance) that was already visible on a poll before close
			// (no late snipe raised it) is a passive early whale (e.g. ref) — exclude from marketPpc!
			isEarlyWhale := (s.roundEarlyHighBid[cr.ID] >= cr.PricePaid || s.roundLastHighBid[cr.ID] >= cr.PricePaid) &&
				cr.PricePaid >= s.startingBalance*18/100
			if !isEarlyWhale && evClosed.rawCust > 10 && cr.PricePaid <= s.startingBalance*30/100 && (i >= 1 || cr.PricePaid <= s.startingBalance*20/100) {
				paidPerCusts = append(paidPerCusts, float64(cr.PricePaid)/evClosed.rawCust)
			}
		}
	}
	var medianClosed int64
	if len(closedPrices) > 0 {
		sort.Slice(closedPrices, func(i, j int) bool { return closedPrices[i] < closedPrices[j] })
		medianClosed = closedPrices[len(closedPrices)/2]
	}
	var marketPpc float64
	if len(paidPerCusts) > 0 {
		sort.Float64s(paidPerCusts)
		// Use median (50th percentile) capped safely so outlier whales never inflate snipe targets.
		idx := len(paidPerCusts) / 2
		marketPpc = paidPerCusts[idx]
		balScale := math.Max(0.5, float64(s.startingBalance)/100_000.0)
		if maxPpc := 200.0 * balScale; marketPpc > maxPpc {
			marketPpc = maxPpc
		}
	}

	scarcity := float64(rivalOpenSlots+slotsLeft) / float64(maxInt(1, unopened+len(o.Open)))

	// Anti-DNQ urgency: keep desperate truly for DNQ danger (<=6 unopened) while qualifyNow stops skipping early.
	zeroScarcity := float64(zeroStoreRivals+1) / float64(maxInt(1, unopened+len(o.Open)))
	despThresh := 3
	if s.lateSnipersSeen > 0 || zeroScarcity >= 0.80 {
		despThresh = maxInt(3, minInt(zeroStoreRivals+1, 6))
	}
	desperate := owned == 0 && leadingCount == 0 && len(o.Stores) > 0 && unopened <= despThresh
	qualifyNow := owned == 0 && leadingCount == 0 && (zeroScarcity >= 0.72 || (scarcity >= 1.35 && unopened <= maxInt(8, zeroStoreRivals+2)))
	urgent := owned+leadingCount < maxStores && (unopened <= slotsLeft+2 ||
		(s.lateSnipersSeen > 0 && scarcity >= 1.20 && unopened <= maxInt(slotsLeft+3, minInt(zeroStoreRivals+1, 7))))

	reserve := s.workingCapitalReserve(o, maxStores)
	if desperate {
		if unopened <= 1 {
			reserve = int64(float64(s.startingBalance) * 0.08)
		} else {
			reserve = int64(float64(s.startingBalance) * 0.16)
		}
	}
	availBudget := o.Balance - leadingCommit - reserve
	if availBudget < minBid {
		if desperate && o.Balance-leadingCommit >= minBid {
			availBudget = o.Balance - leadingCommit
		} else {
			return actions, 0
		}
	}

	// When MapVisible is true, rank all remaining unowned stores accurately.
	mapFull := evCtx.wi.mapFull
	var unopenedProfits []int64
	var unopenedCusts []float64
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
				unopenedCusts = append(unopenedCusts, ev.estCust)
			}
		}
		sort.Slice(unopenedProfits, func(i, j int) bool { return unopenedProfits[i] > unopenedProfits[j] })
		sort.Slice(unopenedCusts, func(i, j int) bool { return unopenedCusts[i] > unopenedCusts[j] })
	}

	type candidate struct {
		round      core.Round
		eval       storeEval
		maxWilling int64
		need       int64
		surplus    int64
		bargain    bool
	}

	var eligible []candidate
	for _, r := range o.Open {
		if !r.Open || (r.Leader == o.Me && o.Me != "") {
			continue
		}
		ev := s.evaluateStoreCtx(o, r.StoreID, evCtx)

		// Anti-unsold bargain check: on tight maps (scarcity >= 1.08) or later in the auction,
		// never let a decent store vanish with NO_BIDS when we still need to qualify!
		// On balanced mapFull maps (e.g. finals40 at start, scarcity==1.0), stay patient early so we win TWO 2-zone super-stores!
		isBargain := r.HighBid == 0 && owned == 0 && ev.qualRatio >= 0.72 &&
			(scarcity >= 1.08 || (scarcity >= 0.85 && unopened <= maxInt(10, zeroStoreRivals+4)))

		// Selective patience: skip weak stores early ONLY when qualification is safe!
		if !desperate && !urgent && !qualifyNow && !isBargain {
			if mapFull {
				betterCount := 0
				for _, up := range unopenedProfits {
					if up > int64(float64(ev.grossProfit)*1.08) {
						betterCount++
					}
				}
				// On mapFull, save slots for 2-zone super-stores while >= slotsLeft+3 strictly better stores remain,
				// tightening only when scarcity climbs above 1.05 (stores going unsold).
				skipReq := slotsLeft + 3
				if scarcity >= 1.08 {
					skipReq = maxInt(skipReq, minInt(len(unopenedProfits)/2, rivalOpenSlots/2+slotsLeft))
				}
				if betterCount >= skipReq && !ev.isSuper && unopened >= slotsLeft+4 {
					continue
				}
			} else {
				if !ev.isSuper {
					if ev.qualRatio < 0.90 && unopened >= slotsLeft+4 {
						continue
					}
					if ev.qualRatio < 1.10 && slotsLeft >= 2 && unopened >= 10 {
						continue
					}
					if ev.qualRatio < 1.02 && unopened >= 8 {
						continue
					}
				}
			}
		}

		share := s.params.BidProfitShare
		if ev.isMega {
			share = minFloat(0.90, s.params.SuperStoreShare+0.06)
		} else if ev.isSuper {
			share = s.params.SuperStoreShare
		} else if !desperate && !urgent && !qualifyNow && unopened >= slotsLeft+4 {
			share *= 0.65
		}

		val := int64(math.Round(float64(ev.grossProfit) * share))
		if desperate {
			val = int64(math.Round(float64(ev.grossProfit) * 0.88))
			floorDesp := availBudget * 45 / 100
			if unopened <= 1 {
				floorDesp = availBudget * 78 / 100
			}
			if val < floorDesp {
				val = floorDesp
			}
		} else if qualifyNow {
			if val < availBudget*30/100 {
				val = availBudget * 30 / 100
			}
		}

		perStoreBudget := availBudget
		if slotsLeft > 1 && !desperate {
			if ev.isMega {
				perStoreBudget = int64(float64(availBudget) * 0.56)
			} else if ev.isSuper {
				perStoreBudget = int64(float64(availBudget) * 0.50)
			} else {
				perStoreBudget = int64(float64(availBudget) * 0.38)
			}
		}

		maxWilling := minInt64(val, perStoreBudget)

		// Early-auction whale discipline: don't fight giant round-1 whale bids on non-mega stores.
		if !desperate && !urgent && unopened >= maxInt(10, len(o.Stores)/2) && r.HighBid >= s.startingBalance*22/100 {
			megaThreshold := 1.55
			if s.effectivePlayingTicks(o) < 120 {
				megaThreshold = 1.85
			}
			if ev.qualRatio < megaThreshold {
				continue
			}
		}

		// Surplus-map discipline.
		if scarcity < 0.85 && unopened >= maxInt(6, slotsLeft*3) && !desperate {
			balScale := math.Max(0.5, float64(s.startingBalance)/100_000.0)
			surplusCap := int64(math.Round(4500.0 * balScale))
			if ev.isSuper {
				surplusCap = int64(math.Round(10000.0 * balScale))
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

		// Bargain-only store: cap willingness so we only take it cheap if nobody else wants it.
		if isBargain && !ev.isSuper && !qualifyNow && !desperate && !urgent {
			bargainCap := maxInt64(minBid+200, s.startingBalance/25)
			if maxWilling > bargainCap {
				maxWilling = bargainCap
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
		if resEv.bidTooLow && r.ID == s.bidTooLowRound && s.bidTooLowAmt+1 > need {
			need = s.bidTooLowAmt + 1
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
			bargain:    isBargain && !ev.isSuper && !qualifyNow && !desperate && !urgent,
		})
	}

	if len(eligible) == 0 {
		return actions, 0
	}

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
	} else if s.snipeMarginMs > 75 {
		snipeLead = s.estOneWayMs + s.snipeMarginMs
	}
	if snipeLead < 105 {
		snipeLead = 105
	}

	// Multi-stage timing:
	// - In ZONE_PARALLEL: fire k slots separated by cooldown.
	// - In SEQUENTIAL when desperate (anti-DNQ!): enable 2-stage sniping EVEN on 2s arena rounds!
	// - In SEQUENTIAL on super-stores in sniper rooms with >=4s rounds: 2-stage snipe optional only if HighBid > 0
	//   (never lock ourselves out with a tiny early bid when HighBid==0!).
	plannedBids := 1
	if len(o.Open) > 1 && slotsLeft > 1 && len(eligible) > 1 {
		plannedBids = minInt(slotsLeft, len(eligible))
	} else if len(o.Open) == 1 && desperate && (o.Set.RoundSeconds == 0 || o.Set.RoundSeconds >= 2) {
		plannedBids = 2
	}
	effectiveLead := snipeLead + int64(plannedBids-1)*(cooldown+90)
	if o.Set.RoundSeconds > 0 {
		maxLead := int64(o.Set.RoundSeconds) * 650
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
	timeLeftMs := int64(0)
	if best.round.EndsAtMs > 0 && o.NowMs > 0 {
		timeLeftMs = best.round.EndsAtMs - o.NowMs
	}
	isStage1 := plannedBids > 1 && timeLeftMs > cooldown+snipeLead/2

	// Determine whether competing late snipers are likely in this round.
	silentSnipersLikely := s.lateSnipersSeen > 0 || (best.round.HighBid == 0 && rivalOpenSlots >= 6 && scarcity >= 0.85)

	// Compute decisive sealed-bid snipe amount.
	var amt int64
	if best.bargain {
		// Grab an unwanted HighBid==0 store cheaply (just enough to beat a 1-credit bid if any).
		amt = best.need + s.rng.Int63n(120) + 15
	} else if desperate {
		// Anti-DNQ: escalate smoothly by unopened stores so we NEVER overpay 75k when 18k wins,
		// while still going all-in on the final 1-2 stores so DNQ stays ~0%!
		var target int64
		if isStage1 {
			// Stage 1: strong market-anchored claim (capped at 35% of availBudget unless unopened <= 1).
			target = best.maxWilling * 34 / 100
			if marketPpc > 0 {
				mkt := int64(math.Round(marketPpc * best.eval.rawCust * 1.22))
				if mkt > target {
					target = mkt
				}
			}
			capS1 := availBudget * 36 / 100
			if unopened <= 1 {
				capS1 = availBudget * 58 / 100
			}
			if target > capS1 {
				target = capS1
			}
		} else {
			// Final desperate shot: calibrate to market clearing + unopened pressure!
			if unopened <= 1 {
				target = best.maxWilling * 82 / 100
			} else if unopened <= 3 {
				target = best.maxWilling * 48 / 100
			} else {
				target = best.maxWilling * 34 / 100
			}
			if marketPpc > 0 {
				mult := 1.30
				if unopened <= 1 {
					mult = 1.55
				}
				mkt := int64(math.Round(marketPpc * best.eval.rawCust * mult))
				if mkt > target {
					target = mkt
				}
			}
			if best.need > target {
				target = best.need + maxInt64(400, (best.maxWilling-best.need)/3)
			}
		}
		amt = maxInt64(best.need+maxInt64(300, best.round.HighBid/6), target)
		amt += s.rng.Int63n(320) + 50
	} else if s.params.marketSnipeEnabled() && silentSnipersLikely {
		// Competitive sealed-bid snipe against other snipers (calibrated to beat v2's ~10-16% jumps cleanly!).
		var jump int64
		room := best.maxWilling - best.round.HighBid
		if best.eval.isMega {
			jump = maxInt64(400, best.round.HighBid/5)
			if room > 0 {
				jump = maxInt64(jump, room*24/100)
			}
		} else if best.eval.isSuper {
			jump = maxInt64(300, best.round.HighBid/6)
			if room > 0 {
				jump = maxInt64(jump, room*20/100)
			}
		} else if qualifyNow {
			jump = maxInt64(220, best.round.HighBid/7)
			if room > 0 {
				jump = maxInt64(jump, room*17/100)
			}
		} else {
			jump = maxInt64(140, best.round.HighBid/9)
			if room > 0 {
				jump = maxInt64(jump, room*13/100)
			}
		}
		amt = best.round.HighBid + jump

		if marketPpc > 0 {
			mult := 1.05
			if best.eval.isMega {
				mult = 1.20
			} else if best.eval.isSuper {
				mult = 1.14
			} else if qualifyNow {
				mult = 1.10
			}
			mktTarget := int64(math.Round(marketPpc * best.eval.rawCust * mult))
			if mktTarget > amt {
				amt = mktTarget
			}
		}
		amt += s.rng.Int63n(240) + 40
	} else {
		// Passive / non-sniper room: win cheaply just over current HighBid.
		jump := maxInt64(120, best.round.HighBid/10)
		if best.eval.isSuper {
			jump = maxInt64(250, best.round.HighBid/6)
		}
		amt = best.round.HighBid + jump
	}

	if amt < best.need {
		amt = best.need
	}
	if amt > best.maxWilling {
		amt = best.maxWilling
	}
	// Never bid more than maxRivalCash + 1 (or maxZeroStoreCash + 1 if only zero-store rivals left? Keep maxRivalCash+1 safe!).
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
		Tag:    "snipe-v3",
	})
	s.bidsSent++
	s.lastBidMs = o.NowMs
	s.bidInFlightAt = o.NowMs
	s.lastBidRound = best.round.ID
	s.lastBidAmount = amt
	s.myBidRounds[best.round.ID] = true

	// Schedule follow-up wake-up after cooldown for parallel batches or 2-stage desperate snipes.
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

func minFloat(a, b float64) float64 {
	if a < b {
		return a
	}
	return b
}
