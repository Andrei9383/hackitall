package live

import (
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
	if !c.have {
		c.lo, c.hi, c.have = lo, hi, true
		return
	}
	nlo, nhi := max64(c.lo, lo), min64(c.hi, hi)
	if nlo > nhi {
		c.lo, c.hi = lo, hi // inconsistent: the clocks moved, start over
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
	oneWay := int64(0)
	if c.samples > 0 && c.rttMs > 0 {
		oneWay = c.rttMs / 2
	}
	off := start + openBroadcastLagMs + oneWay - localRecv.UnixMilli()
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
func (c *Clock) Now() int64 { return time.Now().UnixMilli() + c.Offset() }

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
