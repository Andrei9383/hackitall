package window

import (
	"testing"

	"hackitall/bot/internal/core"
	"hackitall/bot/internal/zoo/zootest"
)

func newBot(t *testing.T, name, params string) *Bot {
	t.Helper()
	var raw []byte
	if params != "" {
		raw = []byte(params)
	}
	s, err := core.New(name, raw, 1)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := core.New(name, []byte(`{"nope":1}`), 1); err == nil {
		t.Fatal("unknown param accepted")
	}
	return s.(*Bot)
}

func at(tick int64) *core.Obs {
	o := zootest.Playing(true) // 50 ticks, cap 5, we own store 2 (zones Z1 and Z2, one rival store in each)
	o.Tick = tick
	o.Mine[0].Price = 31 // the decoy's price: 1.7 x 18
	return o
}

func edges(ms []map[string]any) []string {
	var out []string
	for _, m := range ms {
		if m["type"] == "window" {
			out = append(out, m["edge"].(string))
		}
	}
	return out
}

func priceOf(acts []core.Action, store int64) int64 {
	for _, a := range acts {
		if a.Kind == core.SetPrice && a.Store == store {
			return a.Price
		}
	}
	return 0
}

// dumper-window: ticks 10..14 of 50 (0.20-0.30) price the chosen zone's stores at ceil(1.08 x 18) = 20, then
// back to the decoy's 31; one start and one end mark.
func TestPriceWindow(t *testing.T) {
	b := newBot(t, "dumper-window", "")
	if s, e, end, ok := b.Bounds(at(0)); !ok || s != 10 || e != 15 || end != 50 {
		t.Fatalf("bounds %d %d %d %v", s, e, end, ok)
	}
	b.Act(at(5))
	if b.Open() {
		t.Fatal("open before 0.20")
	}
	acts, _ := b.Act(at(10))
	if !b.Open() || priceOf(acts, 2) != 20 {
		t.Fatalf("window not open or price %d: %+v", priceOf(acts, 2), acts)
	}
	ms := b.Marks()
	if e := edges(ms); len(e) != 1 || e[0] != "start" || ms[0]["zone"] != int64(1) || ms[0]["price"] != int64(20) {
		t.Fatalf("start mark %v", ms)
	}
	o := at(11)
	o.Mine[0].Price = 20
	if acts, _ := b.Act(o); priceOf(acts, 2) != 0 {
		t.Fatalf("the decoy's price leaked into the window: %+v", acts)
	}
	o = at(15)
	o.Mine[0].Price = 20
	acts, _ = b.Act(o)
	if b.Open() || priceOf(acts, 2) != 31 {
		t.Fatalf("window still open or price %d after it", priceOf(acts, 2))
	}
	if e := edges(b.Marks()); len(e) != 1 || e[0] != "end" {
		t.Fatalf("end mark %v", e)
	}
	b.Act(at(20))
	if b.Open() || len(b.Marks()) != 0 {
		t.Fatal("a second window")
	}
	// A named zone wins.
	b = newBot(t, "dumper-window", `{"zone":"z2"}`)
	b.Act(at(12))
	if ms := b.Marks(); len(ms) != 1 || ms[0]["zone"] != int64(2) {
		t.Fatalf("named zone: %v", ms)
	}
}

// cornerer-window: ticks 22..27 (0.45-0.55) sign the cheapest drill's spare capacity at listed + 2 in short
// contracts, again only when they end.
func TestDrillWindow(t *testing.T) {
	b := newBot(t, "cornerer-window", "")
	b.Act(at(20))
	o := at(22)
	o.Suppliers[0].Used = 120
	acts, _ := b.Act(o)
	qty := 0
	for _, a := range acts {
		if a.Kind == core.Sign && a.Tag == "bulk" && a.Supplier == 1 && a.Price == 20 {
			qty += a.Qty
			if a.Dur != 3 {
				t.Fatalf("duration %d, want 3 (0.3 x cap 5, at least 3)", a.Dur)
			}
		}
	}
	want := min(380, int(0.3*float64(o.Balance)/(20*3))) // the spare, or 30 % of the cash for 3 ticks at 20
	if qty != want {
		t.Fatalf("cornered %d, want %d (spare 380, cash bound): %+v", qty, want, acts)
	}
	ty := map[string]int{}
	for _, m := range b.Marks() {
		ty[m["type"].(string)]++
	}
	if ty["window"] != 1 || ty["corner"] != 1 {
		t.Fatalf("marks %v", ty)
	}
	for _, tick := range []int64{23, 24} {
		acts, _ = b.Act(at(tick))
		for _, a := range acts {
			if a.Kind == core.Sign && a.Tag == "bulk" {
				t.Fatalf("cornered again at %d before the contracts end: %+v", tick, a)
			}
		}
	}
	b.Act(at(25))
	if ty := b.Marks(); len(ty) != 1 || ty[0]["type"] != "corner" {
		t.Fatalf("no second corner at the end of the first: %v", ty)
	}
	b.Act(at(28))
	if e := edges(b.Marks()); len(e) != 1 || e[0] != "end" {
		t.Fatalf("end mark %v", e)
	}
	// Cash bound: 0.3 x 7000 / (20 x 3) = 35 units.
	b = newBot(t, "cornerer-window", "")
	o = at(22)
	o.Balance = 7000
	acts, _ = b.Act(o)
	qty = 0
	for _, a := range acts {
		if a.Kind == core.Sign && a.Tag == "bulk" {
			qty += a.Qty
		}
	}
	if qty != 35 {
		t.Fatalf("cornered %d with 7k cash", qty)
	}
}

// Outside the windows both play exactly like the decoy.
func TestPlaysLikeTheDecoy(t *testing.T) {
	for _, name := range []string{"dumper-window", "cornerer-window"} {
		b := newBot(t, name, "")
		d, _ := core.New("decoy", nil, 1)
		o := zootest.Playing(true)
		got, _ := b.Act(o)
		want, _ := d.Act(zootest.Playing(true))
		zootest.RequirePlay(t, o, got)
		if len(got) != len(want) {
			t.Fatalf("%s: %+v vs decoy %+v", name, got, want)
		}
		for i := range got {
			if got[i] != want[i] {
				t.Fatalf("%s: %+v vs decoy %+v", name, got[i], want[i])
			}
		}
	}
}

// Corner contracts are hidden from the decoy, and one still queued a tick after signing is cancelled by the seat.
func TestCornerContractsHidden(t *testing.T) {
	b := newBot(t, "cornerer-window", "")
	b.Act(at(20))
	o := at(22)
	acts, _ := b.Act(o)
	var signs []core.Action
	for _, a := range acts {
		if a.Tag == "bulk" {
			signs = append(signs, a)
		}
	}
	if len(signs) == 0 {
		t.Fatal("no corner")
	}
	o = at(23)
	for i, a := range signs {
		o.Contracts = append(o.Contracts, core.Contract{ID: int64(100 + i), SupplierID: a.Supplier, StoreID: a.Store, Qty: a.Qty,
			Price: a.Price, Duration: a.Dur, StartTick: -1, EndTick: 22 + int64(a.Dur), Status: core.Queued})
	}
	acts, _ = b.Act(o)
	cancels := 0
	for _, a := range acts {
		if a.Kind == core.Cancel {
			if a.Tag != "bulk" {
				t.Fatalf("the decoy cancelled a corner contract: %+v", a)
			}
			cancels++
		}
	}
	if cancels != len(signs) {
		t.Fatalf("%d cancels for %d queued corner contracts", cancels, len(signs))
	}
	if acts, _ = b.Act(o); len(acts) > 0 {
		for _, a := range acts {
			if a.Kind == core.Cancel {
				t.Fatalf("cancelled twice: %+v", a)
			}
		}
	}
}
