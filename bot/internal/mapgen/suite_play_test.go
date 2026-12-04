package mapgen_test

import (
	"fmt"
	"testing"

	_ "hackitall/bot/internal/all"
	"hackitall/bot/internal/core"
	"hackitall/bot/internal/mapgen"
	"hackitall/bot/internal/sim"
)

// Every suite map plays in the simulator with every registered strategy in the room (a short and a long
// game): a strategy that panics or errors on a strange map fails here, not on Sunday.
func TestSuitePlaysEveryStrategy(t *testing.T) {
	names := core.Names()
	for _, e := range mapgen.Suite() {
		m := e.Build(1)
		for _, ticks := range []int{30, 150} {
			if testing.Short() && ticks > 30 {
				continue
			}
			cfg := core.DefaultGameConfig()
			cfg.PlayingTicks = ticks
			var houses []sim.House
			for i := 0; i < 20; i++ {
				n := names[i%len(names)]
				s, err := core.New(n, nil, int64(i))
				if err != nil {
					t.Fatal(err)
				}
				houses = append(houses, sim.House{Name: fmt.Sprintf("%s-%d", n, i), Strategy: s, LatencyMs: 20 + int64(i)*5})
			}
			func() {
				defer func() {
					if r := recover(); r != nil {
						t.Errorf("%s, %d ticks: panic: %v", e.Name, ticks, r)
					}
				}()
				if _, err := sim.Run(m, cfg, houses, sim.Options{Seed: 1}); err != nil {
					t.Errorf("%s, %d ticks: %v", e.Name, ticks, err)
				}
			}()
		}
	}
}
