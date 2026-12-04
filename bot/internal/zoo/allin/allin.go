// Package allin is an adversarial zoo bot for the auction, the value bidder that goes all in: it ranks the
// stores still unsold or to come by expected customers (kit.Customers, exact with a visible map) and, for a
// store in the top quantile (Top), bids up to TopShare of its cash. The bid comes late, at a lead drawn per
// round to the millisecond (not on the 250 ms poll grid): First × that cap, then one re-bid at the cap if
// outbid while the round is still open. It never fills a slot with a leftover while a top store it can still
// afford is to come (affordable: TopShare of its cash at least the median price paid so far); when the top
// stores ahead no longer cover its free slots, it takes leftovers at the minimum bid (the high bid + 1, at
// most Leftover of its cash), so it never ends the auction without a store (kit.Rescue as a last resort).
//
// The rivals it hurts are the ones whose caps sit below 88 % of a house's cash: they lose the best store of
// the map to it, or pay far more for it. PLAYING, and its prices, are the brain's (advkit, vanilla-opus-v2
// by default); the brain's own bids are dropped and it does not see allin's (tag "allin").
package allin

import (
	"encoding/json"
	"sort"

	"hackitall/bot/internal/core"
	"hackitall/bot/internal/zoo/advkit"
	"hackitall/bot/internal/zoo/kit"
)

// Params of allin.
type Params struct {
	advkit.Common
	Top      float64 `json:"top"`      // a store is worth it when in this top share, by expected customers, of the stores still unsold or to come
	TopShare float64 `json:"topShare"` // bid up to this share of its cash on such a store
	First    float64 `json:"first"`    // first bid = this × that cap; the re-bid goes to the cap
	LeadMin  int64   `json:"leadMin"`  // first bid between leadMin and leadMax ms before the deadline, drawn per round
	LeadMax  int64   `json:"leadMax"`  //
	MarginMs int64   `json:"marginMs"` // no bid later than this before the deadline
	Leftover float64 `json:"leftover"` // never pay more than this share of its cash for a leftover
}

type round struct {
	lead int64 // ms before the deadline of the first bid; 0 = not drawn yet
	bids int
}

type bot struct {
	kit.Base
	advkit.Marks
	p      Params
	brain  core.Strategy
	rounds map[int64]*round
	won    map[int64]bool // rounds we won, counted
}

const tag = "allin"

func init() {
	core.Register("allin", func(raw json.RawMessage, seed int64) (core.Strategy, error) {
		p := Params{Common: advkit.DefCommon(), Top: 0.25, TopShare: 0.88, First: 0.75, LeadMin: 900, LeadMax: 2400,
			MarginMs: 150, Leftover: 0.1}
		if err := advkit.Decode(raw, &p); err != nil {
			return nil, err
		}
		if p.LeadMax < p.LeadMin {
			p.LeadMax = p.LeadMin
		}
		return &bot{Base: kit.NewBase(seed), Marks: advkit.NewMarks(), p: p, brain: advkit.NewBrain(p.Common, seed),
			rounds: map[int64]*round{}, won: map[int64]bool{}}, nil
	})
}

func (b *bot) Name() string { return "allin" }

func (b *bot) observe(o *core.Obs) {
	for _, r := range o.Results {
		if r.Action.Kind != core.Bid || r.Action.Tag != tag {
			continue
		}
		switch {
		case r.OK:
			b.C["bids"]++
		case r.Code == "RATE_LIMITED":
			if st := b.rounds[r.Action.Round]; st != nil && st.bids > 0 {
				st.bids-- // never reached the round: may bid again
			}
		default:
			b.C["bidsRefused"]++
		}
	}
	for _, r := range o.Closed {
		if r.Winner == o.Me && !b.won[r.ID] {
			b.won[r.ID] = true
			b.C["won"]++
			b.C["paid"] += float64(r.PricePaid)
		}
	}
}

// market: the expected customers of every store still unsold or to come, the top threshold, and the
// median price paid so far.
type market struct {
	cust   map[int64]float64
	thr    float64
	median int64
	open   map[int64]bool
}

func (b *bot) market(o *core.Obs) market {
	m := market{cust: map[int64]float64{}, open: map[int64]bool{}}
	closed := map[int64]bool{}
	var paid []int64
	for _, r := range o.Closed {
		closed[r.StoreID] = true
		if r.PricePaid > 0 {
			paid = append(paid, r.PricePaid)
		}
	}
	for _, r := range o.Open {
		m.open[r.StoreID] = true
	}
	var cs []float64
	for _, s := range o.Stores {
		if closed[s.ID] || s.Owner != "" {
			continue
		}
		c := kit.Customers(o, s.ID)
		m.cust[s.ID] = c
		cs = append(cs, c)
	}
	if len(cs) > 0 {
		sort.Sort(sort.Reverse(sort.Float64Slice(cs)))
		i := int(b.p.Top*float64(len(cs))+0.999999) - 1
		if i < 0 {
			i = 0
		}
		if i >= len(cs) {
			i = len(cs) - 1
		}
		m.thr = cs[i]
	}
	if len(paid) > 0 {
		sort.Slice(paid, func(i, j int) bool { return paid[i] < paid[j] })
		m.median = paid[len(paid)/2]
	}
	return m
}

func (m market) top(id int64) bool { c, ok := m.cust[id]; return ok && c >= m.thr }

// topAhead counts the top stores not open yet that a cash of cash can still afford.
func (b *bot) topAhead(m market, cash int64) int {
	if float64(cash)*b.p.TopShare < float64(m.median) {
		return 0
	}
	n := 0
	for id := range m.cust {
		if !m.open[id] && m.top(id) {
			n++
		}
	}
	return n
}

func (b *bot) auction(o *core.Obs) ([]core.Action, int64) {
	slots := kit.MaxStores(o) - kit.Holding(o)
	if slots <= 0 {
		return nil, 0
	}
	cash := kit.Spendable(o, 0) // the balance minus the bids we lead
	m := b.market(o)
	var wake int64
	planned := false // a bid of ours is coming in some round: no rescue
	for _, r := range o.Open {
		if r.Leader == o.Me || o.NowMs >= r.EndsAtMs-b.p.MarginMs {
			continue
		}
		st := b.rounds[r.ID]
		if st == nil {
			st = &round{lead: b.p.LeadMin + b.Rng.Int63n(b.p.LeadMax-b.p.LeadMin+1)}
			if st.lead%250 == 0 {
				st.lead += 17 // off the poll grid
			}
			b.rounds[r.ID] = st
		}
		if st.bids >= 2 {
			continue
		}
		var amt int64
		switch {
		case m.top(r.StoreID):
			cap := int64(b.p.TopShare * float64(cash))
			amt = int64(b.p.First * float64(cap))
			if st.bids > 0 || amt <= r.HighBid {
				amt = cap
			}
		case b.topAhead(m, cash) < slots:
			amt = r.HighBid + 1
			if o.Set.MinBid > amt {
				amt = o.Set.MinBid
			}
			if amt > int64(b.p.Leftover*float64(cash)) {
				continue
			}
		default:
			continue
		}
		if amt <= r.HighBid || amt > cash {
			continue
		}
		planned = true
		if at := r.EndsAtMs - st.lead; st.bids == 0 && o.NowMs < at {
			wake = kit.Wake(wake, at)
			continue
		}
		ready, next := b.BidReady(o)
		if !ready {
			if next < r.EndsAtMs-b.p.MarginMs {
				wake = kit.Wake(wake, next)
			}
			continue
		}
		if a, ok := b.Bid(o, r, amt); ok {
			a.Tag = tag
			st.bids++
			cd := o.Set.BidCooldownMs
			if cd <= 0 {
				cd = 500
			}
			return []core.Action{a}, kit.Wake(wake, o.NowMs+cd+30)
		}
	}
	if planned {
		return nil, wake
	}
	if acts, w, ok := b.Rescue(o, kit.PanicRounds(o), 0); ok {
		for i := range acts {
			acts[i].Tag = tag
		}
		return acts, kit.Wake(wake, w)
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
