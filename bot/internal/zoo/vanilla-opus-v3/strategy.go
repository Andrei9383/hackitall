// Package vanillaopusv3 is the third version of vanilla-opus. It keeps v2's auction valuation, rating-aware
// price search and inventory controller, and changes:
//   - tail cancel: a contract is cancelled just before its last delivery when the refund (which counts that
//     delivery and one more) is worth more than the units; the replacement is signed a tick earlier;
//   - the cancellation penalty and the duration cap are learned with probes, and stuck contracts are only
//     cancelled when the refund is worth it;
//   - a DNQ guard: as the unsold stores run out with houses still storeless, the first store's bid cap rises
//     toward most of our cash; caps and bid steps carry a small per-bot jitter so copies do not tie;
//   - an adaptive supply premium per supplier (rises after a contract gets stuck, decays after quick
//     activations) and a unit cost that counts the deliveries a contract loses;
//   - a store with stock is never kept closed for its rating when no more stock is on the way;
//   - a game that outlives the believed length keeps being played; the auction view is built once per call.
//
// See README.md for the strategy in plain words and the evidence behind each change.
package vanillaopusv3

import (
	"bytes"
	"encoding/json"
	"fmt"
	"math"
	"sort"

	"hackitall/bot/internal/core"
)

const Name = "vanilla-opus-v3"

func init() {
	core.Register(Name, func(params json.RawMessage, seed int64) (core.Strategy, error) {
		return New(params, seed)
	})
}

// Params are the knobs of the bot. Missing fields keep their defaults; unknown fields are an error.
type Params struct {
	// auction
	AuctionBudgetFrac float64 `json:"auctionBudgetFrac"` // share of starting cash we are willing to spend on stores
	ValueFrac         float64 `json:"valueFrac"`         // bid at most this share of a store's estimated profit
	BidStepFrac       float64 `json:"bidStepFrac"`       // raise the high bid by this fraction (at least 1)
	SnipeMs           int64   `json:"snipeMs"`           // also wake up this long before a deadline
	MinQualityFrac    float64 `json:"minQualityFrac"`    // skip stores worth less than this share of the best one

	// demand model (defaults of settings a player cannot read)
	ElasticityK       float64 `json:"elasticityK"`       // reservation price = k * average listed supplier price
	DemandPerCustomer float64 `json:"demandPerCustomer"` // units per customer at price 0
	FulfillTarget     float64 `json:"fulfillTarget"`     // rating: fulfillment target
	FulfillReward     float64 `json:"fulfillReward"`     // rating: reward scale above the target
	StockoutPenalty   float64 `json:"stockoutPenalty"`   // rating: penalty scale below the target
	RatingDeltaScale  float64 `json:"ratingDeltaScale"`  // rating: price signal scale
	MaxRating         float64 `json:"maxRating"`         // rating ceiling

	// pricing
	RatingHorizon float64 `json:"ratingHorizon"` // a rating point is worth this share of the ticks left of today's per-point profit

	// supply
	SupplyPremium   int64   `json:"supplyPremium"`   // offer listed price + this, for queue priority
	BufferTicks     float64 `json:"bufferTicks"`     // safety stock target, in ticks of demand
	RebuildTicks    float64 `json:"rebuildTicks"`    // close a stock gap over this many ticks
	MinDur          int     `json:"minDur"`          // shortest contract we sign when cash is tight
	FirstDur        int     `json:"firstDur"`        // longest duration of a store's first contracts (0 = no limit)
	BlockTicks      int64   `json:"blockTicks"`      // avoid a supplier this long after a contract stuck in its queue
	DefaultTicks    int     `json:"defaultTicks"`    // game length when nothing tells us
	CashReserveFrac float64 `json:"cashReserveFrac"` // keep this share of starting cash uncommitted
	TailCancel      bool    `json:"tailCancel"`      // cancel a contract before its last delivery when the refund is worth more
	SaleBonus       float64 `json:"saleBonus"`       // tail cancel: a lost sale costs its price plus this (rating)
	PenaltyProbe    bool    `json:"penaltyProbe"`    // learn the cancellation penalty with a tiny contract cancelled at once
	DnqGuard        float64 `json:"dnqGuard"`        // share of cash a first store may cost when the rounds run out (0 = off)
	EffectiveCost   bool    `json:"effectiveCost"`   // price with the unit cost after the deliveries a contract loses
	AdaptivePremium bool    `json:"adaptivePremium"` // raise a supplier's premium when stuck in its queue, lower it after a run of quick activations
	MinPremium      int64   `json:"minPremium"`      // adaptive premium: floor
	LearnK          bool    `json:"learnK"`          // lower the assumed k when a price sells nothing although customers came
	StallOpen       bool    `json:"stallOpen"`       // open a closed store whose stock will not grow, whatever the rating
	PremiumStep     int64   `json:"premiumStep"`     // adaptive premium: rise per stuck contract
	PremiumDecay    int     `json:"premiumDecay"`    // adaptive premium: quick activations before it falls by 1
	MaxPremiumFrac  float64 `json:"maxPremiumFrac"`  // adaptive premium: at most this share of the margin at the profit price
	GuardStart      float64 `json:"guardStart"`      // DNQ guard: starts when (storeless rivals still bidding + 1) / unsold stores passes this
	GuardSpan       float64 `json:"guardSpan"`       // DNQ guard: reaches its full share this much later
	BusyAll         bool    `json:"busyAll"`         // DNQ guard floor: count every rival with a free slot (not only those seen leading)
	GuardRounds     float64 `json:"guardRounds"`     // first store: pay recent prices once rounds left <= this x active rivals with free slots
}

func DefaultParams() Params {
	return Params{
		AuctionBudgetFrac: 0.45,
		ValueFrac:         0.35,
		BidStepFrac:       0.05,
		SnipeMs:           1500,
		MinQualityFrac:    0.25,

		ElasticityK:       core.DefElasticityK,
		DemandPerCustomer: core.DefDemandPerCustomer,
		FulfillTarget:     core.DefFulfillmentTarget,
		FulfillReward:     core.DefFulfillReward,
		StockoutPenalty:   core.DefStockoutPenalty,
		RatingDeltaScale:  core.DefRatingDeltaScale,
		MaxRating:         core.DefMaxRating,

		RatingHorizon: 0.5,

		SupplyPremium:   2,
		BufferTicks:     0.6,
		RebuildTicks:    3,
		MinDur:          3,
		FirstDur:        6,
		BlockTicks:      6,
		DefaultTicks:    50,
		CashReserveFrac: 0.03,
		TailCancel:      true,
		PenaltyProbe:    true,
		DnqGuard:        0.85,
		GuardRounds:     0.5,
		BusyAll:         true,
		GuardStart:      0.8,
		GuardSpan:       0.45,
		EffectiveCost:   true,
		AdaptivePremium: true,
		StallOpen:       true,
		LearnK:          true,
		MinPremium:      2,
		PremiumStep:     1,
		PremiumDecay:    8,
		MaxPremiumFrac:  0.3,
		SaleBonus:       5,
	}
}

// Bot is the strategy state.
type Bot struct {
	p    Params
	seed int64

	startBalance int64
	lastBidMs    int64
	bidCooldown  int64
	maxDur       int // learned from DURATION_LIMIT
	gaveUp       map[int64]bool

	pricesSet map[int64]int64 // store -> price we last asked for

	// auction: the last round each rival was seen leading (a rival still buying keeps leading rounds)
	ledRound map[string]int64

	// demand calibration: what we expected to sell at the last tick, per store
	lastTick  int64
	expAvail  map[int64]int     // stock available for shopping at the coming tick (after deliveries)
	expWill   map[int64]float64 // predicted willing demand at the price we set (before calibration)
	cal       map[int64]float64 // EWMA of observed / predicted willing demand
	signedAny map[int64]bool    // store has had a contract signed

	// contention
	blockedUntil map[int64]int64 // supplier -> first tick we use it again
	blockCount   map[int64]int
	cancelled    map[int64]bool

	// counters for Report
	bids, signs, prices, cancels, stuck, stockoutTicks, tails int
	rejected                                                  map[string]int // refused actions by kind and code

	// learning (learn.go)
	outstanding             int // actions sent whose result has not arrived
	led                     ledger
	cancelValue             map[int64]int64 // contract -> value before penalty when we cancelled it
	penObs                  []float64
	durProbeSent, durProbed bool
	penProbeSent            bool
	replan                  bool            // the duration cap changed during this tick: sign again once every result is in
	stuckKeep               map[int64]bool  // stuck in a queue but not worth cancelling: not counted as supply
	prem                    map[int64]int64 // supplier -> premium over its listed price
	okRun                   map[int64]int
	seenActive              map[int64]bool
	cashTight               bool    // the last batch of contracts was close to our cash
	stallOpens              int     // prices set on stalled stores
	kCap                    float64 // upper bound on the elasticity k: a price that sold nothing with stock on the shelf, over the average listed price
	kSeen                   float64 // the first such observation, waiting for a second
	ticksSeen               int64   // the game outlived the length we believed: it ends no earlier than this

	dbgMaxGuard, dbgMaxCap int64
	dbgRounds              map[int64]bool
}

func New(raw json.RawMessage, seed int64) (*Bot, error) {
	p := DefaultParams()
	if len(raw) > 0 && string(raw) != "null" {
		dec := json.NewDecoder(bytes.NewReader(raw))
		dec.DisallowUnknownFields()
		if err := dec.Decode(&p); err != nil {
			return nil, fmt.Errorf("%s params: %w", Name, err)
		}
	}
	if p.GuardSpan <= 0 {
		return nil, fmt.Errorf("%s params: guardSpan must be > 0", Name)
	}
	return &Bot{
		p: p, seed: seed,
		gaveUp:       map[int64]bool{},
		pricesSet:    map[int64]int64{},
		ledRound:     map[string]int64{},
		expAvail:     map[int64]int{},
		expWill:      map[int64]float64{},
		cal:          map[int64]float64{},
		signedAny:    map[int64]bool{},
		blockedUntil: map[int64]int64{},
		blockCount:   map[int64]int{},
		cancelled:    map[int64]bool{},
		rejected:     map[string]int{},
		cancelValue:  map[int64]int64{},
		stuckKeep:    map[int64]bool{},
		prem:         map[int64]int64{},
		okRun:        map[int64]int{},
		seenActive:   map[int64]bool{},
		dbgRounds:    map[int64]bool{},
		lastTick:     -1,
	}, nil
}

func (b *Bot) Name() string { return Name }

func (b *Bot) Report() map[string]float64 {
	r := map[string]float64{
		"bids": float64(b.bids), "signs": float64(b.signs), "prices": float64(b.prices),
		"cancels": float64(b.cancels), "stuck": float64(b.stuck), "stockoutTicks": float64(b.stockoutTicks),
		"tails": float64(b.tails), "stallOpens": float64(b.stallOpens), "kCap": b.kCap, "penPct": float64(b.penaltyPct()), "penObs": float64(len(b.penObs)),
	}
	r["aucMaxGuard"], r["aucMaxCap"], r["aucRounds"] = float64(b.dbgMaxGuard), float64(b.dbgMaxCap), float64(len(b.dbgRounds))
	for k, v := range b.rejected {
		r["rej_"+k] = float64(v)
	}
	return r
}

func (b *Bot) Act(o *core.Obs) ([]core.Action, int64) {
	acts, wake := b.act(o)
	b.outstanding += len(acts)
	return acts, wake
}

func (b *Bot) act(o *core.Obs) ([]core.Action, int64) {
	if b.startBalance == 0 {
		b.startBalance = o.Set.StartingBalance
		if b.startBalance == 0 {
			b.startBalance = o.Balance
		}
	}
	if o.Set.BidCooldownMs > 0 {
		b.bidCooldown = o.Set.BidCooldownMs
	} else if b.bidCooldown == 0 {
		b.bidCooldown = 500
	}
	learnedDur := false
	for _, r := range o.Results {
		if !r.OK {
			b.rejected[fmt.Sprintf("%d_%s", r.Action.Kind, r.Code)]++
		}
		if r.Code == "DURATION_LIMIT" && r.Limit > 0 {
			if b.maxDur != r.Limit {
				learnedDur = true
			}
			b.maxDur = r.Limit
		}
		if r.Action.Kind == core.Bid && !r.OK && (r.Code == "INSUFFICIENT_FUNDS" || r.Code == "STORE_LIMIT_REACHED") {
			b.gaveUp[r.Action.Round] = true
		}
	}
	extra := b.learnResults(o)
	if learnedDur {
		b.replan = true
	}

	switch o.Phase {
	case core.Auction:
		acts, wake := b.auction(o)
		return append(acts, b.auctionPricing(o)...), wake
	case core.Playing:
		// Contracts and stock are only up to date right after a tick: act once per tick.
		if o.Why == core.WhyTick && o.Tick != b.lastTick {
			b.lastTick = o.Tick
			b.replan = false
			b.closeLedger(o)
			b.noteGameLength(o)
			m := b.newMarket(o)
			b.observe(o, m)
			acts := append(extra, b.probes(o)...)
			b.trackActivations(o)
			acts = append(acts, b.cancelStuck(o)...)
			acts = append(acts, b.tailCancel(o, m)...)
			acts = append(acts, b.supply(o, m)...)
			acts = append(acts, b.pricing(o, m, acts)...)
			return acts, 0
		}
		// The duration cap was learned from a refusal in this tick: sign what was refused, with the right
		// duration, without waiting for the next tick.
		if b.replan && o.Tick == b.lastTick && b.outstanding == 0 {
			b.replan = false
			m := b.newMarket(o)
			b.excludeCancelled(o, m)
			return append(extra, b.supply(o, m)...), 0
		}
	}
	return extra, 0
}

// ---------------------------------------------------------------- economics

// supplierPrices: average and cheapest listed price.
func supplierPrices(o *core.Obs) (avg float64, min int64) {
	var sum int64
	n := 0
	for _, s := range o.Suppliers {
		if s.Price <= 0 {
			continue
		}
		sum += s.Price
		n++
		if min == 0 || s.Price < min {
			min = s.Price
		}
	}
	if n == 0 {
		return 20, 20 // nothing known yet: the manual's typical drill price
	}
	return float64(sum) / float64(n), min
}

func (b *Bot) reservation(o *core.Obs) float64 {
	avg, _ := supplierPrices(o)
	k := b.p.ElasticityK
	if b.kCap > 0 && b.kCap < k {
		k = b.kCap // a price that sold nothing bounds the reservation price
	}
	return k * avg
}

// profitPrice maximizes (p-c)*(1-p/R): p = (R+c)/2.
func (b *Bot) profitPrice(o *core.Obs, cost float64) int64 {
	R := b.reservation(o)
	p := (R + cost) / 2
	if p < cost+1 {
		p = cost + 1
	}
	return int64(math.Round(p))
}

func (b *Bot) playingTicks(o *core.Obs) int {
	n := b.p.DefaultTicks
	if o.Set.PlayingTicks > 0 {
		n = o.Set.PlayingTicks
	} else if d := b.durCap(o); d > 0 {
		n = int(float64(d) / core.DefMaxDurFraction)
	}
	if int64(n) < b.ticksSeen {
		n = int(b.ticksSeen)
	}
	return n
}

// noteGameLength: a game still running at or after the tick we believed to be its last goes on (the length
// may be an estimate: 10 x the duration cap). Assume a few more ticks, and again if needed.
func (b *Bot) noteGameLength(o *core.Obs) {
	if o.Tick >= int64(b.playingTicks(o)) {
		more := int64(b.durCap(o))
		if more < 3 {
			more = 3
		}
		if more > 10 {
			more = 10
		}
		b.ticksSeen = o.Tick + more
	}
}

func (b *Bot) durCap(o *core.Obs) int {
	if b.maxDur > 0 {
		return b.maxDur
	}
	return o.Set.MaxContractDur
}

func zoneMap(o *core.Obs) map[int64]core.Zone {
	m := make(map[int64]core.Zone, len(o.Zones))
	for _, z := range o.Zones {
		m[z.ID] = z
	}
	return m
}

func storeMap(o *core.Obs) map[int64]core.Store {
	m := make(map[int64]core.Store, len(o.Stores))
	for _, s := range o.Stores {
		m[s.ID] = s
	}
	return m
}

// auctionView is what the store values of one auction call share: which stores are ours (owned or
// leading), which are gone, and the share of the still unsold stores expected to find an owner.
type auctionView struct {
	zones         map[int64]core.Zone
	stores        map[int64]core.Store
	ours          map[int64]bool
	gone          map[int64]bool // closed rounds (sold or not)
	ownFrac       float64
	perZone       float64 // expected number of stores per zone: store-zone links are only learned round by round
	zonesPerStore float64
	cost          float64
	p             float64
	R             float64
	ticks         float64
}

func (b *Bot) newAuctionView(o *core.Obs, ownFrac float64) *auctionView {
	v := &auctionView{zones: zoneMap(o), stores: storeMap(o), ours: b.myStoreIDs(o), gone: make(map[int64]bool, len(o.Closed)), ownFrac: ownFrac}
	avg, minP := supplierPrices(o)
	v.cost = float64(minP) + float64(b.p.SupplyPremium)
	v.p = float64(b.profitPrice(o, v.cost))
	v.R = b.p.ElasticityK * avg
	v.ticks = float64(b.playingTicks(o))
	for _, r := range o.Open {
		if r.Leader == o.Me && o.Me != "" {
			v.ours[r.StoreID] = true
		}
	}
	for _, r := range o.Closed {
		v.gone[r.StoreID] = true
	}
	links, seen := 0, 0
	for _, s := range o.Stores {
		if len(s.Zones) > 0 {
			links += len(s.Zones)
			seen++
		}
	}
	if seen > 0 && len(o.Zones) > 0 {
		v.perZone = float64(links) / float64(seen) * float64(len(o.Stores)) / float64(len(o.Zones))
	}
	v.zonesPerStore = 1
	if seen > 0 {
		v.zonesPerStore = float64(links) / float64(seen)
	}
	return v
}

func expectedZoneCustomers(z core.Zone, stID int64, stores map[int64]core.Store, av *auctionView) float64 {
	if av == nil {
		n := len(z.Stores)
		if n == 0 {
			n = 1
		}
		return float64(z.Population) / float64(n)
	}
	ours, others, unsold := 0.0, 0.0, 0.0
	known := 0.0
	for _, sid := range z.Stores {
		if sid == stID {
			continue
		}
		known++
		s2 := stores[sid]
		switch {
		case av.ours[sid]:
			ours++
		case s2.Owner != "":
			others++
		case !av.gone[sid]:
			unsold++
		}
	}
	unseen := math.Max(0, av.perZone-1-known) // members of the zone not auctioned yet
	n := ours + others + av.ownFrac*(unsold+unseen)
	before := 0.0
	if n > 0 {
		before = ours / n
	}
	after := (ours + 1) / (n + 1)
	return float64(z.Population) * (after - before)
}

// expectedCustomers a store would add to our houses: per zone, our share of the population with it minus
// without it, with equal ratings, counting the stores owned by anyone and the expected owners of the unsold
// ones. A second store in a zone we already serve alone adds nothing.
func expectedCustomers(o *core.Obs, st core.Store, av *auctionView) float64 {
	var zones map[int64]core.Zone
	var stores map[int64]core.Store
	if av != nil && av.zones != nil {
		zones, stores = av.zones, av.stores
	} else {
		zones, stores = zoneMap(o), storeMap(o)
	}
	total := 0.0
	for _, zid := range st.Zones {
		z, ok := zones[zid]
		if !ok {
			continue
		}
		total += expectedZoneCustomers(z, st.ID, stores, av)
	}
	return total
}

// storeValue: estimated profit over the game at the profit-maximizing price, capped by the shelf.
func (b *Bot) storeValue(o *core.Obs, st core.Store) float64 {
	return b.storeValueIn(o, st, nil)
}

func (b *Bot) storeValueIn(o *core.Obs, st core.Store, av *auctionView) float64 {
	cust := expectedCustomers(o, st, av)
	if av != nil && av.R > 0 {
		return b.valueOfView(av, st, cust)
	}
	return b.valueOf(o, st, cust)
}

func (b *Bot) remainingStats(o *core.Obs, av *auctionView) (avgV, best float64) {
	phantom := 0.0
	if len(o.Zones) > 0 {
		gain := 0.0
		for _, z := range o.Zones {
			if zz, ok := av.zones[z.ID]; ok {
				gain += expectedZoneCustomers(zz, -1, av.stores, av)
			}
		}
		phantom = gain / float64(len(o.Zones)) * av.zonesPerStore
	}
	sum, n := 0.0, 0
	bestKnown := 0.0
	for _, s := range o.Stores {
		if s.Owner != "" || av.gone[s.ID] || av.ours[s.ID] {
			continue
		}
		if len(s.Zones) > 0 {
			v := b.storeValueIn(o, s, av)
			sum += v
			if v > bestKnown {
				bestKnown = v
			}
		} else {
			sum += b.valueOfView(av, s, phantom)
		}
		n++
	}
	if n > 0 {
		avgV = sum / float64(n)
	}
	best = avgV
	if bestKnown > best {
		best = bestKnown
	}
	return avgV, best
}

// remainingAvg: the mean value of the stores not sold yet. A store whose zones are not known yet (its round
// has not opened) is a phantom: zonesPerStore zones, each zone's marginal share gain weighted by population.
func (b *Bot) remainingAvg(o *core.Obs, av *auctionView) float64 {
	avgV, _ := b.remainingStats(o, av)
	return avgV
}

func (b *Bot) valueOfView(av *auctionView, st core.Store, cust float64) float64 {
	units := cust * b.p.DemandPerCustomer * math.Max(0, 1-av.p/av.R)
	if st.Shelf > 0 && units > float64(st.Shelf) {
		units = float64(st.Shelf)
	}
	return units * (av.p - av.cost) * av.ticks
}

// valueOf: profit over the game of a store with this many customers.
func (b *Bot) valueOf(o *core.Obs, st core.Store, cust float64) float64 {
	avg, minP := supplierPrices(o)
	cost := float64(minP) + float64(b.p.SupplyPremium)
	p := float64(b.profitPrice(o, cost))
	R := b.p.ElasticityK * avg
	units := cust * b.p.DemandPerCustomer * math.Max(0, 1-p/R)
	if st.Shelf > 0 && units > float64(st.Shelf) {
		units = float64(st.Shelf)
	}
	return units * (p - cost) * float64(b.playingTicks(o))
}

// ---------------------------------------------------------------- auction

func (b *Bot) myStoreIDs(o *core.Obs) map[int64]bool {
	m := map[int64]bool{}
	for _, s := range o.Stores {
		if s.Owner == o.Me && o.Me != "" {
			m[s.ID] = true
		}
	}
	for _, r := range o.Closed {
		if r.Winner == o.Me && o.Me != "" {
			m[r.StoreID] = true
		}
	}
	for _, s := range o.Mine {
		m[s.ID] = true
	}
	return m
}

func (b *Bot) auction(o *core.Obs) ([]core.Action, int64) {
	if len(o.Open) == 0 {
		return nil, 0
	}
	for _, r := range o.Open {
		if r.Leader != "" && r.Leader != o.Me && r.ID > b.ledRound[r.Leader] {
			b.ledRound[r.Leader] = r.ID
		}
	}
	maxStores := o.Set.MaxStores
	if maxStores <= 0 {
		maxStores = 2
	}
	owned := b.myStoreIDs(o)
	leading := 0
	for _, r := range o.Open {
		if r.Leader == o.Me {
			leading++
		}
	}
	slots := maxStores - len(owned) - leading
	if slots <= 0 {
		return nil, 0
	}

	// Remaining auction budget: a fixed share of the starting cash minus what stores already cost.
	spent := int64(0)
	for _, r := range o.Closed {
		if r.Winner == o.Me {
			spent += r.PricePaid
		}
	}
	guard, panic := b.dnqGuard(o, len(owned)+leading)
	budget := int64(float64(b.startBalance)*b.p.AuctionBudgetFrac) - spent
	if budget <= 0 && guard <= 0 {
		return nil, 0
	}
	if budget < 0 {
		budget = 0
	}
	perSlot := budget / int64(maxStores-len(owned))

	ownFrac := b.ownFrac(o, maxStores, maxStores-len(owned))
	av := b.newAuctionView(o, ownFrac)

	// Best store value on the map (for the quality filter), over the stores still for sale or open, and an
	// average store (most stores' zones are not known before their round).
	stores := av.stores
	_, best := b.remainingStats(o, av)

	type cand struct {
		r   core.Round
		cap int64
		v   float64
	}
	var cands []cand
	for _, r := range o.Open {
		if r.Leader == o.Me || b.gaveUp[r.ID] {
			continue
		}
		st, ok := stores[r.StoreID]
		if !ok {
			continue
		}
		v := b.storeValueIn(o, st, av)
		if best > 0 && v < b.p.MinQualityFrac*best && !panic {
			continue
		}
		q := 1.0
		if best > 0 {
			q = 0.5 + v/best // 0.5 .. 1.5
		}
		capBid := int64(math.Min(v*b.p.ValueFrac, float64(perSlot)*q))
		if capBid > budget {
			capBid = budget
		}
		if capBid < guard {
			capBid = guard
		}
		// odd amounts: caps of other bots are often round numbers or the same formula as ours
		capBid += int64(float64(capBid) * (0.005 + 0.02*b.jitter(r.ID)))
		if capBid > o.Balance {
			capBid = o.Balance
		}
		if o.Set.MaxBid > 0 && capBid > o.Set.MaxBid {
			capBid = o.Set.MaxBid
		}
		if capBid <= r.HighBid {
			continue
		}
		cands = append(cands, cand{r, capBid, v})
		if guard > b.dbgMaxGuard {
			b.dbgMaxGuard = guard
		}
		if capBid > b.dbgMaxCap {
			b.dbgMaxCap = capBid
		}
		b.dbgRounds[r.ID] = true
	}
	sort.Slice(cands, func(i, j int) bool { return cands[i].v > cands[j].v })

	// Jump to our cap only in the last window of a round. With short rounds a fixed 1.5 s would mean "at
	// once", paying the cap when the only rival bid was small.
	snipe := b.p.SnipeMs
	if o.Set.RoundSeconds > 0 {
		if w := int64(o.Set.RoundSeconds) * 1000 * 2 / 5; w < snipe {
			snipe = w
		}
	}
	if min := b.bidCooldown + 100; snipe < min {
		snipe = min
	}

	var acts []core.Action
	wake := int64(0)
	ready := o.NowMs-b.lastBidMs >= b.bidCooldown
	for _, c := range cands {
		if slots <= 0 {
			break
		}
		if !ready {
			w := b.lastBidMs + b.bidCooldown + 10
			if wake == 0 || w < wake {
				wake = w
			}
			break
		}
		step := int64(float64(c.r.HighBid) * b.p.BidStepFrac * (0.8 + 0.5*b.jitter(c.r.ID*7919+c.r.HighBid)))
		if step < 1 {
			step = 1
		}
		amt := c.r.HighBid + step
		if amt < o.Set.MinBid {
			amt = o.Set.MinBid
		}
		// Late in the round jump straight to our cap: no time left for a bidding war.
		if c.r.EndsAtMs > 0 && c.r.EndsAtMs-o.NowMs <= snipe {
			amt = c.cap
		}
		if amt > c.cap {
			amt = c.cap
		}
		if amt <= c.r.HighBid {
			continue
		}
		acts = append(acts, core.Action{Kind: core.Bid, Round: c.r.ID, Amount: amt, Tag: "bid"})
		b.lastBidMs = o.NowMs
		b.bids++
		slots--
		ready = false // one admitted attempt per cooldown
		if c.r.EndsAtMs > 0 {
			w := c.r.EndsAtMs - snipe
			if w > o.NowMs && (wake == 0 || w < wake) {
				wake = w
			}
		}
	}
	if len(acts) > 0 {
		w := o.NowMs + b.bidCooldown + 10
		if wake == 0 || w < wake {
			wake = w
		}
	}
	return acts, wake
}

func (b *Bot) maxStores(o *core.Obs) int {
	if o.Set.MaxStores > 0 {
		return o.Set.MaxStores
	}
	return 2
}

// jitter is a fixed pseudo-random number in [0,1) per (seed, key): bids of identical bots do not tie.
func (b *Bot) jitter(key int64) float64 {
	x := uint64(b.seed)*0x9E3779B97F4A7C15 ^ uint64(key)*0xBF58476D1CE4E5B9
	x ^= x >> 31
	x *= 0x94D049BB133111EB
	x ^= x >> 29
	return float64(x>>11) / float64(1<<53)
}

// dnqGuard: the least we bid for a first store. A house that ends the auction without a store is classified
// DNQ, below every house with one in the standings, whatever its score. So once the rounds left run short of
// the houses still looking for their first store (rivals without a store seen leading a recent round, plus
// us), the cap for a first store rises towards most of our cash.
func (b *Bot) dnqGuard(o *core.Obs, held int) (int64, bool) {
	if held > 0 || b.p.DnqGuard <= 0 {
		return 0, false
	}
	closed := map[int64]bool{}
	for _, r := range o.Closed {
		closed[r.StoreID] = true
	}
	left := 0
	for _, s := range o.Stores {
		if s.Owner == "" && !closed[s.ID] && !(s.ZonesKnown && len(s.Zones) == 0) {
			left++
		}
	}
	if left <= 0 {
		return 0, false
	}
	// rounds are numbered in opening order: a rival leading one of the last few rounds is still buying
	var lastID int64
	for _, r := range o.Open {
		if r.ID > lastID {
			lastID = r.ID
		}
	}
	for _, r := range o.Closed {
		if r.ID > lastID {
			lastID = r.ID
		}
		if r.Leader != "" && r.Leader != o.Me && r.ID > b.ledRound[r.Leader] {
			b.ledRound[r.Leader] = r.ID
		}
	}
	window := int64(len(o.Teams)/2 + len(o.Open))
	if window < 4 {
		window = 4
	}
	stores := map[string]int{}
	for _, s := range o.Stores {
		if s.Owner != "" {
			stores[s.Owner]++
		}
	}
	hungry := 0
	for team, led := range b.ledRound {
		if team != o.Me && stores[team] == 0 && led > lastID-window {
			hungry++
		}
	}
	u := float64(hungry+1) / float64(left)
	g := b.p.DnqGuard * (u - b.p.GuardStart) / b.p.GuardSpan
	if g > b.p.DnqGuard {
		g = b.p.DnqGuard
	}
	guard := int64(0)
	if g > 0 {
		guard = int64(g * float64(o.Balance))
	}
	// While rivals with free slots outnumber the rounds left (GuardRounds), pay at least what stores have
	// recently gone for: losing every round at our usual cap is how a house ends without a store.
	busy := 0
	for team, led := range b.ledRound {
		if team != o.Me && stores[team] < b.maxStores(o) && led > lastID-window {
			busy++
		}
	}
	if b.p.BusyAll {
		// Every rival with a free slot, seen bidding or not: how many leaders we happen to observe depends on
		// how often we are called (every event live, far less in the simulator). Passive rivals do no harm
		// here, because the floor follows the prices stores actually went for.
		busy = 0
		for _, t := range o.Teams {
			if t.Name != o.Me && t.Name != "" && stores[t.Name] < b.maxStores(o) {
				busy++
			}
		}
	}
	if float64(left) <= b.p.GuardRounds*float64(busy+1) {
		var paid []int64
		for i := len(o.Closed) - 1; i >= 0 && len(paid) < 6; i-- {
			if r := o.Closed[i]; r.Winner != "" && r.PricePaid > 0 {
				paid = append(paid, r.PricePaid)
			}
		}
		if len(paid) > 0 {
			sort.Slice(paid, func(i, j int) bool { return paid[i] < paid[j] })
			m := paid[len(paid)*3/4]
			if len(paid) >= 3 {
				m = paid[len(paid)-2] // the second highest: the price a determined buyer pays
			}
			floor := int64(float64(m) * 1.05)
			if lim := int64(b.p.DnqGuard * float64(o.Balance)); floor > lim {
				floor = lim
			}
			if floor > guard {
				guard = floor
			}
		}
	}
	return guard, g > 0
}

// ownFrac: the share of the unsold stores expected to find an owner, from the demand still visible: rivals
// seen leading a round with no win since (a house that won and stopped bidding is done; one that has not won
// yet counts for one store), plus our own slots. Leaders are sampled from round snapshots, so this is a lower
// bound; it only feeds the store values, never a decision to skip a store.
func (b *Bot) ownFrac(o *core.Obs, maxStores, ourSlots int) float64 {
	if len(o.Closed) < 2 {
		return 1 // no evidence yet of who is still buying: assume every store finds an owner
	}
	lastWin := map[string]int64{}
	wins := map[string]int{}
	closed := map[int64]bool{}
	for _, r := range o.Closed {
		closed[r.StoreID] = true
		if r.Winner != "" {
			wins[r.Winner]++
			if r.ID > lastWin[r.Winner] {
				lastWin[r.Winner] = r.ID
			}
		}
		if r.Leader != "" && r.Leader != o.Me && r.ID > b.ledRound[r.Leader] {
			b.ledRound[r.Leader] = r.ID
		}
	}
	demand := ourSlots
	for team, led := range b.ledRound {
		if wins[team] >= maxStores {
			continue
		}
		if w, ok := lastWin[team]; ok && led <= w {
			continue
		}
		if wins[team] == 0 {
			demand++
		} else {
			demand += maxStores - wins[team]
		}
	}
	left := 0
	for _, s := range o.Stores {
		if s.Owner == "" && !closed[s.ID] {
			left++
		}
	}
	if left <= demand || left == 0 {
		return 1
	}
	return math.Max(0.25, float64(demand)/float64(left))
}

// auctionPricing: a store won during the auction has no stock until PLAYING, so it gets the closed price
// (nobody is willing to buy, which is not a stockout). The first PLAYING tick sets the real price.
func (b *Bot) auctionPricing(o *core.Obs) []core.Action {
	var acts []core.Action
	for sid := range b.myStoreIDs(o) {
		if _, ok := b.pricesSet[sid]; ok {
			continue
		}
		acts = append(acts, core.Action{Kind: core.SetPrice, Store: sid, Price: closedPrice, Tag: "price"})
		b.pricesSet[sid] = closedPrice
		b.prices++
	}
	sort.Slice(acts, func(i, j int) bool { return acts[i].Store < acts[j].Store })
	return acts
}
