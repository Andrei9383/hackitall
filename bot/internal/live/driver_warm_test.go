package live

import (
	"testing"
	"time"

	"hackitall/bot/internal/core"
)

// Card #65, task 2: a cheap GET warms the REST connection ~600 ms before a bid wake-up.

func TestWarmBeforeWake(t *testing.T) {
	s := newSlowServer()
	st := &sniper{bidAfter: 900}
	d, ctx := newSlowDriver(t, s, st)
	auctionDriver(t, d)
	d.clock.opens = []int64{0}
	now := time.Now()
	d.handleEvent(ctx, auctionEv(1, "A", "OPEN", now.UnixMilli()+10_000, now))
	if d.wakeAt == 0 || d.warmAt.IsZero() {
		t.Fatalf("no warm-up planned (wake %d)", d.wakeAt)
	}
	if lead := time.UnixMilli(d.wakeAt).Sub(d.warmAt); lead < warmLead-20*time.Millisecond || lead > warmLead+20*time.Millisecond {
		t.Fatalf("warm-up %v before the wake-up, want %v", lead, warmLead)
	}
	before := s.hit("/teams/me")
	for time.Now().Before(d.warmAt) {
		time.Sleep(5 * time.Millisecond)
	}
	d.handleTimers(ctx)
	select {
	case a := <-d.asyncCh:
		if a.kind != asyncWarm || a.err != nil {
			t.Fatalf("answer %+v", a)
		}
		d.onAsync(ctx, a)
	case <-time.After(2 * time.Second):
		t.Fatal("no warm-up sent")
	}
	if s.hit("/teams/me") != before+1 {
		t.Fatalf("GET /teams/me %d -> %d", before, s.hit("/teams/me"))
	}
	// The same wake-up asked again (every call returns it): no second warm-up.
	d.handleEvent(ctx, auctionEv(1, "A", "OPEN", now.UnixMilli()+10_000, now))
	if !d.warmAt.IsZero() {
		t.Fatal("a second warm-up for the same wake-up")
	}
	// A wake-up closer than warmMinLead: none (it would race the bid).
	d.warmFor = 0
	d.lastWarm = time.Time{}
	d.wakeAt = d.clock.Now() + 200
	d.scheduleWarm()
	if !d.warmAt.IsZero() {
		t.Fatal("warm-up planned 200 ms before a wake-up")
	}
	// Not outside the auction.
	d.wakeAt = d.clock.Now() + 2000
	d.w.Phase = core.Playing
	d.scheduleWarm()
	if !d.warmAt.IsZero() {
		t.Fatal("warm-up planned while playing")
	}
}

// The wake-up moves closer than warmMinLead (a quick retry bid): the warm-up planned for the old wake-up is
// dropped, not sent right next to the new bid.
func TestWarmDroppedWhenWakeMoves(t *testing.T) {
	s := newSlowServer()
	d, ctx := newSlowDriver(t, s, &recStrategy{})
	auctionDriver(t, d)
	d.clock.opens = []int64{0}
	d.wakeAt = d.clock.Now() + 700
	d.scheduleWarm()
	if d.warmAt.IsZero() {
		t.Fatal("no warm-up planned 700 ms before a wake-up")
	}
	stale := d.warmAt // ~100 ms from now
	d.wakeAt = d.clock.Now() + 340
	d.scheduleWarm()
	if !d.warmAt.IsZero() {
		t.Fatalf("warm-up for the old wake-up still planned (%v from now) with the bid 340 ms away", time.Until(d.warmAt))
	}
	time.Sleep(time.Until(stale.Add(60 * time.Millisecond))) // past the old warm-up, before the new wake-up
	before := s.hit("/teams/me")
	d.handleTimers(ctx)
	time.Sleep(50 * time.Millisecond)
	if n := s.hit("/teams/me"); n != before || d.asyncBusy[asyncWarm] {
		t.Fatalf("a stale warm-up was sent (GET /teams/me %d -> %d)", before, n)
	}
	// No wake-up any more (or not in the auction): nothing stays planned either.
	d.wakeAt = d.clock.Now() + 1000
	d.scheduleWarm()
	d.wakeAt = 0
	d.scheduleWarm()
	if !d.warmAt.IsZero() {
		t.Fatal("warm-up kept with no wake-up")
	}
}
