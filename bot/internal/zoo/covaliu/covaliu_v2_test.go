package covaliu

import (
	"testing"

	"hackitall/bot/internal/core"
)

// Card #89: covaliu's HEAD 13e49ff. Expected numbers are derived by hand from their code at 13e49ff (their line
// numbers): strat/auction.go BidAmountOpts 223-491, inferWeak 548-572, sellProb 577-616, selectiveField 496-531,
// strat/auction_plan.go 12-54, live/auction.go 36-40 (leader changes), 343-430 (sureWinNow, OpenOnly), 432-470
// (noteLeadLocked, weakTeamsLocked), strat/brain.go DefaultConfig 87-113. Their own tests are ported where they
// exist (auction_test.go, auction_plan_test.go, live/weak_test.go), with exact amounts instead of their bounds.

func newBot_(t *testing.T, name string, params string) *bot {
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

func TestDefaults13e49ff(t *testing.T) {
	// d893444: DefaultConfig gains ContestAfterStuck, SplitOrders, CashShadow 1 (brain.go:104-111 @13e49ff); the
	// live runner detects weak teams. DefaultAuctionOpts unchanged (auction.go:94-102 @13e49ff).
	p := newBot_(t, "covaliu-13e4", "").p
	if !p.ContestAfterStuck || !p.SplitOrders || p.CashShadow != 1 || !p.LiveWeak {
		t.Errorf("covaliu: ContestAfterStuck %v SplitOrders %v CashShadow %v LiveWeak %v, want true true 1 true",
			p.ContestAfterStuck, p.SplitOrders, p.CashShadow, p.LiveWeak)
	}
	if !p.ExactCap || !p.ExactFailsafe || p.GuarFrac != 1 || p.Jitter != 37 || !p.Neighbor || p.NeighborMin != 2 ||
		p.OpenOnly || p.NoTokenBid || p.ZonePlan != 0 || p.MaxWant != 0 || p.LateOnly != 0 || p.ExpectSold || p.InferWeak {
		t.Errorf("covaliu: auction opts differ from DefaultAuctionOpts @13e49ff: %+v", p)
	}
	for _, name := range []string{"covaliu-8a00", "covaliu-d9ff"} {
		q := newBot_(t, name, "").p
		if q.ContestAfterStuck || q.SplitOrders || q.CashShadow != 0 || q.LiveWeak {
			t.Errorf("%s: d893444 knobs should be off", name)
		}
	}
	if q := newBot_(t, "covaliu-8a00", "").p; q.PremiumK != 1 || !q.Neighbor {
		t.Error("covaliu-8a00 keeps the premium and Neighbor")
	}
	// their own A/B configs load verbatim on top of any name
	if _, err := core.New("covaliu-13e4", []byte(`{"OpenOnly":true,"NoTokenBid":true,"ZonePlan":0.3,"ExpectSold":true,
		"ExpectPrior":3,"InferWeak":true,"Monopoly":0.5,"MultiZone":1,"AdaptivePatience":true,"PatienceShare":1}`), 1); err != nil {
		t.Fatal(err)
	}
}

func TestNoTokenBid(t *testing.T) {
	// auction.go:463-469: a skipped store (quant < SkipQuantile, rounds left > 6 need) gets 0 instead of the token.
	if got := amount(t, "covaliu-notoken", auctionObs(40, ladder, 0, 34, rich)); got != 0 {
		t.Errorf("notoken store 34: bid %d, want 0 (default 3,300)", got)
	}
	if got := amount(t, "covaliu-notoken", auctionObs(40, ladder, 0, 40, rich)); got != 66_000+jit {
		t.Errorf("notoken top store: bid %d, want 66,014", got)
	}
}

func TestMaxWant(t *testing.T) {
	// covaliu-maxwant = archetype eOneStore (cmd/sim/main.go:86 @13e49ff): MaxWant 1, SkipQuantile 0.9, NoTokenBid,
	// Alpha 1. myMax 1 -> need 1 (auction.go:228-235); store 40: q = 500/305 -> share = max(0.42, min(1, 2 x 1.15 q))
	// = 1, W = 88,000; amt = max(1, 1.0 x 88,000) = 88,000 (not > W) + jitter 14; G = 100,001 does not cap it.
	if got := amount(t, "covaliu-maxwant", auctionObs(40, ladder, 0, 40, rich)); got != 88_000+jit {
		t.Errorf("maxwant top store: bid %d, want 88,014", got)
	}
	// store 37: quant 36/40 = 0.9, not < 0.9 -> full bid; store 36: quant 0.875 < 0.9 -> NoTokenBid -> 0.
	if got := amount(t, "covaliu-maxwant", auctionObs(40, ladder, 0, 37, rich)); got != 88_000+jit {
		t.Errorf("maxwant store 37: bid %d, want 88,014", got)
	}
	if got := amount(t, "covaliu-maxwant", auctionObs(40, ladder, 0, 36, rich)); got != 0 {
		t.Errorf("maxwant store 36: bid %d, want 0", got)
	}
	// their TestArchetypeKnobs: MaxWant 1 with a store -> no more bids.
	o := auctionObs(40, ladder, 0, 39, rich)
	o.Stores[39].Owner = me
	if got := amount(t, "covaliu-maxwant", o); got != 0 {
		t.Errorf("maxwant with a store: bid %d, want 0", got)
	}
}

func TestLateOnly(t *testing.T) {
	// covaliu-late = archetype eLateOnly (cmd/sim/main.go:87): LateOnly 0.3, NoTokenBid. auction.go:403-405: no bid
	// while rounds left > 0.3 x 40 = 12 (the failsafe excepted).
	if got := amount(t, "covaliu-late", auctionObs(40, ladder, 0, 40, rich)); got != 0 {
		t.Errorf("late, 40 rounds left: bid %d, want 0", got)
	}
	if got := amount(t, "covaliu-late", auctionObs(40, ladder, 27, 40, rich)); got != 0 {
		t.Errorf("late, 13 rounds left: bid %d, want 0", got)
	}
	// 12 rounds left (stores 29..40, values 390..500, mean 445): not failsafe (12 > max(3, ceil(0.26 x 40) = 11),
	// store-less rivals 5 + 2 < 12), plentiful (10 free slots / 12 rounds); store 40: q = 1.12 -> share 1 ->
	// W = 88,000 -> 66,000 + 14.
	if got := amount(t, "covaliu-late", auctionObs(40, ladder, 28, 40, rich)); got != 66_000+jit {
		t.Errorf("late, 12 rounds left: bid %d, want 66,014", got)
	}
}

// zoneObs: their planView (auction_plan_test.go:7-21) as an Obs. Zone 1 (pop 400) = stores 1 (ours) and 2 (to be
// auctioned); zone 2 (pop 400) = store 3 (to be auctioned) and stores 4, 5 (rival R). Balance 50,000, one slot left.
// Unlike theirs, a third team Q (no store, 100,000) keeps the balances known but no win sure (G = 100,001).
func zoneObs(cur int64) *core.Obs {
	o := &core.Obs{Why: core.WhyAuction, Phase: core.Auction, NowMs: 1_000_000, Me: me, Balance: 50_000,
		Set: core.Settings{StartingBalance: 100_000, RoundSeconds: 10, BidCooldownMs: 500, MaxStores: 2, MinBid: 1, MaxBid: 1_000_000}}
	o.Zones = []core.Zone{{ID: 1, Name: "Z1", Population: 400, Stores: []int64{1, 2}}, {ID: 2, Name: "Z2", Population: 400, Stores: []int64{3, 4, 5}}}
	owner := map[int64]string{1: me, 4: "R", 5: "R"}
	zone := map[int64]int64{1: 1, 2: 1, 3: 2, 4: 2, 5: 2}
	for id := int64(1); id <= 5; id++ {
		o.Stores = append(o.Stores, core.Store{ID: id, Shelf: 400, Zones: []int64{zone[id]}, ZonesKnown: true, Rating: 3, Owner: owner[id], PublicPrice: -1})
		if owner[id] != "" {
			o.Closed = append(o.Closed, core.Round{ID: id, StoreID: id, Winner: owner[id], PricePaid: 10_000})
		}
	}
	o.Mine = []core.MyStore{{ID: 1, Shelf: 400, Rating: 3}}
	o.Suppliers = []core.Supplier{{ID: 1, Price: 18, Capacity: 5000, Queued: -1}}
	o.Teams = []core.Team{{Name: me, Balance: 50_000}, {Name: "R", Balance: 60_000}, {Name: "Q", Balance: 100_000}}
	o.Open = []core.Round{{ID: 100 + cur, StoreID: cur, EndsAtMs: o.NowMs + 9_000, Open: true}}
	return o
}

func TestZonePlan(t *testing.T) {
	// spend = 50,000 - 12,000 = 38,000. Values: store 2 = 400/2 = 200, store 3 = 400/3 = 133.3 (shelf cap 355.6).
	// ZonePlan 0.8 (their test): store 2 completes zone 1 -> amt = max(1, 0.8 x 38,000 = 30,400) + 14, capped at
	// G = 100,001: 30,414. Store 3 lies elsewhere and 133.3 < 1.5 x 200 -> 0 (slot kept).
	b := newBot_(t, "covaliu-13e4", `{"ZonePlan":0.8}`)
	if got := b.br.bidAmount(b.view(zoneObs(2), zoneObs(2).Open[0])); got != 30_400+jit {
		t.Errorf("zone store, ZonePlan 0.8: bid %d, want 30,414", got)
	}
	if got := b.br.bidAmount(b.view(zoneObs(3), zoneObs(3).Open[0])); got != 0 {
		t.Errorf("store elsewhere, ZonePlan 0.8: bid %d, want 0", got)
	}
	// covaliu-zone (ZonePlan 0.3, their A/B "zoneplan"): 0.3 x 38,000 = 11,400 + 14.
	if got := amount(t, "covaliu-zone", zoneObs(2)); got != 11_400+jit {
		t.Errorf("covaliu-zone zone store: bid %d, want 11,414", got)
	}
	// knob off: need 1 and 2 rounds left -> W = spend = 38,000 (auction.go:450-451) -> 0.75 x 38,000 + 14 = 28,514;
	// store 3 likewise (q irrelevant): 28,514.
	if got := amount(t, "covaliu-13e4", zoneObs(2)); got != 28_500+jit {
		t.Errorf("covaliu zone store: bid %d, want 28,514", got)
	}
	if got := amount(t, "covaliu-13e4", zoneObs(3)); got != 28_500+jit {
		t.Errorf("covaliu store elsewhere: bid %d, want 28,514", got)
	}
	// a rival entered zone 1: the plan drops, store 3 gets the knob-off bid (their third case).
	o := zoneObs(3)
	o.Stores[1].Owner = "R"
	o.Closed = append(o.Closed, core.Round{ID: 102, StoreID: 2, Winner: "R"})
	if got, off := amount(t, "covaliu-zone", o), amount(t, "covaliu-13e4", o); got != off {
		t.Errorf("plan dead: bid %d, want the knob-off bid %d", got, off)
	}
}

// storesView: their auctionView helper (auction_test.go:11-30): 10 stores, store i alone in zone i of pop 100 i, the
// first `closed` auctioned, rivals A, B, C plus us.
func storesView(closed int, owners map[int64]string, bal map[string]int64) auctionView {
	p := defaultGameParams()
	stores := map[int64]*storeInfo{}
	var zs []zoneInfo
	var remaining []int64
	owned := map[string]int{}
	for i := int64(1); i <= 10; i++ {
		stores[i] = &storeInfo{ID: i, Zones: []int64{i}, Owner: owners[i]}
		zs = append(zs, zoneInfo{ID: i, Pop: 100 * int(i), Stores: []int64{i}})
		if int(i) > closed {
			remaining = append(remaining, i)
		}
		if o := owners[i]; o != "" {
			owned[o]++
		}
	}
	return auctionView{StoreID: int64(closed + 1), Me: "us", Balance: bal["us"], MyStores: owned["us"],
		RoundsLeft: len(remaining), TotalStores: 10, Remaining: remaining, Owned: owned,
		Participants: []string{"us", "A", "B", "C"}, Zones: zs, Stores: stores, Params: p, RivalBalances: bal}
}

func TestInferWeak(t *testing.T) {
	// their TestInferWeak verbatim: A spent 0.3 x 100,000 on one store, B 41,000, C 0.51 x 100,000 on two.
	start := int64(100_000)
	own := map[int64]string{1: "A", 2: "B", 3: "C", 4: "C"}
	bal := map[string]int64{"us": start, "A": start - 30_000, "B": start - 41_000, "C": start - 51_000}
	w := inferWeak(storesView(4, own, bal), map[string]bool{"X": true})
	if !w["A"] || w["B"] || !w["C"] || !w["X"] || w["us"] {
		t.Fatalf("inferWeak = %v, want A, C and the known X", w)
	}
	bal["B"] = start - 1 // the reference bot's bid-1 bug
	if w := inferWeak(storesView(4, own, bal), nil); !w["B"] {
		t.Fatal("a store bought for 1 should mark the team weak")
	}
	if w := inferWeak(storesView(4, own, nil), nil); len(w) != 0 {
		t.Fatalf("without balances nothing is inferred, got %v", w)
	}
}

func TestSelectiveField(t *testing.T) {
	// their TestSelectiveField verbatim.
	start := int64(100_000)
	full := map[string]int64{"us": start, "A": start, "B": start, "C": start}
	c := DefaultParams()
	if selectiveField(storesView(3, nil, full), &c) {
		t.Fatal("3 closed rounds < PatienceMin 4")
	}
	if !selectiveField(storesView(4, nil, full), &c) {
		t.Fatal("nothing sold should be selective")
	}
	own := map[int64]string{1: "A", 2: "A", 3: "B", 4: "C"}
	if selectiveField(storesView(4, own, map[string]int64{"us": start, "A": 20_000, "B": 60_000, "C": 60_000}), &c) {
		t.Fatal("expensive full sales should not be selective")
	}
	if !selectiveField(storesView(4, own, map[string]int64{"us": start, "A": 94_000, "B": 97_000, "C": 97_000}), &c) {
		t.Fatal("token-priced sales should be selective")
	}
}

func TestSellProb(t *testing.T) {
	// 4 rounds closed (stores 1..4, base values 100..400), nothing sold. Median of the 10 base values = all[5] = 600:
	// all 4 closed stores are in the lower half -> p(lower) = (0 + 3) / (4 + 3) = 3/7, p(upper) = 3/3 = 1.
	v := storesView(4, nil, map[string]int64{"us": 100_000, "A": 100_000, "B": 100_000, "C": 100_000})
	left := map[int64]bool{}
	for _, id := range v.Remaining {
		left[id] = true
	}
	p := sellProb(v, left, 3)
	if x := p(10); x != 1 {
		t.Errorf("p(best store) = %v, want 1", x)
	}
	if x := p(2); x != 3.0/7 {
		t.Errorf("p(weak store) = %v, want 3/7", x)
	}
	v.Zones[9].Stores = []int64{9, 10} // shared zone must not panic (their test)
	b := newBot_(t, "covaliu-13e4", `{"ExpectSold":true}`)
	_ = b.br.bidAmount(v)
}

// neighborObs: 40 stores of the plentiful ladder, rival-1 owns stores 1-2 and rival-2 stores 3-4 (36 rounds left),
// and zone 40 also holds store 1 (rival-1's). The round for store 40 is open.
func neighborObs() *core.Obs {
	o := auctionObs(40, ladder, 4, 40, rich)
	o.Zones[39].Stores = []int64{40, 1}
	return o
}

func TestLiveWeakTurnsNeighborOn(t *testing.T) {
	// No lead seen: plain value of store 40 = 500 / 2 stores = 250; 10 of the 36 stores left are worth less ->
	// quant 0.28 < 0.84, 36 rounds > 12 -> token 0.75 x 0.05 x 88,000 = 3,300.
	b := newBot_(t, "covaliu-13e4", "")
	if got := b.br.bidAmount(b.view(neighborObs(), neighborObs().Open[0])); got != 3_300 {
		t.Fatalf("no weak team yet: bid %d, want 3,300", got)
	}
	// rival-1 takes a lead 5 s before a deadline and never snipes -> weak; it owns 2 stores (>= NeighborMin 2) ->
	// Neighbor on: store 1 weighs WeakW 0.1, value = 500 / 1.1 = 454.5; 31 of 36 worth less -> quant 0.86 >= 0.84;
	// mean = (sum 150..490 = 11,200 + 454.5) / 36 = 323.7, q = 1.40 -> share 1 -> 66,000 + 14.
	// (rounds 1-4 count as seen while open with their winner leading, so their CLOSED frames note nothing)
	seen := func(b *bot) {
		for id := int64(1); id <= 4; id++ {
			b.closedSeen[id], b.lastLeader[id] = true, neighborObs().Stores[id-1].Owner
		}
	}
	seen(b)
	o := neighborObs()
	o.Open = append(o.Open, core.Round{ID: 7, StoreID: 7, HighBid: 30_000, Leader: "rival-1", EndsAtMs: o.NowMs + 5_000, Open: true})
	b.Act(o)
	if w := b.weakTeams(); len(w) != 1 || !w["rival-1"] {
		t.Fatalf("weak = %v, want rival-1", w)
	}
	if got := b.br.bidAmount(b.view(neighborObs(), neighborObs().Open[0])); got != 66_000+jit {
		t.Errorf("weak rival-1 owns 2 stores: bid %d, want 66,014", got)
	}
	// covaliu-8a00 (no live detection) sees the same frames and keeps the token.
	b8 := newBot_(t, "covaliu-8a00", "")
	seen(b8)
	b8.Act(o)
	if got := b8.br.bidAmount(b8.view(neighborObs(), neighborObs().Open[0])); got != 3_300 {
		t.Errorf("covaliu-8a00: bid %d, want 3,300", got)
	}
	// rival-1 then snipes (lead 300 ms before a deadline): not weak any more, the token is back.
	o2 := neighborObs()
	o2.Open = append(o2.Open, core.Round{ID: 8, StoreID: 8, HighBid: 30_000, Leader: "rival-1", EndsAtMs: o2.NowMs + 300, Open: true})
	b.Act(o2)
	if got := b.br.bidAmount(b.view(neighborObs(), neighborObs().Open[0])); got != 3_300 {
		t.Errorf("rival-1 sniped: bid %d, want 3,300", got)
	}
}

func TestWeakTeamsFromLeads(t *testing.T) {
	// their live/weak_test.go: early leaders that never snipe are weak; snipers, us, teams seen only 1..2 s before
	// the deadline, and leaders first seen in the CLOSED frame are not.
	b := newBot_(t, "covaliu-13e4", "")
	now, end := int64(1_000_000), int64(1_000_000)
	b.noteLead(me, "Ref1", end+5000, false, now)
	b.noteLead(me, "Sniper", end+4000, false, now)
	b.noteLead(me, "Sniper", end+300, false, now)
	b.noteLead(me, "Mid", end+1500, false, now)
	b.noteLead(me, "Late", end+5000, true, now)
	b.noteLead(me, me, end+5000, false, now)
	if w := b.weakTeams(); len(w) != 1 || !w["Ref1"] {
		t.Fatalf("weak = %v, want only Ref1", w)
	}
	// through Act: a round led early by A, then closed with winner B (B never seen leading) -> B is a sniper.
	b2 := newBot_(t, "covaliu-13e4", "")
	o := auctionObs(40, ladder, 0, 40, rich)
	o.Open = []core.Round{{ID: 9, StoreID: 9, HighBid: 100, Leader: "rival-3", EndsAtMs: o.NowMs + 8_000, Open: true}}
	b2.Act(o)
	o.Open = nil
	o.Closed = append(o.Closed, core.Round{ID: 9, StoreID: 9, EndsAtMs: o.NowMs + 8_000, Winner: "rival-4", PricePaid: 200})
	o.Stores[8].Owner = "rival-4"
	o.NowMs += 8_100
	b2.Act(o)
	if w := b2.weakTeams(); len(w) != 1 || !w["rival-3"] {
		t.Fatalf("weak = %v, want only rival-3 (rival-4 appeared at the close)", w)
	}
}

func TestOpenOnly(t *testing.T) {
	// live/auction.go:359-399 @13e49ff: OpenOnly bids BidAmount at round open, without the SureWin test, once.
	// Store 40 at open: 66,014 (not a sure win: G = 100,001 > 66,014) -> sent now. The default only waits.
	s := newBot_(t, "covaliu-open", "")
	acts, _ := s.Act(auctionObs(40, ladder, 0, 40, rich))
	if len(acts) != 1 || acts[0].Kind != core.Bid || acts[0].Amount != 66_000+jit {
		t.Fatalf("open-only at open: %+v, want one bid of 66,014", acts)
	}
	if acts, wake := newBot_(t, "covaliu-13e4", "").Act(auctionObs(40, ladder, 0, 40, rich)); len(acts) != 0 || wake == 0 {
		t.Fatalf("default at open: %+v wake %d, want no bid and a wake-up", acts, wake)
	}
	// covaliu-open keeps token bids (3,300 at open on store 1); covaliu-opentok bids nothing and never snipes.
	if acts, _ := newBot_(t, "covaliu-open", "").Act(auctionObs(40, ladder, 0, 1, rich)); len(acts) != 1 || acts[0].Amount != 3_300 {
		t.Fatalf("open-only token: %+v, want 3,300", acts)
	}
	ot := newBot_(t, "covaliu-opentok", "")
	o := auctionObs(40, ladder, 0, 1, rich)
	if acts, wake := ot.Act(o); len(acts) != 0 || wake != 0 {
		t.Fatalf("opentok at open: %+v wake %d, want nothing", acts, wake)
	}
	o.NowMs = o.Open[0].EndsAtMs - 20
	o.Open[0].HighBid, o.Open[0].Leader = 500, "rival-1"
	if acts, _ := ot.Act(o); len(acts) != 0 {
		t.Fatalf("opentok at the deadline: %+v, want no snipe and no probe", acts)
	}
	// a round first seen <= 400 ms before its deadline falls back to the snipe path (sureWinNow returns false).
	late := auctionObs(40, ladder, 0, 40, rich)
	late.NowMs = late.Open[0].EndsAtMs - 300
	if acts, wake := newBot_(t, "covaliu-open", "").Act(late); len(acts) != 0 || wake == 0 {
		t.Fatalf("open-only, round seen late: %+v wake %d, want the snipe schedule", acts, wake)
	}
}
