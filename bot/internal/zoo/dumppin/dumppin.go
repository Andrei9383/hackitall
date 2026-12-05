// Package dumppin is zoo rival "delayed-dump-pin" (card #106, plan idea I21): spice everywhere except the
// prices of the stores in its main zone.
//
// The mechanism it plays on (SimulationEngine.updateRatings / computeZoneAveragePrices): each tick a store's
// rating moves by 0.05 x (avg - p) / avg per zone (weighted by its units sold there), avg = the zone's
// sales-weighted average price, counted only with two or more selling stores. The term is bounded above by
// +0.05 but unbounded below: when avg is small, a store priced well above it loses a lot of rating at once.
//
//   - Main zone: the zone with the most of its customers (public ratings). Its stores serving that zone are
//     "dump stores"; its other stores keep spice's prices.
//   - Dump: from tick StartFrac x T (and once the cash is at least MinCash x the starting cash), for DumpFrac x T
//     ticks (at least MinDumpTicks), the dump stores price at 1, raised just enough that the willing demand of
//     their customers fits the units they will have (stock + the next delivery, at most a shelf):
//     p = ceil(R x (1 - units / pool)), pool = customers x 1.5. Never above spice's own price.
//   - Pin: afterwards, p = q / PinDiv, q = the units-weighted price of the rival stores in the main zone,
//     inferred from their public revenue like spice does (each rival house with one or two stores: the price
//     whose p x willing(p) matches what its revenue grew by; the root on the side of the last estimate, the
//     upper one first). Below q the rivals sit above the zone average: their price term stays <= 0. Never
//     below unit cost x PinFloor, never above spice's price; spice's price while q is unknown.
//
// The brain sees its own prices (pricekit): its supply and model run as if they were in force.
package dumppin

import (
	"encoding/json"
	"fmt"
	"math"

	"hackitall/bot/internal/core"
	_ "hackitall/bot/internal/spice" // the default brain
	"hackitall/bot/internal/zoo/advkit"
	"hackitall/bot/internal/zoo/kit"
	"hackitall/bot/internal/zoo/pricekit"
)

// Params of delayed-dump-pin.
type Params struct {
	Base         string  `json:"base"`
	StartFrac    float64 `json:"startFrac"`    // the dump starts at tick StartFrac x T …
	MinCash      float64 `json:"minCash"`      // … once the cash is at least MinCash x the starting cash
	DumpCash     float64 `json:"dumpCash"`     // … and DumpCash x what the dump's units cost (see DumpCash)
	DumpFrac     float64 `json:"dumpFrac"`     // the dump lasts DumpFrac x T ticks (0 = no dump) …
	MinDumpTicks int     `json:"minDumpTicks"` // … at least this many
	PinDiv       float64 `json:"pinDiv"`       // pin = rival price / PinDiv; 0 = no pin (spice's prices after the dump)
	PinFloor     float64 `json:"pinFloor"`     // pin >= unit cost x PinFloor
	TopDur       int     `json:"topDur"`       // top-up contracts: duration
	TopFill      float64 `json:"topFill"`      // top-up to TopFill x the willing demand at our price
	Smooth       float64 `json:"smooth"`       // weight of a new rival-price reading
}

// Defaults: the card's description (dump from tick ~60 of 500 for ~30 ticks, pin at q / 1.08) with the
// self-tune of the report (team/reports/2026-12-05-zoo-families.md).
func Defaults() Params {
	return Params{Base: "spice", StartFrac: 0.12, MinCash: 0.3, DumpCash: 0.5, DumpFrac: 0.06, MinDumpTicks: 5, PinDiv: 1.08,
		PinFloor: 1.0, Smooth: 0.5, TopDur: 8, TopFill: 1.05}
}

type bot struct {
	advkit.Marks
	p     Params
	brain core.Strategy
	px    *pricekit.Override

	seen       int64
	dumpFrom   int64 // first dump tick; -1 = not started
	mainZone   int64 // -1 = not chosen
	prevRating map[int64]float64
	prevRev    map[string]int64
	rival      map[int64]float64 // rival store -> inferred price
	target     map[int64]int64   // dump store -> the price we aim at (before the no-stockout floor)
}

func init() {
	core.Register("delayed-dump-pin", func(raw json.RawMessage, seed int64) (core.Strategy, error) {
		p := Defaults()
		if err := kit.Decode(raw, &p); err != nil {
			return nil, err
		}
		if p.DumpFrac < 0 || p.StartFrac < 0 || p.PinDiv < 0 || (p.PinDiv > 0 && p.PinDiv < 0.5) || p.Smooth <= 0 || p.Smooth > 1 {
			return nil, fmt.Errorf("delayed-dump-pin: params out of range %+v", p)
		}
		brain, err := core.New(p.Base, nil, seed+7919)
		if err != nil {
			return nil, fmt.Errorf("delayed-dump-pin: base %q: %w", p.Base, err)
		}
		return &bot{Marks: advkit.NewMarks(), p: p, brain: brain, px: pricekit.New(), seen: -1, dumpFrom: -1,
			mainZone: -1, prevRating: map[int64]float64{}, prevRev: map[string]int64{}, rival: map[int64]float64{}, target: map[int64]int64{}}, nil
	})
}

func (b *bot) Name() string { return "delayed-dump-pin" }

// Report adds the bot's counters to the league's per-house report.
func (b *bot) Report() map[string]float64 { return b.Marks.Report() }

// ---- the world as the engine computes it (default demand settings) ----

func storeOf(o *core.Obs, id int64) *core.Store {
	for i := range o.Stores {
		if o.Stores[i].ID == id {
			return &o.Stores[i]
		}
	}
	return nil
}

func zoneOf(o *core.Obs, id int64) *core.Zone {
	for i := range o.Zones {
		if o.Zones[i].ID == id {
			return &o.Zones[i]
		}
	}
	return nil
}

// customers of store id from zone z, with the given ratings (owned stores only share a zone).
func customers(o *core.Obs, z *core.Zone, id int64, rating func(int64) float64) int {
	sum := 0.0
	for _, sid := range z.Stores {
		if st := storeOf(o, sid); st != nil && st.Owner != "" {
			sum += rating(sid)
		}
	}
	return core.Customers(z.Population, rating(id), sum)
}

func (b *bot) prev(o *core.Obs) func(int64) float64 {
	return func(id int64) float64 {
		if r, ok := b.prevRating[id]; ok {
			return r
		}
		if st := storeOf(o, id); st != nil && st.Rating > 0 {
			return st.Rating
		}
		return core.DefInitialRating
	}
}

func current(o *core.Obs) func(int64) float64 {
	return func(id int64) float64 {
		if st := storeOf(o, id); st != nil && st.Rating > 0 {
			return st.Rating
		}
		return core.DefInitialRating
	}
}

// chooseZone: the zone that gives our stores the most customers.
func (b *bot) chooseZone(o *core.Obs) int64 {
	best, bestC := int64(-1), -1
	for _, z := range o.Zones {
		c := 0
		for _, sid := range z.Stores {
			for _, m := range o.Mine {
				if m.ID == sid {
					c += customers(o, &z, sid, current(o))
				}
			}
		}
		if c > bestC && c > 0 {
			best, bestC = z.ID, c
		}
	}
	return best
}

// serves: store id is a member of zone zid.
func serves(o *core.Obs, id, zid int64) bool {
	if z := zoneOf(o, zid); z != nil {
		for _, sid := range z.Stores {
			if sid == id {
				return true
			}
		}
	}
	return false
}

// ---- rival prices from revenue ----

// infer updates the rival-price estimates from the revenue each rival house made in the last tick.
func (b *bot) infer(o *core.Obs) {
	r := kit.Reservation(o)
	hi := int64(math.Ceil(r)) - 1
	if r <= 0 || hi < 2 || b.mainZone < 0 {
		return
	}
	z := zoneOf(o, b.mainZone)
	if z == nil {
		return
	}
	byOwner := map[string][]*core.Store{}
	for i := range o.Stores {
		st := &o.Stores[i]
		if st.Owner != "" && st.Owner != o.Me {
			byOwner[st.Owner] = append(byOwner[st.Owner], st)
		}
	}
	rating := b.prev(o)
	for _, sid := range z.Stores {
		st := storeOf(o, sid)
		if st == nil || st.Owner == "" || st.Owner == o.Me {
			continue
		}
		sts := byOwner[st.Owner]
		var tm *core.Team
		for i := range o.Teams {
			if o.Teams[i].Name == st.Owner {
				tm = &o.Teams[i]
			}
		}
		prev, ok := b.prevRev[st.Owner]
		if tm == nil || !ok || len(sts) == 0 || len(sts) > 2 || tm.Stores != len(sts) {
			continue
		}
		dRev := float64(tm.Revenue - prev)
		if dRev <= 0 {
			continue
		}
		var custs []int
		for _, s := range sts {
			for _, zid := range s.Zones {
				if zz := zoneOf(o, zid); zz != nil {
					custs = append(custs, customers(o, zz, s.ID, rating))
				}
			}
		}
		revAt := func(p int64) float64 {
			n := 0
			for _, c := range custs {
				n += core.WillingDemand(c, core.DefDemandPerCustomer, p, r)
			}
			return float64(p) * float64(n)
		}
		pm, top := int64(1), -1.0
		for p := int64(1); p <= hi; p++ {
			if v := revAt(p); v > top {
				pm, top = p, v
			}
		}
		if top <= 0 || dRev > 1.15*top {
			continue
		}
		root := func(lo, hi int64) int64 {
			bp, be := int64(-1), math.Inf(1)
			for p := lo; p <= hi; p++ {
				if e := math.Abs(revAt(p) - dRev); e < be {
					bp, be = p, e
				}
			}
			return bp
		}
		low, up := root(1, pm), root(pm, hi)
		pick := up
		if last, ok := b.rival[sid]; ok && math.Abs(float64(low)-last) < math.Abs(float64(up)-last) {
			pick = low
		}
		if pick <= 0 {
			continue
		}
		if last, ok := b.rival[sid]; ok {
			b.rival[sid] = last + b.p.Smooth*(float64(pick)-last)
		} else {
			b.rival[sid] = float64(pick)
		}
		b.C["readings"]++
	}
}

// RivalPrice is the units-weighted inferred price of the rival stores in the main zone (0 = unknown).
func (b *bot) RivalPrice(o *core.Obs) float64 {
	z := zoneOf(o, b.mainZone)
	r := kit.Reservation(o)
	if z == nil || r <= 0 {
		return 0
	}
	var num, units float64
	for _, sid := range z.Stores {
		st := storeOf(o, sid)
		if st == nil || st.Owner == "" || st.Owner == o.Me {
			continue
		}
		p, ok := b.rival[sid]
		if !ok {
			continue
		}
		u := float64(core.WillingDemand(customers(o, z, sid, current(o)), core.DefDemandPerCustomer, int64(math.Round(p)), r))
		num += u * p
		units += u
	}
	if units <= 0 {
		return 0
	}
	return num / units
}

// observe: once per tick, read the revenues, choose the zone, start the dump.
func (b *bot) observe(o *core.Obs) {
	if o.Phase != core.Playing || o.Why != core.WhyTick || o.Tick == b.seen {
		return
	}
	b.seen = o.Tick
	if b.mainZone < 0 && len(o.Mine) > 0 {
		b.mainZone = b.chooseZone(o)
	}
	b.infer(o)
	if q := b.RivalPrice(o); q > 0 {
		b.C["rivalPrice"] = q // the last estimate (report)
	}
	for _, st := range o.Stores {
		if st.Owner != "" {
			b.prevRating[st.ID] = st.Rating
		}
	}
	for _, tm := range o.Teams {
		b.prevRev[tm.Name] = tm.Revenue
	}
	if b.dumpFrom < 0 && b.mainZone >= 0 && float64(o.Tick) >= b.p.StartFrac*float64(kit.Ticks(o, 500)) &&
		float64(o.Balance) >= b.p.MinCash*float64(o.Set.StartingBalance) && float64(o.Balance) >= b.DumpCash(o) &&
		(b.p.DumpFrac > 0 || b.p.PinDiv > 0) {
		b.dumpFrom = o.Tick
		b.C["dumpFrom"] = float64(o.Tick)
	}
}

// DumpCash: the cash the dump needs before it starts: DumpCash x its ticks x the units its stores can sell
// (a shelf, or the willing demand at price 0 if smaller) x the average listed price.
func (b *bot) DumpCash(o *core.Obs) float64 {
	n := 0
	for _, m := range o.Mine {
		if serves(o, m.ID, b.mainZone) {
			u := pool(o, m.ID)
			if m.Shelf > 0 && u > m.Shelf {
				u = m.Shelf
			}
			n += u
		}
	}
	return b.p.DumpCash * float64(b.dumpTicks(o)) * float64(n) * kit.AvgListed(o)
}

// dumpTicks: how long the dump lasts.
func (b *bot) dumpTicks(o *core.Obs) int64 {
	if b.p.DumpFrac <= 0 {
		return 0 // no dump: the pin from StartFrac x T
	}
	n := int64(math.Round(b.p.DumpFrac * float64(kit.Ticks(o, 500))))
	if n < int64(b.p.MinDumpTicks) {
		n = int64(b.p.MinDumpTicks)
	}
	return n
}

// Phase of the pricing now: "" (spice's prices), "dump" or "pin".
func (b *bot) Phase(o *core.Obs) string {
	if b.dumpFrom < 0 || o.Phase != core.Playing {
		return ""
	}
	if o.Tick < b.dumpFrom+b.dumpTicks(o) {
		return "dump"
	}
	if b.p.PinDiv > 0 {
		return "pin"
	}
	return ""
}

// DumpPrice: 1, or the price at which the willing demand of the store's customers fits its units.
func DumpPrice(pool, units int, reservation float64) int64 {
	if pool <= 0 || units >= pool || reservation <= 0 {
		return 1
	}
	p := int64(math.Ceil(reservation*(1-float64(units)/float64(pool)) - 1e-9))
	if p < 1 {
		p = 1
	}
	return p
}

// PinPrice: rival price / div, at least cost x floor (0 = unknown rival price).
func PinPrice(rival, div, cost, floor float64) int64 {
	if rival <= 0 || div <= 0 {
		return 0
	}
	p := int64(math.Floor(rival / div))
	if f := int64(math.Ceil(cost * floor)); p < f {
		p = f
	}
	if p < 1 {
		p = 1
	}
	return p
}

// units the store will have at the next shopping: stock + its active contracts' next delivery, at most a shelf.
func units(o *core.Obs, m core.MyStore) int {
	n := m.Stock
	for _, c := range o.Contracts {
		if c.StoreID == m.ID && c.Status == core.Active && o.Tick < c.EndTick {
			n += c.Qty
		}
	}
	if m.Shelf > 0 && n > m.Shelf {
		n = m.Shelf
	}
	return n
}

// pool: the store's customers x demand per customer (the willing demand at price 0).
func pool(o *core.Obs, id int64) int {
	n := 0
	if st := storeOf(o, id); st != nil {
		for _, zid := range st.Zones {
			if z := zoneOf(o, zid); z != nil {
				n += core.JavaRound(float64(customers(o, z, id, current(o))) * core.DefDemandPerCustomer)
			}
		}
	}
	return n
}

// avgCost: what a delivered unit of the store costs, units-weighted over its live contracts (D paid,
// D-1 delivered), else the average listed price x 1.1.
func avgCost(o *core.Obs, id int64) float64 {
	var num, q float64
	for _, c := range o.Contracts {
		if c.StoreID == id && c.Duration > 1 {
			num += float64(c.Price) * float64(c.Qty) * float64(c.Duration) / float64(c.Duration-1)
			q += float64(c.Qty)
		}
	}
	if q == 0 {
		return 1.1 * kit.AvgListed(o)
	}
	return num / q
}

// price of one store: (price, true) to override spice, else spice's own.
func (b *bot) price(o *core.Obs, m core.MyStore) (int64, bool) {
	own, ok := b.px.Want(m.ID)
	ph := b.Phase(o)
	if ph == "" || !serves(o, m.ID, b.mainZone) {
		return own, ok
	}
	r := kit.Reservation(o)
	// spice's price, unless it is a shield (no stock expected: the brain no longer supplies this store)
	base := own
	if !ok || own <= 0 || float64(own) >= r {
		base = advkit.PStar(o, avgCost(o, m.ID))
	}
	clear := DumpPrice(pool(o, m.ID), units(o, m), r) // the lowest price that does not run out
	var p int64
	switch ph {
	case "dump":
		p = clear
		b.target[m.ID] = 1
		if o.Why == core.WhyTick {
			b.C["dumpTicks"]++
			b.C["dumpPriceSum"] += float64(p)
		}
	case "pin":
		p = PinPrice(b.RivalPrice(o), b.p.PinDiv, avgCost(o, m.ID), b.p.PinFloor)
		if p <= 0 {
			if o.Why == core.WhyTick {
				b.C["pinUnknown"]++
			}
			p = base
		} else if o.Why == core.WhyTick {
			b.C["pinTicks"]++
			b.C["pinPriceSum"] += float64(p)
		}
		if p > base {
			p = base
		}
		b.target[m.ID] = p
		if p < clear {
			p = clear
		}
	}
	if p > base && ph == "dump" {
		p = base
	}
	// short of units, the no-stockout floor never lifts us above the rivals: there our own price term
	// turns negative, which costs more rating than a partial stockout
	if q := b.RivalPrice(o); q > 0 && float64(p) > q {
		p = int64(math.Floor(q))
	}
	if hi := int64(math.Ceil(r)) - 1; p > hi && hi >= 1 {
		p = hi
	}
	return p, true
}

// topUp: during the dump and the pin the dump stores sell more than the brain buys for (it believes its own,
// higher price). Each tick, for each dump store, a short contract on the cheapest drill with room covers
// the gap between the willing demand at our price (public ratings; at most a shelf) and what its live
// contracts bring per tick. The brain's own contracts for these stores stop (its Signs are dropped).
func (b *bot) topUp(o *core.Obs) []core.Action {
	if o.Why != core.WhyTick || b.Phase(o) == "" || len(o.Suppliers) == 0 {
		return nil
	}
	cap := o.Set.MaxContractDur
	if cap <= 0 {
		return nil
	}
	dur := b.p.TopDur
	if dur > cap {
		dur = cap
	}
	if t := int64(o.Set.PlayingTicks); t > 0 && o.Tick+int64(dur) > t {
		dur = int(t - o.Tick)
	}
	if dur < 2 {
		return nil
	}
	taken := map[int64]int{}
	cash := o.Balance - int64(0.02*float64(o.Set.StartingBalance))
	var acts []core.Action
	for _, m := range o.Mine {
		if !serves(o, m.ID, b.mainZone) {
			continue
		}
		p, ok := b.target[m.ID] // the price we aim at, before the no-stockout floor
		if !ok {
			continue
		}
		need := kit.ExpectedSales(o, m.ID, p)
		if m.Shelf > 0 && need > m.Shelf {
			need = m.Shelf
		}
		in := 0
		for _, c := range o.Contracts {
			if c.StoreID == m.ID && c.EndTick > o.Tick+1 {
				in += c.Qty
			}
		}
		if m.Stock >= need {
			continue
		}
		gap := int(math.Round(b.p.TopFill*float64(need))) - in - m.Stock/dur
		if gap < 5 || gap*20 < need {
			continue
		}
		var best *core.Supplier
		for i := range o.Suppliers {
			sp := &o.Suppliers[i]
			if sp.Capacity-sp.Used-taken[sp.ID] >= gap && (best == nil || sp.Price < best.Price) {
				best = sp
			}
		}
		if best == nil {
			continue
		}
		offer := best.Price + 1
		cost := offer * int64(gap) * int64(dur)
		if cost > cash {
			continue
		}
		cash -= cost
		taken[best.ID] += gap
		b.C["topUps"]++
		acts = append(acts, core.Action{Kind: core.Sign, Supplier: best.ID, Store: m.ID, Qty: gap, Price: offer,
			Dur: dur, Tag: topTag})
	}
	return acts
}

const topTag = "dp"

func (b *bot) Act(o *core.Obs) ([]core.Action, int64) {
	b.px.Observe(o)
	acts, wake := b.brain.Act(b.px.View(o))
	acts = b.px.Absorb(acts)
	b.observe(o)
	if b.Phase(o) != "" {
		mine := map[int64]bool{}
		for _, c := range o.Contracts {
			if c.Tag == topTag {
				mine[c.ID] = true
			}
		}
		acts = advkit.Drop(acts, func(a core.Action) bool {
			return (a.Kind == core.Sign && serves(o, a.Store, b.mainZone)) || (a.Kind == core.Cancel && mine[a.Contract])
		})
	}
	px := b.px.Send(o, func(m core.MyStore) (int64, bool) { return b.price(o, m) })
	return append(append(acts, px...), b.topUp(o)...), wake
}
