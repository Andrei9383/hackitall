// Package replay plays back the actions one house sent in a recorded game, at the same ticks and in the same
// order across houses, so the simulator can be compared with the real engine (card #15, arena/fidelity.py).
//
// It is not registered by name: it needs a script (bot/cmd/replay builds one per house from the logs).
package replay

import (
	"fmt"
	"sort"

	"hackitall/bot/internal/core"
)

// Step is one recorded action to send after the given tick (0 = before the first tick).
// Slot orders actions of the same tick across all houses (0, 1, 2, …): the action with slot s is sent
// 1 + 2·s ms after the tick broadcast reaches the house, so the simulator applies them in that order.
// A Sign's Tag names the server's contract; a Cancel names it in CancelTag instead of Contract.
type Step struct {
	Tick      int64
	Slot      int
	Action    core.Action
	CancelTag string
}

// Failure is a recorded action the simulator refused (the real server accepted it).
type Failure struct {
	Tick   int64
	Action core.Action
	Code   string
}

// Strategy replays a script.
type Strategy struct {
	name     string
	byTick   map[int64][]Step
	tick     int64 // tick whose actions are being sent
	base     int64 // NowMs when that tick reached us
	queue    []Step
	started  map[int64]bool
	Failures []Failure
	Unsent   []Step // cancels whose contract never appeared
}

// New builds a replay strategy for one house.
func New(name string, steps []Step) *Strategy {
	s := &Strategy{name: name, byTick: map[int64][]Step{}, started: map[int64]bool{}, tick: -1}
	for _, st := range steps {
		s.byTick[st.Tick] = append(s.byTick[st.Tick], st)
	}
	for t := range s.byTick {
		sort.SliceStable(s.byTick[t], func(i, j int) bool { return s.byTick[t][i].Slot < s.byTick[t][j].Slot })
	}
	return s
}

func (s *Strategy) Name() string { return "replay:" + s.name }

func slotTime(base int64, slot int) int64 { return base + 1 + 2*int64(slot) }

func (s *Strategy) Act(o *core.Obs) ([]core.Action, int64) {
	for _, r := range o.Results {
		if !r.OK {
			s.Failures = append(s.Failures, Failure{Tick: s.tick, Action: r.Action, Code: r.Code})
		}
	}
	if o.Phase != core.Playing {
		return nil, 0
	}
	if o.Why == core.WhyTick && !s.started[o.Tick] {
		s.Unsent = append(s.Unsent, s.queue...) // leftovers of the previous tick (should not happen)
		s.started[o.Tick] = true
		s.tick, s.base = o.Tick, o.NowMs
		s.queue = append([]Step(nil), s.byTick[o.Tick]...)
	}
	var acts []core.Action
	for len(s.queue) > 0 && slotTime(s.base, s.queue[0].Slot) <= o.NowMs {
		st := s.queue[0]
		a := st.Action
		if st.CancelTag != "" {
			id := int64(0)
			for _, c := range o.Contracts {
				if c.Tag == st.CancelTag {
					id = c.ID
				}
			}
			if id == 0 {
				// The sign it cancels has not come back yet: wait a little (results take 2 × latency).
				if o.NowMs < slotTime(s.base, st.Slot)+50 {
					return acts, o.NowMs + 1
				}
				s.Unsent = append(s.Unsent, st)
				s.queue = s.queue[1:]
				continue
			}
			a.Contract = id
		}
		acts = append(acts, a)
		s.queue = s.queue[1:]
	}
	if len(s.queue) > 0 {
		return acts, slotTime(s.base, s.queue[0].Slot)
	}
	return acts, 0
}

func (f Failure) String() string {
	return fmt.Sprintf("after tick %d: %+v refused in sim (%s)", f.Tick, f.Action, f.Code)
}
