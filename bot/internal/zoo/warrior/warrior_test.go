package warrior

import (
	"testing"

	"hackitall/bot/internal/core"
	"hackitall/bot/internal/zoo/zootest"
)

func newBot(t *testing.T) core.Strategy {
	t.Helper()
	s, err := core.New("warrior", []byte(`{"base":""}`), 1)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := core.New("warrior", []byte(`{"nope":1}`), 1); err == nil {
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

// At tick 0 it prices and stocks its store (the brain's supply).
func TestPlays(t *testing.T) {
	o := zootest.Playing(true)
	acts, _ := newBot(t).Act(o)
	zootest.RequirePlay(t, o, acts)
}

// tick: store 2 holds price and rating after the shopping of tick, with stock left and a contract that
// makes its unit cost 20 × 5/4 = 25.
func tick(n int64, price int64, rating float64) *core.Obs {
	o := zootest.Playing(true)
	o.Tick = n
	o.Mine[0].Price, o.Mine[0].Rating, o.Mine[0].Stock = price, rating, 50
	o.Contracts = []core.Contract{{ID: 1, SupplierID: 1, StoreID: 2, Qty: 100, Price: 20, Duration: 5, StartTick: 0, EndTick: 5, Status: core.Active}}
	return o
}

func price(acts []core.Action) int64 {
	for _, a := range acts {
		if a.Kind == core.SetPrice && a.Store == 2 {
			return a.Price
		}
	}
	return -1
}

// At price 30 the rating rose by the full-fulfillment term (0.004) plus 0.05 × (40 − 30)/40: the zone
// average is 40, so the warrior asks 40 × 0.88 = 35.
func TestUndercutsInferredAverage(t *testing.T) {
	s := newBot(t)
	s.Act(tick(1, 30, 3))
	acts, _ := s.Act(tick(2, 30, 3+0.004+0.05*10/40))
	if p := price(acts); p != 35 {
		t.Fatalf("price %d, want 35: %+v", p, acts)
	}
	if rep := s.(core.Reporter).Report(); rep["readings"] != 1 || rep["nbr:rival"] != 1 {
		t.Fatalf("report %+v", rep)
	}
}

// A zone average of 25 would mean 22: below unit cost × 1.02 = 25.5, so it asks 26.
func TestNeverBelowCost(t *testing.T) {
	s := newBot(t)
	s.Act(tick(1, 30, 3))
	acts, _ := s.Act(tick(2, 30, 3+0.004+0.05*(25-30)/25.0))
	if p := price(acts); p != 26 {
		t.Fatalf("price %d, want 26: %+v", p, acts)
	}
}

// No reading when the store ran out (the fulfillment term is unknown): the monopoly-price fallback stays.
func TestNoReadingOnStockout(t *testing.T) {
	s := newBot(t)
	s.Act(tick(1, 30, 3))
	o := tick(2, 30, 2.98)
	o.Mine[0].Stock = 0
	s.Act(o)
	if rep := s.(core.Reporter).Report(); rep["readings"] != 0 {
		t.Fatalf("reading from a stockout: %+v", rep)
	}
}
