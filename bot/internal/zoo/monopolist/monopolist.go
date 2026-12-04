// Package monopolist is a zoo caricature of the "find a zone to yourself" reading of the rules: customers
// split by rating among the owned stores of a zone, so a store alone in its zones gets every customer
// whatever its rating, and the price-comparison term is zero with fewer than two sellers. It values a
// store by population per known store in its zones (it trusts the partial zone lists it has seen so far)
// and snipes hard for the lonely, populous ones; anything else only cheaply. Price (R + c) / 2.
package monopolist

import (
	"encoding/json"
	"math"

	"hackitall/bot/internal/core"
	"hackitall/bot/internal/zoo/kit"
)

// Params of the monopolist.
type Params struct {
	Pick       float64 `json:"pick"`       // wants a store whose customers per store are this multiple of the average
	LeadMs     int64   `json:"leadMs"`     // bids this long before the deadline
	ValueShare float64 `json:"valueShare"` // bids up to this share of a wanted store's value
	CheapShare float64 `json:"cheapShare"` // other stores: only up to this share of the starting cash
	Reserve    float64 `json:"reserve"`    // cash kept per store for its first contracts, share of the starting cash
	TailRounds int     `json:"tailRounds"` // with a slot still free and this few rounds left: a value bid on any store
}

type bot struct {
	kit.Base
	p Params
}

func init() {
	core.Register("monopolist", func(raw json.RawMessage, seed int64) (core.Strategy, error) {
		p := Params{Pick: 1.3, LeadMs: 700, ValueShare: 0.6, CheapShare: 0.05, Reserve: 0.08, TailRounds: 8}
		if err := kit.Decode(raw, &p); err != nil {
			return nil, err
		}
		b := &bot{Base: kit.NewBase(seed)}
		p.ValueShare = b.Jitter(p.ValueShare, 0.15)
		p.LeadMs += int64(b.Rng.Intn(300))
		b.p = p
		return b, nil
	})
}

func (b *bot) Name() string { return "monopolist" }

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

// Lonely is the customers a store would get if the stores known so far in its zones were all the rivals
// (0 when its zones are unknown).
func Lonely(o *core.Obs, storeID int64) float64 {
	c := 0.0
	for _, z := range o.Zones {
		in := false
		for _, id := range z.Stores {
			if id == storeID {
				in = true
			}
		}
		if !in {
			for _, s := range o.Stores {
				if s.ID == storeID && s.ZonesKnown {
					for _, zid := range s.Zones {
						in = in || zid == z.ID
					}
				}
			}
		}
		if in {
			c += float64(z.Population) / math.Max(1, float64(len(z.Stores)))
		}
	}
	return c
}

func (b *bot) auction(o *core.Obs) ([]core.Action, int64) {
	reserve := int64(b.p.Reserve * float64(o.Set.StartingBalance))
	if a, wake, ok := b.Rescue(o, kit.PanicRounds(o), reserve); ok {
		return a, wake
	}
	if kit.Holding(o) >= kit.MaxStores(o) {
		return nil, 0
	}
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
		if lone := Lonely(o, r.StoreID); lone >= b.p.Pick*kit.AvgCustomers(o) {
			cap = int64(b.p.ValueShare * kit.Value(o, r.StoreID) * lone / math.Max(1, kit.Customers(o, r.StoreID)))
			amt = cap
		} else if kit.RoundsLeft(o) <= b.p.TailRounds {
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
