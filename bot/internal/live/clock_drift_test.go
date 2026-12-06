package live

import (
	"fmt"
	"math"
	"math/rand"
	"strings"
	"testing"
	"time"
)

// Card #137: the clock against a server clock that drifts and is stepped (clockdrift.go).
//
// simulate plays an auction against a synthetic server clock and times one sealed bid per round the way the
// driver does: the strategy aims the bid at endsAt - lead (lead = 1.5 x one-way + target), the driver arms its
// timer at Clock.LocalAt of that server time, warms the connection 600 ms before (a GET whose Date header the
// clock sees) and re-arms the timer after its answer. The round closes when the server clock first reaches
// endsAt; the landing margin is endsAt minus the server clock when the bid arrives (> 0 = accepted).

// sawClock is a server clock: offset(t) = base + rate x t - step x (steps since phase), t local ms since t0.
type sawClock struct {
	t0     int64
	base   float64   // server - local at t0, ms
	rate   float64   // drift: 0.045 = gains 45 ms per second
	step   float64   // ms stepped back every period (negative: stepped forward)
	period float64   // local ms between steps (0 = never)
	phase  float64   // local ms after t0 of the first step
	vary   float64   // step k is step + vary x u_k, u_k a fixed pseudo-random number in [-1, 1]
	sizes  []float64 // card #149: explicit sizes of the first len(sizes) steps (then step + vary)
	stopAt float64   // card #149: local ms after t0 from which the clock stops drifting and stepping (0 = never)
	reset  bool      // ... and is set back to base then (an NTP fix)
}

func (s sawClock) at(t int64) int64 {
	x := float64(t - s.t0)
	stopped := s.stopAt != 0 && x > s.stopAt
	if stopped {
		x = s.stopAt
	}
	off := s.base + s.rate*x
	for k := range s.steps(x) {
		off -= s.stepSize(k)
	}
	if n := s.steps(x); stopped && s.reset && n > 0 { // set back by the drift since the last step
		off -= s.rate * (x - (s.phase + float64(n-1)*s.period))
	}
	return t + int64(math.Round(off))
}

// stepSize is the size of step k (0-based).
func (s sawClock) stepSize(k int) float64 {
	if k < len(s.sizes) {
		return s.sizes[k]
	}
	if s.vary == 0 {
		return s.step
	}
	u := math.Mod(math.Abs(math.Sin(float64(k)*12.9898+78.233)*43758.5453), 1) // fixed per k
	return s.step + s.vary*(2*u-1)
}

// steps is the number of steps at or before x (local ms since t0).
func (s sawClock) steps(x float64) int {
	if s.stopAt != 0 && x > s.stopAt {
		x = s.stopAt
	}
	if s.period <= 0 || x < s.phase {
		return 0
	}
	return int(math.Floor((x-s.phase)/s.period)) + 1
}

// stepsIn: steps in (a, b] (local epoch ms).
func (s sawClock) stepsIn(a, b int64) int { return s.steps(float64(b-s.t0)) - s.steps(float64(a-s.t0)) }

// firstReach is the first local ms from `from` at which the server clock reads at least v.
func (s sawClock) firstReach(from, v int64) int64 {
	for t := from; t < from+120_000; t += 8 { // coarse, then back to the first ms (steps are seconds apart)
		if s.at(t) >= v {
			for t > from && s.at(t-1) >= v {
				t--
			}
			return t
		}
	}
	panic("server clock never reaches the deadline")
}

type simCfg struct {
	clk    sawClock
	rounds int
	ow     int64                  // one-way trip, ms
	jitter func(*rand.Rand) int64 // extra delay of each message (>= 0)
	dates  bool                   // HTTP responses carry Date headers (leaderboard after each close, warm-up, bid)
	target int64                  // the landing aimed at: lead = 1.5 x one-way + target (spice's hidden window)
	seed   int64
	lobby  int // lobby GETs (every 3 s) before the auction: 0 = 20 (a minute), < 0 = none (a restart mid-auction)
	// lobbyEvery: the lobby GETs' period, ms (0 = 3,000 ms with 0-246 ms of jitter: before card #149's 3,137 ms
	// watchdog period, which sweeps the Date headers' sub-second phase)
	lobbyEvery int64
	openBias   int64 // card #149: every OPEN event this much later than the clock assumes (a slower broadcast)
}

type roundOut struct {
	k       int
	margin  int64 // server ms before endsAt when the bid arrived (< 0: refused, ROUND_EXPIRED)
	aim     int64 // the same without the bid's own transit jitter (the clock's part of the error)
	want    int64 // the margin the clock aimed at (target + 0.5 x one-way + the drift margin with the model on)
	stepIn  bool  // the server clock stepped between the round's opening and the bid's arrival
	stepAny bool  // ... or anywhere in the round
	stepPre bool  // ... or between the previous round's opening and this one's (the opening sample jumped)
	model   bool  // the drift model drove the estimate
	openJit int64 // extra delay of the round's OPEN event
	info    map[string]int64
}

func simulate(c *Clock, cfg simCfg) []roundOut {
	rng := rand.New(rand.NewSource(cfg.seed))
	jit := func() int64 {
		if cfg.jitter == nil {
			return 0
		}
		return cfg.jitter(rng)
	}
	var now int64
	c.nowFn = func() int64 { return now }
	clk := cfg.clk
	date := func(sent int64) (int64, int64, time.Time) { // one GET: send, answer, Date header
		recv := sent + 2*cfg.ow + jit()
		srv := clk.at(sent + cfg.ow)
		return sent, recv, time.UnixMilli(srv / 1000 * 1000)
	}
	lobby := cfg.lobby
	if lobby == 0 {
		lobby = 20
	}
	if cfg.dates { // the lobby: the watchdog's GET /game/state every 3 s before the auction
		for i := range max(lobby, 0) {
			at := clk.t0 - int64(lobby)*3000 + int64(i)*3000 + int64(i%7)*41
			if cfg.lobbyEvery > 0 {
				at = clk.t0 - int64(lobby)*cfg.lobbyEvery + int64(i)*cfg.lobbyEvery
			}
			s, r, d := date(at)
			now = r
			c.Observe(s, r, d)
		}
	}
	lead := int64(math.Round(1.5*float64(cfg.ow))) + cfg.target
	tOpen := clk.t0 + 1000
	start := clk.at(tOpen)
	prevOpen := tOpen
	var out []roundOut
	for k := range cfg.rounds {
		endsAt := start + 10_000
		oj := jit()
		arrive := tOpen + openBroadcastLagMs + cfg.ow + oj + cfg.openBias
		if k > 0 && cfg.dates { // the CLOSED event (same auctionTick): the driver reads the leaderboard first
			s, r, d := date(arrive + 1)
			now = r
			c.Observe(s, r, d)
		}
		if now < arrive {
			now = arrive
		}
		if k > 0 { // the first round of an auction is never a calibration sample
			c.ObserveRoundOpen(endsAt, 10, time.UnixMilli(arrive))
		}
		aim := endsAt - lead
		wake := c.LocalAt(aim)
		if cfg.dates && wake-600 > now {
			s, r, d := date(wake - 600) // warm-up
			now = r
			c.Observe(s, r, d)
			wake = c.LocalAt(aim)
		}
		model := c.DriftOn()
		want := lead - cfg.ow
		if model {
			want += c.DriftMarginMs
		} else {
			c.mu.Lock()
			want += c.unsteadyMargin(now)
			c.mu.Unlock()
		}
		send := max(wake, now)
		arr := send + cfg.ow + jit()
		aimMargin := endsAt - clk.at(send+cfg.ow)
		tClose := clk.firstReach(tOpen, endsAt)
		margin := endsAt - clk.at(arr)
		if arr >= tClose {
			margin = min(margin, tClose-arr-1)
		}
		out = append(out, roundOut{k: k, margin: margin, aim: aimMargin, want: want, stepIn: clk.stepsIn(tOpen, arr) > 0,
			stepAny: clk.stepsIn(tOpen, tClose) > 0, stepPre: k > 0 && clk.stepsIn(prevOpen, tOpen) > 0, model: model,
			openJit: oj, info: c.DriftInfo()})
		now = arr
		if cfg.dates { // the bid's own answer
			r := arr + cfg.ow + jit()
			now = r
			c.Observe(send, r, time.UnixMilli(clk.at(arr)/1000*1000))
		}
		// The next round opens on the server's poll after the close (3 or 250 ms later on the scrimmage host).
		next := endsAt + 3
		if rng.Intn(2) == 0 {
			next = endsAt + 250
		}
		prevOpen = tOpen
		tOpen = clk.firstReach(tClose, next)
		start = next
		if now > tOpen+openBroadcastLagMs+cfg.ow {
			now = tOpen + openBroadcastLagMs + cfg.ow // the next opening's events are not later than this
		}
	}
	return out
}

// lanStyleJitter: mostly a few ms, now and then 60-90 ms (as measured on the scrimmage host's openings).
func lanStyleJitter(r *rand.Rand) int64 {
	if r.Float64() < 0.06 {
		return 60 + r.Int63n(31)
	}
	return r.Int63n(8)
}

type simStats struct {
	n, late, early150, inBand, nonStep, stepRounds, lateStep int
	worstNonStep, worstLate                                  int64
	lines                                                    []string
}

// summarize: from round `from` on, how the bids landed. inBand counts non-step rounds within +-50 ms of want.
func summarize(out []roundOut, from int) simStats {
	var s simStats
	s.worstLate = math.MaxInt64
	for _, r := range out {
		if r.k < from {
			continue
		}
		s.n++
		e := r.aim - r.want // the clock's error (the bid's transit jitter is the network's)
		if r.margin <= 0 {
			s.late++
			s.worstLate = min(s.worstLate, r.margin)
		}
		if e > 150 {
			s.early150++
		}
		if r.stepAny || r.stepPre {
			s.stepRounds++
			if r.margin <= 0 {
				s.lateStep++
			}
		} else {
			s.nonStep++
			if abs64(e) <= 50 {
				s.inBand++
			}
			if abs64(e) > abs64(s.worstNonStep) {
				s.worstNonStep = e
			}
		}
		s.lines = append(s.lines, fmt.Sprintf("r%-2d margin %5d aim %5d want %4d err %+5d stepIn=%v stepAny=%v stepPre=%v model=%v openJit=%d %v",
			r.k, r.margin, r.aim, r.want, e, r.stepIn, r.stepAny, r.stepPre, r.model, r.openJit, r.info))
	}
	return s
}

func (s simStats) String() string {
	worst := "none"
	if s.late > 0 {
		worst = fmt.Sprint(s.worstLate)
	}
	return fmt.Sprintf("%d rounds: %d late (worst %s ms), %d early by >150 ms; non-step %d/%d within +-50 ms (worst %+d); step rounds %d (%d late)",
		s.n, s.late, worst, s.early150, s.inBand, s.nonStep, s.worstNonStep, s.stepRounds, s.lateStep)
}

func scrimSaw(rate, step, period float64) sawClock {
	return sawClock{t0: 1_796_000_000_000, base: 70, rate: rate, step: step, period: period, phase: 17_000}
}

// The scrimmage host: +4.5 %/s, stepped back 1.4 s every 31 s. From the 5th round on (the model needs two
// pairs of openings): no bid after endsAt, every non-step round within +-50 ms of the aim; with the Date
// headers, rounds with a step inside land early but in time.
func TestClockDriftSawtooth(t *testing.T) {
	for _, dates := range []bool{true, false} {
		for seed := int64(1); seed <= 6; seed++ {
			c := &Clock{DriftMarginMs: 50, UnsteadyMarginMs: 500}
			out := simulate(c, simCfg{clk: scrimSaw(0.045, 1400, 31_000), rounds: 40, ow: 20, jitter: lanStyleJitter,
				dates: dates, target: 175, seed: seed})
			if dates { // the first rounds, before the model: early (the unsteady margin), never late
				first := summarize(out[:4], 0)
				t.Logf("dates seed %d rounds 0-3: %v\n%s", seed, first, strings.Join(first.lines, "\n"))
				if first.late > 0 {
					t.Errorf("seed %d: a bid after endsAt before the model switched on: %v", seed, first)
				}
			}
			s := summarize(out, 4)
			t.Logf("dates=%v seed %d: %v", dates, seed, s)
			// Two late OPEN events in a row (6 % each here) put a segment's line low: allowed in 1 of 10 rounds,
			// never more than 100 ms (the drift margin keeps such a bid ~150 ms inside the round).
			if s.late > 0 || s.inBand*10 < s.nonStep*9 || s.worstNonStep < -100 {
				t.Errorf("dates=%v seed %d: %v\n%s", dates, seed, s, strings.Join(s.lines, "\n"))
			}
		}
	}
}

// The same server with the clock as before card #137 (NoDrift): bids land after endsAt (the problem).
func TestClockDriftSawtoothOldEstimator(t *testing.T) {
	late := 0
	for seed := int64(1); seed <= 6; seed++ {
		c := &Clock{NoDrift: true}
		out := simulate(c, simCfg{clk: scrimSaw(0.045, 1400, 31_000), rounds: 40, ow: 20, jitter: lanStyleJitter,
			dates: true, target: 175, seed: seed})
		s := summarize(out, 4)
		t.Logf("old estimator seed %d: %v", seed, s)
		late += s.late
	}
	if late < 6*10 {
		t.Fatalf("the old estimator lands only %d bids late in 6 x 36 rounds: the simulation no longer shows the problem", late)
	}
}

// A steady clock with jitter: the drift model never switches on, and every estimate equals the old one.
func TestClockDriftSteadyBitIdentical(t *testing.T) {
	for _, base := range []float64{0, 1234, -777} {
		for seed := int64(1); seed <= 5; seed++ {
			jit := func(r *rand.Rand) int64 { // the rehearsal proxy: 25-75 ms each way, now and then a spike
				d := r.Int63n(51)
				if r.Float64() < 0.03 {
					d += 300 + r.Int63n(500)
				}
				return d
			}
			cfg := simCfg{clk: sawClock{t0: 1_796_000_000_000, base: base}, rounds: 40, ow: 25, jitter: jit, dates: true,
				target: 175, seed: seed}
			newC, oldC := &Clock{DriftMarginMs: 50, UnsteadyMarginMs: 500}, &Clock{NoDrift: true}
			a, b := simulate(newC, cfg), simulate(oldC, cfg)
			for i := range a {
				if a[i].model {
					t.Fatalf("base %v seed %d: the drift model switched on in round %d on a steady clock", base, seed, i)
				}
				if a[i].margin != b[i].margin {
					t.Fatalf("base %v seed %d round %d: margin %d, %d before card #137", base, seed, i, a[i].margin, b[i].margin)
				}
			}
		}
	}
}

// A server clock losing 4.5 % (no steps): every bid within +-50 ms of the aim once the model is on, none late.
func TestClockDriftSlow(t *testing.T) {
	for _, dates := range []bool{true, false} {
		for seed := int64(1); seed <= 4; seed++ {
			c := &Clock{DriftMarginMs: 50}
			out := simulate(c, simCfg{clk: scrimSaw(-0.045, 0, 0), rounds: 30, ow: 20, jitter: lanStyleJitter, dates: dates,
				target: 175, seed: seed})
			s := summarize(out, 4)
			t.Logf("slow dates=%v seed %d: %v", dates, seed, s)
			if s.late > 0 || s.inBand < s.nonStep {
				t.Errorf("slow dates=%v seed %d: %v\n%s", dates, seed, s, strings.Join(s.lines, "\n"))
			}
		}
	}
}

// replayRecorded replays recorded openings through a clock and lands one bid per round: the driver's wake-up
// at LocalAt(endsAt - lead), set when the round opens (the recorder kept no Date headers), the bid 10 ms one
// way (the scrimmage LAN's RTT was ~21 ms). Truth, in the clock's own convention (the OPEN arrives as it is
// broadcast): the offset at an opening is endsAt - 10 s + lag - receive time; inside a round it runs on the
// line to the next opening, or, when the next opening jumped (a step inside this round), on the median slope
// of the non-step rounds from this round's opening: the step then came after the bid (the worst case: a step
// before the bid only makes it early).
func replayRecorded(c *Clock, rec []recordedOpen) []roundOut {
	const ow, target = 10, 175
	lead := int64(1.5*ow) + target
	base := func(r recordedOpen) int64 { return r.endsAt - 10_000 + openBroadcastLagMs - r.recv }
	var slopes []float64
	for i := 1; i < len(rec); i++ {
		if rec[i].fresh && rec[i-1].fresh {
			if g := float64(base(rec[i])-base(rec[i-1])) / float64(rec[i].recv-rec[i-1].recv); g > 0 {
				slopes = append(slopes, g)
			}
		}
	}
	rate := medianF(slopes)
	var now int64
	c.nowFn = func() int64 { return now }
	var out []roundOut
	for k := 0; k+1 < len(rec); k++ {
		r, nx := rec[k], rec[k+1]
		now = r.recv
		if r.fresh {
			c.ObserveRoundOpen(r.endsAt, 10, time.UnixMilli(r.recv))
		}
		model := c.DriftOn()
		want := lead - ow
		if model {
			want += c.DriftMarginMs
		}
		arr := max(c.LocalAt(r.endsAt-lead), now) + ow
		b0, b1 := base(r), base(nx)
		g := float64(b1-b0) / float64(nx.recv-r.recv)
		step := math.Abs(float64(b1-b0)-rate*float64(nx.recv-r.recv)) > stepMinMs
		if step || !nx.fresh {
			g = rate
		}
		srv := arr + b0 + int64(math.Round(g*float64(arr-r.recv)))
		m := r.endsAt - srv
		prevStep := k > 0 && math.Abs(float64(b0-base(rec[k-1]))-rate*float64(r.recv-rec[k-1].recv)) > stepMinMs
		out = append(out, roundOut{k: k, margin: m, aim: m, want: want, stepAny: step, stepIn: step, stepPre: prevStep,
			model: model, info: c.DriftInfo()})
	}
	return out
}

// The two recorded scrimmage auctions (24 and 26 rounds, drifting host). Old estimator: bids after endsAt in
// mid-sawtooth rounds. New: none after endsAt from the 3rd round on (the first fresh opening has no pair yet,
// the second only one), every non-step round within +-50 ms of the aim.
func TestClockDriftReplayScrims(t *testing.T) {
	for _, tc := range []struct {
		name string
		rec  []recordedOpen
	}{{"scrim1", scrim1Opens}, {"scrim2", scrim2Opens}} {
		old := summarize(replayRecorded(&Clock{NoDrift: true}, tc.rec), 1)
		t.Logf("%s old estimator: %v", tc.name, old)
		newOut := replayRecorded(&Clock{DriftMarginMs: 50}, tc.rec)
		s := summarize(newOut, 3)
		t.Logf("%s drift model:   %v", tc.name, s)
		first := summarize(newOut, 1)
		t.Logf("%s drift model incl. rounds 1-2: %v", tc.name, first)
		for _, l := range first.lines {
			t.Log(l)
		}
		if old.late < 5 {
			t.Errorf("%s: the old estimator lands only %d bids late: the replay no longer shows the problem", tc.name, old.late)
		}
		// The truth line inside a round runs between two openings; a late one (scrim2 round 11, ~90 ms) tilts it
		// and makes the round before look early: one non-step round may be off by up to 100 ms.
		if s.late > 0 || s.inBand+1 < s.nonStep || s.worstNonStep < -100 || s.worstNonStep > 100 {
			t.Errorf("%s: %v\n%s", tc.name, s, strings.Join(s.lines, "\n"))
		}
	}
}

// Card #137: on a steady clock, two late OPEN events in a row (400 ms each) must not read as a confirmed step
// (that would put one round's bid ~400 ms late); with a stepped clock (Date bounds restarting) the same pattern
// is a step and the model follows it.
func TestClockDriftTwoLateOpensSteady(t *testing.T) {
	run := func(stepped bool) (*Clock, *Clock) {
		newC, oldC := &Clock{DriftMarginMs: 50, UnsteadyMarginMs: 500}, &Clock{NoDrift: true}
		t0 := int64(1_796_000_000_000)
		srvOff := int64(0) // server - local
		for _, c := range []*Clock{newC, oldC} {
			now := t0
			c.nowFn = func() int64 { return now }
			for k := 0; k < 12; k++ {
				open := t0 + int64(k)*10_250
				if stepped && k >= 6 {
					srvOff = -400 // the server stepped back 400 ms before round 6
				} else {
					srvOff = 0
				}
				for i := 0; i < 4; i++ { // REST traffic during the round: Date headers on the server clock
					sent := open + int64(i)*2_400 + 137
					recv := sent + 20
					now = recv
					c.Observe(sent, recv, time.UnixMilli((sent+10+srvOff)/1000*1000).UTC())
				}
				recvOpen := open + openBroadcastLagMs + 10
				if !stepped && (k == 6 || k == 7) {
					recvOpen += 400 // two late OPEN events in a row
				}
				now = recvOpen
				c.ObserveRoundOpen(open+srvOff+10_000, 10, time.UnixMilli(recvOpen))
			}
		}
		return newC, oldC
	}
	newC, oldC := run(false)
	if newC.DriftOn() {
		t.Fatalf("steady clock, two late OPENs: the drift model switched on: %v", newC.DriftInfo())
	}
	if a, b := newC.Offset(), oldC.Offset(); a != b {
		t.Fatalf("steady clock: offset %d, before card #137 %d", a, b)
	}
	newC, _ = run(true)
	if !newC.DriftOn() {
		t.Logf("stepped clock: model off (%v): the old estimate follows the step", newC.DriftInfo())
	} else if off := newC.Offset(); off > -400+newC.oneWay()+50+60 {
		t.Fatalf("stepped clock: offset %d does not follow the 400 ms step back (%v)", off, newC.DriftInfo())
	}
}

// Card #137: a short lobby (0-12 s of Date headers before the auction, or a restart mid-auction) on the drifting
// host. The first round has no fresh opening and the Date bounds have not shown the drift yet: its bid can be
// late (known risk: start the bot a minute before the auction). From the second round on, never.
func TestClockDriftShortLobby(t *testing.T) {
	for _, lobby := range []int{-1, 1, 2, 4} {
		first := 0
		for seed := int64(1); seed <= 6; seed++ {
			c := &Clock{DriftMarginMs: 50, UnsteadyMarginMs: 500}
			out := simulate(c, simCfg{clk: scrimSaw(0.045, 1400, 31_000), rounds: 10, ow: 20, jitter: lanStyleJitter,
				dates: true, target: 175, seed: seed, lobby: lobby})
			if out[0].margin <= 0 {
				first++
			}
			if s := summarize(out, 1); s.late > 0 {
				t.Errorf("lobby %d seed %d: %v\n%s", lobby, seed, s, strings.Join(s.lines, "\n"))
			}
		}
		t.Logf("lobby %d: first round late in %d of 6 seeds, rounds 2-10 never", lobby, first)
	}
}

// Card #137: the host steps its clock during the lobby too (every ~31 s, any phase). With a minute or more of
// lobby, the first rounds' bids (before the model can decide) land early, never late: the estimate is never
// below the newest Date header's upper bound while the Date bounds restart (the intersection lags a clock that
// gains: without that floor, round 0 was late in 1-3 of 24 phases).
func TestClockDriftLobbySteps(t *testing.T) {
	for _, lobby := range []int{20, 30} {
		for seed := int64(1); seed <= 24; seed++ {
			clk := scrimSaw(0.045, 1400, 31_000)
			clk.phase = float64(seed*1291%31000) - 6*31_000
			clk.base += float64(seed * 97 % 1000)
			c := &Clock{DriftMarginMs: 50, UnsteadyMarginMs: 500}
			out := simulate(c, simCfg{clk: clk, rounds: 6, ow: 20, jitter: lanStyleJitter, dates: true, target: 175,
				seed: seed, lobby: lobby})
			if s := summarize(out, 0); s.late > 0 {
				t.Errorf("lobby %d s seed %d: %v\n%s", lobby*3, seed, s, strings.Join(s.lines, "\n"))
			}
		}
	}
}

// Card #137: step sizes that vary around the known one (+-80 and +-150 ms; the scrimmage host's measured steps
// spread about +-40 ms): with the default step safety (100 ms) no bid is late; a step caught by a Date header
// lands its round's bid ~340 ms before the deadline.
func TestClockDriftStepSizeVaries(t *testing.T) {
	for _, vary := range []float64{80, 150} {
		late, n, stepN, land, minLand := 0, 0, 0, int64(0), int64(1<<40)
		for seed := int64(1); seed <= 12; seed++ {
			clk := scrimSaw(0.045, 1450, 31_000)
			clk.vary = vary
			clk.phase += float64(seed * 2300 % 31000)
			c := &Clock{DriftMarginMs: 50, UnsteadyMarginMs: 500}
			out := simulate(c, simCfg{clk: clk, rounds: 40, ow: 20, jitter: lanStyleJitter, dates: true, target: 175, seed: seed})
			for _, r := range out[4:] {
				n++
				if r.margin <= 0 {
					late++
				}
				if r.stepIn && r.aim-r.want < 400 { // a step inside the round, caught before the bid
					stepN++
					land += r.margin
					minLand = min(minLand, r.margin)
				}
			}
		}
		t.Logf("step +-%.0f ms: %d late of %d; %d step rounds caught by a Date header: landing mean %d ms, min %d",
			vary, late, n, stepN, land/int64(max(stepN, 1)), minLand)
		if late > 0 {
			t.Errorf("step +-%.0f ms: %d bids late", vary, late)
		}
	}
}
