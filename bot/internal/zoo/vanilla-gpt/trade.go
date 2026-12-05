package vanillagpt

import (
	"math"

	"hackitall/bot/internal/core"
)

type orderKey struct {
	supplier, store, price int64
	qty, duration          int
}

type drill struct {
	id, price int64
	free      int
}

type tradingStore struct {
	id          int64
	shelf       int
	stock       int
	target      int
	preferred   int64
	market      market
	future      []int // deliveries indexed by ticks after the observation
	ratingValue float64
}

func (s *strategy) trade(o *core.Obs) []core.Action {
	average, cheapest, _ := wholesale(o)
	if len(o.Mine) == 0 || average <= 0 {
		return nil
	}
	cap := s.contractCap(o)
	newTick := s.tradeTick != o.Tick
	if newTick {
		s.tradeTick = o.Tick
		s.lastOrderAt = -1
		clear(s.lastOrder)
		clear(s.cancelled)
		clear(s.priced)
		for id, pressure := range s.pressure {
			s.pressure[id] = pressure * 0.988
		}
	}
	replan := newTick
	capChanged := false
	for _, result := range o.Results {
		switch {
		case result.Action.Kind == core.Sign && result.Code == "DURATION_LIMIT" && result.Limit > 0:
			capChanged = s.durationCap != result.Limit
			s.durationCap = result.Limit
			cap, replan = result.Limit, true
		case result.Action.Kind == core.Sign && result.Action.Tag == "duration probe":
			replan = true
		case result.OK && result.Action.Kind == core.Cancel && s.cancelled[result.Action.Contract] == o.Tick+1:
			replan = true
		}
	}
	if !replan {
		return nil
	}
	s.learn(o, average*core.DefElasticityK)
	reservation := s.reservation
	markets := s.markets(o, reservation)
	for i := range o.Contracts {
		contract := o.Contracts[i]
		if contract.Status == core.Active && contract.Duration > cap && o.Set.MaxContractDur == 0 && s.durationCap == 0 {
			cap = contract.Duration
		}
	}

	span := min(cap, max(s.params.ContractSpan, forecastLength(o)/1000))
	left := math.MaxInt
	if o.Set.PlayingTicks > 0 && o.Tick < int64(o.Set.PlayingTicks) {
		left = int(int64(o.Set.PlayingTicks) - o.Tick)
		span = min(span, left+1)
	}
	horizon := min(left, max(4, span+1))
	cost := float64(cheapest) * 1.13
	stores := make([]tradingStore, 0, len(o.Mine))
	storeIndex := make(map[int64]int, len(o.Mine))
	for _, own := range o.Mine {
		m := markets[own.ID]
		shelf := own.Shelf
		if shelf <= 0 {
			for _, public := range o.Stores {
				if public.ID == own.ID {
					shelf = public.Shelf
					break
				}
			}
		}
		// In an incomplete snapshot, only use total customer demand as the
		// tentative shelf when the actual capacity is unavailable.
		shelf = positive(shelf, max(1, m.demand(1)))
		ratingHorizon := min(325.0, float64(max(0, left-1)))
		if o.Set.PlayingTicks == 0 {
			ratingHorizon = min(ratingHorizon, max(20, float64(forecastLength(o))*0.68))
		}
		profitPerCustomer := m.scale * math.Pow(max(0, reservation-cost), 2) / (4 * reservation)
		target := m.price(shelf, cost, 0, own.Price).sold
		ratingValue := m.shareSlope * profitPerCustomer * ratingHorizon * 0.85
		workingCash := cost * float64(max(1, target)) * 4
		ratingValue *= bounded(float64(o.Balance)/workingCash, 0.22, 1)
		ratingValue *= min(1.0, float64(target)/max(1.0, m.scale*float64(m.customers)*0.25))
		preferred := m.price(shelf, cost, ratingValue, own.Price)
		storeIndex[own.ID] = len(stores)
		stores = append(stores, tradingStore{
			id: own.ID, shelf: shelf, stock: own.Stock, target: preferred.sold, preferred: preferred.price, market: m,
			future: make([]int, horizon+1), ratingValue: ratingValue,
		})
	}

	drills := make([]drill, 0, len(o.Suppliers))
	drillIndex := make(map[int64]int, len(o.Suppliers))
	for _, supplier := range o.Suppliers {
		if supplier.Price <= 0 || supplier.Capacity <= 0 {
			continue
		}
		drillIndex[supplier.ID] = len(drills)
		drills = append(drills, drill{id: supplier.ID, price: supplier.Price, free: max(0, supplier.Capacity-supplier.Used)})
	}
	var cancellations []core.Action
	for _, contract := range o.Contracts {
		idx, owned := storeIndex[contract.StoreID]
		if !owned {
			continue
		}
		store := &stores[idx]
		switch contract.Status {
		case core.Active:
			for step := 1; step <= min(horizon, int(contract.EndTick-o.Tick)); step++ {
				if o.Tick+int64(step) > contract.StartTick {
					store.future[step] += contract.Qty
				}
			}
		case core.Queued:
			supplierIdx, known := drillIndex[contract.SupplierID]
			signed := contract.EndTick - int64(contract.Duration)
			missed := signed < o.Tick && signed >= 0
			if missed || contract.EndTick <= o.Tick+1 {
				if s.cancelled[contract.ID] == 0 {
					cancellations = append(cancellations, core.Action{Kind: core.Cancel, Contract: contract.ID})
					s.cancelled[contract.ID] = o.Tick + 1
					if known && missed && contract.EndTick > o.Tick {
						// A missed activation is direct evidence of competition.
						list := drills[supplierIdx].price
						s.pressure[contract.SupplierID] = max(s.pressure[contract.SupplierID],
							float64(contract.Price-list)+max(1, float64(list)*0.08))
					}
				}
				continue
			}
			if known {
				drills[supplierIdx].free = max(0, drills[supplierIdx].free-contract.Qty)
			}
			for step := 2; step <= min(horizon, int(contract.EndTick-o.Tick)); step++ {
				store.future[step] += contract.Qty
			}
		}
	}

	var actions []core.Action
	for i, own := range o.Mine {
		store := &stores[i]
		available := min(store.shelf, store.stock+store.future[1])
		inventoryValue := cost
		if left == 1 {
			inventoryValue = float64(cheapest)
		} else if store.future[2] >= store.target {
			inventoryValue *= 0.8
			if store.future[2]+available > store.shelf {
				inventoryValue *= 0.55
			}
		}
		if store.ratingValue > 0 && store.future[2] < store.target && available > store.target {
			inventoryValue *= 1.12
		}
		plan := store.market.price(available, inventoryValue, store.ratingValue, own.Price)
		if available == 0 && store.market.customers > 0 {
			// A short bootstrap or renewal gap should not erase reputation.
			plan.price = retailPrice(math.Ceil(reservation * 1.035))
		}
		if own.Price != plan.price && s.priced[own.ID] != plan.price && (newTick || own.Price <= 0) {
			actions = append(actions, core.Action{Kind: core.SetPrice, Store: own.ID, Price: plan.price})
			s.priced[own.ID] = plan.price
		}
		price := own.Price
		if s.priced[own.ID] == plan.price {
			price = plan.price
		}
		if price > 0 {
			s.previous[own.ID] = saleForecast{tick: o.Tick, price: price, customers: store.market.customers, available: available, parked: available == 0, rating: own.Rating, market: store.market}
		}
		store.stock = available - store.market.priceSales(price, available)
	}

	actions = append(actions, cancellations...)
	if cap < 2 || left < 2 || (s.lastOrderAt == o.Tick && !capChanged) {
		return actions
	}
	if len(cancellations) != 0 && o.Why != core.WhyResults {
		// Wait for refunds and capacity changes before allocating cash again.
		return actions
	}

	if o.Set.MaxContractDur == 0 && o.Set.PlayingTicks == 0 && s.durationCap == 0 && !s.probed {
		if action, ok := s.probe(stores, drills); ok {
			s.probed = true
			return append(actions, action)
		}
	}

	maxOrders := min(max(4, 3*len(stores)), 24)
	cash := o.Balance
	for i := 0; i < maxOrders; i++ {
		order, ok := s.chooseOrder(o, stores, drills, cash, span, left, cheapest)
		if !ok {
			break
		}
		actions = append(actions, order.action)
		s.lastOrder[order.key] = true
		s.lastOrderAt = o.Tick
		cash -= int64(order.key.qty) * order.key.price * int64(order.key.duration)
		drills[order.drill].free -= order.key.qty
		line := &stores[order.store]
		for step := 2; step <= min(order.key.duration, len(line.future)-1); step++ {
			line.future[step] += order.key.qty
		}
	}
	return actions
}

func (m market) priceSales(price int64, available int) int {
	return min(available, m.demand(max(0, price)))
}

func (s *strategy) contractCap(o *core.Obs) int {
	if o.Set.MaxContractDur > 0 {
		return o.Set.MaxContractDur
	}
	if s.durationCap > 0 {
		return s.durationCap
	}
	if o.Set.PlayingTicks > 0 {
		return max(1, int(core.DefMaxDurFraction*float64(o.Set.PlayingTicks)))
	}
	return 5
}

func (s *strategy) probe(stores []tradingStore, drills []drill) (core.Action, bool) {
	for _, store := range stores {
		if store.target == 0 {
			continue
		}
		for _, supplier := range drills {
			if supplier.free > 0 {
				return core.Action{
					Kind: core.Sign, Store: store.id, Supplier: supplier.id,
					// The configured game itself is limited to 100,000 ticks.
					// The driver extracts the legal cap from the validation response.
					Qty: 1, Price: supplier.price, Dur: 100_001, Tag: "duration probe",
				}, true
			}
		}
	}
	return core.Action{}, false
}

type supplyOrder struct {
	action       core.Action
	key          orderKey
	store, drill int
	value        float64
}

func (s *strategy) chooseOrder(o *core.Obs, stores []tradingStore, drills []drill, cash int64, span, left int, cheapest int64) (supplyOrder, bool) {
	var best supplyOrder
	if cash <= 0 || span < 2 {
		return best, false
	}
	totalNeed := 0
	for _, store := range stores {
		totalNeed += max(0, store.target-store.future[2])
	}
	for si, store := range stores {
		if store.target <= 0 {
			continue
		}
		target := store.target
		// Pre-price the replacement quantity around the prevailing wholesale
		// margin, and compare offers against the deliveries already scheduled.
		initialNeed := max(0, target-store.future[2]-store.stock/2)
		upcomingNeed := initialNeed
		for step := 3; step <= min(3, len(store.future)-1); step++ {
			upcomingNeed = max(upcomingNeed, target-store.future[step])
		}
		if initialNeed == 0 && upcomingNeed == 0 {
			continue
		}
		baseline := store.project(0, 0, float64(cheapest), left)
		for di, supplier := range drills {
			if supplier.free <= 0 {
				continue
			}
			premium := s.pressure[supplier.id]
			rivalLoad := float64(len(o.Teams)-1) / float64(max(1, len(drills)))
			if o.Tick <= 1 && rivalLoad > 1 {
				premium = max(premium, min(5, 0.75*rivalLoad+float64(supplier.price)*0.07))
			}
			offer := min(int64(1_000_000), supplier.price+int64(math.Ceil(premium)))
			if float64(offer) >= store.market.reservation {
				continue
			}
			need := max(initialNeed, upcomingNeed)
			fundingShare := min(1.0, float64(max(need, target/2))/float64(max(1, totalNeed)))
			funding := min(cash, max(cash/4, int64(float64(cash)*fundingShare)))
			affordableSpan := int(funding / (offer * int64(max(1, min(need, supplier.free)))))
			usual := max(2, min(span, affordableSpan))
			durations := [4]int{usual, max(2, usual*2/3), min(span, max(3, usual*2)), span}
			for d, duration := range durations {
				if duration < 2 || repeated(durations[:d], duration) {
					continue
				}
				maxQty := min(supplier.free, int(cash/(offer*int64(duration))))
				qty := min(maxQty, need)
				quantities := [4]int{qty, min(qty, initialNeed), min(qty, max(1, need*3/4)), max(1, qty/2)}
				for q, quantity := range quantities {
					if quantity <= 0 || quantity > maxQty || repeated(quantities[:q], quantity) {
						continue
					}
					key := orderKey{supplier: supplier.id, store: store.id, price: offer, qty: quantity, duration: duration}
					if s.lastOrder[key] {
						continue
					}
					upfront := offer * int64(quantity) * int64(duration)
					// When cash is scarce, favor packages that start producing
					// cash soon and leave room for the rest of the portfolio.
					liquidity := 0.14 * max(0, float64(upfront)/float64(cash)-0.25) * float64(upfront)
					refund := int64(0)
					if left < duration {
						refund = core.Refund(offer, quantity, duration, o.Tick+1, o.Tick+int64(duration),
							o.Tick+int64(left), core.DefCancelPenaltyPct)
					}
					gain := store.project(quantity, duration, float64(cheapest), left) - baseline -
						float64(upfront-refund) - liquidity
					if gain <= float64(upfront)*0.015 {
						continue
					}
					// Total gain rewards reliable long contracts. The divisor
					// keeps a very long, low-margin offer from dominating cash.
					value := gain / math.Sqrt(float64(duration))
					if value > best.value || (value == best.value && supplier.id < best.key.supplier) {
						best = supplyOrder{key: key, store: si, drill: di, value: value, action: core.Action{
							Kind: core.Sign, Store: store.id, Supplier: supplier.id,
							Price: offer, Qty: quantity, Dur: duration, Tag: "replenish",
						}}
					}
				}
			}
		}
	}
	return best, best.value > 0
}

func repeated(values []int, value int) bool {
	for _, earlier := range values {
		if earlier == value {
			return true
		}
	}
	return false
}

// project compares two delivery schedules from tick +2 onward. The stock at
// tick +1 and its sales are already accounted for by the retail plan.
func (s tradingStore) project(extra, duration int, salvage float64, left int) float64 {
	stock := s.stock
	pool := float64(s.market.customers) * s.market.scale
	var value float64
	for step := 2; step < len(s.future); step++ {
		delivery := s.future[step]
		if step <= duration {
			delivery += extra
		}
		stock = min(s.shelf, stock+delivery)
		if stock == 0 {
			continue
		}
		preferred := float64(s.preferred)
		if step == left {
			preferred = (s.market.reservation + salvage) / 2
		}
		price := retailPrice(max(preferred,
			s.market.reservation*(1-float64(stock)/pool)))
		sold := s.market.priceSales(price, stock)
		value += float64(price) * float64(sold)
		if step != left && s.ratingValue > 0 && sold > 0 {
			demand := s.market.demand(price)
			value += 0.45 * s.ratingValue * s.market.priceDelta(price, demand, sold)
		}
		stock -= sold
	}
	terminal := 0.5 * salvage
	if left == len(s.future)-1 {
		terminal = salvage
	}
	return value + terminal*float64(stock)
}
