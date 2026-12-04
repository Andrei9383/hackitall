// Package blitz is an adversarial zoo bot, the rating-lock blitz: from the first selling tick it prices far
// below cost (about half the cheapest drill's price) with full shelves for a while (~30 ticks in a 500-tick
// game, less if its cash runs out). The zone's average price is weighted by units sold, so that volume
// lifts its own rating towards the cap and pushes the neighbours' down; customers split by rating. Then it
// harvests: its price climbs as long as its rating holds and steps back when the rating starts to fall
// (advkit.Pricer), which settles near the zone average, at most the monopoly price.
//
// The auction, and supply after the blitz, are the brain's (advkit, vanilla-opus-v2 by default); during
// the blitz it runs its own short rolling contracts (advkit.House), hidden from the brain.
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
	advkit.Common
	BlitzShare float64 `json:"blitzShare"` // blitz for this share of the game…
	BlitzMin   int     `json:"blitzMin"`   // … and at least this many ticks
	BlitzPrice float64 `json:"blitzPrice"` // blitz price = this × the cheapest listed price
	BlitzDur   int     `json:"blitzDur"`   // longest contract during the blitz (the cash comes back sooner)
	Stock      float64 `json:"stock"`      // order this multiple of the expected sales during the blitz
	Keep       float64 `json:"keep"`       // cash kept for the harvest, share of the starting cash
	Start      float64 `json:"start"`      // first harvest price = this × the average listed price
	Step       float64 `json:"step"`       // harvest price step, share of the price
}

type bot struct {
	*advkit.House
	advkit.Marks
	p     Params
	brain core.Strategy
	over  bool // the blitz is over
}

const tag = "blitz"

func init() {
	core.Register("blitz", func(raw json.RawMessage, seed int64) (core.Strategy, error) {
		p := Params{Common: advkit.DefCommon(), BlitzShare: 0.06, BlitzMin: 3, BlitzPrice: 0.5, BlitzDur: 3,
			Stock: 1.3, Keep: 0.15, Start: 1.5, Step: 0.04}
		if err := advkit.Decode(raw, &p); err != nil {
			return nil, err
		}
		b := &bot{House: advkit.NewHouse(seed, p.Auction), Marks: advkit.NewMarks(), p: p, brain: advkit.NewBrain(p.Common, seed)}
		b.Pr = advkit.NewPricer(p.Step)
		return b, nil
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

// sales: the expected sales of our stores per tick at the blitz price.
func (b *bot) sales(o *core.Obs) int {
	n := 0
	for _, m := range o.Mine {
		n += kit.ExpectedSales(o, m.ID, b.blitzPrice(o))
	}
	return n
}

// budget is the cash above Keep.
func (b *bot) budget(o *core.Obs) int64 {
	return o.Balance - int64(b.p.Keep*float64(o.Set.StartingBalance))
}

// broke: the contracts run out next tick and the cash above Keep no longer buys a tenth of the expected
// sales for two ticks.
func (b *bot) broke(o *core.Obs) bool {
	for _, c := range o.Contracts {
		if c.EndTick > o.Tick+1 {
			return false
		}
	}
	return b.budget(o) < 2*int64(b.sales(o)/10)*(kit.Cheapest(o).Price+2)
}

// qtyFactor spreads the budget over the rest of the blitz: full shelves cost ~12 a unit more than they
// bring back, which a house's cash after the auction pays for only a few ticks.
func (b *bot) qtyFactor(o *core.Obs) float64 {
	left := b.blitzEnd(o) - o.Tick
	if left < 1 {
		left = 1
	}
	units := float64(b.budget(o)) / float64(left) / float64(kit.Cheapest(o).Price+2)
	if n := b.sales(o); n > 0 {
		return math.Max(0, math.Min(b.p.Stock, units/float64(n)))
	}
	return b.p.Stock
}

// blitzing until blitzEnd or until broke: the blitz loses money on every unit, and a blitz without stock
// only costs rating.
func (b *bot) blitzing(o *core.Obs) bool {
	if o.Phase != core.Playing {
		return true
	}
	if !b.over && o.Why == core.WhyTick && o.Tick > 0 && (o.Tick >= b.blitzEnd(o) || b.broke(o)) {
		b.over = true
		b.C["blitzTicks"] = float64(o.Tick)
		for _, m := range o.Mine {
			b.C["blitzEndRating"] += m.Rating / float64(len(o.Mine))
		}
	}
	return !b.over
}

func (b *bot) blitzPrice(o *core.Obs) int64 {
	p := int64(math.Round(b.p.BlitzPrice * float64(kit.Cheapest(o).Price)))
	if p < 1 {
		p = 1
	}
	return p
}

func (b *bot) Act(o *core.Obs) ([]core.Action, int64) {
	b.Observe(o)
	if len(o.Suppliers) == 0 {
		return nil, 0
	}
	noPrices := func(a core.Action) bool { return a.Kind == core.SetPrice }
	if b.blitzing(o) {
		acts := b.Prices(o, func(core.MyStore) int64 { return b.blitzPrice(o) })
		if o.Phase == core.Auction {
			a, wake := b.brain.Act(o)
			return append(acts, advkit.Drop(a, noPrices)...), wake
		}
		if o.Phase != core.Playing {
			return acts, 0
		}
		b.NoteNeighbours(o, advkit.MyIDs(o))
		s := advkit.Supply()
		s.QtyFactor, s.Premium = b.qtyFactor(o), 2
		if o.Why == core.WhyTick {
			b.C["blitzFillTicks"] += s.QtyFactor // / blitzTicks = the mean share of the expected sales ordered
		}
		s.Keep = int64(b.p.Keep * float64(o.Set.StartingBalance))
		s.MaxDur = int(b.blitzEnd(o) - o.Tick) // the last blitz contracts end at the switch
		if s.MaxDur > b.p.BlitzDur {
			s.MaxDur = b.p.BlitzDur
		}
		if s.MaxDur < 2 {
			s.MaxDur = 2
		}
		for _, a := range b.Supply(o, func(int64) int64 { return b.blitzPrice(o) }, s) {
			a.Tag = tag
			acts = append(acts, a)
		}
		return acts, 0
	}
	// Harvest: the brain supplies, the Pricer prices.
	b.Pr.Update(o, func(id int64) float64 { return kit.UnitCost(o, id) },
		func(int64) int64 { return int64(math.Round(b.p.Start * kit.AvgListed(o))) })
	if len(o.Mine) > 0 {
		if p, ok := b.Pr.Get(o.Mine[0].ID); ok {
			b.C["harvestPrice"] = float64(p)
		}
	}
	acts := b.Prices(o, func(m core.MyStore) int64 {
		if p, ok := b.Pr.Get(m.ID); ok {
			return p
		}
		return int64(math.Round(b.p.Start * kit.AvgListed(o)))
	})
	b.NoteNeighbours(o, advkit.MyIDs(o))
	a, wake := b.brain.Act(advkit.Hide(o, tag))
	return append(acts, advkit.Drop(a, noPrices)...), wake
}
