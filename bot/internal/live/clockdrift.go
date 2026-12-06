package live

import (
	"math"
	"slices"
)

// Card #137: a server wall clock that drifts and is stepped.
//
// Measured on the scrimmage host (team/reports/trial/clock.md): its clock gains ~45 ms per second on ours and is
// stepped back ~1.4-1.5 s every ~30 s, so the offset (server - local) is a sawtooth, +~460 ms per 10 s auction
// round and back down every 3rd round. The round-open median (Clock.Offset before this card) is then up to
// ~0.9 s low in mid-sawtooth rounds, and even a round's own opening sample is ~450 ms low by its end: the
// sealed bid lands after endsAt (ROUND_EXPIRED).
//
// The drift model works on the fresh round openings only (one sample per round, ~10 ms precise):
//   - rate: the median slope between consecutive openings (offset change / local time between them); pairs
//     with a jump (a step, an OPEN event that came late) are left out;
//   - segments: runs of openings on one line (offset = level + rate x t) between jumps. The estimate at time t
//     is the highest of the last segKeep openings of the current segment projected to t: an event can arrive
//     late, never early, so the least delayed opening is the best one;
//   - a jump up (the server ahead of the line) starts a segment that is trusted at once: bids only get earlier;
//   - a jump down (a step back, or a late OPEN event) is trusted when confirmed: by the next opening on the same
//     new line, by a Date header showing the server clock below the old line, or by matching a step size
//     already seen. Unconfirmed, the round stays on the old (higher) line: its bid lands early but inside the
//     round, never after it. An opening off the line between two openings on it is a late event: dropped;
//   - Date headers (every HTTP response; the warm-up GET goes ~600 ms before a bid) are hard bounds: one whose
//     lower bound is above the line raises the estimate (earlier bids); one whose upper bound is below the
//     line reveals a step back inside the round and lowers the estimate to the old line minus the known step
//     plus stepSafetyMs, within the bounds (Clock.NoDateSteps keeps only the raise).
//
// The model switches on only when the openings show a drift (driftRate) or a confirmed step. On a steady
// clock it stays off and the estimate is the one before this card, bit for bit.

const (
	maxDriftSamples = 16
	segKeep         = 3
	maxRestarts     = 16
	// driftMinDtMs, driftMaxDtMs: consecutive openings this far apart (local ms) form a pair (rounds of 2-30 s).
	driftMinDtMs = 1500
	driftMaxDtMs = 45_000
	// stepMinMs: an opening this far off the line through the previous one is a jump (step or late event),
	// not drift. Sample noise measured on the scrimmage host: sd ~27 ms, a few at 70-90 ms.
	stepMinMs = 250
	// driftOnRate: two consecutive agreeing pairs at least this steep (1 % = 100 ms per 10 s round) switch the
	// model on; one rising pair at twice this switches it on provisionally (bids only get earlier).
	driftOnRate = 0.01
	// driftMinRate: with 4+ pairs, a significant drift at least this steep (0.2 % = 20 ms per round; the old
	// median of 15 openings is then ~140 ms late) switches the model on.
	driftMinRate = 0.002
	// stepMatchMs: a jump down this close to a step size already confirmed is that step again.
	stepMatchMs = 150
	// sameBatchMs: openings closer than this are one batch of rounds opened together (ZONE_PARALLEL).
	sameBatchMs = 500
	// stepSafetyMs: a step found by a Date header inside the round is applied this much short (bids early), by
	// default (Clock.StepSafetyMs). 100 ms (the value measured on the real engine): never late in simulation with
	// step sizes +-150 ms around the known one, landing ~340 ms before the deadline in those rounds; 50 ms lands
	// ~290, also before the last broadcast poll at -250 ms, so it hides nothing more.
	stepSafetyMs = 100
	// unsteadyWindowMs: the Date-header bounds restarted (became inconsistent) within this window = the server
	// clock is not steady; only then may few openings switch the model on (two agreeing pairs, or one rising
	// pair). A steady clock's Date bounds never restart: there the model needs 4+ significant pairs.
	unsteadyWindowMs = 120_000
	// unsteadyOpens: Clock.UnsteadyMarginMs applies until this many fresh openings were seen.
	unsteadyOpens = 3
	// dateRaiseTolMs, dateStepTolMs: how far a Date header's bound must be beyond the line to move it.
	dateRaiseTolMs = 20
	dateStepTolMs  = 250
	// maxDriftRate: the rate is clamped to +-25 %/s (the scrimmage host: 4.7 %/s).
	maxDriftRate = 0.25
)

// openSample is one fresh round opening: local receive time and server - local offset without the one-way
// trip (start + broadcast lag - receive), so a change in the RTT estimate never looks like a jump.
type openSample struct{ t, off int64 }

type driftModel struct {
	samples     []openSample   // fresh openings, oldest first (at most maxDriftSamples)
	confirmed   map[int64]bool // local time of openings whose jump down was confirmed (Date header, known step)
	steps       []int64        // confirmed step-back sizes, ms (newest last, at most 8)
	stepSeen    map[int64]bool // openings whose step is in steps
	rawRate     float64        // best guess of the rate (log)
	rate        float64        // rate used for segments and projections (0 unless significant)
	pairs       int            // inlier pairs the rate rests on
	sig         bool           // the rate is significant (else the model is on for a confirmed step, at rate 0)
	on          bool           // the model drives the estimate
	seg         []openSample   // the segment the level comes from (last segKeep openings of it)
	floorSeg    []openSample   // card #149: a single-opening segment after a confirmed step: the line before the step,
	floorStep   int64          // ... less the known step, is a floor (the one opening may have come late)
	pending     bool           // the newest opening is an unconfirmed jump down (seg is the line before it)
	lastJump    int64          // the newest opening minus the line before it (0 = on the line)
	dateStep    bool           // a Date header since the last opening showed the server below the line
	anch        *openSample    // a Date-header correction since the last opening (replaces seg's line)
	anchKind    int64          // 1 = raised (server ahead), 2 = lowered (step inside the round)
	lastStep    int64          // size of the newest confirmed step (log)
	stepCount   int            // confirmed steps so far (log)
	count       int            // fresh openings seen
	noStepFloor bool           // Clock.NoStepFloor
	rate137     bool           // Clock.Rate137
}

// open records a fresh round opening (local ms, offset without the one-way trip) and re-derives the model.
// unsteady: the Date headers show an unsteady server clock (or there are none to tell).
func (m *driftModel) open(t, off int64, unsteady bool) {
	if off > 86_400_000 || off < -86_400_000 {
		return
	}
	if n := len(m.samples); n > 0 && t <= m.samples[n-1].t {
		return // out of order (a test replaying, or a clock jump of our own): keep the model as it was
	} else if n > 0 && t-m.samples[n-1].t < sameBatchMs {
		// Card #149: rounds opened together (ZONE_PARALLEL): one sample, the least delayed of their events.
		if off <= m.samples[n-1].off {
			return
		}
		m.samples = m.samples[:n-1]
		m.count--
	}
	m.count++
	m.samples = append(m.samples, openSample{t, off})
	if len(m.samples) > maxDriftSamples {
		m.samples = m.samples[len(m.samples)-maxDriftSamples:]
	}
	if m.confirmed == nil {
		m.confirmed, m.stepSeen = map[int64]bool{}, map[int64]bool{}
	}
	m.rawRate, m.pairs, m.on = driftRate(m.samples, unsteady, !m.rate137)
	m.sig = m.on
	m.rate = 0
	if m.on {
		m.rate = m.rawRate
	}

	// Segments on the rate (0 unless significant: a guess from few pairs could turn one late event into a
	// "confirmed step"), isolated late events dropped.
	s := dropOutliers(m.samples, m.rate)
	var segs [][]openSample
	var jumps []int64 // jumps[i]: segs[i][0] minus the line of segs[i-1] (0 for the first)
	for i, x := range s {
		if i == 0 {
			segs, jumps = [][]openSample{{x}}, []int64{0}
			continue
		}
		cur := segs[len(segs)-1]
		if j := x.off - lineAt(tail(cur), m.rate, x.t); j > stepMinMs || j < -stepMinMs {
			segs, jumps = append(segs, []openSample{x}), append(jumps, j) // j: the jump off the line (step size)
			continue
		}
		segs[len(segs)-1] = append(cur, x)
	}
	newest := s[len(s)-1] // dropOutliers never drops the newest: a late newest opening is a pending jump down

	// Confirmations: a jump down into a segment of 2+ openings is confirmed by the data; a single-opening one
	// by a Date header since the opening before it, or by a step size already confirmed.
	known, haveKnown := m.knownStep()
	for i := 1; i < len(segs); i++ {
		j, first := jumps[i], segs[i][0]
		if j >= 0 {
			continue
		}
		ok := len(segs[i]) >= 2 || m.confirmed[first.t]
		if !ok && i == len(segs)-1 && first.t == newest.t {
			if m.dateStep || haveKnown && abs64(-j-known) <= stepMatchMs {
				ok = true
				m.confirmed[first.t] = true
			}
		}
		if ok && !m.stepSeen[first.t] {
			m.stepSeen[first.t] = true
			m.steps = append(m.steps, -j)
			if len(m.steps) > 8 {
				m.steps = m.steps[len(m.steps)-8:]
			}
			m.lastStep, m.stepCount = -j, m.stepCount+1
		}
		if !ok {
			jumps[i] = 1 // marker: unconfirmed
		}
	}
	last := len(segs) - 1
	m.pending = false
	m.lastJump = 0
	if segs[last][0].t == newest.t && last > 0 {
		m.lastJump = jumpOf(segs, last, m.rate)
	}
	for last > 0 && jumps[last] == 1 { // unconfirmed jump down: keep the line before it
		// Card #149: walk back over every unconfirmed one (two late OPEN events, 300 then 600 ms late).
		m.pending = true
		last--
	}
	m.seg = slices.Clone(tail(segs[last]))
	m.floorSeg, m.floorStep = nil, 0
	if len(segs[last]) == 1 && last > 0 && jumps[last] < 0 && haveKnown && !m.noStepFloor {
		// Card #149: the first opening after a step back is the whole line; if that OPEN event came late, the
		// line is low by its delay. The line before the step less the known step is a floor: bids early when the
		// real step was larger, never later than the opening alone.
		m.floorSeg, m.floorStep = slices.Clone(tail(segs[last-1])), known
	}
	m.dateStep, m.anch, m.anchKind = false, nil, 0

	// A confirmed step in the window keeps the model on (a stepped but steady clock: the old median would take
	// ~8 rounds to follow a step), on an unsteady clock only: a real step makes the Date bounds restart, while two
	// late OPEN events in a row on a steady clock would otherwise read as a step and make one bid late.
	if !m.on && unsteady {
		for _, x := range m.samples {
			if m.stepSeen[x.t] {
				m.on = true
				break
			}
		}
	}
	for t := range m.confirmed {
		if t < m.samples[0].t {
			delete(m.confirmed, t)
		}
	}
	for t := range m.stepSeen {
		if t < m.samples[0].t {
			delete(m.stepSeen, t)
		}
	}
}

// provisional: the model is on on thin evidence: one rising pair, or a confirmed step while the openings do not
// show a flat clock (fewer than 4 pairs, or a drift that is not significant). Card #149.
func (m *driftModel) provisional() bool {
	if m.sig {
		return m.pairs < 2
	}
	return m.pairs < 4 || math.Abs(m.rawRate) >= driftMinRate
}

// levelAt is the model's offset (without the one-way trip) at local time t.
func (m *driftModel) levelAt(t int64) int64 {
	if m.anch != nil {
		return m.anch.off + int64(math.Round(m.rate*float64(t-m.anch.t)))
	}
	if len(m.seg) == 0 {
		return 0
	}
	if m.floorSeg != nil {
		return max(lineAt(m.seg, m.rate, t), lineAt(m.floorSeg, m.rate, t)-m.floorStep)
	}
	return lineAt(m.seg, m.rate, t)
}

// spread is the half-range of the segment's openings projected to the newest one (at least the broadcast lag).
func (m *driftModel) spread() int64 {
	if len(m.seg) == 0 {
		return openBroadcastLagMs
	}
	t := m.seg[len(m.seg)-1].t
	lo, hi := int64(math.MaxInt64), int64(math.MinInt64)
	for _, x := range m.seg {
		p := x.off + int64(math.Round(m.rate*float64(t-x.t)))
		lo, hi = min(lo, p), max(hi, p)
	}
	return max((hi-lo)/2, openBroadcastLagMs)
}

// knownStep is the median confirmed step size, if any.
func (m *driftModel) knownStep() (int64, bool) {
	if len(m.steps) == 0 {
		return 0, false
	}
	return median(m.steps), true
}

// observeDrift checks one HTTP response's Date bounds [lo, hi] (offset at some instant in [sent, recv])
// against the model (see the package comment above). Caller holds mu.
func (c *Clock) observeDrift(sentMs, recvMs, lo, hi int64) {
	m := &c.dm
	if c.NoDrift || c.NoClamp || !m.on || len(m.seg) == 0 {
		return // NoClamp: the Date header may come from another clock than the stream's (runbook S8)
	}
	mid := (sentMs + recvMs) / 2
	ow := c.oneWay()
	pred := m.levelAt(mid) + ow
	switch {
	case lo > pred+dateRaiseTolMs: // the server is ahead of the line: a forward jump, or the line is low
		// The line is low by a little (a slower broadcast than openBroadcastLagMs, jitter): up to lo, as before
		// #149 (closer to the truth, never past it). Card #149: a forward jump (lo above the line by more than a
		// step tolerance) goes up to the hard upper bound (the truth is in [lo, hi], lo up to ~1 s below it: late);
		// not for small gaps, where hi (up to ~1 s above the truth) made the next header read as a step back and
		// put whole rounds ~0.5 s early on the real engine (rehearsal sim#9521). Clock.DateRaiseLo: lo always.
		up := lo
		if lo > pred+dateStepTolMs && !c.DateRaiseLo {
			up = hi
		}
		m.anch, m.anchKind = &openSample{mid, up - ow}, 1
	case hi < pred-dateStepTolMs: // the server is behind the line: a step back since the last opening
		if c.NoDateSteps {
			return
		}
		m.dateStep = true
		guess := hi // the true offset is at most hi: never later than the truth
		if s, ok := m.knownStep(); ok && c.StepKnown {
			// Before #149: the old line minus the known step (later bids, but late when the real step is smaller
			// than the known one, or when the line is high because the drift stopped).
			guess = min(hi, max(lo, pred-s+c.stepSafety()))
		}
		m.anch, m.anchKind = &openSample{mid, guess - ow}, 2
	case m.anch != nil && hi < pred && !c.StepKnown && !c.DateRaiseLo:
		// Card #149: a Date-header line is tightened by every later upper bound below it (each one holds the truth).
		m.anch = &openSample{mid, hi - ow}
	}
}

// stepSafety is Clock.StepSafetyMs: 0 = the default, < 0 = none.
func (c *Clock) stepSafety() int64 {
	switch {
	case c.StepSafetyMs < 0:
		return 0
	case c.StepSafetyMs == 0:
		return stepSafetyMs
	}
	return c.StepSafetyMs
}

// DriftInfo is the drift model's state for the log: rate in ppm (45,000 = the server gains 45 ms per second),
// whether it drives the estimate, the pairs the rate rests on, confirmed steps (count, newest size), the
// newest opening's jump off the line, whether that jump is still unconfirmed, and the Date-header correction
// in force (0 none, 1 raised, 2 lowered).
func (c *Clock) DriftInfo() map[string]int64 {
	c.mu.Lock()
	defer c.mu.Unlock()
	m := &c.dm
	b := func(v bool) int64 {
		if v {
			return 1
		}
		return 0
	}
	return map[string]int64{"driftPpm": int64(math.Round(m.rawRate * 1e6)), "model": b(m.on), "pairs": int64(m.pairs),
		"steps": int64(m.stepCount), "step": m.lastStep, "jump": m.lastJump, "pending": b(m.pending),
		"anch": m.anchKind, "restarts": int64(len(c.restarts)), "sig": b(m.sig),
		"prov": b(m.on && m.provisional() && !c.NoUnsteadyFloor), "src": c.src} // card #149
}

// DriftOn reports whether the drift model drives the estimate.
func (c *Clock) DriftOn() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.dm.on
}

// DateRestarts is how many times the Date-header bounds became inconsistent (and restarted) in the last
// windowMs: never on a steady clock, every few seconds on the drifting scrimmage host.
func (c *Clock) DateRestarts(nowMs, windowMs int64) int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.restartsSince(nowMs - windowMs)
}

// restartsSince counts the Date-bound restarts at or after local ms t (the small ones only when there are
// weakRestarts of them: card #149). Caller holds mu.
func (c *Clock) restartsSince(t int64) int {
	n, w := 0, 0
	for _, x := range c.restarts {
		if x >= t {
			n++
		}
	}
	for _, x := range c.weak {
		if x >= t {
			w++
		}
	}
	if w >= weakRestarts {
		n += w
	}
	return n
}

// driftRate estimates the drift rate (server ms per local ms, minus 1) from consecutive openings: the median
// slope of the pairs on one line (|offset change - rate x dt| <= stepMinMs), the number of those pairs, and
// whether it is significant enough to switch the model on (with few pairs only on an unsteady clock).
func driftRate(s []openSample, unsteady, clusterSearch bool) (rate float64, n int, sig bool) {
	type pair struct {
		g      float64
		dt, do int64
		i      int // the pair is openings i-1, i
	}
	var ps []pair
	for i := 1; i < len(s); i++ {
		dt := s[i].t - s[i-1].t
		if dt < driftMinDtMs || dt > driftMaxDtMs {
			continue
		}
		do := s[i].off - s[i-1].off
		ps = append(ps, pair{float64(do) / float64(dt), dt, do, i})
	}
	if len(ps) == 0 {
		return 0, 0, false
	}
	inliers := func(r float64) []pair {
		var in []pair
		for _, p := range ps {
			if e := float64(p.do) - r*float64(p.dt); e <= stepMinMs && e >= -stepMinMs {
				in = append(in, p)
			}
		}
		return in
	}
	slopes := func(in []pair) []float64 {
		g := make([]float64, len(in))
		for i, p := range in {
			g[i] = p.g
		}
		return g
	}
	all := slopes(ps)
	r := medianF(all)
	best := inliers(r)
	if clusterSearch {
		// Card #149: every pair's slope is a candidate; of the lines that carry at least 40 % of the pairs (a step
		// every 2 rounds makes half the pairs step pairs), the steepest (a rising rate only makes bids earlier;
		// the median-or-steepest search before took the step line when steps were every 2 rounds).
		need := max(1, int(math.Ceil(0.4*float64(len(ps)))))
		var bestR, steepR float64
		var steep []pair // fallback when no line carries 40 %: the steepest with 2+ pairs (bids early)
		best = nil
		for _, cand := range append(all, r) {
			in := inliers(cand)
			if len(in) == 0 {
				continue
			}
			m := medianF(slopes(in))
			if len(in) >= 2 && (steep == nil || m > steepR) {
				steep, steepR = in, m
			}
			if len(in) < need {
				continue
			}
			if best == nil || m > bestR+1e-9 || math.Abs(m-bestR) <= 1e-9 && len(in) > len(best) {
				best, bestR = in, m
			}
		}
		if best == nil {
			best = steep
		}
	} else if hi := slices.Max(all); hi != r {
		// Before #149. Few pairs, one of them a step: the median sits between the clusters. The steepest pair is
		// then the guess (a rising rate only makes bids earlier).
		if alt := inliers(hi); len(alt) > len(best) || len(alt) == len(best) && len(alt) > 0 && medianF(slopes(alt)) > medianF(slopes(best)) {
			best = alt
		}
	}
	if len(best) == 0 {
		return 0, 0, false
	}
	r = medianF(slopes(best))
	if again := inliers(r); len(again) > 0 {
		best = again
		r = medianF(slopes(best))
	}
	r = max(-maxDriftRate, min(maxDriftRate, r)) // card #149: LocalAt divides by 1 + rate
	n = len(best)
	g := slopes(best)
	switch {
	case n == 1:
		sig = unsteady && r >= 2*driftOnRate // provisional, and only when it makes bids earlier
	default:
		a, b := g[n-2], g[n-1] // the two most recent pairs on the line
		sig = unsteady && (a >= driftOnRate && b >= driftOnRate || a <= -driftOnRate && b <= -driftOnRate)
		if sig && a < 0 && clusterSearch {
			// Card #149: a falling rate (bids later) needs two adjacent agreeing pairs (sharing an opening): with a
			// step every 2 rounds, every other pair is a step pair, and two of three make a falling line.
			sig = false
			for k := 1; k < n && !sig; k++ {
				sig = best[k].i == best[k-1].i+1 && g[k-1] <= -driftOnRate && g[k] <= -driftOnRate
			}
		}
		if !sig && n >= 4 && math.Abs(r) >= driftMinRate {
			dev := make([]float64, n)
			for i, x := range g {
				dev[i] = math.Abs(x - r)
			}
			se := 1.4826 * medianF(dev) / math.Sqrt(float64(n))
			sig = math.Abs(r) >= 3*se
		}
	}
	return r, n, sig
}

// dropOutliers removes openings off the line between two neighbours that are on it (a late OPEN event).
func dropOutliers(s []openSample, rate float64) []openSample {
	if len(s) < 3 {
		return s
	}
	off := func(a, b openSample) int64 { return b.off - (a.off + int64(math.Round(rate*float64(b.t-a.t)))) }
	out := []openSample{s[0]}
	for i := 1; i < len(s)-1; i++ {
		p, x, nx := out[len(out)-1], s[i], s[i+1]
		if j := off(p, x); (j > stepMinMs || j < -stepMinMs) && abs64(off(p, nx)) <= stepMinMs {
			continue
		}
		out = append(out, x)
	}
	return append(out, s[len(s)-1])
}

// tail is the last segKeep openings of a segment (the ones a line is drawn from: older ones carry more of the
// rate's error).
func tail(seg []openSample) []openSample {
	if len(seg) > segKeep {
		return seg[len(seg)-segKeep:]
	}
	return seg
}

// jumpOf is segment i's first opening minus the line of segment i-1.
func jumpOf(segs [][]openSample, i int, rate float64) int64 {
	x := segs[i][0]
	return x.off - lineAt(tail(segs[i-1]), rate, x.t)
}

// lineAt is the highest of the openings projected to local time t at the given rate.
func lineAt(seg []openSample, rate float64, t int64) int64 {
	best := int64(math.MinInt64)
	for _, x := range seg {
		best = max(best, x.off+int64(math.Round(rate*float64(t-x.t))))
	}
	return best
}

func medianF(xs []float64) float64 {
	s := slices.Clone(xs)
	slices.Sort(s)
	n := len(s)
	if n%2 == 1 {
		return s[n/2]
	}
	return (s[n/2-1] + s[n/2]) / 2
}

func abs64(x int64) int64 {
	if x < 0 {
		return -x
	}
	return x
}
