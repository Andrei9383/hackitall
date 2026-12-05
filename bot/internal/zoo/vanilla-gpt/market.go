package vanillagpt

import (
	"math"

	"hackitall/bot/internal/core"
)

type marketZone struct {
	customers   int
	rivalVolume float64
	rivalValue  float64
	hiddenValue float64
}

type market struct {
	zones       []marketZone
	customers   int
	shareSlope  float64
	reservation float64
	scale       float64
}

type demandSample struct {
	price     int64
	customers int
	sold      int
	censored  bool
}

type saleForecast struct {
	tick      int64
	price     int64
	customers int
	available int
	parked    bool
	rating    float64
	market    market
}

func (s *strategy) learn(o *core.Obs, defaultReservation float64) {
	if defaultReservation <= 0 {
		return
	}
	if s.reservation == 0 {
		s.reservation = defaultReservation
	}
	if s.sampledTick == o.Tick {
		return
	}
	previousTick := s.sampledTick
	s.sampledTick = o.Tick
	for _, team := range o.Teams {
		if team.Name == o.Me {
			continue
		}
		if previous, known := s.teamRevenue[team.Name]; known && previousTick == o.Tick-1 && o.Tick > 1 {
			change := float64(max(0, team.Revenue-previous))
			s.rivalSales[team.Name] = 0.68*change + 0.32*s.rivalSales[team.Name]
		}
		s.teamRevenue[team.Name] = team.Revenue
	}
	added := false
	for _, store := range o.Mine {
		old, exists := s.previous[store.ID]
		if !exists || old.tick != o.Tick-1 || old.available < store.Stock ||
			old.available < 8 || old.customers < 8 || old.parked || store.Price != old.price {
			continue
		}
		sold := old.available - store.Stock
		s.learnRivalPrice(store, old, sold)
		s.samples = append(s.samples, demandSample{
			price: old.price, customers: old.customers, sold: sold, censored: store.Stock == 0,
		})
		added = true
	}
	if len(s.samples) > 48 {
		s.samples = append(s.samples[:0], s.samples[len(s.samples)-48:]...)
	}
	if !added {
		return
	}

	// Fit scale at each candidate reservation price. A sellout is only a lower
	// bound, so it can exclude a fit but cannot on its own establish a slope.
	bestLoss := math.Inf(1)
	bestR, bestScale := s.reservation, s.demandScale
	for step := -12; step <= 20; step++ {
		ratio := math.Exp(float64(step) * 0.055)
		reservation := defaultReservation * ratio
		numerator, denominator := 0.75*core.DefDemandPerCustomer, 0.75
		for i, sample := range s.samples {
			if sample.censored {
				continue
			}
			x := max(0, 1-float64(sample.price)/reservation)
			y := float64(sample.sold) / float64(sample.customers)
			weight := 0.5 + 0.5*float64(i+1)/float64(len(s.samples))
			numerator += weight * x * y
			denominator += weight * x * x
		}
		scale := bounded(numerator/denominator, 0.35, 5)
		loss := 0.8*math.Pow(math.Log(ratio), 2) + 0.75*math.Pow(scale-core.DefDemandPerCustomer, 2)
		for i, sample := range s.samples {
			x := max(0, 1-float64(sample.price)/reservation)
			y := float64(sample.sold) / float64(sample.customers)
			error := scale*x - y
			if sample.censored {
				error = 0.75 * min(0, error)
			}
			weight := 0.5 + 0.5*float64(i+1)/float64(len(s.samples))
			loss += weight * error * error
		}
		if loss < bestLoss {
			bestLoss, bestR, bestScale = loss, reservation, scale
		}
	}
	s.reservation = 0.78*s.reservation + 0.22*bestR
	s.demandScale = 0.78*s.demandScale + 0.22*bestScale
}

// The only price signal when a shop is fully stocked is the store's observed
// rating change after subtracting the fulfillment reward. Learn a local price
// correction and ignore clamped ratings and heavily censored sales.
func (s *strategy) learnRivalPrice(store core.MyStore, old saleForecast, sold int) {
	if sold < 8 || old.rating <= core.DefMinRating+0.045 || old.rating >= core.DefMaxRating-0.045 ||
		store.Rating <= core.DefMinRating+0.001 || store.Rating >= core.DefMaxRating-0.001 {
		return
	}
	demand := sold
	if store.Stock == 0 {
		demand = max(demand, old.market.demand(old.price))
		if float64(sold) < 0.94*float64(demand) {
			return
		}
	}
	observed := store.Rating - old.rating -
		core.FulfillmentDelta(demand, sold, core.DefFulfillmentTarget, core.DefFulfillReward, core.DefStockoutPenalty)
	lo, hi := 0.55, 1.55
	boundaryLo := old.market.priceDeltaWithFactor(old.price, demand, sold, lo)
	boundaryHi := old.market.priceDeltaWithFactor(old.price, demand, sold, hi)
	if boundaryHi-boundaryLo < 0.001 {
		return
	}
	for i := 0; i < 10; i++ {
		mid := (lo + hi) / 2
		if old.market.priceDeltaWithFactor(old.price, demand, sold, mid) < observed {
			lo = mid
		} else {
			hi = mid
		}
	}
	current := positive(s.rivalFactor[store.ID], 1.0)
	s.rivalFactor[store.ID] = bounded(current*(0.78+0.22*(lo+hi)/2), 0.45, 1.65)
}

func (s *strategy) markets(o *core.Obs, reservation float64) map[int64]market {
	markets := make(map[int64]market, len(o.Mine))
	members := zoneMembership(o)
	stores := make(map[int64]core.Store, len(o.Stores))
	mine := make(map[int64]core.MyStore, len(o.Mine))
	inZone := make(map[int64][]int64, len(o.Zones))
	classified := make(map[string]bool)
	for _, team := range o.Teams {
		if team.Class == "DSQ" || team.Class == "DNS" || team.Class == "DNQ" {
			classified[team.Name] = true
		}
	}
	for _, store := range o.Stores {
		stores[store.ID] = store
		if store.Owner == "" || classified[store.Owner] {
			continue
		}
		for _, zone := range members[store.ID] {
			inZone[zone] = append(inZone[zone], store.ID)
		}
	}
	for _, store := range o.Mine {
		mine[store.ID] = store
		public := stores[store.ID]
		public.Rating = positive(store.Rating, positive(public.Rating, core.DefInitialRating))
		stores[store.ID] = public
		if public.Owner == "" || classified[public.Owner] {
			for _, zone := range members[store.ID] {
				inZone[zone] = append(inZone[zone], store.ID)
			}
		}
		markets[store.ID] = market{reservation: reservation, scale: s.demandScale}
	}

	priorPrice := retailPrice(reservation * 0.59)
	expected := make(map[string]float64)
	for _, zone := range o.Zones {
		ids := inZone[zone.ID]
		ratingSum := 0.0
		for _, id := range ids {
			ratingSum += positive(stores[id].Rating, core.DefInitialRating)
		}
		for _, id := range ids {
			store := stores[id]
			if _, own := mine[id]; own {
				continue
			}
			customers := core.Customers(zone.Population, positive(store.Rating, core.DefInitialRating), ratingSum)
			price := positive(store.PublicPrice, priorPrice)
			expected[store.Owner] += float64(price) * float64(core.WillingDemand(customers, s.demandScale, price, reservation))
		}
	}
	for _, zone := range o.Zones {
		ids := inZone[zone.ID]
		var sum, ownRatings, rivalVolume, rivalValue, hiddenValue float64
		for _, id := range ids {
			rating := positive(stores[id].Rating, core.DefInitialRating)
			sum += rating
			if _, own := mine[id]; own {
				ownRatings += rating
			}
		}
		volumes := make(map[int64]float64, len(ids))
		prices := make(map[int64]int64, len(ids))
		for _, id := range ids {
			store := stores[id]
			price := positive(store.PublicPrice, priorPrice)
			if own, ok := mine[id]; ok {
				price = positive(own.Price, priorPrice)
			}
			customers := core.Customers(zone.Population, positive(store.Rating, core.DefInitialRating), sum)
			volume := float64(core.WillingDemand(customers, s.demandScale, price, reservation))
			participation := 0.72
			if allowed, observed := s.rivalSales[store.Owner]; observed && expected[store.Owner] > 0 {
				participation = min(1.45, allowed/expected[store.Owner])
			}
			volume *= participation
			volumes[id], prices[id] = volume, price
			rivalVolume += volume
			rivalValue += volume * float64(price)
			if _, own := mine[id]; !own && store.PublicPrice <= 0 {
				hiddenValue += volume * float64(price)
			}
		}
		for _, id := range ids {
			if _, ok := mine[id]; !ok {
				continue
			}
			rating := stores[id].Rating
			customers := core.Customers(zone.Population, rating, sum)
			m := markets[id]
			m.customers += customers
			m.shareSlope += float64(zone.Population) * (sum - ownRatings) / (sum * sum)
			hidden := hiddenValue * positive(s.rivalFactor[id], 1.0)
			m.zones = append(m.zones, marketZone{
				customers: customers, rivalVolume: rivalVolume - volumes[id],
				rivalValue: rivalValue - volumes[id]*float64(prices[id]) - hiddenValue + hidden, hiddenValue: hidden,
			})
			markets[id] = m
		}
	}
	return markets
}

func (m market) demand(price int64) int {
	units := 0
	for _, zone := range m.zones {
		units += core.WillingDemand(zone.customers, m.scale, price, m.reservation)
	}
	return units
}

func (m market) priceDelta(price int64, willing, sold int) float64 {
	return m.priceDeltaWithFactor(price, willing, sold, 1)
}

func (m market) priceDeltaWithFactor(price int64, willing, sold int, factor float64) float64 {
	if sold == 0 || willing == 0 {
		return 0
	}
	delta := 0.0
	for _, zone := range m.zones {
		if zone.rivalVolume <= 0 {
			continue
		}
		share := float64(core.WillingDemand(zone.customers, m.scale, price, m.reservation)) / float64(willing)
		ownSales := share * float64(sold)
		average := (zone.rivalValue + (factor-1)*zone.hiddenValue + ownSales*float64(price)) / (zone.rivalVolume + ownSales)
		if average > 0 {
			delta += share * (average - float64(price)) / average
		}
	}
	return delta * core.DefRatingDeltaScale
}

type pricePlan struct {
	price int64
	sold  int
	value float64
}

func (m market) price(stock int, inventoryValue, ratingValue float64, old int64) pricePlan {
	if stock <= 0 || m.customers <= 0 {
		return pricePlan{price: retailPrice(math.Ceil(m.reservation))}
	}
	pool := float64(m.customers) * m.scale
	top := max(int64(1), retailPrice(math.Ceil(m.reservation)))
	floor := min(top, max(retailPrice(inventoryValue),
		retailPrice(m.reservation*(1-float64(stock)/(0.87*pool)))))
	best := pricePlan{value: math.Inf(-1)}
	evaluate := func(p int64) {
		p = max(floor, min(p, top))
		demand := m.demand(p)
		sold := min(stock, demand)
		delta := core.FulfillmentDelta(demand, sold, core.DefFulfillmentTarget, core.DefFulfillReward, core.DefStockoutPenalty)
		if ratingValue > 0 {
			delta += m.priceDelta(p, demand, sold)
		}
		value := (float64(p)-inventoryValue)*float64(sold) + ratingValue*delta
		if value > best.value+1e-8 || (math.Abs(value-best.value) <= 1e-8 && p == old) {
			best = pricePlan{price: p, sold: sold, value: value}
		}
	}
	if top <= 110 {
		for p := floor; p <= top; p++ {
			evaluate(p)
		}
		return best
	}

	for i := int64(0); i <= 36; i++ {
		evaluate(floor + i*(top-floor)/36)
	}
	centers := []int64{
		old, best.price, retailPrice((m.reservation + inventoryValue) / 2),
		retailPrice(m.reservation * (1 - float64(stock)/pool)),
		retailPrice(m.reservation * (1 - float64(stock)/(core.DefFulfillmentTarget*pool))),
	}
	for _, center := range centers {
		if center <= 0 {
			continue
		}
		for p := center - 4; p <= center+4; p++ {
			evaluate(p)
		}
	}
	return best
}
