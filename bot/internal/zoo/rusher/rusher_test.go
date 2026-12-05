package rusher

import (
	"testing"

	"hackitall/bot/internal/core"
	"hackitall/bot/internal/zoo/zootest"
)

func newBot(t *testing.T, raw string) *bot {
	t.Helper()
	s, err := core.New("rusher", []byte(raw), 1)
	if err != nil {
		t.Fatal(err)
	}
	return s.(*bot)
}

// zootest.Auction: 24 stores (1 sold), store 2 (two zones) open, high 100 by a rival, 100k cash.
// Ceiling = 0.5 x 100k = 50,000 (two-zone store: full share; reserve 8k leaves 92k spendable).
func bidAt(t *testing.T, raw string, endsIn, high int64) (int64, bool) {
	t.Helper()
	o := zootest.Auction(endsIn)
	o.Open[0].HighBid = high
	acts, _ := newBot(t, raw).Act(o)
	for _, a := range acts {
		if a.Kind == core.Bid {
			return a.Amount, true
		}
	}
	return 0, false
}

func TestOpensAtShareOfCeiling(t *testing.T) {
	if amt, ok := bidAt(t, "", 9000, 100); !ok || amt != 30_000 { // 0.6 x 50,000
		t.Fatalf("opening bid %d (%v), want 30,000", amt, ok)
	}
}

func TestRaisesWhenOutbid(t *testing.T) {
	if amt, _ := bidAt(t, "", 5000, 40_000); amt != 42_400 { // 40,000 x 1.06
		t.Fatalf("raise %d, want 42,400", amt)
	}
	if amt, _ := bidAt(t, "", 5000, 48_000); amt != 50_000 { // 50,880 capped at the ceiling
		t.Fatalf("raise %d, want the ceiling 50,000", amt)
	}
	if amt, ok := bidAt(t, "", 5000, 50_000); ok {
		t.Fatalf("bid %d above its ceiling", amt)
	}
}

func TestCeilingInTheLastMs(t *testing.T) {
	if amt, _ := bidAt(t, "", 500, 30_000); amt != 50_000 { // last 600 ms
		t.Fatalf("last-second bid %d, want the ceiling 50,000", amt)
	}
	if amt, _ := bidAt(t, "", 1000, 30_000); amt != 31_800 { // 1 s left: still raising
		t.Fatalf("bid %d with 1 s left, want the raise 31,800", amt)
	}
}

// A weak one-zone store is skipped unless QMin lets it through; then its ceiling is scaled by quality.
func TestQualityFilter(t *testing.T) {
	o := zootest.Auction(9000)
	o.Open[0].StoreID = 4 // one zone, 200 population
	b := newBot(t, `{"qMin":50}`)
	if c := b.Ceiling(o, 4); c != 0 {
		t.Fatalf("ceiling %d for a store below qMin, want 0", c)
	}
	b = newBot(t, `{"qMin":0,"qFull":1000}`)
	if c := b.Ceiling(o, 4); c <= 0 || c >= 50_000 {
		t.Fatalf("scaled ceiling %d, want in (0, 50,000)", c)
	}
	if c := b.Ceiling(o, 2); c != 50_000 {
		t.Fatalf("two-zone store ceiling %d, want 50,000 whatever its quality", c)
	}
}

// The bar: QMin in the opening window, QLate after it, 0 (any store) when desperate.
func TestBar(t *testing.T) {
	b := newBot(t, "")
	o := zootest.Auction(9000)
	if q := b.bar(o); q != 1.0 {
		t.Fatalf("bar %v with 1 of 24 sold, want qMin 1.0", q)
	}
	for i := int64(100); i < 114; i++ { // 15 of 24 sold: past the 0.6 window
		o.Closed = append(o.Closed, core.Round{ID: i, StoreID: i, Winner: "rival", PricePaid: 1})
	}
	if q := b.bar(o); q != 0.5 {
		t.Fatalf("bar %v with 15 of 24 sold, want qLate 0.5", q)
	}
	for i := int64(114); i < 119; i++ { // 20 sold: 4 rounds left <= 3 x 2 free slots
		o.Closed = append(o.Closed, core.Round{ID: i, StoreID: i, Winner: "rival", PricePaid: 1})
	}
	if q := b.bar(o); q != 0 || !b.desperate(o) {
		t.Fatalf("bar %v desperate %v with 4 rounds left and 2 free slots", q, b.desperate(o))
	}
	// desperate ceiling: the cash minus a reserve for each of the 2 stores to come, split: (100k - 16k) / 2
	if c := b.Ceiling(o, 4); c != 42_000 {
		t.Fatalf("desperate ceiling %d, want 42,000", c)
	}
}

func TestBadParams(t *testing.T) {
	for _, raw := range []string{`{"share":0}`, `{"open":1.5}`, `{"base":"nope"}`, `{"zzz":1}`} {
		if _, err := core.New("rusher", []byte(raw), 1); err == nil {
			t.Fatalf("accepted %s", raw)
		}
	}
}

func TestPlays(t *testing.T) {
	o := zootest.Playing(true)
	acts, _ := newBot(t, "").Act(o)
	zootest.RequirePlay(t, o, acts)
}
