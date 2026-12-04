package unpriced

import (
	"testing"

	"hackitall/bot/internal/core"
	"hackitall/bot/internal/zoo/zootest"
)

func newBot(t *testing.T) core.Strategy {
	t.Helper()
	s, err := core.New("unpriced", nil, 1)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := core.New("unpriced", []byte(`{"nope":1}`), 1); err == nil {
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

// The first store it owns never gets a price; the second one does; both get stock.
func TestLeavesOneStoreUnpriced(t *testing.T) {
	s := newBot(t)
	o := zootest.Playing(true)
	o.Stores[3].Owner = "me"
	o.Mine = append(o.Mine, core.MyStore{ID: 4, Shelf: 250, Rating: 3, Price: -1})
	acts, _ := s.Act(o)
	signed := map[int64]bool{}
	priced := map[int64]bool{}
	for _, a := range acts {
		switch a.Kind {
		case core.SetPrice:
			priced[a.Store] = true
		case core.Sign:
			signed[a.Store] = true
		}
	}
	if priced[2] || !priced[4] {
		t.Fatalf("want store 2 unpriced and store 4 priced: %+v", acts)
	}
	if !signed[2] || !signed[4] {
		t.Fatalf("want contracts for both stores: %+v", acts)
	}
}
