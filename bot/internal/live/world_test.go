package live

import (
	"encoding/json"
	"errors"
	"testing"

	"hackitall/bot/internal/client"
	"hackitall/bot/internal/core"
)

func must[T any](t *testing.T, s string) *T {
	t.Helper()
	var v T
	if err := json.Unmarshal([]byte(s), &v); err != nil {
		t.Fatal(err)
	}
	return &v
}

func TestParseDurationLimit(t *testing.T) {
	n, ok := ParseDurationLimit("Contract duration must not exceed the limit of 5 ticks")
	if !ok || n != 5 {
		t.Fatalf("got %d %v", n, ok)
	}
	if _, ok := ParseDurationLimit("offeredPrice must be at least the supplier's listed price of 18"); ok {
		t.Fatal("not a duration message")
	}
}

func TestResultMapping(t *testing.T) {
	a := core.Action{Kind: core.Sign}
	r := toResult(a, &client.APIError{Status: 400, Body: client.ErrorBody{Error: "Contract duration must not exceed the limit of 12 ticks"}})
	if r.OK || r.Code != "DURATION_LIMIT" || r.Limit != 12 {
		t.Fatalf("duration: %+v", r)
	}
	r = toResult(core.Action{Kind: core.Bid}, &client.APIError{Status: 429, Body: client.ErrorBody{Code: "BID_RATE_LIMITED", RetryAfterMs: 321}, RetryMs: 321})
	if r.Code != "RATE_LIMITED" || r.RetryMs != 321 {
		t.Fatalf("rate: %+v", r)
	}
	r = toResult(a, &client.APIError{Status: 429, Body: client.ErrorBody{Code: "CONTRACT_LIMIT"}})
	if r.Code != "CONTRACT_LIMIT" {
		t.Fatalf("contract limit: %+v", r)
	}
	r = toResult(core.Action{Kind: core.Bid}, &client.APIError{Status: 409, Body: client.ErrorBody{Code: "ALREADY_LEADING", Error: "x"}})
	if r.Code != "ALREADY_LEADING" {
		t.Fatalf("leading: %+v", r)
	}
	r = toResult(a, &client.APIError{Err: errors.New("boom")})
	if r.Code != "NETWORK" {
		t.Fatalf("network: %+v", r)
	}
	if r := toResult(a, nil); !r.OK {
		t.Fatal("nil error is OK")
	}
}

// The events of a short game, in the server's shapes, mapped onto Obs.
func TestEventsToObs(t *testing.T) {
	w := NewWorld()
	w.ApplyMe(&client.TeamInfo{TeamName: "us", Balance: 100000})
	w.ApplyGameState(must[client.GameState](t, `{"phase":"LOBBY","gameName":"g","tick":0,
		"auctionSettings":{"startingBalance":100000,"roundDurationSeconds":10,"pollIntervalMs":250,"bidCooldownMs":500,"maxStoresPerTeam":2,"minBid":1,"maxBid":1000000},
		"stores":[{"id":1,"name":"A","rating":3.0,"owner":null,"pricing":null},{"id":2,"name":"B","rating":3.0,"owner":null,"pricing":null}],
		"zones":[{"id":10,"name":"Z1","population":300},{"id":11,"name":"Z2","population":200}]}`))
	w.ApplySuppliers([]client.Supplier{{Id: 5, Name: "S", PricePerUnit: 18, CapacityPerTick: 500, UsedCapacity: 40}})

	// Auction: store A (zones Z1, Z2) opens, we lead, it closes to us.
	w.ApplyAuction(must[client.AuctionEvent](t, `{"roundId":7,"storeName":"A","shelfCapacity":300,"currentHighBid":0,"currentLeader":null,"endsAtEpochMs":1000,"restricted":false,"status":"OPEN","zoneNames":["Z1","Z2"],"winOutcome":null}`), 0)
	o := w.Obs(core.WhyAuction, 0, nil)
	if o.Phase != core.Auction || len(o.Open) != 1 || o.Open[0].StoreID != 1 || o.Set.MaxStores != 2 || o.Set.BidCooldownMs != 500 {
		t.Fatalf("auction obs: %+v", o)
	}
	if s := o.Stores[0]; s.Shelf != 300 || !s.ZonesKnown || len(s.Zones) != 2 {
		t.Fatalf("store from round: %+v", s)
	}
	if z := o.Zones[0]; len(z.Stores) != 1 || z.Stores[0] != 1 {
		t.Fatalf("zone membership from round: %+v", z)
	}
	w.ApplyAuction(must[client.AuctionEvent](t, `{"roundId":7,"storeName":"A","shelfCapacity":300,"currentHighBid":900,"currentLeader":"us","endsAtEpochMs":1000,"status":"CLOSED","zoneNames":["Z1","Z2"],"winOutcome":"HIGH_BIDDER"}`), 0)
	o = w.Obs(core.WhyAuction, 0, nil)
	if len(o.Open) != 0 || len(o.Closed) != 1 || o.Closed[0].Winner != "us" || o.Closed[0].PricePaid != 900 {
		t.Fatalf("closed: %+v", o.Closed)
	}
	if len(o.Mine) != 1 || o.Mine[0].ID != 1 || o.Mine[0].Price != -1 || o.Mine[0].Shelf != 300 {
		t.Fatalf("won store must appear in Mine with no price: %+v", o.Mine)
	}
	w.NoteAccepted(core.Action{Kind: core.SetPrice, Store: 1, Price: 40})

	// Tick 1.
	w.ApplyTick(must[client.TickEvent](t, `{"tick":1,"phase":"PLAYING","leaderboard":[{"teamName":"us","score":99000,"balance":98000,"totalRevenue":0},{"teamName":"them","score":100000,"balance":100000,"totalRevenue":0,"classificationStatus":"DNQ"}]}`))
	w.ApplyZoneStats(must[client.ZoneStatsEvent](t, `{"zones":[{"zoneId":10,"zoneName":"Z1","population":300,"stores":[{"storeId":1,"storeName":"A","rating":3.01,"ownerTeam":"us"},{"storeId":2,"storeName":"B","rating":3.0,"ownerTeam":"them"}]},{"zoneId":11,"zoneName":"Z2","population":200,"stores":[{"storeId":1,"storeName":"A","rating":3.01,"ownerTeam":"us"}]}]}`))
	w.ApplyMarket(must[client.MarketEvent](t, `{"stores":[{"storeId":1,"storeName":"A","rating":3.01,"shelfCapacity":300,"usedShelfSpace":20,"inventory":[{"productCategory":"PRODUCE","qualityTier":"STANDARD","quantity":20}]}]}`))
	w.NoteAccepted(core.Action{Kind: core.Sign, Supplier: 5, Store: 1, Qty: 10, Price: 19, Dur: 5, Tag: "first"})
	w.ApplyContracts(must[client.ContractsEvent](t, `{"contracts":[{"contractId":42,"supplierId":5,"supplierName":"S","storeId":1,"quantityPerTick":10,"offeredPrice":19,"durationTicks":5,"startTick":null,"endTick":5,"status":"QUEUED"}]}`))
	o = w.Obs(core.WhyTick, 0, nil)
	if o.Tick != 1 || o.Phase != core.Playing || o.Balance != 98000 {
		t.Fatalf("tick: %+v", o)
	}
	if len(o.Teams) != 2 || o.Teams[0].Stores != 1 || o.Teams[1].Stores != 1 || o.Teams[1].Class != "DNQ" {
		t.Fatalf("teams: %+v", o.Teams)
	}
	if m := o.Mine[0]; m.Stock != 20 || m.Price != 40 || m.Rating != 3.01 {
		t.Fatalf("mine: %+v", m)
	}
	if b := o.Stores[1]; b.Owner != "them" || !b.ZonesKnown || len(b.Zones) != 1 {
		t.Fatalf("rival store: %+v", b)
	}
	c := o.Contracts[0]
	if c.ID != 42 || c.StartTick != -1 || c.EndTick != 5 || c.Status != core.Queued || c.Tag != "first" {
		t.Fatalf("contract: %+v", c)
	}

	// Tick 2: active; tick 3: expired id arrives and must not come back from a stale snapshot.
	w.ApplyContracts(must[client.ContractsEvent](t, `{"contracts":[{"contractId":42,"supplierId":5,"storeId":1,"quantityPerTick":10,"offeredPrice":19,"durationTicks":5,"startTick":2,"endTick":5,"status":"ACTIVE"}]}`))
	if o = w.Obs(core.WhyTick, 0, nil); o.Contracts[0].StartTick != 2 || o.Contracts[0].Tag != "first" {
		t.Fatalf("active: %+v", o.Contracts)
	}
	w.ApplyContracts(must[client.ContractsEvent](t, `{"contracts":[],"expired":[42]}`))
	w.ApplyContracts(must[client.ContractsEvent](t, `{"contracts":[{"contractId":42,"supplierId":5,"storeId":1,"quantityPerTick":10,"offeredPrice":19,"durationTicks":5,"startTick":2,"endTick":5,"status":"ACTIVE"}]}`))
	if o = w.Obs(core.WhyTick, 0, nil); len(o.Contracts) != 0 {
		t.Fatalf("expired contract resurrected: %+v", o.Contracts)
	}
	// A stale tick snapshot does not move the tick back.
	if w.ApplyTick(&client.TickEvent{Tick: 1, Phase: "PLAYING"}); w.Tick != 1 {
		t.Fatal("tick moved")
	}
}

func TestMapMembership(t *testing.T) {
	w := NewWorld()
	w.ApplyGameState(must[client.GameState](t, `{"phase":"LOBBY","stores":[{"id":1,"name":"A"},{"id":2,"name":"B"}],"zones":[{"id":10,"name":"Z1","population":5}]}`))
	w.ApplyMap(must[client.GameMap](t, `{"mapId":1,"data":{"outline":{},"zones":[{"name":"Z1"}],"stores":[{"name":"A","shelfCapacity":310,"lng":0.5,"lat":0.1,"zones":["Z1"]}]}}`))
	o := w.Obs(core.WhyStart, 0, nil)
	if !o.Stores[0].ZonesKnown || o.Stores[0].Shelf != 310 || o.Stores[1].ZonesKnown || len(o.Zones[0].Stores) != 1 {
		t.Fatalf("map: %+v %+v", o.Stores, o.Zones)
	}
	w.ApplyMap(must[client.GameMap](t, `{"mapId":1,"data":null}`)) // no data: nothing changes
}
