package idle

import (
	"testing"

	"hackitall/bot/internal/core"
	"hackitall/bot/internal/zoo/zootest"
)

func TestIdle(t *testing.T) {
	s, err := core.New("idle", nil, 1)
	if err != nil {
		t.Fatal(err)
	}
	o := zootest.Auction(9000)
	acts, _ := s.Act(o)
	for _, a := range acts {
		if a.Kind == core.Bid {
			t.Fatalf("idle raised a bid: %+v", a)
		}
	}
	o = zootest.Auction(9000)
	o.Open[0].HighBid, o.Open[0].Leader = 0, ""
	acts, _ = s.Act(o)
	if a := zootest.RequireBid(t, o, acts); a.Amount != 1 {
		t.Fatalf("idle bid %d, want 1", a.Amount)
	}
	p := zootest.Playing(true)
	acts, _ = s.Act(p)
	for _, a := range acts {
		if a.Kind == core.Sign {
			t.Fatalf("idle signed a contract: %+v", a)
		}
	}
}
