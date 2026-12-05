package maps

import (
	"strings"
	"testing"
)

// Card #132: every trialfield room is 19 houses with the settings of its trial game (or the finals preset), T = 500,
// game length hidden, map visible.
func TestTrialRooms(t *testing.T) {
	want := map[string]struct {
		tickMs  int64
		roundS  int
		suites  string
		apex    int
		bench   int
		idle    int
		ladder3 int
	}{
		"trialfield-g2":               {1000, 5, "trial-t40a", 1, 1, 1, 0},
		"trialfield-g2-bench":         {1000, 5, "trial-t40a", 2, 0, 1, 0},
		"trialfield-g3":               {2000, 10, "trial-t40c", 1, 1, 0, 1},
		"trialfield-g3-bench":         {2000, 10, "trial-t40c", 2, 0, 0, 1},
		"trialfield-sunday":           {2000, 10, "trial,finals40,triallike", 1, 1, 0, 0},
		"trialfield-sunday-trial":     {2000, 10, "trial", 1, 1, 0, 0},
		"trialfield-sunday-finals40":  {2000, 10, "finals40", 1, 1, 0, 0},
		"trialfield-sunday-triallike": {2000, 10, "triallike", 1, 1, 0, 0},
	}
	rooms := TrialRooms()
	if len(rooms) != len(want) {
		t.Fatalf("%d rooms, want %d: %v", len(rooms), len(want), TrialRoomNames())
	}
	for _, r := range rooms {
		w, ok := want[r.Name]
		if !ok {
			t.Fatalf("unexpected room %s", r.Name)
		}
		if r.FieldSize() != 19 {
			t.Errorf("%s: field of %d houses, want 19 (+ us = 20): %s", r.Name, r.FieldSize(), r.Lineup())
		}
		c := r.Config
		if c.PlayingTicks != 500 || c.TickIntervalMs != w.tickMs || c.AuctionRoundDurationSeconds != w.roundS ||
			c.AuctionMaxStoresPerTeam != 2 || c.AuctionStrategy != "SEQUENTIAL" || c.StartingBalance != 100_000 {
			t.Errorf("%s: settings %+v", r.Name, c)
		}
		if !r.HideTicks || !r.MapVisible {
			t.Errorf("%s: hide ticks %v, map visible %v", r.Name, r.HideTicks, r.MapVisible)
		}
		if got := strings.Join(r.Suites, ","); got != w.suites {
			t.Errorf("%s: suites %q, want %q", r.Name, got, w.suites)
		}
		count := map[string]int{}
		for _, s := range r.Field {
			count[s.Strategy] += s.Count
		}
		if count["trial-apex"] != w.apex || count["trial-ph-bench"] != w.bench || count["absent"] != w.idle || count["trial-ph-ladder43"] != w.ladder3 {
			t.Errorf("%s: field %s", r.Name, r.Lineup())
		}
		if strings.HasPrefix(r.Name, "trialfield-sunday") && (r.Preset != "finals" || count["vanilla-gemini-v3"] != 3 || count["ra7van-trial"] != 1) {
			t.Errorf("%s: preset %q, field %s", r.Name, r.Preset, r.Lineup())
		}
		if !strings.HasPrefix(r.Name, "trialfield-sunday") && (r.Preset != "" || count["ra7van-trial"] != 6 || count["trial-diana"] != 2) {
			t.Errorf("%s: preset %q, field %s", r.Name, r.Preset, r.Lineup())
		}
		if got, ok := TrialRoomByName(r.Name); !ok || got.Name != r.Name {
			t.Errorf("TrialRoomByName(%s)", r.Name)
		}
	}
	for _, g := range []string{"g2", "g3"} {
		n := 0
		for _, s := range TrialLineup(g) {
			n += s.Count
		}
		if n != 20 {
			t.Errorf("%s lineup: %d seats", g, n)
		}
	}
	if _, ok := TrialRoomByName("trialfield-nope"); ok {
		t.Error("unknown room found")
	}
}
