// Package driver is a zoo caricature of the price driver. Early in each round (well before the deadline)
// it outbids whoever leads by a step, up to a share of the store's value that it would not mind paying:
// bidders that raise automatically pay close to their cap, and their cash is gone for later rounds and
// for working capital. It buys its own stores only in the second half of the auction, with a late snipe.
// Profit-maximizing price, sensible supply.
package driver

import (
	"encoding/json"

	"hackitall/bot/internal/core"
	"hackitall/bot/internal/zoo/kit"
)

// Params of the driver.
type Params struct {
	DriveMs    int64   `json:"driveMs"`    // drives only while more than this is left in the round
	DriveShare float64 `json:"driveShare"` // never drives above this share of the store's value
	Step       float64 `json:"step"`       // raise by this share of the high bid (at least 1)
	LeadMs     int64   `json:"leadMs"`     // its own snipe: this long before the deadline
	SnipeShare float64 `json:"snipeShare"` // snipe up to this share of the store's value
	SnipeTail  float64 `json:"snipeTail"`  // snipes only when at most this share of the rounds is left
	Reserve    float64 `json:"reserve"`    // cash kept per store for its first contracts, share of the starting cash
}

type bot struct {
	kit.Base
	p Params
}

func init() {
	core.Register("driver", func(raw json.RawMessage, seed int64) (core.Strategy, error) {
		p := Params{DriveMs: 3000, DriveShare: 0.35, Step: 0.1, LeadMs: 700, SnipeShare: 0.5, SnipeTail: 0.5, Reserve: 0.08}
		if err := kit.Decode(raw, &p); err != nil {
			return nil, err
		}
		b := &bot{Base: kit.NewBase(seed)}
		p.DriveShare = b.Jitter(p.DriveShare, 0.2)
		p.LeadMs += int64(b.Rng.Intn(300))
		b.p = p
		return b, nil
	})
}

func (b *bot) Name() string { return "driver" }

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

func (b *bot) auction(o *core.Obs) ([]core.Action, int64) {
	reserve := int64(b.p.Reserve * float64(o.Set.StartingBalance))
	if a, wake, ok := b.Rescue(o, kit.PanicRounds(o), reserve); ok {
		return a, wake
	}
	if kit.Holding(o) >= kit.MaxStores(o) {
		return nil, 0 // the server refuses bids past the store cap: nothing left to drive with
	}
	tail := float64(kit.RoundsLeft(o)) <= b.p.SnipeTail*float64(len(o.Stores))
	var wake int64
	for _, r := range o.Open {
		left := r.EndsAtMs - o.NowMs
		if r.Leader == o.Me || left <= 0 {
			continue
		}
		value := kit.Value(o, r.StoreID)
		var amt, cap int64
		switch {
		case left > b.p.DriveMs && r.Leader != "" && r.HighBid > 0:
			step := int64(b.p.Step * float64(r.HighBid))
			if step < 1 {
				step = 1
			}
			amt, cap = r.HighBid+step, int64(b.p.DriveShare*value)
		case left <= b.p.LeadMs && tail:
			cap = int64(b.p.SnipeShare * value)
			amt = cap
		default:
			if tail {
				wake = kit.Wake(wake, r.EndsAtMs-b.p.LeadMs)
			}
			continue
		}
		if sp := perSlot(o, reserve); cap > sp {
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
