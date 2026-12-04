// Package halfres is a zoo caricature of the most common reading of the manual: "revenue peaks around half
// the reservation price", so it prices there. Contracts sized to expected sales, longest duration.
// Bids a fixed share of its cash once per round.
package halfres

import (
	"encoding/json"
	"math"

	"hackitall/bot/internal/core"
	"hackitall/bot/internal/zoo/kit"
)

// Params of halfres.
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
	core.Register("halfres", func(raw json.RawMessage, seed int64) (core.Strategy, error) {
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

func (b *bot) Name() string { return "halfres" }

func (b *bot) price(o *core.Obs) int64 { return int64(math.Round(kit.Reservation(o) / 2)) }

func (b *bot) Act(o *core.Obs) ([]core.Action, int64) {
	b.Observe(o)
	acts := b.Prices(o, func(core.MyStore) int64 { return b.price(o) })
	switch o.Phase {
	case core.Auction:
		a, wake := b.OnceBid(o, b.bidOn, int64(b.p.BidShare*float64(o.Set.StartingBalance)), kit.Reserve(o, 0.08))
		return append(acts, a...), wake
	case core.Playing:
		return append(acts, b.Supply(o, func(int64) int64 { return b.price(o) },
			kit.Supply{QtyFactor: 1 + b.p.Buffer, CancelStuck: true, Spread: true})...), 0
	}
	return acts, 0
}
