package gta67

import (
	"fmt"
	"math"
	"sort"

	"hackitall/bot/internal/core"
	"hackitall/bot/internal/zoo/kit"
)

// econ is spice.go:108-116.
type econ struct {
	W, R    float64 // average listed price, reservation price
	cMin    float64 // cheapest listed price
	cEff    float64 // effective unit cost per delivered unit
	pStar   float64 // profit-maximizing price
	unitsPC float64 // units bought per customer per tick at pStar
	T       int64
	D       int
}

// econ is computeEcon (spice.go:118-138), with the demand constants in use.
func (s *Strategy) econ(sups []core.Supplier, D int, T int64) econ {
	var e econ
	if len(sups) == 0 {
		return e
	}
	sum := 0.0
	e.cMin = math.MaxFloat64
	for _, sp := range sups {
		sum += float64(sp.Price)
		e.cMin = math.Min(e.cMin, float64(sp.Price))
	}
	e.W = sum / float64(len(sups))
	e.R = s.cfgK * e.W
	e.D, e.T = D, T
	e.cEff = e.cMin * costFactor(D, s.p.CancelPenalty, s.p.CancelAndRoll)
	e.pStar = (e.R + e.cEff) / 2
	if e.R > 0 {
		e.unitsPC = s.cfgD * math.Max(0, 1-e.pStar/e.R)
	}
	return e
}

// costFactor: paid ticks per delivered tick (spice.go:141-151).
func costFactor(D int, penalty float64, roll bool) float64 {
	d := float64(D)
	switch {
	case D >= 3 && roll:
		return (d - 2*(1-penalty)) / (d - 2)
	case D >= 2:
		return d / (d - 1)
	default:
		return 1e9
	}
}

// playTicks is gameLength(maxDur) (spice.go:153-161).
func (s *Strategy) playTicks(o *core.Obs, D int) int64 {
	if s.p.PlayingTicks > 0 {
		return s.p.PlayingTicks
	}
	if s.p.UseTicksHint && o.Set.PlayingTicks > 0 {
		return int64(o.Set.PlayingTicks)
	}
	if D > 0 && s.p.DurationFraction > 0 {
		return int64(math.Round(float64(D) / s.p.DurationFraction))
	}
	return s.p.ExpectedTicks
}

// onTick is OnTick (spice.go:495-710): cancels, then per store a price and the contracts.
func (s *Strategy) onTick(o *core.Obs) []core.Action {
	if o.Tick == s.lastTick && o.Tick != 0 {
		return nil
	}
	s.lastTick = o.Tick
	if len(o.Mine) == 0 || len(o.Suppliers) == 0 {
		return nil
	}
	sups := o.Suppliers
	var acts []core.Action
	if s.maxDur == 0 {
		if d := o.Set.MaxContractDur; d > 0 {
			s.maxDur = d
		}
	}
	if s.maxDur == 0 { // probeDuration (spice.go:716-730): the server names the cap when it refuses a long contract
		if !s.probing || o.Tick >= s.probeTick+2 {
			s.probing, s.probeTick = true, o.Tick
			sp := sups[0]
			return []core.Action{{Kind: core.Sign, Supplier: sp.ID, Store: o.Mine[0].ID, Qty: 1, Price: sp.Price,
				Dur: kit.ProbeDur, Tag: "probe"}}
		}
		return nil
	}
	if !s.visChecked {
		s.visChecked = true
		s.visible = rivalPricesVisible(o)
	}
	if d, k, ok := s.est.estimate(); ok {
		s.cfgD = adoptDemand(s.p.DemandPerCust, s.cfgD, d, s.p)
		s.cfgK = adoptDemand(s.p.ElasticityK, s.cfgK, k, s.p)
	}
	T := s.playTicks(o, s.maxDur)
	e := s.econ(sups, s.maxDur, T)
	t := o.Tick
	cash := float64(o.Balance)

	// clod (b727769 spice.go:234-244): a supplier whose utilization jumped (or holds one of our queued contracts) is
	// "rushing": its ACTIVE contracts are kept instead of rolled. Their supplier list is fresh every tick.
	observedSups := sups
	if s.p.SupQueueAware { // b0f2f92 spice.go:253-255
		sups = withQueued(sups)
	}
	rushing, observed := supplierRush(sups, s.supplyPrev, s.p.SupRushThreshold)
	s.supplyPrev = observed
	if s.p.SupRushThreshold > 0 {
		for _, c := range o.Contracts {
			if c.Status == core.Queued {
				rushing[c.SupplierID] = true
			}
		}
	}
	if s.p.PrcRivalSheet { // b0f2f92 spice.go:267-269
		s.rivals.observe(o, observedSups)
	}

	// Cancel first (spice.go:551-567).
	cancelled := map[int64]bool{}
	stuckAfter, stuckLeft := int64(2), int64(2)
	if s.p.SupStuckAfter > 0 { // b0f2f92 spice.go:305-309
		stuckAfter, stuckLeft = int64(s.p.SupStuckAfter), 1
	}
	for _, c := range o.Contracts {
		submitted := c.EndTick - int64(c.Duration)
		switch {
		case c.Status == core.Active && !rushing[c.SupplierID] && s.p.CancelAndRoll && c.Duration >= 3 && t == c.EndTick-1 && c.EndTick <= T:
			cancelled[c.ID] = true // cancel-and-roll
		case c.Status == core.Queued && t >= submitted+stuckAfter && c.EndTick-t > stuckLeft:
			cancelled[c.ID] = true // stuck in the queue
			if s.p.SupStuckMemory > 0 {
				if s.stuckAt == nil {
					s.stuckAt = map[int64]int64{}
				}
				s.stuckAt[c.SupplierID] = t
			}
		}
	}
	if s.p.SupPremiumAdapt && s.p.SupRushPremium > 0 { // b0f2f92 spice.go:327-342
		stuck := 0
		for _, c := range o.Contracts {
			if cancelled[c.ID] && c.Status == core.Queued {
				stuck++
			}
		}
		s.stuckEMA = 0.8*s.stuckEMA + 0.2*float64(stuck)
		s.subEMA = 0.8*s.subEMA + 0.2*float64(s.supplySubmitted-s.lastSubmitted)
		s.lastSubmitted = s.supplySubmitted
		s.premium = adaptPremium(s.premium, s.stuckEMA, s.subEMA, s.p.SupRushPremium, s.p.SupPremiumMax)
	}
	for sid := range recentlyStuck(s.stuckAt, t, s.p.SupStuckMemory) {
		rushing[sid] = true
	}
	if s.p.SupOverflowCancel > 0 { // b0f2f92 spice.go:346-357
		for _, st := range o.Mine {
			if id, ok := overflowVictim(o.Contracts, st.ID, st.Stock, st.Shelf, s.p.SupOverflowCancel, t, cancelled); ok {
				cancelled[id] = true
				s.rep["overflow_cancels"]++
			}
		}
	}
	for _, c := range o.Contracts { // in Obs order (their map order is random)
		if cancelled[c.ID] {
			acts = append(acts, core.Action{Kind: core.Cancel, Contract: c.ID})
			s.rep["cancels"]++
		}
	}

	if s.p.SupCreditCancelled { // b727769 spice.go:293-295
		sups = releasedCapacity(sups, o.Contracts, cancelled)
	}

	s.prunePending(t)
	ordered := map[int64]int{}
	queuedAt := map[int64]bool{}
	live := len(s.pending) // b727769 spice.go:299-305
	for _, c := range o.Contracts {
		if !cancelled[c.ID] && (c.Status == core.Active || c.Status == core.Queued) {
			live++
		}
		if c.Status == core.Queued && !cancelled[c.ID] {
			queuedAt[c.SupplierID] = true
		}
	}
	premium := s.p.SupRushPremium // b0f2f92 spice.go:379-382
	if s.p.SupPremiumAdapt && s.premium > 0 {
		premium = s.premium
	}
	if s.p.PosAdapt { // 70e0c2c spice.go:382-388
		s.posMode = standingMode(o.Teams, o.Me, t, T)
	}
	sup := &supplyTick{cash: cash, budget: cash * s.stockShare(), storesLeft: len(o.Mine), ordered: ordered,
		queuedAt: queuedAt, rushing: rushing, premium: premium,
		allContested: s.p.CodeV4 && s.p.SupPremiumAdapt && stuckRate(s.stuckEMA, s.subEMA) > 0.15,
		slots:        contractSlots(s.p.SupContractBudget, s.supplySubmitted, live, T-t)}
	for _, st := range o.Mine {
		cust, shared := s.customers(o, st.ID)
		maxDemand := cust * s.cfgD
		inv := st.Stock

		del1, del2 := 0, 0
		for _, c := range o.Contracts {
			if c.StoreID != st.ID || cancelled[c.ID] {
				continue
			}
			last := c.EndTick
			if !rushing[c.SupplierID] && s.p.CancelAndRoll && c.Duration >= 3 && c.EndTick <= T {
				last = c.EndTick - 1
			}
			if c.Status == core.Active && last >= t+1 {
				del1 += c.Qty
			}
			if (c.Status == core.Active || c.Status == core.Queued) && last >= t+2 {
				del2 += c.Qty
			}
		}
		for _, p := range s.pending { // pendingDeliveries (spice.go:1015-1022)
			if p.store == st.ID && p.dur >= 2 {
				del2 += p.qty
			}
		}
		if pi, ok := s.prevInv[st.ID]; ok {
			if lp := float64(s.lastPrice[st.ID]); lp > 0 && lp < e.R {
				if s.prevTick[st.ID]+1 == t { // soldLastTick (spice.go:1025-1030)
					sold := max(0, pi+s.prevDel1[st.ID]-inv)
					s.est.observe(lp, e.W, int(cust), sold, inv == 0)
				}
			}
		}
		s.prevInv[st.ID], s.prevDel1[st.ID], s.prevTick[st.ID] = inv, del1, t
		avail := inv + int(math.Min(float64(del1), float64(st.Shelf-inv)))

		// ---- price (spice.go:615-643; b0f2f92 pricing.go:30-106)
		p := s.competitivePrice(o, st, e, t, T, inv > 0, shared)
		if s.p.PriceAtCost {
			p = e.cEff * 1.02
		}
		forecast := 0.0
		if e.R > 0 {
			forecast = maxDemand * math.Max(0, 1-p/e.R)
		}
		price := setPriceRule(avail, t, T, s.p.EndgameTicks, e, s.chasePrice(p, e), maxDemand, forecast)
		if shared {
			s.rep["shared_store_ticks"]++
		}
		acts = append(acts, s.setPrice(st.ID, price)...)

		// ---- supply (spice.go:645-709)
		if t >= T-2 {
			continue
		}
		buf := s.bufferFor(sup, st, t) // 70e0c2c supply.go:43-62
		invEnd := math.Max(0, float64(inv+del1)-forecast)
		target := forecast + (taperBuffer(buf, T, t, e.D)*forecast-invEnd)/s.p.TargetSmoothing
		target = math.Max(0, math.Min(target, float64(st.Shelf)-invEnd))
		need := int(math.Round(target)) - del2
		if need < int(math.Max(3, s.p.MinOrderFrac*forecast)) {
			continue
		}
		dur := endgameDur(e.D, T, t)
		if dur < 3 {
			continue
		}
		room := int64(st.Shelf)
		if s.p.SupProtectShelf {
			room = deliveryHeadroom(o.Contracts, s.pending, cancelled, st.ID, st.Shelf, inv, t, T)
		}
		acts = append(acts, s.orderStock(st.ID, need, dur, room, t, sups, sup)...)
	}
	if s.p.SupCashAdapt { // 70e0c2c spice.go:442-447
		s.cashFrac = adaptCashShare(s.stockShare(), s.p.CashForStock, sup.stockout && sup.budgetLimited)
	}
	return acts
}

// supplyTick is what one tick's orders share across stores (b727769 supply.go:23-30).
type supplyTick struct {
	cash       float64
	budget     float64 // SupTickBudget: what is left of this tick's stock budget (b0f2f92 supply.go:23-33)
	storesLeft int     // SupTickBudget: stores not yet ordered for this tick
	ordered    map[int64]int
	queuedAt   map[int64]bool
	rushing    map[int64]bool
	slots      int
	nSign      int
	premium    float64 // supplier premium where contested (SupRushPremium, or adapted)
	// 70e0c2c
	stockout      bool // SupCashAdapt: a store had an empty shelf this tick
	budgetLimited bool // SupCashAdapt: an order was cut by the cash budget this tick
	allContested  bool // SupPremiumAdapt + CodeV4: our stuck rate is high, every supplier is contested
}

// orderStock is the chunk loop of orderStock: spice.go:681-708 (a34e81f), b727769 supply.go:48-134 (clod flags;
// all off = the a34e81f loop). need and dur were computed by the caller (supply.go:34-47); room is the shelf, or
// deliveryHeadroom with SupProtectShelf.
func (s *Strategy) orderStock(store int64, need, dur int, room int64, t int64, sups []core.Supplier, sup *supplyTick) []core.Action {
	var acts []core.Action
	storeBudget := math.Inf(1)
	// b0f2f92 spicebot/internal/strategy/supply.go:52-56. Skipped stores never decrement storesLeft: upstream also
	// decrements only after its skip returns (supply.go:37-50), so later stores get a smaller share. Mirrors upstream.
	if s.p.SupTickBudget {
		storeBudget = tickAllowance(sup.budget, sup.storesLeft)
		sup.storesLeft--
	}
	pick := cheapestFree
	if s.p.SupEffectivePick && s.p.SupRushPremium > 0 { // supply.go:67-79
		contested := map[int64]bool{}
		for id, v := range sup.rushing {
			contested[id] = contested[id] || v
		}
		for id, v := range sup.queuedAt {
			contested[id] = contested[id] || v
		}
		pick = func(sups []core.Supplier, ordered map[int64]int, want int) *core.Supplier {
			return cheapestEffective(sups, ordered, want, contested, sup.premium)
		}
	}
	for need > 0 && sup.slots > 0 {
		qty := min(need, s.p.ChunkQty)
		want := qty
		if s.p.SupSplitOrders {
			want = 1
		}
		sp := pick(sups, sup.ordered, want)
		if s.p.SupContractBudget > 0 {
			if s.p.SupSplitOrders {
				qty = need
			} else if whole := pick(sups, sup.ordered, need); whole != nil {
				qty, sp = need, whole
			}
		}
		full := sp == nil
		chunkDur := dur
		if full {
			if s.p.QueueOverbid <= 0 && s.p.SupRushPremium <= 0 {
				break
			}
			sp = cheapest(sups)
			qty = min(qty, sp.Capacity)
			qd, ok := queueChunk(true, sup.queuedAt[sp.ID], dur)
			if !ok {
				break
			}
			chunkDur = qd
		}
		claim := 0 // 95449f0: capacity counted as taken at this supplier this tick
		if !full {
			free := sp.Capacity - sp.Used - sup.ordered[sp.ID]
			qty = min(qty, shareOfFree(free, s.p.SupFreeShare))
			if s.p.CodeV4 && s.p.SupFreeShare > 0 && s.p.SupFreeShare < 1 {
				claim = free // one order per supplier per tick: no 1-unit order spam
			}
		}
		contested := sup.rushing[sp.ID] || sup.queuedAt[sp.ID] || sup.allContested
		offer := offerPrice(sp.Price, full, sup.queuedAt[sp.ID], s.p)
		if s.p.SupRushPremium > 0 {
			offer = rushOffer(sp.Price, s.lastPrice[store], contested, sup.premium)
			if full && offer == sp.Price && s.p.QueueOverbid <= 0 {
				break
			}
		}
		d := chunkDur
		if !contested && s.p.SupQuietDuration > 0 {
			d = max(3, int(math.Ceil(float64(chunkDur)*s.p.SupQuietDuration)))
		}
		if contested && s.p.SupContestedDuration > 0 && chunkDur > 3 { // 7817d47 supply.go:119-121
			d = max(3, int(math.Ceil(float64(chunkDur)*s.p.SupContestedDuration)))
		}
		if s.p.SupProtectShelf {
			qty = min(qty, int(room/2))
			if qty <= 0 {
				break
			}
			d = min(d, int(room/int64(qty))+1)
		}
		budget := sup.cash * s.stockShare()
		if s.p.SupTickBudget {
			budget = math.Min(storeBudget, sup.budget)
		}
		if cost := float64(offer) * float64(qty) * float64(d); cost > budget {
			sup.budgetLimited = true
			d = int(budget / (float64(offer) * float64(qty)))
			if d < 3 {
				qty = int(budget / (float64(offer) * 3))
				d = 3
			}
		}
		if qty <= 0 || d < 3 {
			break
		}
		sup.nSign++
		tag := fmt.Sprintf("g%d-%d", t, sup.nSign)
		acts = append(acts, core.Action{Kind: core.Sign, Supplier: sp.ID, Store: store, Qty: qty, Price: offer, Dur: d, Tag: tag})
		s.rep["contracts_signed"]++
		if full {
			s.rep["queue_jumps"]++
		}
		if offer > sp.Price {
			s.rep["offers_over_list"]++
		}
		sup.ordered[sp.ID] += max(qty, claim)
		sup.slots--
		if full {
			sup.queuedAt[sp.ID] = true
		}
		s.pending = append(s.pending, sub{store: store, qty: qty, dur: d, tick: t, tag: tag})
		cost := float64(offer) * float64(qty) * float64(d)
		sup.cash -= cost
		sup.budget -= cost
		storeBudget -= cost
		room -= int64(qty) * int64(d-1)
		s.supplySubmitted++
		need -= qty
	}
	return acts
}

// setPriceRule: what the store is priced at once p (the undercut / multiplier price) is known (spice.go:628-642).
func setPriceRule(avail int, t, T, endgameTicks int64, e econ, p, maxDemand, forecast float64) int64 {
	var price int64
	switch {
	case avail == 0:
		price = 1_000_000 // nothing to sell: zero willing demand, no stockout penalty
	case t >= T-endgameTicks:
		pEnd := math.Max((e.R+e.cMin)/2, e.R*(1-float64(avail)/math.Max(1, maxDemand)))
		price = int64(math.Ceil(pEnd))
	case float64(avail) < forecast:
		price = int64(math.Ceil(e.R * (1 - float64(avail)/math.Max(1, maxDemand)))) // rationing
	default:
		price = int64(math.Round(p))
	}
	if price < 1 {
		price = 1
	}
	return price
}

// prunePending keeps the submissions without an answer yet, at most 2 ticks old (unseen, spice.go:860-881): an
// accepted contract is in Obs.Contracts once its result is back.
func (s *Strategy) prunePending(now int64) {
	out := s.pending[:0]
	for _, p := range s.pending {
		if now-p.tick > 2 || p.answered {
			continue
		}
		out = append(out, p)
	}
	s.pending = out
}

func (s *Strategy) setPrice(store, price int64) []core.Action {
	if last, ok := s.lastPrice[store]; ok && last == price {
		return nil
	}
	s.lastPrice[store] = price
	return []core.Action{{Kind: core.SetPrice, Store: store, Price: price}}
}

// customers: this store's customers per tick from the zone ratings, and whether a zone it serves has another owned
// store (spice.go:734-769).
func (s *Strategy) customers(o *core.Obs, storeID int64) (float64, bool) {
	byID := map[int64]*core.Store{}
	for i := range o.Stores {
		byID[o.Stores[i].ID] = &o.Stores[i]
	}
	cust, shared := 0.0, false
	for _, z := range o.Zones {
		var mine, sum float64
		owners := 0
		for _, id := range z.Stores {
			st := byID[id]
			if st == nil || st.Owner == "" {
				continue
			}
			owners++
			sum += st.Rating
			if id == storeID {
				mine = st.Rating
			}
		}
		if mine == 0 || sum == 0 {
			continue
		}
		if owners > 1 {
			shared = true
		}
		cust += float64(z.Population) * mine / sum
	}
	if cust == 0 { // zone-stats not received yet: half of each zone's population
		if st := byID[storeID]; st != nil {
			for _, zid := range st.Zones {
				for _, z := range o.Zones {
					if z.ID == zid {
						cust += float64(z.Population) / 2
					}
				}
			}
		}
	}
	return cust, shared
}

// priceMult is the zone price reader (spice.go:887-903): in stock in a shared zone, a falling rating steps the
// price down by PriceStep, a rising one steps it up, an unchanged one drifts back up by PriceStep/2; never above 1.
func priceMult(m, prevRating, rating float64, inStock, shared bool, p Params) float64 {
	if !shared {
		return 1
	}
	if !inStock {
		return m
	}
	if p.PrcDamped { // b0f2f92 pricing.go:137-142 (5 = their maximum rating)
		if math.Abs(rating-prevRating) <= prevRating*p.PrcNoiseRatio || (rating < prevRating && rating >= 5*p.PrcHighRatingRatio) {
			return m
		}
		p.PriceStep *= p.PrcStepScale
	}
	if rating == prevRating {
		return math.Min(1, m*(1+p.PriceStep/2))
	}
	if rating < prevRating {
		m *= 1 - p.PriceStep
	} else {
		m *= 1 + p.PriceStep
	}
	return math.Max(p.MinPriceMult, math.Min(1, m))
}

// readZonePrice is spice.go:907-930: real rival prices when the game shows them, else the rating reader.
func (s *Strategy) readZonePrice(o *core.Obs, st core.MyStore, baseP, cEff, maxValid float64, inStock, shared bool) float64 {
	if shared && s.visible {
		var skip map[string]bool
		if s.p.PrcRivalSheet {
			skip = s.rivals.waiting()
		}
		if avg, ok := rivalZoneAvgPrice(o, st.ID, maxValid, skip); ok {
			s.prevRating[st.ID] = st.Rating
			target := avg * (1 - s.p.Undercut)
			if target < baseP {
				return math.Max(target, cEff*(1+s.p.MinMargin))
			}
			return baseP
		}
	}
	if prev, ok := s.prevRating[st.ID]; ok {
		m, seen := s.mult[st.ID]
		if !seen {
			m = 1
		}
		nm := priceMult(m, prev, st.Rating, inStock, shared, s.p)
		switch {
		case nm < m:
			s.rep["price_cuts"]++
		case nm > m:
			s.rep["price_raises"]++
		}
		s.mult[st.ID] = nm
		if nm < 1 && (s.rep["mult_min"] == 0 || nm < s.rep["mult_min"]) {
			s.rep["mult_min"] = nm
		}
	}
	s.prevRating[st.ID] = st.Rating
	if m, ok := s.mult[st.ID]; ok {
		return math.Max(baseP*m, cEff*(1+s.p.MinMargin))
	}
	return baseP
}

// rivalPricesVisible: does the game show any rival's price (hasRivalPricing, spice.go:933-943).
func rivalPricesVisible(o *core.Obs) bool {
	for _, st := range o.Stores {
		if st.Owner != "" && st.Owner != o.Me && st.PublicPrice >= 0 {
			return true
		}
	}
	return false
}

// rivalZoneAvgPrice: mean valid rival price over the zones this store serves (spice.go:947-988).
// skip: rivals left out (b0f2f92 pricing.go:247-252: price-aggressive and likely out of stock).
func rivalZoneAvgPrice(o *core.Obs, storeID int64, maxValid float64, skip map[string]bool) (float64, bool) {
	rivals := map[int64]bool{}
	owner := map[int64]string{}
	for _, st := range o.Stores {
		owner[st.ID] = st.Owner
	}
	for _, z := range o.Zones {
		in := false
		for _, id := range z.Stores {
			if id == storeID {
				in = true
				break
			}
		}
		if !in {
			continue
		}
		for _, id := range z.Stores {
			if ow := owner[id]; ow != "" && ow != o.Me && id != storeID && !skip[ow] {
				rivals[id] = true
			}
		}
	}
	if len(rivals) == 0 {
		return 0, false
	}
	sum, n := 0.0, 0
	for _, st := range o.Stores {
		if !rivals[st.ID] || st.PublicPrice <= 0 {
			continue
		}
		if maxValid <= 0 || float64(st.PublicPrice) < maxValid {
			sum += float64(st.PublicPrice)
			n++
		}
	}
	if n == 0 {
		return 0, false
	}
	return sum / float64(n), true
}

// adoptDemand is spice.go:1034-1039.
func adoptDemand(prior, cur, est float64, p Params) float64 {
	if !p.LearnDemand || est < prior/2 || est > prior*2 {
		return cur
	}
	return cur + p.LearnRate*(est-cur)
}

// cheapestFree: the cheapest supplier with room for the whole chunk (spice.go:789-799).
func cheapestFree(sups []core.Supplier, ordered map[int64]int, want int) *core.Supplier {
	sorted := append([]core.Supplier(nil), sups...)
	sort.SliceStable(sorted, func(i, j int) bool { return sorted[i].Price < sorted[j].Price })
	for i := range sorted {
		if sorted[i].Capacity-sorted[i].Used-ordered[sorted[i].ID] >= want {
			return &sorted[i]
		}
	}
	return nil
}

// ---- clod's supply helpers (b727769 supply.go:16-21, :162-231) ----

// The server's documented contract limits (GET /game/state does not expose them), b727769 supply.go:18-21.
const (
	defaultTotalContracts = 5000
	defaultLiveContracts  = 256
)

// releasedCapacity credits back the capacity of the ACTIVE contracts cancelled this tick (supply.go:162-175).
func releasedCapacity(sups []core.Supplier, contracts []core.Contract, cancelled map[int64]bool) []core.Supplier {
	released := map[int64]int{}
	for _, c := range contracts {
		if c.Status == core.Active && cancelled[c.ID] {
			released[c.SupplierID] += c.Qty
		}
	}
	out := append([]core.Supplier(nil), sups...)
	for i := range out {
		out[i].Used = max(0, out[i].Used-released[out[i].ID])
	}
	return out
}

// supplierRush: a supplier whose used capacity rose by >= threshold x capacity since the last tick (supply.go:177-187).
func supplierRush(sups []core.Supplier, previous map[int64]int, threshold float64) (map[int64]bool, map[int64]int) {
	rushing, current := map[int64]bool{}, map[int64]int{}
	for _, sp := range sups {
		current[sp.ID] = sp.Used
		if threshold > 0 && sp.Capacity > 0 {
			delta := float64(sp.Used-previous[sp.ID]) / float64(sp.Capacity)
			rushing[sp.ID] = delta >= threshold
		}
	}
	return rushing, current
}

// rushOffer: list in a quiet market; contested, up to premium over list but at most 2/3 of (retail - 1)
// (supply.go:191-196; integer division as theirs).
func rushOffer(list, retail int64, contested bool, premium float64) int64 {
	if !contested {
		return list
	}
	return max(list, min(int64(math.Ceil(float64(list)*(1+premium))), (retail-1)*2/3))
}

// contractSlots: contracts we may still submit this tick (supply.go:198-206).
func contractSlots(fraction float64, submitted, live int, ticksLeft int64) int {
	if fraction <= 0 {
		return math.MaxInt
	}
	remaining := int(float64(defaultTotalContracts)*fraction) - submitted
	liveRemaining := int(float64(defaultLiveContracts)*fraction) - live
	perTick := int(math.Ceil(float64(remaining) / float64(max(1, ticksLeft))))
	return max(0, min(remaining, liveRemaining, perTick))
}

// deliveryHeadroom: shelf room left after every delivery still due, as if nothing sold (supply.go:210-231).
func deliveryHeadroom(contracts []core.Contract, pending []sub, cancelled map[int64]bool, store int64, shelf, inv int, t, T int64) int64 {
	room := int64(shelf - inv)
	for _, c := range contracts {
		if c.StoreID != store || cancelled[c.ID] {
			continue
		}
		switch c.Status {
		case core.Active:
			room -= int64(c.Qty) * max(0, min(c.EndTick, T)-t)
		case core.Queued:
			room -= int64(c.Qty) * max(0, min(c.EndTick, T)-t-1)
		}
	}
	for _, p := range pending {
		if p.store == store {
			first := max(t+1, p.tick+2)
			last := min(T, p.tick+int64(p.dur))
			room -= int64(p.qty) * max(0, last-first+1)
		}
	}
	return max(0, room)
}

func cheapest(sups []core.Supplier) *core.Supplier {
	best := sups[0]
	for _, sp := range sups {
		if sp.Price < best.Price {
			best = sp
		}
	}
	return &best
}

// offerPrice: list price, or QueueOverbid over it when the supplier is full or our last order there queued
// (spice.go:821-826).
func offerPrice(list int64, supplierFull, queuedBefore bool, p Params) int64 {
	if (!supplierFull && !queuedBefore) || p.QueueOverbid <= 0 {
		return list
	}
	return int64(math.Ceil(float64(list) * (1 + p.QueueOverbid)))
}

// queueChunk: with every supplier full, one short (<= 3 ticks) queued contract per supplier (spice.go:1043-1051).
func queueChunk(full, queuedAlready bool, dur int) (int, bool) {
	if !full {
		return dur, true
	}
	if queuedAlready {
		return 0, false
	}
	return min(dur, 3), true
}

// endgameDur: near the end, end at T+1 so the contract still delivers on tick T (spice.go:1067-1072).
func endgameDur(D int, T, t int64) int {
	if rem := int(T - t + 1); D > rem {
		return rem
	}
	return D
}

// taperBuffer shrinks the stock buffer linearly to 0 over the last D ticks (spice.go:1076-1081).
func taperBuffer(buf float64, T, t int64, D int) float64 {
	if D <= 0 {
		return buf
	}
	return buf * math.Max(0, math.Min(1, float64(T-t-2)/float64(D)))
}
