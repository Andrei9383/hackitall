package vanillageminiv3

import (
	"math"
	"sort"

	"hackitall/bot/internal/core"
)

func (s *Strategy) bidCooldownMs(o *core.Obs) int64 {
	if o.Set.BidCooldownMs > 0 {
		return o.Set.BidCooldownMs
	}
	return 500
}

func (s *Strategy) effectiveMaxDur(o *core.Obs) int {
	dur := o.Set.MaxContractDur
	if dur <= 0 && s.learnedMaxDur > 0 {
		dur = s.learnedMaxDur
	}
	if dur <= 0 && o.Set.PlayingTicks > 0 {
		dur = int(float64(o.Set.PlayingTicks) * core.DefMaxDurFraction)
		if dur < 1 {
			dur = 1
		}
	}
	if dur <= 0 {
		dur = 5
	}
	if s.learnedMaxDur > 0 && dur > s.learnedMaxDur {
		dur = s.learnedMaxDur
	}
	return dur
}

// effectivePlayingTicks returns exact PlayingTicks if known, else maxDur*10 during
// ticks 0..(maxDur*10-1) so endgame horizon tapers accurately under --hide-ticks,
// rolling forward smoothly only if the game actually continues past maxDur*10.
func (s *Strategy) effectivePlayingTicks(o *core.Obs) int {
	if o.Set.PlayingTicks > 0 {
		return o.Set.PlayingTicks
	}
	if o.Phase == core.Auction || o.Phase == core.Lobby {
		if o.Set.MaxContractDur > 0 {
			return maxInt(20, o.Set.MaxContractDur*10)
		}
		if s.learnedMaxDur > 0 {
			return maxInt(20, s.learnedMaxDur*10)
		}
		return 75
	}
	maxDur := s.effectiveMaxDur(o)
	est := maxInt(10, maxDur*10)
	if int(o.Tick) >= est {
		// Game ran past maxDur*10 (smaller maxContractDurationFraction): roll forward cleanly.
		est = int(o.Tick) + maxInt(20, maxDur*5)
	}
	return est
}

// softHorizonEnd returns (estT, nearSoftEnd) when PlayingTicks is hidden but maxDur >= 2.
func (s *Strategy) softHorizonEnd(o *core.Obs) (int, bool) {
	if o.Set.PlayingTicks > 0 {
		return o.Set.PlayingTicks, true
	}
	maxDur := s.effectiveMaxDur(o)
	if maxDur >= 2 && (o.Set.MaxContractDur > 0 || s.learnedMaxDur > 0) {
		est := maxDur * 10
		if int(o.Tick) < est {
			return est, true
		}
	}
	return s.effectivePlayingTicks(o), false
}

func avgAndMinSupplierPrice(suppliers []core.Supplier) (float64, int64) {
	if len(suppliers) == 0 {
		return 20.0, 20
	}
	var sum int64
	minP := suppliers[0].Price
	for _, sup := range suppliers {
		sum += sup.Price
		if sup.Price < minP {
			minP = sup.Price
		}
	}
	if minP <= 0 {
		minP = 1
	}
	return float64(sum) / float64(len(suppliers)), minP
}

func (s *Strategy) reservationPrice(o *core.Obs) (resPrice float64, minCost int64) {
	avgCost, minP := avgAndMinSupplierPrice(o.Suppliers)
	res := s.estK * avgCost
	if s.maxResPrice > 0 && res > s.maxResPrice {
		res = s.maxResPrice
	}
	if res < float64(minP)+2 {
		res = float64(minP) + 2
	}
	return res, minP
}

// effUnitCostMult returns the effective unit cost multiplier of a contract of duration dur
// given whether early EndTick-1 cancellation is beneficial at cancel penalty penPct.
func (s *Strategy) effUnitCostMult(dur int) float64 {
	if dur < 2 {
		return 1.5
	}
	expireMult := float64(dur) / float64(dur-1)
	if !s.params.earlyCancelEnabled() || dur < 3 {
		return expireMult
	}
	pen := float64(s.estCancelPenPct) / 100.0
	cancelMult := (float64(dur) - 2.0*(1.0-pen)) / float64(dur-2)
	if cancelMult < expireMult {
		return cancelMult
	}
	return expireMult
}

// earlyCancelWorthwhile reports whether cancelling a w=1 ACTIVE contract at EndTick-1
// beats letting it run one more tick and expire.
func (s *Strategy) earlyCancelWorthwhile(dur int) bool {
	if !s.params.earlyCancelEnabled() || dur < 3 {
		return false
	}
	pen := float64(s.estCancelPenPct) / 100.0
	return pen < float64(dur-2)/(2.0*float64(dur-1))-1e-6
}

// mapAvgCustomers returns sum(zone.Pop) / len(Stores).
func mapAvgCustomers(o *core.Obs) float64 {
	totalPop := 0
	for _, z := range o.Zones {
		totalPop += z.Population
	}
	nStores := len(o.Stores)
	if totalPop <= 0 || nStores <= 0 {
		return 100.0
	}
	return float64(totalPop) / float64(nStores)
}

func allZonesKnown(o *core.Obs) bool {
	if len(o.Stores) == 0 {
		return false
	}
	for _, st := range o.Stores {
		if !st.ZonesKnown {
			return false
		}
	}
	return true
}

func auctionBuyProb(o *core.Obs) float64 {
	maxStores := o.Set.MaxStores
	if maxStores <= 0 {
		maxStores = 2
	}
	totalOpenSlots := 0
	for _, t := range o.Teams {
		if t.Stores < maxStores && t.Balance > 0 {
			totalOpenSlots += maxStores - t.Stores
		}
	}
	remainingStores := len(o.Stores) - len(o.Closed)
	if totalOpenSlots > 0 && remainingStores > 0 {
		p := float64(totalOpenSlots) / float64(remainingStores)
		if p > 1.0 {
			return 1.0
		}
		if p < 0.20 {
			return 0.20
		}
		return p
	}
	return 1.0
}

type worldIndex struct {
	storeByID         map[int64]core.Store
	zoneByID          map[int64]core.Zone
	ownedZones        map[int64]int
	closedUnsold      map[int64]bool
	closedBuilt       bool
	revealedStores    int
	totalKnownZones   int
	totalPop          int
	mapFull           bool
	buyProb           float64
	mapAvgCust        float64
	avgZonesPerStore  float64
	avgZonePop        float64
	estTotalZoneSlots float64
}

func (s *Strategy) worldIdx(o *core.Obs) *worldIndex {
	if s.inAct && s.curWorld != nil {
		return s.curWorld
	}
	storeByID := make(map[int64]core.Store, len(o.Stores))
	revealedStores := 0
	totalKnownZones := 0
	mapFull := len(o.Stores) > 0
	for _, st := range o.Stores {
		storeByID[st.ID] = st
		if st.ZonesKnown || len(st.Zones) > 0 {
			revealedStores++
			totalKnownZones += len(st.Zones)
		}
		if !st.ZonesKnown {
			mapFull = false
		}
	}
	zoneByID := make(map[int64]core.Zone, len(o.Zones))
	totalPop := 0
	for _, z := range o.Zones {
		zoneByID[z.ID] = z
		totalPop += z.Population
	}
	mapAvgCust := 100.0
	if totalPop > 0 && len(o.Stores) > 0 {
		mapAvgCust = float64(totalPop) / float64(len(o.Stores))
	}
	avgZonesPerStore := 1.20
	if revealedStores >= 4 {
		obsAvg := float64(totalKnownZones) / float64(revealedStores)
		w := math.Min(1.0, float64(revealedStores)/12.0)
		avgZonesPerStore = w*obsAvg + (1.0-w)*1.20
	}
	avgZonePop := 1.0
	if len(o.Zones) > 0 && totalPop > 0 {
		avgZonePop = float64(totalPop) / float64(len(o.Zones))
	}
	wi := &worldIndex{
		storeByID:         storeByID,
		zoneByID:          zoneByID,
		revealedStores:    revealedStores,
		totalKnownZones:   totalKnownZones,
		totalPop:          totalPop,
		mapFull:           mapFull,
		mapAvgCust:        mapAvgCust,
		avgZonesPerStore:  avgZonesPerStore,
		avgZonePop:        avgZonePop,
		estTotalZoneSlots: float64(len(o.Stores)) * avgZonesPerStore,
	}
	if len(o.Mine) > 0 {
		wi.ownedZones = make(map[int64]int, len(o.Mine)*2)
		for _, ms := range o.Mine {
			if st, ok := storeByID[ms.ID]; ok {
				for _, zid := range st.Zones {
					wi.ownedZones[zid]++
				}
			}
		}
	}
	if s.inAct {
		s.curWorld = wi
	}
	return wi
}

func (wi *worldIndex) ensureAuction(o *core.Obs) {
	if wi.closedBuilt {
		return
	}
	wi.closedBuilt = true
	for _, cr := range o.Closed {
		if cr.Winner == "" {
			if wi.closedUnsold == nil {
				wi.closedUnsold = make(map[int64]bool)
			}
			wi.closedUnsold[cr.StoreID] = true
		}
	}
	wi.buyProb = auctionBuyProb(o)
}

// estimateCustomersByZone estimates per-zone customers for storeID.
func (s *Strategy) estimateCustomersByZone(o *core.Obs, storeID int64, assumeAllOwned bool) (custs []int, zids []int64, hasRivals bool) {
	wi := s.worldIdx(o)
	return s.estimateCustomersWithIdx(o, storeID, assumeAllOwned, wi, nil, nil)
}

func (s *Strategy) estimateCustomersWithIdx(o *core.Obs, storeID int64, assumeAllOwned bool, wi *worldIndex, custs []int, zids []int64) ([]int, []int64, bool) {
	buyProb := 1.0
	if assumeAllOwned {
		wi.ensureAuction(o)
		buyProb = wi.buyProb
	}

	st, ok := wi.storeByID[storeID]
	myRating := core.DefInitialRating
	if ok && st.Rating > 0 {
		myRating = st.Rating
	}
	for _, ms := range o.Mine {
		if ms.ID == storeID && ms.Rating > 0 {
			myRating = ms.Rating
			break
		}
	}

	if !ok || len(st.Zones) == 0 {
		avgC := int(math.Round(wi.mapAvgCust))
		if avgC < 1 {
			avgC = 1
		}
		return append(custs[:0], avgC), append(zids[:0], 0), len(o.Stores) > 1
	}

	var zbuf [4]int64
	var sortedZones []int64
	switch len(st.Zones) {
	case 1:
		sortedZones = st.Zones
	case 2:
		if st.Zones[0] <= st.Zones[1] {
			zbuf[0], zbuf[1] = st.Zones[0], st.Zones[1]
		} else {
			zbuf[0], zbuf[1] = st.Zones[1], st.Zones[0]
		}
		sortedZones = zbuf[:2]
	default:
		if len(st.Zones) <= len(zbuf) {
			sortedZones = zbuf[:len(st.Zones)]
		} else {
			sortedZones = make([]int64, len(st.Zones))
		}
		copy(sortedZones, st.Zones)
		sort.Slice(sortedZones, func(i, j int) bool { return sortedZones[i] < sortedZones[j] })
	}

	custs = custs[:0]
	zids = zids[:0]
	hasRivals := false
	for _, zid := range sortedZones {
		z, zok := wi.zoneByID[zid]
		if !zok || z.Population <= 0 {
			continue
		}
		var ratingSum float64
		knownStoresInZone := 0
		expectedOwners := 0.0
		seenSelf := false
		for _, memberID := range z.Stores {
			mst, mok := wi.storeByID[memberID]
			if !mok {
				continue
			}
			knownStoresInZone++
			if memberID == storeID {
				ratingSum += myRating
				expectedOwners += 1.0
				seenSelf = true
				continue
			}
			r := mst.Rating
			if r <= 0 {
				r = core.DefInitialRating
			}
			if mst.Owner != "" {
				ratingSum += r
				expectedOwners += 1.0
			} else if assumeAllOwned && !wi.closedUnsold[memberID] {
				ratingSum += buyProb * r
				expectedOwners += buyProb
			}
		}
		if !seenSelf {
			ratingSum += myRating
			knownStoresInZone++
			expectedOwners += 1.0
		}

		if assumeAllOwned && !wi.mapFull && len(o.Zones) > 0 {
			popWeight := 0.5 + 0.5*(float64(z.Population)/wi.avgZonePop)
			estZoneStores := wi.estTotalZoneSlots / float64(len(o.Zones)) * popWeight
			if estZoneStores < 2.0 && len(o.Stores) > len(o.Zones) {
				estZoneStores = 2.0
			}
			if float64(knownStoresInZone) < estZoneStores {
				extra := (estZoneStores - float64(knownStoresInZone)) * buyProb
				ratingSum += extra * core.DefInitialRating
				expectedOwners += extra
			}
		}

		if expectedOwners >= 1.5 {
			hasRivals = true
		}
		c := core.Customers(z.Population, myRating, ratingSum)
		custs = append(custs, c)
		zids = append(zids, zid)
	}
	return custs, zids, hasRivals
}

func (s *Strategy) willingForCusts(custs []int, price int64, resPrice float64) int {
	total := 0
	for _, c := range custs {
		total += core.WillingDemand(c, s.estD, price, resPrice)
	}
	return total
}

func (s *Strategy) estimateStoreDemand(o *core.Obs, storeID int64, price int64, resPrice float64, assumeAllOwned bool) (int, bool) {
	custs, _, hasRivals := s.estimateCustomersByZone(o, storeID, assumeAllOwned)
	return s.willingForCusts(custs, price, resPrice), hasRivals
}

// updateCalibrationFromTick updates demand (estD, estK), zone average prices, and supplier queue premiums.
func (s *Strategy) updateCalibrationFromTick(o *core.Obs) {
	if o.Tick <= 0 || o.Tick == s.lastObsTick {
		return
	}

	avgSupCost, minCost := avgAndMinSupplierPrice(o.Suppliers)

	// 1. Update supplier queue competition tracking.
	activeBySup := make(map[int64]bool)
	stuckBySup := make(map[int64]bool)
	for _, c := range o.Contracts {
		subTick, ok := s.contractSubMap[c.ID]
		if !ok {
			subTick = c.EndTick - int64(c.Duration)
			s.contractSubMap[c.ID] = subTick
		}
		if c.Status == core.Active {
			activeBySup[c.SupplierID] = true
		} else if c.Status == core.Queued && o.Tick >= subTick+1 {
			stuckBySup[c.SupplierID] = true
			s.stuckTicks[c.ID]++
			if !s.stuckFlagged[c.ID] {
				s.stuckFlagged[c.ID] = true
				s.supPremium[c.SupplierID]++
				if s.supPremium[c.SupplierID] > 16 {
					s.supPremium[c.SupplierID] = 16
				}
			}
		}
	}
	for _, sup := range o.Suppliers {
		if activeBySup[sup.ID] && !stuckBySup[sup.ID] && sup.Capacity > 0 {
			util := float64(sup.Used) / float64(sup.Capacity)
			if util < 0.65 && s.supPremium[sup.ID] > 0 && o.Tick%3 == 0 {
				s.supPremium[sup.ID]--
			}
		}
	}

	// 2. Infer sales, demand parameters, and zone avg prices from previous tick snapshot.
	if s.lastObsTick == o.Tick-1 {
		newObsAdded := false
		for _, ms := range o.Mine {
			prev, ok := s.prevStores[ms.ID]
			if !ok || prev.price <= 0 || len(prev.custs) == 0 {
				continue
			}
			// Ignore protective 1,000,000 zero-stock ticks for demand fitting.
			if prev.price >= 500_000 {
				continue
			}

			avail := prev.stock + prev.deliv
			if ms.Shelf > 0 && avail > ms.Shelf {
				s.overflowsEst += avail - ms.Shelf
				avail = ms.Shelf
			}
			sold := avail - ms.Stock
			if sold < 0 {
				sold = 0
			}
			if sold > avail {
				sold = avail
			}
			obsDelta := ms.Rating - prev.rating
			stockedOut := avail > 0 && ms.Stock == 0

			if stockedOut {
				s.stockoutsSeen++
				s.consecStockouts[ms.ID]++
				resNow, _ := s.reservationPrice(o)
				predW := s.willingForCusts(prev.custs, prev.price, resNow)

				// Detect underestimate of (d, k): either rating dropped on stockout OR
				// we stocked out while our model predicted willing <= avail*1.08.
				if obsDelta < 0.001 && predW <= int(float64(avail)*1.12) {
					// Estimate true fulfillment f from obsDelta (when obsDelta < 0, f < 0.80).
					bumpK := 0.25
					if obsDelta < -0.005 {
						// f ≈ 0.8 + obsDelta / 0.05 -> willing ≈ avail / max(0.2, f)
						estF := math.Max(0.20, core.DefFulfillmentTarget+obsDelta/core.DefStockoutPenalty)
						estW := float64(avail) / estF
						if predW > 0 && estW > float64(predW)*1.15 {
							bumpK = math.Min(0.75, 0.35*(estW/float64(predW)-1.0)+0.20)
						}
					}
					if s.maxResPrice == 0 || (s.estK+bumpK)*avgSupCost < s.maxResPrice {
						s.estK = math.Min(6.0, s.estK+bumpK)
					}
					s.estD = math.Min(4.5, s.estD*1.06)
					s.needUpwardProbe = true
				} else if s.consecStockouts[ms.ID] >= 2 && predW <= int(float64(avail)*1.08) {
					if s.maxResPrice == 0 || (s.estK+0.25)*avgSupCost < s.maxResPrice {
						s.estK = math.Min(6.0, s.estK+0.25)
					}
					s.needUpwardProbe = true
				}
			} else {
				s.consecStockouts[ms.ID] = 0
				if avail > 0 && sold > 0 {
					s.needUpwardProbe = false
				}
			}

			// If we had stock and sold 0 at prev.price, reservation price <= prev.price.
			if avail > 0 && sold == 0 {
				if s.maxResPrice == 0 || float64(prev.price) < s.maxResPrice {
					s.maxResPrice = float64(prev.price)
					if avgSupCost > 0 {
						kBound := float64(prev.price) / avgSupCost
						if kBound < s.estK && kBound >= 1.1 {
							s.estK = kBound * 0.96
						}
					}
				}
			}

			if avail > 0 {
				s.demandHistory = append(s.demandHistory, demandObs{
					custs:      prev.custs,
					price:      prev.price,
					sold:       sold,
					avail:      avail,
					stockedOut: stockedOut,
					obsDelta:   obsDelta,
				})
				if len(s.demandHistory) > 36 {
					s.demandHistory = s.demandHistory[len(s.demandHistory)-36:]
				}
				newObsAdded = true
			}

			// Infer zone average price from rating change when unclamped and sold > 0.
			if sold > 0 && ms.Rating > core.DefMinRating+0.001 && ms.Rating < core.DefMaxRating-0.001 {
				resPrice, _ := s.reservationPrice(o)
				willing := s.willingForCusts(prev.custs, prev.price, resPrice)
				if !stockedOut {
					willing = sold
				}
				if willing < sold {
					willing = sold
				}
				fulfDelta := core.FulfillmentDelta(willing, sold, core.DefFulfillmentTarget, core.DefFulfillReward, core.DefStockoutPenalty)
				priceDelta := obsDelta - fulfDelta
				// Account for mixed monopoly + contested 2-zone stores: only contested zones contribute to priceDelta!
				cf := prev.contestedFrac
				if cf < 0.25 {
					cf = 1.0
				}
				effPriceDelta := priceDelta / cf
				if math.Abs(effPriceDelta) > 1e-6 {
					denom := 1.0 - effPriceDelta/core.DefRatingDeltaScale
					if denom > 0.30 && denom < 3.0 {
						inferred := float64(prev.price) / denom
						if inferred < float64(minCost) {
							inferred = float64(minCost)
						}
						if inferred > resPrice {
							inferred = resPrice
						}
						for _, zid := range prev.zones {
							if zid == 0 {
								continue
							}
							if s.zoneHasAvg[zid] {
								s.zoneAvgPrice[zid] = 0.65*s.zoneAvgPrice[zid] + 0.35*inferred
							} else {
								s.zoneAvgPrice[zid] = inferred
								s.zoneHasAvg[zid] = true
							}
						}
					}
				}
			}
		}

		// Direct PublicPrice read whenever publicStoreVisibility is enabled.
		storeByID := s.worldIdx(o).storeByID
		for _, z := range o.Zones {
			var pSum float64
			cnt := 0
			for _, sid := range z.Stores {
				if st, ok := storeByID[sid]; ok && st.Owner != "" && st.PublicPrice > 0 {
					pSum += float64(st.PublicPrice)
					cnt++
				}
			}
			if cnt >= 2 {
				s.zoneAvgPrice[z.ID] = pSum / float64(cnt)
				s.zoneHasAvg[z.ID] = true
			}
		}

		if newObsAdded {
			s.fitDemandParams(avgSupCost)
		}
	}
}

// fitDemandParams fits (estD, estK) to exact non-stockout observations + stockout lower bounds.
func (s *Strategy) fitDemandParams(avgSupCost float64) {
	if avgSupCost <= 0 || len(s.demandHistory) == 0 {
		return
	}
	var exact []demandObs
	minP, maxP := int64(1<<60), int64(0)
	for _, ob := range s.demandHistory {
		if !ob.stockedOut && ob.sold > 0 {
			exact = append(exact, ob)
			if ob.price < minP {
				minP = ob.price
			}
			if ob.price > maxP {
				maxP = ob.price
			}
		}
	}
	if len(exact) == 0 {
		return
	}

	// With only 1 price level (spread < 3), fit estD directly against current estK.
	if maxP-minP < 3 {
		res := s.estK * avgSupCost
		if s.maxResPrice > 0 && res > s.maxResPrice {
			res = s.maxResPrice
		}
		var num, den float64
		for _, ob := range exact {
			frac := math.Max(0, 1.0-float64(ob.price)/res)
			if frac < 0.05 {
				continue
			}
			cSum := 0
			for _, c := range ob.custs {
				cSum += c
			}
			if cSum > 0 {
				num += float64(ob.sold)
				den += float64(cSum) * frac
			}
		}
		if den > 0 {
			dNew := num / den
			if dNew < 0.3 {
				dNew = 0.3
			}
			if dNew > 5.0 {
				dNew = 5.0
			}
			s.estD = 0.35*s.estD + 0.65*dNew
			s.calibrationHit++
		}
		return
	}

	// With >= 2 distinct prices (spread >= 3), exact 2D search over k in [1.2, 6.5] and optimal d(k).
	kMax := 6.5
	if s.maxResPrice > 0 {
		kb := s.maxResPrice / avgSupCost
		if kb < kMax && kb >= 1.2 {
			kMax = kb
		}
	}

	evalK := func(k float64) (bestD, errSum float64) {
		res := k * avgSupCost
		var num, den float64
		for _, ob := range exact {
			frac := math.Max(0, 1.0-float64(ob.price)/res)
			cSum := 0
			for _, c := range ob.custs {
				cSum += c
			}
			num += float64(ob.sold) * float64(cSum) * frac
			den += float64(cSum) * frac * float64(cSum) * frac
		}
		if den <= 1e-6 {
			return s.estD, 1e18
		}
		d := num / den
		if d < 0.3 {
			d = 0.3
		}
		if d > 5.0 {
			d = 5.0
		}
		var loss float64
		for _, ob := range s.demandHistory {
			pred := 0
			for _, c := range ob.custs {
				pred += core.WillingDemand(c, d, ob.price, res)
			}
			if !ob.stockedOut {
				diff := float64(pred - ob.sold)
				loss += diff * diff
			} else if pred < ob.avail {
				diff := float64(ob.avail - pred)
				loss += diff * diff * 1.5
			}
		}
		// Tiny tie-breaker regularization so exact fits snap cleanly to shifted k (e.g. 2.0 or 4.0).
		reg := 0.04 * ((k-core.DefElasticityK)*(k-core.DefElasticityK) + (d-core.DefDemandPerCustomer)*(d-core.DefDemandPerCustomer))
		return d, loss + reg
	}

	bestK := s.estK
	bestD, bestLoss := evalK(bestK)
	for k := 1.2; k <= kMax+1e-9; k += 0.15 {
		d, loss := evalK(k)
		if loss < bestLoss {
			bestLoss = loss
			bestK = k
			bestD = d
		}
	}
	lo := math.Max(1.15, bestK-0.20)
	hi := math.Min(kMax, bestK+0.20)
	for k := lo; k <= hi+1e-9; k += 0.015 {
		d, loss := evalK(k)
		if loss < bestLoss {
			bestLoss = loss
			bestK = k
			bestD = d
		}
	}

	s.estK = bestK
	s.estD = bestD
	s.calibrationHit++
}

func (s *Strategy) snapshotStores(o *core.Obs, finalPrices map[int64]int64, contestedFracs map[int64]float64, cancelled map[int64]bool) {
	nextSnap := make(map[int64]storeSnapshot, len(o.Mine))
	for _, ms := range o.Mine {
		custs, zids, _ := s.estimateCustomersByZone(o, ms.ID, false)
		deliv := 0
		for _, c := range o.Contracts {
			if cancelled[c.ID] {
				continue
			}
			if c.StoreID == ms.ID && c.Status == core.Active && c.EndTick >= o.Tick+1 {
				deliv += c.Qty
			}
		}
		p := ms.Price
		if fp, ok := finalPrices[ms.ID]; ok {
			p = fp
		}
		cf := contestedFracs[ms.ID]
		if cf <= 0 {
			cf = 1.0
		}
		nextSnap[ms.ID] = storeSnapshot{
			stock:         ms.Stock,
			rating:        ms.Rating,
			price:         p,
			custs:         custs,
			zones:         zids,
			contestedFrac: cf,
			deliv:         deliv,
		}
	}
	s.prevStores = nextSnap
	s.lastObsTick = o.Tick
}
