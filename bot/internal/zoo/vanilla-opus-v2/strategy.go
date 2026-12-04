// Package vanillaopusv2 is the second version of vanilla-opus, a Spice Rush bot written from the public docs
// only (manual, README, slides, reference bot). v2 keeps v1's auction and adds:
//   - a per-tick price search that weighs this tick's profit against the rating it earns or loses
//     (fulfillment and the zone price signal), valued over the ticks left, with stock-limited pricing and a
//     "closed" price while the shelf is empty;
//   - supply as an inventory controller (flow plus a stock target) instead of "renew 2 ticks ahead";
//   - contention handling: a contract still QUEUED after its first activation chance is cancelled (80%
//     refund instead of 0 at expiry) and its supplier is avoided for a while;
//   - cash-aware contract durations, so the first order cannot starve the second store.
//
// See README.md for the strategy in plain words and the evidence behind each change.
package vanillaopusv2

import (
	"bytes"
	"encoding/json"
	"fmt"
	"math"
	"sort"

	"hackitall/bot/internal/core"
)

const Name = "vanilla-opus-v2"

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
}

func DefaultParams() Params {
	return Params{
		AuctionBudgetFrac: 0.40,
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
	bids, signs, prices, cancels, stuck, stockoutTicks int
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
	return &Bot{
		p: p, seed: seed,
		gaveUp:       map[int64]bool{},
		pricesSet:    map[int64]int64{},
		expAvail:     map[int64]int{},
		expWill:      map[int64]float64{},
		cal:          map[int64]float64{},
		signedAny:    map[int64]bool{},
		blockedUntil: map[int64]int64{},
		blockCount:   map[int64]int{},
		cancelled:    map[int64]bool{},
		lastTick:     -1,
	}, nil
}

func (b *Bot) Name() string { return Name }

func (b *Bot) Report() map[string]float64 {
	return map[string]float64{
		"bids": float64(b.bids), "signs": float64(b.signs), "prices": float64(b.prices),
		"cancels": float64(b.cancels), "stuck": float64(b.stuck), "stockoutTicks": float64(b.stockoutTicks),
	}
}

func (b *Bot) Act(o *core.Obs) ([]core.Action, int64) {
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
	for _, r := range o.Results {
		if r.Code == "DURATION_LIMIT" && r.Limit > 0 {
			b.maxDur = r.Limit
		}
		if r.Action.Kind == core.Bid && !r.OK && (r.Code == "INSUFFICIENT_FUNDS" || r.Code == "STORE_LIMIT_REACHED") {
			b.gaveUp[r.Action.Round] = true
		}
	}

	switch o.Phase {
	case core.Auction:
		acts, wake := b.auction(o)
		return append(acts, b.auctionPricing(o)...), wake
	case core.Playing:
		// Contracts and stock are only up to date right after a tick: act once per tick.
		if o.Why == core.WhyTick && o.Tick != b.lastTick {
			b.lastTick = o.Tick
			m := b.newMarket(o)
			b.observe(o, m)
			var acts []core.Action
			acts = append(acts, b.cancelStuck(o)...)
			plan := b.supply(o, m)
			acts = append(acts, plan...)
			acts = append(acts, b.pricing(o, m)...)
			return acts, 0
		}
	}
	return nil, 0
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
	return b.p.ElasticityK * avg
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
	if o.Set.PlayingTicks > 0 {
		return o.Set.PlayingTicks
	}
	if d := b.durCap(o); d > 0 {
		return d * 10
	}
	return b.p.DefaultTicks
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

// expectedCustomers of a store during the auction: assume every store of a zone ends up owned with equal
// ratings.
func expectedCustomers(o *core.Obs, st core.Store) float64 {
	zones := zoneMap(o)
	total := 0.0
	for _, zid := range st.Zones {
		z, ok := zones[zid]
		if !ok {
			continue
		}
		n := len(z.Stores)
		if n == 0 {
			n = 1
		}
		total += float64(z.Population) / float64(n)
	}
	return total
}

// storeValue: estimated profit over the game at the profit-maximizing price, capped by the shelf.
func (b *Bot) storeValue(o *core.Obs, st core.Store) float64 {
	avg, minP := supplierPrices(o)
	cost := float64(minP) + float64(b.p.SupplyPremium)
	p := float64(b.profitPrice(o, cost))
	R := b.p.ElasticityK * avg
	cust := expectedCustomers(o, st)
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
	budget := int64(float64(b.startBalance)*b.p.AuctionBudgetFrac) - spent
	if budget <= 0 {
		return nil, 0
	}
	perSlot := budget / int64(maxStores-len(owned))

	// Best store value on the map (for the quality filter), over the stores still for sale or open.
	stores := storeMap(o)
	best := 0.0
	for _, s := range o.Stores {
		if s.Owner == "" {
			if v := b.storeValue(o, s); v > best {
				best = v
			}
		}
	}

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
		v := b.storeValue(o, st)
		if best > 0 && v < b.p.MinQualityFrac*best {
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
	}
	sort.Slice(cands, func(i, j int) bool { return cands[i].v > cands[j].v })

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
		step := int64(float64(c.r.HighBid) * b.p.BidStepFrac)
		if step < 1 {
			step = 1
		}
		amt := c.r.HighBid + step
		if amt < o.Set.MinBid {
			amt = o.Set.MinBid
		}
		// Late in the round jump straight to our cap: no time left for a bidding war.
		if c.r.EndsAtMs > 0 && c.r.EndsAtMs-o.NowMs <= b.p.SnipeMs {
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
			w := c.r.EndsAtMs - b.p.SnipeMs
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
