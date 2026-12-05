package gta67

// Card #97, claim E2: gta67's opponent profiler (learn.go label) never classifies spice as "shark". "shark" is
// the only label gta67 acts on: the auction counts the sharks among the other teams (auction.go, maxBidFloat:
// sharks -> storeFactor), so a spice labelled shark would change what gta67 bids.
//
// Real sim games: spice x1 + gta67 x2 + gta67-v2 x1 + the gauntlet fillers (20 houses), latency 20-120 ms,
// skew +-10, jitter 10, map visible, game length hidden. Each gta67 house is wrapped: after every Act in the
// AUCTION phase it records s.prof.label(team, maxStores) for every other team, exactly as the auction asks it.
//
// The always-on test plays 2 games (one finals40, one likely map). The full measurement (16+ games on each
// suite) runs only with SPICE_E2=1:
//
//	SPICE_E2=1 E2_GAMES=16 go test ./internal/zoo/gta67 -run TestProfile97 -v -timeout 30m

import (
	"encoding/json"
	"fmt"
	"math/rand"
	"os"
	"sort"
	"strconv"
	"strings"
	"sync"
	"testing"

	"hackitall/bot/internal/core"
	_ "hackitall/bot/internal/mapgen"
	"hackitall/bot/internal/sim"
	_ "hackitall/bot/internal/spice"
	_ "hackitall/bot/internal/zoo/creeper"
	_ "hackitall/bot/internal/zoo/sniper"
	_ "hackitall/bot/internal/zoo/vanilla-gemini"
	_ "hackitall/bot/internal/zoo/vanilla-gemini-v2"
	_ "hackitall/bot/internal/zoo/vanilla-opus"
	_ "hackitall/bot/internal/zoo/vanilla-opus-v2"
	"hackitall/bot/maps"
)

// labelRec wraps one gta67 house and records the profiler's labels during the auction.
type labelRec struct {
	s *Strategy
	// calls: every auction Act; per team, how many calls gave each label
	calls map[string]map[string]int
	// sharksMax: most other teams labelled shark at one call
	sharksMax int
	// last: each team's label at the last auction call
	last map[string]string
	// firstShark: team -> how many rounds had closed when it was first labelled shark (-1 = never)
	firstShark map[string]int
}

func (w *labelRec) Name() string { return w.s.Name() }

func (w *labelRec) Report() map[string]float64 { return w.s.Report() }

func (w *labelRec) Act(o *core.Obs) ([]core.Action, int64) {
	acts, wake := w.s.Act(o)
	if o.Phase != core.Auction {
		return acts, wake
	}
	capStores := o.Set.MaxStores
	if capStores <= 0 {
		capStores = 1
	}
	sharks := 0
	for _, t := range o.Teams {
		if t.Name == o.Me {
			continue
		}
		l := w.s.prof.label(t.Name, capStores)
		if w.calls[t.Name] == nil {
			w.calls[t.Name] = map[string]int{}
		}
		w.calls[t.Name][l]++
		w.last[t.Name] = l
		if l == "shark" {
			sharks++
			if _, ok := w.firstShark[t.Name]; !ok {
				w.firstShark[t.Name] = len(w.s.prof.closed)
			}
		}
	}
	if sharks > w.sharksMax {
		w.sharksMax = sharks
	}
	return acts, wake
}

var lineup97 = []struct {
	name  string
	count int
}{
	{"spice", 1}, {"gta67", 2}, {"gta67-v2", 1}, {"vanilla-gemini-v2", 5}, {"vanilla-opus-v2", 4},
	{"vanilla-gemini", 3}, {"vanilla-opus", 2}, {"sniper", 1}, {"creeper", 1},
}

// game97 plays one game; it returns the gta67 recorders and spice's house name.
func game97(t *testing.T, m core.MapDef, gseed int64) ([]*labelRec, string) {
	rng := rand.New(rand.NewSource(gseed))
	var hs []sim.House
	var recs []*labelRec
	spiceName := ""
	for _, e := range lineup97 {
		for k := 1; k <= e.count; k++ {
			st, err := core.New(e.name, json.RawMessage(nil), rng.Int63())
			if err != nil {
				t.Fatal(err)
			}
			name := fmt.Sprintf("%s-%d", e.name, k)
			if g, ok := st.(*Strategy); ok {
				r := &labelRec{s: g, calls: map[string]map[string]int{}, last: map[string]string{},
					firstShark: map[string]int{}}
				recs = append(recs, r)
				st = r
			}
			if e.name == "spice" {
				spiceName = name
			}
			hs = append(hs, sim.House{Name: name, Strategy: st, LatencyMs: 20 + rng.Int63n(101),
				ClockSkewMs: rng.Int63n(21) - 10})
		}
	}
	rng.Shuffle(len(hs), func(i, j int) { hs[i], hs[j] = hs[j], hs[i] })
	if len(recs) != 3 {
		t.Fatalf("%d gta67 houses wrapped, want 3", len(recs))
	}
	cfg := core.DefaultGameConfig()
	cfg.PlayingTicks = 20 // the labels are taken during the auction only; the game length is hidden
	if _, err := sim.Run(m, cfg, hs, sim.Options{Seed: gseed, MapVisible: true, HideTicks: true, JitterMs: 10}); err != nil {
		t.Fatal(err)
	}
	return recs, spiceName
}

type tally97 struct {
	mu                         sync.Mutex
	games                      int
	spiceCalls, otherCalls     map[string]int // label -> auction calls (summed over the 3 gta67 houses)
	spiceLast, otherLast       map[string]int // label at the last auction call (per gta67 house x team)
	spiceSharkGames            []string       // games where some gta67 house labelled spice shark at least once
	sharksMax                  []int          // per game: most sharks one gta67 house saw at one call
	gamesWithOtherShark        int
	otherSharkBy               map[string]int // other house strategy -> (gta67 house x game) labelled shark at least once
	spiceSharkFirstClosedRound []int
}

func (ta *tally97) add(tag string, recs []*labelRec, spiceName string) {
	ta.mu.Lock()
	defer ta.mu.Unlock()
	ta.games++
	most, spiceShark, otherShark := 0, false, false
	for _, r := range recs {
		most = max(most, r.sharksMax)
		for team, ls := range r.calls {
			for l, n := range ls {
				if team == spiceName {
					ta.spiceCalls[l] += n
				} else {
					ta.otherCalls[l] += n
				}
			}
			if team == spiceName {
				ta.spiceLast[r.last[team]]++
			} else {
				ta.otherLast[r.last[team]]++
			}
			if first, ok := r.firstShark[team]; ok {
				if team == spiceName {
					spiceShark = true
					ta.spiceSharkFirstClosedRound = append(ta.spiceSharkFirstClosedRound, first)
				} else {
					otherShark = true
					strat := team[:strings.LastIndex(team, "-")]
					ta.otherSharkBy[strat]++
				}
			}
		}
	}
	ta.sharksMax = append(ta.sharksMax, most)
	if spiceShark {
		ta.spiceSharkGames = append(ta.spiceSharkGames, tag)
	}
	if otherShark {
		ta.gamesWithOtherShark++
	}
}

func (ta *tally97) report(t *testing.T, suite string) {
	sort.Ints(ta.sharksMax)
	t.Logf("%s: %d games, 3 gta67 houses each", suite, ta.games)
	t.Logf("  spice, label per auction call: %v", ta.spiceCalls)
	t.Logf("  spice, label at the last auction call (house x game): %v", ta.spiceLast)
	t.Logf("  spice labelled shark at least once: %d games %v (rounds closed at the first time: %v)",
		len(ta.spiceSharkGames), ta.spiceSharkGames, ta.spiceSharkFirstClosedRound)
	t.Logf("  other teams, label per auction call: %v", ta.otherCalls)
	t.Logf("  other teams, label at the last auction call: %v", ta.otherLast)
	t.Logf("  games where gta67 saw at least one other shark: %d/%d; most sharks at one call per game: %v",
		ta.gamesWithOtherShark, ta.games, ta.sharksMax)
	t.Logf("  sharks by strategy (gta67 house x game ever labelled shark): %v", ta.otherSharkBy)
}

func run97(t *testing.T, suite string, games int, seed0 int64) *tally97 {
	t.Helper()
	ms, err := maps.Suite(suite)
	if err != nil || len(ms) == 0 {
		t.Fatalf("suite %s: %d maps, %v", suite, len(ms), err)
	}
	ta := &tally97{spiceCalls: map[string]int{}, otherCalls: map[string]int{}, spiceLast: map[string]int{},
		otherLast: map[string]int{}, otherSharkBy: map[string]int{}}
	workers := 1
	if n, err := strconv.Atoi(os.Getenv("LAB_CPUS")); err == nil && n > 1 {
		workers = n
	} else if os.Getenv("SPICE_E2") != "" {
		workers = 4
	}
	jobs := make(chan int)
	var wg sync.WaitGroup
	for w := 0; w < workers; w++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for g := range jobs {
				e := ms[g%len(ms)]
				gseed := seed0 + int64(g)
				recs, sp := game97(t, e.Build(int64(1+g/len(ms))), gseed)
				ta.add(fmt.Sprintf("%s/%d", e.Name, gseed), recs, sp)
			}
		}()
	}
	for g := 0; g < games; g++ {
		jobs <- g
	}
	close(jobs)
	wg.Wait()
	ta.report(t, suite)
	return ta
}

func check97(t *testing.T, ta *tally97) {
	if ta.spiceCalls["shark"] > 0 || len(ta.spiceSharkGames) > 0 {
		t.Errorf("gta67 labelled spice shark: %d auction calls, games %v", ta.spiceCalls["shark"], ta.spiceSharkGames)
	}
	if ta.spiceCalls["unknown"] == sum97(ta.spiceCalls) {
		t.Errorf("gta67 never profiled spice (all calls unknown): the wrapper or the house names are wrong")
	}
}

func sum97(m map[string]int) int {
	n := 0
	for _, v := range m {
		n += v
	}
	return n
}

// Always on: one finals40 game and one likely game.
func TestProfile97SpiceNotSharkSmall(t *testing.T) {
	if testing.Short() {
		t.Skip("sim games")
	}
	for _, suite := range []string{"finals40", "likely"} {
		check97(t, run97(t, suite, 1, 97300))
	}
}

// SPICE_E2=1: E2_GAMES (default 16) games on each suite, seeds 97300+ (finals40) and 97400+ (likely).
func TestProfile97SpiceNotSharkFull(t *testing.T) {
	if os.Getenv("SPICE_E2") == "" {
		t.Skip("set SPICE_E2=1")
	}
	games := 16
	if n, err := strconv.Atoi(os.Getenv("E2_GAMES")); err == nil && n > 0 {
		games = n
	}
	for i, suite := range []string{"finals40", "likely"} {
		check97(t, run97(t, suite, games, 97300+100*int64(i)))
	}
}
