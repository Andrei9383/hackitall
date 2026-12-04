// Package filler is a zoo caricature: the shelf-filler. It orders twice its expected sales per tick, a
// third of its shelf when the shelf is under half full, from the cheapest
// drill at its listed price plus a few credits, every time a contract ends: it hoards drill capacity and
// destroys what overflows. Prices at cost × margin. Bids a fixed share of its cash, once per round.
package filler

import (
	"encoding/json"
	"math"

	"hackitall/bot/internal/core"
	"hackitall/bot/internal/zoo/kit"
)

// Params of the filler.
type Params struct {
	BidShare   float64 `json:"bidShare"`   // bid this share of the starting cash for a store
	Premium    int64   `json:"premium"`    // offered price = listed + up to this (drawn per copy)
	Margin     float64 `json:"margin"`     // price = average listed price × margin
	ShelfShare float64 `json:"shelfShare"` // orders at least this share of its shelf per tick
	MaxDur     int     `json:"maxDur"`     // short contracts: it re-fills (and re-grabs the drill) often
}

type bot struct {
	kit.Base
	p       Params
	premium int64
	bidOn   map[int64]bool
}

func init() {
	core.Register("filler", func(raw json.RawMessage, seed int64) (core.Strategy, error) {
		p := Params{BidShare: 0.3, Premium: 5, Margin: 2.0, ShelfShare: 0.35, MaxDur: 8}
		if err := kit.Decode(raw, &p); err != nil {
			return nil, err
		}
		b := &bot{Base: kit.NewBase(seed), bidOn: map[int64]bool{}}
		p.BidShare = b.Jitter(p.BidShare, 0.15)
		p.Margin = b.Jitter(p.Margin, 0.15)
		if p.Premium > 0 {
			b.premium = b.Rng.Int63n(p.Premium + 1)
		}
		b.p = p
		return b, nil
	})
}

func (b *bot) Name() string { return "filler" }

func (b *bot) price(o *core.Obs) int64 { return int64(math.Round(b.p.Margin * kit.AvgListed(o))) }

func (b *bot) Act(o *core.Obs) ([]core.Action, int64) {
	b.Observe(o)
	acts := b.Prices(o, func(core.MyStore) int64 { return b.price(o) })
	switch o.Phase {
	case core.Auction:
		a, wake := b.auction(o)
		return append(acts, a...), wake
	case core.Playing:
		return append(acts, b.Supply(o, func(int64) int64 { return b.price(o) },
			kit.Supply{QtyFactor: 2, ShelfShare: b.p.ShelfShare, Premium: b.premium, MaxDur: b.p.MaxDur})...), 0
	}
	return acts, 0
}

func (b *bot) auction(o *core.Obs) ([]core.Action, int64) {
	return b.OnceBid(o, b.bidOn, int64(b.p.BidShare*float64(o.Set.StartingBalance)), kit.Reserve(o, 0.05))
}
