package main

import (
	"encoding/json"
	"fmt"
	"math"
	"math/rand"
	"os"
	"sort"
	"strconv"
	"strings"

	"hackitall/bot/internal/core"
	"hackitall/bot/internal/mapgen"
	"hackitall/bot/internal/zoo/kit/diverse"
	"hackitall/bot/maps"
)

// Room is a belief about the other houses and the game.
type Room struct {
	Name      string             `json:"name"`
	Mix       map[string]float64 `json:"mix,omitempty"`    // strategy[@params.json] -> weight: opponents drawn at random
	Lineup    string             `json:"lineup,omitempty"` // fixed opponents instead: "strategy[@params.json]:count+…"
	Weight    float64            `json:"weight,omitempty"` // share of episodes (default 1)
	Config    map[string]any     `json:"config,omitempty"` // game setting overrides (core.GameConfig JSON names)
	Preset    string             `json:"preset,omitempty"` // finals | arena: the settings of league --preset (game length hidden)
	Map       string             `json:"map,omitempty"`    // a map JSON instead of scenarios
	Suite     string             `json:"suite,omitempty"`  // suite maps instead (mapgen --suite list); split train/held-out
	Houses    int                `json:"houses,omitempty"` // fixed house count (default: the lineup's, the scenario's, or 20)
	Ticks     []int              `json:"ticks,omitempty"`  // game lengths to rotate through (default: the scenario's)
	Visible   bool               `json:"mapVisible,omitempty"`
	HideTicks bool               `json:"hideTicks,omitempty"` // strategies are not told the game length (presets set it)
	// Diverse: diverse-finals40 | diverse-likely (card #105, bot/internal/zoo/kit/diverse): instead of a mix or a
	// lineup, each episode draws a Sunday-like field from its seed (house count, distinct jittered opponents and
	// their latencies; the per-house jitter and clock skew are not used by tune). Suite defaults to the room's.
	Diverse string `json:"diverse,omitempty"`
	Shares  string `json:"shares,omitempty"` // diverse: group shares, e.g. "rival:40+strong:0+llm:40+weak:20"
	// Trialfield: a trialfield room of league --room by name (card #132, bot/maps/trialrooms.go, e.g. trialfield-g3):
	// its field, suites and settings fill this room (name, weight and ticks given here are kept). Card #139.
	Trialfield string `json:"trialfield,omitempty"`
	// StoresPerHouse: trim every map of the room to round(x × houses) stores (card #139: the store-scarcity sweep),
	// dropping stores at random (seeded by the episode) but never a zone's last store while another will do.
	// 0 = the map as built. A map with fewer stores is kept as it is.
	StoresPerHouse float64 `json:"storesPerHouse,omitempty"`
	// Regime flips (card #139): TrialShift adds this to the first-store bid fractions of every trialfield opponent
	// ("trial-*": FracShift); Copycats replaces the last n seats of the lineup with spice at the default parameters.
	TrialShift float64 `json:"trialShift,omitempty"`
	Copycats   int     `json:"copycats,omitempty"`
}

// presets are league's --preset settings (bot/cmd/league): keep the two in step.
var presets = map[string]map[string]any{
	// arena/arena.py runs on the real engine: 2 s auction rounds, 200 ms ticks.
	"arena": {"auctionRoundDurationSeconds": 2, "tickIntervalMs": 200},
	// What the organizers announced for the finals (team/brief.md): SEQUENTIAL, 10 s rounds, 2 s ticks,
	// max 2 stores per team, 100,000 to start.
	"finals": {"auctionRoundDurationSeconds": 10, "tickIntervalMs": 2000, "auctionStrategy": "SEQUENTIAL",
		"auctionMaxStoresPerTeam": 2, "startingBalance": 100000},
}

// mixed15 is card #33's benchmark field (bench.py MIXED15: 20 houses, spice:2) with one spice seat taken by us.
const mixed15 = "spice:1+vanilla-gemini-v2:2+vanilla-opus-v2:2+vanilla-gemini:2+vanilla-opus:2+" +
	"sniper:1+whale:1+dumper:1+follower:1+halfres:1+bargain:1+flipper:1+filler:1+baseline:1+ref:1"

// finalsRooms: the finals as we believe them. finals40 maps (40 stores, 20 houses) × opponent mixes ×
// settings presets × game lengths; the game length is never told (as in the finals).
func finalsRooms() []*Room {
	// One seat for us (Sunday): every lineup has 19 other houses and at most a little spice self-play.
	mixes := []struct {
		name, lineup string
		w            float64
	}{
		{"mixed", "vanilla-gemini-v3:2+vanilla-gemini-v2:2+vanilla-opus-v3:2+vanilla-opus-v2:2+vanilla-gemini:1+vanilla-opus:1+" +
			"sniper:1+whale:1+dumper:1+follower:1+halfres:1+bargain:1+flipper:1+filler:1+ref:1", 3},
		{"strong", "vanilla-gemini-v3:4+vanilla-gemini-v2:4+vanilla-opus-v3:4+vanilla-opus-v2:4+vanilla-gemini:2+vanilla-opus:1", 3},
		{"shark", "whale:5+sniper:5+filler:5+vanilla-gemini:4", 1.5}, // aggressive bidders
		// rival team covaliu's public bot (cards #75, #89, #103): sealed 66k snipers on the top stores, no token bids
		// since their c4d3c06 (covaliu = their live default there: NoTokenBid + InferWeak), plus OpenOnly on that
		// default (their queue-c4 "opentok on new default") and their HardScarce knob (adopted-candidate on crowded maps)
		{"covaliu", "covaliu:2+covaliu-open2:1+covaliu-hard:1+vanilla-gemini-v3:3+vanilla-gemini-v2:3+vanilla-opus-v3:3+vanilla-opus-v2:3+vanilla-gemini:2+vanilla-opus:1", 1},
		{"adversarial", "kamikaze:2+blitz:2+pebble:2+cornerer:2+unpriced:2+vanilla-gemini-v2:5+vanilla-opus-v2:4", 1},
		{"selfplay", "spice:19", 0.5},
		// rival team GTA67's public bot (card #76): penny openings, +23% steps in the last second, a 1.31x last shot
		{"gta67", "gta67:2+vanilla-gemini-v3:4+vanilla-gemini-v2:3+vanilla-opus-v3:4+vanilla-opus-v2:3+vanilla-gemini:2+vanilla-opus:1", 1},
		// "buys everything at first" (card #99): a tuned early store rush; 1 copy -3..-5 %, 4 copies -7..-15 % for spice
		{"rusher", "rusher:2+vanilla-gemini-v3:4+vanilla-gemini-v2:3+vanilla-opus-v3:4+vanilla-opus-v2:3+vanilla-gemini:2+vanilla-opus:1", 1},
		// rival team Ra7van's public bot, fix-meci15 62ad816 (card #144; #118 had 4847a8f): MPC pricer, valuation v2,
		// big-store budget, amount_v2; costs spice -3.6 % on average over 10 cells vs -2.7 % for ra7van-v2 (one copy
		// finals40 -4.0 / likely -0.8 %, four copies -6.5 / -9.0 %)
		{"ra7van", "ra7van-v3-fix:2+vanilla-gemini-v3:4+vanilla-gemini-v2:3+vanilla-opus-v3:4+vanilla-opus-v2:3+vanilla-gemini:2+vanilla-opus:1", 1},
	}
	pres := []struct {
		name string
		w    float64
	}{{"finals", 3}, {"arena", 1}}
	lengths := []struct {
		t int
		w float64
	}{{50, 1}, {200, 1}, {500, 3}} // organizers: probably ~500 ticks
	var out []*Room
	for _, m := range mixes {
		for _, p := range pres {
			for _, l := range lengths {
				out = append(out, &Room{Name: fmt.Sprintf("%s/%s/T%d", m.name, p.name, l.t), Lineup: m.lineup,
					Weight: m.w * p.w * l.w, Preset: p.name, Suite: "finals40", Ticks: []int{l.t},
					Visible: true}) // the engine sends zones[].storeIds (#41): every store's zones are known
			}
		}
	}
	return out
}

// defaultRooms: rooms built from whatever strategies are registered (the zoo grows during the weekend).
func defaultRooms() []*Room {
	have := map[string]bool{}
	for _, n := range core.Names() {
		have[n] = true
	}
	pick := func(names ...string) map[string]float64 {
		m := map[string]float64{}
		for _, n := range names {
			if have[n] {
				m[n] = 1
			}
		}
		return m
	}
	var vanilla []string
	for n := range have {
		if strings.HasPrefix(n, "vanilla-") {
			vanilla = append(vanilla, n)
		}
	}
	all := map[string]float64{}
	for n := range have {
		if n != "spice" && n != "ref" {
			all[n] = 1
		}
	}
	rooms := []*Room{
		{Name: "vanilla", Mix: pick(vanilla...), Weight: 2},
		{Name: "mixed", Mix: all, Weight: 2},
		{Name: "aggressive", Mix: pick("whale", "flipper", "sniper", "filler")},
		{Name: "pricewar", Mix: pick("dumper", "follower", "halfres")},
		{Name: "selfplay", Mix: map[string]float64{"spice": 1}},
		{Name: "baseline", Mix: pick("baseline")},
	}
	var out []*Room
	for _, r := range rooms {
		if len(r.Mix) > 0 {
			out = append(out, r)
		}
	}
	return out
}

// diverseRooms: the two Sunday-like rooms of card #105 at the finals settings, T=500 (D17), game length hidden.
func diverseRooms() []*Room {
	var out []*Room
	for _, name := range []string{"diverse-finals40", "diverse-likely"} {
		out = append(out, &Room{Name: name + "/finals/T500", Diverse: name, Preset: "finals", Ticks: []int{500},
			Visible: true})
	}
	return out
}

// trialRooms: finalsRooms' opponent mixes on the organizers' two trial maps (card #128: suite "trial", 40 stores,
// 20 houses), at T=500 as the trial games were played.
func trialRooms() []*Room {
	var out []*Room
	for _, r := range finalsRooms() {
		if len(r.Ticks) != 1 || r.Ticks[0] != 500 {
			continue
		}
		r.Suite = "trial"
		r.Name = "trial-" + r.Name
		out = append(out, r)
	}
	return out
}

// trialfieldRooms: card #132's fixed fields of trial-server imitations (bot/maps/trialrooms.go, the rooms of league
// --room trialfield-*): g2, g2-bench, g3, g3-bench and sunday, equal weights. League's trialfield-sunday plays its
// three suites (trial, finals40, triallike) in turn; here it is three rooms of a third of the weight each, so each
// suite gets the same share whatever its number of maps.
func trialfieldRooms() []*Room {
	var out []*Room
	for _, tr := range maps.TrialRooms() {
		if tr.Set != "" {
			continue // card #143's scrim rooms: --rooms trialscrim
		}
		w := 1.0
		switch {
		case tr.Name == "trialfield-sunday":
			continue // = the three trialfield-sunday-<suite> rooms below
		case strings.HasPrefix(tr.Name, "trialfield-sunday-"):
			w = 1.0 / 3
		}
		out = append(out, trialfieldRoom(tr, w))
	}
	return out
}

// trialscrimRooms: card #143's rooms (bot/maps/trialrooms.go, Set "scrim"): the two scrimmage lineups (t24, t26)
// and the Sunday v2 mix, which rotates four suites (here four rooms of a quarter of the weight each, as
// trialfieldRooms does), with the bench and the sniper as ph0en1x at half weight each.
func trialscrimRooms() []*Room {
	var out []*Room
	for _, tr := range maps.TrialRooms() {
		if tr.Set != "scrim" {
			continue
		}
		switch tr.Name {
		case "trialfield-sunday-v2", "trialfield-sunday-v2-sniper":
			for _, s := range tr.Suites {
				t := tr
				t.Name, t.Suites = tr.Name+"@"+s, []string{s}
				out = append(out, trialfieldRoom(t, 0.5/float64(len(tr.Suites))))
			}
		case "trialfield-sunday-v2-scrim":
			continue // = the trial-scrim quarter above
		default:
			out = append(out, trialfieldRoom(tr, 1))
		}
	}
	return out
}

// trialfieldRoom is a trialfield room as a tune Room: the 19-house field as the lineup, its suites, its settings
// (the finals preset, or every setting of the trial game but the length, which Ticks gives so that --max-ticks caps it).
func trialfieldRoom(tr maps.TrialRoom, weight float64) *Room {
	r := &Room{Name: tr.Name, Lineup: tr.Lineup(), Weight: weight, Suite: strings.Join(tr.Suites, ","),
		Ticks: []int{tr.Config.PlayingTicks}, HideTicks: tr.HideTicks, Visible: tr.MapVisible, Preset: tr.Preset}
	if tr.Preset == "" {
		b, _ := json.Marshal(tr.Config)
		_ = json.Unmarshal(b, &r.Config)
		delete(r.Config, "playingTicks")
	}
	return r
}

// exploitRooms (card #91): the fields the exploiter search plays in, balanced realistic maps only: practice games 20
// (every team's latest bot) and 13, Sunday40 game 12 and the finals40 "mixed" field at the finals settings, T = 500, equal weights.
func exploitRooms() []*Room {
	var out []*Room
	for _, n := range []string{"trialfield-pb20", "trialfield-pb13", "trialfield-s40-g12"} {
		tr, _ := maps.TrialRoomByName(n)
		out = append(out, trialfieldRoom(tr, 1))
	}
	for _, r := range finalsRooms() {
		if r.Name == "mixed/finals/T500" {
			r.Weight = 1
			out = append(out, r)
		}
	}
	return out
}

// builtinRooms selects a built-in room set by name.
func builtinRooms(name string) ([]*Room, error) {
	switch name {
	case "", "default":
		return defaultRooms(), nil
	case "finals":
		return finalsRooms(), nil
	case "diverse":
		return diverseRooms(), nil
	case "trial":
		return trialRooms(), nil
	case "trialfield":
		return trialfieldRooms(), nil
	case "trialscrim":
		return trialscrimRooms(), nil
	case "exploit":
		return exploitRooms(), nil
	}
	if strings.HasPrefix(name, "tf:") { // tf:trialfield-pb20,tf:trialfield-s40-g12: trialfield rooms by name
		var out []*Room
		for _, n := range strings.Split(name, ",") {
			tr, ok := maps.TrialRoomByName(strings.TrimPrefix(strings.TrimSpace(n), "tf:"))
			if !ok {
				return nil, fmt.Errorf("--rooms %s: no trialfield room %q", name, n)
			}
			out = append(out, trialfieldRoom(tr, 1))
		}
		return out, nil
	}
	return nil, fmt.Errorf("--rooms %q: want default, finals, diverse, trial, trialfield or trialscrim (or --room file.json)", name)
}

type episode struct {
	seed   int64
	room   *Room
	m      core.MapDef
	cfg    core.GameConfig
	hide   bool
	opps   []opp
	lats   []int64
	seeds  []int64
	skews  []int64 // per-house clock skew (tune --clock-skew; diverse rooms: the drawn network); nil = none
	jits   []int64 // per-house message jitter (diverse rooms with the network on); nil = Options.JitterMs for all
	mapTag string  // "train maps" / "held-out maps" for suite rooms in the held-out set
	cost   float64
}

// Network of the simulated games (tune --jitter / --clock-skew, card #139). Zero (the default) = as before: no
// jitter, no skew. league's defaults are 10 / 10, as every gauntlet and league A/B has used.
var netJitterMs, netSkewMs int64

// testVariantBase: generated suite maps of held-out episodes are variants testVariantBase, +1, ... (tune
// --map-variant). Shards of one measurement with different seeds should also take different bases.
var testVariantBase int64 = 1000

type opp struct {
	name   string
	params json.RawMessage
}

// suiteSplit is a suite's maps split into training maps and held-out maps (never met by the search).
type suiteSplit struct{ train, held []maps.SuiteEntry }

func splitSuite(sel string, heldMaps int) (suiteSplit, error) {
	if maps.Suite == nil {
		return suiteSplit{}, fmt.Errorf("suite rooms need the map generator (bot/internal/mapgen)")
	}
	all, err := maps.Suite(sel)
	if err != nil {
		return suiteSplit{}, err
	}
	if len(all) == 0 {
		return suiteSplit{}, fmt.Errorf("suite %q has no maps", sel)
	}
	if heldMaps <= 0 || len(all) < 2 {
		return suiteSplit{train: all}, nil
	}
	if heldMaps > len(all)/2 {
		heldMaps = len(all) / 2
	}
	// Evenly spread: with 16 maps and 4 held out, maps 4, 8, 12, 16 (1-based) are held out.
	stride := len(all) / heldMaps
	var s suiteSplit
	for i, e := range all {
		if (i+1)%stride == 0 && len(s.held) < heldMaps {
			s.held = append(s.held, e)
		} else {
			s.train = append(s.train, e)
		}
	}
	return s, nil
}

// makeEpisodes builds n episodes over the rooms (in proportion to their weights, deterministically interleaved).
// test=false: training episodes (suite rooms use only the training maps); test=true: held-out episodes
// (suite rooms alternate between held-out maps and new variants of the training maps).
func makeEpisodes(rooms []*Room, n int, seed int64, maxTicks int, test bool, heldMaps int) ([]*episode, error) {
	if len(rooms) == 0 {
		return nil, fmt.Errorf("no room has a registered strategy")
	}
	total := 0.0
	for _, r := range rooms {
		if r.Weight <= 0 {
			r.Weight = 1
		}
		total += r.Weight
	}
	splits := map[string]suiteSplit{}
	lineups := map[*Room][]opp{}
	for _, r := range rooms {
		if r.Diverse != "" {
			suite, ok := diverse.Suite(r.Diverse)
			if !ok {
				return nil, fmt.Errorf("room %s: diverse %q: want diverse-finals40 or diverse-likely", r.Name, r.Diverse)
			}
			if r.Suite == "" {
				r.Suite = suite
			}
			if _, err := diverse.ParseShares(r.Shares); r.Shares != "" && err != nil {
				return nil, fmt.Errorf("room %s: %w", r.Name, err)
			}
		}
		if r.Suite != "" {
			if _, ok := splits[r.Suite]; !ok {
				s, err := splitSuite(r.Suite, heldMaps)
				if err != nil {
					return nil, fmt.Errorf("room %s: %w", r.Name, err)
				}
				splits[r.Suite] = s
			}
		}
		if r.Lineup != "" {
			l, err := parseLineup(r.Lineup)
			if err != nil {
				return nil, fmt.Errorf("room %s: %w", r.Name, err)
			}
			if l, err = regimeFlip(r, l); err != nil {
				return nil, fmt.Errorf("room %s: %w", r.Name, err)
			}
			lineups[r] = l
		} else if len(r.Mix) == 0 && r.Diverse == "" {
			return nil, fmt.Errorf("room %s: neither mix nor lineup", r.Name)
		}
		if _, ok := presets[r.Preset]; r.Preset != "" && !ok {
			return nil, fmt.Errorf("room %s: preset %q: want finals or arena", r.Name, r.Preset)
		}
	}
	count := map[*Room]int{}       // episodes of each room so far
	suiteCount := map[string]int{} // episodes of each suite so far
	eps := make([]*episode, n)
	for i := range eps {
		s := seed + int64(i)
		rng := rand.New(rand.NewSource(s))
		x := (float64(i) + 0.5) / float64(n) * total
		room := rooms[len(rooms)-1]
		for _, r := range rooms {
			if x < r.Weight {
				room = r
				break
			}
			x -= r.Weight
		}
		c := count[room]
		count[room]++
		e := &episode{seed: s, room: room, hide: room.HideTicks}
		houses := 20
		switch {
		case room.Suite != "":
			// Maps round-robin over the suite's episodes (not per room), so every map gets its share.
			sp := splits[room.Suite]
			k := suiteCount[room.Suite]
			suiteCount[room.Suite]++
			list, variant := sp.train, int64(1+k/len(sp.train))
			if test {
				c := k
				e.mapTag = "train maps"
				if len(sp.held) > 0 {
					k = c / 2
					if c%2 == 0 {
						list, e.mapTag = sp.held, "held-out maps"
					}
				}
				variant = testVariantBase + int64(k/len(list))
			}
			e.m, e.cfg = list[k%len(list)].Build(variant), core.DefaultGameConfig()
			e.m.Name = list[k%len(list)].Name
		case room.Map != "":
			m, err := maps.Load(room.Map)
			if err != nil {
				return nil, fmt.Errorf("room %s: %w", room.Name, err)
			}
			e.m, e.cfg = m, core.DefaultGameConfig()
		default:
			e.m, e.cfg = mapgen.Scenario(s)
			houses = mapgen.Houses(e.m, s)
		}
		if l, ok := lineups[room]; ok {
			houses = 1 + len(l)
		}
		var dg diverse.Game
		if room.Diverse != "" {
			shares := diverse.GroupShare
			if room.Shares != "" {
				shares, _ = diverse.ParseShares(room.Shares) // checked above
			}
			var err error
			if dg, err = diverse.GenerateShares(s, shares); err != nil {
				return nil, fmt.Errorf("room %s: %w", room.Name, err)
			}
			houses = dg.Houses
		}
		if room.Houses > 0 && room.Diverse == "" {
			houses = room.Houses
		}
		if room.StoresPerHouse > 0 {
			e.m = trimStores(e.m, int(math.Round(room.StoresPerHouse*float64(houses))), s)
		}
		if len(room.Ticks) > 0 {
			e.cfg.PlayingTicks = room.Ticks[c%len(room.Ticks)]
		}
		if e.cfg.PlayingTicks > maxTicks {
			e.cfg.PlayingTicks = maxTicks
		}
		if room.Preset != "" {
			e.hide = true
			if err := applyConfig(&e.cfg, presets[room.Preset]); err != nil {
				return nil, err
			}
		}
		if err := applyConfig(&e.cfg, room.Config); err != nil {
			return nil, fmt.Errorf("room %s: %w", room.Name, err)
		}
		if room.Diverse != "" {
			for _, st := range dg.Field {
				e.opps = append(e.opps, opp{name: st.Name, params: st.Params})
			}
		} else if l, ok := lineups[room]; ok {
			for k := 0; k < houses-1; k++ {
				e.opps = append(e.opps, l[k%len(l)])
			}
		} else {
			names := make([]string, 0, len(room.Mix))
			for k := range room.Mix {
				names = append(names, k)
			}
			sort.Strings(names)
			wt := 0.0
			for _, k := range names {
				wt += room.Mix[k]
			}
			for k := 0; k < houses-1; k++ {
				x := rng.Float64() * wt
				pick := names[len(names)-1]
				for _, nm := range names {
					if x < room.Mix[nm] {
						pick = nm
						break
					}
					x -= room.Mix[nm]
				}
				o, err := parseOpp(pick)
				if err != nil {
					return nil, fmt.Errorf("room %s: %w", room.Name, err)
				}
				e.opps = append(e.opps, o)
			}
		}
		for k := 0; k < houses; k++ {
			e.lats = append(e.lats, 20+rng.Int63n(101))
			e.seeds = append(e.seeds, rng.Int63())
		}
		if room.Diverse != "" {
			e.lats[0] = dg.Us.LatencyMs
			for k, st := range dg.Field {
				e.lats[k+1] = st.LatencyMs
			}
		}
		if netJitterMs > 0 || netSkewMs > 0 {
			// Drawn from their own stream: the episode's opponents, latencies and seeds stay as without the network.
			srng := rand.New(rand.NewSource(s ^ 0x5eed5ce5))
			e.skews = make([]int64, houses)
			for k := range e.skews {
				if netSkewMs > 0 {
					e.skews[k] = srng.Int63n(2*netSkewMs+1) - netSkewMs
				}
			}
			if room.Diverse != "" { // the drawn Sunday-like network of each house (league --room diverse-* does the same)
				e.jits = make([]int64, houses)
				e.skews[0], e.jits[0] = dg.Us.Skew, dg.Us.JitterMs
				for k, st := range dg.Field {
					e.skews[k+1], e.jits[k+1] = st.Skew, st.JitterMs
				}
			}
		}
		e.cost = float64(e.cfg.PlayingTicks) // until measured
		eps[i] = e
	}
	return eps, nil
}

func parseOpp(s string) (opp, error) {
	name, file, ok := strings.Cut(strings.TrimSpace(s), "@")
	o := opp{name: name}
	if ok {
		b, err := os.ReadFile(findFile(file))
		if err != nil {
			return o, err
		}
		o.params = b
	}
	if _, err := core.New(o.name, o.params, 1); err != nil {
		return o, fmt.Errorf("opponent %q: %w", s, err)
	}
	return o, nil
}

// parseLineup reads "strategy[@params.json][:count]" entries separated by + or ,.
func parseLineup(s string) ([]opp, error) {
	var out []opp
	for _, part := range strings.FieldsFunc(s, func(r rune) bool { return r == ',' || r == '+' }) {
		part = strings.TrimSpace(part)
		cnt := 1
		if i := strings.LastIndex(part, ":"); i >= 0 {
			c, err := strconv.Atoi(part[i+1:])
			if err != nil || c < 1 {
				return nil, fmt.Errorf("lineup %q: bad count", part)
			}
			cnt, part = c, part[:i]
		}
		o, err := parseOpp(part)
		if err != nil {
			return nil, err
		}
		for k := 0; k < cnt; k++ {
			out = append(out, o)
		}
	}
	if len(out) == 0 {
		return nil, fmt.Errorf("empty lineup %q", s)
	}
	return out, nil
}

// withoutStrategies drops the held-out strategies from the training rooms (mixes and lineups).
func withoutStrategies(rooms []*Room, held []string) []*Room {
	if len(held) == 0 {
		return rooms
	}
	skip := map[string]bool{}
	for _, h := range held {
		skip[strings.TrimSpace(h)] = true
	}
	name := func(k string) string {
		n, _, _ := strings.Cut(strings.TrimSpace(k), "@")
		if i := strings.LastIndex(n, ":"); i >= 0 {
			n = n[:i]
		}
		return n
	}
	var out []*Room
	for _, r := range rooms {
		c := *r
		if r.Lineup != "" {
			var keep []string
			for _, part := range strings.FieldsFunc(r.Lineup, func(r rune) bool { return r == ',' || r == '+' }) {
				if !skip[name(part)] {
					keep = append(keep, part)
				}
			}
			c.Lineup = strings.Join(keep, "+")
			if len(keep) > 0 {
				out = append(out, &c)
			}
			continue
		}
		c.Mix = map[string]float64{}
		for k, v := range r.Mix {
			if !skip[name(k)] {
				c.Mix[k] = v
			}
		}
		if len(c.Mix) > 0 {
			out = append(out, &c)
		}
	}
	return out
}

func readRooms(path string) ([]*Room, error) {
	b, err := os.ReadFile(findFile(path))
	if err != nil {
		return nil, err
	}
	var list []*Room
	if json.Unmarshal(b, &list) == nil && len(list) > 0 {
		return expandTrialfield(list)
	}
	var one Room
	if err := json.Unmarshal(b, &one); err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	if one.Name == "" {
		one.Name = "room"
	}
	return expandTrialfield([]*Room{&one})
}

// expandTrialfield fills the rooms that name a trialfield room (Room.Trialfield) from its definition: field
// (lineup), suites, settings, hidden length, visible map. A name, weight or ticks given in the file are kept.
func expandTrialfield(rooms []*Room) ([]*Room, error) {
	for _, r := range rooms {
		if r.Trialfield == "" {
			continue
		}
		tr, ok := maps.TrialRoomByName(r.Trialfield)
		if !ok {
			return nil, fmt.Errorf("room %q: trialfield %q: want one of %s", r.Name, r.Trialfield,
				strings.Join(maps.TrialRoomNames(), ", "))
		}
		if r.Lineup != "" || len(r.Mix) > 0 || r.Diverse != "" || r.Suite != "" || r.Map != "" || r.Preset != "" || len(r.Config) > 0 {
			return nil, fmt.Errorf("room %q: trialfield sets the field, maps and settings: drop lineup/mix/diverse/suite/map/preset/config", r.Name)
		}
		d := trialfieldRoom(tr, r.Weight)
		if r.Name == "" {
			r.Name = d.Name
		}
		if len(r.Ticks) == 0 {
			r.Ticks = d.Ticks
		}
		r.Lineup, r.Suite, r.Preset, r.Config, r.HideTicks, r.Visible = d.Lineup, d.Suite, d.Preset, d.Config, d.HideTicks, d.Visible
	}
	return rooms, nil
}

// trimStores returns m with only n stores (n >= 1; m itself if it has n or fewer), named "<map>-s<n>". The stores
// to drop are drawn from seed; a store is kept while it is the last one of a zone and another store can go instead.
// Zones left without a store are dropped (their people have nowhere to shop).
func trimStores(m core.MapDef, n int, seed int64) core.MapDef {
	if n < 1 {
		n = 1
	}
	if len(m.Stores) <= n {
		return m
	}
	inZone := map[string][]int{} // store -> zones that list it
	left := make([]int, len(m.Zones))
	for zi, z := range m.Zones {
		for _, st := range z.Stores {
			inZone[st] = append(inZone[st], zi)
		}
		left[zi] = len(z.Stores)
	}
	drop := map[string]bool{}
	order := rand.New(rand.NewSource(seed*7919 + 104729)).Perm(len(m.Stores))
	for pass := 0; pass < 2 && len(m.Stores)-len(drop) > n; pass++ {
		for _, i := range order {
			if len(m.Stores)-len(drop) <= n {
				break
			}
			name := m.Stores[i].Name
			if drop[name] {
				continue
			}
			last := false
			for _, zi := range inZone[name] {
				last = last || left[zi] <= 1
			}
			if last && pass == 0 {
				continue
			}
			drop[name] = true
			for _, zi := range inZone[name] {
				left[zi]--
			}
		}
	}
	out := core.MapDef{Name: fmt.Sprintf("%s-s%d", m.Name, n), Suppliers: append([]core.MapSupplier(nil), m.Suppliers...)}
	for _, st := range m.Stores {
		if !drop[st.Name] {
			out.Stores = append(out.Stores, st)
		}
	}
	for _, z := range m.Zones {
		c := core.MapZone{Name: z.Name, Population: z.Population}
		for _, st := range z.Stores {
			if !drop[st] {
				c.Stores = append(c.Stores, st)
			}
		}
		if len(c.Stores) > 0 {
			out.Zones = append(out.Zones, c)
		}
	}
	return out
}

// withTicks sets every room's game length to t (tune --ticks: the same rooms at another length, card #139).
func withTicks(rooms []*Room, t int) []*Room {
	out := make([]*Room, len(rooms))
	for i, r := range rooms {
		c := *r
		c.Ticks = []int{t}
		out[i] = &c
	}
	return out
}

func applyConfig(cfg *core.GameConfig, over map[string]any) error {
	if len(over) == 0 {
		return nil
	}
	b, _ := json.Marshal(cfg)
	m := map[string]any{}
	_ = json.Unmarshal(b, &m)
	for k, v := range over {
		if _, ok := m[k]; !ok {
			return fmt.Errorf("room config: unknown game setting %q", k)
		}
		m[k] = v
	}
	b, _ = json.Marshal(m)
	return json.Unmarshal(b, cfg)
}

// regimeFlip applies Room.TrialShift and Room.Copycats to a parsed lineup (card #139: rooms where the field bids
// more or less than the practice games showed, or plays spice itself).
func regimeFlip(r *Room, l []opp) ([]opp, error) {
	out := append([]opp(nil), l...)
	if r.TrialShift != 0 {
		for k, o := range out {
			if !strings.HasPrefix(o.name, "trial-") {
				continue
			}
			m := map[string]any{}
			if len(o.params) > 0 {
				if err := json.Unmarshal(o.params, &m); err != nil {
					return nil, fmt.Errorf("opponent %s: %w", o.name, err)
				}
			}
			m["FracShift"] = r.TrialShift
			b, _ := json.Marshal(m)
			if _, err := core.New(o.name, b, 1); err != nil {
				return nil, fmt.Errorf("opponent %s with FracShift: %w", o.name, err)
			}
			out[k].params = b
		}
	}
	if r.Copycats > 0 {
		if r.Copycats >= len(out) {
			return nil, fmt.Errorf("copycats %d: the lineup has only %d seats", r.Copycats, len(out))
		}
		for k := len(out) - r.Copycats; k < len(out); k++ {
			out[k] = opp{name: "spice"}
		}
	}
	return out, nil
}
