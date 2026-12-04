package vanillaopusv3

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
		if c.Status != core.Queued || b.cancelled[c.ID] || b.stuckKeep[c.ID] || c.ID <= 0 {
			continue
		}
		submitted := c.EndTick - int64(c.Duration)
		if o.Tick <= submitted {
			continue // has not had its chance yet
		}
		b.stuck++
		atMax := b.raisePremium(o, c.SupplierID)
		// Cancel only if the refund beats a fair chance of activating next tick: with a steep penalty, keep
		// it waiting (it may still deliver), but plan as if it did not exist.
		refundFrac := float64(100-b.penaltyPct()) / 100
		if refundFrac*float64(c.Duration) < 0.5*float64(c.EndTick-o.Tick-1) {
			b.stuckKeep[c.ID] = true
		} else {
			b.cancelled[c.ID] = true
		}
		if atMax {
			b.blockCount[c.SupplierID]++
			n := b.blockCount[c.SupplierID]
			if n > 3 {
				n = 3
			}
			b.blockedUntil[c.SupplierID] = o.Tick + b.p.BlockTicks*int64(n)
		}
		if o.Tick < c.EndTick && b.cancelled[c.ID] {
			b.cancelValue[c.ID] = remainingValue(c, o.Tick)
			acts = append(acts, core.Action{Kind: core.Cancel, Contract: c.ID, Tag: "unstick"})
			b.cancels++
		}
	}
	return acts
}

// premium is what we offer above a supplier's listed price. It starts at SupplyPremium; a contract stuck in
// a supplier's queue means rivals offer at least as much there, so it rises (up to a share of our margin);
// a run of contracts that activate at once lets it fall back.
func (b *Bot) premium(sid int64) int64 {
	if p, ok := b.prem[sid]; ok {
		return p
	}
	return b.p.SupplyPremium
}

func (b *Bot) maxPremium(o *core.Obs, sid int64) int64 {
	var listed int64
	for _, s := range o.Suppliers {
		if s.ID == sid {
			listed = s.Price
		}
	}
	R := b.reservation(o)
	pRef := (R + float64(listed)) / 2
	m := int64(b.p.MaxPremiumFrac * (pRef - float64(listed)))
	if m < b.p.SupplyPremium {
		m = b.p.SupplyPremium
	}
	return m
}

// raisePremium after a contract got stuck at sid; it reports whether the premium was already at its maximum.
func (b *Bot) raisePremium(o *core.Obs, sid int64) bool {
	if !b.p.AdaptivePremium {
		return true
	}
	b.okRun[sid] = 0
	cur, max := b.premium(sid), b.maxPremium(o, sid)
	if cur >= max {
		return true
	}
	cur += b.p.PremiumStep
	if cur > max {
		cur = max
	}
	b.prem[sid] = cur
	return false
}

// trackActivations lowers a supplier's premium after a run of contracts that activated at their first chance.
func (b *Bot) trackActivations(o *core.Obs) {
	if !b.p.AdaptivePremium {
		return
	}
	cs := append([]core.Contract(nil), o.Contracts...)
	sort.Slice(cs, func(i, j int) bool { return cs[i].ID < cs[j].ID })
	for _, c := range cs {
		if c.Status != core.Active || c.ID <= 0 || b.seenActive[c.ID] || c.Tag == probePenTag {
			continue
		}
		b.seenActive[c.ID] = true
		if c.StartTick != c.EndTick-int64(c.Duration)+1 {
			continue
		}
		b.okRun[c.SupplierID]++
		if b.okRun[c.SupplierID] >= b.p.PremiumDecay {
			b.okRun[c.SupplierID] = 0
			if p := b.premium(c.SupplierID); p > b.p.MinPremium {
				b.prem[c.SupplierID] = p - 1
			}
		}
	}
}

// excludeCancelled removes from the market the deliveries of contracts we cancelled earlier in this tick.
func (b *Bot) excludeCancelled(o *core.Obs, m *market) {
	for _, c := range o.Contracts {
		if !b.cancelled[c.ID] || c.Status != core.Active || c.EndTick < o.Tick+1 {
			continue
		}
		if sm := m.stores[c.StoreID]; sm != nil {
			sm.raw -= c.Qty
			sm.avail = sm.raw
			if sm.shelf > 0 && sm.avail > sm.shelf {
				sm.avail = sm.shelf
			}
			if sm.avail < 0 {
				sm.avail = 0
			}
		}
	}
}

// tailCancel cancels ACTIVE contracts whose only delivery left is the coming tick. The refund counts one tick
// more than the deliveries still owed (duration - (tick - start)), so at that point it pays 2 x (1 - penalty)
// of a delivery's cost for one delivery: worth it unless the units are needed to avoid a stockout. supply()
// signs the replacement a tick early so that it already delivers then.
func (b *Bot) tailCancel(o *core.Obs, m *market) []core.Action {
	if !b.p.TailCancel {
		return nil
	}
	pct := b.penaltyPct()
	cs := append([]core.Contract(nil), o.Contracts...)
	sort.Slice(cs, func(i, j int) bool { return cs[i].ID < cs[j].ID })
	left := int64(m.ticks) - o.Tick
	var acts []core.Action
	for _, c := range cs {
		if c.Status != core.Active || c.StartTick < 0 || b.cancelled[c.ID] || c.ID <= 0 || c.EndTick != o.Tick+1 {
			continue
		}
		sm := m.stores[c.StoreID]
		if sm == nil {
			continue
		}
		refund := core.Refund(c.Price, c.Qty, c.Duration, c.StartTick, c.EndTick, o.Tick, pct)
		if refund <= 0 {
			continue
		}
		// stock for the coming tick without this delivery
		without := sm.raw - c.Qty
		if sm.shelf > 0 && without > sm.shelf {
			without = sm.shelf
		}
		if without < 0 {
			without = 0
		}
		got := sm.avail - without // units this delivery would really add (shelf space)
		if got < 0 {
			got = 0
		}
		unit := m.cost
		if left <= 2 {
			unit = float64(m.minP)
		}
		pSell, w := b.choosePrice(m, sm, math.MaxInt32, unit)
		short := math.Max(0, math.Min(float64(got), w-float64(without)))
		keep := short*(float64(pSell)+b.p.SaleBonus) + (float64(got)-short)*unit
		if pSell >= closedPrice {
			keep = float64(got) * unit
		}
		if float64(refund) <= keep {
			continue
		}
		b.cancelled[c.ID] = true
		b.cancelValue[c.ID] = remainingValue(c, o.Tick)
		b.tails++
		sm.raw -= c.Qty
		sm.avail = without
		acts = append(acts, core.Action{Kind: core.Cancel, Contract: c.ID, Tag: "tail"})
	}
	return acts
}

// tailPlanned: an ACTIVE contract that tailCancel will cancel before its last delivery does not count for that
// delivery's tick.
func (b *Bot) tailPlanned(c core.Contract) bool {
	return b.p.TailCancel && c.Status == core.Active && c.Duration >= 3 && 2*(100-b.penaltyPct()) > 100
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

	// Suppliers by effective price, skipping the ones whose queue held us back recently.
	sups := append([]core.Supplier(nil), o.Suppliers...)
	sort.Slice(sups, func(i, j int) bool {
		pi, pj := sups[i].Price+b.premium(sups[i].ID), sups[j].Price+b.premium(sups[j].ID)
		if pi != pj {
			return pi < pj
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

	listed := map[int64]int64{}
	for _, sp := range sups {
		listed[sp.ID] = sp.Price
	}
	// roomAt: a usable supplier listed at most maxPrice can take qty more units now.
	roomAt := func(maxPrice int64, qty int) bool {
		for _, sp := range sups {
			if usable(sp) && sp.Price <= maxPrice && free[sp.ID] >= qty {
				return true
			}
		}
		return false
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
			if b.stuckKeep[c.ID] && c.Status == core.Queued {
				continue
			}
			if c.EndTick == o.Tick+2 && b.tailPlanned(c) && left > 3 && !b.cashTight && roomAt(listed[c.SupplierID], c.Qty) {
				continue // its delivery at t+2 will be traded for the refund: replace it now, as cheaply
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
	// Cash: the whole batch must fit; shorten durations, then scale quantities.
	cash := o.Balance - int64(float64(b.startBalance)*b.p.CashReserveFrac)
	if cash <= 0 {
		return nil
	}
	estPrice := float64(sups[0].Price + b.premium(sups[0].ID))
	for _, s := range sups {
		if usable(s) {
			estPrice = float64(s.Price + b.premium(s.ID))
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
	// When cash binds, money tied up in a replacement signed early slows the growth of sales.
	b.cashTight = total > float64(cash)*0.8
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
			if q > need {
				q = need
			}
			offer := pick.Price + b.premium(pick.ID)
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
