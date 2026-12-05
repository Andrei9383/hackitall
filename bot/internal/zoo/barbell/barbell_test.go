package barbell

import (
	"testing"

	"hackitall/bot/internal/core"
	"hackitall/bot/internal/zoo/zootest"
)

func newBot(t *testing.T, raw string) *bot {
	t.Helper()
	s, err := core.New("barbell", []byte(raw), 1)
	if err != nil {
		t.Fatal(err)
	}
	return s.(*bot)
}

func bidOf(acts []core.Action) (int64, bool) {
	for _, a := range acts {
		if a.Kind == core.Bid {
			return a.Amount, true
		}
	}
	return 0, false
}

// zootest.Auction: store 2 (two zones, 700 population, the best store left) is open, 100k cash, start 100k.
// Reserve 2 % = 2,000 per store: spendable 100,000 - 2,000 = 98,000.
func TestSnipeAmountAndTiming(t *testing.T) {
	b := newBot(t, `{"snipeShare":0.77,"anchorShare":0.15}`)
	o := zootest.Auction(5000)
	if !b.IsTarget(o, 2) {
		t.Fatal("store 2 (two zones, the best store left) is not a snipe target")
	}
	if amt := b.SnipeAmount(o); amt != 77_000 { // 0.77 x 100,000
		t.Fatalf("snipe amount %d, want 77,000", amt)
	}
	// no bid while more than 50 ms + 100 ms (assumed one-way latency) remain; a wake-up at that time
	acts, wake := b.auction(o) // its own plan (Act also returns the brain's wake-ups)
	if _, ok := bidOf(acts); ok {
		t.Fatalf("bid 5 s before the deadline: %+v", acts)
	}
	if want := o.Open[0].EndsAtMs - 150; wake != want {
		t.Fatalf("wake %d, want %d (deadline - 150 ms)", wake, want)
	}
	o = zootest.Auction(150)
	if amt, ok := bidOf(newBot(t, `{"snipeShare":0.77,"anchorShare":0.15}`).actAuction(o)); !ok || amt != 77_000 {
		t.Fatalf("snipe %d (%v), want 77,000 at deadline - 150 ms", amt, ok)
	}
	// the cash left caps it: 60,000 - 2,000 reserve
	o = zootest.Auction(150)
	o.Balance = 60_000
	if amt, _ := bidOf(newBot(t, `{"snipeShare":0.77,"anchorShare":0.15}`).actAuction(o)); amt != 58_000 {
		t.Fatalf("snipe with 60k cash %d, want 58,000", amt)
	}
}

func (b *bot) actAuction(o *core.Obs) []core.Action {
	acts, _ := b.Act(o)
	return acts
}

// A one-zone store of 200 population is no snipe target; as an anchor (customers >= 0.8 x typical) it gets
// at most 15 % of the starting cash, and never the money kept for the snipe.
func TestAnchor(t *testing.T) {
	b := newBot(t, `{"anchorQ":0,"snipeShare":0.77,"anchorShare":0.15}`)
	o := zootest.Auction(1500)
	o.Open[0].StoreID = 4
	if b.IsTarget(o, 4) {
		t.Fatal("one-zone store 4 is a snipe target")
	}
	if amt := b.AnchorAmount(o); amt != 15_000 { // min(15,000, 98,000 - 77,000)
		t.Fatalf("anchor %d, want 15,000", amt)
	}
	acts, _ := b.Act(o)
	if amt, ok := bidOf(acts); !ok || amt != 15_000 {
		t.Fatalf("anchor bid %d (%v), want 15,000 at deadline - 1.5 s", amt, ok)
	}
	// cash 90,000: 88,000 spendable - 77,000 for the snipe = 11,000
	o.Balance = 90_000
	if amt := newBot(t, `{"snipeShare":0.77,"anchorShare":0.15}`).AnchorAmount(o); amt != 11_000 {
		t.Fatalf("anchor with 90k cash %d, want 11,000", amt)
	}
	// outbid above its cap: no bid
	o = zootest.Auction(1500)
	o.Open[0].StoreID = 4
	o.Open[0].HighBid = 15_000
	if acts, _ := newBot(t, `{"anchorQ":0,"snipeShare":0.77,"anchorShare":0.15}`).Act(o); len(acts) > 0 {
		if amt, ok := bidOf(acts); ok {
			t.Fatalf("anchor bid %d over a high bid at its cap", amt)
		}
	}
}

// The round trip of a bid replaces the assumed latency.
func TestMeasuredLatency(t *testing.T) {
	b := newBot(t, `{"snipeShare":0.77}`)
	o := zootest.Auction(150)
	acts := b.actAuction(o)
	a, ok := bidOf(acts)
	if !ok {
		t.Fatal("no snipe")
	}
	r := *o
	r.NowMs += 300
	r.Results = []core.Result{{Action: core.Action{Kind: core.Bid, Round: o.Open[0].ID, Amount: a}, OK: true}}
	b.results(&r)
	if ow := b.oneWay(); ow != 150 {
		t.Fatalf("one-way %d ms after a 300 ms round trip, want 150", ow)
	}
}

// The tuned defaults: snipe 55 k, anchor 20 k (min(20,000, 98,000 - 55,000)).
func TestDefaults(t *testing.T) {
	b := newBot(t, "")
	o := zootest.Auction(150)
	if amt := b.SnipeAmount(o); amt != 55_000 {
		t.Fatalf("snipe %d, want 55,000", amt)
	}
	if amt := b.AnchorAmount(o); amt != 20_000 {
		t.Fatalf("anchor %d, want 20,000", amt)
	}
}
