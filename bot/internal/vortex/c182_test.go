package vortex

import (
	"testing"

	"hackitall/bot/internal/core"
)

// Card #182: a house listed in DeadHouses (seen dead in an earlier round) is not a rival in the auction valuation;
// an empty list changes nothing.
func TestC182DeadHouses(t *testing.T) {
	o := c175Obs()
	o.Zones = []core.Zone{{ID: 1, Population: 500, Stores: []int64{1, 3, 5, 7}}, {ID: 2, Population: 500, Stores: []int64{2, 4, 6, 8}}}
	o.Suppliers = []core.Supplier{{ID: 1, Price: 20, Capacity: 5000}}
	closed := map[int64]bool{1: true, 2: true, 3: true}
	p := DefaultParams()
	m := newModel(&p)
	ix := newIndex(o)
	off := m.economicPi(ix, closed, 5)
	if m.deadOwner(ix, "r1") {
		t.Fatal("off: r1 dead")
	}
	for _, list := range [][]string{{"r1"}, {"r*"}} {
		p.DeadHouses = list
		ix = newIndex(o)
		if !m.deadOwner(ix, "r1") || m.deadOwner(ix, "us") {
			t.Fatalf("%v: dead r1 %v us %v, want true false", list, m.deadOwner(ix, "r1"), m.deadOwner(ix, "us"))
		}
		if on := m.economicPi(ix, closed, 5); !(on > off) {
			t.Fatalf("%v: store 5 next to dead r1: value %v, want more than %v", list, on, off)
		}
	}
	p.DeadHouses = []string{"r1x", "q*"}
	if ix = newIndex(o); m.deadOwner(ix, "r1") {
		t.Fatal("non-matching list: r1 dead")
	}
	p.DeadHouses = []string{"r1"}
	o.Phase = core.Playing
	if ix = newIndex(o); m.deadOwner(ix, "r1") {
		t.Fatal("playing: r1 dead")
	}
}
