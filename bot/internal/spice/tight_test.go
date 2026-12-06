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
