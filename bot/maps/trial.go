package maps

import (
	"embed"
	"encoding/json"
	"fmt"
	"sort"
	"strings"

	"hackitall/bot/internal/core"
)

// The organizers' trial server maps (card #128, 2026-12-05), converted from their admin export by
// arena/trial/world2map.py: <name>.json is the map, <name>.config.json the settings of the trial game played on it
// (absent for the maps no exported game played: m2, m3).
//
//go:embed trial/*.json
var trialFS embed.FS

// TrialMap is one converted trial map.
type TrialMap struct {
	File   string // t40a, t40c, default-trial, m2, m3
	Map    core.MapDef
	Config *core.GameConfig // the trial game's settings; nil when no exported game was played on it
}

// Trial returns every trial map, sorted by file name.
func Trial() []TrialMap {
	ents, err := trialFS.ReadDir("trial")
	if err != nil {
		panic("maps: trial: " + err.Error())
	}
	var out []TrialMap
	for _, e := range ents {
		n := e.Name()
		if !strings.HasSuffix(n, ".json") || strings.HasSuffix(n, ".config.json") {
			continue
		}
		t := TrialMap{File: strings.TrimSuffix(n, ".json")}
		raw, _ := trialFS.ReadFile("trial/" + n)
		if err := json.Unmarshal(raw, &t.Map); err != nil {
			panic(fmt.Sprintf("maps: trial/%s: %v", n, err))
		}
		if raw, err := trialFS.ReadFile("trial/" + t.File + ".config.json"); err == nil {
			var c struct {
				Config core.GameConfig `json:"config"`
			}
			if err := json.Unmarshal(raw, &c); err != nil {
				panic(fmt.Sprintf("maps: trial/%s.config.json: %v", t.File, err))
			}
			t.Config = &c.Config
		}
		out = append(out, t)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].File < out[j].File })
	return out
}

// TrialByFile finds a trial map by its file name (t40a, t40c, default-trial, m2, m3).
func TrialByFile(file string) (TrialMap, bool) {
	for _, t := range Trial() {
		if t.File == file {
			return t, true
		}
	}
	return TrialMap{}, false
}
