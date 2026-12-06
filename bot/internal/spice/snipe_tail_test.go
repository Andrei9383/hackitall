package spice

import (
	"math"
	"math/rand"
	"testing"

	"hackitall/bot/internal/core"
)

// Card #65: tail-aware hidden-window lead (snipeTail) and the broadcast jitter estimate (netStats).

// feedBroadcasts calls observeBroadcast for n auction events per round over rounds rounds, each arriving
// base + U[0, jitter) ms after a poll boundary of the round (plus a per-round clock shift), on the default
// 250 ms grid with the poll interval unknown to the strategy.
func feedBroadcasts(s *Spice, rng *rand.Rand, rounds, n int, base, jitter, shift float64) {
	feedBroadcastsGrid(s, rng, rounds, n, base, jitter, shift, defaultPollMs, 0)
}

// feedBroadcastsGrid: the server polls every grid ms; the strategy is told pollMs (0 = not known).
func feedBroadcastsGrid(s *Spice, rng *rand.Rand, rounds, n int, base, jitter, shift, grid float64, pollMs int64) {
	o := auctionWorld()
	o.Why = core.WhyAuction
	o.Set.RoundSeconds = 10
	o.Set.PollIntervalMs = pollMs
	for r := 0; r < rounds; r++ {
		start := int64(1_000_000 + r*10_000)
		o.Open = []core.Round{{ID: int64(100 + r), StoreID: o.Stores[0].ID, EndsAtMs: start + 10_000, Open: true}}
		for i := 0; i < n; i++ {
			at := float64(start) + float64(i)*grid + base + rng.Float64()*jitter + float64(r)*shift
			o.NowMs = int64(math.Round(at))
			s.observeBroadcast(o)
		}
	}
}

func TestTailJitterEstimate(t *testing.T) {
	for _, tc := range []struct {
		jitter, lo, hi float64
	}{
		{0, 0, 15},
		{10, 0, 25},
		{100, 75, 125},
		{150, 120, 180},
		{400, jitterCapMs, jitterCapMs},
		{1000, jitterCapMs, jitterCapMs},
	} {
		s := mustNew(t, "")
		// A clock re-calibration between rounds (shift 37 ms a round) must not read as jitter.
		feedBroadcasts(s, rand.New(rand.NewSource(1)), 6, 30, 70, tc.jitter, 37)
		got, ok := s.net.jitter(defaultPollMs)
		if !ok || got < tc.lo || got > tc.hi {
			t.Errorf("jitter %.0f: estimate %.1f (ok %v), want [%.0f, %.0f]", tc.jitter, got, ok, tc.lo, tc.hi)
		}
	}
	// Too few events: unknown.
	s := mustNew(t, "")
	feedBroadcasts(s, rand.New(rand.NewSource(1)), 1, 7, 70, 10, 0)
	if _, ok := s.net.jitter(defaultPollMs); ok {
		t.Error("7 events must not give a jitter estimate")
	}
	// Only auction-event calls count.
	s = mustNew(t, "")
	o := auctionWorld()
	o.Why, o.Set.RoundSeconds = core.WhyTimer, 10
	o.Open = []core.Round{{ID: 1, EndsAtMs: 2_000_000, Open: true}}
	o.NowMs = 1_995_000
	s.observeBroadcast(o)
	if s.net.n != 0 {
		t.Error("a timer call is not a broadcast")
	}
}

func TestTailLeadCalmNetworkUnchanged(t *testing.T) {
	// One-way 20-120 ms with a calm network: the card #60 lead (1.5 x one-way + 175) as long as the
	// one-way is at most 110 ms; above, the median arrival is kept 230 ms before the deadline.
	o := auctionWorld()
	o.Set.RoundSeconds = 10
	for oneWay := 20.0; oneWay <= 150; oneWay += 10 {
		s := mustNew(t, "")
		feedBroadcasts(s, rand.New(rand.NewSource(2)), 3, 30, oneWay, 10, 0)
		for i := 0; i < 4; i++ {
			s.net.addRTT(2*oneWay + float64(i))
		}
		s.rttMs = 2*oneWay + 1.5
		old := int64(math.Round(0.75*s.rttMs)) + 175
		want := old
		if c := int64(math.Round(0.5*s.rttMs + 230)); c < want {
			want = c
		}
		if got := s.effectiveSnipeLead(o, 500); got != want {
			t.Errorf("one-way %.0f: lead %d, want %d (card #60: %d)", oneWay, got, want, old)
		}
	}
	// No RTT yet, calm broadcasts: the card #60 prior lead.
	s := mustNew(t, "")
	feedBroadcasts(s, rand.New(rand.NewSource(3)), 3, 30, 60, 10, 0)
	if got := s.effectiveSnipeLead(o, 500); got != 90+175 {
		t.Errorf("calm, no RTT: lead %d, want 265", got)
	}
}

func TestTailLeadJitteryNetworkOnTime(t *testing.T) {
	o := auctionWorld()
	o.Set.RoundSeconds = 10
	// No RTT yet, broadcasts spread over the whole poll period: prior + 0.9 x cap + margin.
	s := mustNew(t, "")
	feedBroadcasts(s, rand.New(rand.NewSource(4)), 3, 30, 60, 400, 0)
	if got, want := s.effectiveSnipeLead(o, 500), int64(60+0.9*jitterCapMs+75); got != want {
		t.Errorf("jittery, no RTT: lead %d, want %d", got, want)
	}
	// With RTT samples (no broadcast jitter known): on time = p90 of RTT/2 + margin, above the hidden lead.
	s = mustNew(t, "")
	for _, r := range []float64{100, 120, 140, 160, 600, 180, 200, 220} {
		s.net.addRTT(r)
	}
	s.rttMs = 160
	if got, want := s.effectiveSnipeLead(o, 500), int64(300+75); got != want {
		t.Errorf("RTT tail: lead %d, want %d", got, want)
	}
	// The ring keeps the last 8 samples.
	for i := 0; i < 8; i++ {
		s.net.addRTT(100)
	}
	if q := s.net.rttQuantile(0.9); q != 100 {
		t.Errorf("ring: p90 %.0f, want 100", q)
	}
	// Uniform jitter J on one-way L: a bid at deadline - lead arrives on time and as often as possible after
	// the last broadcast poll (deadline - 250 ms), for every L and J of the league's stress cells.
	for _, J := range []float64{150, 400} {
		for L := 20.0; L <= 120; L += 50 {
			rng := rand.New(rand.NewSource(int64(J + L)))
			s := mustNew(t, "")
			feedBroadcasts(s, rng, 3, 30, L, J, 0)
			for i := 0; i < 4; i++ {
				rtt := 2*L + rng.Float64()*J + rng.Float64()*J
				s.net.addRTT(rtt)
				if s.rttMs == 0 {
					s.rttMs = rtt
				} else {
					s.rttMs = 0.7*s.rttMs + 0.3*rtt
				}
			}
			lead := float64(s.effectiveSnipeLead(o, 500))
			if late := L + 0.9*J - lead; late > 0 {
				t.Errorf("J %.0f L %.0f: lead %.0f is late for the top 10%% of one-way delays", J, L, lead)
			}
		}
	}
}

func TestTailLeadOffIsCard60(t *testing.T) {
	o := auctionWorld()
	o.Set.RoundSeconds = 10
	s := mustNew(t, `{"snipeTailLead": false}`)
	feedBroadcasts(s, rand.New(rand.NewSource(5)), 3, 30, 60, 400, 0)
	if got := s.effectiveSnipeLead(o, 500); got != 90+175 {
		t.Errorf("off: lead %d, want 265", got)
	}
	off := parseFile(t, "../../params/snipe-tail-off.json")
	want := DefaultParams()
	want.SnipeTailLead = false
	if off != want {
		t.Fatalf("snipe-tail-off.json is not the defaults with snipeTailLead off: %+v", off)
	}
	if _, err := ParseParams([]byte(`{"snipeTailMarginMs": -1}`)); err == nil {
		t.Error("a negative margin must be refused")
	}
}

// The poll period comes from the game's settings (auctionSettings.pollIntervalMs): on a 100 ms grid a calm
// network reads as calm (it read as spread over a 250 ms period: the 400 ms cap, a lead of ~435 ms), and the
// lead stays card #60's.
func TestTailLeadPollPeriod(t *testing.T) {
	for _, tc := range []struct {
		grid, jitter, lo, hi float64
	}{
		{100, 0, 0, 8},
		{100, 40, 25, 55},
		{125, 0, 0, 10},
		{200, 10, 0, 25},
		{500, 150, 120, 180},
	} {
		s := mustNew(t, "")
		feedBroadcastsGrid(s, rand.New(rand.NewSource(7)), 6, 30, 70, tc.jitter, 37, tc.grid, int64(tc.grid))
		got, ok := s.net.jitter(tc.grid)
		if !ok || got < tc.lo || got > tc.hi {
			t.Errorf("grid %.0f jitter %.0f: estimate %.1f (ok %v), want [%.0f, %.0f]", tc.grid, tc.jitter, got, ok, tc.lo, tc.hi)
		}
	}
	o := auctionWorld()
	o.Set.RoundSeconds = 10
	o.Set.PollIntervalMs = 100
	for oneWay := 20.0; oneWay <= 110; oneWay += 30 {
		s := mustNew(t, "")
		feedBroadcastsGrid(s, rand.New(rand.NewSource(8)), 3, 30, oneWay, 5, 0, 100, 100)
		if jit, ok := s.net.jitter(100); !ok || jit > 10 {
			t.Fatalf("one-way %.0f: calm 100 ms grid read as jitter %.1f (ok %v)", oneWay, jit, ok)
		}
		for i := 0; i < 4; i++ {
			s.net.addRTT(2*oneWay + float64(i))
		}
		s.rttMs = 2*oneWay + 1.5
		card60 := int64(math.Round(0.75*s.rttMs)) + 175
		if got := s.effectiveSnipeLead(o, 500); got != card60 {
			t.Errorf("100 ms poll, one-way %.0f: lead %d, want card #60's %d", oneWay, got, card60)
		}
	}
	// The bug this fixes: the same calm 100 ms grid taken mod 250 looks spread over the period.
	s := mustNew(t, "")
	feedBroadcastsGrid(s, rand.New(rand.NewSource(8)), 3, 30, 60, 5, 0, 100, 0)
	if jit, _ := s.net.jitter(defaultPollMs); jit < 300 {
		t.Errorf("100 ms grid read mod 250: jitter %.1f, expected the spread cap", jit)
	}
	// A period change (another game's settings) starts the phase sums over; no estimate for another period.
	s = mustNew(t, "")
	feedBroadcastsGrid(s, rand.New(rand.NewSource(9)), 3, 30, 60, 0, 0, 250, 250)
	if _, ok := s.net.jitter(100); ok {
		t.Error("an estimate taken on a 250 ms grid answered for a 100 ms one")
	}
	feedBroadcastsGrid(s, rand.New(rand.NewSource(9)), 1, 3, 60, 0, 0, 100, 100)
	if s.net.period != 100 || s.net.den != 0 || s.net.n != 3 {
		t.Errorf("period change: period %.0f, den %.0f, n %d: sums not restarted", s.net.period, s.net.den, s.net.n)
	}
}

// Card #137: with SnipeMissWindow, accepted bids sent before their snipe window do not clear late misses; the
// failsafe counts the misses among the last SnipeMissWindow snipe results (here 2 of the last 6).
func TestSnipeMissWindow(t *testing.T) {
	o := auctionWorld()
	o.Set.RoundSeconds = 10
	res := func(s *Spice, id int64, snipe bool, code string) {
		s.bids[id] = &bidState{sentAtMs: 1000, endsAtMs: 10_000, pending: true, amount: 500, snipe: snipe}
		o.NowMs = 1040
		s.bidResult(o, core.Result{Action: core.Action{Kind: core.Bid, Round: id}, OK: code == "", Code: code})
	}
	s := mustNew(t, "")
	if s.p.SnipeMissWindow != 6 {
		t.Fatalf("default snipeMissWindow %d, want 6", s.p.SnipeMissWindow)
	}
	ref := mustNew(t, "") // the lead without misses, after the same 40 ms bid RTTs
	res(ref, 99, true, "")
	base := ref.hiddenSnipeLead(o)
	// The scrimmage pattern: late, early bid OK, late, early bid OK: the failsafe now fires.
	res(s, 1, true, "ROUND_EXPIRED")
	res(s, 2, false, "")
	res(s, 3, true, "ROUND_EXPIRED")
	res(s, 4, false, "")
	if s.snipeMisses != 2 || s.hiddenSnipeLead(o) != base+150 {
		t.Fatalf("misses %d lead %d, want 2 and %d", s.snipeMisses, s.hiddenSnipeLead(o), base+150)
	}
	// One snipe on time keeps them (2 of the last 3); four more push the first miss out of the window.
	res(s, 5, true, "")
	if s.snipeMisses != 2 {
		t.Fatalf("a snipe on time cleared the window: misses %d", s.snipeMisses)
	}
	for id := int64(6); id <= 9; id++ {
		res(s, id, true, "")
	}
	if s.snipeMisses != 1 || s.hiddenSnipeLead(o) != base {
		t.Fatalf("after 5 snipes on time: misses %d lead %d, want 1 and %d", s.snipeMisses, s.hiddenSnipeLead(o), base)
	}
	// Card #149: a snipe refused with BID_TOO_LOW arrived on time (the engine checks the deadline first): it
	// counts as on time; a non-snipe one changes nothing.
	s = mustNew(t, "")
	res(s, 1, true, "ROUND_EXPIRED")
	res(s, 2, true, "ROUND_EXPIRED")
	if s.snipeMisses != 2 {
		t.Fatalf("two misses: %d", s.snipeMisses)
	}
	res(s, 3, false, "BID_TOO_LOW")
	if len(s.snipeHist) != 2 {
		t.Fatalf("a non-snipe BID_TOO_LOW entered the window: %v", s.snipeHist)
	}
	for id := int64(4); id <= 8; id++ {
		res(s, id, true, "BID_TOO_LOW")
	}
	if s.snipeMisses != 1 {
		t.Fatalf("after 5 snipes refused BID_TOO_LOW (on time): misses %d, want 1", s.snipeMisses)
	}
	// Window 0: as before card #137 (any accepted bid clears the consecutive misses).
	s = mustNew(t, `{"snipeMissWindow": 0}`)
	res(s, 1, true, "ROUND_EXPIRED")
	res(s, 2, false, "")
	res(s, 3, true, "ROUND_EXPIRED")
	if s.snipeMisses != 1 {
		t.Fatalf("window 0: misses %d, want 1", s.snipeMisses)
	}
}

// Card #137: the bid sent at the snipe time is marked as a snipe; the insurance bid is not.
func TestSnipeMarked(t *testing.T) {
	s := mustNew(t, `{"earlyBidFrac": 0.3}`)
	o := auctionWorld()
	o.Set.RoundSeconds = 10
	o.Why = core.WhyAuction
	end := int64(2_000_000)
	o.Open = []core.Round{{ID: 7, StoreID: o.Stores[0].ID, EndsAtMs: end, Open: true}}
	o.NowMs = end - 9_000
	acts, _ := s.Act(o)
	if b := s.bids[7]; len(acts) == 0 || b == nil || !b.pending || b.snipe {
		t.Fatalf("insurance bid: acts %v state %+v", acts, s.bids[7])
	}
	s.bidResult(o, core.Result{Action: core.Action{Kind: core.Bid, Round: 7}, OK: true})
	o.NowMs = end - 100
	o.Open[0].HighBid, o.Open[0].Leader = s.bids[7].amount+50, "rival"
	acts, _ = s.Act(o)
	if b := s.bids[7]; len(acts) == 0 || !b.pending || !b.snipe {
		t.Fatalf("snipe: acts %v state %+v", acts, s.bids[7])
	}
}
