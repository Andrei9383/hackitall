package rayman

import (
	"testing"

	"hackitall/bot/internal/core"
)

func newTest(t *testing.T, raw string) *bot {
	t.Helper()
	s, err := core.New("rayman", []byte(raw), 1)
	if err != nil {
		t.Fatal(err)
	}
	return s.(*bot)
}

func sups() []core.Supplier {
	return []core.Supplier{{ID: 1, Price: 18, Capacity: 100}, {ID: 2, Price: 20, Capacity: 100}, {ID: 3, Price: 22, Capacity: 100}}
}

// their TestReservationAndWholesaleStats
func TestReservation(t *testing.T) {
	b := newTest(t, "")
	minW, avg := wholesaleStats(sups())
	if minW != 18 || avg != 20 {
		t.Fatalf("stats %d %v", minW, avg)
	}
	if r := b.reservationPrice(sups()); r != 60 {
		t.Fatalf("reservation %d", r)
	}
}

func twoHouseObs(tick int64, ourOnly bool) *core.Obs {
	o := &core.Obs{Phase: core.Playing, Tick: tick, Me: "Alpha", Suppliers: sups(),
		Zones:  []core.Zone{{ID: 1, Population: 200, Stores: []int64{1, 2}}},
		Stores: []core.Store{{ID: 1, Owner: "Alpha", Rating: 3}, {ID: 2, Owner: "Beta", Rating: 3}}}
	if ourOnly {
		o.Zones[0].Stores = []int64{1}
		o.Stores = o.Stores[:1]
	}
	return o
}

// their TestComputeOptimalPriceZeroStockProtectsRating / AntiStockoutShield / EndGameLiquidation
func TestComputeOptimalPrice(t *testing.T) {
	b := newTest(t, "")
	o := twoHouseObs(1, false)
	b.o = o
	st := core.MyStore{ID: 1, Rating: 3, Shelf: 100}
	if p := b.computeOptimalPrice(o, st, 0, 0, 150, 18, 60); p != 60 {
		t.Fatalf("zero stock: %d", p)
	}
	o.Tick = 5
	if p := b.computeOptimalPrice(o, st, 30, 30, 150, 18, 60); p < 48 || p >= 60 {
		t.Fatalf("shield: %d", p)
	}
	o = twoHouseObs(49, true)
	b.o = o
	if p := b.computeOptimalPrice(o, st, 200, 200, 300, 18, 60); p <= 18 || p >= 30 {
		t.Fatalf("liquidation: %d", p)
	}
}

// The game's length wins over --playing-ticks; the parameter is the fallback.
func TestTicks(t *testing.T) {
	b := newTest(t, "")
	b.o = &core.Obs{}
	if b.ticks() != 50 || b.maxDur() != 5 {
		t.Fatalf("fallback %d %d", b.ticks(), b.maxDur())
	}
	b.o = &core.Obs{Set: core.Settings{PlayingTicks: 500}}
	if b.ticks() != 500 || b.maxDur() != 50 {
		t.Fatalf("game %d %d", b.ticks(), b.maxDur())
	}
	b.durLimit = 12
	if b.maxDur() != 12 {
		t.Fatalf("limit %d", b.maxDur())
	}
}

// A sign refused for its duration is re-sent at once with the server's limit, once.
func TestDurationRetry(t *testing.T) {
	b := newTest(t, "")
	sign := core.Action{Kind: core.Sign, Supplier: 1, Store: 1, Qty: 10, Price: 18, Dur: 50, Tag: "rm-sign"}
	o := &core.Obs{Phase: core.Playing, Tick: 3, Why: core.WhyResults, Me: "Alpha",
		Results: []core.Result{{Action: sign, Code: "DURATION_LIMIT", Limit: 12}}}
	acts, _ := b.Act(o)
	if len(acts) != 1 || acts[0].Dur != 12 || acts[0].Tag != "rm-sign-retry" {
		t.Fatalf("retry: %+v", acts)
	}
	retry := acts[0]
	o.Results = []core.Result{{Action: retry, Code: "DURATION_LIMIT", Limit: 8}}
	if acts, _ = b.Act(o); len(acts) != 0 {
		t.Fatalf("second retry: %+v", acts)
	}
}

// Bids only inside the snipe window, one unit above the high bid, within the cap.
func TestSnipeWindow(t *testing.T) {
	b := newTest(t, "")
	o := &core.Obs{Phase: core.Auction, Why: core.WhyAuction, Me: "Alpha", Balance: 100_000, NowMs: 0,
		Set:       core.Settings{StartingBalance: 100_000, RoundSeconds: 10, BidCooldownMs: 500, MaxStores: 2},
		Suppliers: sups(),
		Zones:     []core.Zone{{ID: 1, Population: 600, Stores: []int64{1}}},
		Stores:    []core.Store{{ID: 1, Shelf: 100, Zones: []int64{1}, ZonesKnown: true}},
		Open:      []core.Round{{ID: 7, StoreID: 1, HighBid: 1000, Leader: "Beta", EndsAtMs: 10_000, Open: true}}}
	acts, wake := b.Act(o)
	if len(acts) != 0 || wake != 10_000-1200 {
		t.Fatalf("before window: %+v wake %d", acts, wake)
	}
	o.NowMs = 9_000
	acts, wake = b.Act(o)
	if len(acts) != 1 || acts[0].Kind != core.Bid || acts[0].Amount != 1001 || wake != 9_150 {
		t.Fatalf("in window: %+v wake %d", acts, wake)
	}
	o.NowMs = 9_150 // cooldown 500+40
	if acts, _ = b.Act(o); len(acts) != 0 {
		t.Fatalf("cooldown: %+v", acts)
	}
	// value: 600/1 x 1.5 x 0.52 = 468 units > shelf 100; margin 0.45 x 60 - 18 = 9; T 50 -> 45000 x 0.55
	if got := b.computeMaxBid(o, o.Open[0], 0, auctionSettings(o)); got != 24750 {
		t.Fatalf("cap %d", got)
	}
}

// Report runs outside Act: it shows the game's T last seen in Act, not the --playing-ticks fallback.
func TestReportTicksAfterAct(t *testing.T) {
	b := newTest(t, "")
	if r := b.Report(); r["ticks_used"] != 50 || r["max_dur"] != 5 {
		t.Fatalf("before Act: %v", r)
	}
	b.Act(&core.Obs{Phase: core.Lobby, Set: core.Settings{PlayingTicks: 500}})
	if r := b.Report(); r["ticks_used"] != 500 || r["max_dur"] != 50 {
		t.Fatalf("after Act: %v", r)
	}
	// inside Act an obs without T still uses the fallback (unchanged behaviour)
	b.o = &core.Obs{}
	if b.ticks() != 50 {
		t.Fatalf("inside Act: %d", b.ticks())
	}
}
