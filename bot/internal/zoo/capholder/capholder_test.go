package capholder

import (
	"testing"

	"hackitall/bot/internal/core"
	"hackitall/bot/internal/zoo/zootest"
)

func newBot(t *testing.T) core.Strategy {
	t.Helper()
	s, err := core.New("capholder", nil, 1)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := core.New("capholder", []byte(`{"nope":1}`), 1); err == nil {
		t.Fatal("unknown param accepted")
	}
	return s
}

func TestBids(t *testing.T) {
	o := zootest.Auction(9000)
	acts, _ := newBot(t).Act(o)
	zootest.RequireBid(t, o, acts)
}

func TestPlays(t *testing.T) {
	o := zootest.Playing(true)
	acts, _ := newBot(t).Act(o)
	zootest.RequirePlay(t, o, acts)
	zootest.RequireProbe(t, newBot(t))
}
