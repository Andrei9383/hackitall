package monopolist

import (
	"testing"

	"hackitall/bot/internal/core"
	"hackitall/bot/internal/zoo/zootest"
)

func newBot(t *testing.T) core.Strategy {
	t.Helper()
	s, err := core.New("monopolist", nil, 1)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := core.New("monopolist", []byte(`{"nope":1}`), 1); err == nil {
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

// Store 2 has 350 customers per known store against ~45 on average: a value bid at the end of the round.
func TestLonely(t *testing.T) {
	o := zootest.Auction(500)
	if l := Lonely(o, 2); l != 350 {
		t.Fatalf("Lonely(store 2) = %v, want 200 + 150", l)
	}
	acts, _ := newBot(t).Act(o)
	if a := zootest.RequireBid(t, o, acts); a.Amount < 1000 {
		t.Fatalf("lonely store: value bid expected, got %d", a.Amount)
	}
	acts, _ = newBot(t).Act(zootest.Auction(9000))
	noBid(t, acts)
}
