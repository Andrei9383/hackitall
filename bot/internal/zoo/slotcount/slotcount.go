// Package slotcount is a zoo caricature of the auction accountant. Before each round it counts the stores
// still to come against the free slots of the houses that still need stores (its own included). While
// there are more stores than slots it can skip this one: it bids only a token amount, late. Once skipping
// could leave it short, it snipes at a share of the store's value. With spare stores the tail of a
// SEQUENTIAL auction goes cheap, and this bot waits for it. Profit-maximizing price, sensible supply.
package slotcount

import (
	"encoding/json"

	"hackitall/bot/internal/core"
	"hackitall/bot/internal/zoo/kit"
)

// Params of slotcount.
type Params struct {
	LeadMs     int64   `json:"leadMs"`     // bids this long before the deadline
	CheapShare float64 `json:"cheapShare"` // token bid while stores are spare, share of the starting cash
	ValueShare float64 `json:"valueShare"` // when forced: bid up to this share of the store's value
	Reserve    float64 `json:"reserve"`    // cash kept per store for its first contracts, share of the starting cash
}

type bot struct {
	kit.Base
	p Params
}

func init() {
	core.Register("slotcount", func(raw json.RawMessage, seed int64) (core.Strategy, error) {
		p := Params{LeadMs: 700, CheapShare: 0.02, ValueShare: 0.5, Reserve: 0.08}
		if err := kit.Decode(raw, &p); err != nil {
			return nil, err
		}
		b := &bot{Base: kit.NewBase(seed)}
		p.ValueShare = b.Jitter(p.ValueShare, 0.2)
		p.LeadMs += int64(b.Rng.Intn(300))
		b.p = p
		return b, nil
	})
}

func (b *bot) Name() string { return "slotcount" }

func (b *bot) price(o *core.Obs, store int64) int64 { return kit.PStar(o, kit.UnitCost(o, store)) }

func (b *bot) Act(o *core.Obs) ([]core.Action, int64) {
	b.Observe(o)
	acts := b.Prices(o, func(m core.MyStore) int64 { return b.price(o, m.ID) })
	switch o.Phase {
	case core.Auction:
		a, wake := b.auction(o)
		return append(acts, a...), wake
	case core.Playing:
		return append(acts, b.Supply(o, func(id int64) int64 { return b.price(o, id) },
			kit.Supply{QtyFactor: 1.05, CancelStuck: true, Spread: true})...), 0
	}
	return acts, 0
}

// Forced reports whether skipping the open rounds could leave someone (maybe us) without a store for
// every free slot: stores after the open ones < free slots of every house, ours included.
func Forced(o *core.Obs) bool {
	max := kit.MaxStores(o)
	held := map[string]int{}
	for _, r := range o.Closed {
		if r.Winner != "" {
			held[r.Winner]++
		}
	}
	for _, r := range o.Open {
		if r.Leader != "" {
			held[r.Leader]++
		}
	}
	slots := 0
	for _, t := range o.Teams {
		if t.Class != "" && t.Name != o.Me {
			continue // classified houses take no store
		}
		if n := max - held[t.Name]; n > 0 {
			slots += n
		}
	}
	after := kit.RoundsLeft(o) - len(o.Open)
	return after < slots
}

func (b *bot) auction(o *core.Obs) ([]core.Action, int64) {
	reserve := int64(b.p.Reserve * float64(o.Set.StartingBalance))
	if a, wake, ok := b.Rescue(o, kit.PanicRounds(o), reserve); ok {
		return a, wake
	}
	if kit.Holding(o) >= kit.MaxStores(o) {
		return nil, 0
	}
	forced := Forced(o)
	var wake int64
	for _, r := range o.Open {
		if r.Leader == o.Me || o.NowMs >= r.EndsAtMs {
			continue
		}
		if at := r.EndsAtMs - b.p.LeadMs; o.NowMs < at {
			wake = kit.Wake(wake, at)
			continue
		}
		cap := int64(b.p.CheapShare * float64(o.Set.StartingBalance))
		amt := r.HighBid + 1
		if forced {
			cap = int64(b.p.ValueShare * kit.Value(o, r.StoreID))
			amt = cap
		}
		if sp := perSlot(o, reserve); cap > sp {
			cap, amt = sp, sp
		}
		if amt <= r.HighBid || r.HighBid+1 > cap {
			continue
		}
		ready, next := b.BidReady(o)
		if !ready {
			wake = kit.Wake(wake, next)
			continue
		}
		if a, ok := b.Bid(o, r, amt); ok {
			return []core.Action{a}, wake
		}
	}
	return nil, wake
}

// perSlot is the cash it can spend on one store when it splits what it can spend across its free slots.
func perSlot(o *core.Obs, reserve int64) int64 {
	free := int64(kit.MaxStores(o) - kit.Holding(o))
	if free < 1 {
		free = 1
	}
	return kit.Spendable(o, reserve) / free
}
