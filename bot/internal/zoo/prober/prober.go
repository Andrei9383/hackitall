// Package prober is a scrimmage seat that measures rivals' auction willingness (card #126). For every auction
// round it draws a private cap from a wide spread (CapLo..CapHi of the starting cash, uniform, deterministic per
// seed and store), then raises in small steps whenever it is outbid, until it leads, reaches the cap, or the
// round ends. Every bid, every moment it was overtaken (by whom, at what high bid) and every cap it reached is
// kept as a mark (Marks), which the live driver writes to its log; the report turns them into lower bounds on
// each rival's willingness per store. It stops bidding once it holds the most stores a house may own.
//
// It must look like a plain, serious house, and not like the decoy: it bids on every store from the first
// round (the decoy targets small shelves later), in steps of Step (the decoy uses a coarse 3 % grid from 6 %),
// reacting ReactMs after being outbid and up to LastMs before the end (the decoy never bids late).
//
// After the auction it plays a minimal, plausible game through an embedded decoy with its own price and
// supply knobs (Play): a fixed markup, small refills, the decoy's supply discipline (buy what sells, only
// where it fits, nothing past the estimated end). It shares no code with our real bot.
package prober

import (
	"encoding/json"
	"fmt"
	"hash/fnv"
	"math"
	"strings"

	"hackitall/bot/internal/core"
	"hackitall/bot/internal/zoo/decoy"
)

// Params of the prober. Shares are of the starting cash.
type Params struct {
	CapLo   float64 `json:"capLo"`   // caps are drawn uniformly from CapLo..CapHi
	CapHi   float64 `json:"capHi"`   //
	Open    float64 `json:"open"`    // first bid on a round with no bid yet
	Step    float64 `json:"step"`    // each raise: the high bid + Step (at least 1 credit), never above the cap
	ReactMs int64   `json:"reactMs"` // waits this long after a round opens or after it was outbid
	LastMs  int64   `json:"lastMs"`  // no bid in the last LastMs of a round
	Reserve float64 `json:"reserve"` // cash kept for the first contracts of each store it may own
	Salt    int64   `json:"salt"`    // changes every cap draw without changing the seed

	Play decoy.Params `json:"play"` // the game after the auction (the decoy's auction is never used)
}

// Defaults: caps 10-60 %, steps of 1.5 %, opens at 2 %; the game plays at 1.8x the cheapest drill with
// smaller refills than the decoy.
func Defaults() Params {
	play := decoy.Defaults()
	// 1.8x: with the decoy's FallbackMargin 1.25 it may still buy from drills up to 1.44x the cheapest when the
	// cheap ones are crowded (at 1.55x a crowded room starved its shelves: rehearsal 1, card #126).
	play.Markup, play.QtyShelf, play.MinTopUp, play.HighStock = 1.8, 0.2, 0.2, 0.45
	return Params{CapLo: 0.10, CapHi: 0.60, Open: 0.02, Step: 0.015, ReactMs: 400, LastMs: 600, Reserve: 0.08, Play: play}
}

func (p Params) check() error {
	if p.CapLo <= 0 || p.CapHi < p.CapLo || p.CapHi > 1 || p.Open <= 0 || p.Step <= 0 || p.ReactMs < 0 || p.LastMs < 0 ||
		p.Reserve < 0 || p.Reserve > 0.5 {
		return fmt.Errorf("prober: params out of range %+v", p)
	}
	return nil
}

// Bot is the prober.
type Bot struct {
	p    Params
	seed int64
	play *decoy.Bot

	caps    map[int64]int64 // round -> its cap (cash)
	mine    map[int64]int64 // round -> its last accepted-or-pending bid
	bidAt   map[int64]int64 // round -> NowMs of that bid
	leading map[int64]bool  // round -> it led at the last look
	outAt   map[int64]int64 // round -> NowMs when it saw itself outbid (reacts ReactMs later)
	capped  map[int64]bool  // round -> it reached its cap and stopped
	closed  map[int64]bool  // round -> close seen
	lastBid int64
	retryAt int64
	marks   []map[string]any
	c       map[string]float64
}

// New builds a prober.
func New(p Params, seed int64) (*Bot, error) {
	if err := p.check(); err != nil {
		return nil, err
	}
	play, err := decoy.New(p.Play)
	if err != nil {
		return nil, fmt.Errorf("prober play: %w", err)
	}
	return &Bot{p: p, seed: seed, play: play, caps: map[int64]int64{}, mine: map[int64]int64{}, bidAt: map[int64]int64{}, leading: map[int64]bool{},
		outAt: map[int64]int64{}, capped: map[int64]bool{}, closed: map[int64]bool{}, lastBid: -1 << 60, c: map[string]float64{}}, nil
}

func init() {
	core.Register("prober", func(raw json.RawMessage, seed int64) (core.Strategy, error) {
		p := Defaults()
		if len(raw) > 0 && strings.TrimSpace(string(raw)) != "null" {
			dec := json.NewDecoder(strings.NewReader(string(raw)))
			dec.DisallowUnknownFields()
			if err := dec.Decode(&p); err != nil {
				return nil, fmt.Errorf("prober: %w", err)
			}
		}
		return New(p, seed)
	})
}

func (b *Bot) Name() string { return "prober" }

// Report: counters for the league's per-house telemetry.
func (b *Bot) Report() map[string]float64 {
	out := map[string]float64{}
	for k, v := range b.c {
		out[k] = v
	}
	for k, v := range b.play.Report() {
		out["play_"+k] = v
	}
	return out
}

// maxMarks bounds the marks kept when nobody drains them (the simulator).
const maxMarks = 4096

func (b *Bot) mark(m map[string]any) {
	if len(b.marks) >= maxMarks {
		b.marks = b.marks[len(b.marks)-maxMarks/2:]
	}
	b.marks = append(b.marks, m)
}

// Marks returns and forgets the marks since the last call (the live driver logs them).
func (b *Bot) Marks() []map[string]any {
	m := b.marks
	b.marks = nil
	return m
}

func startCash(o *core.Obs) float64 {
	if o.Set.StartingBalance > 0 {
		return float64(o.Set.StartingBalance)
	}
	return 100_000
}

// unit is a deterministic uniform draw in [0,1) for (seed, salt, store name or id).
func (b *Bot) unit(o *core.Obs, r core.Round) float64 {
	h := fnv.New64a()
	key := fmt.Sprintf("%d|%d|", b.seed, b.p.Salt)
	if s, ok := storeOf(o, r.StoreID); ok && s.Name != "" {
		key += s.Name // the store's name: stable across the driver's stand-in ids
	} else {
		key += fmt.Sprint(r.StoreID)
	}
	h.Write([]byte(key))
	return float64(h.Sum64()>>11) / float64(1<<53)
}

// CapFor is its cap on round r, in cash.
func (b *Bot) CapFor(o *core.Obs, r core.Round) int64 {
	if c, ok := b.caps[r.ID]; ok {
		return c
	}
	share := b.p.CapLo + (b.p.CapHi-b.p.CapLo)*b.unit(o, r)
	c := int64(math.Round(share * startCash(o)))
	if o.Set.MaxBid > 0 && c > o.Set.MaxBid {
		c = o.Set.MaxBid
	}
	b.caps[r.ID] = c
	return c
}

func storeOf(o *core.Obs, id int64) (core.Store, bool) {
	for _, s := range o.Stores {
		if s.ID == id {
			return s, true
		}
	}
	return core.Store{}, false
}

func roundBase(o *core.Obs, r core.Round) map[string]any {
	m := map[string]any{"round": r.ID, "store": r.StoreID, "tick": o.Tick, "at": o.NowMs}
	if s, ok := storeOf(o, r.StoreID); ok {
		m["storeName"], m["shelf"], m["zones"] = s.Name, s.Shelf, len(s.Zones)
	}
	return m
}

func with(m map[string]any, kv ...any) map[string]any {
	out := make(map[string]any, len(m)+len(kv)/2)
	for k, v := range m {
		out[k] = v
	}
	for i := 0; i+1 < len(kv); i += 2 {
		out[kv[i].(string)] = kv[i+1]
	}
	return out
}

// Act implements core.Strategy.
func (b *Bot) Act(o *core.Obs) ([]core.Action, int64) {
	for _, r := range o.Results {
		switch {
		case r.Code == "RATE_LIMITED":
			b.retryAt = o.NowMs + r.RetryMs + 50
		case r.Action.Kind == core.Bid && !r.OK:
			b.mark(map[string]any{"type": "refused", "round": r.Action.Round, "amount": r.Action.Amount, "code": r.Code, "at": o.NowMs})
			if b.mine[r.Action.Round] == r.Action.Amount {
				delete(b.mine, r.Action.Round)
			}
		}
	}
	b.watch(o)
	// The game: the embedded decoy sees no open round, so it never bids; it prices and supplies.
	view := *o
	view.Open = nil
	acts, _ := b.play.Act(&view)
	if o.Phase != core.Auction {
		return acts, 0
	}
	a, wake := b.auction(o)
	return append(acts, a...), wake
}

// watch turns what the rounds show into marks: overtaken, won/lost at close.
func (b *Bot) watch(o *core.Obs) {
	for _, r := range o.Open {
		my, bid := b.mine[r.ID]
		if !bid {
			continue
		}
		lead := r.Leader != "" && r.Leader == o.Me
		if b.leading[r.ID] && !lead && r.HighBid > 0 {
			b.c["overtaken"]++
			b.outAt[r.ID] = o.NowMs
			b.mark(with(roundBase(o, r), "type", "overtaken", "by", r.Leader, "high", r.HighBid, "mine", my, "cap", b.caps[r.ID]))
		} else if !b.leading[r.ID] && !lead && r.HighBid >= my && r.Leader != "" && b.outAt[r.ID] == 0 {
			// it never showed as leader: outbid within one poll of its bid (or its bid lost the race)
			b.c["overtaken"]++
			b.outAt[r.ID] = o.NowMs
			b.mark(with(roundBase(o, r), "type", "overtaken", "by", r.Leader, "high", r.HighBid, "mine", my, "cap", b.caps[r.ID], "unseen", true))
		}
		if lead {
			b.outAt[r.ID] = 0
		}
		b.leading[r.ID] = lead
	}
	for _, r := range o.Closed {
		if b.closed[r.ID] {
			continue
		}
		b.closed[r.ID] = true
		if my, ok := b.mine[r.ID]; ok {
			b.mark(with(roundBase(o, r), "type", "closed", "winner", r.Winner, "price", r.PricePaid, "outcome", r.Outcome,
				"mine", my, "cap", b.caps[r.ID], "won", r.Winner != "" && r.Winner == o.Me))
		}
	}
}

func maxStores(o *core.Obs) int {
	if o.Set.MaxStores > 0 {
		return o.Set.MaxStores
	}
	return 2
}

// holding = stores owned + rounds it leads; committed = cash its leading bids would take.
func holding(o *core.Obs) (n int, committed int64) {
	n = len(o.Mine)
	for _, r := range o.Open {
		if r.Leader != "" && r.Leader == o.Me {
			n++
			committed += r.HighBid
		}
	}
	return
}

// pendingMs: a bid not visible in the round after this long is taken as lost.
const pendingMs = 1500

func roundMs(o *core.Obs) int64 {
	if o.Set.RoundSeconds > 0 {
		return int64(o.Set.RoundSeconds) * 1000
	}
	return 10_000
}

func (b *Bot) auction(o *core.Obs) ([]core.Action, int64) {
	n, committed := holding(o)
	if n >= maxStores(o) {
		if b.c["full"] == 0 {
			b.mark(map[string]any{"type": "full", "stores": n, "at": o.NowMs})
		}
		b.c["full"]++
		return nil, 0
	}
	cd := o.Set.BidCooldownMs
	if cd <= 0 {
		cd = 500
	}
	readyAt := max(b.lastBid+cd+50, b.retryAt)
	reserve := int64(b.p.Reserve*startCash(o)) * int64(maxStores(o)-n)
	s := startCash(o)
	var wake int64
	soon := func(t int64) {
		if wake == 0 || t < wake {
			wake = t
		}
	}
	for _, r := range o.Open {
		if (r.Leader != "" && r.Leader == o.Me) || o.NowMs >= r.EndsAtMs || b.capped[r.ID] {
			continue
		}
		if my, ok := b.mine[r.ID]; ok && my > r.HighBid && o.NowMs-b.bidAt[r.ID] < pendingMs {
			soon(b.bidAt[r.ID] + pendingMs) // its bid is not visible yet: no second bid on a stale high
			continue
		}
		cp := b.CapFor(o, r)
		amt := int64(math.Round(b.p.Open * s))
		if r.HighBid > 0 {
			amt = r.HighBid + max(1, int64(math.Round(b.p.Step*s)))
		}
		if o.Set.MinBid > 0 && amt < o.Set.MinBid {
			amt = o.Set.MinBid
		}
		if amt > cp {
			if r.HighBid < cp {
				amt = cp // one last bid at the cap
			} else {
				b.capped[r.ID] = true
				b.c["capped"]++
				b.mark(with(roundBase(o, r), "type", "capped", "high", r.HighBid, "leader", r.Leader, "cap", cp, "mine", b.mine[r.ID]))
				continue
			}
		}
		if amt > o.Balance-committed-reserve {
			continue // not affordable with the reserve kept: it watches
		}
		opened := r.EndsAtMs - roundMs(o)
		last := r.EndsAtMs - b.p.LastMs
		at := max(readyAt, opened+b.p.ReactMs)
		if t := b.outAt[r.ID]; t > 0 {
			at = max(at, t+b.p.ReactMs)
		}
		if at > last || o.NowMs > last {
			continue
		}
		if o.NowMs < at {
			soon(at)
			continue
		}
		if _, seen := b.mine[r.ID]; !seen {
			b.mark(with(roundBase(o, r), "type", "cap", "cap", cp, "capShare", float64(cp)/s))
		}
		b.lastBid = o.NowMs
		b.mine[r.ID] = amt
		b.bidAt[r.ID] = o.NowMs
		b.leading[r.ID] = false
		b.outAt[r.ID] = 0
		b.c["bids"]++
		b.mark(with(roundBase(o, r), "type", "bid", "amount", amt, "high", r.HighBid, "leader", r.Leader, "cap", cp,
			"left", r.EndsAtMs-o.NowMs))
		return []core.Action{{Kind: core.Bid, Round: r.ID, Amount: amt, Tag: "bid"}}, o.NowMs + cd + 60
	}
	return nil, wake
}
