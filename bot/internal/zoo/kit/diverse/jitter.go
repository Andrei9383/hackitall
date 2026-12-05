package diverse

import (
	"encoding/json"
	"fmt"
	"math"
	"math/rand"
	"strings"
)

// Knob is one continuous parameter a seat's jitter moves: v x (1 ± Rel), or v ± Ms for timings (uniform).
type Knob struct {
	Key      string  // the JSON key in the strategy's params
	Base     float64 // the strategy's default (used when the seat's params file does not set the key)
	Rel      float64 // relative jitter: v x (1 + Rel x U[-1, 1])
	Ms       float64 // absolute jitter in ms instead: v + Ms x U[-1, 1]
	Int      bool    // the key is an integer
	Signed   bool    // may go below 0 (else clamped at Min, default 0)
	Min, Max float64 // clamp after the jitter (Max 0: no upper bound)
}

// snipe: ±40 ms on a snipe lead or margin.
const snipe = 40

// Knobs: the main continuous params of each strategy (budget share, snipe lead, undercut, premium, ...).
// Keyed by strategy name; a key also covers the names that extend it with "-..." (covaliu covers covaliu-agg),
// the longest key wins. Bases are the strategies' defaults (the test checks them against the exported ones).
// A strategy with no entry is seated as it is.
var Knobs = map[string][]Knob{
	// spice (bot/params/default.json): store-1 budget, valuation, snipe timing
	"spice": {
		{Key: "firstStoreBudgetFrac", Base: 0.50, Rel: 0.15, Min: 0.05, Max: 1},
		{Key: "alpha", Base: 0.5, Rel: 0.15},
		{Key: "greed", Base: 3, Rel: 0.15, Min: 0.1},
		{Key: "valueRealization", Base: 0.8, Rel: 0.10, Min: 0.05},
		{Key: "snipeLeadMs", Base: 350, Ms: snipe, Int: true},
		{Key: "hiddenTargetMs", Base: 175, Ms: snipe, Int: true, Min: 60},
	},
	// covaliu (zoo/covaliu/params.go DefaultParams): auction share, value exponent, snipe lead shift, token bids
	"covaliu": {
		{Key: "ShareBase", Base: 1.15, Rel: 0.15},
		{Key: "Alpha", Base: 0.75, Rel: 0.15, Max: 1},
		{Key: "LeadShiftMs", Base: 0, Ms: snipe, Signed: true},
		{Key: "TokenFrac", Base: 0.05, Rel: 0.20},
		{Key: "RatingWeight", Base: 3.08, Rel: 0.10},
	},
	// presets that set the knobs themselves (covaliu/params.go presetAggressive, presetConservative, presetMaxWant)
	"covaliu-agg": {
		{Key: "ShareBase", Base: 1.45, Rel: 0.15},
		{Key: "Alpha", Base: 0.9, Rel: 0.15, Max: 1},
		{Key: "LeadShiftMs", Base: 0, Ms: snipe, Signed: true},
		{Key: "TokenFrac", Base: 0.05, Rel: 0.20},
		{Key: "RatingWeight", Base: 3.08, Rel: 0.10},
	},
	"covaliu-cons": {
		{Key: "ShareBase", Base: 0.9, Rel: 0.15},
		{Key: "Alpha", Base: 0.6, Rel: 0.15, Max: 1},
		{Key: "LeadShiftMs", Base: 0, Ms: snipe, Signed: true},
		{Key: "TokenFrac", Base: 0.05, Rel: 0.20},
		{Key: "RatingWeight", Base: 3.08, Rel: 0.10},
	},
	"covaliu-maxwant": {
		{Key: "ShareBase", Base: 1.15, Rel: 0.15},
		{Key: "Alpha", Base: 1.0, Rel: 0.15, Max: 1},
		{Key: "LeadShiftMs", Base: 0, Ms: snipe, Signed: true},
		{Key: "RatingWeight", Base: 3.08, Rel: 0.10},
	},
	// gta67 (zoo/gta67 Defaults = their Default() + best.json; auction-v2.json keeps these values)
	"gta67": {
		{Key: "BudgetCap", Base: 0.588023, Rel: 0.15, Max: 1},
		{Key: "ValueCap", Base: 0.539212, Rel: 0.15},
		{Key: "BidAggression", Base: 1.371322, Rel: 0.15},
		{Key: "LastShotJump", Base: 0.082346, Rel: 0.20},
		{Key: "LastShotMarginMs", Base: 400, Ms: snipe, Int: true, Min: 0},
		{Key: "Undercut", Base: 0.062128, Rel: 0.20},
	},
	// rusher (zoo/rusher Defaults)
	"rusher": {
		{Key: "share", Base: 0.5, Rel: 0.15, Max: 1},
		{Key: "window", Base: 0.6, Rel: 0.15, Max: 1},
		{Key: "open", Base: 0.6, Rel: 0.15, Max: 1},
		{Key: "step", Base: 0.06, Rel: 0.20},
		{Key: "lastMs", Base: 600, Ms: snipe, Int: true, Min: 0},
	},
	// vanilla-gemini-v2 / v3 (their params.go defaultParams, unexported: bases copied)
	"vanilla-gemini-v2": {
		{Key: "snipeLeadMs", Base: 170, Ms: snipe, Int: true, Min: 10},
		{Key: "bidProfitShare", Base: 0.60, Rel: 0.15},
		{Key: "superStoreShare", Base: 0.78, Rel: 0.15, Max: 1},
		{Key: "contestedTick0Prem", Base: 2, Rel: 0.20, Int: true},
	},
	"vanilla-gemini-v3": {
		{Key: "snipeLeadMs", Base: 185, Ms: snipe, Int: true, Min: 10},
		{Key: "bidProfitShare", Base: 0.62, Rel: 0.15},
		{Key: "superStoreShare", Base: 0.82, Rel: 0.15, Max: 1},
		{Key: "contestedTick0Prem", Base: 3, Rel: 0.20, Int: true},
	},
	// vanilla-opus-v2 / v3 (DefaultParams)
	"vanilla-opus-v2": {
		{Key: "auctionBudgetFrac", Base: 0.45, Rel: 0.15, Max: 1},
		{Key: "valueFrac", Base: 0.35, Rel: 0.15},
		{Key: "bidStepFrac", Base: 0.05, Rel: 0.20},
		{Key: "snipeMs", Base: 1500, Ms: snipe, Int: true},
	},
	"vanilla-opus-v3": {
		{Key: "auctionBudgetFrac", Base: 0.45, Rel: 0.15, Max: 1},
		{Key: "valueFrac", Base: 0.35, Rel: 0.15},
		{Key: "bidStepFrac", Base: 0.05, Rel: 0.20},
		{Key: "snipeMs", Base: 1500, Ms: snipe, Int: true},
	},
	// creeper / capholder (creeper.Defaults, capholder.Defaults): bid share, undercut, first price, climb
	"creeper": {
		{Key: "bidShare", Base: 0.3, Rel: 0.15, Max: 1},
		{Key: "under", Base: 0.08, Rel: 0.20},
		{Key: "startShare", Base: 0.47, Rel: 0.10},
		{Key: "climb", Base: 0.008, Rel: 0.15},
	},
	"capholder": {
		{Key: "bidShare", Base: 0.3, Rel: 0.15, Max: 1},
		{Key: "under", Base: 0.08, Rel: 0.20},
		{Key: "startShare", Base: 0.47, Rel: 0.10},
		{Key: "climb", Base: 0.012, Rel: 0.15},
	},
	// ref (DefaultParams): bid share of balance, price margin
	"ref": {
		{Key: "bidMultiplier", Base: 0.3, Rel: 0.15, Max: 1},
		{Key: "priceMargin", Base: 1.2, Rel: 0.10, Min: 1.01},
	},
	// whale (whale.go defaults, unexported: bases copied)
	"whale": {
		{Key: "cashShare", Base: 0.85, Rel: 0.15, Max: 1},
		{Key: "priceShade", Base: 0.97, Rel: 0.10},
	},
}

// Nested: wrappers whose inner strategy's params sit under a key; the inner strategy's knobs apply there.
// faulty-* wrap vanilla-gemini-v3 (zoo/faulty DefaultInner) under "params".
var Nested = map[string]struct{ Key, Inner string }{
	"faulty": {"params", "vanilla-gemini-v3"},
}

// knobsFor: the knobs of a strategy name (exact key, else the longest "key-" prefix).
func knobsFor(name string) []Knob {
	if k, ok := Knobs[name]; ok {
		return k
	}
	best := ""
	for k := range Knobs {
		if strings.HasPrefix(name, k+"-") && len(k) > len(best) {
			best = k
		}
	}
	return Knobs[best]
}

func nestedFor(name string) (key, inner string, ok bool) {
	for k, n := range Nested {
		if name == k || strings.HasPrefix(name, k+"-") {
			return n.Key, n.Inner, true
		}
	}
	return "", "", false
}

// Jitter returns the params of one seat of strategy `name`: its params file (may be nil) with every knob of the
// strategy moved at random. A strategy without knobs gets its file back unchanged. The rng draws are in knob order,
// so the result depends only on the rng's state.
func Jitter(name string, file json.RawMessage, rng *rand.Rand) (json.RawMessage, error) {
	if key, inner, ok := nestedFor(name); ok {
		m, err := object(file)
		if err != nil {
			return nil, err
		}
		in, err := Jitter(inner, m[key], rng)
		if err != nil {
			return nil, err
		}
		if in != nil {
			m[key] = in
		}
		if len(m) == 0 {
			return nil, nil
		}
		return json.Marshal(m)
	}
	knobs := knobsFor(name)
	if len(knobs) == 0 {
		return file, nil
	}
	m, err := object(file)
	if err != nil {
		return nil, err
	}
	for _, k := range knobs {
		v := k.Base
		if raw, ok := m[k.Key]; ok {
			if err := json.Unmarshal(raw, &v); err != nil {
				return nil, fmt.Errorf("%s: key %s is not a number", name, k.Key)
			}
		}
		u := 2*rng.Float64() - 1
		if k.Ms > 0 {
			v += k.Ms * u
		} else {
			v *= 1 + k.Rel*u
		}
		if !k.Signed {
			v = math.Max(v, k.Min)
		}
		if k.Max > 0 {
			v = math.Min(v, k.Max)
		}
		var b []byte
		if k.Int {
			b, _ = json.Marshal(int64(math.Round(v)))
		} else {
			b, _ = json.Marshal(math.Round(v*1e6) / 1e6)
		}
		m[k.Key] = b
	}
	return json.Marshal(m)
}

func object(raw json.RawMessage) (map[string]json.RawMessage, error) {
	m := map[string]json.RawMessage{}
	if len(raw) == 0 || strings.TrimSpace(string(raw)) == "null" {
		return m, nil
	}
	if err := json.Unmarshal(raw, &m); err != nil {
		return nil, fmt.Errorf("params are not a JSON object: %w", err)
	}
	return m, nil
}
