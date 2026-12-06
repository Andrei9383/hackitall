package vortex

import (
	"encoding/json"
	"math"
	"testing"

	"hackitall/bot/internal/core"
)

func TestC174DefaultsOff(t *testing.T) {
	p := DefaultParams()
	if p.ExactBellman || p.Bellman2D || p.RivalDrain != 0 || p.DumpFloorFrac != 0 ||
		p.MaxDumpTicks != 0 || p.DumpCapMult != 0 || p.DumpSlideStop || p.DumpOwnSync ||
		p.EndStockDrain || p.CashShadow != 0 || p.BellmanRivalReact != 0 ||
		p.DeadlockBreak || p.FastCapProbe || p.SmartDeadRival ||
		p.SmartBoot || p.BufPipeFix || p.BufTopUpDur != 0 ||
		p.FreedSlot || p.TightAdaptiveDecay != 0 || p.ProactiveOverflow {
		t.Fatalf("all card #174 params must default to off/0")
	}
}

func TestC174ParamsValidation(t *testing.T) {
	bad := []string{
		`{"bellmanRivalReact": 1.0}`,
		`{"bellmanRivalReact": -0.1}`,
		`{"rivalDrain": -1}`,
		`{"dumpFloorFrac": -0.2}`,
		`{"cashShadow": -1}`,
		`{"maxDumpTicks": -5}`,
		`{"bufTopUpDur": -2}`,
		`{"tightAdaptiveDecay": -1}`,
	}
	for _, raw := range bad {
		if _, err := ParseParams(json.RawMessage(raw)); err == nil {
			t.Fatalf("expected error for %s", raw)
		}
	}
	good := `{"exactBellman":true,"bellman2D":true,"rivalDrain":1.0,"dumpFloorFrac":0.05,"maxDumpTicks":50,"cashShadow":2.5,"bellmanRivalReact":0.15,"deadlockBreak":true,"fastCapProbe":true,"smartDeadRival":true,"bufPipeFix":true,"bufTopUpDur":8,"freedSlot":true,"tightAdaptiveDecay":16}`
	if _, err := ParseParams(json.RawMessage(good)); err != nil {
		t.Fatalf("unexpected error for valid c174 params: %v", err)
	}
}

func TestC174Bell2DLookupSafe(t *testing.T) {
	sr := &search{
		bell2DV:      []float64{0, 10, 20, 30},
		bell2DNR:     2,
		bell2DNRv:    2,
		bell2DStepR:  4.5,
		bell2DStepRv: 4.5,
	}
	if v := sr.bell2DLookup(math.NaN(), math.NaN()); math.IsNaN(v) || v != 0 {
		t.Fatalf("NaN lookup returned %v, want 0", v)
	}
	if v := sr.bell2DLookup(core.DefMaxRating, core.DefMaxRating); v != 30 {
		t.Fatalf("max corner returned %v, want 30", v)
	}
	if v := sr.bell2DLookup(2.75, 2.75); math.Abs(v-15) > 1e-6 {
		t.Fatalf("midpoint returned %v, want 15", v)
	}
}

func TestC174DeadlockBreak(t *testing.T) {
	v, err := New(json.RawMessage(`{"deadlockBreak":true}`), 1)
	if err != nil {
		t.Fatal(err)
	}
	o := &core.Obs{
		Phase:   core.Playing,
		Tick:    10,
		Me:      "us",
		Balance: 500,
		Set:     core.Settings{StartingBalance: 100000, MaxContractDur: 50},
		Suppliers: []core.Supplier{
			{ID: 1, Price: 18, Capacity: 1000, Used: 0},
		},
		Zones: []core.Zone{
			{ID: 1, Population: 300, Stores: []int64{1, 2}},
		},
		Stores: []core.Store{
			{ID: 1, Owner: "us", Shelf: 400, Rating: 3.0, Zones: []int64{1}, ZonesKnown: true},
			{ID: 2, Owner: "riv", Shelf: 400, Rating: 3.0, Zones: []int64{1}, ZonesKnown: true},
		},
		Mine: []core.MyStore{
			{ID: 1, Stock: 40, Shelf: 400, Rating: 3.0, Price: 120},
		},
	}
	ix := newIndex(o)
	pl := &plan{rating: 3.0, stock: 40, shelf: 400, known: true, sales: 100, per: []zc{{1, 150}}, pool: 225, rivals: 1}
	sr, avail := v.finalSearch(o, ix, 1, pl)
	if sr == nil || avail != 40 {
		t.Fatalf("expected search with avail=40, got sr=%v avail=%d", sr, avail)
	}
	if sr.shield {
		t.Fatalf("expected deadlockBreak to disable shield when Balance=500 and no incoming contracts")
	}
	// When healthy (plenty of cash), shield must remain enabled
	o.Balance = 50000
	sr2, _ := v.finalSearch(o, ix, 1, pl)
	if !sr2.shield {
		t.Fatalf("expected shield to stay enabled when Balance=50000")
	}
}

func TestC174SmartDeadRivalScoreAndFloor(t *testing.T) {
	v, err := New(json.RawMessage(`{"smartDeadRival":true}`), 1)
	if err != nil {
		t.Fatal(err)
	}
	o1 := &core.Obs{
		Phase: core.Playing,
		Tick:  5,
		Me:    "us",
		Teams: []core.Team{
			{Name: "us", Balance: 50000, Revenue: 10000, Score: 60000},
			{Name: "dead", Balance: 20000, Revenue: 5000, Score: 20000},
			{Name: "half", Balance: 30000, Revenue: 8000, Score: 40000},
		},
		Stores: []core.Store{
			{ID: 1, Owner: "us", Rating: 3.0},
			{ID: 2, Owner: "dead", Rating: 2.0},
			{ID: 3, Owner: "half", Rating: 0.54},
		},
	}
	v.m.observePublic(newIndex(o1))
	if !v.m.isRivalStoreInactive(&o1.Stores[1]) {
		t.Fatalf("expected dead team (Score==Balance) to be flagged inactive immediately")
	}
	// Simulate half's store 3 dropping 0.54 -> 0.50 (idle), then staying at 0.50 (must remain sticky!)
	v.m.pub.storeIdle[3] = 2
	o2 := *o1
	o2.Tick = 6
	o2.Stores = []core.Store{
		{ID: 1, Owner: "us", Rating: 3.0},
		{ID: 2, Owner: "dead", Rating: 2.0},
		{ID: 3, Owner: "half", Rating: 0.50},
	}
	v.m.observePublic(newIndex(&o2))
	o3 := o2
	o3.Tick = 7
	v.m.observePublic(newIndex(&o3))
	if !v.m.isRivalStoreInactive(&o3.Stores[2]) {
		t.Fatalf("expected storeIdle at 0.50 floor to remain sticky, got storeIdle=%d", v.m.pub.storeIdle[3])
	}
}
