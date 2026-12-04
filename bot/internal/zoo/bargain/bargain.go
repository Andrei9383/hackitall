// Package bargain is a zoo caricature: it waits for cheap stores, bidding late and only up to a small
// amount, and goes all-in only when it is about to finish the auction without a store (DNQ).
package bargain

import (
	"encoding/json"
	"math"

	"hackitall/bot/internal/core"
	"hackitall/bot/internal/zoo/kit"
)

// Params of the bargain hunter.
type Params struct {
	CheapShare  float64 `json:"cheapShare"`  // never pays more than this share of the starting cash, unless panicking
	LeadMs      int64   `json:"leadMs"`      // bids this long before the deadline
	PanicRounds int     `json:"panicRounds"` // with no store and this few rounds left: bid anything it can afford
	Reserve     float64 `json:"reserve"`     // cash kept per store for its first contracts, share of the starting cash
	PriceShare  float64 `json:"priceShare"`  // price = this × reservation price
}

type bot struct {
	kit.Base
	p Params
}

func init() {
	core.Register("bargain", func(raw json.RawMessage, seed int64) (core.Strategy, error) {
		p := Params{CheapShare: 0.1, LeadMs: 900, PanicRounds: 4, Reserve: 0.1, PriceShare: 0.6}
		if err := kit.Decode(raw, &p); err != nil {
			return nil, err
		}
		b := &bot{Base: kit.NewBase(seed)}
		p.CheapShare = b.Jitter(p.CheapShare, 0.3)
		p.PanicRounds += b.Rng.Intn(3)
		b.p = p
		return b, nil
	})
}

func (b *bot) Name() string { return "bargain" }

func (b *bot) price(o *core.Obs) int64 { return int64(math.Round(b.p.PriceShare * kit.Reservation(o))) }

func (b *bot) Act(o *core.Obs) ([]core.Action, int64) {
	b.Observe(o)
	acts := b.Prices(o, func(core.MyStore) int64 { return b.price(o) })
	switch o.Phase {
	case core.Auction:
		a, wake := b.auction(o)
		return append(acts, a...), wake
	case core.Playing:
		return append(acts, b.Supply(o, func(int64) int64 { return b.price(o) },
			kit.Supply{QtyFactor: 1.0, CancelStuck: true, Spread: true, Keep: 2000})...), 0
	}
	return acts, 0
}

func (b *bot) auction(o *core.Obs) ([]core.Action, int64) {
	if kit.Holding(o) >= kit.MaxStores(o) {
		return nil, 0
	}
	reserve := int64(b.p.Reserve * float64(o.Set.StartingBalance))
	panic := kit.Holding(o) == 0 && kit.RoundsLeft(o) <= b.p.PanicRounds
	cheap := int64(b.p.CheapShare * float64(o.Set.StartingBalance))
	var wake int64
	for _, r := range o.Open {
		if r.Leader == o.Me || o.NowMs >= r.EndsAtMs {
			continue
		}
		cap, amt := cheap, r.HighBid+1
		if panic {
			cap = kit.Spendable(o, reserve) // all-in: raise as soon as it is outbid
			amt = r.HighBid + 1 + r.HighBid/20
		} else if at := r.EndsAtMs - b.p.LeadMs; o.NowMs < at {
			wake = kit.Wake(wake, at) // not yet: cheap stores are found at the end
			continue
		}
		if sp := kit.Spendable(o, reserve); cap > sp {
			cap = sp
		}
		if amt > cap {
			continue
		}
		ready, next := b.BidReady(o)
		if !ready {
			wake = kit.Wake(wake, next)
			continue
		}
		if a, ok := b.Bid(o, r, amt); ok {
			return []core.Action{a}, kit.Wake(wake, o.NowMs+o.Set.BidCooldownMs+50)
		}
	}
	return nil, wake
}
