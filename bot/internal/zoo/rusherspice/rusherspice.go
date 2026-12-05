// Package rusherspice is zoo rival "rusher-spice" (card #106): the rusher's auction (bot/internal/zoo/rusher)
// with spice's PLAYING phase instead of vanilla-gemini-v2's. A rival team that rushes the good stores early
// and then plays as well as we do: the worst case of the rusher family.
//
// Parameters are the rusher's (same JSON fields); "base" defaults to "spice" here. The rusher's own tuning
// (card #99) was done with vanilla-gemini-v2; this package's defaults come from a re-tune with spice
// (team/reports/2026-12-05-zoo-families.md).
package rusherspice

import (
	"encoding/json"
	"fmt"

	"hackitall/bot/internal/core"
	_ "hackitall/bot/internal/spice" // the brain
	"hackitall/bot/internal/zoo/kit"
	"hackitall/bot/internal/zoo/rusher"
)

// Defaults: the rusher's parameters with spice as the brain, re-tuned (team/reports/2026-12-05-zoo-families.md;
// strong 20-house field, finals40 + likely, T = 500, 192 games per point, 24 points in two stages): ceiling
// 58 % of the start, raises of 25 %: 2.56 M, rank 3.3 of 20 (the rusher with vanilla-gemini-v2: 2.13 M).
func Defaults() rusher.Params {
	p := rusher.Defaults()
	p.Base = "spice"
	p.Share, p.Window, p.Step, p.LastMs, p.QFull = 0.58, 0.6, 0.25, 600, 2.0
	return p
}

type bot struct {
	core.Strategy
}

func init() {
	core.Register("rusher-spice", func(raw json.RawMessage, seed int64) (core.Strategy, error) {
		p := Defaults()
		if err := kit.Decode(raw, &p); err != nil {
			return nil, err
		}
		js, err := json.Marshal(p)
		if err != nil {
			return nil, err
		}
		s, err := core.New("rusher", js, seed)
		if err != nil {
			return nil, fmt.Errorf("rusher-spice: %w", err)
		}
		return &bot{s}, nil
	})
}

func (b *bot) Name() string { return "rusher-spice" }

// Report passes the rusher's counters through.
func (b *bot) Report() map[string]float64 {
	if r, ok := b.Strategy.(core.Reporter); ok {
		return r.Report()
	}
	return nil
}
