package gta67

import (
	"math"
	"testing"

	"hackitall/bot/internal/core"
)

func TestV3Presets(t *testing.T) {
	v3 := layered(competitionJSON)
	if !v3.AucTwoPhase || !v3.SupTickBudget || v3.SupOverflowCancel != 0.9 || !v3.PrcDamped || !v3.PrcRivalSheet ||
		v3.SupContractBudget != 0.8 || v3.SupRushPremium != 0.1 || v3.SupProtectShelf || v3.SupStuckMemory != 0 {
		t.Fatalf("competition.json not loaded: %+v", v3)
	}
	loop := layered(loopJSON)
	if loop.SupContestedDuration != 0.5 || loop.SupStuckMemory != 20 || loop.SupStuckAfter != 1 || !loop.SupQueueAware ||
		loop.SupFreeShare != 0.5 || loop.SupPremiumMax != 0.4 || loop.AucReserveDurFrac != 0.3 || !loop.AucKeepWon {
		t.Fatalf("clod-short-contested.json not loaded: %+v", loop)
	}
	// The older names keep every new flag off.
	for _, p := range []Params{Defaults(), layered(auctionV2JSON), layered(auctionV2JSON, clodOnJSON)} {
		if p.AucTwoPhase || p.SupTickBudget || p.SupOverflowCancel != 0 || p.PrcDamped || p.PrcScaleUndercut || p.PrcSolo ||
			p.PrcRivalSheet || p.SupStuckMemory != 0 || p.SupEffectivePick || p.SupQueueAware || p.AucKeepWon ||
			p.AucReserveDurFrac != 0 || p.SupPremiumAdapt || p.SupContestedDuration != 0 || p.AucMarketMemory {
			t.Fatalf("a v3 flag is on in an old preset: %+v", p)
		}
	}
}

func TestPhaseFactor(t *testing.T) {
	p := layered(competitionJSON)
	cases := []struct {
		wins, slots, closed, n int
		rank, want             float64
	}{
		{0, 2, 0, 40, 0.1, 1},    // top 30%: full
		{0, 2, 0, 40, 0.5, 0.3},  // off top
		{1, 1, 10, 40, 0.5, 0.5}, // second store early
		{1, 1, 28, 40, 0.9, 1},   // 70% closed: normal
		{2, 0, 10, 40, 0.0, 1},
	}
	for _, c := range cases {
		if got := phaseFactor(c.wins, c.slots, c.closed, c.n, c.rank, p); got != c.want {
			t.Errorf("phaseFactor(%+v) = %v", c, got)
		}
	}
}

func TestStoreRanksAndRelRank(t *testing.T) {
	o := &core.Obs{
		Zones: []core.Zone{{ID: 1, Population: 100}, {ID: 2, Population: 30}},
		Stores: []core.Store{
			{ID: 10, Zones: []int64{1}, ZonesKnown: true}, // 50
			{ID: 11, Zones: []int64{1}, ZonesKnown: true}, // 50
			{ID: 12, Zones: []int64{2}, ZonesKnown: true}, // 30
			{ID: 13, Zones: nil, ZonesKnown: true},        // 0
		},
	}
	r := storeRanks(o)
	if r[10] != 0 || r[11] != 0 || r[12] != 0.5 || r[13] != 0.75 {
		t.Fatalf("ranks %v", r)
	}
	if got := relRank(map[int64]float64{1: 2, 2: 0.5, 3: 1.5}, 3, 1.5); got != 0.5 {
		t.Fatalf("relRank %v", got)
	}
	if got := relRank(map[int64]float64{}, 3, 1); got != 0 {
		t.Fatalf("relRank empty %v", got)
	}
}

func TestMarketPriorAndReserve(t *testing.T) {
	if r, n := withMarketPrior(1000, 2, 0.01, 0, 100000, 2); r != 1000 || n != 2 {
		t.Fatalf("no memory changed the rate: %v %v", r, n)
	}
	r, n := withMarketPrior(1000, 2, 0.01, 3, 100000, 2) // prior 1000*... = 0.01*100000 = 1000
	if r != 1000 || n != 4 {
		t.Fatalf("blend %v %v", r, n)
	}
	if r, _ := withMarketPrior(3000, 1, 0.01, 1, 100000, 2); math.Abs(r-5000.0/3) > 1e-9 {
		t.Fatalf("blend weights %v", r)
	}
	if reserveDur(5, 50, 0) != 5 || reserveDur(5, 50, 0.3) != 15 || reserveDur(5, 10, 0.3) != 5 {
		t.Fatal("reserveDur")
	}
}

func TestSupplyHelpersV3(t *testing.T) {
	if tickAllowance(900, 3) != 300 || tickAllowance(900, 1) != 900 || tickAllowance(-5, 2) != 0 {
		t.Fatal("tickAllowance")
	}
	if shareOfFree(10, 0.5) != 5 || shareOfFree(1, 0.5) != 1 || shareOfFree(10, 0) != 10 || shareOfFree(0, 0.5) != 1 { // theirs: max(1, ...)
		t.Fatal("shareOfFree")
	}
	cs := []core.Contract{
		{ID: 1, StoreID: 7, Status: core.Active, EndTick: 105},
		{ID: 2, StoreID: 7, Status: core.Active, EndTick: 120},
		{ID: 3, StoreID: 7, Status: core.Queued, EndTick: 150},
		{ID: 4, StoreID: 8, Status: core.Active, EndTick: 190},
	}
	if id, ok := overflowVictim(cs, 7, 90, 100, 0.9, 100, nil); !ok || id != 2 {
		t.Fatalf("victim %v %v", id, ok)
	}
	if _, ok := overflowVictim(cs, 7, 89, 100, 0.9, 100, nil); ok {
		t.Fatal("victim below the fill line")
	}
	if _, ok := overflowVictim(cs, 7, 95, 100, 0.9, 100, map[int64]bool{2: true}); !ok {
		t.Fatal("contract 1 has 5 ticks left: still a victim")
	}
	if _, ok := overflowVictim(cs, 7, 95, 100, 0.9, 103, map[int64]bool{2: true}); ok {
		t.Fatal("2 ticks left is kept")
	}
	if got := adaptPremium(0, 1, 2, 0.1, 0.4); math.Abs(got-0.12) > 1e-12 {
		t.Fatalf("premium up %v", got)
	}
	if got := adaptPremium(0.4, 1, 2, 0.1, 0.4); got != 0.4 {
		t.Fatalf("premium max %v", got)
	}
	if got := adaptPremium(0.026, 0, 2, 0.1, 0.4); got != 0.025 {
		t.Fatalf("premium floor %v", got)
	}
	sups := []core.Supplier{{ID: 1, Price: 10, Capacity: 100, Used: 0}, {ID: 2, Price: 11, Capacity: 100, Used: 0}}
	if sp := cheapestEffective(sups, map[int64]int{}, 5, map[int64]bool{1: true}, 0.2); sp.ID != 2 {
		t.Fatal("a contested cheap supplier should lose to an uncontested dearer one")
	}
	q := withQueued([]core.Supplier{{Capacity: 100, Used: 60, Queued: 70}, {Capacity: 100, Used: 60, Queued: -1}})
	if q[0].Used != 100 || q[1].Used != 60 {
		t.Fatalf("withQueued %+v", q)
	}
}

func TestPriceMultDamped(t *testing.T) {
	p := layered(competitionJSON)
	if got := priceMult(0.9, 3.0, 3.01, true, true, p); got != 0.9 { // within noise
		t.Fatalf("noise %v", got)
	}
	if got := priceMult(0.9, 4.8, 4.6, true, true, p); got != 0.9 { // high rating dip
		t.Fatalf("high %v", got)
	}
	want := 0.9 * (1 - p.PriceStep*p.PrcStepScale)
	if got := priceMult(0.9, 3.0, 2.0, true, true, p); math.Abs(got-want) > 1e-12 {
		t.Fatalf("cut %v want %v", got, want)
	}
	if got := priceMult(0.9, 3.0, 3.0, true, true, p); got != 0.9 { // no drift up when damped
		t.Fatalf("flat %v", got)
	}
}

func TestSharedDemandShareAndSheet(t *testing.T) {
	o := &core.Obs{Me: "us",
		Zones:  []core.Zone{{ID: 1, Population: 100, Stores: []int64{1, 2}}, {ID: 2, Population: 60, Stores: []int64{1}}},
		Stores: []core.Store{{ID: 1, Owner: "us", Rating: 2}, {ID: 2, Owner: "them", Rating: 2}},
	}
	share, ok := sharedDemandShare(o, 1, nil) // 50 contested of 110
	if !ok || math.Abs(share-50.0/110) > 1e-12 {
		t.Fatalf("share %v %v", share, ok)
	}
	if share, _ := sharedDemandShare(o, 1, map[string]bool{"them": true}); share != 0 {
		t.Fatalf("waiting rival still counted: %v", share)
	}
	// Rival sheet: "them" loses rating with flat revenue -> StockoutLikely; earlier gaining faster than us -> aggressive.
	var sh rivalSheet
	o.Tick, o.Teams = 10, []core.Team{{Name: "us", Revenue: 0}, {Name: "them", Revenue: 0}}
	sh.observe(o, nil)
	o.Tick, o.Teams = 11, []core.Team{{Name: "us", Revenue: 5}, {Name: "them", Revenue: 9}}
	o.Stores[0].Rating, o.Stores[1].Rating = 2.1, 2.5
	sh.observe(o, nil)
	if r := sh.teams["them"]; !r.PriceAggressive || r.StockoutLikely {
		t.Fatalf("tick 11 %+v", r)
	}
	o.Tick, o.Teams = 12, []core.Team{{Name: "us", Revenue: 10}, {Name: "them", Revenue: 9}}
	o.Stores[0].Rating, o.Stores[1].Rating = 2.2, 2.3
	sh.observe(o, nil)
	if r := sh.teams["them"]; !r.PriceAggressive || !r.StockoutLikely || !sh.waiting()["them"] {
		t.Fatalf("tick 12 %+v", r)
	}
}
