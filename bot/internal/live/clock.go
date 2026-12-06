package live

import (
	"fmt"
	"math"
	"slices"
	"strings"
	"sync"
	"time"
)

// Clock estimates the server clock from HTTP Date headers (1 s resolution), refined to milliseconds by the
// auction's round openings (ObserveRoundOpen).
//
// A response with Date D, sent at local s and received at local r, says the server clock was in [D, D+1000)
// at some instant in [s, r]: offset = server - local lies in [D - r, D + 1000 - s]. Intersecting these intervals
// over many responses narrows the offset to tens of milliseconds, because the server's sub-second phase differs
// between responses. If the bounds become inconsistent (clock jump), start over.
type Clock struct {
	mu      sync.Mutex
	lo, hi  int64
	have    bool
	rttMs   int64 // smoothed round trip
	samples int

	opens []int64 // offsets measured at round openings, most recent last (at most maxOpenSamples)

	lastClamp int64 // ms the last round-open sample was (or, with NoClamp, would have been) moved into the bounds
	NoClamp   bool  // keep round-open samples as measured (before card #65); set before the first response

	// Card #137: a server clock that drifts and is stepped (clockdrift.go). Set before the first response.
	NoDrift       bool  // never switch to the drift model (the estimate above, as before card #137)
	DriftMarginMs int64 // with the drift model on, the estimate runs this much ahead (bids land earlier)
	NoDateSteps   bool  // with the drift model on, Date headers never move the estimate later (only earlier)
	StepSafetyMs  int64 // with StepKnown, a step back found by a Date header is applied this much short: 0 = 100 ms, < 0 = none
	// Card #149: fail early on Date-header corrections (every residual error makes bids early, never late). A step
	// back found by a Date header moves the line to that header's upper bound (the truth is at most there);
	// StepKnown = before #149: the old line minus the known step size (+ StepSafetyMs). A Date header above the
	// line raises it to its upper bound; DateRaiseLo = before #149: to its lower bound.
	StepKnown   bool
	DateRaiseLo bool
	// NoUnsteadyFloor: while the Date bounds restart (the server clock moves against ours) and the drift model is
	// off, the estimate is never below the newest Date header's upper bound (card #137 did this for the first
	// rounds only; card #149 for as long as the clock is unsteady). true = first rounds only.
	// UnsteadyMarginMs: before the drift model can decide (fewer than unsteadyOpens fresh openings), while the
	// Date-header bounds keep restarting (the server clock moves against ours), the estimate runs this much
	// ahead, and never below the newest Date header's upper bound: the first rounds' bids land early instead of
	// ~300 ms late on the drifting host.
	UnsteadyMarginMs int64
	NoUnsteadyFloor  bool
	// NoOpenRestart: a round opening above the Date-header intersection (an event cannot arrive before it was
	// sent: the intersection is stale, the server clock moved up) restarts the intersection and counts as a
	// restart (card #149). true = before #149 (the opening is clamped down into the stale bounds).
	NoOpenRestart bool
	// NoStepFloor: card #149's floor under a single-opening segment after a step (the line before it less the
	// known step); true = off.
	NoStepFloor bool
	// NoRestartTol: every Date-bound restart counts as unsteady, however small (before card #149).
	NoRestartTol bool
	src          int64 // where the last estimate came from (srcSteady, ...)
	// Rate137: the drift rate search as card #137 left it (median or steepest pair; no adjacency rule).
	Rate137        bool
	dm             driftModel
	restarts       []int64      // local ms of the last Date-bound restarts (inconsistent intervals)
	lastLo, lastHi int64        // the newest Date header's own bounds on the offset
	since          int64        // local ms the Date intersection [lo, hi] (re)started
	weak           []int64      // local ms of restarts within the slew tolerance (card #149)
	nowFn          func() int64 // local epoch ms (tests); nil = time.Now
}

// newClock149 sets card #149's switches: on = fail early (the defaults); off = the clock as card #137 left it, but
// for three fixes that only act where #137 was wrong (parallel openings, a rate beyond 25 %/s, two unconfirmed
// jumps in a row). revert: a comma list of single switches to put back as #137 had them (--clock-revert).
func newClock149(c *Clock, on bool, revert string) (*Clock, error) {
	if !on {
		revert = "step-known,raise-lo,unsteady-floor,open-restart,step-floor,restart-tol,rate"
	}
	for _, k := range strings.Split(revert, ",") {
		switch strings.TrimSpace(k) {
		case "":
		case "step-known":
			c.StepKnown = true
		case "raise-lo":
			c.DateRaiseLo = true
		case "unsteady-floor":
			c.NoUnsteadyFloor = true
		case "open-restart":
			c.NoOpenRestart = true
		case "step-floor":
			c.NoStepFloor = true
		case "restart-tol":
			c.NoRestartTol = true
		case "rate":
			c.Rate137 = true
		default:
			return nil, fmt.Errorf("--clock-revert: unknown switch %q (step-known, raise-lo, unsteady-floor, "+
				"open-restart, step-floor, restart-tol, rate)", k)
		}
	}
	return c, nil
}

// CheckClockRevert reports whether --clock-revert names only known switches.
func CheckClockRevert(revert string) error {
	_, err := newClock149(&Clock{}, true, revert)
	return err
}

// now is the local clock in epoch ms.
func (c *Clock) now() int64 {
	if c.nowFn != nil {
		return c.nowFn()
	}
	return time.Now().UnixMilli()
}

const (
	// openBroadcastLagMs: the server sends a round's OPEN event in the same auctionTick that opened it, after
	// a few repository calls (SimulationEngine.auctionTick: openNextRound, then getOpenRounds, then the high
	// bid and zone lookups, then broadcastAuction): ~5-20 ms after the round's start instant.
	openBroadcastLagMs = 10
	maxOpenSamples     = 15
	// maxOpenDisagreeMs: a round-open sample this far from the Date-header estimate is not a fresh opening
	// (or the local process stalled): drop it. Date headers alone are right to within 1 s.
	maxOpenDisagreeMs = 1500
	// openAboveTolMs: a round opening this far above the Date intersection (at least the RTT) shows the
	// intersection is stale (card #149); below that it is the one-way estimate's own error.
	openAboveTolMs   = 50
	openAboveCountMs = 250
	// restartTolMs: a Date-bound restart counts (the server clock is not steady) only when the bounds contradict
	// by more than this plus 0.5 ms per second of the intersection's age (card #149): our own clock's NTP slew
	// (<= 0.5 ms/s) lets them narrow to a few ms in a long lobby and then contradicts them by up to that much;
	// the drifting host restarts them every few seconds, by ~0-150 ms per watchdog GET and ~1.4 s at a step.
	restartTolMs = 10
	// weakRestarts: this many restarts within the slew tolerance in unsteadyWindowMs count too (our slew restarts
	// the bounds every ~40 s or more; a drifting server clock every few seconds).
	weakRestarts = 4
)

func (c *Clock) Observe(sentMs, recvMs int64, date time.Time) {
	d := date.UnixMilli()
	lo, hi := d-recvMs, d+1000-sentMs
	c.mu.Lock()
	defer c.mu.Unlock()
	rtt := recvMs - sentMs
	if c.samples == 0 {
		c.rttMs = rtt
	} else {
		c.rttMs = (c.rttMs*7 + rtt) / 8
	}
	c.samples++
	c.lastLo, c.lastHi = lo, hi
	c.observeDrift(sentMs, recvMs, lo, hi) // card #137 (no-op while the drift model is off)
	if !c.have {
		c.lo, c.hi, c.have, c.since = lo, hi, true, recvMs
		return
	}
	nlo, nhi := max64(c.lo, lo), min64(c.hi, hi)
	if nlo > nhi {
		// Card #149: our own clock's NTP slew (<= 0.5 ms/s) contradicts bounds this old by up to that much.
		tol := restartTolMs + (recvMs-c.since)/2000
		if nlo-nhi > tol || c.NoRestartTol {
			c.addRestart(recvMs)
		} else {
			c.addWeak(recvMs)
		}
		c.lo, c.hi, c.since = lo, hi, recvMs // inconsistent: the clocks moved, start over
		return
	}
	c.lo, c.hi = nlo, nhi
}

// addRestart records a restart of the Date-header bounds at local ms t. Caller holds mu.
func (c *Clock) addRestart(t int64) {
	c.restarts = append(c.restarts, t)
	if len(c.restarts) > maxRestarts {
		c.restarts = c.restarts[len(c.restarts)-maxRestarts:]
	}
}

// addWeak records a restart within the slew tolerance (it counts once weakRestarts fall in the window). Caller
// holds mu.
func (c *Clock) addWeak(t int64) {
	c.weak = append(c.weak, t)
	if len(c.weak) > maxRestarts {
		c.weak = c.weak[len(c.weak)-maxRestarts:]
	}
}

// ObserveRoundOpen calibrates the clock on an auction round that has just opened. The server set
// endsAt = start + roundSeconds*1000 with start = its clock when it opened the round, and broadcast the OPEN
// event ~openBroadcastLagMs later; the event reached us one-way-trip (estimated as RTT/2) after that, at local
// time localRecv. So server - local = start + lag + RTT/2 - localRecv, to within ~10 ms, on every round.
//
// The caller must only pass the first OPEN event of a round that opened just now (right after the previous
// round's CLOSED event): a round seen for the first time after a reconnect may have been open for seconds.
// It reports whether the sample was used.
//
// The sample is clamped to the Date-header bounds [lo, hi] (card #65): they hold the true offset whatever the
// delays, while the round-open sample assumes the OPEN event took RTT/2 to reach us. A stream that arrives
// late by a constant D (a proxy that buffers it, a slow relay) would otherwise move every sample, and the
// median, D too low: every snipe D late. Offset clamps the median to the latest (narrowest) bounds as well.
func (c *Clock) ObserveRoundOpen(endsAtMs int64, roundSeconds int, localRecv time.Time) bool {
	if endsAtMs <= 0 || roundSeconds <= 0 || localRecv.IsZero() {
		return false
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	start := endsAtMs - int64(roundSeconds)*1000
	oneWay := c.oneWay()
	off := start + openBroadcastLagMs + oneWay - localRecv.UnixMilli()
	t := localRecv.UnixMilli()
	if above := off - c.hi; !c.NoDrift && !c.NoOpenRestart && c.have && above > max(openAboveTolMs, c.rttMs) {
		// Card #149: above the Date intersection (beyond the one-way estimate's error): the intersection is stale
		// (a server clock that gains, sampled at the same sub-second phase, can keep it consistent but low; our own
		// clock's NTP slew too, by a few tens of ms in a long lobby). Start it over from the newest Date header;
		// by more than openAboveCountMs, count a restart (the server clock is not steady).
		c.lo, c.hi, c.since = c.lastLo, c.lastHi, t
		if above > openAboveCountMs {
			c.addRestart(t)
		} else {
			c.addWeak(t)
		}
	}
	if !c.NoDrift { // card #137: every fresh opening, before the filters below
		c.dm.noStepFloor, c.dm.rate137 = c.NoStepFloor, c.Rate137
		c.dm.open(t, off-oneWay, c.samples == 0 || c.restartsSince(t-unsteadyWindowMs) > 0)
	}
	c.lastClamp = 0
	if c.have {
		mid := (c.lo + c.hi) / 2
		if off-mid > maxOpenDisagreeMs+(c.hi-c.lo)/2 || mid-off > maxOpenDisagreeMs+(c.hi-c.lo)/2 {
			return false
		}
		clamped := min(max(off, c.lo), c.hi)
		c.lastClamp = clamped - off
		if !c.NoClamp {
			off = clamped
		}
	}
	c.opens = append(c.opens, off)
	if len(c.opens) > maxOpenSamples {
		c.opens = c.opens[len(c.opens)-maxOpenSamples:]
	}
	return true
}

// Offset is the estimated server - local clock, in ms (0 until a response arrived): the median of the recent
// round openings (within the Date-header interval) when there are some, else the middle of that interval.
func (c *Clock) Offset() int64 {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.offsetAt(c.now())
}

// offsetAt is Offset at local time nowMs (the time only matters with the drift model on). Caller holds mu.
func (c *Clock) offsetAt(nowMs int64) int64 {
	if c.dm.on {
		off := c.dm.levelAt(nowMs) + c.oneWay() + c.DriftMarginMs
		c.src = srcLine + c.dm.anchKind // 1 line, 2 raised by a Date header, 3 lowered (a step inside the round)
		if c.dm.provisional() && !c.NoUnsteadyFloor {
			// Card #149: on provisionally (one rising pair, or a confirmed step while the rate is unknown: a flat
			// line under a clock that gains): never later than the estimate without the model.
			if f := c.offsetOff(nowMs); f > off {
				off, c.src = f, srcProvFloor
			}
		}
		return off
	}
	off := c.offsetOff(nowMs)
	c.src = srcSteady
	if off != c.steadyOffset() {
		c.src = srcOffFloor
	}
	return off
}

// Where the last estimate came from (DriftInfo "src", logged with each bid; card #149).
const (
	srcSteady    = 0 // model off: the Date bounds / openings
	srcLine      = 1 // the drift line (2, 3: anchored by a Date header, raised / lowered)
	srcProvFloor = 4 // a provisional model floored at the model-off estimate
	srcOffFloor  = 5 // model off, the unsteady margin or the newest Date header's upper bound
)

// offsetOff is the estimate with the drift model off (card #137's first-rounds margin and floor). Caller holds mu.
func (c *Clock) offsetOff(nowMs int64) int64 {
	off := c.steadyOffset()
	if m := c.unsteadyMargin(nowMs); m > 0 {
		// The Date intersection lags a clock that gains (its upper bound is the oldest sample's): never below the
		// newest Date header's own upper bound, so the first rounds' bids land early, not late.
		off = max(off+m, c.lastHi)
	} else if !c.NoDrift && !c.NoUnsteadyFloor && c.have && c.restartsSince(nowMs-unsteadyWindowMs) > 0 {
		// Card #149: the same floor for as long as the clock is unsteady and the model is off (a step period the
		// openings cannot see, a drift that stopped, a model not yet sure): early, never late.
		off = max(off, c.lastHi)
	}
	return off
}

// unsteadyMargin: UnsteadyMarginMs while the model is off, few openings were seen and the Date bounds restarted
// at least once in the last unsteadyWindowMs (never on a steady clock; an NTP step of our own clock costs at most
// the first unsteadyOpens rounds' bids landing early; waiting for a second restart made more first-round bids
// late on the drifting host after a short lobby or a restart mid-auction). Caller holds mu.
func (c *Clock) unsteadyMargin(nowMs int64) int64 {
	if c.NoDrift || c.UnsteadyMarginMs <= 0 || c.dm.count >= unsteadyOpens || c.restartsSince(nowMs-unsteadyWindowMs) < 1 {
		return 0
	}
	return c.UnsteadyMarginMs
}

// steadyOffset is the estimate before card #137. Caller holds mu.
func (c *Clock) steadyOffset() int64 {
	if len(c.opens) > 0 {
		m := median(c.opens)
		if c.have && !c.NoClamp {
			m = min(max(m, c.lo), c.hi)
		}
		return m
	}
	if !c.have {
		return 0
	}
	return (c.lo + c.hi) / 2
}

// LastOpenClamp is how far (ms) the last round-open sample was moved into the Date-header bounds: positive =
// the stream arrived later than RTT/2 after the opening (proxy buffering), negative = earlier.
func (c *Clock) LastOpenClamp() int64 {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.lastClamp
}

// Uncertainty is the half-width of the offset interval (with round openings: the spread of their samples,
// at least the broadcast lag).
func (c *Clock) Uncertainty() int64 {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.dm.on {
		return c.dm.spread()
	}
	if len(c.opens) > 0 {
		m := median(c.opens)
		dev := make([]int64, len(c.opens))
		for i, o := range c.opens {
			dev[i] = max(o-m, m-o)
		}
		return max(median(dev), openBroadcastLagMs)
	}
	if !c.have {
		return -1
	}
	return (c.hi - c.lo) / 2
}

// RoundOpenSamples is the number of round openings the offset is computed from (0 = Date headers only).
func (c *Clock) RoundOpenSamples() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return len(c.opens)
}

func median(xs []int64) int64 {
	s := slices.Clone(xs)
	slices.Sort(s)
	n := len(s)
	if n%2 == 1 {
		return s[n/2]
	}
	return (s[n/2-1] + s[n/2]) / 2
}

func (c *Clock) RTT() int64 {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.rttMs
}

// Now is the estimated server time in epoch ms.
func (c *Clock) Now() int64 {
	now := c.now()
	c.mu.Lock()
	defer c.mu.Unlock()
	return now + c.offsetAt(now)
}

// LocalAt is the local epoch ms at which the server clock is expected to read serverMs: serverMs - Offset()
// on a steady clock; with the drift model on, the offset keeps changing until then (card #137).
func (c *Clock) LocalAt(serverMs int64) int64 {
	now := c.now()
	c.mu.Lock()
	defer c.mu.Unlock()
	off := c.offsetAt(now)
	if !c.dm.on || c.dm.rate == 0 {
		return serverMs - off
	}
	// server(t) = t + off + rate (t - now): solve server(t) = serverMs.
	return now + int64(math.Round(float64(serverMs-now-off)/(1+c.dm.rate)))
}

// oneWay is the estimated one-way trip (RTT/2) once an HTTP response measured it, else 0. Caller holds mu.
func (c *Clock) oneWay() int64 {
	if c.samples > 0 && c.rttMs > 0 {
		return c.rttMs / 2
	}
	return 0
}

func max64(a, b int64) int64 {
	if a > b {
		return a
	}
	return b
}

func min64(a, b int64) int64 {
	if a < b {
		return a
	}
	return b
}
