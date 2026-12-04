// Package advkit is the "competent house" under the adversarial zoo bots (unpriced, kamikaze, blitz,
// pebble, cornerer). Each adversary is a brain that plays the game well plus one nasty behaviour, so what
// it does to its neighbours is that behaviour and not general incompetence.
//
// The brain (NewBrain) is a strong zoo strategy fetched by name from the registry, vanilla-opus-v2 by
// default: no import, so an adversary still depends only on core. The adversary shows it the game without
// its own extra contracts (Hide) and edits the actions it returns. If the named strategy is not linked into
// the binary, the brain is this package's simple House: late value bids, a price that follows the rating
// (Pricer), rolling supply from kit.
//
// Marks records, for the league telemetry, which houses own a store sharing a zone with the stores the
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

// Common parameters of every adversary (embedded in its Params).
type Common struct {
	Base string `json:"base"` // the brain: a registered strategy; "" = the simple House
	Auction
}

// DefCommon: vanilla-opus-v2 as the brain.
func DefCommon() Common { return Common{Base: "vanilla-opus-v2", Auction: DefAuction()} }

// House is the simple competent house: the brain when the named one is missing, and the bidder and supply
// of an adversary that plays its own game in PLAYING (kamikaze).
type House struct {
	kit.Base
	A  Auction
	Pr Pricer
}

// NewHouse builds the house with a private random source.
func NewHouse(seed int64, a Auction) *House {
	h := &House{Base: kit.NewBase(seed), A: a, Pr: NewPricer(0.03)}
	h.A.Alpha = h.Jitter(h.A.Alpha, 0.1)
	h.A.LeadMs = int64(h.Jitter(float64(h.A.LeadMs), 0.3))
	return h
}

// Name of the simple house.
func (h *House) Name() string { return "advkit-house" }

// Act plays the whole game.
func (h *House) Act(o *core.Obs) ([]core.Action, int64) {
	h.Observe(o)
	if len(o.Suppliers) == 0 {
		return nil, 0
	}
	h.UpdatePrices(o)
	acts := h.Prices(o, func(m core.MyStore) int64 { return h.Price(o, m.ID) })
	switch o.Phase {
	case core.Auction:
		a, wake := h.Bids(o)
		return append(acts, a...), wake
	case core.Playing:
		return append(acts, h.Supply(o, func(id int64) int64 { return h.Price(o, id) }, Supply())...), 0
	}
	return acts, 0
}

// NewBrain returns the named strategy from the registry, else the simple House.
func NewBrain(c Common, seed int64) core.Strategy {
	if c.Base != "" {
		if s, err := core.New(c.Base, nil, seed+7919); err == nil {
			return s
		}
	}
	return NewHouse(seed+7919, c.Auction)
}

// Hide returns a copy of o without the contracts and results of actions tagged with one of tags: the game
// as the brain should see it (it did not sign the adversary's extra contracts).
func Hide(o *core.Obs, tags ...string) *core.Obs {
	hidden := func(t string) bool {
		for _, x := range tags {
			if t == x {
				return true
			}
		}
		return false
	}
	c := *o
	c.Contracts, c.Results = nil, nil
	for _, k := range o.Contracts {
		if !hidden(k.Tag) {
			c.Contracts = append(c.Contracts, k)
		}
	}
	for _, r := range o.Results {
		if !hidden(r.Action.Tag) {
			c.Results = append(c.Results, r)
		}
	}
	return &c
}

// Drop removes the actions drop says yes to.
func Drop(acts []core.Action, drop func(core.Action) bool) []core.Action {
	out := acts[:0:0]
	for _, a := range acts {
		if !drop(a) {
			out = append(out, a)
		}
	}
	return out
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

// PStar is the monopoly price for a unit cost: (reservation + cost) / 2, never below cost + 1.
func PStar(o *core.Obs, cost float64) int64 {
	p := kit.PStar(o, cost)
	if min := int64(math.Ceil(cost)) + 1; p < min {
		p = min
	}
	return p
}

// Pricer moves each store's price once per tick, by Step × price: up while the store's rating holds at
// the cap or rises, down when it falls with stock left (then the price term is negative: the price is
// above the zone's sales-weighted average). It settles near the zone average, between cost + 1 and the
// monopoly price.
type Pricer struct {
	Step  float64
	price map[int64]int64
	prevR map[int64]float64
	seen  int64
}

// NewPricer with a step (share of the price).
func NewPricer(step float64) Pricer {
	return Pricer{Step: step, price: map[int64]int64{}, prevR: map[int64]float64{}, seen: -1}
}

// Update runs the controller on a new tick. cost gives a store's unit cost; start its first price
// (nil = the monopoly price).
func (pr *Pricer) Update(o *core.Obs, cost func(id int64) float64, start func(id int64) int64) {
	if o.Phase != core.Playing || o.Why != core.WhyTick || o.Tick == pr.seen {
		return
	}
	pr.seen = o.Tick
	for _, m := range o.Mine {
		c := cost(m.ID)
		lo, hi := int64(math.Ceil(c))+1, PStar(o, c)
		p, ok := pr.price[m.ID]
		switch prev := pr.prevR[m.ID]; {
		case !ok && start != nil:
			p = start(m.ID)
		case !ok:
			p = hi
		case m.Rating < prev-1e-9 && m.Stock > 0:
			p -= int64(math.Max(1, math.Round(pr.Step*float64(p))))
		case m.Rating >= core.DefMaxRating-0.01 || m.Rating > prev+1e-9:
			p += int64(math.Max(1, math.Round(pr.Step*float64(p))))
		}
		if p > hi {
			p = hi
		}
		if p < lo {
			p = lo
		}
		pr.price[m.ID], pr.prevR[m.ID] = p, m.Rating
	}
}

// Get is the controller's price for a store, ok = false before its first update.
func (pr *Pricer) Get(id int64) (int64, bool) {
	p, ok := pr.price[id]
	return p, ok
}

// Price is the competent price of a store: the Pricer's, else (before the first tick) the monopoly price.
func (h *House) Price(o *core.Obs, id int64) int64 {
	if p, ok := h.Pr.Get(id); ok {
		return p
	}
	return PStar(o, kit.UnitCost(o, id))
}

// UpdatePrices runs the House's Pricer with the unit cost of o's contracts.
func (h *House) UpdatePrices(o *core.Obs) {
	h.Pr.Update(o, func(id int64) float64 { return kit.UnitCost(o, id) }, nil)
}

// Supply is the competent supply policy: a bit more than the expected sales, listed + 1, contracts of at
// most 8 ticks (in a long game the duration cap is large: one contract at the cap would lock all the cash
// into the first store's shelf).
func Supply() kit.Supply {
	return kit.Supply{QtyFactor: 1.2, Premium: 1, CancelStuck: false, Spread: true, MaxDur: 8}
}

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

// Marks are the adversary's counters and neighbour marks for Report.
type Marks struct {
	C      map[string]float64
	nbrs   map[string]float64
	nbrsAt int64
}

// NewMarks is empty.
func NewMarks() Marks { return Marks{C: map[string]float64{}, nbrs: map[string]float64{}, nbrsAt: -1} }

// NoteNeighbours records the owners of every store sharing a zone with one of stores (once per tick).
func (h *Marks) NoteNeighbours(o *core.Obs, stores []int64) {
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
func (h *Marks) Report() map[string]float64 {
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
