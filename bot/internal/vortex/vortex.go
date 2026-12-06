// Package vortex is a next-generation autonomous strategy built on:
//  1. 2-Slot Portfolio Backward-DP Auction with Tiered Scarcity Clearing-Price Modeling,
//  2. Exact 1D Bellman Rating DP Pricing with Active Cap-Edge Probing & Dead-Rival Detection,
//  3. Surgical Supply with Low-Cash Bootstrap, Fixed Tight-Drill Micro-Tranches, and Soft-Endgame T+1 Cutoff.
package vortex

import (
	"encoding/json"
	"math/rand"

	"hackitall/bot/internal/core"
)

func init() {
	core.Register("vortex", func(params json.RawMessage, seed int64) (core.Strategy, error) {
		return New(params, seed)
	})
}

// Vortex plays one game for one house.
type Vortex struct {
	p   Params
	rng *rand.Rand
	m   *model
	rep map[string]float64

	// Auction state
	bids        map[int64]*bidState
	nextBidMs   int64
	rttMs       float64
	snipeMisses int
	snipeHist   []bool
	net         netStats
	am          *auctionMem
	dpc         map[uint64][2][]float64 // card #172 DPCache: solveRoundDP tables by input hash, this many closed rounds
	dpcClosed   int

	// Pricing state
	assume     map[int64]int64
	pendPrice  map[int64]int64
	accPrice   map[int64]int64
	priceFails map[int64]int

	// Supply state
	probe         probeState
	sent          []core.Action
	seq           int
	cancelSent    map[int64]bool
	cancelTries   map[int64]int
	cancelPenalty map[int64]float64
	avoid         map[int64]int64
	supplyDone    bool
	supplyRuns    int
	redo          bool
	sx            supplyX

	decTick   int64
	spendSeen bool
}

func New(params json.RawMessage, seed int64) (*Vortex, error) {
	p, err := ParseParams(params)
	if err != nil {
		return nil, err
	}
	v := &Vortex{
		p:             p,
		rng:           rand.New(rand.NewSource(seed)),
		rep:           map[string]float64{},
		bids:          map[int64]*bidState{},
		assume:        map[int64]int64{},
		pendPrice:     map[int64]int64{},
		accPrice:      map[int64]int64{},
		priceFails:    map[int64]int{},
		cancelSent:    map[int64]bool{},
		cancelTries:   map[int64]int{},
		cancelPenalty: map[int64]float64{},
		avoid:         map[int64]int64{},
		decTick:       -1,
	}
	v.m = newModel(&v.p)
	return v, nil
}

func (v *Vortex) Name() string { return "vortex" }

func (v *Vortex) Act(o *core.Obs) (acts []core.Action, wake int64) {
	defer func() {
		if r := recover(); r != nil {
			v.rep["panics"]++
			acts, wake = nil, 0
		}
	}()
	if o == nil {
		return nil, 0
	}
	ix := newIndex(o)
	v.results(o)
	switch o.Phase {
	case core.Auction:
		acts = v.shieldOwned(ix)
		bids, w := v.auction(o, ix)
		acts, wake = append(acts, bids...), w
	case core.Playing:
		acts = v.playing(o, ix)
	}
	v.account(o, ix)
	return acts, wake
}

func (v *Vortex) playing(o *core.Obs, ix *index) []core.Action {
	if len(ix.owned) == 0 {
		return nil
	}
	if o.Tick != v.decTick {
		v.observeTick(o, ix)
		v.decTick = o.Tick
		v.sent, v.supplyRuns, v.supplyDone, v.redo = nil, 0, false, false
		for id := range v.priceFails {
			delete(v.priceFails, id)
		}
		if !v.spendSeen && o.Set.StartingBalance > 0 {
			v.spendSeen = true
			if v.rep["auction_spend"] == 0 && o.Tick == 0 && len(o.Contracts) == 0 {
				v.rep["auction_spend"] = float64(o.Set.StartingBalance - o.Balance)
			}
		}
	}
	plans := v.plans(o, ix)
	var acts []core.Action
	if !v.supplyDone || v.redo {
		acts = append(acts, v.supply(o, ix, plans)...)
	} else if pp := v.penProbeCancel(o); len(pp) > 0 {
		v.noteSent(o, pp)
		acts = append(acts, pp...)
	}
	acts = append(acts, v.pricing(o, ix, plans)...)
	v.remember(o, ix, plans)
	return acts
}

func (v *Vortex) observeTick(o *core.Obs, ix *index) {
	consecutive := v.decTick >= 0 && o.Tick == v.decTick+1
	v.m.observePublic(ix)
	from := v.shieldFrom(ix)
	for _, id := range ix.owned {
		t := v.m.track(id)
		my := ix.mine[id]
		if !consecutive || my == nil {
			t.havePrev = false
			continue
		}
		if t.havePrev && t.priceNext >= from {
			v.rep["shield_ticks"]++
		}
		delivered := t.dueNext
		had, price, pred, avail := t.havePrev, t.priceNext, t.predNext, t.prevStock+t.dueNext
		cust := 0
		for _, c := range t.custNext {
			cust += c.cust
		}
		sold, destroyed, out := v.m.observe(ix, id, my.Stock, my.Shelf, my.Rating, from)
		if had && price >= 0 && price < from && !out && avail > 0 && my.Stock > 0 {
			t.recordSales(sold, pred, cust)
		}
		if t.havePrev {
			v.rep["units_sold"] += float64(sold)
			v.rep["units_destroyed"] += float64(destroyed)
			v.rep["units_delivered"] += float64(delivered - destroyed)
			if out {
				v.rep["stockout_ticks"]++
			}
		}
	}
	for i := range o.Contracts {
		if o.Contracts[i].Status == core.Queued && o.Tick > o.Contracts[i].EndTick-int64(o.Contracts[i].Duration) {
			v.rep["queued_ticks"]++
		}
	}
}

func (v *Vortex) remember(o *core.Obs, ix *index, plans map[int64]*plan) {
	for _, id := range ix.owned {
		t, pl := v.m.track(id), plans[id]
		if pl == nil || !pl.known {
			t.havePrev = false
			continue
		}
		t.havePrev = true
		t.prevStock, t.prevRating = pl.stock, pl.rating
		t.predNext = float64(pl.sales)
		t.dueNext = v.dueNext(o, id)
		t.priceNext = v.currentPrice(ix, id)
		t.custNext = append(t.custNext[:0], pl.per...)
		t.rivalsNext = pl.rivals
	}
}

func (v *Vortex) results(o *core.Obs) {
	for _, r := range o.Results {
		if r.Limit > 0 {
			v.m.learnedMaxDur = r.Limit
		}
		a := r.Action
		if a.Kind == core.Sign || a.Kind == core.Cancel {
			v.supplyResult(r)
			v.penProbeResult(o, r)
		}
		switch a.Kind {
		case core.Bid:
			v.bidResult(o, r)
		case core.SetPrice:
			if p, ok := v.pendPrice[a.Store]; ok && p == a.Price {
				delete(v.pendPrice, a.Store)
			}
			if r.OK {
				v.accPrice[a.Store] = a.Price
			} else {
				v.priceFails[a.Store]++
				v.rep["price_refused"]++
			}
		case core.Sign:
			if a.Tag == probeTag {
				v.probe.pending = false
				continue
			}
			if r.OK {
				v.rep["contracts_signed"]++
				continue
			}
			v.rep["sign_refused"]++
			for i := range v.sent {
				if v.sent[i].Tag == a.Tag {
					v.sent = append(v.sent[:i], v.sent[i+1:]...)
					break
				}
			}
			if r.Code == "DURATION_LIMIT" || r.Limit > 0 {
				v.redo = true
			}
		case core.Cancel:
			if r.OK {
				v.rep["cancels"]++
			} else {
				delete(v.cancelSent, a.Contract)
			}
			delete(v.cancelPenalty, a.Contract)
		}
	}
}

func (v *Vortex) account(o *core.Obs, ix *index) {
	v.rep["stores"] = float64(len(ix.owned))
	var spend int64
	for _, r := range o.Closed {
		if r.Winner == o.Me && o.Me != "" {
			spend += r.PricePaid
		}
	}
	if spend > 0 {
		v.rep["auction_spend"] = float64(spend)
	}
}

func (v *Vortex) Report() map[string]float64 {
	out := make(map[string]float64, len(v.rep))
	for k, val := range v.rep {
		out[k] = val
	}
	return out
}
