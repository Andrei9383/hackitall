package live

import (
	"testing"
	"time"
)

// Card #65, task 3: the round-open offset stays within the Date-header bounds.

// A stream that reaches us a constant 200 ms late (a proxy buffering it): every round-open sample says the
// server is 200 ms behind; the Date headers say otherwise. The offset stays within their bounds.
func TestClockClampsDelayedStream(t *testing.T) {
	const off, rtt, sseDelay = int64(1234), int64(40), int64(200)
	c := &Clock{}
	observeDates(c, off, rtt, 40) // many responses: bounds tens of ms wide
	lo, hi := c.lo, c.hi
	if lo > off || hi < off || hi-lo > 100 {
		t.Fatalf("Date bounds [%d, %d] for offset %d", lo, hi, off)
	}
	now := time.Now().UnixMilli()
	for i := range 6 {
		serverOpen := now + int64(i)*10_500 + off
		recv := serverOpen + openBroadcastLagMs + rtt/2 + sseDelay - off
		if !c.ObserveRoundOpen(serverOpen+10_000, 10, time.UnixMilli(recv)) {
			t.Fatalf("sample %d rejected", i)
		}
		if cl := c.LastOpenClamp(); cl <= 0 {
			t.Fatalf("sample %d not clamped up (%d)", i, cl)
		}
	}
	if o := c.Offset(); o < lo || o > hi {
		t.Fatalf("offset %d outside the Date bounds [%d, %d]", o, lo, hi)
	}
	if e := off - c.Offset(); e > hi-lo {
		t.Fatalf("snipes would be %d ms late (stream delay %d, bounds width %d)", e, sseDelay, hi-lo)
	}
}

// With an undelayed stream the samples are inside the bounds: nothing is clamped, the median stays.
func TestClockNoClampWhenConsistent(t *testing.T) {
	const off, rtt = int64(-777), int64(60)
	c := &Clock{}
	observeDates(c, off, rtt, 40)
	now := time.Now().UnixMilli()
	for i, j := range []int64{3, -2, 0, 4, -4} {
		serverOpen := now + int64(i)*10_500 + off
		recv := serverOpen + openBroadcastLagMs + rtt/2 + j - off
		c.ObserveRoundOpen(serverOpen+10_000, 10, time.UnixMilli(recv))
		if cl := c.LastOpenClamp(); cl != 0 && c.lo <= off-j && off-j <= c.hi {
			t.Fatalf("sample %d clamped by %d although inside the bounds", i, cl)
		}
	}
	if e := c.Offset() - off; e < -5 || e > 5 {
		t.Fatalf("offset error %d", e)
	}
}

// NoClamp (--clock-clamp=false): the samples stay as measured, the clamp is still reported.
func TestClockNoClampOption(t *testing.T) {
	const off, rtt, sseDelay = int64(1234), int64(40), int64(200)
	c := &Clock{NoClamp: true}
	observeDates(c, off, rtt, 40)
	now := time.Now().UnixMilli()
	for i := range 5 {
		serverOpen := now + int64(i)*10_500 + off
		recv := serverOpen + openBroadcastLagMs + rtt/2 + sseDelay - off
		c.ObserveRoundOpen(serverOpen+10_000, 10, time.UnixMilli(recv))
	}
	if e := off - c.Offset(); e < sseDelay-5 || e > sseDelay+5 {
		t.Fatalf("offset error %d, want the stream delay %d (unclamped)", e, sseDelay)
	}
	if c.LastOpenClamp() <= 0 {
		t.Fatalf("clamp not reported: %d", c.LastOpenClamp())
	}
}
