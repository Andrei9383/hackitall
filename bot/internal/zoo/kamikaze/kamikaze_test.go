package kamikaze

import (
	"testing"

	"hackitall/bot/internal/core"
	"hackitall/bot/internal/zoo/zootest"
)

func newBot(t *testing.T) core.Strategy {
	t.Helper()
	s, err := core.New("kamikaze", nil, 1)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := core.New("kamikaze", []byte(`{"nope":1}`), 1); err == nil {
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

func TestSellsNearlyFree(t *testing.T) {
	s := newBot(t)
	o := zootest.Playing(true)
	acts, _ := s.Act(o)
	sign := zootest.RequirePlay(t, o, acts)
	for _, a := range acts {
		if a.Kind == core.SetPrice && (a.Price < 1 || a.Price > 3) {
			t.Fatalf("price %d, want 1..3", a.Price)
		}
	}
	if sign.Qty < 1 {
		t.Fatalf("no stock: %+v", sign)
	}
	zootest.RequireProbe(t, newBot(t))
}
