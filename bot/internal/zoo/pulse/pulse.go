// Package pulse is an adversarial zoo bot, the funded dumper: on ONE of its stores (the first it owns) it
// sells at price 1 with full shelves for On ticks from tick Start, again every Period ticks if Period > 0,
// and only while its cash stays above Keep. Unlike kamikaze it does not go broke and unlike unpriced it
// stops: the realistic cases are a rival's pricing bug that lasts a while, or a deliberate rating blitz paid
// for by a healthy house. Its units at 1 drag the zone's sales-weighted average price towards zero, so its
// neighbours' price term (avg − p)/avg goes far below zero while its own store climbs to the rating cap.
//
// The rest of the time, and on its other store all the time, it is the brain (advkit, vanilla-opus-v2 by
// default), which also keeps supplying the dumping store; during a pulse its own short contracts (tag
// "pulse", hidden from the brain) fill that store's shelf for the demand at price 1.
package pulse

import (
	"encoding/json"

	"hackitall/bot/internal/core"
	"hackitall/bot/internal/zoo/advkit"
	"hackitall/bot/internal/zoo/kit"
	"hackitall/bot/internal/zoo/pricekit"
)

// Params of pulse.
type Params struct {
	advkit.Common
	Start  int64   `json:"start"`  // first selling tick at the dumping price
	On     int64   `json:"on"`     // selling ticks per pulse
	Period int64   `json:"period"` // a new pulse every this many ticks from Start; 0 = one pulse only
	Keep   float64 `json:"keep"`   // dump only while the cash is above this share of the starting cash
	Price  int64   `json:"price"`  // the dumping price
	Stock  float64 `json:"stock"`  // order this multiple of the expected sales at the dumping price
}

type bot struct {
	kit.Base
	advkit.Marks
	p     Params
	brain core.Strategy
	px    *pricekit.Override
	dump  int64 // the dumping store (the first one we owned); 0 = none yet
	seen  int64 // last tick counted
}

const tag = "pulse"

func init() {
	core.Register("pulse", func(raw json.RawMessage, seed int64) (core.Strategy, error) {
		p := Params{Common: advkit.DefCommon(), Start: 5, On: 25, Keep: 0.1, Price: 1, Stock: 1.3}
		if err := advkit.Decode(raw, &p); err != nil {
			return nil, err
		}
		if p.Price < 1 {
			p.Price = 1
		}
		return &bot{Base: kit.NewBase(seed), Marks: advkit.NewMarks(), p: p, brain: advkit.NewBrain(p.Common, seed),
			px: pricekit.New(), seen: -1}, nil
	})
}

func (b *bot) Name() string { return "pulse" }

// window reports whether selling tick k is in a pulse, and the first selling tick after that pulse.
func (b *bot) window(k int64) (bool, int64) {
	if k < b.p.Start || b.p.On <= 0 {
		return false, 0
	}
	if b.p.Period <= 0 {
		return k < b.p.Start+b.p.On, b.p.Start + b.p.On
	}
	from := b.p.Start + (k-b.p.Start)/b.p.Period*b.p.Period
	return k < from+b.p.On, from + b.p.On
}

func (b *bot) keep(o *core.Obs) int64 { return int64(b.p.Keep * float64(o.Set.StartingBalance)) }

// dumping: the price set now applies to the next selling tick (o.Tick + 1).
func (b *bot) dumping(o *core.Obs) (bool, int64) {
	if o.Phase != core.Playing || b.dump == 0 || o.Balance <= b.keep(o) {
		return false, 0
	}
	return b.window(o.Tick + 1)
}

// supply fills the dumping store's shelf with short contracts that end with the pulse.
func (b *bot) supply(o *core.Obs, end int64) []core.Action {
	view := advkit.Only(o, func(m core.MyStore) bool { return m.ID == b.dump })
	view.Contracts = nil
	for _, c := range o.Contracts {
		if c.Tag == tag {
			view.Contracts = append(view.Contracts, c)
		}
	}
	s := advkit.Supply()
	s.QtyFactor, s.Premium, s.Keep = b.p.Stock, 2, b.keep(o)
	s.MaxDur = int(end - 1 - o.Tick) // deliveries o.Tick+1 .. end-1: the last selling tick of the pulse
	if s.MaxDur < 2 {
		return nil
	}
	var acts []core.Action
	for _, a := range b.Supply(view, func(int64) int64 { return b.p.Price }, s) {
		a.Tag = tag
		acts = append(acts, a)
	}
	return acts
}

func (b *bot) Act(o *core.Obs) ([]core.Action, int64) {
	b.Observe(o)
	b.px.Observe(o)
	if b.dump == 0 && len(o.Mine) > 0 {
		b.dump = o.Mine[0].ID
		b.C["dumpStore"] = float64(b.dump)
	}
	acts, wake := b.brain.Act(b.px.View(advkit.Hide(o, tag)))
	acts = b.px.Absorb(acts)
	on, end := b.dumping(o)
	if on && o.Why == core.WhyTick && o.Tick != b.seen {
		b.seen = o.Tick
		b.C["pulseTicks"]++
	}
	acts = append(acts, b.px.Send(o, func(m core.MyStore) (int64, bool) {
		if on && m.ID == b.dump {
			return b.p.Price, true
		}
		return b.px.Brain(m)
	})...)
	if o.Phase == core.Playing && b.dump != 0 {
		b.NoteNeighbours(o, []int64{b.dump})
		if on && len(o.Suppliers) > 0 {
			acts = append(acts, b.supply(o, end)...)
		}
	}
	return acts, wake
}
