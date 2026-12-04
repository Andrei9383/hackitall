// Package profitmax is a zoo caricature of the textbook answer: with willing demand linear in price, profit
// per customer peaks at p* = (R + c) / 2 (R = reservation price, c = unit cost). It sets that price and
// leaves it, whatever the zone does. Contracts sized to expected sales. Bids a fixed share of its cash once
// per round.
package profitmax

import (
	"encoding/json"

	"hackitall/bot/internal/core"
	"hackitall/bot/internal/zoo/kit"
)

// Params of profitmax.
type Params struct {
	BidShare float64 `json:"bidShare"` // bid this share of the starting cash for a store, once per round
	Buffer   float64 `json:"buffer"`   // order expected sales × (1 + buffer)
}

type bot struct {
	kit.Base
	p     Params
	bidOn map[int64]bool
}

func init() {
	core.Register("profitmax", func(raw json.RawMessage, seed int64) (core.Strategy, error) {
		p := Params{BidShare: 0.3, Buffer: 0.1}
		if err := kit.Decode(raw, &p); err != nil {
			return nil, err
		}
		b := &bot{Base: kit.NewBase(seed), bidOn: map[int64]bool{}}
		p.BidShare = b.Jitter(p.BidShare, 0.2)
		b.p = p
		return b, nil
	})
}

func (b *bot) Name() string { return "profitmax" }

func (b *bot) price(o *core.Obs, store int64) int64 { return kit.PStar(o, kit.UnitCost(o, store)) }

func (b *bot) Act(o *core.Obs) ([]core.Action, int64) {
	b.Observe(o)
	acts := b.Prices(o, func(m core.MyStore) int64 { return b.price(o, m.ID) })
	switch o.Phase {
	case core.Auction:
		a, wake := b.OnceBid(o, b.bidOn, int64(b.p.BidShare*float64(o.Set.StartingBalance)), kit.Reserve(o, 0.08))
		return append(acts, a...), wake
	case core.Playing:
		return append(acts, b.Supply(o, func(id int64) int64 { return b.price(o, id) },
			kit.Supply{QtyFactor: 1 + b.p.Buffer, CancelStuck: true, Spread: true})...), 0
	}
	return acts, 0
}
