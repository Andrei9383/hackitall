package vanillagemini_test

import (
	"encoding/json"
	"testing"

	"hackitall/bot/internal/core"
	_ "hackitall/bot/internal/zoo/vanilla-gemini"
)

func baseSuppliers() []core.Supplier {
	return []core.Supplier{
		{ID: 1, Name: "CheapDrill", Price: 18, Capacity: 500, Used: 100},
		{ID: 2, Name: "MidDrill", Price: 21, Capacity: 500, Used: 50},
		{ID: 3, Name: "ExpDrill", Price: 24, Capacity: 500, Used: 0},
	}
}

func TestRegisteredAndParams(t *testing.T) {
	s, err := core.New("vanilla-gemini", nil, 42)
	if err != nil {
		t.Fatalf("core.New(nil) failed: %v", err)
	}
	if s.Name() != "vanilla-gemini" {
		t.Fatalf("Name() = %q, want vanilla-gemini", s.Name())
	}

	// Unknown JSON fields must be rejected per contract.
	if _, err := core.New("vanilla-gemini", json.RawMessage(`{"unknownField": 123}`), 42); err == nil {
		t.Fatalf("expected error for unknown JSON param field, got nil")
	}
}

func TestAuctionBids(t *testing.T) {
	s, err := core.New("vanilla-gemini", nil, 1)
	if err != nil {
		t.Fatalf("core.New failed: %v", err)
	}

	obs := &core.Obs{
		Why:     core.WhyAuction,
		Phase:   core.Auction,
		NowMs:   109_000,
		Me:      "HouseGemini",
		Balance: 100_000,
		Set: core.Settings{
			StartingBalance: 100_000,
			RoundSeconds:    10,
			BidCooldownMs:   500,
			MaxStores:       2,
			MinBid:          1,
			MaxBid:          1_000_000,
			PlayingTicks:    50,
			MaxContractDur:  5,
		},
		Zones: []core.Zone{
			{ID: 10, Name: "North", Population: 300, Stores: []int64{1, 2}},
		},
		Stores: []core.Store{
			{ID: 1, Name: "Outpost A", Shelf: 120, Zones: []int64{10}, ZonesKnown: true, Rating: 3.0},
			{ID: 2, Name: "Outpost B", Shelf: 120, Zones: []int64{10}, ZonesKnown: true, Rating: 3.0},
		},
		Suppliers: baseSuppliers(),
		Open: []core.Round{
			{ID: 101, StoreID: 1, HighBid: 500, Leader: "Rival", EndsAtMs: 110_000, Open: true},
		},
	}

	// Within snipe window (1000ms left <= 1200ms): should bid immediately.
	actions, _ := s.Act(obs)
	if len(actions) == 0 {
		t.Fatalf("expected at least one Bid action in auction Obs, got none")
	}
	foundBid := false
	for _, a := range actions {
		if a.Kind == core.Bid {
			foundBid = true
			if a.Round != 101 {
				t.Errorf("bid round = %d, want 101", a.Round)
			}
			if a.Amount <= 500 || a.Amount > 100_000 {
				t.Errorf("illegal bid amount %d", a.Amount)
			}
		}
	}
	if !foundBid {
		t.Fatalf("expected core.Bid action, got %+v", actions)
	}
}

func TestAuctionSnipeWaitsBeforeWindow(t *testing.T) {
	s, err := core.New("vanilla-gemini", nil, 1)
	if err != nil {
		t.Fatalf("core.New failed: %v", err)
	}

	obs := &core.Obs{
		Why:     core.WhyAuction,
		Phase:   core.Auction,
		NowMs:   100_000,
		Me:      "HouseGemini",
		Balance: 100_000,
		Set: core.Settings{
			StartingBalance: 100_000,
			RoundSeconds:    10,
			BidCooldownMs:   500,
			MaxStores:       2,
			PlayingTicks:    50,
		},
		Zones:     []core.Zone{{ID: 10, Population: 300, Stores: []int64{1}}},
		Stores:    []core.Store{{ID: 1, Shelf: 120, Zones: []int64{10}, ZonesKnown: true, Rating: 3.0}},
		Suppliers: baseSuppliers(),
		Open:      []core.Round{{ID: 101, StoreID: 1, HighBid: 0, EndsAtMs: 110_000, Open: true}},
	}

	actions, wake := s.Act(obs)
	if len(actions) != 0 {
		t.Fatalf("expected no early bid outside snipe window, got %+v", actions)
	}
	if wake <= obs.NowMs || wake >= 110_000 {
		t.Fatalf("expected wakeAtMs in (NowMs, EndsAtMs), got %d", wake)
	}
}

func TestPlayingSignsContractAndSetsPrice(t *testing.T) {
	s, err := core.New("vanilla-gemini", nil, 1)
	if err != nil {
		t.Fatalf("core.New failed: %v", err)
	}

	obs := &core.Obs{
		Why:     core.WhyTick,
		Phase:   core.Playing,
		Tick:    0,
		NowMs:   200_000,
		Me:      "HouseGemini",
		Balance: 80_000,
		Set: core.Settings{
			StartingBalance: 100_000,
			PlayingTicks:    50,
			MaxContractDur:  5,
		},
		Zones: []core.Zone{
			{ID: 10, Name: "North", Population: 300, Stores: []int64{1, 2}},
		},
		Stores: []core.Store{
			{ID: 1, Name: "Outpost A", Shelf: 120, Zones: []int64{10}, ZonesKnown: true, Owner: "HouseGemini", Rating: 3.0},
			{ID: 2, Name: "Outpost B", Shelf: 120, Zones: []int64{10}, ZonesKnown: true, Owner: "Rival", Rating: 3.0},
		},
		Mine: []core.MyStore{
			{ID: 1, Stock: 0, Shelf: 120, Rating: 3.0, Price: -1},
		},
		Suppliers: baseSuppliers(),
	}

	actions, _ := s.Act(obs)
	var gotPrice, gotSign bool
	for _, a := range actions {
		switch a.Kind {
		case core.SetPrice:
			gotPrice = true
			if a.Store != 1 || a.Price < 1 || a.Price > 1_000_000 {
				t.Errorf("invalid SetPrice action: %+v", a)
			}
		case core.Sign:
			gotSign = true
			if a.Store != 1 || a.Qty <= 0 || a.Dur < 2 || a.Dur > 5 || a.Price < 18 {
				t.Errorf("invalid Sign action: %+v", a)
			}
		}
	}
	if !gotPrice {
		t.Errorf("expected SetPrice action in PLAYING Obs")
	}
	if !gotSign {
		t.Errorf("expected Sign action in PLAYING Obs")
	}
}

func TestDurationLimitRetryAndCancelDoomed(t *testing.T) {
	s, err := core.New("vanilla-gemini", nil, 1)
	if err != nil {
		t.Fatalf("core.New failed: %v", err)
	}

	// Simulate a DURATION_LIMIT refusal with Limit=4 and a doomed QUEUED contract.
	obs := &core.Obs{
		Why:     core.WhyResults,
		Phase:   core.Playing,
		Tick:    10,
		Me:      "HouseGemini",
		Balance: 50_000,
		Zones:   []core.Zone{{ID: 10, Population: 200, Stores: []int64{1}}},
		Stores:  []core.Store{{ID: 1, Shelf: 100, Zones: []int64{10}, ZonesKnown: true, Owner: "HouseGemini", Rating: 3.0}},
		Mine:    []core.MyStore{{ID: 1, Stock: 40, Shelf: 100, Rating: 3.0, Price: 40}},
		Contracts: []core.Contract{
			{ID: 77, SupplierID: 1, StoreID: 1, Qty: 20, Price: 19, Duration: 5, StartTick: -1, EndTick: 11, Status: core.Queued},
		},
		Suppliers: baseSuppliers(),
		Results: []core.Result{
			{
				Action: core.Action{Kind: core.Sign, Supplier: 1, Store: 1, Qty: 30, Price: 19, Dur: 5},
				OK:     false,
				Code:   "DURATION_LIMIT",
				Limit:  4,
			},
		},
	}

	actions, _ := s.Act(obs)
	var gotCancel, gotRetrySign bool
	for _, a := range actions {
		if a.Kind == core.Cancel && a.Contract == 77 {
			gotCancel = true
		}
		if a.Kind == core.Sign {
			gotRetrySign = true
			if a.Dur != 4 {
				t.Errorf("expected retry Sign with learned Dur=4, got %d", a.Dur)
			}
		}
	}
	if !gotCancel {
		t.Errorf("expected Cancel for doomed queued contract 77")
	}
	if !gotRetrySign {
		t.Errorf("expected retry Sign after DURATION_LIMIT")
	}
}
