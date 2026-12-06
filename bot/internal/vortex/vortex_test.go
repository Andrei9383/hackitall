package vortex_test

import (
	"encoding/json"
	"testing"

	"hackitall/bot/internal/core"
	"hackitall/bot/internal/mapgen"
	"hackitall/bot/internal/sim"
	"hackitall/bot/internal/vortex"
	_ "hackitall/bot/internal/sim/baseline"
)

func TestParseParamsStrict(t *testing.T) {
	if _, err := vortex.ParseParams(nil); err != nil {
		t.Fatalf("nil params: %v", err)
	}
	if _, err := vortex.ParseParams(json.RawMessage(`{"defaultHorizon": 250}`)); err != nil {
		t.Fatalf("valid override: %v", err)
	}
	if _, err := vortex.ParseParams(json.RawMessage(`{"unknownKey": 1}`)); err == nil {
		t.Fatalf("expected error on unknown JSON key")
	}
}

func TestNoPanicOnEmptyObs(t *testing.T) {
	s, err := core.New("vortex", nil, 1)
	if err != nil {
		t.Fatal(err)
	}
	for _, obs := range []*core.Obs{
		nil,
		{Phase: core.Lobby},
		{Phase: core.Auction, Open: []core.Round{{ID: 1, StoreID: 99}}},
		{Phase: core.Playing, Tick: 0},
		{Phase: core.Playing, Tick: 1, Mine: []core.MyStore{{ID: 1, Stock: 10, Rating: 3.0}}},
	} {
		s.Act(obs)
	}
}

func TestDeterministicAndZeroDNQ(t *testing.T) {
	m, cfg := mapgen.Scenario(42)
	cfg.PlayingTicks = 50
	cfg.AuctionRoundDurationSeconds = 2
	cfg.TickIntervalMs = 200

	runOnce := func() int64 {
		houses := make([]sim.House, 0, 8)
		s0, err := core.New("vortex", nil, 1001)
		if err != nil {
			t.Fatal(err)
		}
		houses = append(houses, sim.House{Name: "vortex-1", Strategy: s0, LatencyMs: 40})
		for i := 1; i < 8; i++ {
			b, err := core.New("baseline", nil, int64(2000+i))
			if err != nil {
				t.Fatal(err)
			}
			houses = append(houses, sim.House{Name: "base-" + string(rune('a'+i)), Strategy: b, LatencyMs: 50})
		}
		res, err := sim.Run(m, cfg, houses, sim.Options{Seed: 42, MapVisible: true, HideTicks: true})
		if err != nil {
			t.Fatal(err)
		}
		for _, h := range res.Houses {
			if h.Name == "vortex-1" {
				if h.Stores == 0 {
					t.Fatalf("vortex ended DNQ (0 stores)")
				}
				return h.Score
			}
		}
		t.Fatal("vortex-1 missing from results")
		return 0
	}

	s1 := runOnce()
	s2 := runOnce()
	if s1 != s2 {
		t.Fatalf("non-deterministic: %d vs %d", s1, s2)
	}
}
