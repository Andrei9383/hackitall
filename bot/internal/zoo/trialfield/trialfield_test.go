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
		"trial-andrei", "trial-moto2", "trial-moto1",
		"trial-regular-s2", "trial-regular-s1", "trial-andrei-s2", "trial-moto2-s2", "trial-wildcard1",
		"trial-regular-r", "trial-ph-bench-r", "trial-ph-sniper-r", "trial-ph-ladder-r", "trial-teamd-r", "trial-teame-r"} {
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

// regular opens at ceil(3R)+1 (card #136: all five exports; zootest drills 18, 20, 25 -> R 63 -> 190).
func TestRegularTick0Price(t *testing.T) {
	s := newT(t, "trial-regular", "")
	o := zootest.Playing(true)
	o.Set.MaxContractDur = 50
	acts := playing(t, s, o)
	ps := find(acts, core.SetPrice)
	if len(ps) != 1 || ps[0].Price != 190 {
		t.Fatalf("regular tick-0 prices %+v, want 190", ps)
	}
	// t26's drills (20, 20, 23, 23, 23, 24, 25: R 67.71): 205 as measured (3 x ceil(R) gave 204)
	o = zootest.Playing(true)
	o.Set.MaxContractDur = 50
	o.Suppliers = nil
	for i, p := range []int64{20, 20, 23, 23, 23, 24, 25} {
		o.Suppliers = append(o.Suppliers, core.Supplier{ID: int64(i + 1), Price: p, Capacity: 900, Queued: -1})
	}
	s = newT(t, "trial-regular-s2", "")
	if ps := find(playing(t, s, o), core.SetPrice); len(ps) != 1 || ps[0].Price != 205 {
		t.Fatalf("regular-s2 tick-0 prices on t26 %+v, want 205", ps)
	}
}

// Card #143, scrim S2 Moto 2: no early bid, one shot at the visible high + 800 ~40-90 ms (+ RTT/2) before the end.
func TestMoto2S2HighPlus800Late(t *testing.T) {
	s := newT(t, "trial-moto2-s2", "")
	a, lead := untilBid(t, s, func() *core.Obs {
		o := zootest.Auction(8000)
		o.Open[0].HighBid = 40_000
		return o
	})
	if a.Amount != 40_800 || lead > 200 {
		t.Fatalf("moto2-s2 bid %+v %d ms before the end, want 40,800 within ~40-120 ms", a, lead)
	}
}

// Card #143, scrim S2 Andrei 2: one sealed bid of 0.76-0.80 x cash 330-920 ms before the end on a 2-zone store.
func TestAndreiS2SealedBid(t *testing.T) {
	s := newT(t, "trial-andrei-s2", "")
	a, lead := untilBid(t, s, func() *core.Obs { return zootest.Auction(8000) })
	if a.Amount < 76_000 || a.Amount > 80_000 || lead < 330 || lead > 1100 {
		t.Fatalf("andrei-s2 bid %+v %d ms before the end", a, lead)
	}
}

// Card #143, scrim S2 Team A: no bid before 60 % of the sale; then one bid 200-260 ms (+ RTT/2) before the end.
func TestRegularS2LateSingleBid(t *testing.T) {
	s := newT(t, "trial-regular-s2", "")
	if a, _ := untilBid(t, s, func() *core.Obs { return zootest.Auction(8000) }); a.Amount != 0 {
		t.Fatalf("regular-s2 bid %+v at 5 %% of the sale", a)
	}
	s = newT(t, "trial-regular-s2", `{"StartProgress": 0.2}`) // 1 of 4 rounds closed below
	a, lead := untilBid(t, s, func() *core.Obs {
		o := zootest.Auction(8000)
		o.Stores = o.Stores[:4]
		return o
	})
	if a.Amount < 50_000 || a.Amount > 70_000 || lead < 200 || lead > 400 {
		t.Fatalf("regular-s2 late bid %+v %d ms before the end", a, lead)
	}
}

// Card #143, scrim S2 Wildcard 1: an outbid is answered at once with +3..+9.
func TestWildcard1AnswersPlus3to9(t *testing.T) {
	s := newT(t, "trial-wildcard1", "")
	o := zootest.Auction(8000)
	o.Open[0].HighBid, o.Open[0].Leader = 20_000, "me"
	s.Act(o)
	o = zootest.Auction(7000)
	o.Open[0].HighBid, o.Open[0].Leader = 25_000, "rival"
	var got core.Action
	for i := 0; i < 20 && got.Amount == 0; i++ {
		acts, wake := s.Act(o)
		for _, a := range acts {
			if a.Kind == core.Bid {
				got = a
			}
		}
		if wake > o.NowMs {
			o.NowMs = wake
		} else {
			o.NowMs += 50
		}
	}
	if got.Amount < 25_003 || got.Amount > 25_009 {
		t.Fatalf("wildcard1 answer %+v, want 25,003-25,009", got)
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
