package rusherspice

import (
	"testing"

	"hackitall/bot/internal/core"
	"hackitall/bot/internal/zoo/zootest"
)

func TestRegisteredWithSpiceBrain(t *testing.T) {
	if Defaults().Base != "spice" {
		t.Fatalf("base %q, want spice", Defaults().Base)
	}
	s, err := core.New("rusher-spice", nil, 1)
	if err != nil {
		t.Fatal(err)
	}
	if s.Name() != "rusher-spice" {
		t.Fatalf("name %q", s.Name())
	}
	if _, err := core.New("rusher-spice", []byte(`{"share":0.4,"window":0.3}`), 1); err != nil {
		t.Fatal(err)
	}
	if _, err := core.New("rusher-spice", []byte(`{"nope":1}`), 1); err == nil {
		t.Fatal("unknown field accepted")
	}
}

// The rusher's auction: opens at 0.6 x the ceiling on a two-zone store (zootest.Auction): int(0.58 x 100,000)
// = 57,999 (float), int(0.6 x 57,999) = 34,799.
func TestRusherAuction(t *testing.T) {
	s, _ := core.New("rusher-spice", nil, 1)
	o := zootest.Auction(9000)
	acts, _ := s.Act(o)
	a := zootest.RequireBid(t, o, acts)
	if a.Amount != 34_799 {
		t.Fatalf("opening bid %d, want 34,799", a.Amount)
	}
}
