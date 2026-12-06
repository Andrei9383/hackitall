package vortex

// Strategy "auto" (card #172): vortex when the store -> zone membership is known at the first auction poll, spice
// otherwise. vortex values stores from their zones before the auction; without zones[].storeIds (an older engine)
// it loses badly (card #171: h-s40g12 P(1st) -0.32), while spice copes. The choice is made once, on the first call
// that has a phase of AUCTION or PLAYING and a non-empty store list, logged, and never revisited in the game.

import (
	"bytes"
	_ "embed"
	"encoding/json"
	"fmt"
	"log/slog"

	"hackitall/bot/internal/core"
	"hackitall/bot/internal/spice"
)

// autoSpiceParams is the spice parameter file used when auto's params name none: a copy of
// bot/params/rc2c-fix30.json (TestAutoSpiceParamsMatchFile keeps them equal).
//
//go:embed auto_spice.json
var autoSpiceParams []byte

func init() {
	core.Register("auto", func(params json.RawMessage, seed int64) (core.Strategy, error) {
		return NewAuto(params, seed)
	})
}

// AutoParams: {"vortex": {...vortex params...}, "spice": {...spice params...}, "force": "vortex"|"spice"}.
// Missing "spice" = the embedded rc2c-fix30; missing "vortex" = vortex defaults; force (tests) skips the check.
type AutoParams struct {
	Vortex json.RawMessage `json:"vortex"`
	Spice  json.RawMessage `json:"spice"`
	Force  string          `json:"force"`
	// Card #173: Play = "spice" keeps vortex's auction but plays PLAYING (prices, supply) with spice when vortex
	// was picked. Spice sees every observation from the start; its auction bids are dropped. "" = off.
	Play string `json:"play"`
}

// Auto delegates every call to the strategy it picked.
type Auto struct {
	vortex *Vortex
	spice  *spice.Spice
	force  string
	play   string
	pick   core.Strategy
	why    string
	rep    map[string]float64
}

// NewAuto builds both strategies up front, so a bad parameter file fails at startup, not at the first auction poll.
func NewAuto(raw json.RawMessage, seed int64) (*Auto, error) {
	var ap AutoParams
	if len(bytes.TrimSpace(raw)) > 0 {
		dec := json.NewDecoder(bytes.NewReader(raw))
		dec.DisallowUnknownFields()
		if err := dec.Decode(&ap); err != nil {
			return nil, fmt.Errorf("auto params (want {\"vortex\":{..},\"spice\":{..}}): %w", err)
		}
	}
	if ap.Play != "" && ap.Play != "spice" {
		return nil, fmt.Errorf("auto params: play %q: want spice or empty", ap.Play)
	}
	if ap.Force != "" && ap.Force != "vortex" && ap.Force != "spice" {
		return nil, fmt.Errorf("auto params: force %q: want vortex, spice or empty", ap.Force)
	}
	sp := ap.Spice
	if len(bytes.TrimSpace(sp)) == 0 || bytes.Equal(bytes.TrimSpace(sp), []byte("null")) {
		sp = autoSpiceParams
	}
	vp := ap.Vortex
	if bytes.Equal(bytes.TrimSpace(vp), []byte("null")) {
		vp = nil
	}
	v, err := New(vp, seed)
	if err != nil {
		return nil, err
	}
	s, err := spice.New(sp, seed)
	if err != nil {
		return nil, err
	}
	return &Auto{vortex: v, spice: s, force: ap.Force, play: ap.Play, rep: map[string]float64{}}, nil
}

func (a *Auto) Name() string { return "auto" }

// Picked is the chosen strategy's name ("" = not decided yet).
func (a *Auto) Picked() string {
	if a.pick == nil {
		return ""
	}
	return a.pick.Name()
}

func (a *Auto) Act(o *core.Obs) ([]core.Action, int64) {
	if a.pick == nil {
		if o == nil || (o.Phase != core.Auction && o.Phase != core.Playing) || len(o.Stores) == 0 {
			return nil, 0
		}
		a.decide(o)
	}
	if a.play == "spice" && a.pick == core.Strategy(a.vortex) {
		return a.hybridAct(o)
	}
	return a.pick.Act(o)
}

// hybridAct (card #173, Play = "spice"): vortex bids in the auction, spice plays PLAYING. Both see every call
// while the auction runs (spice builds its model; its bids are dropped).
func (a *Auto) hybridAct(o *core.Obs) ([]core.Action, int64) {
	if o.Phase != core.Auction {
		a.rep["hybrid_play_spice"] = 1
		return a.spice.Act(o)
	}
	acts, wake := a.vortex.Act(o)
	sa, sw := a.spice.Act(o)
	for _, x := range sa {
		if x.Kind != core.Bid {
			acts = append(acts, x)
		}
	}
	if sw > 0 && (wake <= 0 || sw < wake) {
		wake = sw
	}
	return acts, wake
}

func (a *Auto) decide(o *core.Obs) {
	known := 0
	for i := range o.Stores {
		if o.Stores[i].ZonesKnown {
			known++
		}
	}
	all := known == len(o.Stores)
	switch {
	case a.force == "vortex":
		a.pick, a.why = a.vortex, "forced"
	case a.force == "spice":
		a.pick, a.why = a.spice, "forced"
	case all:
		a.pick, a.why = a.vortex, "zone membership known for every store"
	default:
		a.pick, a.why = a.spice, "zone membership missing for some stores"
	}
	a.rep["auto_vortex"] = 0
	if a.pick == core.Strategy(a.vortex) {
		a.rep["auto_vortex"] = 1
	}
	a.rep["auto_known_frac"] = float64(known) / float64(len(o.Stores))
	slog.Info("auto strategy", "pick", a.pick.Name(), "why", a.why, "phase", o.Phase, "stores", len(o.Stores),
		"zonesKnown", known)
}

// Report merges the chosen strategy's counters with auto's own.
func (a *Auto) Report() map[string]float64 {
	out := map[string]float64{}
	if r, ok := a.pick.(core.Reporter); ok && a.pick != nil {
		for k, v := range r.Report() {
			out[k] = v
		}
	}
	for k, v := range a.rep {
		out[k] = v
	}
	return out
}
