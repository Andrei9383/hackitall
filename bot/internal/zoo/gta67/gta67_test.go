package gta67

import (
	"encoding/json"
	"math"
	"os"
	"testing"

	"hackitall/bot/internal/core"
)

// Expected numbers are worked out by hand from their spice.go (a34e81f) with best.json; the comments cite the lines.

func newT(t *testing.T, raw string) *Strategy {
	t.Helper()
	var r json.RawMessage
	if raw != "" {
		r = json.RawMessage(raw)
	}
	s, err := New(r, 1)
	if err != nil {
		t.Fatal(err)
	}
	return s.(*Strategy)
}

// Two zones of two stores each (Z1 pop 600: stores 1, 2; Z2 pop 400: stores 3, 4), shelves 300, two suppliers at
// 20 and 22 (W = 21, R = 63, cMin = 20), two teams.
func world(o *core.Obs) {
	o.Me = "me"
	o.Zones = []core.Zone{{ID: 1, Name: "Z1", Population: 600, Stores: []int64{1, 2}},
		{ID: 2, Name: "Z2", Population: 400, Stores: []int64{3, 4}}}
	o.Stores = []core.Store{
		{ID: 1, Name: "S1", Shelf: 300, Zones: []int64{1}, ZonesKnown: true, Rating: 3, PublicPrice: -1},
		{ID: 2, Name: "S2", Shelf: 300, Zones: []int64{1}, ZonesKnown: true, Rating: 3, PublicPrice: -1},
		{ID: 3, Name: "S3", Shelf: 300, Zones: []int64{2}, ZonesKnown: true, Rating: 3, PublicPrice: -1},
		{ID: 4, Name: "S4", Shelf: 300, Zones: []int64{2}, ZonesKnown: true, Rating: 3, PublicPrice: -1},
	}
	o.Suppliers = []core.Supplier{{ID: 1, Name: "a", Price: 20, Capacity: 5000, Queued: -1},
		{ID: 2, Name: "b", Price: 22, Capacity: 5000, Queued: -1}}
	o.Teams = []core.Team{{Name: "me", Balance: 100_000}, {Name: "rival", Balance: 100_000}}
}

func auctionObs(left, high int64, leader string) *core.Obs {
	o := &core.Obs{Why: core.WhyTimer, Phase: core.Auction, NowMs: 5_000_000, Balance: 100_000,
		Set: core.Settings{StartingBalance: 100_000, RoundSeconds: 10, BidCooldownMs: 500, MaxStores: 2, MinBid: 1,
			MaxBid: 1_000_000, PlayingTicks: 50}}
	world(o)
	o.Open = []core.Round{{ID: 1, StoreID: 1, HighBid: high, Leader: leader, EndsAtMs: o.NowMs + left, Open: true}}
	return o
}

// The bid ceiling, first slot (spice.go:301-490). T = --expected-ticks 500 during the auction (the hint 50 is
// ignored, spice.go:403), D = 50, cEff = 20 x (50 - 1.6)/48 = 20.1667, p* = 41.5833, units/customer 0.509921.
// One store seen of four (< 1/3): pessimistic, rivals = 1 in Z1 -> 300 customers (spice.go:383-389); avgCust =
// 1000 / 4. uStore 152.976, uAvg 127.480, reserve = (152.976 + 127.480) x 20 x 5 x 1.2 = 33,654.8, budget
// 66,345.2, perSlot 33,172.6, rel 1.2 = q (style C clamp [0.4, 1.3]). 33,172.6 x 1.2 x 1.371322 = 54,588 >
// budget x BudgetCap 0.588023 = 39,012.5; the value cap (0.539 x 152.976 x 21.4167 x 498 = 879,761) does not bind.
func TestMaxBidFirstSlot(t *testing.T) {
	s := newT(t, "")
	o := auctionObs(950, 0, "")
	if got := s.maxBid(o, o.Open[0]); got != 39012 {
		t.Fatalf("maxBid = %d, want 39012", got)
	}
}

// Last slot (spice.go:479-483): one store won (round of S3 closed with us leading), balance 60,000: two stores seen,
// no longer pessimistic, still 300 customers; reserve = 152.976 x 120 = 18,357.1, budget = 41,642.9 = the cap
// (100 % of the free budget once one slot is left, not BudgetCap).
func TestMaxBidLastSlot(t *testing.T) {
	s := newT(t, "")
	o := auctionObs(950, 0, "")
	o.Balance = 60_000
	o.Closed = []core.Round{{ID: 9, StoreID: 3, HighBid: 40_000, Leader: "me", Winner: "me", PricePaid: 40_000}}
	if got := s.maxBid(o, o.Open[0]); got != 41642 {
		t.Fatalf("maxBid = %d, want 41642", got)
	}
}

// Step and last shot (spice.go:256-266): step = int(0.231242 x high); on the last shot (left <= 500 + 400 ms) at
// least high + int(0.082346 x high) + step.
func TestStepAmount(t *testing.T) {
	p := Defaults()
	for _, c := range []struct{ high, left, want int64 }{
		{10_000, 950, 12_312}, {10_000, 400, 13_135}, {35_000, 400, 45_975}, {0, 950, 1}, {10_000, 900, 13_135},
	} {
		if got := stepAmount(c.high, c.left, 500, p); got != c.want {
			t.Errorf("stepAmount(%d, %d) = %d, want %d", c.high, c.left, got, c.want)
		}
	}
}

// The two perturbed files load and move what they say (bot/params/zoo/*.json, read from disk as the league does).
// gta67-late: window max(0.085 x 10 s, 500 + 250 + 100) = 850 ms, last shot at left <= 750 ms.
// gta67-undercut: shared-zone base p* x (1 - 0.12), steps of 10 %, floor cEff x 1.03.
func TestPerturbedFiles(t *testing.T) {
	read := func(name string) string {
		b, err := os.ReadFile("../../../params/zoo/" + name)
		if err != nil {
			t.Fatal(err)
		}
		return string(b)
	}
	late := newT(t, read("gta67-late.json")).p
	if w := snipeWindow(10_000, 500, late); w != 850 {
		t.Errorf("late window %d, want 850", w)
	}
	if got := stepAmount(10_000, 800, 500, late); got != 12_312 { // step only: 800 > 750
		t.Errorf("late step at 800 ms = %d, want 12,312", got)
	}
	if got := stepAmount(10_000, 750, 500, late); got != 13_135 {
		t.Errorf("late last shot at 750 ms = %d, want 13,135", got)
	}
	if def := Defaults(); snipeWindow(10_000, 500, def) != 1000 || stepAmount(10_000, 800, 500, def) != 13_135 {
		t.Errorf("defaults moved")
	}
	u := newT(t, read("gta67-undercut.json")).p
	if u.Undercut != 0.12 || u.PriceStep != 0.10 || u.MinMargin != 0.03 || u.BidStep != Defaults().BidStep {
		t.Errorf("undercut file: %+v", u)
	}
}

// The whole bid path: nothing outside the last max(7.3 % x round, 500 + 400 + 100 ms) = 1,000 ms (spice.go:830-836),
// nothing on a broadcast call, the last shot is capped at the ceiling, one bid per cooldown + 50 ms. (Had the rival's
// 35,000 been seen with most of the round left, the profiler would call it a shark and SharkAvoid would cut the
// ceiling on this rel-1.2 store to 20,614: no bid.)
func TestBidWindowAndCap(t *testing.T) {
	s := newT(t, "")
	o := auctionObs(1100, 0, "")
	if acts, wake := s.Act(o); len(acts) != 0 || wake == 0 || wake < o.Open[0].EndsAtMs-1000 {
		t.Fatalf("outside the window: acts %v wake %d (deadline %d)", acts, wake, o.Open[0].EndsAtMs)
	}
	o = auctionObs(400, 35_000, "rival")
	o.Why = core.WhyAuction
	if acts, _ := s.Act(o); len(acts) != 0 {
		t.Fatalf("bid on a broadcast call: %v", acts)
	}
	o.Why = core.WhyTimer
	acts, _ := s.Act(o)
	if len(acts) != 1 || acts[0].Kind != core.Bid || acts[0].Amount != 39012 {
		t.Fatalf("last shot: %v, want one bid of 39012 (45,975 capped)", acts)
	}
	o.Results = []core.Result{{Action: acts[0], OK: false, Code: "BID_TOO_LOW"}}
	o.NowMs += 300
	o.Open[0].EndsAtMs = o.NowMs + 100
	if acts, _ := s.Act(o); len(acts) != 0 {
		t.Fatalf("bid inside the cooldown: %v", acts)
	}
}

// Quiet round: with no bid yet the first shot is the minimum bid (high 0 -> step 1 -> MinBid).
func TestPennyOpening(t *testing.T) {
	s := newT(t, "")
	o := auctionObs(950, 0, "")
	acts, _ := s.Act(o)
	if len(acts) != 1 || acts[0].Amount != 1 {
		t.Fatalf("quiet round: %v, want a bid of 1", acts)
	}
}

// PLAYING: cap 20 -> T = 200 (spice.go:157-158), cEff = 20 x 18.4/18 = 20.4444, p* = 41.7222; Z1 shared with the
// rival's store 2 -> base = p* x (1 - 0.062128) = 39.1301 (spice.go:616-619); 300 customers, maxDemand 450.
func playObs(tick int64, stock int, rating float64) *core.Obs {
	o := &core.Obs{Why: core.WhyTick, Phase: core.Playing, Tick: tick, NowMs: 9_000_000, Balance: 70_000,
		Set: core.Settings{StartingBalance: 100_000, MaxStores: 2, MaxContractDur: 20, PlayingTicks: 200, TickMs: 2000}}
	world(o)
	o.Stores[0].Owner, o.Stores[1].Owner = "me", "rival"
	o.Stores[0].Rating = rating
	o.Stores[1].Rating = rating
	o.Mine = []core.MyStore{{ID: 1, Stock: stock, Shelf: 1000, Rating: rating, Price: -1}}
	return o
}

func priceOf(t *testing.T, acts []core.Action) int64 {
	t.Helper()
	for _, a := range acts {
		if a.Kind == core.SetPrice {
			return a.Price
		}
	}
	return -1
}

// The rating reader (spice.go:887-903, 918-929): x(1 - 0.051519) when the rating falls, x(1 + 0.051519) when it
// rises, x(1 + 0.051519/2) when unchanged, multiplier never above 1.
func TestPriceRule(t *testing.T) {
	s := newT(t, "")
	steps := []struct {
		rating float64
		want   int64
	}{
		{3.00, 39}, // 39.1301
		{2.95, 37}, // fell: 39.1301 x 0.948481 = 37.114
		{2.95, 38}, // unchanged: x 1.0257595 -> 38.070
		{2.97, 39}, // rose: x 1.051519 -> clamped to 1 -> 39.130
	}
	for i, st := range steps {
		acts, _ := s.Act(playObsAt(int64(5+i), 300, st.rating))
		got := priceOf(t, acts)
		if i > 0 && got == -1 { // unchanged price is not resent
			got = s.lastPrice[1]
		}
		if got != st.want {
			t.Fatalf("step %d (rating %.2f): price %d, want %d", i, st.rating, got, st.want)
		}
	}
}

func playObsAt(tick int64, stock int, rating float64) *core.Obs { return playObs(tick, stock, rating) }

// Floor: after a long fall the price stops at cEff x (1 + MinMargin) = 21.4667 -> 21 (spice.go:927), far above
// MinPriceMult 0.3 x base.
func TestPriceFloor(t *testing.T) {
	s := newT(t, "")
	r := 4.0
	var last int64
	for i := 0; i < 40; i++ {
		acts, _ := s.Act(playObs(int64(5+i), 300, r))
		if p := priceOf(t, acts); p > 0 {
			last = p
		}
		r -= 0.02
	}
	if last != 21 {
		t.Fatalf("floor price %d, want 21", last)
	}
}

// Other price branches (spice.go:628-639): sole seller (all of Z1) -> p* 41.72 -> 42; empty -> 1,000,000; endgame (t >= T - 3)
// -> ceil(max((63 + 20)/2, 63 x (1 - 300/450))) = 42; rationing (90 units < forecast 170.5) -> ceil(63 x 0.8) = 51.
func TestPriceBranches(t *testing.T) {
	o := playObs(5, 400, 3) // 600 customers: forecast 304 (with 300 units it would ration: ceil(63 x 2/3) = 43)
	o.Stores[1].Owner = ""
	if acts, _ := newT(t, "").Act(o); priceOf(t, acts) != 42 {
		t.Errorf("sole seller: %d, want 42", priceOf(t, acts))
	}
	if acts, _ := newT(t, "").Act(playObs(5, 0, 3)); priceOf(t, acts) != 1_000_000 {
		t.Errorf("empty shelf: %d, want 1000000", priceOf(t, acts))
	}
	if acts, _ := newT(t, "").Act(playObs(197, 300, 3)); priceOf(t, acts) != 42 {
		t.Errorf("endgame: %d, want 42", priceOf(t, acts))
	}
	if acts, _ := newT(t, "").Act(playObs(5, 90, 3)); priceOf(t, acts) != 51 {
		t.Errorf("rationing: %d, want 51", priceOf(t, acts))
	}
}

// Supply (spice.go:645-709): empty shelf, forecast 170.5 at the base price; target = 170.5 + 0.401797 x 170.5 / 3 =
// 193; chunks of 50 at the cheapest drill for D = 20 ticks while cost <= 0.583025 x cash, then shortened:
// cash 70k -> 50x20, 50k -> 50x20, 30k -> budget 17,491 -> 50x17, 13k -> budget 7,579 -> 43x8.
func TestSupplyChunks(t *testing.T) {
	s := newT(t, "")
	acts, _ := s.Act(playObs(5, 0, 3))
	type c struct{ qty, dur int }
	var got []c
	for _, a := range acts {
		if a.Kind == core.Sign {
			if a.Supplier != 1 || a.Price != 20 {
				t.Fatalf("sign at supplier %d price %d, want the cheapest at list", a.Supplier, a.Price)
			}
			got = append(got, c{a.Qty, a.Dur})
		}
	}
	want := []c{{50, 20}, {50, 20}, {50, 17}, {43, 8}}
	if len(got) != len(want) {
		t.Fatalf("signs %v, want %v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("signs %v, want %v", got, want)
		}
	}
}

// The state of the real-engine game sim#5212 after the auction (two stores, 7,479 left, D = 10 so T = 100): their
// supply loop (spice.go:645-709) on it, worked by hand. W 21, R 63, cEff = 20 x 8.4/8 = 21, p* 42, base 39.3906,
// store 1: 300 customers, forecast 450 x (1 - 39.3906/63) = 168.64, target 168.64 + 0.401797 x 168.64/3 = 191.
// Each chunk may cost 0.583025 x cash; when 50 x 10 ticks does not fit the duration shrinks, below 3 ticks the
// quantity does (spice.go:681-689): 50x4 (budget 4,360), 33x3 (2,028), 14x3 (874), 6x3 (384), 2x3 (174), 1x3 (104),
// 1x3 (69), then 0 units. Store 2 (forecast 112) gets nothing: 59 credits left. Short, tiny contracts that expire
// unrefunded if they queue (a 3-tick contract is never cancelled from the queue: EndTick - t > 2 fails, :558).
func TestLowCashSupply(t *testing.T) {
	o := playObs(5, 0, 3)
	o.Balance = 7_479
	o.Set.MaxContractDur, o.Set.PlayingTicks = 10, 100
	o.Stores[2].Owner, o.Stores[3].Owner = "me", "rival"
	o.Mine = append(o.Mine, core.MyStore{ID: 3, Stock: 0, Shelf: 300, Rating: 3, Price: -1})
	o.Mine[0].Shelf = 300
	acts, _ := newT(t, "").Act(o)
	type c struct {
		store    int64
		qty, dur int
	}
	var got []c
	for _, a := range acts {
		if a.Kind == core.Sign {
			got = append(got, c{a.Store, a.Qty, a.Dur})
		}
	}
	want := []c{{1, 50, 4}, {1, 33, 3}, {1, 14, 3}, {1, 6, 3}, {1, 2, 3}, {1, 1, 3}, {1, 1, 3}}
	if len(got) != len(want) {
		t.Fatalf("signs %v, want %v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("signs %v, want %v", got, want)
		}
	}
}

// No trade at the tick-0 call (their first OnTick is on the tick-1 event); a lineup file overrides best.json and
// unknown keys are refused.
func TestTickZeroAndParams(t *testing.T) {
	if acts, _ := newT(t, "").Act(playObs(0, 0, 3)); len(acts) != 0 {
		t.Fatalf("tick 0: %v", acts)
	}
	s := newT(t, `{"Undercut": 0.12, "LastShotMarginMs": 250}`)
	if s.p.Undercut != 0.12 || s.p.LastShotMarginMs != 250 || s.p.BidStep != 0.231242 {
		t.Fatalf("params %+v", s.p)
	}
	if _, err := New(json.RawMessage(`{"Undercutt": 1}`), 1); err == nil {
		t.Fatal("unknown key accepted")
	}
	if p := Defaults(); math.Abs(p.SnipeFrac-0.073423) > 1e-12 || p.LastShotMarginMs != 400 || p.Style != "C" {
		t.Fatalf("defaults %+v", p)
	}
}

// The profiler labels a late-only bidder "sniper" and an early big bidder "shark"; only sharks change the bid
// (SharkAvoid on stores with rel >= 1.2, spice.go:463-473, 840-849).
func TestProfilerLabels(t *testing.T) {
	p := newProfiler(5)
	p.seen(10_000)
	for r := int64(1); r <= 3; r++ {
		p.bid("late", r, 20_000, 0, -50)       // first seen at the close: a hidden-window snipe
		p.bid("early", r+10, 30_000, 0, 9_000) // 90 % of the round left
		p.closedRound(r, "late")
	}
	if l := p.label("late", 5); l != "sniper" {
		t.Errorf("late bidder labelled %q", l)
	}
	if l := p.label("early", 5); l != "shark" {
		t.Errorf("early bidder labelled %q", l)
	}
	if f := storeFactor(1.2, 1, 2, 10, Defaults()); math.Abs(f-0.377623) > 1e-9 {
		t.Errorf("shark factor %v", f)
	}
}
