package spice

import (
	"testing"

	"hackitall/bot/internal/core"
)

// Card #79 (C3): budget drain.

// drainWorld: store 1 on sale with 10 s left; r1 has paid `market` for stores like it, r2/r3 a third of that; a
// short horizon keeps our own cap well below the market, so r1 is the predicted winner.
func drainWorld(t *testing.T, params string) (*Spice, *core.Obs, int64) {
	t.Helper()
	s := mustNew(t, params)
	o := saleWorld(1)
	ix := newIndex(o)
	v := s.auctionView(o, ix)
	q := s.m.expectedCustomers(ix, ix.store[1], v.closed)
	const market = 30_000
	s.v2State().ppc["r1"] = []float64{market / q}
	s.v2State().ppc["r2"] = []float64{market / 3 / q}
	s.v2State().ppc["r3"] = []float64{market / 3 / q}
	cap := s.bidCap(o, ix, &v, &o.Open[0])
	if cap <= 0 || 1.25*float64(cap) > market {
		t.Fatalf("setup: cap %d should be well below the market %d", cap, market)
	}
	return s, o, cap
}

const drainOn = `{"drainBids": true, "auctionHorizon": 10}`

func TestDrainDefaultsOff(t *testing.T) {
	p := DefaultParams()
	if p.DrainBids || p.DrainFrac != 0.6 || p.DrainCapFrac != 0.8 || p.DrainEdge != 1.25 || p.DrainMinLeftFrac != 0.5 ||
		p.DrainRichMult != 2 {
		t.Fatalf("card #79 defaults: %+v", p)
	}
	for _, bad := range []string{`{"drainFrac": 0}`, `{"drainCapFrac": 1.2}`, `{"drainEdge": 0.9}`,
		`{"drainMinLeftFrac": 0.3}`, `{"drainRichMult": 0.5}`} {
		if _, err := ParseParams([]byte(bad)); err == nil {
			t.Errorf("%s must be refused", bad)
		}
	}
	// Off: nothing early, even against a visible bidder.
	s, o, _ := drainWorld(t, `{"auctionHorizon": 10}`)
	s.drainState().visible["r1"] = 3
	if acts, _ := s.Act(o); len(kinds(acts, core.Bid)) != 0 {
		t.Fatalf("drain off: no early bid, got %v", acts)
	}
}

func TestDrainBidsEarlyBelowCapOnVisibleBidder(t *testing.T) {
	s, o, cap := drainWorld(t, drainOn)
	s.drainState().visible["r1"] = 3
	acts, _ := s.Act(o)
	b := kinds(acts, core.Bid)
	if len(b) != 1 || b[0].Tag != "drain" || b[0].Amount < 1 || float64(b[0].Amount) > 0.8*float64(cap)+1 {
		t.Fatalf("drain: one early bid at most 0.8 x cap %d, got %v", cap, acts)
	}
	if s.rep["drain_bids"] != 1 {
		t.Fatalf("report: %v", s.rep)
	}
	// One drain bid per round: once refused as too low (r1 raised), no second drain and no recovery snipe now.
	s.bidResult(o, core.Result{Action: b[0], Code: "BID_TOO_LOW"})
	if bs := s.bids[o.Open[0].ID]; bs.lowHits != 0 || bs.dead {
		t.Fatalf("a refused drain bid must not arm the recovery snipe: %+v", bs)
	}
	lead(o, "r1", b[0].Amount+500)
	o.NowMs += 600
	if acts, _ := s.Act(o); len(kinds(acts, core.Bid)) != 0 {
		t.Fatalf("after the drain: wait for the normal snipe, got %v", acts)
	}
}

func TestDrainSkipsSealedSnipersLateRoundsAndOurOwnStores(t *testing.T) {
	// r1 wins with bids nobody saw early: a floor does not change what it pays.
	s, o, _ := drainWorld(t, drainOn)
	s.drainState().visible["r1"], s.drainState().late["r1"] = 1, 2
	if acts, _ := s.Act(o); len(kinds(acts, core.Bid)) != 0 {
		t.Fatalf("sealed sniper: no drain, got %v", acts)
	}
	// Unknown rival (no history): no drain.
	s, o, _ = drainWorld(t, drainOn)
	if acts, _ := s.Act(o); len(kinds(acts, core.Bid)) != 0 {
		t.Fatalf("unknown rival: no drain, got %v", acts)
	}
	// Less than half the round left: never near the deadline.
	s, o, _ = drainWorld(t, drainOn)
	s.drainState().visible["r1"] = 3
	o.NowMs = o.Open[0].EndsAtMs - 4_900
	if acts, _ := s.Act(o); len(kinds(acts, core.Bid)) != 0 {
		t.Fatalf("4.9 s left: no drain, got %v", acts)
	}
	// A store we may win ourselves (long horizon: our cap is above the market): no floor under our own price.
	s, o, _ = drainWorld(t, `{"drainBids": true, "auctionHorizon": 10}`)
	s.p.AuctionHorizon = 300
	s.drainState().visible["r1"] = 3
	if acts, _ := s.Act(o); len(kinds(acts, core.Bid)) != 0 {
		t.Fatalf("our own store: no drain, got %v", acts)
	}
}

func TestDrainObserveClassifiesByBidTiming(t *testing.T) {
	s := mustNew(t, drainOn)
	o := saleWorld(1)
	d := s.drainState()
	// r1 leads round 101 with 6 s left (visible); round 101 closes to r1; round 102 closes to r2, never seen.
	lead(o, "r1", 5_000)
	o.NowMs = o.Open[0].EndsAtMs - 6_000
	s.drainObserve(o)
	sold(o, 1, "r1", 9_000)
	sold(o, 2, "r2", 40_000)
	o.Open = nil
	s.drainObserve(o)
	if d.visible["r1"] != 1 || d.late["r1"] != 0 || d.late["r2"] != 1 || !d.drainVisible("r1") || d.drainVisible("r2") {
		t.Fatalf("visible %v late %v", d.visible, d.late)
	}
	// A drained round we won with the drain bid standing is reported as stuck, with its price.
	s2 := mustNew(t, drainOn)
	o2 := saleWorld(3)
	s2.drainState().bid[103] = 7_000
	s2.bid(103).amount = 7_000
	sold(o2, 3, "us", 7_000)
	o2.Open = nil
	s2.drainObserve(o2)
	if s2.rep["drain_stuck"] != 1 || s2.rep["drain_stuck_paid"] != 7_000 {
		t.Fatalf("stuck report: %v", s2.rep)
	}
}
