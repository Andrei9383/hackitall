package vanillageminiv3

import (
	"math"
	"sort"

	"hackitall/bot/internal/core"
)

func (s *Strategy) handlePlaying(o *core.Obs, ev resultEvents) []core.Action {
	if len(o.Mine) == 0 {
		return nil
	}

	// Act on ticks, start, or bounded WhyResults callbacks (probes / DURATION_LIMIT).
	if o.Why == core.WhyResults {
		if s.resultsRetriedTick != o.Tick {
			s.resultsRetriedTick = o.Tick
			s.resultsRetryCount = 0
		}
		if s.resultsRetryCount >= 3 {
			return nil
		}
		if !ev.durationLimitHit && !ev.penProbeSigned && !ev.penProbeCalDone {
			return nil
		}
		s.resultsRetryCount++
	} else if o.Why != core.WhyTick && o.Why != core.WhyStart {
		return nil
	}

	// Update online calibration from the completed tick before making decisions.
	s.updateCalibrationFromTick(o)

	// Tick-0 fast probes: discover BOTH exact MaxContractDur (0 cost) AND exact CancelPenaltyPercent (~21-108 credits)!
	if o.Tick == 0 && len(o.Suppliers) > 0 {
		cheapest := o.Suppliers[0]
		for _, sup := range o.Suppliers[1:] {
			if sup.Price < cheapest.Price {
				cheapest = sup
			}
		}

		needDurProbe := o.Set.MaxContractDur == 0 && s.learnedMaxDur == 0 && !s.probedMaxDur
		needPenProbe := s.params.penProbeEnabled() && !s.penCalibrated && !s.probedPen && cheapest.Price > 0 && cheapest.Capacity > 0

		// Step 1: Fire probes on initial Tick 0 callback (plus set protective 1,000,000 prices!).
		if needDurProbe || needPenProbe {
			var acts []core.Action
			protectP := int64(1_000_000)
			if !s.params.zeroStockMaxEnabled() {
				resPrice, _ := s.reservationPrice(o)
				protectP = maxInt64(1, int64(math.Ceil(resPrice)))
			}
			for _, ms := range o.Mine {
				if ms.Price != protectP {
					acts = append(acts, core.Action{
						Kind:  core.SetPrice,
						Store: ms.ID,
						Price: protectP,
						Tag:   "tick0-protect",
					})
					s.pricesSent++
				}
			}
			if needDurProbe {
				s.probedMaxDur = true
				s.probeTick = o.Tick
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
			}
			if needPenProbe {
				// Use remCost >= 200 so integer floor rounding resolves exact penalty % cleanly (e.g. 20% not 19%).
				probeQty := int(math.Ceil(200.0 / float64(maxInt64(1, 2*cheapest.Price))))
				if probeQty < 1 {
					probeQty = 1
				}
				if probeQty > cheapest.Capacity {
					probeQty = cheapest.Capacity
				}
				probeCost := cheapest.Price * int64(probeQty) * 2
				if probeCost > 0 && probeCost <= o.Balance/30 {
					s.probedPen = true
					acts = append(acts, core.Action{
						Kind:     core.Sign,
						Supplier: cheapest.ID,
						Store:    o.Mine[0].ID,
						Qty:      probeQty,
						Price:    cheapest.Price,
						Dur:      2,
						Tag:      "probe-pen",
					})
					s.signsSent++
				} else {
					s.probedPen = true
					s.penProbeDone = true
				}
			}
			return acts
		}

		// Step 2: Cancel the 2-tick penalty probe as soon as its ContractID arrives on Tick 0!
		if s.penProbeID > 0 && !s.penProbeCancel {
			s.penProbeCancel = true
			var probeContract *core.Contract
			for i := range o.Contracts {
				if o.Contracts[i].ID == s.penProbeID {
					probeContract = &o.Contracts[i]
					break
				}
			}
			if probeContract != nil {
				s.pendingCancels[probeContract.ID] = pendingCancel{
					price: probeContract.Price, qty: probeContract.Qty, dur: probeContract.Duration,
					startTick: probeContract.StartTick, endTick: probeContract.EndTick, tick: o.Tick,
					isProbe: true,
				}
				s.cancelsSent++
				cancelAct := core.Action{
					Kind:     core.Cancel,
					Contract: probeContract.ID,
					Tag:      "cancel-probe-pen",
				}
				// If we have plenty of time in tick 0 (finals 2000ms, or arena low-latency 1-5ms),
				// wait 1 RTT for the cancel result so Tick-0 signing uses exact estCancelPenPct!
				fastEnough := o.Set.TickMs == 0 || o.Set.TickMs >= 400 || s.estOneWayMs <= 35
				if fastEnough {
					return []core.Action{cancelAct}
				}
				// Otherwise fall through and combine cancel + sign in the same batch!
				s.penProbeDone = true
				acts := s.runPlayingTick(o, ev, []core.Action{cancelAct}, map[int64]bool{probeContract.ID: true})
				return acts
			}
			s.penProbeDone = true
		}
	}

	return s.runPlayingTick(o, ev, nil, nil)
}

func (s *Strategy) runPlayingTick(o *core.Obs, ev resultEvents, preActions []core.Action, preCancelled map[int64]bool) []core.Action {
	actions := append([]core.Action(nil), preActions...)
	cancelled := make(map[int64]bool)
	for k, v := range preCancelled {
		cancelled[k] = v
	}

	resPrice, minCost := s.reservationPrice(o)
	maxDur := s.effectiveMaxDur(o)
	knownEnd := o.Set.PlayingTicks > 0
	softEndT, hasSoftEnd := s.softHorizonEnd(o)
	isFinalSellingTick := knownEnd && int(o.Tick) == o.Set.PlayingTicks-1
	isSoftFinalTick := !knownEnd && hasSoftEnd && int(o.Tick) == softEndT-1

	// Copy and sort suppliers by listed price ascending, then free capacity descending.
	sups := make([]core.Supplier, len(o.Suppliers))
	copy(sups, o.Suppliers)
	supFree := make(map[int64]int, len(sups))
	supByID := make(map[int64]core.Supplier, len(sups))
	for _, sup := range sups {
		free := sup.Capacity - sup.Used
		if free < 0 {
			free = 0
		}
		supFree[sup.ID] = free
		supByID[sup.ID] = sup
	}
	sort.Slice(sups, func(i, j int) bool {
		effI := sups[i].Price + s.supPremium[sups[i].ID]
		effJ := sups[j].Price + s.supPremium[sups[j].ID]
		if effI != effJ {
			return effI < effJ
		}
		if sups[i].Price != sups[j].Price {
			return sups[i].Price < sups[j].Price
		}
		if supFree[sups[i].ID] != supFree[sups[j].ID] {
			return supFree[sups[i].ID] > supFree[sups[j].ID]
		}
		return sups[i].ID < sups[j].ID
	})

	clearingSupPrice := s.estimateClearingSupplierPrice(o, sups, resPrice, minCost)

	// Preliminary base prices to evaluate contract cancellations.
	prelimPrices, prelimBase, _ := s.chooseOptimalPrices(o, cancelled, false)

	activeNextByStore := make(map[int64]int, len(o.Mine))
	for _, c := range o.Contracts {
		if cancelled[c.ID] {
			continue
		}
		if c.Status == core.Active && c.EndTick >= o.Tick+1 {
			activeNextByStore[c.StoreID] += c.Qty
		}
	}
	mineByID := make(map[int64]core.MyStore, len(o.Mine))
	for _, ms := range o.Mine {
		mineByID[ms.ID] = ms
	}

	var expectedRefundCash int64
	freedCheapSlots := make(map[int64]int) // supplierID -> qty we just freed via EndTick-1 cancel

	// 1. Contract Cancellations: doomed QUEUED + stuck short QUEUED + profitable ACTIVE at EndTick-1!
	contractsCopy := make([]core.Contract, len(o.Contracts))
	copy(contractsCopy, o.Contracts)
	sort.Slice(contractsCopy, func(i, j int) bool {
		if contractsCopy[i].Price != contractsCopy[j].Price {
			return contractsCopy[i].Price > contractsCopy[j].Price
		}
		return contractsCopy[i].ID < contractsCopy[j].ID
	})

	for _, c := range contractsCopy {
		if cancelled[c.ID] {
			continue
		}

		// 1a. Doomed QUEUED contract: will expire next tick without delivering (only cancel if refund > 0!).
		if c.Status == core.Queued && c.EndTick-o.Tick <= 1 {
			refund := core.Refund(c.Price, c.Qty, c.Duration, c.StartTick, c.EndTick, o.Tick, s.estCancelPenPct)
			if refund > 0 {
				actions = append(actions, core.Action{
					Kind:     core.Cancel,
					Contract: c.ID,
					Tag:      "cancel-doomed",
				})
				cancelled[c.ID] = true
				s.cancelsSent++
				expectedRefundCash += refund
				s.pendingCancels[c.ID] = pendingCancel{
					price: c.Price, qty: c.Qty, dur: c.Duration,
					startTick: c.StartTick, endTick: c.EndTick, tick: o.Tick,
				}
			}
			continue
		}

		// 1a-ii. Conservative early exit of hopelessly stuck short QUEUED contracts ONLY when penalty is low (<= 30%),
		// it has already been stuck >= 2 ticks, and ANOTHER affordable supplier has ample free capacity (>= 2x qty).
		if c.Status == core.Queued && s.estCancelPenPct <= 30 && c.Duration <= 6 && s.stuckTicks[c.ID] >= 2 && c.EndTick-o.Tick <= 2 {
			if supFree[c.SupplierID] < c.Qty {
				otherFree := 0
				for _, sup := range sups {
					if sup.ID != c.SupplierID && sup.Price <= clearingSupPrice+1 {
						otherFree += supFree[sup.ID]
					}
				}
				if otherFree >= c.Qty*2 {
					refund := core.Refund(c.Price, c.Qty, c.Duration, c.StartTick, c.EndTick, o.Tick, s.estCancelPenPct)
					if refund > 0 {
						actions = append(actions, core.Action{
							Kind:     core.Cancel,
							Contract: c.ID,
							Tag:      "cancel-stuck-q",
						})
						cancelled[c.ID] = true
						s.cancelsSent++
						expectedRefundCash += refund
						s.pendingCancels[c.ID] = pendingCancel{
							price: c.Price, qty: c.Qty, dur: c.Duration,
							startTick: c.StartTick, endTick: c.EndTick, tick: o.Tick,
						}
						continue
					}
				}
			}
		}

		// 1b. ACTIVE contract at EndTick - 1: cancel iff refund strictly beats keeping 1 last delivery!
		if c.Status == core.Active && c.EndTick == o.Tick+1 && s.params.earlyCancelEnabled() {
			refund := core.Refund(c.Price, c.Qty, c.Duration, c.StartTick, c.EndTick, o.Tick, s.estCancelPenPct)
			if refund <= 0 {
				continue
			}
			refundPerUnit := float64(refund) / float64(maxInt(1, c.Qty))

			ms, ok := mineByID[c.StoreID]
			if !ok {
				continue
			}
			sellP := prelimPrices[c.StoreID]
			if sellP <= 0 || sellP >= 500_000 {
				sellP = prelimBase[c.StoreID]
			}
			baseDem, _ := s.estimateStoreDemand(o, c.StoreID, prelimBase[c.StoreID], resPrice, false)

			otherDeliv := activeNextByStore[c.StoreID] - c.Qty
			availWithout := ms.Stock + otherDeliv
			if ms.Shelf > 0 && availWithout > ms.Shelf {
				availWithout = ms.Shelf
			}
			availWith := ms.Stock + activeNextByStore[c.StoreID]
			if ms.Shelf > 0 && availWith > ms.Shelf {
				availWith = ms.Shelf
			}
			effectiveDelivered := availWith - availWithout

			shouldCancel := false
			if isFinalSellingTick {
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
				// Replacement unit cost on this supplier (or cheapest free supplier):
				// Note: cancelling frees c.Qty on c.SupplierID RIGHT NOW so we can immediately renew on it!
				replaceBase := c.Price
				if replaceBase < minCost {
					replaceBase = minCost
				}
				replaceUnitCost := float64(replaceBase) * s.effUnitCostMult(maxDur)

				// Check if c actually beats expiration mathematically (accounts for both w=1 and w>=2!).
				if effectiveDelivered <= 0 {
					// Pure shelf overflow -> always cancel for cash refund!
					shouldCancel = true
				} else if availWithout >= baseDem {
					// Next tick is ALREADY 100% covered by shelf buffer or other active contracts!
					if float64(refund) > float64(effectiveDelivered)*replaceUnitCost*1.01 {
						shouldCancel = true
					}
				} else {
					// Cancelling would leave a shortfall on next tick: only cancel if refund beats
					// lost revenue + replacement value (rare, e.g. long queue wait w>=3 or high margin refund).
					shortfall := minInt(effectiveDelivered, baseDem-availWithout)
					covered := effectiveDelivered - shortfall
					keepValue := float64(shortfall)*float64(sellP) + float64(covered)*replaceUnitCost
					if float64(refund) > keepValue*1.02 && refundPerUnit > replaceUnitCost {
						shouldCancel = true
					}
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
				freedCheapSlots[c.SupplierID] += c.Qty
				expectedRefundCash += refund
				s.cancelsSent++
				s.earlyCancels++
				s.pendingCancels[c.ID] = pendingCancel{
					price: c.Price, qty: c.Qty, dur: c.Duration,
					startTick: c.StartTick, endTick: c.EndTick, tick: o.Tick,
				}
			}
		}

		// 1c. Chronic shelf-overflow guard (e.g. shifted low demandPerCustomer after Tick-0 signing):
		// If a long active contract is dumping goods past shelf capacity and penalty <= 35%,
		// cancelling recovers (1-pen) instead of destroying 100% of overflow units every tick!
		if c.Status == core.Active && c.EndTick >= o.Tick+3 && s.estCancelPenPct <= 35 {
			if ms, ok := mineByID[c.StoreID]; ok && ms.Shelf > 0 {
				baseDem, _ := s.estimateStoreDemand(o, c.StoreID, prelimBase[c.StoreID], resPrice, false)
				if ms.Stock+activeNextByStore[c.StoreID] > ms.Shelf+c.Qty/2 && activeNextByStore[c.StoreID] > maxInt(baseDem*3/2, baseDem+20) && activeNextByStore[c.StoreID]-c.Qty >= baseDem {
					refund := core.Refund(c.Price, c.Qty, c.Duration, c.StartTick, c.EndTick, o.Tick, s.estCancelPenPct)
					if refund > 0 {
						actions = append(actions, core.Action{
							Kind:     core.Cancel,
							Contract: c.ID,
							Tag:      "cancel-overflow",
						})
						cancelled[c.ID] = true
						activeNextByStore[c.StoreID] -= c.Qty
						supFree[c.SupplierID] += c.Qty
						expectedRefundCash += refund
						s.cancelsSent++
						s.pendingCancels[c.ID] = pendingCancel{
							price: c.Price, qty: c.Qty, dur: c.Duration,
							startTick: c.StartTick, endTick: c.EndTick, tick: o.Tick,
						}
					}
				}
			}
		}
	}

	// 2. Final Dynamic Pricing (recomputed after cancellations so availNext is exact!).
	finalPrices, basePrices, contestedFracs := s.chooseOptimalPrices(o, cancelled, true)
	for _, ms := range o.Mine {
		pSet := finalPrices[ms.ID]
		if pSet != ms.Price {
			actions = append(actions, core.Action{
				Kind:  core.SetPrice,
				Store: ms.ID,
				Price: pSet,
				Tag:   "reprice-v3",
			})
			s.pricesSent++
		}
	}

	// Snapshot store state for next-tick calibration.
	s.snapshotStores(o, finalPrices, contestedFracs, cancelled)

	// 3. Sign Replacement Supply Contracts.
	if s.lastSignTick == o.Tick && !ev.durationLimitHit && !ev.penProbeCalDone {
		return actions
	}
	if len(sups) == 0 {
		return actions
	}

	// Determine target contract duration.
	dur := maxDur
	remTicks := 0
	if knownEnd {
		remTicks = o.Set.PlayingTicks - int(o.Tick)
		if remTicks <= 1 {
			return actions
		}
		if remTicks < maxDur {
			// dur = remTicks + 1 keeps contract alive at tick T so ScoringService pays the refund!
			dur = minInt(maxDur, remTicks+1)
		}
	} else if hasSoftEnd {
		remTicks = softEndT - int(o.Tick)
	}
	if dur < 2 {
		return actions
	}

	worthEarlyCancel := s.earlyCancelWorthwhile(dur)

	// Identify genuinely stuck QUEUED contracts (stuck >= 2 ticks AND supplier still full).
	stuckQueued := make(map[int64]bool)
	for _, c := range o.Contracts {
		if cancelled[c.ID] || c.Status != core.Queued {
			continue
		}
		if s.stuckTicks[c.ID] >= 2 && supFree[c.SupplierID] < c.Qty {
			stuckQueued[c.ID] = true
		}
	}

	type storeNeed struct {
		ms        core.MyStore
		pBase     int64
		targetDem int
		needQty   int
		stuckQty  int
		isBridge  bool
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

		// Expected stock remaining after tick o.Tick + 1 sales.
		availNext := ms.Stock + activeNextByStore[ms.ID]
		if ms.Shelf > 0 && availNext > ms.Shelf {
			availNext = ms.Shelf
		}
		expectedSoldNext, _ := s.estimateStoreDemand(o, ms.ID, finalPrices[ms.ID], resPrice, false)
		if finalPrices[ms.ID] >= 500_000 {
			expectedSoldNext = 0
		}
		expectedSoldNext = minInt(expectedSoldNext, availNext)
		projectedStockAfterNext := availNext - expectedSoldNext

		// On soft final tick (e.g. tick 49 when maxDur=5 and T hidden): if we already cover tick 50,
		// skip signing a brand-new queued contract that would immediately lose pen*dur*P*Q if game ends at 50!
		if isSoftFinalTick && availNext >= targetDem {
			continue
		}

		// Compute reliable supply already scheduled to deliver on tick o.Tick + 2.
		// CRITICAL v3 FIX:
		// 1. Exclude STUCK queued contracts so we immediately bridge supply instead of starving 15+ ticks!
		// 2. For ACTIVE contracts with EndTick == o.Tick + 2:
		//    - If sameTickRenEnabled: ONLY overlap-renew at EndTick-2 if an EQUALLY CHEAP supplier
		//      already has free capacity right now! Otherwise wait 1 tick, cancel at EndTick-1 (freeing
		//      the cheap slot!), and renew immediately on the freed cheap slot while selling from shelf buffer!
		scheduled := 0
		stuckQty := 0
		queuedBridgeQty := 0
		for _, c := range o.Contracts {
			if cancelled[c.ID] || c.StoreID != ms.ID {
				continue
			}
			if c.Status == core.Queued && stuckQueued[c.ID] {
				if c.Tag == "bridge-v3" {
					// Already have a queued bridge for this store: count it so we never spam multiple queued bridges!
					queuedBridgeQty += c.Qty
					scheduled += c.Qty
					continue
				}
				if s.params.bridgeSupplyEnabled() && projectedStockAfterNext < targetDem && stuckQty < targetDem {
					stuckQty += c.Qty
					continue
				}
			}
			if c.EndTick >= o.Tick+3 {
				scheduled += c.Qty
			} else if c.EndTick == o.Tick+2 {
				willOverlapNow := false
				if worthEarlyCancel && c.Status == core.Active && (!knownEnd || int(o.Tick)+2 < o.Set.PlayingTicks) {
					if !s.params.sameTickRenEnabled() {
						// v2 fallback: overlap whenever any affordable supplier has free capacity.
						willOverlapNow = true
					} else {
						// v3 optimal: ONLY overlap at EndTick-2 if an equally-cheap-or-cheaper supplier
						// ALREADY has free capacity >= c.Qty! Otherwise let our 1-tick buffer carry EndTick
						// and cancel+renew on the exact same cheap slot at EndTick-1!
						cheapFree := 0
						for _, sup := range sups {
							if sup.Price <= c.Price {
								cheapFree += supFree[sup.ID]
							}
						}
						if cheapFree >= c.Qty {
							willOverlapNow = true
						}
					}
				}
				if !willOverlapNow {
					scheduled += c.Qty
				}
			}
		}

		needQty := targetDem - scheduled
		isBridge := stuckQty > 0 && queuedBridgeQty == 0 && scheduled < targetDem

		// Desired shelf buffer:
		// - When sameTickRenEnabled && worthEarlyCancel: target ~1.05 * targetDem shelf buffer (capped by shelf - targetDem)
		//   so EndTick-1 cancel + same-tick freed-slot renewal has ZERO delivery gap on the cheap supplier!
		// - When approaching knownEnd or softEnd: taper buffer cleanly to 0 so leftover inventory is minimized!
		if knownEnd && remTicks <= dur+2 {
			futureSellTicks := maxInt(1, remTicks-1)
			totalFutureSales := futureSellTicks * targetDem
			alreadyFutureDeliv := 0
			for _, c := range o.Contracts {
				if cancelled[c.ID] || c.StoreID != ms.ID || stuckQueued[c.ID] {
					continue
				}
				lastDelivTick := c.EndTick
				if lastDelivTick > int64(o.Set.PlayingTicks) {
					lastDelivTick = int64(o.Set.PlayingTicks)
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
				perTickNeeded := int(math.Ceil(float64(totalDeficit) / float64(futureSellTicks)))
				if needQty > perTickNeeded {
					needQty = perTickNeeded
				}
			}
		} else {
			bufFrac := s.params.ShelfBufferFrac
			if s.params.sameTickRenEnabled() && worthEarlyCancel {
				// Need ~1.05 ticks of shelf buffer to bridge the 1-tick freed-slot renewal cleanly!
				bufFrac = 1.05
			}
			// Taper shelf buffer gently near softEndT so we don't end a hidden-T game with huge leftover stock.
			if hasSoftEnd && remTicks > 0 && remTicks <= maxInt(dur+1, 4) {
				if remTicks <= 2 {
					bufFrac = 0.0
				} else {
					taper := float64(remTicks-2) / float64(maxInt(1, dur))
					if taper < 1.0 {
						bufFrac *= taper
					}
				}
			}
			desiredBuffer := int(math.Round(float64(targetDem) * bufFrac))
			if ms.Shelf > 0 && targetDem+desiredBuffer > ms.Shelf {
				desiredBuffer = maxInt(0, ms.Shelf-targetDem)
			}

			// Spread buffer replenishment across the active delivery ticks of the new contract (dur - 2 for early cancel, else dur - 1).
			spreadTicks := maxInt(2, dur-2)
			if !worthEarlyCancel {
				spreadTicks = maxInt(2, dur-1)
			}
			if spreadTicks > 6 {
				spreadTicks = 6
			}
			if projectedStockAfterNext < desiredBuffer {
				topUp := (desiredBuffer - projectedStockAfterNext + spreadTicks - 1) / spreadTicks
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
		// Avoid signing tiny micro-contracts when already well-covered.
		if needQty > 0 && needQty < 8 && scheduled*100 >= targetDem*92 && projectedStockAfterNext >= targetDem/4 {
			needQty = 0
		}
		if needQty > 0 {
			needs = append(needs, storeNeed{
				ms:        ms,
				pBase:     pBase,
				targetDem: targetDem,
				needQty:   needQty,
				stuckQty:  stuckQty,
				isBridge:  isBridge,
			})
			totalNeedQty += needQty
		}
	}

	if totalNeedQty <= 0 {
		return actions
	}

	availCash := o.Balance + expectedRefundCash

	// Working-capital & Tick-0 Queue-Risk Duration Protection!
	// CRITICAL v3 FIX:
	// 1. On Tick 0 (when all suppliers appear free and queue collisions happen), NEVER lock >60% of cash
	//    into a long dur=20..50 contract (especially at pen>=40% where a stuck queue = bankruptcy!).
	//    Keep liquid cash so if anything queues, Tick 1 immediately buys a bridge contract!
	// 2. Anytime cash cannot cover all stores at full dur, shorten dur so every store gets 100% supply!
	estOffer := sups[0].Price + 2
	if estOffer < 1 {
		estOffer = 1
	}
	cashCapForDur := availCash
	if o.Tick == 0 && dur > 6 {
		if s.estCancelPenPct >= 40 {
			// High cancel penalty on tick 0: cap starter duration to 6-8 ticks & <=50% cash so we NEVER go bankrupt!
			cashCapForDur = availCash * 50 / 100
			if dur > 8 {
				dur = 8
			}
		} else {
			cashCapForDur = availCash * 65 / 100
		}
	}
	if int64(totalNeedQty)*estOffer*int64(dur) > cashCapForDur && dur > 3 {
		affordDur := int(cashCapForDur / (int64(totalNeedQty) * estOffer))
		if affordDur < 3 {
			affordDur = 3
		}
		if affordDur < dur {
			dur = affordDur
		}
	}

	liveContracts := len(o.Contracts) - len(cancelled)
	signedAny := false

	for _, sn := range needs {
		needQty := sn.needQty
		// For bridge supply (when we have a stuck queued contract elsewhere), use a short 3..5 tick duration
		// so we don't over-commit long term while waiting for the queued contract or next cycle!
		useDur := dur
		if sn.isBridge && useDur > 5 {
			useDur = 5
		}

		// First pass: suppliers with free capacity!
		for _, sup := range sups {
			if needQty <= 0 || liveContracts >= 200 {
				break
			}
			free := supFree[sup.ID]
			if free <= 0 || sup.Capacity <= 0 {
				continue
			}
			// On Tick 0 with high cancel penalty (>=45%), avoid piling into the single most contested cheap drill
			// unless we offer clearingPrice (guaranteed activation!) or it's already the clearing drill.
			offer, ok := s.chooseOfferPrice(o, sup, clearingSupPrice, sn.pBase, useDur, false, freedCheapSlots[sup.ID] > 0 || sn.isBridge)
			if !ok {
				continue
			}
			costPerUnitTotal := offer * int64(useDur)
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

			tranches := splitTranches(qTotal, s.params.MaxTrancheQty, sup.Capacity)
			for _, q := range tranches {
				if q <= 0 || liveContracts >= 200 {
					break
				}
				tag := "supply-v3"
				if sn.isBridge {
					tag = "bridge-v3"
					s.bridgeSigns++
				}
				actions = append(actions, core.Action{
					Kind:     core.Sign,
					Supplier: sup.ID,
					Store:    sn.ms.ID,
					Qty:      q,
					Price:    offer,
					Dur:      useDur,
					Tag:      tag,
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
		// CRITICAL: subtract sn.stuckQty so we NEVER double-queue onto a full supplier when we already have a queued contract waiting!
		queueNeed := needQty - sn.stuckQty
		if queueNeed > 0 && liveContracts < 200 {
			qDur := useDur
			if s.estCancelPenPct >= 65 && qDur > 5 {
				qDur = 5
			}
			for _, sup := range sups {
				if sup.Capacity <= 0 {
					continue
				}
				q := minInt(queueNeed, maxInt(1, minInt(s.params.MaxTrancheQty, sup.Capacity/4)))
				offer, ok := s.chooseOfferPrice(o, sup, clearingSupPrice, sn.pBase, qDur, true, false)
				if !ok {
					continue
				}
				costPerUnitTotal := offer * int64(qDur)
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
					Dur:      qDur,
					Tag:      "supply-queue-v3",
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
	// Sum population of zones that actually have at least 1 owned store (more accurate on sparse maps).
	storeByID := make(map[int64]core.Store, len(o.Stores))
	for _, st := range o.Stores {
		storeByID[st.ID] = st
	}
	totalPop := 0
	for _, z := range o.Zones {
		hasOwned := false
		for _, sid := range z.Stores {
			if st, ok := storeByID[sid]; ok && st.Owner != "" {
				hasOwned = true
				break
			}
		}
		if hasOwned || len(z.Stores) == 0 {
			totalPop += z.Population
		}
	}
	if totalPop <= 0 {
		for _, z := range o.Zones {
			totalPop += z.Population
		}
	}
	if totalPop <= 0 {
		totalPop = 1500
	}
	// Estimate market demand at typical selling price (~46% of demand pool).
	estMapDemand := int(math.Round(float64(totalPop) * s.estD * 0.46))
	cumCap := 0
	for _, sup := range sortedSups {
		cumCap += sup.Capacity
		if cumCap >= estMapDemand {
			return sup.Price
		}
	}
	return sortedSups[len(sortedSups)-1].Price
}

func (s *Strategy) chooseOfferPrice(o *core.Obs, sup core.Supplier, clearingPrice, sellPrice int64, dur int, saturated bool, justFreed bool) (int64, bool) {
	if sup.Price <= 0 || dur < 2 {
		return 0, false
	}

	var prem int64
	if sup.Price < clearingPrice {
		// Cheap contested drill: bid ahead of +0/+1/+2 rivals while respecting empirical queue pressure!
		gap := clearingPrice - sup.Price
		basePrem := s.params.ContestedTick0Prem
		if o.Tick == 0 && s.estCancelPenPct >= 45 {
			basePrem = gap
		} else if o.Tick > 0 {
			util := 0.0
			if sup.Capacity > 0 {
				util = float64(sup.Used) / float64(sup.Capacity)
			}
			if justFreed {
				basePrem = minInt64(gap, maxInt64(2, s.supPremium[sup.ID]))
			} else if util < 0.60 && s.supPremium[sup.ID] == 0 {
				basePrem = 1
			} else {
				basePrem = minInt64(gap, maxInt64(2, s.supPremium[sup.ID]))
			}
		}
		// Only clamp initial basePrem to gap; NEVER clamp empirical s.supPremium[sup.ID] below itself
		// when rivals are actively bidding above static clearingPrice on tight maps!
		if !saturated && o.Tick > 0 && s.estCancelPenPct < 45 && gap >= 2 && s.supPremium[sup.ID] == 0 {
			if basePrem > gap-1 {
				basePrem = gap - 1
			}
		} else if !saturated && gap >= 1 && basePrem > gap {
			basePrem = gap
		}
		prem = maxInt64(basePrem, s.supPremium[sup.ID])
	} else {
		// Marginal or expensive drill: 0 premium when uncontested, bump if tight or queue-contested.
		prem = s.supPremium[sup.ID]
		if sup.Capacity > 0 && float64(sup.Used)/float64(sup.Capacity) >= 0.80 {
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
