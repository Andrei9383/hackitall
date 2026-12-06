package spice

import (
	"testing"

	"hackitall/bot/internal/core"
)

// Card #166 (auction_partner.go): the cheap partner and the shading of non-premium bids, on crowd(saleWorld(x)):
// us + six rivals with 100k and two free slots; stores 1 and 2 are the two-zone premium stores, 3-6 serve zone A
// (400 people), 7-10 zone C (300 people).

func partnerNew(t *testing.T, extra string) *Spice {
	t.Helper()
	p := "{" + domOff + `, "concFrac": 0.92, "partnerCapFrac": 0.08, "partnerHeatN": 1, "partnerWindow": 1`
	if extra != "" {
		p += ", " + extra
	}
	return mustNew(t, p+"}")
}

func TestPartnerParams(t *testing.T) {
	p := DefaultParams()
	if p.PartnerCapFrac != 0 || p.ShadeMult != 0 {
		t.Fatalf("card #166 ships off: %v %v", p.PartnerCapFrac, p.ShadeMult)
	}
	if on := parseFile(t, "../../params/c166-p8.json"); on.PartnerCapFrac != 0.08 || on.ConcFrac != 0.92 || on.ConcHeatN != 5 {
		t.Fatalf("c166-p8.json: %+v", on)
	}
	for _, bad := range []string{`{"partnerCapFrac": -0.1}`, `{"partnerCapFrac": 1.5}`, `{"partnerWindow": 0}`,
		`{"partnerHeatN": -1}`, `{"partnerFreeFrac": 2}`, `{"shadeMult": -1}`, `{"shadeQ": 1.5}`, `{"shadeK": 0}`,
		`{"shadeMinN": 0}`, `{"shadeSpare": -1}`} {
		if _, err := ParseParams([]byte(bad)); err == nil {
			t.Errorf("%s must be refused", bad)
		}
	}
}

func partnerCapOf(s *Spice, o *core.Obs) (int64, bool) {
	ix := newIndex(o)
	v := s.auctionView(o, ix)
	return s.partnerCap(o, ix, &v, &o.Open[0])
}

func TestPartnerGate(t *testing.T) {
	s := partnerNew(t, "")
	o := crowd(saleWorld(3))
	if _, ok := partnerCapOf(s, o); ok {
		t.Fatal("no premium close yet: no evidence, off")
	}
	sold(o, 2, "r1", 85_000)
	if cp, ok := partnerCapOf(s, o); !ok || cp != 8_000 {
		t.Fatalf("hot premium close: on at 0.08 x 100k: %d %v", cp, ok)
	}
	// Cold premium close: off.
	o = crowd(saleWorld(3))
	sold(o, 2, "r1", 40_000)
	if _, ok := partnerCapOf(s, o); ok {
		t.Fatal("cold premium close: off")
	}
	// The premium store itself is never a partner.
	o = crowd(saleWorld(1))
	sold(o, 2, "r1", 85_000)
	if _, ok := partnerCapOf(s, o); ok {
		t.Fatal("premium store: off")
	}
	// No premium store left to come: off.
	o = crowd(saleWorld(3))
	sold(o, 2, "r1", 85_000)
	sold(o, 1, "r2", 85_000)
	if _, ok := partnerCapOf(s, o); ok {
		t.Fatal("no premium store left: off")
	}
	// Holding a store: off.
	o = crowd(saleWorld(4))
	sold(o, 2, "r1", 85_000)
	sold(o, 3, "us", 3_000)
	if _, ok := partnerCapOf(s, o); ok {
		t.Fatal("holding a store: off")
	}
	// partnerShare 2: no one-zone store is decent enough.
	o = crowd(saleWorld(3))
	sold(o, 2, "r1", 85_000)
	if _, ok := partnerCapOf(partnerNew(t, `"partnerShare": 2`), o); ok {
		t.Fatal("partnerShare 2: off")
	}
	// Heat window: 2 of the last 2 needed, one hot close seen: off.
	if _, ok := partnerCapOf(partnerNew(t, `"partnerHeatN": 2, "partnerWindow": 2`), o); ok {
		t.Fatal("one hot close, two needed: off")
	}
	// Off.
	if _, ok := partnerCapOf(mustNew(t, "{"+domOff+", \"concFrac\": 0.92}"), o); ok {
		t.Fatal("partnerCapFrac 0: off")
	}
}

// End to end at the snipe time: the floor (0.03 x start) when nobody bid, 1.12 x the visible high + 25 above it,
// and no bid once that is over the cap; with the rule off the base decides.
func TestPartnerAuctionBid(t *testing.T) {
	bidOf := func(s *Spice, high int64) int64 {
		o := crowd(saleWorld(3))
		sold(o, 2, "r1", 85_000)
		if high > 0 {
			lead(o, "r2", high)
		}
		o.NowMs = o.Open[0].EndsAtMs - 150
		acts, _ := s.auction(o, newIndex(o))
		for _, a := range acts {
			if a.Kind == core.Bid {
				return a.Amount
			}
		}
		return 0
	}
	if got := bidOf(partnerNew(t, ""), 0); got != 3_000 {
		t.Fatalf("nobody bid: the floor 3,000: %d", got)
	}
	if got := bidOf(partnerNew(t, ""), 5_000); got != 5_625 {
		t.Fatalf("visible 5,000: 1.12 x 5,000 + 25: %d", got)
	}
	if got := bidOf(partnerNew(t, ""), 7_500); got != 0 {
		t.Fatalf("visible 7,500: 8,425 > the 8k cap: pass: %d", got)
	}
}

// Slot 2 after the partner: card #159's gate acts holding the partner, and the premium store's cash is
// free - PartnerReserveWC x wc (the base keeps 2 wc); without the partner flag the gate stays off.
func TestPartnerSlot2(t *testing.T) {
	setup := func(s *Spice) (*core.Obs, *index, auctionView) {
		o := crowd(saleWorld(1))
		sold(o, 2, "r1", 85_000)
		sold(o, 3, "us", 3_000)
		ix := newIndex(o)
		return o, ix, s.auctionView(o, ix)
	}
	s := partnerNew(t, "")
	o, ix, v := setup(s)
	st := ix.store[1]
	if e := s.concGate(o, ix, &v, st, s.v2Pi(ix, &v, st)); e.on() {
		t.Fatalf("holding a store not won through the partner rule: off: %+v", e)
	}
	_, before := s.v2Worth(o, ix, &v, st)
	s.guardState().partnerHeld = true
	if e := s.concGate(o, ix, &v, st, s.v2Pi(ix, &v, st)); !e.on() {
		t.Fatalf("partner held: the gate acts on slot 2: %+v", e)
	}
	_, after := s.v2Worth(o, ix, &v, st)
	free := float64(o.Balance)
	if want := min(free-float64(v.wc), 0.92*free); after < want-1e-9 || after <= before {
		t.Fatalf("slot 2 cash %.0f -> %.0f, want min(free - wc, 0.92 free) = %.0f", before, after, want)
	}
	// Too little cash left (a partner bought dear): off.
	s2 := partnerNew(t, `"partnerFreeFrac": 0.99`)
	o, ix, v = setup(s2)
	s2.guardState().partnerHeld = true
	if e := s2.concGate(o, ix, &v, ix.store[1], s2.v2Pi(ix, &v, ix.store[1])); e.on() {
		t.Fatalf("free cash under partnerFreeFrac: off: %+v", e)
	}
}

// partnerObserve sets the flag once the partner round is won and counts it.
func TestPartnerObserve(t *testing.T) {
	s := partnerNew(t, "")
	o := crowd(saleWorld(3))
	s.guardState().partnerBid = map[int64]int64{103: 3_000}
	sold(o, 3, "us", 3_000)
	ix := newIndex(o)
	v := s.auctionView(o, ix)
	s.partnerObserve(o, ix, &v)
	if !s.gd.partnerHeld || s.rep["partner_won"] != 1 || s.rep["partner_paid"] != 3_000 {
		t.Fatalf("partner won: %v %v", s.gd.partnerHeld, s.rep)
	}
}

// (a): the clearing estimate is the ShadeQ quantile of similar-size closes' price per customer x ShadeMult; the
// decisive bid on a non-premium store is cut to it, never on a premium store, never without evidence.
func TestShade(t *testing.T) {
	s := mustNew(t, "{"+domOff+`, "shadeMult": 1.2, "shadeQ": 1, "shadeK": 4, "shadeMinN": 3, "shadeSpare": 0}`)
	g := s.guardState()
	if _, ok := s.shadeEst(50); ok {
		t.Fatal("no history: no estimate")
	}
	g.shadeHist = []shadeObs{{q: 50, ppc: 100}, {q: 500, ppc: 1_000}, {q: 55, ppc: 120}, {q: 45, ppc: 80}}
	if e, ok := s.shadeEst(50); !ok || e < 1.2*120*50-1e-6 || e > 1.2*120*50+1e-6 {
		t.Fatalf("max of the three similar closes (120/customer) x 1.2 x 50: %.0f %v", e, ok)
	}
	o := crowd(saleWorld(3))
	ix := newIndex(o)
	v := s.auctionView(o, ix)
	q := s.m.expectedCustomers(ix, ix.store[3], v.closed)
	g.shadeHist = []shadeObs{{q: q, ppc: 10}, {q: q, ppc: 10}, {q: q, ppc: 10}}
	want := int64(1.2*10*q + 0.999)
	if got := s.shadeAmount(o, ix, &v, &o.Open[0], 1, 50_000); got != want {
		t.Fatalf("one-zone store: cut to %d, got %d", want, got)
	}
	o1 := crowd(saleWorld(1))
	ix1 := newIndex(o1)
	v1 := s.auctionView(o1, ix1)
	if got := s.shadeAmount(o1, ix1, &v1, &o1.Open[0], 1, 50_000); got != 50_000 {
		t.Fatalf("premium store: untouched: %d", got)
	}
	off := mustNew(t, "{"+domOff+"}")
	vo := off.auctionView(o, ix)
	if got := off.shadeAmount(o, ix, &vo, &o.Open[0], 1, 50_000); got != 50_000 {
		t.Fatalf("off: %d", got)
	}
}

// Slot2HeatN (neon's slot-2 sniper-breaker): holding any non-premium store, #159's gate acts on slot 2 once
// enough premium closes were hot; never holding a premium store; off at 0.
func TestSlot2Breaker(t *testing.T) {
	gate := func(s *Spice, own int64) bool {
		o := crowd(saleWorld(1))
		sold(o, 2, "r1", 85_000)
		sold(o, own, "us", 10_000)
		ix := newIndex(o)
		v := s.auctionView(o, ix)
		st := ix.store[1]
		return s.concGate(o, ix, &v, st, s.v2Pi(ix, &v, st)).on()
	}
	on := mustNew(t, "{"+domOff+`, "concFrac": 0.92, "slot2HeatN": 1}`)
	if !gate(on, 3) {
		t.Fatal("one-zone store held, one hot premium close: on")
	}
	if gate(mustNew(t, "{"+domOff+`, "concFrac": 0.92, "concHeatN": 5, "slot2HeatN": 2}`), 3) {
		t.Fatal("two hot closes needed, one seen: off")
	}
	if gate(mustNew(t, "{"+domOff+`, "concFrac": 0.92, "concHeatN": 5}`), 3) {
		t.Fatal("slot2HeatN 0: off")
	}
	if gate(mustNew(t, "{"+domOff+`, "concFrac": 0.92, "slot2HeatN": 1, "partnerFreeFrac": 0.95}`), 3) {
		t.Fatal("free cash 90k < 0.95 x start: off")
	}
}
