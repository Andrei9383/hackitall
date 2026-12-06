package live

import (
	"fmt"
	"math"
	"math/rand"
	"strings"
	"testing"
	"time"
)

// Card #149: the review's late-bid traps as scenarios. Each plays 30 rounds after a minute of lobby (the host
// steps during the lobby too, phase by seed) for 12 seeds, with sealed bids (hidden target 175 ms) and with
// DNQ-safety bids (1,100 ms lead). The rule for Sunday: a residual clock error may make a bid early, never late.
type clockScenario struct {
	name   string
	clk    func(seed int64) sawClock
	jitter func(*rand.Rand) int64
	from   int  // sealed bids from this round on must not be late (the first rounds are the known risk)
	allow  int  // late sealed bids tolerated (a residual named in team/reports/trial/clock.md)
	resid  bool // a residual risk: logged, not asserted (forward steps: unseen in any export)
}

func sawSeed(rate, step, period float64) func(int64) sawClock {
	return func(seed int64) sawClock {
		c := scrimSaw(rate, step, period)
		if period > 0 {
			c.phase = float64(seed*1291%int64(period)) - 6*period // steps during the lobby, phase by seed
		}
		c.base += float64(seed * 97 % 1000)
		return c
	}
}

func with(f func(int64) sawClock, mod func(*sawClock)) func(int64) sawClock {
	return func(seed int64) sawClock {
		c := f(seed)
		mod(&c)
		return c
	}
}

// heavyJitter: the scrimmage host's jitter plus 5 % of OPEN events / answers 250-300 ms late.
func heavyJitter(r *rand.Rand) int64 {
	if r.Float64() < 0.05 {
		return 250 + r.Int63n(51)
	}
	return lanStyleJitter(r)
}

func clockScenarios() []clockScenario {
	scrim := sawSeed(0.045, 1450, 31_000)
	// sizes from the 7th step on (the lobby has 6 periods before t0)
	after := func(sizes ...float64) func(*sawClock) {
		return func(c *sawClock) {
			c.sizes = make([]float64, 0, 6+len(sizes)+40)
			for range 6 {
				c.sizes = append(c.sizes, c.step)
			}
			for len(c.sizes) < 60 {
				c.sizes = append(c.sizes, sizes...)
			}
		}
	}
	return []clockScenario{
		{"scrim 4.5%/s, 1.45 s / 31 s", scrim, lanStyleJitter, 0, 0, false},
		{"trial 3.7%/s, 1.15 s / 31 s", sawSeed(0.037, 1150, 31_000), lanStyleJitter, 0, 0, false},
		{"steps +-150 around 1.45 s", with(scrim, func(c *sawClock) { c.vary = 150 }), lanStyleJitter, 0, 0, false},
		{"steps 1.45 s then 1.10 s (smaller)", with(scrim, after(1450, 1450, 1100, 1100, 1100, 1100, 1100, 1100)), lanStyleJitter, 0, 0, false},
		{"steps alternate 1.45 / 1.05 s", with(scrim, after(1450, 1050)), lanStyleJitter, 0, 0, false},
		{"steps 1.45 s then 1.80 s (larger)", with(scrim, after(1450, 1450, 1800, 1800, 1800, 1800)), lanStyleJitter, 0, 0, false},
		{"drift stops at 150 s (frozen)", with(scrim, func(c *sawClock) { c.stopAt = 150_000 }), lanStyleJitter, 0, 0, false},
		{"drift stops at 150 s (reset)", with(scrim, func(c *sawClock) { c.stopAt = 150_000; c.reset = true }), lanStyleJitter, 0, 0, false},
		{"slow clock -4.5%/s, stepped forward", sawSeed(-0.045, -1450, 31_000), lanStyleJitter, 0, 0, true},
		{"step every round (0.45 s / 10 s)", sawSeed(0.045, 450, 10_000), lanStyleJitter, 0, 0, false},
		{"step every 2 rounds (0.9 s / 20 s)", sawSeed(0.045, 900, 20_000), lanStyleJitter, 2, 3, false},
		{"1.5%/s, 0.47 s / 31 s", sawSeed(0.015, 465, 31_000), lanStyleJitter, 3, 0, false},
		{"7%/s, 2.2 s / 31 s", sawSeed(0.07, 2170, 31_000), lanStyleJitter, 1, 0, false},
		{"scrim + 250-300 ms jitter", scrim, heavyJitter, 0, 1, false},
		{"steady, 300 ms offset", func(seed int64) sawClock {
			return sawClock{t0: 1_796_000_000_000, base: 300 + float64(seed*97%1000)}
		}, lanStyleJitter, 0, 0, false},
		{"steady + 250-300 ms jitter", func(seed int64) sawClock {
			return sawClock{t0: 1_796_000_000_000, base: -200 + float64(seed*97%1000)}
		}, heavyJitter, 0, 0, false},
	}
}

type scenarioResult struct {
	late, n  int // late: the clock's part of the landing (aim) <= 0; lateNet: the bid's own transit jitter too
	lateNet  int
	worst    int64 // most negative margin (late) or smallest positive
	meanLand float64
	lines    []string
}

func runScenario(sc clockScenario, mk func() *Clock, target int64, seeds int, every int64) scenarioResult {
	res := scenarioResult{worst: 1 << 40}
	var sum int64
	for seed := int64(1); seed <= int64(seeds); seed++ {
		c := mk()
		out := simulate(c, simCfg{clk: sc.clk(seed), rounds: 30, ow: 20, jitter: sc.jitter, dates: true,
			target: target, seed: seed, lobby: 20, lobbyEvery: every})
		s := summarize(out, 0)
		for i, r := range out {
			res.n++
			sum += r.aim
			res.worst = min(res.worst, r.aim)
			if r.margin <= 0 {
				res.lateNet++
			}
			if r.aim <= 0 && (r.k >= sc.from || target > 175) {
				res.late++
				if len(res.lines) < 6 {
					res.lines = append(res.lines, fmt.Sprintf("seed %d %s", seed, s.lines[i]))
				}
			}
		}
	}
	res.meanLand = float64(sum) / float64(res.n)
	return res
}

// scenarioLobbyEvery: the watchdog's period (driver.go watchEvery).
var scenarioLobbyEvery int64 = 3137

func newClock() *Clock { return &Clock{DriftMarginMs: 50, UnsteadyMarginMs: 500} }

// clock137 is the clock as card #137 left it: every card #149 switch off (the rate search too).
func clock137() *Clock {
	c, _ := newClock149(&Clock{DriftMarginMs: 50, UnsteadyMarginMs: 500}, false, "")
	return c
}

func TestClockScenarios(t *testing.T) {
	var rows []string
	for _, sc := range clockScenarios() {
		for _, target := range []int64{175, 1100} {
			o := runScenario(sc, clock137, target, 12, 0)
			n := runScenario(sc, newClock, target, 12, scenarioLobbyEvery)
			rows = append(rows, fmt.Sprintf("%-38s lead %4d | #137 late %3d worst %5d | #149 late %3d (net %3d) worst %5d mean %5.0f",
				sc.name, target, o.late, o.worst, n.late, n.lateNet, n.worst, n.meanLand))
			allow := sc.allow
			if target > 175 {
				allow = 0 // DNQ-safety bids: never late
			}
			if n.late > allow && !sc.resid {
				t.Errorf("%s, lead %d: %d late bids\n%s", sc.name, target, n.late, strings.Join(n.lines, "\n"))
			}
		}
	}
	t.Log("\n" + strings.Join(rows, "\n"))
}

// Card #149 (review claim): a steady server, our own clock slewed by NTP (+-200 / 500 ppm) through a 5-minute
// lobby: the Date bounds narrow to a few ms and then contradict by a ms or two. Those restarts must not count
// as an unsteady server clock: the model stays off and every bid lands exactly as before card #137.
func TestClockSteadySlewBitIdentical(t *testing.T) {
	for _, ppm := range []float64{200, -200, 500, -500} {
		for seed := int64(1); seed <= 6; seed++ {
			clk := sawClock{t0: 1_796_000_000_000, base: float64(seed*97%1000) - 300, rate: ppm * 1e-6}
			run := func(c *Clock) []roundOut {
				return simulate(c, simCfg{clk: clk, rounds: 20, ow: 10, jitter: lanStyleJitter, dates: true,
					target: 175, seed: seed, lobby: 100, lobbyEvery: 3137})
			}
			// The one change allowed: a Date intersection gone stale by our slew is started over when an opening
			// lands above it (bids up to ~150 ms earlier than before #137 at 500 ppm, never later).
			newOut, oldOut := run(newClock()), run(&Clock{NoDrift: true})
			for i := range newOut {
				if d := newOut[i].aim - oldOut[i].aim; d < 0 || d > 200 || newOut[i].model {
					t.Fatalf("%v ppm seed %d round %d: landing %d (model %v), before #137 %d (%v)", ppm, seed, i,
						newOut[i].aim, newOut[i].model, oldOut[i].aim, newOut[i].info)
				}
			}
			c := newClock()
			run(c)
			if n := len(c.restarts); n > 0 {
				t.Fatalf("%v ppm seed %d: %d restarts counted", ppm, seed, n)
			}
			c = newClock()
			c.NoRestartTol = true
			run(c)
			if seed == 1 {
				t.Logf("%v ppm: %d restarts would count without the tolerance (before #149)", ppm, len(c.restarts))
			}
		}
	}
}

// Card #149 (review claim): ZONE_PARALLEL opens several rounds at once; their openings (ms apart) are one
// sample (the least delayed), so they neither use up the first rounds' margin nor crowd out the pairs.
func TestClockParallelOpenings(t *testing.T) {
	c := newClock()
	t0 := int64(1_796_000_000_000)
	for b := range 6 {
		open := t0 + int64(b)*10_000
		for z := range 4 {
			delay := int64(5 + 3*z)
			if z == 2 {
				delay = 1 // the least delayed event of the batch
			}
			c.ObserveRoundOpen(open+int64(b*450)+10_000, 10, time.UnixMilli(open+openBroadcastLagMs+delay+int64(z)))
		}
	}
	if c.dm.count != 6 || len(c.dm.samples) != 6 {
		t.Fatalf("6 batches of 4 openings: count %d, samples %d (want 6, 6)", c.dm.count, len(c.dm.samples))
	}
	if !c.dm.on || math.Abs(c.dm.rate-0.045) > 0.002 {
		t.Fatalf("batches 10 s apart gaining 450 ms: model %v rate %v", c.dm.on, c.dm.rate)
	}
}

// Card #149 (review claim): on the drifting host, two late OPEN events in a row, 300 then 600 ms late, are two
// unconfirmed jumps down: the line stays on the openings before them (the bid early), not on the first late one.
func TestClockTwoWorseningLateOpens(t *testing.T) {
	c := &Clock{DriftMarginMs: 50}
	t0 := int64(1_796_000_000_000)
	var now int64
	c.nowFn = func() int64 { return now }
	srv := func(t int64) int64 { return t + 70 + (t-t0)*45/1000 } // +4.5 %/s, no step
	var open int64
	for k := range 8 {
		open = t0 + int64(k)*10_000
		late := int64(0)
		switch k {
		case 6:
			late = 300
		case 7:
			late = 600
		}
		now = open + openBroadcastLagMs + late
		c.ObserveRoundOpen(srv(open)+10_000, 10, time.UnixMilli(now))
	}
	if !c.DriftOn() {
		t.Fatalf("model off: %v", c.DriftInfo())
	}
	now = open + 9_000
	if got, truth := c.Offset(), srv(now)-now; got < truth {
		t.Fatalf("offset %d below the truth %d (bids late): %v", got, truth, c.DriftInfo())
	}
}

// Card #149: OPEN events 80 ms later than the clock assumes (the line runs low): a Date header above the line lifts
// it to its lower bound, not its upper bound (~1 s above the truth, then read as a step back: whole rounds ~0.5 s
// early on the real engine, rehearsal sim#9521). Rounds without a step land as with #137 (within 25 ms), none late.
func TestClockOpenBiasNoEarlyShift(t *testing.T) {
	for _, name := range []string{"scrim 4.5%/s, 1.45 s / 31 s", "trial 3.7%/s, 1.15 s / 31 s"} {
		var sc clockScenario
		for _, s := range clockScenarios() {
			if s.name == name {
				sc = s
			}
		}
		mean := func(mk func() *Clock) (m int64, late, hidden, n int) {
			var sum int64
			for seed := int64(1); seed <= 8; seed++ {
				out := simulate(mk(), simCfg{clk: sc.clk(seed), rounds: 30, ow: 20, jitter: sc.jitter, dates: true,
					target: 175, seed: seed, lobby: 20, lobbyEvery: scenarioLobbyEvery, openBias: 80})
				for _, r := range out {
					if r.k < 3 || r.stepIn {
						continue
					}
					n++
					sum += r.aim
					if r.aim <= 0 {
						late++
					}
					if r.aim > 0 && r.aim <= 250 {
						hidden++
					}
				}
			}
			return sum / int64(n), late, hidden, n
		}
		old, _, _, _ := mean(clock137)
		m, late, hidden, n := mean(func() *Clock { return &Clock{DriftMarginMs: 50, UnsteadyMarginMs: 500} })
		t.Logf("%s: rounds without a step: mean landing %d ms (#137 %d), %d late, %d of %d inside 250 ms", name, m, old, late, hidden, n)
		if late > 0 || m > old+25 || hidden*100 < 95*n {
			t.Errorf("%s: mean %d vs #137 %d, %d late, %d of %d inside 250 ms", name, m, old, late, hidden, n)
		}
	}
}
