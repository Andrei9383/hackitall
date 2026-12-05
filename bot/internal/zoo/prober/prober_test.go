package prober

import (
	"testing"

	"hackitall/bot/internal/core"
	"hackitall/bot/internal/zoo/zootest"
)

func newBot(t *testing.T, seed int64) *Bot {
	t.Helper()
	s, err := core.New("prober", nil, seed)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := core.New("prober", []byte(`{"nope":1}`), 1); err == nil {
		t.Fatal("unknown param accepted")
	}
	return s.(*Bot)
}

func types(ms []map[string]any) map[string]int {
	out := map[string]int{}
	for _, m := range ms {
		out[m["type"].(string)]++
	}
	return out
}

// Caps are spread over 10-60 % of the starting cash, the same for the same seed and store, different across seeds.
func TestCaps(t *testing.T) {
	o := zootest.Auction(9000)
	a, b, c := newBot(t, 1), newBot(t, 1), newBot(t, 2)
	lo, hi, same, diff := int64(1<<62), int64(0), 0, 0
	for i, s := range o.Stores {
		r := core.Round{ID: int64(100 + i), StoreID: s.ID}
		x, y, z := a.CapFor(o, r), b.CapFor(o, r), c.CapFor(o, r)
		if x == y {
			same++
		}
		if x != z {
			diff++
		}
		lo, hi = min(lo, x), max(hi, x)
		if x < 10_000 || x > 60_000 {
			t.Fatalf("cap %d out of 10-60k", x)
		}
	}
	if same != len(o.Stores) || diff < len(o.Stores)/2 || hi-lo < 15_000 {
		t.Fatalf("caps: same %d diff %d spread %d..%d", same, diff, lo, hi)
	}
}

// It raises in small steps after a short wait, marks every bid and the moment it was overtaken, stops at its
// cap, and stops once it holds the most stores allowed.
func TestBidsAndMarks(t *testing.T) {
	b := newBot(t, 1)
	o := zootest.Auction(9000)
	acts, _ := b.Act(o)
	bid := zootest.RequireBid(t, o, acts)
	if bid.Amount != 100+1500 {
		t.Fatalf("first raise %d, want high + 1.5 %%", bid.Amount)
	}
	cp := b.caps[o.Open[0].ID]
	// It leads, then a rival overtakes.
	o.Why, o.NowMs = core.WhyAuction, o.NowMs+300
	o.Open[0].HighBid, o.Open[0].Leader = bid.Amount, "me"
	if acts, _ := b.Act(o); len(acts) != 0 {
		t.Fatalf("bid while leading: %+v", acts)
	}
	o.NowMs += 300
	o.Open[0].HighBid, o.Open[0].Leader = bid.Amount+2000, "rival"
	acts, wake := b.Act(o)
	if len(acts) != 0 || wake != o.NowMs+400 {
		t.Fatalf("reacted at once (%+v) or wrong wake %d", acts, wake)
	}
	o.Why, o.NowMs = core.WhyTimer, wake
	acts, _ = b.Act(o)
	if a := zootest.RequireBid(t, o, acts); a.Amount != bid.Amount+2000+1500 {
		t.Fatalf("raise %d", a.Amount)
	}
	ty := types(b.Marks())
	if ty["cap"] != 1 || ty["bid"] != 2 || ty["overtaken"] != 1 {
		t.Fatalf("marks %v", ty)
	}
	// Above its cap: one mark, no bid.
	o.NowMs += 2000
	o.Open[0].HighBid, o.Open[0].Leader = cp+1, "rival"
	if acts, _ := b.Act(o); len(acts) != 0 {
		t.Fatalf("bid above its cap %d: %+v", cp, acts)
	}
	if ty := types(b.Marks()); ty["capped"] != 1 {
		t.Fatalf("marks %v", ty)
	}
	// Full: owns two stores.
	b = newBot(t, 1)
	o = zootest.Auction(9000)
	o.Mine = []core.MyStore{{ID: 1}, {ID: 3}}
	for _, a := range func() []core.Action { a, _ := b.Act(o); return a }() {
		if a.Kind == core.Bid {
			t.Fatalf("bid with the store limit reached: %+v", a)
		}
	}
	// Short of cash once the supply reserve is kept: watches.
	b = newBot(t, 1)
	o = zootest.Auction(9000)
	o.Balance = 10_000
	if acts, _ := b.Act(o); len(acts) != 0 {
		t.Fatalf("bid into its reserve: %+v", acts)
	}
	// Not in the last LastMs of a round.
	b = newBot(t, 1)
	o = zootest.Auction(500)
	if acts, _ := b.Act(o); len(acts) != 0 {
		t.Fatalf("bid in the last half second: %+v", acts)
	}
}

// A close it took part in is marked with the winner.
func TestClosedMark(t *testing.T) {
	b := newBot(t, 1)
	o := zootest.Auction(9000)
	acts, _ := b.Act(o)
	zootest.RequireBid(t, o, acts)
	b.Marks()
	o.Closed = append(o.Closed, core.Round{ID: 2, StoreID: 2, Winner: "rival", PricePaid: 45_000, Outcome: "HIGH_BIDDER"})
	o.Open = nil
	b.Act(o)
	ms := b.Marks()
	if len(ms) != 1 || ms[0]["type"] != "closed" || ms[0]["winner"] != "rival" || ms[0]["won"] != false {
		t.Fatalf("marks %v", ms)
	}
}

// After the auction it plays a plain game: priced, supplied within the cap.
func TestPlays(t *testing.T) {
	b := newBot(t, 1)
	o := zootest.Playing(true)
	acts, _ := b.Act(o)
	zootest.RequirePlay(t, o, acts)
	for _, a := range acts {
		if a.Kind == core.Bid {
			t.Fatalf("bid in PLAYING: %+v", a)
		}
		if a.Kind == core.SetPrice && a.Price != 28 { // 1.55 x 18
			t.Fatalf("price %d", a.Price)
		}
	}
}
