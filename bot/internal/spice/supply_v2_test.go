package spice

import (
	"math"
	"testing"

	"hackitall/bot/internal/core"
	"hackitall/bot/internal/sim"
	_ "hackitall/bot/internal/sim/baseline"
	"hackitall/bot/maps"
)

// Card #56: supply leaks (overflow sizing, tick-0 penalty probe, freed-slot renewal, exact queued cancel,
// soft endgame, queued-demand visibility, cancel-penalty telemetry).

// longFlow is a long ACTIVE contract on the cheap drill (19), started at tick 5.
func longFlow(id, store int64, qty int) core.Contract {
	return core.Contract{ID: id, SupplierID: 1, StoreID: store, Qty: qty, Price: 19, Duration: 50,
		StartTick: 5, EndTick: 55, Status: core.Active}
}

func plannedSales(t *testing.T, o *core.Obs, id int64) int {
	t.Helper()
	s := mustNew(t, "")
	return s.plans(o, newIndex(o))[id].sales
}

// overflowWorld: tick 20 of 500, cap 50, store 4 sells about 182 a tick on a 300 shelf (3q > shelf, 2q > shelf),
// and an active 50-tick contract delivers exactly its sales. Store 1 (ours too, sharing zone A) is supplied.
func overflowWorld(t *testing.T, stock int) (*core.Obs, int) {
	o := world()
	o.Tick, o.Set.MaxContractDur, o.Set.PlayingTicks = 20, 50, 500
	own(o, 1, 150, 45, 2, 3)
	own(o, 4, stock, 45, 5)
	q := plannedSales(t, o, 4)
	if 3*q <= 300 || q >= 280 {
		t.Fatalf("fixture: want 3q > shelf > q, q = %d", q)
	}
	q1 := plannedSales(t, o, 1)
	o.Contracts = []core.Contract{longFlow(7, 4, q), longFlow(6, 1, q1)}
	return o, q
}

// signsFor: the Signs for one store.
func signsFor(acts []core.Action, store int64) []core.Action {
	var out []core.Action
	for _, a := range kinds(acts, core.Sign) {
		if a.Store == store {
			out = append(out, a)
		}
	}
	return out
}

// With 3q > shelf the old drain term is identically zero and the 5 % margin is signed for 50 ticks (a chronic
// overflow). OverflowSizing keeps the lasting flow at the sales and closes the buffer gap with a short contract.
func TestOverflowSizingThreeQOverShelf(t *testing.T) {
	for _, tc := range []struct {
		params   string
		longSign bool
	}{{`{"overflowSizing": false}`, true}, {"", false}} {
		s := mustNew(t, tc.params)
		knowPenalty(s, 20)
		o, _ := overflowWorld(t, 50)
		acts, _ := s.Act(o)
		long, short := 0, 0
		for _, a := range signsFor(acts, 4) {
			if a.Dur > shortMax {
				long += a.Qty
			} else {
				short += a.Qty
			}
		}
		if (long > 0) != tc.longSign {
			t.Fatalf("%q: long contracts %d units (want any: %v), acts %v", tc.params, long, tc.longSign, acts)
		}
		if tc.params == "" && short == 0 {
			t.Fatalf("the buffer gap is topped up by a short contract: %v", acts)
		}
	}
	// At the buffer, nothing at all is signed (no permanent margin).
	s := mustNew(t, "")
	knowPenalty(s, 20)
	o, q := overflowWorld(t, 0)
	o.Mine[1].Stock = 300 - q - 2 // stock after the next tick = the capped buffer (shelf - qHi - 2)
	if acts, _ := s.Act(o); len(signsFor(acts, 4)) != 0 {
		t.Fatalf("steady state at the buffer: %v", signsFor(acts, 4))
	}
}

// demandEst: the plan while the rating climbs or the customers jump; realized sales (both ways) once stable.
func TestDemandEstimate(t *testing.T) {
	s := mustNew(t, "")
	pl := &plan{sales: 100, rating: 5, shelf: 300, stock: 220, per: []zc{{1, 200}}}
	tr := &track{}
	if h, lo, hi := s.m.demandEst(tr, pl); h != 100 || lo != 100 || hi != 100 {
		t.Fatalf("no history: the plan, got %v %v %v", h, lo, hi)
	}
	for i := 0; i < 10; i++ {
		tr.recordSales(80, 100, 200)
	}
	h, lo, hi := s.m.demandEst(tr, pl)
	if math.Abs(h-80) > 0.5 || lo > h || hi < h || lo < 70 {
		t.Fatalf("cap harvesting at 80 %% on full shelf: got %v %v %v", h, lo, hi)
	}
	// On a lean shelf (< 60% full), do not shrink below plan (prevents tight-stock spiral).
	lean := &plan{sales: 100, rating: 5, shelf: 300, stock: 100, per: []zc{{1, 200}}}
	if h, _, _ := s.m.demandEst(tr, lean); h != 100 {
		t.Fatalf("lean shelf must stay at plan, got %v", h)
	}
	// Climbing (rating below the cap, little history): trust the plan.
	tr2 := &track{}
	tr2.recordSales(50, 100, 200)
	if h, lo, _ := s.m.demandEst(tr2, &plan{sales: 100, rating: 3, shelf: 300, stock: 220, per: []zc{{1, 200}}}); h != 100 || lo != 100 {
		t.Fatalf("climbing: the plan, got %v %v", h, lo)
	}
	// Customers jumped by more than 15 %: trust the plan.
	if h, _, _ := s.m.demandEst(tr, &plan{sales: 100, rating: 5, shelf: 300, stock: 220, per: []zc{{1, 260}}}); h != 100 {
		t.Fatalf("customer jump: the plan, got %v", h)
	}
	// Selling more than planned: never inflate above plan (prevents buy->dump feedback loop).
	tr3 := &track{}
	for i := 0; i < 5; i++ {
		tr3.recordSales(120, 100, 200)
	}
	if h, _, _ := s.m.demandEst(tr3, pl); h != 100 {
		t.Fatalf("never inflate above plan: got %v", h)
	}
	// Switched off: the plan.
	off := mustNew(t, `{"overflowSizing": false}`)
	if h, lo, _ := off.m.demandEst(tr, pl); h != 100 || lo != 100 {
		t.Fatalf("off: got %v %v", h, lo)
	}
}

// The projection: a contract whose deliveries would pile past the shelf over the next ticks is trimmed until
// the projected overflow is no worse than without it.
func TestProjectionRejectsOverflow(t *testing.T) {
	s := mustNew(t, "")
	knowPenalty(s, 20)
	o := world()
	o.Tick, o.Set.MaxContractDur, o.Set.PlayingTicks = 20, 50, 500
	flow := []live{{id: 1, supplier: 1, store: 1, qty: 20, price: 19, duration: 50, start: 5, end: 55}}
	allowed := s.roomQty(o, 100, 50, 20, flow, 30, 10)
	if allowed >= 30 {
		t.Fatalf("30 more a tick on a 100 shelf holding 50 must be trimmed, allowed %d", allowed)
	}
	// Independent check: with the allowed quantity nothing overflows; one more does.
	sim := func(x int) bool {
		st := 50.0
		for k := int64(2); k <= 10; k++ {
			d := 20.0
			if k <= 9 { // the candidate's last delivery is endTick-1 (cancel trick)
				d += float64(x)
			}
			if st+d > 100 {
				return false
			}
			st = math.Max(0, math.Min(100, st+d)-20)
		}
		return true
	}
	if !sim(allowed) || sim(allowed+1) {
		t.Fatalf("allowed %d is not the largest quantity that never overflows", allowed)
	}
	// A short one-off fits whole.
	if got := s.roomQty(o, 100, 50, 20, flow, 25, 3); got != 25 {
		t.Fatalf("a one-delivery top-up of 25 fits, got %d", got)
	}
	// In play: a full shelf and a needed top-up give a trimmed (or no) contract, never an overflowing one.
	s = mustNew(t, "")
	knowPenalty(s, 20)
	o2, q := overflowWorld(t, 250)
	o2.Contracts[0] = longFlow(7, 4, q/2)
	acts, _ := s.Act(o2)
	for _, a := range signsFor(acts, 4) {
		if a.Qty > 300 {
			t.Fatalf("absurd sign %+v", a)
		}
	}
	tr := s.m.track(4)
	pl := s.plans(o2, newIndex(o2))[4]
	_, lo, _ := s.m.demandEst(tr, pl)
	var ls []live
	for i := range o2.Contracts {
		c := &o2.Contracts[i]
		if c.StoreID != 4 {
			continue
		}
		ls = append(ls, live{c.ID, c.SupplierID, c.StoreID, c.Qty, c.Price, c.Duration, c.StartTick, c.EndTick, false})
	}
	for _, a := range signsFor(acts, 4) {
		s1 := math.Max(0, math.Min(300, float64(250+q/2))-lo)
		if got := s.roomQty(o2, 300, s1, lo, ls, a.Qty, a.Dur); got < a.Qty {
			t.Fatalf("signed %+v, the projection allows only %d", a, got)
		}
		ls = append(ls, live{0, a.Supplier, a.Store, a.Qty, a.Price, a.Dur, -1, o2.Tick + int64(a.Dur), false})
	}
}

// Active overflow cancel: a full shelf and a persistent active surplus: the smallest overflowing tranche goes
// (at a measured penalty that makes it pay), never at 100 %, never when switched off.
func TestActiveOverflowCancel(t *testing.T) {
	for _, tc := range []struct {
		pen    int
		params string
		want   bool
	}{{20, `{"activeOverflowCancel": true}`, true}, {100, `{"activeOverflowCancel": true}`, false}, {20, `{"activeOverflowCancel": false}`, false}} {
		s := mustNew(t, tc.params)
		knowPenalty(s, tc.pen)
		o, q := overflowWorld(t, 300)
		small := longFlow(8, 4, 40)
		o.Contracts = append(o.Contracts, small)
		_ = q
		acts, _ := s.Act(o)
		var got []core.Action
		for _, a := range kinds(acts, core.Cancel) {
			got = append(got, a)
		}
		if tc.want {
			if len(got) != 1 || got[0].Contract != 8 || got[0].Tag != "overflow" {
				t.Fatalf("pen %d: cancel the 40-unit surplus tranche, got %v", tc.pen, got)
			}
		} else if len(got) != 0 {
			t.Fatalf("pen %d %s: no overflow cancel, got %v", tc.pen, tc.params, got)
		}
	}
	// Room on the shelf: the surplus refills it, nothing is destroyed yet.
	s := mustNew(t, "")
	knowPenalty(s, 20)
	o, _ := overflowWorld(t, 300)
	o.Contracts = append(o.Contracts, longFlow(8, 4, 40))
	o.Mine[1].Stock = 50 // room on the shelf: no overflow
	if acts, _ := s.Act(o); len(kinds(acts, core.Cancel)) != 0 {
		t.Fatalf("no overflow cancel on a short shelf: %v", kinds(acts, core.Cancel))
	}
}

// probeRound plays tick 0 the way sim does: Act, every action accepted and paid at once (the probe contract
// listed queued), Act on the results (the probe cancel goes out alone), then the cancel's result with the
// refund at the real penalty.
func probeRound(t *testing.T, s *Spice, o *core.Obs, pen int) (cancelSeen bool) {
	t.Helper()
	acts, _ := s.Act(o)
	var probe *core.Action
	var res []core.Result
	for i, a := range acts {
		res = append(res, core.Result{Action: a, OK: true})
		if a.Kind == core.Sign {
			o.Balance -= a.Price * int64(a.Qty) * int64(a.Dur)
			if a.Tag == penProbeTag {
				probe = &acts[i]
			}
		}
	}
	if probe == nil {
		t.Fatalf("pen %d: no penalty probe at tick 0: %v", pen, acts)
	}
	if probe.Dur != 2 || probe.Price*int64(probe.Qty)*2 < 200 {
		t.Fatalf("probe %+v: 2 ticks, at least 200 credits", *probe)
	}
	o.Why, o.Results = core.WhyResults, res
	o.Contracts = append(o.Contracts, core.Contract{ID: 500, SupplierID: probe.Supplier, StoreID: probe.Store,
		Qty: probe.Qty, Price: probe.Price, Duration: 2, StartTick: -1, EndTick: 2, Status: core.Queued, Tag: penProbeTag})
	acts, _ = s.Act(o)
	var cres []core.Result
	for _, a := range acts {
		if a.Kind == core.Cancel && a.Contract == 500 {
			cancelSeen = true
		}
		if a.Kind == core.Sign {
			t.Fatalf("pen %d: a Sign travels with the probe cancel: %v", pen, acts)
		}
		cres = append(cres, core.Result{Action: a, OK: true})
	}
	o.Balance += core.Refund(probe.Price, probe.Qty, 2, -1, 2, 0, pen)
	o.Contracts = o.Contracts[:len(o.Contracts)-1]
	o.Results = cres
	s.Act(o)
	return cancelSeen
}

// The tick-0 probe measures the exact penalty on tick 0, from the balance change around its cancel.
func TestTickZeroPenaltyProbe(t *testing.T) {
	for _, pen := range []int{0, 20, 50, 100} {
		s := mustNew(t, "")
		o := world()
		o.Set.MaxContractDur, o.Set.PlayingTicks = 50, 500
		own(o, 1, 0, 45, 2, 3)
		if !probeRound(t, s, o, pen) {
			t.Fatalf("pen %d: the probe was not cancelled on its result", pen)
		}
		if !s.penKnown() || s.m.penPct != pen || s.sx.penLo != pen || s.sx.penHi != pen {
			t.Fatalf("pen %d: measured [%d, %d] -> %d (known %v)", pen, s.sx.penLo, s.sx.penHi, s.m.penPct, s.penKnown())
		}
		if s.rep["pen_probe_tick"] != 0 || s.rep["pen_probe_direct"] != 1 {
			t.Fatalf("pen %d: not measured on tick 0: %v", pen, s.rep)
		}
		// A high penalty: tick-1 contracts are short and spend at most 55 % of the cash.
		o.Why, o.Results, o.Tick = core.WhyTick, nil, 1
		bal := o.Balance
		acts, _ := s.Act(o)
		var cost int64
		for _, a := range kinds(acts, core.Sign) {
			cost += a.Price * int64(a.Qty) * int64(a.Dur)
			if pen >= 40 && a.Dur > shortMax {
				t.Fatalf("pen %d: tick-1 contract of %d ticks", pen, a.Dur)
			}
		}
		if pen >= 40 && float64(cost) > 0.55*float64(bal) {
			t.Fatalf("pen %d: spent %d of %d at tick 1", pen, cost, bal)
		}
	}
	// No probe when switched off, or when cash is short.
	for _, tc := range []struct {
		params string
		bal    int64
	}{{`{"tick0PenProbe": false}`, 100_000}, {"", 4_000}} {
		s := mustNew(t, tc.params)
		o := world()
		o.Set.MaxContractDur, o.Set.PlayingTicks = 50, 500
		o.Balance = tc.bal
		own(o, 1, 0, 45, 2, 3)
		acts, _ := s.Act(o)
		for _, a := range acts {
			if a.Tag == penProbeTag {
				t.Fatalf("%s balance %d: probe signed", tc.params, tc.bal)
			}
		}
	}
}

// A balance change that does not add up (something else moved it) is not believed: the window decides later.
func TestTickZeroPenaltyProbeNoise(t *testing.T) {
	s := mustNew(t, "")
	o := world()
	o.Set.MaxContractDur, o.Set.PlayingTicks = 50, 500
	own(o, 1, 0, 45, 2, 3)
	o.Balance += 777_777 // shows up as part of the "refund"
	probeRound(t, s, o, 20)
	if s.penKnown() && s.m.penPct != 20 {
		t.Fatalf("noise believed: %d", s.m.penPct)
	}
}

// End to end on the sim engine: the penalty is known on tick 0 at every setting.
func TestTickZeroPenaltyProbeInSim(t *testing.T) {
	if testing.Short() {
		t.Skip("plays full games")
	}
	m := maps.Default()
	for _, pen := range []int{0, 20, 50, 100} {
		cfg := core.DefaultGameConfig()
		cfg.ContractCancelPenaltyPct = pen
		cfg.PlayingTicks = 20
		sp := mustNew(t, "")
		houses := []sim.House{{Name: "us", Strategy: sp, LatencyMs: 20}}
		var awards []sim.Award
		awards = append(awards, sim.Award{Store: m.Stores[0].Name, House: "us", Price: 1000})
		for i := 1; i < 6; i++ {
			b, err := core.New("baseline", nil, int64(i))
			if err != nil {
				t.Fatal(err)
			}
			name := "b" + string(rune('a'+i))
			houses = append(houses, sim.House{Name: name, Strategy: b, LatencyMs: int64(20 + 5*i)})
			awards = append(awards, sim.Award{Store: m.Stores[i].Name, House: name, Price: 1000})
		}
		if _, err := sim.Run(m, cfg, houses, sim.Options{Seed: 1, Awards: awards}); err != nil {
			t.Fatal(err)
		}
		rep := sp.Report()
		if rep["pen_probe_direct"] != 1 || rep["pen_probe_tick"] != 0 || int(rep["pen_est"]) != pen {
			t.Fatalf("pen %d: probe direct %v at tick %v, estimate %v", pen, rep["pen_probe_direct"], rep["pen_probe_tick"], rep["pen_est"])
		}
	}
}

// freedWorld: tick 20 of 500, store 1 (q of about 80 a tick) holds 2q; its contract 7 (q a tick on the cheap
// drill at 19) ends at 22 and is cancelled at 21. The cheap drill is full; 22 and 26 have room.
func freedWorld(t *testing.T) *core.Obs {
	o := world()
	o.Tick, o.Set.MaxContractDur, o.Set.PlayingTicks = 20, 50, 500
	own(o, 1, 160, 45, 2, 3)
	q := plannedSales(t, o, 1)
	if q < 60 || q > 100 {
		t.Fatalf("fixture: store 1 sells %d", q)
	}
	o.Mine[0].Stock = 2 * q
	o.Suppliers[0].Used = o.Suppliers[0].Capacity
	o.Contracts = []core.Contract{{ID: 7, SupplierID: 1, StoreID: 1, Qty: q, Price: 19, Duration: 20,
		StartTick: 3, EndTick: 22, Status: core.Active}}
	return o
}

// Freed-slot renewal: no replacement on a dearer drill at endTick-2; at endTick-1 the cancel and the
// renewal on the slot it frees go out in the same call.
func TestFreedSlotRenewal(t *testing.T) {
	for _, on := range []bool{true, false} {
		params := `{"freedSlotRenew": true}`
		if !on {
			params = `{"freedSlotRenew": false}`
		}
		s := mustNew(t, params)
		knowPenalty(s, 20)
		o := freedWorld(t)
		acts, _ := s.Act(o)
		signs := kinds(acts, core.Sign)
		if on && len(signs) != 0 {
			t.Fatalf("endTick-2 with the freed slot planned: no replacement, got %v", signs)
		}
		if !on && len(signs) == 0 {
			t.Fatalf("switched off: the replacement goes to a dearer drill now")
		}
		// Next tick: endTick-1.
		o.Tick = 21
		o.Contracts = o.Contracts[:1]
		acts, _ = s.Act(o)
		cancelled, renewed := false, false
		for _, a := range acts {
			if a.Kind == core.Cancel && a.Contract == 7 {
				cancelled = true
			}
			if a.Kind == core.Sign && a.Tag != penProbeTag && a.Supplier == 1 {
				renewed = true
				if a.Price < 19 || a.Qty > o.Contracts[0].Qty {
					t.Fatalf("renewal %+v: at least the old offer, at most the freed capacity", a)
				}
			}
		}
		if !cancelled {
			t.Fatalf("on %v: no endTick-1 cancel: %v", on, acts)
		}
		if renewed != on {
			t.Fatalf("on %v: renewal on the freed slot %v: %v", on, renewed, acts)
		}
	}
	// The shelf cannot cover the one-tick gap: overlap-renew on the dearer drill as usual.
	s := mustNew(t, "")
	knowPenalty(s, 20)
	o := freedWorld(t)
	o.Mine[0].Stock = 20
	if acts, _ := s.Act(o); len(kinds(acts, core.Sign)) == 0 {
		t.Fatal("no buffer for the gap: the replacement must be signed now")
	}
	// The cheap drill has room: overlap as usual (zero gap).
	s = mustNew(t, "")
	knowPenalty(s, 20)
	o = freedWorld(t)
	o.Suppliers[0].Used = 0
	o.Mine[0].Stock = 60
	acts, _ := s.Act(o)
	if len(kinds(acts, core.Sign)) == 0 || s.sx.renewHold[7] {
		t.Fatalf("cheap drill with room: overlap-renew now, got %v (hold %v)", acts, s.sx.renewHold[7])
	}
}

// N7: a queued contract is cancelled once its wasted ticks exceed penalty x duration, and the cancel penalty
// is reported by cause.
func TestExactQueuedCancelTiming(t *testing.T) {
	for _, tc := range []struct {
		dur, wait, pen int
		params         string
		known, want    bool
	}{
		{50, 10, 20, `{"exactQueueCancel": true}`, true, false}, // 10 > 10: no
		{50, 11, 20, `{"exactQueueCancel": true}`, true, true},  // 11 > 10
		{5, 1, 20, `{"exactQueueCancel": true}`, true, false},   // 1 > 1: no
		{5, 2, 20, `{"exactQueueCancel": true}`, true, true},
		{50, 11, 20, `{"exactQueueCancel": true}`, false, false}, // the penalty is not measured: keep the option
		{50, 30, 50, `{"exactQueueCancel": true}`, true, true},   // 30 > 25
		{50, 11, 20, `{"exactQueueCancel": false}`, true, false}, // switched off
	} {
		s := mustNew(t, tc.params)
		if tc.known {
			knowPenalty(s, tc.pen)
		}
		o := world()
		o.Set.MaxContractDur, o.Set.PlayingTicks = 50, 500
		o.Tick = 40
		own(o, 1, 200, 45, 2, 3)
		submit := o.Tick - int64(tc.wait)
		o.Contracts = []core.Contract{{ID: 9, SupplierID: 3, StoreID: 1, Qty: 30, Price: 26, Duration: tc.dur,
			StartTick: -1, EndTick: submit + int64(tc.dur), Status: core.Queued}}
		acts, _ := s.Act(o)
		got := false
		var res []core.Result
		for _, a := range kinds(acts, core.Cancel) {
			if a.Contract == 9 {
				got = true
				res = append(res, core.Result{Action: a, OK: true})
			}
		}
		if got != tc.want {
			t.Fatalf("dur %d waited %d pen %d known %v %s: cancel %v, want %v", tc.dur, tc.wait, tc.pen, tc.known, tc.params, got, tc.want)
		}
		if got {
			o.Why, o.Results = core.WhyResults, res
			s.Act(o)
			r := s.Report()
			if r["cancel_penalty"] <= 0 || r["cancel_penalty_queued"] != r["cancel_penalty"] || r["cancel_penalty_last"] != 0 {
				t.Fatalf("telemetry split: %v %v %v", r["cancel_penalty"], r["cancel_penalty_queued"], r["cancel_penalty_last"])
			}
		}
	}
}

// Hidden game length: contracts end at the length the cap implies (with the overrun) until the game outlives
// it; then normal contracts again.
func TestSoftEndgame(t *testing.T) {
	for _, tc := range []struct {
		tick   int64
		params string
		maxDur int
	}{
		{480, `{"softEndgame": true}`, 21},  // 20 left + the overrun tick
		{505, `{"softEndgame": true}`, 50},  // past 10 x cap: the game goes on, so do we
		{480, `{"softEndgame": false}`, 50}, // as before
	} {
		s := mustNew(t, tc.params)
		knowPenalty(s, 20)
		o := world()
		o.Set.MaxContractDur, o.Set.PlayingTicks = 50, 0
		o.Tick = tc.tick
		own(o, 1, 0, 45, 2, 3)
		acts, _ := s.Act(o)
		signs := kinds(acts, core.Sign)
		if len(signs) == 0 {
			t.Fatalf("tick %d: no contract", tc.tick)
		}
		longest := 0
		for _, a := range signs {
			longest = maxInt(longest, a.Dur)
		}
		if longest != tc.maxDur {
			t.Fatalf("tick %d %s: longest contract %d, want %d (%v)", tc.tick, tc.params, longest, tc.maxDur, signs)
		}
	}
}

// Demand queued at a drill (exposeQueuedDemand): busy, and not free capacity.
func TestQueuedDemandVisibility(t *testing.T) {
	s := mustNew(t, "")
	knowPenalty(s, 20)
	o := world()
	o.Tick, o.Set.MaxContractDur, o.Set.PlayingTicks = 20, 50, 500
	own(o, 4, 0, 45, 5)
	for i := range o.Suppliers {
		o.Suppliers[i].Queued = 0
	}
	o.Suppliers[0].Queued = 550 // 600 capacity, 550 waiting: 50 truly free
	acts, _ := s.Act(o)
	on1 := 0
	for _, a := range kinds(acts, core.Sign) {
		if a.Supplier == 1 {
			on1 += a.Qty
			if a.Price < 18+s.p.BusyPremium {
				t.Fatalf("busy drill without the busy premium: %+v", a)
			}
		}
	}
	if on1 > 50 {
		t.Fatalf("took %d at a drill with 50 free behind the queue", on1)
	}
	if off := s.offer(o, &o.Suppliers[0], 18); off < 18+s.p.BusyPremium {
		t.Fatalf("offer %d at a drill with a queue", off)
	}
}
