package pulse

import (
	"testing"

	"hackitall/bot/internal/core"
	_ "hackitall/bot/internal/zoo/vanilla-opus-v2"
	"hackitall/bot/internal/zoo/zootest"
)

func newBot(t *testing.T) core.Strategy {
	t.Helper()
	s, err := core.New("pulse", nil, 1)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := core.New("pulse", []byte(`{"nope":1}`), 1); err == nil {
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

// playing: we own stores 2 (first, the dumping store) and 4, the last completed tick is tick.
func playing(tick int64, balance int64) *core.Obs {
	o := zootest.Playing(true)
	o.Tick, o.Balance = tick, balance
	o.Stores[3].Owner = "me"
	o.Mine = append(o.Mine, core.MyStore{ID: 4, Shelf: 250, Rating: 3, Price: -1})
	return o
}

func prices(acts []core.Action) map[int64]int64 {
	p := map[int64]int64{}
	for _, a := range acts {
		if a.Kind == core.SetPrice {
			p[a.Store] = a.Price
		}
	}
	return p
}

// Before the pulse both stores are the brain's; from selling tick 5 the first store sells at 1 with its own
// contracts (tag pulse) and its neighbours are marked; after selling tick 29 it is the brain's again.
func TestPulse(t *testing.T) {
	s := newBot(t)
	acts, _ := s.Act(playing(2, 70_000))
	if p := prices(acts); p[2] == 1 || p[4] == 1 {
		t.Fatalf("dumping before the pulse: %+v", acts)
	}
	acts, _ = s.Act(playing(4, 70_000)) // the price set now applies to selling tick 5
	p := prices(acts)
	if p[2] != 1 || p[4] == 1 {
		t.Fatalf("want store 2 at 1 and store 4 at the brain's price: %+v", acts)
	}
	pulse := 0
	for _, a := range acts {
		if a.Kind == core.Sign && a.Tag == tag {
			pulse++
			if a.Store != 2 || a.Dur < 2 || a.Dur > 5 {
				t.Fatalf("bad pulse contract %+v", a)
			}
		}
	}
	if pulse == 0 {
		t.Fatalf("no pulse contract: %+v", acts)
	}
	rep := s.(core.Reporter).Report()
	if rep["nbr:rival"] != 1 {
		t.Fatalf("neighbours not marked: %+v", rep)
	}
	acts, _ = s.Act(playing(29, 70_000))
	if p := prices(acts); p[2] == 1 {
		t.Fatalf("still dumping after the pulse: %+v", acts)
	}
}

// No dumping when the cash is at or below keep (10 % of the starting cash).
func TestKeep(t *testing.T) {
	s := newBot(t)
	acts, _ := s.Act(playing(4, 9_000))
	if p := prices(acts); p[2] == 1 {
		t.Fatalf("dumping with 9,000 left: %+v", acts)
	}
	for _, a := range acts {
		if a.Tag == tag {
			t.Fatalf("pulse contract with 9,000 left: %+v", a)
		}
	}
}

func TestWindow(t *testing.T) {
	b := &bot{p: Params{Start: 5, On: 3, Period: 10}}
	want := map[int64]bool{4: false, 5: true, 7: true, 8: false, 14: false, 15: true, 17: true, 18: false}
	for k, w := range want {
		if got, _ := b.window(k); got != w {
			t.Fatalf("window(%d) = %v, want %v", k, got, w)
		}
	}
	b.p.Period = 0
	if got, end := b.window(7); !got || end != 8 {
		t.Fatalf("single pulse: %v %d", got, end)
	}
	if got, _ := b.window(15); got {
		t.Fatal("single pulse repeated")
	}
}
