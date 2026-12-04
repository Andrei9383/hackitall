package vanillaopusv3

import (
	"math"
	"sort"

	"hackitall/bot/internal/core"
)

// closedPrice: a price nobody pays. Willing demand is then 0, which the rating does not punish
// ("a store with no willing demand that tick gets zero"); and a store that sold nothing gets no price signal.
const closedPrice = 1_000_000

// zoneShare is one zone as seen from one of our stores, with the ratings fixed for the coming shopping.
type zoneShare struct {
	pop         int
	cust        int     // customers this store gets: round(pop * r / sum)
	sum         float64 // ratings of the zone's owned stores
	others      float64 // ratings of the stores other houses own in the zone
	share       float64 // our houses' share of the zone's customers (all our stores in it)
	competitive bool    // at least two owned stores: the price signal applies
	rivalPrice  float64 // visible average price of rival stores in the zone (0 = unknown)
}

// storeModel is the demand side of one of our stores for the coming tick.
type storeModel struct {
	id     int64
	rating float64
	stock  int
	shelf  int
	avail  int // stock available for shopping at the coming tick: stock + deliveries, capped by the shelf
	raw    int // stock + deliveries, before the shelf cap
	zones  []zoneShare
	cal    float64
	// stalled: closing the store cannot raise its fulfillment later (little more stock is on the way),
	// so the rating term must not keep it closed: v2 could sit closed on its stock until the end.
	stalled bool
}

// market holds what every decision of a tick shares.
type market struct {
	R       float64 // reservation price
	minP    int64   // cheapest listed price: the score value of a unit on the shelf
	cost    float64 // what the next unit costs us (cheapest listed + premium)
	tick    int64
	ticks   int // game length
	stores  map[int64]*storeModel
	ids     []int64 // our stores, sorted
	horizon float64 // ticks a rating change keeps paying, already scaled by RatingHorizon
}

func (b *Bot) newMarket(o *core.Obs) *market {
	_, minP := supplierPrices(o)
	m := &market{
		R:      b.reservation(o),
		minP:   minP,
		cost:   (float64(minP) + float64(b.p.SupplyPremium)) * b.costFactor(o),
		tick:   o.Tick,
		ticks:  b.playingTicks(o),
		stores: map[int64]*storeModel{},
	}
	left := float64(int64(m.ticks) - o.Tick - 1)
	if left < 0 {
		left = 0
	}
	m.horizon = left * b.p.RatingHorizon

	stores := storeMap(o)
	zones := zoneMap(o)
	mine := map[int64]core.MyStore{}
	for _, ms := range o.Mine {
		mine[ms.ID] = ms
	}
	rating := func(sid int64) float64 {
		if ms, ok := mine[sid]; ok && ms.Rating > 0 {
			return ms.Rating
		}
		if s, ok := stores[sid]; ok && s.Rating > 0 {
			return s.Rating
		}
		return core.DefInitialRating
	}
	// deliveries at the coming tick: contracts ACTIVE now that have not reached their end tick
	del := map[int64]int{}
	for _, c := range o.Contracts {
		if c.Status == core.Active && c.EndTick >= o.Tick+1 {
			del[c.StoreID] += c.Qty
		}
	}
	for _, ms := range o.Mine {
		st := stores[ms.ID]
		sm := &storeModel{id: ms.ID, rating: rating(ms.ID), stock: ms.Stock, shelf: ms.Shelf, cal: 1}
		if sm.shelf <= 0 {
			sm.shelf = st.Shelf
		}
		if c, ok := b.cal[ms.ID]; ok {
			sm.cal = c
		}
		sm.avail = ms.Stock + del[ms.ID]
		sm.raw = sm.avail
		if sm.shelf > 0 && sm.avail > sm.shelf {
			sm.avail = sm.shelf
		}
		for _, zid := range st.Zones {
			z, ok := zones[zid]
			if !ok {
				continue
			}
			zs := zoneShare{pop: z.Population}
			owned := 0
			ours := 0.0
			var rivalSum, rivalN float64
			for _, sid := range z.Stores {
				s2, ok := stores[sid]
				if !ok || (s2.Owner == "" && !(sid == ms.ID)) {
					continue
				}
				r := rating(sid)
				owned++
				zs.sum += r
				if s2.Owner == o.Me || sid == ms.ID || isMine(o, sid) {
					ours += r
				} else {
					zs.others += r
					if s2.PublicPrice > 0 {
						rivalSum += float64(s2.PublicPrice)
						rivalN++
					}
				}
			}
			if zs.sum < sm.rating {
				zs.sum = sm.rating
			}
			zs.cust = core.Customers(z.Population, sm.rating, zs.sum)
			zs.share = ours / zs.sum
			zs.competitive = owned >= 2
			if rivalN > 0 {
				zs.rivalPrice = rivalSum / rivalN
			}
			sm.zones = append(sm.zones, zs)
		}
		m.stores[ms.ID] = sm
		m.ids = append(m.ids, ms.ID)
	}
	sort.Slice(m.ids, func(i, j int) bool { return m.ids[i] < m.ids[j] })
	return m
}

// costFactor: a contract of D ticks pays D deliveries' worth for D-1 deliveries (it activates the tick after
// signing); with the tail cancel it pays D - 2(1-penalty) for D-2. The unit cost the price search uses is
// the listed price times this.
func (b *Bot) costFactor(o *core.Obs) float64 {
	if !b.p.EffectiveCost {
		return 1
	}
	d := float64(b.durCap(o))
	if d <= 0 {
		d = float64(b.playingTicks(o)) * core.DefMaxDurFraction
	}
	if d < 2 {
		return 2
	}
	f := d / (d - 1)
	if b.p.TailCancel && d >= 3 {
		keep := 2 * float64(100-b.penaltyPct()) / 100
		if g := (d - keep) / (d - 2); g < f {
			f = g
		}
	}
	return f
}

func isMine(o *core.Obs, sid int64) bool {
	for _, ms := range o.Mine {
		if ms.ID == sid {
			return true
		}
	}
	return false
}

// willing demand of each zone at price p (calibrated), and the total.
func (b *Bot) willing(m *market, sm *storeModel, p int64, perZone []float64) float64 {
	tot := 0.0
	for i, z := range sm.zones {
		pool := core.JavaRound(float64(z.cust) * b.p.DemandPerCustomer)
		w := 0.0
		if m.R > 0 {
			w = float64(pool) * math.Max(0, 1-float64(p)/m.R) * sm.cal
		}
		if perZone != nil {
			perZone[i] = w
		}
		tot += w
	}
	return tot
}

// ratingValue: profit of one more rating point per tick, summed over the horizon. Only rivals' customers can
// be won, so zones without rival stores contribute nothing.
func (b *Bot) ratingValue(m *market, sm *storeModel, pRef float64) float64 {
	if m.horizon <= 0 || m.R <= 0 {
		return 0
	}
	margin := (pRef - m.cost) * math.Max(0, 1-pRef/m.R) * b.p.DemandPerCustomer * sm.cal
	if margin <= 0 {
		return 0
	}
	v := 0.0
	for _, z := range sm.zones {
		if z.others <= 0 || z.sum <= 0 {
			continue
		}
		v += float64(z.pop) * z.others / (z.sum * z.sum) * margin
	}
	return v * m.horizon
}

// fulfillDelta is the rating change from serving `sold` of `will` units.
func (b *Bot) fulfillDelta(will, sold float64) float64 {
	if will <= 0 {
		return 0
	}
	f := sold / will
	if f > 1 {
		f = 1
	}
	if f >= b.p.FulfillTarget {
		return (f - b.p.FulfillTarget) * b.p.FulfillReward
	}
	return -(b.p.FulfillTarget - f) * b.p.StockoutPenalty
}

// choosePrice searches the integer price that maximizes this tick's profit plus the value of the rating
// change it causes. avail = units we can sell (math.MaxInt32 for "ample"); unit = what a unit costs us
// (replacement cost, or its score value at the end of the game).
func (b *Bot) choosePrice(m *market, sm *storeModel, avail int, unit float64) (int64, float64) {
	pRef := (m.R + m.cost) / 2
	V := b.ratingValue(m, sm, pRef)
	if sm.stalled {
		V = 0
	}
	gainMult := 1.0
	if b.p.MaxRating > 0 {
		gainMult = math.Max(0, math.Min(1, (b.p.MaxRating-sm.rating)/0.25))
	}
	perZone := make([]float64, len(sm.zones))
	bestP, bestObj, bestW := int64(closedPrice), 0.0, 0.0
	lo := int64(math.Floor(unit))
	if lo < 1 {
		lo = 1
	}
	hi := int64(math.Ceil(m.R))
	for p := lo; p <= hi; p++ {
		w := b.willing(m, sm, p, perZone)
		if w <= 0 {
			continue
		}
		sold := math.Min(w, float64(avail))
		obj := sold * (float64(p) - unit)
		if V > 0 {
			d := b.fulfillDelta(w, sold)
			// price signal, per zone with at least two sellers, weighted by our sales there
			if sold > 0 {
				ps := 0.0
				for i, z := range sm.zones {
					if !z.competitive || w <= 0 {
						continue
					}
					ref := z.rivalPrice
					if ref <= 0 {
						ref = pRef
					}
					// zone average = our share at p, rivals' share at ref
					avg := z.share*float64(p) + (1-z.share)*ref
					if avg <= 0 {
						continue
					}
					ps += perZone[i] / w * b.p.RatingDeltaScale * (avg - float64(p)) / avg
				}
				d += ps
			}
			if d > 0 {
				d *= gainMult
			}
			obj += V * d
		}
		if obj > bestObj {
			bestP, bestObj, bestW = p, obj, w
		}
	}
	return bestP, bestW
}

// observe calibrates demand: when a store did not run out, it sold exactly its willing demand.
func (b *Bot) observe(o *core.Obs, m *market) {
	for _, sid := range m.ids {
		sm := m.stores[sid]
		avail, ok := b.expAvail[sid]
		pred := b.expWill[sid]
		if !ok || o.Tick < 1 {
			continue
		}
		sold := avail - sm.stock
		if sold < 0 {
			sold = 0
		}
		if sm.stock == 0 && pred > 0 && sold < int(pred) {
			b.stockoutTicks++
		}
		if sold == 0 && sm.stock > 0 && pred >= 5 && b.p.LearnK {
			// Customers came, stock was there, nobody bought: our price was at or above the reservation price.
			for _, ms := range o.Mine {
				if ms.ID != sid || ms.Price <= 0 || ms.Price >= closedPrice {
					continue
				}
				avg, _ := supplierPrices(o)
				if avg <= 0 {
					continue
				}
				// Two such ticks are needed (a delivery we did not expect could fake one); the bound is the
				// higher of their prices.
				k := float64(ms.Price) / avg
				if b.kSeen == 0 {
					b.kSeen = k
					continue
				}
				k = math.Max(k, b.kSeen)
				b.kSeen = math.Min(k, b.kSeen)
				if b.kCap == 0 || k < b.kCap {
					b.kCap = k
					m.R = b.reservation(o)
				}
			}
			continue // no calibration from a price outside the demand curve
		}
		if sm.stock > 0 && pred >= 5 {
			ratio := float64(sold) / pred
			ratio = math.Max(0.3, math.Min(3, ratio))
			if c, ok := b.cal[sid]; ok {
				b.cal[sid] = 0.7*c + 0.3*ratio
			} else {
				b.cal[sid] = ratio
			}
			sm.cal = b.cal[sid]
		}
	}
}

// pricing sets each store's price for the coming tick and records what we expect to sell.
// signed: the contracts signed this tick. A store whose stock will not grow much is never kept closed.
func (b *Bot) pricing(o *core.Obs, m *market, signed []core.Action) []core.Action {
	var acts []core.Action
	last := o.Tick+1 >= int64(m.ticks)
	later := map[int64]int{} // units due after the coming tick
	for _, c := range o.Contracts {
		switch {
		case b.cancelled[c.ID]:
		case c.Status == core.Active && c.EndTick > o.Tick+1:
			later[c.StoreID] += c.Qty * int(c.EndTick-o.Tick-1)
		case c.Status == core.Queued && o.Tick < c.EndTick:
			later[c.StoreID] += c.Qty * (c.Duration - 1)
		}
	}
	for _, a := range signed {
		if a.Kind == core.Sign && a.Dur > 1 && a.Dur < probeHugeDur {
			later[a.Store] += a.Qty * (a.Dur - 1)
		}
	}
	for _, sid := range m.ids {
		sm := m.stores[sid]
		unit := m.cost
		if last {
			unit = float64(m.minP) // unsold units are only worth the cheapest listed price in the score
		}
		p, w := int64(closedPrice), 0.0
		if sm.avail > 0 {
			p, w = b.choosePrice(m, sm, sm.avail, unit)
			if p == closedPrice && b.p.StallOpen && 2*later[sid] < sm.avail {
				sm.stalled = true
				p, w = b.choosePrice(m, sm, sm.avail, unit)
				b.stallOpens++
			}
		}
		// record the prediction without calibration, to calibrate against
		b.expAvail[sid] = sm.avail
		if sm.cal > 0 {
			b.expWill[sid] = w / sm.cal
		} else {
			b.expWill[sid] = 0
		}
		cur := int64(-1)
		for _, s := range o.Mine {
			if s.ID == sid {
				cur = s.Price
			}
		}
		if cur == p {
			b.pricesSet[sid] = p
			continue
		}
		acts = append(acts, core.Action{Kind: core.SetPrice, Store: sid, Price: p, Tag: "price"})
		b.pricesSet[sid] = p
		b.prices++
	}
	return acts
}
