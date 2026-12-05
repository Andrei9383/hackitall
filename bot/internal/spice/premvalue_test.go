package spice

import (
	"testing"

	"hackitall/bot/internal/core"
)

// Card #101 flags, all off by default: the defaults are #95's premiums (no flat premium, learned at most +2).
func TestPremValueSwitchDefaultsOff(t *testing.T) {
	p := DefaultParams()
	if p.PremValue || p.PremValueEvidence || p.PremSwitch {
		t.Fatalf("card #101 flags must be off by default: %+v", p)
	}
	if p.ScarceOfferPremium != 1 || p.ScarceBusyPremium != 2 || p.ScarceMaxPremium != 6 {
		t.Fatalf("scarce premiums must be the pre-#95 ones (1, 2, 6): %d %d %d", p.ScarceOfferPremium,
			p.ScarceBusyPremium, p.ScarceMaxPremium)
	}
	if _, err := New([]byte(`{"scarceBusyPremium":-1}`), 1); err == nil {
		t.Fatal("negative scarceBusyPremium accepted")
	}
}

// starvedWorld: the drills make far less than the served zone buys even at the monopoly price.
func starvedWorld() *core.Obs {
	o := contested()
	o.Suppliers[0].Capacity, o.Suppliers[1].Capacity, o.Suppliers[2].Capacity = 30, 40, 40
	return o
}

// sliverWorld: a little cheap capacity at 7-8, the rest at 40, just below the reservation price (3 x 15.5).
func sliverWorld() *core.Obs {
	o := contested()
	o.Suppliers = []core.Supplier{
		{ID: 1, Name: "c1", Price: 7, Capacity: 30, Queued: -1},
		{ID: 2, Name: "c2", Price: 7, Capacity: 30, Queued: -1},
		{ID: 3, Name: "c3", Price: 8, Capacity: 30, Queued: -1},
		{ID: 4, Name: "big", Price: 40, Capacity: 2000, Queued: -1},
	}
	return o
}

// PremSwitch flags a starved map (capacity below the demand at the monopoly price) and a sliver map (the clearing
// drill further above the cheapest than below the reservation price), not an ordinary one; once flagged, the
// pre-#95 premiums are in force (offer +1, busy +2, learned up to +6).
func TestPremSwitch(t *testing.T) {
	cases := []struct {
		name   string
		o      *core.Obs
		on     bool
		reason string
	}{
		{"ordinary", contested(), false, ""},
		{"starved", starvedWorld(), true, "premium_switch_scarce"},
		{"sliver", sliverWorld(), true, "premium_switch_sliver"},
	}
	for _, c := range cases {
		s := mustNew(t, `{"premSwitch":true}`)
		s.sx.init()
		ix := newIndex(c.o)
		pc := s.clearingPrice(c.o, ix)
		s.premSwitch(c.o, ix, pc)
		if s.sx.swOn != c.on || !s.sx.swDone {
			t.Fatalf("%s: switch on=%v done=%v, want on=%v (pc %d, cap/demand %v)", c.name, s.sx.swOn, s.sx.swDone, c.on,
				pc, s.rep["premium_switch_capdemand"])
		}
		if c.on && s.rep[c.reason] != 1 {
			t.Fatalf("%s: reason %s not reported: %v", c.name, c.reason, s.rep)
		}
		// The decision is read once: a later call does not revisit it.
		c.o.Suppliers[0].Capacity *= 1000
		s.premSwitch(c.o, newIndex(c.o), pc)
		if s.sx.swOn != c.on {
			t.Fatalf("%s: the switch was decided again", c.name)
		}
		c.o.Suppliers[0].Capacity /= 1000
		cheap := &c.o.Suppliers[0] // quiet (nothing used) and below the clearing drill in every case
		want := cheap.Price        // #95: no flat premium
		if c.on {
			want = cheap.Price + 1 // offer +1 on a contested drill
		}
		if off := s.offer(c.o, cheap, pc); off != want {
			t.Fatalf("%s: quiet cheap drill offer %d, want %d (pc %d)", c.name, off, want, pc)
		}
		if c.on {
			if s.maxPrem() != 6 || s.busyPrem() != 2 || s.offerPrem() != 1 {
				t.Fatalf("%s: scarce premiums not in force", c.name)
			}
		} else if s.maxPrem() != 2 || s.busyPrem() != 0 || s.offerPrem() != 0 {
			t.Fatalf("%s: #95's premiums not in force", c.name)
		}
	}
}

// Without the flag nothing is decided or reported, whatever the map.
func TestPremSwitchOffNoEffect(t *testing.T) {
	s := mustNew(t, "")
	o := starvedWorld()
	o.Tick = 0
	s.Act(o)
	if s.sx.swDone || s.sx.swOn {
		t.Fatal("premSwitch ran with the flag off")
	}
	for k := range s.rep {
		if len(k) >= 14 && k[:14] == "premium_switch" {
			t.Fatalf("switch report key %s with the flag off", k)
		}
	}
	// With the flag the first supply call decides it.
	f := mustNew(t, `{"premSwitch":true}`)
	o = starvedWorld()
	o.Tick = 0
	f.Act(o)
	if !f.sx.swDone || !f.sx.swOn {
		t.Fatalf("premSwitch not decided at the first supply call: done=%v on=%v", f.sx.swDone, f.sx.swOn)
	}
}

// valueCap: the highest offer that keeps the contract cheaper than the cheapest other drill with room for it;
// avoided and unprofitable drills are no alternative; none at all = no cap.
func TestValueCap(t *testing.T) {
	s := mustNew(t, `{"offerPremium":1,"busyPremium":2,"maxPremium":6,"premValue":true}`)
	o := contested() // tick 20: cheap 18 (200), mid 22 (700), dear 26 (700)
	s.sx.init()
	alloc := map[int64]int{}
	usable := func(sp *core.Supplier) int { return sp.Capacity - sp.Used - alloc[sp.ID] }
	drills := []drill{{sp: &o.Suppliers[0]}, {sp: &o.Suppliers[1]}, {sp: &o.Suppliers[2]}}
	cheap := &o.Suppliers[0]
	if c, ok := s.valueCap(o, cheap, 50, 1000, drills, usable); !ok || c != 21 {
		t.Fatalf("mid 22 has room: cap 21, got %d %v", c, ok)
	}
	alloc[2] = 680 // what we placed at mid this call: 20 left, not room for 50
	if c, ok := s.valueCap(o, cheap, 50, 1000, drills, usable); !ok || c != 25 {
		t.Fatalf("mid full for 50 units: dear 26 is the alternative, cap 25, got %d %v", c, ok)
	}
	if c, ok := s.valueCap(o, cheap, 20, 1000, drills, usable); !ok || c != 21 {
		t.Fatalf("20 units still fit at mid: cap 21, got %d %v", c, ok)
	}
	s.avoid[3] = o.Tick + 5
	if _, ok := s.valueCap(o, cheap, 50, 1000, drills, usable); ok {
		t.Fatal("an avoided drill is no alternative")
	}
	s.avoid[3] = 0
	if _, ok := s.valueCap(o, cheap, 50, 25, drills, usable); ok {
		t.Fatal("a drill above the profitable price is no alternative")
	}
	// A cheaper drill with room: no premium at all (the cap is the listed price).
	if c, ok := s.valueCap(o, &o.Suppliers[2], 50, 1000, drills, usable); !ok || c != 26 {
		t.Fatalf("dear with cheap room elsewhere: cap at its listed 26, got %d %v", c, ok)
	}
}

// PremValue end to end: a busy premium at the cheap drill survives when the next drill with room is far (it keeps the
// contract cheaper), is cut when a drill one credit dearer has room, and is uncapped when no other drill has room.
func TestPremValueSigns(t *testing.T) {
	const pre = `{"offerPremium":1,"busyPremium":2,"maxPremium":6}`
	const val = `{"offerPremium":1,"busyPremium":2,"maxPremium":6,"premValue":true}`
	setup := func(o *core.Obs) {
		o.Suppliers[0].Capacity, o.Suppliers[0].Used = 200, 130 // busy (>= 60 %), 70 free; still below the clearing drill (22)
	}
	cheapPrices := func(params string, mod func(*core.Obs)) []int64 {
		s := mustNew(t, params)
		o := contested()
		setup(o)
		if mod != nil {
			mod(o)
		}
		acts, _ := s.Act(o)
		var out []int64
		for _, a := range kinds(acts, core.Sign) {
			if a.Supplier == 1 {
				out = append(out, a.Price)
			}
		}
		if len(out) == 0 {
			t.Fatalf("%s: no contract at the cheap drill: %+v", params, acts)
		}
		return out
	}
	// Next drill with room is mid at 22: 18 + 2 = 20 < 22, the busy premium is kept, as without the flag.
	for _, p := range cheapPrices(val, nil) {
		if p != 20 {
			t.Fatalf("busy premium below the alternative must be kept: %d", p)
		}
	}
	// A drill at 19 with room (small enough to leave the clearing drill at 22): 20 would cost more than it, so no
	// premium at the cheap drill.
	near := func(o *core.Obs) {
		o.Suppliers = append(o.Suppliers, core.Supplier{ID: 4, Name: "near", Price: 19, Capacity: 90, Queued: -1})
	}
	for _, p := range cheapPrices(val, near) {
		if p != 18 {
			t.Fatalf("a drill at 19 has room: the cheap contract goes at the listed 18, got %d", p)
		}
	}
	for _, p := range cheapPrices(pre, near) {
		if p != 20 {
			t.Fatalf("without the flag the busy premium stays: %d", p)
		}
	}
	// No other drill shows room: the alternative is no supply, the premium stays.
	full := func(o *core.Obs) {
		o.Suppliers[1].Used, o.Suppliers[2].Used = o.Suppliers[1].Capacity, o.Suppliers[2].Capacity
		near(o)
		o.Suppliers[3].Used = o.Suppliers[3].Capacity
	}
	for _, p := range cheapPrices(val, full) {
		if p != 20 {
			t.Fatalf("no other drill has room: the busy premium stays, got %d", p)
		}
	}
}

// PremValueEvidence: when another drill has room, the flat premium is dropped and only the learned one (evidence of a
// crowd: a miss there) is paid, still under the value cap.
func TestPremValueEvidence(t *testing.T) {
	const ev = `{"offerPremium":1,"busyPremium":2,"maxPremium":6,"premValue":true,"premValueEvidence":true}`
	run := func(bump int64, othersFull bool) []int64 {
		s := mustNew(t, ev)
		o := contested()
		o.Suppliers[0].Capacity, o.Suppliers[0].Used = 200, 130
		if othersFull {
			o.Suppliers[1].Used, o.Suppliers[2].Used = o.Suppliers[1].Capacity, o.Suppliers[2].Capacity
		}
		s.sx.init()
		if bump > 0 {
			s.sx.bump[1], s.sx.bumpTick[1] = bump, o.Tick
		}
		acts, _ := s.Act(o)
		var out []int64
		for _, a := range kinds(acts, core.Sign) {
			if a.Supplier == 1 {
				out = append(out, a.Price)
			}
		}
		if len(out) == 0 {
			t.Fatalf("bump %d full %v: no contract at the cheap drill: %+v", bump, othersFull, acts)
		}
		return out
	}
	for _, p := range run(0, false) {
		if p != 18 {
			t.Fatalf("no evidence, mid has room: listed 18, got %d", p)
		}
	}
	for _, p := range run(2, false) {
		if p != 20 {
			t.Fatalf("learned +2, mid 22 has room: 20, got %d", p)
		}
	}
	for _, p := range run(5, false) {
		if p != 21 {
			t.Fatalf("learned +5 capped below mid's 22: 21, got %d", p)
		}
	}
	for _, p := range run(0, true) {
		if p != 20 {
			t.Fatalf("no other drill has room: the busy premium stays, got %d", p)
		}
	}
}
