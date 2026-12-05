package diverse

import (
	"encoding/json"

	"hackitall/bot/internal/core"
)

// absent is a team that registered but never connects: it never acts (0 stores, DNQ). Registered here so that
// every binary seating diverse rooms has it; the zoo's idle still bids for two cheap stores.
type absent struct{}

func (absent) Name() string                         { return "absent" }
func (absent) Act(*core.Obs) ([]core.Action, int64) { return nil, 0 }

func init() {
	core.Register("absent", func(json.RawMessage, int64) (core.Strategy, error) { return absent{}, nil })
}
