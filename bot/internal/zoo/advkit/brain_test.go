package advkit_test

import (
	"testing"

	"hackitall/bot/internal/core"
	"hackitall/bot/internal/zoo/advkit"
	_ "hackitall/bot/internal/zoo/vanilla-opus-v2"
	"hackitall/bot/internal/zoo/zootest"
)

func TestBrain(t *testing.T) {
	if n := advkit.NewBrain(advkit.DefCommon(), 1).Name(); n != "vanilla-opus-v2" {
		t.Fatalf("default brain %q", n)
	}
	c := advkit.DefCommon()
	c.Base = "no-such-strategy"
	if n := advkit.NewBrain(c, 1).Name(); n != "advkit-house" {
		t.Fatalf("fallback brain %q", n)
	}
}

// The simple house bids and plays legally.
func TestHouse(t *testing.T) {
	h := advkit.NewHouse(1, advkit.DefAuction())
	o := zootest.Auction(1000)
	acts, _ := h.Act(o)
	zootest.RequireBid(t, o, acts)
	o = zootest.Playing(true)
	acts, _ = advkit.NewHouse(1, advkit.DefAuction()).Act(o)
	zootest.RequirePlay(t, o, acts)
}

func TestHide(t *testing.T) {
	o := &core.Obs{Contracts: []core.Contract{{ID: 1, Tag: "x"}, {ID: 2}}, Results: []core.Result{{Action: core.Action{Tag: "x"}}}}
	h := advkit.Hide(o, "x")
	if len(h.Contracts) != 1 || h.Contracts[0].ID != 2 || len(h.Results) != 0 || len(o.Contracts) != 2 {
		t.Fatalf("hide: %+v", h)
	}
}
