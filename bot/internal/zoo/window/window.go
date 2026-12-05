// Package window holds two scrimmage seats that play like the decoy (bot/internal/zoo/decoy) except during one
// window of the game, where they do one thing that rivals must react to (card #126). The report compares each
// rival before, during and after the window.
//
//   - dumper-window: between From and To (fractions of the estimated game length, default 0.20-0.30) it prices
//     its stores in one zone barely above cost (CheapMarkup x the cheapest listed drill), then goes back to the
//     decoy's price. The zone is the one, among those its stores serve, with the most rival-owned stores
//     (Zone picks one by name).
//   - cornerer-window: between From and To (default 0.45-0.55) it buys the cheapest drill's spare capacity in
//     short contracts (DrillDurFrac of the cap), at most DrillCash of its cash per signing, offered at the
//     listed price + DrillPremium (2: ahead of the usual listed + 1) so the queue starts them first.
//
// The game length is the decoy's estimate: playingTicks when known, else the duration cap / 0.1. No window opens
// before the cap is known, and only one window opens per game. Window edges and every corner contract are marks
// (Marks), which the live driver writes to its log.
package window

import (
	"encoding/json"
	"fmt"
	"math"
	"sort"
	"strings"

	"hackitall/bot/internal/core"
	"hackitall/bot/internal/zoo/decoy"
)

// Kind of window.
const (
	KindPrice = "price"
	KindDrill = "drill"
)

// Params of a window seat.
type Params struct {
	From float64 `json:"from"` // the window opens at From x the estimated game length ...
	To   float64 `json:"to"`   // ... and closes at To x it

	CheapMarkup float64 `json:"cheapMarkup"` // price window: price = ceil(CheapMarkup x the cheapest listed drill)
	Zone        string  `json:"zone"`        // price window: the zone by name ("" = most rival stores)

	DrillDurFrac float64 `json:"drillDurFrac"` // drill window: contracts run this share of the cap (at least 3 ticks)
	DrillCash    float64 `json:"drillCash"`    // drill window: one signing takes at most this share of the cash
	DrillPremium int64   `json:"drillPremium"` // drill window: offered price = listed + this

	Play decoy.Params `json:"play"` // everything outside the window
}

// Defaults for a kind.
func Defaults(kind string) Params {
	p := Params{CheapMarkup: 1.08, DrillDurFrac: 0.3, DrillCash: 0.3, DrillPremium: 2, Play: decoy.Defaults()}
	if kind == KindPrice {
		p.From, p.To = 0.20, 0.30
	} else {
		p.From, p.To = 0.45, 0.55
	}
	return p
}

func (p Params) check() error {
	if p.From < 0 || p.To <= p.From || p.To > 1.5 || p.CheapMarkup < 1 || p.DrillDurFrac <= 0 || p.DrillDurFrac > 1 ||
		p.DrillCash <= 0 || p.DrillCash > 1 || p.DrillPremium < 0 {
		return fmt.Errorf("window: params out of range %+v", p)
	}
	return nil
}

// Bot is a window seat.
type Bot struct {
	name, kind string
	p          Params
	d          *decoy.Bot

	open, done bool
	zone       int64              // price window: the zone
	zoneStores []int64            // price window: its stores in that zone at the start
	sent       map[int64]int64    // price window: store -> cheap price sent
	cornerEnd  int64              // drill window: tick its corner contracts end
	corners    map[cornerKey]bool // drill window: the contracts it signed (hidden from the decoy)
	cancelled  map[int64]bool     // drill window: corner contracts it cancelled
	drill      int64              // drill window: the drill it corners
	marks      []map[string]any
	c          map[string]float64
}

// New builds a window seat of the given kind.
func New(name, kind string, p Params) (*Bot, error) {
	if err := p.check(); err != nil {
		return nil, err
	}
	d, err := decoy.New(p.Play)
	if err != nil {
		return nil, fmt.Errorf("%s play: %w", name, err)
	}
	return &Bot{name: name, kind: kind, p: p, d: d, sent: map[int64]int64{}, corners: map[cornerKey]bool{},
		cancelled: map[int64]bool{}, c: map[string]float64{}}, nil
}

func register(name, kind string) {
	core.Register(name, func(raw json.RawMessage, seed int64) (core.Strategy, error) {
		p := Defaults(kind)
		if len(raw) > 0 && strings.TrimSpace(string(raw)) != "null" {
			dec := json.NewDecoder(strings.NewReader(string(raw)))
			dec.DisallowUnknownFields()
			if err := dec.Decode(&p); err != nil {
				return nil, fmt.Errorf("%s: %w", name, err)
			}
		}
		return New(name, kind, p)
	})
}

func init() {
	register("dumper-window", KindPrice)
	register("cornerer-window", KindDrill)
}

func (b *Bot) Name() string { return b.name }

// Report: counters for the league's per-house telemetry.
func (b *Bot) Report() map[string]float64 {
	out := map[string]float64{}
	for k, v := range b.d.Report() {
		out[k] = v
	}
	for k, v := range b.c {
		out[k] = v
	}
	return out
}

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

// Bounds is the window [start, stop) in ticks, ok=false while the game length is unknown.
func (b *Bot) Bounds(o *core.Obs) (start, stop, end int64, ok bool) {
	if b.d.Cap() <= 0 && o.Set.PlayingTicks <= 0 {
		return 0, 0, 0, false
	}
	end = b.d.EstimatedEnd(o)
	return int64(math.Floor(b.p.From * float64(end))), int64(math.Ceil(b.p.To * float64(end))), end, true
}

// Open reports whether its window is open now.
func (b *Bot) Open() bool { return b.open }

// Act implements core.Strategy.
// cornerKey identifies a corner contract in the contracts event (which carries no tag).
type cornerKey struct {
	supplier, store, price, submit int64
	qty, dur                       int
}

func keyOf(c core.Contract) cornerKey {
	return cornerKey{c.SupplierID, c.StoreID, c.Price, c.EndTick - int64(c.Duration), c.Qty, c.Duration}
}

// hideCorners: the decoy does not see the corner contracts (it would count them as cover and cancel the queued
// ones as its own); the seat itself cancels a corner contract still queued a tick after signing (a queued
// contract expires at its end with nothing back; a cancel returns 80 %).
func (b *Bot) hideCorners(o *core.Obs) (*core.Obs, []core.Action) {
	if len(b.corners) == 0 {
		return o, nil
	}
	view := *o
	view.Contracts = nil
	var acts []core.Action
	for _, c := range o.Contracts {
		if !b.corners[keyOf(c)] {
			view.Contracts = append(view.Contracts, c)
			continue
		}
		if c.Status == core.Queued && o.Why == core.WhyTick && o.Tick > c.EndTick-int64(c.Duration) && !b.cancelled[c.ID] {
			b.cancelled[c.ID] = true
			b.c["cornerCancels"]++
			acts = append(acts, core.Action{Kind: core.Cancel, Contract: c.ID, Tag: "bulk"})
		}
	}
	return &view, acts
}

func (b *Bot) Act(o *core.Obs) ([]core.Action, int64) {
	view, own := b.hideCorners(o)
	acts, wake := b.d.Act(view)
	acts = append(own, acts...)
	if o.Phase != core.Playing || b.done {
		return acts, wake
	}
	start, stop, end, ok := b.Bounds(o)
	if !ok {
		return acts, wake
	}
	in := o.Tick >= start && o.Tick < stop
	switch {
	case in && !b.open:
		if !b.begin(o, start, stop, end) {
			b.done = true // nothing to do (no store in any zone, no drill): no window this game
			return acts, wake
		}
		b.open = true
	case !in && b.open:
		b.open, b.done = false, true
		b.mark(b.edge(o, "end", start, stop, end))
		return acts, wake
	}
	if !b.open {
		return acts, wake
	}
	if b.kind == KindPrice {
		return b.priceWindow(o, acts), wake
	}
	return append(acts, b.drillWindow(o, stop)...), wake
}

func (b *Bot) edge(o *core.Obs, edge string, start, stop, end int64) map[string]any {
	m := map[string]any{"type": "window", "kind": b.kind, "edge": edge, "tick": o.Tick, "from": start, "to": stop,
		"end": end, "at": o.NowMs}
	if b.kind == KindPrice {
		m["zone"], m["stores"] = b.zone, b.zoneStores
		for _, z := range o.Zones {
			if z.ID == b.zone {
				m["zoneName"] = z.Name
			}
		}
		m["price"], m["normal"] = b.cheap(o), b.d.PriceFor(o)
	} else {
		m["drill"] = b.drill
		for _, s := range o.Suppliers {
			if s.ID == b.drill {
				m["drillName"], m["capacity"], m["used"], m["listed"] = s.Name, s.Capacity, s.Used, s.Price
			}
		}
	}
	return m
}

func (b *Bot) begin(o *core.Obs, start, stop, end int64) bool {
	if b.kind == KindPrice {
		z, stores := b.pickZone(o)
		if z == 0 {
			return false
		}
		b.zone, b.zoneStores = z, stores
	} else {
		sp, ok := cheapest(o)
		if !ok {
			return false
		}
		b.drill = sp.ID
	}
	b.c["windows"]++
	b.mark(b.edge(o, "start", start, stop, end))
	return true
}

func cheapest(o *core.Obs) (core.Supplier, bool) {
	var best core.Supplier
	found := false
	for _, s := range o.Suppliers {
		if s.Price > 0 && (!found || s.Price < best.Price || s.Price == best.Price && s.ID < best.ID) {
			best, found = s, true
		}
	}
	return best, found
}

func (b *Bot) cheap(o *core.Obs) int64 {
	sp, ok := cheapest(o)
	if !ok {
		return 0
	}
	return int64(math.Ceil(b.p.CheapMarkup * float64(sp.Price)))
}

// pickZone: among the zones its stores serve, the named one, else the one with the most rival-owned stores
// (then the most people, then the lowest id). It returns the zone and its own stores there.
func (b *Bot) pickZone(o *core.Obs) (int64, []int64) {
	mine := map[int64]bool{}
	for _, m := range o.Mine {
		mine[m.ID] = true
	}
	owner := map[int64]string{}
	for _, s := range o.Stores {
		owner[s.ID] = s.Owner
	}
	type cand struct {
		id     int64
		rivals int
		pop    int
		stores []int64
		byName bool
	}
	var cs []cand
	for _, z := range o.Zones {
		c := cand{id: z.ID, pop: z.Population, byName: b.p.Zone != "" && strings.EqualFold(z.Name, b.p.Zone)}
		for _, id := range z.Stores {
			switch {
			case mine[id]:
				c.stores = append(c.stores, id)
			case owner[id] != "" && owner[id] != o.Me:
				c.rivals++
			}
		}
		if len(c.stores) > 0 {
			cs = append(cs, c)
		}
	}
	if len(cs) == 0 {
		return 0, nil
	}
	sort.Slice(cs, func(i, j int) bool {
		a, c := cs[i], cs[j]
		if a.byName != c.byName {
			return a.byName
		}
		if a.rivals != c.rivals {
			return a.rivals > c.rivals
		}
		if a.pop != c.pop {
			return a.pop > c.pop
		}
		return a.id < c.id
	})
	return cs[0].id, cs[0].stores
}

// priceWindow replaces the decoy's prices for the window's stores with the cheap price.
func (b *Bot) priceWindow(o *core.Obs, acts []core.Action) []core.Action {
	in := map[int64]bool{}
	for _, id := range b.zoneStores {
		in[id] = true
	}
	out := acts[:0:0]
	for _, a := range acts {
		if a.Kind == core.SetPrice && in[a.Store] {
			continue
		}
		out = append(out, a)
	}
	want := b.cheap(o)
	if want <= 0 {
		return out
	}
	for _, m := range o.Mine {
		if !in[m.ID] || m.Price == want {
			continue
		}
		if b.sent[m.ID] == want && o.Why != core.WhyTick {
			continue // sent, not confirmed yet: again at the next tick at the earliest
		}
		b.sent[m.ID] = want
		b.c["cheapPrices"]++
		out = append(out, core.Action{Kind: core.SetPrice, Store: m.ID, Price: want, Tag: "price"})
	}
	return out
}

// drillWindow signs the cheapest drill's spare capacity in short contracts whenever the previous ones end.
func (b *Bot) drillWindow(o *core.Obs, stop int64) []core.Action {
	if o.Why != core.WhyTick || o.Tick < b.cornerEnd || len(o.Mine) == 0 {
		return nil
	}
	var sp core.Supplier
	found := false
	for _, s := range o.Suppliers {
		if s.ID == b.drill {
			sp, found = s, true
		}
	}
	if !found || sp.Price <= 0 {
		return nil
	}
	cp := b.d.Cap()
	if cp <= 0 {
		return nil
	}
	// At least 3 ticks: a 2-tick contract still queued is seen a tick late and has expired before the cancel lands
	// (rehearsal 3: "Contract already EXPIRED").
	dur := max(3, int(math.Round(b.p.DrillDurFrac*float64(cp))))
	dur = min(dur, cp, int(stop-o.Tick)+1)
	if dur < 3 {
		return nil
	}
	price := sp.Price + b.p.DrillPremium
	qty := sp.Capacity - sp.Used
	if afford := int(b.p.DrillCash * float64(o.Balance) / float64(price*int64(dur))); qty > afford {
		qty = afford
	}
	if qty < 1 {
		b.c["cornerSkips"]++
		return nil
	}
	var acts []core.Action
	left := qty
	for i, m := range o.Mine {
		q := left / (len(o.Mine) - i)
		if q < 1 {
			continue
		}
		left -= q
		acts = append(acts, core.Action{Kind: core.Sign, Supplier: sp.ID, Store: m.ID, Qty: q, Price: price, Dur: dur, Tag: "bulk"})
		b.corners[cornerKey{sp.ID, m.ID, price, o.Tick, q, dur}] = true
	}
	b.cornerEnd = o.Tick + int64(dur)
	b.c["corners"]++
	b.mark(map[string]any{"type": "corner", "tick": o.Tick, "drill": sp.ID, "qty": qty, "price": price, "dur": dur,
		"capacity": sp.Capacity, "used": sp.Used, "at": o.NowMs})
	return acts
}
