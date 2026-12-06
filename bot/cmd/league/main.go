// Command league plays many simulated games and reports how each strategy did.
//
//	league --lineup spice:1,baseline:19 --games 500
//	league --lineup spice@params/tuned.json:1,whale:5,filler:5,vanilla-opus:9 --games 2000 --ticks 300 --seed 100
//	league --lineup spice:1,baseline:19 --scenarios --set auctionMaxStoresPerTeam=3 --out games.jsonl
//	league --lineup spice:1,vanilla-opus-v2:9,vanilla-gemini-v2:10 --suite all --games 410 --ticks 300
//	league --lineup spice:1,baseline:19 --suite likely,trap --games 200      (tags and map names: mapgen --suite list)
//	league --lineup spice@params/x.json --room diverse-finals40 --preset finals --map-visible --ticks 500 --games 128
//
// --room diverse-finals40 | diverse-likely (card #105, bot/internal/zoo/kit/diverse): the lineup is only "us";
// every game draws its own Sunday-like field from the game seed: 15-23 distinct houses from a weighted pool of rival
// ports, strong unknowns, LLM one-shots and weak/faulty bots, each with jittered params, and a network class per
// house (latency, jitter, clock skew; --latency, --jitter and --clock-skew are not used). The suite is the room's
// (finals40 or likely) unless --suite is given.
//
// --room trialfield-g2 | trialfield-g2-bench | trialfield-g3 | trialfield-g3-bench | trialfield-sunday |
// trialfield-sunday-trial | trialfield-sunday-finals40 | trialfield-sunday-triallike (card #132, bot/maps/trialrooms.go):
// a fixed field of 19 zoo imitations of the organizers' trial server houses; the lineup is only "us". The room sets
// the maps (g2: trial-t40a, g3: trial-t40c, sunday: the suites trial, finals40 and triallike in turn), the settings
// (the trial game's export, or the finals preset at 500 ticks), game length hidden and map visible. --suite, --ticks
// and --set still override; --preset does not go with these rooms.
//
//	league --lineup spice@params/default.json --room trialfield-g3 --games 64 --fingerprint /tmp/fp.json
//
// --fingerprint out.json (card #132) also records every house's behaviour in every game (auction timing and caps,
// contracts, cancels, prices, fill, the stores won) with the metric names of arena/trial/profile.py, and prints a
// per-label summary: compare with the real trial houses with arena/trial/zoofit.py. The games played are the same.
//
// --suite rotates the games over the named suite maps (game i: map i mod n, variant 1 + i div n) and adds a
// per-map table for "us": where a change helps and where it breaks. Scores of different maps are not
// comparable (penny vs rich), so compare suite runs by rank, win%, vs-best and the per-map table.
//
// Game i uses seed+i for everything random (map/scenario, seating, latencies, strategy seeds): two lineups run
// with the same --seed and --games meet the same games, so their difference is a paired comparison.
// The first entry of the lineup is "us": its numbers are printed as LAB_METRIC lines for the lab leaderboard.
//
// Every --out line carries "replay": the league command that plays that one game again (--only <i>), for the
// worst games of a leak report (arena/report.py).
//
// --tick0-window models the race for tick 0 (sim.Options.Tick0Window, card #104): the first tick comes 50 ms to
// one tick interval after PLAYING starts and a house's tick-0 contracts may miss it; --tick0-fast us|all gives
// the houses of the first entry (or every house) the opening-book driver (sim.House.Tick0Fast). It adds one line
// per entry after the table: the share of its houses that signed at tick 0, and their mean tick-0 signs.
package main

import (
	"bufio"
	"encoding/json"
	"flag"
	"fmt"
	"math"
	"math/rand"
	"os"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"

	_ "hackitall/bot/internal/all"
	"hackitall/bot/internal/core"
	"hackitall/bot/internal/sim"
	"hackitall/bot/internal/zoo/kit/diverse"
	"hackitall/bot/maps"
)

// flagSet reports whether the flag was given on the command line.
func flagSet(name string) bool {
	set := false
	flag.Visit(func(f *flag.Flag) { set = set || f.Name == name })
	return set
}

type entry struct {
	name   string
	label  string // name, or name@file when it has parameters
	params json.RawMessage
	count  int
}

type multi []string

func (m *multi) String() string     { return strings.Join(*m, ",") }
func (m *multi) Set(s string) error { *m = append(*m, s); return nil }

func main() {
	lineup := flag.String("lineup", "baseline:20", "strategy[@params.json][:count],… (or + between entries) — the first entry is \"us\"")
	games := flag.Int("games", 100, "games to play")
	seed := flag.Int64("seed", 1, "seed of the first game")
	mapFile := flag.String("map", "", "map JSON (core.MapDef); default: the organizers' Default map")
	scenarios := flag.Bool("scenarios", false, "a random map and settings per game (needs the map generator)")
	suiteSel := flag.String("suite", "", "play the map suite: all | tags and map names, comma-separated (mapgen --suite list)")
	ticks := flag.Int("ticks", 0, "playingTicks (0 = the scenario's or 50)")
	latency := flag.String("latency", "20-120", "one-way latency per house, ms: min-max (--preset arena: 1-5, the arena's localhost)")
	jitter := flag.Int64("jitter", 10, "every message takes 0..this many ms more than the house's latency (random, in order)")
	trace := flag.Bool("trace", false, "--out lines carry every tick's balances, scores, ratings and stock (use with --only: it is big)")
	gameLines := flag.Int("game-lines", 0, "print a LAB_GAME {json} line (houses, auction, score curves) for each of the first N games: what viz/ draws")
	curvePoints := flag.Int("curve-points", 24, "with --game-lines: points of each house's score curve")
	bidLog := flag.Bool("bid-log", os.Getenv("LEAGUE_BID_LOG") != "", "--out lines list every bid attempt of every auction round (who, amount, ms before the deadline, refusal); default from $LEAGUE_BID_LOG")
	skew := flag.Int64("clock-skew", 10, "each house's estimate of the server clock is off by up to this many ms (uniform ±)")
	mapVisible := flag.Bool("map-visible", false, "every store's zones are known before the auction")
	hideTicks := flag.Bool("hide-ticks", false, "strategies are not told the game length")
	preset := flag.String("preset", "", "arena = the settings of arena/arena.py runs (2 s auction rounds, 200 ms ticks, game length "+
		"not told): use it to compare with real-engine results; finals = what the organizers announced (10 s rounds, 2 s ticks, "+
		"game length not told)")
	workers := flag.Int("workers", 0, "parallel games (default $LAB_CPUS, else all cores)")
	out := flag.String("out", "", "write one JSON line per game to this file")
	only := flag.Int("only", -1, "play only game i of the run (seed+i, its map and seating): replays one game of a report")
	listStrategies := flag.Bool("list-strategies", false, "print every registered strategy name, one per line, and exit")
	roomLineup := flag.Bool("room-lineup", false, "print the field of the trialfield --room as a lineup (a:2+b:1+..., seat order) and exit (card #176)")
	tick0Window := flag.Bool("tick0-window", false, "model the race for tick 0: the first tick comes 50 ms..one tick interval after PLAYING "+
		"starts, and tick-0 calls need REST round trips (sim.Options.Tick0Window); default: every house makes tick 0")
	tick0Fast := flag.String("tick0-fast", "", "with --tick0-window, the houses whose driver uses the opening book (signs one round trip "+
		"after the last round closes): us = the first lineup entry's, all = every house; default none (the classic driver)")
	room := flag.String("room", "", "diverse-finals40 | diverse-likely: a Sunday-like field drawn per game; trialfield-g2 | trialfield-g2-bench | "+
		"trialfield-g3 | trialfield-g3-bench | trialfield-sunday[-trial|-finals40|-triallike]: a fixed field of trial-server imitations "+
		"with its maps and settings (the lineup is only us)")
	fingerprint := flag.String("fingerprint", "", "write every house's behaviour statistics per game to this JSON file "+
		"(arena/trial/profile.py's metric names; compare with arena/trial/zoofit.py) and print a per-label summary")
	roomShares := flag.String("room-shares", "", "with --room: the groups' shares of the field, e.g. rival:40+strong:0+llm:40+weak:20 "+
		"(default rival:30+strong:25+llm:30+weak:15)")
	roomParamsFlag := flag.String("room-params", "", "with a trialfield room: strategy=file.json[+strategy=file.json] gives "+
		"every field house of that strategy these params (e.g. trial-ph-bench=params/zoo/bench79.json)")
	roomSwapFlag := flag.String("room-swap", "", "with a trialfield room: strategy=other[@file.json][+...] seats another strategy "+
		"in every field house of that strategy (copycats of our candidate, a field of late waiters, ...)")
	var sets multi
	flag.Var(&sets, "set", "game setting override, repeatable: name=value with the names of POST /admin/game/init")
	flag.Parse()
	if *listStrategies {
		for _, n := range core.Names() {
			fmt.Println(n)
		}
		return
	}
	switch *preset {
	case "":
	case "arena":
		sets = append([]string{"auctionRoundDurationSeconds=2", "tickIntervalMs=200"}, sets...)
		*hideTicks = true
		if !flagSet("latency") {
			*latency = "1-5"
		}
	case "finals":
		sets = append([]string{"auctionRoundDurationSeconds=10", "tickIntervalMs=2000", "auctionStrategy=SEQUENTIAL"}, sets...)
		*hideTicks = true
	default:
		fatal(fmt.Errorf("--preset %q: want arena or finals", *preset))
	}

	switch *tick0Fast {
	case "", "us", "all":
	default:
		fatal(fmt.Errorf("--tick0-fast %q: want us or all", *tick0Fast))
	}
	if *tick0Fast != "" && !*tick0Window {
		fatal(fmt.Errorf("--tick0-fast needs --tick0-window (without it every house makes tick 0 anyway)"))
	}

	entries, err := parseLineup(*lineup)
	if err != nil {
		fatal(err)
	}
	var tf *maps.TrialRoom // a trialfield room: fixed field, maps and settings
	var suiteSels []string // suite selections rotated game by game (game i: selection i mod n)
	if *suiteSel != "" {
		suiteSels = []string{*suiteSel}
	}
	if r, ok := maps.TrialRoomByName(*room); ok && *roomLineup {
		fmt.Println(r.Lineup())
		return
	} else if *roomLineup {
		fatal(fmt.Errorf("--room-lineup needs a trialfield --room, got %q", *room))
	}
	if r, ok := maps.TrialRoomByName(*room); ok {
		tf = &r
		if len(entries) != 1 || entries[0].count != 1 {
			fatal(fmt.Errorf("--room %s: the lineup is only us (one entry, count 1), got %q", *room, *lineup))
		}
		if *preset != "" {
			fatal(fmt.Errorf("--room %s sets its own settings: drop --preset (use --set to change one)", *room))
		}
		for _, s := range tf.Field {
			if _, err := core.New(s.Strategy, nil, 1); err != nil {
				fatal(fmt.Errorf("--room %s: %w", *room, err))
			}
		}
		if *roomParamsFlag != "" {
			if err := parseRoomParams(*roomParamsFlag); err != nil {
				fatal(err)
			}
		}
		if *roomSwapFlag != "" {
			if err := parseRoomSwap(*roomSwapFlag); err != nil {
				fatal(err)
			}
		}
		mvSet := false // card #171: an explicit --map-visible (e.g. =false) overrides the room's setting
		flag.Visit(func(f *flag.Flag) { mvSet = mvSet || f.Name == "map-visible" })
		*hideTicks = tf.HideTicks
		if !mvSet {
			*mapVisible = tf.MapVisible
		}
		if *suiteSel == "" {
			suiteSels = tf.Suites
		}
	} else if *roomParamsFlag != "" {
		fatal(fmt.Errorf("--room-params goes with a trialfield room"))
	} else if *room != "" {
		s, ok := diverse.Suite(*room)
		if !ok {
			fatal(fmt.Errorf("--room %q: want diverse-finals40, diverse-likely or one of %s", *room, strings.Join(maps.TrialRoomNames(), ", ")))
		}
		if len(entries) != 1 || entries[0].count != 1 {
			fatal(fmt.Errorf("--room %s: the lineup is only us (one entry, count 1), got %q", *room, *lineup))
		}
		if _, err := diverse.Active(); err != nil {
			fatal(err)
		}
		if *roomShares != "" {
			if err := diverse.SetShares(*roomShares); err != nil {
				fatal(err)
			}
		}
		if *suiteSel == "" {
			suiteSels = []string{s}
		}
	}
	latMin, latMax, err := parseRange(*latency)
	if err != nil {
		fatal(err)
	}
	if *scenarios && maps.Scenario == nil {
		fatal(fmt.Errorf("--scenarios needs the map generator (bot/internal/mapgen), which is not linked in yet"))
	}
	// suiteGroups are rotated game by game; suite is every map of them, for the per-map table.
	var suiteGroups [][]maps.SuiteEntry
	var suite []maps.SuiteEntry
	if len(suiteSels) > 0 {
		if maps.Suite == nil {
			fatal(fmt.Errorf("--suite needs the map generator (bot/internal/mapgen)"))
		}
		seen := map[string]bool{}
		for _, sel := range suiteSels {
			grp, err := maps.Suite(sel)
			if err != nil {
				fatal(err)
			}
			if len(grp) == 0 {
				fatal(fmt.Errorf("suite %q has no maps", sel))
			}
			suiteGroups = append(suiteGroups, grp)
			for _, e := range grp {
				if !seen[e.Name] {
					seen[e.Name] = true
					suite = append(suite, e)
				}
			}
		}
	}
	baseMap := maps.Default()
	if *mapFile != "" {
		if baseMap, err = maps.Load(*mapFile); err != nil {
			fatal(err)
		}
	}
	n := *workers
	if n <= 0 {
		if v, _ := strconv.Atoi(os.Getenv("LAB_CPUS")); v > 0 {
			n = v
		} else {
			n = runtime.NumCPU()
		}
	}

	type gameOut struct {
		Game   int             `json:"game"`
		Seed   int64           `json:"seed"`
		Map    string          `json:"map"`
		Replay string          `json:"replay"`
		Config core.GameConfig `json:"config"`
		MapDef *core.MapDef    `json:"mapDef,omitempty"` // with --trace: stores, zones and suppliers, to draw the game
		Room   *roomOut        `json:"room,omitempty"`   // --room: the drawn room (house count, our network)
		*sim.Result
		labels []string
		line   []byte
		fp     *fpGame // --fingerprint
	}
	// pickMap: game i plays suite group i mod n, and within it the maps in turn (one group: map i mod len, variant
	// 1 + i div len, as before groups existed).
	pickMap := func(gi int) (maps.SuiteEntry, int64) {
		grp := suiteGroups[gi%len(suiteGroups)]
		k := gi / len(suiteGroups)
		return grp[k%len(grp)], int64(1 + k/len(grp))
	}
	replayBase := replayArgs()
	todo := make([]int, 0, *games)
	for gi := 0; gi < *games; gi++ {
		todo = append(todo, gi)
	}
	if *only >= 0 {
		todo = []int{*only}
		*games = *only + 1
	}
	results := make([]*gameOut, *games)
	var firstErr error
	var mu sync.Mutex
	jobs := make(chan int)
	var wg sync.WaitGroup
	start := time.Now()
	for w := 0; w < n; w++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for gi := range jobs {
				gseed := *seed + int64(gi)
				rng := rand.New(rand.NewSource(gseed))
				m, cfg := baseMap, core.DefaultGameConfig()
				if *scenarios {
					m, cfg = maps.Scenario(gseed)
				}
				if tf != nil {
					cfg = tf.Config
				}
				mapName := m.Name
				if len(suiteGroups) > 0 {
					e, variant := pickMap(gi)
					m, mapName = e.Build(variant), e.Name
				}
				if *ticks > 0 {
					cfg.PlayingTicks = *ticks
				}
				if e := applySets(&cfg, sets); e != nil {
					mu.Lock()
					firstErr = e
					mu.Unlock()
					continue
				}
				var houses []sim.House
				var labels []string
				// House names number the copies of a strategy across the whole lineup, so a strategy listed in
				// two entries (us and a rival copy) never gives two houses the same name: a house that sees its
				// own name as the leader of a round believes it leads and never bids.
				named := map[string]int{}
				var ro *roomOut
				if tf != nil {
					var e error
					if houses, labels, e = fieldHouses(entries[0], tf.Field, rng, latMin, latMax, *skew); e != nil {
						mu.Lock()
						firstErr = e
						mu.Unlock()
						continue
					}
				} else if *room != "" {
					dg, e := diverse.Generate(gseed)
					ro = &roomOut{Name: *room, Houses: dg.Houses, UsNetClass: dg.Us.Class, UsLatencyMs: dg.Us.LatencyMs,
						UsJitterMs: dg.Us.JitterMs, UsSkewMs: dg.Us.Skew}
					if e == nil {
						houses, labels, e = diverseHouses(dg, entries[0], rng)
					}
					if e != nil {
						mu.Lock()
						firstErr = e
						mu.Unlock()
						continue
					}
				}
				for ei, en := range entries {
					if *room != "" {
						break
					}
					for k := 0; k < en.count; k++ {
						s, e := core.New(en.name, en.params, rng.Int63())
						if e != nil {
							mu.Lock()
							firstErr = e
							mu.Unlock()
							break
						}
						named[en.name]++
						h := sim.House{Name: fmt.Sprintf("%s-%d", en.name, named[en.name]), Strategy: s,
							LatencyMs: latMin + rng.Int63n(latMax-latMin+1)}
						if *skew > 0 {
							h.ClockSkewMs = rng.Int63n(2**skew+1) - *skew
						}
						h.Tick0Fast = *tick0Fast == "all" || (*tick0Fast == "us" && ei == 0)
						houses = append(houses, h)
						labels = append(labels, en.label)
					}
				}
				if *room != "" { // --tick0-fast in a room (diverse or trialfield): our seat is labelled like the first entry
					for k := range houses {
						houses[k].Tick0Fast = *tick0Fast == "all" || (*tick0Fast == "us" && labels[k] == entries[0].label)
					}
				}
				// --fingerprint: a recorder around every strategy (it passes everything through: the same game).
				fpOn := *fingerprint != ""
				if fpOn {
					for i := range houses {
						houses[i].Strategy = newRecorder(houses[i].Strategy)
					}
				}
				rng.Shuffle(len(houses), func(i, j int) {
					houses[i], houses[j] = houses[j], houses[i]
					labels[i], labels[j] = labels[j], labels[i]
				})
				curves := gi < *gameLines && *curvePoints > 0
				r, e := sim.Run(m, cfg, houses, sim.Options{Seed: gseed, MapVisible: *mapVisible, HideTicks: *hideTicks, JitterMs: *jitter,
					BidLog: *bidLog || fpOn, Trace: *trace || curves || fpOn, Tick0Window: *tick0Window})
				if e != nil {
					mu.Lock()
					firstErr = e
					mu.Unlock()
					continue
				}
				for i := range r.Houses {
					r.Houses[i].Strategy = labels[i]
				}
				g := &gameOut{Game: gi, Seed: gseed, Map: mapName, Config: cfg, Result: r, labels: labels, Room: ro,
					Replay: fmt.Sprintf("%s --seed %d --only %d", replayBase, *seed, gi)}
				if fpOn {
					recs := make([]*recorder, len(houses))
					for i := range houses {
						recs[i], _ = houses[i].Strategy.(*recorder)
					}
					g.fp = fingerprintGame(gi, gseed, mapName, m, cfg, r, recs)
					if !*bidLog { // the --out line stays what it is without --fingerprint
						for i := range r.Rounds {
							r.Rounds[i].Log = nil
						}
					}
					if !*trace && !curves {
						r.Trace = nil
					}
				}
				if gi < *gameLines {
					g.line = gameLine(g.Game, g.Seed, g.Map, g.Replay, r, *curvePoints)
				}
				if *trace {
					g.MapDef = &m
				} else {
					r.Trace = nil
				}
				results[gi] = g
			}
		}()
	}
	for _, gi := range todo {
		jobs <- gi
	}
	close(jobs)
	wg.Wait()
	if firstErr != nil {
		fatal(firstErr)
	}
	if *only >= 0 {
		results = results[*only:]
		*games = 1
	}
	elapsed := time.Since(start)

	if *out != "" {
		f, e := os.Create(*out)
		if e != nil {
			fatal(e)
		}
		w := bufio.NewWriter(f)
		enc := json.NewEncoder(w)
		for _, r := range results {
			if e := enc.Encode(r); e != nil {
				fatal(e)
			}
		}
		w.Flush()
		f.Close()
	}

	// Per strategy: every house of that strategy in every game is one sample.
	type agg struct {
		score, rank, rel, stores, spend, rating []float64
		wins, dnq, n                            int
		perGame                                 []float64 // mean score of the strategy's houses, per game
		t0hit                                   int       // houses that signed at least one contract at tick 0
		t0signs                                 int64
	}
	stats := map[string]*agg{}
	order := []string{}
	for _, en := range entries {
		if stats[en.label] == nil {
			stats[en.label] = &agg{}
			order = append(order, en.label)
		}
	}
	if tf != nil { // the field in seat order
		for _, s := range tf.Field {
			if l := fieldLabel(s.Strategy, entries[0].label); stats[l] == nil {
				stats[l] = &agg{}
				order = append(order, l)
			}
		}
	}
	for _, r := range results {
		for _, h := range r.Houses { // diverse rooms: the field's pool entries, in order of appearance
			if stats[h.Strategy] == nil {
				stats[h.Strategy] = &agg{}
				order = append(order, h.Strategy)
			}
		}
	}
	for _, r := range results {
		sum, cnt := map[string]float64{}, map[string]int{}
		for i, h := range r.Houses {
			a := stats[h.Strategy]
			bestOther := int64(math.MinInt64)
			for j, o := range r.Houses {
				if j != i && o.Class == "" && o.Score > bestOther {
					bestOther = o.Score
				}
			}
			a.n++
			a.score = append(a.score, float64(h.Score))
			a.rank = append(a.rank, float64(h.Rank))
			a.stores = append(a.stores, float64(h.Stores))
			a.spend = append(a.spend, float64(h.Tel.AuctionSpend))
			if h.Stores > 0 {
				a.rating = append(a.rating, h.Tel.FinalRating)
			}
			if bestOther > 0 {
				a.rel = append(a.rel, float64(h.Score)/float64(bestOther))
			}
			if h.Rank == 1 {
				a.wins++
			}
			if h.Class != "" {
				a.dnq++
			}
			if h.Tel.Tick0Signs > 0 {
				a.t0hit++
			}
			a.t0signs += h.Tel.Tick0Signs
			sum[h.Strategy] += float64(h.Score)
			cnt[h.Strategy]++
		}
		for k, v := range sum {
			stats[k].perGame = append(stats[k].perGame, v/float64(cnt[k]))
		}
	}

	fmt.Printf("%d games in %.1fs on %d workers (%.0f games/s)\n", *games, elapsed.Seconds(), n, float64(*games)/elapsed.Seconds())
	if r := results[0]; r != nil {
		net := fmt.Sprintf("latency %s ms + jitter %d, clock skew ±%d ms", *latency, *jitter, *skew)
		if *room != "" && tf == nil {
			net = "network per house (diverse classes)"
		}
		fmt.Printf("settings: %d ticks x %d ms, auction %s %d s rounds, game length told: %v, map visible: %v, %s\n",
			r.Config.PlayingTicks, r.Config.TickIntervalMs, r.Config.AuctionStrategy, r.Config.AuctionRoundDurationSeconds, !*hideTicks, *mapVisible, net)
		switch {
		case tf != nil:
			fmt.Printf("room %s: %s\n  maps: %s (in turn)\n  field (%d + us = %d): %s\n", tf.Name, tf.Desc, strings.Join(suiteSels, " / "),
				tf.FieldSize(), tf.FieldSize()+1, tf.Lineup())
		case *room != "":
			fmt.Printf("room %s: %s\n", *room, diverse.Describe())
		}
		fmt.Println()
	}
	fmt.Printf("%-28s %6s %10s %8s %6s %6s %6s %7s %8s %7s %7s\n", "strategy", "n", "score", "±95%", "rank", "win%", "dnq%", "stores", "auction", "rating", "vs best")
	for _, k := range order {
		a := stats[k]
		m, ci := meanCI(a.perGame)
		fmt.Printf("%-28s %6d %10.0f %8.0f %6.2f %6.1f %6.1f %7.2f %8.0f %7.2f %7.2f\n", k, a.n, m, ci, mean(a.rank),
			100*float64(a.wins)/float64(a.n), 100*float64(a.dnq)/float64(a.n), mean(a.stores), mean(a.spend), mean(a.rating), mean(a.rel))
	}
	if *tick0Window {
		fast := map[string]string{"": "none", "us": order[0], "all": "every house"}[*tick0Fast]
		fmt.Printf("\ntick-0 window (opening-book driver: %s): hit%% = share of the houses that signed a contract at tick 0\n", fast)
		fmt.Printf("%-28s %6s %6s %7s\n", "strategy", "n", "hit%", "signs")
		for _, k := range order {
			a := stats[k]
			fmt.Printf("%-28s %6d %6.1f %7.2f\n", k, a.n, 100*float64(a.t0hit)/float64(max(1, a.n)), float64(a.t0signs)/float64(max(1, a.n)))
		}
	}
	us := stats[order[0]]
	m, ci := meanCI(us.perGame)
	if tf != nil {
		var hs [][]sim.HouseResult
		for _, r := range results {
			if r != nil {
				hs = append(hs, r.Houses)
			}
		}
		fmt.Print(whoBeatUs(hs, order[0]))
	}
	if *fingerprint != "" {
		var fgs []*fpGame
		for _, r := range results {
			if r != nil {
				fgs = append(fgs, r.fp)
			}
		}
		f := &fpFile{Tool: "league --fingerprint", Version: 1, Command: strings.Join(os.Args, " "), Room: *room, Seed: *seed, Games: fgs}
		if err := writeFingerprint(*fingerprint, f); err != nil {
			fatal(err)
		}
		printFingerprintSummary(fgs, order)
		fmt.Printf("fingerprint: %d games written to %s\n", len(fgs), *fingerprint)
	}
	fmt.Println()
	if *gameLines > 0 {
		for _, r := range results {
			if r.line != nil {
				fmt.Printf("LAB_GAME %s\n", r.line)
			}
		}
		fmt.Println()
	}
	fmt.Printf("LAB_METRIC net_worth=%.0f\n", m)
	fmt.Printf("LAB_METRIC net_worth_ci=%.0f\n", ci)
	fmt.Printf("LAB_METRIC rank=%.3f\n", mean(us.rank))
	fmt.Printf("LAB_METRIC win_rate=%.4f\n", float64(us.wins)/float64(us.n))
	fmt.Printf("LAB_METRIC dnq_rate=%.4f\n", float64(us.dnq)/float64(us.n))
	fmt.Printf("LAB_METRIC vs_best=%.4f\n", mean(us.rel))
	fmt.Printf("LAB_METRIC games=%d\n", *games)
	if len(suite) > 0 {
		var rows []row
		for _, r := range results {
			rows = append(rows, usRow(r.Map, r.Houses, order[0]))
		}
		suiteReport(suite, rows)
	}
}

// row is "us" in one game: our mean score, the best other house, the field's mean, our best rank, DNQ.
type row struct {
	mapName                 string
	us, best, field         float64
	rank                    float64
	win, dnq                bool
	stores, rating, auction float64
}

func usRow(mapName string, hs []sim.HouseResult, us string) row {
	r := row{mapName: mapName, rank: math.Inf(1), best: math.Inf(-1)}
	n, nf := 0, 0
	for _, h := range hs {
		if h.Strategy != us {
			r.field += float64(h.Score)
			nf++
			if h.Class == "" && float64(h.Score) > r.best {
				r.best = float64(h.Score)
			}
			continue
		}
		n++
		r.us += float64(h.Score)
		r.rank = math.Min(r.rank, float64(h.Rank))
		r.stores += float64(h.Stores)
		r.rating += h.Tel.FinalRating
		r.auction += float64(h.Tel.AuctionSpend)
		if h.Rank == 1 {
			r.win = true
		}
		if h.Class != "" {
			r.dnq = true
		}
	}
	if n > 0 {
		r.us /= float64(n)
		r.stores /= float64(n)
		r.rating /= float64(n)
		r.auction /= float64(n)
	}
	if nf > 0 {
		r.field /= float64(nf)
	}
	return r
}

// suiteReport prints, per suite map, how "us" did; then per tag; then the LAB_METRICs of a suite run.
func suiteReport(suite []maps.SuiteEntry, rows []row) {
	type acc struct {
		rel, rank, us, field, stores, rating, auction []float64
		wins, dnq, n                                  int
	}
	by := map[string]*acc{}
	add := func(k string, r row) {
		a := by[k]
		if a == nil {
			a = &acc{}
			by[k] = a
		}
		a.n++
		if r.best > 0 && !math.IsInf(r.best, 0) {
			a.rel = append(a.rel, r.us/r.best)
		}
		a.rank = append(a.rank, r.rank)
		a.us = append(a.us, r.us)
		a.field = append(a.field, r.field)
		a.stores = append(a.stores, r.stores)
		a.rating = append(a.rating, r.rating)
		a.auction = append(a.auction, r.auction)
		if r.win {
			a.wins++
		}
		if r.dnq {
			a.dnq++
		}
	}
	tags := map[string][]string{}
	tagOrder := []string{}
	for _, e := range suite {
		tags[e.Name] = e.Tags
	}
	for _, r := range rows {
		add(r.mapName, r)
		add("ALL", r)
		for _, t := range tags[r.mapName] {
			if by["#"+t] == nil {
				tagOrder = append(tagOrder, t)
			}
			add("#"+t, r)
		}
	}
	line := func(k string) {
		a := by[k]
		if a == nil {
			return
		}
		fmt.Printf("%-20s %4d %11.0f %11.0f %6.2f %6.2f %6.1f %6.1f %6.2f %6.2f %9.0f\n", k, a.n, mean(a.us), mean(a.field),
			mean(a.rel), mean(a.rank), 100*float64(a.wins)/float64(a.n), 100*float64(a.dnq)/float64(a.n),
			mean(a.stores), mean(a.rating), mean(a.auction))
	}
	fmt.Printf("\nper suite map, for us (vs best = our score / best other house's; field = mean of the others)\n")
	fmt.Printf("%-20s %4s %11s %11s %6s %6s %6s %6s %6s %6s %9s\n", "map", "n", "us", "field", "vsbest", "rank", "win%", "dnq%", "stores", "rating", "auction")
	for _, e := range suite {
		line(e.Name)
	}
	fmt.Println()
	for _, t := range tagOrder {
		line("#" + t)
	}
	line("ALL")
	worst, worstRel := "", math.Inf(1)
	for _, e := range suite {
		if a := by[e.Name]; a != nil && len(a.rel) > 0 && mean(a.rel) < worstRel {
			worst, worstRel = e.Name, mean(a.rel)
		}
	}
	fmt.Println()
	all := by["ALL"]
	fmt.Printf("LAB_METRIC suite_vs_best=%.4f\n", mean(all.rel))
	fmt.Printf("LAB_METRIC suite_rank=%.3f\n", mean(all.rank))
	fmt.Printf("LAB_METRIC suite_win_rate=%.4f\n", float64(all.wins)/float64(all.n))
	fmt.Printf("LAB_METRIC suite_dnq_rate=%.4f\n", float64(all.dnq)/float64(all.n))
	if l := by["#likely"]; l != nil {
		fmt.Printf("LAB_METRIC likely_vs_best=%.4f\n", mean(l.rel))
		fmt.Printf("LAB_METRIC likely_rank=%.3f\n", mean(l.rank))
	}
	if worst != "" {
		fmt.Printf("LAB_METRIC suite_worst_vs_best=%.4f\n", worstRel)
		fmt.Printf("worst map for us: %s (vs best %.2f)\n", worst, worstRel)
	}
}

func parseLineup(s string) ([]entry, error) {
	var out []entry
	for _, part := range strings.FieldsFunc(s, func(r rune) bool { return r == ',' || r == '+' }) {
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}
		e := entry{count: 1}
		if i := strings.LastIndex(part, ":"); i >= 0 {
			c, err := strconv.Atoi(part[i+1:])
			if err != nil || c < 1 {
				return nil, fmt.Errorf("lineup %q: bad count", part)
			}
			e.count, part = c, part[:i]
		}
		e.label = part
		if i := strings.Index(part, "@"); i >= 0 {
			raw, err := os.ReadFile(part[i+1:])
			if err != nil {
				return nil, err
			}
			e.params, part = raw, part[:i]
		}
		e.name = part
		if _, err := core.New(e.name, e.params, 1); err != nil {
			return nil, err
		}
		out = append(out, e)
	}
	if len(out) == 0 {
		return nil, fmt.Errorf("empty lineup")
	}
	return out, nil
}

func parseRange(s string) (int64, int64, error) {
	lo, hi, ok := strings.Cut(s, "-")
	a, err1 := strconv.ParseInt(lo, 10, 64)
	b := a
	var err2 error
	if ok {
		b, err2 = strconv.ParseInt(hi, 10, 64)
	}
	if err1 != nil || err2 != nil || a < 0 || b < a {
		return 0, 0, fmt.Errorf("bad range %q (want min-max)", s)
	}
	return a, b, nil
}

// applySets overrides game settings by their JSON names: --set demandPerCustomer=1.2 --set auctionStrategy=ZONE_PARALLEL
func applySets(cfg *core.GameConfig, sets []string) error {
	if len(sets) == 0 {
		return nil
	}
	raw, _ := json.Marshal(cfg)
	fields := map[string]json.RawMessage{}
	_ = json.Unmarshal(raw, &fields)
	for _, kv := range sets {
		k, v, ok := strings.Cut(kv, "=")
		if _, known := fields[k]; !ok || !known {
			return fmt.Errorf("--set %q: unknown game setting (names as in core.GameConfig's JSON)", kv)
		}
		if !json.Valid([]byte(v)) {
			v = strconv.Quote(v)
		}
		fields[k] = json.RawMessage(v)
	}
	raw, _ = json.Marshal(fields)
	return json.Unmarshal(raw, cfg)
}

func mean(x []float64) float64 {
	if len(x) == 0 {
		return 0
	}
	s := 0.0
	for _, v := range x {
		s += v
	}
	return s / float64(len(x))
}

func meanCI(x []float64) (float64, float64) {
	m := mean(x)
	if len(x) < 2 {
		return m, 0
	}
	ss := 0.0
	for _, v := range x {
		ss += (v - m) * (v - m)
	}
	return m, 1.96 * math.Sqrt(ss/float64(len(x)-1)/float64(len(x)))
}

func fatal(err error) {
	fmt.Fprintln(os.Stderr, "league:", err)
	os.Exit(1)
}

// replayArgs is this command line without the flags that pick which games are played or where they go.
func replayArgs() string {
	skip := map[string]bool{"seed": true, "games": true, "only": true, "out": true, "workers": true,
		"trace": true, "game-lines": true, "curve-points": true, "fingerprint": true}
	parts := []string{"league"}
	flag.Visit(func(f *flag.Flag) {
		if skip[f.Name] {
			return
		}
		vals := []string{f.Value.String()}
		if m, ok := f.Value.(*multi); ok {
			vals = *m
		}
		for _, v := range vals {
			if strings.ContainsAny(v, " '\"$&;|<>()*?") {
				v = "'" + strings.ReplaceAll(v, "'", `'\''`) + "'"
			}
			parts = append(parts, "--"+f.Name+"="+v)
		}
	})
	return strings.Join(parts, " ")
}

// gameLine is one game in a few kilobytes, for viz/: who played (strategy, score, rank, DNQ, stores, auction spend,
// revenue, final rating), who won each auction round at what price, and each house's score curve sampled at
// `points` ticks (needs the trace). Keys are short on purpose: a lab log carries one line per game.
func gameLine(game int, seed int64, mapName, replay string, r *sim.Result, points int) []byte {
	type house struct {
		S  string  `json:"s"`
		Sc int64   `json:"sc"`
		R  int     `json:"r"`
		D  bool    `json:"d,omitempty"`
		St int     `json:"st"`
		A  int64   `json:"a"`
		Rv int64   `json:"rv"`
		Rt float64 `json:"rt"`
		C  []int64 `json:"c,omitempty"`
	}
	type line struct {
		G  int        `json:"g"`
		Sd int64      `json:"seed"`
		M  string     `json:"map"`
		T  int64      `json:"t"`
		Rp string     `json:"replay"`
		H  []house    `json:"h"`
		Au [][3]int64 `json:"au"` // [zones, winner house index or -1, price] per auction round, in order
		Ct []int64    `json:"ct,omitempty"`
	}
	idx := map[string]int{}
	out := line{G: game, Sd: seed, M: mapName, T: r.Ticks, Rp: replay}
	for i, h := range r.Houses {
		idx[h.Name] = i
		out.H = append(out.H, house{S: h.Strategy, Sc: h.Score, R: h.Rank, D: h.Class != "", St: h.Stores,
			A: h.Tel.AuctionSpend, Rv: h.Revenue, Rt: math.Round(h.Tel.FinalRating*100) / 100})
	}
	for _, rd := range r.Rounds {
		w := int64(-1)
		if i, ok := idx[rd.Winner]; ok && rd.Winner != "" {
			w = int64(i)
		}
		out.Au = append(out.Au, [3]int64{int64(rd.Zones), w, rd.Price})
	}
	if n := len(r.Trace); n > 0 && points > 0 {
		if points > n {
			points = n
		}
		for k := 0; k < points; k++ {
			t := r.Trace[n-1]
			if points > 1 {
				t = r.Trace[(n-1)*k/(points-1)]
			}
			out.Ct = append(out.Ct, t.Tick)
			for i := range out.H {
				if i < len(t.Score) {
					out.H[i].C = append(out.H[i].C, t.Score[i])
				}
			}
		}
	}
	b, _ := json.Marshal(out)
	return b
}

// roomOut is a diverse game's room in the --out line.
type roomOut struct {
	Name        string `json:"name"`
	Houses      int    `json:"houses"`
	UsNetClass  int    `json:"usNetClass"` // index in diverse.NetClasses
	UsLatencyMs int64  `json:"usLatencyMs"`
	UsJitterMs  int64  `json:"usJitterMs"`
	UsSkewMs    int64  `json:"usSkewMs"`
}

// diverseHouses seats us (first, so "us" is <strategy>-1) and the diverse field of one game. Strategy seeds come
// from the game's rng in seat order (as for a lineup); the field, its params and every network come from the
// diverse draw, so they do not depend on who sits in our seat. Names: us <strategy>-1, the field's houses
// <strategy>-2, -3, ... per strategy whoever we are (house names are visible to strategies). A field house whose
// label equals ours is marked "~field" so the per-strategy table keeps us apart.
func diverseHouses(g diverse.Game, us entry, rng *rand.Rand) ([]sim.House, []string, error) {
	named := map[string]int{}
	var houses []sim.House
	var labels []string
	add := func(name string, params json.RawMessage, label string, n diverse.Net) error {
		s, err := core.New(name, params, rng.Int63())
		if err != nil {
			return fmt.Errorf("%s: %w", label, err)
		}
		k := 1
		if len(houses) > 0 { // the field
			named[name]++
			k = 1 + named[name]
		}
		houses = append(houses, sim.House{Name: fmt.Sprintf("%s-%d", name, k), Strategy: s,
			LatencyMs: n.LatencyMs, ClockSkewMs: n.Skew, JitterMs: n.JitterMs})
		labels = append(labels, label)
		return nil
	}
	if err := add(us.name, us.params, us.label, g.Us); err != nil {
		return nil, nil, err
	}
	for _, st := range g.Field {
		label := st.Label
		if label == us.label {
			label += "~field"
		}
		if err := add(st.Name, st.Params, label, st.Net); err != nil {
			return nil, nil, err
		}
	}
	return houses, labels, nil
}
