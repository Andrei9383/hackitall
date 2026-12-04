// Package dumper is a zoo caricature: it sells barely above cost from the first tick to farm rating and
// steal customers, always fully stocked. Modest auction bids.
package dumper

import (
	"encoding/json"
	"math"

	"hackitall/bot/internal/core"
	"hackitall/bot/internal/zoo/kit"
)

// Params of the dumper.
type Params struct {
	BidShare float64 `json:"bidShare"` // bid this share of the starting cash for a store, once per round
	Markup   float64 `json:"markup"`   // price = its unit cost × (1 + markup)
	Stock    float64 `json:"stock"`    // order this multiple of expected sales
}

type bot struct {
	kit.Base
	p     Params
	bidOn map[int64]bool
}

func init() {
	core.Register("dumper", func(raw json.RawMessage, seed int64) (core.Strategy, error) {
		p := Params{BidShare: 0.2, Markup: 0.2, Stock: 1.2}
		if err := kit.Decode(raw, &p); err != nil {
			return nil, err
		}
		b := &bot{Base: kit.NewBase(seed), bidOn: map[int64]bool{}}
		p.BidShare = b.Jitter(p.BidShare, 0.2)
		p.Markup = b.Jitter(p.Markup, 0.3)
		b.p = p
		return b, nil
	})
}

func (b *bot) Name() string { return "dumper" }

func (b *bot) price(o *core.Obs, store int64) int64 {
	return int64(math.Ceil(kit.UnitCost(o, store) * (1 + b.p.Markup)))
}

func (b *bot) Act(o *core.Obs) ([]core.Action, int64) {
	b.Observe(o)
	if len(o.Suppliers) == 0 {
		return nil, 0
	}
	acts := b.Prices(o, func(m core.MyStore) int64 { return b.price(o, m.ID) })
	switch o.Phase {
	case core.Auction:
		a, wake := b.OnceBid(o, b.bidOn, int64(b.p.BidShare*float64(o.Set.StartingBalance)), kit.Reserve(o, 0.08))
		return append(acts, a...), wake
	case core.Playing:
		return append(acts, b.Supply(o, func(id int64) int64 { return b.price(o, id) },
			kit.Supply{QtyFactor: b.p.Stock, Premium: 1, CancelStuck: true, Spread: true})...), 0
	}
	return acts, 0
}
