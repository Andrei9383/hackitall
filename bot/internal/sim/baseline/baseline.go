// Package baseline is a plain, legal strategy: it exists so the simulator and the league have something
// to run and to compare against. It is not our bot (that is internal/spice) and not a tuned opponent.
//
// Auction: one bid per round of a fixed share of the starting cash, until it holds its stores.
// Price: half the reservation price. Supply: one contract per store of the longest duration, sized to
// the sales it expects, from the cheapest drill with room, renewed when it ends.
package baseline

import (
	"encoding/json"
	"math"
	"math/rand"

	"hackitall/bot/internal/core"
)

// Params of the baseline.
type Params struct {
	BidShare   float64 `json:"bidShare"`   // share of the starting cash it bids for a store
	PriceShare float64 `json:"priceShare"` // price as a share of the reservation price
	Extra      float64 `json:"extra"`      // quantity ordered on top of expected sales (0.1 = +10 %)
}

type strat struct {
	p        Params
	rng      *rand.Rand
	bidOn    map[int64]bool
	probing  bool
	fallback int   // duration cap when nobody told us
	lastBid  int64 // when we last sent a bid (server clock)
}

func init() {
	core.Register("baseline", func(raw json.RawMessage, seed int64) (core.Strategy, error) {
		p := Params{BidShare: 0.25, PriceShare: 0.5, Extra: 0.1}
		if len(raw) > 0 {
			if err := json.Unmarshal(raw, &p); err != nil {
				return nil, err
			}
		}
		rng := rand.New(rand.NewSource(seed))
		p.BidShare *= 0.8 + 0.4*rng.Float64() // copies of it do not bid the same
		return &strat{p: p, rng: rng, bidOn: map[int64]bool{}}, nil
	})
}

func (s *strat) Name() string { return "baseline" }

func (s *strat) Act(o *core.Obs) ([]core.Action, int64) {
	switch o.Phase {
	case core.Auction:
		return s.auction(o)
	case core.Playing:
		return s.play(o), 0
	}
	return nil, 0
}

func reservation(o *core.Obs) float64 {
	if len(o.Suppliers) == 0 {
		return 0
	}
	var sum float64
	for _, sp := range o.Suppliers {
		sum += float64(sp.Price)
	}
	return core.DefElasticityK * sum / float64(len(o.Suppliers))
}

func (s *strat) price(o *core.Obs) int64 {
	p := int64(math.Round(s.p.PriceShare * reservation(o)))
	if p < 1 {
		p = 1
	}
	return p
}

func (s *strat) auction(o *core.Obs) ([]core.Action, int64) {
	var acts []core.Action
	for _, r := range o.Results {
		if r.Action.Kind == core.Bid && r.Code == "RATE_LIMITED" {
			delete(s.bidOn, r.Action.Round) // it never reached the round: try again
		}
	}
	// Price every store we own as soon as we own it: unpriced stock sells for free.
	for _, m := range o.Mine {
		if m.Price < 0 {
			acts = append(acts, core.Action{Kind: core.SetPrice, Store: m.ID, Price: s.price(o)})
		}
	}
	maxStores := o.Set.MaxStores
	if maxStores <= 0 {
		maxStores = 2
	}
	holding := len(o.Mine)
	for _, r := range o.Open {
		if r.Leader == o.Me {
			holding++
		}
	}
	// One bid per cooldown: a faster second attempt is refused and still costs the cooldown.
	if wait := s.lastBid + o.Set.BidCooldownMs + 100 - o.NowMs; s.lastBid > 0 && wait > 0 {
		return acts, o.NowMs + wait
	}
	for _, r := range o.Open {
		if holding >= maxStores || r.Leader == o.Me || s.bidOn[r.ID] {
			continue
		}
		amount := int64(s.p.BidShare * float64(o.Set.StartingBalance))
		if amount > o.Balance {
			amount = o.Balance
		}
		if amount <= r.HighBid || amount < 1 {
			continue
		}
		s.bidOn[r.ID] = true
		s.lastBid = o.NowMs
		acts = append(acts, core.Action{Kind: core.Bid, Round: r.ID, Amount: amount})
		return acts, o.NowMs + o.Set.BidCooldownMs + 100 // come back for the other open rounds
	}
	return acts, 0
}

func (s *strat) play(o *core.Obs) []core.Action {
	var acts []core.Action
	for _, r := range o.Results {
		if r.Code == "DURATION_LIMIT" {
			s.fallback = r.Limit
			s.probing = false
		}
	}
	price := s.price(o)
	for _, m := range o.Mine {
		if m.Price != price {
			acts = append(acts, core.Action{Kind: core.SetPrice, Store: m.ID, Price: price})
		}
	}
	if len(o.Mine) == 0 || len(o.Suppliers) == 0 {
		return acts
	}
	maxDur := o.Set.MaxContractDur
	if maxDur == 0 {
		maxDur = s.fallback
	}
	if maxDur == 0 {
		if !s.probing { // ask the server: a refused, absurdly long contract names the limit and costs nothing
			s.probing = true
			acts = append(acts, core.Action{Kind: core.Sign, Supplier: cheapest(o, 1).ID, Store: o.Mine[0].ID,
				Qty: 1, Price: cheapest(o, 1).Price, Dur: 1_000_000, Tag: "probe"})
		}
		return acts
	}
	res := reservation(o)
	spent := int64(0)
	for _, m := range o.Mine {
		covered := false
		for _, c := range o.Contracts {
			if c.StoreID != m.ID {
				continue
			}
			// Still queued a tick after signing: the drill is full. Take the 80 % back and go elsewhere.
			if c.Status == core.Queued && o.Tick > c.EndTick-int64(c.Duration) && o.Why == core.WhyTick {
				acts = append(acts, core.Action{Kind: core.Cancel, Contract: c.ID})
				covered = true // re-sign next tick, when the refund is in
			} else if c.Status == core.Queued || c.EndTick > o.Tick+1 {
				covered = true
			}
		}
		if covered {
			continue
		}
		want := int(float64(expectedSales(o, m.ID, price, res))*(1+s.p.Extra)) + 1
		if room := m.Shelf - m.Stock; want > room {
			want = room
		}
		dur := maxDur
		if t := o.Set.PlayingTicks; t > 0 && int64(dur) > int64(t)-o.Tick {
			dur = int(int64(t) - o.Tick)
		}
		if want < 1 || dur < 2 {
			continue
		}
		sp := cheapest(o, want)
		if o.Tick == 0 { // everybody sees every drill empty at the start: do not all pick the same one
			sp = o.Suppliers[s.rng.Intn(len(o.Suppliers))]
		}
		cost := sp.Price * int64(want) * int64(dur)
		for cost > o.Balance-spent && dur > 2 {
			dur--
			cost = sp.Price * int64(want) * int64(dur)
		}
		if cost > o.Balance-spent {
			continue
		}
		spent += cost
		acts = append(acts, core.Action{Kind: core.Sign, Supplier: sp.ID, Store: m.ID, Qty: want, Price: sp.Price, Dur: dur})
	}
	return acts
}

// cheapest drill with room for qty (else the cheapest of all).
func cheapest(o *core.Obs, qty int) core.Supplier {
	best, found := o.Suppliers[0], false
	for _, sp := range o.Suppliers {
		if sp.Capacity-sp.Used >= qty && (!found || sp.Price < best.Price) {
			best, found = sp, true
		}
	}
	if !found {
		for _, sp := range o.Suppliers {
			if sp.Price < best.Price {
				best = sp
			}
		}
	}
	return best
}

// expectedSales of a store at a price, from the public ratings and owners.
func expectedSales(o *core.Obs, storeID int64, price int64, res float64) int {
	rating := map[int64]float64{}
	for _, st := range o.Stores {
		if st.Owner != "" {
			rating[st.ID] = st.Rating
		}
	}
	total := 0
	for _, z := range o.Zones {
		sum, mine := 0.0, false
		for _, id := range z.Stores {
			sum += rating[id]
			if id == storeID {
				mine = true
			}
		}
		if !mine {
			continue
		}
		c := core.Customers(z.Population, rating[storeID], sum)
		total += core.WillingDemand(c, core.DefDemandPerCustomer, price, res)
	}
	return total
}
