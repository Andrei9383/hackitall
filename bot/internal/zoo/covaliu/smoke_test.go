package covaliu_test

import (
	"fmt"
	"strings"
	"testing"

	_ "hackitall/bot/internal/all"
	"hackitall/bot/internal/core"
	"hackitall/bot/internal/sim"
	"hackitall/bot/maps"
)

// A whole simulated game (Default map, finals timing, hidden game length) with spice, 6 covaliu houses (all three
// presets) and other zoo bots: no panic, every covaliu house wins a store, its snipes land (accepted bids, no
// refusal as late), it prices and stocks its stores.
func TestSmokeLeagueGame(t *testing.T) {
	cfg := core.DefaultGameConfig()
	cfg.PlayingTicks = 60
	lineup := []string{"spice", "covaliu", "covaliu", "covaliu-agg", "covaliu-agg", "covaliu-cons", "covaliu-cons",
		"vanilla-gemini-v2", "vanilla-gemini-v2", "vanilla-opus-v2", "sniper", "whale"}
	var houses []sim.House
	for i, n := range lineup {
		s, err := core.New(n, nil, int64(i+1))
		if err != nil {
			t.Fatal(err)
		}
		houses = append(houses, sim.House{Name: fmt.Sprintf("%s-%d", n, i+1), Strategy: s, LatencyMs: 20 + int64(i)*8})
	}
	res, err := sim.Run(maps.Default(), cfg, houses, sim.Options{Seed: 75000, HideTicks: true, JitterMs: 10})
	if err != nil {
		t.Fatal(err)
	}
	for _, h := range res.Houses {
		if h.Tel.Panics > 0 {
			t.Errorf("%s panicked %d times", h.Name, h.Tel.Panics)
		}
		if !strings.HasPrefix(h.Strategy, "covaliu") {
			continue
		}
		r := h.Report
		t.Logf("%-16s score %8d rank %2d stores %d paid %6d sold %5d bids %v ok %v late %v probes %v sure %v rtt %.0f safety %.0f",
			h.Name, h.Score, h.Rank, h.Stores, h.Tel.AuctionSpend, h.Tel.Sold, r["bids"], r["bidOK"], r["bidLate"],
			r["probes"], r["sureWins"], r["rttMs"], r["safetyMs"])
		if h.Stores == 0 {
			t.Errorf("%s won no store", h.Name)
		}
		if r["bidOK"] == 0 || r["bidLate"] > 0 {
			t.Errorf("%s: accepted bids %v, late bids %v", h.Name, r["bidOK"], r["bidLate"])
		}
		if h.Tel.Sold == 0 {
			t.Errorf("%s sold nothing", h.Name)
		}
	}
}
