// Package idle is the do-nothing baseline: it takes two stores as cheaply as it can (the minimum bid on a
// round nobody has bid on, the DNQ rescue otherwise) and never buys stock. Its score is about the starting
// cash, so any room where one of our houses finishes below idle is a red flag: that house lost money
// by playing.
package idle

import (
	"encoding/json"
	"math"

	"hackitall/bot/internal/core"
	"hackitall/bot/internal/zoo/kit"
)

// Params of idle.
type Params struct {
	Reserve float64 `json:"reserve"` // cash the DNQ rescue keeps, share of the starting cash
}

type bot struct {
	kit.Base
	p Params
}

func init() {
	core.Register("idle", func(raw json.RawMessage, seed int64) (core.Strategy, error) {
		p := Params{Reserve: 0.5}
		if err := kit.Decode(raw, &p); err != nil {
			return nil, err
		}
		return &bot{Base: kit.NewBase(seed), p: p}, nil
	})
}

func (b *bot) Name() string { return "idle" }

func (b *bot) Act(o *core.Obs) ([]core.Action, int64) {
	b.Observe(o)
	// It never stocks, so the price only matters as a guard: at the reservation price nobody wants anything.
	acts := b.Prices(o, func(core.MyStore) int64 { return int64(math.Ceil(kit.Reservation(o))) })
	if o.Phase != core.Auction {
		return acts, 0
	}
	reserve := int64(b.p.Reserve * float64(o.Set.StartingBalance))
	if a, wake, ok := b.Rescue(o, kit.PanicRounds(o), reserve); ok {
		return append(acts, a...), wake
	}
	if kit.Holding(o) >= kit.MaxStores(o) {
		return acts, 0
	}
	for _, r := range o.Open {
		if r.HighBid > 0 || r.Leader != "" || o.NowMs >= r.EndsAtMs {
			continue
		}
		ready, next := b.BidReady(o)
		if !ready {
			return acts, next
		}
		if a, ok := b.Bid(o, r, 1); ok {
			return append(acts, a), 0
		}
	}
	return acts, 0
}
