// Package decoy is the house we show other teams in unofficial scrimmages (card #116). It is built to look
// plausible but weak, and to teach whoever studies it the wrong lessons:
//
//   - Auction: one flat, legible ceiling per store (Ceiling x the starting cash), set clearly below what our
//     real bot pays for the stores it wants. Bids come early in the round on a coarse grid (OpenBid, then
//     +Step), never in the last seconds. A team that learns "beat the decoy by one step" anchors below us.
//   - Anti-rush: in the first PushRounds rounds it raises contested stores up to its ceiling and drops out, so
//     whoever rushes the opening pays more for it in the scrimmage: rushing looks expensive.
//   - It still wants a store: after TargetFrom of the rounds it bids on stores with a small shelf (a metric our
//     bot does not rank by), uncontested ones included, and with no store late in the auction it takes anything
//     under the same ceiling. It should never look broken (no store = DNQ).
//   - Supply: long contracts (up to DurFrac x the duration cap, shorter only while cash is short) from one or
//     two of the cheapest drills, then rare refills when the cover ran out and the shelf is low. The quantity
//     follows its own measured sales (stock drain), nothing else. The cap is learned from the refusal of its
//     first, over-long contract, like any bot that reads the error message. Stuck queued contracts are cancelled.
//   - Pricing: Markup x the cheapest listed drill price, sent once, no rating logic, never unpriced.
//
// It shares no code with our real bot (internal/spice) or with the ported rival bots: it reads only core.Obs.
// Every knob is in Params, with defaults in Defaults().
package decoy

import (
	"encoding/json"
	"fmt"
	"math"
	"sort"
	"strings"

	"hackitall/bot/internal/core"
)

// Params are every knob of the decoy. Shares are of the starting cash unless said otherwise.
type Params struct {
	// Auction.
	Ceiling       float64 `json:"ceiling"`       // the most it ever bids on one store, share of the starting cash
	OpenBid       float64 `json:"openBid"`       // its first bid on a round (the bid grid starts here)
	Step          float64 `json:"step"`          // the grid step: every bid is OpenBid + k x Step (or the ceiling)
	EarlyWindow   float64 `json:"earlyWindow"`   // bids only in the first EarlyWindow of a round's time
	ThinkMs       int64   `json:"thinkMs"`       // waits this long after a round opens, and between two of its bids
	PushRounds    int     `json:"pushRounds"`    // the first PushRounds rounds: raise contested stores to the ceiling
	TargetFrom    float64 `json:"targetFrom"`    // from this share of the rounds closed: bid on small-shelf stores
	ShelfQuant    float64 `json:"shelfQuant"`    // small shelf = at or below this quantile of the map's known shelves
	RescuePerSlot int     `json:"rescuePerSlot"` // no store and at most this many rounds left per free slot: any store
	RescueCeiling float64 `json:"rescueCeiling"` // ... up to this share (scarce maps sell every store above Ceiling)
	WantStores    int     `json:"wantStores"`    // stores it wants (never more than the server allows)

	// Supply.
	FirstDur       int     `json:"firstDur"`       // the duration its first contract asks for; the refusal names the cap
	DurFrac        float64 `json:"durFrac"`        // contracts run this share of the cap ...
	MinDurFrac     float64 `json:"minDurFrac"`     // ... or, short of cash, down to this share (then it buys less per tick)
	Drills         int     `json:"drills"`         // an order is split over this many of the cheapest drills with room
	DrillPriceMax  float64 `json:"drillPriceMax"`  // buys only from drills listed at most this x the cheapest ...
	FallbackMargin float64 `json:"fallbackMargin"` // ... unless they are all full or busy: then any drill with our price / its price >= this
	QtyShelf       float64 `json:"qtyShelf"`       // first order, units per tick as a share of the shelf
	SalesCover     float64 `json:"salesCover"`     // later orders: this x its measured sales per tick ...
	Grow           float64 `json:"grow"`           // ... and at least Grow x its last order when the shelf ran empty
	SpendShare     float64 `json:"spendShare"`     // one round of buying may take this share of the cash
	RefillBelow    float64 `json:"refillBelow"`    // refill when the cover ran out and stock < this share of the shelf
	QueueTicks     int     `json:"queueTicks"`     // cancel a contract still queued this many ticks after signing
	SignWait       int     `json:"signWait"`       // after signing for a store, wait this many ticks for the contract to show up

	// Pricing.
	Markup float64 `json:"markup"` // price = Markup x the cheapest listed drill price
}

// Defaults: ceiling 22 % of the starting cash per store (spice pays about 40 % per store at T = 500 on the finals
// maps, card #116 report); bid grid 6 %, 9 %, ... 21 %, then 22 %; markup 1.7.
func Defaults() Params {
	return Params{
		Ceiling: 0.22, OpenBid: 0.06, Step: 0.03, EarlyWindow: 0.6, ThinkMs: 900, PushRounds: 6,
		TargetFrom: 0.45, ShelfQuant: 0.5, RescuePerSlot: 3, RescueCeiling: 0.45, WantStores: 2,
		FirstDur: 1000, DurFrac: 1.0, MinDurFrac: 0.2, Drills: 2, DrillPriceMax: 1.15, FallbackMargin: 1.25, QtyShelf: 0.25,
		SalesCover: 1.1, Grow: 1.5, SpendShare: 0.7, RefillBelow: 0.3, QueueTicks: 2,
		SignWait: 2, Markup: 1.7,
	}
}

func (p Params) check() error {
	bad := p.Ceiling <= 0 || p.Ceiling > 1 || p.OpenBid <= 0 || p.OpenBid > p.Ceiling || p.Step <= 0 ||
		p.EarlyWindow <= 0 || p.EarlyWindow > 1 || p.ThinkMs < 0 || p.PushRounds < 0 || p.TargetFrom < 0 ||
		p.ShelfQuant < 0 || p.ShelfQuant > 1 || p.RescuePerSlot < 0 || p.RescueCeiling < p.Ceiling || p.RescueCeiling > 1 || p.WantStores < 1 ||
		p.FirstDur < 2 || p.DurFrac <= 0 || p.DurFrac > 1 || p.MinDurFrac <= 0 || p.MinDurFrac > p.DurFrac ||
		p.Drills < 1 || p.DrillPriceMax < 1 || p.FallbackMargin < 1 || p.QtyShelf <= 0 || p.SalesCover <= 0 || p.Grow < 1 ||
		p.SpendShare <= 0 || p.SpendShare > 1 || p.RefillBelow < 0 || p.QueueTicks < 1 || p.SignWait < 1 || p.Markup < 1
	if bad {
		return fmt.Errorf("decoy: params out of range %+v", p)
	}
	return nil
}

// Bot is the decoy strategy.
type Bot struct {
	p Params

	cap       int               // the duration cap, 0 while unknown
	probing   bool              // the over-long first contract is out
	lastBid   int64             // NowMs of its last bid
	retryAt   int64             // after RATE_LIMITED
	sentPrice map[int64]int64   // store -> the price it sent
	bought    map[int64]bool    // store -> it has bought for it once
	signedAt  map[int64]int64   // store -> tick of its last contract attempt
	cancelled map[int64]bool    // contracts it cancelled
	busy      map[int64]int64   // drill -> tick until which it avoids it (a contract got stuck there)
	stuck     map[int64]int     // drill -> how many of its contracts got stuck there (the back-off doubles)
	sales     map[int64]float64 // store -> measured sales per tick (moving average of the stock drain)
	prev      map[int64]int     // store -> stock at the previous tick
	lastQty   map[int64]int     // store -> units per tick of its last order
	ranEmpty  map[int64]bool    // store -> its shelf ran empty while supplied since the last order
	prevTick  int64
	c         map[string]float64
}

// New builds a decoy with the given params.
func New(p Params) (*Bot, error) {
	if err := p.check(); err != nil {
		return nil, err
	}
	return &Bot{p: p, lastBid: -1 << 60, sentPrice: map[int64]int64{}, bought: map[int64]bool{},
		signedAt: map[int64]int64{}, cancelled: map[int64]bool{}, busy: map[int64]int64{},
		stuck: map[int64]int{}, sales: map[int64]float64{}, prev: map[int64]int{}, lastQty: map[int64]int{}, ranEmpty: map[int64]bool{}, prevTick: -1, c: map[string]float64{}}, nil
}

func init() {
	core.Register("decoy", func(raw json.RawMessage, seed int64) (core.Strategy, error) {
		p := Defaults()
		if len(raw) > 0 && strings.TrimSpace(string(raw)) != "null" {
			dec := json.NewDecoder(strings.NewReader(string(raw)))
			dec.DisallowUnknownFields()
			if err := dec.Decode(&p); err != nil {
				return nil, fmt.Errorf("decoy: %w", err)
			}
		}
		return New(p)
	})
}

func (b *Bot) Name() string { return "decoy" }

// Params returns the decoy's knobs.
func (b *Bot) Params() Params { return b.p }

// Report: counters for the league's per-house telemetry.
func (b *Bot) Report() map[string]float64 {
	out := make(map[string]float64, len(b.c))
	for k, v := range b.c {
		out[k] = v
	}
	return out
}

// Act implements core.Strategy.
func (b *Bot) Act(o *core.Obs) ([]core.Action, int64) {
	b.observe(o)
	acts := b.prices(o)
	switch o.Phase {
	case core.Auction:
		a, wake := b.auction(o)
		return append(acts, a...), wake
	case core.Playing:
		return append(acts, b.supply(o)...), 0
	}
	return acts, 0
}

// observe reads the results of its earlier actions.
func (b *Bot) observe(o *core.Obs) {
	for _, r := range o.Results {
		a := r.Action
		switch {
		case r.Code == "DURATION_LIMIT" && r.Limit > 0:
			b.cap, b.probing = r.Limit, false
			delete(b.signedAt, a.Store) // sign again now, within the cap
		case r.Code == "RATE_LIMITED":
			b.retryAt = o.NowMs + r.RetryMs + 50
		case a.Kind == core.Sign && a.Tag == "first" && !r.OK:
			b.probing = false
			if r.Code == "INSUFFICIENT_FUNDS" && b.cap == 0 {
				b.cap = b.p.FirstDur // the server checks the duration before the cash: the cap is at least this
				delete(b.signedAt, a.Store)
			}
		case a.Kind == core.Sign && r.OK:
			if a.Tag == "first" {
				b.probing, b.cap = false, b.p.FirstDur // accepted: a very long game
			}
			b.bought[a.Store] = true
		case a.Kind == core.Sign && !r.OK:
			delete(b.signedAt, a.Store) // refused: nothing is coming, buy again
		case a.Kind == core.SetPrice && !r.OK:
			delete(b.sentPrice, a.Store) // send it again
		}
	}
	if o.Set.MaxContractDur > 0 && b.cap == 0 {
		b.cap = o.Set.MaxContractDur
	}
}

// ---- pricing ----

func cheapest(o *core.Obs) (core.Supplier, bool) {
	if len(o.Suppliers) == 0 {
		return core.Supplier{}, false
	}
	best := o.Suppliers[0]
	for _, s := range o.Suppliers[1:] {
		if s.Price < best.Price {
			best = s
		}
	}
	return best, best.Price > 0
}

// PriceFor is the decoy's price: Markup x the cheapest listed drill price.
func (b *Bot) PriceFor(o *core.Obs) int64 {
	sp, ok := cheapest(o)
	if !ok {
		return 0
	}
	return int64(math.Round(b.p.Markup * float64(sp.Price)))
}

func (b *Bot) prices(o *core.Obs) []core.Action {
	want := b.PriceFor(o)
	if want <= 0 {
		return nil
	}
	var acts []core.Action
	for _, m := range o.Mine {
		if m.Price == want {
			b.sentPrice[m.ID] = want
			continue
		}
		if sent, ok := b.sentPrice[m.ID]; ok && sent == want && o.Why != core.WhyTick {
			continue // sent, not confirmed yet: send it again at the next tick at the earliest
		}
		b.sentPrice[m.ID] = want
		acts = append(acts, core.Action{Kind: core.SetPrice, Store: m.ID, Price: want, Tag: "price"})
	}
	return acts
}

// ---- auction ----

func (b *Bot) maxStores(o *core.Obs) int {
	n := b.p.WantStores
	if o.Set.MaxStores > 0 && o.Set.MaxStores < n {
		n = o.Set.MaxStores
	}
	return n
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

func startCash(o *core.Obs) float64 {
	if o.Set.StartingBalance > 0 {
		return float64(o.Set.StartingBalance)
	}
	return 100_000
}

// CeilingAmount is its flat per-store ceiling in cash (the rescue ceiling in rescue mode).
func (b *Bot) CeilingAmount(o *core.Obs, mode Mode) int64 {
	if mode == ModeRescue {
		return int64(math.Round(b.p.RescueCeiling * startCash(o)))
	}
	return int64(math.Round(b.p.Ceiling * startCash(o)))
}

// NextBid is the next point of its bid grid above high, capped at the ceiling of the mode; 0 = none.
func (b *Bot) NextBid(o *core.Obs, high int64, mode Mode) int64 {
	ceil := b.CeilingAmount(o, mode)
	if high >= ceil {
		return 0
	}
	s := startCash(o)
	open, step := b.p.OpenBid*s, b.p.Step*s
	amt := open
	if float64(high) >= open {
		amt = open + (math.Floor((float64(high)-open)/step)+1)*step
	}
	a := int64(math.Round(amt))
	if a <= high {
		a = high + 1
	}
	if a > ceil {
		a = ceil
	}
	return a
}

// smallShelf: the store's shelf is at or below the ShelfQuant quantile of the shelves it knows.
func (b *Bot) smallShelf(o *core.Obs, storeID int64) bool {
	var shelves []int
	mine := 0
	for _, s := range o.Stores {
		if s.Shelf > 0 {
			shelves = append(shelves, s.Shelf)
		}
		if s.ID == storeID {
			mine = s.Shelf
		}
	}
	if mine == 0 || len(shelves) == 0 {
		return false
	}
	sort.Ints(shelves)
	return mine <= shelves[int(math.Floor(b.p.ShelfQuant*float64(len(shelves)-1)))]
}

// Mode says why (if at all) it bids on a round.
type Mode string

const (
	ModeNone   Mode = ""
	ModePush   Mode = "push"   // opening rounds: raise a contested store to the ceiling, then drop out
	ModeTarget Mode = "target" // later rounds: try to win a small-shelf store
	ModeRescue Mode = "rescue" // no store and few rounds left: any store
)

// ModeFor says why (if at all) it bids on round r now.
func (b *Bot) ModeFor(o *core.Obs, r core.Round) Mode {
	n, _ := holding(o)
	free := b.maxStores(o) - n
	if free <= 0 {
		return ModeNone
	}
	total, closed := len(o.Stores), len(o.Closed)
	if n == 0 && total > 0 && total-closed <= b.p.RescuePerSlot*free {
		return ModeRescue
	}
	if closed < b.p.PushRounds {
		if r.HighBid > 0 && r.Leader != "" && r.Leader != o.Me {
			return ModePush
		}
		return ModeNone
	}
	if total > 0 && float64(closed) >= b.p.TargetFrom*float64(total) && b.smallShelf(o, r.StoreID) {
		return ModeTarget
	}
	return ModeNone
}

func roundMs(o *core.Obs) int64 {
	if o.Set.RoundSeconds > 0 {
		return int64(o.Set.RoundSeconds) * 1000
	}
	return 10_000
}

func (b *Bot) auction(o *core.Obs) ([]core.Action, int64) {
	n, committed := holding(o)
	if n >= b.maxStores(o) {
		return nil, 0
	}
	cd := o.Set.BidCooldownMs
	if cd <= 0 {
		cd = 500
	}
	gap := max(b.p.ThinkMs, cd+50)
	readyAt := max(b.lastBid+gap, b.retryAt)
	rms := roundMs(o)
	var wake int64
	for _, r := range o.Open {
		if (r.Leader != "" && r.Leader == o.Me) || o.NowMs >= r.EndsAtMs {
			continue
		}
		mode := b.ModeFor(o, r)
		if mode == ModeNone {
			continue // it comes back when the round changes (a rival's bid can make it a push round)
		}
		opened := r.EndsAtMs - rms
		last := opened + int64(b.p.EarlyWindow*float64(rms)) // its bidding window closes here
		if mode == ModeRescue {
			last = r.EndsAtMs - 1500
		}
		amt := b.NextBid(o, r.HighBid, mode)
		if amt <= 0 || amt > o.Balance-committed || (o.Set.MaxBid > 0 && amt > o.Set.MaxBid) {
			continue
		}
		if o.Set.MinBid > 0 && amt < o.Set.MinBid {
			amt = o.Set.MinBid
		}
		at := max(readyAt, opened+b.p.ThinkMs)
		if at > last || o.NowMs > last {
			continue // its window is over (or will be before it may bid)
		}
		if o.NowMs < at {
			if wake == 0 || at < wake {
				wake = at
			}
			continue
		}
		b.lastBid = o.NowMs
		b.c["bids"]++
		b.c["bids_"+string(mode)]++
		return []core.Action{{Kind: core.Bid, Round: r.ID, Amount: amt, Tag: string(mode)}}, o.NowMs + gap
	}
	return nil, wake
}

// ---- supply ----

func (b *Bot) covered(o *core.Obs, storeID int64) bool {
	for _, c := range o.Contracts {
		if c.StoreID == storeID && c.EndTick > o.Tick+1 && !b.cancelled[c.ID] {
			return true
		}
	}
	return false
}

// track measures each store's sales per tick from its stock drain: last stock + this tick's deliveries - stock.
// A full shelf (overflow) says nothing; an empty one says "at least this much".
func (b *Bot) track(o *core.Obs) {
	if o.Why != core.WhyTick || o.Tick == b.prevTick {
		return
	}
	consecutive := o.Tick == b.prevTick+1
	for _, m := range o.Mine {
		last, ok := b.prev[m.ID]
		b.prev[m.ID] = m.Stock
		if !ok || !consecutive || float64(m.Stock) >= 0.95*float64(m.Shelf) {
			continue
		}
		delivered := 0
		for _, c := range o.Contracts {
			if c.StoreID == m.ID && c.Status == core.Active && c.StartTick >= 0 && c.StartTick < o.Tick && o.Tick <= c.EndTick {
				delivered += c.Qty
			}
		}
		drain := float64(last + delivered - m.Stock)
		if drain < 0 {
			continue
		}
		if m.Stock == 0 {
			if delivered > 0 {
				b.ranEmpty[m.ID] = true
			}
			continue // censored: it would have sold more; the refill grows instead
		}
		if est, ok := b.sales[m.ID]; ok {
			b.sales[m.ID] = 0.8*est + 0.2*drain
		} else {
			b.sales[m.ID] = drain
		}
	}
	b.prevTick = o.Tick
}

// unstick cancels contracts still QUEUED QueueTicks after they were signed (80 % back) and keeps away from
// that drill for a while.
func (b *Bot) unstick(o *core.Obs) []core.Action {
	if o.Why != core.WhyTick {
		return nil
	}
	var acts []core.Action
	for _, c := range o.Contracts {
		if c.Status != core.Queued || b.cancelled[c.ID] {
			continue
		}
		if o.Tick-(c.EndTick-int64(c.Duration)) < int64(b.p.QueueTicks) {
			continue
		}
		b.cancelled[c.ID] = true
		// Each cancel costs the engine's cancel penalty (20 % by default): back off a drill that keeps queueing
		// us for twice as long each time, so a crowded drill is not bought into and cancelled over and over.
		n := min(b.stuck[c.SupplierID], 4)
		b.stuck[c.SupplierID]++
		b.busy[c.SupplierID] = o.Tick + int64(max(2, b.cap/2))<<n
		delete(b.signedAt, c.StoreID)
		b.c["cancels"]++
		acts = append(acts, core.Action{Kind: core.Cancel, Contract: c.ID, Tag: "stuck"})
	}
	return acts
}

type part struct {
	sp  core.Supplier
	qty int
}

// split spreads qty over up to Drills of the cheapest drills that have room (60/40 over two), within
// DrillPriceMax x the cheapest price, skipping drills where one of its contracts got stuck lately.
func (b *Bot) split(o *core.Obs, qty int, taken map[int64]int) []part {
	sups := append([]core.Supplier(nil), o.Suppliers...)
	sort.SliceStable(sups, func(i, j int) bool { return sups[i].Price < sups[j].Price })
	free := func(s core.Supplier) int { return s.Capacity - s.Used - taken[s.ID] }
	pick := func(limit float64) []core.Supplier {
		var room []core.Supplier
		for _, s := range sups {
			if float64(s.Price) > limit {
				break
			}
			if until, ok := b.busy[s.ID]; ok && o.Tick < until {
				continue
			}
			if free(s) > 0 {
				room = append(room, s)
			}
		}
		return room
	}
	room := pick(b.p.DrillPriceMax * float64(sups[0].Price))
	if len(room) == 0 {
		// Every cheap drill is full or keeps queueing us (a crowded room): any drill that still leaves
		// FallbackMargin between its price and ours.
		room = pick(b.p.Markup * float64(sups[0].Price) / b.p.FallbackMargin)
	}
	if len(room) == 0 {
		return nil // try again next tick
	}
	if b.p.Drills >= 2 && len(room) >= 2 && qty >= 2 {
		q1 := min(int(math.Ceil(0.6*float64(qty))), free(room[0]))
		q2 := min(qty-q1, free(room[1]))
		parts := []part{{room[0], q1}}
		if q2 > 0 {
			parts = append(parts, part{room[1], q2})
		}
		return parts
	}
	return []part{{room[0], min(qty, free(room[0]))}}
}

// OrderQty is the units per tick it orders for a store: a shelf share at first, then SalesCover x its sales,
// and at least Grow x its last order when the shelf ran empty since.
func (b *Bot) OrderQty(m core.MyStore) int {
	q := b.p.QtyShelf * float64(m.Shelf)
	if b.bought[m.ID] {
		if est, ok := b.sales[m.ID]; ok {
			q = b.p.SalesCover * est
		}
		if last := b.lastQty[m.ID]; b.ranEmpty[m.ID] && last > 0 {
			q = math.Max(q, b.p.Grow*float64(last))
		}
	}
	return max(1, min(m.Shelf, int(math.Round(q))))
}

func (b *Bot) supply(o *core.Obs) []core.Action {
	b.track(o)
	if len(o.Mine) == 0 || len(o.Suppliers) == 0 || b.probing {
		return nil
	}
	acts := b.unstick(o)
	var needs []core.MyStore
	for _, m := range o.Mine {
		if b.covered(o, m.ID) {
			continue
		}
		// A live server lists a new contract only in a later contracts event: without this wait it would
		// sign the same order again on the next tick.
		if t, ok := b.signedAt[m.ID]; ok && o.Tick-t < int64(b.p.SignWait) {
			continue
		}
		if b.bought[m.ID] && float64(m.Stock) >= b.p.RefillBelow*float64(m.Shelf) {
			continue
		}
		needs = append(needs, m)
	}
	if len(needs) == 0 {
		return acts
	}
	if b.cap == 0 {
		// The first contract asks for FirstDur ticks, its first order per tick from the cheapest drill: the
		// server refuses an over-long contract before it charges anything, and names the cap.
		m := needs[0]
		sp, _ := cheapest(o)
		b.probing = true
		b.signedAt[m.ID] = o.Tick
		b.c["firstContract"]++
		return append(acts, core.Action{Kind: core.Sign, Supplier: sp.ID, Store: m.ID, Qty: min(b.OrderQty(m), sp.Capacity),
			Price: sp.Price, Dur: b.p.FirstDur, Tag: "first"})
	}
	maxDur := int(math.Round(b.p.DurFrac * float64(b.cap)))
	if t := int64(o.Set.PlayingTicks); t > 0 && o.Tick+int64(maxDur) > t {
		maxDur = int(t - o.Tick)
	}
	if maxDur < 2 {
		return acts
	}
	minDur := min(maxDur, max(2, int(math.Round(b.p.MinDurFrac*float64(b.cap)))))
	budget := b.p.SpendShare * float64(o.Balance) / float64(len(needs))
	taken := map[int64]int{}
	for _, m := range needs {
		parts := b.split(o, b.OrderQty(m), taken)
		perTick := 0.0
		for _, pt := range parts {
			perTick += float64(pt.sp.Price) * float64(pt.qty)
		}
		if perTick <= 0 {
			continue
		}
		// As long as the cash allows, up to the cap; under minDur it buys less per tick instead.
		dur := maxDur
		if perTick*float64(dur) > budget {
			dur = max(minDur, int(budget/perTick))
		}
		if cost := perTick * float64(dur); cost > budget {
			f := budget / cost
			for i := range parts {
				parts[i].qty = int(math.Floor(float64(parts[i].qty) * f))
			}
		}
		signed, total := false, 0
		for _, pt := range parts {
			if pt.qty < 1 {
				continue
			}
			taken[pt.sp.ID] += pt.qty
			signed, total = true, total+pt.qty
			acts = append(acts, core.Action{Kind: core.Sign, Supplier: pt.sp.ID, Store: m.ID, Qty: pt.qty,
				Price: pt.sp.Price, Dur: dur, Tag: "buy"})
		}
		if signed {
			b.signedAt[m.ID] = o.Tick
			b.lastQty[m.ID], b.ranEmpty[m.ID] = total, false
			if b.bought[m.ID] {
				b.c["refills"]++
			} else {
				b.c["firstBuys"]++
			}
		}
	}
	return acts
}
