// Package pairzone is a zoo caricature of the same-zone pair: it buys its first store with a late snipe,
// then goes hard for a second store sharing a zone with the first. Two of its own stores in one zone
// double its share of that zone's customers, and when they are the only sellers there it sets the zone's
// average price itself. Both stores at (R + c) / 2.
package pairzone

import (
	"encoding/json"

	"hackitall/bot/internal/core"
	"hackitall/bot/internal/zoo/kit"
)

// Params of pairzone.
type Params struct {
	LeadMs     int64   `json:"leadMs"`     // bids this long before the deadline
	FirstShare float64 `json:"firstShare"` // first store: up to this share of its value
	PairShare  float64 `json:"pairShare"`  // a store sharing a zone with ours: up to this share of the cash it can spend
	CheapShare float64 `json:"cheapShare"` // any other second store: up to this share of the starting cash
	Reserve    float64 `json:"reserve"`    // cash kept per store for its first contracts, share of the starting cash
	TailRounds int     `json:"tailRounds"` // with a slot still free and this few rounds left: a value bid on any store
}

type bot struct {
	kit.Base
	p Params
}

func init() {
	core.Register("pairzone", func(raw json.RawMessage, seed int64) (core.Strategy, error) {
		p := Params{LeadMs: 700, FirstShare: 0.35, PairShare: 0.8, CheapShare: 0.03, Reserve: 0.08, TailRounds: 8}
		if err := kit.Decode(raw, &p); err != nil {
			return nil, err
		}
		b := &bot{Base: kit.NewBase(seed)}
		p.FirstShare = b.Jitter(p.FirstShare, 0.2)
		p.LeadMs += int64(b.Rng.Intn(300))
		b.p = p
		return b, nil
	})
}

func (b *bot) Name() string { return "pairzone" }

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

func zonesOf(o *core.Obs, storeID int64) map[int64]bool {
	zs := map[int64]bool{}
	for _, s := range o.Stores {
		if s.ID == storeID && s.ZonesKnown {
			for _, z := range s.Zones {
				zs[z] = true
			}
		}
	}
	for _, z := range o.Zones {
		for _, id := range z.Stores {
			if id == storeID {
				zs[z.ID] = true
			}
		}
	}
	return zs
}

// SharesZone reports whether a store shares a zone with a store we own or lead.
func SharesZone(o *core.Obs, storeID int64) bool {
	var ours []int64
	for _, r := range o.Closed {
		if r.Winner == o.Me {
			ours = append(ours, r.StoreID)
		}
	}
	for _, r := range o.Open {
		if r.Leader == o.Me && r.StoreID != storeID {
			ours = append(ours, r.StoreID)
		}
	}
	want := zonesOf(o, storeID)
	for _, id := range ours {
		for z := range zonesOf(o, id) {
			if want[z] {
				return true
			}
		}
	}
	return false
}

func (b *bot) auction(o *core.Obs) ([]core.Action, int64) {
	reserve := int64(b.p.Reserve * float64(o.Set.StartingBalance))
	if a, wake, ok := b.Rescue(o, kit.PanicRounds(o), reserve); ok {
		return a, wake
	}
	if kit.Holding(o) >= kit.MaxStores(o) {
		return nil, 0
	}
	first := kit.Holding(o) == 0
	for _, r := range o.Closed {
		first = first && r.Winner != o.Me // a win already closed, maybe not in Mine yet
	}
	tail := kit.RoundsLeft(o) <= b.p.TailRounds // a slot still free near the end: any store, for value
	var wake int64
	for _, r := range o.Open {
		if r.Leader == o.Me || o.NowMs >= r.EndsAtMs {
			continue
		}
		if at := r.EndsAtMs - b.p.LeadMs; o.NowMs < at {
			wake = kit.Wake(wake, at)
			continue
		}
		sp := kit.Spendable(o, reserve)
		var cap, amt int64
		switch {
		case !first && SharesZone(o, r.StoreID):
			cap = int64(b.p.PairShare * float64(sp))
			amt = cap
		case first || tail:
			cap = int64(b.p.FirstShare * kit.Value(o, r.StoreID))
			if ps := perSlot(o, reserve); cap > ps {
				cap = ps
			}
			amt = cap
		default:
			cap = int64(b.p.CheapShare * float64(o.Set.StartingBalance))
			amt = r.HighBid + 1
		}
		if cap > sp {
			cap = sp
		}
		if amt > cap {
			amt = cap
		}
		if amt <= r.HighBid {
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
