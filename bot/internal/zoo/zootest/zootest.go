// Package zootest builds hand-made observations and checks a zoo bot's actions for legality.
// Only for tests.
package zootest

import (
	"testing"

	"hackitall/bot/internal/core"
)

// World: three zones, four stores (store 2 serves two zones), three suppliers (prices 18, 20, 25).
func world(o *core.Obs) {
	o.Zones = []core.Zone{
		{ID: 1, Name: "Z1", Population: 400, Stores: []int64{1, 2}},
		{ID: 2, Name: "Z2", Population: 300, Stores: []int64{2, 3}},
		{ID: 3, Name: "Z3", Population: 200, Stores: []int64{4}},
	}
	o.Stores = []core.Store{
		{ID: 1, Name: "S1", Shelf: 300, Zones: []int64{1}, ZonesKnown: true, Rating: 3, PublicPrice: -1},
		{ID: 2, Name: "S2", Shelf: 400, Zones: []int64{1, 2}, ZonesKnown: true, Rating: 3, PublicPrice: -1},
		{ID: 3, Name: "S3", Shelf: 300, Zones: []int64{2}, ZonesKnown: true, Rating: 3, PublicPrice: -1},
		{ID: 4, Name: "S4", Shelf: 250, Zones: []int64{3}, ZonesKnown: true, Rating: 3, PublicPrice: -1},
	}
	o.Suppliers = []core.Supplier{
		{ID: 1, Name: "cheap", Price: 18, Capacity: 500, Queued: -1},
		{ID: 2, Name: "mid", Price: 20, Capacity: 800, Queued: -1},
		{ID: 3, Name: "dear", Price: 25, Capacity: 900, Queued: -1},
	}
	o.Me = "me"
	o.Teams = []core.Team{{Name: "me", Balance: 100_000}, {Name: "rival", Balance: 100_000}}
}

// Auction: the round for store 2 (two zones) is open with a low bid by a rival; endsIn ms remain; 20 more
// rounds to come. Trim o.Stores to the first 4 to make it the last rounds.
func Auction(endsIn int64) *core.Obs {
	o := &core.Obs{Why: core.WhyAuction, Phase: core.Auction, NowMs: 1_000_000, Balance: 100_000,
		Set: core.Settings{StartingBalance: 100_000, RoundSeconds: 10, BidCooldownMs: 500, MaxStores: 2, MinBid: 1, MaxBid: 1_000_000, PlayingTicks: 50}}
	world(o)
	for i := int64(10); i < 30; i++ { // stores still to be auctioned, zones not known yet
		o.Stores = append(o.Stores, core.Store{ID: i, Name: "later", PublicPrice: -1})
	}
	o.Open = []core.Round{{ID: 2, StoreID: 2, HighBid: 100, Leader: "rival", EndsAtMs: o.NowMs + endsIn, Open: true}}
	o.Closed = []core.Round{{ID: 1, StoreID: 1, Winner: "rival", PricePaid: 20_000}}
	return o
}

// Playing: tick 0 of PLAYING, we own store 2 (no price yet, empty shelf), the duration cap is known or not.
func Playing(capKnown bool) *core.Obs {
	o := &core.Obs{Why: core.WhyTick, Phase: core.Playing, Tick: 0, NowMs: 2_000_000, Balance: 70_000,
		Set: core.Settings{StartingBalance: 100_000, MaxStores: 2, PlayingTicks: 50, TickMs: 2000}}
	if capKnown {
		o.Set.MaxContractDur = 5
	}
	world(o)
	o.Stores[1].Owner, o.Stores[0].Owner, o.Stores[2].Owner = "me", "rival", "rival"
	o.Mine = []core.MyStore{{ID: 2, Stock: 0, Shelf: 400, Rating: 3, Price: -1}}
	return o
}

// RequireBid fails unless acts contain a legal bid on an open round.
func RequireBid(t *testing.T, o *core.Obs, acts []core.Action) core.Action {
	t.Helper()
	for _, a := range acts {
		if a.Kind != core.Bid {
			continue
		}
		for _, r := range o.Open {
			if r.ID == a.Round {
				if a.Amount <= r.HighBid || a.Amount > o.Balance || a.Amount < 1 {
					t.Fatalf("illegal bid %d on round %d (high %d, balance %d)", a.Amount, a.Round, r.HighBid, o.Balance)
				}
				return a
			}
		}
		t.Fatalf("bid on a round that is not open: %+v", a)
	}
	t.Fatalf("no bid in %+v", acts)
	return core.Action{}
}

// RequirePlay fails unless acts set a price on every store we own and sign a legal contract for it.
func RequirePlay(t *testing.T, o *core.Obs, acts []core.Action) core.Action {
	t.Helper()
	priced := map[int64]bool{}
	var sign core.Action
	var cost int64
	for _, a := range acts {
		switch a.Kind {
		case core.SetPrice:
			if a.Price < 1 || a.Price > 1_000_000 {
				t.Fatalf("illegal price %d", a.Price)
			}
			priced[a.Store] = true
		case core.Sign:
			var sp *core.Supplier
			for i := range o.Suppliers {
				if o.Suppliers[i].ID == a.Supplier {
					sp = &o.Suppliers[i]
				}
			}
			if sp == nil || a.Price < sp.Price || a.Qty < 1 || a.Qty > sp.Capacity || a.Dur < 2 ||
				(o.Set.MaxContractDur > 0 && a.Dur > o.Set.MaxContractDur) {
				t.Fatalf("illegal contract %+v", a)
			}
			cost += a.Price * int64(a.Qty) * int64(a.Dur)
			sign = a
		}
	}
	for _, m := range o.Mine {
		if !priced[m.ID] && m.Price < 0 {
			t.Fatalf("store %d left without a price: %+v", m.ID, acts)
		}
	}
	if sign.Kind != core.Sign {
		t.Fatalf("no contract in %+v", acts)
	}
	if cost > o.Balance {
		t.Fatalf("contracts cost %d > balance %d", cost, o.Balance)
	}
	return sign
}

// RequireProbe checks that a bot with an unknown duration cap probes it and then signs within the cap.
func RequireProbe(t *testing.T, s core.Strategy) {
	t.Helper()
	o := Playing(false)
	acts, _ := s.Act(o)
	var probe core.Action
	for _, a := range acts {
		if a.Kind == core.Sign {
			probe = a
		}
	}
	if probe.Dur <= 100_000 {
		t.Fatalf("no probe with an absurd duration: %+v", acts)
	}
	o2 := Playing(false)
	o2.Why = core.WhyResults
	o2.Mine[0].Price = 30
	o2.Results = []core.Result{{Action: probe, Code: "DURATION_LIMIT", Limit: 5}}
	acts, _ = s.Act(o2)
	for _, a := range acts {
		if a.Kind == core.Sign && a.Dur >= 2 && a.Dur <= 5 {
			return
		}
	}
	t.Fatalf("no contract within the learned cap: %+v", acts)
}
