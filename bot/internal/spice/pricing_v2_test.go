package spice

import (
	"encoding/json"
	"math"
	"reflect"
	"testing"

	"hackitall/bot/internal/core"
	"hackitall/bot/internal/sim"
	_ "hackitall/bot/internal/sim/baseline"
	"hackitall/bot/maps"
)

// Card #59: pricing & world model v2. Every feature against the failure it fixes, and with its flag off.

// ---- N1 soft hidden-T horizon ----

func TestV2SoftHiddenHorizon(t *testing.T) {
	s := mustNew(t, "")
	o := world()
	// The drivers' estimate without a hint: PlayingTicks = 10 x the cap. With maxContractDurationFraction 0.05
	// the real game is twice as long.
	o.Set.MaxContractDur, o.Set.PlayingTicks = 10, 100
	for _, tick := range []int64{50, 99, 100, 150, 1000} {
		o.Tick = tick
		if s.m.lastTick(o) {
			t.Errorf("tick %d: an estimated length must never make a tick the last one", tick)
		}
		left := s.m.ticksLeft(o)
		switch {
		case tick < 100 && left != int(100-tick):
			t.Errorf("tick %d: before the estimate, left = %d, want %d", tick, left, 100-tick)
		case tick >= 100 && left < maxInt(20, int(tick)/4):
			t.Errorf("tick %d: past the estimate the horizon must expand: left = %d", tick, left)
		}
	}
	// Past 10 x the cap the search still shields, values stock at cost and credits rating.
	o.Tick = 150
	own(o, 1, 50, 40, 2, 3)
	ix := newIndex(o)
	pl := s.plans(o, ix)[1]
	sr := s.newSearch(o, ix, 1, pl)
	if !sr.shield || math.Abs(sr.carry-s.m.unitCost(ix)) > 1e-9 || sr.h <= 0 {
		t.Fatalf("tick 150 of an estimated 100: shield %v carry %v (cost %v) h %v", sr.shield, sr.carry, s.m.unitCost(ix), sr.h)
	}

	// Flag off: the old behaviour (every tick past the estimate is "the last one").
	off := mustNew(t, `{"softHiddenHorizon": false}`)
	if !off.m.lastTick(o) || off.m.ticksLeft(o) != 0 {
		t.Fatalf("flag off: lastTick %v left %d", off.m.lastTick(o), off.m.ticksLeft(o))
	}

	// A hint (a length before any duration cap) is exact: tick T-1 is the last one.
	h := mustNew(t, "")
	h.m.horizon(&core.Obs{Phase: core.Auction, Set: core.Settings{PlayingTicks: 100}})
	o.Tick = 99
	if !h.m.lastTick(o) {
		t.Fatal("hinted length: tick 99 of 100 is the last one")
	}
	// A length that is not 10 x the cap cannot be the drivers' estimate: exact as well.
	x := mustNew(t, "")
	o.Set.PlayingTicks, o.Tick = 120, 119
	if !x.m.lastTick(o) {
		t.Fatal("PlayingTicks 120 with cap 10 is not an estimate: tick 119 is the last one")
	}
}

// ---- censored rating updates ----

// observeAt runs one observation of store 1 (zone A, 100 customers, rivals) at a price, rating prev -> now.
func observeAt(s *Spice, o *core.Obs, price int64, prev, now float64, sold int) {
	ix := newIndex(o)
	tr := s.m.track(1)
	tr.havePrev, tr.prevStock, tr.dueNext, tr.priceNext, tr.prevRating = true, 500, 0, price, prev
	tr.custNext, tr.rivalsNext = []zc{{1, 100}}, 3
	s.m.observe(ix, 1, 500-sold, 1000, now, 1000)
}

func TestV2CensoredRatingAtTheCap(t *testing.T) {
	for _, on := range []bool{true, false} {
		s := mustNew(t, map[bool]string{true: "", false: `{"censoredRatingUpdate": false}`}[on])
		o := world()
		own(o, 1, 500, 45, 2, 3, 4)
		tr := s.m.track(1)
		tr.rivalAvg, tr.avg = 30, 32 // biased low: a dumper once pulled us below 5.0
		// Pinned at 5.0 while selling at 45 to everyone: the price term was at least -0.004, so the zone average
		// is at least 45 / 1.08 = 41.7.
		observeAt(s, o, 45, 5, 5, core.WillingDemand(100, 1.5, 45, 66))
		if !on {
			if tr.rivalAvg != 30 || tr.avg != 32 {
				t.Fatalf("flag off: estimates moved: %v %v", tr.rivalAvg, tr.avg)
			}
			continue
		}
		if lb := 45 / 1.08; tr.avg < lb-1e-6 {
			t.Fatalf("zone average %v below the censored bound %v", tr.avg, lb)
		}
		if tr.rivalAvg <= 30 {
			t.Fatalf("rivals' average not raised toward the bound: %v", tr.rivalAvg)
		}
		first := tr.rivalAvg
		for i := 0; i < 10; i++ {
			observeAt(s, o, 45, 5, 5, core.WillingDemand(100, 1.5, 45, 66))
		}
		if tr.rivalAvg <= first || tr.rivalAvg < 40 {
			t.Fatalf("10 more pinned ticks: rivals' average %v (first %v)", tr.rivalAvg, first)
		}
		// An estimate already above the bound is left alone.
		tr.rivalAvg = 60
		observeAt(s, o, 45, 5, 5, core.WillingDemand(100, 1.5, 45, 66))
		if tr.rivalAvg != 60 {
			t.Fatalf("an estimate above the bound moved: %v", tr.rivalAvg)
		}
	}
}

func TestV2CensoredRatingAtTheFloorRecovers(t *testing.T) {
	s := mustNew(t, "")
	o := world()
	own(o, 1, 500, 45, 2, 3, 4)
	tr := s.m.track(1)
	tr.rivalAvg, tr.avg = 40, 40
	prevR := tr.rivalAvg
	for i := 0; i < 5; i++ {
		observeAt(s, o, 45, 0.5, 0.5, core.WillingDemand(100, 1.5, 45, 66))
		if tr.rivalAvg > 0.95*prevR+1e-9 {
			t.Fatalf("tick %d at the floor: rivals' average %v, want <= %v", i, tr.rivalAvg, 0.95*prevR)
		}
		prevR = tr.rivalAvg
	}
	if floor := 0.5 * s.m.unitCost(newIndex(o)); tr.rivalAvg < floor-1e-9 {
		t.Fatalf("shrunk below half the unit cost: %v < %v", tr.rivalAvg, floor)
	}
	for i := 0; i < 200; i++ {
		observeAt(s, o, 45, 0.5, 0.5, core.WillingDemand(100, 1.5, 45, 66))
	}
	if floor := 0.5 * s.m.unitCost(newIndex(o)); math.Abs(tr.rivalAvg-floor) > 1e-9 {
		t.Fatalf("the shrink stops at half the unit cost: %v vs %v", tr.rivalAvg, floor)
	}
	// Flag off: frozen.
	off := mustNew(t, `{"censoredRatingUpdate": false}`)
	off.m.track(1).rivalAvg = 40
	observeAt(off, o, 45, 0.5, 0.5, core.WillingDemand(100, 1.5, 45, 66))
	if off.m.track(1).rivalAvg != 40 {
		t.Fatal("flag off: the floor must not move the estimate")
	}
}

// ---- asymmetric cap dip ----

func capSearch(asym bool, avail int, rivalAvg, ref float64) *search {
	sr := &search{r: 66, carry: 20, cost: 20, dpc: 1.5, rating: 5, h: 200, vRate: 1, rivalAvg: rivalAvg, avail: avail,
		reward: 0.02, pen: 0.05, scale: 0.05, ful: 0.004, asym: asym, ref: ref, cshare: 1, lo: 1, hi: 65}
	sr.zones = []zview{{zone: 1, pool: 150, rivalVol: 300}}
	sr.w, sr.take = make([]int, 1), make([]int, 1)
	return sr
}

func TestV2AsymCapDip(t *testing.T) {
	// cost of the rating at price p = profit - score.
	cost := func(sr *search, p int64) float64 {
		sc, _, sold := sr.eval(p, false)
		return float64(sold)*(float64(p)-sr.carry) - sc
	}
	// A price-induced dip from 5.0 (everyone served), rivals at 40: refilled in a few ticks.
	on, off := capSearch(true, -1, 40, 40), capSearch(false, -1, 40, 40)
	cOn, cOff := cost(on, 50), cost(off, 50)
	_, w, _ := on.eval(50, false)
	d, _ := on.ratingDelta(50, w, w)
	if d >= 0 {
		t.Fatalf("price 50 should dip from 5.0: d = %v", d)
	}
	if want := d * d / (2 * 0.004); math.Abs(cOn-want) > 1e-9 || cOff < 100*cOn || math.Abs(cOff+d*200) > 1e-9 {
		t.Fatalf("dip %v: cost on %v (want %v), off %v (linear %v)", d, cOn, want, cOff, -d*200)
	}
	// With the cheap dip the search takes a higher price at the cap (when rating value is meaningful and
	// rivals sit low enough that monopoly price would dip from 5.0).
	hiOn, hiOff := capSearch(true, -1, 30, 30), capSearch(false, -1, 30, 30)
	hiOn.vRate, hiOff.vRate = 200, 200
	pOn, _ := hiOn.best()
	pOff, _ := hiOff.best()
	if pOn <= pOff {
		t.Fatalf("at the cap the cheap dip should allow a higher price: on %d off %d", pOn, pOff)
	}
	// A stockout dip stays linear (never accept stockouts lightly).
	so, soOff := capSearch(true, 10, 40, 40), capSearch(false, 10, 40, 40)
	if a, b := cost(so, 50), cost(soOff, 50); math.Abs(a-b) > 1e-9 || a <= 0 {
		t.Fatalf("stockout dip: on %v off %v (must be equal and linear)", a, b)
	}
	// A warrior dumping at 5: the reference price is far above the rivals, no positive drift: linear.
	war, warOff := capSearch(true, -1, 5, 40), capSearch(false, -1, 5, 40)
	if g := war.refillDrift(); g > 0 {
		t.Fatalf("drift against a dumper should be negative: %v", g)
	}
	if a, b := cost(war, 30), cost(warOff, 30); math.Abs(a-b) > 1e-9 {
		t.Fatalf("against a dumper: on %v off %v (must stay linear)", a, b)
	}
}

// ---- N5 own-store exclusion & joint pricing ----

func TestV2OwnStoreNotARival(t *testing.T) {
	o := world()
	own(o, 1, 100, 40)
	own(o, 2, 100, 40, 3) // stores 1 and 2 ours, store 3 a rival's, all in zone A
	ix := newIndex(o)
	s := mustNew(t, "")
	_, total, dCdr, riv := s.m.customers(ix, &o.Stores[0], 3)
	if total != 133 || riv != 1 {
		t.Fatalf("customers %d (engine formula: 400 x 3/9), rivals %d (only the other house)", total, riv)
	}
	if want := 400.0 * 3 / 81; math.Abs(dCdr-want) > 1e-9 {
		t.Fatalf("dC/dr %v, want %v (customers taken from the rival only)", dCdr, want)
	}
	off := mustNew(t, `{"jointOwnZones": false}`)
	_, _, dOff, rOff := off.m.customers(ix, &o.Stores[0], 3)
	if rOff != 2 || math.Abs(dOff-400.0*6/81) > 1e-9 {
		t.Fatalf("flag off: rivals %d dC/dr %v", rOff, dOff)
	}
	if g := s.ownGroups(ix); len(g) != 1 || !reflect.DeepEqual(g[0], []int64{1, 2}) {
		t.Fatalf("groups %v", g)
	}
	if g := off.ownGroups(ix); len(g) != 0 {
		t.Fatalf("flag off: groups %v", g)
	}
}

func TestV2JointSameZonePricing(t *testing.T) {
	price := func(params string) (int64, int64, *Spice) {
		s := mustNew(t, params)
		s.m.ticksHinted = true
		o := world()
		o.Tick, o.Set.MaxContractDur, o.Set.PlayingTicks = 20, 5, 50
		own(o, 1, 200, 40)
		own(o, 2, 200, 40) // two of our stores alone in zone A
		acts, _ := s.Act(o)
		got := map[int64]int64{}
		for _, a := range kinds(acts, core.SetPrice) {
			got[a.Store] = a.Price
		}
		return got[1], got[2], s
	}
	p1, p2, s := price(`{"probeTicks": 0}`)
	q1, q2, _ := price(`{"probeTicks": 0, "jointOwnZones": false}`)
	if p1 <= 0 || p2 <= 0 || q1 <= 0 || q2 <= 0 {
		t.Fatalf("prices on %d %d off %d %d", p1, p2, q1, q2)
	}
	// Alone together: no rival to undercut, the two stores price alike at the monopoly price (no self-undercut).
	pstar := s.m.monopolyPrice(newIndex(world()))
	if p1 != p2 || math.Abs(float64(p1)-pstar) > 2 {
		t.Fatalf("joint prices %d %d, monopoly price %.1f", p1, p2, pstar)
	}
	if p1 < q1 || p2 < q2 {
		t.Fatalf("joint prices %d %d below the self-undercutting ones %d %d", p1, p2, q1, q2)
	}
}

func TestV2JointSearchSeesTheOtherStore(t *testing.T) {
	s := mustNew(t, "")
	s.m.ticksHinted = true
	o := world()
	o.Tick, o.Set.MaxContractDur, o.Set.PlayingTicks = 20, 5, 50
	own(o, 1, 200, 40)
	own(o, 2, 200, 40, 3)
	ix := newIndex(o)
	plans := s.plans(o, ix)
	s.assume[2] = 30
	sr := s.newSearch(o, ix, 1, plans[1])
	z := sr.zones[0]
	if len(z.ownIDs) != 1 || z.ownIDs[0] != 2 || z.ownPrice != 30 || z.ownVol <= 0 || z.rivN != 1 {
		t.Fatalf("zone view %+v", z)
	}
	// Our other store's units at 30 pull the zone average down: a price of 40 now rates worse.
	_, w, _ := sr.eval(40, false)
	d1, _ := sr.ratingDelta(40, w, w)
	s.assume[2] = 50
	s.refreshOwn(sr, &sr.zones[0])
	_, w, _ = sr.eval(40, false)
	d2, _ := sr.ratingDelta(40, w, w)
	if d1 >= d2 {
		t.Fatalf("own store at 30: d %v, at 50: d %v", d1, d2)
	}
}

// ---- zero-stock 1,000,000 shield ----

func TestV2ZeroStockMaxShield(t *testing.T) {
	for _, on := range []bool{true, false} {
		s := mustNew(t, map[bool]string{true: "", false: `{"zeroStockMaxShield": false}`}[on])
		o := world()
		o.Tick, o.Set.MaxContractDur = 20, 5
		own(o, 1, 0, -1, 2, 3)
		ix := newIndex(o)
		p := s.finalPrice(o, ix, 1, s.plans(o, ix)[1])
		want := s.shieldPrice(ix)
		if on {
			want = 1_000_000
		}
		if p != want {
			t.Fatalf("on=%v: empty shelf priced %d, want %d", on, p, want)
		}
		// Nobody is willing at 1,000,000 whatever k is.
		if on && core.WillingDemand(1000, 5, p, 4*1000) != 0 {
			t.Fatal("willing demand at the max price")
		}
	}
	// During the auction a store we just won gets the empty-shelf price.
	s := mustNew(t, "")
	o := auctionWorld()
	o.Stores[0].Owner = "us"
	acts, _ := s.Act(o)
	if p := kinds(acts, core.SetPrice); len(p) != 1 || p[0].Price != 1_000_000 {
		t.Fatalf("auction shield %v", acts)
	}
	// An unexpected delivery on a shelf shielded for being empty is not a no-sale tick.
	o = world()
	own(o, 1, 0, 1_000_000, 2, 3)
	ix := newIndex(o)
	tr := s.m.track(1)
	tr.havePrev, tr.prevStock, tr.dueNext, tr.priceNext, tr.prevRating = true, 0, 300, 1_000_000, 3
	tr.custNext = []zc{{1, 100}}
	s.m.observe(ix, 1, 300, 300, 3, s.shieldFrom(ix))
	if tr.noSale != 0 {
		t.Fatalf("no-sale counted on an empty-shelf shield: %d", tr.noSale)
	}
}

// ---- stockout-inverting calibration ----

func TestV2ZeroSaleCapsTheReservationPrice(t *testing.T) {
	// k = 2: the real reservation price is 44, the default line says 66. Nobody buys at 50.
	s := mustNew(t, `{"stockoutInvertCal": true}`)
	o := world()
	own(o, 1, 500, 50, 2, 3, 4)
	tr := s.m.track(1)
	tr.havePrev, tr.prevStock, tr.dueNext, tr.priceNext, tr.prevRating = true, 500, 0, 50, 3
	tr.custNext, tr.rivalsNext = []zc{{1, 100}}, 3
	ix := newIndex(o)
	s.m.observe(ix, 1, 500, 1000, 3, s.shieldFrom(ix))
	if r := s.m.reservation(ix); r != 50 {
		t.Fatalf("after a zero-sale tick at 50 the reservation price is %v, want 50", r)
	}
	if p := s.finalPrice(o, ix, 1, s.plans(o, ix)[1]); p >= 50 {
		t.Fatalf("next price %d: must be below the proven zero-sale price", p)
	}
	// A sale at or above the bound proves it wrong.
	tr.havePrev, tr.prevStock, tr.priceNext = true, 500, 50
	s.m.observe(ix, 1, 490, 1000, 3, 1000)
	if s.m.maxResv != 0 {
		t.Fatalf("bound kept after a sale at it: %v", s.m.maxResv)
	}
	// An unconfirmed price (the server reports another one) proves nothing.
	u := mustNew(t, `{"stockoutInvertCal": true}`)
	o.Mine[0].Price = 40
	ut := u.m.track(1)
	ut.havePrev, ut.prevStock, ut.priceNext, ut.prevRating, ut.custNext = true, 500, 50, 3, []zc{{1, 100}}
	u.m.observe(newIndex(o), 1, 500, 1000, 3, 1000)
	if u.m.maxResv != 0 {
		t.Fatal("bound from a price the server did not confirm")
	}
}

func TestV2StockoutInversionAndUpwardProbe(t *testing.T) {
	// k = 4, dpc 3: at 40 the real willing demand is 164; the model (k 3, dpc 1.5) says 59 and stocks 60.
	s := mustNew(t, `{"probeTicks": 0, "stockoutInvertCal": true}`)
	s.m.ticksHinted = true
	o := world()
	o.Tick, o.Set.MaxContractDur, o.Set.PlayingTicks = 20, 5, 50
	own(o, 1, 0, 40, 2, 3, 4)
	tr := s.m.track(1)
	tr.havePrev, tr.prevStock, tr.dueNext, tr.priceNext, tr.prevRating = true, 0, 60, 40, 3
	tr.custNext, tr.rivalsNext, tr.avg, tr.rivalAvg = []zc{{1, 100}}, 3, 40, 40
	ix := newIndex(o)
	willing := core.WillingDemand(100, 3, 40, 88)
	f := 60 / float64(willing)
	rating := 3 - (0.8-f)*0.05
	s.m.observe(ix, 1, 0, 1000, rating, s.shieldFrom(ix))
	floorDpc := 60.0 / 100 / (1 - 40.0/66) * 1.05
	if s.m.dpc < 2*floorDpc || tr.upProbe != 40 {
		t.Fatalf("dpc %v (lower bound alone: %v), up-probe %d", s.m.dpc, floorDpc, tr.upProbe)
	}
	// Next tick with stock: one price 15% above.
	o.Tick = 21
	o.Mine[0].Stock = 300
	ix = newIndex(o)
	if p := s.finalPrice(o, ix, 1, s.plans(o, ix)[1]); p < 46 {
		t.Fatalf("up-probe price %d, want >= 46", p)
	}
	if tr.upProbe != 0 {
		t.Fatal("the up-probe is used once")
	}
	// Flag off: only the old lower bound.
	off := mustNew(t, `{"stockoutInvertCal": false}`)
	ot := off.m.track(1)
	ot.havePrev, ot.prevStock, ot.dueNext, ot.priceNext, ot.prevRating = true, 0, 60, 40, 3
	ot.custNext, ot.rivalsNext, ot.avg, ot.rivalAvg = []zc{{1, 100}}, 3, 40, 40
	off.m.observe(newIndex(o), 1, 0, 1000, rating, 1000)
	if math.Abs(off.m.dpc-floorDpc) > 1e-9 || ot.upProbe != 0 {
		t.Fatalf("flag off: dpc %v (want %v) up-probe %d", off.m.dpc, floorDpc, ot.upProbe)
	}
}

// ---- N4 public calibration ----

func TestV2TickOneStockoutPenaltyScale(t *testing.T) {
	s := mustNew(t, `{"publicCalibrate": true}`)
	o := world()
	own(o, 1, 0, -1, 2, 3, 4, 5, 6)
	o.Tick = 0
	s.m.observePublic(newIndex(o))
	// Tick 1: nobody has stock; every store with demand drops by target x penalty (here 0.1, not 0.05).
	o.Tick = 1
	for i := range o.Stores {
		o.Stores[i].Rating = 3 - 0.8*0.1
	}
	s.m.observePublic(newIndex(o))
	if math.Abs(s.m.stockoutPen()-0.1) > 1e-6 {
		t.Fatalf("stockout penalty scale %v, want 0.1", s.m.stockoutPen())
	}
	off := mustNew(t, `{"publicCalibrate": false}`)
	o.Tick = 0
	off.m.observePublic(newIndex(o))
	o.Tick = 1
	off.m.observePublic(newIndex(o))
	if off.m.stockoutPen() != core.DefStockoutPenalty {
		t.Fatal("flag off: default penalty")
	}
}

func TestV2MonopolyRewardScale(t *testing.T) {
	s := mustNew(t, `{"publicCalibrate": true}`)
	o := world()
	o.Stores[0].Owner, o.Stores[4].Owner = "r1", "r2" // store 1 alone in zone A, store 5 alone in zone B
	o.Stores[1].Owner = ""
	r := 3.0
	for tick := int64(5); tick <= 8; tick++ {
		o.Tick = tick
		o.Stores[0].Rating, o.Stores[4].Rating = r, r
		s.m.observePublic(newIndex(o))
		r += 0.2 * 0.03 // reward scale 0.03: a full-service monopoly gains (1 - 0.8) x 0.03 a tick
	}
	if math.Abs(s.m.fulfillReward()-0.03) > 1e-6 {
		t.Fatalf("reward scale %v, want 0.03", s.m.fulfillReward())
	}
}

func TestV2RivalPriceFromRevenue(t *testing.T) {
	setup := func() (*Spice, *core.Obs) {
		s := mustNew(t, `{"publicCalibrate": true}`)
		o := world()
		own(o, 1, 100, 40, 2) // store 2 belongs to r1; zone A: ratings 3 and 3, so r1 has 200 customers
		o.Teams[1].Revenue = 1000
		o.Tick = 5
		s.m.observePublic(newIndex(o))
		return s, o
	}
	// r1 sold at 50: willing = round(300 x (1 - 50/66)) = 73, revenue 3650; its rating fell (price above average).
	s, o := setup()
	o.Tick = 6
	o.Teams[1].Revenue += 50 * int64(core.WillingDemand(200, 1.5, 50, 66))
	o.Stores[1].Rating = 3 - 0.01
	s.m.observePublic(newIndex(o))
	if p := s.m.pub.inferred[2]; p != 50 {
		t.Fatalf("inferred %v, want 50", p)
	}
	// Same revenue, but its rating rose by more than the fulfillment bonus: priced below the average, the
	// cheap root.
	s, o = setup()
	o.Tick = 6
	o.Teams[1].Revenue += 50 * int64(core.WillingDemand(200, 1.5, 50, 66))
	o.Stores[1].Rating = 3 + 0.01
	s.m.observePublic(newIndex(o))
	if p := s.m.pub.inferred[2]; p <= 0 || p >= 33 {
		t.Fatalf("inferred %v, want the root below R/2 = 33", p)
	}
	// The inferred price feeds the rivals' average before we measured it.
	ix := newIndex(o)
	pl := s.plans(o, ix)[1]
	if inf := s.inferredRivalAvg(ix, pl); math.Abs(inf-s.m.pub.inferred[2]) > 1e-9 {
		t.Fatalf("inferred zone average %v", inf)
	}
}

// ---- public prices ----

func TestV2PublicRivalPrices(t *testing.T) {
	s := mustNew(t, "")
	s.m.ticksHinted = true
	o := world()
	o.Tick, o.Set.MaxContractDur, o.Set.PlayingTicks = 20, 5, 50
	own(o, 1, 200, 40, 2, 3)
	o.Stores[1].PublicPrice, o.Stores[2].PublicPrice = 30, 50
	ix := newIndex(o)
	sr := s.newSearch(o, ix, 1, s.plans(o, ix)[1])
	w30, w50 := float64(core.WillingDemand(133, 1.5, 30, 66)), float64(core.WillingDemand(133, 1.5, 50, 66))
	if want := (30*w30 + 50*w50) / (w30 + w50); math.Abs(sr.zones[0].rivalPrice-want) > 1e-9 || math.Abs(sr.rivalAvg-want) > 1e-9 {
		t.Fatalf("zone rival price %v / %v, want %v", sr.zones[0].rivalPrice, sr.rivalAvg, want)
	}
	// Every rival priced out: no rival units, no price term from them.
	o.Stores[1].PublicPrice, o.Stores[2].PublicPrice = 1_000_000, 1_000_000
	sr = s.newSearch(o, newIndex(o), 1, s.plans(o, newIndex(o))[1])
	if sr.zones[0].rivalVol != 0 {
		t.Fatalf("rivals at the shield still sell %v", sr.zones[0].rivalVol)
	}
}

// ---- rival drain ----

func TestV2RivalDrain(t *testing.T) {
	mk := func(w float64) *search {
		sr := capSearch(false, -1, 40, 40)
		sr.rating, sr.drainW = 3, w
		sr.zones[0].rivN, sr.zones[0].rivRating, sr.zones[0].dcdr = 2, 6, 1
		sr.dcdrSum = 1
		return sr
	}
	on, off := mk(0.35), mk(0)
	_, w, _ := on.eval(35, false)
	if _, drain := on.ratingDelta(35, w, w); drain <= 0 || drain > 0.35*0.05+1e-12 {
		t.Fatalf("drain below the rivals' price: %v", drain)
	}
	if _, drain := off.ratingDelta(35, w, w); drain != 0 {
		t.Fatalf("weight 0: drain %v", drain)
	}
	_, w, _ = on.eval(45, false)
	if _, drain := on.ratingDelta(45, w, w); drain != 0 {
		t.Fatalf("above the rivals' price: drain %v", drain)
	}
	if a, _, _ := on.eval(35, false); a <= func() float64 { b, _, _ := off.eval(35, false); return b }() {
		t.Fatal("the drain must add to the score")
	}
}

// ---- N6 edge riding ----

func TestV2EdgeRiding(t *testing.T) {
	price := func(params string, dip int64) (int64, *Spice) {
		s := mustNew(t, params)
		s.m.ticksHinted = true
		o := world()
		o.Tick, o.Set.MaxContractDur, o.Set.PlayingTicks = 20, 5, 50
		o.Stores[0].Rating = 5
		own(o, 1, 300, 36, 2, 3, 4)
		tr := s.m.track(1)
		tr.capTicks, tr.lastSell, tr.dipTick, tr.rivalAvg = 4, 36, dip, 36
		ix := newIndex(o)
		return s.finalPrice(o, ix, 1, s.plans(o, ix)[1]), s
	}
	pOff, _ := price(`{"probeTicks": 0, "edgeRiding": false}`, -1000)
	pOn, s := price(`{"probeTicks": 0, "edgeRiding": true}`, -1000)
	pFrozen, _ := price(`{"probeTicks": 0, "edgeRiding": true}`, 18)
	top := int64(math.Round(s.m.monopolyPrice(newIndex(world()))))
	if pOn < pOff || pOn < 37 || pOn > top {
		t.Fatalf("pinned at 5.0: edge price %d (search alone %d, last 36, monopoly %d)", pOn, pOff, top)
	}
	if pFrozen > pOn || pFrozen < pOff {
		t.Fatalf("after a dip 2 ticks ago: %d (on %d, off %d)", pFrozen, pOn, pOff)
	}
	// Same tick, called again: the same price.
	o := world()
	o.Tick, o.Set.MaxContractDur, o.Set.PlayingTicks = 20, 5, 50
	o.Stores[0].Rating = 5
	own(o, 1, 300, 36, 2, 3, 4)
	ix := newIndex(o)
	if again := s.finalPrice(o, ix, 1, s.plans(o, ix)[1]); again != pOn {
		t.Fatalf("second call of the tick: %d, first %d", again, pOn)
	}
}

// ---- params & determinism ----

func TestV2ParamsDefaultsOnAndValidated(t *testing.T) {
	p := DefaultParams()
	if !p.SoftHiddenHorizon || !p.CensoredRatingUpdate || !p.AsymCapDip || !p.JointOwnZones || !p.ZeroStockMaxShield ||
		!p.UsePublicPrice || p.StockoutInvertCal || p.PublicCalibrate || p.EdgeRiding || p.RivalDrainWeight != 0 {
		t.Fatalf("v2 defaults: %+v", p)
	}
	for _, bad := range []string{`{"rivalDrainWeight": -0.1}`, `{"rivalDrainWeight": 1.5}`} {
		if _, err := ParseParams(json.RawMessage(bad)); err == nil {
			t.Fatalf("%s must be refused", bad)
		}
	}
}

func TestV2DeterministicHiddenShortCapGame(t *testing.T) {
	m := maps.Default()
	cfg := core.DefaultGameConfig()
	cfg.PlayingTicks, cfg.MaxContractDurationFraction = 120, 0.05
	run := func() *sim.Result {
		hs := make([]sim.House, 8)
		for i := range hs {
			name := "baseline"
			if i == 0 {
				name = "spice"
			}
			st, err := core.New(name, nil, int64(i+1))
			if err != nil {
				t.Fatal(err)
			}
			hs[i] = sim.House{Name: string(rune('a' + i)), Strategy: st, LatencyMs: int64(20 + 9*i)}
		}
		r, err := sim.Run(m, cfg, hs, sim.Options{Seed: 11, HideTicks: true})
		if err != nil {
			t.Fatal(err)
		}
		return r
	}
	a, b := run(), run()
	if !reflect.DeepEqual(a, b) {
		t.Fatal("same seed, different games")
	}
	for _, h := range a.Houses {
		if h.Strategy == "spice" && (h.Tel.Panics != 0 || h.Report["panics"] != 0) {
			t.Fatalf("spice panicked: %+v", h.Report)
		}
	}
}
