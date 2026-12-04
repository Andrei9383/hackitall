// Command tune searches spice's parameters on the fast simulator.
//
//	tune --generations 30 --pop 16 --episodes 96 --out params/tuned-room.json
//	tune --room room.json ...           tune for a believed room (opponent mix, settings) — e.g. after round 1
//	tune --eval params/tuned-x.json     only score a parameter file against default.json on held-out episodes
//
// Objective of a parameter set, over a fixed list of episodes (scenario × room, the same for every candidate,
// so differences are paired and the search is deterministic):
//
//	0.7 × mean(r) + 0.3 × mean of the worst 10 % of r − 1.0 × DNQ rate,   r = our score / best rival's score
//
// The search is a diagonal evolution strategy in the box of the declared parameters (normalized to [0,1]).
// The result is judged on held-out episodes (other scenario seeds; with --holdout, also opponents the search
// never met), against the parameter file it started from. Promote only what also wins on the real arena.
package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"math"
	"math/rand"
	"os"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	_ "hackitall/bot/internal/all"
	"hackitall/bot/internal/core"
	"hackitall/bot/internal/mapgen"
	"hackitall/bot/internal/sim"
	"hackitall/bot/maps"
)

// Dim is one tuned parameter: a field of spice.Params (JSON name) and its search box.
type Dim struct {
	Name string  `json:"name"`
	Min  float64 `json:"min"`
	Max  float64 `json:"max"`
	Kind string  `json:"kind"` // float, int, bool
}

// DefaultSpace: the parameters with a strategic meaning. Mechanics (probe, tranche sizes…) stay as they are.
var DefaultSpace = []Dim{
	{"alpha", 0.1, 1.5, "float"},
	{"greed", 1, 6, "float"},
	{"bargainFactor", 0, 1, "float"},
	{"firstStoreBudgetFrac", 0.3, 1, "float"},
	{"collapseFactor", 0.2, 1, "float"},
	{"snipeLeadMs", 150, 800, "int"},
	{"snipeShade", 0, 1, "float"},
	{"workingCapitalTicks", 1, 8, "int"},
	{"valueRealization", 0.3, 1.2, "float"},
	{"repWeight", 0, 3, "float"},
	{"repHorizonCap", 20, 400, "int"},
	{"maxUndercut", 0, 0.4, "float"},
	{"minMargin", 0, 0.3, "float"},
	{"clearMaxOverAvg", 0, 0.6, "float"},
	{"probeSpread", 0, 0.2, "float"},
	{"offerPremium", 0, 4, "int"},
	{"bufferTicks", 0, 3, "float"},
	{"supplyMargin", 0, 0.3, "float"},
	{"cancelLast", 0, 1, "bool"},
}

// Room is a belief about the other houses and the game.
type Room struct {
	Name    string             `json:"name"`
	Mix     map[string]float64 `json:"mix"`              // strategy[@params.json] -> weight
	Weight  float64            `json:"weight,omitempty"` // share of episodes (default 1)
	Config  map[string]any     `json:"config,omitempty"` // game setting overrides (core.GameConfig JSON names)
	Map     string             `json:"map,omitempty"`    // a map JSON instead of scenarios
	Houses  int                `json:"houses,omitempty"` // fixed house count (default: the scenario's, or 20)
	Ticks   []int              `json:"ticks,omitempty"`  // game lengths to rotate through (default: the scenario's)
	Visible bool               `json:"mapVisible,omitempty"`
}

type episode struct {
	seed  int64
	room  *Room
	m     core.MapDef
	cfg   core.GameConfig
	opps  []opp
	lats  []int64
	seeds []int64
}

type opp struct {
	name   string
	params json.RawMessage
}

type evalResult struct {
	Objective float64 `json:"objective"`
	MeanRatio float64 `json:"meanRatio"`
	CVaR10    float64 `json:"cvar10"`
	DNQ       float64 `json:"dnq"`
	WinRate   float64 `json:"winRate"`
	MeanRank  float64 `json:"meanRank"`
	MeanScore float64 `json:"meanScore"`
}

func main() {
	roomFile := flag.String("room", "", "rooms JSON (a Room or a list); default: built-in rooms from the registered strategies")
	spaceFile := flag.String("space", "", "search space JSON (list of {name,min,max,kind}); default: built-in")
	baseFile := flag.String("base", "params/default.json", "parameter file the search starts from (and is judged against)")
	evalFile := flag.String("eval", "", "only evaluate this parameter file against --base on held-out episodes")
	out := flag.String("out", "", "write the best parameters here (default params/tuned-<time>.json)")
	gens := flag.Int("generations", 20, "generations")
	pop := flag.Int("pop", 16, "candidates per generation")
	episodes := flag.Int("episodes", 64, "training episodes (each candidate plays all of them)")
	heldout := flag.Int("heldout", 128, "held-out episodes for the final judgement")
	holdout := flag.String("holdout", "", "strategies kept out of training rooms and added to the held-out rooms (comma list)")
	seed := flag.Int64("seed", 1, "seed of the episode lists and of the search")
	maxTicks := flag.Int("max-ticks", 600, "cap on a scenario's game length (speed)")
	workers := flag.Int("workers", 0, "parallel games (default $LAB_CPUS, else all cores)")
	flag.Parse()

	n := *workers
	if n <= 0 {
		if v, _ := strconv.Atoi(os.Getenv("LAB_CPUS")); v > 0 {
			n = v
		} else {
			n = runtime.NumCPU()
		}
	}
	base := readJSONMap(*baseFile)
	space := DefaultSpace
	if *spaceFile != "" {
		must(readJSON(*spaceFile, &space))
	}
	var rooms []*Room
	if *roomFile != "" {
		rooms = readRooms(*roomFile)
	} else {
		rooms = defaultRooms()
	}
	var held []string
	if *holdout != "" {
		held = strings.Split(*holdout, ",")
	}
	trainRooms := withoutStrategies(rooms, held)
	testRooms := rooms
	for _, r := range testRooms {
		fmt.Printf("room %-12s %v\n", r.Name, r.Mix)
	}
	train := makeEpisodes(trainRooms, *episodes, *seed*1_000_003, *maxTicks)
	test := makeEpisodes(testRooms, *heldout, *seed*1_000_003+500_000, *maxTicks)

	ev := &evaluator{workers: n}
	start := time.Now()

	if *evalFile != "" {
		cand := readJSONMap(*evalFile)
		b, c := ev.eval(raw(base), test), ev.eval(raw(cand), test)
		fmt.Printf("held-out  base %s\n          eval %s\n", fmtRes(b), fmtRes(c))
		metrics(c, b, c)
		return
	}

	// Diagonal evolution strategy in [0,1]^d.
	d := len(space)
	rng := rand.New(rand.NewSource(*seed))
	mean := make([]float64, d)
	sigma := make([]float64, d)
	for i, dim := range space {
		mean[i] = normalize(dim, base[dim.Name])
		sigma[i] = 0.25
	}
	mu := *pop / 4
	if mu < 2 {
		mu = 2
	}
	weights := make([]float64, mu)
	wsum := 0.0
	for i := range weights {
		weights[i] = math.Log(float64(mu)+0.5) - math.Log(float64(i+1))
		wsum += weights[i]
	}
	for i := range weights {
		weights[i] /= wsum
	}

	baseTrain := ev.eval(raw(base), train)
	fmt.Printf("gen  0  base  %s  (%.0fs)\n", fmtRes(baseTrain), time.Since(start).Seconds())
	bestX, bestRes := append([]float64(nil), mean...), baseTrain
	for g := 1; g <= *gens; g++ {
		xs := make([][]float64, *pop)
		res := make([]evalResult, *pop)
		for k := range xs {
			x := make([]float64, d)
			for i := range x {
				x[i] = clamp01(mean[i] + sigma[i]*rng.NormFloat64())
			}
			if k == 0 {
				copy(x, mean) // the current mean is always one of the candidates
			}
			xs[k] = x
		}
		for k := range xs {
			res[k] = ev.eval(raw(merge(base, space, xs[k])), train)
		}
		order := make([]int, *pop)
		for i := range order {
			order[i] = i
		}
		sort.Slice(order, func(a, b int) bool { return res[order[a]].Objective > res[order[b]].Objective })
		if res[order[0]].Objective > bestRes.Objective {
			bestX, bestRes = append([]float64(nil), xs[order[0]]...), res[order[0]]
		}
		old := append([]float64(nil), mean...)
		for i := 0; i < d; i++ {
			m, v := 0.0, 0.0
			for j := 0; j < mu; j++ {
				m += weights[j] * xs[order[j]][i]
			}
			for j := 0; j < mu; j++ {
				dv := xs[order[j]][i] - old[i]
				v += weights[j] * dv * dv
			}
			mean[i] = m
			sigma[i] = math.Max(0.02, 0.7*sigma[i]+0.3*math.Sqrt(v))
		}
		fmt.Printf("gen %2d  top   %s  best %.4f  (%.0fs)\n", g, fmtRes(res[order[0]]), bestRes.Objective, time.Since(start).Seconds())
		// A run cut short by its time limit still leaves the best so far (training score, not held-out).
		fmt.Printf("BEST_SO_FAR %s\n", raw(merge(base, space, bestX)))
	}

	// Judge on held-out episodes: the starting file, the best candidate, the final mean.
	bestP, meanP := merge(base, space, bestX), merge(base, space, mean)
	hb, hBest, hMean := ev.eval(raw(base), test), ev.eval(raw(bestP), test), ev.eval(raw(meanP), test)
	fmt.Printf("\nheld-out  base %s\n          best %s\n          mean %s\n", fmtRes(hb), fmtRes(hBest), fmtRes(hMean))
	chosen, chosenRes, label := bestP, hBest, "best"
	if hMean.Objective > hBest.Objective {
		chosen, chosenRes, label = meanP, hMean, "mean"
	}
	path := *out
	if path == "" {
		path = fmt.Sprintf("params/tuned-%s.json", time.Now().Format("0102-1504"))
	}
	writeJSON(path, chosen)
	meta := map[string]any{"chosen": label, "train": map[string]evalResult{"base": baseTrain, "best": bestRes},
		"heldout": map[string]evalResult{"base": hb, "best": hBest, "mean": hMean}, "base": *baseFile,
		"space": space, "rooms": rooms, "holdout": held, "seed": *seed, "episodes": *episodes, "heldoutEpisodes": *heldout,
		"generations": *gens, "pop": *pop, "maxTicks": *maxTicks, "overfitGap": bestRes.Objective - hBest.Objective}
	writeJSON(strings.TrimSuffix(path, ".json")+".meta.json", meta)
	fmt.Printf("\nwrote %s (%s; held-out objective %.4f vs base %.4f)\n", path, label, chosenRes.Objective, hb.Objective)
	// The run's files may not be fetchable: the parameters go to the log too, one line, ready to save.
	fmt.Printf("TUNED_PARAMS %s\n", raw(chosen))
	metrics(chosenRes, hb, bestRes)
}

func metrics(chosen, base, train evalResult) {
	fmt.Printf("LAB_METRIC objective=%.4f\n", chosen.Objective)
	fmt.Printf("LAB_METRIC base_objective=%.4f\n", base.Objective)
	fmt.Printf("LAB_METRIC gain=%.4f\n", chosen.Objective-base.Objective)
	fmt.Printf("LAB_METRIC train_objective=%.4f\n", train.Objective)
	fmt.Printf("LAB_METRIC win_rate=%.4f\n", chosen.WinRate)
	fmt.Printf("LAB_METRIC rank=%.3f\n", chosen.MeanRank)
	fmt.Printf("LAB_METRIC net_worth=%.0f\n", chosen.MeanScore)
}

type evaluator struct{ workers int }

// eval plays every episode with spice(params) as house 0 and returns the objective.
func (ev *evaluator) eval(params json.RawMessage, eps []*episode) evalResult {
	type one struct {
		ratio float64
		rank  int
		score int64
		dnq   bool
	}
	outs := make([]one, len(eps))
	jobs := make(chan int)
	var wg sync.WaitGroup
	var errOnce sync.Once
	var firstErr error
	for w := 0; w < ev.workers; w++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := range jobs {
				e := eps[i]
				us, err := core.New("spice", params, e.seeds[0])
				if err != nil {
					errOnce.Do(func() { firstErr = err })
					continue
				}
				houses := []sim.House{{Name: "us", Strategy: us, LatencyMs: e.lats[0]}}
				for k, o := range e.opps {
					s, err := core.New(o.name, o.params, e.seeds[k+1])
					if err != nil {
						errOnce.Do(func() { firstErr = err })
						break
					}
					houses = append(houses, sim.House{Name: fmt.Sprintf("o%d", k), Strategy: s, LatencyMs: e.lats[k+1]})
				}
				// Seat order from the seed (the server's roster order should not favour us).
				r := rand.New(rand.NewSource(e.seed))
				perm := r.Perm(len(houses))
				seated := make([]sim.House, len(houses))
				usAt := 0
				for to, from := range perm {
					seated[to] = houses[from]
					if from == 0 {
						usAt = to
					}
				}
				res, err := sim.Run(e.m, e.cfg, seated, sim.Options{Seed: e.seed, MapVisible: e.room.Visible})
				if err != nil {
					errOnce.Do(func() { firstErr = err })
					continue
				}
				me := res.Houses[usAt]
				best := int64(math.MinInt64)
				for j, h := range res.Houses {
					if j != usAt && h.Class == "" && h.Score > best {
						best = h.Score
					}
				}
				ratio := 2.0
				if best > 0 {
					ratio = math.Min(3, math.Max(0, float64(me.Score)/float64(best)))
				}
				outs[i] = one{ratio: ratio, rank: me.Rank, score: me.Score, dnq: me.Class != ""}
			}
		}()
	}
	for i := range eps {
		jobs <- i
	}
	close(jobs)
	wg.Wait()
	must(firstErr)
	var r evalResult
	ratios := make([]float64, len(outs))
	for i, o := range outs {
		ratios[i] = o.ratio
		r.MeanRatio += o.ratio
		r.MeanRank += float64(o.rank)
		r.MeanScore += float64(o.score)
		if o.rank == 1 {
			r.WinRate++
		}
		if o.dnq {
			r.DNQ++
		}
	}
	nf := float64(len(outs))
	r.MeanRatio /= nf
	r.MeanRank /= nf
	r.MeanScore /= nf
	r.WinRate /= nf
	r.DNQ /= nf
	sort.Float64s(ratios)
	k := int(math.Ceil(nf * 0.1))
	for _, v := range ratios[:k] {
		r.CVaR10 += v
	}
	r.CVaR10 /= float64(k)
	r.Objective = 0.7*r.MeanRatio + 0.3*r.CVaR10 - r.DNQ
	return r
}

func makeEpisodes(rooms []*Room, n int, seed int64, maxTicks int) []*episode {
	if len(rooms) == 0 {
		must(fmt.Errorf("no room has a registered strategy"))
	}
	total := 0.0
	for _, r := range rooms {
		if r.Weight <= 0 {
			r.Weight = 1
		}
		total += r.Weight
	}
	eps := make([]*episode, n)
	for i := range eps {
		s := seed + int64(i)
		rng := rand.New(rand.NewSource(s))
		// Rooms in proportion to their weight, deterministically interleaved.
		x := (float64(i) + 0.5) / float64(n) * total
		room := rooms[len(rooms)-1]
		for _, r := range rooms {
			if x < r.Weight {
				room = r
				break
			}
			x -= r.Weight
		}
		e := &episode{seed: s, room: room}
		houses := 20
		if room.Map != "" {
			m, err := maps.Load(room.Map)
			must(err)
			e.m, e.cfg = m, core.DefaultGameConfig()
		} else {
			e.m, e.cfg = mapgen.Scenario(s)
			houses = mapgen.Houses(e.m, s)
		}
		if room.Houses > 0 {
			houses = room.Houses
		}
		if len(room.Ticks) > 0 {
			e.cfg.PlayingTicks = room.Ticks[i%len(room.Ticks)]
		}
		if e.cfg.PlayingTicks > maxTicks {
			e.cfg.PlayingTicks = maxTicks
		}
		applyConfig(&e.cfg, room.Config)
		names := make([]string, 0, len(room.Mix))
		for k := range room.Mix {
			names = append(names, k)
		}
		sort.Strings(names)
		wt := 0.0
		for _, k := range names {
			wt += room.Mix[k]
		}
		for k := 0; k < houses-1; k++ {
			x := rng.Float64() * wt
			pick := names[len(names)-1]
			for _, nm := range names {
				if x < room.Mix[nm] {
					pick = nm
					break
				}
				x -= room.Mix[nm]
			}
			e.opps = append(e.opps, parseOpp(pick))
		}
		for k := 0; k < houses; k++ {
			e.lats = append(e.lats, 20+rng.Int63n(101))
			e.seeds = append(e.seeds, rng.Int63())
		}
		eps[i] = e
	}
	return eps
}

func parseOpp(s string) opp {
	name, file, ok := strings.Cut(s, "@")
	o := opp{name: name}
	if ok {
		b, err := os.ReadFile(file)
		must(err)
		o.params = b
	}
	return o
}

// defaultRooms: rooms built from whatever strategies are registered (the zoo grows during the weekend).
func defaultRooms() []*Room {
	have := map[string]bool{}
	for _, n := range core.Names() {
		have[n] = true
	}
	pick := func(names ...string) map[string]float64 {
		m := map[string]float64{}
		for _, n := range names {
			if have[n] {
				m[n] = 1
			}
		}
		return m
	}
	var vanilla []string
	for n := range have {
		if strings.HasPrefix(n, "vanilla-") {
			vanilla = append(vanilla, n)
		}
	}
	all := map[string]float64{}
	for n := range have {
		if n != "spice" && n != "ref" {
			all[n] = 1
		}
	}
	rooms := []*Room{
		{Name: "vanilla", Mix: pick(vanilla...), Weight: 2},
		{Name: "mixed", Mix: all, Weight: 2},
		{Name: "aggressive", Mix: pick("whale", "flipper", "sniper", "filler")},
		{Name: "pricewar", Mix: pick("dumper", "follower", "halfres")},
		{Name: "selfplay", Mix: map[string]float64{"spice": 1}},
		{Name: "baseline", Mix: pick("baseline")},
	}
	var out []*Room
	for _, r := range rooms {
		if len(r.Mix) > 0 {
			out = append(out, r)
		}
	}
	return out
}

func withoutStrategies(rooms []*Room, held []string) []*Room {
	if len(held) == 0 {
		return rooms
	}
	skip := map[string]bool{}
	for _, h := range held {
		skip[strings.TrimSpace(h)] = true
	}
	var out []*Room
	for _, r := range rooms {
		c := *r
		c.Mix = map[string]float64{}
		for k, v := range r.Mix {
			name, _, _ := strings.Cut(k, "@")
			if !skip[name] {
				c.Mix[k] = v
			}
		}
		if len(c.Mix) > 0 {
			out = append(out, &c)
		}
	}
	return out
}

func readRooms(path string) []*Room {
	b, err := os.ReadFile(path)
	must(err)
	var list []*Room
	if json.Unmarshal(b, &list) == nil && len(list) > 0 {
		return list
	}
	var one Room
	must(json.Unmarshal(b, &one))
	if one.Name == "" {
		one.Name = "room"
	}
	return []*Room{&one}
}

func applyConfig(cfg *core.GameConfig, over map[string]any) {
	if len(over) == 0 {
		return
	}
	b, _ := json.Marshal(cfg)
	m := map[string]any{}
	_ = json.Unmarshal(b, &m)
	for k, v := range over {
		if _, ok := m[k]; !ok {
			must(fmt.Errorf("room config: unknown game setting %q", k))
		}
		m[k] = v
	}
	b, _ = json.Marshal(m)
	must(json.Unmarshal(b, cfg))
}

func normalize(d Dim, v any) float64 {
	var x float64
	switch t := v.(type) {
	case float64:
		x = t
	case bool:
		if t {
			x = 1
		}
	default:
		x = (d.Min + d.Max) / 2
	}
	if d.Kind == "bool" {
		return x
	}
	return clamp01((x - d.Min) / (d.Max - d.Min))
}

func merge(base map[string]any, space []Dim, x []float64) map[string]any {
	out := map[string]any{}
	for k, v := range base {
		out[k] = v
	}
	for i, d := range space {
		v := d.Min + x[i]*(d.Max-d.Min)
		switch d.Kind {
		case "bool":
			out[d.Name] = x[i] >= 0.5
		case "int":
			out[d.Name] = math.Round(v)
		default:
			out[d.Name] = math.Round(v*10000) / 10000
		}
	}
	return out
}

func raw(m map[string]any) json.RawMessage {
	b, err := json.Marshal(m)
	must(err)
	return b
}

func clamp01(x float64) float64 { return math.Max(0, math.Min(1, x)) }

func fmtRes(r evalResult) string {
	return fmt.Sprintf("obj %.4f  ratio %.3f  cvar10 %.3f  dnq %.3f  win %.3f  rank %.2f  score %.0f",
		r.Objective, r.MeanRatio, r.CVaR10, r.DNQ, r.WinRate, r.MeanRank, r.MeanScore)
}

func readJSONMap(path string) map[string]any {
	m := map[string]any{}
	if path == "" {
		return m
	}
	b, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		return m
	}
	must(err)
	must(json.Unmarshal(b, &m))
	return m
}

func readJSON(path string, v any) error {
	b, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	return json.Unmarshal(b, v)
}

func writeJSON(path string, v any) {
	b, err := json.MarshalIndent(v, "", "  ")
	must(err)
	must(os.WriteFile(path, append(b, '\n'), 0o644))
}

func must(err error) {
	if err != nil {
		fmt.Fprintln(os.Stderr, "tune:", err)
		os.Exit(1)
	}
}
