package spice

import (
	"testing"

	"hackitall/bot/internal/core"
)

// dumpWorld (card #107) is TestNeverShieldWithStockToSpare's store: tick 100 of 500, rivals' average estimated at
// 8 (our cheapest supplier sells at 18), the shelf large and no delivery due: every selling price costs rating.
func dumpWorld(t *testing.T, params string, rating float64) (*Spice, func() (price int64, shield bool)) {
	t.Helper()
	s := mustNew(t, params)
	o := world()
	o.Tick, o.Set.MaxContractDur, o.Set.PlayingTicks = 100, 30, 500
	own(o, 1, 500, 1, 2, 3, 4)
	o.Mine[0].Shelf = 1000
	o.Mine[0].Rating, o.Stores[0].Rating = rating, rating
	s.m.track(1).rivalAvg = 8
	return s, func() (int64, bool) {
		p := priceOf(t, s, o, 1)
		return p, p >= s.shieldFrom(newIndex(o))
	}
}

func TestDumpShieldWhenRivalsSellBelowCost(t *testing.T) {
	for _, rating := range []float64{3, 5} {
		// Off (main): never a shield with stock to spare.
		if _, price := dumpWorld(t, `{"probeTicks": 0, "repWeight": 3}`, rating); true {
			if p, shield := price(); shield {
				t.Fatalf("off, rating %.0f: price %d is a shield", rating, p)
			}
		}
		// On: the rivals' average (8) is below our cost, so the eval weighs the shield and it wins.
		s, price := dumpWorld(t, `{"probeTicks": 0, "repWeight": 3, "dumpShield": true}`, rating)
		p, shield := price()
		if !shield {
			t.Fatalf("on, rating %.0f, rivals at 8: price %d, want the dump shield", rating, p)
		}
		if tr := s.m.track(1); !tr.dsWant || !tr.dsNext {
			t.Fatalf("on: dump shield chosen but not recorded (want %v, next %v)", tr.dsWant, tr.dsNext)
		}
		// After DumpShieldMaxRun shield ticks in a row the store sells (its sale measures the zone again).
		s, price = dumpWorld(t, `{"probeTicks": 0, "repWeight": 3, "dumpShield": true, "dumpShieldMaxRun": 3}`, rating)
		s.m.track(1).dsRun = 3
		if p, shield := price(); shield {
			t.Fatalf("on, run at its cap: price %d is still a shield", p)
		}
		if tr := s.m.track(1); tr.dsWant || tr.dsNext {
			t.Fatalf("run at its cap: dump shield recorded (want %v, next %v)", tr.dsWant, tr.dsNext)
		}
		// Rivals above our cost: no dump, main's choice.
		s, price = dumpWorld(t, `{"probeTicks": 0, "repWeight": 3, "dumpShield": true}`, rating)
		s.m.track(1).rivalAvg = 30
		if p, shield := price(); shield {
			t.Fatalf("on, rivals at 30: price %d is a shield", p)
		}
	}
}

// A dump-shield tick is a choice with its own cap: it does not count towards #20's no-sale rescue, which still
// counts every other no-sale tick.
func TestDumpShieldTickIsNotANoSaleTick(t *testing.T) {
	for _, held := range []bool{false, true} {
		s := mustNew(t, `{"probeTicks": 0, "dumpShield": true}`)
		o := world()
		o.Tick, o.Set.MaxContractDur, o.Set.PlayingTicks = 50, 20, 200
		own(o, 1, 250, 70, 2, 3)
		ix := newIndex(o)
		s.m.resv, s.m.calibrated = 249.5, true
		tr := s.m.track(1)
		per, _, _, _ := s.m.customers(ix, &o.Stores[0], 3)
		for i := 0; i < 3; i++ {
			tr.havePrev, tr.prevStock, tr.dueNext, tr.priceNext, tr.prevRating = true, 250, 0, s.shieldPrice(ix), 3
			tr.dsNext = held
			tr.custNext = append(tr.custNext[:0], per...)
			s.m.observe(ix, 1, 250, 300, 3, s.shieldFrom(ix))
		}
		if held {
			if tr.noSale != 0 || s.m.resv != 249.5 || tr.dsRun != 3 {
				t.Fatalf("3 dump-shield ticks: noSale %d, reservation %.1f, run %d; want 0, 249.5, 3", tr.noSale, s.m.resv, tr.dsRun)
			}
		} else if tr.noSale != 3 || s.m.resv != 0 || tr.dsRun != 0 {
			t.Fatalf("3 plain shield ticks: noSale %d, reservation %.1f, run %d; want the rescue (3, 0, 0)", tr.noSale, s.m.resv, tr.dsRun)
		}
	}
}

// The first sale after a dump-shield run is a probe: its measurement of the rivals' average replaces the estimate
// (smoothed, the end of the dump would take ticks to show), and a store in a run plans no purchases.
func TestDumpShieldProbeAndSupply(t *testing.T) {
	measure := func(run int) (*Spice, float64) {
		s := mustNew(t, `{"probeTicks": 0, "dumpShield": true}`)
		o := world()
		o.Tick, o.Set.MaxContractDur, o.Set.PlayingTicks = 100, 20, 500
		own(o, 1, 250, 30, 2, 3, 4)
		ix := newIndex(o)
		s.m.calibrated = true
		tr := s.m.track(1)
		tr.rivalAvg, tr.avg, tr.rivalsNext, tr.dsRun = 8, 10, 3, run
		per, _, _, _ := s.m.customers(ix, &o.Stores[0], 3)
		tr.havePrev, tr.prevStock, tr.dueNext, tr.priceNext, tr.prevRating = true, 250, 0, 30, 3
		tr.custNext = append(tr.custNext[:0], per...)
		// 50 sold at 30 and a price term x = -0.1 beyond the fulfillment term: the zone average is ~27, far
		// above the estimate of 8.
		ful := (1 - core.DefFulfillmentTarget) * s.m.fulfillReward()
		s.m.observe(ix, 1, 200, 300, 3+ful-0.1*s.m.ratingDeltaScale(), s.shieldFrom(ix))
		return s, tr.rivalAvg
	}
	_, smoothed := measure(0)
	s, probed := measure(2)
	if tr := s.m.track(1); !tr.dsProbe || tr.dsRun != 0 {
		t.Fatalf("sale after a run of 2: probe %v, run %d", tr.dsProbe, tr.dsRun)
	}
	ra := 8 + (smoothed-8)/s.p.AvgSmooth // what the smoothing moved towards
	if smoothed <= 8 || probed < 20 || probed < ra-0.01 || probed > ra+0.01 {
		t.Fatalf("rivals' average after the sale: smoothed %.2f, after a run %.2f, want the measurement %.2f", smoothed, probed, ra)
	}

	// Supply: a store in a run plans no sales (signs() skips it); the same store out of a run does.
	s, _ = dumpWorld(t, `{"probeTicks": 0, "dumpShield": true}`, 3)
	o := world()
	o.Tick, o.Set.MaxContractDur, o.Set.PlayingTicks = 100, 30, 500
	own(o, 1, 20, 30, 2, 3, 4)
	ix := newIndex(o)
	if pl := s.plans(o, ix)[1]; pl == nil || pl.sales <= 0 {
		t.Fatalf("out of a run: plan %+v, want sales", pl)
	}
	s.m.track(1).dsRun = 1
	if pl := s.plans(o, ix)[1]; pl == nil || pl.sales != 0 {
		t.Fatalf("in a run: plan %+v, want no sales", pl)
	}
}
