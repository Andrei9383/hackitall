// Package diverse builds Sunday-like rooms (card #105): per game, a field of houses that are all different,
// drawn without repeats from a weighted pool of real-rival ports, strong unknowns, LLM one-shots and weak or
// faulty bots; each seat's main continuous parameters jittered by ±10-20 %; a house count around 20 on the
// suite's maps; and per-house network classes (latency, jitter, clock skew).
//
// Our test rooms before it seated 4 identical copies of each LLM bot (identical bids collide), always exactly 20
// houses on 40 stores, no team that never connects, and the same network for everyone.
//
// Everything is a function of the game seed alone (Generate): both arms of an A/B meet the same field, and a
// game replays exactly. Who sits in "our" seat does not change the field.
//
// To add a strategy: one line in Pool (and its main knobs in Knobs, if it has tunable params). Pool entries whose
// strategy is not registered in the binary are skipped (Missing lists them), so a port can be listed before it
// lands.
package diverse

import (
	"encoding/json"
	"fmt"
	"math/rand"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"

	"hackitall/bot/internal/core"
)

// Groups and their share of the seats (renormalized over the groups that still have unseated candidates).
const (
	Rival  = "rival"  // ports of real rival teams' public bots
	Strong = "strong" // strong unknowns: frozen spice snapshots (old features off), new zoo families
	LLM    = "llm"    // one-shot bots an LLM writes from the manual
	Weak   = "weak"   // weak, faulty or absent teams
)

// GroupShare is each group's share of the field's seats.
var GroupShare = map[string]float64{Rival: 0.30, Strong: 0.25, LLM: 0.30, Weak: 0.15}

var groupOrder = []string{Rival, Strong, LLM, Weak}

// SetShares replaces GroupShare from "group:share+group:share..." (shares in any unit; a group left out keeps its
// share): rival:40+strong:0+llm:40+weak:20 seats no spice snapshot. For sensitivity runs; call before Generate.
func SetShares(spec string) error {
	next, err := ParseShares(spec)
	if err != nil {
		return err
	}
	for k, v := range next {
		GroupShare[k] = v
	}
	return nil
}

// ParseShares reads "group:share+..." over the current GroupShare and returns the normalized shares.
func ParseShares(spec string) (map[string]float64, error) {
	next := map[string]float64{}
	for k, v := range GroupShare {
		next[k] = v
	}
	for _, part := range strings.FieldsFunc(spec, func(r rune) bool { return r == '+' || r == ',' }) {
		k, v, ok := strings.Cut(strings.TrimSpace(part), ":")
		x, err := strconv.ParseFloat(v, 64)
		if _, known := GroupShare[k]; !ok || !known || err != nil || x < 0 {
			return nil, fmt.Errorf("room shares %q: want group:share with groups %v", part, groupOrder)
		}
		next[k] = x
	}
	sum := 0.0
	for _, v := range next {
		sum += v
	}
	if sum <= 0 {
		return nil, fmt.Errorf("room shares %q: all zero", spec)
	}
	for k, v := range next {
		next[k] = v / sum
	}
	return next, nil
}

// Cand is one pool entry: a strategy with an optional params file (relative to bot/), its group, and its
// weight within the group (0 = 1).
type Cand struct {
	Group  string
	Entry  string // strategy[@params/file.json]
	Weight float64
}

// Pool: every (strategy, params) pair a diverse room may seat, at most once per game.
var Pool = []Cand{
	// real-rival ports (~30 %): covaliu (cards #75/#89/#103) and its likely Sunday variants, gta67 v1/v2 (#76/#88),
	// rusher (#99); ra7van (#102) is picked up when it is registered.
	{Rival, "covaliu", 2},
	{Rival, "covaliu-notoken", 1},
	{Rival, "covaliu-opentok", 1},
	{Rival, "covaliu-open", 0.5},
	{Rival, "covaliu-8a00", 0.5},
	{Rival, "covaliu-agg", 0.5},
	{Rival, "covaliu-cons", 0.5},
	{Rival, "covaliu-zone", 0.5},
	{Rival, "covaliu-maxwant", 0.5},
	{Rival, "covaliu-late", 0.5},
	{Rival, "covaliu-13e4", 1},        // their 13e49ff default (card #89); covaliu = c4d3c06 since #103
	{Rival, "covaliu-open2", 1},       // #103: OpenOnly on the new default
	{Rival, "covaliu-hard", 0.5},      // #103 archetypes
	{Rival, "covaliu-snipermax", 0.5}, //
	{Rival, "covaliu-opengreedy", 0.5},
	{Rival, "covaliu-twofast", 0.5},
	{Rival, "covaliu@params/zoo/covaliu-p1.json", 0.5},
	{Rival, "covaliu@params/zoo/covaliu-p2.json", 0.5},
	{Rival, "gta67", 1},
	{Rival, "gta67@params/zoo/gta67-late.json", 0.5},
	{Rival, "gta67@params/zoo/gta67-undercut.json", 0.5},
	{Rival, "gta67-v2", 1.5},
	{Rival, "gta67-v2-auc", 1},
	{Rival, "gta67-v2@params/zoo/gta67-v2-cool.json", 0.5},
	{Rival, "gta67-v2@params/zoo/gta67-v2-hot.json", 0.5},
	{Rival, "rusher", 1.5},
	{Rival, "rusher@params/zoo/rusher-mild.json", 1},
	{Rival, "ra7van", 2},    // card #102
	{Rival, "ra7van-r2", 1}, // card #102

	// strong unknowns (~25 %): spice with a past feature switched off (a strong team one day behind us), and
	// card #106's families when they land.
	{Strong, "spice@params/guard-off.json", 1},
	{Strong, "spice@params/guard.json", 1},
	{Strong, "spice@params/auction-v2-off.json", 1},
	{Strong, "spice@params/pricing-v2-off.json", 1},
	{Strong, "spice@params/supply-v2-off.json", 1},
	{Strong, "spice@params/polish-63-off.json", 1},
	{Strong, "spice@params/snipe-tail-off.json", 1},
	{Strong, "spice@params/c4-ht250.json", 1},
	{Strong, "barbell", 1},          // card #106
	{Strong, "rusher-spice", 1},     // card #106
	{Strong, "drill-cartel", 1},     // card #106
	{Strong, "delayed-dump-pin", 1}, // card #106

	// LLM one-shots (~30 %)
	{LLM, "vanilla-gemini-v3", 1.5},
	{LLM, "vanilla-gemini-v2", 1.5},
	{LLM, "vanilla-opus-v3", 1.5},
	{LLM, "vanilla-opus-v2", 1.5},
	{LLM, "vanilla-gemini", 0.7},
	{LLM, "vanilla-opus", 0.7},
	{LLM, "creeper", 1},
	{LLM, "capholder", 1},
	{LLM, "profitmax", 0.7},
	{LLM, "scavenger", 0.7},
	{LLM, "driver", 0.5},
	{LLM, "slotcount", 0.5},
	{LLM, "pairzone", 0.5},
	{LLM, "monopolist", 0.5},

	// weak, faulty or absent (~15 %)
	{Weak, "faulty-crash", 1},
	{Weak, "faulty-onestore", 1},
	{Weak, "faulty-noserve", 1},
	{Weak, "faulty-timeout", 1},
	{Weak, "ref", 1},
	{Weak, "whale", 1},
	{Weak, "absent", 0.7}, // a team that never connects (absent.go)
	{Weak, "idle", 0.5},   // takes two stores at the minimum, never stocks
	{Weak, "sniper", 0.5},
	{Weak, "filler", 0.5},
}

// HouseCounts: the house count of a game is drawn from these (40-store maps: 16-18 leave stores unsold, 22-24
// leave houses short of slots, DNQ risk).
var HouseCounts = []int{16, 18, 20, 20, 20, 22, 24}

// NetClass is a kind of team network: one-way latency drawn in [LatMin, LatMax] ms, message jitter JitterMs.
type NetClass struct {
	Share          float64
	LatMin, LatMax int64
	JitterMs       int64
}

// NetClasses: 60 % good networks, 30 % slow ones, 10 % bad ones.
var NetClasses = []NetClass{{0.6, 20, 80, 15}, {0.3, 80, 180, 60}, {0.1, 150, 300, 120}}

// SkewMs: each house's estimate of the server clock is off by up to this many ms (uniform ±).
const SkewMs = 25

// Rooms: the diverse room names and the map suite each plays.
var Rooms = map[string]string{"diverse-finals40": "finals40", "diverse-likely": "likely"}

// Suite returns the map suite of a diverse room name.
func Suite(room string) (string, bool) {
	s, ok := Rooms[room]
	return s, ok
}

// Net is one house's network.
type Net struct {
	Class                     int
	LatencyMs, JitterMs, Skew int64
}

// Seat is one house of the field.
type Seat struct {
	Name   string          // registered strategy
	Params json.RawMessage // its params after jitter (nil: the strategy's defaults)
	Label  string          // the pool entry, for reports: name or name@file-stem
	Group  string
	Net
}

// Game is one game's room: house count, our network, and the other houses.
type Game struct {
	Houses int
	Us     Net
	Field  []Seat
}

type cand struct {
	Cand
	name, label string
	file        json.RawMessage
}

var (
	once    sync.Once
	active  []cand
	missing []string
	loadErr error
)

// load resolves the pool once: params files read, unregistered strategies skipped.
func load() {
	have := map[string]bool{}
	for _, n := range core.Names() {
		have[n] = true
	}
	for _, c := range Pool {
		name, file, hasFile := strings.Cut(c.Entry, "@")
		if !have[name] {
			missing = append(missing, c.Entry)
			continue
		}
		k := cand{Cand: c, name: name, label: name}
		if k.Weight <= 0 {
			k.Weight = 1
		}
		if hasFile {
			b, err := os.ReadFile(FindFile(file))
			if err != nil {
				loadErr = fmt.Errorf("diverse pool %s: %w", c.Entry, err)
				return
			}
			k.file = b
			k.label = name + "@" + strings.TrimSuffix(filepath.Base(file), ".json")
		}
		if _, err := core.New(k.name, k.file, 1); err != nil {
			loadErr = fmt.Errorf("diverse pool %s: %w", c.Entry, err)
			return
		}
		active = append(active, k)
	}
}

// Active lists the labels of the pool entries this binary can seat, by group.
func Active() (map[string][]string, error) {
	once.Do(load)
	out := map[string][]string{}
	for _, c := range active {
		out[c.Group] = append(out[c.Group], c.label)
	}
	return out, loadErr
}

// Missing lists the pool entries whose strategy is not registered in this binary.
func Missing() []string {
	once.Do(load)
	return append([]string(nil), missing...)
}

// seedSalt keeps the room's random stream apart from the game's other uses of its seed.
const seedSalt = 0x105d17e75e

// Generate draws game `seed`'s room with GroupShare. Deterministic: the same seed (and pool) gives the same room.
func Generate(seed int64) (Game, error) { return GenerateShares(seed, GroupShare) }

// GenerateShares draws game `seed`'s room with the given group shares (ParseShares).
func GenerateShares(seed int64, shares map[string]float64) (Game, error) {
	once.Do(load)
	if loadErr != nil {
		return Game{}, loadErr
	}
	rng := rand.New(rand.NewSource(seed ^ seedSalt))
	g := Game{Houses: HouseCounts[rng.Intn(len(HouseCounts))]}
	g.Us = drawNet(rng)
	left := map[string][]int{}
	for i, c := range active {
		left[c.Group] = append(left[c.Group], i)
	}
	used := map[int]bool{}
	for k := 0; k < g.Houses-1; k++ {
		grp := pickGroup(rng, left, shares)
		var i int
		if grp == "" { // every candidate seated: repeat one (its jitter still makes it another house)
			i = rng.Intn(len(active))
		} else {
			i = pickCand(rng, left[grp])
			left[grp] = remove(left[grp], i)
		}
		used[i] = true
		c := active[i]
		params, err := Jitter(c.name, c.file, rng)
		if err != nil {
			return Game{}, fmt.Errorf("diverse seat %s: %w", c.label, err)
		}
		g.Field = append(g.Field, Seat{Name: c.name, Params: params, Label: c.label, Group: c.Group, Net: drawNet(rng)})
	}
	return g, nil
}

func pickGroup(rng *rand.Rand, left map[string][]int, shares map[string]float64) string {
	total := 0.0
	for _, grp := range groupOrder {
		if len(left[grp]) > 0 {
			total += shares[grp]
		}
	}
	if total <= 0 {
		return ""
	}
	x := rng.Float64() * total
	last := ""
	for _, grp := range groupOrder {
		if len(left[grp]) == 0 {
			continue
		}
		last = grp
		if x < shares[grp] {
			return grp
		}
		x -= shares[grp]
	}
	return last
}

func pickCand(rng *rand.Rand, idx []int) int {
	total := 0.0
	for _, i := range idx {
		total += active[i].Weight
	}
	x := rng.Float64() * total
	for _, i := range idx {
		if x < active[i].Weight {
			return i
		}
		x -= active[i].Weight
	}
	return idx[len(idx)-1]
}

func remove(idx []int, v int) []int {
	out := idx[:0:0]
	for _, i := range idx {
		if i != v {
			out = append(out, i)
		}
	}
	return out
}

func drawNet(rng *rand.Rand) Net {
	x := rng.Float64()
	k := len(NetClasses) - 1
	for i, c := range NetClasses {
		if x < c.Share {
			k = i
			break
		}
		x -= c.Share
	}
	c := NetClasses[k]
	return Net{Class: k, LatencyMs: c.LatMin + rng.Int63n(c.LatMax-c.LatMin+1), JitterMs: c.JitterMs,
		Skew: rng.Int63n(2*SkewMs+1) - SkewMs}
}

// FindFile resolves a path given relative to bot/ (params/x.json) from the working directory, the repo root or
// any directory below them.
func FindFile(path string) string {
	if filepath.IsAbs(path) {
		return path
	}
	if _, err := os.Stat(path); err == nil {
		return path
	}
	dir, _ := os.Getwd()
	for dir != "" {
		for _, p := range []string{filepath.Join(dir, path), filepath.Join(dir, "bot", path)} {
			if _, err := os.Stat(p); err == nil {
				return p
			}
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			break
		}
		dir = parent
	}
	return path
}

// sortedLabels is for stable printing.
func sortedLabels(m map[string][]string) []string {
	var out []string
	for _, v := range m {
		out = append(out, v...)
	}
	sort.Strings(out)
	return out
}

// Describe is one line about the pool for a run's header: active entries per group and the missing ones.
func Describe() string {
	a, err := Active()
	if err != nil {
		return "diverse pool: " + err.Error()
	}
	var parts []string
	for _, grp := range groupOrder {
		parts = append(parts, fmt.Sprintf("%s %d (%.0f %%)", grp, len(a[grp]), 100*GroupShare[grp]))
	}
	s := fmt.Sprintf("diverse pool: %d entries: %s; houses %v; net classes %v, skew ±%d ms", len(sortedLabels(a)),
		strings.Join(parts, ", "), HouseCounts, NetClasses, SkewMs)
	if m := Missing(); len(m) > 0 {
		s += "; not registered (skipped): " + strings.Join(m, ", ")
	}
	return s
}
