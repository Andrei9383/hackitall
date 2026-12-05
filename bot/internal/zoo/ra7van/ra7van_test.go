package ra7van

import (
	"fmt"
	"math"
	"testing"

	"hackitall/bot/internal/core"
)

// Expected numbers are their formulas evaluated by hand (Python arithmetic, the same float operations), from
// spicebot/spicebot/auction.py:236-313 (reserve_needed, decide), 127-201 (weights, value, marginal_values),
// pricing.py:127-143 (endgame), model.py:133-224 (simulate) at ccc7270. Their code was not run.

const me = "ra7van-1"

// auctionObs: n stores, store i alone in zone i (population 100 + 10 i), shelf 500; suppliers at 18 and 24
// (W = 21, R = 63); 20 teams with 100,000 each; the round of `cur` opened `sinceOpen` ms ago (10 s rounds).
func auctionObs(n int, cur int64, sinceOpen int64) *core.Obs {
	const ends = 2_000_000
	o := &core.Obs{Why: core.WhyAuction, Phase: core.Auction, NowMs: ends - 10_000 + sinceOpen, Me: me,
		Balance: 100_000, Set: core.Settings{StartingBalance: 100_000, RoundSeconds: 10, BidCooldownMs: 500,
			MaxStores: 2, MinBid: 1, MaxBid: 1_000_000}}
	for i := 1; i <= n; i++ {
		o.Zones = append(o.Zones, core.Zone{ID: int64(i), Population: 100 + 10*i, Stores: []int64{int64(i)}})
		o.Stores = append(o.Stores, core.Store{ID: int64(i), Shelf: 500, Zones: []int64{int64(i)}, ZonesKnown: true,
			Rating: 3, PublicPrice: -1})
	}
	o.Suppliers = []core.Supplier{{ID: 1, Price: 18, Capacity: 5000, Queued: -1}, {ID: 2, Price: 24, Capacity: 5000, Queued: -1}}
	o.Teams = append(o.Teams, core.Team{Name: me, Balance: 100_000})
	for r := 1; r <= 19; r++ {
		o.Teams = append(o.Teams, core.Team{Name: fmt.Sprintf("rival-%d", r), Balance: 100_000})
	}
	o.Open = []core.Round{{ID: 1000 + cur, StoreID: cur, EndsAtMs: ends, Open: true}}
	return o
}

func newTestBot(t *testing.T, name, params string) *bot {
	t.Helper()
	var raw []byte
	if params != "" {
		raw = []byte(params)
	}
	s, err := core.New(name, raw, 1)
	if err != nil {
		t.Fatal(err)
	}
	return s.(*bot)
}

func TestDecide(t *testing.T) {
	// reserve: avg customers 305, p* = 40.5, demand 305 x 1.5 x (1 - 40.5/63) x 1.3 = 212.4 -> per store
	// max(6000, int(212.4 x 18 x 10)) = 38,233; free = 100,000 - 2 x 38,233 = 23,534.
	// values = populations; others 490..110; slots 38, scarcity 38/39; alt = others[19] = 300; ratio 5/3.
	// share 0.55 + 0.2 x 0.667 = 0.683 -> cash cap int(23,534 x 0.683) = 16,081 = cap (ratio > 1, rivals 100k);
	// comp = min(1, 0.35 + 0.974) = 1 -> amount int(16,081 x 0.85) = 13,668.
	b := newTestBot(t, "ra7van", "")
	o := auctionObs(40, 40, 30)
	b.w.load(o)
	b.auc.refreshBalances()
	if got := b.auc.reserveNeeded(1); got != 38_233 {
		t.Errorf("reserve per store %d, want 38,233", got)
	}
	pl := b.auc.decide(o.Open[0])
	if pl == nil || pl.cap != 16_081 || pl.amount != 13_668 {
		t.Fatalf("plan %+v, want cap 16,081 amount 13,668", pl)
	}
	// store 1 (value 110, ratio 110/300 = 0.37 < 0.6): skipped.
	o1 := auctionObs(40, 1, 30)
	b.w.load(o1)
	if pl := b.auc.decide(o1.Open[0]); pl != nil {
		t.Errorf("weak store planned: %+v", pl)
	}
	// share +0.1 (ra7van-share65): share 0.783 -> int(23,534 x 0.7833) = 18,434, amount int(x 0.85) = 15,668.
	b2 := newTestBot(t, "ra7van-share65", "")
	b2.w.load(o)
	b2.auc.refreshBalances()
	if pl := b2.auc.decide(o.Open[0]); pl == nil || pl.cap != int64(float64(23_534)*math.Min(0.85, 0.65+0.2*(500.0/300-1))) {
		t.Errorf("share65 plan %+v", pl)
	}
}

func TestPairCompletion(t *testing.T) {
	// zone 1 holds stores 1 and 2 (population 1,000). Owning store 1 alone: share 1/2, rival weight 1 -> factor 0.6
	// -> 300; both: monopoly -> 1,000. Synergy 1,000 - 300 - 300 = 400, bonus 0.45 x 400 = 180 -> 480.
	b := newTestBot(t, "ra7van", "")
	o := auctionObs(40, 1, 30)
	o.Zones[0].Population = 1000
	o.Zones[0].Stores = []int64{1, 2}
	o.Zones[1].Stores = nil
	o.Zones[1].Population = 0
	o.Stores[1].Zones = []int64{1}
	b.w.load(o)
	b.auc.refreshBalances()
	if got := b.auc.marginalValues(1)[1]; math.Abs(got-480) > 1e-9 {
		t.Errorf("marginal value %v, want 480", got)
	}
}

func TestSnipeTiming(t *testing.T) {
	// First sight 30 ms after the round opened: clock offset 30. Send at ends + 30 - RTT 50 - margin 260.
	b := newTestBot(t, "ra7van", "")
	o := auctionObs(40, 40, 30)
	acts, wake := b.Act(o)
	if len(acts) != 0 || wake != 2_000_000-280 {
		t.Fatalf("first call: %+v wake %d, want none and %d", acts, wake, 2_000_000-280)
	}
	o.Why, o.NowMs = core.WhyTimer, wake
	acts, _ = b.Act(o)
	if len(acts) != 1 || acts[0].Kind != core.Bid || acts[0].Amount != 13_668 || acts[0].Round != 1040 {
		t.Fatalf("snipe: %+v, want one bid of 13,668 on round 1040", acts)
	}
	// BID_TOO_LOW with 230 ms left < cooldown 500 + RTT 50 + 60: no second attempt.
	o.Why, o.NowMs = core.WhyResults, wake+50
	o.Results = []core.Result{{Action: acts[0], Code: "BID_TOO_LOW"}}
	o.Open[0].HighBid, o.Open[0].Leader = 20_000, "rival-3"
	if acts, wake := b.Act(o); len(acts) != 0 || wake != 0 {
		t.Fatalf("after BID_TOO_LOW: %+v wake %d", acts, wake)
	}
}

func TestEndgamePrice(t *testing.T) {
	// One store alone in a zone of 100 (pool 150), R = 63; unit cost = 19 x 10 / 9 = 21.11 (one ACTIVE contract of
	// 10 ticks); tick 490 of an estimated [500, 509] game: not the last tick, so max (p - 21.11) x willing(p):
	// p = 43 (willing 48, 1,050.7).
	b := newTestBot(t, "ra7van", "")
	o := auctionObs(1, 1, 30)
	o.Phase, o.Tick = core.Playing, 490
	o.Zones[0].Population = 100
	o.Stores[0].Owner = me
	o.Mine = []core.MyStore{{ID: 1, Stock: 100, Shelf: 500, Rating: 3, Price: 50}}
	o.Contracts = []core.Contract{{ID: 9, SupplierID: 1, StoreID: 1, Qty: 10, Price: 19, Duration: 10, StartTick: 485,
		EndTick: 494, Status: core.Active}}
	b.w.load(o)
	b.sup.pLo, b.sup.pHi = 500, 509
	if u := b.sup.unitCost(); math.Abs(u-190.0/9) > 1e-9 {
		t.Fatalf("unit cost %v", u)
	}
	if p := b.pr.endgamePrice(1, 100, b.sup.unitCost(), b.est.reservation(), 19, b.w.currentRatings()); p != 43 {
		t.Errorf("endgame price %d, want 43", p)
	}
}

func TestSimulateOneTick(t *testing.T) {
	// zone of 100, two stores rated 3: 50 customers, pool 75 each. Ours at 40 (cost 20): willing
	// round(75 x (1 - 40/63)) = 27, profit 540; rival at 50: 15 units, 750. Zone average 1,830/42 = 43.571:
	// our rating + (43.571 - 40)/43.571 x 0.05 + fulfillment (1 - 0.8) x 0.02 = 3.008098.
	stores := []simStore{
		{sid: 1, zones: []int{0}, rating: 3, price: 40, fill: 1, ours: true, unitCost: 20},
		{sid: 2, zones: []int{0}, rating: 3, price: 50, fill: 1},
	}
	var w simWork
	simulate(stores, []int{100}, 1.5, 63, 1, 0, nil, nil, &w)
	if w.profit[0] != 540 || w.profit[1] != 750 {
		t.Errorf("profits %v, want 540 750", w.profit)
	}
	avg := 1830.0 / 42
	want := 3 + (avg-40)/avg*0.05 + 0.2*0.02
	if math.Abs(w.st[0].rating-want) > 1e-12 {
		t.Errorf("rating %v, want %v", w.st[0].rating, want)
	}
}

func TestPresets(t *testing.T) {
	if b := newTestBot(t, "ra7van-r2", ""); !b.p.RivalBidModel || b.p.BidAggressiveness != 1 {
		t.Errorf("r2: %+v", b.p)
	}
	for name, ms := range map[string]float64{"ra7van-snipe150": 150, "ra7van-snipe400": 400, "ra7van": 260} {
		if b := newTestBot(t, name, ""); b.p.SnipeMarginMs != ms {
			t.Errorf("%s margin %v", name, b.p.SnipeMarginMs)
		}
	}
	if _, err := core.New("ra7van", []byte(`{"NoSuchKnob":1}`), 1); err == nil {
		t.Error("unknown field accepted")
	}
}

// ra7van-v2 (card #118), their formulas at 4847a8f evaluated by hand.
func TestDecideV2(t *testing.T) {
	// reserve per store max(int(0.06 x 100,000), 38,233) = 38,233, whole reserve capped at 0.35 x 100,000 = 35,000:
	// free = 65,000. Valuation v2 on single-store zones = population (shelf cap 500 / (1.5 x 45/126) = 933 > pop).
	// cash cap int(65,000 x 0.6833); patience threshold 0.6 + 0.5 = 1.1 < ratio 5/3; arbitrage: store 40 is top
	// by value and by consensus (pop percentile) -> x 1.0; smart amount: rivals' prior 0.6 x 1.15 x 100,000 =
	// 69,000 + 1 > cap -> amount = cap.
	b := newTestBot(t, "ra7van-v2", "")
	o := auctionObs(40, 40, 30)
	b.w.load(o)
	b.auc.refreshBalances()
	if got := b.auc.reserveNeeded(2); got != 35_000 {
		t.Errorf("reserve %d, want 35,000", got)
	}
	want := int64(float64(65_000) * math.Min(0.85, 0.55+0.2*(500.0/300-1)))
	pl := b.auc.decide(o.Open[0])
	if pl == nil || pl.cap != want || pl.amount != want {
		t.Fatalf("plan %+v, want cap = amount = %d", pl, want)
	}
	// store 1 (ratio 0.37): skipped early; after 40 % of the auction with no store it is a must-win.
	o1 := auctionObs(40, 1, 30)
	b.w.load(o1)
	if pl := b.auc.decide(o1.Open[0]); pl != nil {
		t.Errorf("weak store planned early: %+v", pl)
	}
	for i := int64(24); i < 40; i++ {
		o1.Closed = append(o1.Closed, core.Round{ID: 1000 + i, StoreID: i, Outcome: "HIGH_BIDDER", Winner: "rival-1"})
	}
	b.w.load(o1)
	if pl := b.auc.decide(o1.Open[0]); pl == nil {
		t.Errorf("urgent: no plan for the weak store after 40 %% of the auction")
	}
}

func TestV2Pieces(t *testing.T) {
	if got := percentile(5, []float64{1, 5, 5, 9}); got != 0.5 {
		t.Errorf("percentile %v", got)
	}
	b := newTestBot(t, "ra7van-v2", "")
	o := auctionObs(4, 1, 30)
	o.Zones = []core.Zone{{ID: 1, Population: 100, Stores: []int64{1, 2}}, {ID: 2, Population: 100}}
	for i := range o.Stores {
		o.Stores[i].Zones = nil
	}
	o.Stores[0].Zones, o.Stores[1].Zones = []int64{1}, []int64{1}
	b.w.load(o)
	// coverage 2/4; known stores have 1 zone each -> expected members 4 x 1 / 2 = 2 per zone.
	if h1, h2 := b.auc.hiddenWeight(1), b.auc.hiddenWeight(2); h1 != 0 || h2 != 2 {
		t.Errorf("hidden weights %v %v, want 0 2", h1, h2)
	}
	// premium 4 % of the listed price, at least 1 (Python round: 0.72 -> 1, 2.0 -> 2); cash floor 2 % of 100,000.
	b.w.sups = []core.Supplier{{ID: 1, Price: 18, Capacity: 5000}, {ID: 2, Price: 50, Capacity: 5000}}
	if pk := b.sup.chooseSuppliers(10, true, 0); len(pk) == 0 || pk[0].offered != 19 {
		t.Errorf("opening pick %+v, want offer 19", pk)
	}
	if got := b.sup.minCash(); got != 2_000 {
		t.Errorf("min cash %d", got)
	}
}
