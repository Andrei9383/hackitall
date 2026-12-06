package vortex

import (
	"math"
	"testing"

	"hackitall/bot/internal/core"
)

// c175Obs: 8 stores, 4 teams (us + 3 rivals), 2 slots each. Stores 1-2 are sold (r1 owns both), store 3 closed
// unsold, stores 4-8 still to come. r2 has 1 store worth of slots used, r3 is broke.
func c175Obs() *core.Obs {
	o := &core.Obs{Phase: core.Auction, Me: "us", Set: core.Settings{MaxStores: 2, MinBid: 1, StartingBalance: 100000}}
	for i := int64(1); i <= 8; i++ {
		o.Stores = append(o.Stores, core.Store{ID: i, Zones: []int64{1 + (i-1)%2}, ZonesKnown: true})
	}
	o.Stores[0].Owner, o.Stores[1].Owner = "r1", "r1"
	o.Closed = []core.Round{{ID: 1, StoreID: 1, Winner: "r1"}, {ID: 2, StoreID: 2, Winner: "r1"}, {ID: 3, StoreID: 3}}
	o.Teams = []core.Team{{Name: "us", Balance: 100000}, {Name: "r1", Stores: 2, Balance: 10000},
		{Name: "r2", Stores: 1, Balance: 50000}, {Name: "r3", Stores: 0, Balance: 0}}
	return o
}

func TestC175LiveOwnProb(t *testing.T) {
	p := DefaultParams()
	m := newModel(&p)
	o := c175Obs()
	// off: the static 4 teams x 2 slots / 8 stores = 1
	if got := m.liveOwnProb(o); got != 1 {
		t.Fatalf("off: %v, want the static ownProb 1", got)
	}
	p.LiveOwnProb = 0.8
	// rivals that can pay with free slots: r2 (1 slot); r1 full, r3 broke. To come: stores 4-8 = 5.
	if got, want := m.liveOwnProb(o), 0.8*1/5.0; math.Abs(got-want) > 1e-12 {
		t.Fatalf("on: %v, want %v", got, want)
	}
	// capped at 1 when the rivals have more slots than stores are left
	o.Teams[3].Balance = 90000
	o.Teams[2].Stores = 0
	o.Stores = o.Stores[:5] // to come: stores 4, 5
	if got := m.liveOwnProb(o); got != 1 {
		t.Fatalf("cap: %v, want 1", got)
	}
	// PLAYING: unchanged
	o.Phase = core.Playing
	if got := m.liveOwnProb(o); got != m.ownProb(o) {
		t.Fatalf("playing: %v, want ownProb %v", got, m.ownProb(o))
	}
}

// A zone whose remaining mates are unlikely to be owned is worth more with LiveOwnProb than without.
func TestC175LiveOwnProbRaisesValue(t *testing.T) {
	o := c175Obs()
	o.Zones = []core.Zone{{ID: 1, Population: 500, Stores: []int64{1, 3, 5, 7}}, {ID: 2, Population: 500, Stores: []int64{2, 4, 6, 8}}}
	o.Suppliers = []core.Supplier{{ID: 1, Price: 20, Capacity: 5000}}
	ix := newIndex(o)
	closed := map[int64]bool{1: true, 2: true, 3: true}
	p := DefaultParams()
	m := newModel(&p)
	off := m.expectedCustomers(ix, ix.store[5], closed)
	p.LiveOwnProb = 0.8
	on := m.expectedCustomers(ix, ix.store[5], closed)
	if !(on > off) {
		t.Fatalf("expected customers with LiveOwnProb %v, without %v: want more", on, off)
	}
}

// A rival that spent its cash below the cheapest supplier price in the auction can never stock its store: with
// DeadBrokeRival its stores no longer count as rivals in our valuation.
func TestC175DeadBrokeRival(t *testing.T) {
	o := c175Obs()
	o.Zones = []core.Zone{{ID: 1, Population: 500, Stores: []int64{1, 3, 5, 7}}, {ID: 2, Population: 500, Stores: []int64{2, 4, 6, 8}}}
	o.Suppliers = []core.Supplier{{ID: 1, Price: 20, Capacity: 5000}}
	o.Teams[1].Balance = 15 // r1 owns stores 1 and 2 and cannot buy a single unit
	closed := map[int64]bool{1: true, 2: true, 3: true}
	p := DefaultParams()
	m := newModel(&p)
	ix := newIndex(o)
	off := m.economicPi(ix, closed, 5)
	if m.deadOwner(ix, "r1") {
		t.Fatal("off: r1 dead")
	}
	p.DeadBrokeRival = 1
	ix = newIndex(o)
	if !m.deadOwner(ix, "r1") || m.deadOwner(ix, "r2") || m.deadOwner(ix, "us") {
		t.Fatalf("on: dead r1 %v r2 %v us %v, want true false false", m.deadOwner(ix, "r1"), m.deadOwner(ix, "r2"), m.deadOwner(ix, "us"))
	}
	if on := m.economicPi(ix, closed, 5); !(on > off) {
		t.Fatalf("store 5 shares zone 1 with r1's dead store 1: value %v, want more than %v", on, off)
	}
	// balances unknown (every rival 0) -> nobody is dead
	for i := range o.Teams {
		o.Teams[i].Balance = 0
	}
	if ix = newIndex(o); m.deadOwner(ix, "r1") {
		t.Fatal("unknown balances: r1 dead")
	}
	// PLAYING: off (vortex has its own dead-rival detection there)
	o.Teams[1].Balance, o.Teams[2].Balance, o.Phase = 15, 50000, core.Playing
	if ix = newIndex(o); m.deadOwner(ix, "r1") {
		t.Fatal("playing: r1 dead")
	}
}

// Cash-shield deadlock: with 245 cash and nothing coming to the store, StarveNoShield turns the shield off; with a
// contract still delivering (or cash above the threshold) the shield decision is left alone.
func TestC175StarveNoShield(t *testing.T) {
	mk := func(raw string) *Vortex {
		v, err := New([]byte(raw), 1)
		if err != nil {
			t.Fatal(err)
		}
		return v
	}
	o := &core.Obs{Phase: core.Playing, Tick: 10, Me: "us", Balance: 245,
		Set:       core.Settings{StartingBalance: 100000, PlayingTicks: 500},
		Stores:    []core.Store{{ID: 1, Owner: "us", Zones: []int64{1}, ZonesKnown: true, Shelf: 300}},
		Zones:     []core.Zone{{ID: 1, Population: 500, Stores: []int64{1}}},
		Suppliers: []core.Supplier{{ID: 1, Price: 20, Capacity: 5000}},
		Teams:     []core.Team{{Name: "us", Balance: 245, Stores: 1}}}
	ix := newIndex(o)
	pl := &plan{stock: 60, shelf: 300, rating: 3}
	for _, c := range []struct {
		raw      string
		bal      int64
		contract bool
		shield   bool
	}{
		{`{}`, 245, false, true},
		{`{"starveNoShield":2000}`, 245, false, false},
		{`{"starveNoShield":2000}`, 245, true, true},
		{`{"starveNoShield":2000}`, 5000, false, true},
	} {
		v := mk(c.raw)
		o.Balance = c.bal
		o.Contracts = nil
		if c.contract {
			o.Contracts = []core.Contract{{ID: 9, StoreID: 1, Status: core.Active, Qty: 15, EndTick: 14}}
		}
		sr, avail := v.finalSearch(o, ix, 1, pl)
		if sr == nil || avail <= 0 {
			t.Fatalf("%s: no search (avail %d)", c.raw, avail)
		}
		if sr.shield != c.shield {
			t.Errorf("%s balance %d contract %v: shield allowed %v, want %v", c.raw, c.bal, c.contract, sr.shield, c.shield)
		}
	}
}
