package baiter

import (
	"testing"

	"hackitall/bot/internal/core"
	"hackitall/bot/internal/zoo/zootest"
)

func newBot(t *testing.T) core.Strategy {
	t.Helper()
	s, err := core.New("baiter", nil, 1)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := core.New("baiter", []byte(`{"nope":1}`), 1); err == nil {
		t.Fatal("unknown param accepted")
	}
	return s
}

func TestBids(t *testing.T) {
	s := newBot(t)
	o := zootest.Auction(1000)
	acts, _ := s.Act(o)
	a := zootest.RequireBid(t, o, acts)
	if a.Amount != 30_000 {
		t.Fatalf("bid %d, want the flat 30 %% of the starting cash", a.Amount)
	}
}

// One bait per tick: listed + 7 on the cheapest drill with room, 15 % of its free capacity (at most 80), 2 ticks.
func TestBait(t *testing.T) {
	s := newBot(t)
	o := zootest.Playing(true)
	o.Suppliers[0].Used = 460 // the cheapest drill shows 40 free: 15 % = 6 units
	acts, _ := s.Act(o)
	var baits []core.Action
	priced := false
	for _, a := range acts {
		switch {
		case a.Kind == core.Sign && a.Tag == baitTag:
			baits = append(baits, a)
		case a.Kind == core.SetPrice:
			priced = true
		}
	}
	if !priced {
		t.Fatalf("store left without a price: %+v", acts)
	}
	if len(baits) != 1 {
		t.Fatalf("%d baits, want 1: %+v", len(baits), acts)
	}
	if b := baits[0]; b.Supplier != 1 || b.Price != 25 || b.Qty != 6 || b.Dur != 2 || b.Store != 2 {
		t.Fatalf("bad bait %+v", b)
	}
	again, _ := s.Act(o)
	for _, a := range again {
		if a.Kind == core.Sign {
			t.Fatalf("second bait in the same tick: %+v", again)
		}
	}

	// Next tick the cheapest drill is full (< 10 free): the bait goes to the next cheapest, capped at 80 units.
	o2 := zootest.Playing(true)
	o2.Tick = 1
	o2.Suppliers[0].Used = 495
	acts, _ = s.Act(o2)
	n := 0
	for _, a := range acts {
		if a.Kind == core.Sign {
			n++
			if a.Supplier != 2 || a.Price != 27 || a.Qty != 80 {
				t.Fatalf("bad bait on a full cheapest drill: %+v", a)
			}
		}
	}
	if n != 1 {
		t.Fatalf("%d baits at tick 1, want 1: %+v", n, acts)
	}
}

// No bait it cannot pay with 1,000 credits to spare.
func TestBaitKeepsCash(t *testing.T) {
	s := newBot(t)
	o := zootest.Playing(true)
	o.Balance = 1_500
	for _, a := range func() []core.Action { acts, _ := s.Act(o); return acts }() {
		if a.Kind == core.Sign {
			t.Fatalf("bait signed with %d credits: %+v", o.Balance, a)
		}
	}
}
