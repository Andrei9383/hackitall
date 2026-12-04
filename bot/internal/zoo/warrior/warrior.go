// Package warrior is an adversarial zoo bot, the permanent price war that does not go broke: every tick each
// store asks max(unit cost × Floor, inferred zone average × (1 − Undercut)). Below the zone's sales-weighted
// average its own price term is positive, so it climbs to the rating cap and takes the zone's customers,
// while every neighbour priced at the average or above loses rating; it never sells below cost, so unlike
// kamikaze it lasts the whole game.
//
// The zone average is inferred from its own rating change like vanilla-gemini-v2 does: when a store did not
// run out (fulfillment term known: (1 − target) × reward) and its rating is off the limits, the rest of the
// change is 0.05 × (avg − p) / avg, so avg = p / (1 − Δprice / 0.05). Smoothed over ticks; before the first
// reading the reference is the monopoly price. With fewer than two sellers in its zones there is no price term
// and no reading: the last estimate stays.
//
// Otherwise a competent house: the brain (advkit, vanilla-opus-v2 by default) plays the whole game, supply
// included (its demand calibration follows the extra sales at the lower price); only its prices are replaced
// (pricekit), the unit cost is that of the brain's contracts (kit.UnitCost).
package warrior

import (
	"encoding/json"
	"math"

	"hackitall/bot/internal/core"
	"hackitall/bot/internal/zoo/advkit"
	"hackitall/bot/internal/zoo/kit"
	"hackitall/bot/internal/zoo/pricekit"
)

// Params of warrior.
type Params struct {
	advkit.Common
	Undercut float64 `json:"undercut"` // price = inferred zone average × (1 − undercut) …
	Floor    float64 `json:"floor"`    // … never below unit cost × floor
	Smooth   float64 `json:"smooth"`   // weight of a new reading in the zone-average estimate
}

type est struct {
	prevRating float64
	prevOK     bool
	avg        float64 // smoothed zone average; 0 = no reading yet
}

type bot struct {
	advkit.Marks
	p     Params
	brain core.Strategy
	px    *pricekit.Override
	st    map[int64]*est
	seen  int64
}

func init() {
	core.Register("warrior", func(raw json.RawMessage, seed int64) (core.Strategy, error) {
		p := Params{Common: advkit.DefCommon(), Undercut: 0.12, Floor: 1.02, Smooth: 0.35}
		if err := advkit.Decode(raw, &p); err != nil {
			return nil, err
		}
		return &bot{Marks: advkit.NewMarks(), p: p, brain: advkit.NewBrain(p.Common, seed), px: pricekit.New(),
			st: map[int64]*est{}, seen: -1}, nil
	})
}

func (b *bot) Name() string { return "warrior" }

func (b *bot) est(id int64) *est {
	e := b.st[id]
	if e == nil {
		e = &est{}
		b.st[id] = e
	}
	return e
}

// infer reads each store's rating change once per tick.
func (b *bot) infer(o *core.Obs) {
	if o.Phase != core.Playing || o.Why != core.WhyTick || o.Tick == b.seen {
		return
	}
	b.seen = o.Tick
	lo, hi := core.DefMinRating+1e-3, core.DefMaxRating-1e-3
	full := core.FulfillmentDelta(1, 1, core.DefFulfillmentTarget, core.DefFulfillReward, core.DefStockoutPenalty)
	for _, m := range o.Mine {
		e := b.est(m.ID)
		if e.prevOK && o.Tick > 1 && m.Price > 0 && m.Stock > 0 && e.prevRating > lo && e.prevRating < hi &&
			m.Rating > lo && m.Rating < hi {
			d := m.Rating - e.prevRating - full
			if math.Abs(d) > 1e-6 {
				if den := 1 - d/core.DefRatingDeltaScale; den > 0.3 && den < 3 {
					avg := float64(m.Price) / den
					avg = math.Max(float64(kit.Cheapest(o).Price), math.Min(kit.Reservation(o), avg))
					if e.avg == 0 {
						e.avg = avg
					} else {
						e.avg = (1-b.p.Smooth)*e.avg + b.p.Smooth*avg
					}
					b.C["readings"]++
				}
			}
		}
		e.prevRating, e.prevOK = m.Rating, true
	}
}

// price of a store: the undercut of its zone-average estimate, never below cost × Floor.
func (b *bot) price(o *core.Obs, id int64) int64 {
	cost := kit.UnitCost(o, id)
	ref := float64(advkit.PStar(o, cost))
	if e := b.est(id); e.avg > 0 {
		ref = e.avg
	}
	p := int64(math.Round(ref * (1 - b.p.Undercut)))
	if f := int64(math.Ceil(cost * b.p.Floor)); p < f {
		p = f
	}
	return p
}

func (b *bot) Act(o *core.Obs) ([]core.Action, int64) {
	b.px.Observe(o)
	acts, wake := b.brain.Act(b.px.View(o))
	acts = b.px.Absorb(acts)
	if o.Phase != core.Playing || len(o.Suppliers) == 0 {
		return append(acts, b.px.Send(o, b.px.Brain)...), wake
	}
	b.infer(o)
	b.NoteNeighbours(o, advkit.MyIDs(o))
	if o.Why == core.WhyTick && len(o.Mine) > 0 {
		b.C["price"] = float64(b.price(o, o.Mine[0].ID))
	}
	return append(acts, b.px.Send(o, func(m core.MyStore) (int64, bool) { return b.price(o, m.ID), true })...), wake
}
