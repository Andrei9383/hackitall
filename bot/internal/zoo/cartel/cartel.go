// Package cartel is zoo rival "drill-cartel" (card #106, plan idea I21): it spends little in the auction and
// puts its money into locking the cheapest drills' capacity with long contracts.
//
// Engine facts it relies on (SimulationEngine.processSupplierQueue, ContractService.cancelContract; both
// modelled by bot/internal/sim):
//   - a supplier's queue is walked by offered price, highest first, and a contract that does not fit is
//     skipped: smaller offers behind it still activate. Many small tranches at a premium therefore take the
//     capacity that frees up before a rival's one big order at the listed price;
//   - endTick = submit tick + duration whatever the queue time, and cancelling an ACTIVE contract frees its
//     capacity at once (refund of the remaining ticks minus 20 %). Expiring contracts free capacity only after
//     that tick's queue pass, so cancelling at endTick-1 and signing again in the same call puts the new
//     tranche in the queue before anyone can take the freed units.
//
// Auction: at most AuctionShare x the starting cash in all, at most StoreShare x per store (scaled down below
// QFull x typical customers), stores with >= QMin x typical customers; one bid LeadMs before the deadline,
// raised to the same cap if outbid while time remains; short of stores (Desperate x free slots rounds left,
// or no store at the kit's panic point) the rest of the budget, with no store at least DesperateShare x the start.
//
// PLAYING: spice's prices; spice's own contracts are dropped and replaced by the cartel's supply:
//   - target units per tick = Overbuy x the expected sales of its stores at the profit-maximizing price, at
//     most a shelf per store; locked in tranches of TrancheMin..TrancheMax units on the cheapest drills
//     (listed price within Band of the cheapest first), offered at listed x (1 + PremLo..PremHi), duration =
//     DurFrac x the cap (the whole cap by default);
//   - each call it adds tranches while the cash above Keep x the starting cash pays for them (LockBudget of it);
//   - renewal: an ACTIVE tranche is cancelled at endTick-1 and signed again in the same call (the game's last
//     ticks: shorter, or not at all when fewer than MinRenew ticks remain); a tranche still QUEUED StuckTicks
//     after signing is cancelled and placed elsewhere;
//   - at most MaxLive live contracts (server: 256) and MaxWrites contract writes per call (server: 100
//     writes/s, burst 200, 2 s ticks).
package cartel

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

// Params of the cartel.
type Params struct {
	Base string `json:"base"` // the brain: its prices are kept, its contracts dropped

	AuctionShare   float64 `json:"auctionShare"`   // the whole auction budget, share of the starting cash
	StoreShare     float64 `json:"storeShare"`     // cap per store, share of the starting cash
	QMin           float64 `json:"qMin"`           // stores with >= QMin x typical customers
	QFull          float64 `json:"qFull"`          // the full cap from QFull x typical customers up
	LeadMs         int64   `json:"leadMs"`         // the bid this long before the deadline
	Desperate      float64 `json:"desperate"`      // short of stores: rounds left <= Desperate x free slots …
	DesperateShare float64 `json:"desperateShare"` // … then bid what is left of the budget, with no store at least this share

	Overbuy    float64 `json:"overbuy"`    // lock this multiple of the expected sales …
	ShelfShare float64 `json:"shelfShare"` // … and at least this share of the shelf
	TrancheMin int     `json:"trancheMin"` // units per tick of one tranche
	TrancheMax int     `json:"trancheMax"`
	PremLo     float64 `json:"premLo"` // offered = listed x (1 + PremLo..PremHi)
	PremHi     float64 `json:"premHi"`
	Band       float64 `json:"band"`    // "the cheapest drills": listed <= cheapest x (1 + Band), used first
	DurFrac    float64 `json:"durFrac"` // tranche duration = DurFrac x the cap
	LockBudget float64 `json:"lockBudget"`
	Keep       float64 `json:"keep"`     // cash never spent on contracts, share of the starting cash
	MinRenew   int     `json:"minRenew"` // no renewal with fewer ticks left
	StuckTicks int     `json:"stuckTicks"`
	MaxLive    int     `json:"maxLive"`
	MaxWrites  int     `json:"maxWrites"`
}

// Defaults: the card's description (tranches 10-25 units, <= 45 k in the auction) with the best point of the
// self-tune (team/reports/2026-12-05-zoo-families.md: 24 points, 192 games each): premium 5-25 % (the card's
// listed + 3..7 = bot/params/zoo/cartel-card.json), half the cap, no shelf floor.
func Defaults() Params {
	return Params{Base: "spice", AuctionShare: 0.45, StoreShare: 0.3, QMin: 0.4, QFull: 1.5, LeadMs: 1200, Desperate: 4, DesperateShare: 0.5,
		Overbuy: 1.0, ShelfShare: 0, TrancheMin: 10, TrancheMax: 25, PremLo: 0.05, PremHi: 0.25, Band: 0.1, DurFrac: 0.5,
		LockBudget: 0.9, Keep: 0.02, MinRenew: 5, StuckTicks: 2, MaxLive: 240, MaxWrites: 150}
}

// Tag of the cartel's contracts.
const Tag = "ct"

type bot struct {
	kit.Base
	advkit.Marks
	p       Params
	brain   core.Strategy
	bidOn   map[int64]int64 // round -> our last bid amount
	renewed map[int64]bool  // contract -> cancelled for renewal / unstuck (cancel sent)
	seq     int
}

func init() {
	core.Register("drill-cartel", func(raw json.RawMessage, seed int64) (core.Strategy, error) {
		p := Defaults()
		if err := kit.Decode(raw, &p); err != nil {
			return nil, err
		}
		if p.TrancheMin < 1 || p.TrancheMax < p.TrancheMin || p.PremHi < p.PremLo || p.PremLo < 0 ||
			p.DurFrac <= 0 || p.DurFrac > 1 || p.Overbuy <= 0 || p.AuctionShare <= 0 || p.StoreShare <= 0 {
			return nil, fmt.Errorf("drill-cartel: params out of range %+v", p)
		}
		brain, err := core.New(p.Base, nil, seed+7919)
		if err != nil {
			return nil, fmt.Errorf("drill-cartel: base %q: %w", p.Base, err)
		}
		return &bot{Base: kit.NewBase(seed), Marks: advkit.NewMarks(), p: p, brain: brain,
			bidOn: map[int64]int64{}, renewed: map[int64]bool{}}, nil
	})
}

func (b *bot) Name() string { return "drill-cartel" }

// Report adds the cartel's counters to the league's per-house report.
func (b *bot) Report() map[string]float64 { return b.Marks.Report() }

// ---- auction ----

// spent: what the auction took or will take (stores won + rounds led).
func spent(o *core.Obs) int64 {
	var s int64
	for _, r := range o.Closed {
		if r.Winner == o.Me && o.Me != "" {
			s += r.PricePaid
		}
	}
	_, lead := kit.Leading(o)
	return s + lead
}

// Cap for a store: StoreShare x start x quality, within what is left of the auction budget; 0 = not wanted.
func (b *bot) Cap(o *core.Obs, storeID int64, desperate bool) int64 {
	start := float64(o.Set.StartingBalance)
	left := int64(b.p.AuctionShare*start) - spent(o)
	if desperate {
		// no store yet and few rounds left: DNQ ranks below everyone, the auction budget gives way
		if d := int64(b.p.DesperateShare * start); left < d && kit.Holding(o) == 0 {
			left = d
		}
		if sp := kit.Spendable(o, int64(0.03*start)); left > sp {
			left = sp
		}
		return left
	}
	avg := kit.AvgCustomers(o)
	if avg <= 0 {
		return 0
	}
	q := kit.Customers(o, storeID) / avg
	if q < b.p.QMin {
		return 0
	}
	c := int64(math.Min(1, q/b.p.QFull) * b.p.StoreShare * start)
	if c > left {
		c = left
	}
	return c
}

func (b *bot) auction(o *core.Obs) ([]core.Action, int64) {
	free := kit.MaxStores(o) - kit.Holding(o)
	desperate := free > 0 && (float64(kit.RoundsLeft(o)) <= b.p.Desperate*float64(free) ||
		(kit.Holding(o) == 0 && kit.RoundsLeft(o) <= kit.PanicRounds(o)))
	var wake int64
	ready, next := b.BidReady(o)
	for _, r := range o.Open {
		if r.Leader == o.Me || o.NowMs >= r.EndsAtMs {
			continue
		}
		c := b.Cap(o, r.StoreID, desperate)
		if c <= r.HighBid {
			continue
		}
		if at := r.EndsAtMs - b.p.LeadMs; o.NowMs < at {
			wake = kit.Wake(wake, at)
			continue
		}
		if !ready {
			wake = kit.Wake(wake, next)
			continue
		}
		if a, ok := b.Bid(o, r, c); ok {
			b.bidOn[r.ID] = c
			b.C["bids"]++
			return []core.Action{a}, kit.Wake(wake, o.NowMs+o.Set.BidCooldownMs+30)
		}
	}
	return nil, wake
}

// ---- supply ----

// Tranche is one contract the cartel wants to sign.
type Tranche struct {
	Supplier, Store int64
	Qty             int
	Price           int64
	Dur             int
}

// dur is the tranche duration: DurFrac x the cap, cut to the ticks left of the game.
func (b *bot) dur(o *core.Obs) int {
	cap := b.MaxDur(o)
	if cap <= 0 {
		return 0
	}
	d := int(math.Max(1, math.Floor(b.p.DurFrac*float64(cap))))
	if t := int64(o.Set.PlayingTicks); t > 0 && o.Tick+int64(d) > t {
		d = int(t - o.Tick)
	}
	return d
}

// offer for a drill: listed x (1 + premium), premium uniform in [PremLo, PremHi]; at least listed + 1.
func (b *bot) offer(sp core.Supplier) int64 {
	prem := b.p.PremLo + (b.p.PremHi-b.p.PremLo)*b.Rng.Float64()
	p := int64(math.Round(float64(sp.Price) * (1 + prem)))
	if p <= sp.Price && b.p.PremHi > 0 {
		p = sp.Price + 1
	}
	return p
}

// Target units per tick for each of our stores: Overbuy x the expected sales at the brain's price (at the
// profit-maximizing price while the brain has none, or shields), at least ShelfShare x the shelf, at most a shelf.
func (b *bot) Target(o *core.Obs) map[int64]int {
	out := map[int64]int{}
	r := kit.Reservation(o)
	for _, m := range o.Mine {
		p := kit.PStar(o, kit.AvgListed(o)*(1+b.p.PremLo))
		if m.Price > 0 && float64(m.Price) < r && m.Price < p {
			p = m.Price
		}
		want := int(math.Round(b.p.Overbuy * float64(kit.ExpectedSales(o, m.ID, p))))
		if f := int(b.p.ShelfShare * float64(m.Shelf)); want < f {
			want = f
		}
		if want > m.Shelf && m.Shelf > 0 {
			want = m.Shelf
		}
		out[m.ID] = want
	}
	return out
}

// Plan is the cartel's supply for this call: renewals (cancel + sign again), unsticking, new tranches.
// It never returns more than MaxWrites actions.
func (b *bot) Plan(o *core.Obs) []core.Action {
	d := b.dur(o)
	if d <= 0 || len(o.Mine) == 0 || len(o.Suppliers) == 0 {
		return nil
	}
	sup := map[int64]core.Supplier{}
	for _, sp := range o.Suppliers {
		sup[sp.ID] = sp
	}
	cash := o.Balance - int64(b.p.Keep*float64(o.Set.StartingBalance))
	budget := int64(b.p.LockBudget * float64(cash))
	var acts []core.Action
	live, locked := 0, map[int64]int{}
	taken := map[int64]int{} // capacity we take in this call, per supplier
	add := func(t Tranche) bool {
		cost := t.Price * int64(t.Qty) * int64(t.Dur)
		if cost > budget || len(acts)+1 > b.p.MaxWrites || live >= b.p.MaxLive {
			return false
		}
		budget -= cost
		live++
		b.seq++
		acts = append(acts, core.Action{Kind: core.Sign, Supplier: t.Supplier, Store: t.Store, Qty: t.Qty,
			Price: t.Price, Dur: t.Dur, Tag: fmt.Sprintf("%s%d", Tag, b.seq)})
		taken[t.Supplier] += t.Qty
		locked[t.Store] += t.Qty
		return true
	}
	ticksLeft := int64(math.MaxInt32)
	if t := int64(o.Set.PlayingTicks); t > 0 {
		ticksLeft = t - o.Tick
	}
	var again []Tranche
	for _, c := range o.Contracts {
		if b.renewed[c.ID] {
			continue
		}
		live++
		submitted := c.EndTick - int64(c.Duration)
		switch {
		case c.Status == core.Active && o.Tick == c.EndTick-1 && ticksLeft > int64(b.p.MinRenew):
			// renewal: free the capacity now and queue the same tranche in the same call
			if len(acts)+2 > b.p.MaxWrites {
				locked[c.StoreID] += c.Qty
				continue
			}
			b.renewed[c.ID] = true
			acts = append(acts, core.Action{Kind: core.Cancel, Contract: c.ID, Tag: "renew"})
			// its refund is paid before the new tranche is charged (actions are applied in order)
			budget += core.Refund(c.Price, c.Qty, c.Duration, c.StartTick, c.EndTick, o.Tick, core.DefCancelPenaltyPct)
			live--
			b.C["renewals"]++
			taken[c.SupplierID] -= c.Qty
			again = append(again, Tranche{Supplier: c.SupplierID, Store: c.StoreID, Qty: c.Qty,
				Price: b.offer(sup[c.SupplierID]), Dur: d})
		case c.Status == core.Queued && o.Tick-submitted >= int64(b.p.StuckTicks):
			if len(acts)+1 > b.p.MaxWrites {
				continue
			}
			b.renewed[c.ID] = true
			acts = append(acts, core.Action{Kind: core.Cancel, Contract: c.ID, Tag: "stuck"})
			live--
			b.C["unstuck"]++
		default:
			if o.Tick < c.EndTick-1 || c.Status == core.Queued || ticksLeft <= int64(b.p.MinRenew) {
				locked[c.StoreID] += c.Qty
			}
		}
	}
	// the cancels' refunds are not in the balance yet: renewals are paid from the budget like new tranches
	for _, t := range again {
		if !add(t) {
			b.C["renewFailed"]++
		}
	}
	// new tranches on the cheapest drills, the store with the largest gap first
	target := b.Target(o)
	drills := append([]core.Supplier(nil), o.Suppliers...)
	sort.SliceStable(drills, func(i, j int) bool { return drills[i].Price < drills[j].Price })
	cheapest := float64(drills[0].Price)
	for guard := 0; guard < 400; guard++ {
		var store int64 = -1
		gap := 0
		for _, m := range o.Mine {
			if g := target[m.ID] - locked[m.ID]; g > gap {
				store, gap = m.ID, g
			}
		}
		if store < 0 || gap < b.p.TrancheMin/2+1 {
			break
		}
		qty := b.p.TrancheMin + b.Rng.Intn(b.p.TrancheMax-b.p.TrancheMin+1)
		if qty > gap && gap >= b.p.TrancheMin {
			qty = gap
		}
		placed := false
		for pass := 0; pass < 2 && !placed; pass++ {
			for _, sp := range drills {
				inBand := float64(sp.Price) <= cheapest*(1+b.p.Band)
				if (pass == 0) != inBand {
					continue
				}
				if free := sp.Capacity - sp.Used - taken[sp.ID]; free < qty || qty > sp.Capacity {
					continue
				}
				if !add(Tranche{Supplier: sp.ID, Store: store, Qty: qty, Price: b.offer(sp), Dur: d}) {
					return acts
				}
				b.C["tranches"]++
				placed = true
				break
			}
		}
		if !placed {
			break
		}
	}
	return acts
}

func (b *bot) Act(o *core.Obs) ([]core.Action, int64) {
	b.Observe(o)
	acts, wake := b.brain.Act(o)
	switch o.Phase {
	case core.Auction:
		acts = advkit.Drop(acts, func(a core.Action) bool { return a.Kind == core.Bid })
		if kit.Holding(o) < kit.MaxStores(o) {
			ba, bw := b.auction(o)
			acts, wake = append(acts, ba...), kit.Wake(wake, bw)
		}
	case core.Playing:
		acts = advkit.Drop(acts, func(a core.Action) bool { return a.Kind == core.Sign || a.Kind == core.Cancel })
		if b.MaxDur(o) == 0 {
			acts = append(acts, b.Probe(o)...)
		} else if o.Why == core.WhyTick {
			acts = append(acts, b.Plan(o)...)
		}
	}
	return acts, wake
}
