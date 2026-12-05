// Package vanillaopus is a Spice Rush bot written from the public docs only (manual, README, slides,
// reference bot). See README.md for the strategy in plain words.
package vanillaopus

import (
	"bytes"
	"encoding/json"
	"fmt"
	"math"
	"sort"

	"hackitall/bot/internal/core"
)

const Name = "vanilla-opus"

func init() {
	core.Register(Name, func(params json.RawMessage, seed int64) (core.Strategy, error) {
		return New(params, seed)
	})
}

// Params are the knobs of the bot. Missing fields keep their defaults; unknown fields are an error.
type Params struct {
	AuctionBudgetFrac float64 `json:"auctionBudgetFrac"` // share of starting cash we are willing to spend on stores
	ValueFrac         float64 `json:"valueFrac"`         // bid at most this share of a store's estimated profit
	BidStepFrac       float64 `json:"bidStepFrac"`       // raise the high bid by this fraction (at least 1)
	SnipeMs           int64   `json:"snipeMs"`           // also wake up this long before a deadline
	MinQualityFrac    float64 `json:"minQualityFrac"`    // skip stores worth less than this share of the best one
	ElasticityK       float64 `json:"elasticityK"`       // reservation price = k * average listed supplier price
	DemandPerCustomer float64 `json:"demandPerCustomer"` // units per customer at price 0
	SupplyPremium     int64   `json:"supplyPremium"`     // offer listed price + this, for queue priority
	StockBufferFrac   float64 `json:"stockBufferFrac"`   // order this much more than expected sales
	RenewAhead        int64   `json:"renewAhead"`        // sign the next contract when the current one ends within this many ticks
	DefaultTicks      int     `json:"defaultTicks"`      // game length when nothing tells us
	CashReserveFrac   float64 `json:"cashReserveFrac"`   // never commit below this share of starting cash to one contract batch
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
		SupplyPremium:     1,
		StockBufferFrac:   0.15,
		RenewAhead:        2,
		DefaultTicks:      50,
		CashReserveFrac:   0.05,
	}
}

// Bot is the strategy state.
type Bot struct {
	sm   map[int64]core.Store // o.Stores by id, built once per Act call (speed only)
	p    Params
	seed int64

	startBalance int64
	lastBidMs    int64
	bidCooldown  int64
	maxDur       int // learned from DURATION_LIMIT
	gaveUp       map[int64]bool

	pricesSet map[int64]int64 // store -> price we last asked for
	lastStock map[int64]int
	soldEst   map[int64]float64 // EWMA of units sold per tick, per store
	stockouts map[int64]int

	// counters for Report
	bids, signs, prices int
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
		gaveUp:    map[int64]bool{},
		pricesSet: map[int64]int64{},
		lastStock: map[int64]int{},
		soldEst:   map[int64]float64{},
		stockouts: map[int64]int{},
	}, nil
}

func (b *Bot) Name() string { return Name }

func (b *Bot) Report() map[string]float64 {
	return map[string]float64{"bids": float64(b.bids), "signs": float64(b.signs), "prices": float64(b.prices)}
}

func (b *Bot) Act(o *core.Obs) ([]core.Action, int64) {
	b.sm = nil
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
		return append(acts, b.pricing(o)...), wake
	case core.Playing:
		if o.Why == core.WhyTick || o.Why == core.WhyStart || o.Why == core.WhyResults {
			if o.Why == core.WhyTick {
				b.observeSales(o)
			}
			acts := b.pricing(o)
			if o.Why == core.WhyTick { // contracts are only up to date right after a tick
				acts = append(acts, b.supply(o)...)
			}
			return acts, 0
		}
	}
	return nil, 0
}

// ---------------------------------------------------------------- economics

// avgSupplierPrice and cheapest listed price.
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

func (b *Bot) storesOf(o *core.Obs) map[int64]core.Store {
	if b.sm == nil {
		b.sm = storeMap(o)
	}
	return b.sm
}

func storeMap(o *core.Obs) map[int64]core.Store {
	m := make(map[int64]core.Store, len(o.Stores))
	for _, s := range o.Stores {
		m[s.ID] = s
	}
	return m
}

// expectedCustomers of a store: during the auction assume every store of a zone ends up owned with equal
// ratings; in play use the real ratings and owners.
func expectedCustomers(o *core.Obs, stores map[int64]core.Store, st core.Store, playing bool) float64 {
	return expectedCustomersWithZones(zoneMap(o), stores, st, playing)
}

func expectedCustomersWithZones(zones map[int64]core.Zone, stores map[int64]core.Store, st core.Store, playing bool) float64 {
	total := 0.0
	for _, zid := range st.Zones {
		z, ok := zones[zid]
		if !ok {
			continue
		}
		if !playing {
			n := len(z.Stores)
			if n == 0 {
				n = 1
			}
			total += float64(z.Population) / float64(n)
			continue
		}
		myR := st.Rating
		if myR <= 0 {
			myR = core.DefInitialRating
		}
		sum := 0.0
		for _, sid := range z.Stores {
			s2, ok := stores[sid]
			if !ok || s2.Owner == "" {
				continue
			}
			r := s2.Rating
			if r <= 0 {
				r = core.DefInitialRating
			}
			sum += r
		}
		if sum < myR {
			sum = myR
		}
		total += float64(z.Population) * myR / sum
	}
	return total
}

// storeValue: estimated profit over the game at the profit-maximizing price, capped by the shelf.
func (b *Bot) storeValue(o *core.Obs, st core.Store) float64 {
	avg, minP := supplierPrices(o)
	cost := float64(minP) + float64(b.p.SupplyPremium)
	p := float64(b.profitPrice(o, cost))
	R := b.p.ElasticityK * avg
	cust := expectedCustomers(o, b.storesOf(o), st, false)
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
	stores := b.storesOf(o)
	zones := zoneMap(o)
	avg, minP := supplierPrices(o)
	cost := float64(minP) + float64(b.p.SupplyPremium)
	p := float64(b.profitPrice(o, cost))
	R := b.p.ElasticityK * avg
	ticks := float64(b.playingTicks(o))
	valOf := func(st core.Store) float64 {
		cust := expectedCustomersWithZones(zones, stores, st, false)
		units := cust * b.p.DemandPerCustomer * math.Max(0, 1-p/R)
		if st.Shelf > 0 && units > float64(st.Shelf) {
			units = float64(st.Shelf)
		}
		return units * (p - cost) * ticks
	}
	best := 0.0
	for _, s := range o.Stores {
		if s.Owner == "" {
			if v := valOf(s); v > best {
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
		v := valOf(st)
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

// ---------------------------------------------------------------- pricing

func (b *Bot) observeSales(o *core.Obs) {
	inflow := map[int64]int{}
	for _, c := range o.Contracts {
		if c.Status == core.Active && c.StartTick >= 0 && c.StartTick < o.Tick && o.Tick <= c.EndTick {
			inflow[c.StoreID] += c.Qty
		}
	}
	for _, s := range o.Mine {
		prev, seen := b.lastStock[s.ID]
		b.lastStock[s.ID] = s.Stock
		if !seen || o.Why != core.WhyTick {
			continue
		}
		in := inflow[s.ID]
		if s.Shelf > 0 && prev+in > s.Shelf {
			in = s.Shelf - prev
		}
		sold := prev + in - s.Stock
		if sold < 0 {
			sold = 0
		}
		if e, ok := b.soldEst[s.ID]; ok {
			b.soldEst[s.ID] = 0.6*e + 0.4*float64(sold)
		} else {
			b.soldEst[s.ID] = float64(sold)
		}
		if s.Stock == 0 && o.Tick > 2 {
			b.stockouts[s.ID]++
		}
	}
}

// storePrice: profit-maximizing price, nudged under the visible rivals' average to protect the rating,
// and raised when supply is short so that we do not stock out.
func (b *Bot) storePrice(o *core.Obs, sid int64) int64 {
	_, minP := supplierPrices(o)
	cost := float64(minP) + float64(b.p.SupplyPremium)
	p := b.profitPrice(o, cost)

	// Rivals' prices are public in some games: stay just below the zone average.
	stores := b.storesOf(o)
	zones := zoneMap(o)
	if st, ok := stores[sid]; ok {
		var sum, n float64
		for _, zid := range st.Zones {
			for _, other := range zones[zid].Stores {
				if other == sid {
					continue
				}
				if s2, ok := stores[other]; ok && s2.Owner != "" && s2.Owner != o.Me && s2.PublicPrice > 0 {
					sum += float64(s2.PublicPrice)
					n++
				}
			}
		}
		if n > 0 {
			target := int64(sum/n) - 1
			if target < p {
				floor := int64(math.Ceil(cost * 1.3))
				if target < floor {
					target = floor
				}
				p = target
			}
		}
	}
	// Endgame: unsold stock is only worth the cheapest listed price, so clear it.
	ticks := b.playingTicks(o)
	if int(o.Tick) >= ticks-2 && o.Phase == core.Playing {
		for _, s := range o.Mine {
			if s.ID == sid && float64(s.Stock) > 1.5*b.soldEst[sid] && b.soldEst[sid] > 0 {
				p = int64(math.Max(float64(minP)+1, float64(p)*0.85))
			}
		}
	}
	return p
}

func (b *Bot) pricing(o *core.Obs) []core.Action {
	var acts []core.Action
	for sid := range b.myStoreIDs(o) {
		p := b.storePrice(o, sid)
		cur := int64(-1)
		for _, s := range o.Mine {
			if s.ID == sid {
				cur = s.Price
			}
		}
		if last, ok := b.pricesSet[sid]; ok && last == p && (cur == p || cur == -1 && o.Phase == core.Auction) {
			continue
		}
		if cur == p {
			b.pricesSet[sid] = p
			continue
		}
		acts = append(acts, core.Action{Kind: core.SetPrice, Store: sid, Price: p, Tag: "price"})
		b.pricesSet[sid] = p
		b.prices++
	}
	sort.Slice(acts, func(i, j int) bool { return acts[i].Store < acts[j].Store })
	return acts
}

// ---------------------------------------------------------------- supply

func (b *Bot) supply(o *core.Obs) []core.Action {
	if len(o.Mine) == 0 || len(o.Suppliers) == 0 {
		return nil
	}
	ticks := b.playingTicks(o)
	left := int64(ticks) - o.Tick
	if left < 2 {
		return nil // a new contract would not deliver before the end
	}
	dur := b.durCap(o)
	if dur <= 0 {
		dur = ticks / 10 // the documented default fraction; a refusal tells us the real cap
		if dur < 2 {
			dur = 2
		}
	}
	if int64(dur) > left {
		dur = int(left)
	}
	if dur < 2 {
		return nil
	}

	// Free capacity per supplier, cheapest first.
	sups := append([]core.Supplier(nil), o.Suppliers...)
	sort.Slice(sups, func(i, j int) bool {
		if sups[i].Price != sups[j].Price {
			return sups[i].Price < sups[j].Price
		}
		return sups[i].ID < sups[j].ID
	})
	free := map[int64]int{}
	for _, s := range sups {
		free[s.ID] = s.Capacity - s.Used
	}

	cash := o.Balance - int64(float64(b.startBalance)*b.p.CashReserveFrac)
	R := b.reservation(o)
	stores := b.storesOf(o)
	var acts []core.Action
	mine := append([]core.MyStore(nil), o.Mine...)
	sort.Slice(mine, func(i, j int) bool { return mine[i].ID < mine[j].ID })
	for _, ms := range mine {
		// What is already coming: contracts that still deliver after the next tick.
		coming := 0
		for _, c := range o.Contracts {
			if c.StoreID != ms.ID {
				continue
			}
			if c.Status == core.Queued || c.EndTick-o.Tick > b.p.RenewAhead {
				coming += c.Qty
			}
		}
		// Expected sales per tick at our price.
		st := stores[ms.ID]
		st.Rating = ms.Rating
		cust := expectedCustomers(o, b.storesOf(o), st, true)
		price := b.storePrice(o, ms.ID)
		want := cust * b.p.DemandPerCustomer * math.Max(0, 1-float64(price)/R)
		if e, ok := b.soldEst[ms.ID]; ok && b.stockouts[ms.ID] == 0 && e > 0 && e < want {
			want = (want + e) / 2 // demand looked smaller than the model: trust sales half way
		}
		want *= 1 + b.p.StockBufferFrac
		shelf := ms.Shelf
		if shelf <= 0 {
			shelf = st.Shelf
		}
		need := int(math.Ceil(want)) - coming
		if shelf > 0 && need+coming > shelf {
			need = shelf - coming
		}
		// Do not drown a full shelf: if stock already covers more than two ticks, skip this round.
		if ms.Stock > 0 && float64(ms.Stock) > 2*want {
			continue
		}
		for need > 0 {
			var pick *core.Supplier
			for i := range sups {
				if free[sups[i].ID] > 0 {
					pick = &sups[i]
					break
				}
			}
			if pick == nil {
				break
			}
			q := need
			if q > free[pick.ID] {
				q = free[pick.ID]
			}
			offer := pick.Price + b.p.SupplyPremium
			costTotal := offer * int64(q) * int64(dur)
			if costTotal > cash {
				q = int(cash / (offer * int64(dur)))
				if q <= 0 {
					break
				}
				costTotal = offer * int64(q) * int64(dur)
			}
			acts = append(acts, core.Action{Kind: core.Sign, Supplier: pick.ID, Store: ms.ID, Qty: q,
				Price: offer, Dur: dur, Tag: "supply"})
			b.signs++
			cash -= costTotal
			free[pick.ID] -= q
			need -= q
		}
	}
	return acts
}
