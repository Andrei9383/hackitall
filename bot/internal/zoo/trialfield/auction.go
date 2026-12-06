package trialfield

import (
	"math"
	"sort"

	"hackitall/bot/internal/core"
	"hackitall/bot/internal/zoo/kit"
)

// The auction: each family plans, at the first sight of a round, the bids it will send (open / mid / final /
// token / bargain steps at a lead before the deadline, or a delay after the opening), and answers outbids
// with a probability. Amounts are worked out when a step fires, on the latest view.

func (b *bot) roundMs(o *core.Obs) int64 {
	if o.Set.RoundSeconds > 0 {
		return int64(o.Set.RoundSeconds) * 1000
	}
	return 10_000
}

func progress(o *core.Obs) float64 {
	if len(o.Stores) == 0 {
		return 0
	}
	return float64(len(o.Closed)) / float64(len(o.Stores))
}

// sendAt: when to send so that the bid reaches the server lead ms before the deadline.
func (b *bot) sendAt(endsAt int64, leadLo, leadHi float64) int64 {
	lead := b.uniform(leadLo, leadHi)
	return endsAt - int64(math.Round(lead+b.rtt()/2))
}

func (b *bot) auction(o *core.Obs) ([]core.Action, int64) {
	var acts []core.Action
	wake := int64(0)
	for _, r := range o.Open {
		rs := b.rounds[r.ID]
		if rs == nil {
			rs = &roundState{id: r.ID, store: r.StoreID, endsAt: r.EndsAtMs, firstSeenAt: o.NowMs, slot: len(o.Mine)}
			b.rounds[r.ID] = rs
		}
		if !rs.planned {
			rs.planned = true
			if len(o.Mine) < kit.MaxStores(o) {
				b.plan(o, r, rs)
			}
		}
		// an outbid: we led and someone else leads now
		if rs.lastLeader == o.Me && r.Leader != o.Me && r.Leader != "" && b.p.AnswerProb > 0 && r.HighBid != rs.answeredHigh {
			rs.answeredHigh = r.HighBid
			if b.Rng.Float64() < b.p.AnswerProb {
				at := o.NowMs + int64(b.uniform(b.p.AnswerLoMs, b.p.AnswerHiMs))
				if float64(r.EndsAtMs-at) >= b.p.AnswerMinLeft {
					rs.steps = append(rs.steps, step{at: at, kind: "answer"})
				}
			}
		}
		rs.lastLeader, rs.lastHigh = r.Leader, r.HighBid
		sort.SliceStable(rs.steps, func(i, j int) bool { return rs.steps[i].at < rs.steps[j].at })
		for len(rs.steps) > 0 && rs.steps[0].at <= o.NowMs {
			if o.NowMs >= r.EndsAtMs {
				rs.steps = nil
				break
			}
			ready, next := b.BidReady(o)
			if !ready {
				rs.steps[0].at = next
				break
			}
			s := rs.steps[0]
			rs.steps = rs.steps[1:]
			if a, ok := b.fire(o, r, rs, s.kind); ok {
				acts = append(acts, a)
				rs.bids++
				b.stats["bids"]++
				break // one bid per call (cooldown)
			}
		}
		if len(rs.steps) > 0 {
			wake = kit.Wake(wake, rs.steps[0].at)
		}
	}
	return acts, wake
}

// fire works out the amount of a step on the latest view and builds the bid, or reports that none is wanted.
func (b *bot) fire(o *core.Obs, r core.Round, rs *roundState, kind string) (core.Action, bool) {
	if r.Leader == o.Me || kit.Holding(o) >= kit.MaxStores(o) {
		return core.Action{}, false
	}
	start := float64(o.Set.StartingBalance)
	if start <= 0 {
		start = 100_000
	}
	cap := rs.cap
	high := float64(r.HighBid)
	var amt float64
	switch kind {
	case "open":
		switch b.p.Family {
		case "apex":
			amt = float64(b.p.OpenFixed)
			if amt <= high {
				amt = high + float64(b.p.RaiseAdd)
			}
		case "teame":
			if high <= 0 {
				return core.Action{}, false
			}
			amt = math.Ceil(high * b.p.RaiseMult)
		case "andrei", "moto2":
			amt = math.Max(float64(b.p.OpenFixed), math.Ceil(high*b.p.RaiseMult))
		case "allin":
			amt = math.Max(cap*b.p.OpenFrac, high+float64(b.p.RaiseAddHi))
		case "moto1":
			amt = math.Max(math.Ceil(high*b.p.RaiseMult), b.p.OpenFrac*float64(o.Balance))
		case "regular":
			amt = math.Max(1, cap*b.value(rs.store)*b.p.OpenFrac)
		case "mid":
			if rs.slot == 0 {
				amt = cap * b.p.OpenFrac
			} else {
				amt = b.uniform(b.p.OpenFracLo, b.p.OpenFracHi) * float64(o.Balance)
			}
		default:
			amt = cap * b.p.OpenFrac
		}
	case "mid":
		amt = math.Max(0.75*cap, math.Ceil(high*1.2))
	case "final", "rescue":
		if high <= 0 && b.p.TokenBid > 0 {
			amt = float64(b.p.TokenBid)
			break
		}
		amt = cap
		if b.p.SnipeAdd > 0 && kind == "final" {
			amt = high + float64(b.p.SnipeAdd) // moto2-s2: the visible high + 800, one shot
			break
		}
		if b.p.SnipeMult > 0 && kind == "final" {
			if r.Leader == o.Me {
				return core.Action{}, false
			}
			amt = math.Ceil(high * b.p.SnipeMult) // moto2: +1.3 % over the high in the last ~70 ms
		}
		if kind == "rescue" {
			amt = math.Min(math.Max(high*1.05+1, 0.15*start), 0.5*start)
		}
	case "answer":
		mult := b.p.RaiseMult
		if b.p.Family == "mid" && rs.slot > 0 {
			mult = b.p.RaiseMult2
		}
		switch {
		case b.p.RaiseAdd > 0 && b.p.RaiseAddHi > b.p.RaiseAdd:
			amt = high + float64(b.p.RaiseAdd+b.Rng.Int63n(b.p.RaiseAddHi-b.p.RaiseAdd+1))
		case b.p.RaiseAdd > 0:
			amt = high + float64(b.p.RaiseAdd)
		case mult <= 0:
			amt = cap
		default:
			amt = math.Ceil(high * mult)
		}
	case "bargain":
		if high <= 0 || high >= b.p.BargainBelow*start {
			return core.Action{}, false
		}
		amt = math.Ceil(high * b.p.BargainMult)
		cap = math.Max(cap, amt)
	default:
		return core.Action{}, false
	}
	if kind != "rescue" && amt > cap {
		amt = cap
	}
	a := int64(math.Floor(amt))
	if a <= r.HighBid || a < 1 || a > o.Balance {
		return core.Action{}, false
	}
	return b.Bid(o, r, a)
}

// remainingBest: the store with the largest pop share among those not auctioned yet or open now (not owned).
func (b *bot) remainingBest(o *core.Obs) int64 {
	closed := map[int64]bool{}
	for _, c := range o.Closed {
		closed[c.StoreID] = true
	}
	best, bs := int64(0), -1.0
	for _, s := range o.Stores {
		if closed[s.ID] || s.Owner != "" {
			continue
		}
		if sh := b.popShare[s.ID]; sh > bs || (sh == bs && s.ID < best) {
			best, bs = s.ID, sh
		}
	}
	return best
}

// plan decides, at the first sight of a round, which bids the family will send in it.
func (b *bot) plan(o *core.Obs, r core.Round, rs *roundState) {
	p := &b.p
	bal := float64(o.Balance)
	start := float64(o.Set.StartingBalance)
	if start <= 0 {
		start = 100_000
	}
	prog := progress(o)
	left := kit.RoundsLeft(o)
	rank := b.popRank[r.StoreID]
	share := b.popShare[r.StoreID]
	v := b.value(r.StoreID)
	slot := len(o.Mine)
	add := func(kind string, at int64) { rs.steps = append(rs.steps, step{at: at, kind: kind}) }
	final := func(lo, hi float64) { add("final", b.sendAt(r.EndsAtMs, lo, hi)) }
	inBand := func(lo, hi int) bool { return rank >= lo && rank <= hi }
	firstWanted := func() bool {
		return (prog >= p.StartProgress && inBand(p.TargetRankLo, p.TargetRankHi)) ||
			(p.FallbackRank > 0 && prog >= p.FallbackProg && rank <= p.FallbackRank)
	}

	switch p.Family {
	case "bench":
		target := b.remainingBest(o)
		ownTop := false
		for _, m := range o.Mine {
			if b.popRank[m.ID] <= p.TargetRankHi {
				ownTop = true
			}
		}
		switch {
		case r.StoreID == target && !ownTop && (rank <= p.TargetRankHi || slot == 0):
			rs.cap = p.Alpha * (bal - float64(p.Reserve))
			final(p.LeadLoMs, p.LeadHiMs)
		case left <= p.SecondLate:
			if slot == 0 {
				rs.cap = p.Alpha * (bal - float64(p.Reserve))
			} else {
				rs.cap = b.uniform(p.SecondFracLo, p.SecondFracHi) * bal
			}
			final(p.SecondLeadLoMs, p.SecondLeadHiMs)
		}
	case "sniper":
		if slot == 0 && firstWanted() {
			rs.cap = b.uniform(p.FirstFracLo, p.FirstFracHi) * bal
			final(p.LeadLoMs, p.LeadHiMs)
		} else if slot > 0 && prog >= p.SecondProg && (p.SecondRank == 0 || rank <= p.SecondRank) {
			rs.cap = b.uniform(p.SecondFracLo, p.SecondFracHi) * bal
			final(p.SecondLeadLoMs, p.SecondLeadHiMs)
		}
	case "ladder", "ladder43":
		if slot == 0 && firstWanted() {
			rs.cap = math.Min(p.BidPerPop*share, p.Alpha*(bal-float64(p.Reserve)))
			final(p.LeadLoMs, p.LeadHiMs)
		} else if slot > 0 && prog >= p.SecondProg {
			rs.cap = b.uniform(p.SecondFracLo, p.SecondFracHi) * bal
			final(p.SecondLeadLoMs, p.SecondLeadHiMs)
		}
	case "mid":
		if slot == 0 && firstWanted() {
			rs.cap = b.uniform(p.FirstFracLo, p.FirstFracHi) * bal
			if b.Rng.Float64() < p.OpenProb {
				add("open", b.sendAt(r.EndsAtMs, p.OpenLeadLoMs, p.OpenLeadHiMs))
			}
			final(p.LeadLoMs, p.LeadHiMs)
		} else if slot > 0 && prog >= p.SecondProg && (p.SecondRank == 0 || rank <= p.SecondRank) {
			rs.cap = b.uniform(p.SecondFracLo, p.SecondFracHi) * bal
			add("open", b.sendAt(r.EndsAtMs, p.OpenLeadLoMs, p.OpenLeadHiMs))
			if left <= p.LastRounds {
				rs.cap = p.SecondLastFr * bal
				final(p.SecondLeadLoMs, p.SecondLeadHiMs)
			}
		}
	case "weak":
		if slot == 0 {
			rs.cap = b.uniform(p.FirstFracLo, p.FirstFracHi) * bal
		} else {
			rs.cap = b.uniform(p.SecondFracLo, p.SecondFracHi) * bal
		}
		add("open", b.sendAt(r.EndsAtMs, p.OpenLeadLoMs, p.OpenLeadHiMs))
		add("mid", b.sendAt(r.EndsAtMs, p.MidLeadLoMs, p.MidLeadHiMs))
		final(p.LeadLoMs, p.LeadHiMs)
	case "diana":
		if b.maxShelf > 0 && float64(b.shelf(o, r.StoreID)) < p.MinShelfFrac*float64(b.maxShelf) {
			break
		}
		if slot == 0 {
			rs.cap = b.uniform(p.FirstFracLo, p.FirstFracHi) * bal
		} else {
			rs.cap = bal - float64(p.KeepCash)
		}
		final(p.LeadLoMs, p.LeadHiMs)
	case "regular":
		rs.cap = bal * p.CapHi * (1 - p.CapDecay*prog) * (p.CapBase + (1-p.CapBase)*v)
		add("open", b.sendAt(r.EndsAtMs, p.OpenLeadLoMs, p.OpenLeadHiMs))
		if v >= p.ValueMin {
			final(p.LeadLoMs, p.LeadHiMs)
		}
	case "apex":
		rs.cap = b.uniform(p.FirstFracLo, p.FirstFracHi) * bal
		opened := r.EndsAtMs - b.roundMs(o)
		add("open", max(o.NowMs, opened+int64(b.uniform(p.OpenDelayLoMs, p.OpenDelayHiMs))))
	case "andrei": // scrim S1: an open ladder from round open on the 2-zone stores only, answers outbids to ~0.82 x cash
		if v < p.ValueMin {
			break
		}
		rs.cap = b.uniform(p.FirstFracLo, p.FirstFracHi) * bal
		opened := r.EndsAtMs - b.roundMs(o)
		add("open", max(o.NowMs, opened+int64(b.uniform(p.OpenDelayLoMs, p.OpenDelayHiMs))))
	case "moto2": // scrim S1: first bid 2-3 s before the end, small raises, a +1.3 % snipe ~70 ms before the end
		if slot == 0 && v >= p.ValueMin {
			rs.cap = b.uniform(p.FirstFracLo, p.FirstFracHi) * bal
			add("open", b.sendAt(r.EndsAtMs, p.OpenLeadLoMs, p.OpenLeadHiMs))
			final(p.LeadLoMs, p.LeadHiMs)
		} else if slot > 0 && prog >= p.SecondProg && v < p.ValueMin {
			rs.cap = b.uniform(p.SecondFracLo, p.SecondFracHi) * bal
			add("open", b.sendAt(r.EndsAtMs, p.SecondLeadLoMs, p.SecondLeadHiMs))
		}
	case "moto1": // scrim S1: one jump bid per round, 0.64 x cash on the first 2-zone store, a token on a late leftover
		if slot == 0 && v >= p.ValueMin {
			rs.cap = b.uniform(p.FirstFracLo, p.FirstFracHi) * bal
			add("open", b.sendAt(r.EndsAtMs, p.LeadLoMs, p.LeadHiMs))
		} else if slot > 0 && prog >= p.SecondProg && r.HighBid == 0 {
			rs.cap = b.uniform(p.SecondFracLo, p.SecondFracHi) * bal
			add("final", b.sendAt(r.EndsAtMs, p.SecondLeadLoMs, p.SecondLeadHiMs))
		}
	case "regular-s2": // scrim S2 Diana 1 / Wildcard 2: from 60 % of the sale, one bid 200-260 ms before the end on a good store
		if prog < p.StartProgress || v < p.ValueMin {
			break
		}
		if slot == 0 {
			rs.cap = b.uniform(p.FirstFracLo, p.FirstFracHi) * bal * (p.CapBase + (1-p.CapBase)*v)
		} else {
			rs.cap = b.uniform(p.SecondFracLo, p.SecondFracHi) * bal * (p.CapBase + (1-p.CapBase)*v)
		}
		final(p.LeadLoMs, p.LeadHiMs)
	case "regular-pb20": // card #160, practice game 20 Diana: one top store (sealed, high cap) + one cheap 1-zone store
		ownTop, ownCheap := false, false
		for _, m := range o.Mine {
			if b.value(m.ID) >= p.ValueMin {
				ownTop = true
			} else {
				ownCheap = true
			}
		}
		switch {
		case !ownTop && (v >= p.ValueMin || (ownCheap && left <= p.LastRounds)):
			rs.cap = b.uniform(p.FirstFracLo, p.FirstFracHi) * bal
			final(p.LeadLoMs, p.LeadHiMs)
		case !ownCheap && v < p.ValueMin && v >= 0.3 && prog >= p.SecondProg:
			rs.cap = b.uniform(p.SecondFracLo, p.SecondFracHi) * bal
			final(p.SecondLeadLoMs, p.SecondLeadHiMs)
		}
	case "andrei-s2": // scrim S2 Andrei 2: one sealed bid per round, 330-920 ms before the end
		if slot == 0 && v >= p.ValueMin {
			rs.cap = b.uniform(p.FirstFracLo, p.FirstFracHi) * bal
			final(p.LeadLoMs, p.LeadHiMs)
		} else if slot > 0 && prog >= p.SecondProg {
			rs.cap = b.uniform(p.SecondFracLo, p.SecondFracHi) * bal
			final(p.SecondLeadLoMs, p.SecondLeadHiMs)
		}
	case "moto2-s2": // scrim S2 Moto 2: one shot at the visible high + 800 in the last ~40-90 ms (second store ~0.5 s)
		if slot == 0 && v >= p.ValueMin {
			rs.cap = b.uniform(p.FirstFracLo, p.FirstFracHi) * bal
			final(p.LeadLoMs, p.LeadHiMs)
		} else if slot > 0 && prog >= p.SecondProg {
			rs.cap = b.uniform(p.SecondFracLo, p.SecondFracHi) * bal
			final(p.SecondLeadLoMs, p.SecondLeadHiMs)
		}
	case "allin": // scrim S2 Wildcard 1: bids from round 1 and answers every raise until its cash is gone
		if slot == 0 {
			rs.cap = b.uniform(p.FirstFracLo, p.FirstFracHi) * bal
		} else {
			rs.cap = b.uniform(p.SecondFracLo, p.SecondFracHi) * bal
		}
		add("open", b.sendAt(r.EndsAtMs, p.OpenLeadLoMs, p.OpenLeadHiMs))
	case "teamd":
		if p.BargainBelow > 0 {
			add("bargain", b.sendAt(r.EndsAtMs, 400, 500))
		}
		if prog >= p.StartProgress {
			switch {
			case v >= p.ValueMin:
				rs.cap = b.uniform(p.FirstFracLo, p.FirstFracHi) * bal
			case left <= p.LastRounds:
				rs.cap = math.Min(p.WeakFrac*start, bal)
			default:
				rs.cap = p.TokenFrac * bal
			}
			final(p.LeadLoMs, p.LeadHiMs)
		}
	case "teame":
		if slot == 0 {
			rs.cap = b.uniform(p.FirstFracLo, p.FirstFracHi) * bal
		} else if v >= p.ValueMin || p.TokenBid > 0 {
			rs.cap = b.uniform(p.SecondFracLo, p.SecondFracHi) * bal
			if v < p.ValueMin {
				rs.cap = float64(p.TokenBid) // only the token on a weak store
			}
		} else {
			break
		}
		add("open", b.sendAt(r.EndsAtMs, p.OpenLeadLoMs, p.OpenLeadHiMs))
		final(p.LeadLoMs, p.LeadHiMs)
	}

	// No DNQ: with no store and few rounds left, make sure there is a decisive bid in this round.
	if p.Rescue && slot == 0 && left <= kit.PanicRounds(o) {
		hasFinal := false
		for _, s := range rs.steps {
			hasFinal = hasFinal || s.kind == "final"
		}
		if !hasFinal {
			add("rescue", b.sendAt(r.EndsAtMs, 250, 600))
		}
	}
}
