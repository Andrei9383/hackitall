package vanillaopusv3

import (
	"sort"

	"hackitall/bot/internal/core"
)

// What v3 learns about settings a player cannot read: the contract duration cap (probed with a contract far
// over any cap, which the server refuses for free), the cancellation penalty (from the cash a tiny probe
// contract returns when cancelled at once) and, when the game outlives the length we believed, a later end.

const (
	probeDurTag    = "probe-dur"
	probePenTag    = "probe-pen"
	probeHugeDur   = 1_000_000_000
	minPenEvidence = 200 // cancelled contract value needed before trusting a penalty estimate
)

// ledger accounts for the cash moves of our own actions between two tick calls, so that the cash a
// cancellation returned (balance change minus sales minus contract payments) reveals the penalty.
type ledger struct {
	tick        int64 // tick of the call that opened this ledger
	balance     int64 // balance at that call
	revenue     int64 // our cumulative revenue at that call
	signCost    int64 // accepted signs since
	cancelValue int64 // value (before penalty) of the accepted cancellations since
	ok          bool
}

func myRevenue(o *core.Obs) (int64, bool) {
	for _, t := range o.Teams {
		if t.Name == o.Me && o.Me != "" {
			return t.Revenue, true
		}
	}
	return 0, false
}

// remainingValue is what the refund of a contract is computed from, before the penalty.
func remainingValue(c core.Contract, tick int64) int64 {
	if c.StartTick < 0 && tick >= c.EndTick {
		return 0
	}
	rem := int64(c.Duration)
	if c.StartTick >= 0 {
		rem = int64(c.Duration) - (tick - c.StartTick)
		if rem < 0 {
			rem = 0
		}
	}
	return c.Price * int64(c.Qty) * rem
}

// learnResults digests the results of earlier actions: duration cap, the penalty probe's contract id, and the
// cash moves the ledger needs. It returns the cancellation of the penalty probe when its contract id arrived.
func (b *Bot) learnResults(o *core.Obs) []core.Action {
	var acts []core.Action
	for _, r := range o.Results {
		b.outstanding--
		switch r.Action.Kind {
		case core.Sign:
			if r.Action.Tag == probeDurTag {
				b.durProbed = true
			}
			if r.OK {
				b.led.signCost += r.Action.Price * int64(r.Action.Qty) * int64(r.Action.Dur)
				if r.Action.Tag == probePenTag && r.ContractID != 0 && o.Phase == core.Playing {
					c := core.Contract{ID: r.ContractID, Price: r.Action.Price, Qty: r.Action.Qty, Duration: r.Action.Dur,
						StartTick: -1, EndTick: o.Tick + int64(r.Action.Dur), Status: core.Queued}
					b.cancelValue[c.ID] = remainingValue(c, o.Tick)
					b.cancelled[c.ID] = true
					acts = append(acts, core.Action{Kind: core.Cancel, Contract: c.ID, Tag: probePenTag})
				}
			}
		case core.Cancel:
			if r.OK {
				b.led.cancelValue += b.cancelValue[r.Action.Contract]
			} else {
				b.led.ok = false // we do not know what the server did
			}
		}
	}
	if b.outstanding < 0 {
		b.outstanding = 0
	}
	return acts
}

// closeLedger runs at the first call of a new tick: if every action of the previous tick has its result, the
// cash change explains the refunds, hence the penalty. Then it opens the ledger of this tick.
func (b *Bot) closeLedger(o *core.Obs) {
	rev, okRev := myRevenue(o)
	l := b.led
	if l.ok && okRev && o.Tick == l.tick+1 && b.outstanding == 0 && l.cancelValue >= minPenEvidence {
		refunds := o.Balance - l.balance + l.signCost - (rev - l.revenue)
		pct := 100 * float64(l.cancelValue-refunds) / float64(l.cancelValue)
		if pct >= -0.5 && pct <= 100.5 {
			b.penObs = append(b.penObs, pct)
		}
	}
	b.led = ledger{tick: o.Tick, balance: o.Balance, revenue: rev, ok: okRev && b.outstanding == 0}
}

// penaltyPct: the median observed cancellation penalty, else the server's default.
func (b *Bot) penaltyPct() int {
	if len(b.penObs) == 0 {
		return core.DefCancelPenaltyPct
	}
	v := append([]float64(nil), b.penObs...)
	sort.Float64s(v)
	p := v[len(v)/2]
	if p < 0 {
		p = 0
	}
	if p > 100 {
		p = 100
	}
	return int(p + 0.5)
}

// probes: the duration cap (when nobody told us) and the cancellation penalty, once, on our first store.
func (b *Bot) probes(o *core.Obs) []core.Action {
	if len(o.Mine) == 0 || len(o.Suppliers) == 0 {
		return nil
	}
	sid := o.Mine[0].ID
	for _, ms := range o.Mine {
		if ms.ID < sid {
			sid = ms.ID
		}
	}
	cheap := core.Supplier{}
	for _, s := range o.Suppliers {
		if s.Price > 0 && s.Capacity > 0 && (cheap.ID == 0 || s.Price < cheap.Price || (s.Price == cheap.Price && s.ID < cheap.ID)) {
			cheap = s
		}
	}
	if cheap.ID == 0 {
		return nil
	}
	var acts []core.Action
	if !b.durProbeSent && b.durCap(o) <= 0 {
		b.durProbeSent = true
		acts = append(acts, core.Action{Kind: core.Sign, Supplier: cheap.ID, Store: sid, Qty: 1, Price: cheap.Price,
			Dur: probeHugeDur, Tag: probeDurTag})
	}
	// The penalty probe needs a clean ledger: from the first tick on (tick 0's balance may predate the auction
	// payments in a live driver) and once the cap is known (its duration must be accepted).
	if !b.penProbeSent && o.Tick >= 1 && b.durCap(o) > 0 && b.p.PenaltyProbe {
		b.penProbeSent = true
		q := 10
		if q > cheap.Capacity {
			q = cheap.Capacity
		}
		d := 2
		if c := b.durCap(o); d > c {
			d = c
		}
		if cost := cheap.Price * int64(q) * int64(d); cost*20 < o.Balance {
			acts = append(acts, core.Action{Kind: core.Sign, Supplier: cheap.ID, Store: sid, Qty: q, Price: cheap.Price,
				Dur: d, Tag: probePenTag})
		}
	}
	return acts
}
