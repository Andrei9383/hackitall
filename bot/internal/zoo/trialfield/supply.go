package trialfield

import (
	"math"
	"sort"

	"hackitall/bot/internal/core"
)

// Supply ("flow"): per store, project the stock over the next Lead ticks from the live contracts and the
// expected sales at the family's steady price; when it goes short, sign a contract of the family's duration for
// the deficit (or a fixed quantity), on the family's drill rank, at list + premium. Cancel-at-EndTick-1 and
// end-of-game trimming are family knobs. "apex": a full-shelf 5-tick contract attempt every 4-8 ticks.

// cancelLast cancels contracts on their last tick but one (EndTick-1): the refund of the 2 ticks left x 80 % is
// worth more than the one delivery it costs (diana, regular, teamd do it to 88-99 % of their contracts).
func (b *bot) cancelLast(o *core.Obs) []core.Action {
	if b.p.CancelLast <= 0 {
		return nil
	}
	var acts []core.Action
	for _, c := range o.Contracts {
		if c.Status != core.Active || c.EndTick != o.Tick+1 || b.lastDone[c.ID] {
			continue
		}
		b.lastDone[c.ID] = true // decided once
		if b.Rng.Float64() >= b.p.CancelLast {
			continue
		}
		b.cancelled[c.ID] = o.Tick
		acts = append(acts, core.Action{Kind: core.Cancel, Contract: c.ID})
		b.stats["cancels"]++
	}
	return acts
}

// drills sorted by list price (then id).
func drills(o *core.Obs) []core.Supplier {
	ds := append([]core.Supplier(nil), o.Suppliers...)
	sort.SliceStable(ds, func(i, j int) bool {
		if ds[i].Price != ds[j].Price {
			return ds[i].Price < ds[j].Price
		}
		return ds[i].ID < ds[j].ID
	})
	return ds
}

// cancelStuck: a contract still QUEUED a tick after it was signed is cancelled (80 % back; if it expires in the
// queue the whole prepayment is lost) and its drill is avoided for 3 ticks.
func (b *bot) cancelStuck(o *core.Obs) []core.Action {
	if !b.p.CancelStuck {
		return nil
	}
	var acts []core.Action
	for _, c := range o.Contracts {
		if _, sent := b.cancelled[c.ID]; sent || c.Status != core.Queued || b.noCancel[c.ID] || c.EndTick-int64(c.Duration) >= o.Tick {
			continue
		}
		b.cancelled[c.ID] = o.Tick
		b.crowded[c.SupplierID] = o.Tick + 3
		acts = append(acts, core.Action{Kind: core.Cancel, Contract: c.ID, Tag: "stuck"})
		b.stats["stuck"]++
	}
	return acts
}

// pickDrill: from the family's rank on, the first drill with room for qty (not crowded); else the one with the most room.
func (b *bot) pickDrill(o *core.Obs, ds []core.Supplier, rank, qty int, ours map[int64]int) core.Supplier {
	var ok []core.Supplier
	for _, d := range ds {
		if b.crowded[d.ID] <= o.Tick {
			ok = append(ok, d)
		}
	}
	if len(ok) > 0 {
		ds = ok
	}
	if o.Tick == 0 && b.p.Spread0 > 1 {
		rank += b.Rng.Intn(b.p.Spread0)
	}
	free := func(s core.Supplier) int {
		return s.Capacity - s.Used - ours[s.ID] - int(b.p.FreeMargin*float64(s.Capacity))
	}
	if rank >= len(ds) {
		rank = len(ds) - 1
	}
	for i := rank; i < len(ds); i++ {
		if free(ds[i]) >= qty {
			return ds[i]
		}
	}
	for i := 0; i < rank; i++ {
		if free(ds[i]) >= qty {
			return ds[i]
		}
	}
	best := ds[0]
	for _, s := range ds {
		if free(s) > free(best) {
			best = s
		}
	}
	return best
}

func (b *bot) supply(o *core.Obs) []core.Action {
	if len(o.Mine) == 0 || len(o.Suppliers) == 0 {
		return nil
	}
	if b.p.SupplyMode == "apex" {
		return b.apexSupply(o)
	}
	t := o.Tick
	if t == 0 && !b.p.Tick0Supply {
		return nil
	}
	maxDur := b.MaxDur(o)
	if maxDur == 0 {
		return b.Probe(o)
	}
	acts := append(b.cancelStuck(o), b.cancelLast(o)...)
	T := estT(o)
	ds := drills(o)
	ours := map[int64]int{}
	signs := 0
	var orders []core.Action
	var gaps []int
	mine := append([]core.MyStore(nil), o.Mine...)
	sort.SliceStable(mine, func(i, j int) bool { return b.popShare[mine[i].ID] > b.popShare[mine[j].ID] })
	order := make([]int, len(mine))
	for i := range order {
		order[i] = i
		if b.p.MaxSignsTick > 0 {
			order[i] = (i + int(t)) % len(mine) // a house-wide sign limit takes turns between the stores
		}
	}
	for _, si := range order {
		m := mine[si]
		if b.p.OneStoreUntil > 0 && t < int64(b.p.OneStoreUntil) && si > 0 {
			continue
		}
		if b.p.OnePerStore {
			live := false
			for _, c := range o.Contracts {
				if c.StoreID == m.ID && !b.pendingCancel(o, c.ID) && c.EndTick > t+int64(b.p.Lead) {
					live = true
				}
			}
			if live {
				continue
			}
		}
		need := b.need(o, m, b.target(o, m, T)) * (1 + b.p.Buffer)
		if need < 1 {
			need = 1
		}
		// planned deliveries per future tick u (index u - t), from our live contracts
		H := b.p.Lead + 2
		sup := make([]float64, H+1)
		for k := 1; k <= H; k++ {
			sup[k] = float64(b.delivery(o, m.ID, t+int64(k)))
		}
		for n := 0; n < max(1, b.p.MaxSignsStore); n++ {
			if b.p.MaxSignsTick > 0 && signs >= b.p.MaxSignsTick {
				break
			}
			// projected stock at the end of each tick; a gap is a tick from t+2 on where it goes negative
			stock := float64(m.Stock)
			gap, deficit := -1, 0.0
			for k := 1; k <= H; k++ {
				stock = math.Min(stock+sup[k], float64(m.Shelf)) - need
				if k >= 2 && stock < 0 {
					gap, deficit = k, -stock
					break
				}
				if stock < 0 {
					stock = 0
				}
			}
			if gap < 0 {
				break
			}
			dur := b.duration(t, si, maxDur)
			if b.p.TrimEnd >= 0 {
				dur = min(dur, int(T+int64(b.p.TrimEnd)-t))
			}
			if dur < 2 || gap > dur {
				break // a contract signed now delivers t+2..t+dur: it cannot reach the gap yet
			}
			qty := b.p.QtyFixed
			if qty <= 0 {
				// the steady shortfall at the gap tick (the one-tick hole, deficit, is never larger)
				qty = int(math.Ceil(math.Max(need-sup[gap], deficit)))
				if t == 0 && b.p.Tick0QtyMult > 0 {
					qty = int(math.Ceil(need * b.p.Tick0QtyMult))
				}
			}
			qty = max(qty, b.p.QtyMin)
			if b.p.QtyMax > 0 {
				qty = min(qty, b.p.QtyMax)
			}
			qty = min(qty, m.Shelf)
			if b.p.QtyFixed <= 0 {
				// shrink until the new deliveries (t+2..t+dur) would not overflow the shelf on any projected tick
				for qty > 0 && overflow(float64(m.Stock), sup, need, float64(m.Shelf), qty, dur) > 0.05*float64(qty) {
					qty = int(float64(qty) * 0.9)
				}
			}
			if qty < 1 {
				break
			}
			premium := b.p.Premium
			parts := 1
			if t == 0 && b.p.Tick0Split > 1 {
				parts, premium = b.p.Tick0Split, b.p.Tick0Premium
			}
			placed := 0
			for part := 0; part < parts; part++ {
				q := qty / parts
				if part == parts-1 {
					q = qty - (qty/parts)*(parts-1)
				}
				if q < 1 {
					continue
				}
				d := b.pickDrill(o, ds, b.p.DrillRank+part, q, ours)
				q = min(q, d.Capacity)
				ours[d.ID] += q
				orders = append(orders, core.Action{Kind: core.Sign, Supplier: d.ID, Store: m.ID, Qty: q, Price: d.Price + premium, Dur: dur})
				gaps = append(gaps, gap)
				placed += q
				for k := 2; k <= H && k <= dur; k++ {
					sup[k] += float64(q)
				}
			}
			if placed == 0 {
				break
			}
			signs++
			if t >= int64(b.p.EarlyUntil) && !(t == 0 && b.p.Tick0Dur > 0) {
				b.nSteady++
			}
			if b.p.QtyFixed <= 0 && t == 0 {
				break // one tick-0 order per store
			}
		}
	}
	return append(acts, b.fitCash(o, orders, gaps)...)
}

// fitCash makes the orders of one tick fit the cash: first a common shorter duration (down to MinDur), then
// quantities scaled down together, so no store starves the other.
func (b *bot) fitCash(o *core.Obs, orders []core.Action, gaps []int) []core.Action {
	avail := o.Balance - b.p.KeepSupply
	cost := func(maxD int) (c int64) {
		for _, a := range orders {
			c += a.Price * int64(a.Qty) * int64(min(a.Dur, maxD))
		}
		return
	}
	longest := 0
	for _, a := range orders {
		longest = max(longest, a.Dur)
	}
	if cost(longest) > avail {
		d := longest
		for d > max(2, b.p.MinDur) && cost(d) > avail {
			d--
		}
		for i := range orders {
			orders[i].Dur = min(orders[i].Dur, d)
		}
		if c := cost(d); c > avail && c > 0 {
			f := float64(max(avail, 0)) / float64(c)
			for i := range orders {
				orders[i].Qty = int(float64(orders[i].Qty) * f)
			}
		}
	}
	out := orders[:0]
	for i, a := range orders {
		if a.Qty >= 1 && a.Dur >= 2 && gaps[i] <= a.Dur {
			out = append(out, a)
			b.stats["signs"]++
			b.stats["signDurSum"] += float64(a.Dur)
			b.stats["signQtySum"] += float64(a.Qty)
			if o.Tick >= 100 {
				b.stats["signsAfter100"]++
				b.stats["durSumAfter100"] += float64(a.Dur)
			}
		}
	}
	return out
}

// overflow: units lost to the shelf cap over the projection if qty more arrive each tick from t+2 to t+dur.
func overflow(stock float64, sup []float64, need, shelf float64, qty, dur int) float64 {
	lost := 0.0
	for k := 1; k < len(sup); k++ {
		in := stock + sup[k]
		if k >= 2 && k <= dur {
			in += float64(qty)
		}
		if in > shelf {
			lost += in - shelf
			in = shelf
		}
		stock = math.Max(in-need, 0)
	}
	return lost
}

// duration of a contract signed at tick t for the si-th store (by pop share).
func (b *bot) duration(t int64, si, maxDur int) int {
	d := 0
	switch {
	case t == 0 && b.p.Tick0Dur > 0 && (!b.p.Tick0OneStore || si == 0):
		d = b.p.Tick0Dur
	case t < int64(b.p.EarlyUntil) && b.p.EarlyDur > 0:
		d = b.p.EarlyDur
	case len(b.p.Durs) > 0:
		d = b.p.Durs[b.nSteady%len(b.p.Durs)]
	}
	if d <= 0 || d > maxDur {
		d = maxDur
	}
	return d
}

// apexSupply: every 4-8 ticks, try a full-shelf contract of ApexDur ticks at the list price of the 3rd-cheapest
// drill on one of its stores; the server refuses it when the cash does not cover it (most attempts).
func (b *bot) apexSupply(o *core.Obs) []core.Action {
	t := o.Tick
	if b.apexNext < 0 {
		b.apexNext = 0
	}
	if t < b.apexNext {
		return nil
	}
	b.apexNext = t + int64(b.p.ApexEveryLo) + b.Rng.Int63n(int64(max(1, b.p.ApexEveryHi-b.p.ApexEveryLo+1)))
	ds := drills(o)
	m := o.Mine[int(t)%len(o.Mine)]
	d := ds[min(b.p.DrillRank, len(ds)-1)]
	q := min(m.Shelf, d.Capacity)
	if q < 1 {
		return nil
	}
	b.stats["signs"]++
	return []core.Action{{Kind: core.Sign, Supplier: d.ID, Store: m.ID, Qty: q, Price: d.Price, Dur: b.p.ApexDur}}
}
