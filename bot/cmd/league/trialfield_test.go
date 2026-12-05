package main

import (
	"bytes"
	"encoding/json"
	"math/rand"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"hackitall/bot/internal/core"
	"hackitall/bot/internal/sim"
	"hackitall/bot/maps"
)

// TestMain: with LEAGUE_TEST_MAIN=1 the test binary is the league command (arguments in LEAGUE_TEST_ARGS, one per
// line), so the tests below can run the whole command line in a subprocess without building it.
func TestMain(m *testing.M) {
	if os.Getenv("LEAGUE_TEST_MAIN") == "1" {
		os.Args = append([]string{"league"}, strings.Split(os.Getenv("LEAGUE_TEST_ARGS"), "\n")...)
		main()
		os.Exit(0)
	}
	os.Exit(m.Run())
}

func runLeague(t *testing.T, args ...string) string {
	t.Helper()
	cmd := exec.Command(os.Args[0], "-test.run=^$")
	cmd.Env = append(os.Environ(), "LEAGUE_TEST_MAIN=1", "LEAGUE_TEST_ARGS="+strings.Join(args, "\n"))
	var out, errb bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &errb
	if err := cmd.Run(); err != nil {
		t.Fatalf("league %v: %v\n%s\n%s", args, err, out.String(), errb.String())
	}
	return out.String()
}

func labMetrics(s string) string {
	var keep []string
	for _, l := range strings.Split(s, "\n") {
		if strings.HasPrefix(l, "LAB_METRIC") {
			keep = append(keep, l)
		}
	}
	return strings.Join(keep, "\n")
}

// --fingerprint plays the same games: the --out lines and the LAB_METRICs are identical with and without it, and
// the fingerprint file has every house of every game.
func TestFingerprintSameGames(t *testing.T) {
	dir := t.TempDir()
	base := []string{"--lineup", "spice:1,vanilla-opus-v2:5", "--games", "2", "--ticks", "60", "--seed", "7", "--workers", "2"}
	a := runLeague(t, append(base, "--out", filepath.Join(dir, "a.jsonl"))...)
	fp := filepath.Join(dir, "fp.json")
	b := runLeague(t, append(base, "--out", filepath.Join(dir, "b.jsonl"), "--fingerprint", fp)...)
	if labMetrics(a) != labMetrics(b) || labMetrics(a) == "" {
		t.Fatalf("LAB_METRICs differ:\n%s\n---\n%s", labMetrics(a), labMetrics(b))
	}
	oa, _ := os.ReadFile(filepath.Join(dir, "a.jsonl"))
	ob, _ := os.ReadFile(filepath.Join(dir, "b.jsonl"))
	if len(oa) == 0 || !bytes.Equal(oa, ob) {
		t.Fatal("--out lines differ with --fingerprint")
	}
	if !strings.Contains(b, "fingerprint: mean per house") || !strings.Contains(b, "top-pop store (pop rank 1) won by:") {
		t.Fatalf("no fingerprint summary:\n%s", b)
	}
	raw, err := os.ReadFile(fp)
	if err != nil {
		t.Fatal(err)
	}
	var f fpFile
	if err := json.Unmarshal(raw, &f); err != nil {
		t.Fatal(err)
	}
	if len(f.Games) != 2 {
		t.Fatalf("%d games in the fingerprint", len(f.Games))
	}
	for _, g := range f.Games {
		if len(g.Houses) != 6 || len(g.Rounds) == 0 || len(g.TopPop["top3"]) != 3 || g.Engine.Ticks != 60 {
			t.Fatalf("game %d: %d houses, %d rounds, top3 %v, ticks %d", g.Game, len(g.Houses), len(g.Rounds), g.TopPop["top3"], g.Engine.Ticks)
		}
		bids, contracts := 0, 0
		for _, h := range g.Houses {
			bids += h.Auction.NBids
			contracts += h.Supply.NContracts
			if h.Outcome.Stores > 0 && (h.Pricing.PriceMed == nil || h.Supply.FillRatio == nil || len(h.Pricing.RealizedPriceBuckets) != 10) {
				t.Fatalf("game %d %s: owns %d stores but no price/fill/buckets", g.Game, h.House, h.Outcome.Stores)
			}
			if len(h.Auction.Wins) != h.Outcome.Stores {
				t.Fatalf("game %d %s: %d wins, %d stores", g.Game, h.House, len(h.Auction.Wins), h.Outcome.Stores)
			}
		}
		nb := 0
		for _, r := range g.Rounds {
			nb += r.NBids
		}
		if bids != nb || bids == 0 || contracts == 0 {
			t.Fatalf("game %d: %d bids by house, %d by round, %d contracts", g.Game, bids, nb, contracts)
		}
	}
}

// The recorder passes every observation and action through: the same game with and without it, at the sim level.
func TestRecorderSameGame(t *testing.T) {
	play := func(wrap bool) *sim.Result {
		rng := rand.New(rand.NewSource(3))
		var hs []sim.House
		for i, name := range []string{"spice", "vanilla-opus-v2", "vanilla-gemini-v3", "vanilla-opus-v2"} {
			s, err := core.New(name, nil, rng.Int63())
			if err != nil {
				t.Fatal(err)
			}
			if wrap {
				s = newRecorder(s)
			}
			hs = append(hs, sim.House{Name: name + "-" + string(rune('a'+i)), Strategy: s, LatencyMs: 20 + rng.Int63n(100)})
		}
		cfg := core.DefaultGameConfig()
		cfg.PlayingTicks = 40
		r, err := sim.Run(maps.Default(), cfg, hs, sim.Options{Seed: 3, JitterMs: 10, BidLog: wrap, Trace: wrap})
		if err != nil {
			t.Fatal(err)
		}
		if wrap {
			recs := make([]*recorder, len(hs))
			for i := range hs {
				recs[i] = hs[i].Strategy.(*recorder)
			}
			g := fingerprintGame(0, 3, "default", maps.Default(), cfg, r, recs)
			if len(g.Houses) != 4 {
				t.Fatalf("%d houses fingerprinted", len(g.Houses))
			}
			r.Trace = nil
			for i := range r.Rounds {
				r.Rounds[i].Log = nil
			}
		}
		return r
	}
	a, b := play(false), play(true)
	if !reflect.DeepEqual(a, b) {
		t.Fatal("the recorder changed the game")
	}
}

// standIn replaces every strategy of a field that is not registered (the trial zoo lands in another card) by one
// that is, keeping the counts: the room's seats and settings are what is tested.
func standIn(field []maps.TrialSeat) ([]maps.TrialSeat, bool) {
	have := map[string]bool{}
	for _, n := range core.Names() {
		have[n] = true
	}
	all := true
	out := make([]maps.TrialSeat, len(field))
	for i, s := range field {
		out[i] = s
		if !have[s.Strategy] {
			out[i].Strategy, all = "vanilla-opus-v2", false
		}
	}
	return out, all
}

// Each trialfield room seats us + 19, with its suites resolvable and the field independent of our seat.
func TestTrialfieldRoomsSeat(t *testing.T) {
	for _, tr := range maps.TrialRooms() {
		for _, sel := range tr.Suites {
			grp, err := maps.Suite(sel)
			if err != nil || len(grp) == 0 {
				t.Fatalf("%s: suite %q: %v (%d maps)", tr.Name, sel, err, len(grp))
			}
		}
		field, _ := standIn(tr.Field)
		us := entry{name: "spice", label: "spice@params/default.json", count: 1}
		h1, l1, err := fieldHouses(us, field, rand.New(rand.NewSource(11)), 20, 120, 10)
		if err != nil {
			t.Fatal(err)
		}
		n := tr.FieldSize() + 1 // 20; the scrim rooms (card #143) 12 / 13
		if len(h1) != n || len(l1) != n || l1[0] != us.label || h1[0].Name != "spice-1" {
			t.Fatalf("%s: %d houses, labels %v", tr.Name, len(h1), l1)
		}
		names := map[string]bool{}
		for _, h := range h1 {
			if names[h.Name] {
				t.Fatalf("%s: house name %s twice", tr.Name, h.Name)
			}
			names[h.Name] = true
		}
		h2, l2, err := fieldHouses(entry{name: "vanilla-opus-v2", label: "vanilla-opus-v2", count: 1}, field, rand.New(rand.NewSource(11)), 20, 120, 10)
		if err != nil {
			t.Fatal(err)
		}
		for i := 1; i < n; i++ {
			if h1[i].Name != h2[i].Name || h1[i].LatencyMs != h2[i].LatencyMs || h1[i].ClockSkewMs != h2[i].ClockSkewMs {
				t.Fatalf("%s seat %d: the field changed with our seat", tr.Name, i)
			}
			if l1[i] != strings.TrimSuffix(l2[i], "~field") {
				t.Fatalf("%s seat %d: labels %q vs %q", tr.Name, i, l1[i], l2[i])
			}
		}
	}
}

// With the trial zoo registered, a trialfield room runs end to end: 20 houses, its settings, the who-beat-us line.
func TestTrialfieldRoomRuns(t *testing.T) {
	tr, _ := maps.TrialRoomByName("trialfield-g2")
	if _, all := standIn(tr.Field); !all {
		t.Skip("the trial zoo strategies are not registered in this tree")
	}
	dir := t.TempDir()
	out := runLeague(t, "--lineup", "spice", "--room", "trialfield-g2", "--games", "1", "--ticks", "30", "--workers", "1",
		"--out", filepath.Join(dir, "g.jsonl"), "--fingerprint", filepath.Join(dir, "fp.json"))
	for _, want := range []string{"room trialfield-g2", "x 1000 ms, auction SEQUENTIAL 5 s rounds, game length told: false, map visible: true",
		"field (19 + us = 20)", "LAB_METRIC net_worth=", "trial-t40a"} {
		if !strings.Contains(out, want) {
			t.Fatalf("no %q in:\n%s", want, out)
		}
	}
	raw, _ := os.ReadFile(filepath.Join(dir, "g.jsonl"))
	var g struct {
		Config core.GameConfig   `json:"config"`
		Houses []sim.HouseResult `json:"houses"`
	}
	if err := json.Unmarshal(raw, &g); err != nil {
		t.Fatal(err)
	}
	if len(g.Houses) != 20 || g.Config.TickIntervalMs != 1000 || g.Config.AuctionRoundDurationSeconds != 5 || g.Config.PlayingTicks != 30 {
		t.Fatalf("%d houses, config %+v", len(g.Houses), g.Config)
	}
}

func TestWhoBeatUs(t *testing.T) {
	games := [][]sim.HouseResult{
		{{Strategy: "us", Rank: 1}, {Strategy: "a", Rank: 2}},
		{{Strategy: "us", Rank: 3}, {Strategy: "a", Rank: 1}, {Strategy: "b", Rank: 2}},
		{{Strategy: "us", Rank: 2}, {Strategy: "b", Rank: 1}, {Strategy: "a", Rank: 3}},
		{{Strategy: "us", Rank: 2}, {Strategy: "a", Rank: 1}, {Strategy: "b", Rank: 3}},
	}
	s := whoBeatUs(games, "us")
	for _, want := range []string{"we won 1 of 4 games (25.0%)", "a 50.0% · b 25.0%", "houses above us per game: a 0.50 · b 0.50"} {
		if !strings.Contains(s, want) {
			t.Fatalf("no %q in %q", want, s)
		}
	}
}
