// Package kamikaze is an adversarial zoo bot: it sells as much volume as its cash allows at a price of 1–3,
// on purpose, all game. Like an unpriced store it drags the zone's sales-weighted average price towards
// zero, so every neighbour's price term (avg − p)/avg is hugely negative (−0.15 … −0.40 rating per tick).
// It loses money on every unit (bought at ~20, sold at 2): it spreads its cash over the game (Horizon) so
// that the bombing lasts.
//
// The auction is the brain's (advkit, vanilla-opus-v2 by default); in PLAYING it runs its own prices and
// a paced rolling supply (advkit.House).
package kamikaze

import (
	"encoding/json"
	"math"

	"hackitall/bot/internal/core"
	"hackitall/bot/internal/zoo/advkit"
	"hackitall/bot/internal/zoo/kit"
)

// Params of kamikaze.
type Params struct {
	advkit.Common
	Price   int64   `json:"price"`   // selling price; 0 = a random 1..3 per copy
	Horizon float64 `json:"horizon"` // spread the cash over this share of the remaining game (0 = spend it all at once)
	Stock   float64 `json:"stock"`   // order at most this multiple of the expected sales at that price
}

type bot struct {
	*advkit.House
	advkit.Marks
	p     Params
	brain core.Strategy
}

func init() {
	core.Register("kamikaze", func(raw json.RawMessage, seed int64) (core.Strategy, error) {
		p := Params{Common: advkit.DefCommon(), Horizon: 1, Stock: 1.0}
		if err := advkit.Decode(raw, &p); err != nil {
			return nil, err
		}
		b := &bot{House: advkit.NewHouse(seed, p.Auction), Marks: advkit.NewMarks(), brain: advkit.NewBrain(p.Common, seed)}
		if p.Price <= 0 {
			p.Price = 1 + b.Rng.Int63n(3)
		}
		b.p = p
		b.C["price"] = float64(p.Price)
		return b, nil
	})
}

func (b *bot) Name() string { return "kamikaze" }

// qtyFactor scales the orders so that the cash lasts the horizon: per tick it buys at most
// balance / ticks-left units' worth at the cheapest listed price + 1.
func (b *bot) qtyFactor(o *core.Obs) float64 {
	if b.p.Horizon <= 0 {
		return b.p.Stock
	}
	left := b.p.Horizon * float64(int64(kit.Ticks(o, 50))-o.Tick)
	if left < 1 {
		left = 1
	}
	units := float64(o.Balance) / left / float64(kit.Cheapest(o).Price+1)
	sales := 0
	for _, m := range o.Mine {
		sales += kit.ExpectedSales(o, m.ID, b.p.Price)
	}
	if sales <= 0 {
		return b.p.Stock
	}
	return math.Min(b.p.Stock, units/float64(sales))
}

func (b *bot) Act(o *core.Obs) ([]core.Action, int64) {
	b.Observe(o)
	if len(o.Suppliers) == 0 {
		return nil, 0
	}
	acts := b.Prices(o, func(core.MyStore) int64 { return b.p.Price })
	switch o.Phase {
	case core.Auction:
		a, wake := b.brain.Act(o)
		return append(acts, advkit.Drop(a, func(a core.Action) bool { return a.Kind == core.SetPrice })...), wake
	case core.Playing:
		b.NoteNeighbours(o, advkit.MyIDs(o))
		s := advkit.Supply()
		s.QtyFactor = b.qtyFactor(o)
		return append(acts, b.Supply(o, func(int64) int64 { return b.p.Price }, s)...), 0
	}
	return acts, 0
}
