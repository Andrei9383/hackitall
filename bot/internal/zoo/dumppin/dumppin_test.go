package dumppin

import (
	"testing"

	"hackitall/bot/internal/core"
	"hackitall/bot/internal/zoo/zootest"
)

func TestDumpPrice(t *testing.T) {
	cases := []struct {
		pool, units int
		r           float64
		want        int64
	}{
		{450, 300, 63, 21}, // ceil(63 x (1 - 300/450)) = 21: willing demand = 300, all it has
		{450, 450, 63, 1},  // enough for everyone: 1
		{450, 600, 63, 1},
		{450, 0, 63, 63}, // nothing to sell: the reservation price
		{0, 100, 63, 1},
	}
	for _, c := range cases {
		if got := DumpPrice(c.pool, c.units, c.r); got != c.want {
			t.Errorf("DumpPrice(%d, %d, %.0f) = %d, want %d", c.pool, c.units, c.r, got, c.want)
		}
	}
	// the willing demand at that price fits the units
	if w := core.WillingDemand(300, 1.5, DumpPrice(450, 300, 63), 63); w > 300 {
		t.Fatalf("willing %d > 300 units", w)
	}
}

func TestPinPrice(t *testing.T) {
	if p := PinPrice(40, 1.08, 20, 1.0); p != 37 { // floor(40 / 1.08) = 37
		t.Fatalf("pin %d, want 37", p)
	}
	if p := PinPrice(20, 1.08, 20, 1.0); p != 20 { // 18 is below cost 20
		t.Fatalf("pin %d, want the cost floor 20", p)
	}
	if p := PinPrice(0, 1.08, 20, 1.0); p != 0 {
		t.Fatalf("pin %d for an unknown rival price, want 0", p)
	}
}

// Timing: at T = 500 the dump starts at tick 60 (12 %) once the cash pays for half the dump: store 2 serves
// zone 1 (200 customers) and zone 2 (150), pool 525 units, a shelf of 400: 0.5 x 30 ticks x 400 x 21 (average
// listed price) = 126,000. It lasts 30 ticks (6 %), then the pin.
func TestPhases(t *testing.T) {
	s, err := core.New("delayed-dump-pin", nil, 1)
	if err != nil {
		t.Fatal(err)
	}
	b := s.(*bot)
	o := zootest.Playing(true)
	o.Set.PlayingTicks = 500
	o.Set.MaxContractDur = 50
	for tick := int64(1); tick <= 100; tick++ {
		o.Tick = tick
		o.Balance = 100_000
		if tick >= 62 {
			o.Balance = 130_000
		}
		b.Act(o)
		want := ""
		switch {
		case tick >= 62 && tick < 92:
			want = "dump"
		case tick >= 92:
			want = "pin"
		}
		if got := b.Phase(o); got != want {
			t.Fatalf("tick %d: phase %q, want %q", tick, got, want)
		}
	}
	if c := b.DumpCash(o); c != 126_000 {
		t.Fatalf("dump cash %.0f, want 126,000", c)
	}
	if b.mainZone != 1 { // store 2: zone 1 (400 people) gives more customers than zone 2 (300)
		t.Fatalf("main zone %d, want 1", b.mainZone)
	}
}

// Rival price from revenue: a rival with one store in the main zone, customers 200 (zone 1: 400 people,
// equal ratings with our store), sold willing(36) = round(300 x (1 - 36/63)) = 129 units at 36: +4,644.
func TestInferRivalPrice(t *testing.T) {
	s, _ := core.New("delayed-dump-pin", nil, 1)
	b := s.(*bot)
	o := zootest.Playing(true)
	o.Stores[2].Owner = "" // store 3 unowned: zone 1 = our store 2 + the rival's store 1
	o.Suppliers = []core.Supplier{{ID: 1, Price: 21, Capacity: 500}}
	o.Zones[0].Population = 400
	o.Zones[1].Population = 0
	o.Teams = []core.Team{{Name: "me"}, {Name: "rival", Stores: 1, Revenue: 0}}
	o.Tick = 1
	b.Act(o)
	o.Tick = 2
	o.Teams[1].Revenue = 4_644
	b.Act(o)
	if got := b.rival[1]; got != 36 {
		t.Fatalf("inferred %.1f, want 36", got)
	}
	if q := b.RivalPrice(o); q != 36 {
		t.Fatalf("zone rival price %.1f, want 36", q)
	}
}
