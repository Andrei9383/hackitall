// Package advkit is the "competent house" shared by the adversarial zoo bots (unpriced, kamikaze, blitz,
// pebble, cornerer): a late value bid in the auction, the profit-maximizing price, rolling supply. Each
// adversary replaces one of these with its nasty behaviour, so what it does to its neighbours is that
// behaviour and not general incompetence.
//
// It also records, for the league telemetry, which houses own a store sharing a zone with the stores the
// adversary attacks from (Report keys "nbr:<team>" = 1), so a measurement can split a victim's results by
// "was next to the adversary" without knowing the map.
package advkit

import (
	"encoding/json"
	"math"

	"hackitall/bot/internal/core"
	"hackitall/bot/internal/zoo/kit"
)

// Auction parameters of the competent house (embedded in each adversary's Params).
type Auction struct {
	Alpha    float64 `json:"alpha"`    // bid up to alpha × the store's estimated game profit
	MaxShare float64 `json:"maxShare"` // … and at most this share of the starting cash per store
	LeadMs   int64   `json:"leadMs"`   // first bid this long before the deadline (raises again if outbid)
	Reserve  float64 `json:"reserve"`  // cash kept per store for its first contracts, share of the starting cash
}

// DefAuction: a sniper-like bidder that comes back when outbid.
func DefAuction() Auction { return Auction{Alpha: 0.6, MaxShare: 0.4, LeadMs: 1500, Reserve: 0.1} }

// House is the competent base. Embed it and call Observe first in every Act.
type House struct {
	kit.Base
	A      Auction
	C      map[string]float64 // counters for Report
	nbrs   map[string]float64
	nbrsAt int64
}

// NewHouse builds the base with a private random source.
func NewHouse(seed int64, a Auction) House {
	h := House{Base: kit.NewBase(seed), A: a, C: map[string]float64{}, nbrs: map[string]float64{}, nbrsAt: -1}
	h.A.Alpha = h.Jitter(h.A.Alpha, 0.1)
	h.A.LeadMs = int64(h.Jitter(float64(h.A.LeadMs), 0.3))
	return h
}

// Decode reads params; nil/empty = defaults.
func Decode(raw json.RawMessage, p any) error { return kit.Decode(raw, p) }

// Bids is the late value auction: one bid of the store's value when the deadline nears, again whenever
// outbid while that value is still above the high bid; never more than MaxStores; rescue against DNQ.
func (h *House) Bids(o *core.Obs) ([]core.Action, int64) {
	reserve := kit.Reserve(o, h.A.Reserve)
	if acts, wake, ok := h.Rescue(o, kit.PanicRounds(o), reserve); ok {
		return acts, wake
	}
	if kit.Holding(o) >= kit.MaxStores(o) {
		return nil, 0
	}
	var wake int64
	for _, r := range o.Open {
		if r.Leader == o.Me || o.NowMs >= r.EndsAtMs {
			continue
		}
		amt := int64(h.A.Alpha * kit.Value(o, r.StoreID))
		if m := int64(h.A.MaxShare * float64(o.Set.StartingBalance)); amt > m {
			amt = m
		}
		if sp := kit.Spendable(o, reserve); amt > sp {
			amt = sp
		}
		if amt <= r.HighBid {
			continue
		}
		if at := r.EndsAtMs - h.A.LeadMs; o.NowMs < at {
			wake = kit.Wake(wake, at)
			continue
		}
		ready, next := h.BidReady(o)
		if !ready {
			wake = kit.Wake(wake, next)
			continue
		}
		if a, ok := h.Bid(o, r, amt); ok {
			cd := o.Set.BidCooldownMs
			if cd <= 0 {
				cd = 500
			}
			return []core.Action{a}, kit.Wake(wake, o.NowMs+cd+50)
		}
	}
	return nil, wake
}

// Price is the competent price of a store: (reservation + unit cost) / 2, never below cost + 1.
func Price(o *core.Obs, store int64) int64 {
	c := kit.UnitCost(o, store)
	p := kit.PStar(o, c)
	if min := int64(math.Ceil(c)) + 1; p < min {
		p = min
	}
	return p
}

// Supply is the competent supply policy: a bit more than the expected sales, listed + 1.
func Supply() kit.Supply { return kit.Supply{QtyFactor: 1.2, Premium: 1, CancelStuck: true, Spread: true} }

// Only returns a copy of o whose Mine keeps the stores keep says yes to (for kit helpers that loop over Mine).
func Only(o *core.Obs, keep func(m core.MyStore) bool) *core.Obs {
	c := *o
	c.Mine = nil
	for _, m := range o.Mine {
		if keep(m) {
			c.Mine = append(c.Mine, m)
		}
	}
	return &c
}

// NoteNeighbours records the owners of every store sharing a zone with one of stores (once per tick).
func (h *House) NoteNeighbours(o *core.Obs, stores []int64) {
	if o.Phase != core.Playing || o.Tick < 1 || h.nbrsAt == o.Tick {
		return
	}
	h.nbrsAt = o.Tick
	attack := map[int64]bool{}
	for _, id := range stores {
		attack[id] = true
	}
	owner := map[int64]string{}
	for _, s := range o.Stores {
		owner[s.ID] = s.Owner
	}
	for _, z := range o.Zones {
		hit := false
		for _, id := range z.Stores {
			hit = hit || attack[id]
		}
		if !hit {
			continue
		}
		for _, id := range z.Stores {
			if w := owner[id]; w != "" && w != o.Me {
				h.nbrs["nbr:"+w] = 1
			}
		}
	}
}

// Report: the counters and the neighbour marks.
func (h *House) Report() map[string]float64 {
	out := map[string]float64{}
	for k, v := range h.C {
		out[k] = v
	}
	for k, v := range h.nbrs {
		out[k] = v
	}
	return out
}

// MyIDs lists the ids of our stores.
func MyIDs(o *core.Obs) []int64 {
	var ids []int64
	for _, m := range o.Mine {
		ids = append(ids, m.ID)
	}
	return ids
}
