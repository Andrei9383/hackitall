// Package scavenger is a zoo caricature of the penny bidder: it bids the minimum on every round nobody has
// bid on and, when outbid, raises by one credit while the price is still small. The store price is sunk
// (score = net worth), so every store it gets this way is almost pure profit: with AFK or crashed houses
// there are spare stores and the scavenger collects them. It forces every rival to pay at least 2.
// Profit-maximizing price, contracts sized to expected sales.
package scavenger

import (
	"encoding/json"

	"hackitall/bot/internal/core"
	"hackitall/bot/internal/zoo/kit"
)

// Params of the scavenger.
type Params struct {
	CheapShare float64 `json:"cheapShare"` // raises only while the next bid is under this share of the starting cash
	Reserve    float64 `json:"reserve"`    // cash kept per store for its first contracts, share of the starting cash
}

type bot struct {
	kit.Base
	p Params
}

func init() {
	core.Register("scavenger", func(raw json.RawMessage, seed int64) (core.Strategy, error) {
		p := Params{CheapShare: 0.02, Reserve: 0.08}
		if err := kit.Decode(raw, &p); err != nil {
			return nil, err
		}
		b := &bot{Base: kit.NewBase(seed)}
		p.CheapShare = b.Jitter(p.CheapShare, 0.3)
		b.p = p
		return b, nil
	})
}

func (b *bot) Name() string { return "scavenger" }

func (b *bot) price(o *core.Obs, store int64) int64 { return kit.PStar(o, kit.UnitCost(o, store)) }

func (b *bot) Act(o *core.Obs) ([]core.Action, int64) {
	b.Observe(o)
	acts := b.Prices(o, func(m core.MyStore) int64 { return b.price(o, m.ID) })
	switch o.Phase {
	case core.Auction:
		a, wake := b.auction(o)
		return append(acts, a...), wake
	case core.Playing:
		return append(acts, b.Supply(o, func(id int64) int64 { return b.price(o, id) },
			kit.Supply{QtyFactor: 1.05, CancelStuck: true, Spread: true})...), 0
	}
	return acts, 0
}

func (b *bot) auction(o *core.Obs) ([]core.Action, int64) {
	reserve := int64(b.p.Reserve * float64(o.Set.StartingBalance))
	if a, wake, ok := b.Rescue(o, kit.PanicRounds(o), reserve); ok {
		return a, wake
	}
	if kit.Holding(o) >= kit.MaxStores(o) {
		return nil, 0
	}
	cheap := int64(b.p.CheapShare * float64(o.Set.StartingBalance))
	for _, r := range o.Open {
		if r.Leader == o.Me || o.NowMs >= r.EndsAtMs || r.HighBid+1 > cheap || r.HighBid+1 > kit.Spendable(o, reserve) {
			continue
		}
		ready, next := b.BidReady(o)
		if !ready {
			return nil, next
		}
		if a, ok := b.Bid(o, r, r.HighBid+1); ok {
			return []core.Action{a}, 0
		}
	}
	return nil, 0
}
