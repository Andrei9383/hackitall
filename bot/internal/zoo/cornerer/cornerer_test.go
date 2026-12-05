package cornerer

import (
	"testing"

	"hackitall/bot/internal/core"
	"hackitall/bot/internal/zoo/zootest"
)

func newBot(t *testing.T) core.Strategy {
	t.Helper()
	s, err := core.New("cornerer", nil, 1)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := core.New("cornerer", []byte(`{"nope":1}`), 1); err == nil {
		t.Fatal("unknown param accepted")
	}
	return s
}

func TestBids(t *testing.T) {
	s := newBot(t)
	o := zootest.Auction(1000)
	acts, _ := s.Act(o)
	zootest.RequireBid(t, o, acts)
}

// At tick 0 it buys the whole free capacity of the cheapest drill (500 units) at listed + 2..4, as long a
// contract as 70,000 allows, and nothing it cannot pay.
func TestCorners(t *testing.T) {
	s := newBot(t)
	o := zootest.Playing(true)
	acts, _ := s.Act(o)
	units, cost := 0, int64(0)
	for _, a := range acts {
		if a.Kind != core.Sign || a.Tag != "corner" {
			continue
		}
		if a.Supplier == 1 {
			units += a.Qty
		}
		if a.Price < 20 && a.Supplier == 1 || a.Price > 22 && a.Supplier == 1 || a.Dur < 2 || a.Dur > 5 {
			t.Fatalf("bad corner %+v", a)
		}
		cost += a.Price * int64(a.Qty) * int64(a.Dur)
	}
	if units != 500 {
		t.Fatalf("cornered %d units of the cheapest drill, want 500: %+v", units, acts)
	}
	if cost > o.Balance {
		t.Fatalf("cost %d > balance %d", cost, o.Balance)
	}
	zootest.RequireProbe(t, newBot(t))
}

// priceMult 2 doubles every price the brain sets, against the same bot without it (same seed, same state);
// drills 0 corners nothing. The rumoured "buy everything, sell at double" rival of card #93.
func TestPriceMult(t *testing.T) {
	prices := func(raw string) (map[int64]int64, int) {
		s, err := core.New("cornerer", []byte(raw), 7)
		if err != nil {
			t.Fatal(err)
		}
		o := zootest.Playing(true)
		for i := range o.Mine { // the brain must not see its own scaled price back
			o.Mine[i].Price = 60
		}
		acts, _ := s.Act(o)
		ps, corner := map[int64]int64{}, 0
		for _, a := range acts {
			if a.Kind == core.SetPrice {
				ps[a.Store] = a.Price
			}
			if a.Kind == core.Sign && a.Tag == "corner" {
				corner++
			}
		}
		return ps, corner
	}
	base, _ := prices(`{"drills":0,"premium":3}`)
	x2, corner := prices(`{"drills":0,"premium":3,"priceMult":2}`)
	if len(base) == 0 {
		t.Fatal("brain set no price")
	}
	if corner != 0 {
		t.Fatalf("drills 0 cornered %d contracts", corner)
	}
	for id, p := range base {
		if x2[id] != 2*p {
			t.Fatalf("store %d: price %d with priceMult 2, want 2 x %d", id, x2[id], p)
		}
	}
}
