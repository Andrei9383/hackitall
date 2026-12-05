package main

// Reaction to probes (card #126): what our seats did on purpose, and what each rival did about it.
//   - auction: the prober's private caps against who overtook it and at what bid, plus every rival's highest
//     lead per store: lower bounds on its willingness, grouped by shelf size and zone count;
//   - price window: each rival's ratings, visible prices and revenue in the probed zone before, during and after
//     the window, with its stores elsewhere as the control;
//   - drill window: each rival's inferred prepayments (timing, size) and every drill's used capacity before,
//     during and after.
// Every value comes from the cleaned records (sanitize.go): marks are our own data, but they carry store and
// team names the host chose.

import (
	"fmt"
	"math"
	"sort"
	"strings"
)

// Mark is one of our strategies' marks (meta "mark" records).
type Mark struct {
	T int64
	M map[string]any
}

func (m Mark) S(k string) string {
	s, _ := m.M[k].(string)
	return s
}

func (m Mark) N(k string) float64 {
	switch v := m.M[k].(type) {
	case float64:
		return v
	case bool:
		if v {
			return 1
		}
	}
	return 0
}

func (m Mark) I(k string) int64 { return int64(math.Round(m.N(k))) }

func (m Mark) B(k string) bool { v, _ := m.M[k].(bool); return v }

// ---- auction ----

// Overtake is one moment the prober saw itself outbid.
type Overtake struct {
	By         string
	High, Mine int64
	Unseen     bool // it never showed as leader: outbid within one poll of its bid
}

// ProbeRound is one round the prober bid on.
type ProbeRound struct {
	House        string
	Round        int64
	Index        int // the round's order in the auction (0-based), -1 if the stream never showed it
	Store        string
	Shelf, Zones int
	Cap, LastBid int64
	Bids         int
	Overtaken    []Overtake
	Capped       bool
	Winner       string
	Price        int64
	Won          bool
}

// ProbeRounds collects the prober's rounds from its marks, in auction order.
func (r *Room) ProbeRounds() []*ProbeRound {
	by := map[string]*ProbeRound{}
	var out []*ProbeRound
	get := func(m Mark) *ProbeRound {
		key := fmt.Sprintf("%s|%d", m.S("house"), m.I("round"))
		p, ok := by[key]
		if !ok {
			p = &ProbeRound{House: m.S("house"), Round: m.I("round"), Index: -1, Store: m.S("storeName"),
				Shelf: int(m.I("shelf")), Zones: int(m.I("zones"))}
			by[key] = p
			out = append(out, p)
		}
		return p
	}
	for _, m := range r.Marks {
		switch m.S("type") {
		case "cap":
			get(m).Cap = m.I("cap")
		case "bid":
			p := get(m)
			p.Bids++
			p.LastBid = m.I("amount")
			if p.Cap == 0 {
				p.Cap = m.I("cap")
			}
		case "overtaken":
			p := get(m)
			p.Overtaken = append(p.Overtaken, Overtake{By: m.S("by"), High: m.I("high"), Mine: m.I("mine"), Unseen: m.B("unseen")})
		case "capped":
			get(m).Capped = true
		case "closed":
			p := get(m)
			p.Winner, p.Price, p.Won = m.S("winner"), m.I("price"), m.B("won")
		}
	}
	for _, p := range out {
		if ro, ok := r.roundByID[p.Round]; ok {
			p.Index = ro.Index
			if ro.Store != "" {
				p.Store = ro.Store
			}
			if ro.Shelf > 0 {
				p.Shelf = ro.Shelf
			}
			if len(ro.Zones) > 0 {
				p.Zones = len(ro.Zones)
			}
			if ro.Closed && p.Winner == "" {
				p.Winner, p.Price = ro.Winner, ro.Price
			}
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].Index < out[j].Index })
	return out
}

// Bound is a rival's willingness for one group of stores: its highest observed lead per store is a lower bound
// on what it would pay.
type Bound struct {
	Rival      string
	Group      string
	Stores     int     // stores it led at least once
	Median     float64 // of its highest lead per store, share of the starting cash
	Max        float64
	Won        int // of those stores, won
	OvertookUs int // times it overtook the prober in this group
}

// shelfGroups: tertile cut points of the auctioned shelves.
func (r *Room) shelfCuts() (lo, hi int) {
	var xs []int
	for _, ro := range r.Rounds {
		if ro.Shelf > 0 {
			xs = append(xs, ro.Shelf)
		}
	}
	if len(xs) == 0 {
		return 0, 0
	}
	sort.Ints(xs)
	return xs[(len(xs)-1)/3], xs[2*(len(xs)-1)/3]
}

func (r *Room) group(shelf, zones int) string {
	lo, hi := r.shelfCuts()
	size := "large"
	switch {
	case shelf <= lo:
		size = "small"
	case shelf <= hi:
		size = "mid"
	}
	z := "1 zone"
	if zones > 1 {
		z = "2+ zones"
	}
	return fmt.Sprintf("%s shelf, %s", size, z)
}

func (r *Room) startCash() float64 {
	if r.Start > 0 {
		return float64(r.Start)
	}
	return 100_000
}

// Bounds: per rival and store group, from every round of the auction (not only the probed ones).
func (r *Room) Bounds() []Bound {
	type acc struct {
		leads           []float64
		won, overtookUs int
	}
	m := map[[2]string]*acc{}
	get := func(rival, g string) *acc {
		k := [2]string{rival, g}
		a, ok := m[k]
		if !ok {
			a = &acc{}
			m[k] = a
		}
		return a
	}
	for _, ro := range r.Rounds {
		best := map[string]int64{}
		for _, o := range ro.Obs {
			if o.Leader != "" && !r.us(o.Leader) && o.Amount > best[o.Leader] {
				best[o.Leader] = o.Amount
			}
		}
		g := r.group(ro.Shelf, len(ro.Zones))
		for rv, amt := range best {
			a := get(rv, g)
			a.leads = append(a.leads, float64(amt)/r.startCash())
			if ro.Winner == rv {
				a.won++
			}
		}
	}
	for _, p := range r.ProbeRounds() {
		for _, o := range p.Overtaken {
			if o.By != "" && !r.us(o.By) {
				get(o.By, r.group(p.Shelf, p.Zones)).overtookUs++
			}
		}
	}
	var out []Bound
	for k, a := range m {
		b := Bound{Rival: k[0], Group: k[1], Stores: len(a.leads), Won: a.won, OvertookUs: a.overtookUs}
		if len(a.leads) > 0 {
			b.Median, b.Max = median(a.leads), maxf(a.leads)
		}
		out = append(out, b)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Rival != out[j].Rival {
			return out[i].Rival < out[j].Rival
		}
		return out[i].Group < out[j].Group
	})
	return out
}

// ---- windows ----

// Window is one probe window as its edge marks describe it. End is exclusive (the tick of the end mark, else
// the planned end).
type Window struct {
	Kind, House string
	Start, End  int64
	Zone        int64
	ZoneName    string
	Stores      []int64
	Price       int64 // price window: our cheap price
	Normal      int64 // ... and our normal one
	Drill       int64
	DrillName   string
	Corners     int   // drill window: contracts signed
	Units       int64 // ... units per tick bought in all
}

// Windows lists the windows of every seat, in start order.
func (r *Room) Windows() []*Window {
	var out []*Window
	open := map[string]*Window{}
	for _, m := range r.Marks {
		key := m.S("house") + "|" + m.S("kind")
		switch {
		case m.S("type") == "window" && m.S("edge") == "start":
			w := &Window{Kind: m.S("kind"), House: m.S("house"), Start: m.I("tick"), End: m.I("to"), Zone: m.I("zone"),
				ZoneName: m.S("zoneName"), Price: m.I("price"), Normal: m.I("normal"), Drill: m.I("drill"), DrillName: m.S("drillName")}
			if xs, ok := m.M["stores"].([]any); ok {
				for _, x := range xs {
					if f, ok := x.(float64); ok {
						w.Stores = append(w.Stores, int64(f))
					}
				}
			}
			if w.ZoneName == "" {
				w.ZoneName = r.ZoneName[w.Zone]
			}
			if w.DrillName == "" {
				if s, ok := r.Suppliers[w.Drill]; ok {
					w.DrillName = s.Name
				}
			}
			open[key] = w
			out = append(out, w)
		case m.S("type") == "window" && m.S("edge") == "end":
			if w, ok := open[key]; ok {
				w.End = m.I("tick")
				delete(open, key)
			}
		case m.S("type") == "corner":
			if w, ok := open[m.S("house")+"|drill"]; ok {
				w.Corners++
				w.Units += m.I("qty")
			}
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].Start < out[j].Start })
	return out
}

// period is a half-open tick range.
type period struct {
	name   string
	lo, hi int64
}

func (w *Window) periods() []period {
	n := max(1, w.End-w.Start)
	return []period{{"before", w.Start - n, w.Start}, {"during", w.Start, w.End}, {"after", w.End, w.End + n}}
}

// ratingSlope: mean over the stores of (last rating - first rating) / ticks, within p; NaN when no store has two
// readings in p.
func ratingSlope(stores []*StoreInfo, p period) float64 {
	var xs []float64
	for _, s := range stores {
		var ts []int64
		for t := range s.Rating {
			if t >= p.lo && t < p.hi {
				ts = append(ts, t)
			}
		}
		if len(ts) < 2 {
			continue
		}
		sort.Slice(ts, func(i, j int) bool { return ts[i] < ts[j] })
		a, b := ts[0], ts[len(ts)-1]
		xs = append(xs, (s.Rating[b]-s.Rating[a])/float64(b-a))
	}
	return mean(xs)
}

func meanPrice(stores []*StoreInfo, p period) float64 {
	var xs []float64
	for _, s := range stores {
		for t, v := range s.Price {
			if t >= p.lo && t < p.hi && v > 0 {
				xs = append(xs, float64(v))
			}
		}
	}
	return mean(xs)
}

// perTick: mean per-tick increase of a cumulative series within p (consecutive ticks only).
func perTick[T int64 | float64](series map[int64]T, p period) float64 {
	var xs []float64
	for t := p.lo + 1; t < p.hi; t++ {
		a, ok1 := series[t-1]
		b, ok2 := series[t]
		if ok1 && ok2 {
			xs = append(xs, float64(b-a))
		}
	}
	return mean(xs)
}

func storeRevPerTick(stores []*StoreInfo, p period) float64 {
	if len(stores) == 0 {
		return math.NaN()
	}
	total, any := 0.0, false
	for _, s := range stores {
		if v := perTick(s.Revenue, p); !math.IsNaN(v) {
			total += v
			any = true
		}
	}
	if !any {
		return math.NaN()
	}
	return total
}

// PriceReaction is one house's numbers around a price window.
type PriceReaction struct {
	House          string
	Us             bool
	InZone, Others int
	Rating, Ctrl   [3]float64 // rating change per tick: zone stores, other stores (before, during, after)
	Price          [3]float64 // mean visible price of its zone stores
	StoreRev       [3]float64 // revenue per tick of its zone stores (store revenue visibility)
	TeamRev        [3]float64 // its revenue per tick
}

func (r *Room) ownerAt(s *StoreInfo, t int64) string {
	if o, ok := s.OwnerAt[t]; ok && o != "" {
		return o
	}
	return s.Owner
}

// PriceReactions: every house with a store in the window's zone at its start.
func (r *Room) PriceReactions(w *Window) []PriceReaction {
	zoneStores := map[string][]*StoreInfo{}
	other := map[string][]*StoreInfo{}
	ids := make([]int64, 0, len(r.Stores))
	for id := range r.Stores {
		ids = append(ids, id)
	}
	sort.Slice(ids, func(i, j int) bool { return ids[i] < ids[j] })
	for _, id := range ids {
		s := r.Stores[id]
		o := r.ownerAt(s, w.Start)
		if o == "" {
			continue
		}
		if containsID(s.Zones, w.Zone) {
			zoneStores[o] = append(zoneStores[o], s)
		} else {
			other[o] = append(other[o], s)
		}
	}
	var out []PriceReaction
	for house, zs := range zoneStores {
		pr := PriceReaction{House: house, Us: r.us(house), InZone: len(zs), Others: len(other[house])}
		for i, p := range w.periods() {
			pr.Rating[i] = ratingSlope(zs, p)
			pr.Ctrl[i] = ratingSlope(other[house], p)
			pr.Price[i] = meanPrice(zs, p)
			pr.StoreRev[i] = storeRevPerTick(zs, p)
			pr.TeamRev[i] = perTick(r.team(house).Revenue, p)
		}
		out = append(out, pr)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Us != out[j].Us {
			return !out[i].Us
		}
		return out[i].House < out[j].House
	})
	return out
}

// DrillReaction is one rival's inferred buying around a drill window.
type DrillReaction struct {
	House    string
	Buys     [3]int // buy ticks
	Spent    [3]int64
	FirstBuy int64 // ticks after the window opened of its first buy in it, -1 = none
	Refunds  [3]int64
}

// DrillReactions: every rival with an inferred buy around the window.
func (r *Room) DrillReactions(w *Window) []DrillReaction {
	ps := w.periods()
	var out []DrillReaction
	for name, t := range r.Teams {
		if r.us(name) {
			continue
		}
		d := DrillReaction{House: name, FirstBuy: -1}
		any := false
		for _, s := range t.Spends {
			for i, p := range ps {
				if s.Tick < p.lo || s.Tick >= p.hi {
					continue
				}
				any = true
				if s.Amount > 0 {
					d.Buys[i]++
					d.Spent[i] += s.Amount
					if i == 1 && d.FirstBuy < 0 {
						d.FirstBuy = s.Tick - w.Start
					}
				} else {
					d.Refunds[i] -= s.Amount
				}
			}
		}
		if any {
			out = append(out, d)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].House < out[j].House })
	return out
}

// DrillUse: mean used capacity of every drill before, during and after.
func (r *Room) DrillUse(w *Window) map[int64][3]float64 {
	out := map[int64][3]float64{}
	for id := range r.Suppliers {
		var v [3]float64
		for i, p := range w.periods() {
			var xs []float64
			for _, s := range r.SupSnaps {
				if s.Tick >= p.lo && s.Tick < p.hi {
					if u, ok := s.Used[id]; ok {
						xs = append(xs, float64(u))
					}
				}
			}
			v[i] = mean(xs)
		}
		out[id] = v
	}
	return out
}

// ---- render ----

func f3(v float64) string {
	if math.IsNaN(v) {
		return "-"
	}
	return fmt.Sprintf("%+.3f", v)
}

func f0(v float64) string {
	if math.IsNaN(v) {
		return "-"
	}
	return fmt.Sprintf("%.0f", v)
}

func triple(v [3]float64, f func(float64) string) string {
	return f(v[0]) + " / " + f(v[1]) + " / " + f(v[2])
}

func (r *Room) renderProbes(b *strings.Builder) {
	prs := r.ProbeRounds()
	ws := r.Windows()
	if len(prs) == 0 && len(ws) == 0 {
		return
	}
	w := func(format string, a ...any) { fmt.Fprintf(b, format, a...) }
	w("## Reaction to probes\n\n")
	if len(prs) > 0 {
		w("### Auction: our private caps against who overtook us\n\n")
		w("| round | store (shelf, zones) | seat | our cap | our last bid (bids) | overtaken by (their high over ours) | outcome |\n|---|---|---|---|---|---|---|\n")
		for _, p := range prs {
			var ov []string
			for _, o := range p.Overtaken {
				u := ""
				if o.Unseen {
					u = " (within one poll)"
				}
				ov = append(ov, fmt.Sprintf("%s %s over %s%s", o.By, k(o.High), k(o.Mine), u))
			}
			out := "open"
			switch {
			case p.Won:
				out = "we won at " + k(p.Price)
			case p.Winner != "":
				out = fmt.Sprintf("%s won at %s", p.Winner, k(p.Price))
			case p.Capped:
				out = "we stopped at our cap"
			}
			if p.Capped && !p.Won {
				out += ", cap reached"
			}
			w("| %d | %s (%d, %d) | %s | %s%s | %s (%d) | %s | %s |\n", p.Index+1, p.Store, p.Shelf, p.Zones, p.House,
				k(p.Cap), r.share(p.Cap), k(p.LastBid), p.Bids, strings.Join(ov, "; "), out)
		}
		w("\nA rival that overtook a bid of ours was willing to pay at least its high bid; one that let us win at a price was not willing to pay more than that price (unless it was saving cash or slots).\n\n")
		bs := r.Bounds()
		if len(bs) > 0 {
			lo, hi := r.shelfCuts()
			w("**Willingness lower bounds per rival** (highest lead per store, share of the starting cash; every round of the auction; shelf small <= %d < mid <= %d < large):\n\n", lo, hi)
			w("| rival | stores | led in | median lead | max lead | won | overtook our bids |\n|---|---|---|---|---|---|---|\n")
			for _, x := range bs {
				w("| %s | %s | %d | %.0f%% | %.0f%% | %d | %d |\n", x.Rival, x.Group, x.Stores, 100*x.Median, 100*x.Max, x.Won, x.OvertookUs)
			}
			w("\n")
		}
	}
	for _, win := range ws {
		switch win.Kind {
		case "price":
			w("### Price window: %s priced zone %s at %d (normally %d), ticks %d..%d\n\n", win.House, win.ZoneName, win.Price, win.Normal, win.Start, win.End-1)
			w("Before / during / after (each as long as the window). Rating change per tick of the house's stores in the zone, and of its other stores (control); its visible prices in the zone; its zone stores' revenue per tick (store revenue visibility); its revenue per tick.\n\n")
			w("| house | stores in zone / elsewhere | rating Δ/tick in zone | control | price in zone | zone revenue/tick | revenue/tick |\n|---|---|---|---|---|---|---|\n")
			for _, x := range r.PriceReactions(win) {
				name := x.House
				if x.Us {
					name += " [us]"
				}
				w("| %s | %d / %d | %s | %s | %s | %s | %s |\n", name, x.InZone, x.Others, triple(x.Rating, f3), triple(x.Ctrl, f3),
					triple(x.Price, f0), triple(x.StoreRev, f0), triple(x.TeamRev, f0))
			}
			w("\n")
		case "drill":
			w("### Drill window: %s bought the spare capacity of %s, ticks %d..%d (%d contracts, %d units/tick in all)\n\n",
				win.House, win.DrillName, win.Start, win.End-1, win.Corners, win.Units)
			w("Inferred prepayments per rival, before / during / after (each as long as the window); buy ticks are ticks with a net cash drop (not contracts), net refunds a lower bound:\n\n")
			w("| rival | buy ticks | spent (net) | net refunds | first buy tick in the window |\n|---|---|---|---|---|\n")
			for _, x := range r.DrillReactions(win) {
				first := "-"
				if x.FirstBuy >= 0 {
					first = fmt.Sprintf("+%d ticks", x.FirstBuy)
				}
				w("| %s | %d / %d / %d | %s / %s / %s | %s / %s / %s | %s |\n", x.House, x.Buys[0], x.Buys[1], x.Buys[2],
					k(x.Spent[0]), k(x.Spent[1]), k(x.Spent[2]), k(x.Refunds[0]), k(x.Refunds[1]), k(x.Refunds[2]), first)
			}
			use := r.DrillUse(win)
			ids := make([]int64, 0, len(use))
			for id := range use {
				ids = append(ids, id)
			}
			sort.Slice(ids, func(i, j int) bool {
				return r.Suppliers[ids[i]].Price < r.Suppliers[ids[j]].Price || r.Suppliers[ids[i]].Price == r.Suppliers[ids[j]].Price && ids[i] < ids[j]
			})
			w("\nDrill used capacity (mean of the snapshots), before / during / after:\n\n| drill (price, capacity) | used |\n|---|---|\n")
			for _, id := range ids {
				s := r.Suppliers[id]
				mark := ""
				if id == win.Drill {
					mark = " **(the window's drill)**"
				}
				w("| %s (%d, %d)%s | %s |\n", s.Name, s.Price, s.Capacity, mark, triple(use[id], f0))
			}
			w("\n")
		}
	}
}
