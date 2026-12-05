package sim

import (
	"reflect"
	"testing"

	"hackitall/bot/internal/core"
)

// Card #105: House.JitterMs equal to Options.JitterMs plays the same game as the global setting alone (the hook
// does not change existing runs), and a per-house jitter does change it.
func TestHouseJitter(t *testing.T) {
	m := loadDefault(t)
	cfg := core.DefaultGameConfig()
	cfg.PlayingTicks = 30
	play := func(perHouse []int64, global int64) *Result {
		hs := baselines(t, 8)
		for i := range hs {
			if perHouse != nil {
				hs[i].JitterMs = perHouse[i]
			}
		}
		r, err := Run(m, cfg, hs, Options{Seed: 3, JitterMs: global, BidLog: true})
		if err != nil {
			t.Fatal(err)
		}
		return r
	}
	global := play(nil, 40)
	same := play([]int64{40, 40, 40, 40, 40, 40, 40, 40}, 40)
	fallback := play([]int64{0, 0, 0, 0, 0, 0, 0, 0}, 40)
	if !reflect.DeepEqual(global, same) || !reflect.DeepEqual(global, fallback) {
		t.Fatal("per-house jitter equal to the global one (or 0) changed the game")
	}
	other := play([]int64{1, 300, 1, 300, 1, 300, 1, 300}, 40)
	if reflect.DeepEqual(global.Rounds, other.Rounds) && reflect.DeepEqual(global.Houses, other.Houses) {
		t.Fatal("per-house jitter had no effect")
	}
}
