package gta67

import (
	"math"
	"testing"

	"hackitall/bot/internal/core"
)

// Auction v2 (2638b41, commit 30e8eac, strategy/auction.go) and clod's supply (b727769, strategy/supply.go).
// Expected numbers are worked out by hand from their code; comments cite their lines. Their own test vectors
// (auction_v2_test.go, auction_v2_int_test.go, supply_strategy_test.go) are reproduced where they apply.

func newV2(t *testing.T, name string) *Strategy {
	t.Helper()
	s, err := core.New(name, nil, 1)
	if err != nil {
		t.Fatal(err)
	}
	return s.(*Strategy)
}

func bids(acts []core.Action) []core.Action {
	var out []core.Action
	for _, a := range acts {
		if a.Kind == core.Bid {
			out = append(out, a)
		}
	}
	return out
}

func TestV2ParamsLoaded(t *testing.T) {
	d := Defaults() // gta67 = best.json: every v2 switch off (their TestAuctionV2DefaultsOff)
	if d.AucTiming || d.AucMarket || d.AucRivalBudget || d.AucDNQFrac != 0 || d.AucShrink != 1 || d.AucPollMs != 0 ||
		d.SupSplitOrders || d.SupContractBudget != 0 || d.SupRushPremium != 0 {
		t.Fatalf("gta67 must keep the a34e81f behaviour: %+v", d)
	}
	a := newV2(t, "gta67-v2-auc").p // params/auction-v2.json (their TestLoadAuctionV2File)
	if !a.AucTiming || !a.AucMarket || !a.AucRivalBudget || a.AucPollMs != 20 || a.AucFinalMs != 250 ||
		a.AucShrink != 0.6 || math.Abs(a.AucDNQFrac-1.0/3) > 1e-12 || a.AucDNQRamp != 1 || a.AucMarketMult != 1.3 ||
		a.AucMarketMin != 3 || a.BidStep != 0.231242 || a.LastShotJump != 0.082346 || a.SupSplitOrders {
		t.Fatalf("auction-v2.json not loaded: %+v", a)
	}
	v := newV2(t, "gta67-v2").p
	if !v.AucTiming || !v.SupCreditCancelled || !v.SupSplitOrders || !v.SupProtectShelf || v.SupContractBudget != 0.5 ||
		v.SupRushThreshold != 0.25 || v.SupRushPremium != 0.5 || v.SupQuietDuration != 0.5 {
		t.Fatalf("gta67-v2 = auction v2 + clod flags on: %+v", v)
	}
	if newV2(t, "gta67-v2").Name() != "gta67-v2" || newV2(t, "gta67").Name() != "gta67" {
		t.Fatal("names")
	}
	if p := newV2(t, "gta67-v2-auc").p.pollMs(); p != 20 {
		t.Fatalf("poll period %d, want 20 (auction.go:19-22)", p)
	}
}

// Their TestShotPlan / TestShotPlanSlowLinkFinal (auction_v2_test.go:10-26, :83-87).
func TestShotPlanTheirs(t *testing.T) {
	cases := []struct {
		left, cool  int64
		rtt         float64
		final, skip bool
	}{
		{200, 500, 30, true, false},   // inside max(250, 60)
		{350, 500, 150, false, true},  // 2 x rtt = 300 < 350: not final; 350 - 500 < 300: skip
		{600, 500, 0, false, true},    // its cooldown would run to 100 ms left, past the 250 ms final shot
		{2000, 500, 0, false, false},  // a normal bid
		{280, 500, 150, true, false},  // slow link: 2 x rtt = 300 >= 280
		{750, 500, 0, false, false},   // 750 - 500 = 250, not < 250: the last normal bid
		{749, 500, 0, false, true},    // first skipped ms
		{250, 500, 0, true, false},    // the final shot
		{251, 500, 0, false, true},    //
		{1000, 500, 300, false, true}, // 2 x rtt 600: 1000 - 500 < 600, so a slow link makes only the final shot
	}
	for _, c := range cases {
		f, s := shotPlan(c.left, c.cool, c.rtt, 250)
		if f != c.final || s != c.skip {
			t.Errorf("shotPlan(%d, %d, %v) = %v %v, want %v %v", c.left, c.cool, c.rtt, f, s, c.final, c.skip)
		}
	}
}

func TestShrinkRampTheirs(t *testing.T) { // auction_v2_test.go:28-50
	if shrinkRel(3, 0.5) != 2 || shrinkRel(3, 1) != 3 || shrinkRel(1.5, 0.6) != 1.3 || shrinkRel(0.5, 0.6) != 0.7 {
		t.Error("shrinkRel")
	}
	if dnqRamp(0, 10, 40, 1.0/3, 1) != 1 || math.Abs(dnqRamp(0, 40, 40, 1.0/3, 1)-2) > 1e-9 ||
		dnqRamp(1, 40, 40, 1.0/3, 1) != 1 || dnqRamp(0, 40, 40, 0, 1) != 1 {
		t.Error("dnqRamp")
	}
	// 40 stores, start 13.33: after 26 closed rounds the cap is 1 + (26 - 13.33) / 26.67 = 1.475 x
	if got := dnqRamp(0, 26, 40, 1.0/3, 1); math.Abs(got-1.475) > 1e-9 {
		t.Errorf("dnqRamp mid = %v, want 1.475", got)
	}
}

func TestRivalBudgetCapTheirs(t *testing.T) { // auction_v2_test.go:62-74
	cash := map[string]int64{"Me": 90000, "X": 50000, "Y": 80000, "Full": 99000}
	wins := map[string]int{"Full": 2}
	if c, ok := rivalBudgetCap(cash, wins, 2, "Me"); !ok || c != 80000 {
		t.Errorf("got %d %v, want 80000", c, ok)
	}
	if _, ok := rivalBudgetCap(nil, wins, 2, "Me"); ok {
		t.Error("no data: ok must be false")
	}
	if c, ok := rivalBudgetCap(map[string]int64{"Me": 1, "Full": 5}, wins, 2, "Me"); !ok || c != 0 {
		t.Errorf("no rival can win: got %d %v, want 0 true", c, ok)
	}
}

// Their TestMarketRate (auction_v2_test.go:52-60) on closed rounds: stores a/b/c won by X/Y/Z at 100/300/50 with
// rel 1/2/0.5 -> 100, 150, 100 -> median 100 over 3; our own round and the unsold one do not count.
func TestMarketRateTheirs(t *testing.T) {
	s := newV2(t, "gta67-v2-auc")
	s.relBy = map[int64]float64{1: 1, 2: 2, 3: 0.5, 4: 1}
	o := &core.Obs{Me: "Me", Closed: []core.Round{
		{StoreID: 1, Leader: "X", HighBid: 100}, {StoreID: 2, Leader: "Y", HighBid: 300},
		{StoreID: 3, Leader: "Z", HighBid: 50}, {StoreID: 4, Leader: "Me", HighBid: 999}, {StoreID: 5, Leader: ""}}}
	if rate, n := s.marketRate(o); n != 3 || rate != 100 {
		t.Errorf("got rate=%v n=%d, want 100 over 3", rate, n)
	}
}

// Timing on a hand-built round (10 s rounds, cooldown 500, high 10,000, our ceiling 39,012 as in
// TestMaxBidFirstSlot: the shrunk rel 1.12 still hits BudgetCap). Step = int(10,000 x 0.231242) = 2,312; final
// shot = 10,000 + int(10,000 x 0.082346) + 2,312 = 13,135 (auction.go:91-101).
func TestV2ShotTiming(t *testing.T) {
	cases := []struct {
		left int64
		rtt  float64
		want int64 // 0 = no bid
	}{
		{1000, 0, 12_312},  // a normal step: 1000 - 500 >= 250
		{760, 0, 12_312},   // still a normal step
		{700, 0, 0},        // skipped: its cooldown would run past the final shot (v1 fires 13,135 here)
		{260, 0, 0},        // skipped
		{250, 0, 13_135},   // the final shot
		{40, 0, 13_135},    // still in time by its clock
		{300, 150, 13_135}, // slow link: final at 2 x RTT = 300
		{320, 150, 0},      // and skipped just before it
	}
	for _, c := range cases {
		s := newV2(t, "gta67-v2-auc")
		s.rttMs = c.rtt
		o := auctionObs(c.left, 10_000, "rival")
		got := bids(func() []core.Action { a, _ := s.Act(o); return a }())
		switch {
		case c.want == 0 && len(got) != 0:
			t.Errorf("left %d rtt %v: bid %d, want none", c.left, c.rtt, got[0].Amount)
		case c.want != 0 && (len(got) != 1 || got[0].Amount != c.want):
			t.Errorf("left %d rtt %v: bids %+v, want %d", c.left, c.rtt, got, c.want)
		}
	}
	// v1 at 700 ms left: its last shot (left <= cooldown + 400) is 13,135 (spice.go:262-267)
	s1 := newV2(t, "gta67")
	if got := bids(func() []core.Action { a, _ := s1.Act(auctionObs(700, 10_000, "rival")); return a }()); len(got) != 1 || got[0].Amount != 13_135 {
		t.Errorf("v1 at 700: %+v", got)
	}
}

// A round played through: a step at 1,000 ms left, outbid to 15,000, the final shot at <= 250 ms left
// = 15,000 + 1,235 + 3,468 = 19,703. Cooldown + 10 ms pad (auction.go:111-115); the RTT is learned from the
// result (0.7 / 0.3 EWMA, auction.go:397-406); the wake-ups skip the dead zone.
func TestV2RoundSequence(t *testing.T) {
	s := newV2(t, "gta67-v2-auc")
	o := auctionObs(5000, 10_000, "rival")
	o.Why = core.WhyAuction
	acts, wake := s.Act(o)
	if len(bids(acts)) != 0 {
		t.Fatal("no bid 5 s before close")
	}
	end := o.Open[0].EndsAtMs
	if l := end - wake; l > 1000 || l <= 1000-20 || (wake-s.phase)%20 != 0 {
		t.Fatalf("first wake %d ms before close (phase %d), want the first 20 ms poll in the 1,000 ms window", l, s.phase)
	}
	// the step at the first poll in the window
	o = auctionObs(end-wake, 10_000, "rival")
	o.NowMs, o.Open[0].EndsAtMs = wake, end
	acts, _ = s.Act(o)
	b := bids(acts)
	if len(b) != 1 || b[0].Amount != 12_312 || s.nextBidAt != wake+510 {
		t.Fatalf("step: %+v nextBidAt %d (sent %d)", b, s.nextBidAt, wake)
	}
	// its result 120 ms later: RTT 120; then a rival bids 15,000
	o = auctionObs(end-wake-120, 15_000, "rival")
	o.Why, o.NowMs, o.Open[0].EndsAtMs = core.WhyResults, wake+120, end
	o.Results = []core.Result{{Action: b[0], OK: true}}
	acts, wake2 := s.Act(o)
	if len(bids(acts)) != 0 || s.rttMs != 120 {
		t.Fatalf("after result: rtt %v", s.rttMs)
	}
	// next wake: the final shot at max(250, 2 x 120) = 250 ms before close, not a poll in the dead zone
	if l := end - wake2; l > 250 || l <= 230 {
		t.Fatalf("final-shot wake %d ms before close, want (230, 250]", l)
	}
	o = auctionObs(end-wake2, 15_000, "rival")
	o.NowMs, o.Open[0].EndsAtMs = wake2, end
	acts, _ = s.Act(o)
	if b := bids(acts); len(b) != 1 || b[0].Amount != 19_703 {
		t.Fatalf("final shot: %+v", b)
	}
	// a second result of 200 ms: 0.7 x 120 + 0.3 x 200 = 144
	s.observeRTT(200)
	if math.Abs(s.rttMs-144) > 1e-9 {
		t.Fatalf("rtt %v, want 144", s.rttMs)
	}
}

// The rival-cash cap (auction.go:344-349): the richest rival with a free slot has 20,000 -> our ceiling 20,001
// (their TestMaxBidRivalBudgetCaps: rivals at 40 -> 41). When every rival is full it bids the minimum.
func TestV2RivalCashCap(t *testing.T) {
	s := newV2(t, "gta67-v2-auc")
	o := auctionObs(5000, 0, "")
	o.Why = core.WhyAuction
	o.Teams = []core.Team{{Name: "me", Balance: 100_000}, {Name: "rival", Balance: 20_000}}
	s.Act(o) // reads the leaderboard
	if got := s.maxBid(o, o.Open[0]); got != 20_001 {
		t.Fatalf("ceiling %d, want 20,001", got)
	}
	s2 := newV2(t, "gta67-v2-auc")
	o2 := auctionObs(5000, 0, "")
	o2.Why = core.WhyAuction
	o2.Closed = []core.Round{{ID: 7, StoreID: 3, Leader: "rival", HighBid: 5000}, {ID: 8, StoreID: 4, Leader: "rival", HighBid: 5000}}
	s2.Act(o2)
	if got := s2.maxBid(o2, o2.Open[0]); got != 1 {
		t.Fatalf("every rival full: ceiling %d, want MinBid 1", got)
	}
	// stale by design: a balance change is seen only after 2 s (their refresh, auction.go:36-42)
	o.Teams[1].Balance = 5_000
	o.NowMs += 1500
	s.Act(o)
	if got := s.maxBid(o, o.Open[0]); got != 20_001 {
		t.Fatalf("within 2 s: %d, want the old 20,001", got)
	}
	o.NowMs += 600
	s.Act(o)
	if got := s.maxBid(o, o.Open[0]); got != 5_001 {
		t.Fatalf("after 2 s: %d, want 5,001", got)
	}
}

// The market cap (auction.go:337-343): rounds won by others at 10,000 / 30,000 / 2,000 on stores of rel 1 / 2 /
// 0.5 -> 10,000, 15,000, 4,000 per unit of rel -> median 10,000; cap = 1.3 x 10,000 x rel of the store on sale.
// 12 stores so that 3 closed rounds are < 1/3 (no DNQ ramp, which switches the market cap off) and no DNQ panic.
func TestV2MarketCap(t *testing.T) {
	mk := func() *core.Obs {
		o := auctionObs(5000, 0, "")
		o.Why = core.WhyAuction
		for id := int64(5); id <= 12; id++ {
			o.Stores = append(o.Stores, core.Store{ID: id, Shelf: 300, PublicPrice: -1})
		}
		o.Closed = []core.Round{{ID: 2, StoreID: 2, Leader: "a", HighBid: 10_000},
			{ID: 3, StoreID: 3, Leader: "b", HighBid: 30_000}, {ID: 4, StoreID: 4, Leader: "c", HighBid: 2_000}}
		return o
	}
	s := newV2(t, "gta67-v2-auc")
	s.relBy = map[int64]float64{2: 1, 3: 2, 4: 0.5}
	o := mk()
	s.Act(o) // values store 1 on first sight (auction.go:49-51)
	rel, ok := s.relBy[1]
	if !ok || rel <= 0 {
		t.Fatalf("store 1 not valued: %v", s.relBy)
	}
	want := int64(1.3 * 10_000 * rel)
	if got := s.maxBid(o, o.Open[0]); got != want {
		t.Fatalf("market cap %d, want %d (rel %.4f)", got, want, rel)
	}
	off := newV2(t, "gta67-v2-auc")
	off.p.AucMarket = false
	if got := off.maxBid(mk(), mk().Open[0]); got <= want {
		t.Fatalf("without the market cap the ceiling %d should exceed %d", got, want)
	}
	// the shrink: rel_v2 = 1 + 0.6 x (rel_v1 - 1) on the same state
	v1 := newV2(t, "gta67")
	v1.p.AucShrink = 1
	v1.p.AucMarket = true // records the unshrunk rel
	v1.maxBidFloat(mk(), mk().Open[0])
	if r1 := v1.relBy[1]; math.Abs(rel-(1+0.6*(r1-1))) > 1e-9 {
		t.Fatalf("shrink: v2 rel %v, v1 rel %v", rel, r1)
	}
}

// ---- clod supply (b727769 supply_strategy_test.go) ----

func TestClodHelpersTheirs(t *testing.T) {
	sups := []core.Supplier{{ID: 1, Used: 30}}
	contracts := []core.Contract{
		{ID: 1, SupplierID: 1, Status: core.Active, Qty: 10},
		{ID: 2, SupplierID: 1, Status: core.Queued, Qty: 20},
		{ID: 3, SupplierID: 1, Status: core.Active, Qty: 20},
	}
	if got := releasedCapacity(sups, contracts, map[int64]bool{1: true, 2: true}); got[0].Used != 20 || sups[0].Used != 30 {
		t.Errorf("releasedCapacity: %d (original %d)", got[0].Used, sups[0].Used)
	}
	rs := []core.Supplier{{ID: 1, Capacity: 100, Used: 50}}
	rush, obs := supplierRush(rs, nil, .25)
	if !rush[1] || obs[1] != 50 {
		t.Errorf("rush %v obs %v", rush, obs)
	}
	if rush, _ = supplierRush(rs, obs, .25); rush[1] {
		t.Error("steady utilization is no new rush")
	}
	if rushOffer(20, 35, true, .5) != 22 || rushOffer(20, 100, false, .5) != 20 || rushOffer(20, 100, true, .5) != 30 ||
		rushOffer(20, 0, true, .5) != 20 {
		t.Error("rushOffer")
	}
	for _, c := range []struct {
		sub, live int
		ticks     int64
		want      int
	}{{0, 0, 500, 5}, {2499, 0, 500, 1}, {2500, 0, 1, 0}, {0, 127, 100, 1}, {0, 128, 100, 0}} {
		if got := contractSlots(.5, c.sub, c.live, c.ticks); got != c.want {
			t.Errorf("contractSlots(.5, %d, %d, %d) = %d, want %d", c.sub, c.live, c.ticks, got, c.want)
		}
	}
	if contractSlots(0, 99999, 999, 1) != math.MaxInt {
		t.Error("contractSlots off")
	}
	hc := []core.Contract{
		{ID: 1, StoreID: 1, Status: core.Active, Qty: 10, EndTick: 12},
		{ID: 2, StoreID: 1, Status: core.Queued, Qty: 10, EndTick: 12},
		{ID: 3, StoreID: 1, Status: core.Active, Qty: 100, EndTick: 20},
	}
	// 100 - 20 - 10 x 2 - 10 x 1 - 5 x 2 (pending: first 12, last 13) = 40; contract 3 is cancelled
	if got := deliveryHeadroom(hc, []sub{{store: 1, qty: 5, dur: 3, tick: 10}}, map[int64]bool{3: true}, 1, 100, 20, 10, 30); got != 40 {
		t.Errorf("deliveryHeadroom = %d, want 40", got)
	}
}

// Their TestOrderStockSplitsAndProtectsShelf (supply_strategy_test.go:89-119) with Default() params (QueueOverbid 0),
// split + protect + budget 0.5: shelf 40, D 8, T 50, t 1, forecast 30 -> target 30 + (0.5 x 30)/3 = 35 = need,
// dur 8, room 40. Supplier 1 (20, 3 free): 3 x 8 (room 40 - 21 = 19); supplier 2 (25): min(32, 19/2) = 9 for
// min(8, 19/9 + 1) = 3 ticks. Deliveries 3 x 7 + 9 x 2 = 39 <= 40; both slots used.
func TestClodOrderStockTheirs(t *testing.T) {
	s := build("t", defaults(), 1)
	s.p.SupSplitOrders, s.p.SupProtectShelf, s.p.SupContractBudget = true, true, .5
	sups := []core.Supplier{{ID: 1, Price: 20, Capacity: 20, Used: 17}, {ID: 2, Price: 25, Capacity: 100}}
	sup := &supplyTick{cash: 100_000, ordered: map[int64]int{}, queuedAt: map[int64]bool{}, rushing: map[int64]bool{}, slots: 2}
	acts := s.orderStock(1, 35, 8, 40, 1, sups, sup)
	if len(acts) != 2 || sup.slots != 0 {
		t.Fatalf("got %+v, slots %d", acts, sup.slots)
	}
	a, b := acts[0], acts[1]
	if a.Supplier != 1 || a.Qty != 3 || a.Dur != 8 || a.Price != 20 || b.Supplier != 2 || b.Qty != 9 || b.Dur != 3 || b.Price != 25 {
		t.Fatalf("wrong split: %+v / %+v", a, b)
	}
	if a.Qty*(a.Dur-1)+b.Qty*(b.Dur-1) > 40 {
		t.Fatal("over the shelf")
	}
	// all clod flags off: the a34e81f loop, one 35 x 8 contract at supplier 2 (supplier 1 lacks room for 35)
	s0 := build("t", Defaults(), 1)
	sup0 := &supplyTick{cash: 100_000, ordered: map[int64]int{}, queuedAt: map[int64]bool{}, rushing: map[int64]bool{}, slots: math.MaxInt}
	if acts := s0.orderStock(1, 35, 8, 40, 1, sups, sup0); len(acts) != 1 || acts[0].Supplier != 2 || acts[0].Qty != 35 || acts[0].Dur != 8 {
		t.Fatalf("flags off: %+v", acts)
	}
}

// A contested supplier with SupRushPremium 0.5 and a retail price of 40: offer min(ceil(20 x 1.5), 39 x 2 / 3) = 26;
// a quiet one gets list price and SupQuietDuration x D.
func TestClodRushOfferInLoop(t *testing.T) {
	s := build("t", defaults(), 1)
	s.p.SupRushPremium, s.p.SupQuietDuration = 0.5, 0.5
	s.lastPrice[1] = 40
	sups := []core.Supplier{{ID: 1, Price: 20, Capacity: 1000}}
	sup := &supplyTick{cash: 100_000, ordered: map[int64]int{}, queuedAt: map[int64]bool{}, rushing: map[int64]bool{1: true}, slots: math.MaxInt, premium: 0.5}
	if acts := s.orderStock(1, 30, 8, 1000, 1, sups, sup); len(acts) != 1 || acts[0].Price != 26 || acts[0].Dur != 8 {
		t.Fatalf("contested: %+v", acts)
	}
	sup.rushing = map[int64]bool{}
	sup.ordered = map[int64]int{}
	if acts := s.orderStock(1, 30, 8, 1000, 1, sups, sup); len(acts) != 1 || acts[0].Price != 20 || acts[0].Dur != 4 {
		t.Fatalf("quiet: %+v", acts)
	}
}
