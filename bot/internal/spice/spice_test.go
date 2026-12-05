package spice

import (
	"encoding/json"
	"fmt"
	"math"
	"os"
	"reflect"
	"testing"

	"hackitall/bot/internal/core"
)

// world is a small map: zone A (400 people: stores 1-4), zone B (300: stores 4-6); store 4 serves both.
// Three drills at 18 / 22 / 26: the average is 22, so the default reservation price is 66.
func world() *core.Obs {
	o := &core.Obs{
		Why: core.WhyTick, Phase: core.Playing, Me: "us", Balance: 100_000, NowMs: 1_000_000,
		Set: core.Settings{StartingBalance: 100_000, RoundSeconds: 10, BidCooldownMs: 500, MaxStores: 2,
			MinBid: 1, MaxBid: 1_000_000},
		Zones: []core.Zone{
			{ID: 1, Name: "A", Population: 400, Stores: []int64{1, 2, 3, 4}},
			{ID: 2, Name: "B", Population: 300, Stores: []int64{4, 5, 6}},
		},
		Suppliers: []core.Supplier{
			{ID: 1, Name: "cheap", Price: 18, Capacity: 600, Queued: -1},
			{ID: 2, Name: "mid", Price: 22, Capacity: 700, Queued: -1},
			{ID: 3, Name: "dear", Price: 26, Capacity: 700, Queued: -1},
		},
		Teams: []core.Team{{Name: "us", Balance: 100_000}, {Name: "r1", Balance: 100_000},
			{Name: "r2", Balance: 100_000}, {Name: "r3", Balance: 100_000}},
	}
	for id := int64(1); id <= 6; id++ {
		zs := []int64{1}
		if id >= 5 {
			zs = []int64{2}
		}
		if id == 4 {
			zs = []int64{1, 2}
		}
		o.Stores = append(o.Stores, core.Store{ID: id, Name: "s", Shelf: 300, Zones: zs, ZonesKnown: true,
			Rating: 3, PublicPrice: -1})
	}
	return o
}

// own gives us a store (and rivals the others listed), with its private state.
func own(o *core.Obs, id int64, stock int, price int64, rivalStores ...int64) {
	o.Stores[id-1].Owner = "us"
	o.Mine = append(o.Mine, core.MyStore{ID: id, Stock: stock, Shelf: 300, Rating: o.Stores[id-1].Rating, Price: price})
	o.Teams[0].Stores++
	for i, r := range rivalStores {
		o.Stores[r-1].Owner = o.Teams[1+i%3].Name
		o.Teams[1+i%3].Stores++
	}
}

func mustNew(t *testing.T, params string) *Spice {
	t.Helper()
	var raw json.RawMessage
	if params != "" {
		raw = json.RawMessage(params)
	}
	s, err := New(raw, 1)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

// kinds lists the actions of one kind, leaving out the tick-0 penalty probe (card #56: never supply; its own
// tests read the raw actions).
func kinds(acts []core.Action, k core.Kind) []core.Action {
	var out []core.Action
	for _, a := range acts {
		if a.Kind == k && a.Tag != penProbeTag {
			out = append(out, a)
		}
	}
	return out
}

func TestParamsAndRegistry(t *testing.T) {
	if _, err := core.New("spice", nil, 1); err != nil {
		t.Fatalf("Factory(nil): %v", err)
	}
	if _, err := core.New("spice", json.RawMessage(`{}`), 1); err != nil {
		t.Fatalf("Factory({}): %v", err)
	}
	if _, err := core.New("spice", json.RawMessage(`{"alpah": 0.4}`), 1); err == nil {
		t.Fatal("an unknown field must be an error")
	}
	s := mustNew(t, `{"alpha": 0.25}`)
	if s.p.Alpha != 0.25 || s.p.SnipeLeadMs != DefaultParams().SnipeLeadMs {
		t.Fatalf("override on top of defaults: %+v", s.p)
	}
	raw, err := os.ReadFile("../../params/default.json")
	if err != nil {
		t.Fatal(err)
	}
	p, err := ParseParams(raw)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(p, DefaultParams()) {
		t.Fatal("bot/params/default.json differs from DefaultParams()")
	}
	var fields map[string]any
	_ = json.Unmarshal(raw, &fields)
	if n := reflect.TypeOf(Params{}).NumField(); len(fields) != n {
		t.Fatalf("default.json has %d fields, Params has %d", len(fields), n)
	}
}

// Missing data must never panic and never produce an action out of nothing.
func TestNoPanicOnMissingData(t *testing.T) {
	for _, ph := range []core.Phase{core.Lobby, core.Auction, core.Playing, core.Finished} {
		s := mustNew(t, "")
		for _, o := range []*core.Obs{
			nil,
			{Phase: ph},
			{Phase: ph, Me: "us", Open: []core.Round{{ID: 1, StoreID: 9, Open: true}}},
			{Phase: ph, Me: "us", Mine: []core.MyStore{{ID: 7, Price: -1}}},
			{Phase: ph, Me: "us", Stores: []core.Store{{ID: 7, Owner: "us"}}, Mine: []core.MyStore{{ID: 7, Price: -1}},
				Contracts: []core.Contract{{ID: 1, StoreID: 7, Status: core.Active}}},
		} {
			s.Act(o)
		}
		if s.rep["panics"] != 0 {
			t.Fatalf("phase %s: %v panics recovered", ph, s.rep["panics"])
		}
	}
}

func TestModelNumbers(t *testing.T) {
	s := mustNew(t, "")
	o := world()
	own(o, 1, 0, -1, 2, 3, 4)
	ix := newIndex(o)
	if r := s.m.reservation(ix); r != 66 {
		t.Fatalf("reservation = %v", r)
	}
	// Unknown cap: fallback duration 5 with the cancel at endTick-1: (5-1.6)/(5-2) of (18+1).
	if c := s.m.unitCost(ix); math.Abs(c-19*3.4/3) > 1e-9 {
		t.Fatalf("unit cost = %v", c)
	}
	if f := mustNew(t, `{"cancelLast": false}`).m.costFactor(5); f != 1.25 {
		t.Fatalf("D/(D-1) = %v", f)
	}
	per, total, dCdr, riv := s.m.customers(ix, &o.Stores[0], 3)
	if total != 100 || len(per) != 1 || riv != 3 {
		t.Fatalf("customers = %v %v rivals %d", per, total, riv)
	}
	if want := 400.0 * 9 / 144; math.Abs(dCdr-want) > 1e-9 {
		t.Fatalf("dC/dr = %v want %v", dCdr, want)
	}
	// The two-zone store is worth more than a one-zone store of the same zone.
	closed := map[int64]bool{}
	if v1, v4 := s.m.storeValue(ix, &o.Stores[0], closed), s.m.storeValue(ix, &o.Stores[3], closed); v4 <= v1 || v1 <= 0 {
		t.Fatalf("V(one zone) = %v, V(two zones) = %v", v1, v4)
	}
	// Game length: hint, else 10 x the duration cap, else the default.
	if n, known := s.m.totalTicks(o); n != 50 || known {
		t.Fatalf("default ticks = %d %v", n, known)
	}
	o.Set.MaxContractDur = 30
	if n, known := s.m.totalTicks(o); n != 300 || known {
		t.Fatalf("ticks from the cap = %d %v", n, known)
	}
	o.Set.PlayingTicks = 120
	if n, known := s.m.totalTicks(o); n != 120 || !known {
		t.Fatalf("ticks from the hint = %d %v", n, known)
	}
}

// The model recovers a changed demand per customer and elasticity from sales at two prices, and the zone
// average price from our own rating change.
func TestCalibration(t *testing.T) {
	s := mustNew(t, "")
	o := world()
	own(o, 1, 500, 40, 2, 3, 4)
	ix := newIndex(o)
	const trueDpc, trueRes = 2.0, 88.0 // k = 4
	tr := s.m.track(1)
	for i, price := range []int64{40, 50, 44} {
		tr.havePrev, tr.prevStock, tr.dueNext, tr.priceNext, tr.prevRating = true, 500, 0, price, 3
		tr.custNext, tr.rivalsNext = []zc{{1, 100}}, 3
		sold := core.WillingDemand(100, trueDpc, price, trueRes)
		// rating: served everyone (+0.004) and the zone average is 44.
		rating := 3 + 0.004 + 0.05*(44-float64(price))/44
		gotSold, destroyed, out := s.m.observe(ix, 1, 500-sold, 300+500, rating, 1000)
		if gotSold != sold || destroyed != 0 || out {
			t.Fatalf("tick %d: sold %d (want %d) destroyed %d stockout %v", i, gotSold, sold, destroyed, out)
		}
	}
	if !s.m.calibrated || math.Abs(s.m.dpc-trueDpc) > 0.05 || math.Abs(s.m.resv-trueRes) > 2 {
		t.Fatalf("calibrated=%v dpc=%v reservation=%v", s.m.calibrated, s.m.dpc, s.m.resv)
	}
	if math.Abs(tr.avg-44) > 0.5 {
		t.Fatalf("zone average = %v, want 44", tr.avg)
	}
}

func TestSalesAndOverflowAccounting(t *testing.T) {
	s := mustNew(t, "")
	o := world()
	own(o, 1, 0, 45, 2)
	ix := newIndex(o)
	tr := s.m.track(1)
	tr.havePrev, tr.prevStock, tr.dueNext, tr.priceNext, tr.prevRating = true, 280, 60, 45, 3
	tr.custNext = []zc{{1, 200}}
	// shelf 300: 40 of the 340 units are destroyed; the shelf ends empty, so 300 were sold and demand was higher.
	sold, destroyed, out := s.m.observe(ix, 1, 0, 300, 2.99, 66)
	if sold != 300 || destroyed != 40 || out {
		// willing at 45 for 200 customers is 95: selling 300 cannot be a stockout
		t.Fatalf("sold %d destroyed %d stockout %v", sold, destroyed, out)
	}
	tr.prevStock, tr.dueNext = 50, 0
	if sold, _, out := s.m.observe(ix, 1, 0, 300, 2.98, 66); sold != 50 || !out {
		t.Fatalf("sold %d stockout %v: 50 units against a willing demand of 95 is a stockout", sold, out)
	}
}

// ---- auction ----

func auctionWorld() *core.Obs {
	o := world()
	o.Phase, o.Why = core.Auction, core.WhyAuction
	o.Open = []core.Round{{ID: 10, StoreID: 4, HighBid: 0, EndsAtMs: o.NowMs + 10_000, Open: true}}
	return o
}

func TestAuctionWaitsThenBidsLateWithinCap(t *testing.T) {
	// Card #131's rule off: the store on sale is the best of this world (rho > 1.25), so its first snipe would fire
	// domFirstLeadMs early (tested in auction_dominant_test.go). Here: main's snipe time and cap.
	for _, params := range []string{"{" + domOff + "}", "{" + domOff + ", " + v2Off[1:]} {
		testAuctionWaitsThenBidsLateWithinCap(t, params)
	}
}

func testAuctionWaitsThenBidsLateWithinCap(t *testing.T, params string) {
	s := mustNew(t, params)
	o := auctionWorld()
	acts, wake := s.Act(o)
	if len(acts) != 0 || wake != o.Open[0].EndsAtMs-s.effectiveSnipeLead(o, cooldownMs(o)) {
		t.Fatalf("early in the round: acts=%v wake=%d", acts, wake)
	}
	// The timer is returned on every call.
	if _, w2 := s.Act(o); w2 != wake {
		t.Fatalf("wake must be repeated: %d vs %d", w2, wake)
	}
	o.Why, o.NowMs = core.WhyTimer, wake
	o.Open[0].HighBid, o.Open[0].Leader = 500, "r1"
	ix := newIndex(o)
	v := s.auctionView(o, ix)
	cap := s.bidCap(o, ix, &v, &o.Open[0]) // before our bid is pending (it would count as committed)
	acts, _ = s.Act(o)
	bids := kinds(acts, core.Bid)
	if len(bids) != 1 || bids[0].Round != 10 {
		t.Fatalf("at the snipe time: %v", acts)
	}
	wc := s.m.workingCapital(ix)
	if bids[0].Amount <= 500 || bids[0].Amount > cap || wc <= 0 || cap > o.Balance-wc {
		t.Fatalf("bid %d, cap %d, working capital %d", bids[0].Amount, cap, wc)
	}
	// Pending: no second bid on the round, whatever is called.
	o.Why = core.WhyAuction
	if acts, _ := s.Act(o); len(kinds(acts, core.Bid)) != 0 {
		t.Fatalf("stacked a bid on a pending one: %v", acts)
	}
}

func TestAuctionCapNeverAboveCashMinusWorkingCapital(t *testing.T) {
	for _, tc := range []struct {
		name    string
		balance int64
		ticks   int
		alpha   string
	}{
		{"rich short game", 100_000, 50, "0.5"},
		{"long game, value far above cash", 100_000, 1800, "1"},
		{"poor", 3_000, 300, "1"},
	} {
		for _, extra := range []string{"", `, "hiddenWindowSnipe": false, "auctionShelfCap": false, "auctionOptV2": false`} {
			s := mustNew(t, `{"alpha": `+tc.alpha+extra+`}`)
			o := auctionWorld()
			o.Balance, o.Set.PlayingTicks = tc.balance, tc.ticks
			o.Teams[0].Balance = tc.balance
			ix := newIndex(o)
			v := s.auctionView(o, ix)
			if v.desperate {
				t.Fatalf("%s: not desperate with 5 stores to come", tc.name)
			}
			cap, wc := s.bidCap(o, ix, &v, &o.Open[0]), s.m.workingCapital(ix)
			if cap < 0 || (cap > 0 && cap > tc.balance-wc) {
				t.Errorf("%s%s: cap %d with balance %d and working capital %d", tc.name, extra, cap, tc.balance, wc)
			}
		}
	}
}

func TestAuctionDoesNotBidWhenLeadingOrFull(t *testing.T) {
	s := mustNew(t, "")
	o := auctionWorld()
	o.NowMs = o.Open[0].EndsAtMs - 100
	o.Open[0].HighBid, o.Open[0].Leader = 700, "us"
	if acts, _ := s.Act(o); len(kinds(acts, core.Bid)) != 0 {
		t.Fatalf("bid while leading: %v", acts)
	}
	o = auctionWorld()
	o.NowMs = o.Open[0].EndsAtMs - 100
	own(o, 1, 0, 200)
	own(o, 2, 0, 200)
	if acts, _ := s.Act(o); len(kinds(acts, core.Bid)) != 0 {
		t.Fatalf("bid with every slot filled: %v", acts)
	}
}

func TestAuctionUsesRivalsPublicCashAndSlots(t *testing.T) {
	// Every rival is full: the minimum valid bid wins.
	s := mustNew(t, "")
	o := auctionWorld()
	o.NowMs = o.Open[0].EndsAtMs - 100
	for i := 1; i < len(o.Teams); i++ {
		o.Teams[i].Stores = 2
	}
	acts, _ := s.Act(o)
	if b := kinds(acts, core.Bid); len(b) != 1 || b[0].Amount != 1 {
		t.Fatalf("no eligible rival: %v", acts)
	}
	// The richest rival with a free slot has 900: never bid above 901 (v2: and bid it, the store is worth more).
	s = mustNew(t, `{"snipeShade": 1}`)
	o = auctionWorld()
	o.NowMs = o.Open[0].EndsAtMs - 100
	o.Teams[1].Balance, o.Teams[2].Balance, o.Teams[3].Balance = 900, 400, 50_000
	o.Teams[3].Stores = 2
	acts, _ = s.Act(o)
	if b := kinds(acts, core.Bid); len(b) != 1 || b[0].Amount != 901 {
		t.Fatalf("rivals' cash bound (v2): %v", acts)
	}
	s = mustNew(t, `{"snipeShade": 1, "auctionOptV2": false}`)
	o = auctionWorld()
	o.NowMs = o.Open[0].EndsAtMs - 100
	o.Teams[1].Balance, o.Teams[2].Balance, o.Teams[3].Balance = 900, 400, 50_000
	o.Teams[3].Stores = 2
	acts, _ = s.Act(o)
	if b := kinds(acts, core.Bid); len(b) != 1 || b[0].Amount != 901 {
		t.Fatalf("rivals' cash bound: %v", acts)
	}
}

func TestAuctionNeverDNQ(t *testing.T) {
	s := mustNew(t, "")
	o := auctionWorld()
	// Stores 1-3 sold to rivals, 4 on sale, 5 and 6 to come: no store yet and few chances left.
	for i, id := range []int64{1, 2, 3} {
		o.Stores[id-1].Owner = o.Teams[1+i].Name
		o.Teams[1+i].Stores = 1
		o.Closed = append(o.Closed, core.Round{ID: id, StoreID: id, Winner: o.Teams[1+i].Name})
	}
	o.Open[0].HighBid, o.Open[0].Leader = 30_000, "r1"
	acts, _ := s.Act(o) // long before the deadline: rival already bid, must go full cap immediately (no half-cap sniper trap)
	b := kinds(acts, core.Bid)
	wc := s.m.workingCapital(newIndex(o))
	wantCap := o.Balance - wc
	if len(b) != 1 || b[0].Amount != wantCap {
		t.Fatalf("desperate with rival bid: want immediate all-in %d, got %v", wantCap, acts)
	}
	// If uncontested early in a desperate round with stores still to come, wait for retry-safe window then bid full cap.
	s2 := mustNew(t, "")
	o2 := auctionWorld()
	for i, id := range []int64{1, 2, 3} {
		o2.Stores[id-1].Owner = o2.Teams[1+i].Name
		o2.Teams[1+i].Stores = 1
		o2.Closed = append(o2.Closed, core.Round{ID: id, StoreID: id, Winner: o2.Teams[1+i].Name})
	}
	acts2, wake2 := s2.Act(o2)
	if len(kinds(acts2, core.Bid)) != 0 || wake2 <= o2.NowMs {
		t.Fatalf("desperate uncontested with stores left: want wait for retry-safe window, got acts=%v wake=%d", acts2, wake2)
	}
	o2.Why, o2.NowMs = core.WhyTimer, wake2
	acts2, _ = s2.Act(o2)
	if b2 := kinds(acts2, core.Bid); len(b2) != 1 || b2[0].Amount != wantCap {
		t.Fatalf("desperate at retry-safe window: want all-in %d, got %v", wantCap, acts2)
	}
}

func TestAuctionRefusedBidRecoversHigherAndStopsAtCap(t *testing.T) {
	for _, params := range []string{"", v2Off} {
		testAuctionRefusedBidRecoversHigherAndStopsAtCap(t, params)
	}
}

func testAuctionRefusedBidRecoversHigherAndStopsAtCap(t *testing.T, params string) {
	s := mustNew(t, params)
	o := auctionWorld()
	o.NowMs = o.Open[0].EndsAtMs - s.effectiveSnipeLead(o, cooldownMs(o))
	acts, _ := s.Act(o)
	b := kinds(acts, core.Bid)
	if len(b) != 1 {
		t.Fatalf("%v", acts)
	}
	// BID_TOO_LOW below cap: recovers strictly higher after cooldown WITHOUT needing a broadcast.
	o.Why, o.NowMs = core.WhyResults, o.NowMs+600
	o.Open[0].EndsAtMs += 5_000 // keep the round open for the test
	o.Results = []core.Result{{Action: b[0], OK: false, Code: "BID_TOO_LOW"}}
	acts, _ = s.Act(o)
	b2 := kinds(acts, core.Bid)
	if len(b2) != 1 || b2[0].Amount <= b[0].Amount {
		t.Fatalf("BID_TOO_LOW must recover strictly higher without waiting for broadcast: first=%d second=%v", b[0].Amount, b2)
	}
	// Repeated BID_TOO_LOW up to cap -> stops cleanly, never resends unchanged or past cap.
	o.NowMs += 600
	o.Results = []core.Result{{Action: b2[0], OK: false, Code: "BID_TOO_LOW"}}
	acts, _ = s.Act(o)
	b3 := kinds(acts, core.Bid)
	if len(b3) == 1 {
		if b3[0].Amount <= b2[0].Amount {
			t.Fatalf("second recovery not strictly higher: %d vs %d", b3[0].Amount, b2[0].Amount)
		}
		o.NowMs += 600
		o.Results = []core.Result{{Action: b3[0], OK: false, Code: "BID_TOO_LOW"}}
		if acts, _ := s.Act(o); len(kinds(acts, core.Bid)) != 0 {
			t.Fatalf("kept bidding after cap/3rd BID_TOO_LOW: %v", acts)
		}
	}
	// A dead round stays dead.
	o.Results = []core.Result{{Action: core.Action{Kind: core.Bid, Round: 10}, OK: false, Code: "ROUND_EXPIRED"}}
	o.Open[0].HighBid++
	if acts, _ := s.Act(o); len(kinds(acts, core.Bid)) != 0 {
		t.Fatalf("bid on an expired round: %v", acts)
	}
}

func TestAuctionTInvariantCapAndMarginalValue(t *testing.T) {
	// With T=500 told, a weak single-zone store must keep a strictly lower cap than a 2-zone store
	// (no saturation to the flat firstStoreBudgetFrac ceiling). Main's Alpha cap (card #60 v2 off).
	s := mustNew(t, v2Off)
	o := auctionWorld()
	o.Set.PlayingTicks = 500
	o.Set.StartingBalance = 100_000
	ix := newIndex(o)
	v := s.auctionView(o, ix)
	cap2Zone := s.bidCap(o, ix, &v, &core.Round{ID: 10, StoreID: 4, Open: true}) // 2-zone store
	cap1Zone := s.bidCap(o, ix, &v, &core.Round{ID: 11, StoreID: 5, Open: true}) // 1-zone store
	if cap1Zone >= cap2Zone {
		t.Fatalf("T=500 cap failed to discriminate store quality: 1-zone=%d 2-zone=%d", cap1Zone, cap2Zone)
	}
	// T=500 and T=5000 must give identical caps once V >> cash.
	o.Set.PlayingTicks = 5000
	ix2 := newIndex(o)
	v2 := s.auctionView(o, ix2)
	cap2Zone5k := s.bidCap(o, ix2, &v2, &core.Round{ID: 10, StoreID: 4, Open: true})
	cap1Zone5k := s.bidCap(o, ix2, &v2, &core.Round{ID: 11, StoreID: 5, Open: true})
	if cap2Zone != cap2Zone5k || cap1Zone != cap1Zone5k {
		t.Fatalf("cap not T-invariant for long games: T=500 (%d,%d) vs T=5000 (%d,%d)", cap2Zone, cap1Zone, cap2Zone5k, cap1Zone5k)
	}

	// Marginal zone diversification: with overlapDiscount < 1, once we own store 1 (in zone 1),
	// a fresh store in zone 2 has higher marginal value than an overlapping store in zone 1 (equal zone pops).
	s3 := mustNew(t, `{"overlapDiscount": 0.9}`)
	o3 := auctionWorld()
	own(o3, 1, 0, 200) // zone 1
	o3.Zones[0].Population, o3.Zones[1].Population = 1000, 1000
	ix3 := newIndex(o3)
	v3 := s3.auctionView(o3, ix3)
	mcOverlap := s3.marginalCustomers(ix3, &v3, ix3.store[2]) // zone 1 (overlaps our store 1)
	mcFresh := s3.marginalCustomers(ix3, &v3, ix3.store[5])   // zone 2 (fresh)
	if mcOverlap >= mcFresh {
		t.Fatalf("overlap store should have lower marginal customers than fresh zone: overlap=%.1f fresh=%.1f", mcOverlap, mcFresh)
	}
}

func TestAuctionRTTAndSnipeFailsafe(t *testing.T) {
	s := mustNew(t, `{"hiddenWindowSnipe": false, "snipeMissWindow": 0}`) // main's lead (card #60 N2 off), consecutive misses
	o := auctionWorld()
	o.Set.RoundSeconds = 10
	baseLead := s.effectiveSnipeLead(o, 500)
	if baseLead != s.p.SnipeLeadMs {
		t.Fatalf("initial lead %d != %d", baseLead, s.p.SnipeLeadMs)
	}
	// Normal 150ms RTT stays inside base SnipeLeadMs (does not expose snipes to the 250ms poll).
	s.bids[9] = &bidState{sentAtMs: 1000, endsAtMs: 10_000, pending: true, amount: 500}
	o.NowMs = 1150
	s.bidResult(o, core.Result{Action: core.Action{Kind: core.Bid, Round: 9}, OK: true})
	if got := s.effectiveSnipeLead(o, 500); got != baseLead {
		t.Fatalf("normal 150ms RTT should not widen lead: got %d want %d", got, baseLead)
	}
	// High 500ms RTT widens lead (0.5*500*1.5 + 150 = 525ms > 350ms).
	s.rttMs = 0
	s.bids[10] = &bidState{sentAtMs: 1000, endsAtMs: 10_000, pending: true, amount: 500}
	o.NowMs = 1500
	s.bidResult(o, core.Result{Action: core.Action{Kind: core.Bid, Round: 10}, OK: false, Code: "ROUND_EXPIRED"})
	rttLead := s.effectiveSnipeLead(o, 500)
	if rttLead <= baseLead {
		t.Fatalf("high 500ms RTT did not widen snipe lead: %d vs %d", rttLead, baseLead)
	}
	// BID_TOO_LOW arrived on time and must NOT trigger snipeMisses failsafe.
	s.bids[101] = &bidState{sentAtMs: 1600, endsAtMs: 1700, pending: true, amount: 500}
	o.NowMs = 1650
	s.bidResult(o, core.Result{Action: core.Action{Kind: core.Bid, Round: 101}, OK: false, Code: "BID_TOO_LOW"})
	if s.snipeMisses != 1 {
		t.Fatalf("BID_TOO_LOW should not increment snipeMisses: got %d", s.snipeMisses)
	}
	// Second consecutive ROUND_EXPIRED triggers SnipeFailsafeN=2 -> widens further.
	s.bids[11] = &bidState{sentAtMs: 2000, endsAtMs: 2200, pending: true, amount: 500}
	o.NowMs = 2500
	s.bidResult(o, core.Result{Action: core.Action{Kind: core.Bid, Round: 11}, OK: false, Code: "ROUND_EXPIRED"})
	failLead := s.effectiveSnipeLead(o, 500)
	if failLead <= rttLead {
		t.Fatalf("2 consecutive ROUND_EXPIRED did not trigger failsafe widening: %d vs %d", failLead, rttLead)
	}
	// An accepted bid resets consecutive misses.
	s.bids[12] = &bidState{sentAtMs: 3000, endsAtMs: 4000, pending: true, amount: 500}
	o.NowMs = 3200
	s.bidResult(o, core.Result{Action: core.Action{Kind: core.Bid, Round: 12}, OK: true})
	if s.snipeMisses != 0 || s.effectiveSnipeLead(o, 500) >= failLead {
		t.Fatalf("accepted bid did not reset failsafe: misses=%d lead=%d", s.snipeMisses, s.effectiveSnipeLead(o, 500))
	}
}

func TestAuctionSeveralRoundsNeverOvercommit(t *testing.T) {
	s := mustNew(t, `{"alpha": 5, "snipeShade": 1}`)
	o := auctionWorld()
	o.Set.Parallel, o.Set.PlayingTicks = true, 1800
	end := o.NowMs + 10_000
	o.Open = []core.Round{{ID: 10, StoreID: 4, EndsAtMs: end, Open: true}, {ID: 11, StoreID: 5, EndsAtMs: end, Open: true},
		{ID: 12, StoreID: 6, EndsAtMs: end, Open: true}}
	var total int64
	seen := map[int64]bool{}
	for now := o.NowMs; now < end; now += 50 {
		o.NowMs = now
		acts, _ := s.Act(o)
		o.Results = nil
		for _, a := range kinds(acts, core.Bid) {
			if seen[a.Round] {
				t.Fatalf("two bids on round %d", a.Round)
			}
			seen[a.Round] = true
			total += a.Amount
			o.Results = append(o.Results, core.Result{Action: a, OK: true})
			for i := range o.Open {
				if o.Open[i].ID == a.Round {
					o.Open[i].HighBid, o.Open[i].Leader = a.Amount, "us"
				}
			}
		}
	}
	if len(seen) != 2 {
		t.Fatalf("with two slots we lead two rounds, got %v", seen)
	}
	if !seen[10] {
		t.Fatalf("the two-zone store must be one of them: %v", seen)
	}
	if total > o.Balance {
		t.Fatalf("committed %d with a balance of %d", total, o.Balance)
	}
}

func TestShieldPriceAsSoonAsWeOwnAStore(t *testing.T) {
	s := mustNew(t, "")
	o := auctionWorld()
	o.Stores[0].Owner = "us" // won round 1; no private feed during the auction
	o.Teams[0].Stores = 1
	acts, _ := s.Act(o)
	p := kinds(acts, core.SetPrice)
	if len(p) != 1 || p[0].Store != 1 || p[0].Price < 66 {
		t.Fatalf("a store we own must get a price at or above the reservation price at once: %v", acts)
	}
	if acts, _ := s.Act(o); len(kinds(acts, core.SetPrice)) != 0 {
		t.Fatalf("price sent twice: %v", acts)
	}
}

// ---- supply ----

func TestTickZeroProbeThenFirstContracts(t *testing.T) {
	s := mustNew(t, "")
	o := world()
	o.Balance = 60_000
	// Empty shelves carry the empty-shelf shield since the auction (ZeroStockMaxShield: the highest legal price).
	own(o, 1, 0, maxLegalPrice, 2, 3)
	own(o, 4, 0, maxLegalPrice, 5)
	acts, _ := s.Act(o)
	signs := kinds(acts, core.Sign)
	if len(signs) != 1 || signs[0].Dur != probeDur || signs[0].Qty != 1 || signs[0].Tag != probeTag ||
		signs[0].Supplier != 1 || signs[0].Price != 18 {
		t.Fatalf("tick 0 with an unknown cap: one probe, got %v", acts)
	}
	if len(kinds(acts, core.SetPrice)) != 0 {
		t.Fatalf("the shield is already in force: %v", acts)
	}
	// Same tick, before the answer: nothing more.
	o.Why = core.WhyResults
	if acts, _ := s.Act(o); len(acts) != 0 {
		t.Fatalf("while the probe is pending: %v", acts)
	}
	// The refusal names the cap.
	o.Results = []core.Result{{Action: signs[0], OK: false, Code: "DURATION_LIMIT", Limit: 5}}
	o.Set.MaxContractDur = 5
	acts, _ = s.Act(o)
	signs = kinds(acts, core.Sign)
	stores := map[int64]int{}
	var cost int64
	for _, a := range signs {
		stores[a.Store] += a.Qty
		cost += a.Price * int64(a.Qty) * int64(a.Dur)
		if a.Dur < 2 || a.Dur > 5 || a.Qty < 1 || a.Price < 18 || a.Tag == probeTag {
			t.Fatalf("illegal first contract: %+v", a)
		}
	}
	if stores[1] == 0 || stores[4] == 0 || cost > o.Balance {
		t.Fatalf("first contracts for both stores within cash: %v cost %d", signs, cost)
	}
	if stores[4] <= stores[1] {
		t.Fatalf("the two-zone store has more customers and needs more: %v", stores)
	}
	// Results arrive: no second round of contracts in the same tick.
	o.Results = nil
	for _, a := range signs {
		o.Results = append(o.Results, core.Result{Action: a, OK: true, ContractID: 1})
		o.Contracts = append(o.Contracts, core.Contract{ID: int64(100 + len(o.Contracts)), SupplierID: a.Supplier,
			StoreID: a.Store, Qty: a.Qty, Price: a.Price, Duration: a.Dur, StartTick: -1, EndTick: int64(a.Dur),
			Status: core.Queued, Tag: a.Tag})
	}
	if acts, _ := s.Act(o); len(kinds(acts, core.Sign)) != 0 {
		t.Fatalf("signed twice in one tick: %v", acts)
	}
}

func TestTickZeroWithKnownCapSignsAtOnce(t *testing.T) {
	s := mustNew(t, "")
	o := world()
	o.Set.MaxContractDur, o.Set.PlayingTicks = 5, 50
	own(o, 1, 0, -1, 2, 3)
	acts, _ := s.Act(o)
	signs := kinds(acts, core.Sign)
	// The cheapest drill (18) is the clearing drill here: no tick-0 premium, only OfferPremium.
	if len(signs) == 0 || signs[0].Dur != 5 || signs[0].Supplier != 1 || signs[0].Price != 18+s.p.OfferPremium {
		t.Fatalf("tick 0: sign on the cheapest drill at listed+offerPremium for the longest duration: %v", acts)
	}
	prices := kinds(acts, core.SetPrice)
	if len(prices) != 1 || prices[0].Price < 66 {
		t.Fatalf("no stock at tick 1: the price must be the shield: %v", acts)
	}
}

func contractOf(id, store int64, qty, dur int, start, end int64) core.Contract {
	st := core.Active
	if start < 0 {
		st = core.Queued
	}
	return core.Contract{ID: id, SupplierID: 1, StoreID: store, Qty: qty, Price: 19, Duration: dur,
		StartTick: start, EndTick: end, Status: st}
}

func TestCancelExactlyAtEndTickMinusOne(t *testing.T) {
	for _, tc := range []struct {
		name   string
		tick   int64
		stock  int
		params string
		want   bool
	}{
		{"endTick-1, shelf covers the tick", 9, 200, "", true},
		{"endTick-2: keep", 8, 200, "", false},
		{"endTick-1 but the shelf would run dry", 9, 0, "", false},
		{"switched off", 9, 200, `{"cancelLast": false}`, false},
	} {
		s := mustNew(t, tc.params)
		o := world()
		o.Tick, o.Set.MaxContractDur, o.Set.PlayingTicks = tc.tick, 5, 50
		own(o, 1, tc.stock, 45, 2, 3)
		o.Contracts = []core.Contract{contractOf(7, 1, 40, 5, 6, 10)}
		acts, _ := s.Act(o)
		c := kinds(acts, core.Cancel)
		if got := len(c) == 1 && c[0].Contract == 7; got != tc.want {
			t.Errorf("%s: cancel=%v, actions %v", tc.name, got, acts)
		}
		if len(c) == 1 { // and never twice
			o.Why = core.WhyResults
			if acts, _ := s.Act(o); len(kinds(acts, core.Cancel)) != 0 {
				t.Errorf("%s: cancelled twice", tc.name)
			}
		}
	}
}

func TestRenewalKeepsTheFlowWithoutGap(t *testing.T) {
	s := mustNew(t, "")
	o := world()
	o.Tick, o.Set.MaxContractDur, o.Set.PlayingTicks = 8, 5, 50
	own(o, 1, 120, 45, 2, 3)
	// The contract ends at 10 and will be cancelled after tick 9: nothing arrives at tick 10 unless we sign now.
	o.Contracts = []core.Contract{contractOf(7, 1, 100, 5, 6, 10)}
	acts, _ := s.Act(o)
	if n := len(kinds(acts, core.Sign)); n == 0 {
		t.Fatalf("renewal must be signed two ticks before the flow stops: %v", acts)
	}
	// One tick earlier the flow at tick+2 is still there: nothing to sign.
	s = mustNew(t, "")
	o.Tick = 7
	if acts, _ := s.Act(o); len(kinds(acts, core.Sign)) != 0 {
		t.Fatalf("signed while the flow is covered: %v", acts)
	}
}

func TestNoContractPastTheEndOfTheGame(t *testing.T) {
	// The last contracts end at T+1 at most (EndOverrun: the refund value of a live contract counts in the
	// score), and only when the penalty is below 50 %; without the overrun they end at T.
	for _, overrun := range []bool{true, false} {
		for _, tc := range []struct {
			tick    int64
			maxDur  int
			wantAny bool
		}{{40, 5, true}, {47, 4, true}, {48, 3, true}, {49, 0, false}, {50, 0, false}} {
			params := `{"endOverrun": false}`
			if overrun {
				params = ""
			}
			s := mustNew(t, params)
			s.m.ticksHinted = true // the operator's hint: 50 is the real length, not "10 x the cap"
			o := world()
			o.Tick, o.Set.MaxContractDur, o.Set.PlayingTicks = tc.tick, 5, 50
			own(o, 1, 0, 45, 2, 3)
			acts, _ := s.Act(o)
			signs := kinds(acts, core.Sign)
			if (len(signs) > 0) != tc.wantAny {
				t.Errorf("tick %d: signs %v", tc.tick, signs)
			}
			end := int64(50)
			if overrun {
				end = 51
			}
			for _, a := range signs {
				if a.Dur > 5 || tc.tick+int64(a.Dur) > end || a.Dur < 2 {
					t.Errorf("overrun %v, tick %d: contract of %d ticks ends after %d", overrun, tc.tick, a.Dur, end)
				}
			}
		}
	}
}

func TestMissedQueuedContract(t *testing.T) {
	// A long contract that missed its activation is kept (cancelling it now costs the same penalty as
	// cancelling it at the end, and it may still activate), but it is no longer counted as supply: the
	// replacement goes to another drill, and the drill that queued us is avoided and gets a higher offer later.
	s := mustNew(t, "")
	o := world()
	o.Tick, o.Set.MaxContractDur, o.Set.PlayingTicks = 3, 5, 50
	own(o, 1, 0, 133, 2, 3)
	o.Contracts = []core.Contract{contractOf(7, 1, 100, 5, -1, 7)} // submitted after tick 2, still queued after tick 3
	acts, _ := s.Act(o)
	if c := kinds(acts, core.Cancel); len(c) != 0 {
		t.Fatalf("a contract that can still deliver 3 times is an option, not a loss: %v", acts)
	}
	signs := kinds(acts, core.Sign)
	if len(signs) == 0 {
		t.Fatalf("and replaced: %v", acts)
	}
	for _, a := range signs {
		if a.Supplier == 1 {
			t.Fatalf("replacement on the drill that left us queued: %+v", a)
		}
	}
	if s.sx.bump[1] != 2 {
		t.Fatalf("queued at +1: the next offer there is +2, got bump %d", s.sx.bump[1])
	}
	// Two ticks later it can deliver once at most: worthless, cancelled.
	s.Act(&core.Obs{Phase: core.Playing}) // (no-op call)
	o.Tick = 5
	acts, _ = s.Act(o)
	if c := kinds(acts, core.Cancel); len(c) != 1 || c[0].Contract != 7 {
		t.Fatalf("a queued contract that can deliver once at most is cancelled: %v", acts)
	}
	// A fresh queued contract (first activation still ahead) is left alone and counts as flow.
	s = mustNew(t, "")
	o.Tick = 2
	if acts, _ := s.Act(o); len(kinds(acts, core.Cancel)) != 0 || len(kinds(acts, core.Sign)) > 1 {
		t.Fatalf("fresh queued contract: %v", acts)
	}
}

func TestNeverQueueBlindAndTranchesFitFreeCapacity(t *testing.T) {
	s := mustNew(t, "")
	o := world()
	o.Set.MaxContractDur, o.Set.PlayingTicks = 5, 50
	own(o, 4, 0, 133, 1, 5)
	o.Suppliers[0].Used = 590 // 10 free on the cheap drill
	o.Suppliers[1].Used = 700 // full
	acts, _ := s.Act(o)
	signs := kinds(acts, core.Sign)
	if len(signs) < 2 {
		t.Fatalf("want tranches over the drills with room: %v", acts)
	}
	for _, a := range signs {
		free := map[int64]int{1: 10, 2: 0, 3: 700}[a.Supplier]
		if a.Qty > free {
			t.Fatalf("tranche of %d on a drill with %d free", a.Qty, free)
		}
	}
	// Nothing free anywhere: no contract at first, a queued one after BlindAfterTicks empty ticks.
	s = mustNew(t, "")
	for i := range o.Suppliers {
		o.Suppliers[i].Used = o.Suppliers[i].Capacity
	}
	for tick := int64(1); tick <= 3; tick++ {
		o.Tick = tick
		acts, _ := s.Act(o)
		if n := len(kinds(acts, core.Sign)); (n > 0) != (tick >= 2) {
			t.Fatalf("tick %d with no free capacity: %d contracts", tick, n)
		}
		if tick >= 2 {
			break
		}
	}
}

func TestCashLimitAndShelfLimit(t *testing.T) {
	s := mustNew(t, "")
	o := world()
	o.Set.MaxContractDur, o.Set.PlayingTicks = 30, 300
	o.Balance = 2_000
	own(o, 4, 0, 133, 1, 5)
	acts, _ := s.Act(o)
	var cost int64
	for _, a := range kinds(acts, core.Sign) {
		cost += a.Price * int64(a.Qty) * int64(a.Dur)
		if a.Dur < 2 {
			t.Fatalf("one-tick contract: %+v", a)
		}
	}
	if cost == 0 || cost > o.Balance-s.p.CashReserve {
		t.Fatalf("contracts for %d with %d in cash (reserve %d)", cost, o.Balance, s.p.CashReserve)
	}
	// A tiny shelf: what arrives at tick+2 must fit.
	s = mustNew(t, "")
	o = world()
	o.Set.MaxContractDur, o.Set.PlayingTicks = 5, 50
	own(o, 4, 0, 133, 1, 5)
	o.Mine[0].Shelf, o.Stores[3].Shelf = 30, 30
	acts, _ = s.Act(o)
	qty := 0
	for _, a := range kinds(acts, core.Sign) {
		qty += a.Qty
	}
	ix := newIndex(o)
	pl := s.plans(o, ix)[4]
	if qty == 0 || qty > 30+pl.sales {
		t.Fatalf("flow %d into a shelf of 30 with sales of %d", qty, pl.sales)
	}
}

// ---- pricing ----

func priceOf(t *testing.T, s *Spice, o *core.Obs, store int64) int64 {
	t.Helper()
	acts, _ := s.Act(o)
	for _, a := range kinds(acts, core.SetPrice) {
		if a.Store == store {
			return a.Price
		}
	}
	return s.currentPrice(newIndex(o), store)
}

func TestShieldOnEmptyShelfAndPriceWhenStockArrives(t *testing.T) {
	s := mustNew(t, `{"probeTicks": 0}`)
	o := world()
	o.Tick, o.Set.MaxContractDur, o.Set.PlayingTicks = 5, 5, 50
	own(o, 1, 0, 45, 2, 3) // empty shelf, nothing arriving, and a normal price in force
	if p := priceOf(t, s, o, 1); p < 66 {
		t.Fatalf("empty shelf: price %d is below the reservation price", p)
	}
	// A delivery is due next tick: a selling price between cost and the reservation price.
	s = mustNew(t, `{"probeTicks": 0}`)
	o.Contracts = []core.Contract{contractOf(7, 1, 80, 5, 5, 9)}
	o.Mine[0].Price = 133
	p := priceOf(t, s, o, 1)
	if c := s.m.unitCost(newIndex(o)); float64(p) <= c || p >= 66 {
		t.Fatalf("price %d with cost %.1f and reservation 66", p, c)
	}
}

// bestAlone is the integer price that maximizes willing demand x (price - carry) for a store's customers.
func bestAlone(s *Spice, ix *index, per []zc, carry float64) int64 {
	best, bestV := int64(1), math.Inf(-1)
	for p := int64(1); p < 66; p++ {
		if v := float64(s.m.willing(ix, per, p)) * (float64(p) - carry); v > bestV {
			best, bestV = p, v
		}
	}
	return best
}

func TestPriceSearch(t *testing.T) {
	base := func(ticks int, tick int64, rivals ...int64) (*Spice, *core.Obs) {
		s := mustNew(t, `{"probeTicks": 0}`)
		o := world()
		o.Tick, o.Set.MaxContractDur, o.Set.PlayingTicks = tick, ticks/10, ticks
		own(o, 1, 500, 1, rivals...)
		o.Mine[0].Shelf = 1000
		return s, o
	}
	// Alone in the zone: the exact integer monopoly price (the engine's rounding included).
	s, o := base(300, 10)
	ix := newIndex(o)
	per, _, _, _ := s.m.customers(ix, &o.Stores[0], 3)
	pStar := bestAlone(s, ix, per, s.m.unitCost(ix))
	if p := priceOf(t, s, o, 1); p != pStar {
		t.Fatalf("no rival: price %d, want %d", p, pStar)
	}
	// Rivals and a long game ahead: below p*, but never deeper than MaxUndercut under the rivals' average.
	s, o = base(300, 10, 2, 3, 4)
	p := priceOf(t, s, o, 1)
	avg := s.p.PriorAvgFrac * 66
	if p >= pStar || float64(p) < math.Floor(avg*(1-s.p.MaxUndercut)) {
		t.Fatalf("rivals, long horizon: price %d (p* %d, rivals' average %.1f)", p, pStar, avg)
	}
	// The discount shrinks with the horizon and is gone on the last tick, where a unit left on the shelf
	// is worth the cheapest drill's price (net worth), not the cost of replacing it.
	s, o = base(300, 290, 2, 3, 4)
	pLate := priceOf(t, s, o, 1)
	s, o = base(300, 299, 2, 3, 4)
	pLast := priceOf(t, s, o, 1)
	ix = newIndex(o)
	per, _, _, _ = s.m.customers(ix, &o.Stores[0], 3)
	if want := bestAlone(s, ix, per, 18); !(p <= pLate && pLate <= pStar) || pLast != want {
		t.Fatalf("horizon: early %d, late %d, last %d (want %d), p* %d", p, pLate, pLast, want, pStar)
	}
	// The horizon is capped at a fraction of the game: without that cap the rating is worth more, the price lower.
	s = mustNew(t, `{"probeTicks": 0, "repHorizonGame": 0}`)
	_, o = base(300, 10, 2, 3, 4)
	if pLong := priceOf(t, s, o, 1); pLong > p {
		t.Fatalf("horizon 289 ticks: price %d, above the price with 90 ticks %d", pLong, p)
	}
	// Reputation weight 0 = monopoly price.
	s = mustNew(t, `{"probeTicks": 0, "repWeight": 0}`)
	_, o = base(300, 10, 2, 3, 4)
	ix = newIndex(o)
	per, _, _, _ = s.m.customers(ix, &o.Stores[0], 3)
	if p, want := priceOf(t, s, o, 1), bestAlone(s, ix, per, s.m.unitCost(ix)); p != want {
		t.Fatalf("repWeight 0: %d, want %d", p, want)
	}
}

// At the rating cap a lower price buys nothing: the highest price that holds the rating. Our own units
// raise the zone average, so that is above rivals' average x 1.08 (here about 33.7 for 30). Just below the
// cap the price must not collapse (the old formula fell off a cliff at 4.98).
func TestPriceAtTheRatingCap(t *testing.T) {
	at := func(rating float64, toCap bool) int64 {
		s := mustNew(t, fmt.Sprintf(`{"probeTicks": 0, "repWeight": 5, "repTimeToCap": %v}`, toCap))
		o := world()
		o.Tick, o.Set.MaxContractDur, o.Set.PlayingTicks = 10, 30, 300
		own(o, 1, 500, 1, 2, 3, 4)
		o.Mine[0].Shelf = 1000
		o.Mine[0].Rating, o.Stores[0].Rating = rating, rating
		s.m.track(1).rivalAvg = 30
		return priceOf(t, s, o, 1)
	}
	// At the cap a gain is worth nothing: the highest price that keeps the rating (fulfillment +0.02 pays for
	// a price ~10% above the rivals here), whatever the rule for gains.
	p5 := at(5, false)
	if p5 < 33 || p5 > 34 || at(5, true) != p5 {
		t.Fatalf("at the rating cap with rivals at 30: price %d (time-to-cap rule %d), want 33-34", p5, at(5, true))
	}
	// Just below it, the time-to-cap rule barely moves; a gain credited for the whole horizon closes the gap
	// now (a deeper cut than the one that reaches 5 buys nothing), and the further from the cap the lower.
	if p := at(4.98, true); p < p5-2 || p > p5 {
		t.Fatalf("time-to-cap rule, rating 4.98: price %d, at the cap %d", p, p5)
	}
	p98, p90 := at(4.98, false), at(4.9, false)
	if p98 > p5 || p90 > p98 {
		t.Fatalf("linear rule: price %d at 4.9, %d at 4.98, %d at the cap: want non-decreasing", p90, p98, p5)
	}
}

func TestNeverShieldWithStockToSpare(t *testing.T) {
	// Engine #20, seed 3, 500 ticks: rivals' average estimated far below our cost, a long horizon, the shelf
	// full. Every selling price lowers the rating, the shield does not: it won every tick, so the store sold
	// nothing for 270 ticks (and no sale means no measurement to correct the estimate). The shield is only for
	// stock the best price would sell out.
	for _, rating := range []float64{3, 5} {
		s := mustNew(t, `{"probeTicks": 0, "repWeight": 3}`)
		o := world()
		o.Tick, o.Set.MaxContractDur, o.Set.PlayingTicks = 100, 30, 500
		own(o, 1, 500, 1, 2, 3, 4)
		o.Mine[0].Shelf = 1000
		o.Mine[0].Rating, o.Stores[0].Rating = rating, rating
		s.m.track(1).rivalAvg = 8
		ix := newIndex(o)
		if p := priceOf(t, s, o, 1); p >= s.shieldFrom(ix) {
			t.Fatalf("rating %.0f, 500 units, rivals estimated at 8: price %d is a shield (from %d)", rating, p, s.shieldFrom(ix))
		}
	}
}

func TestNoSaleRescue(t *testing.T) {
	// Engine #20, seed 12, 200 ticks: a demand line fitted too steep (reservation ~85 for a real 66) kept the
	// price at 70-82 for 140 ticks with no sale; zero-sale samples could not correct it. After NoSaleRescue
	// such ticks the line and the rivals' average restart from the defaults and the price is capped.
	s := mustNew(t, `{"probeTicks": 0}`)
	o := world()
	o.Tick, o.Set.MaxContractDur, o.Set.PlayingTicks = 50, 20, 200
	own(o, 1, 250, 70, 2, 3)
	ix := newIndex(o)
	s.m.resv, s.m.calibrated = 85, true
	tr := s.m.track(1)
	tr.rivalAvg = 8
	per, _, _, _ := s.m.customers(ix, &o.Stores[0], 3)
	for i := 1; i <= 3; i++ {
		tr.havePrev, tr.prevStock, tr.dueNext, tr.priceNext, tr.prevRating = true, 250, 0, 70, 3
		tr.custNext = append(tr.custNext[:0], per...)
		s.m.observe(ix, 1, 250, 300, 3, s.shieldFrom(ix))
		if i < 3 && s.m.resv != 85 {
			t.Fatalf("after %d no-sale ticks the demand line was already reset", i)
		}
	}
	if s.m.resv != 0 || tr.rivalAvg != 0 || tr.noSale != 3 {
		t.Fatalf("after 3 no-sale ticks: reservation %.0f, rivals' average %.0f, noSale %d", s.m.resv, tr.rivalAvg, tr.noSale)
	}
	safe := int64(math.Round(s.m.monopolyPrice(ix)))
	if p := s.finalPrice(o, ix, 1, s.plans(o, ix)[1]); p > safe {
		t.Fatalf("rescue price %d above the default monopoly price %d", p, safe)
	}
	// One sale ends it.
	tr.havePrev, tr.prevStock, tr.priceNext = true, 250, 40
	tr.custNext = append(tr.custNext[:0], per...)
	s.m.observe(ix, 1, 200, 300, 3, s.shieldFrom(ix))
	if tr.noSale != 0 {
		t.Fatalf("a sale left noSale at %d", tr.noSale)
	}
	// Engine #20, seed 16, 500 ticks: 400 units held at the shield (500) for 340 ticks. Stock held at the
	// shield counts too when the default line would sell less than it in a tick; a few scarce units do not.
	for _, c := range []struct {
		stock int
		reset bool
	}{{250, true}, {3, false}} {
		s.m.resv = 249.5
		tr.noSale = 0
		for i := 0; i < 3; i++ {
			tr.havePrev, tr.prevStock, tr.dueNext, tr.priceNext = true, c.stock, 0, s.shieldPrice(ix)
			tr.custNext = append(tr.custNext[:0], per...)
			s.m.observe(ix, 1, c.stock, 300, 3, s.shieldFrom(ix))
		}
		if reset := s.m.resv == 0; reset != c.reset {
			t.Fatalf("%d units held at the shield for 3 ticks: demand line reset %v, want %v", c.stock, reset, c.reset)
		}
	}
}

func TestClearingPriceWhenStockIsShort(t *testing.T) {
	// Last tick, alone: the highest price that still sells all 20 units (no rating to protect).
	s := mustNew(t, `{"probeTicks": 0}`)
	o := world()
	o.Tick, o.Set.MaxContractDur, o.Set.PlayingTicks = 49, 5, 50
	own(o, 1, 20, 1) // alone: 400 customers, pool 600; only 20 units
	p := priceOf(t, s, o, 1)
	ix := newIndex(o)
	per, _, _, _ := s.m.customers(ix, &o.Stores[0], 3)
	if w := s.m.willing(ix, per, p); w < 20 || p >= 66 {
		t.Fatalf("price %d leaves a willing demand of %d for 20 units", p, w)
	}
	if w := s.m.willing(ix, per, p+1); w >= 20 {
		t.Fatalf("price %d is not the highest price that sells out", p)
	}
	// Mid-game with rivals and a long horizon, 5 units for a willing demand of ~100: selling them would cost
	// a stockout or a far-above-average price; the shield keeps them for the next tick.
	s = mustNew(t, `{"probeTicks": 0}`)
	o = world()
	o.Tick, o.Set.MaxContractDur, o.Set.PlayingTicks = 10, 30, 300
	own(o, 1, 5, 40, 2, 3, 4)
	if p := priceOf(t, s, o, 1); p < 66 {
		t.Fatalf("5 units mid-game: price %d, want the shield", p)
	}
}

// Too much stock: the delivery after the next shopping would not fit, so the price drops until the overflow
// is gone or no longer worth avoiding.
func TestOverflowSellOff(t *testing.T) {
	s := mustNew(t, `{"probeTicks": 0}`)
	o := world()
	o.Tick, o.Set.MaxContractDur, o.Set.PlayingTicks = 10, 30, 300
	own(o, 1, 300, 40) // alone, a full shelf of 300
	o.Contracts = []core.Contract{contractOf(7, 1, 280, 30, 1, 31)}
	ix := newIndex(o)
	per, _, _, _ := s.m.customers(ix, &o.Stores[0], 3)
	pStar := bestAlone(s, ix, per, s.m.unitCost(ix))
	p := priceOf(t, s, o, 1)
	if p >= pStar || s.m.willing(ix, per, p) < s.m.willing(ix, per, pStar)+50 {
		t.Fatalf("overflow ahead: price %d (p* %d) sells %d", p, pStar, s.m.willing(ix, per, p))
	}
}

func TestAllocUnitsLikeTheEngine(t *testing.T) {
	out := make([]int, 3)
	allocUnits(10, []int{5, 5, 5}, out)
	if !reflect.DeepEqual(out, []int{4, 3, 3}) {
		t.Fatalf("%v", out)
	}
	allocUnits(7, []int{1, 10, 3}, out)
	if !reflect.DeepEqual(out, []int{1, 5, 1}) && !reflect.DeepEqual(out, []int{0, 5, 2}) {
		t.Fatalf("%v", out)
	}
	allocUnits(100, []int{1, 10, 3}, out)
	if !reflect.DeepEqual(out, []int{1, 10, 3}) {
		t.Fatalf("%v", out)
	}
}

// The rivals' average comes out of our rating change with our own units backed out of the zone average.
func TestRivalAverageWithSelfDilution(t *testing.T) {
	s := mustNew(t, "")
	o := world()
	own(o, 1, 500, 40, 2, 3, 4)
	ix := newIndex(o)
	tr := s.m.track(1)
	const rivalPrice = 36.0
	for i := 0; i < 3; i++ {
		price := int64(40 + 2*i)
		tr.havePrev, tr.prevStock, tr.dueNext, tr.priceNext, tr.prevRating = true, 500, 0, price, 3
		tr.custNext, tr.rivalsNext = []zc{{1, 100}}, 3
		sold := s.m.willing(ix, tr.custNext, price)
		// The engine's average over every unit sold in the zone: 300 rival customers at 36, our units at price.
		rv := 300 * 1.5 * (1 - rivalPrice/66)
		avg := (rv*rivalPrice + float64(sold)*float64(price)) / (rv + float64(sold))
		rating := 3 + 0.004 + 0.05*(avg-float64(price))/avg
		s.m.observe(ix, 1, 500-sold, 1000, rating, 1000)
	}
	if math.Abs(tr.rivalAvg-rivalPrice) > 0.3 {
		t.Fatalf("rivals' average = %.2f, want %.0f (zone average incl. us %.2f)", tr.rivalAvg, rivalPrice, tr.avg)
	}
}

func TestPriceSentOnlyWhenItChanges(t *testing.T) {
	s := mustNew(t, `{"probeTicks": 0}`)
	o := world()
	o.Tick, o.Set.MaxContractDur, o.Set.PlayingTicks = 20, 5, 50
	own(o, 1, 500, 1)
	o.Mine[0].Shelf = 1000
	acts, _ := s.Act(o)
	set := kinds(acts, core.SetPrice)
	if len(set) != 1 {
		t.Fatalf("%v", acts)
	}
	// Pending, then accepted and reported by the server: no repeat.
	o.Why = core.WhyResults
	if acts, _ := s.Act(o); len(kinds(acts, core.SetPrice)) != 0 {
		t.Fatalf("repeat while pending: %v", acts)
	}
	o.Results = []core.Result{{Action: set[0], OK: true}}
	o.Mine[0].Price = set[0].Price
	if acts, _ := s.Act(o); len(kinds(acts, core.SetPrice)) != 0 {
		t.Fatalf("repeat after acceptance: %v", acts)
	}
	// Some units sold (a zero-sale tick at a confirmed selling price would rightly cap the reservation price).
	o.Results, o.Why, o.Tick = nil, core.WhyTick, 21
	o.Mine[0].Stock = 470
	if acts, _ := s.Act(o); len(kinds(acts, core.SetPrice)) != 0 {
		t.Fatalf("same price next tick: %v", acts)
	}
}

func TestProbePricesThenCalibratedDemand(t *testing.T) {
	s := mustNew(t, "")
	o := world()
	o.Tick, o.Set.MaxContractDur, o.Set.PlayingTicks = 5, 5, 50
	own(o, 1, 250, 1)
	o.Mine[0].Shelf = 1000
	seen := map[int64]bool{}
	const trueDpc, trueRes = 1.0, 80.0
	for tick := int64(5); tick < 10; tick++ {
		o.Tick, o.Results = tick, nil
		acts, _ := s.Act(o)
		for _, a := range kinds(acts, core.SetPrice) {
			o.Mine[0].Price = a.Price
			o.Results = append(o.Results, core.Result{Action: a, OK: true})
		}
		seen[o.Mine[0].Price] = true
		o.Mine[0].Stock = 250 // the test restocks the shelf; sales = willing demand of 400 customers
		sold := core.WillingDemand(400, trueDpc, o.Mine[0].Price, trueRes)
		tr := s.m.track(1)
		tr.prevStock = 250 + sold
	}
	if len(seen) < 2 {
		t.Fatalf("no probe prices: %v", seen)
	}
	if !s.m.calibrated || math.Abs(s.m.dpc-trueDpc) > 0.05 || math.Abs(s.m.resv-trueRes) > 3 {
		t.Fatalf("calibrated=%v dpc=%.3f reservation=%.1f", s.m.calibrated, s.m.dpc, s.m.resv)
	}
	if r := s.Report(); r["calibrated"] != 1 || r["units_sold"] <= 0 {
		t.Fatalf("report: %v", r)
	}
}
