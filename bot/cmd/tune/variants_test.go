package main

import (
	"fmt"
	"math"
	"os"
	"path/filepath"
	"testing"

	"hackitall/bot/internal/core"
)

func TestPairedTotal(t *testing.T) {
	a := []float64{100, 200, 300, 400}
	b := []float64{110, 210, 310, 410} // +10 every game: +40 / 1000, no spread
	d, ci := pairedTotal(a, b)
	if math.Abs(d-0.04) > 1e-12 || ci > 1e-12 {
		t.Fatalf("constant +10: got %v ± %v", d, ci)
	}
	b = []float64{120, 190, 330, 380} // +20 -10 +30 -20: total +20 / 1000, sd of diffs 23.8
	d, ci = pairedTotal(a, b)
	if math.Abs(d-0.02) > 1e-12 {
		t.Fatalf("total change %v, want 0.02", d)
	}
	want := 3.18 * 23.804761428476166 / 2 * 4 / 1000 // t(3) × se × n / sum a
	if math.Abs(ci-want) > 1e-9 {
		t.Fatalf("half-width %v, want %v", ci, want)
	}
	if d, _ := pairedTotal(nil, nil); !math.IsNaN(d) {
		t.Fatalf("empty: %v", d)
	}
}

func TestParseVariants(t *testing.T) {
	base := readJSONMap("params/default.json")
	dir := t.TempDir()
	p := filepath.Join(dir, "lad.json")
	if err := os.WriteFile(p, []byte(`{"ladderPrice": 1, "rivalCond": 1}`), 0o644); err != nil {
		t.Fatal(err)
	}
	vs, err := parseVariants("base+x="+p, base)
	if err != nil {
		t.Fatal(err)
	}
	if len(vs) != 2 || vs[0].label != "base" || vs[1].label != "x" {
		t.Fatalf("labels: %+v", vs)
	}
	if vs[1].params["ladderPrice"] != 1.0 || vs[0].params["ladderPrice"] == 1.0 || vs[1].params["alpha"] != base["alpha"] {
		t.Fatalf("overlay: base %v, x %v", vs[0].params["ladderPrice"], vs[1].params["ladderPrice"])
	}
	if _, err := parseVariants("base", base); err == nil {
		t.Fatal("one variant accepted")
	}
	if _, err := parseVariants("base+"+filepath.Join(dir, "missing.json"), base); err == nil {
		t.Fatal("a missing file was read as the base")
	}
	bad := filepath.Join(dir, "bad.json")
	if err := os.WriteFile(bad, []byte(`{"ladderPriceTypo": 2}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := parseVariants("base+"+bad, base); err == nil {
		t.Fatal("unknown field accepted")
	}
	if _, err := parseVariants("base+base", base); err == nil {
		t.Fatal("a label twice accepted")
	}
}

// The gauntlet's rooms file loads, names trialfield rooms that exist, and every room makes episodes.
func TestSundayGauntletRooms(t *testing.T) {
	rooms, err := readRooms("bot/tune/gauntlet/sunday.json")
	if err != nil {
		t.Fatal(err)
	}
	if len(rooms) < 20 {
		t.Fatalf("%d rooms", len(rooms))
	}
	tf := 0
	for _, r := range rooms {
		if r.Trialfield != "" {
			tf++
			if r.Lineup == "" || r.Suite == "" || !r.HideTicks || !r.Visible || len(r.Ticks) != 1 || r.Ticks[0] != 500 {
				t.Fatalf("trialfield room %s not filled: %+v", r.Name, r)
			}
		}
	}
	if tf != 7 {
		t.Fatalf("%d trialfield rooms, want 7", tf)
	}
	eps, err := makeEpisodes(withTicks(rooms, 400), 2*len(rooms), 7, 600, true, 0)
	if err != nil {
		t.Fatal(err)
	}
	seen := map[string]int{}
	for _, e := range eps {
		seen[e.room.Name]++
		if e.cfg.PlayingTicks != 400 {
			t.Fatalf("%s: T=%d after --ticks 400", e.room.Name, e.cfg.PlayingTicks)
		}
		if e.room.Name == "s1/t24" && len(e.opps) != 11 {
			t.Fatalf("scrimmage room: %d opponents, want 11", len(e.opps))
		}
	}
	for _, r := range rooms {
		if seen[r.Name] != 2 {
			t.Fatalf("room %s: %d episodes of %d", r.Name, seen[r.Name], 2*len(rooms))
		}
	}
	if _, err := expandTrialfield([]*Room{{Name: "x", Trialfield: "trialfield-nope"}}); err == nil {
		t.Fatal("unknown trialfield accepted")
	}
	if _, err := expandTrialfield([]*Room{{Name: "x", Trialfield: "trialfield-g3", Suite: "finals40"}}); err == nil {
		t.Fatal("trialfield with a suite accepted")
	}
}

// The network flags add skews/jitters without moving anything else of an episode; off = no network at all.
func TestNetworkKeepsEpisodes(t *testing.T) {
	rooms, err := readRooms("bot/tune/gauntlet/sunday.json")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { netJitterMs, netSkewMs = 0, 0 }()
	off, err := makeEpisodes(rooms, 40, 11, 600, true, 0)
	if err != nil {
		t.Fatal(err)
	}
	netJitterMs, netSkewMs = 10, 10
	on, err := makeEpisodes(rooms, 40, 11, 600, true, 0)
	if err != nil {
		t.Fatal(err)
	}
	for k := range off {
		a, b := off[k], on[k]
		if a.skews != nil || a.jits != nil {
			t.Fatalf("episode %d: network without the flags", k)
		}
		if a.seed != b.seed || a.m.Name != b.m.Name || len(a.opps) != len(b.opps) || len(b.skews) != len(b.lats) {
			t.Fatalf("episode %d changed with the network", k)
		}
		for h := range a.seeds {
			if a.seeds[h] != b.seeds[h] || a.lats[h] != b.lats[h] {
				t.Fatalf("episode %d house %d: seeds or latencies moved", k, h)
			}
			if b.room.Diverse == "" && (b.skews[h] < -10 || b.skews[h] > 10) {
				t.Fatalf("episode %d house %d: skew %d", k, h, b.skews[h])
			}
		}
	}
}

func TestWorstGroups(t *testing.T) {
	room := func(n string) *Room { return &Room{Name: n} }
	eps := []*episode{{room: room("a/x")}, {room: room("a/y")}, {room: room("b/x")}, {room: room("c")}, {room: room("d/z")}}
	o := []outcome{{ratio: 1.0}, {ratio: 2.0}, {ratio: 0.5}, {ratio: 3.0}, {ratio: 0.9}}
	// groups a 1.5, b 0.5, c 3.0, d 0.9: 4 groups -> the worst 1: 0.5; 5 groups would take 2.
	if w := worstGroups(eps, o); math.Abs(w-0.5) > 1e-12 {
		t.Fatalf("worst quarter %v, want 0.5", w)
	}
	eps = append(eps, &episode{room: room("e/q")})
	o = append(o, outcome{ratio: 0.7})
	if w := worstGroups(eps, o); math.Abs(w-0.6) > 1e-12 { // 5 groups: worst 2 = (0.5 + 0.7) / 2
		t.Fatalf("worst 2 of 5: %v, want 0.6", w)
	}
	defer func() { groupWeight = 0 }()
	plain := objective(eps, o).Objective
	groupWeight = 0.5
	if g := objective(eps, o).Objective; math.Abs(g-(0.5*plain+0.5*0.6)) > 1e-12 {
		t.Fatalf("group objective %v, plain %v", g, plain)
	}
}

func TestTrimStores(t *testing.T) {
	m := core.MapDef{Name: "m",
		Stores: []core.MapStore{{Name: "a"}, {Name: "b"}, {Name: "c"}, {Name: "d"}, {Name: "e"}, {Name: "f"}},
		Zones: []core.MapZone{{Name: "z1", Population: 10, Stores: []string{"a", "b"}},
			{Name: "z2", Population: 20, Stores: []string{"c"}}, {Name: "z3", Population: 30, Stores: []string{"d", "e", "f"}}}}
	for seed := int64(1); seed <= 20; seed++ {
		got := trimStores(m, 3, seed)
		if len(got.Stores) != 3 || got.Name != "m-s3" {
			t.Fatalf("seed %d: %d stores, name %s", seed, len(got.Stores), got.Name)
		}
		if len(got.Zones) != 3 { // 3 zones, 3 stores: every zone keeps exactly one
			t.Fatalf("seed %d: a zone lost its last store although another could go: %+v", seed, got.Zones)
		}
		have := map[string]bool{}
		for _, s := range got.Stores {
			have[s.Name] = true
		}
		for _, z := range got.Zones {
			for _, s := range z.Stores {
				if !have[s] {
					t.Fatalf("seed %d: zone %s lists dropped store %s", seed, z.Name, s)
				}
			}
		}
		if again := trimStores(m, 3, seed); fmt.Sprint(again) != fmt.Sprint(got) {
			t.Fatalf("seed %d: not deterministic", seed)
		}
	}
	if got := trimStores(m, 1, 5); len(got.Stores) != 1 || len(got.Zones) != 1 {
		t.Fatalf("n=1: %+v", got)
	}
	if got := trimStores(m, 6, 5); got.Name != "m" || len(got.Stores) != 6 {
		t.Fatalf("n=len: map changed: %+v", got)
	}
	if len(m.Stores) != 6 || len(m.Zones[2].Stores) != 3 {
		t.Fatal("trimStores changed its input")
	}
}
