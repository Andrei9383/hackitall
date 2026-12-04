// Package jammer is an adversarial zoo bot for the auction only. In each round it jump-bids at
// deadline − (bid cooldown + a random 100..300 ms) to the high bid × (1 + a random 3..12 %), up to its own
// value-based cap (advkit's late value bid: alpha × the store's estimated profit, at most maxShare of the
// starting cash, keeping a reserve per store). A late bidder that computed its bid from the previous
// broadcast (round state is polled every 250 ms) and bids just above the old high bid is refused BID_TOO_LOW,
// and the refusal starts its cooldown: its next attempt comes 500 ms later, too late or not at all.
// When outbid it jumps again (Rebids times per round) while the round is still open.
//
// PLAYING, and its prices, are the brain's (advkit, vanilla-opus-v2 by default); the brain's own bids are
// dropped and it does not see the jammer's (tag "jam").
package jammer

import (
	"encoding/json"
	"math"

	"hackitall/bot/internal/core"
	"hackitall/bot/internal/zoo/advkit"
	"hackitall/bot/internal/zoo/kit"
)

// Params of jammer.
type Params struct {
	advkit.Common         // brain, and the cap: alpha, maxShare, reserve (leadMs is not used)
	GapMin        int64   `json:"gapMin"`   // jump at deadline − (cooldown + gap), gap random in [gapMin, gapMax] ms
	GapMax        int64   `json:"gapMax"`   //
	StepMin       float64 `json:"stepMin"`  // jump to high bid × (1 + step), step random in [stepMin, stepMax]
	StepMax       float64 `json:"stepMax"`  //
	Rebids        int     `json:"rebids"`   // jump again when outbid, at most this many times per round
	MarginMs      int64   `json:"marginMs"` // no jump later than this before the deadline
}

type round struct {
	at    int64 // when to jump (server ms); 0 = not drawn yet
	jumps int
}

type bot struct {
	kit.Base
	advkit.Marks
	p      Params
	brain  core.Strategy
	rounds map[int64]*round
}

const tag = "jam"

func init() {
	core.Register("jammer", func(raw json.RawMessage, seed int64) (core.Strategy, error) {
		c := advkit.DefCommon()
		c.Alpha, c.MaxShare = 0.9, 0.5
		p := Params{Common: c, GapMin: 100, GapMax: 300, StepMin: 0.03, StepMax: 0.12, Rebids: 1, MarginMs: 120}
		if err := advkit.Decode(raw, &p); err != nil {
			return nil, err
		}
		if p.GapMax < p.GapMin {
			p.GapMax = p.GapMin
		}
		if p.StepMax < p.StepMin {
			p.StepMax = p.StepMin
		}
		return &bot{Base: kit.NewBase(seed), Marks: advkit.NewMarks(), p: p, brain: advkit.NewBrain(p.Common, seed),
			rounds: map[int64]*round{}}, nil
	})
}

func (b *bot) Name() string { return "jammer" }

func (b *bot) observe(o *core.Obs) {
	for _, r := range o.Results {
		if r.Action.Kind != core.Bid || r.Action.Tag != tag {
			continue
		}
		switch {
		case r.OK:
			b.C["jams"]++
		case r.Code == "RATE_LIMITED":
			b.C["jamRateLimited"]++
			if st := b.rounds[r.Action.Round]; st != nil && st.jumps > 0 {
				st.jumps-- // never reached the round: may jump again
			}
		default:
			b.C["jamRefused"]++
		}
	}
}

func cooldown(o *core.Obs) int64 {
	if o.Set.BidCooldownMs > 0 {
		return o.Set.BidCooldownMs
	}
	return 500
}

// limit is what the jammer would pay at most for a store.
func (b *bot) limit(o *core.Obs, storeID int64, reserve int64) int64 {
	amt := int64(b.p.Alpha * kit.Value(o, storeID))
	if m := int64(b.p.MaxShare * float64(o.Set.StartingBalance)); amt > m {
		amt = m
	}
	if sp := kit.Spendable(o, reserve); amt > sp {
		amt = sp
	}
	return amt
}

func (b *bot) auction(o *core.Obs) ([]core.Action, int64) {
	reserve := kit.Reserve(o, b.p.Reserve)
	if acts, wake, ok := b.Rescue(o, kit.PanicRounds(o), reserve); ok {
		for i := range acts {
			acts[i].Tag = tag
		}
		return acts, wake
	}
	if kit.Holding(o) >= kit.MaxStores(o) {
		return nil, 0
	}
	cd := cooldown(o)
	var wake int64
	for _, r := range o.Open {
		if r.Leader == o.Me || o.NowMs >= r.EndsAtMs-b.p.MarginMs {
			continue
		}
		st := b.rounds[r.ID]
		if st == nil {
			gap := b.p.GapMin + b.Rng.Int63n(b.p.GapMax-b.p.GapMin+1)
			st = &round{at: r.EndsAtMs - cd - gap}
			b.rounds[r.ID] = st
		}
		if st.jumps > b.p.Rebids {
			continue
		}
		cap := b.limit(o, r.StoreID, reserve)
		if cap <= r.HighBid {
			continue
		}
		if o.NowMs < st.at {
			wake = kit.Wake(wake, st.at)
			continue
		}
		ready, next := b.BidReady(o)
		if !ready {
			if next < r.EndsAtMs-b.p.MarginMs {
				wake = kit.Wake(wake, next)
			}
			continue
		}
		step := b.p.StepMin + (b.p.StepMax-b.p.StepMin)*b.Rng.Float64()
		amt := int64(math.Ceil(float64(r.HighBid) * (1 + step)))
		if amt <= r.HighBid {
			amt = r.HighBid + 1
		}
		if amt > cap {
			amt = cap
		}
		if a, ok := b.Bid(o, r, amt); ok {
			a.Tag = tag
			st.jumps++
			return []core.Action{a}, kit.Wake(wake, o.NowMs+cd+30)
		}
	}
	return nil, wake
}

func (b *bot) Act(o *core.Obs) ([]core.Action, int64) {
	b.Observe(o)
	b.observe(o)
	acts, wake := b.brain.Act(advkit.Hide(o, tag))
	if o.Phase != core.Auction || len(o.Suppliers) == 0 {
		return acts, wake
	}
	acts = advkit.Drop(acts, func(a core.Action) bool { return a.Kind == core.Bid })
	mine, w := b.auction(o)
	return append(acts, mine...), kit.Wake(wake, w)
}
