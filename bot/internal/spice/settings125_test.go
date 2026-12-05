package spice

import (
	"math"
	"testing"

	"hackitall/bot/internal/core"
)

// Card #125: the two settings fixes. Both must be inert at the server defaults (100k starting cash, 2 stores per
// house) and act only below 100k (lowCashRef) or with 3+ slots (slotReserveCap).

const c125Off = `{"lowCashRef": 0, "slotReserveCap": false}`

func TestAuctionWCLowCash(t *testing.T) {
	o := saleWorld(2)
	ix := newIndex(o)
	s := mustNew(t, "")
	wc := s.m.workingCapital(ix)
	if wc <= 0 {
		t.Fatalf("test world has no working capital (%d)", wc)
	}
	for _, sb := range []int64{0, 100_000, 100_001, 200_000} {
		o.Set.StartingBalance = sb
		if got := s.auctionWC(o, ix); got != wc {
			t.Errorf("startingBalance %d: auction wc %d, want the model's %d", sb, got, wc)
		}
	}
	o.Set.StartingBalance = 22_000
	if got, want := s.auctionWC(o, ix), int64(math.Ceil(float64(wc)*0.22)); got != want {
		t.Errorf("22k: auction wc %d, want %d", got, want)
	}
	if v := s.auctionView(o, ix); v.wc != s.auctionWC(o, ix) {
		t.Errorf("auctionView keeps %d, auctionWC says %d", v.wc, s.auctionWC(o, ix))
	}
	if got := mustNew(t, c125Off).auctionWC(o, ix); got != wc {
		t.Errorf("lowCashRef 0: auction wc %d, want %d", got, wc)
	}
	sq := mustNew(t, `{"lowCashWCExp": 0.5}`)
	if got, want := sq.auctionWC(o, ix), int64(math.Ceil(float64(wc)*math.Sqrt(0.22))); got != want {
		t.Errorf("exp 0.5: auction wc %d, want %d", got, want)
	}
}

// With 22k starting cash the cash v2Worth lets a store take rises (main kept 2 x the map's working capital, most
// of the cash) and still leaves the scaled working capital for every slot.
func TestLowCashAvailRises(t *testing.T) {
	for _, owned := range []int{0, 1} {
		avail := map[string]float64{}
		for name, params := range map[string]string{"on": "", "off": c125Off} {
			s := mustNew(t, params)
			o := saleWorld(3)
			o.Set.StartingBalance = 22_000
			for i := range o.Teams {
				o.Teams[i].Balance = 22_000
			}
			o.Balance = 22_000
			if owned == 1 {
				sold(o, 1, "us", 6_000)
			}
			ix := newIndex(o)
			v := s.auctionView(o, ix)
			_, avail[name] = s.v2Worth(o, ix, &v, ix.store[3])
			if left := float64(o.Balance) - avail[name]; left < float64(v.wc)*float64(maxStores(o)) {
				t.Errorf("%s owned=%d: avail %.0f leaves %.0f < %d x wc %d", name, owned, avail[name], left,
					maxStores(o), v.wc)
			}
		}
		if avail["on"] <= avail["off"] {
			t.Errorf("owned=%d: 22k avail with the fix %.0f, without %.0f: should rise", owned, avail["on"], avail["off"])
		}
	}
}

// slotWorld: a 3-slot sale where every rival has paid a flat high price per customer (creeper/whale-like), so
// main's reserve for our other slots (the cheapest alternatives at the top rival's predicted bid) is large.
func slotWorld(t *testing.T, params string, maxStores int, owned bool) (*Spice, *core.Obs, *index, auctionView) {
	s := mustNew(t, params)
	o := saleWorld(3)
	o.Set.MaxStores = maxStores
	if owned {
		sold(o, 1, "us", 30_000)
	}
	ix := newIndex(o)
	w := s.v2State()
	for _, r := range []string{"r1", "r2", "r3"} {
		w.ppc[r] = []float64{1000} // a high flat price on every store of this map
	}
	return s, o, ix, s.auctionView(o, ix)
}

func TestSlotReserveCapThreeSlots(t *testing.T) {
	// Two slots: the switch changes nothing.
	for _, owned := range []bool{false, true} {
		s1, o1, ix1, v1 := slotWorld(t, "", 2, owned)
		s0, o0, ix0, v0 := slotWorld(t, c125Off, 2, owned)
		w1, a1 := s1.v2Worth(o1, ix1, &v1, ix1.store[3])
		w0, a0 := s0.v2Worth(o0, ix0, &v0, ix0.store[3])
		if w1 != w0 || a1 != a0 {
			t.Errorf("2 slots owned=%v: on (%v, %v) vs off (%v, %v)", owned, w1, a1, w0, a0)
		}
	}
	// Three slots, no store yet: main's reserve leaves (almost) nothing; capped, the first store gets the
	// FirstStoreBudgetFrac share of the spendable cash.
	s, o, ix, v := slotWorld(t, "", 3, false)
	_, on := s.v2Worth(o, ix, &v, ix.store[3])
	s0, o0, ix0, v0 := slotWorld(t, c125Off, 3, false)
	_, off := s0.v2Worth(o0, ix0, &v0, ix0.store[3])
	free := float64(o.Balance - v.committed)
	spendable := free - 3*float64(v.wc)
	if off > 0.25*spendable {
		t.Fatalf("test world: main's 3-slot avail %v is not squeezed (spendable %v)", off, spendable)
	}
	if want := s.p.FirstStoreBudgetFrac * spendable; math.Abs(on-want) > 1e-6 {
		t.Errorf("3 slots, no store: avail %v, want %v (main %v)", on, want, off)
	}
	// Three slots, one store held: no reserve and no slot cap, every slot's working capital kept.
	s, o, ix, v = slotWorld(t, "", 3, true)
	_, on = s.v2Worth(o, ix, &v, ix.store[3])
	s0, o0, ix0, v0 = slotWorld(t, c125Off, 3, true)
	_, off = s0.v2Worth(o0, ix0, &v0, ix0.store[3])
	if want := float64(o.Balance-v.committed) - 3*float64(v.wc); on != want || off >= on {
		t.Errorf("3 slots, one store: avail %v, want %v (main %v)", on, want, off)
	}
}
