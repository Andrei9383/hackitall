package cartel

import (
	"testing"

	"hackitall/bot/internal/core"
	"hackitall/bot/internal/zoo/zootest"
)

func newBot(t *testing.T, raw string) *bot {
	t.Helper()
	s, err := core.New("drill-cartel", []byte(raw), 1)
	if err != nil {
		t.Fatal(err)
	}
	return s.(*bot)
}

// zootest.Playing: tick 0, we own store 2 (shelf 400), 70k cash, cap 5 ticks (T = 50); drills 18 / 20 / 25.
func playing() *core.Obs {
	o := zootest.Playing(true)
	o.Set.PlayingTicks = 50
	return o
}

func signs(acts []core.Action) []core.Action {
	var out []core.Action
	for _, a := range acts {
		if a.Kind == core.Sign {
			out = append(out, a)
		}
	}
	return out
}

// Tranches: 10..25 units, duration = the cap, offered at listed x 1.15..1.35 on the cheapest drill
// (18: 21..24; band 10 % keeps it to the cheapest one while it has room).
func TestTranches(t *testing.T) {
	b := newBot(t, `{"shelfShare":0.5,"premLo":0.15,"premHi":0.35,"durFrac":1}`)
	o := playing()
	acts := b.Plan(o)
	ss := signs(acts)
	if len(ss) < 2 {
		t.Fatalf("want several tranches, got %+v", acts)
	}
	total := 0
	for _, a := range ss {
		if a.Qty < 10 || a.Qty > 25 {
			t.Fatalf("tranche of %d units", a.Qty)
		}
		if a.Dur != 5 {
			t.Fatalf("duration %d, want the cap 5", a.Dur)
		}
		if a.Supplier != 1 || a.Price < 21 || a.Price > 24 {
			t.Fatalf("tranche on drill %d at %d, want drill 1 at 21..24", a.Supplier, a.Price)
		}
		total += a.Qty
	}
	// the target: at least half the shelf (200) and the expected sales at the profit-maximizing price
	if total < 190 || total > 400 {
		t.Fatalf("locked %d units per tick, want about the target (>= 200, <= shelf 400)", total)
	}
	zootest.RequirePlay(t, o, append(acts, core.Action{Kind: core.SetPrice, Store: 2, Price: 40}))
}

// Renewal: an ACTIVE tranche at endTick-1 is cancelled and signed again (same drill, store, units) in one call.
func TestRenewal(t *testing.T) {
	b := newBot(t, `{"shelfShare":0,"durFrac":1}`)
	o := playing()
	o.Tick = 9
	o.Contracts = []core.Contract{{ID: 7, SupplierID: 1, StoreID: 2, Qty: 20, Price: 22, Duration: 5, StartTick: 6,
		EndTick: 10, Status: core.Active, Tag: "ct1"}}
	o.Suppliers[0].Used = 20
	acts := b.Plan(o)
	if len(acts) < 2 || acts[0].Kind != core.Cancel || acts[0].Contract != 7 {
		t.Fatalf("want the cancel of contract 7 first, got %+v", acts)
	}
	s := acts[1]
	if s.Kind != core.Sign || s.Supplier != 1 || s.Store != 2 || s.Qty != 20 || s.Dur != 5 {
		t.Fatalf("want the same tranche signed again, got %+v", s)
	}
	// not again in a later call of the same tick
	for _, a := range b.Plan(o) {
		if a.Kind == core.Cancel {
			t.Fatalf("cancelled twice: %+v", a)
		}
	}
}

// The game's last ticks: no renewal with MinRenew (5) or fewer ticks left.
func TestNoRenewalAtTheEnd(t *testing.T) {
	b := newBot(t, `{"shelfShare":0,"overbuy":0.01,"durFrac":1}`)
	o := playing()
	o.Tick = 46
	o.Contracts = []core.Contract{{ID: 7, SupplierID: 1, StoreID: 2, Qty: 20, Price: 22, Duration: 5, StartTick: 43,
		EndTick: 47, Status: core.Active, Tag: "ct1"}}
	for _, a := range b.Plan(o) {
		if a.Kind == core.Cancel {
			t.Fatalf("renewal 4 ticks before the end: %+v", a)
		}
	}
}

// Write limit: never more than MaxWrites actions in one call.
func TestMaxWrites(t *testing.T) {
	b := newBot(t, `{"shelfShare":1,"trancheMin":1,"trancheMax":1,"maxWrites":7}`)
	o := playing()
	o.Balance = 10_000_000
	if n := len(b.Plan(o)); n != 7 {
		t.Fatalf("%d actions, want 7 (MaxWrites)", n)
	}
}

// Auction: at most StoreShare (30 k) per store, and the whole auction within AuctionShare (45 k).
func TestAuctionBudget(t *testing.T) {
	b := newBot(t, "")
	o := zootest.Auction(1000)
	if c := b.Cap(o, 2, false); c != 30_000 {
		t.Fatalf("cap %d for the best store, want 30,000", c)
	}
	o.Closed = append(o.Closed, core.Round{ID: 9, StoreID: 3, Winner: "me", PricePaid: 25_000})
	if c := b.Cap(o, 2, false); c != 20_000 {
		t.Fatalf("cap %d after spending 25k, want 20,000 (45k budget)", c)
	}
	acts, _ := b.Act(o)
	a := zootest.RequireBid(t, o, acts)
	if a.Amount != 20_000 {
		t.Fatalf("bid %d, want 20,000", a.Amount)
	}
}
