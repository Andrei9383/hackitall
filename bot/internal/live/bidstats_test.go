package live

import "testing"

func TestPctlNearestRank(t *testing.T) {
	xs := []int64{50, 10, 40, 20, 30}
	for _, c := range []struct {
		p    int
		want int64
	}{{0, 10}, {10, 10}, {50, 30}, {95, 50}, {100, 50}} {
		if got := pctl(xs, c.p); got != c.want {
			t.Errorf("pctl(%d) = %d, want %d", c.p, got, c.want)
		}
	}
	if pctl(nil, 50) != 0 {
		t.Error("pctl of nothing should be 0")
	}
}

func TestBidBookFillsLeadAndLeft(t *testing.T) {
	b := newBidBook()
	b.setEnd(7, 10_000)
	got := b.add(7, bidTiming{SrvSentMs: 9_800, RttMs: 30, Code: "OK"})
	if got.EndsAtMs != 10_000 || got.LeadMs != 200 || got.LeftMs != 170 {
		t.Fatalf("timing = %+v, want lead 200 left 170", got)
	}
	unknown := b.add(8, bidTiming{SrvSentMs: 9_800, RttMs: 30, Code: "OK"})
	if unknown.EndsAtMs != 0 || unknown.LeadMs != 0 {
		t.Fatalf("a round without a deadline must stay unknown: %+v", unknown)
	}
	if s := b.takeReport(); s == nil || s.Bids != 2 {
		t.Fatalf("report = %+v", s)
	}
	if b.takeReport() != nil {
		t.Fatal("the report must be taken once per game")
	}
}

// No queueing: every round trip is 20 ms, snipes go out 200 ms before the deadline: margin 190, keep.
func TestSummarizeBidsNoQueue(t *testing.T) {
	var rows []bidTiming
	for i := 0; i < 20; i++ {
		rows = append(rows, bidTiming{RttMs: 20, EndsAtMs: 1, LeadMs: 200, LeftMs: 180, Code: "OK"})
	}
	rows = append(rows, bidTiming{RttMs: 20, EndsAtMs: 1, LeadMs: 4000, LeftMs: 3980, Code: "OK"})
	s := summarizeBids(rows)
	if s.Late != 20 || s.OneWayMs != 10 || s.MarginP5 != 190 || s.ShiftMs != 0 || s.Expired != 0 {
		t.Fatalf("summary = %+v", s)
	}
	if s.MinLeft != 180 || s.LeadP50 != 200 || s.LateP95 != 20 {
		t.Fatalf("summary = %+v", s)
	}
}

// The lock queue near the deadline: the slowest late bids wait 230 ms behind other writes; with a 200 ms lead
// the 5th-percentile margin is 200 - (240 - 10) = -30: shift = 25 - (-30) = 55 ms.
func TestSummarizeBidsQueueAsksForShift(t *testing.T) {
	var rows []bidTiming
	for i := 0; i < 19; i++ {
		rows = append(rows, bidTiming{RttMs: 20, EndsAtMs: 1, LeadMs: 200, LeftMs: 180, Code: "OK"})
	}
	rows = append(rows, bidTiming{RttMs: 240, EndsAtMs: 1, LeadMs: 200, LeftMs: -40, Code: "ROUND_EXPIRED"})
	s := summarizeBids(rows)
	if s.MarginP5 != -30 || s.ShiftMs != 55 || s.LateExp != 1 || s.Expired != 1 || s.MinLeft != -40 {
		t.Fatalf("summary = %+v", s)
	}
}
