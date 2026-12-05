package live

import (
	"math"
	"slices"
	"sync"
)

// Bid timing on the real engine (card #97). The server runs every write under one fair lock
// (GameLifecycle.java) and checks the round deadline after the wait (AuctionService.placeBid): a bid that
// queues behind other teams' writes near the deadline can come back ROUND_EXPIRED although it was sent in
// time. The sim has no such queue. Each bid's round trip, how long before the deadline it went out and how
// long before it the answer came back are logged with the bid (action records, "timing") and summed up once
// per auction (driver record "bidstats", and one log line for the operator), so round 1 on Sunday tells
// whether the snipe lead needs a margin before rounds 2 and 3 (team/reports/2026-12-05-97-sunday-defenses.md).

// bidTiming is one bid as the worker sent it. Server times are the driver's estimate of the server clock.
type bidTiming struct {
	SentMs    int64  `json:"sentMs"`    // local epoch ms when the request went out
	SrvSentMs int64  `json:"srvSentMs"` // estimated server clock at that instant
	RttMs     int64  `json:"rttMs"`     // request to answer, local clock
	EndsAtMs  int64  `json:"endsAtMs"`  // the round's deadline (server clock); 0 = unknown
	LeadMs    int64  `json:"leadMs"`    // EndsAtMs - SrvSentMs: how long before the deadline it went out
	LeftMs    int64  `json:"leftMs"`    // LeadMs - RttMs: how long before the deadline the answer came back
	Code      string `json:"code"`      // "OK" or the refusal code
}

// lateLeadMs: bids sent this close to the deadline are the snipes (spice's decisive bid goes out ~175 ms +
// 1.5 x one-way before it; everything earlier is answerable by the field and not timing-critical).
const lateLeadMs = 500

// bidGuardMs: the landing margin the decision rule keeps (the clock error at the server is ~10-25 ms).
const bidGuardMs = 25

// bidBook collects the bids of one game. The loop records the deadlines (setEnd), the worker the bids (add).
type bidBook struct {
	mu       sync.Mutex
	ends     map[int64]int64
	rows     []bidTiming
	reported bool
}

func newBidBook() *bidBook { return &bidBook{ends: map[int64]int64{}} }

func (b *bidBook) setEnd(round, endsAt int64) {
	if endsAt <= 0 {
		return
	}
	b.mu.Lock()
	b.ends[round] = endsAt
	b.mu.Unlock()
}

// add completes and stores one bid; it returns the completed timing for the action log.
func (b *bidBook) add(round int64, t bidTiming) bidTiming {
	b.mu.Lock()
	defer b.mu.Unlock()
	if e := b.ends[round]; e > 0 {
		t.EndsAtMs = e
		t.LeadMs = e - t.SrvSentMs
		t.LeftMs = t.LeadMs - t.RttMs
	}
	b.rows = append(b.rows, t)
	return t
}

// takeReport returns the auction's summary once (nil when already reported or no bid was sent).
func (b *bidBook) takeReport() *bidSummary {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.reported || len(b.rows) == 0 {
		return nil
	}
	b.reported = true
	s := summarizeBids(b.rows)
	return &s
}

// bidSummary is what the operator reads after round 1 (see the decision rule on ShiftMs).
type bidSummary struct {
	Bids     int            `json:"bids"`
	Codes    map[string]int `json:"codes"`
	RttP50   int64          `json:"rttP50"`
	RttP95   int64          `json:"rttP95"`
	RttMax   int64          `json:"rttMax"`
	OneWayMs int64          `json:"oneWayMs"` // half the 10th-percentile round trip: the trip without queueing
	Late     int            `json:"late"`     // bids sent at most lateLeadMs before the deadline
	LateP50  int64          `json:"lateRttP50"`
	LateP95  int64          `json:"lateRttP95"`
	LateMax  int64          `json:"lateRttMax"`
	LeadP50  int64          `json:"leadP50"`  // late bids: how long before the deadline they went out
	MarginP5 int64          `json:"marginP5"` // late bids: estimated landing margin, 5th percentile
	MinLeft  int64          `json:"minLeft"`  // late bids: least time left when an answer came back
	Expired  int            `json:"expired"`  // ROUND_EXPIRED answers (any bid)
	LateExp  int            `json:"lateExpired"`
	// ShiftMs is the decision rule: how much earlier the snipe must go out so that the 5th-percentile late
	// bid still lands bidGuardMs before the deadline. The landing margin of one bid is LeadMs - (RttMs -
	// OneWayMs): it went out LeadMs before the deadline and reached the lock and the deadline check after the
	// one-way trip plus the queue wait (round trip - one-way). 0 = keep hiddenTargetMs. Raise hiddenTargetMs
	// by at most this, rounded up to 5 ms; never past 230 ms total (a bid that lands before the last
	// answerable broadcast, ~250 ms before the deadline, costs 18-22 % in the sim, card #79).
	ShiftMs int64 `json:"shiftMs"`
}

func summarizeBids(rows []bidTiming) bidSummary {
	s := bidSummary{Bids: len(rows), Codes: map[string]int{}, MinLeft: math.MaxInt64}
	var rtt, late, lead []int64
	for _, r := range rows {
		s.Codes[r.Code]++
		rtt = append(rtt, r.RttMs)
		if r.Code == "ROUND_EXPIRED" {
			s.Expired++
		}
	}
	s.RttP50, s.RttP95, s.RttMax = pctl(rtt, 50), pctl(rtt, 95), pctl(rtt, 100)
	s.OneWayMs = pctl(rtt, 10) / 2
	var margins []int64
	for _, r := range rows {
		if r.EndsAtMs <= 0 || r.LeadMs > lateLeadMs || r.LeadMs < -lateLeadMs {
			continue
		}
		s.Late++
		late = append(late, r.RttMs)
		lead = append(lead, r.LeadMs)
		margins = append(margins, r.LeadMs-(r.RttMs-s.OneWayMs))
		if r.LeftMs < s.MinLeft {
			s.MinLeft = r.LeftMs
		}
		if r.Code == "ROUND_EXPIRED" {
			s.LateExp++
		}
	}
	if s.Late == 0 {
		s.MinLeft = 0
		return s
	}
	s.LateP50, s.LateP95, s.LateMax = pctl(late, 50), pctl(late, 95), pctl(late, 100)
	s.LeadP50 = pctl(lead, 50)
	s.MarginP5 = pctl(margins, 5)
	if need := bidGuardMs - s.MarginP5; need > 0 {
		s.ShiftMs = (need + 4) / 5 * 5
	}
	return s
}

// pctl is the nearest-rank percentile (p in 0..100) of xs; 0 for none.
func pctl(xs []int64, p int) int64 {
	if len(xs) == 0 {
		return 0
	}
	c := slices.Clone(xs)
	slices.Sort(c)
	k := int(math.Ceil(float64(p)/100*float64(len(c)))) - 1
	return c[min(max(k, 0), len(c)-1)]
}
