package spice

import (
	"math"
	"testing"
)

// With rp held fixed (beta 0) zoneAvg is the old formula, bit for bit.
func TestZoneAvgFixed(t *testing.T) {
	sr := &search{r: 60}
	z := &zview{rivalVol: 200, ownVol: 30, ownPrice: 35}
	want := (200*30.0 + 30*35.0 + 100*40.0) / (200 + 30 + 100)
	if got := sr.zoneAvg(z, 30, 100, 40); got != want {
		t.Fatalf("fixed: got %v want %v", got, want)
	}
	z.follow, z.beta, z.a0 = true, 0, 33
	if got := sr.zoneAvg(z, 30, 100, 40); got != want {
		t.Fatalf("beta 0: got %v want %v", got, want)
	}
}

// A perfect follower (beta 1) priced u under the zone average, units not responding (R huge): our premium over
// the average is u x V/q whatever our price, the card's steady state u w / (1 - w).
func TestZoneAvgFollowerSteadyState(t *testing.T) {
	const u, V, q = 0.12, 150.0, 100.0
	sr := &search{r: 1e9}
	// The current state: we sell q at p0 = 40, the follower at rp0 = (1-u) A0 with A0 the fixed point.
	p0 := 40.0
	a0 := q * p0 / (V*u + q) // A0 = (V (1-u) A0 + q p0) / (V + q)
	rp0 := (1 - u) * a0
	z := &zview{rivalVol: V, followZ: followZ{follow: true, beta: 1, a0: a0}}
	for _, p := range []float64{25, 32, 40, 48, 55} {
		a := sr.zoneAvg(z, rp0, q, p)
		prem := p/a - 1
		if math.Abs(prem-u*V/q) > 1e-6 {
			t.Fatalf("p=%v: premium %v, want %v", p, prem, u*V/q)
		}
	}
	// rp fixed instead: a cut buys a lower premium (what the old search believed).
	z.beta = 0
	if lo, hi := sr.zoneAvg(z, rp0, q, 32), sr.zoneAvg(z, rp0, q, 48); 32/lo-1 >= 48/hi-1 {
		t.Fatalf("fixed rp: premium should rise with our price")
	}
}

// With the rivals' units on the demand line, leading up lowers their units and so our premium; cutting raises it.
func TestZoneAvgFollowerUnitsRespond(t *testing.T) {
	const u, V, q = 0.12, 150.0, 100.0
	sr := &search{r: 63}
	p0 := 40.0
	a0 := q * p0 / (V*u + q)
	rp0 := (1 - u) * a0
	z := &zview{rivalVol: V, followZ: followZ{follow: true, beta: 1, a0: a0}}
	prem := func(p float64) float64 { return p/sr.zoneAvg(z, rp0, q, p) - 1 }
	if !(prem(46) < prem(40) && prem(40) < prem(34)) {
		t.Fatalf("premium should fall as we lead up: %v %v %v", prem(34), prem(40), prem(46))
	}
}

// FollowGainCut discounts only positive price terms, only in follower zones.
func TestFollowTerm(t *testing.T) {
	sr := &search{followS: followS{gainCut: 0.75}}
	fz := &zview{followZ: followZ{follow: true}}
	nz := &zview{}
	if got := sr.followTerm(fz, 0.004); math.Abs(got-0.001) > 1e-12 {
		t.Fatalf("gain in follower zone: %v", got)
	}
	if got := sr.followTerm(fz, -0.004); got != -0.004 {
		t.Fatalf("loss in follower zone: %v", got)
	}
	if got := sr.followTerm(nz, 0.004); got != 0.004 {
		t.Fatalf("gain elsewhere: %v", got)
	}
}

// End to end: with every contested zone a follower zone and beta 1, a cut buys (almost) no rating, so the
// price moves up toward the monopoly price; mode 3 engages only for zoo follower names; off = unchanged.
func TestFollowModesMovePrice(t *testing.T) {
	price := func(params, rivalName string) int64 {
		s := mustNew(t, params)
		s.m.ticksHinted = true
		o := world()
		o.Tick, o.Set.MaxContractDur, o.Set.PlayingTicks = 20, 20, 400
		own(o, 1, 250, 36, 2, 3)
		o.Stores[1].Owner, o.Stores[2].Owner = rivalName, rivalName
		o.Teams[1].Name = rivalName
		tr := s.m.track(1)
		tr.lastSell, tr.rivalAvg = 36, 34
		ix := newIndex(o)
		return s.finalPrice(o, ix, 1, s.plans(o, ix)[1])
	}
	off := price(`{"probeTicks": 0}`, "gemini-1")
	all := price(`{"probeTicks": 0, "followMode": 1, "followBeta": 1}`, "gemini-1")
	orcNo := price(`{"probeTicks": 0, "followMode": 3, "followBeta": 1}`, "gemini-1")
	orcYes := price(`{"probeTicks": 0, "followMode": 3, "followBeta": 1}`, "warrior-1")
	if all <= off {
		t.Fatalf("beta 1 everywhere should lead up: %d vs off %d", all, off)
	}
	if orcNo != off || orcYes != all {
		t.Fatalf("oracle: non-follower %d (off %d), follower %d (all %d)", orcNo, off, orcYes, all)
	}
	t.Logf("off %d, beta 1 %d", off, all)
}
