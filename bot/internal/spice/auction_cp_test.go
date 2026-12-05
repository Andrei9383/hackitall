package spice

import (
	"testing"

	"hackitall/bot/internal/core"
)

// Card #135 (auction_cp.go): the cheap-partner rule on a hand-built sale. cpWorld is saleWorld with store 3 alone
// in a zone D of `pop` people (zone A keeps stores 1, 4-6): at pop 170 it is worth about 0.7 x the second-best
// store (2) but not within GuardWantTol of it, so slot discipline vetoes it; at pop 100 about 0.4 x.

const cpParams = `{"cheapPartnerFrac": 0.15}`

func cpWorld(pop int) *core.Obs {
	o := saleWorld(3)
	o.Zones[0].Stores = []int64{1, 4, 5, 6}
	o.Zones = append(o.Zones, core.Zone{ID: 4, Name: "D", Population: pop, Stores: []int64{3}})
	o.Stores[2].Zones = []int64{4}
	return o
}

func TestCPDefaultsOff(t *testing.T) {
	p := DefaultParams()
	if p.CheapPartnerFrac != 0 || p.CheapPartnerTol != 0.65 {
		t.Fatalf("card #135: the cheap partner must be off by default (tol 0.65): %+v", p)
	}
	for _, bad := range []string{`{"cheapPartnerFrac": -0.1}`, `{"cheapPartnerFrac": 1}`, `{"cheapPartnerTol": -0.1}`,
		`{"cheapPartnerTol": 1.5}`} {
		if _, err := ParseParams([]byte(bad)); err == nil {
			t.Errorf("%s must be refused", bad)
		}
	}
	for _, f := range []string{"c135-cp.json", "c135-cp-lift75.json", "c135-all.json"} {
		if q := parseFile(t, "../../params/"+f); q.CheapPartnerFrac <= 0 {
			t.Errorf("%s: cheapPartnerFrac %.2f", f, q.CheapPartnerFrac)
		}
	}
}

// cpState: the view, the store's value and the rule's verdicts for round 0 of o.
func cpState(t *testing.T, s *Spice, o *core.Obs) (v auctionView, ok, veto bool, capV int64, limit float64) {
	t.Helper()
	ix := newIndex(o)
	v = s.auctionView(o, ix)
	r := &o.Open[0]
	val := s.auctionStoreValue(ix, &v, ix.store[r.StoreID])
	return v, s.cheapPartnerOK(o, &v, r, val), s.guardVeto(o, &v, r, val), s.bidCap(o, ix, &v, r), s.cheapPartnerLimit(o, &v)
}

func TestCPWantedAtLimit(t *testing.T) {
	o := cpWorld(170)
	main := mustNew(t, "")
	_, ok, veto, mainCap, _ := cpState(t, main, o)
	if ok || !veto {
		t.Fatalf("main: rule off (%v), discipline must veto store 3 (%v)", ok, veto)
	}
	cp := mustNew(t, cpParams)
	v, ok, veto, capV, limit := cpState(t, cp, o)
	if !ok || veto {
		t.Fatalf("cheap partner: qualifies %v, vetoed %v", ok, veto)
	}
	if want := int64(0.15 * float64(o.Balance-2*v.wc)); capV != want || int64(limit) != want {
		t.Fatalf("cap %d, limit %.0f, want 0.15 x (cash - 2 wc) = %d (main's cap %d)", capV, limit, want, mainCap)
	}
	if cp.rep["aguard_cpartner"] != 1 {
		t.Fatalf("not counted: %v", cp.rep)
	}
	// Through Act at the snipe time: main sends nothing, the rule one bid within L.
	for _, tc := range []struct {
		params string
		bids   int
	}{{"", 0}, {cpParams, 1}} {
		o := cpWorld(170)
		s := mustNew(t, tc.params)
		o.NowMs = o.Open[0].EndsAtMs - s.effectiveSnipeLead(o, cooldownMs(o))
		acts, _ := s.Act(o)
		b := kinds(acts, core.Bid)
		if len(b) != tc.bids {
			t.Fatalf("%q: bids %v, want %d", tc.params, acts, tc.bids)
		}
		if tc.bids == 1 && (b[0].Amount < 1 || b[0].Amount > capV) {
			t.Fatalf("%q: bid %d outside [1, %d]", tc.params, b[0].Amount, capV)
		}
	}
	// A rival standing below L: still ours to take, within L.
	o = cpWorld(170)
	lead(o, "r1", int64(limit)/2)
	if _, ok, veto, c, _ := cpState(t, mustNew(t, cpParams), o); !ok || veto || c != int64(limit) {
		t.Fatalf("rival below L: qualifies %v, vetoed %v, cap %d (L %.0f)", ok, veto, c, limit)
	}
}

func TestCPNotApplied(t *testing.T) {
	limit := func() int64 {
		o := cpWorld(170)
		_, _, _, _, l := cpState(t, mustNew(t, cpParams), o)
		return int64(l)
	}()
	for _, tc := range []struct {
		name string
		o    func() *core.Obs
	}{
		{"a rival stands at L", func() *core.Obs { o := cpWorld(170); lead(o, "r1", limit); return o }},
		{"a store held", func() *core.Obs { o := cpWorld(170); sold(o, 7, "us", 20_000); return o }},
		{"a weak store", func() *core.Obs { return cpWorld(100) }},
		{"DNQSafetyRounds or fewer rounds left", func() *core.Obs {
			o := cpWorld(170)
			for i, id := range []int64{4, 5, 6, 8, 9, 10} {
				sold(o, id, []string{"r1", "r2", "r3", "", "", ""}[i], 10_000)
			}
			return o
		}},
	} {
		o := tc.o()
		_, mainOK, mainVeto, mainCap, _ := cpState(t, mustNew(t, ""), o)
		_, ok, veto, c, _ := cpState(t, mustNew(t, cpParams), tc.o())
		if mainOK || ok || veto != mainVeto || c != mainCap {
			t.Errorf("%s: qualifies %v, vetoed %v / %v (main), cap %d / %d (main)", tc.name, ok, veto, mainVeto, c, mainCap)
		}
	}
}

// A cheap-partner bid that loses does not lower our win rate on contested rounds.
func TestCPOmegaFilter(t *testing.T) {
	for _, tc := range []struct {
		cheap bool
		want  float64
	}{{false, 0.4}, {true, 0.5}} {
		s := mustNew(t, cpParams)
		o := cpWorld(170)
		r := o.Open[0]
		b := s.bid(r.ID)
		b.amount = 9_000
		if tc.cheap {
			s.guardMark("cpartner", r.ID)
		}
		o.Open = nil
		sold(o, 3, "r1", 12_000)
		o.Open = []core.Round{{ID: 104, StoreID: 4, EndsAtMs: o.NowMs + 10_000, Open: true}}
		ix := newIndex(o)
		v := s.auctionView(o, ix)
		s.v2Observe(o, ix, &v)
		if w := s.v2State(); w.omega < tc.want-1e-9 || w.omega > tc.want+1e-9 {
			t.Errorf("cheap %v: omega %.3f, want %.3f", tc.cheap, w.omega, tc.want)
		}
	}
}

// fillWorld: we bought store 1 (two zones) for `paid`; the round of store 7 (zone C) is open, nobody stands on it
// unless high > 0; stores 2-6 (better) and 8-10 (as good) are still to come.
func fillWorld(paid, high int64) *core.Obs {
	o := saleWorld(7)
	sold(o, 1, "us", paid)
	if high > 0 {
		lead(o, "r1", high)
	}
	return o
}

const fillParams = `{"slot2Fill": true}`

func TestFillDefaultsOff(t *testing.T) {
	if DefaultParams().Slot2Fill {
		t.Fatal("card #135: slot2Fill must be off by default")
	}
	for _, f := range []string{"c135-fill.json", "c135-fill-lift75.json"} {
		if !parseFile(t, "../../params/"+f).Slot2Fill {
			t.Errorf("%s: slot2Fill off", f)
		}
	}
}

func TestFillPoorLastSlot(t *testing.T) {
	// 14k left after a dear first store: the better stores to come cost more than cash minus working capital.
	o := fillWorld(86_000, 0)
	_, _, mainVeto, mainCap, _ := cpState(t, mustNew(t, ""), o)
	if !mainVeto {
		t.Fatalf("setup: main must veto the weak store (cap %d)", mainCap)
	}
	fill := mustNew(t, fillParams)
	ix := newIndex(o)
	v := fill.auctionView(o, ix)
	if !fill.slot2FillOK(o, ix, &v, &o.Open[0]) {
		t.Fatal("slot2Fill: the last slot should take the weak store")
	}
	_, _, veto, c, _ := cpState(t, fill, fillWorld(86_000, 0))
	if veto || c != 1 {
		t.Fatalf("slot2Fill: vetoed %v, cap %d (want the minimum bid, 1)", veto, c)
	}
	// Through Act at the snipe time: main sends nothing, slot2Fill the minimum bid.
	for _, tc := range []struct {
		params string
		bids   int
	}{{"", 0}, {fillParams, 1}} {
		o := fillWorld(86_000, 0)
		s := mustNew(t, tc.params)
		o.NowMs = o.Open[0].EndsAtMs - s.effectiveSnipeLead(o, cooldownMs(o))
		acts, _ := s.Act(o)
		b := kinds(acts, core.Bid)
		if len(b) != tc.bids || (tc.bids == 1 && b[0].Amount != 1) {
			t.Fatalf("%q: bids %v, want %d at 1", tc.params, acts, tc.bids)
		}
		if tc.bids == 1 && s.rep["aguard_slot2fill"] == 0 {
			t.Fatalf("%q: not counted", tc.params)
		}
	}
}

func TestFillNotApplied(t *testing.T) {
	for _, tc := range []struct {
		name string
		o    func() *core.Obs
	}{
		{"rich: a better store is affordable", func() *core.Obs { return fillWorld(5_000, 0) }},
		{"a rival stands on the round", func() *core.Obs { return fillWorld(86_000, 100) }},
		{"two free slots", func() *core.Obs { return saleWorld(7) }},
	} {
		_, _, mainVeto, mainCap, _ := cpState(t, mustNew(t, ""), tc.o())
		s := mustNew(t, fillParams)
		o := tc.o()
		ix := newIndex(o)
		v := s.auctionView(o, ix)
		ok := s.slot2FillOK(o, ix, &v, &o.Open[0])
		_, _, veto, c, _ := cpState(t, s, tc.o())
		if ok || veto != mainVeto || c != mainCap {
			t.Errorf("%s: applies %v, vetoed %v / %v (main), cap %d / %d (main)", tc.name, ok, veto, mainVeto, c, mainCap)
		}
	}
}

func TestLastRoundOneStoreBids(t *testing.T) {
	// Scouting #2 (#136) item 3: holding one store, the last round of the sale, no standing bid: main spice bids
	// (without slot2Fill), even after a dear first store. Every other store's round is closed (unsold).
	for _, paid := range []int64{43_000, 86_000} {
		o := fillWorld(paid, 0)
		for id := int64(2); id <= 10; id++ {
			if id != 7 {
				sold(o, id, "", 0)
			}
		}
		s := mustNew(t, "")
		o.NowMs = o.Open[0].EndsAtMs - s.effectiveSnipeLead(o, cooldownMs(o))
		acts, _ := s.Act(o)
		if b := kinds(acts, core.Bid); len(b) != 1 || b[0].Amount < 1 {
			t.Fatalf("paid %d: bids %v, want one bid on the last round", paid, acts)
		}
	}
}

func TestFillWCLimit(t *testing.T) {
	// 25k left (budget 14.2k > 2 wc of 5.4k): with slot2FillWC 2 (default) the normal rules decide; with 0 the fill
	// applies as soon as the better stores to come look unaffordable.
	for _, tc := range []struct {
		params string
		want   bool
	}{{`{"slot2Fill": true, "slot2FillWC": 0}`, true}, {fillParams, false}} {
		o := fillWorld(75_000, 0)
		s := mustNew(t, tc.params)
		ix := newIndex(o)
		v := s.auctionView(o, ix)
		if got := s.slot2FillOK(o, ix, &v, &o.Open[0]); got != tc.want {
			t.Errorf("%s: applies %v, want %v (wc %d)", tc.params, got, tc.want, v.wc)
		}
	}
	if _, err := ParseParams([]byte(`{"slot2FillWC": -1}`)); err == nil {
		t.Error("slot2FillWC -1 must be refused")
	}
}
