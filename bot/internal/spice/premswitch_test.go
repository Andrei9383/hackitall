package spice

import (
	"testing"

	"hackitall/bot/internal/core"
)

// Card #101: the switch is on by default; off a flagged map the premiums are #95's (no flat premium, learned at most
// +2), on one the pre-#95 premiums apply.
func TestPremSwitchDefaults(t *testing.T) {
	p := DefaultParams()
	if !p.PremSwitch {
		t.Fatalf("premSwitch must be on by default: %+v", p)
	}
	if p.OfferPremium != 0 || p.BusyPremium != 0 || p.MaxPremium != 2 {
		t.Fatalf("off a flagged map the premiums are #95's (0, 0, 2): %d %d %d", p.OfferPremium, p.BusyPremium,
			p.MaxPremium)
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
	s := mustNew(t, `{"premSwitch":false}`)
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
	// With the flag (the default) the first supply call decides it.
	f := mustNew(t, "")
	o = starvedWorld()
	o.Tick = 0
	f.Act(o)
	if !f.sx.swDone || !f.sx.swOn {
		t.Fatalf("premSwitch not decided at the first supply call: done=%v on=%v", f.sx.swDone, f.sx.swOn)
	}
}
