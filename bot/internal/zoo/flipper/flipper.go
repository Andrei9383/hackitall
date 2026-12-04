// Package flipper is a zoo caricature: an English-auction bidder. As soon as it is outbid it raises by a
// small increment, up to a value-based cap per store. Prices a bit above half the reservation price.
package flipper

import (
	"encoding/json"
	"math"

	"hackitall/bot/internal/core"
	"hackitall/bot/internal/zoo/kit"
)

// Params of the flipper.
type Params struct {
	Alpha      float64 `json:"alpha"`      // cap per store = alpha × the store's estimated game profit
	MaxShare   float64 `json:"maxShare"`   // … and at most this share of the starting cash
	Opening    float64 `json:"opening"`    // first bid = this share of the cap
	Step       float64 `json:"step"`       // raise = this share of the current high bid …
	MinStep    int64   `json:"minStep"`    // … and at least this
	Reserve    float64 `json:"reserve"`    // cash kept per store for its first contracts, share of the starting cash
	PriceShare float64 `json:"priceShare"` // price = this × reservation price
}

type bot struct {
	kit.Base
	p Params
}

func init() {
	core.Register("flipper", func(raw json.RawMessage, seed int64) (core.Strategy, error) {
		p := Params{Alpha: 0.5, MaxShare: 0.45, Opening: 0.2, Step: 0.04, MinStep: 250, Reserve: 0.08, PriceShare: 0.55}
		if err := kit.Decode(raw, &p); err != nil {
			return nil, err
		}
		b := &bot{Base: kit.NewBase(seed)}
		p.Alpha = b.Jitter(p.Alpha, 0.2)
		p.Step = b.Jitter(p.Step, 0.3)
		b.p = p
		return b, nil
	})
}

func (b *bot) Name() string { return "flipper" }

func (b *bot) price(o *core.Obs) int64 {
	return int64(math.Round(b.p.PriceShare * kit.Reservation(o)))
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
			kit.Supply{QtyFactor: 1.1, CancelStuck: true, Spread: true})...), 0
	}
	return acts, 0
}

func (b *bot) auction(o *core.Obs) ([]core.Action, int64) {
	if acts, wake, ok := b.Rescue(o, kit.PanicRounds(o), kit.Reserve(o, b.p.Reserve)); ok {
		return acts, wake
	}
	if kit.Holding(o) >= kit.MaxStores(o) {
		return nil, 0
	}
	ready, wake := b.BidReady(o)
	if !ready {
		return nil, wake
	}
	reserve := kit.Reserve(o, b.p.Reserve)
	// The round where the next raise leaves the most room under the cap.
	var best core.Round
	var bestAmt, bestRoom int64 = 0, -1
	for _, r := range o.Open {
		if r.Leader == o.Me {
			continue
		}
		cap := int64(b.p.Alpha * kit.Value(o, r.StoreID))
		if m := int64(b.p.MaxShare * float64(o.Set.StartingBalance)); cap > m {
			cap = m
		}
		if sp := kit.Spendable(o, reserve); cap > sp {
			cap = sp
		}
		amt := int64(b.p.Opening * float64(cap))
		if r.HighBid > 0 {
			step := int64(b.p.Step * float64(r.HighBid))
			if step < b.p.MinStep {
				step = b.p.MinStep
			}
			amt = r.HighBid + step
		}
		if amt <= r.HighBid {
			amt = r.HighBid + 1
		}
		if amt > cap {
			continue
		}
		if room := cap - amt; room > bestRoom {
			best, bestAmt, bestRoom = r, amt, room
		}
	}
	if bestRoom < 0 {
		return nil, 0
	}
	if a, ok := b.Bid(o, best, bestAmt); ok {
		return []core.Action{a}, o.NowMs + o.Set.BidCooldownMs + 50
	}
	return nil, 0
}
