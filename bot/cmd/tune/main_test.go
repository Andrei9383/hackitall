package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func writeTemp(t *testing.T, body string) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), "space.json")
	if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestShippedSpaceIsValid(t *testing.T) {
	space, err := loadSpace("bot/tune/space-spice.json") // as written from the repo root
	if err != nil {
		t.Fatal(err)
	}
	if len(space) < 10 {
		t.Fatalf("only %d dims", len(space))
	}
	if err := checkSpace(space, readJSONMap("params/default.json")); err != nil {
		t.Fatal(err)
	}
}

func TestSpaceErrorsBeforeTheSearch(t *testing.T) {
	base := readJSONMap("params/default.json")
	cases := map[string]string{
		"unknown field":      `{"dims":[{"name":"alpha","min":0.1,"max":1,"kind":"float"},{"name":"winProbBaseTypo","min":0,"max":1,"kind":"float"}]}`,
		"typo in a dim key":  `{"dims":[{"name":"alpha","mim":0.1,"max":1,"kind":"float"}]}`,
		"float on int field": `{"dims":[{"name":"snipeLeadMs","min":150,"max":800,"kind":"float"}]}`,
		"box spice refuses":  `{"dims":[{"name":"snipeShade","min":0,"max":2,"kind":"float"}]}`,
		"bad kind":           `{"dims":[{"name":"alpha","min":0,"max":1,"kind":"double"}]}`,
		"empty box":          `{"dims":[{"name":"alpha","min":1,"max":1,"kind":"float"}]}`,
		"twice":              `[{"name":"alpha","min":0,"max":1,"kind":"float"},{"name":"alpha","min":0,"max":1,"kind":"float"}]`,
	}
	for name, body := range cases {
		space, err := loadSpace(writeTemp(t, body))
		if err == nil {
			err = checkSpace(space, base)
		}
		if err == nil {
			t.Errorf("%s: accepted", name)
		} else if name == "unknown field" && !strings.Contains(err.Error(), "winProbBaseTypo") {
			t.Errorf("%s: error does not name the field: %v", name, err)
		}
	}
	// A plain list of dims is accepted too.
	space, err := loadSpace(writeTemp(t, `[{"name":"alpha","min":0.1,"max":1.5,"kind":"float"}]`))
	if err != nil || checkSpace(space, base) != nil {
		t.Fatalf("list form: %v", err)
	}
}

func TestFinalsRooms(t *testing.T) {
	rooms, err := builtinRooms("finals")
	if err != nil {
		t.Fatal(err)
	}
	mixes := map[string]bool{} // opponent mixes × 2 presets × 3 game lengths (counted, so a new mix needs no edit here)
	for _, r := range rooms {
		mixes[strings.SplitN(r.Name, "/", 2)[0]] = true
	}
	if len(mixes) < 5 || len(rooms) != len(mixes)*2*3 {
		t.Fatalf("%d rooms, %d mixes", len(rooms), len(mixes))
	}
	train, err := makeEpisodes(rooms, 120, 7, 600, false, 4)
	if err != nil {
		t.Fatal(err)
	}
	test, err := makeEpisodes(rooms, 120, 9, 600, true, 4)
	if err != nil {
		t.Fatal(err)
	}
	trainMaps := map[string]bool{}
	ticks := map[int]int{}
	for _, e := range train {
		trainMaps[e.m.Name] = true
		ticks[e.cfg.PlayingTicks]++
		if len(e.opps)+1 != 20 || len(e.lats) != 20 {
			t.Fatalf("%s: %d houses", e.room.Name, len(e.opps)+1)
		}
		if !e.hide {
			t.Fatalf("%s: game length told", e.room.Name)
		}
		if n := len(e.m.Stores); n != 40 {
			t.Fatalf("%s on %s: %d stores", e.room.Name, e.m.Name, n)
		}
		round, tick := e.cfg.AuctionRoundDurationSeconds, e.cfg.TickIntervalMs
		if strings.Contains(e.room.Name, "/finals/") && (round != 10 || tick != 2000 || e.cfg.AuctionStrategy != "SEQUENTIAL" || e.cfg.AuctionMaxStoresPerTeam != 2) {
			t.Fatalf("%s: finals settings %+v", e.room.Name, e.cfg)
		}
		if strings.Contains(e.room.Name, "/arena/") && (round != 2 || tick != 200) {
			t.Fatalf("%s: arena settings %+v", e.room.Name, e.cfg)
		}
	}
	if len(trainMaps) != 12 {
		t.Errorf("training uses %d maps, want 12 of 16", len(trainMaps))
	}
	if ticks[500] <= ticks[200] || ticks[500] <= ticks[50] {
		t.Errorf("T=500 should weigh most: %v", ticks)
	}
	unseen := 0
	for _, e := range test {
		if e.mapTag == "held-out maps" {
			unseen++
			if trainMaps[e.m.Name] {
				t.Fatalf("held-out map %s was used in training", e.m.Name)
			}
		}
	}
	if unseen < 40 || unseen > 80 {
		t.Errorf("%d of %d held-out episodes on unseen maps", unseen, len(test))
	}
}

func TestHoldoutStrategiesFromLineups(t *testing.T) {
	rooms := withoutStrategies(finalsRooms(), []string{"vanilla-opus-v2"})
	for _, r := range rooms {
		if strings.Contains(r.Lineup, "vanilla-opus-v2") {
			t.Fatalf("%s still has it: %s", r.Name, r.Lineup)
		}
	}
	if len(rooms) != len(finalsRooms()) { // every room keeps other houses
		t.Fatalf("%d rooms", len(rooms))
	}
}

func TestOneFinalsEpisodeAndAB(t *testing.T) {
	rooms := []*Room{{Name: "shark/finals/T50", Lineup: "whale:5+sniper:5+filler:5+vanilla-gemini:4", Preset: "finals",
		Suite: "finals40", Ticks: []int{50}}}
	eps, err := makeEpisodes(rooms, 2, 3, 600, true, 4)
	if err != nil {
		t.Fatal(err)
	}
	ev := &evaluator{workers: 2}
	base := readJSONMap("params/default.json")
	outs, err := ev.run([]json.RawMessage{raw(base), raw(base)}, eps)
	if err != nil {
		t.Fatal(err)
	}
	for i := range eps {
		if outs[0][i] != outs[1][i] {
			t.Fatalf("same parameters, same episode, different outcome: %+v %+v", outs[0][i], outs[1][i])
		}
	}
	rows := abTable(eps, outs[0], outs[1])
	if rows[0].key != "ALL" || rows[0].n != 2 || rows[0].dRatio != 0 {
		t.Fatalf("A/B of identical files: %+v", rows[0])
	}
}

func TestABPairedDelta(t *testing.T) {
	r1, r2 := &Room{Name: "x/finals/T50"}, &Room{Name: "x/arena/T50"}
	eps := []*episode{{room: r1}, {room: r1}, {room: r2}}
	a := []outcome{{ratio: 1, rank: 3}, {ratio: 0.5, rank: 4}, {ratio: 1, rank: 2}}
	b := []outcome{{ratio: 1.2, rank: 2}, {ratio: 0.7, rank: 3}, {ratio: 0.7, rank: 5}}
	got := map[string]abRow{}
	for _, r := range abTable(eps, a, b) {
		got[strings.TrimSpace(r.key)] = r
	}
	near := func(x, y float64) bool { return x-y < 1e-9 && y-x < 1e-9 }
	if r := got["finals"]; r.n != 2 || !near(r.dRatio, 0.2) || !near(r.dRatioCI, 0) || !near(r.dRank, -1) {
		t.Fatalf("finals: %+v", r)
	}
	if r := got["ALL"]; r.n != 3 || !near(r.dRatio, (0.2+0.2-0.3)/3) {
		t.Fatalf("ALL: %+v", r)
	}
}
