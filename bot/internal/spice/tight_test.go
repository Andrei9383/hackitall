package spice

import (
	"testing"

	"hackitall/bot/internal/core"
)

// Card #153 (TightSupply): small tranches and a reactive premium capped at pc - 1 on nearly full cheap drills.

const tightOn = `{"tightSupply":true,"tightBumpStart":1}` // the start premium on, to test it

// A tight drill: listed below pc and used >= TightUtil, or a recent miss there. Never with TightSupply off, never on
// a map PremSwitch flagged scarce, never on a drill at or above pc.
func TestTightDetection(t *testing.T) {
	o := contested() // cheap drill 18 (capacity 200), pc 22
	s := mustNew(t, tightOn)
	s.sx.init()
	cheap, mid := &o.Suppliers[0], &o.Suppliers[1]
	cheap.Used = 150 // 75 %
	if s.tight(o, cheap, 22) {
		t.Fatal("75 % used is not tight at tightUtil 0.8")
	}
	cheap.Used = 160 // 80 %
	if !s.tight(o, cheap, 22) {
		t.Fatal("80 % used below pc must be tight")
	}
	if s.tight(o, cheap, 18) {
		t.Fatal("a drill at pc is never tight")
	}
	mid.Used = mid.Capacity
	if s.tight(o, mid, 22) {
		t.Fatal("the pc drill itself is never tight")
	}
	cheap.Used = 0
	s.sx.tightMiss[cheap.ID] = o.Tick - 3
	if !s.tight(o, cheap, 22) {
		t.Fatal("a miss 3 ticks ago keeps the drill tight")
	}
	s.sx.tightMiss[cheap.ID] = o.Tick - int64(s.p.TightMissTicks) - 1
	if s.tight(o, cheap, 22) {
		t.Fatal("an old miss does not")
	}
	cheap.Used = 190
	s.sx.swOn = true
	if s.tight(o, cheap, 22) {
		t.Fatal("off on a map PremSwitch flagged scarce")
	}
	off := mustNew(t, "")
	off.sx.init()
	if off.tight(o, cheap, 22) {
		t.Fatal("TightSupply off (default): never tight")
	}
}

// The tight offer: listed + TightBumpStart at TightUtil, +TightBumpStep over the missed offer at each miss, never
// at or above pc (pc - 1 at most), never below the list price nor the other rules' base offer.
func TestTightOfferCap(t *testing.T) {
	o := contested()
	s := mustNew(t, tightOn)
	s.sx.init()
	cheap := &o.Suppliers[0]
	cheap.Used = 190
	if off := s.tightOffer(o, cheap, 22, 18); off != 19 {
		t.Fatalf("start premium: want 19, got %d", off)
	}
	prev := int64(19)
	for i := 0; i < 6; i++ {
		c := core.Contract{ID: int64(500 + i), SupplierID: 1, StoreID: 1, Qty: 10, Price: prev, Duration: 30,
			StartTick: -1, EndTick: o.Tick + 29, Status: core.Queued, Tag: "tt" + string(rune('a'+i))}
		s.sx.tightTags[c.Tag] = o.Tick - 1
		s.noteMiss(o, &c)
		off := s.tightOffer(o, cheap, 22, 18)
		want := minInt64(prev+1, 21)
		if off != want {
			t.Fatalf("miss %d at %d: want %d, got %d", i, prev, want, off)
		}
		if off >= 22 {
			t.Fatalf("offer %d at or above pc 22", off)
		}
		prev = off
	}
	// A narrow gap: pc = listed + 1 leaves no room for a premium (pc - 1 = list).
	if off := s.tightOffer(o, cheap, 19, 18); off != 18 {
		t.Fatalf("pc 19: want the list price 18, got %d", off)
	}
	// The other rules' base offer is a floor (still capped at pc - 1).
	s2 := mustNew(t, tightOn)
	s2.sx.init()
	if off := s2.tightOffer(o, cheap, 22, 20); off != 20 {
		t.Fatalf("base 20: want 20, got %d", off)
	}
	if off := s2.tightOffer(o, cheap, 22, 23); off != 21 {
		t.Fatalf("base 23: capped at pc - 1 = 21, got %d", off)
	}
	// Below TightUtil (tight only through a recent miss) the start premium does not apply.
	cheap.Used = 0
	if off := s2.tightOffer(o, cheap, 22, 18); off != 18 {
		t.Fatalf("quiet drill: the list price, got %d", off)
	}
}

// The learned tight premium steps down by one after TightDecayTicks ticks without a miss, to the start premium.
func TestTightDecay(t *testing.T) {
	o := contested()
	s := mustNew(t, `{"tightSupply":true,"tightBumpStart":0,"tightDecayTicks":5}`)
	s.sx.init()
	cheap := &o.Suppliers[0]
	cheap.Used = 190
	s.sx.tightBump[1], s.sx.tightTick[1] = 3, o.Tick
	if off := s.tightOffer(o, cheap, 22, 18); off != 21 {
		t.Fatalf("learned 3: want 21, got %d", off)
	}
	o.Tick += 4
	if off := s.tightOffer(o, cheap, 22, 18); off != 21 {
		t.Fatalf("4 clean ticks: still 21, got %d", off)
	}
	o.Tick++
	if off := s.tightOffer(o, cheap, 22, 18); off != 20 {
		t.Fatalf("5 clean ticks: 20, got %d", off)
	}
	for i := 0; i < 3; i++ {
		o.Tick += 5
		s.tightOffer(o, cheap, 22, 18)
	}
	if off := s.tightOffer(o, cheap, 22, 18); off != 18 || s.sx.tightBump[1] != 0 {
		t.Fatalf("decayed to the list price: got %d (bump %d)", off, s.sx.tightBump[1])
	}
}

// A miss below the cap raises the premium and keeps the drill in use; at the cap (pc - 1) the drill is avoided
// as before. An untagged miss (not signed on a tight drill) takes the old path.
func TestTightMissAvoidance(t *testing.T) {
	o := contested()
	s := mustNew(t, tightOn)
	s.sx.init()
	o.Suppliers[0].Used = 190
	c := core.Contract{ID: 900, SupplierID: 1, StoreID: 1, Qty: 10, Price: 19, Duration: 30, StartTick: -1,
		EndTick: o.Tick + 29, Status: core.Queued, Tag: "below"}
	s.sx.tightTags[c.Tag] = o.Tick - 1
	s.noteMiss(o, &c)
	if s.avoid[1] > o.Tick {
		t.Fatal("a miss below the cap must not avoid the drill")
	}
	if s.sx.tightBump[1] != 2 || s.sx.bump[1] != 0 {
		t.Fatalf("tight bump %d (want 2), learned bump %d (want 0)", s.sx.tightBump[1], s.sx.bump[1])
	}
	c2 := core.Contract{ID: 901, SupplierID: 1, StoreID: 1, Qty: 10, Price: 21, Duration: 30, StartTick: -1,
		EndTick: o.Tick + 29, Status: core.Queued, Tag: "atcap"}
	s.sx.tightTags[c2.Tag] = o.Tick - 1
	s.noteMiss(o, &c2)
	if s.avoid[1] <= o.Tick {
		t.Fatal("a miss at the cap avoids the drill")
	}
	d := mustNew(t, tightOn)
	d.sx.init()
	c3 := core.Contract{ID: 902, SupplierID: 1, StoreID: 1, Qty: 10, Price: 18, Duration: 30, StartTick: -1,
		EndTick: o.Tick + 29, Status: core.Queued, Tag: "plain"}
	d.noteMiss(o, &c3)
	if d.avoid[1] <= o.Tick || d.sx.tightBump[1] != 0 {
		t.Fatal("an untagged miss: avoided as before, no tight bump")
	}
}

// Sizing: an order on a tight drill is split into equal tranches of at most TightTrancheQty, at most
// TightMaxTranches of them; with TightSupply off, the old 80-unit tranches.
func TestTightSizing(t *testing.T) {
	s := mustNew(t, tightOn)
	for _, c := range []struct{ qty, want int }{{5, 5}, {20, 20}, {21, 11}, {30, 15}, {45, 15}, {61, 16}, {100, 20}} {
		if got := s.tightQty(c.qty); got != c.want {
			t.Fatalf("tightQty(%d) = %d, want %d", c.qty, got, c.want)
		}
	}
	run := func(params string) []core.Action {
		s := mustNew(t, params)
		knowPenalty(s, 20)
		o := world()
		o.Tick, o.Set.MaxContractDur, o.Set.PlayingTicks = 20, 50, 500
		own(o, 4, 0, 60, 1, 5)
		o.Suppliers[0].Capacity, o.Suppliers[0].Used = 300, 245 // 82 % used: tight; 55 free
		if pc := s.clearingPrice(o, newIndex(o)); pc != 22 {
			t.Fatalf("clearing price %d", pc)
		}
		acts, _ := s.Act(o)
		return kinds(acts, core.Sign)
	}
	n1, sum1 := 0, 0
	for _, a := range run(tightOn) {
		if a.Supplier != 1 {
			continue
		}
		n1++
		sum1 += a.Qty
		if a.Qty > 20 {
			t.Fatalf("tranche of %d on a tight drill", a.Qty)
		}
		if a.Price != 19 {
			t.Fatalf("tight offer: want 19, got %d", a.Price)
		}
	}
	if n1 == 0 || n1 > 8 {
		t.Fatalf("%d tranches on the tight drill", n1)
	}
	if sum1 >= 55 {
		t.Fatalf("took the whole free capacity: %d", sum1)
	}
	for _, a := range run("") {
		if a.Supplier == 1 && a.Price != 18 {
			t.Fatalf("TightSupply off: list price, got %+v", a)
		}
	}
}

// Two cheap tiers below pc (review: game 13's 18 and 19 drills, pc 22): drills are ranked by their effective offer
// (listed + premium), and every drill below pc is capped at the same pc - 1. A tight 18-drill escalated to 21 is
// used only after the 19-drill at its list price; no offer reaches pc.
func TestTightTwoCheapTiers(t *testing.T) {
	s := mustNew(t, `{"tightSupply":true}`)
	knowPenalty(s, 20)
	o := world()
	o.Tick, o.Set.MaxContractDur, o.Set.PlayingTicks = 20, 50, 500
	own(o, 4, 0, 60, 1, 5)
	o.Suppliers[0].Capacity, o.Suppliers[0].Used = 250, 220 // 18: 88 % used, tight
	o.Suppliers = append(o.Suppliers, core.Supplier{ID: 4, Name: "cheap2", Price: 19, Capacity: 100, Queued: -1})
	if pc := s.clearingPrice(o, newIndex(o)); pc != 22 {
		t.Fatalf("clearing price %d", pc)
	}
	s.sx.init()
	s.sx.tightBump[1], s.sx.tightTick[1] = 5, o.Tick // escalated after misses: capped at pc - 1 = 21
	acts, _ := s.Act(o)
	first := -1
	for i, a := range kinds(acts, core.Sign) {
		if a.Price >= 22 && (a.Supplier == 1 || a.Supplier == 4) {
			t.Fatalf("offer at or above pc on a cheap drill: %+v", a)
		}
		if a.Supplier == 1 && a.Price != 21 {
			t.Fatalf("escalated tight 18-drill: want 21 (pc - 1), got %+v", a)
		}
		if a.Supplier == 4 && first < 0 {
			first = i
		}
		if a.Supplier == 1 && first < 0 {
			t.Fatalf("signed on the 18-drill at 21 before the 19-drill at 19: %+v", kinds(acts, core.Sign))
		}
	}
	if first < 0 {
		t.Fatalf("the 19-drill with room was not used: %+v", kinds(acts, core.Sign))
	}
}

// ---------------------------------------------------------------- card #163: TightFix (review of #153)

const (
	c153 = `{"tightSupply":true}`
	c163 = `{"tightSupply":true,"tightFix":true}`
)

// tickDrill: one tick of signs()' offer for a drill (offer, card #163's decay, the tight offer).
func tickDrill(s *Spice, o *core.Obs, sp *core.Supplier, pc int64) int64 {
	off := s.offer(o, sp, pc)
	if s.p.TightSupply && s.p.TightFix {
		s.tightDecay(o, sp)
	}
	if s.tight(o, sp, pc) {
		off = s.tightOffer(o, sp, pc, s.sx.offBase[sp.ID])
	}
	return off
}

// missAt: our contract id at drill 1 (offer price) missed its first activation; tagged = signed as tight.
func missAt(s *Spice, o *core.Obs, id int64, price int64, tagged bool) {
	c := core.Contract{ID: id, SupplierID: 1, StoreID: 1, Qty: 20, Price: price, Duration: 30, StartTick: -1,
		EndTick: o.Tick + 29, Status: core.Queued}
	if tagged {
		c.Tag = "t" + string(rune('A'+id%50))
		s.sx.tightTags[c.Tag] = o.Tick - 1
	}
	s.noteMiss(o, &c)
}

// A1: five tight tranches missing at the cap on one tick doubled the spell five times (48 ticks); with TightFix
// the spell doubles once per tick. Same for the untagged queued contracts a restart sees at once.
func TestTightFixSameTickMisses(t *testing.T) {
	for _, c := range []struct {
		params string
		tagged bool
		spell  int64
	}{{c153, true, 48}, {c163, true, 3}, {c153, false, 48}, {c163, false, 3}} {
		o := contested() // cheap 18, pc 22: the cap is 21
		s := mustNew(t, c.params)
		s.sx.init()
		o.Suppliers[0].Used = 190
		s.sx.tightBump[1], s.sx.tightTick[1] = 3, o.Tick
		for i := 0; i < 5; i++ {
			missAt(s, o, int64(100+i), 21, c.tagged)
		}
		if got := s.avoid[1] - o.Tick; got != c.spell {
			t.Fatalf("%s tagged=%v: 5 misses at the cap on one tick: spell %d, want %d", c.params, c.tagged, got, c.spell)
		}
		o.Tick += 30
		missAt(s, o, 120, 21, c.tagged)
		if c.params == c163 && s.avoid[1]-o.Tick != 3 {
			t.Fatalf("c163: a miss 30 ticks later (spell over + TightMissTicks): fresh spell, got %d", s.avoid[1]-o.Tick)
		}
	}
}

// A2: the review's case pc = listed + 1 (game 20's 19-drills, pc 20) was not a latch: the cap miss arms the learned
// bump (premium 0 < MaxPremium) and its decay resets avoidN after PremDecayTicks. The latch was a miss at a premium
// >= MaxPremium (tick 0: listed + Tick0Premium 3): no learned bump, so avoidN never came back to zero and a miss 119
// clean ticks later got a doubled spell. TightFix resets it TightMissTicks after the spell ended, on every drill.
func TestTightFixAvoidReset(t *testing.T) {
	for _, params := range []string{c153, c163} {
		o := contested()
		o.Suppliers[1].Price = 19 // pc 19 = listed + 1
		s := mustNew(t, params)
		s.sx.init()
		cheap := &o.Suppliers[0]
		cheap.Used = 190
		if pc := s.clearingPrice(o, newIndex(o)); pc != 19 {
			t.Fatalf("pc %d", pc)
		}
		missAt(s, o, 300, 18, true)
		start := o.Tick
		for o.Tick = start + 1; o.Tick <= start+40 && s.sx.avoidN[1] > 0; o.Tick++ {
			tickDrill(s, o, cheap, 19)
		}
		if s.sx.avoidN[1] != 0 {
			t.Fatalf("%s: pc = listed + 1: avoidN %d after 40 clean ticks", params, s.sx.avoidN[1])
		}
	}
	for _, c := range []struct {
		params string
		spell  int64
	}{{c153, 24}, {c163, 3}} {
		o := contested()
		s := mustNew(t, c.params)
		s.sx.init()
		o.Tick = 1
		for i := 0; i < 3; i++ {
			missAt(s, o, int64(400+i), 21, false) // tick-0 contracts at listed + 3 = pc - 1
		}
		for o.Tick = 2; o.Tick <= 120; o.Tick++ {
			tickDrill(s, o, &o.Suppliers[0], 22)
		}
		missAt(s, o, 410, 21, false)
		if got := s.avoid[1] - o.Tick; got != c.spell {
			t.Fatalf("%s: a cap miss 119 clean ticks after the tick-1 misses: spell %d, want %d", c.params, got, c.spell)
		}
	}
}

// A3: the tight premium froze while the drill was not tight and came back when it was tight again; and it stepped
// down once per call, not per elapsed period. TightFix decays it by the ticks elapsed, tight or not.
func TestTightFixDecayElapsed(t *testing.T) {
	for _, c := range []struct {
		params      string
		back, after int64
	}{{c153, 20, 20}, {c163, 18, 18}} {
		o := contested()
		s := mustNew(t, c.params)
		s.sx.init()
		cheap := &o.Suppliers[0]
		s.sx.tightBump[1], s.sx.tightTick[1] = 3, o.Tick
		start := o.Tick
		cheap.Used = 100 // not tight for 60 ticks
		for o.Tick = start + 1; o.Tick < start+60; o.Tick++ {
			tickDrill(s, o, cheap, 22)
		}
		cheap.Used = 190
		if off := tickDrill(s, o, cheap, 22); off != c.back {
			t.Fatalf("%s: tight again 60 ticks later: offer %d, want %d", c.params, off, c.back)
		}
		s2 := mustNew(t, c.params)
		s2.sx.init()
		s2.sx.tightBump[1], s2.sx.tightTick[1] = 3, start
		o.Tick = start + 6 // no call for 6 ticks (3 decay periods)
		if off := tickDrill(s2, o, cheap, 22); off != c.after {
			t.Fatalf("%s: 6 ticks without a call: offer %d, want %d", c.params, off, c.after)
		}
	}
	// Still one step per TightDecayTicks with calls every tick.
	o := contested()
	s := mustNew(t, c163)
	s.sx.init()
	cheap := &o.Suppliers[0]
	cheap.Used = 190
	s.sx.tightBump[1], s.sx.tightTick[1] = 3, o.Tick
	want := []int64{21, 21, 20, 20, 19, 19, 18, 18}
	for i, w := range want {
		if off := tickDrill(s, o, cheap, 22); off != w {
			t.Fatalf("tick +%d: offer %d, want %d", i, off, w)
		}
		o.Tick++
	}
}

// A4: a miss of a contract not signed as tight (tick 0, a top-up signed before the drill filled, a restart) at a
// drill listed below pc took the old path (avoid + learned bump); with TightFix it takes the tight path. A drill at
// or above pc keeps the old path.
func TestTightFixUntagged(t *testing.T) {
	o := contested()
	o.Suppliers[0].Used = 190
	s := mustNew(t, c153)
	s.sx.init()
	missAt(s, o, 500, 18, false)
	if s.avoid[1] <= o.Tick || s.sx.tightBump[1] != 0 {
		t.Fatal("c153: an untagged miss avoids the drill")
	}
	f := mustNew(t, c163)
	f.sx.init()
	missAt(f, o, 501, 18, false)
	if f.avoid[1] > o.Tick || f.sx.tightBump[1] != 1 || f.sx.bump[1] != 0 {
		t.Fatalf("c163: untagged miss below the cap: avoid %d, tight bump %d, bump %d", f.avoid[1]-o.Tick,
			f.sx.tightBump[1], f.sx.bump[1])
	}
	if !f.tight(o, &o.Suppliers[0], 22) {
		t.Fatal("c163: the miss keeps the drill tight")
	}
	c := core.Contract{ID: 502, SupplierID: 2, StoreID: 1, Qty: 20, Price: 22, Duration: 30, StartTick: -1,
		EndTick: o.Tick + 29, Status: core.Queued}
	f.noteMiss(o, &c)
	if f.avoid[2] <= o.Tick || f.sx.tightMiss[2] != 0 {
		t.Fatal("c163: a miss at the pc drill takes the old path")
	}
}

// A5: under a duration cap below TightMinDur, tight orders are not split (short contracts multiply the count).
// Not seen in the sim at T=500 (the measured contract counts are in team/reports/c163-tightfix.md); a guard only.
func TestTightFixShortCap(t *testing.T) {
	run := func(params string, maxDur int) (n int) {
		s := mustNew(t, params)
		knowPenalty(s, 20)
		o := world()
		o.Tick, o.Set.MaxContractDur, o.Set.PlayingTicks = 20, maxDur, 500
		own(o, 4, 0, 60, 1, 5)
		o.Suppliers[0].Capacity, o.Suppliers[0].Used = 300, 245
		acts, _ := s.Act(o)
		for _, a := range kinds(acts, core.Sign) {
			if a.Supplier == 1 && a.Dur == maxDur {
				n++ // the flow order's tranches (not the 3-tick buffer top-up)
			}
		}
		return n
	}
	if a, b := run(c153, 5), run(c163, 5); a < 2 || b != 1 {
		t.Fatalf("cap 5: c153 %d tranches (split), c163 %d (want 1)", a, b)
	}
	if a, b := run(c153, 50), run(c163, 50); a != b || b < 2 {
		t.Fatalf("cap 50: c153 %d tranches, c163 %d: same split", a, b)
	}
}

// A6 (not a bug): noteMiss runs only with drills in view, so clearingPrice never sees an empty list.
func TestTightFixNoSuppliers(t *testing.T) {
	s := mustNew(t, c163)
	o := contested()
	o.Contracts = []core.Contract{{ID: 9, SupplierID: 1, StoreID: 1, Qty: 10, Price: 18, Duration: 30, StartTick: -1,
		EndTick: o.Tick + 20, Status: core.Queued, Tag: "x"}}
	s.Act(o)
	s.sx.tightTags["x"] = o.Tick
	o.Suppliers = nil
	o.Tick++
	s.Act(o) // must not panic
}

// The sawtooth (review): a rival holds listed + 1 for ever; the decay walks us back under it every few ticks. With
// TightDecayMax the period doubles at each repeated miss at one offer (2 -> 4 -> 8): far fewer misses.
func TestTightAdaptiveDecay(t *testing.T) {
	count := func(params string) int {
		o := contested()
		s := mustNew(t, params)
		s.sx.init()
		cheap := &o.Suppliers[0]
		cheap.Used = 190
		misses, pending, id := 0, int64(-1), int64(600)
		for o.Tick = 20; o.Tick < 120; o.Tick++ {
			if pending >= 0 {
				missAt(s, o, id, pending, true)
				id, misses, pending = id+1, misses+1, -1
			}
			if s.avoid[1] > o.Tick {
				continue
			}
			if off := tickDrill(s, o, cheap, 22); off <= 19 {
				pending = off
			}
		}
		return misses
	}
	a, b, c := count(c153), count(c163), count(`{"tightSupply":true,"tightFix":true,"tightDecayMax":8}`)
	if a < 25 || b < 25 || c > 15 {
		t.Fatalf("misses in 100 ticks vs a rival at 19: c153 %d, c163 %d, adaptive %d", a, b, c)
	}
	t.Logf("misses in 100 ticks vs a rival at 19: c153 %d, c163 %d, adaptive (max 8) %d", a, b, c)
}
