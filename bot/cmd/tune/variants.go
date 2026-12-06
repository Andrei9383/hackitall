package main

import (
	"encoding/json"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"hackitall/bot/internal/core"
)

// Card #139: tune --variants. Play several spice parameter files as house "us" on the same held-out episodes (one
// job pool) and print, per room and per axis of the room names, every variant's paired TOTAL-score change against
// the first one with a 95 % interval over episodes: what the standings sum. Also mean rank, DNQ, win rate and the
// tails (games where a variant scores below 0.75x the reference in the same episode, and the reverse). One
// VARIANT_EP line per episode (scores, ranks, DNQ of every variant) lets shards and game lengths be pooled
// offline (bot/tune/gauntlet/agg.py). card/123's --compare is the transposed design (fixed us, opponent files).

// variant is one entry of --variants: a label and the parameters it plays (the base with the file's fields on top).
type variant struct {
	label, file string
	params      map[string]any
}

// parseVariants reads --variants: entries separated by + or , (a lab grid value cannot hold a comma), each
// "[label=]path" or "base" (the --base parameters themselves). A file may be partial: its fields go on top of
// the base. The label defaults to the file name without extension.
func parseVariants(spec string, base map[string]any) ([]variant, error) {
	var out []variant
	seen := map[string]bool{}
	for _, part := range strings.FieldsFunc(spec, func(r rune) bool { return r == ',' || r == '+' }) {
		part = strings.TrimSpace(part)
		label, file, ok := strings.Cut(part, "=")
		if !ok {
			file = part
			label = strings.TrimSuffix(filepath.Base(file), filepath.Ext(file))
		}
		p := map[string]any{}
		if file != "base" {
			if fm := readJSONMap(file); fm["_strategy"] != nil { // card #142: another strategy in our seat, its own params
				if seen[label] {
					return nil, fmt.Errorf("--variants: label %q twice", label)
				}
				seen[label] = true
				out = append(out, variant{label: label, file: file, params: fm})
				continue
			}
		}
		for k, v := range base {
			p[k] = v
		}
		if file != "base" {
			if _, err := os.Stat(findFile(file)); err != nil { // readJSONMap reads a missing file as {}
				return nil, fmt.Errorf("--variants %s: %w", part, err)
			}
			for k, v := range readJSONMap(file) {
				p[k] = v
			}
		}
		if _, err := checkParams(p); err != nil {
			return nil, fmt.Errorf("--variants %s: %w", part, err)
		}
		if seen[label] {
			return nil, fmt.Errorf("--variants: label %q twice", label)
		}
		seen[label] = true
		out = append(out, variant{label: label, file: file, params: p})
	}
	if len(out) < 2 {
		return nil, fmt.Errorf("--variants wants at least two entries (the first is the reference)")
	}
	return out, nil
}

// runVariants plays every variant on eps and prints the tables, the per-episode lines and LAB_METRIC lines.
func runVariants(vs []variant, eps []*episode, ev *evaluator, info map[string]any) error {
	cands := make([]json.RawMessage, len(vs))
	for i, v := range vs {
		cands[i] = raw(v.params)
	}
	outs, err := ev.run(cands, eps)
	if err != nil {
		return err
	}
	labels := make([]string, len(vs))
	files := make([]string, len(vs))
	for i, v := range vs {
		labels[i], files[i] = v.label, v.file
	}
	info["labels"], info["files"] = labels, files
	b, _ := json.Marshal(info)
	fmt.Printf("VARIANTS %s\n", b)
	printVariants(labels, eps, outs)
	for k, e := range eps {
		ep := variantEp{Seed: e.seed, Room: e.room.Name, Map: e.m.Name, T: e.cfg.PlayingTicks, MedShare: medianShare(e.m)}
		for i := range vs {
			o := outs[i][k]
			d := 0
			if o.dnq {
				d = 1
			}
			ep.Score = append(ep.Score, o.score)
			ep.Rank = append(ep.Rank, o.rank)
			ep.DNQ = append(ep.DNQ, d)
			ep.Stores = append(ep.Stores, o.store)
			ep.Shares = append(ep.Shares, o.shares)
			ep.Paid = append(ep.Paid, o.paid)
			ep.Best = append(ep.Best, o.best)
		}
		b, _ := json.Marshal(ep)
		fmt.Printf("VARIANT_EP %s\n", b)
	}
	return nil
}

// variantEp is one VARIANT_EP line: an episode and every variant's result in it (in --variants order).
type variantEp struct {
	Seed   int64   `json:"seed"`
	Room   string  `json:"room"`
	Map    string  `json:"map"`
	T      int     `json:"t"`
	Score  []int64 `json:"score"`
	Rank   []int   `json:"rank"`
	DNQ    []int   `json:"dnq"`
	Stores []int   `json:"stores"` // stores held at the end
	// Shares / Paid: per variant, the customer share and the auction price of each store held at the end;
	// MedShare: the median customer share of the map's stores (a premium store: share well above it)
	Shares   [][]int   `json:"shares"`
	Paid     [][]int64 `json:"paid"`
	MedShare int       `json:"medShare"`
	// Best: per variant, the best qualified rival's score (margin = Score - Best; card #139)
	Best []int64 `json:"best"`
}

// pairedTotal: the change of the total, (sum b - sum a) / sum a, and the half-width of its 95 % interval from the
// per-episode differences (Student t), both as ratios.
func pairedTotal(a, b []float64) (float64, float64) {
	n := len(a)
	sa, sd := 0.0, 0.0
	for i := range a {
		sa += a[i]
		sd += b[i] - a[i]
	}
	if n == 0 || sa == 0 {
		return math.NaN(), math.NaN()
	}
	if n < 2 {
		return sd / sa, math.NaN()
	}
	m := sd / float64(n)
	ss := 0.0
	for i := range a {
		d := b[i] - a[i] - m
		ss += d * d
	}
	se := math.Sqrt(ss / float64(n-1) / float64(n))
	return sd / sa, tcrit95(n-1) * se * float64(n) / sa
}

// tcrit95 is the two-sided 95 % Student t quantile for df degrees of freedom (a table; 1.96 beyond 120).
func tcrit95(df int) float64 {
	tab := []struct {
		df int
		t  float64
	}{{1, 12.71}, {2, 4.30}, {3, 3.18}, {4, 2.78}, {5, 2.57}, {6, 2.45}, {7, 2.36}, {8, 2.31}, {9, 2.26}, {10, 2.23},
		{12, 2.18}, {15, 2.13}, {20, 2.09}, {25, 2.06}, {30, 2.04}, {40, 2.02}, {60, 2.00}, {120, 1.98}}
	for _, r := range tab {
		if df <= r.df {
			return r.t
		}
	}
	return 1.96
}

// variantKeys: ALL, each "/" part of a room name with more than one part (an axis, indented), the room.
func variantKeys(e *episode) []string {
	keys := []string{"ALL"}
	if parts := strings.Split(e.room.Name, "/"); len(parts) > 1 {
		for _, p := range parts {
			keys = append(keys, "  "+p)
		}
	}
	return append(keys, e.room.Name)
}

// vRow is one variant in one group of episodes; d* against the reference (variant 0) in the same episodes.
type vRow struct {
	n                 int
	score, rank       float64
	win, dnq          float64
	dTotal, dTotalCI  float64
	tailLow, tailHigh int
}

func variantRows(idx []int, outs [][]outcome) []vRow {
	rows := make([]vRow, len(outs))
	ref := make([]float64, len(idx))
	for j, i := range idx {
		ref[j] = float64(outs[0][i].score)
	}
	for v := range outs {
		r := vRow{n: len(idx)}
		xs := make([]float64, len(idx))
		for j, i := range idx {
			o := outs[v][i]
			xs[j] = float64(o.score)
			r.score += xs[j]
			r.rank += float64(o.rank)
			if o.rank == 1 {
				r.win++
			}
			if o.dnq {
				r.dnq++
			}
			if xs[j] < 0.75*ref[j] {
				r.tailLow++
			}
			if ref[j] < 0.75*xs[j] {
				r.tailHigh++
			}
		}
		if n := float64(len(idx)); n > 0 {
			r.score /= n
			r.rank /= n
			r.win /= n
			r.dnq /= n
		}
		r.dTotal, r.dTotalCI = pairedTotal(ref, xs)
		rows[v] = r
	}
	return rows
}

func printVariants(labels []string, eps []*episode, outs [][]outcome) {
	idx := map[string][]int{}
	var keys []string
	for i, e := range eps {
		for _, k := range variantKeys(e) {
			if _, ok := idx[k]; !ok {
				keys = append(keys, k)
			}
			idx[k] = append(idx[k], i)
		}
	}
	// ALL, then the axes in order of appearance, then the rooms by name (as the --eval table).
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
		return rx == 2 && keys[x] < keys[y]
	})
	fmt.Printf("\nvariants on %d held-out episodes (the same games for every variant); reference = %s\n", len(eps), labels[0])
	fmt.Printf("Δtotal = (sum variant - sum reference) / sum reference over the group's episodes, ± its 95 %% interval " +
		"(Student t over episodes; * = excludes 0); tails = games below 0.75x the reference / reference below 0.75x it\n")
	w := 12
	for _, l := range labels {
		if len(l) > w {
			w = len(l)
		}
	}
	worst := make([]float64, len(labels)) // the lowest room upper bound (a room significantly worse if < 0)
	for v := range worst {
		worst[v] = math.Inf(1)
	}
	for _, key := range keys {
		rows := variantRows(idx[key], outs)
		fmt.Printf("\n[%s] n=%d\n%-*s %11s %6s %6s %6s %17s %6s %6s\n", strings.TrimSpace(key), len(idx[key]), w, "variant",
			"score", "rank", "win%", "dnq%", "Δtotal% ±95%", "tail-", "tail+")
		for v, r := range rows {
			d := "ref"
			if v > 0 {
				mark := " "
				if r.n > 1 && math.Abs(r.dTotal) > r.dTotalCI {
					mark = "*"
				}
				d = fmt.Sprintf("%+6.2f ±%5.2f%s", 100*r.dTotal, 100*r.dTotalCI, mark)
				if !strings.HasPrefix(key, " ") && key != "ALL" && r.dTotal+r.dTotalCI < worst[v] {
					worst[v] = r.dTotal + r.dTotalCI
				}
			}
			fmt.Printf("%-*s %11.0f %6.2f %6.1f %6.1f %17s %6d %6d\n", w, labels[v], r.score, r.rank, 100*r.win, 100*r.dnq, d,
				r.tailLow, r.tailHigh)
			if key == "ALL" {
				m := metricName(labels[v])
				fmt.Printf("LAB_METRIC score_%s=%.0f\nLAB_METRIC dnq_%s=%.4f\n", m, r.score, m, r.dnq)
				if v > 0 {
					fmt.Printf("LAB_METRIC total_%s=%.4f\nLAB_METRIC total_%s_lo=%.4f\nLAB_METRIC total_%s_hi=%.4f\n",
						m, r.dTotal, m, r.dTotal-r.dTotalCI, m, r.dTotal+r.dTotalCI)
				}
			}
		}
	}
	for v := 1; v < len(labels); v++ {
		fmt.Printf("LAB_METRIC worst_room_hi_%s=%.4f\n", metricName(labels[v]), worst[v])
	}
}

func metricName(s string) string {
	return strings.Map(func(r rune) rune {
		if r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '_' {
			return r
		}
		return '_'
	}, s)
}

// medianShare: the median over the map's stores of population of its zones / stores of each zone (the sim's
// StoreResult.Customers for every store, owned or not).
func medianShare(m core.MapDef) int {
	share := map[string]int{}
	for _, z := range m.Zones {
		for _, st := range z.Stores {
			share[st] += z.Population / len(z.Stores)
		}
	}
	v := make([]int, 0, len(m.Stores))
	for _, st := range m.Stores {
		v = append(v, share[st.Name])
	}
	if len(v) == 0 {
		return 0
	}
	sort.Ints(v)
	return v[len(v)/2]
}
