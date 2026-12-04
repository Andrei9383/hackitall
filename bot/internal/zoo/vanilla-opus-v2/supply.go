package vanillaopusv2

import (
	"math"
	"sort"

	"hackitall/bot/internal/core"
)

// cancelStuck cancels our contracts that are still QUEUED after their first activation chance. A queued
// contract that never activates expires with no refund; cancelled now it returns 80% (default penalty), and
// every tick it waits it loses one of its prepaid deliveries anyway. The supplier is then avoided for a while.
func (b *Bot) cancelStuck(o *core.Obs) []core.Action {
	var acts []core.Action
	cs := append([]core.Contract(nil), o.Contracts...)
	sort.Slice(cs, func(i, j int) bool { return cs[i].ID < cs[j].ID })
	for _, c := range cs {
		if c.Status != core.Queued || b.cancelled[c.ID] || c.ID == 0 {
			continue
		}
		submitted := c.EndTick - int64(c.Duration)
		if o.Tick <= submitted {
			continue // has not had its chance yet
		}
		b.cancelled[c.ID] = true
		b.stuck++
		b.blockCount[c.SupplierID]++
		n := b.blockCount[c.SupplierID]
		if n > 3 {
			n = 3
		}
		b.blockedUntil[c.SupplierID] = o.Tick + b.p.BlockTicks*int64(n)
		if o.Tick < c.EndTick {
			acts = append(acts, core.Action{Kind: core.Cancel, Contract: c.ID, Tag: "unstick"})
			b.cancels++
		}
	}
	return acts
}

// supply signs new contracts so that each store's shelf covers the expected demand of the tick after next
// (the first tick a contract signed now can deliver), plus a safety stock.
func (b *Bot) supply(o *core.Obs, m *market) []core.Action {
	if len(m.ids) == 0 || len(o.Suppliers) == 0 {
		return nil
	}
	left := int64(m.ticks) - o.Tick
	if left < 2 {
		return nil // a new contract would not deliver before the end
	}
	dur := b.durCap(o)
	if dur <= 0 {
		dur = m.ticks / 10 // the documented default fraction; a refusal tells us the real cap
	}
	if dur < 2 {
		dur = 2
	}
	if int64(dur) > left {
		dur = int(left)
	}

	type order struct {
		sid  int64
		need int
		dur  int
	}
	var orders []order
	for _, sid := range m.ids {
		sm := m.stores[sid]
		// demand at the price we would charge with ample stock
		_, D := b.choosePrice(m, sm, math.MaxInt32, m.cost)
		// stock entering the tick after next, before its delivery
		_, w1 := b.choosePrice(m, sm, sm.avail, m.cost)
		proj2 := float64(sm.avail) - math.Min(w1, float64(sm.avail))
		// deliveries already arranged for the tick after next
		cov2 := 0
		for _, c := range o.Contracts {
			if c.StoreID != sid || b.cancelled[c.ID] || c.EndTick < o.Tick+2 {
				continue
			}
			if c.Status == core.Active || c.Status == core.Queued {
				cov2 += c.Qty
			}
		}
		buf := b.p.BufferTicks * D
		if left <= 4 { // the safety stock would be left over at the end
			buf *= float64(left-2) / 3
		}
		gap := (buf - proj2) / math.Max(1, b.p.RebuildTicks)
		need := D + gap - float64(cov2)
		if sm.shelf > 0 && need > float64(sm.shelf)-proj2-float64(cov2) {
			need = float64(sm.shelf) - proj2 - float64(cov2)
		}
		q := int(math.Ceil(need))
		if q < 2 || float64(q) < 0.03*D {
			continue
		}
		d := dur
		if !b.signedAny[sid] && b.p.FirstDur > 0 && d > b.p.FirstDur {
			d = b.p.FirstDur
		}
		orders = append(orders, order{sid, q, d})
	}
	if len(orders) == 0 {
		return nil
	}

	// Suppliers by effective price, skipping the ones whose queue held us back recently.
	sups := append([]core.Supplier(nil), o.Suppliers...)
	sort.Slice(sups, func(i, j int) bool {
		if sups[i].Price != sups[j].Price {
			return sups[i].Price < sups[j].Price
		}
		return sups[i].ID < sups[j].ID
	})
	free := map[int64]int{}
	for _, s := range sups {
		f := s.Capacity - s.Used
		if s.Queued > 0 {
			f -= s.Queued
		}
		free[s.ID] = f
	}
	usable := func(s core.Supplier) bool {
		return s.Price > 0 && b.blockedUntil[s.ID] <= o.Tick
	}
	anyUsable := false
	for _, s := range sups {
		if usable(s) {
			anyUsable = true
		}
	}
	if !anyUsable { // everything blocked: forget the oldest evidence
		for _, s := range sups {
			b.blockedUntil[s.ID] = 0
		}
	}

	// Cash: the whole batch must fit; shorten durations, then scale quantities.
	cash := o.Balance - int64(float64(b.startBalance)*b.p.CashReserveFrac)
	if cash <= 0 {
		return nil
	}
	estPrice := float64(sups[0].Price + b.p.SupplyPremium)
	for _, s := range sups {
		if usable(s) {
			estPrice = float64(s.Price + b.p.SupplyPremium)
			break
		}
	}
	perTick := 0.0
	for _, od := range orders {
		perTick += float64(od.need) * estPrice
	}
	total := 0.0
	for _, od := range orders {
		total += float64(od.need) * estPrice * float64(od.dur)
	}
	if total > float64(cash) {
		minDur := b.p.MinDur
		if minDur < 2 {
			minDur = 2
		}
		d := int(float64(cash) / perTick)
		if d < minDur {
			d = minDur
		}
		scale := 1.0
		if perTick*float64(d) > float64(cash) {
			scale = float64(cash) / (perTick * float64(d))
		}
		for i := range orders {
			if orders[i].dur > d {
				orders[i].dur = d
			}
			if int64(orders[i].dur) > left {
				orders[i].dur = int(left)
			}
			orders[i].need = int(float64(orders[i].need) * scale)
		}
	}

	var acts []core.Action
	for _, od := range orders {
		need := od.need
		for need > 0 {
			var pick *core.Supplier
			for i := range sups {
				if usable(sups[i]) && free[sups[i].ID] >= need {
					pick = &sups[i]
					break
				}
			}
			q := need
			if pick == nil { // nobody takes it whole: the usable supplier with the most room
				for i := range sups {
					if usable(sups[i]) && free[sups[i].ID] > 0 && (pick == nil || free[sups[i].ID] > free[pick.ID]) {
						pick = &sups[i]
					}
				}
				if pick == nil {
					break
				}
				q = free[pick.ID]
			}
			offer := pick.Price + b.p.SupplyPremium
			cost := offer * int64(q) * int64(od.dur)
			if cost > cash {
				q = int(cash / (offer * int64(od.dur)))
				if q <= 0 {
					break
				}
				cost = offer * int64(q) * int64(od.dur)
			}
			acts = append(acts, core.Action{Kind: core.Sign, Supplier: pick.ID, Store: od.sid, Qty: q,
				Price: offer, Dur: od.dur, Tag: "supply"})
			b.signs++
			b.signedAny[od.sid] = true
			cash -= cost
			free[pick.ID] -= q
			need -= q
		}
	}
	return acts
}
