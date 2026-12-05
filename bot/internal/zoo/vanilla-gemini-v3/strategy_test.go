package vanillageminiv3_test

import (
	"encoding/json"
	"math"
	"reflect"
	"testing"

	"hackitall/bot/internal/core"
	_ "hackitall/bot/internal/zoo/vanilla-gemini-v3"
)

func baseSuppliers() []core.Supplier {
	return []core.Supplier{
		{ID: 1, Name: "CheapDrill", Price: 18, Capacity: 500, Used: 100},
		{ID: 2, Name: "MidDrill", Price: 22, Capacity: 500, Used: 50},
		{ID: 3, Name: "ExpDrill", Price: 24, Capacity: 500, Used: 0},
	}
}

func TestRegisteredAndParams(t *testing.T) {
	for _, raw := range []json.RawMessage{
		nil,
		json.RawMessage(``),
		json.RawMessage(`null`),
		json.RawMessage(`{}`),
		json.RawMessage(`{"snipeLeadMs":200,"enableEarlyCancel":false,"enablePenProbe":false,"enableZeroStockMax":false}`),
	} {
		s, err := core.New("vanilla-gemini-v3", raw, 42)
		if err != nil {
			t.Fatalf("core.New(%q) failed: %v", string(raw), err)
		}
		if s.Name() != "vanilla-gemini-v3" {
			t.Fatalf("Name() = %q, want vanilla-gemini-v3", s.Name())
		}
	}

	if _, err := core.New("vanilla-gemini-v3", json.RawMessage(`{"noSuchField": 1}`), 42); err == nil {
		t.Fatalf("expected error for unknown JSON param field, got nil")
	}
}

func TestMissingDataNeverPanics(t *testing.T) {
	s, err := core.New("vanilla-gemini-v3", nil, 1)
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
		{Why: core.WhyResults, Phase: core.Playing, Tick: 1, Results: []core.Result{{OK: false, Code: "NETWORK"}}},
		{Why: core.WhyTick, Phase: core.Finished},
	}
	for _, obs := range cases {
		_, _ = s.Act(obs)
	}
}

func TestDeterministic(t *testing.T) {
	s1, _ := core.New("vanilla-gemini-v3", nil, 777)
	s2, _ := core.New("vanilla-gemini-v3", nil, 777)

	obs := &core.Obs{
		Why:     core.WhyAuction,
		Phase:   core.Auction,
		NowMs:   109_880,
		Me:      "HouseV3",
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

func TestZeroStockSetsMaxPriceToPreventHighKStockout(t *testing.T) {
	s, _ := core.New("vanilla-gemini-v3", nil, 1)
	obs := &core.Obs{
		Why:     core.WhyTick,
		Phase:   core.Playing,
		Tick:    1,
		Me:      "HouseV3",
		Balance: 70_000,
		Set:     core.Settings{StartingBalance: 100_000, PlayingTicks: 200, MaxContractDur: 20},
		Zones:   []core.Zone{{ID: 1, Population: 400, Stores: []int64{1, 2}}},
		Stores: []core.Store{
			{ID: 1, Shelf: 400, Zones: []int64{1}, ZonesKnown: true, Owner: "HouseV3", Rating: 3.0},
			{ID: 2, Shelf: 400, Zones: []int64{1}, ZonesKnown: true, Owner: "Rival", Rating: 3.0},
		},
		Suppliers: baseSuppliers(),
		Mine:      []core.MyStore{{ID: 1, Stock: 0, Shelf: 400, Rating: 3.0, Price: 40}},
	}

	acts, _ := s.Act(obs)
	foundMax := false
	for _, a := range acts {
		if a.Kind == core.SetPrice && a.Store == 1 && a.Price == 1_000_000 {
			foundMax = true
		}
	}
	if !foundMax {
		t.Fatalf("expected SetPrice=1_000_000 when availNext==0, got %+v", acts)
	}
}

func TestTick0SimultaneousDurationAndPenaltyProbes(t *testing.T) {
	s, _ := core.New("vanilla-gemini-v3", nil, 1)
	obs0 := &core.Obs{
		Why:     core.WhyTick,
		Phase:   core.Playing,
		Tick:    0,
		Me:      "HouseV3",
		Balance: 75_000,
		Set:     core.Settings{StartingBalance: 100_000, TickMs: 2000}, // hidden PlayingTicks & MaxContractDur
		Zones:   []core.Zone{{ID: 1, Population: 400, Stores: []int64{1, 2}}},
		Stores: []core.Store{
			{ID: 1, Shelf: 400, Zones: []int64{1}, ZonesKnown: true, Owner: "HouseV3", Rating: 3.0},
			{ID: 2, Shelf: 400, Zones: []int64{1}, ZonesKnown: true, Owner: "Rival", Rating: 3.0},
		},
		Suppliers: baseSuppliers(),
		Mine:      []core.MyStore{{ID: 1, Stock: 0, Shelf: 400, Rating: 3.0, Price: -1}},
	}

	// Step 1: emits both probe-dur (dur=99999) and probe-pen (dur=2) + tick0-protect price.
	acts0, _ := s.Act(obs0)
	var durProbe, penProbe *core.Action
	for i := range acts0 {
		if acts0[i].Tag == "probe-dur" {
			durProbe = &acts0[i]
		}
		if acts0[i].Tag == "probe-pen" {
			penProbe = &acts0[i]
		}
	}
	if durProbe == nil || durProbe.Dur != 99999 {
		t.Fatalf("expected probe-dur(99999), got %+v", acts0)
	}
	if penProbe == nil || penProbe.Dur != 2 {
		t.Fatalf("expected probe-pen(2), got %+v", acts0)
	}

	probeCost := penProbe.Price * int64(penProbe.Qty) * int64(penProbe.Dur)

	// Step 2: server refuses probe-dur with Limit=20 and accepts probe-pen (ContractID=501).
	obs1 := *obs0
	obs1.Why = core.WhyResults
	obs1.Balance = 75_000 - probeCost
	obs1.Contracts = []core.Contract{{
		ID: 501, SupplierID: penProbe.Supplier, StoreID: penProbe.Store,
		Qty: penProbe.Qty, Price: penProbe.Price, Duration: 2,
		StartTick: -1, EndTick: 2, Status: core.Queued, Tag: "probe-pen",
	}}
	obs1.Results = []core.Result{
		{Action: *durProbe, OK: false, Code: "DURATION_LIMIT", Limit: 20},
		{Action: *penProbe, OK: true, ContractID: 501},
	}
	acts1, _ := s.Act(&obs1)
	if len(acts1) != 1 || acts1[0].Kind != core.Cancel || acts1[0].Contract != 501 {
		t.Fatalf("expected isolated Cancel(501) for pen probe on slow tick, got %+v", acts1)
	}

	// Step 3: server confirms Cancel(501) with 100% penalty (0 refund!).
	obs2 := obs1
	obs2.Contracts = nil
	obs2.Balance = 75_000 - probeCost // 0 refund => 100% penalty!
	obs2.Results = []core.Result{{Action: acts1[0], OK: true}}
	acts2, _ := s.Act(&obs2)

	rep := s.(core.Reporter).Report()
	if rep["est_pen_pct"] != 100 {
		t.Fatalf("expected est_pen_pct=100 after 0-refund probe cancel, got %v", rep["est_pen_pct"])
	}
	signed := false
	for _, a := range acts2 {
		if a.Kind == core.Sign {
			signed = true
			if a.Dur > 8 {
				t.Fatalf("expected safe starter dur<=8 on tick 0 at pen=100%%, got dur=%d", a.Dur)
			}
		}
	}
	if !signed {
		t.Fatalf("expected real supply Sign actions after probes completed, got %+v", acts2)
	}
}

func TestEndTickMinus1CancelAndSameTickFreedSlotRenewal(t *testing.T) {
	s, _ := core.New("vanilla-gemini-v3", nil, 1)
	obs := &core.Obs{
		Why:     core.WhyTick,
		Phase:   core.Playing,
		Tick:    4,
		Me:      "HouseV3",
		Balance: 50_000,
		Set:     core.Settings{StartingBalance: 100_000, PlayingTicks: 50, MaxContractDur: 5},
		Zones:   []core.Zone{{ID: 1, Population: 300, Stores: []int64{1, 2}}},
		Stores: []core.Store{
			{ID: 1, Shelf: 400, Zones: []int64{1}, ZonesKnown: true, Owner: "HouseV3", Rating: 3.0},
			{ID: 2, Shelf: 400, Zones: []int64{1}, ZonesKnown: true, Owner: "Rival", Rating: 3.0},
		},
		// CheapDrill is 100% full right now (Used==Capacity==500), holding our active contract!
		Suppliers: []core.Supplier{
			{ID: 1, Name: "CheapDrill", Price: 18, Capacity: 500, Used: 500},
			{ID: 2, Name: "ExpDrill", Price: 24, Capacity: 500, Used: 0},
		},
		// Store has 1-tick shelf buffer (stock=110 >= demand~85), active contract at EndTick=5 (o.Tick+1).
		Mine: []core.MyStore{{ID: 1, Stock: 110, Shelf: 400, Rating: 3.0, Price: 40}},
		Contracts: []core.Contract{
			{ID: 77, SupplierID: 1, StoreID: 1, Qty: 100, Price: 19, Duration: 5, StartTick: 1, EndTick: 5, Status: core.Active},
		},
	}

	acts, _ := s.Act(obs)
	cancelIdx := -1
	renewOnCheapIdx := -1
	for i, a := range acts {
		if a.Kind == core.Cancel && a.Contract == 77 {
			cancelIdx = i
		}
		if a.Kind == core.Sign && a.Supplier == 1 {
			renewOnCheapIdx = i
		}
	}
	if cancelIdx < 0 {
		t.Fatalf("expected EndTick-1 Cancel(77) when 1-tick buffer covers next tick, got %+v", acts)
	}
	if renewOnCheapIdx <= cancelIdx {
		t.Fatalf("expected same-tick Sign on freed CheapDrill(1) AFTER Cancel(77), got %+v", acts)
	}
}

func TestAuctionWhaleExclusionAndAntiDNQDesperate2Stage(t *testing.T) {
	s, _ := core.New("vanilla-gemini-v3", nil, 1)

	stores := make([]core.Store, 24)
	for i := 0; i < 24; i++ {
		stores[i] = core.Store{ID: int64(i + 1), Shelf: 350, Zones: []int64{int64(i%8 + 1)}, ZonesKnown: true, Rating: 3.0}
	}
	zones := make([]core.Zone, 8)
	for i := 0; i < 8; i++ {
		zones[i] = core.Zone{ID: int64(i + 1), Population: 350, Stores: []int64{int64(i + 1), int64(i + 9), int64(i + 17)}}
	}
	teams := make([]core.Team, 20)
	teams[0] = core.Team{Name: "HouseV3", Balance: 100_000, Stores: 0}
	for i := 1; i < 20; i++ {
		st := 1
		if i <= 4 {
			st = 0
		}
		teams[i] = core.Team{Name: "Rival" + string(rune('A'+i)), Balance: 70_000, Stores: st}
	}
	closed := make([]core.Round, 20)
	for i := 0; i < 20; i++ {
		closed[i] = core.Round{ID: int64(i + 1), StoreID: int64(i + 1), Winner: "RivalB", PricePaid: 10_000}
	}

	// Desperate (owned==0, unopened==3 <= despThresh) on a 2s arena round:
	// should fire Stage 1 well before the final 100ms window!
	obs := &core.Obs{
		Why:       core.WhyAuction,
		Phase:     core.Auction,
		NowMs:     101_350, // 650ms left in a 2000ms round!
		Me:        "HouseV3",
		Balance:   100_000,
		Set:       core.Settings{StartingBalance: 100_000, RoundSeconds: 2, BidCooldownMs: 500, MaxStores: 2, MinBid: 1, MaxBid: 1_000_000},
		Zones:     zones,
		Stores:    stores,
		Suppliers: baseSuppliers(),
		Teams:     teams,
		Closed:    closed,
		Open:      []core.Round{{ID: 21, StoreID: 21, HighBid: 500, Leader: "RivalC", EndsAtMs: 102_000, Open: true}},
	}

	acts, wake := s.Act(obs)
	bidFound := false
	for _, a := range acts {
		if a.Kind == core.Bid && a.Round == 21 {
			bidFound = true
			if a.Amount <= 500 || a.Amount > 50_000 {
				t.Fatalf("unexpected desperate stage-1 bid amount %d", a.Amount)
			}
		}
	}
	if !bidFound {
		t.Fatalf("expected desperate stage-1 bid in 2s arena round at 650ms remaining, got acts=%+v wake=%d", acts, wake)
	}
}

func TestHighKStockoutCalibrationAndRecovery(t *testing.T) {
	s, _ := core.New("vanilla-gemini-v3", nil, 1)
	sups := []core.Supplier{{ID: 1, Price: 20, Capacity: 500, Used: 0}}
	zones := []core.Zone{{ID: 1, Population: 200, Stores: []int64{1, 2}}}
	stores := []core.Store{
		{ID: 1, Shelf: 400, Zones: []int64{1}, ZonesKnown: true, Owner: "HouseV3", Rating: 3.0},
		{ID: 2, Shelf: 400, Zones: []int64{1}, ZonesKnown: true, Owner: "Rival", Rating: 3.0},
	}

	// Tick 2: avail=60 at price=40, true k=4.0 => true res=80 => willing=75 > 60 => stockout!
	obs2 := &core.Obs{
		Why: core.WhyTick, Phase: core.Playing, Tick: 2, Me: "HouseV3", Balance: 80_000,
		Set:       core.Settings{StartingBalance: 100_000, PlayingTicks: 200, MaxContractDur: 20},
		Zones:     zones, Stores: stores, Suppliers: sups,
		Mine:      []core.MyStore{{ID: 1, Stock: 60, Shelf: 400, Rating: 3.0, Price: 40}},
	}
	_, _ = s.Act(obs2)

	// Tick 3: stock dropped to 0, rating dropped by -0.01 (stockout below 80% target).
	obs3 := *obs2
	obs3.Tick = 3
	obs3.Mine = []core.MyStore{{ID: 1, Stock: 0, Shelf: 400, Rating: 2.990, Price: 40}}
	_, _ = s.Act(&obs3)

	rep := s.(core.Reporter).Report()
	if rep["est_k"] <= core.DefElasticityK {
		t.Fatalf("expected est_k to rise above default 3.0 on unexpected stockout, got %v", rep["est_k"])
	}
	if math.IsNaN(rep["est_k"]) || math.IsNaN(rep["est_d"]) {
		t.Fatalf("NaN in calibrated params: %+v", rep)
	}
}
