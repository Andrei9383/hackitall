package spice

import (
	"math"
	"testing"

	"hackitall/bot/internal/core"
)

// Card #125: the two settings fixes. Both must be inert at the server defaults (100k starting cash, 2 stores per
// house) and act only below 100k (lowCashRef) or with 3+ slots at the end of the sale (slotEndRounds).

const c125Off = `{"lowCashRef": 0, "slotEndRounds": 0}`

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

// slotWorld: a sale where we hold store 1 and every rival has paid a flat high price per customer (creeper/whale-
// like), so main's reserve for our further slots (the cheapest alternatives at the top rival's predicted bid) is
// large. With end, stores 2 and 4-6 closed unsold: besides store 3 on sale, 4 stores are left to come.
func slotWorld(t *testing.T, params string, maxStores int, end bool) (*Spice, *core.Obs, *index, auctionView) {
	s := mustNew(t, params)
	o := saleWorld(3)
	o.Set.MaxStores = maxStores
	sold(o, 1, "us", 30_000)
	if end {
		for _, id := range []int64{2, 4, 5, 6} {
			sold(o, id, "", 0)
		}
	}
	ix := newIndex(o)
	w := s.v2State()
	for _, r := range []string{"r1", "r2", "r3"} {
		w.ppc[r] = []float64{1000} // a high flat price on every store of this map
	}
	return s, o, ix, s.auctionView(o, ix)
}

func TestSlotEndThreeSlots(t *testing.T) {
	avail := func(params string, maxStores int, end bool) (float64, *core.Obs, auctionView) {
		s, o, ix, v := slotWorld(t, params, maxStores, end)
		_, a := s.v2Worth(o, ix, &v, ix.store[3])
		return a, o, v
	}
	// Two slots: the switch changes nothing, end of the sale or not.
	for _, end := range []bool{false, true} {
		if on, _, _ := avail("", 2, end); on != func() float64 { a, _, _ := avail(c125Off, 2, end); return a }() {
			t.Errorf("2 slots end=%v: on and off differ", end)
		}
	}
	// Three slots, 8 stores still to come: unchanged.
	if _, o, v := avail("", 3, false); chancesLeft(o, &v) <= 5 {
		t.Fatalf("test world: %d chances left, want > 5", chancesLeft(o, &v))
	}
	on, _, _ := avail("", 3, false)
	off, _, _ := avail(c125Off, 3, false)
	if on != off {
		t.Errorf("3 slots mid-sale: avail %v with the switch, %v without", on, off)
	}
	// Three slots, 4 left: no reserve and no slot cap, every slot's working capital kept.
	on, o, v := avail("", 3, true)
	off, _, _ = avail(c125Off, 3, true)
	if chancesLeft(o, &v) != 4 {
		t.Fatalf("test world: %d chances left, want 4", chancesLeft(o, &v))
	}
	if want := float64(o.Balance-v.committed) - 3*float64(v.wc); on != want || off >= on {
		t.Errorf("3 slots, end of sale: avail %v, want %v (main %v)", on, want, off)
	}
	if off > 0.5*on {
		t.Errorf("test world: main's end-of-sale avail %v is not squeezed (fixed %v)", off, on)
	}
}
