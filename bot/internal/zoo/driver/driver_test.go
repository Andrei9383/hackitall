package driver

import (
	"testing"

	"hackitall/bot/internal/core"
	"hackitall/bot/internal/zoo/zootest"
)

func newBot(t *testing.T) core.Strategy {
	t.Helper()
	s, err := core.New("driver", nil, 1)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := core.New("driver", []byte(`{"nope":1}`), 1); err == nil {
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

// Early in a round it raises the rival leader; late in the first half of the auction it does not buy.
func TestDrives(t *testing.T) {
	o := zootest.Auction(9000)
	a := zootest.RequireBid(t, o, mustAct(t, o))
	if a.Amount != 110 {
		t.Fatalf("drive bid %d, want high bid + 10%% = 110", a.Amount)
	}
	o = zootest.Auction(1500)
	acts, _ := newBot(t).Act(o)
	noBid(t, acts)
	o = zootest.Auction(500)
	o.Stores = o.Stores[:4]
	zootest.RequireBid(t, o, mustAct(t, o))
}

func mustAct(t *testing.T, o *core.Obs) []core.Action {
	acts, _ := newBot(t).Act(o)
	return acts
}
