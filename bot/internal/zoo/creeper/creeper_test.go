package creeper

import (
	"testing"

	"hackitall/bot/internal/core"
	"hackitall/bot/internal/zoo/kit"
	"hackitall/bot/internal/zoo/zootest"
)

func newBot(t *testing.T) core.Strategy {
	t.Helper()
	s, err := core.New("creeper", nil, 1)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := core.New("creeper", []byte(`{"nope":1}`), 1); err == nil {
		t.Fatal("unknown param accepted")
	}
	return s
}

func TestBids(t *testing.T) {
	o := zootest.Auction(9000)
	acts, _ := newBot(t).Act(o)
	zootest.RequireBid(t, o, acts)
}

func TestPlays(t *testing.T) {
	o := zootest.Playing(true)
	acts, _ := newBot(t).Act(o)
	zootest.RequirePlay(t, o, acts)
	zootest.RequireProbe(t, newBot(t))
}

// Under a rival, a rating that does not climb makes it cut its price; at the cap it holds (creeper) or
// raises (capholder); alone in its zones it prices at (R + c) / 2.
func TestController(t *testing.T) {
	hold := Defaults()
	hold.CapAt, hold.Raise = 4.9, 0.02 // what capholder sets
	Register("creeper-raise", hold)
	run := func(name string, ratings []float64, rival bool) []int64 {
		s, _ := core.New(name, []byte(`{"minShare":0}`), 1)
		var out []int64
		for i, r := range ratings {
			o := zootest.Playing(true)
			if !rival {
				o.Stores[0].Owner, o.Stores[2].Owner = "", ""
			}
			o.Tick = int64(i + 1)
			o.Mine[0].Rating, o.Mine[0].Stock, o.Mine[0].Price = r, 50, 30
			s.Act(o)
			out = append(out, s.(*Bot).sell(o, 2))
		}
		return out
	}
	flat := run("creeper", []float64{3, 3, 3, 3}, true)
	if !(flat[3] < flat[0]) {
		t.Fatalf("flat rating under a rival should cut the price: %v", flat)
	}
	capped := run("creeper", []float64{5, 5, 5, 5}, true)
	if capped[3] != capped[1] {
		t.Fatalf("creeper at the cap should hold: %v", capped)
	}
	raised := run("creeper-raise", []float64{5, 5, 5, 5}, true)
	if !(raised[3] > raised[1]) {
		t.Fatalf("raising variant at the cap should raise: %v", raised)
	}
	alone := run("creeper", []float64{3, 3, 3}, false)
	o := zootest.Playing(true)
	if want := kit.PStar(o, kit.UnitCost(o, 2)); alone[2] != want {
		t.Fatalf("alone: price %v, want (R+c)/2 = %d", alone, want)
	}
}
