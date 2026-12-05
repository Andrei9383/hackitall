package spice

import (
	"encoding/json"
	"fmt"
	"math"
	"reflect"
	"testing"

	"hackitall/bot/internal/core"
)

// Card #78: depletion ladder (LadderPrice) and conditioned rival bids (RivalCond).

// ladderOff: the ladder off (main before I18 made ladder-sq-v2 the default, card #139).
const ladderOff = `{"ladderPrice": 0, "rivalCond": 0, "ladderFitFloor": 0, "ladderFitScope": 0}`

func TestLadderDefaultsOff(t *testing.T) {
	p := DefaultParams()
	if p.LadderPrice != 2 || p.RivalCond != 2 || p.LadderOrders != 48 { // I18 (card #139): ladder-sq-v2 is the default
		t.Fatalf("defaults: ladderPrice %d rivalCond %d ladderOrders %d", p.LadderPrice, p.RivalCond, p.LadderOrders)
	}
	if off := parseFile(t, "../../params/ladder-off.json"); off.LadderPrice != 0 || off.RivalCond != 0 ||
		off.LadderFitFloor != 0 || off.LadderFitScope != 0 {
		t.Fatal("ladder-off.json must turn the ladder off (main before I18)")
	}
	for _, bad := range []string{`{"ladderPrice": 3}`, `{"ladderPrice": -1}`, `{"rivalCond": 8}`, `{"ladderOrders": -1}`} {
		if _, err := ParseParams([]byte(bad)); err == nil {
			t.Errorf("%s must be refused", bad)
		}
	}
	s := mustNew(t, ladderOff)
	o := saleWorld(1)
	ix := newIndex(o)
	v := s.auctionView(o, ix)
	if _, ok := s.ladderAltPrice(o, ix, &v, ix.store[2]); ok {
		t.Fatal("ladder off: the ladder must not price alternatives")
	}
	if _, _, ok := s.ladderRivalBid(&o.Teams[1], []float64{100}, 50, 100, true); ok {
		t.Fatal("ladder off: the rival bid must be auction v2's")
	}
}

// ladderWorld: store 1 on sale, ten stores, three rivals with 2 free slots each and their own price per customer.
func ladderWorld(t *testing.T, params string, ppc map[string]float64, cash map[string]int64) (*Spice, *core.Obs, *index, auctionView) {
	s := mustNew(t, params)
	o := saleWorld(1)
	for i := range o.Teams {
		if c, ok := cash[o.Teams[i].Name]; ok {
			o.Teams[i].Balance = c
		}
	}
	ix := newIndex(o)
	v := s.auctionView(o, ix)
	for r, x := range ppc {
		s.v2State().ppc[r] = []float64{x}
	}
	return s, o, ix, v
}

func TestLadderDepletesSlotsAndCash(t *testing.T) {
	ppc := map[string]float64{"r1": 120, "r2": 60, "r3": 30}
	s, o, ix, v := ladderWorld(t, ladderOff, ppc, map[string]int64{"r1": 100_000, "r2": 100_000, "r3": 100_000})
	m0 := s.ladderPrices(o, ix, &v, ladderModel{raw: true})
	lad := s.ladderPrices(o, ix, &v, ladderModel{walk: 1})
	if len(m0) != 10 || len(lad) != 10 {
		t.Fatalf("every store still for sale is priced: %d, %d", len(m0), len(lad))
	}
	var sum0, sumL float64
	atMin := 0
	for id, p := range lad {
		if p > m0[id]+1e-6 {
			t.Errorf("store %d: ladder %.0f above the top bid now %.0f", id, p, m0[id])
		}
		if p <= 1 {
			atMin++
		}
		sum0 += m0[id]
		sumL += p
	}
	// Six free slots among the rivals: four of the ten stores find no rival.
	if atMin != 4 {
		t.Errorf("stores at the minimum bid: %d, want 4 (10 stores, 6 rival slots)", atMin)
	}
	if sumL >= 0.8*sum0 {
		t.Errorf("ladder total %.0f should be well below every-store-at-the-top %.0f", sumL, sum0)
	}
	// The open store goes first, to the top rival at its own price.
	q1 := s.m.expectedCustomers(ix, ix.store[1], v.closed)
	if got, want := lad[1], math.Min(120*q1, 100_000); math.Abs(got-want) > 1 {
		t.Errorf("open store: ladder %.0f, want r1's bid %.0f", got, want)
	}
	// Cash: a rival that cannot pay its own bid twice pays at most what it has left on its second store.
	s, o, ix, v = ladderWorld(t, ladderOff, ppc, map[string]int64{"r1": 30_000, "r2": 100_000, "r3": 100_000})
	lad = s.ladderPrices(o, ix, &v, ladderModel{walk: 1})
	for id, p := range lad {
		if p > 30_000+1e-6 && p > 60*s.m.expectedCustomers(ix, ix.store[id], v.closed)+1e-6 {
			t.Errorf("store %d at %.0f: above both r1's cash and r2's bid", id, p)
		}
	}
}

func TestLadderSampledOrdersDeterministic(t *testing.T) {
	ppc := map[string]float64{"r1": 120, "r2": 60, "r3": 30}
	s, o, ix, v := ladderWorld(t, ladderOff, ppc, nil)
	a := s.ladderPrices(o, ix, &v, ladderModel{walk: 2})
	b := s.ladderPrices(o, ix, &v, ladderModel{walk: 2})
	if !reflect.DeepEqual(a, b) {
		t.Fatal("sampled orders must be deterministic")
	}
	lad := s.ladderPrices(o, ix, &v, ladderModel{walk: 1})
	if math.Abs(a[1]-lad[1]) > 1 {
		t.Errorf("the open store is first in every order: %.0f vs %.0f", a[1], lad[1])
	}
	// The cap moves with the ladder only when the flag is on.
	on := mustNew(t, `{"ladderPrice": 2}`)
	for r, x := range ppc {
		on.v2State().ppc[r] = []float64{x}
	}
	off := mustNew(t, ladderOff)
	for r, x := range ppc {
		off.v2State().ppc[r] = []float64{x}
	}
	wOn, _ := on.v2Worth(o, ix, &v, ix.store[1])
	wOff, _ := off.v2Worth(o, ix, &v, ix.store[1])
	if wOn > wOff+1e-6 {
		t.Errorf("cheaper alternatives cannot raise the worth: on %.0f, off %.0f", wOn, wOff)
	}
}

func TestRivalCondStoreCount(t *testing.T) {
	s := mustNew(t, `{"rivalCond": 1}`)
	ld := s.ladderState()
	ld.wins = []ladderWin{{stores: 0, price: 10_000, q: 100, cash: 100_000}, {stores: 0, price: 10_000, q: 100, cash: 100_000},
		{stores: 1, price: 4_000, q: 100, cash: 90_000}, {stores: 1, price: 4_000, q: 100, cash: 90_000}}
	one := &core.Team{Name: "r1", Stores: 1, Balance: 90_000}
	bid, seen, ok := s.ladderRivalBid(one, []float64{100}, 70, 200, true)
	if !ok || !seen || math.Abs(bid-200*100*0.4) > 1e-6 {
		t.Fatalf("a one-store rival pays what one-store winners pay: bid %.0f seen %v ok %v", bid, seen, ok)
	}
	zero := &core.Team{Name: "r2", Stores: 0, Balance: 100_000}
	if bid, _, _ := s.ladderRivalBid(zero, nil, 70, 200, true); math.Abs(bid-200*100) > 1e-6 {
		t.Fatalf("a rival with no store pays what no-store winners pay: %.0f", bid)
	}
	// Cash share: the median share of winners with its store count.
	s = mustNew(t, `{"rivalCond": 3}`)
	s.ladderState().wins = append([]ladderWin(nil), ld.wins...)
	if bid, _, _ := s.ladderRivalBid(one, nil, 70, 200, true); math.Abs(bid-90_000*4_000/90_000.0) > 1e-6 {
		t.Fatalf("cash share: %.0f", bid)
	}
}

// The probe is for the offline evaluation: attached or not, the bids are the same.
func TestLadderProbeChangesNothing(t *testing.T) {
	play := func(probe bool) []core.Action {
		s := mustNew(t, ladderOff)
		n := 0
		if probe {
			s.SetLadderProbe(func(LadderSnap) { n++ })
		}
		o := saleWorld(1)
		s.Act(o)
		o.Why, o.NowMs = core.WhyTimer, o.Open[0].EndsAtMs-s.effectiveSnipeLead(o, cooldownMs(o))
		o.Open[0].HighBid, o.Open[0].Leader = 500, "r1"
		acts, _ := s.Act(o)
		if probe && n == 0 {
			t.Fatal("the probe was never called")
		}
		return acts
	}
	if a, b := play(false), play(true); !reflect.DeepEqual(a, b) {
		t.Fatalf("probe changed the bids: %v vs %v", a, b)
	}
}

func TestFitPhase(t *testing.T) {
	// y = 2 + 0.8 x - 1.5 p exactly.
	var x, p, y []float64
	for i := 0; i < 12; i++ {
		xi, pi := 4+0.3*float64(i%5), float64(i)/12
		x, p, y = append(x, xi), append(p, pi), append(y, 2+0.8*xi-1.5*pi)
	}
	a, b, c, ok := fitPhase(x, p, y)
	if !ok || math.Abs(a-2) > 1e-6 || math.Abs(b-0.8) > 1e-6 || math.Abs(c+1.5) > 1e-6 {
		t.Fatalf("fit: a %.4f b %.4f c %.4f ok %v", a, b, c, ok)
	}
	s := mustNew(t, `{"rivalCond": 5, "ladderPrice": 2}`)
	ld := s.ladderState()
	for i := 0; i < 8; i++ {
		ph := float64(i) / 8
		ld.wins = append(ld.wins, ladderWin{stores: 0, q: 100 + 10*float64(i%3),
			price: 20_000 * math.Exp(-1.5*ph) * (1 + 0.1*float64(i%3)), cash: 100_000, phase: ph})
	}
	if st := ld.stats(0); !st.phOK || st.phC > -1 {
		t.Fatalf("phase effect not found: %+v", st)
	}
}

// A rival that bids a fixed share of its cash shows it on its first win; its next bid follows its cash.
func TestRivalCondOwnCashShare(t *testing.T) {
	s := mustNew(t, `{"rivalCond": 6}`)
	ld := s.ladderState()
	ld.wins = []ladderWin{{name: "r1", stores: 0, price: 66_000, q: 300, cash: 88_000},
		{name: "r2", stores: 0, price: 20_000, q: 200, cash: 100_000}}
	r1 := &core.Team{Name: "r1", Stores: 1, Balance: 22_000}
	if bid, _, ok := s.ladderRivalBid(r1, []float64{220}, 70, 100, true); !ok || math.Abs(bid-0.75*22_000) > 1e-6 {
		t.Fatalf("own share x cash now: %.0f ok %v", bid, ok)
	}
	r3 := &core.Team{Name: "r3", Stores: 0, Balance: 100_000}
	if _, _, ok := s.ladderRivalBid(r3, nil, 70, 100, true); ok {
		t.Fatal("no win yet: auction v2's bid")
	}
}

// RivalCond 7: the cash-share model only for rivals seen bidding; an idle rival keeps auction v2's bid.
func TestRivalCondActiveOnly(t *testing.T) {
	s := mustNew(t, `{"rivalCond": 7}`)
	ld := s.ladderState()
	ld.wins = []ladderWin{{name: "r1", stores: 0, price: 30_000, q: 300, cash: 100_000},
		{name: "r2", stores: 0, price: 20_000, q: 200, cash: 100_000}}
	ld.act["r1"] = true
	r1 := &core.Team{Name: "r1", Stores: 0, Balance: 100_000}
	if bid, _, ok := s.ladderRivalBid(r1, nil, 70, 100, true); !ok || math.Abs(bid-25_000) > 1e-6 {
		t.Fatalf("an active rival: median share 0.25 x cash: %.0f ok %v", bid, ok)
	}
	idle := &core.Team{Name: "idle", Stores: 0, Balance: 100_000}
	if _, _, ok := s.ladderRivalBid(idle, nil, 70, 100, true); ok {
		t.Fatal("a rival never seen bidding keeps auction v2's bid")
	}
}

// Card #147: LadderMinSph turns the whole ladder off for a game whose map has fewer stores per house than it asks,
// decided once at the first auction call; 0 keeps it on.
func TestLadderMinSphGate(t *testing.T) {
	o := saleWorld(1)
	sph := float64(len(o.Stores)) / float64(len(o.Teams))
	for _, c := range []struct {
		min float64
		off bool
	}{{0, false}, {sph * 0.9, false}, {sph, false}, {sph * 1.1, true}, {100, true}} {
		s := mustNew(t, fmt.Sprintf(`{"ladderMinSph": %g}`, c.min))
		if !s.ladderActive() || s.ladderModelNow() != (ladderModel{rival: 2, walk: 2}) {
			t.Fatalf("min %g: the ladder (defaults ladder-sq-v2) must play before the gate is decided", c.min)
		}
		s.ladderGate(o)
		if off := !s.ladderActive(); off != c.off || (s.ladderModelNow() == ladderModel{}) != c.off {
			t.Errorf("min %g (map %.2f stores per house): off %v, want %v", c.min, sph, off, c.off)
		}
		few := *o
		few.Teams = o.Teams[:1] // a later call with another room: the decision stands
		s.ladderGate(&few)
		if off := !s.ladderActive(); off != c.off {
			t.Errorf("min %g: the gate changed after the first auction call", c.min)
		}
	}
	if _, err := New(json.RawMessage(`{"ladderMinSph": -1}`), 1); err == nil {
		t.Error("ladderMinSph -1 accepted")
	}
}
