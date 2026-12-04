// Package pricekit lets an adversary built on a brain (advkit.NewBrain) replace the brain's selling prices,
// store by store and tick by tick, while the brain keeps believing that its own prices are in force.
//
// The brain sees View(o): the game with each store's server price replaced by the brain's own last price, so
// a brain that only sends a price when it differs from the server's (vanilla-opus-v2 does) keeps telling us
// what it wants. Absorb takes the brain's SetPrice actions out of its answer and remembers them; Send sends
// the adversary's final price for every store whose price must change. The adversary's price results carry
// Tag and should be hidden from the brain (advkit.Hide(o, pricekit.Tag)).
package pricekit

import "hackitall/bot/internal/core"

// Tag of the SetPrice actions Send creates.
const Tag = "px"

// Override remembers the brain's prices and the prices we sent.
type Override struct {
	want map[int64]int64 // store -> the brain's last price
	sent map[int64]int64 // store -> the last price we sent (accepted or still in flight)
}

// New is empty.
func New() *Override { return &Override{want: map[int64]int64{}, sent: map[int64]int64{}} }

// Observe forgets a price the server refused, so Send tries it again. Call it first in every Act.
func (v *Override) Observe(o *core.Obs) {
	for _, r := range o.Results {
		if r.Action.Kind == core.SetPrice && r.Action.Tag == Tag && !r.OK {
			delete(v.sent, r.Action.Store)
		}
	}
}

// View is o as the brain should see it: our stores carry the brain's own last price (-1 before its first
// one when the server holds a price of ours), and our price results are gone.
func (v *Override) View(o *core.Obs) *core.Obs {
	c := *o
	c.Mine = append([]core.MyStore(nil), o.Mine...)
	for i := range c.Mine {
		id := c.Mine[i].ID
		if p, ok := v.want[id]; ok {
			c.Mine[i].Price = p
		} else if _, ours := v.sent[id]; ours {
			c.Mine[i].Price = -1
		}
	}
	c.Results = nil
	for _, r := range o.Results {
		if r.Action.Tag != Tag {
			c.Results = append(c.Results, r)
		}
	}
	return &c
}

// Absorb records the brain's SetPrice actions and returns its other actions.
func (v *Override) Absorb(acts []core.Action) []core.Action {
	out := acts[:0:0]
	for _, a := range acts {
		if a.Kind == core.SetPrice {
			v.want[a.Store] = a.Price
			continue
		}
		out = append(out, a)
	}
	return out
}

// Want is the brain's last price for a store; ok = false before its first one.
func (v *Override) Want(id int64) (int64, bool) {
	p, ok := v.want[id]
	return p, ok
}

// Send returns a SetPrice for every store whose final price (ok = false: no price decided yet) differs from
// the one last sent, or from the server's when we never sent one. Prices are clamped to 1..1,000,000.
func (v *Override) Send(o *core.Obs, final func(m core.MyStore) (int64, bool)) []core.Action {
	var acts []core.Action
	for _, m := range o.Mine {
		p, ok := final(m)
		if !ok {
			continue
		}
		if p < 1 {
			p = 1
		}
		if p > 1_000_000 {
			p = 1_000_000
		}
		if last, sent := v.sent[m.ID]; (sent && last == p) || (!sent && m.Price == p) {
			continue
		}
		v.sent[m.ID] = p
		acts = append(acts, core.Action{Kind: core.SetPrice, Store: m.ID, Price: p, Tag: Tag})
	}
	return acts
}

// Brain is the brain's own price (for final when the adversary does not override a store).
func (v *Override) Brain(m core.MyStore) (int64, bool) { return v.Want(m.ID) }
