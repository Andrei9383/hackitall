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
		// card #143
		"trialfield-scrim-t24":        {2000, 10, "trial-t24", 0, 0, 1, 0},
		"trialfield-scrim-t26":        {2000, 10, "trial-t26", 0, 0, 0, 0},
		"trialfield-sunday-v2":        {2000, 10, "trial,triallike,finals40,trial-scrim", 0, 0, 0, 0},
		"trialfield-sunday-v2-sniper": {2000, 10, "trial,triallike,finals40,trial-scrim", 0, 0, 0, 0},
		"trialfield-sunday-v2-scrim":  {2000, 10, "trial-scrim", 0, 0, 0, 0},
		// card #152
		"trialfield-s40-g12":          {2000, 10, "trial-s40", 0, 0, 0, 0},
		"trialfield-s40-g12-weak":     {2000, 10, "trial-s40", 0, 0, 0, 0},
		"trialfield-s40-g12-alive":    {2000, 10, "trial-s40", 0, 0, 0, 0},
		"trialfield-s40-g7":           {2000, 10, "trial-s40", 0, 0, 0, 0},
		"trialfield-s40-g7-weak":      {2000, 10, "trial-s40", 0, 0, 0, 0},
		"trialfield-pb13":             {2000, 10, "trial-pb13", 0, 0, 0, 0},
		"trialfield-pb13-weak":        {2000, 10, "trial-pb13", 0, 0, 0, 0},
		"trialfield-pb20":             {2000, 10, "trial-pb20", 0, 0, 0, 0},
		"trialfield-pb20-weak":        {2000, 10, "trial-pb20", 0, 0, 0, 0},
		"trialfield-pb20-stress":      {2000, 10, "trial-pb20", 0, 0, 0, 0},
		"trialfield-pb20-stress-weak": {2000, 10, "trial-pb20", 0, 0, 0, 0},
		"trialfield-pb17":             {2000, 10, "trial-pb17", 0, 0, 3, 0},
		"trialfield-pb17-weak":        {2000, 10, "trial-pb17", 0, 0, 2, 0},
	}
	size := map[string]int{"trialfield-scrim-t24": 11, "trialfield-scrim-t26": 12} // + us = the real 12 / 13 houses
	for _, n := range []string{"trialfield-pb20", "trialfield-pb20-weak", "trialfield-pb20-stress", "trialfield-pb20-stress-weak", "trialfield-pb17", "trialfield-pb17-weak"} {
		size[n] = 18 // card #160: games 17 and 20 had 19 houses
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
		want := 19
		if n, ok := size[r.Name]; ok {
			want = n
		}
		if r.FieldSize() != want {
			t.Errorf("%s: field of %d houses, want %d (+ us): %s", r.Name, r.FieldSize(), want, r.Lineup())
		}
		if (r.Set == "scrim") != (strings.Contains(r.Name, "scrim") || strings.Contains(r.Name, "-v2")) {
			t.Errorf("%s: set %q", r.Name, r.Set)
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
		if (r.Set == "s40") != (strings.Contains(r.Name, "-s40-") || strings.Contains(r.Name, "-pb1") || strings.Contains(r.Name, "-pb20")) {
			t.Errorf("%s: set %q", r.Name, r.Set)
		}
		if r.Set == "s40" {
			if r.Preset != "" {
				t.Errorf("%s: preset %q", r.Name, r.Preset)
			}
			continue
		}
		if r.Set == "scrim" {
			if strings.HasPrefix(r.Name, "trialfield-sunday") && (r.Preset != "finals" || count["ra7van-scrim"] != 1 ||
				count["trial-regular-s2"] != 1 || count["trial-ph-bench-r"]+count["trial-ph-sniper-r"] != 1) {
				t.Errorf("%s: preset %q, field %s", r.Name, r.Preset, r.Lineup())
			}
			if !strings.HasPrefix(r.Name, "trialfield-sunday") && r.Preset != "" {
				t.Errorf("%s: preset %q", r.Name, r.Preset)
			}
			continue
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

// Card #152: the Sunday40 rooms are the real game's 20 seats minus the one us takes.
func TestS40Rooms(t *testing.T) {
	seat := map[string]struct{ game, real string }{
		"trialfield-s40-g12": {"g12", "Diana 2"}, "trialfield-s40-g12-weak": {"g12", "Echipa 14"},
		"trialfield-s40-g12-alive": {"g12-alive", "Diana 2"},
		"trialfield-pb13":          {"pb13", "Diana 1"}, "trialfield-pb13-weak": {"pb13", "Bot 7"},
		"trialfield-pb20": {"pb20", "Diana 3"}, "trialfield-pb20-weak": {"pb20", "Echipa 13"},
		"trialfield-pb20-stress": {"pb20s", "Diana 3"}, "trialfield-pb20-stress-weak": {"pb20s", "Echipa 13"},
		"trialfield-pb17": {"pb17", "Diana 2"}, "trialfield-pb17-weak": {"pb17", "Stefan 1"},
		"trialfield-s40-g7": {"g7", "Nutmeg House"}, "trialfield-s40-g7-weak": {"g7", "Stefan 2"},
	}
	for name, w := range seat {
		r, ok := TrialRoomByName(name)
		if !ok {
			t.Fatalf("no room %s", name)
		}
		all := map[string]int{}
		var taken string
		for _, s := range S40Lineup(w.game) {
			all[s.Strategy]++
			if s.Real == w.real {
				taken = s.Strategy
			}
		}
		seats := 20
		if strings.HasPrefix(w.game, "pb2") || w.game == "pb17" {
			seats = 19 // card #160: games 17 and 20 had 19 houses
		}
		if len(S40Lineup(w.game)) != seats || taken == "" {
			t.Fatalf("%s: lineup %v", name, S40Lineup(w.game))
		}
		all[taken]--
		for _, s := range r.Field {
			all[s.Strategy] -= s.Count
		}
		for k, v := range all {
			if v != 0 {
				t.Errorf("%s: %s off by %d: %s", name, k, v, r.Lineup())
			}
		}
		killed := strings.Contains(r.Lineup(), "killed-")
		if killed != (w.game == "g12") {
			t.Errorf("%s: killed seats %v: %s", name, killed, r.Lineup())
		}
		if c := r.Config; c.PlayingTicks != 500 || c.TickIntervalMs != 2000 || c.AuctionRoundDurationSeconds != 10 {
			t.Errorf("%s: %+v", name, c)
		}
	}
}
