// Package blitz is an adversarial zoo bot, the rating-lock blitz: from the first selling tick it prices far
// below cost (about half the cheapest drill's price) with full shelves for a while (~30 ticks in a 500-tick
// game). The zone's average price is weighted by units sold, so that volume pins its own rating at the cap
// and pushes the neighbours' down; customers split by rating, so it then owns most of the zone. Then it
// harvests: it climbs its price as long as its rating holds and steps back when the rating starts to fall,
// which settles near the zone average it now dominates.
//
// Otherwise a competent house (advkit): late value bids, rolling supply.
package blitz

import (
	"encoding/json"
	"math"

	"hackitall/bot/internal/core"
	"hackitall/bot/internal/zoo/advkit"
	"hackitall/bot/internal/zoo/kit"
)

// Params of blitz.
type Params struct {
	advkit.Auction
	BlitzShare float64 `json:"blitzShare"` // blitz for this share of the game…
	BlitzMin   int     `json:"blitzMin"`   // … and at least this many ticks
	BlitzPrice float64 `json:"blitzPrice"` // blitz price = this × the cheapest listed price
	Stock      float64 `json:"stock"`      // order this multiple of the expected sales during the blitz
	Keep       float64 `json:"keep"`       // cash kept for the harvest, share of the starting cash
	Start      float64 `json:"start"`      // first harvest price = this × the average listed price
	Step       float64 `json:"step"`       // harvest price step, share of the price
}

type bot struct {
	advkit.House
	p     Params
	price map[int64]int64   // harvest price per store
	prevR map[int64]float64 // rating at the previous tick
	seen  int64             // last tick the controller ran
}

func init() {
	core.Register("blitz", func(raw json.RawMessage, seed int64) (core.Strategy, error) {
		p := Params{Auction: advkit.DefAuction(), BlitzShare: 0.06, BlitzMin: 3, BlitzPrice: 0.5, Stock: 1.3,
			Keep: 0.15, Start: 1.5, Step: 0.04}
		if err := advkit.Decode(raw, &p); err != nil {
			return nil, err
		}
		return &bot{House: advkit.NewHouse(seed, p.Auction), p: p, price: map[int64]int64{},
			prevR: map[int64]float64{}, seen: -1}, nil
	})
}

func (b *bot) Name() string { return "blitz" }

func (b *bot) blitzEnd(o *core.Obs) int64 {
	n := int64(math.Round(b.p.BlitzShare * float64(kit.Ticks(o, 50))))
	if n < int64(b.p.BlitzMin) {
		n = int64(b.p.BlitzMin)
	}
	return n
}

func (b *bot) blitzing(o *core.Obs) bool { return o.Phase != core.Playing || o.Tick < b.blitzEnd(o) }

func (b *bot) blitzPrice(o *core.Obs) int64 {
	p := int64(math.Round(b.p.BlitzPrice * float64(kit.Cheapest(o).Price)))
	if p < 1 {
		p = 1
	}
	return p
}

// harvest moves each store's price once per tick: up while its rating holds, down when it falls.
func (b *bot) harvest(o *core.Obs) {
	if o.Why != core.WhyTick || o.Tick == b.seen {
		return
	}
	b.seen = o.Tick
	maxR := core.DefMaxRating
	for _, m := range o.Mine {
		p, ok := b.price[m.ID]
		if !ok {
			p = int64(math.Round(b.p.Start * kit.AvgListed(o)))
			b.C["blitzEndRating"] += m.Rating / float64(len(o.Mine))
		} else {
			step := int64(math.Max(1, math.Round(b.p.Step*float64(p))))
			switch prev := b.prevR[m.ID]; {
			case m.Rating < prev-1e-9 && m.Stock > 0:
				p -= step
			case m.Rating >= maxR-0.01 || m.Rating > prev+1e-9:
				p += step
			}
		}
		if lo := int64(math.Ceil(kit.UnitCost(o, m.ID))); p < lo {
			p = lo
		}
		if hi := int64(kit.Reservation(o)) - 1; p > hi {
			p = hi
		}
		b.price[m.ID], b.prevR[m.ID] = p, m.Rating
		b.C["harvestPrice"] = float64(p)
	}
}

func (b *bot) want(o *core.Obs, id int64) int64 {
	if b.blitzing(o) {
		return b.blitzPrice(o)
	}
	if p, ok := b.price[id]; ok {
		return p
	}
	return advkit.Price(o, id)
}

func (b *bot) Act(o *core.Obs) ([]core.Action, int64) {
	b.Observe(o)
	if len(o.Suppliers) == 0 {
		return nil, 0
	}
	if o.Phase == core.Playing && !b.blitzing(o) {
		b.harvest(o)
	}
	acts := b.Prices(o, func(m core.MyStore) int64 { return b.want(o, m.ID) })
	switch o.Phase {
	case core.Auction:
		a, wake := b.Bids(o)
		return append(acts, a...), wake
	case core.Playing:
		b.NoteNeighbours(o, advkit.MyIDs(o))
		s := advkit.Supply()
		if b.blitzing(o) {
			b.C["blitzTicks"] = float64(b.blitzEnd(o))
			s.QtyFactor, s.Premium = b.p.Stock, 2
			s.Keep = int64(b.p.Keep * float64(o.Set.StartingBalance))
			s.MaxDur = int(b.blitzEnd(o) - o.Tick) // renew at the switch, sized for the harvest
			if s.MaxDur < 2 {
				s.MaxDur = 2
			}
		}
		return append(acts, b.Supply(o, func(id int64) int64 { return b.want(o, id) }, s)...), 0
	}
	return acts, 0
}
