// Package spice is our strategy: a world model plus three policies (auction, pricing, supply) that read one
// parameter file. The reasoning is in team/strategy.md; the rules R1-R12 it cites are implemented here in
// their simplest correct form (card #10). It depends only on core.
package spice

import (
	"encoding/json"
	"math/rand"

	"hackitall/bot/internal/core"
)

func init() {
	core.Register("spice", func(params json.RawMessage, seed int64) (core.Strategy, error) {
		return New(params, seed)
	})
}

// Spice plays one game for one house.
type Spice struct {
	p   Params
	rng *rand.Rand // private source for any tie-break or jitter (none in v1)
	m   *model
	rep map[string]float64

	// auction
	bids        map[int64]*bidState
	nextBidMs   int64
	rttMs       float64  // EWMA of bid round-trip time in ms (from o.NowMs)
	snipeMisses int      // late snipe misses (ROUND_EXPIRED): consecutive, or in the last SnipeMissWindow (snipemiss.go)
	snipeHist   []bool   // card #137: the last SnipeMissWindow snipe results, true = ROUND_EXPIRED
	net         netStats // card #65: bid RTT samples and broadcast jitter (auction.go)
	gd          *guard   // auction_guard.go (card #49); nil until first used
	flagLost    int      // card #96: flagged rounds lost (whaleflag.go)
	ld          *ladder  // auction_ladder.go (card #78); nil until first used
	ldScarce    int8     // card #147: 0 = not decided yet, 1 = the ladder plays, 2 = off for this game (LadderMinSph)

	// pricing
	assume     map[int64]int64 // the price each of our stores is expected to charge at the next shopping (this call)
	pendPrice  map[int64]int64 // SetPrice sent, result not seen
	accPrice   map[int64]int64 // last price the server accepted
	priceFails map[int64]int   // refusals since the last tick

	// supply
	probe         probeState
	sent          []core.Action // Signs of the current tick that were not refused
	seq           int
	cancelSent    map[int64]bool
	cancelTries   map[int64]int
	cancelPenalty map[int64]float64
	avoid         map[int64]int64 // supplier -> avoid until this tick
	supplyDone    bool            // supply was decided for the current tick
	supplyRuns    int
	redo          bool    // a refusal taught us something: decide supply again this tick
	sx            supplyX // card #21: penalty calibration, offer escalation, diagnostics (supply.go)

	decTick   int64 // the tick the last PLAYING decision was made for; -1 = none
	spendSeen bool
}

// New builds the strategy from a parameter object (nil or empty = defaults).
func New(params json.RawMessage, seed int64) (*Spice, error) {
	p, err := ParseParams(params)
	if err != nil {
		return nil, err
	}
	s := &Spice{
		p: p, rng: rand.New(rand.NewSource(seed)), rep: map[string]float64{},
		bids: map[int64]*bidState{}, assume: map[int64]int64{}, pendPrice: map[int64]int64{}, accPrice: map[int64]int64{},
		priceFails: map[int64]int{}, cancelSent: map[int64]bool{}, cancelTries: map[int64]int{},
		cancelPenalty: map[int64]float64{}, avoid: map[int64]int64{}, decTick: -1,
	}
	s.m = newModel(&s.p)
	return s, nil
}

func (s *Spice) Name() string { return "spice" }

// Act: see core.Strategy. It never panics: on an internal error it returns no actions (prices and
// contracts already on the server keep working) and counts the error in the report.
func (s *Spice) Act(o *core.Obs) (acts []core.Action, wake int64) {
	defer func() {
		if r := recover(); r != nil {
			s.rep["panics"]++
			acts, wake = nil, 0
		}
	}()
	if o == nil {
		return nil, 0
	}
	ix := newIndex(o)
	s.results(o)
	switch o.Phase {
	case core.Auction:
		acts = s.shieldOwned(ix)
		bids, w := s.auction(o, ix)
		acts, wake = append(acts, bids...), w
	case core.Playing:
		acts = s.playing(o, ix)
	}
	s.account(o, ix)
	return acts, wake
}

// playing: once per tick digest what happened, then decide supply and prices. Later calls in the same tick
// (results, timers) only finish what is still open: the duration probe, a refused contract, a price.
func (s *Spice) playing(o *core.Obs, ix *index) []core.Action {
	if len(ix.owned) == 0 {
		return nil
	}
	if o.Tick != s.decTick {
		s.observeTick(o, ix)
		s.decTick = o.Tick
		s.sent, s.supplyRuns, s.supplyDone, s.redo = nil, 0, false, false
		for id := range s.priceFails {
			delete(s.priceFails, id)
		}
		if !s.spendSeen && o.Set.StartingBalance > 0 {
			s.spendSeen = true
			if s.rep["auction_spend"] == 0 && o.Tick == 0 && len(o.Contracts) == 0 {
				s.rep["auction_spend"] = float64(o.Set.StartingBalance - o.Balance)
			}
		}
	}
	plans := s.plans(o, ix)
	var acts []core.Action
	if !s.supplyDone || s.redo {
		acts = append(acts, s.supply(o, ix, plans)...)
	} else if pp := s.penProbeCancel(o); len(pp) > 0 {
		// Card #56: the tick-0 penalty probe is cancelled the moment the server lists it.
		s.noteSent(o, pp)
		acts = append(acts, pp...)
	}
	acts = append(acts, s.pricing(o, ix, plans)...)
	s.remember(o, ix, plans)
	return acts
}

// observeTick feeds the completed tick to the model and the report.
func (s *Spice) observeTick(o *core.Obs, ix *index) {
	consecutive := s.decTick >= 0 && o.Tick == s.decTick+1
	s.m.observePublic(ix) // rating scales and rivals' prices first: our own stores' observation uses them
	s.m.observeSales(ix)  // card #97 PhantomPriceGuard (no-op when off)
	s.stuckDrills(o)      // card #97 StuckQueueGuard (no-op when off)
	if ps := s.m.pub; ps != nil && ps.dumpTicks > 0 {
		s.rep["rival_dump_ticks"] = float64(ps.dumpTicks)
	}
	if s.m.penScale > 0 {
		s.rep["pen_scale"] = s.m.penScale
	}
	if s.m.rewardScale > 0 {
		s.rep["reward_scale"] = s.m.rewardScale
	}
	from := s.shieldFrom(ix)
	for _, id := range ix.owned {
		t := s.m.track(id)
		my := ix.mine[id]
		if !consecutive || my == nil {
			t.havePrev = false
			continue
		}
		if t.havePrev && t.priceNext >= from {
			s.rep["shield_ticks"]++
		}
		delivered := t.dueNext
		had, price, pred, avail := t.havePrev, t.priceNext, t.predNext, t.prevStock+t.dueNext
		cust := 0
		for _, c := range t.custNext {
			cust += c.cust
		}
		sold, destroyed, out := s.m.observe(ix, id, my.Stock, my.Shelf, my.Rating, from)
		if s.p.DumpShield && had { // card #107 (report only)
			switch {
			case t.dsRun > 0:
				s.rep["dumpshield_ticks"]++
				if t.dsRun == 1 {
					s.rep["dumpshield_runs"]++
				}
				if float64(t.dsRun) > s.rep["dumpshield_max_run"] {
					s.rep["dumpshield_max_run"] = float64(t.dsRun)
				}
				s.rep["dumpshield_destroyed"] += float64(destroyed)
			case t.dsProbe:
				s.rep["dumpshield_probes"]++
			}
		}
		// Card #56: a clean selling tick. Stock left over: the price was not raised to ration a short shelf
		// (sales capped by our own supply would feed back into ever smaller orders).
		if had && price >= 0 && price < from && !out && avail > 0 && my.Stock > 0 {
			t.recordSales(sold, pred, cust)
		}
		if t.havePrev {
			s.rep["units_sold"] += float64(sold)
			s.rep["units_destroyed"] += float64(destroyed)
			s.rep["units_delivered"] += float64(delivered - destroyed)
			if out {
				s.rep["stockout_ticks"]++
				s.rep[s.stockoutCause(o, id)]++
			}
		}
	}
	for i := range o.Contracts {
		if o.Contracts[i].Status == core.Queued && o.Tick > o.Contracts[i].EndTick-int64(o.Contracts[i].Duration) {
			s.rep["queued_ticks"]++
			if o.Contracts[i].EndTick == int64(o.Contracts[i].Duration) {
				s.rep["queued_ticks_t0"]++
			}
		}
	}
}

// remember stores what the next observation needs: stock, rating, incoming units, the price in force and
// the customers of the next shopping.
func (s *Spice) remember(o *core.Obs, ix *index, plans map[int64]*plan) {
	for _, id := range ix.owned {
		t, pl := s.m.track(id), plans[id]
		if pl == nil || !pl.known {
			t.havePrev = false
			continue
		}
		t.havePrev = true
		t.prevStock, t.prevRating = pl.stock, pl.rating
		t.predNext = float64(pl.sales)
		t.dueNext = s.dueNext(o, id)
		t.priceNext = s.currentPrice(ix, id)
		t.custNext = append(t.custNext[:0], pl.per...)
		t.rivalsNext = pl.rivals
		if s.p.DumpShield {
			t.dsNext = t.dsWant // card #107
		}
	}
}

// results digests the outcomes of our earlier actions.
func (s *Spice) results(o *core.Obs) {
	for _, r := range o.Results {
		if r.Limit > 0 {
			s.m.learnedMaxDur = r.Limit
		}
		a := r.Action
		if a.Kind == core.Sign || a.Kind == core.Cancel {
			s.supplyResult(r)
			s.penProbeResult(o, r)
		}
		switch a.Kind {
		case core.Bid:
			s.bidResult(o, r)
		case core.SetPrice:
			if p, ok := s.pendPrice[a.Store]; ok && p == a.Price {
				delete(s.pendPrice, a.Store)
			}
			if r.OK {
				s.accPrice[a.Store] = a.Price
			} else {
				s.priceFails[a.Store]++
				s.rep["price_refused"]++
			}
		case core.Sign:
			if a.Tag == probeTag {
				s.probe.pending = false
				continue
			}
			if r.OK && a.Tag != penProbeTag && s.sx.freedTags != nil {
				if sup, ok := s.sx.freedTags[a.Tag]; ok {
					s.sx.freedSigned[sup]++
				}
			}
			src, tagged := s.sx.premTag[a.Tag]
			delete(s.sx.premTag, a.Tag)
			if r.OK {
				s.rep["contracts_signed"]++
				s.rep["contract_spend"] += float64(a.Price) * float64(a.Qty) * float64(a.Dur)
				s.notePremium(o, a, src, tagged)
				continue
			}
			s.rep["sign_refused"]++
			if r.Code == "INSUFFICIENT_FUNDS" {
				s.rep["sign_nofunds"]++
			}
			for i := range s.sent {
				if s.sent[i].Tag == a.Tag {
					s.sent = append(s.sent[:i], s.sent[i+1:]...)
					break
				}
			}
			if r.Code == "DURATION_LIMIT" || r.Limit > 0 {
				s.redo = true // the cap is known now: sign again with a legal duration
			}
		case core.Cancel:
			if r.OK {
				s.rep["cancels"]++
				s.rep["cancel_penalty"] += s.cancelPenalty[a.Contract]
				s.rep["cancel_penalty_"+cancelBucket(s.sx.cancelWhy[a.Contract])] += s.cancelPenalty[a.Contract]
			} else {
				s.rep["cancel_refused"]++
				delete(s.cancelSent, a.Contract) // cancelTries: a refused cancel is never sent again
			}
			delete(s.cancelPenalty, a.Contract)
			delete(s.sx.cancelWhy, a.Contract)
		}
	}
}

// notePremium (card #95 telemetry): the premium over the listed price committed by an accepted Sign,
// in total and by what set it (t0, bump, busy, offer, queued, unc, freed, blind; "other" when unknown).
func (s *Spice) notePremium(o *core.Obs, a core.Action, src string, tagged bool) {
	if a.Tag == penProbeTag {
		return
	}
	for i := range o.Suppliers {
		if sp := &o.Suppliers[i]; sp.ID == a.Supplier && a.Price > sp.Price {
			paid := float64(a.Price-sp.Price) * float64(a.Qty) * float64(a.Dur)
			if !tagged || src == "" {
				src = "other"
			}
			s.rep["premium_spend"] += paid
			s.rep["premium_"+src] += paid
			return
		}
	}
}

// account keeps the report's snapshot values current.
func (s *Spice) account(o *core.Obs, ix *index) {
	s.rep["stores"] = float64(len(ix.owned))
	var spend int64
	for _, r := range o.Closed {
		if r.Winner == o.Me && o.Me != "" {
			spend += r.PricePaid
		}
	}
	if spend > 0 {
		s.rep["auction_spend"] = float64(spend)
	}
	s.rep["dpc"] = s.m.dpc
	s.rep["reservation"] = s.m.reservation(ix)
	s.rep["avg_listed_price"] = ix.avgPrice // card #83: the true reservation is k x this
	s.m.diag.report(s.rep)
	if s.m.calibrated {
		s.rep["calibrated"] = 1
	}
	t, _ := s.m.totalTicks(o)
	s.rep["game_ticks"] = float64(t)
	s.rep["max_dur"] = float64(s.m.maxDur(o))
	if o.Phase == core.Playing || o.Phase == core.Finished {
		stock, tail := 0, int64(0)
		for _, my := range o.Mine {
			stock += my.Stock
		}
		for i := range o.Contracts {
			c := &o.Contracts[i]
			start := c.StartTick
			if c.Status != core.Active {
				start = -1
			}
			tail += core.Refund(c.Price, c.Qty, c.Duration, start, c.EndTick, o.Tick, core.DefCancelPenaltyPct)
		}
		s.rep["end_stock"] = float64(stock)
		s.rep["end_refund_tail"] = float64(tail)
	}
}

// Report implements core.Reporter: counters for the leak report.
func (s *Spice) Report() map[string]float64 {
	out := make(map[string]float64, len(s.rep))
	for k, v := range s.rep {
		out[k] = v
	}
	return out
}
