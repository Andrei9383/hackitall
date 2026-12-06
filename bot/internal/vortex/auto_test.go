package vortex_test

import (
	"bytes"
	"encoding/json"
	"os"
	"testing"

	"hackitall/bot/internal/core"
	"hackitall/bot/internal/mapgen"
	"hackitall/bot/internal/sim"
	"hackitall/bot/internal/vortex"
)

// The embedded spice parameters are bot/params/rc2c-fix30.json, byte for byte.
func TestAutoSpiceParamsMatchFile(t *testing.T) {
	a, err := os.ReadFile("auto_spice.json")
	if err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile("../../params/rc2c-fix30.json")
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(a, b) {
		t.Fatal("bot/internal/vortex/auto_spice.json differs from bot/params/rc2c-fix30.json: copy it again")
	}
}

func TestAutoParams(t *testing.T) {
	for _, ok := range []string{``, `{}`, `{"vortex":{"defaultHorizon":250}}`, `{"spice":{"tightFix":true},"force":"spice"}`,
		`{"vortex":null,"spice":null}`} {
		if _, err := vortex.NewAuto(json.RawMessage(ok), 1); err != nil {
			t.Errorf("%s: %v", ok, err)
		}
	}
	for _, bad := range []string{`{"defaultHorizon":250}`, `{"vortex":{"nope":1}}`, `{"spice":{"nope":1}}`, `{"force":"x"}`} {
		if _, err := vortex.NewAuto(json.RawMessage(bad), 1); err == nil {
			t.Errorf("%s: want an error", bad)
		}
	}
}

// The pick: vortex iff every store's zones are known at the first AUCTION/PLAYING call with stores; never revisited.
func TestAutoDecidesOnce(t *testing.T) {
	stores := func(known ...bool) []core.Store {
		var s []core.Store
		for i, k := range known {
			s = append(s, core.Store{ID: int64(i + 1), Zones: []int64{1}, ZonesKnown: k})
		}
		return s
	}
	cases := []struct {
		obs  []*core.Obs
		want string
	}{
		{[]*core.Obs{nil, {Phase: core.Lobby, Stores: stores(true)}, {Phase: core.Auction}, {Phase: core.Auction, Stores: stores(true, true)},
			{Phase: core.Auction, Stores: stores(true, false)}}, "vortex"},
		{[]*core.Obs{{Phase: core.Auction, Stores: stores(true, false)}, {Phase: core.Auction, Stores: stores(true, true)}}, "spice"},
		{[]*core.Obs{{Phase: core.Playing, Stores: stores(true, true)}}, "vortex"},
	}
	for i, c := range cases {
		a, err := vortex.NewAuto(nil, 1)
		if err != nil {
			t.Fatal(err)
		}
		for j, o := range c.obs {
			a.Act(o)
			if j == 0 && o == nil && a.Picked() != "" {
				t.Fatalf("case %d: decided on a nil obs", i)
			}
		}
		if a.Picked() != c.want {
			t.Errorf("case %d: picked %q, want %q", i, a.Picked(), c.want)
		}
	}
}

// End to end in the simulator: visible map -> vortex, hidden map -> spice; both play a full game with stores.
func TestAutoInSim(t *testing.T) {
	for _, visible := range []bool{true, false} {
		m, cfg := mapgen.Scenario(42)
		cfg.PlayingTicks = 30
		cfg.AuctionRoundDurationSeconds = 2
		cfg.TickIntervalMs = 200
		a, err := vortex.NewAuto(nil, 7)
		if err != nil {
			t.Fatal(err)
		}
		houses := []sim.House{{Name: "auto-1", Strategy: a, LatencyMs: 40}}
		for i := 1; i < 6; i++ {
			b, err := core.New("baseline", nil, int64(100+i))
			if err != nil {
				t.Fatal(err)
			}
			houses = append(houses, sim.House{Name: "base-" + string(rune('a'+i)), Strategy: b, LatencyMs: 50})
		}
		res, err := sim.Run(m, cfg, houses, sim.Options{Seed: 42, MapVisible: visible, HideTicks: true})
		if err != nil {
			t.Fatal(err)
		}
		want := map[bool]string{true: "vortex", false: "spice"}[visible]
		if a.Picked() != want {
			t.Fatalf("map visible %v: picked %q, want %q", visible, a.Picked(), want)
		}
		for _, h := range res.Houses {
			if h.Name == "auto-1" && h.Stores == 0 {
				t.Fatalf("map visible %v: auto ended with no store", visible)
			}
		}
		if a.Report()["auto_vortex"] != map[bool]float64{true: 1, false: 0}[visible] {
			t.Fatalf("report: %v", a.Report())
		}
	}
}
