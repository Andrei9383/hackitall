package live

import (
	"math"
	"slices"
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
	StepSafetyMs  int64 // a step back found by a Date header is applied this much short: 0 = default 100 ms, < 0 = none
	// UnsteadyMarginMs: before the drift model can decide (fewer than unsteadyOpens fresh openings), while the
	// Date-header bounds keep restarting (the server clock moves against ours), the estimate runs this much
	// ahead, and never below the newest Date header's upper bound: the first rounds' bids land early instead of
	// ~300 ms late on the drifting host.
	UnsteadyMarginMs int64
	dm               driftModel
	restarts         []int64      // local ms of the last Date-bound restarts (inconsistent intervals)
	lastHi           int64        // the newest Date header's own upper bound on the offset
	nowFn            func() int64 // local epoch ms (tests); nil = time.Now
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
	c.lastHi = hi
	c.observeDrift(sentMs, recvMs, lo, hi) // card #137 (no-op while the drift model is off)
	if !c.have {
		c.lo, c.hi, c.have = lo, hi, true
		return
	}
	nlo, nhi := max64(c.lo, lo), min64(c.hi, hi)
	if nlo > nhi {
		c.lo, c.hi = lo, hi // inconsistent: the clocks moved, start over
		c.restarts = append(c.restarts, recvMs)
		if len(c.restarts) > maxRestarts {
			c.restarts = c.restarts[len(c.restarts)-maxRestarts:]
		}
		return
	}
	c.lo, c.hi = nlo, nhi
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
	if !c.NoDrift { // card #137: every fresh opening, before the filters below
		t := localRecv.UnixMilli()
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
		return c.dm.levelAt(nowMs) + c.oneWay() + c.DriftMarginMs
	}
	off := c.steadyOffset()
	if m := c.unsteadyMargin(nowMs); m > 0 {
		// The Date intersection lags a clock that gains (its upper bound is the oldest sample's): never below the
		// newest Date header's own upper bound, so the first rounds' bids land early, not late.
		off = max(off+m, c.lastHi)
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
