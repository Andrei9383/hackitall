// Package follower is a zoo caricature of a feedback pricer: it starts at half the reservation price and
// each tick nudges its price up while its rating rises and down while it falls. In the auction it bids a
// share of a store's value and raises once if outbid.
package follower

import (
	"encoding/json"
	"math"

	"hackitall/bot/internal/core"
	"hackitall/bot/internal/zoo/kit"
)

// Params of the follower.
type Params struct {
	First    float64 `json:"first"`    // first bid = this × the store's estimated game profit
	Second   float64 `json:"second"`   // raise once, to this × the value, when outbid
	Step     float64 `json:"step"`     // price change per tick, share of the price
	Reserve  float64 `json:"reserve"`  // cash kept per store for its first contracts, share of the starting cash
	MaxShare float64 `json:"maxShare"` // never bids more than this share of the starting cash for a store
}

type bot struct {
	kit.Base
	p      Params
	bids   map[int64]int // round -> bids placed
	price  map[int64]float64
	rating map[int64]float64
	seen   int64 // last tick we adjusted prices on
}

func init() {
	core.Register("follower", func(raw json.RawMessage, seed int64) (core.Strategy, error) {
		p := Params{First: 0.3, Second: 0.55, Step: 0.03, Reserve: 0.08, MaxShare: 0.4}
		if err := kit.Decode(raw, &p); err != nil {
			return nil, err
		}
		b := &bot{Base: kit.NewBase(seed), bids: map[int64]int{}, price: map[int64]float64{}, rating: map[int64]float64{}, seen: -1}
		p.Step = b.Jitter(p.Step, 0.3)
		p.Second = b.Jitter(p.Second, 0.15)
		b.p = p
		return b, nil
	})
}

func (b *bot) Name() string { return "follower" }

// adjust moves each store's price after a completed tick, by the sign of its rating change.
func (b *bot) adjust(o *core.Obs) {
	res := kit.Reservation(o)
	lo, hi := 1.1*kit.AvgListed(o), 0.9*res
	for _, m := range o.Mine {
		p, ok := b.price[m.ID]
		if !ok {
			p = res / 2
		}
		if prev, ok := b.rating[m.ID]; ok && o.Phase == core.Playing && o.Why == core.WhyTick && o.Tick > b.seen && o.Tick > 0 {
			switch {
			case m.Rating > prev+1e-9:
				p *= 1 + b.p.Step
			case m.Rating < prev-1e-9:
				p *= 1 - b.p.Step
			}
		}
		b.price[m.ID] = math.Max(lo, math.Min(hi, p))
		b.rating[m.ID] = m.Rating
	}
	if o.Why == core.WhyTick {
		b.seen = o.Tick
	}
}

func (b *bot) priceOf(id int64) int64 { return int64(math.Round(b.price[id])) }

func (b *bot) Act(o *core.Obs) ([]core.Action, int64) {
	b.Observe(o)
	if len(o.Suppliers) == 0 {
		return nil, 0
	}
	b.adjust(o)
	acts := b.Prices(o, func(m core.MyStore) int64 { return b.priceOf(m.ID) })
	switch o.Phase {
	case core.Auction:
		a, wake := b.auction(o)
		return append(acts, a...), wake
	case core.Playing:
		return append(acts, b.Supply(o, b.priceOf, kit.Supply{QtyFactor: 1.15, CancelStuck: true, Spread: true})...), 0
	}
	return acts, 0
}

func (b *bot) auction(o *core.Obs) ([]core.Action, int64) {
	if acts, wake, ok := b.Rescue(o, kit.PanicRounds(o), kit.Reserve(o, b.p.Reserve)); ok {
		return acts, wake
	}
	if kit.Holding(o) >= kit.MaxStores(o) {
		return nil, 0
	}
	ready, wake := b.BidReady(o)
	if !ready {
		return nil, wake
	}
	reserve := kit.Reserve(o, b.p.Reserve)
	for _, r := range o.Open {
		n := b.bids[r.ID]
		if r.Leader == o.Me || n >= 2 {
			continue
		}
		share := b.p.First
		if n == 1 {
			share = b.p.Second
		}
		amt := int64(share * kit.Value(o, r.StoreID))
		if m := int64(b.p.MaxShare * float64(o.Set.StartingBalance)); amt > m {
			amt = m
		}
		if sp := kit.Spendable(o, reserve); amt > sp {
			amt = sp
		}
		if amt <= r.HighBid {
			continue
		}
		if a, ok := b.Bid(o, r, amt); ok {
			b.bids[r.ID] = n + 1
			return []core.Action{a}, o.NowMs + o.Set.BidCooldownMs + 50
		}
	}
	return nil, 0
}
