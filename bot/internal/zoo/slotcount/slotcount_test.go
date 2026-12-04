package slotcount

import (
	"testing"

	"hackitall/bot/internal/core"
	"hackitall/bot/internal/zoo/zootest"
)

func newBot(t *testing.T) core.Strategy {
	t.Helper()
	s, err := core.New("slotcount", nil, 1)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := core.New("slotcount", []byte(`{"nope":1}`), 1); err == nil {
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

// Spare stores: waits for the end of the round, then only a token bid. Short of stores: bids for value.
func TestCounts(t *testing.T) {
	o := zootest.Auction(9000)
	acts, wake := newBot(t).Act(o)
	noBid(t, acts)
	if wake == 0 || wake >= o.Open[0].EndsAtMs {
		t.Fatalf("no wake before the deadline: %d", wake)
	}
	o = zootest.Auction(500)
	if Forced(o) {
		t.Fatal("20 stores to come for 2 free slots: not forced")
	}
	token := zootest.RequireBid(t, o, mustAct(t, o))
	if token.Amount != o.Open[0].HighBid+1 {
		t.Fatalf("spare stores: token bid expected, got %d", token.Amount)
	}
	o = zootest.Auction(500)
	o.Stores = o.Stores[:4] // the last rounds: stores 2,3,4 left
	o.Teams = append(o.Teams, core.Team{Name: "c", Balance: 100_000}, core.Team{Name: "d", Balance: 100_000})
	if !Forced(o) {
		t.Fatal("2 stores after this one for 6 free slots: forced")
	}
	if a := zootest.RequireBid(t, o, mustAct(t, o)); a.Amount <= token.Amount {
		t.Fatalf("forced: value bid expected, got %d", a.Amount)
	}
}

func mustAct(t *testing.T, o *core.Obs) []core.Action {
	acts, _ := newBot(t).Act(o)
	return acts
}
