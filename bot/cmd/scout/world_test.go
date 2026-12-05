package main

import (
	"errors"
	"testing"

	"hackitall/bot/internal/core"
)

func TestAuctionBeforeStateThenRemap(t *testing.T) {
	w := newWorld()
	if !w.onMe([]byte(`{"teamName":"us","balance":100000,"somethingNew":1}`)) {
		t.Fatal("onMe")
	}
	// The auction event names the store; /game/state has not arrived yet.
	r, closed := w.onAuction([]byte(`{"roundId":4,"storeName":"Oasis","shelfCapacity":300,"currentHighBid":900,"currentLeader":"rival","endsAtEpochMs":5000,"status":"OPEN","zoneNames":["Z"],"extra":[1]}`))
	if r == nil || closed || r.StoreID >= 0 || w.phase != core.Auction {
		t.Fatalf("round %+v closed %v phase %v", r, closed, w.phase)
	}
	r, closed = w.onAuction([]byte(`{"roundId":4,"storeName":"Oasis","shelfCapacity":300,"currentHighBid":1500,"currentLeader":"us","endsAtEpochMs":5000,"status":"CLOSED","winOutcome":"HIGH_BIDDER"}`))
	if !closed || r.Winner != "us" || r.PricePaid != 1500 {
		t.Fatalf("closed round %+v", r)
	}
	if !w.onState([]byte(`{"phase":"AUCTION","gameName":"g","auctionSettings":{"startingBalance":100000,"maxStoresPerTeam":2,"pollIntervalMs":250},
		"zones":[{"id":1,"name":"Z","population":900,"storeIds":[11]}],
		"stores":[{"id":11,"name":"Oasis","rating":3,"owner":"us","pricing":null,"financials":null,"future":"x"}]}`)) {
		t.Fatal("onState")
	}
	o := w.obs(core.WhyTimer, 0, nil)
	if len(o.Closed) != 1 || o.Closed[0].StoreID != 11 {
		t.Fatalf("closed rounds not remapped: %+v", o.Closed)
	}
	if len(o.Stores) != 1 || o.Stores[0].ID != 11 || o.Stores[0].Shelf != 300 || !o.Stores[0].ZonesKnown {
		t.Fatalf("stores %+v", o.Stores)
	}
	// A store won in the auction counts as ours before any market event (the decoy must stop bidding at the cap).
	if len(o.Mine) != 1 || o.Mine[0].ID != 11 || o.Set.MaxStores != 2 {
		t.Fatalf("mine %+v set %+v", o.Mine, o.Set)
	}
}

func TestFallbackWinnerFromOwner(t *testing.T) {
	w := newWorld()
	w.onMe([]byte(`{"teamName":"us"}`))
	w.onState([]byte(`{"phase":"AUCTION","stores":[{"id":5,"name":"Dune"}],"zones":[]}`))
	w.onAuction([]byte(`{"roundId":1,"storeName":"Dune","currentHighBid":0,"status":"CLOSED","winOutcome":"FALLBACK"}`))
	w.onState([]byte(`{"phase":"AUCTION","stores":[{"id":5,"name":"Dune","owner":"other"}],"zones":[]}`))
	o := w.obs(core.WhyTimer, 0, nil)
	if len(o.Closed) != 1 || o.Closed[0].Winner != "other" {
		t.Fatalf("fallback winner: %+v", o.Closed)
	}
	if len(o.Mine) != 0 {
		t.Fatalf("not ours: %+v", o.Mine)
	}
}

func TestGarbageNeverPanics(t *testing.T) {
	w := newWorld()
	for _, f := range []func([]byte) bool{w.onTick, w.onZoneStats, w.onMarket, w.onContracts, w.onState, w.onSuppliers,
		w.onLeaderboard, w.onStoreDetail, w.onMe} {
		for _, in := range []string{``, `null`, `[]`, `{`, `"str"`, `{"tick":"notanumber"}`} {
			f([]byte(in))
		}
	}
	for _, in := range []string{``, `null`, `{}`, `{"roundId":0}`, `[1]`} {
		if r, _ := w.onAuction([]byte(in)); r != nil {
			t.Errorf("auction %q gave a round", in)
		}
	}
	_ = w.obs(core.WhyTick, 0, nil)
}

func TestToResult(t *testing.T) {
	sign := core.Action{Kind: core.Sign}
	cases := []struct {
		status int
		body   string
		err    error
		code   string
		limit  int
		ok     bool
	}{
		{200, ``, nil, "", 0, true},
		{400, `{"error":"Contract duration must not exceed the limit of 50 ticks"}`, nil, "DURATION_LIMIT", 50, false},
		{400, `{"code":"INSUFFICIENT_FUNDS","error":"Insufficient balance"}`, nil, "INSUFFICIENT_FUNDS", 0, false},
		{400, `{"error":"Insufficient balance for prepayment"}`, nil, "INSUFFICIENT_FUNDS", 0, false},
		{429, `{"error":"slow down"}`, nil, "RATE_LIMITED", 0, false},
		{409, `{"code":"STORE_LIMIT_REACHED","error":"Team has reached the store ownership limit"}`, nil, "STORE_LIMIT_REACHED", 0, false},
		{502, `<html>bad gateway</html>`, nil, "HTTP_502", 0, false},
		{0, ``, errors.New("dial tcp: refused"), "NETWORK", 0, false},
	}
	for _, c := range cases {
		r := toResult(sign, c.status, []byte(c.body), c.err)
		if r.OK != c.ok || r.Code != c.code || r.Limit != c.limit {
			t.Errorf("%d %s: got ok=%v code=%q limit=%d", c.status, c.body, r.OK, r.Code, r.Limit)
		}
		if c.code == "RATE_LIMITED" && r.RetryMs <= 0 {
			t.Errorf("rate limited without a retry time")
		}
	}
}

// The organizers' trial server runs an older engine: /game/state zones carry no storeIds (and fewer fields).
// Membership then comes from the auction events' zoneNames and from zone-stats.
func TestOlderStateWithoutStoreIDs(t *testing.T) {
	w := newWorld()
	w.onMe([]byte(`{"teamName":"us"}`))
	// The auction event arrives before any state: names only.
	w.onAuction([]byte(`{"roundId":1,"storeName":"Oasis","shelfCapacity":300,"currentHighBid":0,"status":"OPEN","zoneNames":["North","South"]}`))
	w.onAuction([]byte(`{"roundId":2,"storeName":"Dune","shelfCapacity":200,"status":"OPEN","zoneNames":["South"]}`))
	if !w.onState([]byte(`{"phase":"AUCTION","zones":[{"id":1,"name":"North","population":500},{"id":2,"name":"South","population":700}],
		"stores":[{"id":10,"name":"Oasis","rating":3},{"id":11,"name":"Dune","rating":3},{"id":12,"name":"Mesa","rating":3}],"legacyField":true}`)) {
		t.Fatal("onState")
	}
	o := w.obs(core.WhyTimer, 0, nil)
	byID := map[int64]core.Store{}
	for _, s := range o.Stores {
		byID[s.ID] = s
	}
	if len(o.Stores) != 3 || byID[10].Shelf != 300 || !byID[10].ZonesKnown || len(byID[10].Zones) != 2 {
		t.Fatalf("Oasis from the auction names: %+v (all %+v)", byID[10], o.Stores)
	}
	if z := byID[11].Zones; len(z) != 1 || z[0] != 2 {
		t.Fatalf("Dune zones %v", z)
	}
	if byID[12].ZonesKnown {
		t.Fatalf("Mesa has no source yet: %+v", byID[12])
	}
	zones := map[int64]core.Zone{}
	for _, z := range o.Zones {
		zones[z.ID] = z
	}
	if len(zones[2].Stores) != 2 || len(zones[1].Stores) != 1 {
		t.Fatalf("zone stores %+v", o.Zones)
	}
	// zone-stats (PLAYING) lists every zone with its stores: Mesa gets its zone.
	w.onZoneStats([]byte(`{"zones":[{"zoneId":1,"zoneName":"North","population":500,"stores":[{"storeId":10,"storeName":"Oasis","rating":3.1,"ownerTeam":"us"},{"storeId":12,"storeName":"Mesa","rating":2.9}]},
		{"zoneId":2,"zoneName":"South","population":700,"stores":[{"storeId":10,"storeName":"Oasis","rating":3.1,"ownerTeam":"us"},{"storeId":11,"storeName":"Dune","rating":3}]}]}`))
	o = w.obs(core.WhyTick, 0, nil)
	for _, s := range o.Stores {
		if !s.ZonesKnown {
			t.Fatalf("store %d without zones after zone-stats", s.ID)
		}
	}
	if len(o.Mine) != 1 || o.Mine[0].ID != 10 {
		t.Fatalf("mine %+v", o.Mine)
	}
}
