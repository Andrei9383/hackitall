package bargain

import (
	"testing"

	"hackitall/bot/internal/core"
	"hackitall/bot/internal/zoo/zootest"
)

func newBot(t *testing.T) core.Strategy {
	t.Helper()
	s, err := core.New("bargain", nil, 1)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := core.New("bargain", []byte(`{"nope":1}`), 1); err == nil {
		t.Fatal("unknown param accepted")
	}
	return s
}

func TestBids(t *testing.T) {
	// Many rounds left: waits for the end of the round, then bids cheap.
	s := newBot(t)
	o := zootest.Auction(9000)
	acts, wake := s.Act(o)
	if len(acts) != 0 || wake == 0 {
		t.Fatalf("bid early or no timer: %+v %d", acts, wake)
	}
	o.Why, o.NowMs = core.WhyTimer, wake
	acts, _ = s.Act(o)
	if a := zootest.RequireBid(t, o, acts); a.Amount > 20_000 {
		t.Fatalf("not a bargain: %d", a.Amount)
	}
	// No store and few rounds left: bids at once, and keeps raising.
	s = newBot(t)
	o = zootest.Auction(9000)
	o.Stores = o.Stores[:4]
	o.Open[0].HighBid = 40_000
	acts, _ = s.Act(o)
	zootest.RequireBid(t, o, acts)
}

func TestPlays(t *testing.T) {
	s := newBot(t)
	o := zootest.Playing(true)
	acts, _ := s.Act(o)
	zootest.RequirePlay(t, o, acts)
	zootest.RequireProbe(t, newBot(t))
}
