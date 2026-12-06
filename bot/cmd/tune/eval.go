package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"math"
	"math/rand"
	"sort"
	"strings"
	"sync"
	"time"

	"hackitall/bot/internal/core"
	"hackitall/bot/internal/sim"
)

type evalResult struct {
	Objective float64 `json:"objective"`
	MeanRatio float64 `json:"meanRatio"`
	CVaR10    float64 `json:"cvar10"`
	DNQ       float64 `json:"dnq"`
	WinRate   float64 `json:"winRate"`
	MeanRank  float64 `json:"meanRank"`
	MeanScore float64 `json:"meanScore"`
}

// outcome is spice (house "us") in one episode.
type outcome struct {
	ratio float64 // our score / best rival's, clamped to [0,3]
	rank  int
	score int64
	dnq   bool
	store int // stores held at the end (card #139: the stores-won distribution of a variant)
	// shares and paid: per store held at the end, its customer share (population of its zones / stores of each
	// zone, the engine's equal-rating share) and its auction price (card #139: premium stores won per variant)
	shares []int
	paid   []int64
	// best: the best qualified rival's score (card #139: placement margin = score - best)
	best int64
}

type evaluator struct {
	workers int
	games   int64         // games played so far
	busy    time.Duration // summed game time (core-seconds)
}

func (ev *evaluator) eval(params json.RawMessage, eps []*episode) (evalResult, []outcome, error) {
	o, err := ev.run([]json.RawMessage{params}, eps)
	if err != nil {
		return evalResult{}, nil, err
	}
	return objective(eps, o[0]), o[0], nil
}

// groupWeight > 0 (tune --group-weight, card #139): the objective becomes (1 - g) x summarize's + g x the mean of
// the worst quarter of the room groups' mean ratios (a group = the first "/" part of a room name, e.g. f40, tf, s1):
// a CVaR across fields, so the search cannot buy a gain in most fields with a loss in one.
var groupWeight float64

// objective is summarize plus the group term (groupWeight).
func objective(eps []*episode, o []outcome) evalResult {
	r := summarize(o)
	if groupWeight > 0 && len(eps) == len(o) {
		r.Objective = (1-groupWeight)*r.Objective + groupWeight*worstGroups(eps, o)
	}
	return r
}

// worstGroups: the mean of the worst ceil(n/4) group means of the ratio (n groups).
func worstGroups(eps []*episode, o []outcome) float64 {
	sum, cnt := map[string]float64{}, map[string]float64{}
	for i, e := range eps {
		g, _, _ := strings.Cut(e.room.Name, "/")
		sum[g] += o[i].ratio
		cnt[g]++
	}
	var means []float64
	for g := range sum {
		means = append(means, sum[g]/cnt[g])
	}
	if len(means) == 0 {
		return 0
	}
	sort.Float64s(means)
	k := (len(means) + 3) / 4
	w := 0.0
	for _, m := range means[:k] {
		w += m
	}
	return w / float64(k)
}

// run plays every episode for every candidate with spice(params) as house "us", all in one job pool (no
// idle cores between candidates), the slowest episodes first (their cost is measured on the previous call).
func (ev *evaluator) run(cands []json.RawMessage, eps []*episode) ([][]outcome, error) {
	outs := make([][]outcome, len(cands))
	for c := range outs {
		outs[c] = make([]outcome, len(eps))
	}
	order := make([]int, len(eps))
	for i := range order {
		order[i] = i
	}
	sort.SliceStable(order, func(a, b int) bool { return eps[order[a]].cost > eps[order[b]].cost })
	type job struct{ c, i int }
	jobs := make(chan job)
	var wg sync.WaitGroup
	var mu sync.Mutex
	var firstErr error
	cost := make([]float64, len(eps))
	for w := 0; w < ev.workers; w++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for j := range jobs {
				t0 := time.Now()
				o, err := playEpisode(cands[j.c], eps[j.i])
				dt := time.Since(t0)
				mu.Lock()
				if err != nil && firstErr == nil {
					firstErr = err
				}
				outs[j.c][j.i] = o
				cost[j.i] = math.Max(cost[j.i], dt.Seconds())
				ev.games++
				ev.busy += dt
				mu.Unlock()
			}
		}()
	}
	for _, i := range order {
		for c := range cands {
			jobs <- job{c, i}
		}
	}
	close(jobs)
	wg.Wait()
	if firstErr != nil {
		return nil, firstErr
	}
	for i, e := range eps {
		e.cost = cost[i]
	}
	return outs, nil
}

// forceMapVisible (tune --map-visible, card #142): every episode plays with the map visible.
var forceMapVisible bool

// diagReport (tests only): receives our strategy's report after each episode.
var diagReport func(map[string]float64)

func playEpisode(params json.RawMessage, e *episode) (outcome, error) {
	strat := "spice"
	if bytes.Contains(params, []byte(`"_strategy"`)) { // card #142: a variant file naming another strategy
		var m map[string]json.RawMessage
		if err := json.Unmarshal(params, &m); err != nil {
			return outcome{}, err
		}
		if err := json.Unmarshal(m["_strategy"], &strat); err != nil {
			return outcome{}, err
		}
		delete(m, "_strategy")
		params, _ = json.Marshal(m)
	}
	us, err := core.New(strat, params, e.seeds[0])
	if err != nil {
		return outcome{}, err
	}
	houses := []sim.House{{Name: "us", Strategy: us, LatencyMs: e.lats[0]}}
	for k, o := range e.opps {
		s, err := core.New(o.name, o.params, e.seeds[k+1])
		if err != nil {
			return outcome{}, err
		}
		houses = append(houses, sim.House{Name: fmt.Sprintf("o%d", k), Strategy: s, LatencyMs: e.lats[k+1]})
	}
	for k := range houses { // the network (tune --jitter / --clock-skew, card #139); none by default
		if k < len(e.skews) {
			houses[k].ClockSkewMs = e.skews[k]
		}
		if k < len(e.jits) {
			houses[k].JitterMs = e.jits[k]
		}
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
	res, err := sim.Run(e.m, e.cfg, seated, sim.Options{Seed: e.seed, MapVisible: e.room.Visible || forceMapVisible, HideTicks: e.hide,
		JitterMs: netJitterMs})
	if err != nil {
		return outcome{}, fmt.Errorf("room %s, map %s: %w", e.room.Name, e.m.Name, err)
	}
	if diagReport != nil {
		if r, ok := us.(core.Reporter); ok {
			diagReport(r.Report())
		}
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
	o := outcome{ratio: ratio, rank: me.Rank, score: me.Score, dnq: me.Class != "", store: me.Stores, best: best}
	for _, st := range me.StoreList {
		o.shares = append(o.shares, st.Customers)
		o.paid = append(o.paid, st.Paid)
	}
	return o, nil
}

// summarize: the objective 0.7 × mean ratio + 0.3 × mean of the worst 10 % − DNQ rate.
func summarize(outs []outcome) evalResult {
	var r evalResult
	if len(outs) == 0 {
		return r
	}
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

// groupKeys: the room, each "/" part of its name (mix, preset, T for the finals rooms), and train/held-out maps.
func groupKeys(e *episode) []string {
	keys := []string{"ALL"}
	parts := strings.Split(e.room.Name, "/")
	if len(parts) > 1 {
		for _, p := range parts {
			keys = append(keys, "  "+p)
		}
	}
	if e.mapTag != "" {
		keys = append(keys, "  "+e.mapTag)
	}
	return append(keys, e.room.Name)
}

// abRow is the paired difference B − A over a group of episodes.
type abRow struct {
	key              string
	n                int
	ratioA, ratioB   float64
	dRatio, dRatioCI float64
	dRank, dRankCI   float64
	winA, winB       float64
	dnqA, dnqB       float64
	objA, objB       float64
}

func abTable(eps []*episode, a, b []outcome) []abRow {
	idx := map[string][]int{}
	var keys []string
	for i, e := range eps {
		for _, k := range groupKeys(e) {
			if _, ok := idx[k]; !ok {
				keys = append(keys, k)
			}
			idx[k] = append(idx[k], i)
		}
	}
	// ALL, then the axes (indented keys) in order of appearance, then the rooms sorted by name.
	sort.SliceStable(keys, func(x, y int) bool {
		rank := func(k string) int {
			switch {
			case k == "ALL":
				return 0
			case strings.HasPrefix(k, "  "):
				return 1
			}
			return 2
		}
		rx, ry := rank(keys[x]), rank(keys[y])
		if rx != ry {
			return rx < ry
		}
		if rx == 2 {
			return keys[x] < keys[y]
		}
		return false
	})
	var rows []abRow
	for _, k := range keys {
		is := idx[k]
		var oa, ob []outcome
		var dr, dk []float64
		for _, i := range is {
			oa, ob = append(oa, a[i]), append(ob, b[i])
			dr = append(dr, b[i].ratio-a[i].ratio)
			dk = append(dk, float64(b[i].rank-a[i].rank))
		}
		sa, sb := summarize(oa), summarize(ob)
		r := abRow{key: k, n: len(is), ratioA: sa.MeanRatio, ratioB: sb.MeanRatio, winA: sa.WinRate, winB: sb.WinRate,
			dnqA: sa.DNQ, dnqB: sb.DNQ, objA: sa.Objective, objB: sb.Objective}
		r.dRatio, r.dRatioCI = meanCI(dr)
		r.dRank, r.dRankCI = meanCI(dk)
		rows = append(rows, r)
	}
	return rows
}

// printAB prints the paired comparison B − A per group; a * marks a difference whose 95 % CI excludes 0.
func printAB(eps []*episode, a, b []outcome, la, lb string) {
	fmt.Printf("\npaired %s − %s on %d episodes (ratio = our score / best rival's; ± = 95%% CI of the paired mean)\n", lb, la, len(eps))
	fmt.Printf("%-26s %5s %7s %7s %16s %14s %13s %11s %13s\n", "group", "n", "ratioA", "ratioB", "Δratio", "Δrank", "win% A→B", "dnq% A→B", "obj A→B")
	for _, r := range abTable(eps, a, b) {
		mark := " "
		if r.n > 1 && math.Abs(r.dRatio) > r.dRatioCI {
			mark = "*"
		}
		fmt.Printf("%-26s %5d %7.3f %7.3f %+7.3f ±%6.3f%s %+6.2f ±%5.2f %5.1f→%5.1f %4.1f→%4.1f %6.3f→%6.3f\n",
			r.key, r.n, r.ratioA, r.ratioB, r.dRatio, r.dRatioCI, mark, r.dRank, r.dRankCI,
			100*r.winA, 100*r.winB, 100*r.dnqA, 100*r.dnqB, r.objA, r.objB)
	}
}

func meanCI(x []float64) (float64, float64) {
	if len(x) == 0 {
		return 0, 0
	}
	m := 0.0
	for _, v := range x {
		m += v
	}
	m /= float64(len(x))
	if len(x) < 2 {
		return m, 0
	}
	ss := 0.0
	for _, v := range x {
		ss += (v - m) * (v - m)
	}
	return m, 1.96 * math.Sqrt(ss/float64(len(x)-1)/float64(len(x)))
}
