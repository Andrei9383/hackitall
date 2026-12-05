// Package reseed runs another strategy with a different private seed: "spice-reseed" is spice whose only
// random choice (the 1..19 credits added to a bid so two copies never tie, spice/auction_guard.go) is drawn
// from another stream. An A/B of spice-reseed against spice measures the simulator's butterfly noise: how far
// a change that cannot matter economically moves the results once it perturbs one message (card #81).
// {"salt": 0} keeps the seed: that A/B isolates the effect of the house name alone (it should be zero).
package reseed

import (
	"encoding/json"
	"fmt"

	"hackitall/bot/internal/core"
	"hackitall/bot/internal/zoo/kit"
)

// Params of spice-reseed.
type Params struct {
	Inner       string          `json:"inner"`  // default spice
	InnerParams json.RawMessage `json:"params"` // its params (default: none = its defaults)
	Salt        int64           `json:"salt"`   // 0 = the same seed
}

func init() {
	core.Register("spice-reseed", func(raw json.RawMessage, seed int64) (core.Strategy, error) {
		return New(raw, seed)
	})
}

// Seed is the inner strategy's seed for a given salt.
func Seed(seed, salt int64) int64 {
	if salt == 0 {
		return seed
	}
	return seed ^ (salt * 0x3c6ef372fe94f82b)
}

// New builds the wrapped strategy.
func New(raw json.RawMessage, seed int64) (core.Strategy, error) {
	p := Params{Inner: "spice", Salt: 1}
	if err := kit.Decode(raw, &p); err != nil {
		return nil, fmt.Errorf("spice-reseed: %w", err)
	}
	if p.Inner == "spice-reseed" {
		return nil, fmt.Errorf("spice-reseed: cannot wrap itself")
	}
	return core.New(p.Inner, p.InnerParams, Seed(seed, p.Salt))
}
