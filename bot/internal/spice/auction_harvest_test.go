package spice

import (
	"testing"

	"hackitall/bot/internal/core"
)

// Card #168 (auction_harvest.go): anti-anchor floor, cheap premium sweep, slot-2 patience. saleWorld: stores 1 (A+B)
// and 2 (B+C) have two zones (premium), 3..10 one zone; starting cash 100k.

func harvNew(t *testing.T, extra string) *Spice {
	t.Helper()
	p := "{" + domOff + `, "harvFloorLo": 0.03`
	if extra != "" {
		p += ", " + extra
	}
	return mustNew(t, p+"}")
}

func TestHarvParams(t *testing.T) {
	p := DefaultParams()
	if p.HarvFloorLo != 0 || p.HarvSweep || p.HarvPatience {
		t.Fatalf("card #168 ships off: %+v", p)
	}
	if p.HarvFloorHi != 0.05 || p.HarvFloorMul != 1.15 || p.HarvGoodFrac != 0.8 {
		t.Fatalf("on-values: %+v", p)
	}
	if h := parseFile(t, "../../params/c168-h1.json"); h.HarvFloorLo != 0.03 || !h.HarvSweep || h.HarvPatience ||
		h.ConcFrac != 0.92 || !h.TightSupply {
		t.Fatalf("c168-h1.json = sunday-rc2b + c159-w5 + 1a + 1b: %+v", h)
	}
	for _, bad := range []string{`{"harvFloorLo": -0.1}`, `{"harvFloorLo": 0.6}`, `{"harvFloorHi": 0.9}`,
		`{"harvFloorMul": -1}`, `{"harvGoodFrac": -1}`} {
		if _, err := ParseParams([]byte(bad)); err == nil {
			t.Errorf("%s must be refused", bad)
		}
	}
}

func harvCtx(s *Spice, o *core.Obs) (*index, auctionView) {
	ix := newIndex(o)
	return ix, s.auctionView(o, ix)
}

func TestHarvFloor(t *testing.T) {
	s := harvNew(t, "")
	o := crowd(saleWorld(1))
	ix, v := harvCtx(s, o)
	if f := s.harvFloor(o, ix, &v); f != 3000 {
		t.Fatalf("no cheap win seen: 0.03 x 100k, got %v", f)
	}
	// A rival's 2k anchor on a premium store, a cheap one-zone close and a dear premium close.
	sold(o, 2, "r1", 3_600)
	sold(o, 3, "r2", 4_900)
	ix, v = harvCtx(s, o)
	if f := s.harvFloor(o, ix, &v); f != 1.15*3_600 {
		t.Fatalf("1.15 x the dearest cheap premium win (one-zone closes do not count): got %v", f)
	}
	o = crowd(saleWorld(1))
	sold(o, 2, "r1", 4_800)
	ix, v = harvCtx(s, o)
	if f := s.harvFloor(o, ix, &v); f != 5000 {
		t.Fatalf("at most 0.05 x the starting cash: got %v", f)
	}
	o = crowd(saleWorld(1))
	sold(o, 2, "r1", 40_000)
	ix, v = harvCtx(s, o)
	if f := s.harvFloor(o, ix, &v); f != 3000 {
		t.Fatalf("a dear close is not an anchor: got %v", f)
	}
	if f := mustNew(t, "{"+domOff+"}").harvFloor(o, ix, &v); f != 0 {
		t.Fatalf("off: no floor, got %v", f)
	}
}

func TestHarvAmount(t *testing.T) {
	s := harvNew(t, "")
	o := crowd(saleWorld(1))
	ix, v := harvCtx(s, o)
	r := &o.Open[0]
	a := s.harvAmount(o, ix, &v, r, 50_000, 7)
	if a < 3001 || a > 3200 {
		t.Fatalf("premium store, a 7-credit bid: lifted to 3000 + jitter (1..200), got %d", a)
	}
	if b := s.harvAmount(o, ix, &v, r, 50_000, 7); b != a {
		t.Fatalf("the jitter is drawn once per round: %d then %d", a, b)
	}
	if a := s.harvAmount(o, ix, &v, r, 2_500, 7); a != 2_500 {
		t.Fatalf("never above the cap: got %d", a)
	}
	if a := s.harvAmount(o, ix, &v, r, 50_000, 20_000); a != 20_000 {
		t.Fatalf("a bid above the floor is kept: got %d", a)
	}
	o3 := crowd(saleWorld(3))
	ix3, v3 := harvCtx(s, o3)
	if a := s.harvAmount(o3, ix3, &v3, &o3.Open[0], 50_000, 7); a != 7 {
		t.Fatalf("one-zone store: untouched, got %d", a)
	}
	off := mustNew(t, "{"+domOff+"}")
	if a := off.harvAmount(o, ix, &v, r, 50_000, 7); a != 7 {
		t.Fatalf("off: untouched, got %d", a)
	}
	v.desperate = true
	if a := s.harvAmount(o, ix, &v, r, 50_000, 7); a != 7 {
		t.Fatalf("desperate: the survival path decides, got %d", a)
	}
}

func TestHarvGood(t *testing.T) {
	s := harvNew(t, `"harvSweep": true`)
	o := crowd(saleWorld(1))
	ix, v := harvCtx(s, o)
	if !s.harvGood(o, ix, &v, ix.store[1]) {
		t.Fatal("store 1 is a good premium store")
	}
	if s.harvGood(o, ix, &v, ix.store[3]) {
		t.Fatal("a one-zone store is never swept")
	}
}

func TestHarvWait(t *testing.T) {
	s := harvNew(t, `"harvPatience": true`)
	// We hold store 1 (paid 40k: 60k left); store 3 (one zone) is on sale, store 2 (two zones) is still to come.
	o := crowd(saleWorld(3))
	sold(o, 1, "us", 40_000)
	ix, v := harvCtx(s, o)
	if s.harvWait(o, ix, &v, ix.store[3]) {
		t.Fatal("six rivals at 100k against one premium store to come: they out-cash us, take the store on sale")
	}
	// Every rival but r1 is down to 20k: one rival holds our cash, one premium store to come... still not fewer.
	for _, n := range []string{"r2", "r3", "r4", "r5", "r6"} {
		team(o, n).Balance = 20_000
	}
	ix, v = harvCtx(s, o)
	if s.harvWait(o, ix, &v, ix.store[3]) {
		t.Fatal("one rich rival against one premium store to come: it can take it, take the store on sale")
	}
	team(o, "r1").Balance = 20_000
	ix, v = harvCtx(s, o)
	if !s.harvWait(o, ix, &v, ix.store[3]) {
		t.Fatal("no rival holds our cash and a premium store is to come: wait for it")
	}
	if s.harvWait(o, ix, &v, ix.store[2]) {
		t.Fatal("a premium store on sale is never skipped by the patience rule")
	}
	if mustNew(t, "{"+domOff+"}").harvVeto(o, ix, &v, &o.Open[0], 0, new(int64)) != mustNew(t, "{"+domOff+"}").guardVeto(o, &v, &o.Open[0], 0) {
		t.Fatal("off: harvVeto is guardVeto")
	}
}
