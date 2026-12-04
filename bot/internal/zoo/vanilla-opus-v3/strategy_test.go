package vanillaopusv3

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
		if a.Kind == core.Sign && a.Supplier == 100 && a.Price <= 20 && a.Tag != probeDurTag && a.Tag != probePenTag {
			t.Fatalf("the supplier must be avoided or offered more: %+v", a)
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

// playing: tick t of a 50-tick game, we own store 11 (zones A and B) with stock, the duration cap known.
func playing(t int64) core.Obs {
	o := world()
	o.Stores[1].Owner = "us"
	o.Stores[0].Owner = "them"
	o.Why, o.Phase, o.Tick = core.WhyTick, core.Playing, t
	o.Set.PlayingTicks, o.Set.MaxContractDur = 50, 5
	o.Mine = []core.MyStore{{ID: 11, Stock: 60, Shelf: 200, Rating: 3, Price: 40}}
	o.Teams = []core.Team{{Name: "us", Balance: 100_000}, {Name: "them", Balance: 100_000}}
	return o
}

func hasAction(acts []core.Action, f func(core.Action) bool) bool {
	for _, a := range acts {
		if f(a) {
			return true
		}
	}
	return false
}

func TestTailCancel(t *testing.T) {
	s, _ := New(json.RawMessage(`{"penaltyProbe":false}`), 1)
	o := playing(10)
	o.Mine[0].Stock = 150
	// contract 1 delivers for the last time at tick 11; contract 2 (its replacement) already delivers then
	o.Contracts = []core.Contract{
		{ID: 1, SupplierID: 100, StoreID: 11, Qty: 60, Price: 20, Duration: 5, StartTick: 7, EndTick: 11, Status: core.Active},
		{ID: 2, SupplierID: 100, StoreID: 11, Qty: 60, Price: 20, Duration: 5, StartTick: 10, EndTick: 14, Status: core.Active},
	}
	acts, _ := s.Act(&o)
	if !hasAction(acts, func(a core.Action) bool { return a.Kind == core.Cancel && a.Contract == 1 && a.Tag == "tail" }) {
		t.Fatalf("want contract 1 cancelled before its last delivery, got %+v", acts)
	}
	if hasAction(acts, func(a core.Action) bool { return a.Kind == core.Cancel && a.Contract == 2 }) {
		t.Fatalf("contract 2 must stay: %+v", acts)
	}

	// Without the replacement the delivery is needed for sales: keep it.
	s, _ = New(json.RawMessage(`{"penaltyProbe":false}`), 1)
	o = playing(10)
	o.Mine[0].Stock = 0
	o.Contracts = []core.Contract{{ID: 1, SupplierID: 100, StoreID: 11, Qty: 40, Price: 20, Duration: 5,
		StartTick: 7, EndTick: 11, Status: core.Active}}
	acts, _ = s.Act(&o)
	if hasAction(acts, func(a core.Action) bool { return a.Kind == core.Cancel }) {
		t.Fatalf("the last delivery is needed: no cancel, got %+v", acts)
	}
}

func TestReplacementSignedATickEarly(t *testing.T) {
	// The contract still delivers at t+1 and t+2, which covers t+2: v2 would wait; v3 replaces it now
	// because it will trade the t+2 delivery for the refund.
	sign := func(params string) bool {
		s, _ := New(json.RawMessage(params), 1)
		o := playing(10)
		o.Contracts = []core.Contract{{ID: 1, SupplierID: 100, StoreID: 11, Qty: 200, Price: 20, Duration: 5,
			StartTick: 8, EndTick: 12, Status: core.Active}}
		acts, _ := s.Act(&o)
		return hasAction(acts, func(a core.Action) bool { return a.Kind == core.Sign && a.Store == 11 && a.Tag == "supply" })
	}
	if !sign(`{"penaltyProbe":false}`) {
		t.Fatal("want the replacement signed a tick early")
	}
	if sign(`{"penaltyProbe":false,"tailCancel":false}`) {
		t.Fatal("without the tail cancel the contract covers t+2: no sign expected")
	}
}

func TestPenaltyLearned(t *testing.T) {
	s, _ := New(nil, 1)
	o := playing(1)
	o.Balance = 50_000
	acts, _ := s.Act(&o)
	var probe core.Action
	for _, a := range acts {
		if a.Kind == core.Sign && a.Tag == probePenTag {
			probe = a
		}
	}
	if probe.Kind != core.Sign || probe.Qty <= 0 || probe.Dur < 1 || probe.Dur > 5 {
		t.Fatalf("want a penalty probe, got %+v", acts)
	}
	// All results in: every sign accepted (paid), the probe gets id 77.
	var paid int64
	var res []core.Result
	for _, a := range acts {
		r := core.Result{Action: a, OK: true}
		if a.Kind == core.Sign {
			paid += a.Price * int64(a.Qty) * int64(a.Dur)
			if a.Tag == probePenTag {
				r.ContractID = 77
			}
		}
		res = append(res, r)
	}
	o.Why, o.Results, o.Balance = core.WhyResults, res, 50_000-paid
	acts, _ = s.Act(&o)
	if !hasAction(acts, func(a core.Action) bool { return a.Kind == core.Cancel && a.Contract == 77 }) {
		t.Fatalf("want the probe cancelled at once, got %+v", acts)
	}
	// The cancel returns half the probe's cost: a 50% penalty. Sales this tick: 1,000.
	cost := probe.Price * int64(probe.Qty) * int64(probe.Dur)
	o2 := playing(2)
	o2.Results = []core.Result{{Action: acts[0], OK: true}}
	o2.Balance = 50_000 - paid + cost/2 + 1_000
	o2.Teams[0].Revenue = 1_000
	s.Act(&o2)
	if p := s.penaltyPct(); p != 50 {
		t.Fatalf("want a learned penalty of 50%%, got %d (observations %v)", p, s.penObs)
	}
}

func TestStuckContractKeptWhenPenaltyIsSteep(t *testing.T) {
	s, _ := New(json.RawMessage(`{"penaltyProbe":false}`), 1)
	s.penObs = []float64{90}
	o := playing(6)
	o.Contracts = []core.Contract{{ID: 9, SupplierID: 100, StoreID: 11, Qty: 50, Price: 20, Duration: 5,
		StartTick: -1, EndTick: 9, Status: core.Queued}}
	acts, _ := s.Act(&o)
	if hasAction(acts, func(a core.Action) bool { return a.Kind == core.Cancel && a.Contract == 9 }) {
		t.Fatalf("a 90%% penalty: keep waiting, got %+v", acts)
	}
	if !hasAction(acts, func(a core.Action) bool { return a.Kind == core.Sign && a.Store == 11 && a.Tag == "supply" }) {
		t.Fatalf("the stuck contract must not count as supply, got %+v", acts)
	}
}

func TestAdaptivePremium(t *testing.T) {
	s, _ := New(json.RawMessage(`{"penaltyProbe":false}`), 1)
	o := playing(6)
	o.Contracts = []core.Contract{{ID: 9, SupplierID: 100, StoreID: 11, Qty: 50, Price: 20, Duration: 5,
		StartTick: -1, EndTick: 9, Status: core.Queued}}
	acts, _ := s.Act(&o)
	if !hasAction(acts, func(a core.Action) bool { return a.Kind == core.Cancel && a.Contract == 9 }) {
		t.Fatalf("want the stuck contract cancelled, got %+v", acts)
	}
	if !hasAction(acts, func(a core.Action) bool { return a.Kind == core.Sign && a.Supplier == 100 && a.Price == 21 }) {
		t.Fatalf("want a new offer at the same supplier one above the last (21), got %+v", acts)
	}
}

func TestGameOutlivesBelievedLength(t *testing.T) {
	s, _ := New(json.RawMessage(`{"penaltyProbe":false}`), 1)
	o := playing(50) // the game was believed to end at tick 50, yet it goes on
	o.Mine[0].Stock = 0
	acts, _ := s.Act(&o)
	if !hasAction(acts, func(a core.Action) bool { return a.Kind == core.Sign && a.Store == 11 }) {
		t.Fatalf("a running game keeps being supplied, got %+v", acts)
	}
	if s.playingTicks(&o) <= 50 {
		t.Fatalf("want a later end, got %d", s.playingTicks(&o))
	}
}

func TestDnqGuardRaisesFirstStoreBid(t *testing.T) {
	cap := func(params string) int64 {
		s, _ := New(json.RawMessage(params), 1)
		o := world()
		o.Why, o.Phase, o.NowMs = core.WhyAuction, core.Auction, 1_000_000
		o.Stores = append(o.Stores, core.Store{ID: 13, Shelf: 200, Rating: 3, PublicPrice: -1})
		// two stores sold to rivals; one open round (ending soon) and one more to come; five hungry rivals
		o.Stores[0].Owner, o.Stores[2].Owner = "r1", "r2"
		o.Closed = []core.Round{{ID: 1, StoreID: 10, Winner: "r1", Leader: "r1", PricePaid: 30_000},
			{ID: 2, StoreID: 12, Winner: "r2", Leader: "r2", PricePaid: 32_000}}
		o.Open = []core.Round{{ID: 3, StoreID: 11, HighBid: 20_000, Leader: "r3", EndsAtMs: o.NowMs + 400, Open: true}}
		for i, n := range []string{"r3", "r4", "r5", "r6", "r7"} {
			s.ledRound[n] = int64(3 - i%2)
		}
		o.Teams = []core.Team{{Name: "us"}, {Name: "r1", Stores: 1}, {Name: "r2", Stores: 1}, {Name: "r3"}, {Name: "r4"},
			{Name: "r5"}, {Name: "r6"}, {Name: "r7"}}
		acts, _ := s.Act(&o)
		for _, a := range acts {
			if a.Kind == core.Bid {
				return a.Amount
			}
		}
		return 0
	}
	with, without := cap(`{}`), cap(`{"dnqGuard":0}`)
	if with < 50_000 || with <= without {
		t.Fatalf("with two rounds left for six houses without a store, bid most of the cash: %d (no guard: %d)", with, without)
	}
}

func TestStalledStoreOpens(t *testing.T) {
	// A huge contested zone and a little stock: any sale is a deep stockout, so the rating term alone would keep
	// the store closed. With no more stock coming and no cash to buy any, closing gains nothing: open.
	price := func(params string) int64 {
		s, _ := New(json.RawMessage(params), 1)
		o := playing(5)
		o.Zones[0].Population, o.Zones[1].Population = 3_000_000, 2_000_000
		o.Stores[2].Owner = "them"
		o.Balance = 10
		o.Mine[0] = core.MyStore{ID: 11, Stock: 50, Shelf: 200_000, Rating: 3, Price: closedPrice}
		acts, _ := s.Act(&o)
		for _, a := range acts {
			if a.Kind == core.SetPrice && a.Store == 11 {
				return a.Price
			}
		}
		return closedPrice
	}
	if p := price(`{"penaltyProbe":false,"stallOpen":false}`); p != closedPrice {
		t.Skipf("the scenario does not close the store without the fix (price %d)", p)
	}
	if p := price(`{"penaltyProbe":false}`); p == closedPrice || p < 20 {
		t.Fatalf("want the stalled store open at a real price, got %d", p)
	}
}

func TestLearnsLowerReservationPrice(t *testing.T) {
	s, _ := New(json.RawMessage(`{"penaltyProbe":false}`), 1)
	R0 := s.reservation(func() *core.Obs { o := playing(1); return &o }())
	price := int64(0)
	for tick := int64(1); tick <= 4; tick++ {
		o := playing(tick)
		o.Mine[0].Stock = 150
		if price > 0 {
			o.Mine[0].Price = price
		}
		// Stock never moves: nobody buys at our price.
		acts, _ := s.Act(&o)
		for _, a := range acts {
			if a.Kind == core.SetPrice && a.Store == 11 {
				price = a.Price
			}
		}
	}
	if s.kCap <= 0 || s.reservation(func() *core.Obs { o := playing(5); return &o }()) >= R0 {
		t.Fatalf("two ticks without a sale at our price should lower the reservation price (kCap %v)", s.kCap)
	}
}
