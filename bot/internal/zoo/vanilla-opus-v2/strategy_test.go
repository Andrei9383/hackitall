package vanillaopusv2

import (
	"encoding/json"
	"testing"

	"hackitall/bot/internal/core"
)

func world() core.Obs {
	return core.Obs{
		Me:      "us",
		Balance: 100_000,
		Set:     core.Settings{StartingBalance: 100_000, MaxStores: 2, BidCooldownMs: 500, MinBid: 1, MaxBid: 1_000_000},
		Zones: []core.Zone{
			{ID: 1, Name: "A", Population: 300, Stores: []int64{10, 11}},
			{ID: 2, Name: "B", Population: 200, Stores: []int64{11, 12}},
		},
		Stores: []core.Store{
			{ID: 10, Shelf: 200, Zones: []int64{1}, ZonesKnown: true, Rating: 3, PublicPrice: -1},
			{ID: 11, Shelf: 200, Zones: []int64{1, 2}, ZonesKnown: true, Rating: 3, PublicPrice: -1},
			{ID: 12, Shelf: 200, Zones: []int64{2}, ZonesKnown: true, Rating: 3, PublicPrice: -1},
		},
		Suppliers: []core.Supplier{
			{ID: 100, Price: 18, Capacity: 500, Queued: -1},
			{ID: 101, Price: 22, Capacity: 500, Queued: -1},
		},
	}
}

func TestBidsInAuction(t *testing.T) {
	s, err := core.New(Name, nil, 1)
	if err != nil {
		t.Fatal(err)
	}
	o := world()
	o.Why, o.Phase, o.NowMs = core.WhyAuction, core.Auction, 1_000_000
	o.Open = []core.Round{{ID: 7, StoreID: 11, HighBid: 100, Leader: "them", EndsAtMs: 1_008_000, Open: true}}
	acts, wake := s.Act(&o)
	if len(acts) != 1 || acts[0].Kind != core.Bid || acts[0].Round != 7 || acts[0].Amount <= 100 {
		t.Fatalf("want one bid above 100 on round 7, got %+v", acts)
	}
	if wake <= o.NowMs {
		t.Fatalf("want a wake-up timer, got %d", wake)
	}
	// Leading: no bid.
	o.Open[0].Leader, o.Open[0].HighBid = "us", acts[0].Amount
	o.NowMs += 600
	if acts, _ := s.Act(&o); len(acts) != 0 {
		t.Fatalf("leading: want no actions, got %+v", acts)
	}
}

func TestSignsAndPricesInPlaying(t *testing.T) {
	s, err := New(json.RawMessage(`{"supplyPremium":2}`), 1)
	if err != nil {
		t.Fatal(err)
	}
	o := world()
	o.Stores[1].Owner = "us"
	o.Stores[0].Owner = "them"
	o.Why, o.Phase, o.Tick = core.WhyTick, core.Playing, 0
	o.Mine = []core.MyStore{{ID: 11, Stock: 0, Shelf: 200, Rating: 3, Price: -1}}
	acts, _ := s.Act(&o)
	var priced, signed bool
	for _, a := range acts {
		switch a.Kind {
		case core.SetPrice:
			priced = a.Store == 11 && a.Price > 18 && a.Price < 60
		case core.Sign:
			signed = a.Store == 11 && a.Supplier == 100 && a.Qty > 0 && a.Qty <= 200 && a.Price == 20 && a.Dur >= 2
		}
	}
	if !priced || !signed {
		t.Fatalf("want a price and a contract for store 11, got %+v", acts)
	}
	// A refused duration teaches the cap.
	o.Why = core.WhyResults
	o.Results = []core.Result{{Action: core.Action{Kind: core.Sign}, Code: "DURATION_LIMIT", Limit: 3}}
	s.Act(&o)
	if s.maxDur != 3 {
		t.Fatalf("duration cap not learned: %d", s.maxDur)
	}
}

func TestUnknownParam(t *testing.T) {
	if _, err := New(json.RawMessage(`{"nope":1}`), 1); err == nil {
		t.Fatal("unknown field must be an error")
	}
}
