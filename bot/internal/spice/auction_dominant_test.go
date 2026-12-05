package spice

import (
	"math"
	"testing"

	"hackitall/bot/internal/core"
)

// Card #131 (auction_dominant.go): a dominant store, on hand-built sales.

// c131DomGl: card #131's defaults (params/c131-dom-gl.json); the #142 scratch keeps main's.
const c131DomGl = `{"domLiftMax": 0.95, "domRatioLo": 1.25, "domRatioHi": 4, "domKeepRatio": 3, "domFullBid": true, "domFirstLeadMs": 700, "domLeadRatio": 3}`

const domAll = `{"domLiftMax": 0.95, "domRatioLo": 2, "domRatioHi": 4, "domKeepRatio": 3, "domFullBid": true}`

// domWorld: saleWorld plus zone D (3,000 people) served by store 1 alone (shelf 3,000), and three more rivals
// (r4-r6) so that every store is fought for: 12 rival slots for 10 stores, no guaranteed leftover.
func domWorld(onSale int64) *core.Obs {
	o := crowd(saleWorld(onSale))
	o.Zones = append(o.Zones, core.Zone{ID: 4, Name: "D", Population: 3000, Stores: []int64{1}})
	o.Stores[0].Zones = []int64{1, 2, 4}
	o.Stores[0].Shelf = 3000
	return o
}

// crowd adds rivals r4-r6 with 100k and two free slots each.
func crowd(o *core.Obs) *core.Obs {
	for _, n := range []string{"r4", "r5", "r6"} {
		o.Teams = append(o.Teams, core.Team{Name: n, Balance: 100_000})
	}
	return o
}

// domOff: every card #131 switch off (main before the rule), on the tests' ramp rho 2..4. domNew(t, extra) =
// domOff plus the given fields ("" = off), so each part is tested alone whatever the defaults are
// (encoding/json keeps a key's last value).
const domOff = `"domLiftMax": 0, "domKeepRatio": 0, "domFullBid": false, "domFirstLeadMs": 0, "domRatioLo": 2, "domRatioHi": 4`

func domNew(t *testing.T, extra string) *Spice {
	t.Helper()
	if extra != "" {
		extra = ", " + extra
	}
	return mustNew(t, "{"+domOff+extra+"}")
}

func TestDomParams(t *testing.T) {
	t.Skip("card #142 scratch: #131 is off by default here (= main); the gauntlet turns it on per variant")
	p := DefaultParams()
	if p.DomLiftMax != 0.95 || p.DomRatioLo != 1.25 || p.DomRatioHi != 4 || p.DomKeepRatio != 3 || !p.DomFullBid ||
		p.DomFirstLeadMs != 700 {
		t.Fatalf("card #131: the rule is on by default (c131-dom-gl.json's values): %+v", p)
	}
	if d := parseFile(t, "../../params/c131-dom-gl.json"); d != p {
		t.Fatal("c131-dom-gl.json differs from DefaultParams()")
	}
	if d := parseFile(t, "../../params/c131-off.json"); d.DomLiftMax != 0 || d.DomKeepRatio != 0 || d.DomFullBid || d.DomFirstLeadMs != 0 {
		t.Fatalf("c131-off.json must turn every switch off: %+v", d)
	}
	if d := parseFile(t, "../../params/default.json"); d != p {
		t.Fatal("default.json differs from DefaultParams()")
	}
	for _, bad := range []string{`{"domLiftMax": -0.1}`, `{"domLiftMax": 1.2}`, `{"domRatioLo": 0.5}`, `{"domFirstLeadMs": -1}`,
		`{"domRatioLo": 3, "domRatioHi": 2}`, `{"domKeepRatio": -1}`, `{"domKeepRatio": 0.5}`} {
		if _, err := ParseParams([]byte(bad)); err == nil {
			t.Errorf("%s must be refused", bad)
		}
	}
	for _, f := range []string{"c131-dom.json", "c131-dom-x.json", "c131-dom-g.json", "c131-dom-lead.json", "c131-off.json", "c131-dom-gl.json"} {
		parseFile(t, "../../params/"+f)
	}
}

func TestDomShare(t *testing.T) {
	s := mustNew(t, domAll)
	for _, tc := range []struct{ rho, want float64 }{{1, 0.5}, {2, 0.5}, {3, 0.725}, {4, 0.95}, {40, 0.95},
		{math.Inf(1), 0.95}} {
		if got := s.domShare(tc.rho); math.Abs(got-tc.want) > 1e-9 {
			t.Errorf("rho %.1f: share %.3f, want %.3f", tc.rho, got, tc.want)
		}
	}
	if got := domNew(t, "").domShare(10); got != 0.5 {
		t.Errorf("off: share %.3f, want FirstStoreBudgetFrac", got)
	}
	if domRho(10, 0) != math.Inf(1) || domRho(0, 0) != 1 || domRho(6, 3) != 2 {
		t.Error("domRho")
	}
}

func TestDomTop(t *testing.T) {
	s := mustNew(t, domAll)
	o := domWorld(3)
	ix := newIndex(o)
	v := s.auctionView(o, ix)
	top, rho := s.domTop(o, ix, &v)
	if top != 1 || rho < 4 {
		t.Fatalf("domWorld: top %d rho %.2f, want store 1 and rho >= 4", top, rho)
	}
	// Store 1 sold: the two-zone store 2 is the best of the rest, ahead of the one-zone stores but not by 3x.
	sold(o, 1, "r1", 50_000)
	ix = newIndex(o)
	v = s.auctionView(o, ix)
	if top, rho = s.domTop(o, ix, &v); top != 2 || rho >= 3 {
		t.Fatalf("store 1 sold: top %d rho %.2f", top, rho)
	}
	// saleWorld (no dominant store).
	o = crowd(saleWorld(3))
	ix = newIndex(o)
	v = s.auctionView(o, ix)
	if _, rho = s.domTop(o, ix, &v); rho >= 2 {
		t.Fatalf("saleWorld: rho %.2f, want < 2", rho)
	}
}

// Without a dominant store every switch is a no-op: the cap of every store is main's.
func TestDomNoOpBalanced(t *testing.T) {
	for id := int64(1); id <= 10; id++ {
		o := crowd(saleWorld(id))
		main, dom := domNew(t, ""), mustNew(t, domAll)
		ix := newIndex(o)
		vm, vd := main.auctionView(o, ix), dom.auctionView(o, ix)
		if a, b := main.bidCap(o, ix, &vm, &o.Open[0]), dom.bidCap(o, ix, &vd, &o.Open[0]); a != b {
			t.Errorf("store %d: main cap %d, dominance cap %d", id, a, b)
		}
		if dom.domKeep(o, ix, &vd, &o.Open[0]) {
			t.Errorf("store %d: kept", id)
		}
	}
}

// Lift: no store yet, the dominant store on sale: its cap rises from half the cash for two stores to 0.95.
func TestDomLift(t *testing.T) {
	o := domWorld(1)
	main, dom := domNew(t, ""), domNew(t, `"domLiftMax": 0.95`)
	ix := newIndex(o)
	vm, vd := main.auctionView(o, ix), dom.auctionView(o, ix)
	spend := float64(o.Balance - 2*vm.wc)
	cm, cd := main.bidCap(o, ix, &vm, &o.Open[0]), dom.bidCap(o, ix, &vd, &o.Open[0])
	if float64(cm) > 0.5*spend+1 {
		t.Fatalf("main: cap %d above the first-store budget %.0f", cm, 0.5*spend)
	}
	// Within 0.95 x the cash for two stores and what the cheapest alternative's predicted price leaves.
	if float64(cd) < 0.75*spend || float64(cd) > 0.95*spend+1 {
		t.Fatalf("lift: cap %d, want 0.75-0.95 x %.0f", cd, spend)
	}
	if dom.rep["aguard_dom_lift"] != 1 {
		t.Fatal("lift not counted")
	}
}

// Reserve: no store yet, a small store on sale while the dominant one is still to come: it may take only what the
// dominant store's share leaves.
func TestDomReserve(t *testing.T) {
	o := domWorld(3)
	main, dom := domNew(t, ""), domNew(t, `"domLiftMax": 0.95`)
	ix := newIndex(o)
	vm, vd := main.auctionView(o, ix), dom.auctionView(o, ix)
	spend := float64(o.Balance - 2*vm.wc)
	cm, cd := main.bidCap(o, ix, &vm, &o.Open[0]), dom.bidCap(o, ix, &vd, &o.Open[0])
	if float64(cd) > 0.05*spend+1 || cd >= cm {
		t.Fatalf("reserve: cap %d (main %d), want <= 0.05 x %.0f", cd, cm, spend)
	}
	if dom.rep["aguard_dom_reserve"] != 1 {
		t.Fatal("reserve not counted")
	}
	// The dominant store sold: main's cap again.
	sold(o, 1, "r1", 90_000)
	ix = newIndex(o)
	vm, vd = main.auctionView(o, ix), dom.auctionView(o, ix)
	if a, b := main.bidCap(o, ix, &vm, &o.Open[0]), dom.bidCap(o, ix, &vd, &o.Open[0]); a != b {
		t.Fatalf("dominant store sold: main %d, dominance %d", a, b)
	}
}

// bidsAtSnipe: the bids spice sends on the open round at its snipe time.
func bidsAtSnipe(s *Spice, o *core.Obs) []core.Action {
	o.NowMs = o.Open[0].EndsAtMs - s.effectiveSnipeLead(o, cooldownMs(o))
	acts, _ := s.Act(o)
	return kinds(acts, core.Bid)
}

// Keep: holding one store with one free slot left, no bid on a small store while the dominant one is to come.
// Store 2 (two zones) is sold first, so that what is left besides store 1 are one-zone stores, as on m3.
func TestDomKeep(t *testing.T) {
	keep := `"domKeepRatio": 3`
	held := func(onSale int64) *core.Obs {
		o := domWorld(onSale)
		sold(o, 2, "r2", 30_000)
		sold(o, 3, "us", 10_000)
		return o
	}
	if b := bidsAtSnipe(domNew(t, ""), held(4)); len(b) != 1 {
		t.Fatalf("main: one store held, store 4 on sale: bids %v", b)
	}
	s := domNew(t, keep)
	if b := bidsAtSnipe(s, held(4)); len(b) != 0 {
		t.Fatalf("keep: bid on store 4 with the dominant store to come: %v", b)
	}
	if s.rep["aguard_dom_keep"] != 1 {
		t.Fatal("keep not counted")
	}
	// The dominant store itself: bid.
	if b := bidsAtSnipe(domNew(t, keep), held(1)); len(b) != 1 {
		t.Fatalf("keep: no bid on the dominant store: %v", b)
	}
	// The dominant store sold to a rival: bid again.
	o := held(4)
	sold(o, 1, "r1", 90_000)
	if b := bidsAtSnipe(domNew(t, keep), o); len(b) != 1 {
		t.Fatalf("keep, dominant store sold: bids %v", b)
	}
	// No store owned: never kept (DNQ).
	o = domWorld(4)
	sold(o, 2, "r2", 30_000)
	if b := bidsAtSnipe(domNew(t, keep), o); len(b) != 1 {
		t.Fatalf("keep, no store owned: bids %v", b)
	}
}

// Full bid: on the dominant store the decisive bid is the cap, whatever the room's crumbs predict.
func TestDomFullBid(t *testing.T) {
	setup := func() *core.Obs {
		o := domWorld(1)
		sold(o, 5, "r2", 200) // the room's history: small stores sold for 200
		sold(o, 6, "r3", 200)
		lead(o, "r1", 10_000)
		return o
	}
	for _, tc := range []struct {
		params string
		full   bool
	}{{`"domLiftMax": 0.95`, false}, {`"domLiftMax": 0.95, "domFullBid": true`, true}} {
		s := domNew(t, tc.params)
		o := setup()
		o.NowMs = o.Open[0].EndsAtMs - 9_000 // the round opens: the closed rounds are digested, no bid yet
		if acts, _ := s.Act(o); len(kinds(acts, core.Bid)) != 0 {
			t.Fatalf("%s: bid at the round's start: %v", tc.params, acts)
		}
		ix := newIndex(o)
		v := s.auctionView(o, ix)
		c := s.bidCap(o, ix, &v, &o.Open[0])
		b := bidsAtSnipe(s, o)
		if len(b) != 1 {
			t.Fatalf("%s: bids %v", tc.params, b)
		}
		if got := b[0].Amount; (got == c) != tc.full {
			t.Fatalf("%s: bid %d, cap %d", tc.params, got, c)
		}
	}
}

// First lead: on the dominant store, before any bid round trip is known, the snipe fires DomFirstLeadMs early.
func TestDomFirstLead(t *testing.T) {
	s := domNew(t, `"domFirstLeadMs": 700`)
	o := domWorld(1)
	ix := newIndex(o)
	v := s.auctionView(o, ix)
	if got := s.domLead(o, ix, &v, &o.Open[0], 265); got != 700 {
		t.Fatalf("dominant store, no RTT: lead %d, want 700", got)
	}
	if s.rep["aguard_dom_lead"] != 1 {
		t.Fatal("lead not counted")
	}
	// A small store: main's lead.
	o3 := domWorld(3)
	ix3 := newIndex(o3)
	v3 := s.auctionView(o3, ix3)
	if got := s.domLead(o3, ix3, &v3, &o3.Open[0], 265); got != 265 {
		t.Fatalf("small store: lead %d, want 265", got)
	}
	// A measured round trip: main's lead.
	s.rttMs = 120
	if got := s.domLead(o, ix, &v, &o.Open[0], 265); got != 265 {
		t.Fatalf("RTT known: lead %d, want 265", got)
	}
	// Through Act: 650 ms before the deadline the bid goes out (main waits for its snipe time).
	s = domNew(t, `"domFirstLeadMs": 700`)
	o = domWorld(1)
	o.NowMs = o.Open[0].EndsAtMs - 650
	if acts, _ := s.Act(o); len(kinds(acts, core.Bid)) != 1 {
		t.Fatalf("650 ms before the deadline: bids %v", acts)
	}
	m := domNew(t, "")
	o = domWorld(1)
	o.NowMs = o.Open[0].EndsAtMs - 650
	if acts, _ := m.Act(o); len(kinds(acts, core.Bid)) != 0 {
		t.Fatalf("main, 650 ms before the deadline: bids %v", acts)
	}
}

// leadWorld: flagWorld (store 1 alone on its zone, the rest five to a 400-people zone) with store 1's zone at pop
// people, store 1 on sale. Its dominance rho grows with pop.
func leadWorld(pop int) *core.Obs {
	o := flagWorld(1)
	o.Zones[0].Population = pop
	return o
}

// leadRho: the dominance of the store on sale as the auction sees it (after the observers Act runs).
func leadRho(t *testing.T, s *Spice, o *core.Obs) float64 {
	t.Helper()
	ix := newIndex(o)
	v := s.auctionView(o, ix)
	s.guardObserve(o, ix, &v)
	s.v2Observe(o, ix, &v)
	top, rho := s.domTop(o, ix, &v)
	if top != o.Open[0].StoreID {
		t.Fatalf("store on sale %d is not the best unsold store (%d)", o.Open[0].StoreID, top)
	}
	return rho
}

// Review #425: the early first bid (domFirstLeadMs, no RTT yet) only on strong dominance (rho >= domLeadRatio 3);
// the default ramp lifts stores from rho 1.25, and those below 3 keep main's snipe time.
func TestDomLeadRatio(t *testing.T) {
	for _, tc := range []struct {
		pop          int
		rhoLo, rhoHi float64
		early        bool
	}{{360, 1.4, 1.6, false}, {600, 2.3, 2.7, false}, {760, 3.05, 3.5, true}} {
		s := mustNew(t, c131DomGl) // card/131 defaults (the scratch keeps main's): ramp from 1.25, lead from 3
		o := leadWorld(tc.pop)
		rho := leadRho(t, s, o)
		if rho < tc.rhoLo || rho > tc.rhoHi {
			t.Fatalf("pop %d: rho %.2f, want %.1f-%.1f (fix the test world)", tc.pop, rho, tc.rhoLo, tc.rhoHi)
		}
		if s.domRamp(rho) <= 0 {
			t.Fatalf("pop %d, rho %.2f: the default ramp must lift this store", tc.pop, rho)
		}
		t.Logf("pop %d: rho %.2f, early first bid %v", tc.pop, rho, tc.early)
		s = mustNew(t, c131DomGl)
		o = leadWorld(tc.pop)
		_, wake := s.Act(o)
		main := o.Open[0].EndsAtMs - s.effectiveSnipeLead(o, cooldownMs(o))
		want := main
		if tc.early {
			want = o.Open[0].EndsAtMs - s.p.DomFirstLeadMs
		}
		if wake != want {
			t.Fatalf("pop %d, rho %.2f: wake %d, want %d (main's snipe time %d)", tc.pop, rho, wake, want, main)
		}
		if got := s.rep["aguard_dom_lead"] > 0; got != tc.early {
			t.Fatalf("pop %d, rho %.2f: dom_lead counted %v, want %v", tc.pop, rho, got, tc.early)
		}
		// A measured round trip: main's snipe time whatever rho.
		s = mustNew(t, "")
		s.rttMs = 120
		o = leadWorld(tc.pop)
		if _, wake := s.Act(o); wake != o.Open[0].EndsAtMs-s.effectiveSnipeLead(o, cooldownMs(o)) {
			t.Fatalf("pop %d, RTT known: wake %d, want main's snipe time", tc.pop, wake)
		}
	}
	if _, err := ParseParams([]byte(`{"domLeadRatio": 0.5}`)); err == nil {
		t.Error("domLeadRatio 0.5 must be refused")
	}
}
