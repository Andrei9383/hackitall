// Command tune searches spice's parameters on the fast simulator.
//
//	tune --generations 30 --pop 16 --episodes 96 --out params/tuned-room.json
//	tune --rooms finals ...             the finals rooms: finals40 maps × opponent mixes × presets × game lengths
//	tune --rooms trialfield ...         the fixed fields of trial-server imitations (league --room trialfield-*, card #132)
//	tune --rooms trialscrim ...         the scrimmage lineups (t24, t26) and the Sunday v2 mix (card #143)
//	tune --room room.json ...           tune for a believed room (opponent mix, settings) — e.g. after round 1
//	tune --eval params/tuned-x.json     only compare a parameter file with --base on held-out episodes (per room)
//	tune --variants base+a.json+b.json  paired total-score A/B of several files vs the first, per room (card #139)
//	tune --space tune/space-spice.json  the search space (a JSON file: add new spice.Params fields there)
//
// Objective of a parameter set, over a fixed list of episodes (scenario × room, the same for every candidate,
// so differences are paired and the search is deterministic):
//
//	0.7 × mean(r) + 0.3 × mean of the worst 10 % of r − 1.0 × DNQ rate,   r = our score / best rival's score
//
// The search is a diagonal evolution strategy in the box of the declared parameters (normalized to [0,1]).
// The result is judged on held-out episodes (other scenario seeds; suite rooms also play maps the search never
// met; with --holdout, also opponents it never met), against the parameter file it started from.
// Promote only what also wins on the real arena.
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
	"time"

	_ "hackitall/bot/internal/all"
)

// finalsDefaults: the budget of a --rooms finals run when the flags are not given. Measured on card #37:
// 10-11 finals-room games/s on the lab's 16-core tune machines (1.5 core-s per game), so
// 240 × (1 + 16 × 24) + 3 × 480 ≈ 94k games ≈ 2.5 h (3.3 h at 8 games/s; --time-limit stops early if slower).
var finalsDefaults = map[string]string{"generations": "24", "pop": "16", "episodes": "240", "heldout": "480"}

func main() {
	roomFile := flag.String("room", "", "rooms JSON (a Room or a list); overrides --rooms")
	roomSet := flag.String("rooms", "default", "built-in room set: default (scenarios × registered strategies) or finals "+
		"(finals40 maps × mixed15/shark/h2h-gemini2/h2h-opus2/selfplay × presets finals/arena × T 50/200/500), diverse, trial (finals mixes on the 2 organizers' trial maps, T 500), "+
		"or trialfield (card #132: the fixed fields of trial-server imitations of league --room trialfield-*: g2, g2-bench, g3, g3-bench on the trial maps "+
		"with the trial games' settings, sunday on trial/finals40/triallike with the finals preset; T 500, length hidden, equal weights), "+
		"or trialscrim (card #143: league --room trialfield-scrim-t24 / -t26 and trialfield-sunday-v2[-sniper] on trial/triallike/finals40/trial-scrim)")
	spaceFile := flag.String("space", "tune/space-spice.json", "search space JSON: {\"dims\": [{name,min,max,kind}, …]}")
	baseFile := flag.String("base", "params/default.json", "parameter file the search starts from (and is judged against)")
	evalFile := flag.String("eval", "", "only compare this parameter file with --base on held-out episodes (paired, per room)")
	out := flag.String("out", "", "write the best parameters here (default params/tuned-<time>.json)")
	gens := flag.Int("generations", 20, "generations")
	pop := flag.Int("pop", 16, "candidates per generation")
	episodes := flag.Int("episodes", 64, "training episodes (each candidate plays all of them)")
	heldout := flag.Int("heldout", 128, "held-out episodes for the final judgement (and for --eval)")
	heldMaps := flag.Int("heldout-maps", 4, "suite rooms: maps of the suite never used in training, only in held-out episodes")
	holdout := flag.String("holdout", "", "strategies kept out of training rooms and added to the held-out rooms (comma list)")
	seed := flag.Int64("seed", 1, "seed of the episode lists and of the search")
	maxTicks := flag.Int("max-ticks", 600, "cap on a scenario's game length (speed)")
	timeLimit := flag.Duration("time-limit", 0, "stop the search early so that the held-out judgement ends within this (e.g. 3h40m); 0 = no limit")
	listRooms := flag.Bool("list-rooms", false, "print the rooms and how many episodes each gets, then exit")
	workers := flag.Int("workers", 0, "parallel games (default $LAB_CPUS, else all cores)")
	variantsSpec := flag.String("variants", "", "card #139: play these parameter files ([label=]file or base, + or comma list; partial files go on top of --base) "+
		"as us on the same held-out episodes and print each one's paired total-score change vs the first, per room, with 95% CIs")
	ticks := flag.Int("ticks", 0, "set every room's game length to this (0 = the rooms' own)")
	jitter := flag.Int64("jitter", 0, "message jitter of every house, ms (league's default is 10; 0 = none, as tune always had)")
	flag.BoolVar(&forceMapVisible, "map-visible", false, "every room plays with the map visible (zones[].storeIds known from "+
		"the start, as the live engine sends them; card #142): overrides the rooms' own setting")
	skew := flag.Int64("clock-skew", 0, "each house's clock is off by up to this many ms, uniform ± (league's default is 10; 0 = none)")
	gw := flag.Float64("group-weight", 0, "objective = (1-g) x (0.7 mean ratio + 0.3 CVaR10 - DNQ) + g x mean ratio of the worst quarter of room groups "+
		"(first \"/\" part of the room names); 0 = the plain objective")
	mapVariant := flag.Int64("map-variant", 1000, "held-out episodes play generated suite maps from this variant on "+
		"(with --variants and no --map-variant: 1000 + 100 x (seed mod 100000), so shards with other seeds also get other maps)")
	flag.Parse()
	netJitterMs, netSkewMs, testVariantBase, groupWeight = *jitter, *skew, *mapVariant, *gw
	if groupWeight < 0 || groupWeight > 1 {
		must(fmt.Errorf("--group-weight %v: want 0..1", groupWeight))
	}
	if *variantsSpec != "" {
		set := false
		flag.Visit(func(f *flag.Flag) { set = set || f.Name == "map-variant" })
		if !set {
			testVariantBase = 1000 + 100*(*seed%100000)
			*mapVariant = testVariantBase
		}
	}

	if *roomSet == "finals" && *roomFile == "" {
		set := map[string]bool{}
		flag.Visit(func(f *flag.Flag) { set[f.Name] = true })
		for k, v := range finalsDefaults {
			if !set[k] {
				must(flag.Set(k, v))
			}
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
	base := readJSONMap(*baseFile)
	space, err := loadSpace(*spaceFile)
	must(err)
	must(checkSpace(space, base)) // an unknown or out-of-range field fails here, not after an hour
	var rooms []*Room
	if *roomFile != "" {
		rooms, err = readRooms(*roomFile)
	} else {
		rooms, err = builtinRooms(*roomSet)
	}
	must(err)
	if *ticks > 0 {
		rooms = withTicks(rooms, *ticks)
	}
	if exploitMode() {
		runExploit(rooms, n, base, *baseFile, *seed, *episodes, *heldout, *heldMaps, *maxTicks, *gens, *pop, *out, *timeLimit)
		return
	}
	var held []string
	if *holdout != "" {
		held = strings.Split(*holdout, ",")
	}
	trainRooms := withoutStrategies(rooms, held)
	train, err := makeEpisodes(trainRooms, *episodes, *seed*1_000_003, *maxTicks, false, *heldMaps)
	must(err)
	test, err := makeEpisodes(rooms, *heldout, *seed*1_000_003+500_000, *maxTicks, true, *heldMaps)
	must(err)
	printRooms(rooms, train, test)
	fmt.Printf("space: %d dims from %s; base %s; %d workers\n", len(space), findFile(*spaceFile), findFile(*baseFile), n)
	if *listRooms {
		return
	}

	ev := &evaluator{workers: n}
	start := time.Now()
	defer func() { printThroughput(ev, start) }()

	if *variantsSpec != "" {
		vs, err := parseVariants(*variantsSpec, base)
		must(err)
		must(runVariants(vs, test, ev, map[string]any{"seed": *seed, "heldout": *heldout, "ticks": *ticks, "mapVisible": forceMapVisible,
			"jitter": *jitter, "clockSkew": *skew, "mapVariant": *mapVariant, "heldoutMaps": *heldMaps, "base": *baseFile,
			"rooms": *roomFile + *roomSet}))
		return
	}

	if *evalFile != "" {
		if _, err := os.Stat(findFile(*evalFile)); err != nil {
			must(err)
		}
		cand := readJSONMap(*evalFile)
		if _, err := checkParams(cand); err != nil {
			must(fmt.Errorf("%s: %w", *evalFile, err))
		}
		o, err := ev.run([]json.RawMessage{raw(base), raw(cand)}, test)
		must(err)
		b, c := objective(test, o[0]), objective(test, o[1])
		fmt.Printf("held-out  base %s\n          eval %s\n", fmtRes(b), fmtRes(c))
		printAB(test, o[0], o[1], "A="+*baseFile, "B="+*evalFile)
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
	path := *out
	if path == "" {
		path = fmt.Sprintf("params/tuned-%s.json", time.Now().Format("0102-1504"))
	}

	t0 := time.Now()
	baseTrain, _, err := ev.eval(raw(base), train)
	must(err)
	fmt.Printf("gen  0  base  %s  (%.0fs)\n", fmtRes(baseTrain), time.Since(start).Seconds())
	// Expected durations: a generation is pop candidates, the judgement 3 candidates on the held-out episodes.
	perCand := time.Since(t0)
	estGen := perCand * time.Duration(*pop)
	estHeld := func() time.Duration {
		return time.Duration(float64(perCand) * 3 * float64(*heldout) / float64(*episodes))
	}
	fmt.Printf("estimate: %s per generation, %s for the held-out judgement, %s in all\n", estGen.Round(time.Second),
		estHeld().Round(time.Second), (time.Since(start) + estGen*time.Duration(*gens) + estHeld()).Round(time.Minute))
	bestX, bestRes := append([]float64(nil), mean...), baseTrain
	ran := 0
	for g := 1; g <= *gens; g++ {
		if *timeLimit > 0 && time.Since(start)+estGen+estHeld() > *timeLimit {
			fmt.Printf("time limit %s: stopping after %d generations (next one + judgement would take %s)\n",
				*timeLimit, g-1, (estGen + estHeld()).Round(time.Second))
			break
		}
		tg := time.Now()
		xs := make([][]float64, *pop)
		cands := make([]json.RawMessage, *pop)
		for k := range xs {
			x := make([]float64, d)
			for i := range x {
				x[i] = clamp01(mean[i] + sigma[i]*rng.NormFloat64())
			}
			if k == 0 {
				copy(x, mean) // the current mean is always one of the candidates
			}
			xs[k] = x
			cands[k] = raw(merge(base, space, x))
		}
		outs, err := ev.run(cands, train)
		must(err)
		res := make([]evalResult, *pop)
		for k := range res {
			res[k] = objective(train, outs[k])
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
		estGen = time.Since(tg)
		perCand = estGen / time.Duration(*pop)
		ran = g
		fmt.Printf("gen %2d  top   %s  best %.4f  (%.0fs)\n", g, fmtRes(res[order[0]]), bestRes.Objective, time.Since(start).Seconds())
		// A run cut short by its time limit still leaves the best so far (training score, not held-out).
		bestP := merge(base, space, bestX)
		fmt.Printf("BEST_SO_FAR %s\n", raw(bestP))
		writeJSON(strings.TrimSuffix(path, ".json")+".best-so-far.json", bestP)
	}

	// Judge on held-out episodes: the starting file, the best candidate, the final mean.
	bestP, meanP := merge(base, space, bestX), merge(base, space, mean)
	ho, err := ev.run([]json.RawMessage{raw(base), raw(bestP), raw(meanP)}, test)
	must(err)
	hb, hBest, hMean := objective(test, ho[0]), objective(test, ho[1]), objective(test, ho[2])
	fmt.Printf("\nheld-out  base %s\n          best %s\n          mean %s\n", fmtRes(hb), fmtRes(hBest), fmtRes(hMean))
	chosen, chosenRes, chosenOut, label := bestP, hBest, ho[1], "best"
	if hMean.Objective > hBest.Objective {
		chosen, chosenRes, chosenOut, label = meanP, hMean, ho[2], "mean"
	}
	printAB(test, ho[0], chosenOut, "A=base", "B="+label)
	writeJSON(path, chosen)
	meta := map[string]any{"chosen": label, "train": map[string]evalResult{"base": baseTrain, "best": bestRes},
		"heldout": map[string]evalResult{"base": hb, "best": hBest, "mean": hMean}, "base": *baseFile,
		"space": space, "rooms": rooms, "holdout": held, "seed": *seed, "episodes": *episodes, "heldoutEpisodes": *heldout,
		"heldoutMaps": *heldMaps, "generations": ran, "pop": *pop, "maxTicks": *maxTicks,
		"overfitGap": bestRes.Objective - hBest.Objective}
	writeJSON(strings.TrimSuffix(path, ".json")+".meta.json", meta)
	fmt.Printf("\nwrote %s (%s; held-out objective %.4f vs base %.4f)\n", path, label, chosenRes.Objective, hb.Objective)
	// The run's files may not be fetchable: the parameters go to the log too, one line, ready to save.
	fmt.Printf("TUNED_PARAMS %s\n", raw(chosen))
	metrics(chosenRes, hb, bestRes)
}

// checkParams: spice accepts this parameter object (unknown fields and out-of-range values are errors).
func checkParams(p map[string]any) (map[string]any, error) {
	return p, checkSpace(nil, p)
}

func printRooms(rooms []*Room, train, test []*episode) {
	nt, nh := map[*Room]int{}, map[string]int{}
	for _, e := range train {
		nt[e.room]++
	}
	for _, e := range test {
		nh[e.room.Name]++
	}
	total := 0.0
	for _, r := range rooms {
		total += r.Weight
	}
	fmt.Printf("%-24s %6s %5s %5s  %s\n", "room", "share", "train", "held", "opponents · settings")
	for _, r := range rooms {
		trainN := 0
		for rr, c := range nt {
			if rr.Name == r.Name {
				trainN += c
			}
		}
		who := r.Lineup
		if who == "" {
			b, _ := json.Marshal(r.Mix)
			who = string(b)
		}
		where := r.Suite
		if where == "" {
			where = r.Map
		}
		if where == "" {
			where = "scenarios"
		}
		fmt.Printf("%-24s %5.1f%% %5d %5d  %s · %s preset=%s ticks=%v\n", r.Name, 100*r.Weight/total, trainN, nh[r.Name], who, where, r.Preset, r.Ticks)
	}
	maps := map[string]bool{}
	for _, e := range train {
		maps[e.m.Name] = true
	}
	var names []string
	for k := range maps {
		names = append(names, k)
	}
	sort.Strings(names)
	if len(names) <= 40 {
		fmt.Printf("training maps: %s\n", strings.Join(names, " "))
	}
	heldOnly := map[string]bool{}
	for _, e := range test {
		if !maps[e.m.Name] {
			heldOnly[e.m.Name] = true
		}
	}
	names = names[:0]
	for k := range heldOnly {
		names = append(names, k)
	}
	sort.Strings(names)
	if len(names) > 0 && len(names) <= 40 {
		fmt.Printf("held-out-only maps: %s\n", strings.Join(names, " "))
	}
}

func printThroughput(ev *evaluator, start time.Time) {
	if ev.games == 0 {
		return
	}
	wall := time.Since(start).Seconds()
	fmt.Printf("throughput: %d games in %.0fs on %d workers = %.2f games/s (%.2f core-s per game)\n",
		ev.games, wall, ev.workers, float64(ev.games)/wall, ev.busy.Seconds()/float64(ev.games))
	fmt.Printf("LAB_METRIC games_per_s=%.3f\n", float64(ev.games)/wall)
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
	b, err := os.ReadFile(findFile(path))
	if os.IsNotExist(err) {
		return m
	}
	must(err)
	must(json.Unmarshal(b, &m))
	return m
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
