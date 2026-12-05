package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Card #123: best-response tuning of a zoo strategy and the paired comparison of rooms.

func withStrategy(t *testing.T, name, mode string) {
	t.Helper()
	old, oldMode := tunedStrategy, objectiveMode
	tunedStrategy, objectiveMode = name, mode
	t.Cleanup(func() { tunedStrategy, objectiveMode = old, oldMode })
}

func TestSteerSpacesAreValid(t *testing.T) {
	for _, fam := range []string{"rusher", "covaliu", "gta67-v3"} {
		withStrategy(t, fam, "score")
		space, err := loadSpace("tune/steer/space-" + fam + ".json")
		if err != nil {
			t.Fatal(err)
		}
		base := readJSONMap("tune/steer/base-" + fam + ".json")
		for _, d := range space {
			if _, ok := base[d.Name]; !ok {
				t.Errorf("%s: base file lacks %s (the search would start from the box's middle)", fam, d.Name)
			}
		}
		if err := checkSpace(space, base); err != nil {
			t.Errorf("%s: %v", fam, err)
		}
	}
	// A spice field in a rusher space is refused before the search.
	withStrategy(t, "rusher", "score")
	space, _ := loadSpace(writeTemp(t, `{"dims":[{"name":"alpha","min":0.1,"max":1,"kind":"float"}]}`))
	if err := checkSpace(space, nil); err == nil {
		t.Error("rusher accepted spice's alpha")
	}
}

func TestScoreObjective(t *testing.T) {
	withStrategy(t, "rusher", "score")
	r := summarize([]outcome{{ratio: 0.5, rank: 3, score: 2_000_000}, {ratio: 0.1, rank: 9, score: 1_000_000, dnq: true}})
	if r.Objective != 1.5 {
		t.Fatalf("score objective %v, want 1.5 (mean score in millions)", r.Objective)
	}
	objectiveMode = "ratio"
	if r := summarize([]outcome{{ratio: 1, score: 5}}); r.Objective != 1 {
		t.Fatalf("ratio objective %v", r.Objective)
	}
}

func TestSteerEvalRoomsPair(t *testing.T) {
	files, _ := filepath.Glob(findFile("tune/steer/rooms") + "/eval-*-k*-*.json")
	if len(files) < 6 {
		t.Fatalf("only %d eval room files: run tune/steer/gen_rooms.py", len(files))
	}
	groups := map[string][][]*episode{}
	for _, f := range files {
		rooms, err := readRooms(f)
		if err != nil {
			t.Fatal(err)
		}
		eps, err := makeEpisodes(rooms, 24, 5, 600, true, 4)
		if err != nil {
			t.Fatalf("%s: %v", f, err)
		}
		b := filepath.Base(f)
		key := b[:strings.LastIndex(b, "-")] // eval-<F>-k<k>
		groups[key] = append(groups[key], eps)
	}
	for key, sets := range groups {
		for _, s := range sets[1:] {
			if err := samePairing(sets[0], s); err != nil {
				t.Errorf("%s: %v", key, err)
			}
		}
	}
	// A tuning room is not an eval room: the comparison refuses to pair them.
	a, _ := readRooms("tune/steer/rooms/tune-rusher-decoy.json")
	b, _ := readRooms("tune/steer/rooms/eval-rusher-k1-R0.json")
	ea, _ := makeEpisodes(a, 12, 5, 600, true, 4)
	eb, _ := makeEpisodes(b, 12, 5, 600, true, 4)
	if samePairing(ea, eb) == nil {
		t.Error("paired a tuning room with an eval room")
	}
}

func TestCompareRuns(t *testing.T) {
	withStrategy(t, "spice", "ratio")
	old := watchStrategy
	watchStrategy = "baseline"
	t.Cleanup(func() { watchStrategy = old })
	dir := t.TempDir()
	write := func(name, lineup string) string {
		p := filepath.Join(dir, name+".json")
		body := `{"name":"tiny","lineup":"` + lineup + `","suite":"tiny","ticks":[20]}`
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
		return p
	}
	a, b := write("a", "baseline:1+ref:2"), write("b", "baseline:1+baseline:2")
	if err := runCompare([]string{a, b}, raw(readJSONMap("params/default.json")), 4, 3, 600, 4, 4); err != nil {
		t.Fatal(err)
	}
	c := filepath.Join(dir, "c.json")
	_ = os.WriteFile(c, []byte(`{"name":"tiny","lineup":"baseline:4","suite":"tiny","ticks":[20]}`), 0o644)
	if err := runCompare([]string{a, c}, raw(readJSONMap("params/default.json")), 4, 3, 600, 4, 4); err == nil {
		t.Error("compared rooms with different house counts")
	}
}

func TestCompareFilesGlob(t *testing.T) {
	files, err := compareFiles("tune/steer/rooms/eval-rusher-k1-*.json")
	if err != nil || len(files) < 1 || !strings.HasSuffix(files[0], "eval-rusher-k1-R0.json") {
		t.Fatalf("glob: %v %v", files, err)
	}
	two, err := compareFiles("tune/steer/rooms/eval-rusher-k1-R0.json+tune/steer/rooms/eval-rusher-k4-R0.json")
	if err != nil || len(two) != 2 {
		t.Fatalf("plus list: %v %v", two, err)
	}
	if _, err := compareFiles("tune/steer/rooms/nothing-*.json"); err == nil {
		t.Fatal("empty glob accepted")
	}
}
