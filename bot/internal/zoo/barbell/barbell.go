// Package barbell is zoo rival "barbell" (card #106, plan idea I20): two very different store purchases.
//
//   - The anchor: early in the auction (while fewer than AnchorWindow x the stores are sold) a decent store
//     (customers >= AnchorQ x a typical store's) for at most AnchorShare x the starting cash (~15 k), one bid
//     AnchorLeadMs before the deadline, never raised: it only wins stores nobody else wants.
//   - The snipe: it keeps the big money (~85 k) for one top store: a store among the TopK best of what is
//     still for sale (by expected customers) that serves two or more zones (or has >= SnipeQ x typical
//     customers; any of the TopK once SnipeRelax x the stores are sold without a snipe). One bid of SnipeShare x the starting cash (~77 k, capped by the cash left) timed to reach
//     the server SnipeLeadMs before the deadline (its measured one-way latency is added), too late for
//     anyone to answer.
//   - Short of stores (free slots and at most Desperate x free slots rounds left): any store, the spendable
//     cash split over the free slots, sent like the snipe; with no store at all already from the kit's
//     panic point (2 x slots + 2 rounds left).
//
// PLAYING (prices, supply) is spice's: the strongest brain we have.
package barbell

import (
	"encoding/json"
	"fmt"
	"math"
	"sort"

	"hackitall/bot/internal/core"
	_ "hackitall/bot/internal/spice" // the default brain
	"hackitall/bot/internal/zoo/advkit"
	"hackitall/bot/internal/zoo/kit"
)

// Params of the barbell.
type Params struct {
	Base         string  `json:"base"`         // the brain that plays PLAYING
	AnchorShare  float64 `json:"anchorShare"`  // anchor bid, share of the starting cash
	AnchorQ      float64 `json:"anchorQ"`      // anchor: customers >= AnchorQ x typical
	AnchorWindow float64 `json:"anchorWindow"` // anchor only while sold rounds < AnchorWindow x stores
	AnchorLeadMs int64   `json:"anchorLeadMs"` // anchor bid this long before the deadline
	SnipeShare   float64 `json:"snipeShare"`   // snipe bid, share of the starting cash
	SnipeQ       float64 `json:"snipeQ"`       // a one-zone store qualifies for the snipe from SnipeQ x typical customers
	TopK         int     `json:"topK"`         // the snipe target is among the TopK best stores still for sale
	SnipeRelax   float64 `json:"snipeRelax"`   // no snipe yet once SnipeRelax x the stores are sold: any TopK store
	SnipeLeadMs  int64   `json:"snipeLeadMs"`  // the snipe reaches the server this long before the deadline
	Desperate    float64 `json:"desperate"`    // short of stores: rounds left <= Desperate x free slots
	Reserve      float64 `json:"reserve"`      // cash kept per store for its first contracts, share of the starting cash
}

// Defaults: the best point of its self-tune (team/reports/2026-12-05-zoo-families.md; strong 20-house field,
// finals40 + likely, T = 500, 192 games per point, 48 points in two stages): 2.74 M, rank 2.7 of 20, the best
// house after spice. The card's 77 k snipe / 15 k anchor is bot/params/zoo/barbell-card.json (2.49 M).
func Defaults() Params {
	return Params{Base: "spice", AnchorShare: 0.2, AnchorQ: 0.8, AnchorWindow: 0.6, AnchorLeadMs: 1500,
		SnipeShare: 0.55, SnipeQ: 1.5, TopK: 1, SnipeRelax: 0.75, SnipeLeadMs: 50, Desperate: 2, Reserve: 0.02}
}

// defaultOneWayMs is the one-way latency assumed before a bid's round trip was measured.
const defaultOneWayMs = 100

type bot struct {
	kit.Base
	advkit.Marks
	p      Params
	brain  core.Strategy
	sentAt map[int64]int64 // round -> NowMs of our bid in flight (for the round trip)
	rtt    float64         // EWMA of the bid round trip, ms (0 = not measured)
	sniped map[int64]bool  // rounds we sent the snipe on
	bidOn  map[int64]bool  // rounds we sent the anchor bid on
}

func init() {
	core.Register("barbell", func(raw json.RawMessage, seed int64) (core.Strategy, error) {
		p := Defaults()
		if err := kit.Decode(raw, &p); err != nil {
			return nil, err
		}
		if p.AnchorShare <= 0 || p.SnipeShare <= 0 || p.AnchorShare+p.SnipeShare > 1.2 || p.TopK < 1 {
			return nil, fmt.Errorf("barbell: params out of range %+v", p)
		}
		brain, err := core.New(p.Base, nil, seed+7919)
		if err != nil {
			return nil, fmt.Errorf("barbell: base %q: %w", p.Base, err)
		}
		return &bot{Base: kit.NewBase(seed), Marks: advkit.NewMarks(), p: p, brain: brain,
			sentAt: map[int64]int64{}, sniped: map[int64]bool{}, bidOn: map[int64]bool{}}, nil
	})
}

func (b *bot) Name() string { return "barbell" }

// Report adds the barbell's counters (and the brain's) to the league's per-house report.
func (b *bot) Report() map[string]float64 {
	out := b.Marks.Report()
	if r, ok := b.brain.(core.Reporter); ok {
		for k, v := range r.Report() {
			if _, dup := out[k]; !dup {
				out[k] = v
			}
		}
	}
	return out
}

// oneWay is the latency added to the snipe's send time: half the measured round trip, else the default.
func (b *bot) oneWay() int64 {
	if b.rtt <= 0 {
		return defaultOneWayMs
	}
	return int64(math.Ceil(b.rtt / 2))
}

// results: round trips of our bids, and which snipes won.
func (b *bot) results(o *core.Obs) {
	for _, r := range o.Results {
		if r.Action.Kind != core.Bid {
			continue
		}
		if t0, ok := b.sentAt[r.Action.Round]; ok {
			d := float64(o.NowMs - t0)
			if d > 0 && d < 5000 {
				if b.rtt <= 0 {
					b.rtt = d
				} else {
					b.rtt += 0.3 * (d - b.rtt)
				}
			}
			delete(b.sentAt, r.Action.Round)
		}
		if !r.OK {
			b.C["bidRefused"]++
			if r.Code == "ROUND_EXPIRED" && b.sniped[r.Action.Round] {
				b.C["snipeLate"]++
			}
		}
	}
}

// snipeWon: we own or lead a store we sniped.
func (b *bot) snipeWon(o *core.Obs) bool {
	for _, r := range o.Closed {
		if r.Winner == o.Me && b.sniped[r.ID] {
			return true
		}
	}
	for _, r := range o.Open {
		if r.Leader == o.Me && b.sniped[r.ID] {
			return true
		}
	}
	return false
}

// desperate: free slots and few rounds left to fill them; with no store at all, from the kit's panic point
// (DNQ ranks below everyone).
func (b *bot) desperate(o *core.Obs) bool {
	free := kit.MaxStores(o) - kit.Holding(o)
	if free <= 0 {
		return false
	}
	left := kit.RoundsLeft(o)
	return float64(left) <= b.p.Desperate*float64(free) || (kit.Holding(o) == 0 && left <= kit.PanicRounds(o))
}

// IsTarget: the store is a snipe target: among the TopK best (expected customers) of the stores not sold yet,
// and serving two or more zones or having at least SnipeQ x a typical store's customers.
func (b *bot) IsTarget(o *core.Obs, storeID int64) bool {
	avg := kit.AvgCustomers(o)
	if avg <= 0 {
		return false
	}
	c := kit.Customers(o, storeID)
	relaxed := len(o.Stores) > 0 && float64(len(o.Closed)) >= b.p.SnipeRelax*float64(len(o.Stores))
	if kit.ZoneCount(o, storeID) < 2 && c < b.p.SnipeQ*avg && !relaxed {
		return false
	}
	closed := map[int64]bool{}
	for _, r := range o.Closed {
		closed[r.StoreID] = true
	}
	var unsold []float64
	for _, st := range o.Stores {
		if !closed[st.ID] && st.Owner == "" && st.ID != storeID {
			unsold = append(unsold, kit.Customers(o, st.ID))
		}
	}
	sort.Sort(sort.Reverse(sort.Float64Slice(unsold)))
	better := 0
	for _, u := range unsold {
		if u > c {
			better++
		}
	}
	return better < b.p.TopK
}

// SnipeAmount: SnipeShare x the starting cash, capped by the cash left after the reserve.
func (b *bot) SnipeAmount(o *core.Obs) int64 {
	amt := int64(b.p.SnipeShare * float64(o.Set.StartingBalance))
	if sp := kit.Spendable(o, b.reserve(o)); amt > sp {
		amt = sp
	}
	return amt
}

// AnchorAmount: AnchorShare x the starting cash, within what is left once the snipe's money is kept aside
// (while the snipe is still to come).
func (b *bot) AnchorAmount(o *core.Obs) int64 {
	amt := int64(b.p.AnchorShare * float64(o.Set.StartingBalance))
	sp := kit.Spendable(o, b.reserve(o))
	if !b.snipeWon(o) {
		sp -= int64(b.p.SnipeShare * float64(o.Set.StartingBalance))
	}
	if amt > sp {
		amt = sp
	}
	return amt
}

// plan: the bid this bot wants on an open round and when to send it (0, 0 = none).
func (b *bot) plan(o *core.Obs, r core.Round) (amt, at int64, kind string) {
	free := kit.MaxStores(o) - kit.Holding(o)
	if free <= 0 {
		return 0, 0, ""
	}
	if b.desperate(o) {
		reserve := b.reserve(o)
		sp := kit.Spendable(o, reserve)
		if free > 1 {
			sp = (sp - reserve*int64(free-1)) / int64(free)
		}
		return sp, r.EndsAtMs - b.p.SnipeLeadMs - b.oneWay(), "desperate"
	}
	if !b.snipeWon(o) && b.IsTarget(o, r.StoreID) {
		return b.SnipeAmount(o), r.EndsAtMs - b.p.SnipeLeadMs - b.oneWay(), "snipe"
	}
	// the anchor takes a slot only while another stays free for the snipe
	if !b.snipeWon(o) && free < 2 {
		return 0, 0, ""
	}
	if b.bidOn[r.ID] || float64(len(o.Closed)) >= b.p.AnchorWindow*float64(len(o.Stores)) {
		return 0, 0, ""
	}
	if avg := kit.AvgCustomers(o); avg <= 0 || kit.Customers(o, r.StoreID) < b.p.AnchorQ*avg {
		return 0, 0, ""
	}
	return b.AnchorAmount(o), r.EndsAtMs - b.p.AnchorLeadMs, "anchor"
}

// auction: at most one bid per call (cooldown), at its planned time.
func (b *bot) auction(o *core.Obs) ([]core.Action, int64) {
	var wake int64
	ready, next := b.BidReady(o)
	for _, r := range o.Open {
		if r.Leader == o.Me || o.NowMs >= r.EndsAtMs || b.sniped[r.ID] {
			continue
		}
		amt, at, kind := b.plan(o, r)
		if amt <= r.HighBid {
			continue
		}
		if o.NowMs < at {
			wake = kit.Wake(wake, at)
			continue
		}
		if !ready {
			wake = kit.Wake(wake, next)
			continue
		}
		a, ok := b.Bid(o, r, amt)
		if !ok {
			continue
		}
		b.sentAt[r.ID] = o.NowMs
		b.C[kind+"Bids"]++
		switch kind {
		case "snipe", "desperate":
			b.sniped[r.ID] = kind == "snipe"
			if kind == "desperate" {
				b.bidOn[r.ID] = true
			}
		case "anchor":
			b.bidOn[r.ID] = true
		}
		cd := o.Set.BidCooldownMs
		if cd <= 0 {
			cd = 500
		}
		return []core.Action{a}, kit.Wake(wake, o.NowMs+cd+30)
	}
	return nil, wake
}

func (b *bot) Act(o *core.Obs) ([]core.Action, int64) {
	b.Observe(o)
	b.results(o)
	acts, wake := b.brain.Act(o)
	if o.Phase != core.Auction {
		return acts, wake
	}
	acts = advkit.Drop(acts, func(a core.Action) bool { return a.Kind == core.Bid })
	if kit.Holding(o) >= kit.MaxStores(o) {
		return acts, wake
	}
	ba, bw := b.auction(o)
	return append(acts, ba...), kit.Wake(wake, bw)
}

// reserve: cash kept per store for its first contracts (Reserve x the starting cash; no floor, unlike
// kit.Reserve: the barbell's whole point is to keep the big money for one bid).
func (b *bot) reserve(o *core.Obs) int64 { return int64(b.p.Reserve * float64(o.Set.StartingBalance)) }
