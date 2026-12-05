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

// The rusher's auction: opens at 0.6 x the 50,000 ceiling on a two-zone store (zootest.Auction).
func TestRusherAuction(t *testing.T) {
	s, _ := core.New("rusher-spice", nil, 1)
	o := zootest.Auction(9000)
	acts, _ := s.Act(o)
	a := zootest.RequireBid(t, o, acts)
	if a.Amount != 30_000 {
		t.Fatalf("opening bid %d, want 30,000", a.Amount)
	}
}
