package main

import (
	"encoding/json"
	"sort"
	"strings"

	"hackitall/bot/internal/scoutlog"
)

// Several seats in one game (card #126) each write their own log. Merge puts them on one timeline: records in
// receive-time order, a stream event that several seats received (same event name and payload within dedupWindow
// ms) kept once, everything else kept (snapshots, our writes and marks belong to the seat that made them). It
// also returns our houses: every team a log's GET /teams/me named.

const dedupWindow = 5000

// Merge merges logs of the same game. The houses it returns are cleaned like every other string.
func Merge(logs [][]scoutlog.Record) ([]scoutlog.Record, []string) {
	var all []scoutlog.Record
	ours := map[string]bool{}
	for _, recs := range logs {
		for _, r := range recs {
			if r.Kind == "rest" && r.Path == "/teams/me" && r.Status/100 == 2 {
				var m scoutlog.TeamMe
				if json.Unmarshal(r.Data, &m) == nil && m.TeamName != "" {
					ours[Clean(m.TeamName)] = true
				}
			}
		}
		all = append(all, recs...)
	}
	sort.SliceStable(all, func(i, j int) bool { return all[i].T < all[j].T })
	out := all[:0:0]
	seen := map[string]int64{} // event + payload -> last receive time kept
	for _, r := range all {
		if r.Kind == "sse" && len(logs) > 1 {
			key := r.Event + "\x00" + string(r.Data)
			if t, ok := seen[key]; ok && r.T-t <= dedupWindow {
				continue
			}
			seen[key] = r.T
		}
		out = append(out, r)
	}
	var names []string
	for n := range ours {
		names = append(names, n)
	}
	sort.Strings(names)
	return out, names
}

// listFlag is a repeatable, comma-separated flag value.
type listFlag []string

func (l *listFlag) String() string { return strings.Join(*l, ",") }

func (l *listFlag) Set(v string) error {
	for _, x := range strings.Split(v, ",") {
		if x = strings.TrimSpace(x); x != "" {
			*l = append(*l, x)
		}
	}
	return nil
}
