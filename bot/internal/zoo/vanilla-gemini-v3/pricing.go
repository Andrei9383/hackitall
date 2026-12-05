package vanillageminiv3

import (
	"math"

	"hackitall/bot/internal/core"
)

type zonePricingInfo struct {
	zid          int64
	cust         int
	pop          int
	rSum         float64
	rRiv         float64
	rivCnt       int
	avgRivRating float64
	estZoneAvg   float64
	dCustPerRat  float64
}

// chooseOptimalPrices picks the exact profit + per-zone rating-NPV - overflow-loss maximizing integer price
// for every owned store, given planned cancellations.
func (s *Strategy) chooseOptimalPrices(o *core.Obs, cancelled map[int64]bool, allowProbe bool) (prices map[int64]int64, basePrices map[int64]int64, contestedFracs map[int64]float64) {
	prices = make(map[int64]int64, len(o.Mine))
	basePrices = make(map[int64]int64, len(o.Mine))
	contestedFracs = make(map[int64]float64, len(o.Mine))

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

	steadyFrac := math.Max(0.0, 1.0-pSteady/resPrice)
	piCust := s.estD * steadyFrac * math.Max(1.0, pSteady-effCost)

	for idx, ms := range o.Mine {
		custs, zids, hasRivals := s.estimateCustomersByZone(o, ms.ID, false)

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

		var zinfos []zonePricingInfo
		var dCustPerRating float64
		var totalCustF, contestedCustF float64

		for i, zid := range zids {
			c := custs[i]
			totalCustF += float64(c)
			zi := zonePricingInfo{
				zid:        zid,
				cust:       c,
				estZoneAvg: pSteady,
			}
			if z, zok := zoneByID[zid]; zok && zid != 0 {
				zi.pop = z.Population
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
				zi.rSum = rSum
				zi.rRiv = rRiv
				zi.rivCnt = rivCnt
				if rivCnt > 0 && rRiv > 0 {
					zi.avgRivRating = rRiv / float64(rivCnt)
					zi.dCustPerRat = float64(z.Population) * rRiv / (rSum * rSum)
					dCustPerRating += zi.dCustPerRat
					contestedCustF += float64(c)
					if s.zoneHasAvg[zid] && s.zoneAvgPrice[zid] > 0 {
						zi.estZoneAvg = s.zoneAvgPrice[zid]
					}
				}
			}
			zinfos = append(zinfos, zi)
		}

		cf := 0.0
		if totalCustF > 0 {
			cf = contestedCustF / totalCustF
		}
		contestedFracs[ms.ID] = cf

		effHorizon := math.Min(float64(remAfterNext), s.params.RatingHorizonCap) * s.params.RatingHorizonScale
		vRating := dCustPerRating * piCust * effHorizon

		// Base price (unconstrained by stock) for contract demand sizing.
		baseP := s.optimizePriceForStock(
			zinfos, ms.Shelf, 1<<20, 0,
			myRating, hasRivals,
			effCost, resPrice, ceilRes, minCost, vRating, remAfterNext,
		)
		basePrices[ms.ID] = baseP

		margCost := effCost
		if isFinalSellingTick {
			margCost = float64(minCost)
		}

		var pSet int64
		if availNext <= 0 {
			// Zero stock for next tick: price at 1,000,000 so willing==0 for ANY true k (eliminates k=4+ stockouts!).
			if s.params.zeroStockMaxEnabled() {
				pSet = 1_000_000
			} else {
				pSet = ceilRes
			}
		} else {
			pSet = s.optimizePriceForStock(
				zinfos, ms.Shelf, availNext, delivTick2,
				myRating, hasRivals,
				margCost, resPrice, ceilRes, minCost, vRating, remAfterNext,
			)
		}

		// If we hit unexpected stockouts (likely true k > estK), probe upward ONCE to get an exact non-stockout reading!
		if allowProbe && s.needUpwardProbe && availNext >= 10 && pSet < 500_000 {
			upP := pSet + maxInt64(5, int64(math.Round(float64(pSet)*0.15)))
			if upP > 900_000 {
				upP = 900_000
			}
			pSet = upP
			s.needUpwardProbe = false
		} else if allowProbe && !s.calProbeDone && o.Tick >= 2 && o.Tick <= 6 && availNext >= 15 && pSet < ceilRes {
			// Early 1-time 2-point calibration probe so we lock in exact (estD, estK) by tick 3!
			if idx == 1 || (len(o.Mine) == 1 && o.Tick >= 2) {
				probeP := maxInt64(minCost+2, pSet-5)
				if probeP < pSet && s.willingForCusts(custs, probeP, resPrice) <= availNext {
					pSet = probeP
					s.calProbeDone = true
				} else {
					probeUp := minInt64(ceilRes-1, pSet+5)
					if probeUp > pSet {
						pSet = probeUp
						s.calProbeDone = true
					}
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

	return prices, basePrices, contestedFracs
}

func (s *Strategy) optimizePriceForStock(
	zinfos []zonePricingInfo, shelf, availNext, delivTick2 int,
	myRating float64, hasRivals bool,
	margCost, resPrice float64, ceilRes, minCost int64,
	vRating float64, remAfterNext int,
) int64 {
	loP := maxInt64(1, minCost)
	if loP > ceilRes {
		loP = ceilRes
	}
	hiP := ceilRes

	bestP := ceilRes
	bestScore := -1e18

	for p := loP; p <= hiP; p++ {
		totalWilling := 0
		for _, zi := range zinfos {
			totalWilling += core.WillingDemand(zi.cust, s.estD, p, resPrice)
		}
		sold := minInt(totalWilling, availNext)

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

		// Exact per-zone rating change & rival drain NPV.
		var ratingVal float64
		if vRating > 0 {
			fulfDelta := core.FulfillmentDelta(totalWilling, sold, core.DefFulfillmentTarget, core.DefFulfillReward, core.DefStockoutPenalty)
			var weightedPriceDelta float64
			var rivDrainEquiv float64
			var totalSoldF float64

			if hasRivals && sold > 0 && totalWilling > 0 {
				sellFrac := float64(sold) / float64(totalWilling)
				for _, zi := range zinfos {
					wz := core.WillingDemand(zi.cust, s.estD, p, resPrice)
					if wz <= 0 {
						continue
					}
					sz := float64(wz) * sellFrac
					totalSoldF += sz
					if zi.rivCnt > 0 && zi.rRiv > 0 && zi.estZoneAvg > 0 {
						// Use exact rating share in THIS zone (adjusted for price elasticity volume ratio!).
						myFracVol := math.Max(0.05, 1.0-float64(p)/resPrice)
						rivFracVol := math.Max(0.05, 1.0-zi.estZoneAvg/resPrice)
						myVolW := myRating * myFracVol
						rivVolW := zi.rRiv * rivFracVol
						volShare := myVolW / math.Max(1e-6, myVolW+rivVolW)
						if volShare > 0.80 {
							volShare = 0.80
						}
						effAvg := (1.0-volShare)*zi.estZoneAvg + volShare*float64(p)
						if effAvg < 1.0 {
							effAvg = 1.0
						}
						localDelta := (effAvg - float64(p)) / effAvg * core.DefRatingDeltaScale
						weightedPriceDelta += sz * localDelta

						// Predatory rival rating drain in this zone when we undercut estZoneAvg.
						if remAfterNext > 10 && zi.avgRivRating > core.DefMinRating+0.15 && float64(p) < zi.estZoneAvg {
							rivDiff := (zi.estZoneAvg - effAvg) / effAvg
							rivDrain := rivDiff * core.DefRatingDeltaScale
							// Weight by this zone's share of total dCustPerRating via proportional share.
							zWeight := sz / math.Max(1.0, float64(sold))
							ownRatio := math.Min(1.5, myRating/zi.rRiv)
							rivDrainEquiv += zWeight * s.params.RivalDrainWeight * rivDrain * ownRatio
						}
					}
				}
			}

			var priceDelta float64
			if totalSoldF > 0 {
				priceDelta = weightedPriceDelta / totalSoldF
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
