// Package sniper is a zoo caricature: it bids once per round, a few hundred milliseconds before the
// deadline, a value-based amount nobody can answer. Profit-maximizing price, sensible supply.
package sniper

import (
	"encoding/json"

	"hackitall/bot/internal/core"
	"hackitall/bot/internal/zoo/kit"
)

// Params of the sniper.
type Params struct {
	Alpha    float64 `json:"alpha"`    // bid = alpha × the store's estimated game profit
	MaxShare float64 `json:"maxShare"` // … and at most this share of the starting cash
	LeadMs   int64   `json:"leadMs"`   // bid this long before the deadline
	Reserve  float64 `json:"reserve"`  // cash kept per store for its first contracts, share of the starting cash
}

type bot struct {
	kit.Base
	p      Params
	sniped map[int64]bool
}

func init() {
	core.Register("sniper", func(raw json.RawMessage, seed int64) (core.Strategy, error) {
		p := Params{Alpha: 0.6, MaxShare: 0.5, LeadMs: 450, Reserve: 0.08}
		if err := kit.Decode(raw, &p); err != nil {
			return nil, err
		}
		b := &bot{Base: kit.NewBase(seed), sniped: map[int64]bool{}}
		p.Alpha = b.Jitter(p.Alpha, 0.15)
		p.LeadMs = int64(b.Jitter(float64(p.LeadMs), 0.3))
		b.p = p
		return b, nil
	})
}

func (b *bot) Name() string { return "sniper" }

func (b *bot) price(o *core.Obs) int64 { return kit.PStar(o, kit.AvgListed(o)) - 2 }

func (b *bot) Act(o *core.Obs) ([]core.Action, int64) {
	b.Observe(o)
	for _, r := range o.Results { // a refused snipe (cooldown) may be retried while the round is open
		if r.Action.Kind == core.Bid && r.Code == "RATE_LIMITED" {
			delete(b.sniped, r.Action.Round)
		}
	}
	acts := b.Prices(o, func(core.MyStore) int64 { return b.price(o) })
	switch o.Phase {
	case core.Auction:
		a, wake := b.auction(o)
		return append(acts, a...), wake
	case core.Playing:
		return append(acts, b.Supply(o, func(int64) int64 { return b.price(o) },
			kit.Supply{QtyFactor: 1.1, Premium: 1, CancelStuck: true, Spread: true})...), 0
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
	reserve := kit.Reserve(o, b.p.Reserve)
	var wake int64
	for _, r := range o.Open {
		if r.Leader == o.Me || b.sniped[r.ID] || o.NowMs >= r.EndsAtMs {
			continue
		}
		amt := int64(b.p.Alpha * kit.Value(o, r.StoreID))
		if m := int64(b.p.MaxShare * float64(o.Set.StartingBalance)); amt > m {
			amt = m
		}
		if sp := kit.Spendable(o, reserve); amt > sp {
			amt = sp
		}
		if amt <= r.HighBid {
			continue
		}
		at := r.EndsAtMs - b.p.LeadMs
		if o.NowMs < at {
			wake = kit.Wake(wake, at)
			continue
		}
		ready, next := b.BidReady(o)
		if !ready {
			wake = kit.Wake(wake, next)
			continue
		}
		if a, ok := b.Bid(o, r, amt); ok {
			b.sniped[r.ID] = true
			return []core.Action{a}, kit.Wake(wake, o.NowMs+o.Set.BidCooldownMs+50)
		}
	}
	return nil, wake
}
