package sniper

import (
	"testing"

	"hackitall/bot/internal/core"
	"hackitall/bot/internal/zoo/zootest"
)

func newBot(t *testing.T) core.Strategy {
	t.Helper()
	s, err := core.New("sniper", nil, 1)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := core.New("sniper", []byte(`{"nope":1}`), 1); err == nil {
		t.Fatal("unknown param accepted")
	}
	return s
}

func TestBids(t *testing.T) {
	s := newBot(t)
	o := zootest.Auction(9000)
	acts, wake := s.Act(o)
	if len(acts) != 0 || wake == 0 {
		t.Fatalf("bid early or no timer: %+v %d", acts, wake)
	}
	o.Why, o.NowMs = core.WhyTimer, wake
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
