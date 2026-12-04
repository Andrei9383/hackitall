package live

import (
	"sync"
	"time"
)

// Clock estimates the server clock from HTTP Date headers (1 s resolution).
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
}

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

// Offset is the estimated server - local clock, in ms (0 until a response arrived).
func (c *Clock) Offset() int64 {
	c.mu.Lock()
	defer c.mu.Unlock()
	if !c.have {
		return 0
	}
	return (c.lo + c.hi) / 2
}

// Uncertainty is the half-width of the offset interval.
func (c *Clock) Uncertainty() int64 {
	c.mu.Lock()
	defer c.mu.Unlock()
	if !c.have {
		return -1
	}
	return (c.hi - c.lo) / 2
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
