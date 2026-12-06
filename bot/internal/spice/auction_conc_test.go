package spice

import (
	"testing"

	"hackitall/bot/internal/core"
)

// Card #159 (auction_conc.go): concentrate on a premium store, on hand-built sales. crowd(saleWorld(x)): us + six
// rivals with 100k and two free slots, ten stores; stores 1 (A+B) and 2 (B+C) are the two-zone premium stores
// (v2Pi >= 1.6 x the median), the others one-zone.

func concNew(t *testing.T, extra string) *Spice {
	t.Helper()
	p := "{" + domOff + `, "concFrac": 0.92`
	if extra != "" {
		p += ", " + extra
	}
	return mustNew(t, p+"}")
}

func TestConcParams(t *testing.T) {
	p := DefaultParams()
	if p.ConcFrac != 0 {
		t.Fatalf("card #159 ships off: concFrac %v", p.ConcFrac)
	}
	if p.ConcPremMult != 1.6 || p.ConcTopFrac != 0.75 || p.ConcRichFrac != 0.7 || p.ConcRichPer != 1 ||
		p.ConcHeatFrac != 0.65 || p.ConcHeatN != 1 || p.ConcWindow != 3 || p.ConcFloorQ != 0.5 ||
		p.ConcReserveWC != 1 || p.ConcLeftMax != 0.05 {
		t.Fatalf("on-values: %+v", p)
	}
	if on := parseFile(t, "../../params/c159-on.json"); on.ConcFrac != 0.92 {
		t.Fatalf("c159-on.json: concFrac %v", on.ConcFrac)
	}
	for _, bad := range []string{`{"concFrac": -0.1}`, `{"concFrac": 1.2}`, `{"concTopFrac": 2}`, `{"concRichFrac": -1}`,
		`{"concHeatFrac": 1.5}`, `{"concHeatN": -1}`, `{"concWindow": 0}`, `{"concFloorQ": 2}`, `{"concReserveWC": -1}`,
		`{"concLeftMax": 1.5}`, `{"concPremMult": -1}`, `{"concRichPer": -1}`} {
		if _, err := ParseParams([]byte(bad)); err == nil {
			t.Errorf("%s must be refused", bad)
		}
	}
}

func concEvalOf(s *Spice, o *core.Obs, store int64) concEval {
	ix := newIndex(o)
	v := s.auctionView(o, ix)
	st := ix.store[store]
	return s.concGate(o, ix, &v, st, s.v2Pi(ix, &v, st))
}

func TestConcGate(t *testing.T) {
	s := concNew(t, "")
	o := crowd(saleWorld(1))
	e := concEvalOf(s, o, 1)
	if !e.prem || e.k != 2 || e.rich != 6 || !e.scarce || e.heat || e.on() {
		t.Fatalf("no premium store closed yet: premium, scarce (6 rich rivals, 2 premium stores), cold: %+v", e)
	}
	if e := concEvalOf(s, o, 3); e.prem {
		t.Fatalf("a one-zone store is not premium: %+v", e)
	}

	// The other premium store went to r1 at 85k: hot, one premium store left against five rich rivals.
	sold(o, 2, "r1", 85_000)
	e = concEvalOf(s, o, 1)
	if !e.on() || e.k != 1 || e.rich != 5 || e.hot != 1 || e.seen != 1 || e.level != 85_000 {
		t.Fatalf("hot premium close, scarce: on, level 85k: %+v", e)
	}
	// Cheap closes of one-zone stores are not premium closes.
	sold(o, 9, "r2", 1_000)
	if e := concEvalOf(s, o, 1); !e.on() || e.seen != 1 {
		t.Fatalf("one-zone closes are not in the window: %+v", e)
	}

	// The same premium close at 40k: cold.
	o = crowd(saleWorld(1))
	sold(o, 2, "r1", 40_000)
	if e := concEvalOf(s, o, 1); e.heat || e.on() || e.seen != 1 || e.hot != 0 {
		t.Fatalf("premium close at 0.40 x the starting cash: cold: %+v", e)
	}
	// Our own win is not heat.
	o = crowd(saleWorld(1))
	sold(o, 2, "us", 85_000)
	if e := concEvalOf(s, o, 1); e.on() {
		t.Fatalf("holding a store: the rule does not act: %+v", e)
	}

	// Rich rivals scarce: everyone but r1 under 0.7 x the starting cash.
	o = crowd(saleWorld(1))
	sold(o, 2, "r1", 85_000)
	for _, n := range []string{"r2", "r3", "r4", "r5", "r6"} {
		team(o, n).Balance = 69_000
	}
	if e := concEvalOf(s, o, 1); e.scarce || e.on() || e.rich != 0 {
		t.Fatalf("no rich rival with a free slot: a split bid can win, off: %+v", e)
	}
	team(o, "r2").Balance = 70_000
	if e := concEvalOf(s, o, 1); !e.scarce || !e.on() {
		t.Fatalf("one rich rival, one premium store left: on: %+v", e)
	}
	team(o, "r2").Stores = 2
	if e := concEvalOf(s, o, 1); e.scarce {
		t.Fatalf("a full rival does not count: %+v", e)
	}

	// concHeatN 0: scarcity alone.
	if e := concEvalOf(concNew(t, `"concHeatN": 0`), crowd(saleWorld(1)), 1); !e.on() || e.level != 0 {
		t.Fatalf("concHeatN 0: on before any close, no level: %+v", e)
	}
	// Off: the zero value.
	if e := concEvalOf(mustNew(t, "{"+domOff+"}"), o, 1); e.prem || e.on() {
		t.Fatalf("concFrac 0: off: %+v", e)
	}
}

// The window keeps the newest ConcWindow premium closes; concTopFrac keeps the rule off weak premium stores.
func TestConcWindowAndTop(t *testing.T) {
	// Every two-zone store and store 3 premium (premium multiple 1).
	s := concNew(t, `"concPremMult": 1, "concWindow": 1`)
	o := crowd(saleWorld(1))
	sold(o, 2, "r1", 85_000)
	sold(o, 3, "r2", 30_000) // newest premium close: cold
	if e := concEvalOf(s, o, 1); e.heat || e.seen != 1 {
		t.Fatalf("window 1: only the newest (cold) premium close: %+v", e)
	}
	if e := concEvalOf(concNew(t, `"concPremMult": 1, "concWindow": 2`), o, 1); !e.heat || e.seen != 2 || e.hot != 1 {
		t.Fatalf("window 2: the hot close is in: %+v", e)
	}
	// concTopFrac 1: only the best unsold store qualifies.
	s = concNew(t, `"concPremMult": 1, "concTopFrac": 1`)
	o = crowd(saleWorld(4))
	if e := concEvalOf(s, o, 4); e.prem {
		t.Fatalf("store 4 is not the best unsold store: %+v", e)
	}
	if e := concEvalOf(s, o, 1); !e.prem {
		t.Fatalf("store 1 is the best unsold store: %+v", e)
	}
}

// With the gate on, v2Worth's cash for the premium store rises from the split cap to free - wc - min(cheapest
// alternative, 5k), at most 0.92 x free; off, it is the base's.
func TestConcLiftsAvail(t *testing.T) {
	o := crowd(saleWorld(1))
	sold(o, 2, "r1", 85_000)
	base := mustNew(t, "{"+domOff+"}")
	on := concNew(t, "")
	ix := newIndex(o)
	vb := base.auctionView(o, ix)
	vo := on.auctionView(o, ix)
	st := ix.store[1]
	_, ab := base.v2Worth(o, ix, &vb, st)
	wo, ao := on.v2Worth(o, ix, &vo, st)
	free := float64(o.Balance)
	if ao <= ab || ao > 0.92*free+1e-9 || ao > free-float64(vo.wc)+1e-9 {
		t.Fatalf("avail base %.0f, on %.0f (wc %d, free %.0f)", ab, ao, vo.wc, free)
	}
	if ab > 0.5*(free-2*float64(vb.wc))+1e-9 {
		t.Fatalf("base: the split cap binds: %.0f", ab)
	}
	if on.rep["aguard_conc_lift"] != 1 || on.rep["aguard_conc_on"] != 1 {
		t.Fatalf("report: %v", on.rep)
	}
	if wo <= 0 {
		t.Fatalf("worth %.0f", wo)
	}
	// A one-zone store: untouched.
	_, a3b := base.v2Worth(o, ix, &vb, ix.store[3])
	_, a3o := on.v2Worth(o, ix, &vo, ix.store[3])
	if a3b != a3o {
		t.Fatalf("store 3: avail %.0f vs %.0f", a3b, a3o)
	}
}

func TestConcAmountFloor(t *testing.T) {
	o := crowd(saleWorld(1))
	sold(o, 2, "r1", 85_000)
	s := concNew(t, "")
	ix := newIndex(o)
	v := s.auctionView(o, ix)
	r := &o.Open[0]
	if got := s.concAmount(o, ix, &v, r, 200_000, 10_000); got != 85_001 {
		t.Fatalf("floor at the level + 1: %d", got)
	}
	if got := s.concAmount(o, ix, &v, r, 50_000, 10_000); got != 50_000 {
		t.Fatalf("floor within the cap: %d", got)
	}
	if got := s.concAmount(o, ix, &v, r, 200_000, 90_000); got != 90_000 {
		t.Fatalf("a higher amount stays: %d", got)
	}
	off := mustNew(t, "{"+domOff+"}")
	vo := off.auctionView(o, ix)
	if got := off.concAmount(o, ix, &vo, r, 200_000, 10_000); got != 10_000 {
		t.Fatalf("off: %d", got)
	}
}

// End to end: in the snipe window, the decisive bid on the premium store beats the room's clearing level with the
// rule on and stays at the split cap without it.
func TestConcAuctionBid(t *testing.T) {
	bidOf := func(s *Spice) int64 {
		o := crowd(saleWorld(1))
		sold(o, 2, "r1", 85_000)
		o.NowMs = o.Open[0].EndsAtMs - 150
		acts, _ := s.auction(o, newIndex(o))
		for _, a := range acts {
			if a.Kind == core.Bid {
				return a.Amount
			}
		}
		return 0
	}
	on, off := bidOf(concNew(t, "")), bidOf(mustNew(t, "{"+domOff+"}"))
	if on <= 85_000 || off >= 85_000 {
		t.Fatalf("decisive bid on %d, off %d", on, off)
	}
}

// (d): after a store won through the rule (~85k paid, ~15k left), the next slot keeps ConcReserveWC x wc instead of
// the base's 2 wc (which left it 0: one-store endings in 19 of 32 pb13 games); without a rule win, the base's.
func TestConcSlot2(t *testing.T) {
	setup := func(s *Spice) (*core.Obs, *index, auctionView) {
		o := crowd(saleWorld(3))
		sold(o, 2, "r1", 85_000)
		sold(o, 1, "us", 85_000)
		ix := newIndex(o)
		return o, ix, s.auctionView(o, ix)
	}
	on := concNew(t, "")
	o, ix, v := setup(on)
	_, before := on.v2Worth(o, ix, &v, ix.store[3])
	on.guardState().concHeld = true
	_, after := on.v2Worth(o, ix, &v, ix.store[3])
	free := float64(o.Balance)
	if want := free - float64(v.wc); after < want-1e-9 || after <= before {
		t.Fatalf("slot 2 after a rule win: avail %.0f -> %.0f, want free - wc = %.0f", before, after, want)
	}
	if before > free-2*float64(v.wc)+1e-9 {
		t.Fatalf("without a rule win the base keeps 2 wc: %.0f", before)
	}
	off := mustNew(t, "{"+domOff+"}")
	o, ix, v = setup(off)
	off.guardState().concHeld = true // cannot happen with the rule off; the switch still guards it
	if _, a := off.v2Worth(o, ix, &v, ix.store[3]); a != before {
		t.Fatalf("concFrac 0: the base's avail %.0f, got %.0f", before, a)
	}
}

// Guards: the rule acts only with two store slots and one round open at a time (parallel rounds: a lift on one
// candidate would starve the others).
func TestConcGuards(t *testing.T) {
	s := concNew(t, "")
	o := crowd(saleWorld(1))
	sold(o, 2, "r1", 85_000)
	if e := concEvalOf(s, o, 1); !e.on() {
		t.Fatalf("base case: on: %+v", e)
	}
	o.Set.MaxStores = 3
	if e := concEvalOf(s, o, 1); e.prem || e.on() {
		t.Fatalf("maxStores 3: off: %+v", e)
	}
	o.Set.MaxStores = 2
	o.Open = append(o.Open, core.Round{ID: 103, StoreID: 3, EndsAtMs: o.Open[0].EndsAtMs, Open: true})
	if e := concEvalOf(s, o, 1); e.prem || e.on() {
		t.Fatalf("two rounds open (parallel): off: %+v", e)
	}
}

// concRichPer: rich rivals must outnumber the premium stores left by that factor (c159-w4r: 1.25).
func TestConcRichPer(t *testing.T) {
	s := concNew(t, `"concRichPer": 2`)
	o := crowd(saleWorld(1))
	sold(o, 2, "r1", 85_000) // one premium store left
	for _, n := range []string{"r3", "r4", "r5", "r6"} {
		team(o, n).Balance = 50_000
	}
	if e := concEvalOf(s, o, 1); e.rich != 1 || e.scarce || e.on() {
		t.Fatalf("one rich rival < 2 x one premium store: off: %+v", e)
	}
	team(o, "r3").Balance = 90_000
	if e := concEvalOf(s, o, 1); e.rich != 2 || !e.scarce || !e.on() {
		t.Fatalf("two rich rivals >= 2 x one premium store: on: %+v", e)
	}
}

// Once the gate is on, the bid never exceeds the most cash a rival with a free slot holds + 1.
func TestConcAmountLiveDemand(t *testing.T) {
	o := crowd(saleWorld(1))
	sold(o, 2, "r1", 85_000)
	for _, n := range []string{"r2", "r3", "r4", "r5", "r6"} {
		team(o, n).Balance = 70_000
	}
	s := concNew(t, "")
	ix := newIndex(o)
	v := s.auctionView(o, ix)
	if got := s.concAmount(o, ix, &v, &o.Open[0], 200_000, 10_000); got != 70_001 {
		t.Fatalf("floor 85,001 capped at the richest free rival's 70,000 + 1: %d", got)
	}
}

// Neon A1: after a restart mid-auction the guard state is gone; holding a store bought at >= ConcHeatFrac x the
// starting cash, first seen with the auction under way, still gives slot 2 the rule's reserve (even with o.Closed
// lost on the reconnect). A bot that saw the auction from the start does not infer it.
func TestConcRestart(t *testing.T) {
	world := func() *core.Obs {
		o := crowd(saleWorld(3))
		sold(o, 2, "r1", 85_000)
		sold(o, 1, "us", 85_000)
		return o
	}
	slot2 := func(s *Spice, o *core.Obs) (float64, float64) {
		ix := newIndex(o)
		v := s.auctionView(o, ix)
		_, a := s.v2Worth(o, ix, &v, ix.store[3])
		return a, float64(o.Balance - v.wc)
	}
	restarted := concNew(t, "")
	o := world()
	restarted.concObserve(o)
	if a, want := slot2(restarted, o); a < want-1e-9 {
		t.Fatalf("restarted: slot 2 avail %.0f, want free - wc = %.0f", a, want)
	}
	lost := concNew(t, "")
	o = world()
	o.Closed = nil
	lost.concObserve(o)
	if a, want := slot2(lost, o); a < want-1e-9 {
		t.Fatalf("restarted, o.Closed lost: slot 2 avail %.0f, want %.0f", a, want)
	}
	fresh := concNew(t, "")
	fresh.concObserve(crowd(saleWorld(3))) // saw the auction from the start
	o = world()
	base := mustNew(t, "{"+domOff+"}")
	ab, _ := slot2(base, o)
	if a, _ := slot2(fresh, o); a != ab {
		t.Fatalf("no restart, store not won through the rule: the base's avail %.0f, got %.0f", ab, a)
	}
}

// Neon A2: the floor's random increment (concJitterFrac): within [level + 1, level + 1 + frac x start], the same
// for every poll of one round.
func TestConcJitter(t *testing.T) {
	o := crowd(saleWorld(1))
	sold(o, 2, "r1", 85_000)
	s := concNew(t, `"concJitterFrac": 0.015`)
	ix := newIndex(o)
	v := s.auctionView(o, ix)
	a := s.concAmount(o, ix, &v, &o.Open[0], 200_000, 10_000)
	if a < 85_001 || a > 86_501 {
		t.Fatalf("floor with jitter: %d", a)
	}
	if b := s.concAmount(o, ix, &v, &o.Open[0], 200_000, 10_000); b != a {
		t.Fatalf("one draw per round: %d then %d", a, b)
	}
	if _, err := ParseParams([]byte(`{"concJitterFrac": 0.5}`)); err == nil {
		t.Fatal("concJitterFrac 0.5 must be refused")
	}
}

// Neon A5: with no RTT measured yet, the rule's decisive bid fires DomFirstLeadMs before the deadline.
func TestConcLeadColdRTT(t *testing.T) {
	o := crowd(saleWorld(1))
	sold(o, 2, "r1", 85_000)
	s := concNew(t, `"domFirstLeadMs": 700`) // domOff switches #131's lead off; the default is 700
	ix := newIndex(o)
	v := s.auctionView(o, ix)
	r := &o.Open[0]
	s.rttMs = 0
	if got := s.concLead(o, ix, &v, r, 300); got != s.p.DomFirstLeadMs || got <= 300 {
		t.Fatalf("cold RTT: lead %d, want %d", got, s.p.DomFirstLeadMs)
	}
	s.rttMs = 100
	if got := s.concLead(o, ix, &v, r, 300); got != 300 {
		t.Fatalf("RTT known: the usual lead, got %d", got)
	}
	off := mustNew(t, "{"+domOff+"}")
	vo := off.auctionView(o, ix)
	if got := off.concLead(o, ix, &vo, r, 300); got != 300 {
		t.Fatalf("rule off: %d", got)
	}
}

// Neon A6: a slightly smaller unsold premium store as the reference alternative does not clamp the gated store's
// worth below the level: premium alternatives are priced at the level, so worth = H x (pi - pi_alt) + level >= level.
func TestConcWorthAboveLevel(t *testing.T) {
	s := concNew(t, `"concPremMult": 1`) // store 3 (one zone) is premium too: a lesser premium alternative
	o := crowd(saleWorld(1))
	sold(o, 2, "r1", 85_000)
	ix := newIndex(o)
	v := s.auctionView(o, ix)
	e := concEvalOf(s, o, 1)
	if !e.on() || e.k < 2 {
		t.Fatalf("gate on with another premium store left: %+v", e)
	}
	if w, _ := s.v2Worth(o, ix, &v, ix.store[1]); w < e.level {
		t.Fatalf("worth %.0f below the level %.0f", w, e.level)
	}
}

// Card #169 (ConcSnipeHeat): a hot premium close counts only when it was a late sealed snipe, i.e. the highest bid
// seen while the round was open was < ConcSnipeSeen x the price. An open ladder up to the price does not arm the
// rule; a round never seen open does not either.
func TestConcSnipeHeat(t *testing.T) {
	// Store 2's round open with a 3k high bid, then sold to r1 at 85k: a snipe.
	s := concNew(t, `"concSnipeHeat": true`)
	o := crowd(saleWorld(2))
	o.Open[0].HighBid = 3_000
	s.concObserve(o)
	o = crowd(saleWorld(1))
	sold(o, 2, "r1", 85_000)
	s.concObserve(o)
	if e := concEvalOf(s, o, 1); !e.on() || e.hot != 1 || e.level != 85_000 {
		t.Fatalf("late sealed snipe at 85k after a 3k high bid: on, %+v", e)
	}
	// The same close after an open ladder to 80k: not a snipe, cold.
	s = concNew(t, `"concSnipeHeat": true`)
	o = crowd(saleWorld(2))
	o.Open[0].HighBid = 80_000
	s.concObserve(o)
	o = crowd(saleWorld(1))
	sold(o, 2, "r1", 85_000)
	s.concObserve(o)
	if e := concEvalOf(s, o, 1); e.heat || e.on() || e.seen != 1 {
		t.Fatalf("ladder seen at 80k, closed at 85k: not a snipe, %+v", e)
	}
	// The 80k bid seen only 100 ms before the deadline (no time to answer): still a snipe.
	s = concNew(t, `"concSnipeHeat": true`)
	o = crowd(saleWorld(2))
	o.Open[0].HighBid = 3_000
	s.concObserve(o)
	o.Open[0].HighBid = 80_000
	o.Open[0].EndsAtMs = o.NowMs + 100
	s.concObserve(o)
	o = crowd(saleWorld(1))
	sold(o, 2, "r1", 85_000)
	s.concObserve(o)
	if e := concEvalOf(s, o, 1); !e.on() {
		t.Fatalf("80k seen 100 ms before the deadline: a snipe, %+v", e)
	}
	// Never seen open (a restart): cold. Without the switch, the same close is hot (#159).
	s = concNew(t, `"concSnipeHeat": true`)
	o = crowd(saleWorld(1))
	sold(o, 2, "r1", 85_000)
	s.concObserve(o)
	if e := concEvalOf(s, o, 1); e.heat {
		t.Fatalf("round never seen open: not a snipe, %+v", e)
	}
	if e := concEvalOf(concNew(t, ""), o, 1); !e.on() {
		t.Fatalf("without concSnipeHeat the hot close counts (#159): %+v", e)
	}
}
