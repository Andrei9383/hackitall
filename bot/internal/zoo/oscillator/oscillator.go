// Package oscillator is an adversarial zoo bot against zone-average estimators: on alternate selling ticks
// its stores ask the shield price (at or above the reservation price nobody buys: the store sells nothing
// and its rating freezes) and then a price Cut below what the brain would charge. A neighbour that infers
// the zone's sales-weighted average price from its own rating change sees the average jump every tick: on
// shield ticks the oscillator is not in the average at all (and a zone left with one seller has no price
// term), on cut ticks it pulls the average down with a burst of cheap units.
//
// The cut price never goes below the unit cost of its contracts × Floor (kit.UnitCost): 30 % under a brain
// that already prices near cost would sell at a loss, and an oscillator that goes broke stops oscillating.
//
// Otherwise a competent house: the brain (advkit, vanilla-opus-v2 by default) plays the whole game,
// supply included; only its prices are replaced (pricekit).
package oscillator

import (
	"encoding/json"
	"math"

	"hackitall/bot/internal/core"
	"hackitall/bot/internal/zoo/advkit"
	"hackitall/bot/internal/zoo/kit"
	"hackitall/bot/internal/zoo/pricekit"
)

// Params of oscillator.
type Params struct {
	advkit.Common
	Cut    float64 `json:"cut"`    // on cut ticks the price is the brain's × (1 − cut)
	Shield int64   `json:"shield"` // the shield price; 0 = 1,000,000 (above any reservation price)
	Floor  float64 `json:"floor"`  // the cut price is at least the unit cost × floor (0 = no floor)
}

type bot struct {
	advkit.Marks
	p     Params
	brain core.Strategy
	px    *pricekit.Override
	seen  int64
}

func init() {
	core.Register("oscillator", func(raw json.RawMessage, seed int64) (core.Strategy, error) {
		p := Params{Common: advkit.DefCommon(), Cut: 0.3, Floor: 1.02}
		if err := advkit.Decode(raw, &p); err != nil {
			return nil, err
		}
		if p.Shield <= 0 {
			p.Shield = 1_000_000
		}
		return &bot{Marks: advkit.NewMarks(), p: p, brain: advkit.NewBrain(p.Common, seed), px: pricekit.New(), seen: -1}, nil
	})
}

func (b *bot) Name() string { return "oscillator" }

// shield: the price set now applies to selling tick o.Tick + 1; even selling ticks are shielded.
func (b *bot) shield(o *core.Obs) bool { return (o.Tick+1)%2 == 0 }

func (b *bot) Act(o *core.Obs) ([]core.Action, int64) {
	b.px.Observe(o)
	acts, wake := b.brain.Act(b.px.View(o))
	acts = b.px.Absorb(acts)
	if o.Phase != core.Playing {
		return append(acts, b.px.Send(o, b.px.Brain)...), wake
	}
	sh := b.shield(o)
	if o.Why == core.WhyTick && o.Tick != b.seen {
		b.seen = o.Tick
		if sh {
			b.C["shieldTicks"]++
		} else {
			b.C["cutTicks"]++
		}
	}
	b.NoteNeighbours(o, advkit.MyIDs(o))
	return append(acts, b.px.Send(o, func(m core.MyStore) (int64, bool) {
		if sh {
			return b.p.Shield, true
		}
		w, ok := b.px.Brain(m)
		if !ok {
			return 0, false
		}
		p := int64(math.Round(float64(w) * (1 - b.p.Cut)))
		if f := int64(math.Ceil(b.p.Floor * kit.UnitCost(o, m.ID))); p < f && w > f {
			p = f
		}
		return p, true
	})...), wake
}
