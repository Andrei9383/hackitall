package main

import (
	"fmt"
	"math"
	"strconv"
	"strings"
	"testing"

	"hackitall/bot/internal/core"
)

// seats counts a lineup's houses; standInLineup swaps the strategies that are not registered in this tree (the trial
// zoo lands in another card) for a registered one, keeping the counts.
func seats(lineup string) (n int, all bool, standIn string) {
	have := map[string]bool{}
	for _, s := range core.Names() {
		have[s] = true
	}
	all = true
	var parts []string
	for _, part := range strings.Split(lineup, "+") {
		name, cnt, _ := strings.Cut(part, ":")
		c, _ := strconv.Atoi(cnt)
		n += c
		if !have[name] {
			name, all = "vanilla-opus-v2", false
		}
		parts = append(parts, fmt.Sprintf("%s:%d", name, c))
	}
	return n, all, strings.Join(parts, "+")
}

// Card #132: --rooms trialfield = the trialfield rooms of league (g2, g2-bench, g3, g3-bench, sunday in three
// suite rooms), 19 opponents, T 500, length hidden, map visible, each room's settings.
func TestTrialfieldRooms(t *testing.T) {
	rooms, err := builtinRooms("trialfield")
	if err != nil {
		t.Fatal(err)
	}
	if len(rooms) != 7 {
		t.Fatalf("%d rooms", len(rooms))
	}
	total := 0.0
	want := map[string][2]int64{} // room -> tick ms, round s
	for _, r := range rooms {
		total += r.Weight
		n, all, standIn := seats(r.Lineup)
		if n != 19 || len(r.Ticks) != 1 || r.Ticks[0] != 500 || !r.HideTicks || !r.Visible || r.Suite == "" {
			t.Fatalf("room %s: %d opponents, ticks %v, hidden %v, visible %v, suite %q", r.Name, n, r.Ticks, r.HideTicks, r.Visible, r.Suite)
		}
		if _, ok := r.Config["playingTicks"]; ok {
			t.Fatalf("room %s: playingTicks in the config would bypass --max-ticks", r.Name)
		}
		switch {
		case strings.HasPrefix(r.Name, "trialfield-sunday-"):
			if r.Preset != "finals" || math.Abs(r.Weight-1.0/3) > 1e-9 {
				t.Fatalf("room %s: preset %q weight %v", r.Name, r.Preset, r.Weight)
			}
			want[r.Name] = [2]int64{2000, 10}
		case strings.HasPrefix(r.Name, "trialfield-g2"):
			want[r.Name] = [2]int64{1000, 5}
		case strings.HasPrefix(r.Name, "trialfield-g3"):
			want[r.Name] = [2]int64{2000, 10}
		default:
			t.Fatalf("unexpected room %s", r.Name)
		}
		if !all {
			r.Lineup = standIn
		}
	}
	if math.Abs(total-5) > 1e-9 {
		t.Fatalf("weights sum to %v, want 5 (equal rooms)", total)
	}
	for _, maxTicks := range []int{600, 300} {
		eps, err := makeEpisodes(rooms, 70, 132, maxTicks, false, 4)
		if err != nil {
			t.Fatal(err)
		}
		per := map[string]int{}
		for i, e := range eps {
			per[e.room.Name]++
			w := want[e.room.Name]
			if n := 1 + len(e.opps); n != 20 || len(e.lats) != 20 || len(e.seeds) != 20 {
				t.Fatalf("episode %d (%s): %d houses", i, e.room.Name, n)
			}
			if e.cfg.PlayingTicks != min(500, maxTicks) || e.cfg.TickIntervalMs != w[0] || int64(e.cfg.AuctionRoundDurationSeconds) != w[1] ||
				e.cfg.AuctionMaxStoresPerTeam != 2 || e.cfg.AuctionStrategy != "SEQUENTIAL" || !e.hide || len(e.m.Stores) == 0 {
				t.Fatalf("episode %d (%s): config %+v hidden %v", i, e.room.Name, e.cfg, e.hide)
			}
			if strings.HasPrefix(e.room.Name, "trialfield-g2") && e.m.Name != "trial-t40a" ||
				strings.HasPrefix(e.room.Name, "trialfield-g3") && e.m.Name != "trial-t40c" {
				t.Fatalf("episode %d (%s) on map %s", i, e.room.Name, e.m.Name)
			}
		}
		if per["trialfield-g2"] != 14 || per["trialfield-sunday-trial"] < 4 || per["trialfield-sunday-trial"] > 5 {
			t.Fatalf("episodes per room %v", per)
		}
	}
}

// Card #143: --rooms trialscrim = the two scrimmage rooms (weight 1) and Sunday v2 (bench / sniper) split per suite
// (four suites, 1/8 each); the trialfield set does not change.
func TestTrialscrimRooms(t *testing.T) {
	rooms, err := builtinRooms("trialscrim")
	if err != nil {
		t.Fatal(err)
	}
	w := map[string]float64{}
	for _, r := range rooms {
		w[r.Name] = r.Weight
	}
	if len(rooms) != 10 || w["trialfield-scrim-t24"] != 1 || w["trialfield-scrim-t26"] != 1 ||
		w["trialfield-sunday-v2@trial-scrim"] != 0.125 || w["trialfield-sunday-v2-sniper@finals40"] != 0.125 {
		t.Fatalf("trialscrim rooms %v", w)
	}
	tf, _ := builtinRooms("trialfield")
	for _, r := range tf {
		if strings.Contains(r.Name, "scrim") || strings.Contains(r.Name, "-v2") {
			t.Fatalf("trialfield set has %s", r.Name)
		}
	}
}
