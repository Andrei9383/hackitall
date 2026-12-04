package vanillageminiv2

import (
	"math"
	"sort"

	"hackitall/bot/internal/core"
)

func (s *Strategy) handlePlaying(o *core.Obs, durationLimitHit bool) []core.Action {
	if len(o.Mine) == 0 {
		return nil
	}

	// Act on ticks, start, or a single DURATION_LIMIT retry within the same tick.
	if o.Why == core.WhyResults {
		if !durationLimitHit || s.durationRetriedTick == o.Tick {
			return nil
		}
		s.durationRetriedTick = o.Tick
	} else if o.Why != core.WhyTick && o.Why != core.WhyStart {
		return nil
	}

	// Update online calibration from the completed tick before making decisions.
	s.updateCalibrationFromTick(o)

	// Tick-0 zero-cost MaxContractDur discovery when PlayingTicks & MaxContractDur are hidden!
	if o.Tick == 0 && o.Set.MaxContractDur == 0 && s.learnedMaxDur == 0 && !s.probedMaxDur && len(o.Suppliers) > 0 {
		s.probedMaxDur = true
		s.probeTick = o.Tick
		cheapest := o.Suppliers[0]
		for _, sup := range o.Suppliers[1:] {
			if sup.Price < cheapest.Price {
				cheapest = sup
			}
		}
		var acts []core.Action
		// Also ensure prices are set on tick 0 (ceilRes since stock is 0).
		resPrice, _ := s.reservationPrice(o)
		ceilRes := maxInt64(1, int64(math.Ceil(resPrice)))
		for _, ms := range o.Mine {
			if ms.Price != ceilRes {
				acts = append(acts, core.Action{
					Kind:  core.SetPrice,
					Store: ms.ID,
					Price: ceilRes,
					Tag:   "tick0-protect",
				})
				s.pricesSent++
			}
		}
		acts = append(acts, core.Action{
			Kind:     core.Sign,
			Supplier: cheapest.ID,
			Store:    o.Mine[0].ID,
			Qty:      1,
			Price:    cheapest.Price,
			Dur:      99999,
			Tag:      "probe-dur",
		})
		s.signsSent++
		return acts
	}

	var actions []core.Action
	cancelled := make(map[int64]bool)

	resPrice, minCost := s.reservationPrice(o)
	maxDur := s.effectiveMaxDur(o)
	knownEnd := o.Set.PlayingTicks > 0
	isFinalSellingTick := knownEnd && int(o.Tick) == o.Set.PlayingTicks-1

	// Copy and sort suppliers by listed price ascending, then free capacity descending.
	sups := make([]core.Supplier, len(o.Suppliers))
	copy(sups, o.Suppliers)
	supFree := make(map[int64]int, len(sups))
	for _, sup := range sups {
		free := sup.Capacity - sup.Used
		if free < 0 {
			free = 0
		}
		supFree[sup.ID] = free
	}
	sort.Slice(sups, func(i, j int) bool {
		if sups[i].Price != sups[j].Price {
			return sups[i].Price < sups[j].Price
		}
		if supFree[sups[i].ID] != supFree[sups[j].ID] {
			return supFree[sups[i].ID] > supFree[sups[j].ID]
		}
		return sups[i].ID < sups[j].ID
	})

	// Estimate market-clearing supplier price based on total map demand.
	clearingSupPrice := s.estimateClearingSupplierPrice(o, sups, resPrice, minCost)

	// Preliminary base prices to evaluate contract cancellations.
	prelimPrices, prelimBase := s.chooseOptimalPrices(o, cancelled, false)

	// Track per-store active deliveries scheduled for next tick (for safe EndTick-1 cancellation).
	activeNextByStore := make(map[int64]int, len(o.Mine))
	for _, c := range o.Contracts {
		if c.Status == core.Active && c.EndTick >= o.Tick+1 {
			activeNextByStore[c.StoreID] += c.Qty
		}
	}
	myStoreByID := make(map[int64]core.Store, len(o.Stores))
	for _, st := range o.Stores {
		myStoreByID[st.ID] = st
	}
	mineByID := make(map[int64]core.MyStore, len(o.Mine))
	for _, ms := range o.Mine {
		mineByID[ms.ID] = ms
	}

	var expectedRefundCash int64

	// 1. Contract Cancellations: doomed QUEUED + profitable ACTIVE at EndTick-1!
	// Process EndTick-1 cancels sorted by highest refund per unit first.
	contractsCopy := make([]core.Contract, len(o.Contracts))
	copy(contractsCopy, o.Contracts)
	sort.Slice(contractsCopy, func(i, j int) bool {
		if contractsCopy[i].Price != contractsCopy[j].Price {
			return contractsCopy[i].Price > contractsCopy[j].Price
		}
		return contractsCopy[i].ID < contractsCopy[j].ID
	})

	for _, c := range contractsCopy {
		// 1a. Doomed QUEUED contract: will expire without delivering.
		if c.Status == core.Queued && c.EndTick-o.Tick <= 1 {
			actions = append(actions, core.Action{
				Kind:     core.Cancel,
				Contract: c.ID,
				Tag:      "cancel-doomed",
			})
			cancelled[c.ID] = true
			s.cancelsSent++
			refund := core.Refund(c.Price, c.Qty, c.Duration, c.StartTick, c.EndTick, o.Tick, s.estCancelPenPct)
			expectedRefundCash += refund
			s.pendingCancels[c.ID] = pendingCancel{
				price: c.Price, qty: c.Qty, dur: c.Duration,
				startTick: c.StartTick, endTick: c.EndTick, tick: o.Tick,
			}
			continue
		}

		// 1b. ACTIVE contract at EndTick - 1: check if cancelling beats letting it deliver 1 last time and expire!
		if c.Status == core.Active && c.EndTick == o.Tick+1 && s.params.earlyCancelEnabled() {
			refund := core.Refund(c.Price, c.Qty, c.Duration, c.StartTick, c.EndTick, o.Tick, s.estCancelPenPct)
			refundPerUnit := float64(refund) / float64(maxInt(1, c.Qty))

			ms, ok := mineByID[c.StoreID]
			if !ok {
				continue
			}

			sellP := prelimPrices[c.StoreID]
			if sellP <= 0 {
				sellP = prelimBase[c.StoreID]
			}
			baseDem, _ := s.estimateStoreDemand(o, c.StoreID, prelimBase[c.StoreID], resPrice, false)

			// How much stock + other active deliveries do we have WITHOUT this contract?
			otherDeliv := activeNextByStore[c.StoreID] - c.Qty
			availWithout := ms.Stock + otherDeliv
			if ms.Shelf > 0 && availWithout > ms.Shelf {
				availWithout = ms.Shelf
			}
			availWith := ms.Stock + activeNextByStore[c.StoreID]
			if ms.Shelf > 0 && availWith > ms.Shelf {
				availWith = ms.Shelf
			}
			effectiveDelivered := availWith - availWithout // excludes shelf overflow!

			shouldCancel := false
			if isFinalSellingTick {
				// On final tick T-1, keeping delivers `effectiveDelivered` units:
				// units sold earn `sellP`, unsold leftover units earn `minCost`.
				willingLast, _ := s.estimateStoreDemand(o, c.StoreID, sellP, resPrice, false)
				soldWithout := minInt(willingLast, availWithout)
				soldWith := minInt(willingLast, availWith)
				extraSold := soldWith - soldWithout
				extraLeftover := effectiveDelivered - extraSold
				keepValue := float64(extraSold)*float64(sellP) + float64(extraLeftover)*float64(minCost)
				if float64(refund) > keepValue {
					shouldCancel = true
				}
			} else {
				// Mid-game: NEVER surrender scarce active capacity on a saturated supplier unless
				// we ALREADY have active replacement/buffer covering next tick or pure arbitrage!
				replaceUnitCost := float64(minCost+2) * s.effUnitCostMult(maxDur)
				totalFreeAll := 0
				for _, sup := range sups {
					totalFreeAll += supFree[sup.ID]
				}
				supplyTight := totalFreeAll < c.Qty*2

				if effectiveDelivered <= 0 {
					// Would completely overflow shelf anyway -> always cancel!
					shouldCancel = refund > 0
				} else if availWithout >= baseDem {
					// Already covered for next tick (overlap replacement or shelf buffer)!
					if !supplyTight && refundPerUnit > replaceUnitCost && float64(refund) > float64(effectiveDelivered)*replaceUnitCost {
						shouldCancel = true
					} else if supplyTight && refundPerUnit > replaceUnitCost*1.15 && availWithout >= baseDem*3/2 {
						// Even if tight, cancel if we have >1.5 ticks of buffer + active replacement.
						shouldCancel = true
					}
				} else if !supplyTight {
					// Cancelling would leave us short by `shortfall` units on next tick.
					shortfall := minInt(effectiveDelivered, baseDem-availWithout)
					covered := effectiveDelivered - shortfall
					keepValue := float64(shortfall)*float64(sellP) + float64(covered)*replaceUnitCost
					if float64(refund) > keepValue {
						shouldCancel = true
					}
				} else if refundPerUnit > float64(sellP)*1.05 {
					// Even under saturation, if refund exceeds selling price (e.g. long queue wait), cancel.
					shouldCancel = true
				}
			}

			if shouldCancel {
				actions = append(actions, core.Action{
					Kind:     core.Cancel,
					Contract: c.ID,
					Tag:      "cancel-end-1",
				})
				cancelled[c.ID] = true
				activeNextByStore[c.StoreID] -= c.Qty
				supFree[c.SupplierID] += c.Qty
				expectedRefundCash += refund
				s.cancelsSent++
				s.earlyCancels++
				s.pendingCancels[c.ID] = pendingCancel{
					price: c.Price, qty: c.Qty, dur: c.Duration,
					startTick: c.StartTick, endTick: c.EndTick, tick: o.Tick,
				}
			}
		}
	}

	// 2. Final Dynamic Pricing (recomputed after cancellations so availNext is exact!).
	finalPrices, basePrices := s.chooseOptimalPrices(o, cancelled, true)
	for _, ms := range o.Mine {
		pSet := finalPrices[ms.ID]
		if pSet != ms.Price {
			actions = append(actions, core.Action{
				Kind:  core.SetPrice,
				Store: ms.ID,
				Price: pSet,
				Tag:   "reprice-v2",
			})
			s.pricesSent++
		}
	}

	// Snapshot store state (with finalPrices & post-cancel deliveries) for next-tick calibration.
	s.snapshotStores(o, finalPrices, cancelled)

	// 3. Sign Replacement Supply Contracts (avoid duplicate sign loops in same tick).
	if s.lastSignTick == o.Tick && !durationLimitHit {
		return actions
	}

	if len(sups) == 0 {
		return actions
	}

	// Determine target contract duration (with optimal end-of-game dur = rem + 1!).
	dur := maxDur
	remTicks := 0
	if knownEnd {
		remTicks = o.Set.PlayingTicks - int(o.Tick)
		if remTicks <= 1 {
			return actions
		}
		if remTicks < maxDur {
			// dur = remTicks + 1 keeps the contract alive at tick T so ScoringService pays the 1.6x refund!
			dur = minInt(maxDur, remTicks+1)
		}
	}
	if dur < 2 {
		return actions
	}

	// Check if enough free capacity exists across affordable suppliers to support overlap renewal at EndTick-2.
	totalAffordableFree := 0
	for _, sup := range sups {
		if sup.Price <= clearingSupPrice+2 {
			totalAffordableFree += supFree[sup.ID]
		}
	}
	canOverlapRenew := s.earlyCancelWorthwhile(dur) && totalAffordableFree >= 80

	// Compute needed quantity per store first so we can do working-capital duration adaptation across ALL stores!
	type storeNeed struct {
		ms        core.MyStore
		pBase     int64
		targetDem int
		needQty   int
	}
	var needs []storeNeed
	totalNeedQty := 0

	for _, ms := range o.Mine {
		pBase := basePrices[ms.ID]
		targetDem, _ := s.estimateStoreDemand(o, ms.ID, pBase, resPrice, false)
		if targetDem <= 0 {
			targetDem = 10
		}
		if ms.Shelf > 0 && targetDem > ms.Shelf {
			targetDem = ms.Shelf
		}

		// Supply already scheduled to deliver on tick o.Tick + 2.
		// If we plan to cancel an ACTIVE contract at EndTick-1 (i.e. next tick, when EndTick == o.Tick+2),
		// exclude it from scheduled so we overlap-renew it NOW (1 tick early) for zero gap!
		scheduled := 0
		for _, c := range o.Contracts {
			if cancelled[c.ID] {
				continue
			}
			if c.StoreID != ms.ID {
				continue
			}
			if c.EndTick >= o.Tick+3 {
				scheduled += c.Qty
			} else if c.EndTick == o.Tick+2 {
				// Will we cancel this contract next tick?
				willCancelNext := canOverlapRenew && c.Status == core.Active &&
					(!knownEnd || int(o.Tick)+2 < o.Set.PlayingTicks)
				if !willCancelNext {
					scheduled += c.Qty
				}
			}
		}

		// Expected stock remaining after tick o.Tick + 1 sales.
		availNext := ms.Stock + activeNextByStore[ms.ID]
		if ms.Shelf > 0 && availNext > ms.Shelf {
			availNext = ms.Shelf
		}
		expectedSoldNext, _ := s.estimateStoreDemand(o, ms.ID, finalPrices[ms.ID], resPrice, false)
		expectedSoldNext = minInt(expectedSoldNext, availNext)
		projectedStockAfterNext := availNext - expectedSoldNext

		needQty := targetDem - scheduled

		// End-of-game drawdown vs mid-game safety buffer.
		if knownEnd && remTicks <= dur+2 {
			// Total units we expect to sell over ticks o.Tick+2 .. T (which is remTicks-1 ticks).
			futureSellTicks := maxInt(1, remTicks-1)
			totalFutureSales := futureSellTicks * targetDem
			// Total deliveries already scheduled over ticks o.Tick+2 .. T.
			alreadyFutureDeliv := 0
			for _, c := range o.Contracts {
				if cancelled[c.ID] || c.StoreID != ms.ID {
					continue
				}
				lastDelivTick := c.EndTick
				if knownEnd && lastDelivTick > int64(o.Set.PlayingTicks) {
					lastDelivTick = int64(o.Set.PlayingTicks)
				}
				// Account for planned EndTick-1 cancellation if mid-game.
				if canOverlapRenew && c.Status == core.Active && c.EndTick == o.Tick+2 && int(c.EndTick) < o.Set.PlayingTicks {
					continue
				}
				if lastDelivTick >= o.Tick+2 {
					ticksLeft := int(lastDelivTick - (o.Tick + 1))
					alreadyFutureDeliv += ticksLeft * c.Qty
				}
			}
			totalDeficit := totalFutureSales - projectedStockAfterNext - alreadyFutureDeliv
			if totalDeficit <= 0 {
				needQty = 0
			} else {
				// Deliveries from a new contract signed now cover futureSellTicks ticks.
				perTickNeeded := int(math.Ceil(float64(totalDeficit) / float64(futureSellTicks)))
				if needQty > perTickNeeded {
					needQty = perTickNeeded
				}
			}
		} else {
			// Mid-game: target a modest shelf buffer (~25% of targetDem) to handle rating growth & queue hiccups.
			desiredBuffer := int(math.Round(float64(targetDem) * s.params.ShelfBufferFrac))
			if ms.Shelf > 0 && targetDem+desiredBuffer > ms.Shelf {
				desiredBuffer = maxInt(0, ms.Shelf-targetDem)
			}
			if projectedStockAfterNext < desiredBuffer {
				// Spread replenishment gently over ~3 ticks to avoid overshoot/overflow.
				topUp := (desiredBuffer - projectedStockAfterNext + 2) / 3
				needQty += topUp
			} else if projectedStockAfterNext > desiredBuffer+targetDem/2 {
				excess := projectedStockAfterNext - desiredBuffer
				needQty -= excess / 2
			}
		}

		// Cap so total deliveries on tick+2 won't overflow shelf!
		if ms.Shelf > 0 {
			maxSafeDeliv := ms.Shelf - projectedStockAfterNext
			if maxSafeDeliv < 0 {
				maxSafeDeliv = 0
			}
			if scheduled+needQty > maxSafeDeliv {
				needQty = maxSafeDeliv - scheduled
			}
		}
		if needQty < 0 {
			needQty = 0
		}
		// Avoid signing tiny 1-6 unit micro-contracts every tick when already >=92% covered with shelf stock.
		if needQty > 0 && needQty < 8 && scheduled*100 >= targetDem*92 && projectedStockAfterNext >= targetDem/4 {
			needQty = 0
		}
		if needQty > 0 {
			needs = append(needs, storeNeed{
				ms:        ms,
				pBase:     pBase,
				targetDem: targetDem,
				needQty:   needQty,
			})
			totalNeedQty += needQty
		}
	}

	if totalNeedQty <= 0 {
		return actions
	}

	availCash := o.Balance + expectedRefundCash
	// Working-capital ramp-up adaptation: if cash cannot cover all stores' needs at full maxDur,
	// shorten dur so ALL stores get full supply immediately instead of starving store #2!
	estOffer := sups[0].Price + 2
	if estOffer < 1 {
		estOffer = 1
	}
	if int64(totalNeedQty)*estOffer*int64(dur) > availCash && dur > 3 {
		affordDur := int(availCash / (int64(totalNeedQty) * estOffer))
		if affordDur < 3 {
			affordDur = 3
		}
		if affordDur < dur {
			dur = affordDur
		}
	}

	// Guard against hitting live contract limit (256 server limit).
	liveContracts := len(o.Contracts) - len(cancelled)
	signedAny := false

	// Allocate contracts across stores (highest-need store first, or round-robin fairness).
	for _, sn := range needs {
		needQty := sn.needQty
		// First pass: suppliers with free capacity.
		for _, sup := range sups {
			if needQty <= 0 || liveContracts >= 200 {
				break
			}
			free := supFree[sup.ID]
			if free <= 0 || sup.Capacity <= 0 {
				continue
			}
			offer, ok := s.chooseOfferPrice(o, sup, clearingSupPrice, sn.pBase, dur, false)
			if !ok {
				continue
			}
			costPerUnitTotal := offer * int64(dur)
			if costPerUnitTotal <= 0 {
				continue
			}
			qTotal := minInt(needQty, free)
			maxAfford := int(availCash / costPerUnitTotal)
			if qTotal > maxAfford {
				qTotal = maxAfford
			}
			if qTotal <= 0 {
				continue
			}

			// Split large orders into tranches so partial capacity still activates under contention.
			tranches := splitTranches(qTotal, s.params.MaxTrancheQty, sup.Capacity)
			for _, q := range tranches {
				if q <= 0 || liveContracts >= 200 {
					break
				}
				actions = append(actions, core.Action{
					Kind:     core.Sign,
					Supplier: sup.ID,
					Store:    sn.ms.ID,
					Qty:      q,
					Price:    offer,
					Dur:      dur,
					Tag:      "supply-v2",
				})
				s.signsSent++
				signedAny = true
				liveContracts++
				availCash -= costPerUnitTotal * int64(q)
				supFree[sup.ID] -= q
				needQty -= q
			}
		}

		// Second pass: if all affordable suppliers are saturated, queue a competitive tranche on the cheapest supplier.
		if needQty > 0 && liveContracts < 200 {
			for _, sup := range sups {
				if sup.Capacity <= 0 {
					continue
				}
				q := minInt(needQty, maxInt(1, minInt(s.params.MaxTrancheQty, sup.Capacity/4)))
				offer, ok := s.chooseOfferPrice(o, sup, clearingSupPrice, sn.pBase, dur, true)
				if !ok {
					continue
				}
				costPerUnitTotal := offer * int64(dur)
				if costPerUnitTotal <= 0 {
					continue
				}
				maxAfford := int(availCash / costPerUnitTotal)
				if q > maxAfford {
					q = maxAfford
				}
				if q <= 0 {
					continue
				}
				actions = append(actions, core.Action{
					Kind:     core.Sign,
					Supplier: sup.ID,
					Store:    sn.ms.ID,
					Qty:      q,
					Price:    offer,
					Dur:      dur,
					Tag:      "supply-queue-v2",
				})
				s.signsSent++
				signedAny = true
				liveContracts++
				availCash -= costPerUnitTotal * int64(q)
				break
			}
		}
	}

	if signedAny {
		s.lastSignTick = o.Tick
	}
	return actions
}

func (s *Strategy) estimateClearingSupplierPrice(o *core.Obs, sortedSups []core.Supplier, resPrice float64, minCost int64) int64 {
	if len(sortedSups) == 0 {
		return minCost
	}
	totalPop := 0
	for _, z := range o.Zones {
		totalPop += z.Population
	}
	if totalPop <= 0 {
		totalPop = 1500
	}
	// Estimate total market demand across all stores at typical prices (~45% of demand pool).
	estMapDemand := int(math.Round(float64(totalPop) * s.estD * 0.48))
	cumCap := 0
	for _, sup := range sortedSups {
		cumCap += sup.Capacity
		if cumCap >= estMapDemand {
			return sup.Price
		}
	}
	return sortedSups[len(sortedSups)-1].Price
}

func (s *Strategy) chooseOfferPrice(o *core.Obs, sup core.Supplier, clearingPrice, sellPrice int64, dur int, saturated bool) (int64, bool) {
	if sup.Price <= 0 || dur < 2 {
		return 0, false
	}

	var prem int64
	if sup.Price < clearingPrice {
		// Cheap contested drill: bid ahead of listed+0 and listed+1 bots while staying cheaper than clearingPrice!
		basePrem := s.params.ContestedTick0Prem
		if o.Tick > 0 {
			util := 0.0
			if sup.Capacity > 0 {
				util = float64(sup.Used) / float64(sup.Capacity)
			}
			if util < 0.60 && s.supPremium[sup.ID] == 0 {
				basePrem = 1
			}
		}
		prem = maxInt64(basePrem, s.supPremium[sup.ID])
		maxGap := clearingPrice - sup.Price - 1
		if maxGap >= 1 && prem > maxGap && !saturated {
			prem = maxGap
		}
	} else {
		// Marginal or expensive drill: 0 premium when uncontested, bump only if tight or queue-contested.
		prem = s.supPremium[sup.ID]
		if sup.Capacity > 0 && float64(sup.Used)/float64(sup.Capacity) >= 0.78 {
			prem = maxInt64(prem, 1)
		}
	}
	if saturated {
		prem = maxInt64(prem+1, 2)
	}
	if prem < 0 {
		prem = 0
	}

	offer := sup.Price + prem
	// Ensure contract is profitable using effective unit cost multiplier.
	mult := s.effUnitCostMult(dur)
	maxOffer := int64(math.Floor(float64(sellPrice) * 0.92 / mult))
	if offer > maxOffer {
		offer = maxOffer
	}
	if offer < sup.Price {
		if float64(sup.Price)*mult >= float64(sellPrice) {
			return 0, false
		}
		offer = sup.Price
	}
	if offer > 1_000_000 {
		offer = 1_000_000
	}
	return offer, true
}

func splitTranches(qty, maxTranche, supCap int) []int {
	if qty <= 0 {
		return nil
	}
	if maxTranche <= 0 {
		maxTranche = 75
	}
	capChunk := maxInt(30, supCap/6)
	limit := minInt(maxTranche, capChunk)
	if limit < 25 {
		limit = 25
	}
	if qty <= limit+15 {
		return []int{qty}
	}
	n := (qty + limit - 1) / limit
	if n > 4 {
		n = 4
	}
	out := make([]int, 0, n)
	rem := qty
	for i := 0; i < n; i++ {
		chunk := rem / (n - i)
		if chunk > 0 {
			out = append(out, chunk)
			rem -= chunk
		}
	}
	return out
}
