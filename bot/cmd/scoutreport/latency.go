package main

// Reaction latency per house (card #140), from the GET /leaderboard polls the recorder already makes during
// PLAYING (about one per tick, at a delay after the tick event that varies from tick to tick).
//
// Between two tick events a house's balance moves only when it signs a contract (prepaid at once) or cancels one:
// revenue is booked at the tick. So in a tick where the house bought (net spend > 0 at the next tick), a poll
// that already shows its balance below the tick's value was answered after its contract went in, and one that
// does not, before. A house that always signs within L ms of the tick shows the drop at every poll later than L
// and at none earlier: L is the poll delay that best separates the two. It times the house's first payment of the
// tick. Against two hosts' server logs (card #140): corr 0.92 and 0.96 with the server's first submit per tick,
// resolved values 20-30 ms low (they start at our receipt of the tick event, which comes after the server's tick).
// Splits in the sparse tails of our poll delays are not resolved: they are reported as < or > the 10th / 90th
// percentile delay.

import (
	"math"
	"sort"
)

// Latency is one house's estimate.
type Latency struct {
	N     int     // buy ticks with a poll between the tick events
	Ms    float64 // the best-separating poll delay (ms after our receipt of the tick event)
	Fit   float64 // share of those polls the threshold explains
	Below bool    // faster than our resolution: Ms is an upper bound (the 10th percentile of the poll delays)
	Above bool    // slower than our resolution: Ms is a lower bound (the 90th percentile of the poll delays)
}

// minLatencyN: fewer buy ticks than this give no estimate.
const minLatencyN = 20

type latObs struct {
	delay   float64
	visible bool
}

func (r *Room) latencies() map[string]*Latency {
	if len(r.Polls) == 0 {
		return nil
	}
	buy := map[string]map[int64]bool{}
	for name, t := range r.Teams {
		for _, s := range t.Spends {
			if s.Amount > 0 {
				if buy[name] == nil {
					buy[name] = map[int64]bool{}
				}
				buy[name][s.Tick] = true
			}
		}
	}
	obs := map[string][]latObs{}
	var delays []float64
	j := 0
	for _, a := range r.Ticks {
		t0, ok0 := r.TickT[a]
		t1, ok1 := r.TickT[a+1]
		if !ok0 || !ok1 || t1 <= t0 {
			continue
		}
		for j < len(r.Polls) && r.Polls[j].Sent <= t0 {
			j++
		}
		if j >= len(r.Polls) {
			break
		}
		p := r.Polls[j]
		if p.Sent >= t1 {
			continue
		}
		delay := float64(p.Mid - t0)
		delays = append(delays, delay)
		for name, ticks := range buy {
			if !ticks[a+1] {
				continue
			}
			b0, ok := r.Teams[name].Balance[a]
			bp, okp := p.Bal[name]
			if !ok || !okp {
				continue
			}
			obs[name] = append(obs[name], latObs{delay, bp < b0})
		}
	}
	// Few polls fall in the fastest and slowest tenth of delays: a split there rests on a handful of ticks.
	sort.Float64s(delays)
	var lo, hi float64
	if n := len(delays); n > 0 {
		lo, hi = delays[n/10], delays[(9*n)/10]
	}
	out := map[string]*Latency{}
	for name, xs := range obs {
		if len(xs) < minLatencyN {
			continue
		}
		l := threshold(xs)
		if l.Below || l.Ms < lo {
			l.Ms, l.Below, l.Above = lo, true, false
		} else if l.Above || l.Ms > hi {
			l.Ms, l.Below, l.Above = hi, false, true
		}
		out[name] = l
	}
	return out
}

// threshold finds the split of the polls (sorted by delay) that best separates "drop not yet visible" (before)
// from "visible" (after); among equally good splits it takes the middle one.
func threshold(xs []latObs) *Latency {
	sort.Slice(xs, func(i, j int) bool { return xs[i].delay < xs[j].delay })
	n := len(xs)
	// errs(i) = visible among xs[:i] + not visible among xs[i:]
	invAfter := 0
	for _, x := range xs {
		if !x.visible {
			invAfter++
		}
	}
	best, visBefore := math.MaxInt, 0
	var bestI []int
	for i := 0; i <= n; i++ {
		if i > 0 {
			if xs[i-1].visible {
				visBefore++
			} else {
				invAfter--
			}
		}
		if i > 0 && i < n && xs[i].delay == xs[i-1].delay {
			continue // no split between equal delays
		}
		e := visBefore + invAfter
		switch {
		case e < best:
			best, bestI = e, []int{i}
		case e == best:
			bestI = append(bestI, i)
		}
	}
	i := bestI[len(bestI)/2]
	l := &Latency{N: n, Fit: 1 - float64(best)/float64(n)}
	switch {
	case i == 0:
		l.Ms, l.Below = xs[0].delay, true
	case i == n:
		l.Ms, l.Above = xs[n-1].delay, true
	default:
		l.Ms = (xs[i-1].delay + xs[i].delay) / 2
	}
	return l
}
