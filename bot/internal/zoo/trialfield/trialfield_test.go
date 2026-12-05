package trialfield

import (
	"testing"

	"hackitall/bot/internal/core"
	"hackitall/bot/internal/zoo/zootest"
)

func newT(t *testing.T, name, params string) core.Strategy {
	t.Helper()
	s, err := core.New(name, []byte(params), 1)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := core.New(name, []byte(`{"nope":1}`), 1); err == nil {
		t.Fatalf("%s: unknown param accepted", name)
	}
	return s
}

// untilBid calls the bot at the times it asks for (from 8 s before the deadline) until it bids or the round
// ends; it returns the bid and how long before the deadline it came.
func untilBid(t *testing.T, s core.Strategy, mk func() *core.Obs) (core.Action, int64) {
	t.Helper()
	o := mk()
	end := o.Open[0].EndsAtMs
	o.NowMs = end - 8000
	for i := 0; i < 40; i++ {
		acts, wake := s.Act(o)
		for _, a := range acts {
			if a.Kind == core.Bid {
				zootest.RequireBid(t, o, acts)
				return a, end - o.NowMs
			}
		}
		if wake <= o.NowMs || wake >= end {
			return core.Action{}, 0
		}
		o = mk()
		o.NowMs = wake
	}
	return core.Action{}, 0
}

func TestEveryFamilyRegistered(t *testing.T) {
	for _, n := range []string{"trial-ph-bench", "trial-ph-sniper", "trial-ph-ladder", "trial-ph-ladder43", "trial-ph-mid",
		"trial-ph-weak", "trial-diana", "trial-regular", "trial-apex", "trial-teamd", "trial-teame",
		"trial-andrei", "trial-moto2", "trial-moto1"} {
		newT(t, n, "")
	}
}

// The ph0en1x benchmark's one big bid: 0.8 x (100,000 - 12,000) = 70,400 on the top-pop store, ~186-268 ms
// (+ half its RTT) before the end.
func TestBenchBids70400OnTopStore(t *testing.T) {
	s := newT(t, "trial-ph-bench", "")
	a, lead := untilBid(t, s, func() *core.Obs { return zootest.Auction(8000) })
	if a.Amount != 70_400 {
		t.Fatalf("bench bid %+v, want 70,400", a)
	}
	if lead < 150 || lead > 400 {
		t.Fatalf("bench bid %d ms before the end, want ~186-298", lead)
	}
}

// Not the top store (store 3, one zone, while store 2 is still to come): the benchmark waits.
func TestBenchSkipsLesserStore(t *testing.T) {
	s := newT(t, "trial-ph-bench", "")
	a, _ := untilBid(t, s, func() *core.Obs {
		o := zootest.Auction(8000)
		o.Open[0].ID, o.Open[0].StoreID = 3, 3
		return o
	})
	if a.Amount != 0 {
		t.Fatalf("bench bid %+v on a lesser store", a)
	}
}

// Diana's second store: everything above the 12,000 she keeps.
func TestDianaSecondStoreKeeps12000(t *testing.T) {
	s := newT(t, "trial-diana", "")
	a, _ := untilBid(t, s, func() *core.Obs {
		o := zootest.Auction(8000)
		o.Balance = 55_000
		o.Stores[0].Owner = "me"
		o.Closed[0].Winner = "me"
		o.Mine = []core.MyStore{{ID: 1, Shelf: 300, Rating: 3, Price: -1}}
		return o
	})
	if a.Amount != 43_000 {
		t.Fatalf("diana second bid %+v, want 55,000 - 12,000 = 43,000", a)
	}
}

func playing(t *testing.T, s core.Strategy, o *core.Obs) []core.Action {
	t.Helper()
	acts, _ := s.Act(o)
	return acts
}

func find(acts []core.Action, k core.Kind) []core.Action {
	var out []core.Action
	for _, a := range acts {
		if a.Kind == k {
			out = append(out, a)
		}
	}
	return out
}

// regular opens at 9 x the rounded average list price (zootest drills: 18, 20, 25 -> 21 -> 189).
func TestRegularTick0Price(t *testing.T) {
	s := newT(t, "trial-regular", "")
	o := zootest.Playing(true)
	o.Set.MaxContractDur = 50
	acts := playing(t, s, o)
	ps := find(acts, core.SetPrice)
	if len(ps) != 1 || ps[0].Price != 189 {
		t.Fatalf("regular tick-0 prices %+v, want 189", ps)
	}
}

// The 30-tick ladder: qty 6, 30 ticks, list + 3.
func TestLadderContracts(t *testing.T) {
	s := newT(t, "trial-ph-ladder", "")
	o := zootest.Playing(true)
	o.Set.MaxContractDur = 50
	o.Balance = 20_000
	signs := find(playing(t, s, o), core.Sign)
	if len(signs) == 0 {
		t.Fatal("ladder signed nothing at tick 0")
	}
	for _, a := range signs {
		price := int64(0)
		for _, d := range o.Suppliers {
			if d.ID == a.Supplier {
				price = d.Price
			}
		}
		if a.Qty != 6 || a.Dur != 30 || a.Price != price+3 {
			t.Fatalf("ladder contract %+v, want qty 6, 30 ticks, list %d + 3", a, price)
		}
	}
	if len(signs) > 3 {
		t.Fatalf("ladder signed %d contracts in a tick, max 3", len(signs))
	}
}

// apex prices at cheapest + 2 and tries a full-shelf 5-tick contract on the 3rd-cheapest drill.
func TestApexPlay(t *testing.T) {
	s := newT(t, "trial-apex", "")
	o := zootest.Playing(true)
	acts := playing(t, s, o)
	ps := find(acts, core.SetPrice)
	if len(ps) != 1 || ps[0].Price != 20 {
		t.Fatalf("apex price %+v, want 18 + 2", ps)
	}
	sg := find(acts, core.Sign)
	if len(sg) != 1 || sg[0].Supplier != 3 || sg[0].Qty != 400 || sg[0].Dur != 5 {
		t.Fatalf("apex contract %+v, want 400 x 5 ticks on drill 3", sg)
	}
}

// teamd: nothing at tick 0, a 1,000,000 shield while the store is empty.
func TestTeamDShield(t *testing.T) {
	s := newT(t, "trial-teamd", "")
	o := zootest.Playing(true)
	o.Set.MaxContractDur = 50
	if acts := playing(t, s, o); len(acts) != 0 {
		t.Fatalf("teamd acted at tick 0: %+v", acts)
	}
	o = zootest.Playing(true)
	o.Set.MaxContractDur = 50
	o.Tick = 1
	acts := playing(t, s, o)
	ps := find(acts, core.SetPrice)
	if len(ps) != 1 || ps[0].Price != 1_000_000 {
		t.Fatalf("teamd empty-store price %+v, want 1,000,000", ps)
	}
	if len(find(acts, core.Sign)) == 0 {
		t.Fatal("teamd signed nothing at tick 1")
	}
}

// teame bids 2 on a round nobody has bid on.
func TestTeamETokenBid(t *testing.T) {
	s := newT(t, "trial-teame", "")
	a, _ := untilBid(t, s, func() *core.Obs {
		o := zootest.Auction(8000)
		o.Open[0].HighBid, o.Open[0].Leader = 0, ""
		o.Open[0].ID, o.Open[0].StoreID = 4, 4
		o.Stores = o.Stores[:4] // the last round: nothing better to come
		return o
	})
	if a.Amount != 2 {
		t.Fatalf("teame bid %+v on an uncontested round, want 2", a)
	}
}

// Diana cancels a contract on its last tick but one (EndTick-1) nearly always.
func TestDianaCancelsAtEndTickMinus1(t *testing.T) {
	s := newT(t, "trial-diana", `{"CancelLast":1}`)
	o := zootest.Playing(true)
	o.Set.MaxContractDur = 50
	o.Tick = 20
	o.Mine[0].Price, o.Mine[0].Stock = 40, 100
	o.Contracts = []core.Contract{{ID: 9, SupplierID: 1, StoreID: 2, Qty: 30, Price: 18, Duration: 8, StartTick: 14, EndTick: 21, Status: core.Active}}
	acts := playing(t, s, o)
	if c := find(acts, core.Cancel); len(c) != 1 || c[0].Contract != 9 {
		t.Fatalf("diana cancels %+v, want contract 9", c)
	}
}

// Andrei opens at round open on a 2-zone store: max(50, high x 1.4).
func TestAndreiOpensLadder(t *testing.T) {
	s := newT(t, "trial-andrei", "")
	a, lead := untilBid(t, s, func() *core.Obs { return zootest.Auction(8000) })
	if a.Amount != 140 || lead < 7000 {
		t.Fatalf("andrei open %+v %d ms before the end, want 140 right away", a, lead)
	}
}
