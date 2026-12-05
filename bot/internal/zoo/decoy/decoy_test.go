package decoy

import (
	"testing"

	"hackitall/bot/internal/core"
	"hackitall/bot/internal/zoo/zootest"
)

func newBot(t *testing.T, raw string) *Bot {
	t.Helper()
	s, err := core.New("decoy", []byte(raw), 1)
	if err != nil {
		t.Fatal(err)
	}
	return s.(*Bot)
}

func bids(acts []core.Action) []core.Action {
	var out []core.Action
	for _, a := range acts {
		if a.Kind == core.Bid {
			out = append(out, a)
		}
	}
	return out
}

func TestRejectsUnknownParams(t *testing.T) {
	if _, err := core.New("decoy", []byte(`{"nope":1}`), 1); err == nil {
		t.Fatal("unknown param accepted")
	}
	if _, err := core.New("decoy", []byte(`{"ceiling":0.5,"rescueCeiling":0.4}`), 1); err == nil {
		t.Fatal("rescue ceiling below the ceiling accepted")
	}
}

// The grid: 6k, 9k, 12k ... 21k, then the 22k ceiling, then nothing (100k start).
func TestBidGrid(t *testing.T) {
	b := newBot(t, "")
	o := zootest.Auction(9000)
	for _, c := range []struct{ high, want int64 }{
		{0, 6000}, {100, 6000}, {6000, 9000}, {8999, 9000}, {9000, 12000}, {20000, 21000}, {21000, 22000},
		{21500, 22000}, {22000, 0}, {50000, 0},
	} {
		if got := b.NextBid(o, c.high, ModePush); got != c.want {
			t.Errorf("NextBid(%d) = %d, want %d", c.high, got, c.want)
		}
	}
	if got := b.NextBid(o, 30000, ModeRescue); got != 33000 {
		t.Errorf("rescue NextBid(30000) = %d, want 33000", got)
	}
	if got := b.NextBid(o, 44000, ModeRescue); got != 45000 {
		t.Errorf("rescue NextBid(44000) = %d, want the 45,000 rescue ceiling", got)
	}
}

// Opening rounds: it raises only a contested store, early in the round, and stops at the ceiling.
func TestPushRoundsRaiseContestedStores(t *testing.T) {
	o := zootest.Auction(8000) // 2 s into a 10 s round, rival leads at 100
	acts, _ := newBot(t, "").Act(o)
	b := bids(acts)
	if len(b) != 1 || b[0].Amount != 6000 || b[0].Tag != string(ModePush) {
		t.Fatalf("push bid %+v, want 6,000 (push)", acts)
	}
	o = zootest.Auction(8000)
	o.Open[0].HighBid, o.Open[0].Leader = 0, ""
	if acts, _ := newBot(t, "").Act(o); len(bids(acts)) != 0 {
		t.Fatalf("bid on an uncontested opening round: %+v", acts)
	}
	o = zootest.Auction(8000)
	o.Open[0].HighBid = 22000
	if acts, _ := newBot(t, "").Act(o); len(bids(acts)) != 0 {
		t.Fatalf("bid above its ceiling: %+v", acts)
	}
}

// Never late in a round (outside rescue): after EarlyWindow of the round it is silent.
func TestNoLateBids(t *testing.T) {
	o := zootest.Auction(3000) // 7 s into a 10 s round
	if acts, _ := newBot(t, "").Act(o); len(bids(acts)) != 0 {
		t.Fatalf("late bid: %+v", acts)
	}
	// right after the round opens it waits ThinkMs and asks to be woken then
	o = zootest.Auction(9800)
	acts, wake := newBot(t, "").Act(o)
	if len(bids(acts)) != 0 || wake != o.Open[0].EndsAtMs-10_000+900 {
		t.Fatalf("acts %+v wake %d, want no bid and a wake at open + 900 ms", acts, wake)
	}
}

// Later rounds: small-shelf stores, contested or not; large-shelf ones are skipped.
func TestTargetsSmallShelvesLater(t *testing.T) {
	o := zootest.Auction(8000)
	o.Stores = o.Stores[:4] // shelves 300, 400, 300, 250
	for i := int64(10); i < 26; i++ {
		o.Stores = append(o.Stores, core.Store{ID: i, Shelf: 500 + 100*int(i%2), PublicPrice: -1}) // median 500
	}
	o.Closed = nil
	for i := int64(100); i < 110; i++ { // 10 of 20 closed: past PushRounds (6) and TargetFrom (0.45)
		o.Closed = append(o.Closed, core.Round{ID: i})
	}
	b := newBot(t, "")
	o.Open[0].StoreID = 4 // shelf 250: small
	o.Open[0].HighBid, o.Open[0].Leader = 0, ""
	if m := b.ModeFor(o, o.Open[0]); m != ModeTarget {
		t.Fatalf("mode %q on a small shelf late in the auction, want target", m)
	}
	acts, _ := b.Act(o)
	if bb := bids(acts); len(bb) != 1 || bb[0].Amount != 6000 {
		t.Fatalf("target bid %+v, want 6,000", acts)
	}
	o.Open[0].StoreID = 11 // shelf 600
	if m := newBot(t, "").ModeFor(o, o.Open[0]); m != ModeNone {
		t.Fatalf("mode %q on a large shelf, want none", m)
	}
}

// No store and few rounds left: any store, up to the rescue ceiling, until 1.5 s before the end.
func TestRescue(t *testing.T) {
	o := zootest.Auction(2500) // late in the round: outside the early window
	o.Stores = o.Stores[:4]
	o.Closed = []core.Round{{ID: 1}}
	o.Open[0].HighBid = 30000
	b := newBot(t, "")
	if m := b.ModeFor(o, o.Open[0]); m != ModeRescue {
		t.Fatalf("mode %q, want rescue", m)
	}
	acts, _ := b.Act(o)
	if bb := bids(acts); len(bb) != 1 || bb[0].Amount != 33000 {
		t.Fatalf("rescue bid %+v, want 33,000", acts)
	}
	o.Mine = []core.MyStore{{ID: 1, Shelf: 300, Price: -1}}
	if m := newBot(t, "").ModeFor(o, o.Open[0]); m == ModeRescue {
		t.Fatal("rescue with a store already owned")
	}
}

// Prices: 1.7 x the cheapest listed price (18) = 31, also during the auction; sent once.
func TestPrice(t *testing.T) {
	o := zootest.Playing(true)
	b := newBot(t, "")
	acts, _ := b.Act(o)
	var n int
	for _, a := range acts {
		if a.Kind == core.SetPrice {
			n++
			if a.Price != 31 || a.Store != 2 {
				t.Fatalf("price %+v, want 31 on store 2", a)
			}
		}
	}
	if n != 1 {
		t.Fatalf("%d prices in %+v", n, acts)
	}
	o.Why = core.WhyResults
	acts, _ = b.Act(o)
	for _, a := range acts {
		if a.Kind == core.SetPrice {
			t.Fatalf("price sent twice before the next tick: %+v", acts)
		}
	}
}

// Supply: the first contract asks for 1000 ticks (no absurd probe), the refusal names the cap, then it signs
// cap-long contracts within its budget over at most two drills.
func TestFirstContractLearnsTheCap(t *testing.T) {
	b := newBot(t, "")
	o := zootest.Playing(false)
	acts, _ := b.Act(o)
	var first core.Action
	for _, a := range acts {
		if a.Kind == core.Sign {
			first = a
		}
	}
	if first.Dur != 1000 || first.Qty != 100 || first.Supplier != 1 || first.Price != 18 { // 0.25 x shelf 400
		t.Fatalf("first contract %+v, want 1000 ticks x 100 units at drill 1 for 18", first)
	}
	o = zootest.Playing(false)
	o.Why = core.WhyResults
	o.Mine[0].Price = 31
	o.Results = []core.Result{{Action: first, Code: "DURATION_LIMIT", Limit: 5}}
	acts, _ = b.Act(o)
	var cost int64
	drills := map[int64]bool{}
	for _, a := range acts {
		if a.Kind != core.Sign {
			continue
		}
		if a.Dur != 5 || a.Price < 18 {
			t.Fatalf("contract %+v, want 5 ticks", a)
		}
		cost += a.Price * int64(a.Qty) * int64(a.Dur)
		drills[a.Supplier] = true
	}
	if len(drills) == 0 || len(drills) > 2 {
		t.Fatalf("contracts on %d drills: %+v", len(drills), acts)
	}
	if cost > int64(0.7*float64(o.Balance)) {
		t.Fatalf("spent %d of %d", cost, o.Balance)
	}
	if _, ok := drills[3]; ok {
		t.Fatalf("bought from the dear drill (25 > 1.15 x 18): %+v", acts)
	}
}

// A contract still queued two ticks after signing is cancelled, and the store is supplied again.
func TestCancelsStuckContracts(t *testing.T) {
	b := newBot(t, "")
	b.cap = 5
	o := zootest.Playing(true)
	o.Tick = 3
	o.Mine[0].Price = 31
	o.Contracts = []core.Contract{{ID: 77, SupplierID: 1, StoreID: 2, Qty: 50, Price: 18, Duration: 5, StartTick: -1, EndTick: 6, Status: core.Queued}}
	acts, _ := b.Act(o)
	cancel, resign := false, false
	for _, a := range acts {
		if a.Kind == core.Cancel && a.Contract == 77 {
			cancel = true
		}
		if a.Kind == core.Sign {
			resign = true
			if a.Supplier == 1 {
				t.Fatalf("signed again at the drill it just left: %+v", a)
			}
		}
	}
	if !cancel || !resign {
		t.Fatalf("cancel %v resign %v: %+v", cancel, resign, acts)
	}
}

// The order follows the measured stock drain, and grows when the shelf ran empty.
func TestOrderFollowsSales(t *testing.T) {
	b := newBot(t, "")
	m := core.MyStore{ID: 2, Shelf: 400}
	if q := b.OrderQty(m); q != 100 {
		t.Fatalf("first order %d, want 100", q)
	}
	b.bought[2] = true
	b.sales[2] = 80
	if q := b.OrderQty(m); q != 88 {
		t.Fatalf("order %d, want 1.1 x 80 = 88", q)
	}
	b.lastQty[2], b.ranEmpty[2] = 100, true
	if q := b.OrderQty(m); q != 150 {
		t.Fatalf("order after a stockout %d, want 1.5 x 100", q)
	}
}

// A live server lists a new contract a tick later: the decoy waits SignWait ticks before it signs for that
// store again, and backs off a drill for twice as long each time a contract gets stuck there.
func TestWaitsForTheContractAndBacksOff(t *testing.T) {
	b := newBot(t, "")
	b.cap = 5
	signs := func(tick int64, cs []core.Contract) int {
		o := zootest.Playing(true)
		o.Tick = tick
		o.Mine[0].Price = 31
		o.Contracts = cs
		acts, _ := b.Act(o)
		n := 0
		for _, a := range acts {
			if a.Kind == core.Sign {
				n++
			}
		}
		return n
	}
	if signs(3, nil) == 0 {
		t.Fatal("no first buy")
	}
	if n := signs(4, nil); n != 0 {
		t.Fatalf("signed %d again before the first contract could show up", n)
	}
	if signs(5, nil) == 0 {
		t.Fatal("never signs again when the contract does not show up")
	}
	// Back-off doubles: stuck twice at drill 1.
	b2 := newBot(t, "")
	b2.cap = 8
	for i, tick := range []int64{3, 30} {
		o := zootest.Playing(true)
		o.Tick = tick
		o.Mine[0].Price = 31
		o.Contracts = []core.Contract{{ID: int64(90 + i), SupplierID: 1, StoreID: 2, Qty: 50, Price: 18, Duration: 8,
			StartTick: -1, EndTick: tick + 6, Status: core.Queued}}
		b2.Act(o)
		if want := tick + int64(4<<i); b2.busy[1] != want {
			t.Fatalf("stuck #%d: busy until %d, want %d", i+1, b2.busy[1], want)
		}
	}
}

// When every cheap drill is full or busy it buys from a dearer one that still leaves FallbackMargin, never
// from one that would not (18 x 1.7 / 1.25 = 24.5: drill 4 at 24 yes, drill 3 at 25 no).
func TestFallbackDrill(t *testing.T) {
	b := newBot(t, "")
	b.cap = 8
	b.busy[1], b.busy[2] = 100, 100
	o := zootest.Playing(true)
	o.Tick = 3
	o.Mine[0].Price = 31
	o.Suppliers = append(o.Suppliers, core.Supplier{ID: 4, Name: "fallback", Price: 24, Capacity: 300, Queued: -1})
	acts, _ := b.Act(o)
	n := 0
	for _, a := range acts {
		if a.Kind == core.Sign {
			n++
			if a.Supplier != 4 {
				t.Fatalf("signed at drill %d: %+v", a.Supplier, a)
			}
		}
	}
	if n == 0 {
		t.Fatalf("no fallback buy: %+v", acts)
	}
}
