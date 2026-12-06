package main

// Card #132: league --room trialfield-* (the rooms are data in bot/maps/trialrooms.go, shared with tune).

import (
	"encoding/json"
	"fmt"
	"math"
	"math/rand"
	"os"
	"sort"
	"strings"

	"hackitall/bot/internal/core"
	"hackitall/bot/internal/sim"
	"hackitall/bot/maps"
)

// roomParams (--room-params, card #131): a JSON parameter file per field strategy, e.g. the trial-ph-bench seat
// bidding 79,200 instead of 70,400. Every house of that strategy in the room uses it; the labels do not change.
var roomParams = map[string]json.RawMessage{}

// parseRoomParams reads "strategy=file.json[+strategy=file.json...]".
func parseRoomParams(s string) error {
	for _, part := range strings.FieldsFunc(s, func(r rune) bool { return r == ',' || r == '+' }) {
		name, file, ok := strings.Cut(strings.TrimSpace(part), "=")
		if !ok || name == "" || file == "" {
			return fmt.Errorf("--room-params %q: want strategy=file.json", part)
		}
		raw, err := os.ReadFile(file)
		if err != nil {
			return fmt.Errorf("--room-params: %w", err)
		}
		if _, err := core.New(name, raw, 1); err != nil {
			return fmt.Errorf("--room-params %s: %w", name, err)
		}
		roomParams[name] = raw
	}
	return nil
}

// roomSwap (--room-swap, card #159): every field house of a strategy is played by another strategy (with its own
// params), e.g. copies of our candidate in the field's seats (copycats) or every sealer turned into a late waiter.
// The seat order, seeds, latencies and labels do not change.
var roomSwap = map[string]entry{}

// parseRoomSwap reads "strategy=other[@file.json][+strategy=other[@file.json]...]".
func parseRoomSwap(s string) error {
	for _, part := range strings.FieldsFunc(s, func(r rune) bool { return r == ',' || r == '+' }) {
		name, to, ok := strings.Cut(strings.TrimSpace(part), "=")
		if !ok || name == "" || to == "" {
			return fmt.Errorf("--room-swap %q: want strategy=other[@file.json]", part)
		}
		e := entry{name: to}
		if n, file, ok := strings.Cut(to, "@"); ok {
			raw, err := os.ReadFile(file)
			if err != nil {
				return fmt.Errorf("--room-swap: %w", err)
			}
			e.name, e.params = n, raw
		}
		if _, err := core.New(e.name, e.params, 1); err != nil {
			return fmt.Errorf("--room-swap %s: %w", e.name, err)
		}
		roomSwap[name] = e
	}
	return nil
}

// fieldLabel is a field house's label: its strategy name, marked "~field" when it is also ours (so the
// per-strategy table keeps us apart, as in the diverse rooms).
func fieldLabel(strategy, usLabel string) string {
	if strategy == usLabel {
		return strategy + "~field"
	}
	return strategy
}

// fieldHouses seats us (first: <strategy>-1) and a trialfield room's field in seat order. Each house takes a strategy
// seed, a latency and a clock skew from the game's rng, in seat order (as a lineup does), so the field's houses,
// names (<strategy>-2, -3, ... per strategy whoever we are) and networks do not depend on who sits in our seat.
func fieldHouses(us entry, field []maps.TrialSeat, rng *rand.Rand, latMin, latMax, skew int64) ([]sim.House, []string, error) {
	var houses []sim.House
	var labels []string
	add := func(name string, params json.RawMessage, label string, k int) error {
		s, err := core.New(name, params, rng.Int63())
		if err != nil {
			return fmt.Errorf("%s: %w", label, err)
		}
		h := sim.House{Name: fmt.Sprintf("%s-%d", name, k), Strategy: s, LatencyMs: latMin + rng.Int63n(latMax-latMin+1)}
		if skew > 0 {
			h.ClockSkewMs = rng.Int63n(2*skew+1) - skew
		}
		houses = append(houses, h)
		labels = append(labels, label)
		return nil
	}
	if err := add(us.name, us.params, us.label, 1); err != nil {
		return nil, nil, err
	}
	named := map[string]int{}
	for _, s := range field {
		for k := 0; k < s.Count; k++ {
			if sw, ok := roomSwap[s.Strategy]; ok {
				named[sw.name]++
				if err := add(sw.name, sw.params, fieldLabel(s.Strategy, us.label)+"=>"+sw.name, 1+named[sw.name]); err != nil {
					return nil, nil, err
				}
				continue
			}
			named[s.Strategy]++
			if err := add(s.Strategy, roomParams[s.Strategy], fieldLabel(s.Strategy, us.label), 1+named[s.Strategy]); err != nil {
				return nil, nil, err
			}
		}
	}
	return houses, labels, nil
}

// whoBeatUs: in the games we did not win, which label won (share of all games), and how many houses of each label
// finished above our best house per game.
func whoBeatUs(games [][]sim.HouseResult, us string) string {
	n, won := 0, 0
	winner, above := map[string]int{}, map[string]int{}
	for _, hs := range games {
		best := math.MaxInt
		for _, h := range hs {
			if h.Strategy == us && h.Rank < best {
				best = h.Rank
			}
		}
		if best == math.MaxInt {
			continue
		}
		n++
		if best == 1 {
			won++
			continue
		}
		for _, h := range hs {
			if h.Strategy == us {
				continue
			}
			if h.Rank == 1 {
				winner[h.Strategy]++
			}
			if h.Rank < best {
				above[h.Strategy]++
			}
		}
	}
	if n == 0 {
		return ""
	}
	sorted := func(m map[string]int) []string {
		var ks []string
		for k := range m {
			ks = append(ks, k)
		}
		sort.Slice(ks, func(a, b int) bool {
			if m[ks[a]] != m[ks[b]] {
				return m[ks[a]] > m[ks[b]]
			}
			return ks[a] < ks[b]
		})
		return ks
	}
	var w, a []string
	for _, k := range sorted(winner) {
		w = append(w, fmt.Sprintf("%s %.1f%%", k, 100*float64(winner[k])/float64(n)))
	}
	for _, k := range sorted(above) {
		a = append(a, fmt.Sprintf("%s %.2f", k, float64(above[k])/float64(n)))
	}
	out := fmt.Sprintf("\nwho beat us: we won %d of %d games (%.1f%%)", won, n, 100*float64(won)/float64(n))
	if len(w) > 0 {
		out += "; the winner otherwise (share of all games): " + strings.Join(w, " · ")
	}
	out += "\n"
	if len(a) > 0 {
		out += "houses above us per game: " + strings.Join(a, " · ") + "\n"
	}
	return out
}
