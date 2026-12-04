package vanillageminiv2_test

import (
	"encoding/json"
	"math"
	"reflect"
	"testing"

	"hackitall/bot/internal/core"
	_ "hackitall/bot/internal/zoo/vanilla-gemini-v2"
)

func baseSuppliers() []core.Supplier {
	return []core.Supplier{
		{ID: 1, Name: "CheapDrill", Price: 18, Capacity: 500, Used: 100},
		{ID: 2, Name: "MidDrill", Price: 22, Capacity: 500, Used: 50},
		{ID: 3, Name: "ExpDrill", Price: 24, Capacity: 500, Used: 0},
	}
}

func TestRegisteredAndParams(t *testing.T) {
	for _, raw := range []json.RawMessage{nil, json.RawMessage(``), json.RawMessage(`null`), json.RawMessage(`{}`), json.RawMessage(`{"snipeLeadMs":200,"enableEarlyCancel":false}`)} {
		s, err := core.New("vanilla-gemini-v2", raw, 42)
		if err != nil {
			t.Fatalf("core.New(%q) failed: %v", string(raw), err)
		}
		if s.Name() != "vanilla-gemini-v2" {
			t.Fatalf("Name() = %q, want vanilla-gemini-v2", s.Name())
		}
	}

	if _, err := core.New("vanilla-gemini-v2", json.RawMessage(`{"noSuchField": 1}`), 42); err == nil {
		t.Fatalf("expected error for unknown JSON param field, got nil")
	}
}

func TestMissingDataNeverPanics(t *testing.T) {
	s, err := core.New("vanilla-gemini-v2", nil, 1)
	if err != nil {
		t.Fatalf("core.New failed: %v", err)
	}
	cases := []*core.Obs{
		nil,
		{Why: core.WhyStart, Phase: core.Lobby},
		{Why: core.WhyAuction, Phase: core.Auction},
		{Why: core.WhyAuction, Phase: core.Auction, Open: []core.Round{{ID: 1, StoreID: 99, Open: true}}},
		{Why: core.WhyTick, Phase: core.Playing, Tick: 0, Mine: []core.MyStore{{ID: 1, Price: -1}}},
		{Why: core.WhyTick, Phase: core.Playing, Tick: 1, Mine: []core.MyStore{{ID: 1, Stock: 10, Price: 30}}},
		{Why: core.WhyTick, Phase: core.Finished},
	}
	for i, obs := range cases {
		acts, _ := s.Act(obs)
		_ = acts
		_ = i
	}
}

func TestDeterministic(t *testing.T) {
	s1, _ := core.New("vanilla-gemini-v2", nil, 777)
	s2, _ := core.New("vanilla-gemini-v2", nil, 777)

	obs := &core.Obs{
		Why:     core.WhyAuction,
		Phase:   core.Auction,
		NowMs:   109_880,
		Me:      "HouseV2",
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
			{ID: 1, Population: 400, Stores: []int64{1, 2}},
			{ID: 2, Population: 350, Stores: []int64{1, 3}},
		},
		Stores: []core.Store{
			{ID: 1, Shelf: 400, Zones: []int64{1, 2}, ZonesKnown: true, Rating: 3.0},
			{ID: 2, Shelf: 300, Zones: []int64{1}, ZonesKnown: true, Rating: 3.0},
			{ID: 3, Shelf: 300, Zones: []int64{2}, ZonesKnown: true, Rating: 3.0},
		},
		Suppliers: baseSuppliers(),
		Open:      []core.Round{{ID: 10, StoreID: 1, HighBid: 500, Leader: "Rival", EndsAtMs: 110_000, Open: true}},
	}

	a1, w1 := s1.Act(obs)
	a2, w2 := s2.Act(obs)
	if !reflect.DeepEqual(a1, a2) || w1 != w2 {
		t.Fatalf("non-deterministic output: (%+v, %d) vs (%+v, %d)", a1, w1, a2, w2)
	}
}

func TestAuctionSelectivePatienceAndSuperStoreSnipe(t *testing.T) {
	s, _ := core.New("vanilla-gemini-v2", nil, 1)

	// Build a 20-store map with 1 weak 1-zone store and 1 strong 2-zone super-store.
	stores := make([]core.Store, 20)
	stores[0] = core.Store{ID: 1, Name: "WeakStore", Shelf: 220, Zones: []int64{1}, ZonesKnown: true, Rating: 3.0}
	stores[1] = core.Store{ID: 2, Name: "SuperStore", Shelf: 440, Zones: []int64{2, 3}, ZonesKnown: true, Rating: 3.0}
	for i := 2; i < 20; i++ {
		stores[i] = core.Store{ID: int64(i + 1), Name: "Other", Shelf: 310, Rating: 3.0}
	}
	zones := []core.Zone{
		{ID: 1, Population: 200, Stores: []int64{1}},
		{ID: 2, Population: 450, Stores: []int64{2}},
		{ID: 3, Population: 400, Stores: []int64{2}},
		{ID: 4, Population: 350},
		{ID: 5, Population: 350},
		{ID: 6, Population: 350},
	}

	// Early in auction: should PASS on WeakStore even inside snipe window.
	weakObs := &core.Obs{
		Why:       core.WhyAuction,
		Phase:     core.Auction,
		NowMs:     109_900,
		Me:        "HouseV2",
		Balance:   100_000,
		Set:       core.Settings{StartingBalance: 100_000, RoundSeconds: 10, BidCooldownMs: 500, MaxStores: 2, PlayingTicks: 300},
		Zones:     zones,
		Stores:    stores,
		Suppliers: baseSuppliers(),
		Open:      []core.Round{{ID: 101, StoreID: 1, HighBid: 50, Leader: "Rival", EndsAtMs: 110_000, Open: true}},
	}
	acts, _ := s.Act(weakObs)
	if len(acts) != 0 {
		t.Fatalf("expected selective patience to skip weak store early, got %+v", acts)
	}

	// SuperStore before snipe window: should schedule wakeAtMs and not bid early.
	superEarly := *weakObs
	superEarly.NowMs = 100_000
	superEarly.Open = []core.Round{{ID: 102, StoreID: 2, HighBid: 50, Leader: "Rival", EndsAtMs: 110_000, Open: true}}
	acts, wake := s.Act(&superEarly)
	if len(acts) != 0 {
		t.Fatalf("expected no early bid on super store before snipe window, got %+v", acts)
	}
	if wake <= superEarly.NowMs || wake >= 110_000 {
		t.Fatalf("expected wake in (NowMs, EndsAtMs), got %d", wake)
	}

	// SuperStore inside snipe window: should bid aggressively above HighBid.
	superSnipe := superEarly
	superSnipe.NowMs = wake
	acts, _ = s.Act(&superSnipe)
	if len(acts) != 1 || acts[0].Kind != core.Bid || acts[0].Round != 102 || acts[0].Amount <= 50 {
		t.Fatalf("expected snipe bid on super store, got %+v", acts)
	}
}

func TestTick0DurationProbeAndRetry(t *testing.T) {
	s, _ := core.New("vanilla-gemini-v2", nil, 1)

	// Hidden ticks and hidden MaxContractDur: tick 0 should send a zero-cost duration probe.
	obs0 := &core.Obs{
		Why:       core.WhyTick,
		Phase:     core.Playing,
		Tick:      0,
		Me:        "HouseV2",
		Balance:   80_000,
		Set:       core.Settings{StartingBalance: 100_000}, // PlayingTicks=0, MaxContractDur=0
		Zones:     []core.Zone{{ID: 1, Population: 400, Stores: []int64{1, 2}}},
		Stores:    []core.Store{{ID: 1, Shelf: 400, Zones: []int64{1}, ZonesKnown: true, Owner: "HouseV2", Rating: 3.0}, {ID: 2, Shelf: 400, Zones: []int64{1}, ZonesKnown: true, Owner: "Rival", Rating: 3.0}},
		Mine:      []core.MyStore{{ID: 1, Stock: 0, Shelf: 400, Rating: 3.0, Price: -1}},
		Suppliers: baseSuppliers(),
	}
	acts, _ := s.Act(obs0)
	var gotProbe, gotProtectPrice bool
	for _, a := range acts {
		if a.Kind == core.Sign && a.Dur == 99999 && a.Qty == 1 {
			gotProbe = true
		}
		if a.Kind == core.SetPrice && a.Price >= 60 {
			gotProtectPrice = true
		}
	}
	if !gotProbe || !gotProtectPrice {
		t.Fatalf("expected tick-0 probe Sign(dur=99999,qty=1) and protect price, got %+v", acts)
	}

	// Now deliver DURATION_LIMIT with Limit=30 on tick 0: should immediately sign real dur=30 contracts!
	obsRes := *obs0
	obsRes.Why = core.WhyResults
	obsRes.Results = []core.Result{{
		Action: core.Action{Kind: core.Sign, Supplier: 1, Store: 1, Qty: 1, Price: 18, Dur: 99999},
		OK:     false,
		Code:   "DURATION_LIMIT",
		Limit:  30,
	}}
	acts, _ = s.Act(&obsRes)
	var signedReal bool
	for _, a := range acts {
		if a.Kind == core.Sign && a.Qty > 1 && a.Dur <= 30 && a.Dur >= 3 {
			signedReal = true
		}
	}
	if !signedReal {
		t.Fatalf("expected immediate real Sign after learning MaxContractDur=30, got %+v", acts)
	}
}

func TestEarlyCancelAtEndTickMinus1AndOverlapRenewal(t *testing.T) {
	s, _ := core.New("vanilla-gemini-v2", nil, 1)

	// At tick 3 (EndTick-2 for a dur=5 contract ending at tick 5), should overlap-renew.
	obs3 := &core.Obs{
		Why:       core.WhyTick,
		Phase:     core.Playing,
		Tick:      3,
		Me:        "HouseV2",
		Balance:   80_000,
		Set:       core.Settings{StartingBalance: 100_000, PlayingTicks: 50, MaxContractDur: 5},
		Zones:     []core.Zone{{ID: 1, Population: 300, Stores: []int64{1, 2}}},
		Stores:    []core.Store{{ID: 1, Shelf: 300, Zones: []int64{1}, ZonesKnown: true, Owner: "HouseV2", Rating: 3.0}, {ID: 2, Shelf: 300, Zones: []int64{1}, ZonesKnown: true, Owner: "Rival", Rating: 3.0}},
		Mine:      []core.MyStore{{ID: 1, Stock: 40, Shelf: 300, Rating: 3.0, Price: 42}},
		Contracts: []core.Contract{{ID: 10, SupplierID: 1, StoreID: 1, Qty: 80, Price: 19, Duration: 5, StartTick: 1, EndTick: 5, Status: core.Active}},
		Suppliers: baseSuppliers(),
	}
	acts, _ := s.Act(obs3)
	var renewedEarly bool
	for _, a := range acts {
		if a.Kind == core.Sign && a.Store == 1 && a.Qty > 0 {
			renewedEarly = true
		}
	}
	if !renewedEarly {
		t.Fatalf("expected overlap renewal Sign at EndTick-2, got %+v", acts)
	}

	// At tick 4 (EndTick-1), with the replacement now ACTIVE, should cancel contract 10 for the 1.6x refund!
	obs4 := *obs3
	obs4.Tick = 4
	obs4.Contracts = []core.Contract{
		{ID: 10, SupplierID: 1, StoreID: 1, Qty: 80, Price: 19, Duration: 5, StartTick: 1, EndTick: 5, Status: core.Active},
		{ID: 11, SupplierID: 1, StoreID: 1, Qty: 80, Price: 19, Duration: 5, StartTick: 4, EndTick: 8, Status: core.Active},
	}
	acts, _ = s.Act(&obs4)
	var cancelledOld bool
	for _, a := range acts {
		if a.Kind == core.Cancel && a.Contract == 10 {
			cancelledOld = true
		}
	}
	if !cancelledOld {
		t.Fatalf("expected Cancel of contract 10 at EndTick-1, got %+v", acts)
	}
}

func TestEndOfGameOptimalDurRemPlusOne(t *testing.T) {
	s, _ := core.New("vanilla-gemini-v2", nil, 1)

	// At tick 47 of a 50-tick game (rem=3, maxDur=5): optimal dur is rem+1 = 4 (keeps contract alive at T=50!).
	obs := &core.Obs{
		Why:       core.WhyTick,
		Phase:     core.Playing,
		Tick:      47,
		Me:        "HouseV2",
		Balance:   100_000,
		Set:       core.Settings{StartingBalance: 100_000, PlayingTicks: 50, MaxContractDur: 5},
		Zones:     []core.Zone{{ID: 1, Population: 300, Stores: []int64{1}}},
		Stores:    []core.Store{{ID: 1, Shelf: 300, Zones: []int64{1}, ZonesKnown: true, Owner: "HouseV2", Rating: 3.0}},
		Mine:      []core.MyStore{{ID: 1, Stock: 0, Shelf: 300, Rating: 3.0, Price: 42}},
		Suppliers: baseSuppliers(),
	}
	acts, _ := s.Act(obs)
	var gotDur4 bool
	for _, a := range acts {
		if a.Kind == core.Sign && a.Dur == 4 {
			gotDur4 = true
		}
	}
	if !gotDur4 {
		t.Fatalf("expected Sign with dur=rem+1=4 at tick 47/50, got %+v", acts)
	}
}

func TestDemandCalibrationAdaptsToCustomDK(t *testing.T) {
	s, _ := core.New("vanilla-gemini-v2", nil, 1)
	rep := s.(core.Reporter)

	// True hidden params: d=2.2, k=4.0, avgSup=20 => R=80.
	sups := []core.Supplier{{ID: 1, Price: 20, Capacity: 500, Used: 0}}
	zones := []core.Zone{{ID: 1, Population: 100, Stores: []int64{1}}}
	stores := []core.Store{{ID: 1, Shelf: 500, Zones: []int64{1}, ZonesKnown: true, Owner: "HouseV2", Rating: 3.0}}

	// Feed 3 ticks of exact sales at distinct prices (30, 40, 50) with ample shelf stock.
	stock := 400
	prices := []int64{30, 40, 50}
	for tick := int64(1); tick <= 3; tick++ {
		p := prices[tick-1]
		obs := &core.Obs{
			Why:       core.WhyTick,
			Phase:     core.Playing,
			Tick:      tick,
			Me:        "HouseV2",
			Balance:   100_000,
			Set:       core.Settings{StartingBalance: 100_000, PlayingTicks: 50, MaxContractDur: 5},
			Zones:     zones,
			Stores:    stores,
			Mine:      []core.MyStore{{ID: 1, Stock: stock, Shelf: 500, Rating: 3.0, Price: p}},
			Suppliers: sups,
		}
		acts, _ := s.Act(obs)
		// Apply the price the bot chose for the NEXT tick, or simulate sales at chosen price.
		nextP := p
		for _, a := range acts {
			if a.Kind == core.SetPrice && a.Store == 1 {
				nextP = a.Price
			}
		}
		sold := core.WillingDemand(100, 2.2, nextP, 80.0)
		if sold > stock {
			sold = stock
		}
		stock -= sold
	}
	// One more tick to let tick 3's sales be observed.
	obsFinal := &core.Obs{
		Why:       core.WhyTick,
		Phase:     core.Playing,
		Tick:      4,
		Me:        "HouseV2",
		Balance:   100_000,
		Set:       core.Settings{StartingBalance: 100_000, PlayingTicks: 50, MaxContractDur: 5},
		Zones:     zones,
		Stores:    stores,
		Mine:      []core.MyStore{{ID: 1, Stock: stock, Shelf: 500, Rating: 3.0, Price: 45}},
		Suppliers: sups,
	}
	s.Act(obsFinal)

	metrics := rep.Report()
	if math.Abs(metrics["est_d"]-2.2) > 0.35 || math.Abs(metrics["est_k"]-4.0) > 0.50 {
		t.Fatalf("calibration failed to adapt toward (d=2.2, k=4.0): got est_d=%.2f, est_k=%.2f", metrics["est_d"], metrics["est_k"])
	}
}
