// Package cornerer is an adversarial zoo bot: at tick 0 and whenever its contracts run out it buys the
// WHOLE free capacity of the cheapest drills at listed + 2..4 (above the usual listed + 1, so it activates
// first), with the longest contracts its cash allows, far beyond its own demand. What its shelves cannot
// hold is destroyed; the point is that nobody else gets the cheap supply and must queue or buy dearer.
//
// Otherwise a competent house (advkit): late value bids, profit-maximizing price, and normal supply when
// it cannot afford to corner.
package cornerer

import (
	"encoding/json"
	"sort"

	"hackitall/bot/internal/core"
	"hackitall/bot/internal/zoo/advkit"
)

// Params of cornerer.
type Params struct {
	advkit.Auction
	Drills  int     `json:"drills"`  // corner up to this many of the cheapest drills
	Premium int64   `json:"premium"` // offered price = listed + premium; 0 = a random 2..4 per copy
	Keep    float64 `json:"keep"`    // cash never spent on cornering, share of the starting cash
}

type bot struct {
	advkit.House
	p   Params
	end int64 // tick the current corner contracts end (0 = none)
}

func init() {
	core.Register("cornerer", func(raw json.RawMessage, seed int64) (core.Strategy, error) {
		p := Params{Auction: advkit.DefAuction(), Drills: 2, Keep: 0.05}
		if err := advkit.Decode(raw, &p); err != nil {
			return nil, err
		}
		b := &bot{House: advkit.NewHouse(seed, p.Auction)}
		if p.Premium <= 0 {
			p.Premium = 2 + b.Rng.Int63n(3)
		}
		b.p = p
		return b, nil
	})
}

func (b *bot) Name() string { return "cornerer" }

type grab struct {
	sp  core.Supplier
	qty int
}

// corner signs, for each of the cheapest drills, its free capacity (counting our own contracts that end
// now as free), split over our stores, all with one duration: the longest the cash allows.
func (b *bot) corner(o *core.Obs) []core.Action {
	maxDur := b.MaxDur(o)
	if maxDur < 2 || len(o.Mine) == 0 || (b.end > 0 && o.Tick+1 < b.end) {
		return nil
	}
	if t := int64(o.Set.PlayingTicks); t > 0 && o.Tick+int64(maxDur) > t {
		maxDur = int(t - o.Tick)
	}
	if maxDur < 2 {
		return nil
	}
	sups := append([]core.Supplier(nil), o.Suppliers...)
	sort.SliceStable(sups, func(i, j int) bool { return sups[i].Price < sups[j].Price })
	var gs []grab
	for _, sp := range sups {
		if len(gs) >= b.p.Drills {
			break
		}
		free := sp.Capacity - sp.Used
		for _, c := range o.Contracts {
			if c.SupplierID == sp.ID && c.Status == core.Active && c.EndTick <= o.Tick+1 {
				free += c.Qty
			}
		}
		if free > 0 {
			gs = append(gs, grab{sp, free})
		}
	}
	budget := o.Balance - int64(b.p.Keep*float64(o.Set.StartingBalance))
	perTick := func() int64 {
		s := int64(0)
		for _, g := range gs {
			s += (g.sp.Price + b.p.Premium) * int64(g.qty)
		}
		return s
	}
	for len(gs) > 1 && perTick()*2 > budget { // drop the dearest drills until two ticks are affordable
		gs = gs[:len(gs)-1]
	}
	if len(gs) == 0 || budget <= 0 {
		return nil
	}
	if perTick()*2 > budget { // even one drill for two ticks is too dear: take what we can
		gs[0].qty = int(budget / (2 * (gs[0].sp.Price + b.p.Premium)))
		if gs[0].qty < 1 {
			return nil
		}
	}
	dur := int(budget / perTick())
	if dur > maxDur {
		dur = maxDur
	}
	var acts []core.Action
	units := 0
	for _, g := range gs {
		left := g.qty
		for i, m := range o.Mine {
			q := left / (len(o.Mine) - i)
			if q < 1 {
				continue
			}
			left -= q
			units += q
			acts = append(acts, core.Action{Kind: core.Sign, Supplier: g.sp.ID, Store: m.ID, Qty: q,
				Price: g.sp.Price + b.p.Premium, Dur: dur, Tag: "corner"})
		}
	}
	if len(acts) > 0 {
		b.end = o.Tick + int64(dur)
		b.C["corners"]++
		b.C["cornerUnitTicks"] += float64(units * dur)
	}
	return acts
}

func (b *bot) Act(o *core.Obs) ([]core.Action, int64) {
	b.Observe(o)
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
		if c := b.corner(o); len(c) > 0 {
			return append(acts, c...), 0
		}
		if b.MaxDur(o) == 0 {
			return append(acts, b.Probe(o)...), 0
		}
		return append(acts, b.Supply(o, func(id int64) int64 { return advkit.Price(o, id) }, advkit.Supply())...), 0
	}
	return acts, 0
}
