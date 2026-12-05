package spice

import (
	"testing"

	"hackitall/bot/internal/core"
)

// knowPenalty sets a measured penalty, as calibrate would.
func knowPenalty(s *Spice, pen int) {
	s.sx.init()
	s.sx.penLo, s.sx.penHi, s.sx.penSamples = pen, pen, 1
	s.m.penPct = pen
}

// endMinusOne: tick 9, store 1 with plenty of stock, contract 7 (40 units at 19, 5 ticks, started 6) ends at 10.
func endMinusOne() *core.Obs {
	o := world()
	o.Tick, o.Set.MaxContractDur, o.Set.PlayingTicks = 9, 5, 50
	own(o, 1, 200, 45, 2, 3)
	o.Contracts = []core.Contract{contractOf(7, 1, 40, 5, 6, 10)}
	return o
}

// The penalty is measured from the cash the first cancel returns: balance change between two settled
// ticks, minus our revenue, plus our signs.
func TestPenaltyCalibration(t *testing.T) {
	for _, pen := range []int{0, 20, 50, 100} {
		s := mustNew(t, "")
		o := endMinusOne()
		o.Teams[0].Revenue = 1_000
		acts, _ := s.Act(o)
		c := kinds(acts, core.Cancel)
		if len(c) != 1 || c[0].Contract != 7 {
			t.Fatalf("pen %d: the first endTick-1 cancel is the probe: %v", pen, acts)
		}
		// The server answers: every action accepted, the refund at the real penalty.
		bal := o.Balance
		var res []core.Result
		for _, a := range acts {
			res = append(res, core.Result{Action: a, OK: true})
			if a.Kind == core.Sign {
				bal -= a.Price * int64(a.Qty) * int64(a.Dur)
			}
		}
		bal += core.Refund(19, 40, 5, 6, 10, 9, pen)
		o.Why, o.Results, o.Balance = core.WhyResults, res, bal
		s.Act(o)
		// Next tick: 640 credits of sales.
		o.Why, o.Results, o.Tick = core.WhyTick, nil, 10
		o.Balance, o.Teams[0].Revenue = bal+640, 1_640
		o.Contracts = nil
		s.Act(o)
		if !s.penKnown() || s.sx.penLo > pen || s.sx.penHi < pen || s.m.penPct < pen-5 || s.m.penPct > pen+5 {
			t.Fatalf("pen %d: measured [%d, %d] -> %d (known %v)", pen, s.sx.penLo, s.sx.penHi, s.m.penPct, s.penKnown())
		}
	}
}

// A sample that does not add up (revenue we cannot see, a tick in between) is rejected, not believed.
func TestPenaltyCalibrationRejectsNoise(t *testing.T) {
	s := mustNew(t, "")
	o := endMinusOne()
	o.Teams[0].Revenue = 1_000
	acts, _ := s.Act(o)
	var res []core.Result
	for _, a := range acts {
		res = append(res, core.Result{Action: a, OK: true})
	}
	o.Why, o.Results = core.WhyResults, res
	s.Act(o)
	o.Why, o.Results, o.Tick = core.WhyTick, nil, 10
	o.Balance += 123_457 // no refund matches this at any penalty
	o.Contracts = nil
	s.Act(o)
	if s.penKnown() || s.sx.penSamples != 0 {
		t.Fatalf("noise accepted: [%d, %d]", s.sx.penLo, s.sx.penHi)
	}
}

// endTick-1 cancel at a measured penalty: two ticks of (1 - pen) x price for one delivery worth the
// replacement unit cost. A queued contract that can no longer deliver is cancelled unless nothing comes back.
func TestCancelDecisionByPenalty(t *testing.T) {
	for _, tc := range []struct {
		pen                int
		last, dead, missed bool
	}{{0, true, true, true}, {20, true, true, false}, {50, false, true, false}, {100, false, false, false}} {
		s := mustNew(t, "")
		knowPenalty(s, tc.pen)
		o := endMinusOne()
		o.Contracts = append(o.Contracts, contractOf(8, 1, 30, 5, -1, 11)) // submitted after tick 6: dead at 9
		// Missed its first activation but could still deliver: an option worth keeping, unless cancels are free.
		o.Contracts = append(o.Contracts, contractOf(12, 3, 30, 5, -1, 13))
		acts, _ := s.Act(o)
		got := map[int64]bool{}
		for _, a := range kinds(acts, core.Cancel) {
			got[a.Contract] = true
		}
		if got[7] != tc.last || got[8] != tc.dead || got[12] != tc.missed {
			t.Errorf("pen %d: cancel endTick-1 %v (want %v), dead queued %v (want %v), missed queued %v (want %v)",
				tc.pen, got[7], tc.last, got[8], tc.dead, got[12], tc.missed)
		}
	}
	// The planned cost of a unit follows the measured penalty.
	s := mustNew(t, "")
	knowPenalty(s, 50)
	if f := s.m.costFactor(5); f != 1.25 {
		t.Fatalf("pen 50: no cancel trick at d=5, cost factor %v", f)
	}
	knowPenalty(s, 0)
	if f := s.m.costFactor(5); f != 1 {
		t.Fatalf("pen 0: (5-2)/3, got %v", f)
	}
}

// Before the penalty is known, only one probe: the smallest contract; the others deliver.
func TestOneProbeBeforeThePenaltyIsKnown(t *testing.T) {
	s := mustNew(t, "")
	o := endMinusOne()
	o.Mine[0].Stock = 290
	o.Contracts = []core.Contract{contractOf(7, 1, 40, 5, 6, 10), contractOf(9, 1, 25, 5, 6, 10)}
	acts, _ := s.Act(o)
	c := kinds(acts, core.Cancel)
	if len(c) != 1 || c[0].Contract != 9 {
		t.Fatalf("one probe, the smallest: %v", c)
	}
	// Still unknown next tick: no second bet on the prior while the probe is out.
	o.Tick = 10
	o.Contracts = []core.Contract{contractOf(10, 1, 40, 5, 7, 11)}
	if acts, _ := s.Act(o); len(kinds(acts, core.Cancel)) != 0 {
		t.Fatalf("second cancel before the penalty is measured: %v", acts)
	}
}

// Saturation guard: the endTick-1 cancel gives up ACTIVE capacity only when the next tick is already covered
// by stock and other ACTIVE contracts; a queued replacement does not count.
func TestSaturationGuard(t *testing.T) {
	for _, tc := range []struct {
		name  string
		repl  core.Contract
		stock int
		want  bool
	}{
		{"active replacement", contractOf(8, 1, 120, 5, 9, 13), 0, true},
		{"queued replacement", contractOf(8, 1, 120, 5, -1, 13), 0, false},
		{"no replacement, shelf covers", contractOf(8, 2, 1, 5, 9, 13), 250, true},
	} {
		s := mustNew(t, "")
		knowPenalty(s, 20)
		o := endMinusOne()
		o.Mine[0].Stock = tc.stock
		o.Contracts = append(o.Contracts, tc.repl)
		acts, _ := s.Act(o)
		got := false
		for _, a := range kinds(acts, core.Cancel) {
			got = got || a.Contract == 7
		}
		if got != tc.want {
			t.Errorf("%s: cancel %v, want %v (%v)", tc.name, got, tc.want, acts)
		}
	}
}

// contested: the cheap drill (18) is small, so the room clears at the 22 drill: 18 is contested.
func contested() *core.Obs {
	o := world()
	o.Tick, o.Set.MaxContractDur, o.Set.PlayingTicks = 20, 30, 300
	o.Suppliers[0].Capacity = 200
	own(o, 1, 0, 45, 2, 3)
	return o
}

// A drill that queued us gets a higher offer, stepping toward the clearing price, never above MaxPremium nor
// the price at which the unit is still profitable; the drill order then prefers the cheaper alternative.
func TestOfferEscalationBound(t *testing.T) {
	s := mustNew(t, prePremiums) // the escalation needs room above the flat premiums: the pre-#95 premiums
	o := contested()
	ix := newIndex(o)
	if pc := s.clearingPrice(o, ix); pc != 22 {
		t.Fatalf("clearing price %d", pc)
	}
	s.sx.init()
	cheap := &o.Suppliers[0]
	if off := s.offer(o, cheap, 22); off != 19 {
		t.Fatalf("contested, quiet drill: listed+1, got %d", off)
	}
	prev := int64(19)
	for i := 0; i < 8; i++ {
		c := core.Contract{ID: int64(100 + i), SupplierID: 1, StoreID: 1, Qty: 10, Price: prev, Duration: 30,
			StartTick: -1, EndTick: o.Tick + 29, Status: core.Queued}
		s.noteMiss(o, &c)
		off := s.offer(o, cheap, 22)
		if off < prev || off > 18+s.p.MaxPremium {
			t.Fatalf("miss %d: offer %d after %d (cap %d)", i, off, prev, 18+s.p.MaxPremium)
		}
		prev = off
	}
	if s.avoid[1] <= o.Tick {
		t.Fatal("a drill that queued us is avoided for a while")
	}
	// Profitability: the offer never exceeds what the planned price pays for.
	pl := &plan{price: 26}
	mo := s.maxOffer(pl, 30)
	if float64(mo)*s.m.costFactor(30)*(1+s.p.MinMargin) > 26 {
		t.Fatalf("max offer %d is not profitable at 26", mo)
	}
	// After the avoidance, contracts go to the lowest offer: the escalated cheap drill (24) loses to 22+1.
	o.Tick = s.avoid[1] + 1
	acts, _ := s.Act(o)
	for _, a := range kinds(acts, core.Sign) {
		if a.Supplier == 1 && a.Price > 23 {
			t.Fatalf("paid %d at the cheap drill while 23 buys at the next one: %+v", a.Price, a)
		}
		if a.Price < 18 {
			t.Fatalf("illegal offer %+v", a)
		}
	}
}

// Tick 0 on a contested drill: outbid the crowd (+Tick0Premium), but never above the clearing drill's price.
func TestTickZeroOffer(t *testing.T) {
	s := mustNew(t, "")
	o := contested()
	o.Tick = 0
	s.sx.init()
	if off := s.offer(o, &o.Suppliers[0], 22); off != 18+s.p.Tick0Premium {
		t.Fatalf("tick 0, contested 18: 18+%d, got %d", s.p.Tick0Premium, off)
	}
	if off := s.offer(o, &o.Suppliers[0], 19); off != 19 {
		t.Fatalf("tick 0 offer above the clearing price: %d", off)
	}
	if off := s.offer(o, &o.Suppliers[2], 22); off != 26 {
		t.Fatalf("uncontested 26: no premium, got %d", off)
	}
}

// Pebble defence: never the whole visible free capacity in one contract, and large orders are split.
func TestPebbleDefence(t *testing.T) {
	s := mustNew(t, "")
	o := world()
	o.Set.MaxContractDur, o.Set.PlayingTicks = 5, 50
	own(o, 4, 0, 133, 1, 5)
	o.Suppliers[0].Used = 500 // 100 free on the cheap drill
	acts, _ := s.Act(o)
	per := map[int64]int{}
	for _, a := range kinds(acts, core.Sign) {
		per[a.Supplier] += a.Qty
		if a.Qty > s.p.TrancheQty+s.p.TrancheQty/2 {
			t.Fatalf("one chunk of %d", a.Qty)
		}
	}
	if per[1] >= 100 {
		t.Fatalf("took the whole free capacity of drill 1: %v", per)
	}
}

// Low cash at tick 0 (the auction took almost everything): every store gets stock on tick 2, with short
// contracts sized to the cash, none shorter than 3 ticks.
func TestLowCashBootstrap(t *testing.T) {
	for _, bal := range []int64{3_000, 6_000, 12_000} {
		s := mustNew(t, "")
		o := world()
		o.Set.MaxContractDur, o.Set.PlayingTicks = 50, 500
		o.Balance = bal
		own(o, 1, 0, 133, 2, 3)
		own(o, 4, 0, 133, 5)
		acts, _ := s.Act(o)
		qty := map[int64]int{}
		var cost int64
		for _, a := range kinds(acts, core.Sign) {
			qty[a.Store] += a.Qty
			cost += a.Price * int64(a.Qty) * int64(a.Dur)
			if a.Dur < 3 {
				t.Fatalf("cash %d: contract of %d ticks", bal, a.Dur)
			}
		}
		if qty[1] == 0 || qty[4] == 0 {
			t.Fatalf("cash %d: a store gets nothing: %v", bal, qty)
		}
		if cost > bal-s.p.CashReserve {
			t.Fatalf("cash %d: signed for %d", bal, cost)
		}
	}
}

// Cash already committed by Signs in flight is not spent twice.
func TestInflightCashNotSpentTwice(t *testing.T) {
	s := mustNew(t, "")
	o := world()
	o.Set.MaxContractDur, o.Set.PlayingTicks = 5, 50
	o.Balance = 5_000
	own(o, 1, 0, 133, 2, 3)
	acts, _ := s.Act(o)
	var cost int64
	for _, a := range kinds(acts, core.Sign) {
		cost += a.Price * int64(a.Qty) * int64(a.Dur)
	}
	if cost == 0 {
		t.Fatal("no first contracts")
	}
	// The next tick arrives before the results (slow link) and the balance does not show them yet.
	o.Tick = 1
	acts, _ = s.Act(o)
	var again int64
	for _, a := range kinds(acts, core.Sign) {
		again += a.Price * int64(a.Qty) * int64(a.Dur)
	}
	if cost+again > o.Balance {
		t.Fatalf("signed %d then %d with %d", cost, again, o.Balance)
	}
}
