package spice

import (
	"testing"

	"hackitall/bot/internal/core"
)

// Card #83: NoSaleDescent keeps a store below the lowest price nobody bought at, descends after each no-sale
// tick, forces a sale over the shield while descending, and forgets the bound once someone buys above it.
func TestNoSaleDescent(t *testing.T) {
	ix := &index{minPrice: 20}
	off := mustNew(t, `{}`)
	tr := &track{}
	tr.noSaleSeen(60)
	if p, sh := off.noSaleCap(ix, tr, 70, false); p != 70 || sh {
		t.Fatalf("flag off changed the price: %d %v", p, sh)
	}
	s := mustNew(t, `{"noSaleDescent": true, "noSaleBoundCap": true}`)
	// floor 21; after a zero at 60: cap 21 + floor(0.8 x 39) = 52
	if p, sh := s.noSaleCap(ix, tr, 70, false); p != 52 || sh {
		t.Fatalf("descent: got %d %v, want 52 false", p, sh)
	}
	if p, sh := s.noSaleCap(ix, tr, 1_000_000, true); p != 52 || sh {
		t.Fatalf("descent over the shield: got %d %v, want 52 false", p, sh)
	}
	if p, _ := s.noSaleCap(ix, tr, 40, false); p != 40 {
		t.Fatalf("a price below the cap moved: %d", p)
	}
	tr.noSaleSeen(52)
	if tr.zeroTop != 52 {
		t.Fatalf("zeroTop %d, want 52", tr.zeroTop)
	}
	tr.saleSeen(45) // sold below the bound: descent over, bound kept
	if tr.descentFrom != 0 || tr.zeroTop != 52 {
		t.Fatalf("after a sale: descentFrom %d zeroTop %d", tr.descentFrom, tr.zeroTop)
	}
	if p, _ := s.noSaleCap(ix, tr, 58, false); p != 51 {
		t.Fatalf("bound: got %d, want 51", p)
	}
	if p, sh := s.noSaleCap(ix, tr, 1_000_000, true); p != 1_000_000 || !sh {
		t.Fatalf("the shield is free once a sale ended the descent: %d %v", p, sh)
	}
	tr.saleSeen(55) // someone bought above the bound: it was wrong
	if tr.zeroTop != 0 {
		t.Fatalf("zeroTop %d, want 0", tr.zeroTop)
	}
}

// Card #83: a store sold nothing when its rating change is exactly 0 or exactly -target x penalty scale.
func TestSoldNothing(t *testing.T) {
	s := mustNew(t, `{"rewardCalibrate": true, "penScalePrior": 0.125}`)
	m := s.m
	cases := []struct {
		prev, now float64
		want      bool
	}{
		{3.0, 3.0, true},    // nobody willing at its price
		{3.0, 2.9, true},    // empty shelf: -0.8 x 0.125
		{3.0, 2.95, false},  // partial service or a price term
		{3.0, 3.006, false}, // a seller
		{0.5, 0.5, false},   // clamped at the floor: unknown
		{0.55, 0.5, false},  // the drop was clamped
	}
	for _, c := range cases {
		st := &core.Store{Rating: c.now}
		if got := m.soldNothing(st, c.prev); got != c.want {
			t.Errorf("soldNothing(prev %.3f, now %.3f) = %v, want %v", c.prev, c.now, got, c.want)
		}
	}
}
