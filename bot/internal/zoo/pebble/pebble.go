// Package pebble is an adversarial zoo bot: besides its normal supply, every tick it signs tiny contracts
// (1 unit, 2 ticks) at listed + 5 on the cheapest drills. A drill's queue activates highest offer first and
// only whole quantities: the pebble activates before everyone, takes one unit of the free capacity, and a
// rival that ordered exactly the capacity it saw free (at a lower offer) no longer fits and waits in the
// queue, losing deliveries (endTick is fixed at signing). Each pebble costs (listed + 5) × 2 for one unit.
//
// Otherwise a competent house (advkit): late value bids, profit-maximizing price, rolling supply.
package pebble

import (
	"encoding/json"
	"sort"

	"hackitall/bot/internal/core"
	"hackitall/bot/internal/zoo/advkit"
)

// Params of pebble.
type Params struct {
	advkit.Auction
	Drills  int     `json:"drills"`  // pebble this many of the cheapest drills every tick
	Qty     int     `json:"qty"`     // units per pebble
	Premium int64   `json:"premium"` // offered price = listed + premium
	Dur     int     `json:"dur"`     // duration of a pebble (2 = the shortest that ever activates)
	Budget  float64 `json:"budget"`  // never spend on pebbles more than this share of the starting cash
	Keep    float64 `json:"keep"`    // stop pebbling below this share of the starting cash
	MaxSign int     `json:"maxSign"` // stop after this many pebbles (the server allows 5,000 contracts per team)
}

type bot struct {
	advkit.House
	p     Params
	spent int64
	n     int
	seen  int64
	stop  bool
}

func init() {
	core.Register("pebble", func(raw json.RawMessage, seed int64) (core.Strategy, error) {
		p := Params{Auction: advkit.DefAuction(), Drills: 3, Qty: 1, Premium: 5, Dur: 2, Budget: 0.8, Keep: 0.1, MaxSign: 3500}
		if err := advkit.Decode(raw, &p); err != nil {
			return nil, err
		}
		return &bot{House: advkit.NewHouse(seed, p.Auction), p: p, seen: -1}, nil
	})
}

func (b *bot) Name() string { return "pebble" }

func (b *bot) observe(o *core.Obs) {
	for _, r := range o.Results {
		if r.Action.Kind != core.Sign || r.Action.Tag != "pebble" {
			continue
		}
		if r.OK {
			b.C["pebbles"]++
		} else {
			b.C["pebbleRefused"]++
			b.spent -= r.Action.Price * int64(r.Action.Qty) * int64(r.Action.Dur)
			if r.Code == "CONTRACT_LIMIT" {
				b.stop = true
			}
		}
	}
}

// pebbles: once per tick, one tiny contract on each of the cheapest drills.
func (b *bot) pebbles(o *core.Obs) []core.Action {
	if b.stop || o.Tick == b.seen || len(o.Mine) == 0 || b.MaxDur(o) == 0 || b.n >= b.p.MaxSign {
		return nil
	}
	dur := b.p.Dur
	if md := b.MaxDur(o); dur > md {
		dur = md
	}
	if t := int64(o.Set.PlayingTicks); t > 0 && o.Tick+int64(dur) > t {
		return nil // would not deliver before the end
	}
	b.seen = o.Tick
	sups := append([]core.Supplier(nil), o.Suppliers...)
	sort.SliceStable(sups, func(i, j int) bool { return sups[i].Price < sups[j].Price })
	start := o.Set.StartingBalance
	var acts []core.Action
	bal := o.Balance
	for i := 0; i < len(sups) && i < b.p.Drills; i++ {
		sp := sups[i]
		cost := (sp.Price + b.p.Premium) * int64(b.p.Qty) * int64(dur)
		if b.spent+cost > int64(b.p.Budget*float64(start)) || bal-cost < int64(b.p.Keep*float64(start)) {
			break
		}
		b.spent += cost
		bal -= cost
		b.n++
		store := o.Mine[(int(o.Tick)+i)%len(o.Mine)].ID
		acts = append(acts, core.Action{Kind: core.Sign, Supplier: sp.ID, Store: store, Qty: b.p.Qty,
			Price: sp.Price + b.p.Premium, Dur: dur, Tag: "pebble"})
	}
	return acts
}

func (b *bot) Act(o *core.Obs) ([]core.Action, int64) {
	b.Observe(o)
	b.observe(o)
	if len(o.Suppliers) == 0 {
		return nil, 0
	}
	acts := b.Prices(o, func(m core.MyStore) int64 { return advkit.Price(o, m.ID) })
	switch o.Phase {
	case core.Auction:
		a, wake := b.Bids(o)
		return append(acts, a...), wake
	case core.Playing:
		b.NoteNeighbours(o, advkit.MyIDs(o))
		acts = append(acts, b.Supply(o, func(id int64) int64 { return advkit.Price(o, id) }, advkit.Supply())...)
		return append(acts, b.pebbles(o)...), 0
	}
	return acts, 0
}
