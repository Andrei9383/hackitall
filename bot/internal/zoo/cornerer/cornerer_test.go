package cornerer

import (
	"testing"

	"hackitall/bot/internal/core"
	"hackitall/bot/internal/zoo/zootest"
)

func newBot(t *testing.T) core.Strategy {
	t.Helper()
	s, err := core.New("cornerer", nil, 1)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := core.New("cornerer", []byte(`{"nope":1}`), 1); err == nil {
		t.Fatal("unknown param accepted")
	}
	return s
}

func TestBids(t *testing.T) {
	s := newBot(t)
	o := zootest.Auction(1000)
	acts, _ := s.Act(o)
	zootest.RequireBid(t, o, acts)
}

// At tick 0 it buys the whole free capacity of the cheapest drill (500 units) at listed + 2..4, as long a
// contract as 70,000 allows, and nothing it cannot pay.
func TestCorners(t *testing.T) {
	s := newBot(t)
	o := zootest.Playing(true)
	acts, _ := s.Act(o)
	units, cost := 0, int64(0)
	for _, a := range acts {
		if a.Kind != core.Sign || a.Tag != "corner" {
			continue
		}
		if a.Supplier == 1 {
			units += a.Qty
		}
		if a.Price < 20 && a.Supplier == 1 || a.Price > 22 && a.Supplier == 1 || a.Dur < 2 || a.Dur > 5 {
			t.Fatalf("bad corner %+v", a)
		}
		cost += a.Price * int64(a.Qty) * int64(a.Dur)
	}
	if units != 500 {
		t.Fatalf("cornered %d units of the cheapest drill, want 500: %+v", units, acts)
	}
	if cost > o.Balance {
		t.Fatalf("cost %d > balance %d", cost, o.Balance)
	}
	zootest.RequireProbe(t, newBot(t))
}

// priceMult 2 doubles every price the brain sets, against the same bot without it (same seed, same state);
// drills 0 corners nothing. The rumoured "buy everything, sell at double" rival of card #93.
func TestPriceMult(t *testing.T) {
	prices := func(raw string) (map[int64]int64, int) {
		s, err := core.New("cornerer", []byte(raw), 7)
		if err != nil {
			t.Fatal(err)
		}
		o := zootest.Playing(true)
		for i := range o.Mine { // the brain must not see its own scaled price back
			o.Mine[i].Price = 60
		}
		acts, _ := s.Act(o)
		ps, corner := map[int64]int64{}, 0
		for _, a := range acts {
			if a.Kind == core.SetPrice {
				ps[a.Store] = a.Price
			}
			if a.Kind == core.Sign && a.Tag == "corner" {
				corner++
			}
		}
		return ps, corner
	}
	base, _ := prices(`{"drills":0,"premium":3}`)
	x2, corner := prices(`{"drills":0,"premium":3,"priceMult":2}`)
	if len(base) == 0 {
		t.Fatal("brain set no price")
	}
	if corner != 0 {
		t.Fatalf("drills 0 cornered %d contracts", corner)
	}
	for id, p := range base {
		if x2[id] != 2*p {
			t.Fatalf("store %d: price %d with priceMult 2, want 2 x %d", id, x2[id], p)
		}
	}
}

func mk(t *testing.T, raw string) core.Strategy {
	t.Helper()
	s, err := core.New("cornerer", []byte(raw), 7)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

// rush: a round that ends in 9 s gets a bid now (the brain would wait for the deadline), at most rush x the
// starting cash; without rush, no bid that early.
func TestRushBidsAtOpen(t *testing.T) {
	o := zootest.Auction(9000)
	acts, _ := mk(t, `{"rush":0.45}`).Act(o)
	a := zootest.RequireBid(t, o, acts)
	if a.Amount > 45_000 || a.Amount <= 100 {
		t.Fatalf("rush bid %d, want (100, 45000]", a.Amount)
	}
	for _, x := range mustAct(t, `{}`, zootest.Auction(9000)) {
		if x.Kind == core.Bid {
			t.Fatalf("brain bid 9 s before the deadline: %+v", x)
		}
	}
	if _, err := core.New("cornerer", []byte(`{"priceMode":"x"}`), 1); err == nil {
		t.Fatal("bad priceMode accepted")
	}
}

func mustAct(t *testing.T, raw string, o *core.Obs) []core.Action {
	t.Helper()
	acts, _ := mk(t, raw).Act(o)
	return acts
}

func corners(acts []core.Action) int {
	n := 0
	for _, a := range acts {
		if a.Kind == core.Sign && a.Tag == "corner" {
			n++
		}
	}
	return n
}

// cornerUntil 1: the corner happens at tick 0 and never after.
func TestCornerUntil(t *testing.T) {
	if corners(mustAct(t, `{"cornerUntil":1}`, zootest.Playing(true))) == 0 {
		t.Fatal("no corner at tick 0")
	}
	o := zootest.Playing(true)
	o.Tick = 3
	if n := corners(mustAct(t, `{"cornerUntil":1}`, o)); n != 0 {
		t.Fatalf("%d corner contracts at tick 3", n)
	}
	if corners(mustAct(t, `{}`, o)) == 0 {
		t.Fatal("default cornerer did not corner at tick 3")
	}
}

func setPrices(acts []core.Action) map[int64]int64 {
	ps := map[int64]int64{}
	for _, a := range acts {
		if a.Kind == core.SetPrice {
			ps[a.Store] = a.Price
		}
	}
	return ps
}

// priceMode cost: price = 2 x the unit cost of the store's live contracts (offer 20, 5 ticks: 20 x 5/4 = 25 -> 50).
func TestCostPrice(t *testing.T) {
	o := zootest.Playing(true)
	o.Tick = 3
	o.Contracts = append(o.Contracts, core.Contract{ID: 9, SupplierID: 1, StoreID: 2, Qty: 10, Price: 20, Duration: 5,
		StartTick: 1, EndTick: 6, Status: core.Active})
	ps := setPrices(mustAct(t, `{"drills":0,"priceMode":"cost","priceMult":2}`, o))
	if ps[2] != 50 {
		t.Fatalf("cost-mode price %d, want 50 (%v)", ps[2], ps)
	}
}

// priceFrom: the brain's own price before that tick, double from it.
func TestPriceFrom(t *testing.T) {
	at := func(raw string, tick int64) int64 {
		o := zootest.Playing(true)
		o.Tick = tick
		o.Mine[0].Price = 40
		return setPrices(mustAct(t, raw, o))[2]
	}
	base0, base30 := at(`{"drills":0}`, 0), at(`{"drills":0}`, 30)
	if base0 == 0 || base30 == 0 {
		t.Skip("brain set no price on these states")
	}
	if p := at(`{"drills":0,"priceMult":2,"priceFrom":20}`, 0); p != base0 {
		t.Fatalf("tick 0: %d, want the brain's %d", p, base0)
	}
	if p := at(`{"drills":0,"priceMult":2,"priceFrom":20}`, 30); p == base30 {
		t.Fatalf("tick 30: %d, not multiplied (brain %d)", p, base30)
	}
}
