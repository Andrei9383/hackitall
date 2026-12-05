// Package rusher is a zoo rival built from a rumour (card #99): a team that "buys everything at first".
// Taken literally that cannot work (supply is far dearer than a house's cash, #93; price doubling only hurts
// the house that does it, #98), so this is the one reading that measurably hurt spice, built properly: it
// fills its store slots in the opening part of the auction instead of waiting for the late snipe.
//
// The rusher runs the whole auction itself (the brain's bids are dropped):
//   - while fewer than Window x the stores are sold, a store is worth rushing when its expected customers
//     are at least QMin x a typical store's (two-zone stores always qualify); after the window, QLate x;
//   - its ceiling is Share x the starting cash, scaled down for weaker stores (full at QFull x typical),
//     never more than the cash left after Reserve per store for the first contracts;
//   - it opens at Open x the ceiling as soon as the round opens, raises by Step x the high bid whenever it is
//     outbid, and in the last LastMs of the round goes straight to the ceiling;
//   - short of stores (free slots and at most Desperate x free slots rounds left): any store, ceiling = the
//     spendable cash split over the free slots.
//
// The whole PLAYING phase (prices, supply) is the brain's: Base, vanilla-gemini-v2 by default, the strongest
// zoo house.
package rusher

import (
	"encoding/json"
	"fmt"
	"math"

	"hackitall/bot/internal/core"
	"hackitall/bot/internal/zoo/advkit"
	"hackitall/bot/internal/zoo/kit"
	_ "hackitall/bot/internal/zoo/vanilla-gemini-v2" // the default brain
	_ "hackitall/bot/internal/zoo/vanilla-opus-v2"
)

// Params of the rusher.
type Params struct {
	Base      string  `json:"base"`      // the brain: a registered strategy that plays PLAYING (and bids after the window)
	Window    float64 `json:"window"`    // rush while sold rounds < Window x stores
	QMin      float64 `json:"qMin"`      // rush stores with expected customers >= QMin x a typical store's
	QLate     float64 `json:"qLate"`     // the same bar after the window
	Desperate float64 `json:"desperate"` // short of stores: rounds left <= Desperate x free slots
	QFull     float64 `json:"qFull"`     // the full ceiling from QFull x typical customers up
	Share     float64 `json:"share"`     // ceiling per store, share of the starting cash
	Open      float64 `json:"open"`      // first bid = Open x the ceiling
	Step      float64 `json:"step"`      // raise when outbid: high x (1 + Step)
	LastMs    int64   `json:"lastMs"`    // in the last LastMs of the round: the ceiling at once
	Reserve   float64 `json:"reserve"`   // cash kept per store for its first contracts, share of the starting cash
}

// Defaults: the rusher's own tuning (card #99; strong 20-house field with one rusher, finals40 + likely,
// T = 500, 192 games per point, 104 points in two stages): 2.13 M, rank 5.3 of 20, 1.20 x its brain's
// houses, stores won at a median 24 % of the auction. The strongest setting is also the most rush-like.
func Defaults() Params {
	return Params{Base: "vanilla-gemini-v2", Window: 0.6, QMin: 1.0, QLate: 0.5, Desperate: 3, QFull: 2.0,
		Share: 0.5, Open: 0.6, Step: 0.06, LastMs: 600, Reserve: 0.08}
}

type bot struct {
	kit.Base
	advkit.Marks
	p     Params
	brain core.Strategy
}

func init() {
	core.Register("rusher", func(raw json.RawMessage, seed int64) (core.Strategy, error) {
		p := Defaults()
		if err := kit.Decode(raw, &p); err != nil {
			return nil, err
		}
		if p.Share <= 0 || p.Share > 1 || p.Open <= 0 || p.Open > 1 || p.QFull <= 0 || p.Window < 0 {
			return nil, fmt.Errorf("rusher: params out of range %+v", p)
		}
		brain, err := core.New(p.Base, nil, seed+7919)
		if err != nil {
			return nil, fmt.Errorf("rusher: base %q: %w", p.Base, err)
		}
		return &bot{Base: kit.NewBase(seed), Marks: advkit.NewMarks(), p: p, brain: brain}, nil
	})
}

func (b *bot) Name() string { return "rusher" }

// Report adds the rusher's counters to the league's per-house report.
func (b *bot) Report() map[string]float64 { return b.Marks.Report() }

// bar is the quality a store needs now: QMin in the opening window, QLate after it, 0 when desperate.
func (b *bot) bar(o *core.Obs) float64 {
	if b.desperate(o) {
		return 0
	}
	if len(o.Stores) > 0 && float64(len(o.Closed)) < b.p.Window*float64(len(o.Stores)) {
		return b.p.QMin
	}
	return b.p.QLate
}

// desperate: free slots and few rounds left to fill them.
func (b *bot) desperate(o *core.Obs) bool {
	free := kit.MaxStores(o) - kit.Holding(o)
	return free > 0 && float64(kit.RoundsLeft(o)) <= b.p.Desperate*float64(free)
}

// Ceiling for a store, 0 when it is not worth bidding on now.
func (b *bot) Ceiling(o *core.Obs, storeID int64) int64 {
	avg := kit.AvgCustomers(o)
	if avg <= 0 {
		return 0
	}
	reserve := kit.Reserve(o, b.p.Reserve)
	sp := kit.Spendable(o, reserve)
	if b.desperate(o) {
		if free := int64(kit.MaxStores(o) - kit.Holding(o)); free > 1 { // keep a reserve for every store to come
			sp = (sp - reserve*(free-1)) / free
		}
		return sp
	}
	q := kit.Customers(o, storeID) / avg
	two := kit.ZoneCount(o, storeID) >= 2
	if q < b.bar(o) && !two {
		return 0
	}
	f := math.Min(1, q/b.p.QFull)
	if two {
		f = 1
	}
	c := int64(f * b.p.Share * float64(o.Set.StartingBalance))
	if c > sp {
		c = sp
	}
	return c
}

// rush is its auction: one bid at a time (cooldown), on the open round it wants most.
func (b *bot) rush(o *core.Obs) ([]core.Action, int64) {
	var wake int64
	ready, next := b.BidReady(o)
	for _, r := range o.Open {
		if r.Leader == o.Me || o.NowMs >= r.EndsAtMs {
			continue
		}
		ceil := b.Ceiling(o, r.StoreID)
		if ceil <= r.HighBid {
			continue
		}
		amt := int64(b.p.Open * float64(ceil))
		if raise := r.HighBid + int64(math.Ceil(b.p.Step*float64(r.HighBid))); raise > amt {
			amt = raise
		}
		last := r.EndsAtMs-o.NowMs <= b.p.LastMs
		if last || amt > ceil {
			amt = ceil
		}
		if !last {
			wake = kit.Wake(wake, r.EndsAtMs-b.p.LastMs) // come back for the ceiling if still outbid
		}
		if !ready {
			wake = kit.Wake(wake, next)
			continue
		}
		if a, ok := b.Bid(o, r, amt); ok {
			b.C["rushBids"]++
			if last {
				b.C["rushLastBids"]++
			}
			cd := o.Set.BidCooldownMs
			if cd <= 0 {
				cd = 500
			}
			return []core.Action{a}, kit.Wake(wake, o.NowMs+cd+50)
		}
	}
	return nil, wake
}

func (b *bot) Act(o *core.Obs) ([]core.Action, int64) {
	b.Observe(o)
	acts, wake := b.brain.Act(o)
	if o.Phase != core.Auction {
		return acts, wake
	}
	acts = advkit.Drop(acts, func(a core.Action) bool { return a.Kind == core.Bid })
	if kit.Holding(o) >= kit.MaxStores(o) {
		return acts, wake
	}
	if b.desperate(o) {
		b.C["desperate"] = 1
	}
	ra, rw := b.rush(o)
	return append(acts, ra...), kit.Wake(wake, rw)
}
