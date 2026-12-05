package gta67

import "math"

// ---- opponent profiler: their internal/learn/profiler.go, line for line (minus the mutex) ----

const (
	sharkEarlyCutoff = 0.50 // profiler.go:7
	sniperLateCutoff = 0.63 // profiler.go:8
	sharkMinBidShare = 0.25 // profiler.go:9
)

type roundBids struct {
	round     int64
	firstFrac float64
	bids      int
	lateBids  int
	jumpSum   float64
	maxBid    int64
	maxEarly  int64
}

type profiler struct {
	window    int
	roundMs   int64
	closed    []int64
	byTeam    map[string][]*roundBids
	won       map[string]int
	roundHigh map[int64]int64
}

func newProfiler(window int) *profiler {
	return &profiler{window: window, byTeam: map[string][]*roundBids{}, won: map[string]int{}, roundHigh: map[int64]int64{}}
}

// bid records one leader change seen on the event stream (profiler.go:44-77).
func (p *profiler) bid(team string, round, amount, prevHigh, msLeft int64) {
	if msLeft > p.roundMs {
		p.roundMs = msLeft
	}
	if amount > p.roundHigh[round] {
		p.roundHigh[round] = amount
	}
	if prevHigh > p.roundHigh[round] {
		p.roundHigh[round] = prevHigh
	}
	frac := 0.0
	if p.roundMs > 0 {
		frac = float64(msLeft) / float64(p.roundMs)
	}
	rs := p.byTeam[team]
	if len(rs) == 0 || rs[len(rs)-1].round != round {
		rs = append(rs, &roundBids{round: round, firstFrac: frac})
		p.byTeam[team] = rs
	}
	r := rs[len(rs)-1]
	r.bids++
	if frac < 0.25 {
		r.lateBids++
	}
	if amount > r.maxBid {
		r.maxBid = amount
	}
	if frac > 0.5 && amount > r.maxEarly {
		r.maxEarly = amount
	}
	r.jumpSum += float64(amount-prevHigh) / float64(max(prevHigh, 1))
}

// closedRound records a finished round and its leader (profiler.go:80-92).
func (p *profiler) closedRound(round int64, winner string) {
	for _, r := range p.closed {
		if r == round {
			return
		}
	}
	p.closed = append(p.closed, round)
	if winner != "" {
		p.won[winner]++
	}
}

func (p *profiler) seen(msLeft int64) {
	if msLeft > p.roundMs {
		p.roundMs = msLeft
	}
}

// label is "full", "shark", "sniper", "passive", "normal" or "unknown" (profiler.go:95-134).
func (p *profiler) label(team string, maxStores int) string {
	if maxStores > 0 && p.won[team] >= maxStores {
		return "full"
	}
	rs := p.recent(team)
	recentClosed := p.closed[max(0, len(p.closed)-p.window):]
	active := 0
	for _, r := range rs {
		for _, c := range recentClosed {
			if r.round == c {
				active++
				break
			}
		}
	}
	if p.won[team] == 0 && len(recentClosed) >= p.window && float64(active) < 0.3*float64(len(recentClosed)) {
		return "passive"
	}
	if len(rs) == 0 {
		return "unknown"
	}
	meanHigh := p.meanRoundHigh()
	early, bids, late := 0, 0, 0
	for _, r := range rs {
		if p.significantEarly(r, meanHigh) {
			early++
		}
		bids += r.bids
		late += r.lateBids
	}
	earlyFrac := float64(early) / float64(len(rs))
	lateFrac := 0.0
	if bids > 0 {
		lateFrac = float64(late) / float64(bids)
	}
	switch {
	case earlyFrac >= sharkEarlyCutoff:
		return "shark"
	case lateFrac >= sniperLateCutoff:
		return "sniper"
	default:
		return "normal"
	}
}

func (p *profiler) meanRoundHigh() float64 {
	var sum int64
	n := 0
	for _, h := range p.roundHigh {
		if h > 0 {
			sum += h
			n++
		}
	}
	if n == 0 {
		return 0
	}
	return float64(sum) / float64(n)
}

// significantEarly is profiler.go:153-168.
func (p *profiler) significantEarly(r *roundBids, meanHigh float64) bool {
	if r.firstFrac <= 0.5 || r.maxBid <= 1 {
		return false
	}
	ref := float64(p.roundHigh[r.round])
	if meanHigh > ref {
		ref = meanHigh
	}
	if ref <= 0 {
		return false
	}
	if r.maxEarly > 1 && float64(r.maxEarly) >= sharkMinBidShare*ref {
		return true
	}
	return r.bids >= 2 && float64(r.maxBid) >= sharkMinBidShare*ref && float64(r.lateBids) < 0.5*float64(r.bids)
}

func (p *profiler) recent(team string) []*roundBids {
	rs := p.byTeam[team]
	return rs[max(0, len(rs)-p.window):]
}

// ---- demand estimator: their internal/learn/estimator.go ----

const demandWindowSize = 60 // estimator.go:8

type demandObs struct{ price, x, y float64 }

type estimator struct {
	minObs int
	obs    []demandObs
}

func newEstimator(minObs int) *estimator {
	return &estimator{minObs: max(minObs, 2)}
}

// observe is estimator.go:40-62.
func (e *estimator) observe(price, wholesale float64, customers, sold int, stockedOut bool) {
	if stockedOut || customers <= 0 || sold < 0 || price <= 0 || wholesale <= 0 {
		return
	}
	if math.IsNaN(price) || math.IsInf(price, 0) || math.IsNaN(wholesale) || math.IsInf(wholesale, 0) {
		return
	}
	s := demandObs{price: price, x: price / wholesale, y: float64(sold) / float64(customers)}
	if len(e.obs) >= demandWindowSize {
		copy(e.obs, e.obs[1:])
		e.obs[len(e.obs)-1] = s
	} else {
		e.obs = append(e.obs, s)
	}
}

// estimate is estimator.go:67-118: OLS of sold/customers on price/W.
func (e *estimator) estimate() (d, k float64, ok bool) {
	n := len(e.obs)
	if n < e.minObs || n < 2 {
		return 0, 0, false
	}
	var sumP, sumX, sumY float64
	for _, o := range e.obs {
		sumP += o.price
		sumX += o.x
		sumY += o.y
	}
	nf := float64(n)
	meanP, meanX, meanY := sumP/nf, sumX/nf, sumY/nf
	var varP, sxx, sxy float64
	for _, o := range e.obs {
		dp, dx, dy := o.price-meanP, o.x-meanX, o.y-meanY
		varP += dp * dp
		sxx += dx * dx
		sxy += dx * dy
	}
	const eps = 1e-12
	if varP <= eps || sxx <= eps {
		return 0, 0, false
	}
	slope := sxy / sxx
	intercept := meanY - slope*meanX
	if math.IsNaN(intercept) || math.IsInf(intercept, 0) || math.IsNaN(slope) || math.IsInf(slope, 0) {
		return 0, 0, false
	}
	if intercept <= 0 || slope >= 0 {
		return 0, 0, false
	}
	d = intercept
	k = -intercept / slope
	if k <= 0 || math.IsNaN(k) || math.IsInf(k, 0) {
		return 0, 0, false
	}
	return d, k, true
}
