// Package unpriced is an adversarial zoo bot for the most realistic accident on competition day: a rival
// whose bot never sets a price on one of its stores. The engine sells an unpriced store's stock for free
// (price 0). Free units count in the zone's sales-weighted average price, so every neighbour's price term
// (avg − p)/avg goes far below zero and their ratings collapse, while the free store climbs to the cap.
//
// Otherwise a competent house (advkit): late value bids, profit-maximizing price on its other store, and
// it keeps the free store stocked as if it were selling normally (sized for the demand at price 0).
package unpriced

import (
	"encoding/json"

	"hackitall/bot/internal/core"
	"hackitall/bot/internal/zoo/advkit"
)

// Params of unpriced.
type Params struct {
	advkit.Auction
	All bool `json:"all"` // leave every store unpriced, not only the first one bought
}

type bot struct {
	advkit.House
	p    Params
	free int64 // the store we never price (the first one we owned); 0 = none yet
}

func init() {
	core.Register("unpriced", func(raw json.RawMessage, seed int64) (core.Strategy, error) {
		p := Params{Auction: advkit.DefAuction()}
		if err := advkit.Decode(raw, &p); err != nil {
			return nil, err
		}
		return &bot{House: advkit.NewHouse(seed, p.Auction), p: p}, nil
	})
}

func (b *bot) Name() string { return "unpriced" }

func (b *bot) isFree(id int64) bool { return b.p.All || id == b.free }

// price is what the store sells at: 0 for the free store (for sizing its orders), else the competent price.
func (b *bot) price(o *core.Obs, id int64) int64 {
	if b.isFree(id) {
		return 0
	}
	return advkit.Price(o, id)
}

func (b *bot) Act(o *core.Obs) ([]core.Action, int64) {
	b.Observe(o)
	if b.free == 0 && len(o.Mine) > 0 {
		b.free = o.Mine[0].ID
		b.C["freeStore"] = float64(b.free)
	}
	if len(o.Suppliers) == 0 {
		return nil, 0
	}
	priced := advkit.Only(o, func(m core.MyStore) bool { return !b.isFree(m.ID) })
	acts := b.Prices(priced, func(m core.MyStore) int64 { return advkit.Price(o, m.ID) })
	switch o.Phase {
	case core.Auction:
		a, wake := b.Bids(o)
		return append(acts, a...), wake
	case core.Playing:
		var free []int64
		for _, m := range o.Mine {
			if b.isFree(m.ID) {
				free = append(free, m.ID)
				if m.Price < 0 {
					b.C["freeTicks"] = float64(o.Tick)
				}
			}
		}
		b.NoteNeighbours(o, free)
		return append(acts, b.Supply(o, func(id int64) int64 { return b.price(o, id) }, advkit.Supply())...), 0
	}
	return acts, 0
}
