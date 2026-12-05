package gta67

import (
	"fmt"
	"math"
	"sort"

	"hackitall/bot/internal/core"
	"hackitall/bot/internal/zoo/kit"
)

// econ is spice.go:108-116.
type econ struct {
	W, R    float64 // average listed price, reservation price
	cMin    float64 // cheapest listed price
	cEff    float64 // effective unit cost per delivered unit
	pStar   float64 // profit-maximizing price
	unitsPC float64 // units bought per customer per tick at pStar
	T       int64
	D       int
}

// econ is computeEcon (spice.go:118-138), with the demand constants in use.
func (s *Strategy) econ(sups []core.Supplier, D int, T int64) econ {
	var e econ
	if len(sups) == 0 {
		return e
	}
	sum := 0.0
	e.cMin = math.MaxFloat64
	for _, sp := range sups {
		sum += float64(sp.Price)
		e.cMin = math.Min(e.cMin, float64(sp.Price))
	}
	e.W = sum / float64(len(sups))
	e.R = s.cfgK * e.W
	e.D, e.T = D, T
	e.cEff = e.cMin * costFactor(D, s.p.CancelPenalty, s.p.CancelAndRoll)
	e.pStar = (e.R + e.cEff) / 2
	if e.R > 0 {
		e.unitsPC = s.cfgD * math.Max(0, 1-e.pStar/e.R)
	}
	return e
}

// costFactor: paid ticks per delivered tick (spice.go:141-151).
func costFactor(D int, penalty float64, roll bool) float64 {
	d := float64(D)
	switch {
	case D >= 3 && roll:
		return (d - 2*(1-penalty)) / (d - 2)
	case D >= 2:
		return d / (d - 1)
	default:
		return 1e9
	}
}

// playTicks is gameLength(maxDur) (spice.go:153-161).
func (s *Strategy) playTicks(o *core.Obs, D int) int64 {
	if s.p.PlayingTicks > 0 {
		return s.p.PlayingTicks
	}
	if s.p.UseTicksHint && o.Set.PlayingTicks > 0 {
		return int64(o.Set.PlayingTicks)
	}
	if D > 0 && s.p.DurationFraction > 0 {
		return int64(math.Round(float64(D) / s.p.DurationFraction))
	}
	return s.p.ExpectedTicks
}

// onTick is OnTick (spice.go:495-710): cancels, then per store a price and the contracts.
func (s *Strategy) onTick(o *core.Obs) []core.Action {
	if o.Tick == s.lastTick && o.Tick != 0 {
		return nil
	}
	s.lastTick = o.Tick
	if len(o.Mine) == 0 || len(o.Suppliers) == 0 {
		return nil
	}
	sups := o.Suppliers
	var acts []core.Action
	if s.maxDur == 0 {
		if d := o.Set.MaxContractDur; d > 0 {
			s.maxDur = d
		}
	}
	if s.maxDur == 0 { // probeDuration (spice.go:716-730): the server names the cap when it refuses a long contract
		if !s.probing || o.Tick >= s.probeTick+2 {
			s.probing, s.probeTick = true, o.Tick
			sp := sups[0]
			return []core.Action{{Kind: core.Sign, Supplier: sp.ID, Store: o.Mine[0].ID, Qty: 1, Price: sp.Price,
				Dur: kit.ProbeDur, Tag: "probe"}}
		}
		return nil
	}
	if !s.visChecked {
		s.visChecked = true
		s.visible = rivalPricesVisible(o)
	}
	if d, k, ok := s.est.estimate(); ok {
		s.cfgD = adoptDemand(s.p.DemandPerCust, s.cfgD, d, s.p)
		s.cfgK = adoptDemand(s.p.ElasticityK, s.cfgK, k, s.p)
	}
	T := s.playTicks(o, s.maxDur)
	e := s.econ(sups, s.maxDur, T)
	t := o.Tick
	cash := float64(o.Balance)

	// Cancel first (spice.go:551-567).
	cancelled := map[int64]bool{}
	for _, c := range o.Contracts {
		submitted := c.EndTick - int64(c.Duration)
		switch {
		case c.Status == core.Active && s.p.CancelAndRoll && c.Duration >= 3 && t == c.EndTick-1 && c.EndTick <= T:
			cancelled[c.ID] = true // cancel-and-roll
		case c.Status == core.Queued && t >= submitted+2 && c.EndTick-t > 2:
			cancelled[c.ID] = true // stuck in the queue
		}
	}
	for _, c := range o.Contracts { // in Obs order (their map order is random)
		if cancelled[c.ID] {
			acts = append(acts, core.Action{Kind: core.Cancel, Contract: c.ID})
			s.rep["cancels"]++
		}
	}

	s.prunePending(t)
	ordered := map[int64]int{}
	queuedAt := map[int64]bool{}
	for _, c := range o.Contracts {
		if c.Status == core.Queued && !cancelled[c.ID] {
			queuedAt[c.SupplierID] = true
		}
	}
	nSign := 0
	for _, st := range o.Mine {
		cust, shared := s.customers(o, st.ID)
		maxDemand := cust * s.cfgD
		inv := st.Stock

		del1, del2 := 0, 0
		for _, c := range o.Contracts {
			if c.StoreID != st.ID || cancelled[c.ID] {
				continue
			}
			last := c.EndTick
			if s.p.CancelAndRoll && c.Duration >= 3 && c.EndTick <= T {
				last = c.EndTick - 1
			}
			if c.Status == core.Active && last >= t+1 {
				del1 += c.Qty
			}
			if (c.Status == core.Active || c.Status == core.Queued) && last >= t+2 {
				del2 += c.Qty
			}
		}
		for _, p := range s.pending { // pendingDeliveries (spice.go:1015-1022)
			if p.store == st.ID && p.dur >= 2 {
				del2 += p.qty
			}
		}
		if pi, ok := s.prevInv[st.ID]; ok {
			if lp := float64(s.lastPrice[st.ID]); lp > 0 && lp < e.R {
				if s.prevTick[st.ID]+1 == t { // soldLastTick (spice.go:1025-1030)
					sold := max(0, pi+s.prevDel1[st.ID]-inv)
					s.est.observe(lp, e.W, int(cust), sold, inv == 0)
				}
			}
		}
		s.prevInv[st.ID], s.prevDel1[st.ID], s.prevTick[st.ID] = inv, del1, t
		avail := inv + int(math.Min(float64(del1), float64(st.Shelf-inv)))

		// ---- price (spice.go:615-643)
		p := e.pStar
		if s.p.Style == "C" && shared {
			p = e.pStar * (1 - s.p.Undercut)
		}
		p = s.readZonePrice(o, st, p, e.cEff, e.R, inv > 0, shared)
		if s.p.PriceAtCost {
			p = e.cEff * 1.02
		}
		forecast := 0.0
		if e.R > 0 {
			forecast = maxDemand * math.Max(0, 1-p/e.R)
		}
		price := setPriceRule(avail, t, T, s.p.EndgameTicks, e, p, maxDemand, forecast)
		if shared {
			s.rep["shared_store_ticks"]++
		}
		acts = append(acts, s.setPrice(st.ID, price)...)

		// ---- supply (spice.go:645-709)
		if t >= T-2 {
			continue
		}
		invEnd := math.Max(0, float64(inv+del1)-forecast)
		target := forecast + (taperBuffer(s.p.TargetBuffer, T, t, e.D)*forecast-invEnd)/s.p.TargetSmoothing
		target = math.Max(0, math.Min(target, float64(st.Shelf)-invEnd))
		need := int(math.Round(target)) - del2
		if need < int(math.Max(3, s.p.MinOrderFrac*forecast)) {
			continue
		}
		dur := endgameDur(e.D, T, t)
		if dur < 3 {
			continue
		}
		for need > 0 {
			qty := min(need, s.p.ChunkQty)
			sp := cheapestFree(sups, ordered, qty)
			full := sp == nil
			chunkDur := dur
			if full {
				if s.p.QueueOverbid <= 0 {
					break
				}
				sp = cheapest(sups)
				qty = min(qty, sp.Capacity)
				qd, ok := queueChunk(true, queuedAt[sp.ID], dur)
				if !ok {
					break
				}
				chunkDur = qd
			} else {
				qty = min(qty, sp.Capacity-sp.Used-ordered[sp.ID])
			}
			offer := offerPrice(sp.Price, full, queuedAt[sp.ID], s.p)
			d := chunkDur
			budget := cash * s.p.CashForStock
			if cost := float64(offer) * float64(qty) * float64(d); cost > budget {
				d = int(budget / (float64(offer) * float64(qty)))
				if d < 3 {
					qty = int(budget / (float64(offer) * 3))
					d = 3
				}
			}
			if qty <= 0 || d < 3 {
				break
			}
			nSign++
			tag := fmt.Sprintf("g%d-%d", t, nSign)
			acts = append(acts, core.Action{Kind: core.Sign, Supplier: sp.ID, Store: st.ID, Qty: qty, Price: offer, Dur: d, Tag: tag})
			s.rep["contracts_signed"]++
			if full {
				s.rep["queue_jumps"]++
			}
			ordered[sp.ID] += qty
			if full {
				queuedAt[sp.ID] = true
			}
			s.pending = append(s.pending, sub{store: st.ID, qty: qty, dur: d, tick: t, tag: tag})
			cash -= float64(offer) * float64(qty) * float64(d)
			need -= qty
		}
	}
	return acts
}

// setPriceRule: what the store is priced at once p (the undercut / multiplier price) is known (spice.go:628-642).
func setPriceRule(avail int, t, T, endgameTicks int64, e econ, p, maxDemand, forecast float64) int64 {
	var price int64
	switch {
	case avail == 0:
		price = 1_000_000 // nothing to sell: zero willing demand, no stockout penalty
	case t >= T-endgameTicks:
		pEnd := math.Max((e.R+e.cMin)/2, e.R*(1-float64(avail)/math.Max(1, maxDemand)))
		price = int64(math.Ceil(pEnd))
	case float64(avail) < forecast:
		price = int64(math.Ceil(e.R * (1 - float64(avail)/math.Max(1, maxDemand)))) // rationing
	default:
		price = int64(math.Round(p))
	}
	if price < 1 {
		price = 1
	}
	return price
}

// prunePending keeps the submissions without an answer yet, at most 2 ticks old (unseen, spice.go:860-881): an
// accepted contract is in Obs.Contracts once its result is back.
func (s *Strategy) prunePending(now int64) {
	out := s.pending[:0]
	for _, p := range s.pending {
		if now-p.tick > 2 || p.answered {
			continue
		}
		out = append(out, p)
	}
	s.pending = out
}

func (s *Strategy) setPrice(store, price int64) []core.Action {
	if last, ok := s.lastPrice[store]; ok && last == price {
		return nil
	}
	s.lastPrice[store] = price
	return []core.Action{{Kind: core.SetPrice, Store: store, Price: price}}
}

// customers: this store's customers per tick from the zone ratings, and whether a zone it serves has another owned
// store (spice.go:734-769).
func (s *Strategy) customers(o *core.Obs, storeID int64) (float64, bool) {
	byID := map[int64]*core.Store{}
	for i := range o.Stores {
		byID[o.Stores[i].ID] = &o.Stores[i]
	}
	cust, shared := 0.0, false
	for _, z := range o.Zones {
		var mine, sum float64
		owners := 0
		for _, id := range z.Stores {
			st := byID[id]
			if st == nil || st.Owner == "" {
				continue
			}
			owners++
			sum += st.Rating
			if id == storeID {
				mine = st.Rating
			}
		}
		if mine == 0 || sum == 0 {
			continue
		}
		if owners > 1 {
			shared = true
		}
		cust += float64(z.Population) * mine / sum
	}
	if cust == 0 { // zone-stats not received yet: half of each zone's population
		if st := byID[storeID]; st != nil {
			for _, zid := range st.Zones {
				for _, z := range o.Zones {
					if z.ID == zid {
						cust += float64(z.Population) / 2
					}
				}
			}
		}
	}
	return cust, shared
}

// priceMult is the zone price reader (spice.go:887-903): in stock in a shared zone, a falling rating steps the
// price down by PriceStep, a rising one steps it up, an unchanged one drifts back up by PriceStep/2; never above 1.
func priceMult(m, prevRating, rating float64, inStock, shared bool, p Params) float64 {
	if !shared {
		return 1
	}
	if !inStock {
		return m
	}
	if rating == prevRating {
		return math.Min(1, m*(1+p.PriceStep/2))
	}
	if rating < prevRating {
		m *= 1 - p.PriceStep
	} else {
		m *= 1 + p.PriceStep
	}
	return math.Max(p.MinPriceMult, math.Min(1, m))
}

// readZonePrice is spice.go:907-930: real rival prices when the game shows them, else the rating reader.
func (s *Strategy) readZonePrice(o *core.Obs, st core.MyStore, baseP, cEff, maxValid float64, inStock, shared bool) float64 {
	if shared && s.visible {
		if avg, ok := rivalZoneAvgPrice(o, st.ID, maxValid); ok {
			s.prevRating[st.ID] = st.Rating
			target := avg * (1 - s.p.Undercut)
			if target < baseP {
				return math.Max(target, cEff*(1+s.p.MinMargin))
			}
			return baseP
		}
	}
	if prev, ok := s.prevRating[st.ID]; ok {
		m, seen := s.mult[st.ID]
		if !seen {
			m = 1
		}
		nm := priceMult(m, prev, st.Rating, inStock, shared, s.p)
		switch {
		case nm < m:
			s.rep["price_cuts"]++
		case nm > m:
			s.rep["price_raises"]++
		}
		s.mult[st.ID] = nm
		if nm < 1 && (s.rep["mult_min"] == 0 || nm < s.rep["mult_min"]) {
			s.rep["mult_min"] = nm
		}
	}
	s.prevRating[st.ID] = st.Rating
	if m, ok := s.mult[st.ID]; ok {
		return math.Max(baseP*m, cEff*(1+s.p.MinMargin))
	}
	return baseP
}

// rivalPricesVisible: does the game show any rival's price (hasRivalPricing, spice.go:933-943).
func rivalPricesVisible(o *core.Obs) bool {
	for _, st := range o.Stores {
		if st.Owner != "" && st.Owner != o.Me && st.PublicPrice >= 0 {
			return true
		}
	}
	return false
}

// rivalZoneAvgPrice: mean valid rival price over the zones this store serves (spice.go:947-988).
func rivalZoneAvgPrice(o *core.Obs, storeID int64, maxValid float64) (float64, bool) {
	rivals := map[int64]bool{}
	owner := map[int64]string{}
	for _, st := range o.Stores {
		owner[st.ID] = st.Owner
	}
	for _, z := range o.Zones {
		in := false
		for _, id := range z.Stores {
			if id == storeID {
				in = true
				break
			}
		}
		if !in {
			continue
		}
		for _, id := range z.Stores {
			if ow := owner[id]; ow != "" && ow != o.Me && id != storeID {
				rivals[id] = true
			}
		}
	}
	if len(rivals) == 0 {
		return 0, false
	}
	sum, n := 0.0, 0
	for _, st := range o.Stores {
		if !rivals[st.ID] || st.PublicPrice <= 0 {
			continue
		}
		if maxValid <= 0 || float64(st.PublicPrice) < maxValid {
			sum += float64(st.PublicPrice)
			n++
		}
	}
	if n == 0 {
		return 0, false
	}
	return sum / float64(n), true
}

// adoptDemand is spice.go:1034-1039.
func adoptDemand(prior, cur, est float64, p Params) float64 {
	if !p.LearnDemand || est < prior/2 || est > prior*2 {
		return cur
	}
	return cur + p.LearnRate*(est-cur)
}

// cheapestFree: the cheapest supplier with room for the whole chunk (spice.go:789-799).
func cheapestFree(sups []core.Supplier, ordered map[int64]int, want int) *core.Supplier {
	sorted := append([]core.Supplier(nil), sups...)
	sort.SliceStable(sorted, func(i, j int) bool { return sorted[i].Price < sorted[j].Price })
	for i := range sorted {
		if sorted[i].Capacity-sorted[i].Used-ordered[sorted[i].ID] >= want {
			return &sorted[i]
		}
	}
	return nil
}

func cheapest(sups []core.Supplier) *core.Supplier {
	best := sups[0]
	for _, sp := range sups {
		if sp.Price < best.Price {
			best = sp
		}
	}
	return &best
}

// offerPrice: list price, or QueueOverbid over it when the supplier is full or our last order there queued
// (spice.go:821-826).
func offerPrice(list int64, supplierFull, queuedBefore bool, p Params) int64 {
	if (!supplierFull && !queuedBefore) || p.QueueOverbid <= 0 {
		return list
	}
	return int64(math.Ceil(float64(list) * (1 + p.QueueOverbid)))
}

// queueChunk: with every supplier full, one short (<= 3 ticks) queued contract per supplier (spice.go:1043-1051).
func queueChunk(full, queuedAlready bool, dur int) (int, bool) {
	if !full {
		return dur, true
	}
	if queuedAlready {
		return 0, false
	}
	return min(dur, 3), true
}

// endgameDur: near the end, end at T+1 so the contract still delivers on tick T (spice.go:1067-1072).
func endgameDur(D int, T, t int64) int {
	if rem := int(T - t + 1); D > rem {
		return rem
	}
	return D
}

// taperBuffer shrinks the stock buffer linearly to 0 over the last D ticks (spice.go:1076-1081).
func taperBuffer(buf float64, T, t int64, D int) float64 {
	if D <= 0 {
		return buf
	}
	return buf * math.Max(0, math.Min(1, float64(T-t-2)/float64(D)))
}
