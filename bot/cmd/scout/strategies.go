package main

// The strategies a seat may play (card #126): a fixed whitelist, each package imported here and nowhere else in
// this binary. Never add spice, live, client, all, sim or a package derived from spice: TestNoSpiceInTheBinary,
// TestBinaryStrings and TestDockerfileCopiesOnlyLinkedPackages check it.

import (
	"encoding/json"
	"fmt"
	"strings"

	"hackitall/bot/internal/core"
	_ "hackitall/bot/internal/zoo/bargain" // "bargain"
	_ "hackitall/bot/internal/zoo/creeper" // "creeper"
	_ "hackitall/bot/internal/zoo/decoy"   // "decoy"
	_ "hackitall/bot/internal/zoo/prober"  // "prober"
	_ "hackitall/bot/internal/zoo/window"  // "dumper-window", "cornerer-window"
)

// strategies: the whitelist, in the order --help lists it. The first is the default.
var strategies = []string{"decoy", "bargain", "creeper", "dumper-window", "cornerer-window", "prober"}

func whitelisted(name string) bool {
	for _, s := range strategies {
		if s == name {
			return true
		}
	}
	return false
}

// buildStrategy makes a whitelisted strategy with its params (a JSON object; "" = defaults). Unknown params
// are refused by every whitelisted strategy.
func buildStrategy(name, params string, seed int64) (core.Strategy, error) {
	if !whitelisted(name) {
		return nil, fmt.Errorf("strategy %q is not one of %s", name, strings.Join(strategies, ", "))
	}
	var raw json.RawMessage
	if p := strings.TrimSpace(params); p != "" {
		if !json.Valid([]byte(p)) {
			return nil, fmt.Errorf("params for %s are not valid JSON", name)
		}
		raw = json.RawMessage(p)
	}
	return core.New(name, raw, seed)
}

// marker is implemented by strategies that keep marks for the log (prober, the window seats).
type marker interface {
	Marks() []map[string]any
}
