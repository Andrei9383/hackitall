// Package faulty wraps a working zoo strategy in the bugs that most often sink hand-written bots in
// auction + capacity games (arXiv 2511.20613: 33 of 40 LLM-coded agents lost to simple baselines, mostly by
// crashing, timing out or never serving what they won). Card #81: a more realistic field for Sunday.
//
//	faulty-crash     stops acting for good at a seed-random moment: during the auction (after a random number
//	                 of closed rounds, probability auctionCrashProb) or at a random fraction of the game
//	faulty-onestore  never bids again once it owns (or leads for) one store
//	faulty-noserve   bids and wins stores but never sets a price, signs or cancels a contract
//	faulty-timeout   each call is lost (no actions, no wake-up) with a probability drawn per game in
//	                 [skipMin, skipMax]
//	faulty-kill      plays normally until PLAYING tick killTick (default 230), then never acts again: the house
//	                 whose process was stopped mid-game (card #152: Sunday40 game 12's five weakest houses all went
//	                 silent at ticks 222-231). killed-<inner> = faulty-kill around that inner strategy (KilledInners);
//	                 onestore-<inner> = faulty-onestore around it (OneStoreInners).
//
// Every variant wraps vanilla-gemini-v3 unless params say otherwise: {"inner": "vanilla-opus-v2"}. What a
// crashed bot left on the server keeps working (prices, live contracts), as on the real engine.
package faulty

import (
	"encoding/json"
	"fmt"
	"math/rand"

	"hackitall/bot/internal/core"
	"hackitall/bot/internal/zoo/kit"
)

// Modes.
const (
	Crash    = "crash"
	OneStore = "onestore"
	NoServe  = "noserve"
	Timeout  = "timeout"
	Kill     = "kill"
)

// KilledInners: the strategies registered as killed-<inner> (faulty-kill with that inner at the default tick), so a
// fixed room (bot/maps/trialrooms.go, which names strategies without params) can seat them.
var KilledInners = []string{"trial-ph-weak-r", "filler", "faulty-noserve"}

// OneStoreInners: the strategies registered as onestore-<inner> (faulty-onestore around that inner; card #152:
// practice game 13's Stefan 1 / 2 each bought one 2-zone store and nothing else).
var OneStoreInners = []string{"trial-moto2-s2", "trial-andrei-s2", "trial-andrei", "trial-andrei-pb20b", "trial-stefan-pb20",
	"trial-andrei-pb20s", "trial-andrei-pb20b-pb20s", "trial-stefan-pb20-pb20s"} // card #160: practice game 20

// DefaultInner is the strategy every variant wraps by default.
const DefaultInner = "vanilla-gemini-v3"

// Params of every variant (each reads only its own fields).
type Params struct {
	Inner       string          `json:"inner"`
	InnerParams json.RawMessage `json:"params"`
	// crash
	AuctionCrashProb float64 `json:"auctionCrashProb"` // share of games where it dies during the auction
	CrashMaxTick     int     `json:"crashMaxTick"`     // game length assumed while it is unknown
	// timeout
	SkipMin float64 `json:"skipMin"`
	SkipMax float64 `json:"skipMax"`
	// kill
	KillTick int64 `json:"killTick"` // first PLAYING tick at which it no longer acts
}

func defaults() Params {
	return Params{Inner: DefaultInner, AuctionCrashProb: 0.3, CrashMaxTick: 200, SkipMin: 0.1, SkipMax: 0.6, KillTick: 230}
}

func init() {
	for _, m := range []string{Crash, OneStore, NoServe, Timeout, Kill} {
		mode := m
		core.Register("faulty-"+mode, func(raw json.RawMessage, seed int64) (core.Strategy, error) {
			return New(mode, raw, seed)
		})
	}
	for _, in := range OneStoreInners {
		inner := in
		core.Register("onestore-"+inner, func(raw json.RawMessage, seed int64) (core.Strategy, error) {
			return wrapped(OneStore, inner, raw, seed)
		})
	}
	for _, in := range KilledInners {
		inner := in
		core.Register("killed-"+inner, func(raw json.RawMessage, seed int64) (core.Strategy, error) {
			return wrapped(Kill, inner, raw, seed)
		})
	}
}

// wrapped builds the faulty variant `mode` around `inner` with the params in raw (inner forced).
func wrapped(mode, inner string, raw json.RawMessage, seed int64) (core.Strategy, error) {
	p := map[string]any{}
	if len(raw) > 0 {
		if err := json.Unmarshal(raw, &p); err != nil {
			return nil, fmt.Errorf("%s-%s: %w", mode, inner, err)
		}
	}
	p["inner"] = inner
	b, _ := json.Marshal(p)
	return New(mode, b, seed)
}

// Bot is one faulty house.
type Bot struct {
	mode  string
	p     Params
	inner core.Strategy
	rng   *rand.Rand

	// crash: decided at the first call
	decided    bool
	inAuction  bool    // dies during the auction ...
	afterRound int     // ... once this many rounds have closed
	atFrac     float64 // else at this fraction of the game
	dead       bool

	skip float64 // timeout: probability that a call is lost

	stats map[string]float64
}

// New builds a faulty variant of p.Inner.
func New(mode string, raw json.RawMessage, seed int64) (*Bot, error) {
	p := defaults()
	if err := kit.Decode(raw, &p); err != nil {
		return nil, fmt.Errorf("faulty-%s: %w", mode, err)
	}
	if p.SkipMin < 0 || p.SkipMax > 1 || p.SkipMin > p.SkipMax || p.AuctionCrashProb < 0 || p.AuctionCrashProb > 1 ||
		p.CrashMaxTick < 1 || p.KillTick < 0 {
		return nil, fmt.Errorf("faulty-%s: a value is out of range: %+v", mode, p)
	}
	inner, err := core.New(p.Inner, p.InnerParams, seed)
	if err != nil {
		return nil, fmt.Errorf("faulty-%s: %w", mode, err)
	}
	b := &Bot{mode: mode, p: p, inner: inner, rng: rand.New(rand.NewSource(seed ^ 0x6a09e667f3bcc908)),
		stats: map[string]float64{}}
	b.skip = p.SkipMin + (p.SkipMax-p.SkipMin)*b.rng.Float64()
	return b, nil
}

func (b *Bot) Name() string { return "faulty-" + b.mode }

// Report passes the inner strategy's counters through, plus the fault's own.
func (b *Bot) Report() map[string]float64 {
	out := map[string]float64{}
	if r, ok := b.inner.(core.Reporter); ok {
		for k, v := range r.Report() {
			out[k] = v
		}
	}
	for k, v := range b.stats {
		out["faulty_"+k] = v
	}
	return out
}

// owned counts the stores we own or lead for.
func owned(o *core.Obs) int {
	n := 0
	for _, s := range o.Stores {
		if s.Owner != "" && s.Owner == o.Me {
			n++
		}
	}
	won := 0
	for _, r := range o.Closed {
		if r.Winner != "" && r.Winner == o.Me {
			won++
		}
	}
	n = max(n, won, len(o.Mine))
	for _, r := range o.Open {
		if r.Leader != "" && r.Leader == o.Me {
			n++
		}
	}
	return n
}

func (b *Bot) Act(o *core.Obs) ([]core.Action, int64) {
	if o == nil {
		return nil, 0
	}
	switch b.mode {
	case Crash:
		if b.crashed(o) {
			return nil, 0
		}
	case Kill:
		if b.dead || ((o.Phase == core.Playing || o.Phase == core.Finished) && o.Tick >= b.p.KillTick) {
			if !b.dead {
				b.stats["kill_tick"] = float64(o.Tick)
			}
			b.dead = true
			return nil, 0
		}
	case Timeout:
		if o.Phase == core.Auction || o.Phase == core.Playing {
			if b.rng.Float64() < b.skip {
				b.stats["skipped"]++
				return nil, 0
			}
		}
	}
	acts, wake := b.inner.Act(o)
	switch b.mode {
	case OneStore:
		if owned(o) >= 1 {
			acts = drop(acts, func(a core.Action) bool { return a.Kind == core.Bid }, &b.stats)
		}
	case NoServe:
		acts = drop(acts, func(a core.Action) bool { return a.Kind != core.Bid }, &b.stats)
	}
	return acts, wake
}

// crashed reports whether the house is dead by now (and stays dead).
func (b *Bot) crashed(o *core.Obs) bool {
	if b.dead {
		return true
	}
	if !b.decided {
		b.decided = true
		b.inAuction = b.rng.Float64() < b.p.AuctionCrashProb
		rounds := len(o.Stores)
		if rounds < 1 {
			rounds = 1
		}
		b.afterRound = b.rng.Intn(rounds)
		b.atFrac = b.rng.Float64()
	}
	switch o.Phase {
	case core.Auction:
		b.dead = b.inAuction && len(o.Closed) >= b.afterRound
	case core.Playing, core.Finished:
		if b.inAuction {
			b.dead = true
			break
		}
		t := o.Set.PlayingTicks
		if t <= 0 {
			t = b.p.CrashMaxTick
		}
		b.dead = float64(o.Tick) >= b.atFrac*float64(t)
	}
	if b.dead {
		b.stats["crash_tick"] = float64(o.Tick)
		b.stats["crash_rounds"] = float64(len(o.Closed))
	}
	return b.dead
}

func drop(acts []core.Action, bad func(core.Action) bool, stats *map[string]float64) []core.Action {
	out := acts[:0:0]
	for _, a := range acts {
		if bad(a) {
			(*stats)["dropped"]++
			continue
		}
		out = append(out, a)
	}
	return out
}
