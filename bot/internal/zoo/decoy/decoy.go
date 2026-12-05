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
//   - Supply: keeps about its measured sales per tick under contract (cap-long contracts, cut to the estimated
//     end of the game, none in the last stretch), never more than the free shelf, signed only at drills with
//     room for the whole quantity (a small premium when room is tight). The cap is learned from the refusal of
//     its first, over-long contract, like any bot that reads the error message; the game length is estimated
//     from it. A contract that stays queued is cancelled once waiting is worth less than the refund.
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
	CapFrac        float64 `json:"capFrac"`        // the cap is about this share of the game (engine default 0.1): the end estimate
	DurFrac        float64 `json:"durFrac"`        // contracts run this share of the cap, cut to the estimated end ...
	MinDurFrac     float64 `json:"minDurFrac"`     // ... and none shorter than this share: near the end it stops buying
	LeadTicks      int     `json:"leadTicks"`      // a contract ending within this many ticks no longer counts as cover
	Drills         int     `json:"drills"`         // an order that fits no single drill is split over up to this many
	DrillPriceMax  float64 `json:"drillPriceMax"`  // buys only from drills listed at most this x the cheapest ...
	FallbackMargin float64 `json:"fallbackMargin"` // ... unless they are all full or busy: then any drill with our price / its price >= this
	RoomSlack      float64 `json:"roomSlack"`      // a drill with this x the quantity free takes the listed price ...
	Premium        float64 `json:"premium"`        // ... one with just enough room gets this premium (the queue serves the highest offer first)
	QtyShelf       float64 `json:"qtyShelf"`       // first order, units per tick as a share of the shelf
	SalesCover     float64 `json:"salesCover"`     // then it keeps this x its measured sales per tick under contract ...
	Grow           float64 `json:"grow"`           // ... or Grow x them after the shelf ran empty (it would have sold more)
	SalesAlpha     float64 `json:"salesAlpha"`     // weight of the latest tick in the sales average
	MinTopUp       float64 `json:"minTopUp"`       // a top-up below this share of the target is not worth a contract
	HighStock      float64 `json:"highStock"`      // no new contract while the shelf holds this share or more
	SpendShare     float64 `json:"spendShare"`     // one round of buying may take this share of the cash
	QueueTicks     int     `json:"queueTicks"`     // a queued contract is cancelled after max(QueueTicks, StuckFrac x its duration)
	StuckFrac      float64 `json:"stuckFrac"`      //   ticks: from then on waiting delivers less than the 80 % a cancel returns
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
		FirstDur: 1000, CapFrac: 0.1, DurFrac: 1.0, MinDurFrac: 0.2, LeadTicks: 2, Drills: 2, DrillPriceMax: 1.15,
		FallbackMargin: 1.25, RoomSlack: 1.25, Premium: 0.05, QtyShelf: 0.25, SalesCover: 1.05, Grow: 1.3,
		SalesAlpha: 0.3, MinTopUp: 0.15, HighStock: 0.5, SpendShare: 0.7, QueueTicks: 2, StuckFrac: 0.2,
		SignWait: 2, Markup: 1.7,
	}
}

func (p Params) check() error {
	bad := p.Ceiling <= 0 || p.Ceiling > 1 || p.OpenBid <= 0 || p.OpenBid > p.Ceiling || p.Step <= 0 ||
		p.EarlyWindow <= 0 || p.EarlyWindow > 1 || p.ThinkMs < 0 || p.PushRounds < 0 || p.TargetFrom < 0 ||
		p.ShelfQuant < 0 || p.ShelfQuant > 1 || p.RescuePerSlot < 0 || p.RescueCeiling < p.Ceiling || p.RescueCeiling > 1 || p.WantStores < 1 ||
		p.FirstDur < 2 || p.CapFrac <= 0 || p.CapFrac > 1 || p.DurFrac <= 0 || p.DurFrac > 1 || p.MinDurFrac <= 0 ||
		p.MinDurFrac > p.DurFrac || p.LeadTicks < 0 || p.Drills < 1 || p.DrillPriceMax < 1 || p.FallbackMargin < 1 ||
		p.RoomSlack < 1 || p.Premium < 0 || p.QtyShelf <= 0 || p.SalesCover <= 0 || p.Grow < 1 || p.SalesAlpha <= 0 ||
		p.SalesAlpha > 1 || p.MinTopUp < 0 || p.HighStock <= 0 || p.SpendShare <= 0 || p.SpendShare > 1 ||
		p.QueueTicks < 1 || p.StuckFrac <= 0 || p.SignWait < 1 || p.Markup < 1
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
	sales     map[int64]float64 // store -> measured sales per tick (moving average)
	prev      map[int64]int     // store -> stock at the previous tick
	owed      map[int64]int     // store -> units its ACTIVE contracts deliver at the next tick
	short     map[int64]bool    // store -> its shelf ran empty at the last tick
	signed    []signedRec       // its recent signatures (a drill's usedCapacity shows them only later)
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
		stuck: map[int64]int{}, sales: map[int64]float64{}, prev: map[int64]int{}, owed: map[int64]int{}, short: map[int64]bool{}, prevTick: -1, c: map[string]float64{}}, nil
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
//
// Engine facts this is built on (ContractService, SimulationEngine): a contract is prepaid in full and QUEUED;
// the queue starts contracts highest offer first, only if the drill has room for the whole quantity; endTick is
// fixed at signing, so a late start delivers fewer ticks for the same money, and one still queued at endTick
// expires with nothing back. Deliveries above the free shelf space are lost. A cancel returns the unused part
// minus a penalty (20 % by default). So: buy what sells, only where it fits, and nothing past the end.

// Cap is the contract duration cap it learned (0 while unknown).
func (b *Bot) Cap() int { return b.cap }

// EstimatedEnd is its estimate of the game's last tick (the game length when known, else cap / CapFrac; a huge
// number while the cap is unknown). Wrappers (card #126 windows) time their windows on it.
func (b *Bot) EstimatedEnd(o *core.Obs) int64 { return b.endTick(o) }

// endTick is its estimate of the last tick: the game length when known, else cap / CapFrac (the engine's cap is
// floor(playingTicks x fraction), 0.1 by default, so this errs early when the fraction is the default). Once the
// game runs past the estimate it only signs short contracts.
func (b *Bot) endTick(o *core.Obs) int64 {
	if o.Set.PlayingTicks > 0 {
		return int64(o.Set.PlayingTicks)
	}
	if b.cap <= 0 {
		return 1 << 40
	}
	return int64(math.Floor(float64(b.cap) / b.p.CapFrac))
}

// committed is the units per tick its contracts for the store will still deliver after the next LeadTicks
// (QUEUED ones included: they are paid for).
func (b *Bot) committed(o *core.Obs, storeID int64) int {
	n := 0
	for _, c := range o.Contracts {
		if c.StoreID == storeID && !b.cancelled[c.ID] && (c.Status == core.Active || c.Status == core.Queued) &&
			c.EndTick > o.Tick+int64(b.p.LeadTicks) {
			n += c.Qty
		}
	}
	return n
}

// track measures each store's sales from its stock: sold = min(stock before + delivered, shelf) - stock now,
// where delivered is what its ACTIVE contracts at the previous tick still owed. An empty shelf censors the
// measure (it would have sold more): it keeps the larger value and marks the store as short.
func (b *Bot) track(o *core.Obs) {
	if o.Why != core.WhyTick || o.Tick == b.prevTick {
		return
	}
	consecutive := o.Tick == b.prevTick+1
	for _, m := range o.Mine {
		last, ok := b.prev[m.ID]
		owed := b.owed[m.ID]
		b.prev[m.ID] = m.Stock
		b.short[m.ID] = false
		if !ok || !consecutive {
			continue
		}
		avail := min(last+owed, m.Shelf)
		sold := float64(avail - m.Stock)
		if avail <= 0 {
			b.short[m.ID] = true // nothing to sell: says nothing about demand
			continue
		}
		if sold < 0 {
			continue
		}
		est, had := b.sales[m.ID]
		switch {
		case m.Stock == 0 && avail > 0:
			b.short[m.ID] = true
			b.sales[m.ID] = math.Max(est, sold)
		case !had:
			b.sales[m.ID] = sold
		default:
			b.sales[m.ID] = (1-b.p.SalesAlpha)*est + b.p.SalesAlpha*sold
		}
	}
	// What the contracts owe the next tick: ACTIVE now and not past their end.
	for k := range b.owed {
		delete(b.owed, k)
	}
	for _, c := range o.Contracts {
		if c.Status == core.Active && c.EndTick > o.Tick && !b.cancelled[c.ID] {
			b.owed[c.StoreID] += c.Qty
		}
	}
	b.prevTick = o.Tick
}

// unstick cancels a contract still QUEUED once waiting longer would deliver less than the cancel returns: after
// StuckFrac of its duration (and at least QueueTicks), the 80 % back beats the shrinking rest. It then keeps
// away from that drill, twice as long each time.
func (b *Bot) unstick(o *core.Obs) []core.Action {
	if o.Why != core.WhyTick {
		return nil
	}
	var acts []core.Action
	for _, c := range o.Contracts {
		if c.Status != core.Queued || b.cancelled[c.ID] {
			continue
		}
		wait := max(b.p.QueueTicks, int(math.Ceil(b.p.StuckFrac*float64(c.Duration))))
		if o.Tick-(c.EndTick-int64(c.Duration)) < int64(wait) {
			continue
		}
		b.cancelled[c.ID] = true
		n := min(b.stuck[c.SupplierID], 4)
		b.stuck[c.SupplierID]++
		b.busy[c.SupplierID] = o.Tick + int64(max(2, b.cap/2))<<n
		b.c["cancels"]++
		acts = append(acts, core.Action{Kind: core.Cancel, Contract: c.ID, Tag: "stuck"})
	}
	return acts
}

type part struct {
	sp    core.Supplier
	qty   int
	price int64
}

// place finds drills with room for the whole quantity at its offer: the cheapest drill (within DrillPriceMax of
// the cheapest listed, else within FallbackMargin of its own sale price) with RoomSlack x qty free signs at the
// listed price (with the premium on a rush: its first buy for a store); one with just enough room gets a small
// premium (the queue starts the highest offer first); else
// the quantity is split over up to Drills drills, each part fitting. Nothing fits: nothing (it waits).
func (b *Bot) place(o *core.Obs, qty int, taken map[int64]int, rush bool) []part {
	sups := append([]core.Supplier(nil), o.Suppliers...)
	sort.SliceStable(sups, func(i, j int) bool { return sups[i].Price < sups[j].Price })
	if len(sups) == 0 || sups[0].Price <= 0 || qty < 1 {
		return nil
	}
	sale := b.p.Markup * float64(sups[0].Price)
	room := func(s core.Supplier) int { return s.Capacity - s.Used - taken[s.ID] - b.recent(o, s.ID) }
	premium := func(p int64) int64 { return max(p+1, int64(math.Ceil(float64(p)*(1+b.p.Premium)))) }
	for _, limit := range []float64{b.p.DrillPriceMax * float64(sups[0].Price), sale / b.p.FallbackMargin} {
		var cands []core.Supplier
		for _, s := range sups {
			if float64(s.Price) > limit {
				break
			}
			if until, ok := b.busy[s.ID]; ok && o.Tick < until {
				continue
			}
			if s.Queued > 0 && room(s)-s.Queued < qty { // queued demand is visible on some servers
				continue
			}
			cands = append(cands, s)
		}
		for _, s := range cands {
			if r := room(s); r >= int(math.Ceil(b.p.RoomSlack*float64(qty))) {
				if rush && float64(premium(s.Price)) <= sale/b.p.FallbackMargin {
					b.c["premium"]++
					return []part{{s, qty, premium(s.Price)}}
				}
				return []part{{s, qty, s.Price}}
			}
		}
		for _, s := range cands {
			if r := room(s); r >= qty && float64(premium(s.Price)) <= sale/b.p.FallbackMargin {
				b.c["premium"]++
				return []part{{s, qty, premium(s.Price)}}
			}
		}
		var parts []part
		left := qty
		for _, s := range cands {
			if len(parts) >= b.p.Drills || left <= 0 {
				break
			}
			r := room(s) * 9 / 10 // a margin for others' queued contracts
			if q := min(left, r); q >= max(1, qty/10) {
				parts = append(parts, part{s, q, s.Price})
				left -= q
			}
		}
		if len(parts) > 0 && b.p.Drills > 1 {
			return parts
		}
	}
	b.c["waits"]++
	return nil
}

// recent: units it signed at a drill in the last SignWait ticks (not in usedCapacity yet).
func (b *Bot) recent(o *core.Obs, drill int64) int {
	n := 0
	for _, r := range b.signed {
		if r.drill == drill && o.Tick-r.tick < int64(b.p.SignWait) {
			n += r.qty
		}
	}
	return n
}

// Target is the units per tick it wants delivered to a store: QtyShelf x the shelf before it knows its sales,
// then SalesCover x its measured sales, Grow x that when the shelf ran empty, never above the shelf.
func (b *Bot) Target(m core.MyStore) int {
	q := b.p.QtyShelf * float64(m.Shelf)
	if est, ok := b.sales[m.ID]; ok {
		q = b.p.SalesCover * est
		if b.short[m.ID] {
			q = b.p.Grow * est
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
	type need struct {
		m   core.MyStore
		qty int
	}
	var needs []need
	for _, m := range o.Mine {
		// A live server lists a new contract only in a later contracts event: without this wait it would
		// sign the same order again on the next tick.
		if t, ok := b.signedAt[m.ID]; ok && o.Tick-t < int64(b.p.SignWait) {
			continue
		}
		have := b.committed(o, m.ID)
		target := b.Target(m)
		if !b.short[m.ID] && float64(m.Stock) >= b.p.HighStock*float64(m.Shelf) {
			continue // plenty on the shelf: let it sell down
		}
		q := target - have
		q = min(q, m.Shelf-m.Stock-have) // more than the free shelf would be thrown away
		if q < 1 || (have > 0 && float64(q) < b.p.MinTopUp*float64(target)) {
			continue
		}
		needs = append(needs, need{m, q})
	}
	if len(needs) == 0 {
		return acts
	}
	if b.cap == 0 {
		// The first contract asks for FirstDur ticks, its first order per tick from the cheapest drill: the
		// server refuses an over-long contract before it charges anything, and names the cap.
		n := needs[0]
		sp, _ := cheapest(o)
		b.probing = true
		b.signedAt[n.m.ID] = o.Tick
		b.c["firstContract"]++
		return append(acts, core.Action{Kind: core.Sign, Supplier: sp.ID, Store: n.m.ID, Qty: min(n.qty, sp.Capacity),
			Price: sp.Price, Dur: b.p.FirstDur, Tag: "first"})
	}
	minDur := max(2, int(math.Round(b.p.MinDurFrac*float64(b.cap))))
	end := b.endTick(o)
	if o.Tick >= end {
		end = o.Tick + int64(minDur) // the estimate was early: short contracts only from here
	}
	dur := min(int(math.Round(b.p.DurFrac*float64(b.cap))), int(end-o.Tick))
	if dur < minDur {
		b.c["endStop"]++
		return acts // fewer ticks left than a contract: what is on the shelf is what it sells
	}
	budget := b.p.SpendShare * float64(o.Balance) / float64(len(needs))
	taken := map[int64]int{}
	for _, n := range needs {
		q := n.qty
		if sp, ok := cheapest(o); ok {
			if c := float64(sp.Price) * float64(q) * float64(dur); c > budget {
				q = int(budget / (float64(sp.Price) * float64(dur)))
			}
		}
		// Its first buy for a store goes out while every house signs at once, against a usedCapacity read
		// before the game started: the premium puts it ahead of the listed-price offers in the queue.
		parts := b.place(o, q, taken, !b.bought[n.m.ID])
		signed := false
		for _, pt := range parts {
			if pt.qty < 1 {
				continue
			}
			taken[pt.sp.ID] += pt.qty
			b.signed = append(b.signed, signedRec{pt.sp.ID, pt.qty, o.Tick})
			signed = true
			acts = append(acts, core.Action{Kind: core.Sign, Supplier: pt.sp.ID, Store: n.m.ID, Qty: pt.qty,
				Price: pt.price, Dur: dur, Tag: "buy"})
		}
		if signed {
			b.signedAt[n.m.ID] = o.Tick
			if b.bought[n.m.ID] {
				b.c["refills"]++
			} else {
				b.c["firstBuys"]++
			}
		}
	}
	if len(b.signed) > 64 {
		b.signed = b.signed[len(b.signed)-32:]
	}
	return acts
}

type signedRec struct {
	drill int64
	qty   int
	tick  int64
}
