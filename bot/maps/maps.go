// Package maps holds maps for the simulator: the organizers' Default map, and a hook for generated ones.
package maps

import (
	_ "embed"
	"encoding/json"
	"fmt"
	"os"

	"hackitall/bot/internal/core"
)

//go:embed default.json
var defaultJSON []byte

// Default is the organizers' local Default map (8 zones, 24 stores, 7 suppliers).
// The competition map is a different one: never tune against this map alone.
func Default() core.MapDef {
	var m core.MapDef
	if err := json.Unmarshal(defaultJSON, &m); err != nil {
		panic("maps: default.json: " + err.Error())
	}
	return m
}

// Load reads a map from a JSON file (a core.MapDef).
func Load(path string) (core.MapDef, error) {
	var m core.MapDef
	raw, err := os.ReadFile(path)
	if err != nil {
		return m, err
	}
	if err := json.Unmarshal(raw, &m); err != nil {
		return m, fmt.Errorf("%s: %w", path, err)
	}
	return m, nil
}

// Scenario, when set, makes a random map and game settings from a seed. The map generator package sets it
// in its init (and is linked through internal/all); until then the league plays on Default.
var Scenario func(seed int64) (core.MapDef, core.GameConfig)

// SuiteEntry is one map of the map suite (bot/internal/mapgen/suite.go), as the league needs it.
type SuiteEntry struct {
	Name  string
	Tags  []string
	Build func(variant int64) core.MapDef
}

// Suite, when set (by the map generator's init), selects suite maps by "all", tags or names.
var Suite func(sel string) ([]SuiteEntry, error)
