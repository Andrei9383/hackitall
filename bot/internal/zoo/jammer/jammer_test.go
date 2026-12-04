package jammer

import (
	"testing"

	"hackitall/bot/internal/core"
	"hackitall/bot/internal/zoo/zootest"
)

func newBot(t *testing.T, params string) core.Strategy {
	t.Helper()
	s, err := core.New("jammer", []byte(params), 1)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := core.New("jammer", []byte(`{"nope":1}`), 1); err == nil {
		t.Fatal("unknown param accepted")
	}
	return s
}

func bids(acts []core.Action) []core.Action {
	var out []core.Action
	for _, a := range acts {
		if a.Kind == core.Bid {
			out = append(out, a)
		}
	}
	return out
}

// Early in the round it waits for deadline − (500 + 100..300) ms (woken by timers, its own or the
// brain's); then it jumps 3..12 % above the high bid.
func TestJumpsLate(t *testing.T) {
	s := newBot(t, "")
	o := zootest.Auction(5000)
	end := o.Open[0].EndsAtMs
	for i := 0; i < 10; i++ {
		acts, wake := s.Act(o)
		if b := bids(acts); len(b) > 0 {
			if left := end - o.NowMs; left < 600 || left > 800 {
				t.Fatalf("jumped %d ms before the deadline, want 600..800", left)
			}
			a := zootest.RequireBid(t, o, acts)
			if a.Amount < 103 || a.Amount > 112 || a.Tag != tag {
				t.Fatalf("jump %+v, want 103..112 tagged %q", a, tag)
			}
			return
		}
		if wake <= o.NowMs || wake >= end {
			t.Fatalf("no bid and wake %d (now %d, end %d)", wake, o.NowMs, end)
		}
		o = zootest.Auction(5000)
		o.NowMs = wake
	}
	t.Fatal("never jumped")
}

// Outbid after its jump, it jumps once more when the cooldown allows, then stops; never while leading.
func TestRebidOnce(t *testing.T) {
	s := newBot(t, `{"gapMin":1000,"gapMax":1000}`)
	o := zootest.Auction(1400)
	zootest.RequireBid(t, o, mustAct(s, o))
	o = zootest.Auction(1400)
	o.NowMs += 100
	o.Open[0].HighBid, o.Open[0].Leader = 110, "me"
	if b := bids(mustAct(s, o)); len(b) != 0 {
		t.Fatalf("bid while leading: %+v", b)
	}
	o = zootest.Auction(1400)
	o.NowMs += 600
	o.Open[0].HighBid = 200
	a := zootest.RequireBid(t, o, mustAct(s, o))
	if a.Amount < 206 || a.Amount > 224 {
		t.Fatalf("second jump %d, want 206..224", a.Amount)
	}
	o = zootest.Auction(1400)
	o.NowMs += 1200
	o.Open[0].HighBid = 300
	if b := bids(mustAct(s, o)); len(b) != 0 {
		t.Fatalf("third jump: %+v", b)
	}
}

// Never above its cap: with a high bid at the cap it does not bid at all.
func TestCap(t *testing.T) {
	s := newBot(t, "")
	o := zootest.Auction(590)
	o.Open[0].HighBid = 60_000 // above maxShare (50 %) of the starting cash
	if b := bids(mustAct(s, o)); len(b) != 0 {
		t.Fatalf("bid above its cap: %+v", b)
	}
}

// In PLAYING it is the brain.
func TestPlays(t *testing.T) {
	o := zootest.Playing(true)
	acts, _ := newBot(t, `{"base":""}`).Act(o)
	zootest.RequirePlay(t, o, acts)
}

func mustAct(s core.Strategy, o *core.Obs) []core.Action {
	acts, _ := s.Act(o)
	return acts
}
