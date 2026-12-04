package pebble

import (
	"testing"

	"hackitall/bot/internal/core"
	"hackitall/bot/internal/zoo/zootest"
)

func newBot(t *testing.T) core.Strategy {
	t.Helper()
	s, err := core.New("pebble", nil, 1)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := core.New("pebble", []byte(`{"nope":1}`), 1); err == nil {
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

// Normal supply plus one 1-unit contract at listed + 5 on each of the three drills, once per tick.
func TestPebbles(t *testing.T) {
	s := newBot(t)
	o := zootest.Playing(true)
	acts, _ := s.Act(o)
	zootest.RequirePlay(t, o, acts)
	listed := map[int64]int64{1: 18, 2: 20, 3: 25}
	n := 0
	for _, a := range acts {
		if a.Kind == core.Sign && a.Tag == "pebble" {
			n++
			if a.Qty != 1 || a.Price != listed[a.Supplier]+5 || a.Dur != 2 {
				t.Fatalf("bad pebble %+v", a)
			}
		}
	}
	if n != 3 {
		t.Fatalf("%d pebbles, want 3: %+v", n, acts)
	}
	again, _ := s.Act(o)
	for _, a := range again {
		if a.Tag == "pebble" {
			t.Fatalf("second pebble in the same tick: %+v", again)
		}
	}
}
