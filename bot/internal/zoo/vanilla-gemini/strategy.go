// Package vanillagemini implements the "vanilla-gemini" strategy built solely
// from the public competition documentation (manual, README, slides, playbot)
// and the bot/internal/core interface.
package vanillagemini

import (
	"bytes"
	"encoding/json"
	"fmt"
	"math"
	"sort"

	"hackitall/bot/internal/core"
)

const strategyName = "vanilla-gemini"

func init() {
	core.Register(strategyName, New)
}

// Params configures the vanilla-gemini strategy. Missing JSON fields use defaults.
type Params struct {
	SnipeLeadMs     int64   `json:"snipeLeadMs"`
	ReserveFraction float64 `json:"reserveFraction"`
	BidProfitShare  float64 `json:"bidProfitShare"`
	OfferPremium    int64   `json:"offerPremium"`
	EarlyPriceBlend float64 `json:"earlyPriceBlend"`
}

func defaultParams() Params {
	return Params{
		SnipeLeadMs:     1200,
		ReserveFraction: 0.25,
		BidProfitShare:  0.45,
		OfferPremium:    1,
		EarlyPriceBlend: 0.25,
	}
}

// Strategy is an autonomous Spice Rush bot implementing core.Strategy.
type Strategy struct {
	params Params
	seed   int64

	startingBalance     int64
	learnedMaxDur       int
	lastBidMs           int64
	bidCooldownUntil    int64
	lastBidRound        int64
	lastBidAmount       int64
	lastSignTick        int64
	durationRetriedTick int64

	// Counters for optional Reporter telemetry.
	bidsSent     int
	signsSent    int
	cancelsSent  int
	pricesSent   int
	refusalsSeen int

	// Per-Act read-only observation maps (cleared before Act returns).
	inAct     bool
	storeByID map[int64]core.Store
	zoneByID  map[int64]core.Zone
}

// New constructs a vanilla-gemini Strategy from optional JSON parameters and a seed.
func New(raw json.RawMessage, seed int64) (core.Strategy, error) {
	p := defaultParams()
	if len(bytes.TrimSpace(raw)) > 0 {
		dec := json.NewDecoder(bytes.NewReader(raw))
		dec.DisallowUnknownFields()
		if err := dec.Decode(&p); err != nil {
			return nil, fmt.Errorf("%s: invalid params: %w", strategyName, err)
		}
	}
	return &Strategy{
		params:              p,
		seed:                seed,
		lastSignTick:        -1,
		durationRetriedTick: -1,
	}, nil
}

// Name returns the registered strategy name.
func (s *Strategy) Name() string {
	return strategyName
}

// Report exposes basic action counters for match telemetry.
func (s *Strategy) Report() map[string]float64 {
	return map[string]float64{
		"bids_sent":     float64(s.bidsSent),
		"signs_sent":    float64(s.signsSent),
		"cancels_sent":  float64(s.cancelsSent),
		"prices_sent":   float64(s.pricesSent),
		"refusals_seen": float64(s.refusalsSeen),
	}
}

// Act processes the latest observation and returns actions plus an optional wake-up timer.
func (s *Strategy) Act(o *core.Obs) ([]core.Action, int64) {
	if o == nil || o.Phase == core.Finished {
		return nil, 0
	}
	s.inAct = true
	s.storeByID = nil
	s.zoneByID = nil
	defer func() {
		s.inAct = false
		s.storeByID = nil
		s.zoneByID = nil
	}()

	if s.startingBalance == 0 {
		if o.Set.StartingBalance > 0 {
			s.startingBalance = o.Set.StartingBalance
		} else if o.Balance > 0 {
			s.startingBalance = o.Balance
		} else {
			s.startingBalance = 100_000
		}
	}

	durationLimitHit := s.processResults(o)

	switch o.Phase {
	case core.Lobby:
		return nil, 0
	case core.Auction:
		return s.handleAuction(o)
	case core.Playing:
		return s.handlePlaying(o, durationLimitHit), 0
	default:
		return nil, 0
	}
}

func (s *Strategy) processResults(o *core.Obs) bool {
	durationLimitHit := false
	for _, res := range o.Results {
		if res.OK {
			continue
		}
		s.refusalsSeen++
		switch res.Code {
		case "DURATION_LIMIT":
			if res.Limit > 0 && (s.learnedMaxDur == 0 || res.Limit < s.learnedMaxDur) {
				s.learnedMaxDur = res.Limit
			}
			durationLimitHit = true
		case "RATE_LIMITED", "BID_RATE_LIMITED":
			retry := res.RetryMs
			if retry <= 0 {
				retry = s.bidCooldownMs(o)
			}
			if o.NowMs > 0 {
				until := o.NowMs + retry
				if until > s.bidCooldownUntil {
					s.bidCooldownUntil = until
				}
			}
		}
	}
	return durationLimitHit
}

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

func (s *Strategy) effectivePlayingTicks(o *core.Obs) int {
	if o.Set.PlayingTicks > 0 {
		return o.Set.PlayingTicks
	}
	if o.Set.MaxContractDur > 0 {
		return maxInt(10, o.Set.MaxContractDur*10)
	}
	if s.learnedMaxDur > 0 {
		return maxInt(10, s.learnedMaxDur*10)
	}
	return 50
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
	return core.DefElasticityK * avgCost, minP
}

// estimateStoreDemand estimates willing demand at `price` for `storeID` and whether
// it shares any zone with another owned store. During AUCTION, all stores in a zone
// are treated as potential competitors at initial rating.
func (s *Strategy) obsMaps(o *core.Obs) (map[int64]core.Store, map[int64]core.Zone) {
	if s.inAct && s.storeByID != nil {
		return s.storeByID, s.zoneByID
	}
	storeByID := make(map[int64]core.Store, len(o.Stores))
	for _, st := range o.Stores {
		storeByID[st.ID] = st
	}
	zoneByID := make(map[int64]core.Zone, len(o.Zones))
	for _, z := range o.Zones {
		zoneByID[z.ID] = z
	}
	if s.inAct {
		s.storeByID = storeByID
		s.zoneByID = zoneByID
	}
	return storeByID, zoneByID
}

func (s *Strategy) estimateStoreDemand(o *core.Obs, storeID int64, price int64, resPrice float64, assumeAllOwned bool) (int, bool) {
	storeByID, zoneByID := s.obsMaps(o)

	st, ok := storeByID[storeID]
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
		// Fallback when zone membership is not known yet: average population per store.
		totalPop := 0
		for _, z := range o.Zones {
			totalPop += z.Population
		}
		if totalPop <= 0 {
			totalPop = 150
		}
		nStores := len(o.Stores)
		if nStores <= 0 {
			nStores = 1
		}
		cust := maxInt(1, totalPop/nStores)
		return core.WillingDemand(cust, core.DefDemandPerCustomer, price, resPrice), nStores > 1
	}

	totalWilling := 0
	hasRivals := false
	for _, zid := range st.Zones {
		z, zok := zoneByID[zid]
		if !zok || z.Population <= 0 {
			continue
		}
		var ratingSum float64
		ownedInZone := 0
		seenSelf := false
		for _, memberID := range z.Stores {
			mst, mok := storeByID[memberID]
			if !mok {
				continue
			}
			if memberID == storeID {
				ratingSum += myRating
				ownedInZone++
				seenSelf = true
				continue
			}
			if assumeAllOwned || mst.Owner != "" {
				r := mst.Rating
				if r <= 0 {
					r = core.DefInitialRating
				}
				ratingSum += r
				ownedInZone++
			}
		}
		if !seenSelf {
			ratingSum += myRating
			ownedInZone++
		}
		if assumeAllOwned && ownedInZone < 2 && len(o.Stores) > len(o.Zones) {
			// During early auction, z.Stores may only list stores revealed so far.
			estExtra := maxInt(1, len(o.Stores)/maxInt(1, len(o.Zones))-ownedInZone)
			ratingSum += float64(estExtra) * core.DefInitialRating
			ownedInZone += estExtra
		}
		if ownedInZone >= 2 {
			hasRivals = true
		}
		cust := core.Customers(z.Population, myRating, ratingSum)
		totalWilling += core.WillingDemand(cust, core.DefDemandPerCustomer, price, resPrice)
	}
	return totalWilling, hasRivals
}

func (s *Strategy) valueStore(o *core.Obs, storeID int64) int64 {
	resPrice, minCost := s.reservationPrice(o)
	pProfit := int64(math.Round((resPrice + float64(minCost)) / 2.0))
	if pProfit <= minCost {
		pProfit = minCost + 1
	}

	estUnits, _ := s.estimateStoreDemand(o, storeID, pProfit, resPrice, true)
	shelf := 0
	for _, st := range o.Stores {
		if st.ID == storeID {
			shelf = st.Shelf
			break
		}
	}
	if shelf > 0 && estUnits > shelf {
		estUnits = shelf
	}
	if estUnits <= 0 {
		estUnits = 15
	}

	// Account for activation overhead on contracts (dur / (dur-1)).
	maxDur := s.effectiveMaxDur(o)
	effUnitCost := float64(minCost + s.params.OfferPremium)
	if maxDur >= 2 {
		effUnitCost = effUnitCost * float64(maxDur) / float64(maxDur-1)
	}
	unitMargin := float64(pProfit) - effUnitCost
	if unitMargin < 1 {
		unitMargin = 1
	}

	ticks := s.effectivePlayingTicks(o)
	effTicks := maxInt(1, ticks-2)
	estTotalProfit := float64(estUnits) * unitMargin * float64(effTicks)
	return int64(math.Round(estTotalProfit * s.params.BidProfitShare))
}

func (s *Strategy) handleAuction(o *core.Obs) ([]core.Action, int64) {
	var actions []core.Action

	// Immediately price any store we already won so it can never sell for free.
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

	reserveFrac := s.params.ReserveFraction
	unopened := len(o.Stores) - len(o.Closed) - len(o.Open)
	if unopened < 0 {
		unopened = 0
	}
	desperate := owned == 0 && leadingCount == 0 && len(o.Stores) > 0 && unopened <= 2
	if desperate {
		reserveFrac = 0.10
	}
	reserve := int64(float64(s.startingBalance) * reserveFrac)
	availBudget := o.Balance - leadingCommit - reserve
	if availBudget < minBid {
		if desperate && o.Balance-leadingCommit >= minBid {
			availBudget = o.Balance - leadingCommit
		} else {
			return actions, 0
		}
	}

	perStoreBudget := availBudget
	if slotsLeft > 1 {
		perStoreBudget = int64(float64(availBudget) * 0.60)
	}

	type candidate struct {
		round      core.Round
		maxWilling int64
		need       int64
		surplus    int64
	}

	var ready []candidate
	var wakeAt int64

	snipeLead := s.params.SnipeLeadMs
	if o.Set.RoundSeconds > 0 {
		halfRound := int64(o.Set.RoundSeconds) * 500
		if snipeLead > halfRound {
			snipeLead = halfRound
		}
	}
	if snipeLead < 250 {
		snipeLead = 250
	}

	for _, r := range o.Open {
		if !r.Open {
			continue
		}
		if r.Leader == o.Me && o.Me != "" {
			continue
		}
		val := s.valueStore(o, r.StoreID)
		if desperate {
			val = int64(float64(val) * 1.5)
			if val < availBudget/2 {
				val = availBudget / 2
			}
		}
		maxWilling := minInt64(val, perStoreBudget)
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

		// Wait for the snipe window when we have real timestamps.
		if r.EndsAtMs > 0 && o.NowMs > 0 {
			bidTime := r.EndsAtMs - snipeLead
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

		ready = append(ready, candidate{
			round:      r,
			maxWilling: maxWilling,
			need:       need,
			surplus:    maxWilling - need,
		})
	}

	if len(ready) == 0 {
		return actions, wakeAt
	}

	// Best surplus first; deterministic tie-break on round ID.
	sort.Slice(ready, func(i, j int) bool {
		if ready[i].surplus != ready[j].surplus {
			return ready[i].surplus > ready[j].surplus
		}
		return ready[i].round.ID < ready[j].round.ID
	})

	// Check bid cooldown before firing.
	cooldown := s.bidCooldownMs(o)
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
	step := maxInt64(1, minInt64(best.maxWilling-best.round.HighBid, maxInt64(50, best.round.HighBid/25)))
	amt := best.round.HighBid + step
	if amt < best.need {
		amt = best.need
	}
	if amt > best.maxWilling {
		amt = best.maxWilling
	}

	// Never repeat an identical bid immediately on a refusal callback.
	if o.Why == core.WhyResults && best.round.ID == s.lastBidRound && amt == s.lastBidAmount {
		return actions, wakeAt
	}

	actions = append(actions, core.Action{
		Kind:   core.Bid,
		Round:  best.round.ID,
		Amount: amt,
		Tag:    "snipe",
	})
	s.bidsSent++
	s.lastBidMs = o.NowMs
	s.lastBidRound = best.round.ID
	s.lastBidAmount = amt

	return actions, wakeAt
}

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

	var actions []core.Action
	cancelled := make(map[int64]bool)

	// 1. Cancel doomed QUEUED contracts that will expire without delivering.
	for _, c := range o.Contracts {
		if c.Status == core.Queued && c.EndTick-o.Tick <= 1 {
			actions = append(actions, core.Action{
				Kind:     core.Cancel,
				Contract: c.ID,
				Tag:      "cancel-doomed",
			})
			cancelled[c.ID] = true
			s.cancelsSent++
		}
	}

	resPrice, minCost := s.reservationPrice(o)
	ceilRes := int64(math.Ceil(resPrice))
	if ceilRes < 1 {
		ceilRes = 1
	}

	T := s.effectivePlayingTicks(o)
	progress := float64(o.Tick) / float64(maxInt(1, T))

	// Store-level base prices for contract sizing.
	basePriceByStore := make(map[int64]int64, len(o.Mine))

	// 2. Dynamic pricing for each owned store.
	for _, ms := range o.Mine {
		pProfit := int64(math.Round((resPrice + float64(minCost)) / 2.0))
		pRev := int64(math.Round(resPrice / 2.0))
		_, hasRivals := s.estimateStoreDemand(o, ms.ID, pProfit, resPrice, false)

		pBase := pProfit
		if hasRivals && progress < 0.70 {
			blend := s.params.EarlyPriceBlend * (1.0 - progress/0.70)
			pBase = int64(math.Round(float64(pProfit)*(1.0-blend) + float64(pRev)*blend))
		}
		if pBase < minCost+2 {
			pBase = minCost + 2
		}
		if pBase >= ceilRes {
			pBase = maxInt64(1, ceilRes-1)
		}
		basePriceByStore[ms.ID] = pBase

		// Deliveries arriving on tick o.Tick+1 come from ACTIVE contracts with EndTick >= o.Tick+1.
		activeNextDeliv := 0
		for _, c := range o.Contracts {
			if cancelled[c.ID] {
				continue
			}
			if c.StoreID == ms.ID && c.Status == core.Active && c.EndTick >= o.Tick+1 {
				activeNextDeliv += c.Qty
			}
		}
		availNext := ms.Stock + activeNextDeliv
		if ms.Shelf > 0 && availNext > ms.Shelf {
			availNext = ms.Shelf
		}

		pSet := pBase
		if availNext <= 0 {
			// Avoid stockout rating penalty when we have no stock for next tick.
			pSet = ceilRes
		} else {
			// If shelves are heavily loaded, discount slightly to move volume and avoid overflow.
			if ms.Shelf > 0 && availNext >= int(float64(ms.Shelf)*0.75) {
				pSet = maxInt64(minCost+2, (pBase+pRev)/2)
			}
			willing, _ := s.estimateStoreDemand(o, ms.ID, pSet, resPrice, false)
			if willing > availNext {
				// Raise price until willing demand fits available stock (maximizes revenue + avoids stockout).
				for p := pSet + 1; p <= ceilRes; p++ {
					w, _ := s.estimateStoreDemand(o, ms.ID, p, resPrice, false)
					pSet = p
					if w <= availNext {
						break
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

		if pSet != ms.Price {
			actions = append(actions, core.Action{
				Kind:  core.SetPrice,
				Store: ms.ID,
				Price: pSet,
				Tag:   "reprice",
			})
			s.pricesSent++
		}
	}

	// 3. Sign replacement supply contracts (avoid duplicate sign loops in same tick).
	if s.lastSignTick == o.Tick && !durationLimitHit {
		return actions
	}

	maxDur := s.effectiveMaxDur(o)
	dur := maxDur
	if o.Set.PlayingTicks > 0 {
		remaining := o.Set.PlayingTicks - int(o.Tick)
		if remaining <= 1 {
			return actions
		}
		if dur > remaining {
			dur = remaining
		}
	}
	if dur < 2 || len(o.Suppliers) == 0 {
		return actions
	}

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

	availCash := o.Balance
	signedAny := false

	for _, ms := range o.Mine {
		pBase := basePriceByStore[ms.ID]
		targetDem, _ := s.estimateStoreDemand(o, ms.ID, pBase, resPrice, false)
		if targetDem <= 0 {
			targetDem = 10
		}
		if ms.Shelf > 0 && targetDem > ms.Shelf {
			targetDem = ms.Shelf
		}

		// Supply already scheduled to deliver on tick o.Tick+2 (when a new contract starts delivering).
		scheduled := 0
		for _, c := range o.Contracts {
			if cancelled[c.ID] {
				continue
			}
			if c.StoreID == ms.ID && c.EndTick >= o.Tick+2 {
				scheduled += c.Qty
			}
		}

		needQty := targetDem - scheduled
		// Small safety buffer if stock is low, or trim if stock is already high.
		if ms.Stock < targetDem/2 && ms.Shelf > targetDem {
			topUp := minInt(targetDem/4, ms.Shelf-targetDem-ms.Stock)
			if topUp > 0 {
				needQty += topUp
			}
		} else if ms.Stock > targetDem {
			excess := ms.Stock - targetDem
			needQty -= excess / 2
		}

		if ms.Shelf > 0 && scheduled+needQty > ms.Shelf {
			needQty = ms.Shelf - scheduled
		}
		if needQty <= 0 {
			continue
		}

		// First pass: suppliers with free capacity.
		for _, sup := range sups {
			if needQty <= 0 {
				break
			}
			free := supFree[sup.ID]
			if free <= 0 || sup.Capacity <= 0 {
				continue
			}
			q := minInt(needQty, free)
			offer, ok := chooseOfferPrice(sup, pBase, dur, s.params.OfferPremium)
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
				Store:    ms.ID,
				Qty:      q,
				Price:    offer,
				Dur:      dur,
				Tag:      "supply",
			})
			s.signsSent++
			signedAny = true
			availCash -= costPerUnitTotal * int64(q)
			supFree[sup.ID] -= q
			needQty -= q
		}

		// Second pass: if all suppliers are saturated, queue a smaller tranche on the cheapest supplier.
		if needQty > 0 {
			for _, sup := range sups {
				if sup.Capacity <= 0 {
					continue
				}
				q := minInt(needQty, maxInt(1, sup.Capacity/4))
				offer, ok := chooseOfferPrice(sup, pBase, dur, s.params.OfferPremium+1)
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
					Store:    ms.ID,
					Qty:      q,
					Price:    offer,
					Dur:      dur,
					Tag:      "supply-queue",
				})
				s.signsSent++
				signedAny = true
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

func chooseOfferPrice(sup core.Supplier, sellPrice int64, dur int, basePremium int64) (int64, bool) {
	if sup.Price <= 0 || dur < 2 {
		return 0, false
	}
	prem := basePremium
	if sup.Capacity > 0 && float64(sup.Used)/float64(sup.Capacity) >= 0.75 {
		prem++
	}
	if prem < 0 {
		prem = 0
	}
	offer := sup.Price + prem
	// Ensure contract is profitable after accounting for 1 activation tick (dur-1 deliveries).
	maxOffer := int64(math.Floor(float64(sellPrice) * 0.90 * float64(dur-1) / float64(dur)))
	if offer > maxOffer {
		offer = maxOffer
	}
	if offer < sup.Price {
		// Check if listed price is still profitable.
		if float64(sup.Price)*float64(dur)/float64(dur-1) >= float64(sellPrice) {
			return 0, false
		}
		offer = sup.Price
	}
	if offer > 1_000_000 {
		offer = 1_000_000
	}
	return offer, true
}

func minInt(a, b int) int {
	if a < b {
		return a
	}
	return b
}

func maxInt(a, b int) int {
	if a > b {
		return a
	}
	return b
}

func minInt64(a, b int64) int64 {
	if a < b {
		return a
	}
	return b
}

func maxInt64(a, b int64) int64 {
	if a > b {
		return a
	}
	return b
}
