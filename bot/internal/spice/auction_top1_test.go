package spice

import (
	"fmt"
	"math"
	"strings"
	"testing"

	"hackitall/bot/internal/core"
)

// Card #148 (auction_top1.go): the top-1 sealed cap, on hand-built sales.

// top1On: the rule on with the suggested values, #131 off (each rule tested alone whatever the defaults are);
// extra fields are appended (encoding/json keeps a key's last value).
func top1New(t *testing.T, extra string) *Spice {
	t.Helper()
	p := "{" + domOff + `, "top1Frac": 0.835`
	if extra != "" {
		p += ", " + extra
	}
	return mustNew(t, p+"}")
}

// hotSale: crowd(saleWorld(onSale)) (us + 6 rivals, 10 stores, store 1 = A+B the best by far, store 2 = B+C next)
// after two cheap one-zone stores (9, 10) went to r1 and r2 at 50k and 49k: two distinct rivals paid >= 0.48 x the
// starting cash, and r3-r6 still hold 100k with two free slots.
func hotSale(onSale int64) *core.Obs {
	o := crowd(saleWorld(onSale))
	sold(o, 9, "r1", 50_000)
	sold(o, 10, "r2", 49_000)
	return o
}

func TestTop1Params(t *testing.T) {
	p := DefaultParams()
	if p.Top1Frac != 0 {
		t.Fatalf("card #148 ships off: top1Frac %v", p.Top1Frac)
	}
	if p.Top1FloorFrac != 0.72 || p.Top1Standout != 1.25 || p.Top1Slot2Frac != 0.17 || p.Top1AccFrac != 0.5 ||
		p.Top1HeatFrac != 0.48 || p.Top1HeatCash != 0.55 || p.Top1HeatK != 2 {
		t.Fatalf("on-values: %+v", p)
	}
	on := parseFile(t, "../../params/c148-on.json")
	if on.Top1Frac != 0.835 {
		t.Fatalf("c148-on.json: top1Frac %v", on.Top1Frac)
	}
	if base := parseFile(t, "../../params/c148-base.json"); base.Top1Frac != 0 {
		t.Fatal("c148-base.json must keep the rule off")
	}
	for _, bad := range []string{`{"top1Frac": -0.1}`, `{"top1Frac": 1.2}`, `{"top1FloorFrac": 2}`, `{"top1Standout": 0.9}`,
		`{"top1Slot2Frac": -1}`, `{"top1AccFrac": 1.5}`, `{"top1HeatFrac": -0.1}`, `{"top1HeatCash": 1.1}`, `{"top1HeatK": -1}`} {
		if _, err := ParseParams([]byte(bad)); err == nil {
			t.Errorf("%s must be refused", bad)
		}
	}
}

// The gate's three conditions, on synthetic profits and prices (alternatives ascending by profit, as v2Worth's).
func TestTop1GateConditions(t *testing.T) {
	s := top1New(t, "")
	o := hotSale(1)
	ix := newIndex(o)
	v := s.auctionView(o, ix)
	free := o.Balance
	budget := 0.17 * float64(free-2*v.wc)
	pi := []float64{10, 20, 60, 80}
	cheap := []float64{1, 1, budget - 1, 40_000} // the acceptable store (pi 60 >= 0.5 x pi_3 = 30) fits slot 2

	e := s.top1Gate(o, &v, 120, pi, cheap, free)
	if !e.top || !e.standout || !e.afford || !e.heat || !e.on() {
		t.Fatalf("standout top, cheap slot 2, hot room: %+v", e)
	}
	if math.Abs(e.ratio-2) > 1e-9 {
		t.Errorf("ratio %.3f, want pi_1 / pi_3 = 120 / 60", e.ratio)
	}
	if e := s.top1Gate(o, &v, 79, pi, cheap, free); e.top || e.on() {
		t.Errorf("not the best unsold store: %+v", e)
	}
	if e := s.top1Gate(o, &v, 85, []float64{70, 80}, []float64{1, 1}, free); !e.top || e.standout || e.on() {
		t.Errorf("flat top (85 / 70 < 1.25): %+v", e)
	}
	// Crumbs at the minimum bid do not count as a second store: only pi >= Top1AccFrac x pi_3.
	dear := []float64{1, 1, budget + 1, 40_000}
	if e := s.top1Gate(o, &v, 120, pi, dear, free); e.afford || e.on() {
		t.Errorf("slot 2 above its budget (only crumbs are cheap): %+v", e)
	}
	if e := top1New(t, `"top1AccFrac": 0.1`).top1Gate(o, &v, 120, pi, dear, free); !e.afford {
		t.Errorf("top1AccFrac 0.1: the pi-20 store at the minimum bid is acceptable: %+v", e)
	}
	if e := s.top1Gate(o, &v, 120, pi[3:], cheap[3:], free); e.top {
		t.Errorf("fewer than three stores left: %+v", e)
	}
}

func TestTop1Heat(t *testing.T) {
	s := top1New(t, "")
	o := crowd(saleWorld(1))
	v := s.auctionView(o, newIndex(o))
	if s.top1Heat(o, &v) {
		t.Fatal("nothing shown yet: cold")
	}
	sold(o, 9, "r1", 50_000)
	if s.top1Heat(o, &v) {
		t.Fatal("one rival at >= 48k: cold (K = 2)")
	}
	sold(o, 10, "r1", 60_000)
	if s.top1Heat(o, &v) {
		t.Fatal("the same rival twice: one distinct rival, cold")
	}
	lead(o, "r2", 48_000) // a rival leading the open round counts too
	if !s.top1Heat(o, &v) {
		t.Fatal("r1 won at 50k, r2 leads at 48k, r3-r6 rich: hot")
	}
	lead(o, "us", 70_000)
	if s.top1Heat(o, &v) {
		t.Fatal("our own bid is not heat")
	}
	lead(o, "r2", 48_000)
	// Only one rival with a free slot keeps >= 55k: cold.
	for _, n := range []string{"r3", "r4", "r5"} {
		team(o, n).Balance = 54_000
	}
	team(o, "r2").Balance = 54_000
	if s.top1Heat(o, &v) {
		t.Fatal("one rich rival left: cold")
	}
	team(o, "r3").Balance = 56_000
	if !s.top1Heat(o, &v) {
		t.Fatal("two rich rivals: hot")
	}
	// A rich rival with no free slot does not count.
	team(o, "r3").Stores = 2
	if s.top1Heat(o, &v) {
		t.Fatal("r3 is full: one rich rival with a slot left, cold")
	}
	team(o, "r3").Stores = 0
	// >= 15 houses: three distinct rivals needed.
	for i := 0; i < 8; i++ {
		o.Teams = append(o.Teams, core.Team{Name: "x" + strings.Repeat("i", i+1), Balance: 100_000})
	}
	if s.top1Heat(o, &v) {
		t.Fatal("15 houses, two hot rivals: cold")
	}
	sold(o, 8, "xi", 48_000)
	if !s.top1Heat(o, &v) {
		t.Fatal("15 houses, three hot rivals: hot")
	}
	// Starting cash unknown: never.
	o.Set.StartingBalance = 0
	if s.top1Heat(o, &v) {
		t.Fatal("no starting cash: off")
	}
}

// Off (top1Frac 0): every cap and bid is the base's, the gate is never evaluated, nothing is reported.
func TestTop1NoOpWhenOff(t *testing.T) {
	for id := int64(1); id <= 8; id++ {
		o := hotSale(id)
		base, off := domNew(t, ""), top1New(t, `"top1Frac": 0, "top1Slot2Frac": 1`)
		ix := newIndex(o)
		vb, vo := base.auctionView(o, ix), off.auctionView(o, ix)
		if a, b := base.bidCap(o, ix, &vb, &o.Open[0]), off.bidCap(o, ix, &vo, &o.Open[0]); a != b {
			t.Errorf("store %d: base cap %d, off cap %d", id, a, b)
		}
		st := ix.store[id]
		if _, _, on := off.v2WorthGate(o, ix, &vo, st); on {
			t.Errorf("store %d: gate on with top1Frac 0", id)
		}
		if got := off.top1Amount(o, ix, &vo, &o.Open[0], 90_000, 30_000); got != 30_000 {
			t.Errorf("store %d: off floor moved the bid to %d", id, got)
		}
		for k := range off.rep {
			if strings.Contains(k, "top1") {
				t.Errorf("store %d: report key %s with the rule off", id, k)
			}
		}
	}
}

// On, hot room, the standout store 1 on sale with no store held: its cap rises from the first-store budget to
// Top1Frac of the cash for two stores, within the slot-2 reserve; the decisive bid is floored at min(cap, 72k).
func TestTop1LiftsCapAndFloor(t *testing.T) {
	o := hotSale(1)
	base, on := domNew(t, ""), top1New(t, `"top1Slot2Frac": 1`)
	ix := newIndex(o)
	vb, vo := base.auctionView(o, ix), on.auctionView(o, ix)
	spend := float64(o.Balance - 2*vb.wc)
	cb, co := base.bidCap(o, ix, &vb, &o.Open[0]), on.bidCap(o, ix, &vo, &o.Open[0])
	if float64(cb) > 0.5*spend+1 {
		t.Fatalf("base: cap %d above the first-store budget %.0f", cb, 0.5*spend)
	}
	if co <= cb || float64(co) > 0.835*spend+1 {
		t.Fatalf("on: cap %d, want above the base's %d and within 0.835 x %.0f", co, cb, spend)
	}
	_, avail, gate := on.v2WorthGate(o, ix, &vo, ix.store[1])
	if !gate || float64(co) > avail+1 {
		t.Fatalf("gate %v, cap %d, avail %.0f (the reserve for slot 2 holds)", gate, co, avail)
	}
	if on.rep["aguard_top1_on"] != 1 || on.rep["aguard_top1_standout"] != 1 || on.rep["aguard_top1_heat"] != 1 {
		t.Fatalf("report: %v", on.rep)
	}
	if got := on.top1Amount(o, ix, &vo, &o.Open[0], co, 40_000); got != min(co, 72_000) {
		t.Fatalf("floor: %d, want min(cap %d, 72,000)", got, co)
	}
	if got := on.top1Amount(o, ix, &vo, &o.Open[0], co, co); got != co {
		t.Fatalf("a bid above the floor is kept: %d", got)
	}
	// The second-best store (2) on sale: not the top store, nothing changes.
	o2 := hotSale(2)
	ix2 := newIndex(o2)
	vb2, vo2 := base.auctionView(o2, ix2), on.auctionView(o2, ix2)
	if a, b := base.bidCap(o2, ix2, &vb2, &o2.Open[0]), on.bidCap(o2, ix2, &vo2, &o2.Open[0]); a != b {
		t.Fatalf("store 2: base cap %d, on cap %d", a, b)
	}
	// Cold room (no rival paid >= 48k): nothing changes.
	o3 := crowd(saleWorld(1))
	ix3 := newIndex(o3)
	vb3, vo3 := base.auctionView(o3, ix3), on.auctionView(o3, ix3)
	if a, b := base.bidCap(o3, ix3, &vb3, &o3.Open[0]), on.bidCap(o3, ix3, &vo3, &o3.Open[0]); a != b {
		t.Fatalf("cold room: base cap %d, on cap %d", a, b)
	}
}

// Never with a store held (or a round led), never with three slots.
func TestTop1NeverWithStoreHeld(t *testing.T) {
	on := top1New(t, `"top1Slot2Frac": 1`)
	base := domNew(t, "")
	o := hotSale(1)
	sold(o, 8, "us", 5_000)
	ix := newIndex(o)
	vb, vo := base.auctionView(o, ix), on.auctionView(o, ix)
	if on.top1Applies(o, ix, &vo) {
		t.Fatal("a store held: the rule must not apply")
	}
	if a, b := base.bidCap(o, ix, &vb, &o.Open[0]), on.bidCap(o, ix, &vo, &o.Open[0]); a != b {
		t.Fatalf("store held: base cap %d, on cap %d", a, b)
	}
	if got := on.top1Amount(o, ix, &vo, &o.Open[0], 90_000, 30_000); got != 30_000 {
		t.Fatalf("store held: floor moved the bid to %d", got)
	}
	o = hotSale(1)
	o.Set.MaxStores = 3
	ix = newIndex(o)
	vo = on.auctionView(o, ix)
	if on.top1Applies(o, ix, &vo) {
		t.Fatal("three slots: the rule is for two")
	}
	o = hotSale(1)
	ix = newIndex(o)
	vo = on.auctionView(o, ix)
	vo.holding = 1 // a round we lead
	if on.top1Applies(o, ix, &vo) {
		t.Fatal("leading a round: the rule must not apply")
	}
}

// Top1CheapN: the observed slot-2 side. An acceptable store (expected customers >= 0.5 x the third-best unsold's)
// that sold within the post-top budget (free - 2 wc - 72k), or went unsold, counts; dear or small ones do not.
func TestTop1CheapGate(t *testing.T) {
	o := hotSale(1)
	s := top1New(t, `"top1Slot2Frac": 1, "top1CheapN": 1`)
	ix := newIndex(o)
	v := s.auctionView(o, ix)
	s.v2Observe(o, ix, &v)
	third := ix.store[3]
	e := s.top1CheapGate(o, ix, &v, top1Eval{top: true, afford: true}, third, o.Balance)
	if e.cheap != 0 || e.afford {
		t.Fatalf("stores 9 and 10 sold at 49-50k (dear): cheap %d afford %v", e.cheap, e.afford)
	}
	// Store 8 (one zone, like the third best) goes unsold: a cheap acceptable store was there.
	o.Open = []core.Round{{ID: 108, StoreID: 8, EndsAtMs: o.NowMs + 5000, Open: true}}
	ix = newIndex(o)
	v = s.auctionView(o, ix)
	s.v2Observe(o, ix, &v)
	sold(o, 8, "", 0)
	o.Open = []core.Round{{ID: 101, StoreID: 1, EndsAtMs: o.NowMs + 10_000, Open: true}}
	ix = newIndex(o)
	v = s.auctionView(o, ix)
	e = s.top1CheapGate(o, ix, &v, top1Eval{top: true, afford: true}, ix.store[3], o.Balance)
	if e.cheap != 1 || !e.afford {
		t.Fatalf("store 8 unsold: cheap %d afford %v", e.cheap, e.afford)
	}
	// Count only (Top1CheapN 0): never gates.
	s0 := top1New(t, `"top1Slot2Frac": 1`)
	if e := s0.top1CheapGate(o, ix, &v, top1Eval{top: true, afford: true}, ix.store[3], o.Balance); !e.afford {
		t.Fatal("top1CheapN 0 must not gate")
	}
}

// Top1MinG: the slot-2 condition by the room's size. The test world's guaranteed leftovers are what the gate
// records; asking for one more closes the gate (and the cap is the base's), asking for exactly that many keeps it.
func TestTop1MinG(t *testing.T) {
	o := hotSale(1)
	ix := newIndex(o)
	s := top1New(t, `"top1Slot2Frac": 1`)
	v := s.auctionView(o, ix)
	if _, _, on := s.v2WorthGate(o, ix, &v, ix.store[1]); !on {
		t.Fatal("gate off without top1MinG")
	}
	g := s.guardState().top1Last.g
	keep := top1New(t, fmt.Sprintf(`"top1Slot2Frac": 1, "top1MinG": %d`, max(g, 1)))
	vk := keep.auctionView(o, ix)
	if _, _, on := keep.v2WorthGate(o, ix, &vk, ix.store[1]); on != (g >= 1) {
		t.Fatalf("top1MinG %d with %d guaranteed leftovers: gate %v", max(g, 1), g, on)
	}
	shut := top1New(t, fmt.Sprintf(`"top1Slot2Frac": 1, "top1MinG": %d`, g+1))
	vs := shut.auctionView(o, ix)
	if _, _, on := shut.v2WorthGate(o, ix, &vs, ix.store[1]); on {
		t.Fatalf("top1MinG %d with %d guaranteed leftovers: gate on", g+1, g)
	}
	base := domNew(t, "")
	vb := base.auctionView(o, ix)
	if a, b := base.bidCap(o, ix, &vb, &o.Open[0]), shut.bidCap(o, ix, &vs, &o.Open[0]); a != b {
		t.Fatalf("gate shut by top1MinG: cap %d, base %d", b, a)
	}
}
