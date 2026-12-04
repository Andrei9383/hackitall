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
	o.Set.PlayingTicks = 50
	o.Mine = []core.MyStore{{ID: 11, Stock: 0, Shelf: 200, Rating: 3, Price: -1}}
	acts, _ := s.Act(&o)
	var priced, signed bool
	for _, a := range acts {
		switch a.Kind {
		case core.SetPrice:
			// empty shelf and nothing delivering next tick: closed, so the empty shelf is not a stockout
			priced = a.Store == 11 && a.Price == closedPrice
		case core.Sign:
			signed = a.Store == 11 && a.Supplier == 100 && a.Qty > 0 && a.Qty <= 200 && a.Price == 20 && a.Dur >= 2
		}
	}
	if !priced || !signed {
		t.Fatalf("want a closed price and a contract for store 11, got %+v", acts)
	}
	// A refused duration teaches the cap.
	o.Why = core.WhyResults
	o.Results = []core.Result{{Action: core.Action{Kind: core.Sign}, Code: "DURATION_LIMIT", Limit: 3}}
	s.Act(&o)
	if s.maxDur != 3 {
		t.Fatalf("duration cap not learned: %d", s.maxDur)
	}

	// Next tick: stock on the shelf, the contract active. A real price, between cost and reservation (60).
	o.Why, o.Tick, o.Results = core.WhyTick, 1, nil
	o.Mine[0].Stock, o.Mine[0].Price = 150, closedPrice
	o.Contracts = []core.Contract{{ID: 1, SupplierID: 100, StoreID: 11, Qty: 150, Price: 20, Duration: 5,
		StartTick: 1, EndTick: 5, Status: core.Active}}
	acts, _ = s.Act(&o)
	priced = false
	for _, a := range acts {
		if a.Kind == core.SetPrice && a.Store == 11 && a.Price > 20 && a.Price < 60 {
			priced = true
		}
	}
	if !priced {
		t.Fatalf("want a selling price for store 11, got %+v", acts)
	}
}

func TestStockLimitedPriceIsHigher(t *testing.T) {
	s, _ := New(nil, 1)
	o := world()
	o.Stores[1].Owner, o.Stores[0].Owner = "us", "them"
	o.Phase, o.Tick, o.Set.PlayingTicks = core.Playing, 10, 50
	o.Mine = []core.MyStore{{ID: 11, Stock: 0, Shelf: 200, Rating: 3, Price: 40}}
	m := s.newMarket(&o)
	sm := m.stores[11]
	pAmple, wAmple := s.choosePrice(m, sm, 1<<30, m.cost)
	pShort, _ := s.choosePrice(m, sm, int(wAmple/3), m.cost)
	if pShort <= pAmple {
		t.Fatalf("scarce stock should raise the price: ample %d, short %d", pAmple, pShort)
	}
}

func TestRivalsLowerThePrice(t *testing.T) {
	s, _ := New(nil, 1)
	o := world()
	o.Phase, o.Tick, o.Set.PlayingTicks = core.Playing, 10, 200
	o.Mine = []core.MyStore{{ID: 10, Stock: 0, Shelf: 200, Rating: 3, Price: 40}}
	o.Stores[0].Owner = "us"
	m := s.newMarket(&o)
	pAlone, _ := s.choosePrice(m, m.stores[10], 1<<30, m.cost)
	o.Stores[1].Owner = "them" // a rival in zone A: rating now wins customers
	m = s.newMarket(&o)
	pRival, _ := s.choosePrice(m, m.stores[10], 1<<30, m.cost)
	if pRival >= pAlone {
		t.Fatalf("a rival should make us price lower for rating: alone %d, rival %d", pAlone, pRival)
	}
}

func TestCancelsStuckContract(t *testing.T) {
	s, _ := New(nil, 1)
	o := world()
	o.Stores[1].Owner = "us"
	o.Why, o.Phase, o.Tick, o.Set.PlayingTicks = core.WhyTick, core.Playing, 6, 50
	o.Mine = []core.MyStore{{ID: 11, Stock: 50, Shelf: 200, Rating: 3, Price: 40}}
	// submitted at tick 4 (end 9, duration 5): it had its chance at tick 5 and is still queued
	o.Contracts = []core.Contract{{ID: 9, SupplierID: 100, StoreID: 11, Qty: 100, Price: 20, Duration: 5,
		StartTick: -1, EndTick: 9, Status: core.Queued}}
	acts, _ := s.Act(&o)
	var cancelled bool
	for _, a := range acts {
		if a.Kind == core.Cancel && a.Contract == 9 {
			cancelled = true
		}
		if a.Kind == core.Sign && a.Supplier == 100 {
			t.Fatalf("the blocked supplier must be avoided: %+v", a)
		}
	}
	if !cancelled {
		t.Fatalf("want the stuck contract cancelled, got %+v", acts)
	}
}

func TestUnknownParam(t *testing.T) {
	if _, err := New(json.RawMessage(`{"nope":1}`), 1); err == nil {
		t.Fatal("unknown field must be an error")
	}
}

func TestSecondStoreInOurZoneIsWorthLess(t *testing.T) {
	s, _ := New(nil, 1)
	o := world()
	o.Phase = core.Auction
	o.Stores[0].Owner = "us" // we hold store 10, alone in zone A
	av := s.newAuctionView(&o, 1)
	same := s.storeValueIn(&o, o.Stores[1], av)  // 11: zone A (ours) + zone B
	other := s.storeValueIn(&o, o.Stores[2], av) // 12: zone B only
	if same >= s.storeValue(&o, o.Stores[1]) {
		t.Fatalf("a store in a zone we serve should be worth less than v1's estimate: %v", same)
	}
	o.Zones[0].Population = 100_000 // zone A is huge, yet store 11 adds little there
	if v := s.storeValueIn(&o, o.Stores[1], av); v > 2*other+1 {
		t.Fatalf("store 11 should mostly be valued for zone B: %v vs %v", v, other)
	}
}
