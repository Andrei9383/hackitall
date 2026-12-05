package spice

import (
	"math"
	"testing"
)

// Card #113: the room fit of RivalCond 2 without the uncontested wins (LadderFitFloor, LadderFitScope).

func TestLadderFitFloorDefaultsOff(t *testing.T) {
	p := DefaultParams()
	if p.LadderFitFloor != 0.1 || p.LadderFitScope != 1 { // I18 (card #139): ladder-sq-v2 is the default
		t.Fatalf("defaults: ladderFitFloor %v ladderFitScope %d, want ladder-sq-v2's 0.1 / 1", p.LadderFitFloor, p.LadderFitScope)
	}
	if v2 := parseFile(t, "../../params/ladder-sq-v2.json"); v2 != p {
		t.Fatal("ladder-sq-v2.json is not the defaults")
	}
	sq := parseFile(t, "../../params/ladder-sq.json")
	if sq.LadderFitFloor != 0 || sq.LadderFitScope != 0 {
		t.Fatal("ladder-sq.json must keep the fit over every win (card #78 as merged)")
	}
	for _, bad := range []string{`{"ladderFitFloor": -0.1}`, `{"ladderFitFloor": 1}`, `{"ladderFitScope": 3}`,
		`{"ladderFitScope": -1}`} {
		if _, err := ParseParams([]byte(bad)); err == nil {
			t.Errorf("%s must be refused", bad)
		}
	}
	s := mustNew(t, `{"ladderPrice": 2, "rivalCond": 2, "ladderFitFloor": 0, "ladderFitScope": 0}`)
	if s.robustFit(true) || s.robustFit(false) {
		t.Fatal("floor 0: the fit over every win applies everywhere")
	}
	// A scope without a floor changes nothing.
	s = mustNew(t, `{"ladderPrice": 2, "rivalCond": 2, "ladderFitFloor": 0, "ladderFitScope": 1}`)
	if s.robustFit(true) || s.robustFit(false) {
		t.Fatal("scope without a floor must be inert")
	}
	ld := s.ladderState()
	ld.wins = pollutedWins(120)
	if st := ld.stats(0); st.robOK || st.robN != 0 {
		t.Fatalf("floor 0: no robust fit is computed: %+v", st)
	}
}

// pollutedWins: eight contested wins at ppc per customer (customers 100-380) and six stores taken for next to
// nothing (2-150 coins, 60-160 customers): the leftovers an all-in house or a min-bid house picks up.
func pollutedWins(ppc float64) []ladderWin {
	var ws []ladderWin
	for i := 0; i < 8; i++ {
		q := 100 + 40*float64(i)
		ws = append(ws, ladderWin{name: "c", q: q, price: ppc * q * (1 + 0.05*float64(i%3-1)), cash: 100_000})
	}
	for i, p := range []float64{2, 4, 7, 52, 105, 150} {
		ws = append(ws, ladderWin{name: "l", q: 60 + 20*float64(i), price: p, cash: 100_000})
	}
	return ws
}

func TestLadderFitFloorDropsUncontested(t *testing.T) {
	s := mustNew(t, `{"ladderPrice": 2, "rivalCond": 2, "ladderFitFloor": 0.1, "ladderFitScope": 0}`)
	ld := s.ladderState()
	ld.wins = pollutedWins(120)
	st := ld.stats(0.1)
	if !st.fitOK || !st.robOK || st.robN != 8 {
		t.Fatalf("fits: raw ok %v, robust ok %v over %d wins (want the 8 contested)", st.fitOK, st.robOK, st.robN)
	}
	market := 120.0 * 300
	raw := math.Exp(st.fitA + st.fitB*math.Log(300))
	rob := math.Exp(st.robA + st.robB*math.Log(300))
	if raw > 0.5*market {
		t.Errorf("setup: the fit over every win should sit far below the contested price: %.0f vs %.0f", raw, market)
	}
	if math.Abs(rob-market) > 0.1*market {
		t.Errorf("robust fit at 300 customers: %.0f, want about %.0f", rob, market)
	}
	// Same answer for any floor between the leftovers and the contested wins: not a tuned constant.
	for _, f := range []float64{0.03, 0.25, 0.5} {
		ld.st = nil
		if st := ld.stats(f); st.robN != 8 {
			t.Errorf("floor %v keeps %d wins, want 8", f, st.robN)
		}
	}
}

func TestLadderFitScope(t *testing.T) {
	for _, c := range []struct {
		scope     string
		amt, walk bool // robust fit for the decisive bid / for the walk
	}{{"0", true, true}, {"1", true, false}, {"2", false, true}} {
		s := mustNew(t, `{"ladderPrice": 2, "rivalCond": 2, "ladderFitFloor": 0.1, "ladderFitScope": `+c.scope+`}`)
		s.ladderState().wins = pollutedWins(120)
		st := s.ladderState().stats(0.1)
		raw := math.Exp(st.fitA + st.fitB*math.Log(300))
		rob := math.Exp(st.robA + st.robB*math.Log(300))
		want := func(robust bool) float64 {
			if robust {
				return rob
			}
			return raw
		}
		if b, ok := s.rivalBidModel(2, "r1", 0, 100_000, 0, 0, 300, true); !ok || math.Abs(b-want(c.amt)) > 1e-6 {
			t.Errorf("scope %s, decisive bid: %.0f (ok %v), want %.0f", c.scope, b, ok, want(c.amt))
		}
		if b, ok := s.rivalBidModel(2, "r1", 0, 100_000, 0, 0, 300, false); !ok || math.Abs(b-want(c.walk)) > 1e-6 {
			t.Errorf("scope %s, walk: %.0f (ok %v), want %.0f", c.scope, b, ok, want(c.walk))
		}
	}
}

// With fewer than 4 contested wins the robust fit is not used: auction v2's bid applies (ok = false), even
// though the fit over every win (4+ wins with the leftovers) would be.
func TestLadderFitFloorFewContestedWins(t *testing.T) {
	s := mustNew(t, `{"ladderPrice": 2, "rivalCond": 2, "ladderFitFloor": 0.1, "ladderFitScope": 0}`)
	ws := pollutedWins(120)
	s.ladderState().wins = append(ws[:3:3], ws[8:]...)
	if st := s.ladderState().stats(0.1); !st.fitOK || st.robOK || st.robN != 3 {
		t.Fatalf("raw ok %v, robust ok %v over %d", st.fitOK, st.robOK, st.robN)
	}
	if _, ok := s.rivalBidModel(2, "r1", 0, 100_000, 0, 0, 300, true); ok {
		t.Fatal("3 contested wins: the fit must not be used")
	}
}

// The tail of card #113: rivals with no price history of their own are predicted by the room fit; leftovers drag
// it far below what a contest costs and the decisive bid shades down to it. Without them it does not.
func TestLadderFitFloorDecisiveBid(t *testing.T) {
	amount := func(params string) (amt, cap int64, pred float64) {
		s := mustNew(t, params)
		o := saleWorld(1)
		ix := newIndex(o)
		v := s.auctionView(o, ix)
		q := s.m.expectedCustomers(ix, ix.store[1], v.closed)
		s.ladderState().wins = pollutedWins(30_000 / q)
		rs := s.v2Rivals(o, ix, &v, ix.store[1], s.v2Horizon(o), s.v2Pi(ix, &v, ix.store[1]), true)
		cap = s.bidCap(o, ix, &v, &o.Open[0])
		return s.v2Amount(o, ix, &v, &o.Open[0], nil, 1, cap, 1), cap, rs[0].bid
	}
	rawAmt, rawCap, rawPred := amount(`{"ladderPrice": 2, "rivalCond": 2, "ladderFitFloor": 0, "ladderFitScope": 0}`)
	robAmt, robCap, robPred := amount(`{"ladderPrice": 2, "rivalCond": 2, "ladderFitFloor": 0.1, "ladderFitScope": 1}`)
	if rawCap != robCap {
		t.Errorf("scope 1 must leave the cap alone: %d vs %d", robCap, rawCap)
	}
	if rawPred > 15_000 || math.Abs(robPred-30_000) > 3_000 {
		t.Fatalf("setup: predicted top rival bid %.0f (every win) and %.0f (contested), market 30,000", rawPred, robPred)
	}
	if rawAmt >= 30_000 {
		t.Errorf("setup: with the fit over every win the decisive bid should be shaded under the market: %d", rawAmt)
	}
	if robAmt < 30_000 && robAmt < robCap {
		t.Errorf("without the leftovers the decisive bid %d should clear the market 30,000 (cap %d)", robAmt, robCap)
	}
}

// The scopes hold without the ladder walk too (ladderPrice 0): then the cap prices the alternatives through
// v2Rivals (v2Cap's fallback, ladderPrices' walk 0), which must count as "not the decisive bid". Scope 1 leaves
// the cap as with floor 0 and moves only the decisive bid's prediction; scope 2 the other way round.
func TestLadderFitScopeWithoutWalk(t *testing.T) {
	type out struct {
		cap        int64
		amt, other float64           // top predicted rival bid for the decisive bid / for an alternative's price
		alts       map[int64]float64 // the cap's price of every store still for sale (ladderPrices, walk 0)
	}
	run := func(params string) out {
		s := mustNew(t, params)
		o := saleWorld(1)
		ix := newIndex(o)
		v := s.auctionView(o, ix)
		q := s.m.expectedCustomers(ix, ix.store[1], v.closed)
		s.ladderState().wins = pollutedWins(30_000 / q)
		H, pi := s.v2Horizon(o), s.v2Pi(ix, &v, ix.store[1])
		return out{cap: s.bidCap(o, ix, &v, &o.Open[0]),
			amt:   s.v2Rivals(o, ix, &v, ix.store[1], H, pi, true)[0].bid,
			other: s.v2Rivals(o, ix, &v, ix.store[1], H, pi, false)[0].bid,
			alts:  s.ladderPrices(o, ix, &v, s.ladderModelNow())}
	}
	same := func(a, b map[int64]float64) bool {
		if len(a) != len(b) {
			return false
		}
		for k, x := range a {
			if b[k] != x {
				return false
			}
		}
		return true
	}
	raw := run(`{"ladderPrice": 0, "rivalCond": 2, "ladderFitFloor": 0, "ladderFitScope": 0}`)
	s1 := run(`{"ladderPrice": 0, "rivalCond": 2, "ladderFitFloor": 0.1, "ladderFitScope": 1}`)
	s2 := run(`{"ladderPrice": 0, "rivalCond": 2, "ladderFitFloor": 0.1, "ladderFitScope": 2}`)
	if raw.amt != raw.other || raw.amt > 15_000 {
		t.Fatalf("setup: floor 0 predicts %.0f / %.0f (want the same, far under the 30,000 market)", raw.amt, raw.other)
	}
	if s1.cap != raw.cap || s1.other != raw.other || !same(s1.alts, raw.alts) {
		t.Errorf("scope 1 without the walk moved the cap's prices: cap %d vs %d, alternative %.0f vs %.0f, prices %v vs %v",
			s1.cap, raw.cap, s1.other, raw.other, s1.alts, raw.alts)
	}
	if same(s2.alts, raw.alts) {
		t.Errorf("scope 2 without the walk must move the cap's prices: %v", s2.alts)
	}
	if math.Abs(s1.amt-30_000) > 3_000 {
		t.Errorf("scope 1: decisive prediction %.0f, want the contested fit (~30,000)", s1.amt)
	}
	if s2.amt != raw.amt || math.Abs(s2.other-30_000) > 3_000 {
		t.Errorf("scope 2 without the walk: decisive %.0f (want %.0f), alternative %.0f (want ~30,000)",
			s2.amt, raw.amt, s2.other)
	}
}

// Card #147 (I18, card #139's gauntlet): the defaults are ladder-sq-v2, field for field, and default.json says so.
func TestI18DefaultsAreLadderSqV2(t *testing.T) {
	p := DefaultParams()
	v2 := parseFile(t, "../../params/ladder-sq-v2.json")
	if p.LadderPrice != v2.LadderPrice || p.RivalCond != v2.RivalCond || p.LadderFitFloor != v2.LadderFitFloor ||
		p.LadderFitScope != v2.LadderFitScope {
		t.Fatalf("defaults ladderPrice %d rivalCond %d ladderFitFloor %v ladderFitScope %d, ladder-sq-v2 %d %d %v %d",
			p.LadderPrice, p.RivalCond, p.LadderFitFloor, p.LadderFitScope,
			v2.LadderPrice, v2.RivalCond, v2.LadderFitFloor, v2.LadderFitScope)
	}
	if p.LadderPrice != 2 || p.RivalCond != 2 || p.LadderFitFloor != 0.1 || p.LadderFitScope != 1 {
		t.Fatalf("ladder-sq-v2 changed: %d %d %v %d", p.LadderPrice, p.RivalCond, p.LadderFitFloor, p.LadderFitScope)
	}
	if d := parseFile(t, "../../params/default.json"); d != p {
		t.Fatal("default.json is not DefaultParams()")
	}
}
