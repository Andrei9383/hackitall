package spice

import (
	"math"

	"hackitall/bot/internal/core"
)

// Pricing policy (team/strategy.md 4.3): this tick's profit plus the value of the rating change it causes.

// plan is what we expect of one of our stores at the next shopping, before stock limits.
type plan struct {
	per    []zc    // customers per zone
	pool   int     // their demand at price 0
	rivals int     // other owned stores in our zones
	rating float64 // our rating
	dCdr   float64 // customers gained per rating point
	avg    float64 // zone average price we assume
	model  float64 // the price the formula gives
	price  int64   // the same, as the integer we would send
	sales  int     // willing demand at that price
	stock  int     // on the shelf now
	shelf  int
	known  bool // private store state is available (stock is real)
}

// shieldPrice is at or above the reservation price with room for a wrong k: nobody is willing, so an empty
// shelf costs no rating (rule R6).
func (s *Spice) shieldPrice(ix *index) int64 {
	r := s.m.reservation(ix)
	if r <= 0 {
		return 1_000_000
	}
	p := int64(math.Ceil(s.p.ShieldFactor*r)) + s.p.ShieldMargin
	if p > 1_000_000 {
		p = 1_000_000
	}
	return p
}

// shieldFrom is the lowest price at which nobody buys.
func (s *Spice) shieldFrom(ix *index) int64 {
	r := s.m.reservation(ix)
	if r <= 0 {
		return 1_000_000
	}
	return int64(math.Ceil(r))
}

// plans builds the plan of every store we own.
func (s *Spice) plans(o *core.Obs, ix *index) map[int64]*plan {
	out := map[int64]*plan{}
	for _, id := range ix.owned {
		pl := &plan{rating: core.DefInitialRating}
		st := ix.store[id]
		if st != nil {
			pl.rating, pl.shelf = st.Rating, st.Shelf
		}
		if my := ix.mine[id]; my != nil {
			pl.known, pl.stock, pl.rating = true, my.Stock, my.Rating
			if my.Shelf > 0 {
				pl.shelf = my.Shelf
			}
		}
		if pl.rating <= 0 {
			pl.rating = core.DefInitialRating
		}
		if st != nil && len(st.Zones) > 0 {
			pl.per, _, pl.dCdr, pl.rivals = s.m.customers(ix, st, pl.rating)
		} else {
			// Zones not known: an average store, no reputation math.
			pl.per = []zc{{-1, int(math.Round(s.m.neutralCustomers(ix)))}}
		}
		pl.pool = s.m.pool(pl.per)
		s.modelPrice(o, ix, s.m.track(id), pl)
		out[id] = pl
	}
	return out
}

// modelPrice fills the plan's price: p = (R + c)/2 - W x scale x R / (2 x pool x zone average).
func (s *Spice) modelPrice(o *core.Obs, ix *index, t *track, pl *plan) {
	r, c := s.m.reservation(ix), s.m.unitCost(ix)
	if r <= 0 {
		pl.model, pl.price = 0, s.shieldPrice(ix)
		return
	}
	pStar := (r + c) / 2
	pl.avg = t.avg
	if pl.avg <= 0 {
		pl.avg = s.p.PriorAvgFrac * r
	}
	p := pStar
	if pl.rivals > 0 && !t.noComp && pl.pool > 0 {
		// W = value of one rating point: profit per customer x customers gained per point x ticks it lasts.
		h := s.m.ticksLeft(o) - 1
		if h > s.p.RepHorizonCap {
			h = s.p.RepHorizonCap
		}
		if h < 0 {
			h = 0
		}
		w := s.m.profitPerCustomer(ix, pStar) * pl.dCdr * float64(h)
		p = pStar - s.p.RepWeight*w*core.DefRatingDeltaScale*r/(2*float64(pl.pool)*pl.avg)
		// Guards: not below cost plus a margin, not deeper than MaxUndercut under the zone average.
		floor := math.Max(c*(1+s.p.MinMargin), pl.avg*(1-s.p.MaxUndercut))
		if p < floor {
			p = floor
		}
		// At the rating cap a lower price buys nothing: take the highest price that still holds the rating
		// (the fulfillment bonus pays for a price a little above the zone average).
		if pl.rating >= core.DefMaxRating-1e-9 {
			hold := pl.avg * (1 + (1-core.DefFulfillmentTarget)*core.DefFulfillReward/core.DefRatingDeltaScale)
			p = math.Max(p, hold)
		}
		if p > pStar {
			p = pStar
		}
	}
	pl.model = p
	pl.price = clampPrice(int64(math.Round(p)), r)
	pl.sales = s.m.willing(ix, pl.per, pl.price)
}

// clampPrice keeps a selling price an integer in [1, below the reservation price].
func clampPrice(p int64, reservation float64) int64 {
	if top := int64(math.Ceil(reservation)) - 1; p > top {
		p = top
	}
	if p < 1 {
		p = 1
	}
	return p
}

// dueNext is what our ACTIVE contracts deliver to a store at the next tick.
func (s *Spice) dueNext(o *core.Obs, store int64) int {
	n := 0
	for i := range o.Contracts {
		c := &o.Contracts[i]
		if c.StoreID == store && c.Status == core.Active && c.EndTick > o.Tick && !s.cancelSent[c.ID] {
			n += c.Qty
		}
	}
	return n
}

// finalPrice is the price for the next shopping given what will be on the shelf.
func (s *Spice) finalPrice(o *core.Obs, ix *index, id int64, pl *plan) int64 {
	r := s.m.reservation(ix)
	avail := pl.stock + s.dueNext(o, id)
	if pl.shelf > 0 && avail > pl.shelf {
		avail = pl.shelf
	}
	if avail <= 0 || r <= 0 {
		return s.shieldPrice(ix)
	}
	price := pl.price
	t := s.m.track(id)

	// Two probe prices early, to measure the demand line (only useful while stock is not the limit).
	if !s.m.calibrated && s.p.ProbeTicks > 0 && s.p.ProbeSpread > 0 {
		if t.probeTick == o.Tick && t.probePrice > 0 {
			price = t.probePrice
		} else if t.probes < s.p.ProbeTicks {
			f := 1 - s.p.ProbeSpread
			if t.probes%2 == 1 {
				f = 1 + s.p.ProbeSpread
			}
			if cand := clampPrice(int64(math.Round(pl.model*f)), r); s.m.willing(ix, pl.per, cand) < avail {
				price = cand
				t.probes++
				t.probeTick, t.probePrice = o.Tick, cand
			}
		}
	}

	// Too much stock: if the delivery after this shopping would not fit on the shelf, sell enough to make
	// room. Units sold cheap still pay; units destroyed pay nothing.
	if due := s.dueNext(o, id); pl.shelf > 0 && pl.pool > 0 && due > 0 {
		if must := avail + due - pl.shelf; must > 0 && s.m.willing(ix, pl.per, price) < must {
			room := int64(math.Floor(r * (1 - float64(must)/float64(pl.pool))))
			if room < price {
				price = room
			}
			for price > 1 && s.m.willing(ix, pl.per, price) < must {
				price--
			}
			if price < 1 {
				price = 1
			}
		}
	}

	// Short stock: the lowest price that clears the shelf, but not far above the zone average
	// (a few units sold far above it cost the full price penalty).
	if pl.pool > 0 && s.m.willing(ix, pl.per, price) > avail {
		clear := int64(math.Ceil(r * (1 - float64(avail)/float64(pl.pool))))
		for clear < int64(r) && s.m.willing(ix, pl.per, clear) > avail {
			clear++
		}
		if most := int64(pl.avg * (1 + s.p.ClearMaxOverAvg)); clear > most {
			clear = most
		}
		if clear > price {
			price = clear
		}
	}
	return clampPrice(price, r)
}

// pricing returns the SetPrice actions for this call: only for prices that change.
func (s *Spice) pricing(o *core.Obs, ix *index, plans map[int64]*plan) []core.Action {
	var acts []core.Action
	for _, id := range ix.owned {
		pl := plans[id]
		if pl == nil {
			continue
		}
		if a, ok := s.setPrice(ix, id, s.finalPrice(o, ix, id, pl), "price"); ok {
			acts = append(acts, a)
		}
	}
	return acts
}

// currentPrice is the price in force for a store as far as we know (-1 = none).
func (s *Spice) currentPrice(ix *index, id int64) int64 {
	if p, ok := s.pendPrice[id]; ok {
		return p
	}
	if my := ix.mine[id]; my != nil && my.Price >= 0 {
		return my.Price
	}
	if p, ok := s.accPrice[id]; ok {
		return p
	}
	return -1
}

// setPrice builds a SetPrice unless that price is already in force or on its way.
func (s *Spice) setPrice(ix *index, id, want int64, tag string) (core.Action, bool) {
	if want == s.currentPrice(ix, id) || s.priceFails[id] >= 3 {
		return core.Action{}, false
	}
	s.pendPrice[id] = want
	return core.Action{Kind: core.SetPrice, Store: id, Price: want, Tag: tag}, true
}

// shieldOwned prices every store we own and have never priced at the shield price: a store must never
// reach PLAYING without a price (it would sell for free).
func (s *Spice) shieldOwned(ix *index) []core.Action {
	var acts []core.Action
	for _, id := range ix.owned {
		if s.currentPrice(ix, id) >= 0 {
			continue
		}
		if a, ok := s.setPrice(ix, id, s.shieldPrice(ix), "shield"); ok {
			acts = append(acts, a)
		}
	}
	return acts
}
