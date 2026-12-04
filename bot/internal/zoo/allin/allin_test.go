package allin

import (
	"testing"

	"hackitall/bot/internal/core"
	"hackitall/bot/internal/zoo/zootest"
)

func newBot(t *testing.T, params string) core.Strategy {
	t.Helper()
	s, err := core.New("allin", []byte(params), 1)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := core.New("allin", []byte(`{"nope":1}`), 1); err == nil {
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

// untilBid calls the bot at the times it asks for (from 8 s before the deadline) until it bids or the
// round ends; it returns the bid and how long before the deadline it came (0 = no bid).
func untilBid(t *testing.T, s core.Strategy, mk func() *core.Obs) (core.Action, int64) {
	t.Helper()
	o := mk()
	end := o.Open[0].EndsAtMs
	o.NowMs = end - 8000
	for i := 0; i < 20; i++ {
		acts, wake := s.Act(o)
		if b := bids(acts); len(b) > 0 {
			zootest.RequireBid(t, o, acts)
			return b[0], end - o.NowMs
		}
		if wake <= o.NowMs || wake >= end {
			return core.Action{}, 0
		}
		o = mk()
		o.NowMs = wake
	}
	return core.Action{}, 0
}

// Store 2 (two zones, the most customers) is a top store: a late first bid of 0.75 × 0.88 of its cash, off
// the 250 ms grid; outbid, it re-bids its cap, 0.88 of its cash.
func TestAllInOnTopStore(t *testing.T) {
	s := newBot(t, "")
	a, lead := untilBid(t, s, func() *core.Obs { return zootest.Auction(8000) })
	if a.Amount != 66_000 || a.Tag != tag {
		t.Fatalf("first bid %+v, want 66,000 tagged %q", a, tag)
	}
	if lead < 900 || lead > 2417 || lead%250 == 0 {
		t.Fatalf("first bid %d ms before the deadline", lead)
	}
	o := zootest.Auction(8000)
	o.NowMs = o.Open[0].EndsAtMs - lead + 600
	o.Open[0].HighBid, o.Open[0].Leader = 70_000, "rival"
	acts, _ := s.Act(o)
	if b := zootest.RequireBid(t, o, acts); b.Amount != 88_000 {
		t.Fatalf("re-bid %+v, want 88,000", b)
	}
}

// A small store while better ones are still to come: no bid.
func TestNoLeftoverEarly(t *testing.T) {
	s := newBot(t, "")
	if a, _ := untilBid(t, s, func() *core.Obs {
		o := zootest.Auction(8000)
		o.Open[0].StoreID, o.Open[0].ID = 4, 4
		return o
	}); a.Kind == core.Bid && a.Amount > 0 {
		t.Fatalf("bid on a leftover with 20 rounds to come: %+v", a)
	}
}

// At the end (only store 2 still to come, two free slots) it takes the small store at the minimum bid.
func TestLeftoverAtTheEnd(t *testing.T) {
	s := newBot(t, "")
	a, _ := untilBid(t, s, func() *core.Obs {
		o := zootest.Auction(8000)
		o.Stores = o.Stores[:4]
		o.Open[0].StoreID, o.Open[0].ID = 4, 4
		return o
	})
	if a.Amount != 101 {
		t.Fatalf("leftover bid %+v, want 101 (high bid + 1)", a)
	}
}

// In PLAYING it is the brain.
func TestPlays(t *testing.T) {
	o := zootest.Playing(true)
	acts, _ := newBot(t, `{"base":""}`).Act(o)
	zootest.RequirePlay(t, o, acts)
}
