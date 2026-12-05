// Package baiter is an adversarial zoo bot (card #95, from the sabotage audit's scratch diff): a plain store
// owner whose only supply is one small contract per tick on the cheapest drill that still shows free room,
// at listed + Prem (default 7), for Share (15 %) of that drill's visible free capacity (3 to MaxQ units),
// lasting 2 ticks. The engine activates a drill's queue highest offer first, whole quantities only: the bait
// goes in before everyone, so a rival that sized its contract to (almost) the free capacity it saw, at a lower
// offer, no longer fits and waits in the queue. A bot that answers a missed activation by raising its offer
// at that drill (spice's learned premium) pays more on every later contract there; with Prem above that bot's
// highest premium the raise never wins.
//
// Auction: a flat bid of Bid (30 %) of the starting cash on any open round until it holds MaxStores stores.
// Prices: the profit-maximizing price for a unit cost of the cheapest listed price + Prem.
package baiter

import (
	"encoding/json"
	"math"

	"hackitall/bot/internal/core"
	"hackitall/bot/internal/zoo/kit"
)

// Params of baiter.
type Params struct {
	Prem  int64   `json:"prem"`  // offered price = listed + Prem
	Share float64 `json:"share"` // share of the drill's visible free capacity taken by the bait
	Bid   float64 `json:"bid"`   // flat auction bid, share of the starting cash
	MaxQ  int     `json:"maxQ"`  // largest bait, units
}

// Defaults are the values of the scratch zoo bot the sabotage audit measured.
func Defaults() Params { return Params{Prem: 7, Share: 0.15, Bid: 0.3, MaxQ: 80} }

type bot struct {
	kit.Base
	p    Params
	last int64 // the tick of the last bait
}

const baitTag = "bait"

func init() {
	core.Register("baiter", func(raw json.RawMessage, seed int64) (core.Strategy, error) {
		p := Defaults()
		if err := kit.Decode(raw, &p); err != nil {
			return nil, err
		}
		return &bot{Base: kit.NewBase(seed), p: p, last: -1}, nil
	})
}

func (b *bot) Name() string { return "baiter" }

// bait: once per tick, one contract on the cheapest drill with at least 10 units of visible free capacity.
func (b *bot) bait(o *core.Obs) []core.Action {
	if o.Tick == b.last || len(o.Mine) == 0 {
		return nil
	}
	b.last = o.Tick
	var best *core.Supplier
	for i := range o.Suppliers {
		s := &o.Suppliers[i]
		if s.Capacity-s.Used < 10 {
			continue
		}
		if best == nil || s.Price < best.Price {
			best = s
		}
	}
	if best == nil {
		return nil
	}
	q := int(math.Ceil(b.p.Share * float64(best.Capacity-best.Used)))
	if q > b.p.MaxQ {
		q = b.p.MaxQ
	}
	if q < 3 {
		q = 3
	}
	price := best.Price + b.p.Prem
	if int64(q)*price*2 >= o.Balance-1000 {
		return nil
	}
	return []core.Action{{Kind: core.Sign, Supplier: best.ID, Store: o.Mine[0].ID, Qty: q, Price: price, Dur: 2, Tag: baitTag}}
}

func (b *bot) Act(o *core.Obs) ([]core.Action, int64) {
	b.Observe(o)
	acts := b.Prices(o, func(core.MyStore) int64 { return kit.PStar(o, float64(kit.Cheapest(o).Price+b.p.Prem)) })
	if o.Phase == core.Playing {
		acts = append(acts, b.bait(o)...)
	}
	if o.Phase != core.Auction || kit.Holding(o) >= kit.MaxStores(o) {
		return acts, 0
	}
	amt := int64(b.p.Bid * float64(o.Set.StartingBalance))
	if amt > o.Balance {
		amt = o.Balance
	}
	for _, r := range o.Open {
		if r.Leader == o.Me || r.HighBid >= amt || o.NowMs >= r.EndsAtMs {
			continue
		}
		ready, next := b.BidReady(o)
		if !ready {
			return acts, next
		}
		if a, ok := b.Bid(o, r, amt); ok {
			return append(acts, a), 0
		}
	}
	return acts, 0
}
