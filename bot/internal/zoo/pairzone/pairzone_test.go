package pairzone

import (
	"testing"

	"hackitall/bot/internal/core"
	"hackitall/bot/internal/zoo/zootest"
)

func newBot(t *testing.T) core.Strategy {
	t.Helper()
	s, err := core.New("pairzone", nil, 1)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := core.New("pairzone", []byte(`{"nope":1}`), 1); err == nil {
		t.Fatal("unknown param accepted")
	}
	return s
}

func TestPlays(t *testing.T) {
	o := zootest.Playing(true)
	acts, _ := newBot(t).Act(o)
	zootest.RequirePlay(t, o, acts)
	zootest.RequireProbe(t, newBot(t))
}

func noBid(t *testing.T, acts []core.Action) {
	t.Helper()
	for _, a := range acts {
		if a.Kind == core.Bid {
			t.Fatalf("unexpected bid %+v", a)
		}
	}
}

// With store 1 (zone 1) won, store 2 (zones 1, 2) is a pair: most of its spendable cash.
func TestPairs(t *testing.T) {
	o := zootest.Auction(500)
	zootest.RequireBid(t, o, mustAct(t, o))
	o = zootest.Auction(500)
	o.Closed[0].Winner = o.Me
	if !SharesZone(o, 2) || SharesZone(o, 4) {
		t.Fatal("store 2 shares zone 1 with store 1; store 4 does not")
	}
	if a := zootest.RequireBid(t, o, mustAct(t, o)); a.Amount < 30_000 {
		t.Fatalf("pair: big bid expected, got %d", a.Amount)
	}
}

func mustAct(t *testing.T, o *core.Obs) []core.Action {
	acts, _ := newBot(t).Act(o)
	return acts
}
