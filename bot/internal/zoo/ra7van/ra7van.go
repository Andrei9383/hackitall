package ra7van

import (
	"hackitall/bot/internal/core"
)

// bot.py: the orchestrator (phase handling, the per-tick decision pipeline).

type bot struct {
	name     string
	p        Params
	w        *world
	est      *estimators
	auc      *auction
	sup      *supply
	pr       *pricing
	acts     []core.Action
	started  bool
	lastTick int64
	prevCons []core.Contract
	rep      map[string]float64
}

func newBot(name string, p Params) *bot {
	b := &bot{name: name, p: p, w: newWorld(), lastTick: -1, rep: map[string]float64{}}
	b.w.learnRoundZones = p.CodeV2
	b.est = newEstimators(&b.p, b.w)
	b.auc = newAuction(&b.p, b.w, b.est, b.rep)
	b.sup = newSupply(&b.p, b.w, b.est, &b.acts)
	b.pr = newPricing(&b.p, b.w, b.est, b.sup)
	return b
}

func (b *bot) Name() string { return b.name }

// Report: counters for the match telemetry.
func (b *bot) Report() map[string]float64 {
	out := make(map[string]float64, len(b.rep)+8)
	for k, v := range b.rep {
		out[k] = v
	}
	out["dpc"], out["k"] = b.est.dpc, b.est.k
	out["late_overbids"] = float64(b.auc.lateOverbids)
	out["aggr"] = b.p.BidAggressiveness
	out["snipe_margin"] = b.p.SnipeMarginMs
	if b.pr.nDecided > 0 {
		out["mpc_h_mean"] = b.pr.hSum / float64(b.pr.nDecided)
	}
	out["max_dur"] = float64(b.sup.maxDur)
	return out
}

func (b *bot) Act(o *core.Obs) ([]core.Action, int64) {
	b.acts = b.acts[:0]
	b.w.load(o)
	for _, r := range o.Results {
		switch r.Action.Kind {
		case core.Bid:
			b.auc.result(o, r)
		case core.SetPrice:
			if !r.OK && b.w.myPrices[r.Action.Store] == r.Action.Price {
				delete(b.w.myPrices, r.Action.Store) // _set_price keeps the price only on success
			}
		case core.Sign:
			if !r.OK {
				b.rep["sign_refused"]++
				b.sup.refused(r)
			}
		}
	}
	var wake int64
	switch o.Phase {
	case core.Auction, core.Lobby:
		if o.Phase == core.Auction {
			b.auc.onAuction(o)
			b.freezeNewStores() // _after_round_closed (bot.py:178-191)
			wake = b.auc.snipe(o, &b.acts)
		}
	case core.Playing:
		b.freezeNewStores()
		if o.Why == core.WhyTick && o.Tick != b.lastTick {
			b.lastTick = o.Tick
			b.w.record(o.Tick)
			if !b.started {
				b.startPlaying()
			} else {
				b.onTickComplete(o.Tick)
			}
			b.prevCons = append(b.prevCons[:0], b.liveNow()...)
		}
	}
	out := make([]core.Action, len(b.acts))
	copy(out, b.acts)
	return out, wake
}

func (b *bot) liveNow() []core.Contract {
	var out []core.Contract
	for _, c := range b.w.contracts {
		if c.Status == core.Active || c.Status == core.Queued {
			out = append(out, c)
		}
	}
	return out
}

func (b *bot) setPrice(sid, price int64) { // bot.py:213-222
	if cur, ok := b.w.myPrices[sid]; ok && cur == price {
		return
	}
	b.acts = append(b.acts, core.Action{Kind: core.SetPrice, Store: sid, Price: price, Tag: "r7-price"})
	b.w.myPrices[sid] = price
}

func (b *bot) freezeNewStores() {
	for _, sid := range b.w.myStoreIDs() {
		if _, ok := b.w.myPrices[sid]; !ok {
			b.setPrice(sid, b.p.FreezePrice)
		}
	}
}

// startPlaying (bot.py:224-254): freeze prices, opening ladder.
func (b *bot) startPlaying() {
	b.started = true
	for _, sid := range b.w.myStoreIDs() {
		if b.w.myPrices[sid] != b.p.FreezePrice {
			b.setPrice(sid, b.p.FreezePrice)
		}
	}
	R, cmin := b.est.reservation(), b.w.cMin()
	target := map[int64]int64{}
	for _, sid := range b.w.myStoreIDs() {
		target[sid] = int64((R + float64(cmin)) / 2)
	}
	b.sup.opening(target)
}

// onTickComplete (bot.py:256-282).
func (b *bot) onTickComplete(t int64) {
	w := b.w
	ph := make(map[int64]int64, len(w.myPrices))
	for k, v := range w.myPrices {
		ph[k] = v
	}
	w.priceHist[t] = ph
	delivered := map[int64]int{}
	invPrev := w.invHist[t-1]
	for _, sid := range w.myStoreIDs() {
		shelf := w.stores[sid].shelf
		if shelf == 0 {
			shelf = 1_000_000
		}
		q := 0
		for _, c := range b.prevCons {
			if c.StoreID == sid && c.Status == core.Active && c.EndTick >= t {
				q += c.Qty
			}
		}
		delivered[sid] = max(0, min(q, shelf-invPrev[sid]))
	}
	b.est.updateAfterTick(t, delivered)
	prices, forecasts := b.pr.decide()
	for _, sid := range w.myStoreIDs() {
		if p, ok := prices[sid]; ok {
			b.setPrice(sid, p)
		}
	}
	b.sup.planTick(prices, forecasts)
}
