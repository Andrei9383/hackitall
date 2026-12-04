package blitz

import (
	"testing"

	"hackitall/bot/internal/core"
	"hackitall/bot/internal/zoo/zootest"
)

func newBot(t *testing.T) core.Strategy {
	t.Helper()
	s, err := core.New("blitz", nil, 1)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := core.New("blitz", []byte(`{"nope":1}`), 1); err == nil {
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

func price(acts []core.Action) int64 {
	for _, a := range acts {
		if a.Kind == core.SetPrice {
			return a.Price
		}
	}
	return -1
}

// Below cost during the blitz (half the cheapest listed price, 18), then a harvest price above cost that
// climbs while the rating sits at the cap.
func TestBlitzThenHarvest(t *testing.T) {
	s := newBot(t)
	o := zootest.Playing(true)
	acts, _ := s.Act(o)
	zootest.RequirePlay(t, o, acts)
	if p := price(acts); p != 9 {
		t.Fatalf("blitz price %d, want 9", p)
	}
	var last int64
	for tick := int64(3); tick <= 6; tick++ {
		o := zootest.Playing(true)
		o.Tick = tick
		o.Mine[0].Rating, o.Mine[0].Stock = 5, 100
		acts, _ := s.Act(o)
		p := price(acts)
		if p <= 18 || (last > 0 && p <= last) {
			t.Fatalf("tick %d: harvest price %d after %d, want above cost and climbing", tick, p, last)
		}
		last = p
	}
}
