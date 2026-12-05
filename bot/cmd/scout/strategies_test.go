package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"hackitall/bot/internal/core"
	"hackitall/bot/internal/scoutlog"
)

// Every whitelisted strategy builds with its defaults, refuses unknown params, and nothing else builds.
func TestStrategyWhitelist(t *testing.T) {
	for _, name := range strategies {
		st, err := buildStrategy(name, "", 3)
		if err != nil || st == nil {
			t.Fatalf("%s: %v", name, err)
		}
		var _ core.Strategy = st
		if _, err := buildStrategy(name, `{"noSuchKnob":1}`, 3); err == nil {
			t.Errorf("%s accepted an unknown param", name)
		}
		if _, err := buildStrategy(name, `{not json`, 3); err == nil {
			t.Errorf("%s accepted bad JSON", name)
		}
	}
	for _, name := range []string{"spice", "rusher", "dumper", "cornerer", "all", "vanilla-opus-v3", "", "DECOY"} {
		if _, err := buildStrategy(name, "", 1); err == nil {
			t.Errorf("%q built", name)
		}
	}
	for _, name := range []string{"prober", "dumper-window", "cornerer-window"} {
		st, _ := buildStrategy(name, "", 1)
		if _, ok := st.(marker); !ok {
			t.Errorf("%s keeps no marks", name)
		}
	}
}

func marks(recs []scoutlog.Record) []map[string]any {
	var out []map[string]any
	for _, r := range recs {
		if r.Kind == "meta" && r.Event == "mark" {
			var m map[string]any
			if json.Unmarshal(r.Data, &m) == nil {
				out = append(out, m)
			}
		}
	}
	return out
}

// Each whitelisted strategy plays a whole fake game through the driver: it acts (bids, prices, contracts), and no
// request carries a give-away word. The prober logs its caps, bids and overtakes; the window seats log both edges.
func TestEveryStrategyOnTheWire(t *testing.T) {
	params := map[string]string{
		"dumper-window":   `{"from":0.04,"to":0.10}`, // the fake game is 14 ticks; the estimate is 8 / 0.1 = 80
		"cornerer-window": `{"from":0.04,"to":0.10}`,
	}
	for _, name := range strategies {
		name := name
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			g := newFakeGame(t)
			recs := runFake(t, g, options{strategy: name, params: params[name], seed: 7, display: "Atlas Prime"})
			reqs := g.requests()
			auditWire(t, reqs)
			if countReq(reqs, "POST", "/auction/bid") == 0 {
				t.Errorf("%s never bid", name)
			}
			if countReq(reqs, "PUT", "/stores/") == 0 || countReq(reqs, "POST", "/contracts") == 0 {
				t.Errorf("%s never priced or signed", name)
			}
			ms := marks(recs)
			types := map[string]int{}
			edges := map[string]int{}
			for _, m := range ms {
				types[m["type"].(string)]++
				if m["type"] == "window" {
					edges[m["edge"].(string)]++
				}
				if m["house"] != g.me {
					t.Errorf("mark without its house: %v", m)
				}
			}
			switch name {
			case "prober":
				if types["cap"] == 0 || types["bid"] == 0 || types["overtaken"] == 0 || types["closed"] == 0 {
					t.Errorf("prober marks %v", types)
				}
			case "dumper-window", "cornerer-window":
				if edges["start"] != 1 || edges["end"] != 1 {
					t.Errorf("%s window edges %v (marks %v)", name, edges, types)
				}
				if name == "dumper-window" {
					// cheapest drill 20: the window price is ceil(20 x 1.08) = 22, the decoy's 34; back to 34 after
					var seq []string
					for _, r := range reqs {
						if r.Method == "PUT" && strings.HasSuffix(r.Path, "/pricing") {
							seq = append(seq, r.Body)
						}
					}
					all := strings.Join(seq, " ")
					i22, last34 := strings.Index(all, `"price":22`), strings.LastIndex(all, `"price":34`)
					if i22 < 0 || last34 < i22 {
						t.Errorf("price sequence %v", seq)
					}
				}
				if name == "cornerer-window" && types["corner"] == 0 {
					t.Errorf("no corner contract: %v", types)
				}
			}
			var start map[string]any
			for _, r := range recs {
				if r.Kind == "meta" && r.Event == "start" {
					_ = json.Unmarshal(r.Data, &start)
				}
			}
			if start["strategy"] != name || strings.Contains(strings.ToLower(start["mode"].(string)), "decoy") {
				t.Errorf("start record %v", start)
			}
		})
	}
}

// The example params files the seats launcher points at (arena/seat-params) build their strategies.
func TestSeatParamsExamples(t *testing.T) {
	files, _ := filepath.Glob("../../../arena/seat-params/*.json")
	if len(files) == 0 {
		t.Skip("no arena/seat-params next to this module")
	}
	for _, f := range files {
		data, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		name := strings.TrimSuffix(filepath.Base(f), ".json")
		if _, err := buildStrategy(name, string(data), 1); err != nil {
			t.Errorf("%s: %v", f, err)
		}
	}
}
