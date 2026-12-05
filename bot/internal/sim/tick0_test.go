package sim

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"reflect"
	"testing"

	"hackitall/bot/internal/core"
	"hackitall/bot/maps"
)

// resultHash is a stable digest of a game result: its JSON with every number kept as written and the
// telemetry fields added after the hashes below were pinned (tick0Signs) left out.
func resultHash(t *testing.T, r *Result) string {
	t.Helper()
	raw, err := json.Marshal(r)
	if err != nil {
		t.Fatal(err)
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	var v map[string]any
	if err := dec.Decode(&v); err != nil {
		t.Fatal(err)
	}
	for _, h := range v["houses"].([]any) {
		if tel, ok := h.(map[string]any)["telemetry"].(map[string]any); ok {
			delete(tel, "tick0Signs")
		}
	}
	out, err := json.Marshal(v) // map keys sorted: canonical
	if err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256(out)
	return hex.EncodeToString(sum[:])
}

// pinGames are small games over every path of Run (auction or awards, jitter, skew, hidden settings, bid log,
// trace) with the in-package baseline strategy, which no other card edits.
func pinGames(t *testing.T) map[string]*Result {
	t.Helper()
	m := maps.Default()
	out := map[string]*Result{}

	cfg := core.DefaultGameConfig()
	r, err := Run(m, cfg, baselines(t, 20), Options{Seed: 7, Trace: true, JitterMs: 10, BidLog: true})
	if err != nil {
		t.Fatal(err)
	}
	out["default"] = r

	fin := core.DefaultGameConfig()
	fin.TickIntervalMs, fin.AuctionRoundDurationSeconds, fin.AuctionStrategy, fin.PlayingTicks = 2000, 10, "SEQUENTIAL", 40
	hs := baselines(t, 20)
	for i := range hs {
		hs[i].ClockSkewMs = int64(i%7*3 - 9)
	}
	if r, err = Run(m, fin, hs, Options{Seed: 11, HideTicks: true, MapVisible: true, JitterMs: 150, Trace: true}); err != nil {
		t.Fatal(err)
	}
	out["finals"] = r

	aw := core.DefaultGameConfig()
	aw.PlayingTicks = 30
	hs = baselines(t, 6)
	var awards []Award
	for i := 0; i < 6; i++ {
		awards = append(awards, Award{Store: m.Stores[i].Name, House: hs[i].Name, Price: int64(1000 * (i + 1))})
	}
	if r, err = Run(m, aw, hs, Options{Seed: 5, Awards: awards, Trace: true}); err != nil {
		t.Fatal(err)
	}
	out["awards"] = r
	return out
}

// With Options.Tick0Window off, Run plays exactly as before the tick-0 window existed (card #104): these hashes
// were computed on the code before the change. A change here means the default path moved: every earlier
// league result stops being comparable. Update them only on purpose.
func TestWindowOffIsUnchanged(t *testing.T) {
	want := map[string]string{
		"default": "7bf41b1bf17378bb32e8c0ea37d4b1cbf72d7013698fe78d83c496bcba8f3226",
		"finals":  "509ebf9b10dd1e5502e890075376c1ebc1d905ba3adcebb24937e6004741a35b",
		"awards":  "efd1215ff288cdf8f29562d09fa24cfda761f6682b93abf576a9c7ae640f205f",
	}
	for name, r := range pinGames(t) {
		if got := resultHash(t, r); got != want[name] {
			t.Errorf("%s: result hash %s, want %s", name, got, want[name])
		}
	}
}

// The first tick's delay is uniform over [tick0MinMs, tickMs] (tickMs itself when shorter), and the plan of
// one house does not move when another house switches driver (the A/B arms stay paired).
func TestTick0PlanWindow(t *testing.T) {
	lat := []int64{20, 70, 120}
	lo, hi := int64(1<<62), int64(0)
	for seed := int64(0); seed < 2000; seed++ {
		w, obs := tick0Plan(seed, 2000, lat, []bool{false, false, false})
		if w < tick0MinMs || w > 2000 {
			t.Fatalf("seed %d: first tick after %d ms, want [%d, 2000]", seed, w, tick0MinMs)
		}
		lo, hi = min(lo, w), max(hi, w)
		w2, obs2 := tick0Plan(seed, 2000, lat, []bool{false, true, false})
		if w2 != w || obs2[0] != obs[0] || obs2[2] != obs[2] {
			t.Fatalf("seed %d: house 1 switching driver moved the others: w %d/%d, obs %v/%v", seed, w, w2, obs, obs2)
		}
		// The same round trips: the fast driver is three trips ahead of the classic one when both call.
		if f := obs2[1]; f < lat[1]+2*lat[1]+restMinMs || f > lat[1]+2*lat[1]+restMaxMs || (obs[1] >= 0 && obs[1]-f < 3*(2*lat[1]+restMinMs)) {
			t.Fatalf("seed %d: fast observation at %d, classic at %d", seed, f, obs[1])
		}
	}
	if lo > 100 || hi < 1950 {
		t.Fatalf("first tick delays span [%d, %d] over 2000 games, want about [50, 2000]", lo, hi)
	}
	for _, tickMs := range []int64{1, 40, 50} {
		if w, _ := tick0Plan(3, tickMs, lat, []bool{true, true, true}); w != tickMs {
			t.Fatalf("tick interval %d: first tick after %d", tickMs, w)
		}
	}
}

// signer signs one small contract at its first call in PLAYING and records its tick calls.
type signer struct {
	calls  []tickCall
	signed bool
}

type tickCall struct{ tick, now int64 }

func (s *signer) Name() string { return "signer" }
func (s *signer) Act(o *core.Obs) ([]core.Action, int64) {
	if o.Phase != core.Playing {
		return nil, 0
	}
	if o.Why == core.WhyTick {
		s.calls = append(s.calls, tickCall{o.Tick, o.NowMs})
	}
	if s.signed || len(o.Mine) == 0 || len(o.Suppliers) == 0 || o.Set.MaxContractDur <= 0 {
		return nil, 0
	}
	s.signed = true
	sp := o.Suppliers[0]
	return []core.Action{{Kind: core.Sign, Supplier: sp.ID, Store: o.Mine[0].ID, Qty: 1, Price: sp.Price, Dur: min(3, o.Set.MaxContractDur)}}, 0
}

// tick0Game: one store awarded to each of the given houses (PLAYING starts at 1000 ms), signer strategies.
func tick0Game(t *testing.T, cfg core.GameConfig, seed int64, lat []int64, fast []bool, opt Options) (*Result, []*signer) {
	t.Helper()
	m := maps.Default()
	var hs []House
	var ss []*signer
	var aw []Award
	for i := range lat {
		s := &signer{}
		name := "s" + string(rune('a'+i))
		hs = append(hs, House{Name: name, Strategy: s, LatencyMs: lat[i], Tick0Fast: fast[i]})
		ss = append(ss, s)
		aw = append(aw, Award{Store: m.Stores[i].Name, House: name, Price: 1000})
	}
	opt.Seed, opt.Awards, opt.Tick0Window = seed, aw, true
	r, err := Run(m, cfg, hs, opt)
	if err != nil {
		t.Fatal(err)
	}
	return r, ss
}

// Run follows tick0Plan to the millisecond: the tick-0 call when the plan has one, the tick-1 call one latency
// after the first tick or right after a late tick-0 call (in order), and tick-0 signs exactly when they reach
// the server before the first tick.
func TestTick0WindowFollowsPlan(t *testing.T) {
	cfg := core.DefaultGameConfig()
	cfg.TickIntervalMs, cfg.PlayingTicks = 2000, 20
	lat := []int64{1, 1, 40, 40, 120, 120}
	fast := []bool{false, true, false, true, false, true}
	seen := map[string]int{}
	for seed := int64(1); seed <= 150; seed++ {
		r, ss := tick0Game(t, cfg, seed, lat, fast, Options{})
		w, obs := tick0Plan(seed, cfg.TickIntervalMs, lat, fast)
		for i, s := range ss {
			var t0, t1 int64 = -1, -1
			for _, c := range s.calls {
				if c.tick == 0 && t0 < 0 {
					t0 = c.now
				}
				if c.tick == 1 && t1 < 0 {
					t1 = c.now
				}
			}
			wantT0, wantT1 := int64(-1), 1000+w+lat[i]
			if obs[i] >= 0 {
				wantT0, wantT1 = 1000+obs[i], max(wantT1, 1000+obs[i])
			}
			if t0 != wantT0 || t1 != wantT1 {
				t.Fatalf("seed %d house %d: tick-0 call at %d (want %d), tick-1 call at %d (want %d); w %d", seed, i, t0, wantT0, t1, wantT1, w)
			}
			hit := obs[i] >= 0 && obs[i]+lat[i] < w
			if got := r.Houses[i].Tel.Tick0Signs > 0; got != hit {
				t.Fatalf("seed %d house %d: tick0Signs %d, want hit %v (obs %d, lat %d, w %d)", seed, i, r.Houses[i].Tel.Tick0Signs, hit, obs[i], lat[i], w)
			}
			switch {
			case hit:
				seen["hit"]++
			case obs[i] >= 0:
				seen["late tick-0 call"]++
			default:
				seen["no tick-0 call"]++
			}
		}
	}
	t.Logf("house-games: %v", seen)
	for _, k := range []string{"hit", "late tick-0 call", "no tick-0 call"} {
		if seen[k] == 0 {
			t.Errorf("no %s in 150 games: %v", k, seen)
		}
	}
}

// A fast house with a low latency makes tick 0 whenever the window is long; a classic house with a high latency
// never does when it is short (its poll for PLAYING already finds tick 1).
func TestTick0FastHitsClassicMisses(t *testing.T) {
	cfg := core.DefaultGameConfig()
	cfg.TickIntervalMs, cfg.PlayingTicks = 2000, 20
	lat := []int64{20, 120, 60, 60}
	fast := []bool{true, false, false, true}
	long, short := 0, 0
	for seed := int64(1); seed <= 60; seed++ {
		w, _ := tick0Plan(seed, cfg.TickIntervalMs, lat, fast)
		if w < 600 && w >= 400 {
			continue
		}
		r, _ := tick0Game(t, cfg, seed, lat, fast, Options{JitterMs: 10})
		if w >= 600 {
			long++
			if r.Houses[0].Tel.Tick0Signs == 0 {
				t.Errorf("seed %d: first tick after %d ms, the fast 20 ms house missed tick 0", seed, w)
			}
		} else {
			short++
			if r.Houses[1].Tel.Tick0Signs != 0 {
				t.Errorf("seed %d: first tick after %d ms, the classic 120 ms house made tick 0", seed, w)
			}
		}
	}
	t.Logf("long windows %d, short %d", long, short)
	if long == 0 || short == 0 {
		t.Fatalf("long windows %d, short %d: pick other seeds", long, short)
	}
}

// With the window, a whole game (auction included) is still deterministic, and the race changes the game: seed 23
// draws a 1264 ms window, which the fast and quick houses make and the slow classic ones miss.
func TestTick0WindowDeterministic(t *testing.T) {
	m := maps.Default()
	cfg := core.DefaultGameConfig()
	cfg.TickIntervalMs, cfg.AuctionRoundDurationSeconds, cfg.AuctionStrategy, cfg.PlayingTicks = 2000, 10, "SEQUENTIAL", 30
	run := func(window bool) *Result {
		hs := baselines(t, 20)
		for i := range hs {
			hs[i].Tick0Fast = i%3 == 0
		}
		r, err := Run(m, cfg, hs, Options{Seed: 23, HideTicks: true, JitterMs: 10, Tick0Window: window})
		if err != nil {
			t.Fatal(err)
		}
		return r
	}
	a, b := run(true), run(true)
	if !reflect.DeepEqual(a, b) {
		t.Fatal("same inputs, different results with the tick-0 window")
	}
	off := run(false)
	hitOn, hitOff := 0, 0
	for i := range a.Houses {
		if a.Houses[i].Tel.Tick0Signs > 0 {
			hitOn++
		}
		if off.Houses[i].Stores > 0 && off.Houses[i].Tel.Tick0Signs == 0 {
			t.Errorf("window off: %s owns a store and did not sign at tick 0", off.Houses[i].Name)
		}
		if off.Houses[i].Tel.Tick0Signs > 0 {
			hitOff++
		}
	}
	t.Logf("houses that signed at tick 0: %d with the window, %d without", hitOn, hitOff)
	if hitOn == 0 || hitOn >= hitOff || reflect.DeepEqual(a, off) {
		t.Fatalf("tick-0 hits with the window %d, without %d: want some, fewer than without", hitOn, hitOff)
	}
}
