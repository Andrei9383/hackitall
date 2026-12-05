package spice

import (
	"testing"

	"hackitall/bot/internal/core"
)

// Card #100 (auction_rush.go): the four switches, each on a hand-built sale (saleWorld: stores 1 and 2 serve two
// zones, 3-6 zone A, 7-10 zone C; houses us, r1, r2, r3 with 100k and two slots each).

func TestRushDefaultsOff(t *testing.T) {
	p := DefaultParams()
	if p.RoomLiveOnly || p.EndgameKeep || p.SealFloorMu != 0 || p.TopLiftFrac != 0 {
		t.Fatalf("card #100 switches must be off by default: %+v", p)
	}
	if d := parseFile(t, "../../params/default.json"); d != p {
		t.Fatal("default.json differs from DefaultParams()")
	}
	for _, bad := range []string{`{"sealFloorMu": -0.1}`, `{"sealFloorMu": 1.5}`, `{"topLiftFrac": -0.1}`,
		`{"topLiftFrac": 1.2}`} {
		if _, err := ParseParams([]byte(bad)); err == nil {
			t.Errorf("%s must be refused", bad)
		}
	}
	for _, f := range []string{"c100-live.json", "c100-keep.json", "c100-seal.json", "c100-lift.json", "c100-lift55.json", "c100-lift75.json", "c100-all.json"} {
		parseFile(t, "../../params/"+f)
	}
}

// RoomLiveOnly: a full rival's win leaves the room's median once three live wins are known.
func TestRushRoomLiveOnly(t *testing.T) {
	for _, tc := range []struct {
		name   string
		params string
		r1Full bool
		live   int // live wins besides r1's
		want   float64
	}{
		{"off: every win", "", true, 3, 215},
		{"on, r1 full: its 500 leaves", `{"roomLiveOnly": true}`, true, 3, 210},
		{"on, r1 can still bid: kept", `{"roomLiveOnly": true}`, false, 3, 215},
		{"on, too few live wins: every win", `{"roomLiveOnly": true}`, true, 2, 210},
	} {
		s := mustNew(t, tc.params)
		o := saleWorld(1)
		if tc.r1Full {
			team(o, "r1").Stores = 2
		}
		ix := newIndex(o)
		v := s.auctionView(o, ix)
		w := s.v2State()
		w.room, w.roomBy = []float64{500}, []string{"r1"}
		for i, x := range []float64{200, 210, 220}[:tc.live] {
			w.room = append(w.room, x)
			w.roomBy = append(w.roomBy, []string{"r2", "r2", "r3"}[i])
		}
		if got := s.v2RoomMedian(o, &v, w); got != tc.want {
			t.Errorf("%s: room %.1f, want %.1f", tc.name, got, tc.want)
		}
		// The unseen rivals' predicted bid follows it.
		q := s.m.expectedCustomers(ix, ix.store[3], v.closed)
		H := s.v2Horizon(o)
		for _, rb := range s.v2Rivals(o, ix, &v, ix.store[3], H, s.v2Pi(ix, &v, ix.store[3]), true) {
			if !rb.seen && rb.bid != tc.want*q {
				t.Errorf("%s: %s predicted %.0f, want %.0f", tc.name, rb.name, rb.bid, tc.want*q)
			}
		}
	}
}

// endgameWorld: no store yet, five rounds sold to rivals (only r3 has a free slot, with 80k), store `onSale` on
// sale with r3 standing at `high`; stores 1 and 2 (two zones) are still to come unless one is on sale.
func endgameWorld(onSale, high int64) *core.Obs {
	o := saleWorld(onSale)
	sold(o, 4, "r1", 20_000)
	sold(o, 5, "r1", 20_000)
	sold(o, 6, "r2", 20_000)
	sold(o, 7, "r2", 20_000)
	sold(o, 8, "r3", 20_000)
	lead(o, "r3", high)
	return o
}

func TestRushEndgameKeep(t *testing.T) {
	// A one-zone store on sale with the two-zone stores still to come, r3 standing at 70k (above the first-store
	// budget): main's endgame floor lifts the cap to the base; EndgameKeep does not.
	o := endgameWorld(3, 70_000)
	main := mustNew(t, "")
	ix := newIndex(o)
	v := main.auctionView(o, ix)
	if v.desperate || v.holding != 0 || chancesLeft(o, &v) > main.p.DNQSafetyRounds+2 {
		t.Fatalf("setup: desperate %v holding %d chances %d", v.desperate, v.holding, chancesLeft(o, &v))
	}
	if c := main.bidCap(o, ix, &v, &o.Open[0]); c < 70_001 {
		t.Fatalf("main: endgame floor, cap %d < base 70001", c)
	}
	keep := mustNew(t, `{"endgameKeep": true}`)
	v = keep.auctionView(o, ix)
	if c := keep.bidCap(o, ix, &v, &o.Open[0]); c >= 70_001 {
		t.Fatalf("endgameKeep: a weaker store than one to come keeps its budget, cap %d", c)
	}
	if keep.rep["arush_keep"] == 0 {
		t.Fatal("endgameKeep: not counted")
	}
	// Through Act at the snipe time: no bid on store 3.
	o.NowMs = o.Open[0].EndsAtMs - keep.effectiveSnipeLead(o, cooldownMs(o))
	if acts, _ := keep.Act(o); len(kinds(acts, core.Bid)) != 0 {
		t.Fatalf("endgameKeep: bid on the weak store: %v", acts)
	}
	// The best store left on sale: the floor still applies.
	o = endgameWorld(1, 70_000)
	ix = newIndex(o)
	v = keep.auctionView(o, ix)
	if c := keep.bidCap(o, ix, &v, &o.Open[0]); c < 70_001 {
		t.Fatalf("endgameKeep, best store left: floor kept, cap %d", c)
	}
	// A standing high within the first-store budget: the floor still applies.
	o = endgameWorld(3, 30_000)
	ix = newIndex(o)
	v = keep.auctionView(o, ix)
	if c := keep.bidCap(o, ix, &v, &o.Open[0]); c < 30_001 {
		t.Fatalf("endgameKeep, cheap base: floor kept, cap %d", c)
	}
}

func TestRushSealFloor(t *testing.T) {
	o := saleWorld(1)
	lead(o, "r1", 30_000)
	s := mustNew(t, `{"sealFloorMu": 0.15}`)
	ix := newIndex(o)
	v := s.auctionView(o, ix)
	r := &o.Open[0]
	w := s.v2State()
	// No losing streak: unchanged.
	if got := s.sealFloor(o, ix, &v, r, 50_000, 30_010); got != 30_010 {
		t.Fatalf("no losses: %d", got)
	}
	w.lossRun = 2
	if got := s.sealFloor(o, ix, &v, r, 50_000, 30_010); got != 34_500 {
		t.Fatalf("two losses: floor 1.15 x 30000 = 34500, got %d", got)
	}
	if got := s.sealFloor(o, ix, &v, r, 32_000, 30_010); got != 32_000 {
		t.Fatalf("floor above the cap: the cap, got %d", got)
	}
	if got := s.sealFloor(o, ix, &v, r, 50_000, 40_000); got != 40_000 {
		t.Fatalf("amount above the floor: unchanged, got %d", got)
	}
	// We lead: nothing to beat.
	lead(o, "us", 30_000)
	if got := s.sealFloor(o, ix, &v, r, 50_000, 30_010); got != 30_010 {
		t.Fatalf("we lead: %d", got)
	}
	// With a store held: unchanged.
	lead(o, "r1", 30_000)
	sold(o, 7, "us", 20_000)
	ix = newIndex(o)
	v = s.auctionView(o, ix)
	if got := s.sealFloor(o, ix, &v, r, 50_000, 30_010); got != 30_010 {
		t.Fatalf("store held: %d", got)
	}
	// Off: unchanged.
	off := mustNew(t, "")
	off.v2State().lossRun = 5
	ix = newIndex(o)
	v = off.auctionView(o, ix)
	if got := off.sealFloor(o, ix, &v, r, 50_000, 30_010); got != 30_010 {
		t.Fatalf("off: %d", got)
	}
}

// liftWorld: saleWorld plus a fourth rival (8 free rival slots for 10 stores), so the first-store budget binds
// on the first round; r1 stands at `high` on store 1 (no stand if high is 0), optionally with a store of ours.
func liftWorld(high int64, held bool) *core.Obs {
	o := saleWorld(1)
	o.Teams = append(o.Teams, core.Team{Name: "r4", Balance: 100_000})
	if held {
		sold(o, 7, "us", 20_000)
	}
	if high > 0 {
		lead(o, "r1", high)
	}
	return o
}

func TestRushTopLift(t *testing.T) {
	const params = `{"auctionHorizon": 120, "topLiftFrac": 0.65}`
	capOf := func(params string, o *core.Obs) int64 {
		s := mustNew(t, params)
		ix := newIndex(o)
		v := s.auctionView(o, ix)
		return s.bidCap(o, ix, &v, &o.Open[0])
	}
	// The best store on sale; the first-store budget, not the store's worth, sets our cap.
	o := liftWorld(0, false)
	main := mustNew(t, `{"auctionHorizon": 120}`)
	ix := newIndex(o)
	v := main.auctionView(o, ix)
	normal := main.bidCap(o, ix, &v, &o.Open[0])
	worth, _ := main.v2Worth(o, ix, &v, ix.store[1])
	free := o.Balance - v.committed
	limit := int64(0.65 * float64(free-2*v.wc))
	high := normal + 3_000
	if worth < float64(limit) || high*11/10 > limit || v.desperate {
		t.Fatalf("setup: worth %.0f, normal cap %d, lift limit %d, desperate %v", worth, normal, limit, v.desperate)
	}
	// A rival stands above it: main stays below the standing bid, the lift goes (1 + mu) x above it.
	if c := capOf(`{"auctionHorizon": 120}`, liftWorld(high, false)); c > high {
		t.Fatalf("main: cap %d should stay below the standing %d", c, high)
	}
	want := int64(1.1 * float64(high+1))
	if c := capOf(params, liftWorld(high, false)); c < want-1 || c > want+1 {
		t.Fatalf("lift: cap %d, want (1+mu) x (high+1) = %d", c, want)
	}
	// Through Act at the snipe time: a bid above the standing high, within the lifted cap.
	o = liftWorld(high, false)
	lift := mustNew(t, params)
	o.NowMs = o.Open[0].EndsAtMs - lift.effectiveSnipeLead(o, cooldownMs(o))
	acts, _ := lift.Act(o)
	if b := kinds(acts, core.Bid); len(b) != 1 || b[0].Amount <= high || b[0].Amount > want+1 {
		t.Fatalf("lift Act: %v (standing %d, cap %d)", acts, high, want)
	}
	// A standing bid beyond the lift limit: the cap stops at the limit.
	if c := capOf(params, liftWorld(limit+5_000, false)); c < normal || c > limit {
		t.Fatalf("beyond the limit: cap %d, want within [%d, %d]", c, normal, limit)
	}
	// The standing bid below our cap: nothing to lift.
	if c := capOf(params, liftWorld(normal/2, false)); c != normal {
		t.Fatalf("standing below the cap: cap %d, want %d", c, normal)
	}
	// With a store held: no lift.
	if a, b := capOf(params, liftWorld(high, true)), capOf(`{"auctionHorizon": 120}`, liftWorld(high, true)); a != b {
		t.Fatalf("store held: lift %d vs main %d", a, b)
	}
}
