package spice

import (
	"math"
	"testing"

	"hackitall/bot/internal/core"
)

// Card #97 D: the two conditional-setting guards.

// stuckWorld: tick t, drill 1 (600) has 400 active and 550 queued (a contract too big for the 200 free).
func stuckWorld(tick int64, used, queued int) *core.Obs {
	o := world()
	o.Tick, o.Set.MaxContractDur, o.Set.PlayingTicks = tick, 50, 500
	for i := range o.Suppliers {
		o.Suppliers[i].Queued = 0
	}
	o.Suppliers[0].Used, o.Suppliers[0].Queued = used, queued
	return o
}

func TestStuckQueueGuard(t *testing.T) {
	s := mustNew(t, `{"stuckQueueGuard": true}`)
	s.stuckDrills(stuckWorld(20, 400, 550))
	if q := s.queuedAhead(&stuckWorld(20, 400, 550).Suppliers[0]); q != 550 {
		t.Fatalf("first sight: queued ahead %d, want all 550 (nothing proven yet)", q)
	}
	o := stuckWorld(21, 400, 550)
	s.stuckDrills(o)
	if q := s.queuedAhead(&o.Suppliers[0]); q != 0 {
		t.Fatalf("same queue, no activation, 200 free: queued ahead %d, want 0", q)
	}
	if s.rep["stuck_queue_ticks"] != 1 || s.rep["stuck_queue_units"] != 550 {
		t.Fatalf("report %v", s.rep)
	}
	// The queued premium (only with a busyPremium > 0; #95 made the default 0, so by default the guard no longer
	// changes the offer, only the drill's "contested" order and its free capacity).
	for _, params := range []string{`{"busyPremium": 2}`, `{"busyPremium": 2, "stuckQueueGuard": true}`} {
		sb := mustNew(t, params)
		sb.sx.init()
		sb.stuckDrills(stuckWorld(20, 400, 550))
		ob := stuckWorld(21, 400, 550)
		sb.stuckDrills(ob)
		off := sb.offer(ob, &ob.Suppliers[0], 18)
		if want := int64(18 + 2); sb.p.StuckQueueGuard {
			if off >= want {
				t.Fatalf("%s: a stuck queue still asks the busy premium: %d", params, off)
			}
		} else if off < want {
			t.Fatalf("%s: a queue without the guard gets the busy premium: %d, want >= %d", params, off, want)
		}
	}
	// Something activated (Used grew): the queue moves, it is not stuck.
	o = stuckWorld(22, 450, 550)
	s.stuckDrills(o)
	if q := s.queuedAhead(&o.Suppliers[0]); q != 550 {
		t.Fatalf("after an activation: %d, want 550", q)
	}
	// No free capacity last tick: proves nothing.
	s2 := mustNew(t, `{"stuckQueueGuard": true}`)
	s2.stuckDrills(stuckWorld(20, 600, 100))
	o = stuckWorld(21, 600, 100)
	s2.stuckDrills(o)
	if q := s2.queuedAhead(&o.Suppliers[0]); q != 100 {
		t.Fatalf("full drill: %d, want 100", q)
	}
	// A gap in ticks: not consecutive, nothing proven.
	s3 := mustNew(t, `{"stuckQueueGuard": true}`)
	s3.stuckDrills(stuckWorld(20, 400, 550))
	o = stuckWorld(23, 400, 550)
	s3.stuckDrills(o)
	if s3.queuedAhead(&o.Suppliers[0]) != 550 {
		t.Fatal("non-consecutive ticks must not prove a stuck queue")
	}
}

// Off (the default) the guard never runs: the queue counts whole whatever the history.
func TestStuckQueueGuardOffIsInert(t *testing.T) {
	s := mustNew(t, "")
	for tick := int64(20); tick < 24; tick++ {
		o := stuckWorld(tick, 400, 550)
		s.stuckDrills(o)
		if q := s.queuedAhead(&o.Suppliers[0]); q != 550 {
			t.Fatalf("guard off: %d", q)
		}
	}
	if s.sx.stuck != nil || s.rep["stuck_queue_ticks"] != 0 {
		t.Fatal("guard off must keep no state")
	}
}

// With 200 free behind a stuck 550, the guarded spice signs on the cheap drill; unguarded it sees 600-400-550 < 0.
func TestStuckQueueGuardSigns(t *testing.T) {
	on1 := func(params string) int {
		s := mustNew(t, params)
		knowPenalty(s, 20)
		s.stuckDrills(stuckWorld(20, 400, 550))
		o := stuckWorld(21, 400, 550)
		own(o, 4, 0, 45, 5)
		s.stuckDrills(o)
		acts := s.supply(o, newIndex(o), s.plans(o, newIndex(o)))
		n := 0
		for _, a := range kinds(acts, core.Sign) {
			if a.Supplier == 1 {
				n += a.Qty
			}
		}
		return n
	}
	off, on := on1(""), on1(`{"stuckQueueGuard": true}`)
	if off != 0 || on <= 0 || on > 200 {
		t.Fatalf("units on the cheap drill: off %d (want 0), on %d (want 1..200)", off, on)
	}
}

// phantomWorld: we own store 1 in zone A, r1 owns 2 (posts 30), r2 owns 3 (posts 50). Revenue moves as given.
func phantomWorld(tick int64, rev1, rev2 int64) *core.Obs {
	o := world()
	o.Tick, o.Set.MaxContractDur, o.Set.PlayingTicks = tick, 5, 50
	own(o, 1, 200, 40, 2, 3)
	o.Stores[1].PublicPrice, o.Stores[2].PublicPrice = 30, 50
	o.Teams[1].Revenue, o.Teams[2].Revenue = rev1, rev2
	return o
}

func TestPhantomPriceGuard(t *testing.T) {
	zoneA := func(s *Spice, o *core.Obs) float64 {
		ix := newIndex(o)
		s.m.observeSales(ix)
		p, _, ok := s.m.zoneRivalPrice(ix, ix.zone[1], func(id int64) float64 { return ix.store[id].Rating }, -1, false)
		if !ok {
			t.Fatal("zone price unknown")
		}
		return p
	}
	mixed := func() float64 { // the unguarded willing-demand mix of 30 and 50
		w30, w50 := float64(core.WillingDemand(133, 1.5, 30, 66)), float64(core.WillingDemand(133, 1.5, 50, 66))
		return (30*w30 + 50*w50) / (w30 + w50)
	}()
	off := mustNew(t, "")
	zoneA(off, phantomWorld(10, 0, 0))
	if p := zoneA(off, phantomWorld(11, 5000, 0)); math.Abs(p-mixed) > 1e-9 {
		t.Fatalf("guard off: %v, want the mix %v", p, mixed)
	}
	on := mustNew(t, `{"phantomPriceGuard": true}`)
	if p := zoneA(on, phantomWorld(10, 0, 0)); math.Abs(p-mixed) > 1e-9 {
		t.Fatalf("first tick (no revenue history): %v, want the mix %v", p, mixed)
	}
	// r2 posts 50 on an empty shelf (no revenue); r1 sells: the zone price is r1's 30.
	if p := zoneA(on, phantomWorld(11, 5000, 0)); math.Abs(p-30) > 1e-9 {
		t.Fatalf("phantom 50: zone price %v, want 30", p)
	}
	// Both sell what their prices predict: back to the mix.
	ix := newIndex(phantomWorld(12, 0, 0))
	r := on.m.reservation(ix)
	pred := func(price int64) int64 {
		return price * int64(core.WillingDemand(core.Customers(400, 3, 9), on.m.dpc, price, r))
	}
	if p := zoneA(on, phantomWorld(12, 5000+pred(30), pred(50))); math.Abs(p-mixed) > 0.5 {
		t.Fatalf("both selling: %v, want ~%v", p, mixed)
	}
	// Nobody sells: no rival price term (none of them sells, as in the engine's sales-weighted average).
	ixn := newIndex(phantomWorld(13, 5000+pred(30), pred(50)))
	on.m.observeSales(ixn)
	if p, u, ok := on.m.zoneRivalPrice(ixn, ixn.zone[1], func(id int64) float64 { return 3 }, -1, false); !ok || u != 0 || p != 0 {
		t.Fatalf("nobody sold: %v %v %v", p, u, ok)
	}
}
