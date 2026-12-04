package spice

import (
	"math"
	"testing"

	"hackitall/bot/internal/core"
)

// flatStopping: n future rounds, each a store worth one of vals at price p (no quality factor).
func flatStopping(n int, p float64, w float64, vals ...float64) *stopping {
	st := &stopping{vals: vals, w: w, prices: make([]float64, n+1)}
	for j := 1; j <= n; j++ {
		st.prices[j] = p
	}
	return st
}

// The value of waiting grows with the rounds left, so the cap falls (or stays) as n grows.
func TestStoppingCapMonotoneInRoundsLeft(t *testing.T) {
	prev := int64(math.MaxInt64)
	for _, n := range []int{0, 1, 2, 5, 10, 20, 40} {
		st := flatStopping(n, 30_000, 0.5, 40_000, 60_000, 120_000)
		cap, _ := st.decide(80_000, 1, 90_000, 0, 2, 90_000, 0.8)
		if cap > prev {
			t.Fatalf("n=%d: cap %d above the cap with fewer rounds left (%d)", n, cap, prev)
		}
		prev = cap
	}
	if prev >= 80_000 {
		t.Fatalf("with 40 rounds left a store worth 80k must not be bought at any price: cap %d", prev)
	}
}

// With fewer rounds left than slots to fill, any positive surplus is worth taking: the cap is the value.
func TestStoppingAcceptsAnySurplusWhenRoundsRunOut(t *testing.T) {
	st := flatStopping(0, 30_000, 0.5, 40_000, 60_000)
	cap, theta := st.decide(50_000, 1, 90_000, 1, 1, 90_000, 0.8)
	if theta != 0 || cap < 49_000 || cap > 50_000 {
		t.Fatalf("no future: cap %d theta %.0f, want about the value 50000", cap, theta)
	}
	// One future round but two slots to fill: still accept anything with surplus.
	st = flatStopping(1, 30_000, 0.5, 40_000, 60_000)
	cap, _ = st.decide(50_000, 1, 90_000, 0, 2, 90_000, 0.8)
	if cap < 40_000 {
		t.Fatalf("one round left for two slots: cap %d", cap)
	}
}

// Holding nothing, the DNQ penalty makes the cap rise as chances run out, even above the store's value.
func TestStoppingDNQPenaltyRaisesTheCapLate(t *testing.T) {
	early := flatStopping(30, 30_000, 0.3, 40_000, 60_000)
	early.penalty = 1_000_000
	late := flatStopping(2, 30_000, 0.3, 40_000, 60_000)
	late.penalty = 1_000_000
	ce, _ := early.decide(35_000, 1, 90_000, 0, 2, 90_000, 0.8)
	cl, _ := late.decide(35_000, 1, 90_000, 0, 2, 90_000, 0.8)
	if cl <= ce || cl <= 35_000 {
		t.Fatalf("cap early %d, late %d: the late cap must be higher and above the value", ce, cl)
	}
}

// The budget split is endogenous: a store like the future ones is worth at most their price; a much better one
// is worth up to what still leaves the second store affordable, not more.
func TestStoppingBudgetSplit(t *testing.T) {
	st := flatStopping(10, 40_000, 0.8, 100_000)
	if cap, _ := st.decide(100_000, 1, 90_000, 0, 2, 90_000, 0.8); cap < 38_000 || cap > 41_000 {
		t.Fatalf("a store like the future ones: cap %d, want about their price 40000", cap)
	}
	// Worth 150k: paying above 50k leaves less than the 40k the second store costs.
	if cap, _ := st.decide(150_000, 1, 90_000, 0, 2, 90_000, 0.8); cap < 48_000 || cap > 50_001 {
		t.Fatalf("a better store: cap %d, want about 50000 (keep 40k for the second)", cap)
	}
}

// A second store in a zone we already serve only adds the customers it takes from rivals.
func TestMarginalCustomers(t *testing.T) {
	s := mustNew(t, `{"assumedZoneRivals": 0}`)
	o := auctionWorld()
	o.Stores[1].Owner = "r1" // store 2: a rival in zone A
	ix := newIndex(o)
	closed := map[int64]bool{}
	none := map[int64]bool{}
	prob := s.m.ownProb(o)
	// Store 3 (zone A, 400 people): rivals 2 (owned) + 1 and 4 (unsold, prob each).
	r := 1 + 2*prob
	fresh := s.m.marginalCustomers(ix, &o.Stores[2], closed, none)
	if want := 400 / (1 + r); math.Abs(fresh-want) > 1e-6 {
		t.Fatalf("fresh zone: %.2f, want %.2f", fresh, want)
	}
	// We own store 1 in zone A: store 3 now adds 400 x (2/(2+r') - 1/(1+r')), r' = 1 + prob (store 4).
	ours := map[int64]bool{1: true}
	rr := 1 + prob
	got := s.m.marginalCustomers(ix, &o.Stores[2], closed, ours)
	if want := 400*2/(2+rr) - 400/(1+rr); math.Abs(got-want) > 1e-6 {
		t.Fatalf("second store in our zone: %.2f, want %.2f", got, want)
	}
	if got >= fresh {
		t.Fatalf("a second store in our zone (%.1f) must add less than one in a fresh zone (%.1f)", got, fresh)
	}
	// Store 4 serves zone B too, where we have nothing: zone B counts in full.
	z4 := s.m.marginalCustomers(ix, &o.Stores[3], closed, ours)
	if z4 <= got {
		t.Fatalf("two-zone store %.1f must add more than %.1f", z4, got)
	}
}

// The price path: a falling room is learned, the trend never rises above 1, and better stores cost more.
func TestRoomPrices(t *testing.T) {
	s := mustNew(t, "")
	o := auctionWorld()
	ri := rivals(o)
	val := func(int64) float64 { return 0 }
	pp := s.roomPrices(o, ri, 0, val)
	if pp.recent != s.p.PriorPriceFrac*100_000 || pp.delta != s.p.PriceTrend {
		t.Fatalf("prior: %+v", pp)
	}
	for i, p := range []int64{50_000, 48_000, 45_000, 40_000, 36_000, 30_000, 26_000, 22_000} {
		o.Closed = append(o.Closed, core.Round{ID: int64(i + 1), StoreID: 99, Winner: "r1", PricePaid: p})
	}
	pp = s.roomPrices(o, ri, 0, val)
	if pp.delta >= s.p.PriceTrend || pp.recent != 26_000 {
		t.Fatalf("falling room: %+v", pp)
	}
	o.Closed = nil
	for i, p := range []int64{10_000, 20_000, 30_000, 40_000, 50_000, 60_000} {
		o.Closed = append(o.Closed, core.Round{ID: int64(i + 1), StoreID: 99, Winner: "r1", PricePaid: p})
	}
	if pp = s.roomPrices(o, ri, 0, val); pp.delta > 1 {
		t.Fatalf("rising room: trend %.3f above 1", pp.delta)
	}
	pp.vbar, pp.beta = 100, 0.5
	if pp.at(0, 400) <= pp.at(0, 100) || math.Abs(pp.at(0, 400)/pp.at(0, 100)-2) > 1e-9 {
		t.Fatalf("quality factor: %.0f vs %.0f", pp.at(0, 400), pp.at(0, 100))
	}
}

// Unknown game length: stores are valued as in a long game (BlindTicks), never with the short default.
func TestBlindValuationAssumesLongGame(t *testing.T) {
	s := mustNew(t, "")
	o := auctionWorld()
	if got := s.m.valueTicks(o); got != s.p.BlindTicks {
		t.Fatalf("blind: %d", got)
	}
	o.Set.PlayingTicks = 120
	if got := s.m.valueTicks(o); got != 120 {
		t.Fatalf("known: %d", got)
	}
}

// Act stays fast: one auction decision well under a millisecond on a 40-store map.
func TestAuctionDecisionIsFast(t *testing.T) {
	o := auctionWorld()
	for id := int64(7); id <= 40; id++ {
		o.Stores = append(o.Stores, core.Store{ID: id, Name: "s", Shelf: 300, Zones: []int64{1 + id%2}, ZonesKnown: true,
			Rating: 3, PublicPrice: -1})
	}
	for i := 0; i < 16; i++ {
		o.Teams = append(o.Teams, core.Team{Name: "x" + string(rune('a'+i)), Balance: 100_000})
	}
	res := testing.Benchmark(func(b *testing.B) {
		s := mustNew(t, "")
		for i := 0; i < b.N; i++ {
			s.Act(o)
		}
	})
	if per := res.NsPerOp(); per > 1_000_000 {
		t.Fatalf("Act takes %d ns", per)
	}
}
