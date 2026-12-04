package spice

import (
	"math"
	"testing"

	"hackitall/bot/internal/core"
)

// flatStopping: n future rounds, each a store worth one of vals at price p (no quality factor).
func flatStopping(n int, p float64, w float64, vals ...float64) *stopping {
	st := &stopping{vals: vals, prices: make([]float64, n+1), ws: make([]float64, n+1)}
	for j := 1; j <= n; j++ {
		st.prices[j], st.ws[j] = p, w
	}
	return st
}

// The value of waiting grows with the rounds left, so the cap falls (or stays) as n grows.
func TestStoppingCapMonotoneInRoundsLeft(t *testing.T) {
	prev := int64(math.MaxInt64)
	for _, n := range []int{0, 1, 2, 5, 10, 20, 40} {
		st := flatStopping(n, 30_000, 0.5, 40_000, 60_000, 120_000)
		cap, _ := st.decide(80_000, 1, 90_000, 0, 2, 90_000)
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
	cap, theta := st.decide(50_000, 1, 90_000, 1, 1, 90_000)
	if theta != 0 || cap < 49_000 || cap > 50_000 {
		t.Fatalf("no future: cap %d theta %.0f, want about the value 50000", cap, theta)
	}
	// One future round but two slots to fill: still accept anything with surplus.
	st = flatStopping(1, 30_000, 0.5, 40_000, 60_000)
	cap, _ = st.decide(50_000, 1, 90_000, 0, 2, 90_000)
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
	ce, _ := early.decide(35_000, 1, 90_000, 0, 2, 90_000)
	cl, _ := late.decide(35_000, 1, 90_000, 0, 2, 90_000)
	if cl <= ce || cl <= 35_000 {
		t.Fatalf("cap early %d, late %d: the late cap must be higher and above the value", ce, cl)
	}
}

// The budget split is endogenous: a store like the future ones is worth at most their price; a much better one
// is worth up to what still leaves the second store affordable, not more.
func TestStoppingBudgetSplit(t *testing.T) {
	st := flatStopping(10, 40_000, 0.8, 100_000)
	if cap, _ := st.decide(100_000, 1, 90_000, 0, 2, 90_000); cap < 38_000 || cap > 41_000 {
		t.Fatalf("a store like the future ones: cap %d, want about their price 40000", cap)
	}
	// Worth 150k: paying above 50k leaves less than the 40k the second store costs.
	if cap, _ := st.decide(150_000, 1, 90_000, 0, 2, 90_000); cap < 48_000 || cap > 50_001 {
		t.Fatalf("a better store: cap %d, want about 50000 (keep 40k for the second)", cap)
	}
}

// One top store paid nearly the whole budget against two mid stores: the table makes both plans compete on the
// same cash. Future stores are worth 40k and cost 30k (90% chance each round): two of them are worth ~20k of
// surplus, one ~10k, and only if 30k of budget is left. A 100k store beats both even at 80k (100−80 = 20); a
// 60k store only while a second store stays affordable (60 − b + 10 >= 20: b <= 50k).
func TestStoppingTopStoreVersusTwoMid(t *testing.T) {
	st := flatStopping(10, 30_000, 0.9, 40_000)
	top, _ := st.decide(100_000, 1, 90_000, 0, 2, 90_000)
	if top < 77_000 || top > 80_500 {
		t.Fatalf("top store: cap %d, want about 80000 (worth more than two mid stores even alone)", top)
	}
	mid, _ := st.decide(60_000, 1, 90_000, 0, 2, 90_000)
	if mid < 47_000 || mid > 50_500 {
		t.Fatalf("good store: cap %d, want about 50000 (keep 30k for the second store)", mid)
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
	ri := rivals(o, nil)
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

// Future prices follow the live scarcity: with more active rival slots than stores left they rise towards the
// end (the DNQ war), with fewer they do not; a rival that never bid after InactiveAfterRounds is not demand.
func TestFuturePathFollowsLiveScarcity(t *testing.T) {
	path := func(rivalsWithSlots int, closed int, idle bool) []float64 {
		s := mustNew(t, `{"priceTrend": 1}`)
		o := auctionWorld()
		o.Teams = o.Teams[:1]
		for i := 0; i < rivalsWithSlots; i++ {
			o.Teams = append(o.Teams, core.Team{Name: "x" + string(rune('a'+i)), Balance: 100_000})
		}
		for i := 0; i < closed; i++ {
			// Rounds won by someone else, at a flat price; the rivals above never led any of them.
			o.Closed = append(o.Closed, core.Round{ID: int64(100 + i), StoreID: int64(1000 + i), Winner: "zz", PricePaid: 30_000})
		}
		if !idle {
			for i := 1; i < len(o.Teams); i++ { // each rival led the open round at some point
				o.Open[0].Leader = o.Teams[i].Name
				s.markActive(o)
			}
			o.Open[0].Leader = ""
		}
		v := s.auctionView(o, newIndex(o))
		return v.st.prices
	}
	// 5 stores to come (6 left), 5 rivals with 2 free slots each: sigma = 10/6, rising to 5/1.
	scarce := path(5, 0, false)
	if last := scarce[len(scarce)-1]; last <= 1.3*scarce[1] || last > 1.5*50_000+1 {
		t.Fatalf("scarce room: the last stores must cost more, up to ScarcityRiseCap x today's level: %v", scarce)
	}
	// 2 rivals with 2 slots for 6 stores: sigma < 1, no rise.
	surplus := path(2, 0, false)
	if surplus[len(surplus)-1] > surplus[1]*1.0001 {
		t.Fatalf("surplus room: prices must not rise: %v", surplus)
	}
	// The same 5 rivals, but none of them bid in 10 closed rounds: not demand, nobody else can buy.
	idle := path(5, 10, true) // 10 closed rounds of 6 stores: past InactiveAfterFrac
	if idle[len(idle)-1] > 1 {
		t.Fatalf("idle rivals counted as demand: %v", idle)
	}
}

// Bid shading: against competing bids of 10k-40k and a cap of 100k the best bid sits just above one of them;
// conditioned on "the competing bid is at least 35k" it moves up; with too few observations: no answer.
func TestShadeBid(t *testing.T) {
	xs := []float64{10_000, 20_000, 30_000, 40_000, 0, 0}
	a, ok := shadeBid(xs, 1, 0, 1, 100_000)
	if !ok || a != 40_001 {
		t.Fatalf("want 40001 (win always, keep 60k), got %d %v", a, ok)
	}
	// A store half as good clears half as high.
	if a2, _ := shadeBid(xs, 0.5, 0, 1, 100_000); a2 != 20_001 {
		t.Fatalf("weaker store: %d, want 20001", a2)
	}
	// Refused at 35k: only 40k is left as a competing bid above it (too few observations).
	if _, ok := shadeBid(xs, 1, 35_000, 35_001, 100_000); ok {
		t.Fatal("one observation above the refused bid must not be enough")
	}
	// Every competing bid above the cap: bid the cap (the only chance, no surplus lost).
	if a, ok := shadeBid([]float64{50_000, 60_000, 70_000, 80_000}, 1, 0, 1, 45_000); !ok || a != 45_000 {
		t.Fatalf("all above the cap: %d %v", a, ok)
	}
}

// Map visible (the finals: zones[].storeIds is public): the value of waiting uses the exact V of the real unsold
// stores. Hidden membership: an empirical sample of the stores seen so far, padded with the neutral store.
func TestStoppingSamplesMapVisibleAndHidden(t *testing.T) {
	s := mustNew(t, "")
	o := auctionWorld()
	ix := newIndex(o)
	v := s.auctionView(o, ix)
	if len(v.st.vals) != 5 {
		t.Fatalf("visible: %d values, want the 5 stores to come", len(v.st.vals))
	}
	want := map[float64]bool{}
	for _, id := range []int64{1, 2, 3, 5, 6} {
		val, _ := s.m.valueOf(ix, ix.store[id], v.closed, v.ours)
		want[val] = true
	}
	for _, x := range v.st.vals {
		if !want[x] {
			t.Fatalf("visible: %v is not the value of an unsold store", x)
		}
	}
	h := auctionWorld()
	for _, id := range []int64{1, 2, 3, 5, 6} {
		h.Stores[id-1].ZonesKnown, h.Stores[id-1].Zones = false, nil
	}
	ixh := newIndex(h)
	vh := s.auctionView(h, ixh)
	if len(vh.st.vals) != 3 {
		t.Fatalf("hidden: %d values, want store 4 plus 2 neutral pads", len(vh.st.vals))
	}
	// Hidden membership keeps the AssumedZoneRivals prior; visible membership counts the real stores.
	vis := s.m.marginalCustomers(ix, ix.store[4], v.closed, v.ours)
	hid := s.m.marginalCustomers(ixh, ixh.store[4], vh.closed, vh.ours)
	if hid >= vis {
		t.Fatalf("hidden membership must assume more rivals: hidden %.1f, visible %.1f", hid, vis)
	}
}
