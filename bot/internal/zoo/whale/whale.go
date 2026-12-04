// Package whale is a zoo caricature: it wants the best stores (two-zone, big population) and jumps
// straight to a bid of most of its cash on them, early. Decent profit-maximizing pricing, sensible supply.
package whale

import (
	"encoding/json"
	"math"
	"sort"

	"hackitall/bot/internal/core"
	"hackitall/bot/internal/zoo/kit"
)

// Params of the whale.
type Params struct {
	CashShare  float64 `json:"cashShare"`  // share of the starting cash it is ready to spend on stores in total
	TopShare   float64 `json:"topShare"`   // only stores in this top share by customers are worth it
	Reserve    float64 `json:"reserve"`    // cash kept per store for its first contracts, share of the starting cash
	PriceShade float64 `json:"priceShade"` // price = profit-maximizing price × this
}

type bot struct {
	kit.Base
	p     Params
	bidOn map[int64]bool
}

func init() {
	core.Register("whale", func(raw json.RawMessage, seed int64) (core.Strategy, error) {
		p := Params{CashShare: 0.85, TopShare: 0.4, Reserve: 0.08, PriceShade: 0.97}
		if err := kit.Decode(raw, &p); err != nil {
			return nil, err
		}
		b := &bot{Base: kit.NewBase(seed), bidOn: map[int64]bool{}}
		p.CashShare = b.Jitter(p.CashShare, 0.08)
		p.TopShare = b.Jitter(p.TopShare, 0.25)
		b.p = p
		return b, nil
	})
}

func (b *bot) Name() string { return "whale" }

func (b *bot) price(o *core.Obs) int64 {
	return int64(math.Round(b.p.PriceShade * float64(kit.PStar(o, kit.AvgListed(o)))))
}

func (b *bot) Act(o *core.Obs) ([]core.Action, int64) {
	b.Observe(o)
	acts := b.Prices(o, func(core.MyStore) int64 { return b.price(o) })
	switch o.Phase {
	case core.Auction:
		a, wake := b.auction(o)
		return append(acts, a...), wake
	case core.Playing:
		return append(acts, b.Supply(o, func(int64) int64 { return b.price(o) },
			kit.Supply{QtyFactor: 1.15, Premium: 1, CancelStuck: true, Spread: true})...), 0
	}
	return acts, 0
}

// threshold: customers of the store at the TopShare quantile among stores whose zones are known.
func (b *bot) threshold(o *core.Obs) float64 {
	var c []float64
	for _, s := range o.Stores {
		if s.ZonesKnown {
			c = append(c, kit.Customers(o, s.ID))
		}
	}
	if len(c) < 4 {
		return kit.AvgCustomers(o)
	}
	sort.Sort(sort.Reverse(sort.Float64Slice(c)))
	i := int(b.p.TopShare * float64(len(c)))
	if i >= len(c) {
		i = len(c) - 1
	}
	return c[i]
}

func (b *bot) auction(o *core.Obs) ([]core.Action, int64) {
	if acts, wake, ok := b.Rescue(o, kit.PanicRounds(o), kit.Reserve(o, b.p.Reserve)); ok {
		return acts, wake
	}
	slots := kit.MaxStores(o) - kit.Holding(o)
	if slots <= 0 {
		return nil, 0
	}
	ready, wake := b.BidReady(o)
	if !ready {
		return nil, wake
	}
	desperate := len(o.Mine) == 0 && kit.RoundsLeft(o) <= 2*kit.MaxStores(o)
	thr := b.threshold(o)
	reserve := kit.Reserve(o, b.p.Reserve)
	for _, r := range o.Open {
		if r.Leader == o.Me || b.bidOn[r.ID] {
			continue
		}
		good := kit.Customers(o, r.StoreID) >= thr || kit.ZoneCount(o, r.StoreID) >= 2
		if !good && !desperate {
			continue
		}
		// Most of its cash, split over the stores it still wants: one big jump, no haggling.
		cap := int64(b.p.CashShare*float64(o.Set.StartingBalance)) / int64(kit.MaxStores(o))
		if sp := kit.Spendable(o, reserve); cap > sp {
			cap = sp
		}
		if cap <= r.HighBid {
			continue
		}
		if a, ok := b.Bid(o, r, cap); ok {
			b.bidOn[r.ID] = true
			return []core.Action{a}, o.NowMs + o.Set.BidCooldownMs + 50
		}
	}
	return nil, 0
}
