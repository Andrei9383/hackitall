package spice

import (
	"testing"

	"hackitall/bot/internal/core"
)

// prePremiums: spice's premium defaults before card #95 changed them (offer +1, busy +2, tick 0 +2, cap 6).
const prePremiums = `{"offerPremium":1,"busyPremium":2,"maxPremium":6,"tick0Premium":2}`

// Card #95: the tick-0 premium is not capped by MaxPremium (variant B sets maxPremium 2 and must still be able to
// offer tick0Premium 3); MaxPremium still caps the learned and busy premiums. At the defaults (2 <= 6) nothing moves.
func TestTickZeroCapIndependent(t *testing.T) {
	s := mustNew(t, `{"offerPremium":0,"busyPremium":0,"maxPremium":2,"tick0Premium":3}`)
	o := contested()
	o.Tick = 0
	s.sx.init()
	if off := s.offer(o, &o.Suppliers[0], 22); off != 21 {
		t.Fatalf("tick 0, contested 18, tick0Premium 3 with maxPremium 2: want 21, got %d", off)
	}
	if off := s.offer(o, &o.Suppliers[0], 20); off != 20 {
		t.Fatalf("tick 0 premium above the clearing drill: %d", off)
	}
	o.Tick = 5
	s.sx.bump[1] = 5
	s.sx.bumpTick[1] = 5
	if off := s.offer(o, &o.Suppliers[0], 22); off != 20 {
		t.Fatalf("learned premium 5 under maxPremium 2: want 20, got %d", off)
	}
	// The pre-#95 premiums: the same offers as the old single cap (tick 0: +2, learned premium capped at 6).
	d := mustNew(t, prePremiums)
	d.sx.init()
	o.Tick = 0
	if off := d.offer(o, &o.Suppliers[0], 30); off != 20 {
		t.Fatalf("pre-#95 premiums at tick 0: want 20, got %d", off)
	}
	o.Tick = 5
	d.sx.bump[1], d.sx.bumpTick[1] = 9, 5
	if off := d.offer(o, &o.Suppliers[0], 30); off != 24 {
		t.Fatalf("pre-#95 premiums, learned 9: capped at 18+6, got %d", off)
	}
}

// The defaults since card #95: no flat premium on a contested drill, busy or not; tick 0 one above the +2 crowd;
// the learned premium at most +2.
func TestDefaultPremiums(t *testing.T) {
	s := mustNew(t, "")
	o := contested()
	s.sx.init()
	cheap := &o.Suppliers[0]
	if off := s.offer(o, cheap, 22); off != 18 {
		t.Fatalf("contested, quiet drill: listed, got %d", off)
	}
	cheap.Used = cheap.Capacity * 9 / 10
	if off := s.offer(o, cheap, 22); off != 18 {
		t.Fatalf("contested, busy drill: listed, got %d", off)
	}
	s.sx.bump[1], s.sx.bumpTick[1] = 5, o.Tick
	if off := s.offer(o, cheap, 22); off != 20 {
		t.Fatalf("learned premium 5: capped at 18+2, got %d", off)
	}
	o.Tick = 0
	s.sx.init()
	cheap.Used = 0
	if off := s.offer(o, cheap, 22); off != 21 {
		t.Fatalf("tick 0: 18+3, got %d", off)
	}
}

// CostPremium (not OfferPremium) is what the world model adds to the unit cost: an offer change alone does not
// move prices or store values.
func TestCostPremiumDecoupled(t *testing.T) {
	o := contested()
	ix := newIndex(o)
	base := mustNew(t, "").m.unitCost(ix)
	if c := mustNew(t, `{"offerPremium":0}`).m.unitCost(ix); c != base {
		t.Fatalf("offerPremium moved the unit cost: %v vs %v", c, base)
	}
	if c := mustNew(t, `{"costPremium":0}`).m.unitCost(ix); c >= base {
		t.Fatalf("costPremium 0 must lower the unit cost: %v vs %v", c, base)
	}
	if _, err := New([]byte(`{"costPremium":-1}`), 1); err == nil {
		t.Fatal("negative costPremium accepted")
	}
}

// PremEvidence: the learned premium is paid only within PremDecayTicks of the last miss at that drill and only on a
// contract that would not fit beside what got ahead of us at that miss.
func TestPremEvidence(t *testing.T) {
	s := mustNew(t, `{"offerPremium":0,"busyPremium":0,"premEvidence":true}`)
	o := contested() // tick 20, cheap drill 18 with capacity 200
	s.sx.init()
	cheap := &o.Suppliers[0]
	// We signed 150 of the 180 free at tick 19 at the listed price and missed: more than 30 got ahead of us.
	s.sx.signFree["miss"] = freeAt{180, 19}
	c := core.Contract{ID: 50, SupplierID: 1, StoreID: 1, Qty: 150, Price: 18, Duration: 30, StartTick: -1,
		EndTick: 49, Status: core.Queued, Tag: "miss"}
	s.noteMiss(o, &c)
	if s.sx.block[1] != 31 || s.sx.missTick[1] != 20 || s.sx.bump[1] <= 0 {
		t.Fatalf("after the miss: block %d missTick %d bump %d", s.sx.block[1], s.sx.missTick[1], s.sx.bump[1])
	}
	if _, ok := s.sx.signFree["miss"]; ok {
		t.Fatal("the miss's sign record was not consumed")
	}
	bump := s.sx.bump[1]
	cheap.Used = 20 // 180 free again
	if off := s.offer(o, cheap, 22); off != 18+bump || s.sx.offBase[1] != 18 {
		t.Fatalf("offer %d (base %d), want 18+%d (18)", off, s.sx.offBase[1], bump)
	}
	if s.bumpNeeded(cheap, 100, 0) {
		t.Fatal("100 fits beside the 31 that got ahead of us in 180 free: no premium")
	}
	if !s.bumpNeeded(cheap, 150, 0) || !s.bumpNeeded(cheap, 100, 60) {
		t.Fatal("150 (or 100 after 60 placed) does not fit beside the 31: premium")
	}
	// PremDecayTicks later without a miss: the learned premium is gone (not decayed by one).
	o.Tick = 20 + int64(s.p.PremDecayTicks)
	if off := s.offer(o, cheap, 22); off != 18 || s.sx.bump[1] != 0 {
		t.Fatalf("stale evidence: offer %d bump %d", off, s.sx.bump[1])
	}
	// Without premEvidence the old decay holds: one step per PremDecayTicks.
	d := mustNew(t, prePremiums)
	d.sx.init()
	d.sx.bump[1], d.sx.bumpTick[1] = 4, 20
	if off := d.offer(o, cheap, 22); off != 18+3 {
		t.Fatalf("default decay: want 21, got %d", off)
	}
}

// PremEvidence end to end: after a miss at the cheap drill, a contract there that fits beside what got ahead of
// us goes at the listed price; one that does not (after our own earlier contracts there) carries the premium.
func TestPremEvidenceSigns(t *testing.T) {
	s := mustNew(t, `{"offerPremium":0,"busyPremium":0,"premEvidence":true}`)
	o := contested()
	o.Suppliers[0].Capacity = 600
	own(o, 1, 0, 45, 2, 3)
	s.sx.init()
	s.sx.signFree["miss"] = freeAt{400, 19}
	c := core.Contract{ID: 50, SupplierID: 1, StoreID: 1, Qty: 300, Price: 18, Duration: 30, StartTick: -1,
		EndTick: 49, Status: core.Queued, Tag: "miss"}
	s.noteMiss(o, &c) // more than 100 got ahead of us: block 101
	s.avoid[1] = 0
	o.Suppliers[0].Used = 400 // 200 free: 99 fit beside the 101
	acts, _ := s.Act(o)
	placed, cheap, bumped := 0, 0, 0
	for _, a := range kinds(acts, core.Sign) {
		if a.Supplier != 1 {
			continue
		}
		cheap++
		fits := placed+a.Qty <= 200-101
		if fits && a.Price != 18 {
			t.Fatalf("%d units fit beside the crowd (%d placed before) but paid %d: %+v", a.Qty, placed, a.Price, acts)
		}
		if !fits && a.Price == 18 {
			t.Fatalf("%d units do not fit beside the crowd (%d placed before) and paid no premium: %+v", a.Qty, placed, acts)
		}
		if !fits {
			bumped++
		}
		placed += a.Qty
	}
	if cheap < 2 || bumped == 0 {
		t.Fatalf("want a premium-free and a premium contract at the cheap drill: %+v", acts)
	}
}

// Telemetry: accepted Signs add their premium to premium_spend and to the source that set it.
func TestPremiumTelemetry(t *testing.T) {
	s := mustNew(t, "")
	o := contested()
	o.Tick = 0
	own(o, 1, 0, 45, 2, 3)
	o.Mine = o.Mine[:1]
	acts, _ := s.Act(o)
	var res []core.Result
	var want float64
	for _, a := range kinds(acts, core.Sign) {
		res = append(res, core.Result{Action: a, OK: true})
		for _, sp := range o.Suppliers {
			if sp.ID == a.Supplier && a.Price > sp.Price {
				want += float64(a.Price-sp.Price) * float64(a.Qty) * float64(a.Dur)
			}
		}
	}
	if want == 0 {
		t.Fatalf("no premium contract at tick 0: %+v", acts)
	}
	o.Why, o.Results = core.WhyResults, res
	s.Act(o)
	r := s.Report()
	if r["premium_spend"] != want || r["premium_t0"] != want {
		t.Fatalf("premium_spend %v premium_t0 %v, want %v (%v)", r["premium_spend"], r["premium_t0"], want, r)
	}
	if len(s.sx.premTag) != 0 {
		t.Fatalf("premTag not drained: %v", s.sx.premTag)
	}
}
