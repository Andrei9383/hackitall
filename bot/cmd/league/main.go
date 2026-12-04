// Command league plays many simulated games and reports how each strategy did.
//
//	league --lineup spice:1,baseline:19 --games 500
//	league --lineup spice@params/tuned.json:1,whale:5,filler:5,vanilla-opus:9 --games 2000 --ticks 300 --seed 100
//	league --lineup spice:1,baseline:19 --scenarios --set auctionMaxStoresPerTeam=3 --out games.jsonl
//
// Game i uses seed+i for everything random (map/scenario, seating, latencies, strategy seeds): two lineups run
// with the same --seed and --games meet the same games, so their difference is a paired comparison.
// The first entry of the lineup is "us": its numbers are printed as LAB_METRIC lines for the lab leaderboard.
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
	"hackitall/bot/maps"
)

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
	ticks := flag.Int("ticks", 0, "playingTicks (0 = the scenario's or 50)")
	latency := flag.String("latency", "20-120", "one-way latency per house, ms: min-max")
	mapVisible := flag.Bool("map-visible", false, "every store's zones are known before the auction")
	hideTicks := flag.Bool("hide-ticks", false, "strategies are not told the game length")
	workers := flag.Int("workers", 0, "parallel games (default $LAB_CPUS, else all cores)")
	out := flag.String("out", "", "write one JSON line per game to this file")
	var sets multi
	flag.Var(&sets, "set", "game setting override, repeatable: name=value with the names of POST /admin/game/init")
	flag.Parse()

	entries, err := parseLineup(*lineup)
	if err != nil {
		fatal(err)
	}
	latMin, latMax, err := parseRange(*latency)
	if err != nil {
		fatal(err)
	}
	if *scenarios && maps.Scenario == nil {
		fatal(fmt.Errorf("--scenarios needs the map generator (bot/internal/mapgen), which is not linked in yet"))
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
		Config core.GameConfig `json:"config"`
		*sim.Result
		labels []string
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
				for _, en := range entries {
					for k := 0; k < en.count; k++ {
						s, e := core.New(en.name, en.params, rng.Int63())
						if e != nil {
							mu.Lock()
							firstErr = e
							mu.Unlock()
							break
						}
						houses = append(houses, sim.House{Name: fmt.Sprintf("%s-%d", en.name, k+1), Strategy: s,
							LatencyMs: latMin + rng.Int63n(latMax-latMin+1)})
						labels = append(labels, en.label)
					}
				}
				rng.Shuffle(len(houses), func(i, j int) {
					houses[i], houses[j] = houses[j], houses[i]
					labels[i], labels[j] = labels[j], labels[i]
				})
				r, e := sim.Run(m, cfg, houses, sim.Options{Seed: gseed, MapVisible: *mapVisible, HideTicks: *hideTicks})
				if e != nil {
					mu.Lock()
					firstErr = e
					mu.Unlock()
					continue
				}
				for i := range r.Houses {
					r.Houses[i].Strategy = labels[i]
				}
				results[gi] = &gameOut{Game: gi, Seed: gseed, Map: m.Name, Config: cfg, Result: r, labels: labels}
			}
		}()
	}
	for gi := 0; gi < *games; gi++ {
		jobs <- gi
	}
	close(jobs)
	wg.Wait()
	if firstErr != nil {
		fatal(firstErr)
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
	}
	stats := map[string]*agg{}
	order := []string{}
	for _, en := range entries {
		if stats[en.label] == nil {
			stats[en.label] = &agg{}
			order = append(order, en.label)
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
			sum[h.Strategy] += float64(h.Score)
			cnt[h.Strategy]++
		}
		for k, v := range sum {
			stats[k].perGame = append(stats[k].perGame, v/float64(cnt[k]))
		}
	}

	fmt.Printf("%d games in %.1fs on %d workers (%.0f games/s)\n\n", *games, elapsed.Seconds(), n, float64(*games)/elapsed.Seconds())
	fmt.Printf("%-28s %6s %10s %8s %6s %6s %6s %7s %8s %7s %7s\n", "strategy", "n", "score", "±95%", "rank", "win%", "dnq%", "stores", "auction", "rating", "vs best")
	for _, k := range order {
		a := stats[k]
		m, ci := meanCI(a.perGame)
		fmt.Printf("%-28s %6d %10.0f %8.0f %6.2f %6.1f %6.1f %7.2f %8.0f %7.2f %7.2f\n", k, a.n, m, ci, mean(a.rank),
			100*float64(a.wins)/float64(a.n), 100*float64(a.dnq)/float64(a.n), mean(a.stores), mean(a.spend), mean(a.rating), mean(a.rel))
	}
	us := stats[order[0]]
	m, ci := meanCI(us.perGame)
	fmt.Println()
	fmt.Printf("LAB_METRIC net_worth=%.0f\n", m)
	fmt.Printf("LAB_METRIC net_worth_ci=%.0f\n", ci)
	fmt.Printf("LAB_METRIC rank=%.3f\n", mean(us.rank))
	fmt.Printf("LAB_METRIC win_rate=%.4f\n", float64(us.wins)/float64(us.n))
	fmt.Printf("LAB_METRIC dnq_rate=%.4f\n", float64(us.dnq)/float64(us.n))
	fmt.Printf("LAB_METRIC vs_best=%.4f\n", mean(us.rel))
	fmt.Printf("LAB_METRIC games=%d\n", *games)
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
