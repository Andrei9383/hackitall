package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"strings"

	"hackitall/bot/internal/core"
)

// Dim is one tuned parameter: a field of spice.Params (JSON name) and its search box.
type Dim struct {
	Name string  `json:"name"`
	Min  float64 `json:"min"`
	Max  float64 `json:"max"`
	Kind string  `json:"kind"` // float, int, bool
	Why  string  `json:"why,omitempty"`
}

// spaceFile is the search space on disk: {"note": "...", "dims": [...]} (or just the list of dims).
type spaceFile struct {
	Note string `json:"note,omitempty"`
	Dims []Dim  `json:"dims"`
}

// loadSpace reads a space file strictly: an unknown key in a dim (a typo such as "mim") is an error.
func loadSpace(path string) ([]Dim, error) {
	b, err := os.ReadFile(findFile(path))
	if err != nil {
		return nil, fmt.Errorf("search space: %w", err)
	}
	b = bytes.TrimSpace(b)
	dec := json.NewDecoder(bytes.NewReader(b))
	dec.DisallowUnknownFields()
	var dims []Dim
	if len(b) > 0 && b[0] == '[' {
		err = dec.Decode(&dims)
	} else {
		var f spaceFile
		err = dec.Decode(&f)
		dims = f.Dims
	}
	if err != nil {
		return nil, fmt.Errorf("search space %s: %w", path, err)
	}
	if len(dims) == 0 {
		return nil, fmt.Errorf("search space %s: no dims", path)
	}
	return dims, nil
}

// checkSpace fails before the search starts if a dim is malformed or names a value spice refuses: an unknown
// field (spice.ParseParams rejects it), a box outside what spice accepts, a bool box on a number field...
// Every dim is tried at its min, inside and at its max with the others at the base, so the error names the culprit.
func checkSpace(space []Dim, base map[string]any) error {
	if _, err := core.New(tunedStrategy, raw(base), 1); err != nil {
		return fmt.Errorf("base parameters: %w", err)
	}
	seen := map[string]bool{}
	for i, d := range space {
		switch {
		case d.Name == "":
			return fmt.Errorf("search space: dim %d has no name", i+1)
		case seen[d.Name]:
			return fmt.Errorf("search space: %q twice", d.Name)
		case d.Kind != "float" && d.Kind != "int" && d.Kind != "bool":
			return fmt.Errorf("search space: %q: kind %q (want float, int or bool)", d.Name, d.Kind)
		case d.Kind != "bool" && !(d.Min < d.Max):
			return fmt.Errorf("search space: %q: min %v must be below max %v", d.Name, d.Min, d.Max)
		case math.IsNaN(d.Min) || math.IsInf(d.Min, 0) || math.IsNaN(d.Max) || math.IsInf(d.Max, 0):
			return fmt.Errorf("search space: %q: bad box", d.Name)
		}
		seen[d.Name] = true
	}
	x0 := make([]float64, len(space))
	for i, d := range space {
		x0[i] = normalize(d, base[d.Name])
	}
	try := func(x []float64, what string) error {
		if _, err := core.New(tunedStrategy, raw(merge(base, space, x)), 1); err != nil {
			return fmt.Errorf("search space: %s: %w", what, err)
		}
		return nil
	}
	if err := try(x0, "the base point"); err != nil {
		return err
	}
	for i, d := range space {
		for _, end := range []float64{0, 0.3737, 1} { // the inside point catches "float" on an integer field
			x := append([]float64(nil), x0...)
			x[i] = end
			if err := try(x, fmt.Sprintf("%q at %v", d.Name, valueAt(d, end))); err != nil {
				return err
			}
		}
	}
	return nil
}

func valueAt(d Dim, x float64) any {
	switch d.Kind {
	case "bool":
		return x >= 0.5
	case "int":
		return math.Round(d.Min + x*(d.Max-d.Min))
	}
	return d.Min + x*(d.Max-d.Min)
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
		if d.Kind == "bool" {
			return 0.5
		}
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

// findFile resolves a path given from the repo root (bot/tune/x.json), from bot/ (tune/x.json, where the lab
// runs the tuner) or from a package directory (tests): the first that exists, else the path as given.
func findFile(p string) string {
	if p == "" || filepath.IsAbs(p) {
		return p
	}
	cands := []string{p}
	if t := strings.TrimPrefix(p, "bot/"); t != p {
		cands = append(cands, t)
	} else {
		cands = append(cands, filepath.Join("bot", p))
	}
	for up := 0; up <= 4; up++ {
		for _, c := range cands {
			q := filepath.Join(strings.Repeat("../", up), c)
			if _, err := os.Stat(q); err == nil {
				return q
			}
		}
	}
	return p
}
