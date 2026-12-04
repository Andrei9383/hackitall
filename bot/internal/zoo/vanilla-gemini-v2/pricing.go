package vanillageminiv2

import (
	"math"

	"hackitall/bot/internal/core"
)

// chooseOptimalPrices picks the exact profit + rating-NPV - overflow-loss maximizing integer price
// for every owned store, given planned cancellations.
func (s *Strategy) chooseOptimalPrices(o *core.Obs, cancelled map[int64]bool, allowProbe bool) (prices map[int64]int64, basePrices map[int64]int64) {
	prices = make(map[int64]int64, len(o.Mine))
	basePrices = make(map[int64]int64, len(o.Mine))

	resPrice, minCost := s.reservationPrice(o)
	ceilRes := int64(math.Ceil(resPrice))
	if ceilRes < 1 {
		ceilRes = 1
	}
	maxDur := s.effectiveMaxDur(o)
	effCost := float64(minCost+1) * s.effUnitCostMult(maxDur)
	pSteady := math.Round((resPrice + effCost) / 2.0)
	if pSteady <= float64(minCost) {
		pSteady = float64(minCost + 1)
	}
	if pSteady >= resPrice {
		pSteady = math.Max(1.0, resPrice-1.0)
	}

	T := s.effectivePlayingTicks(o)
	knownEnd := o.Set.PlayingTicks > 0
	isFinalSellingTick := knownEnd && int(o.Tick) == o.Set.PlayingTicks-1
	remAfterNext := maxInt(0, T-int(o.Tick)-1)
	if isFinalSellingTick {
		remAfterNext = 0
	}

	storeByID := make(map[int64]core.Store, len(o.Stores))
	for _, st := range o.Stores {
		storeByID[st.ID] = st
	}
	zoneByID := make(map[int64]core.Zone, len(o.Zones))
	for _, z := range o.Zones {
		zoneByID[z.ID] = z
	}

	// Steady-state profit per customer per tick (for rating NPV).
	steadyFrac := math.Max(0.0, 1.0-pSteady/resPrice)
	piCust := s.estD * steadyFrac * math.Max(1.0, pSteady-effCost)

	for idx, ms := range o.Mine {
		custs, zids, hasRivals := s.estimateCustomersByZone(o, ms.ID, false)

		// Compute available stock for next tick (o.Tick + 1) and incoming delivery on o.Tick + 2.
		activeNextDeliv := 0
		delivTick2 := 0
		for _, c := range o.Contracts {
			if cancelled[c.ID] {
				continue
			}
			if c.StoreID == ms.ID && c.Status == core.Active && c.EndTick >= o.Tick+1 {
				activeNextDeliv += c.Qty
			}
			if c.StoreID == ms.ID && c.EndTick >= o.Tick+2 {
				delivTick2 += c.Qty
			}
		}
		availNext := ms.Stock + activeNextDeliv
		if ms.Shelf > 0 && availNext > ms.Shelf {
			availNext = ms.Shelf
		}

		myRating := ms.Rating
		if myRating <= 0 {
			myRating = core.DefInitialRating
		}

		// Compute shadow value of +1.0 rating (V_r) and weighted zone average price & rival count.
		var dCustPerRating float64
		var zoneAvgWeighted float64
		var rivalShareWeight float64
		var totalCustF float64
		var avgRivalRating float64
		var rivalCountTotal int
		var ownRatingRatio float64

		for i, zid := range zids {
			c := float64(custs[i])
			totalCustF += c
			z, zok := zoneByID[zid]
			if !zok || zid == 0 {
				continue
			}
			var rSum, rRiv float64
			rivCnt := 0
			for _, sid := range z.Stores {
				st, mok := storeByID[sid]
				if !mok || st.Owner == "" {
					continue
				}
				r := st.Rating
				if r <= 0 {
					r = core.DefInitialRating
				}
				if sid == ms.ID {
					rSum += myRating
				} else {
					rSum += r
					rRiv += r
					rivCnt++
				}
			}
			if rSum <= 0 {
				rSum = myRating
			}
			if rivCnt > 0 && rRiv > 0 {
				dCustPerRating += float64(z.Population) * rRiv / (rSum * rSum)
				rivalShareWeight += c
				zAvg := pSteady
				if s.zoneHasAvg[zid] && s.zoneAvgPrice[zid] > 0 {
					zAvg = s.zoneAvgPrice[zid]
				}
				zoneAvgWeighted += c * zAvg
				avgRivalRating += rRiv / float64(rivCnt)
				rivalCountTotal++
				ownRatingRatio += c * (myRating / rRiv)
			}
		}

		estZoneAvg := pSteady
		contestedFrac := 0.0
		if rivalShareWeight > 0 {
			estZoneAvg = zoneAvgWeighted / rivalShareWeight
			if totalCustF > 0 {
				contestedFrac = rivalShareWeight / totalCustF
			}
		}
		if rivalCountTotal > 0 {
			avgRivalRating /= float64(rivalCountTotal)
		}
		if totalCustF > 0 {
			ownRatingRatio /= totalCustF
		}

		effHorizon := math.Min(float64(remAfterNext), s.params.RatingHorizonCap) * s.params.RatingHorizonScale
		vRating := dCustPerRating * piCust * effHorizon

		// Base price (unconstrained by stock) for contract demand sizing.
		baseP := s.optimizePriceForStock(
			custs, ms.Shelf, 1<<20, 0,
			myRating, avgRivalRating, ownRatingRatio,
			hasRivals, contestedFrac, estZoneAvg,
			effCost, resPrice, ceilRes, minCost, vRating, remAfterNext,
		)
		basePrices[ms.ID] = baseP

		// Actual marginal cost for selling existing/next-tick stock:
		// On the final tick, unsold stock is valued at minCost (not effCost).
		margCost := effCost
		if isFinalSellingTick {
			margCost = float64(minCost)
		}

		var pSet int64
		if availNext <= 0 {
			// Zero stock for next tick: price at ceilRes so willing==0 (no stockout rating hit).
			pSet = ceilRes
		} else {
			pSet = s.optimizePriceForStock(
				custs, ms.Shelf, availNext, delivTick2,
				myRating, avgRivalRating, ownRatingRatio,
				hasRivals, contestedFrac, estZoneAvg,
				margCost, resPrice, ceilRes, minCost, vRating, remAfterNext,
			)
		}

		// Gentle 1-time calibration probe on early selling ticks so we observe >= 2 distinct prices
		// and lock in exact (estD, estK) immediately. Only fires during final pricing (allowProbe=true).
		if allowProbe && !s.calProbeDone && o.Tick >= 2 && o.Tick <= 6 && availNext >= 15 && pSet < ceilRes {
			if idx == 1 || (len(o.Mine) == 1 && o.Tick >= 2) {
				probeP := maxInt64(minCost+2, pSet-4)
				if probeP < pSet && s.willingForCusts(custs, probeP, resPrice) <= availNext {
					pSet = probeP
					s.calProbeDone = true
				}
			}
		}

		if pSet < 1 {
			pSet = 1
		}
		if pSet > 1_000_000 {
			pSet = 1_000_000
		}
		prices[ms.ID] = pSet
	}

	return prices, basePrices
}

func (s *Strategy) optimizePriceForStock(
	custs []int, shelf, availNext, delivTick2 int,
	myRating, avgRivalRating, ownRatingRatio float64,
	hasRivals bool, contestedFrac, estZoneAvg float64,
	margCost, resPrice float64, ceilRes, minCost int64,
	vRating float64, remAfterNext int,
) int64 {
	loP := maxInt64(1, minCost)
	if loP > ceilRes {
		loP = ceilRes
	}
	hiP := ceilRes

	// Estimate rival total sales volume relative to ours in contested zones (for volume-weighted avg shift).
	// When we cut price, our sales rise and drag estZoneAvg down.
	bestP := ceilRes
	bestScore := -1e18

	for p := loP; p <= hiP; p++ {
		willing := s.willingForCusts(custs, p, resPrice)
		sold := minInt(willing, availNext)

		immProfit := float64(sold) * (float64(p) - margCost)

		// Overflow risk on tick+2 if leftover + delivTick2 > shelf.
		var overflowLoss float64
		if shelf > 0 && delivTick2 > 0 {
			leftover := availNext - sold
			if leftover+delivTick2 > shelf {
				overflow := leftover + delivTick2 - shelf
				overflowLoss = float64(overflow) * margCost
			}
		}

		// Rating change & NPV.
		var ratingVal float64
		if vRating > 0 {
			fulfDelta := core.FulfillmentDelta(willing, sold, core.DefFulfillmentTarget, core.DefFulfillReward, core.DefStockoutPenalty)
			var priceDelta float64
			var rivDrainEquiv float64

			if hasRivals && sold > 0 && estZoneAvg > 0 && contestedFrac > 0 {
				// Approximate our share of zone sales volume (~0.30 baseline, rising when we price lower).
				baseShare := math.Min(0.65, math.Max(0.15, myRating/(myRating+math.Max(1.0, avgRivalRating)*2.5)))
				// Volume-weighted zone average moves partially toward our price p.
				effAvg := (1.0-baseShare)*estZoneAvg + baseShare*float64(p)
				if effAvg < 1.0 {
					effAvg = 1.0
				}
				diff := (effAvg - float64(p)) / effAvg
				priceDelta = contestedFrac * diff * core.DefRatingDeltaScale

				// Rival rating drain: our lower price lowers effAvg, hurting rivals' ratings when rivals > minRating.
				if remAfterNext > 10 && avgRivalRating > core.DefMinRating+0.15 && float64(p) < estZoneAvg {
					rivDiff := (estZoneAvg - effAvg) / effAvg
					rivDrain := contestedFrac * rivDiff * core.DefRatingDeltaScale
					// Convert rival rating drop into equivalent own rating gain via share sensitivity.
					rivDrainEquiv = s.params.RivalDrainWeight * rivDrain * math.Min(1.5, ownRatingRatio)
				}
			}

			newRating := myRating + fulfDelta + priceDelta
			if newRating > core.DefMaxRating {
				newRating = core.DefMaxRating
			}
			if newRating < core.DefMinRating {
				newRating = core.DefMinRating
			}
			ownGain := newRating - myRating
			ratingVal = vRating * (ownGain + rivDrainEquiv)
		}

		score := immProfit + ratingVal - overflowLoss
		if score > bestScore {
			bestScore = score
			bestP = p
		}
	}

	return bestP
}
