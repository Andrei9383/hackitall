// Package unpriced is an adversarial zoo bot for the most realistic accident on competition day: a rival
// whose bot never sets a price on one of its stores. The engine sells an unpriced store's stock for free
// (price 0). Free units count in the zone's sales-weighted average price, so every neighbour's price term
// (avg − p)/avg goes far below zero and their ratings collapse, while the free store climbs to the cap.
//
// Otherwise a competent house: the brain (advkit, vanilla-opus-v2 by default) plays the whole game; only its
// prices for the first store it owns never leave the bot. Its supply keeps that store stocked as if it
// sold at the intended price, and the stock goes out for nothing.
package unpriced

import (
	"encoding/json"

	"hackitall/bot/internal/core"
	"hackitall/bot/internal/zoo/advkit"
)

// Params of unpriced.
type Params struct {
	advkit.Common
	All bool `json:"all"` // leave every store unpriced, not only the first one owned
}

type bot struct {
	advkit.Marks
	p     Params
	brain core.Strategy
	free  int64 // the store we never price (the first one we owned); 0 = none yet
}

func init() {
	core.Register("unpriced", func(raw json.RawMessage, seed int64) (core.Strategy, error) {
		p := Params{Common: advkit.DefCommon()}
		if err := advkit.Decode(raw, &p); err != nil {
			return nil, err
		}
		return &bot{Marks: advkit.NewMarks(), p: p, brain: advkit.NewBrain(p.Common, seed)}, nil
	})
}

func (b *bot) Name() string { return "unpriced" }

func (b *bot) isFree(id int64) bool { return b.p.All || id == b.free }

func (b *bot) Act(o *core.Obs) ([]core.Action, int64) {
	if b.free == 0 && len(o.Mine) > 0 {
		b.free = o.Mine[0].ID
		b.C["freeStore"] = float64(b.free)
	}
	acts, wake := b.brain.Act(o)
	acts = advkit.Drop(acts, func(a core.Action) bool {
		if a.Kind == core.SetPrice && b.isFree(a.Store) {
			b.C["pricesDropped"]++
			return true
		}
		return false
	})
	if o.Phase == core.Playing {
		var free []int64
		for _, m := range o.Mine {
			if b.isFree(m.ID) {
				free = append(free, m.ID)
			}
		}
		b.NoteNeighbours(o, free)
	}
	return acts, wake
}
