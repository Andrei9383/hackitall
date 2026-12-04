package kit

import (
	"math"

	"hackitall/bot/internal/core"
)

// Supply is how a bot keeps its shelves stocked.
type Supply struct {
	QtyFactor   float64 // order this multiple of expected sales per tick
	ShelfFill   bool    // order a whole shelf per tick instead
	ShelfShare  float64 // order at least this share of the shelf per tick while it is under half full (the hoarder)
	Premium     int64   // offered price = listed price + Premium
	CancelStuck bool    // cancel a contract still queued one tick after signing (80 % back) and go elsewhere
	Spread      bool    // at tick 0 every drill looks empty to everyone: pick one at random instead of the cheapest
	Keep        int64   // cash never spent on contracts
	MaxDur      int     // never sign longer than this (0 = the server's cap)
}

// Supply returns the contract actions for this call: the duration probe if the cap is unknown, cancels of
// stuck contracts, and one rolling contract per store when its current cover ends next tick.
// price gives the price a store will sell at (to size the order).
func (b *Base) Supply(o *core.Obs, price func(storeID int64) int64, s Supply) []core.Action {
	if o.Phase != core.Playing || len(o.Mine) == 0 || len(o.Suppliers) == 0 {
		return nil
	}
	maxDur := b.MaxDur(o)
	if maxDur == 0 {
		return b.Probe(o)
	}
	var acts []core.Action
	spent := int64(0)
	ours := map[int64]int{} // capacity we take in this call, per supplier
	for _, m := range o.Mine {
		cover := int64(-1)
		for _, c := range o.Contracts {
			if c.StoreID != m.ID || b.cancelled[c.ID] {
				continue
			}
			submitted := c.EndTick - int64(c.Duration)
			if s.CancelStuck && c.Status == core.Queued && o.Tick > submitted && o.Why == core.WhyTick {
				b.cancelled[c.ID] = true
				acts = append(acts, core.Action{Kind: core.Cancel, Contract: c.ID, Tag: "stuck"})
				continue
			}
			if c.EndTick > cover {
				cover = c.EndTick
			}
		}
		if cover > o.Tick+1 {
			continue
		}
		if last, ok := b.signedAt[m.ID]; ok && last == o.Tick {
			continue
		}
		dur := maxDur
		if s.MaxDur > 0 && dur > s.MaxDur {
			dur = s.MaxDur
		}
		if t := int64(o.Set.PlayingTicks); t > 0 && o.Tick+int64(dur) > t {
			dur = int(t - o.Tick)
		}
		if dur < 2 {
			continue
		}
		sales := ExpectedSales(o, m.ID, price(m.ID))
		want := int(math.Round(s.QtyFactor * float64(sales)))
		if surplus := m.Stock - sales; surplus > 0 {
			want -= surplus / dur
		}
		if s.ShelfFill {
			want = m.Shelf
		}
		if min := int(s.ShelfShare * float64(m.Shelf)); want < min && m.Stock < m.Shelf/2 {
			want = min
		}
		if want > m.Shelf {
			want = m.Shelf
		}
		if want < 1 {
			continue
		}
		sp := b.pick(o, want, ours, s.Spread && o.Tick == 0)
		if want > sp.Capacity {
			want = sp.Capacity
		}
		offer := sp.Price + s.Premium
		avail := o.Balance - spent - s.Keep
		cost := offer * int64(want) * int64(dur)
		for cost > avail && dur > 2 {
			dur--
			cost = offer * int64(want) * int64(dur)
		}
		if cost > avail {
			want = int(avail / (offer * int64(dur)))
			if want < 1 {
				continue
			}
			cost = offer * int64(want) * int64(dur)
		}
		spent += cost
		ours[sp.ID] += want
		b.signedAt[m.ID] = o.Tick
		acts = append(acts, core.Action{Kind: core.Sign, Supplier: sp.ID, Store: m.ID, Qty: want, Price: offer, Dur: dur})
	}
	return acts
}

// pick: the cheapest drill with room for qty; if none has room, the one with the most room.
func (b *Base) pick(o *core.Obs, qty int, ours map[int64]int, random bool) core.Supplier {
	free := func(sp core.Supplier) int { return sp.Capacity - sp.Used - ours[sp.ID] }
	if random {
		var fit []core.Supplier
		for _, sp := range o.Suppliers {
			if free(sp) >= qty {
				fit = append(fit, sp)
			}
		}
		if len(fit) > 0 {
			return fit[b.Rng.Intn(len(fit))]
		}
	}
	var best core.Supplier
	found := false
	for _, sp := range o.Suppliers {
		if free(sp) >= qty && (!found || sp.Price < best.Price) {
			best, found = sp, true
		}
	}
	if found {
		return best
	}
	best = o.Suppliers[0]
	for _, sp := range o.Suppliers {
		if free(sp) > free(best) {
			best = sp
		}
	}
	return best
}
