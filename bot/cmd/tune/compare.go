package main

import (
	"encoding/json"
	"fmt"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

// runCompare plays params (strategy tunedStrategy) as house "us" in each room file on the same held-out episodes
// and prints our paired total-score differences between the files, with 95 % CIs, plus the score of the watched
// opponents (--watch). The files must have the same structure (rooms, weights, suites, game lengths, house
// counts): only the opponents' strategies or parameter files may differ, so episode k is the same map, seating,
// seeds and latencies in every file (checked). Card #123: spice with a rival family at its defaults / tuned
// against the decoy / tuned against spice.
func runCompare(files []string, params json.RawMessage, n int, seed int64, maxTicks, heldMaps, workers int) error {
	if len(files) < 2 {
		return fmt.Errorf("--compare wants at least two room files")
	}
	sets := make([][]*episode, len(files))
	var all []*episode
	for i, f := range files {
		rooms, err := readRooms(f)
		if err != nil {
			return err
		}
		eps, err := makeEpisodes(rooms, n, seed*1_000_003+500_000, maxTicks, true, heldMaps)
		if err != nil {
			return fmt.Errorf("%s: %w", f, err)
		}
		if i > 0 {
			if err := samePairing(sets[0], eps); err != nil {
				return fmt.Errorf("%s vs %s: %w", files[0], f, err)
			}
		}
		sets[i] = eps
		all = append(all, eps...)
	}
	ev := &evaluator{workers: workers}
	start := time.Now()
	o, err := ev.run([]json.RawMessage{params}, all)
	if err != nil {
		return err
	}
	outs := make([][]outcome, len(files))
	for i := range files {
		outs[i] = o[0][i*n : (i+1)*n]
	}
	labels := make([]string, len(files))
	for i, f := range files {
		labels[i] = strings.TrimSuffix(filepath.Base(f), filepath.Ext(f))
	}
	printCompare(labels, sets[0], outs)
	printThroughput(ev, start)
	return nil
}

// compareFiles reads --compare: files separated by commas or + (a lab grid value cannot hold a comma), each one
// a path or a glob (expanded in sorted order; R0 sorts before lower-case labels).
func compareFiles(spec string) ([]string, error) {
	var out []string
	for _, part := range strings.FieldsFunc(spec, func(r rune) bool { return r == ',' || r == '+' }) {
		part = strings.TrimSpace(part)
		if !strings.ContainsAny(part, "*?[") {
			out = append(out, findFile(part))
			continue
		}
		dir, pat := filepath.Split(part)
		m, err := filepath.Glob(filepath.Join(findFile(filepath.Clean(dir)), pat))
		if err != nil {
			return nil, err
		}
		if len(m) == 0 {
			return nil, fmt.Errorf("--compare %s: no file matches", part)
		}
		sort.Strings(m)
		out = append(out, m...)
	}
	return out, nil
}

// samePairing: episode k of a and b is the same game but for the opponents' strategies.
func samePairing(a, b []*episode) error {
	if len(a) != len(b) {
		return fmt.Errorf("%d vs %d episodes", len(a), len(b))
	}
	for k := range a {
		x, y := a[k], b[k]
		switch {
		case x.seed != y.seed || x.room.Name != y.room.Name || x.m.Name != y.m.Name:
			return fmt.Errorf("episode %d: %s/%s vs %s/%s (rooms differ in structure)", k, x.room.Name, x.m.Name, y.room.Name, y.m.Name)
		case x.cfg != y.cfg || x.hide != y.hide || len(x.opps) != len(y.opps):
			return fmt.Errorf("episode %d (%s): settings or house count differ", k, x.room.Name)
		}
		for h := range x.seeds {
			if x.seeds[h] != y.seeds[h] || x.lats[h] != y.lats[h] {
				return fmt.Errorf("episode %d (%s): seeds or latencies differ", k, x.room.Name)
			}
		}
	}
	return nil
}

// cmpRow is one file in one group of episodes.
type cmpRow struct {
	n           int
	us, usCI    float64
	rank, dnq   float64
	watch, wdnq float64
	wrank       float64
	nw          int
}

func cmpSummary(o []outcome) cmpRow {
	var r cmpRow
	var s []float64
	for _, x := range o {
		s = append(s, float64(x.score))
		r.rank += float64(x.rank)
		if x.dnq {
			r.dnq++
		}
		r.watch += x.watch
		r.wdnq += x.wdnq
		r.wrank += x.wrank
		r.nw += x.nw
	}
	r.n = len(o)
	if r.n == 0 {
		return r
	}
	nf := float64(r.n)
	r.us, r.usCI = meanCI(s)
	r.rank /= nf
	r.dnq /= nf
	r.watch /= nf
	r.wdnq /= nf
	r.wrank /= nf
	return r
}

// printCompare: per group (ALL, then each room), each file's means, then every pair's paired difference.
func printCompare(labels []string, eps []*episode, outs [][]outcome) {
	idx := map[string][]int{"ALL": nil}
	keys := []string{"ALL"}
	for k, e := range eps {
		idx["ALL"] = append(idx["ALL"], k)
		if _, ok := idx[e.room.Name]; !ok {
			keys = append(keys, e.room.Name)
		}
		idx[e.room.Name] = append(idx[e.room.Name], k)
	}
	fmt.Printf("\nus = %s with --base, on %d held-out episodes per file (the same games in every file)\n", tunedStrategy, len(eps))
	if watchStrategy != "" {
		fmt.Printf("watch = mean score of the opponents running %s\n", watchStrategy)
	}
	for _, key := range keys {
		is := idx[key]
		pick := func(f int) []outcome {
			var o []outcome
			for _, k := range is {
				o = append(o, outs[f][k])
			}
			return o
		}
		fmt.Printf("\n[%s] n=%d\n%-28s %11s %9s %6s %6s %11s %6s %6s\n", key, len(is), "file", "us", "±95%", "rank", "dnq%", "watch", "wdnq%", "wrank")
		for f, l := range labels {
			r := cmpSummary(pick(f))
			fmt.Printf("%-28s %11.0f %9.0f %6.2f %6.1f %11.0f %6.1f %6.2f\n", l, r.us, r.usCI, r.rank, 100*r.dnq, r.watch, 100*r.wdnq, r.wrank)
			if key == "ALL" {
				fmt.Printf("LAB_METRIC us_%s=%.0f\n", metricName(l), r.us)
			}
		}
		fmt.Printf("%-40s %10s %9s %8s %11s %9s\n", "paired B − A", "Δus", "±95%", "Δus%", "Δwatch", "±95%")
		for a := range labels {
			for b := a + 1; b < len(labels); b++ {
				var du, dw []float64
				for _, k := range is {
					du = append(du, float64(outs[b][k].score-outs[a][k].score))
					dw = append(dw, outs[b][k].watch-outs[a][k].watch)
				}
				m, ci := meanCI(du)
				mw, ciw := meanCI(dw)
				base := cmpSummary(pick(a)).us
				mark := " "
				if len(du) > 1 && (m > ci || m < -ci) {
					mark = "*"
				}
				pct := 0.0
				if base != 0 {
					pct = 100 * m / base
				}
				fmt.Printf("%-40s %+10.0f %9.0f%s %+7.2f%% %+11.0f %9.0f\n", labels[b]+" − "+labels[a], m, ci, mark, pct, mw, ciw)
				if key == "ALL" {
					fmt.Printf("LAB_METRIC d_%s_vs_%s=%.0f\n", metricName(labels[b]), metricName(labels[a]), m)
				}
			}
		}
	}
	// Per-episode scores, one line per file, so runs can be pooled or re-analysed from the log alone.
	for f, l := range labels {
		us := make([]int64, len(eps))
		w := make([]int64, len(eps))
		for k := range eps {
			us[k] = outs[f][k].score
			w[k] = int64(outs[f][k].watch)
		}
		b, _ := json.Marshal(map[string]any{"file": l, "seeds": seedsOf(eps), "rooms": roomsOf(eps), "us": us, "watch": w})
		fmt.Printf("COMPARE_EPISODES %s\n", b)
	}
}

func seedsOf(eps []*episode) []int64 {
	s := make([]int64, len(eps))
	for k, e := range eps {
		s[k] = e.seed
	}
	return s
}

func roomsOf(eps []*episode) []string {
	s := make([]string, len(eps))
	for k, e := range eps {
		s[k] = e.room.Name
	}
	return s
}

func metricName(s string) string {
	return strings.Map(func(r rune) rune {
		if r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '_' {
			return r
		}
		return '_'
	}, s)
}
