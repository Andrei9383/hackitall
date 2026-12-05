package vanillagpt

import (
	"testing"

	"hackitall/bot/internal/core"
)

func newHouse(t *testing.T) core.Strategy {
	t.Helper()
	house, err := core.New("vanilla-gpt", nil, 1)
	if err != nil {
		t.Fatal(err)
	}
	return house
}

func TestAuctionTimerAndStaleLeader(t *testing.T) {
	house := newHouse(t)
	o := core.Obs{
		Phase: core.Auction, Me: "Ours", NowMs: 1000, Balance: 40_000,
		Set:   core.Settings{StartingBalance: 40_000, PlayingTicks: 50, MaxStores: 1, MinBid: 100},
		Open:  []core.Round{{ID: 2, StoreID: 3, Open: true, EndsAtMs: 4000, HighBid: 500, Leader: "Rival"}},
		Zones: []core.Zone{{ID: 1, Population: 300, Stores: []int64{3}}},
		Stores: []core.Store{
			{ID: 3, Shelf: 500, ZonesKnown: true, Rating: 3},
		},
	}
	actions, wake := house.Act(&o)
	if len(actions) != 0 || wake <= o.NowMs || wake >= o.Open[0].EndsAtMs {
		t.Fatalf("expected a bid timer before close, got %v at %d", actions, wake)
	}
	o.NowMs, o.Why = wake, core.WhyTimer
	actions, _ = house.Act(&o)
	if len(actions) != 1 || actions[0].Kind != core.Bid || actions[0].Amount <= 500 || actions[0].Amount >= o.Balance {
		t.Fatalf("expected one affordable bid over the high bid, got %v", actions)
	}

	o.Why = core.WhyResults
	o.Results = []core.Result{{Action: actions[0], OK: true}}
	actions, _ = house.Act(&o)
	if len(actions) != 0 {
		t.Fatalf("accepted bid was repeated against a stale snapshot: %v", actions)
	}
}

func marketFixture() core.Obs {
	return core.Obs{
		Phase: core.Playing, Me: "Ours", Balance: 10_000,
		Set:       core.Settings{PlayingTicks: 50, MaxContractDur: 5},
		Zones:     []core.Zone{{ID: 1, Population: 160, Stores: []int64{1}}},
		Stores:    []core.Store{{ID: 1, Shelf: 180, Rating: 3, Owner: "Ours", PublicPrice: -1}},
		Mine:      []core.MyStore{{ID: 1, Shelf: 180, Rating: 3, Price: -1}},
		Suppliers: []core.Supplier{{ID: 1, Price: 20, Capacity: 200}},
	}
}

func TestBootstrapKeepsCashAndSkipsUselessContracts(t *testing.T) {
	house := newHouse(t)
	o := marketFixture()
	actions, _ := house.Act(&o)
	if len(actions) < 2 || actions[0].Kind != core.SetPrice || actions[0].Price < 60 {
		t.Fatalf("expected a protective price followed by supply: %v", actions)
	}
	var cost int64
	for _, action := range actions[1:] {
		if action.Kind != core.Sign || action.Dur < 2 || action.Dur > 5 || action.Qty > 180 {
			t.Fatalf("unexpected bootstrap action: %+v", action)
		}
		cost += action.Price * int64(action.Qty) * int64(action.Dur)
	}
	if cost > o.Balance {
		t.Fatalf("spent %d from a %d balance", cost, o.Balance)
	}
	o.Why = core.WhyResults
	o.Results = []core.Result{{Action: actions[1], Code: "NETWORK"}}
	if again, _ := house.Act(&o); len(again) != 0 {
		t.Fatalf("network failure repeated a purchase in the same tick: %v", again)
	}
}

func TestDurationProbeRecoversWithinTick(t *testing.T) {
	house := newHouse(t)
	o := marketFixture()
	o.Set = core.Settings{}
	actions, _ := house.Act(&o)
	probe := actions[len(actions)-1]
	if probe.Kind != core.Sign || probe.Price != 20 || probe.Qty != 1 || probe.Dur <= 100_000 {
		t.Fatalf("unexpected cap probe: %+v", probe)
	}
	o.Why = core.WhyResults
	o.Results = []core.Result{{Action: probe, Code: "DURATION_LIMIT", Limit: 3}}
	actions, _ = house.Act(&o)
	for _, action := range actions {
		if action.Kind == core.Sign && action.Dur >= 2 && action.Dur <= 3 {
			return
		}
	}
	t.Fatalf("expected to fund supply immediately after learning the cap: %v", actions)
}

func TestRefillAfterMissedActivation(t *testing.T) {
	house := newHouse(t)
	o := marketFixture()
	o.Tick = 8
	o.Contracts = []core.Contract{{
		ID: 4, StoreID: 1, SupplierID: 1, Status: core.Queued, Price: 20, Qty: 60, Duration: 5, EndTick: 12,
	}}
	actions, _ := house.Act(&o)
	cancel := actions[len(actions)-1]
	if cancel.Kind != core.Cancel || cancel.Contract != 4 {
		t.Fatalf("expected queued deposit back before replacement: %v", actions)
	}
	o.Contracts = nil
	o.Why = core.WhyResults
	o.Results = []core.Result{{Action: cancel, OK: true}}
	actions, _ = house.Act(&o)
	for _, action := range actions {
		if action.Kind == core.Sign && action.Price > 20 {
			return
		}
	}
	t.Fatalf("expected replacement with a higher queue offer: %v", actions)
}

func TestFinalTickPricesRemainingStockAndSkipsOrders(t *testing.T) {
	house := newHouse(t)
	o := marketFixture()
	o.Tick = 49
	o.Mine[0].Price = 60
	o.Contracts = []core.Contract{{
		ID: 3, StoreID: 1, SupplierID: 1, Status: core.Active, Price: 20, Qty: 65, StartTick: 45, EndTick: 50,
	}}
	actions, _ := house.Act(&o)
	if len(actions) != 1 || actions[0].Kind != core.SetPrice || actions[0].Price <= 20 || actions[0].Price >= 60 {
		t.Fatalf("expected one profitable retail price for the delivery still due: %v", actions)
	}
	o.Phase = core.Finished
	if final, wake := house.Act(&o); len(final) != 0 || wake != 0 {
		t.Fatalf("acted after finish: %v at %d", final, wake)
	}
}
