package covaliu

import (
	"fmt"
	"testing"

	"hackitall/bot/internal/core"
	"hackitall/bot/internal/zoo/zootest"
)

// Expected numbers are derived by hand from covaliu's code @ d9ff9a4 (their line numbers; the auction lines are
// unchanged at 8a00ea1 for the defaults, only shifted):
// strat/auction.go BidAmountOpts 165-320, GuaranteedBid 117-147, jitterFor 149-156; DefaultConfig brain.go:93-100;
// DefaultAuctionOpts auction.go:43. Our seat is "covaliu-1": FNV-32a("covaliu-1") = 1173416274, 1173416274 % 37 = 13,
// so the tie-break jitter is +14 (computed independently in Python).
const me = "covaliu-1"
const jit = 14

// auctionObs: n stores, store i (ID i) alone in zone i with population pop(i), shelf 10,000 (no shelf cap),
// 19 rivals; stores with ID <= ownedUpTo are owned (2 per rival, from rival-1 on); the round for `cur` is open.
func auctionObs(n int, pop func(i int) int, ownedUpTo int, cur int64, balances func(r int) int64) *core.Obs {
	o := &core.Obs{Why: core.WhyAuction, Phase: core.Auction, NowMs: 1_000_000, Me: me, Balance: 100_000,
		Set: core.Settings{StartingBalance: 100_000, RoundSeconds: 10, BidCooldownMs: 500, MaxStores: 2, MinBid: 1, MaxBid: 1_000_000}}
	for i := 1; i <= n; i++ {
		o.Zones = append(o.Zones, core.Zone{ID: int64(i), Name: fmt.Sprintf("Z%d", i), Population: pop(i), Stores: []int64{int64(i)}})
		s := core.Store{ID: int64(i), Name: fmt.Sprintf("S%d", i), Shelf: 10_000, Zones: []int64{int64(i)}, ZonesKnown: true, Rating: 3, PublicPrice: -1}
		if i <= ownedUpTo {
			s.Owner = fmt.Sprintf("rival-%d", (i+1)/2)
			o.Closed = append(o.Closed, core.Round{ID: int64(i), StoreID: int64(i), Winner: s.Owner, PricePaid: 10_000})
		}
		o.Stores = append(o.Stores, s)
	}
	o.Suppliers = []core.Supplier{{ID: 1, Price: 18, Capacity: 5000, Queued: -1}, {ID: 2, Price: 24, Capacity: 5000, Queued: -1}}
	o.Teams = append(o.Teams, core.Team{Name: me, Balance: 100_000})
	for r := 1; r <= 19; r++ {
		o.Teams = append(o.Teams, core.Team{Name: fmt.Sprintf("rival-%d", r), Balance: balances(r)})
	}
	o.Open = []core.Round{{ID: 1000 + cur, StoreID: cur, EndsAtMs: o.NowMs + 9_000, Open: true}}
	return o
}

func rich(int) int64 { return 100_000 }

func ladder(i int) int { return 100 + 10*i } // values 110..(100+10n), all distinct

func amount(t *testing.T, name string, o *core.Obs) int64 {
	t.Helper()
	s, err := core.New(name, nil, 1)
	if err != nil {
		t.Fatal(err)
	}
	b := s.(*bot)
	return b.br.bidAmount(b.view(o, o.Open[0]))
}

func TestBidAmountPlentiful(t *testing.T) {
	// 40 stores, 20 teams: others' free slots 38 / 40 rounds = 0.95 <= ScarceRatio 1.03 -> plentiful profile
	// (skipQ 0.84, ShareBase 1.15, ShareHi 1.0). spend = 100,000 - AuctionReserve 12,000 = 88,000.
	cases := []struct {
		cur  int64
		want int64
		why  string
	}{
		// store 40: value 500, mean 305, q = 1.64 -> share = min(1.0, 1.15 q) = 1 -> W = 88,000;
		// amt = max(high+1, 0.75 W) = 66,000 + jitter.
		{40, 66_000 + jit, "top store: 0.75 x 88k + jitter"},
		// store 35: 34 of 40 values below it -> quant 0.85 >= 0.84: not skipped, q = 1.48 -> share 1.
		{35, 66_000 + jit, "top 16%: still a full snipe"},
		// store 34: quant 33/40 = 0.825 < 0.84 and 40 rounds left > need*6 = 12 -> token: W = 0.05 x 88,000 = 4,400,
		// amt = 0.75 x 4,400 = 3,300, no jitter on skipped stores (JitterSkip false).
		{34, 3_300, "bottom 84%: token bid"},
		{1, 3_300, "worst store: token bid"},
	}
	for _, c := range cases {
		if got := amount(t, "covaliu-13e4", auctionObs(40, ladder, 0, c.cur, rich)); got != c.want {
			t.Errorf("%s: store %d bid %d, want %d", c.why, c.cur, got, c.want)
		}
	}
}

func TestBidAmountAfterFirstWin(t *testing.T) {
	// We own store 40 (paid 66,014): balance 33,986, need 1, spend 21,986. 39 rounds left (stores 1..39).
	mk := func(cur int64) *core.Obs {
		o := auctionObs(40, ladder, 0, cur, rich)
		o.Balance = 33_986
		o.Stores[39].Owner = me
		o.Teams[0].Balance = 33_986
		o.Closed = append(o.Closed, core.Round{ID: 1040, StoreID: 40, Winner: me, PricePaid: 66_014})
		return o
	}
	// store 39: q = 490/300 = 1.63; need 1 -> share = max(2 x 0.21, min(1, 2 x 1.15 q)) = 1 -> W = 21,986;
	// amt = int64(0.75 x 21,986 = 16,489.5) = 16,489 + jitter.
	if got := amount(t, "covaliu-13e4", mk(39)); got != 16_489+jit {
		t.Errorf("second store: bid %d, want %d", got, 16_489+jit)
	}
	// store 1: token = 0.75 x 0.05 x 21,986 = 824.475 -> 824.
	if got := amount(t, "covaliu-13e4", mk(1)); got != 824 {
		t.Errorf("second-slot token: bid %d, want 824", got)
	}
}

func TestBidAmountScarce(t *testing.T) {
	// 30 stores, 20 teams: 38 free slots / 30 rounds = 1.27 > 1.03 -> scarce profile (skip 0, base 0.375, hi 0.49).
	flat := func(int) int { return 300 }
	// q = 1 -> share = clamp(0.375, 0.21, 0.49) = 0.375 -> W = 33,000 -> amt = 24,750 + jitter.
	if got := amount(t, "covaliu-13e4", auctionObs(30, flat, 0, 1, rich)); got != 24_750+jit {
		t.Errorf("scarce average store: bid %d, want %d", got, 24_750+jit)
	}
	// store 1 at population 600: mean 310, q = 1.94 -> share capped at 0.49 -> W = 43,120 -> 32,340 + jitter.
	big := func(i int) int {
		if i == 1 {
			return 600
		}
		return 300
	}
	if got := amount(t, "covaliu-13e4", auctionObs(30, big, 0, 1, rich)); got != 32_340+jit {
		t.Errorf("scarce best store: bid %d, want %d", got, 32_340+jit)
	}
}

func TestBidAmountFailsafeAndCap(t *testing.T) {
	// 40 stores, 30 sold (rivals 1..15 full), store 31 open: 10 rounds left <= ceil(0.26 x 40) = 11 and we have no
	// store -> failsafe. Rivals 16..19 are free with 100k: G = 100,001 > our balance -> not a sure win:
	// W = balance - FailsafeKeep 3,000 = 97,000 -> amt = 72,750 + jitter.
	if got := amount(t, "covaliu-13e4", auctionObs(40, ladder, 30, 31, rich)); got != 72_750+jit {
		t.Errorf("failsafe: bid %d, want %d", got, 72_750+jit)
	}
	// Same, the free rivals hold at most 50,000: G = 50,001 <= balance -> ExactFailsafe bids exactly G.
	poorer := func(r int) int64 {
		if r >= 16 {
			return int64(50_000 - (r-16)*10_000)
		}
		return 100_000
	}
	if got := amount(t, "covaliu-13e4", auctionObs(40, ladder, 30, 31, poorer)); got != 50_001 {
		t.Errorf("failsafe sure win: bid %d, want 50001", got)
	}
	// ExactCap: plentiful top store, every rival at 60,000: G = 60,001 (sure), guaranteed mode needs
	// 2 x G = 120,002 <= 88,000 (no) -> normal bid 66,014 capped at G.
	at60 := func(int) int64 { return 60_000 }
	if got := amount(t, "covaliu-13e4", auctionObs(40, ladder, 0, 40, at60)); got != 60_001 {
		t.Errorf("exact cap: bid %d, want 60001", got)
	}
	// Guaranteed mode: every rival at 40,000: G = 40,001, 2 x G = 80,002 <= GuarFrac x spend = 88,000 ->
	// bid G on the `need` best remaining stores, nothing on the others.
	at40 := func(int) int64 { return 40_000 }
	if got := amount(t, "covaliu-13e4", auctionObs(40, ladder, 0, 40, at40)); got != 40_001 {
		t.Errorf("guaranteed mode, best store: bid %d, want 40001", got)
	}
	if got := amount(t, "covaliu-13e4", auctionObs(40, ladder, 0, 38, at40)); got != 0 {
		t.Errorf("guaranteed mode, 3rd best store: bid %d, want 0", got)
	}
}

func TestPresets(t *testing.T) {
	// aggressive: Alpha 0.9, ShareBase 1.45 -> top store 0.9 x 88,000 = 79,200 + jitter; SkipQuantile 0.7 lets
	// store 30 (quant 29/40 = 0.725) bid in full too.
	if got := amount(t, "covaliu-agg", auctionObs(40, ladder, 0, 40, rich)); got != 79_200+jit {
		t.Errorf("agg top: %d", got)
	}
	if got := amount(t, "covaliu-agg", auctionObs(40, ladder, 0, 30, rich)); got != 79_200+jit {
		t.Errorf("agg store 30: %d", got)
	}
	// conservative: Alpha 0.6, ShareBase 0.9 -> store 40: share min(1, 0.9 x 1.64) = 1 -> 52,800 + jitter;
	// SkipQuantile 0.9 -> store 36 (quant 0.875) gets a token: 0.6 x 4,400 = 2,640.
	if got := amount(t, "covaliu-cons", auctionObs(40, ladder, 0, 40, rich)); got != 52_800+jit {
		t.Errorf("cons top: %d", got)
	}
	// covaliu-cons sits on today's base (c4d3c06: NoTokenBid), so its token is gone; on the 13e49ff base it was 2,640.
	if got := amount(t, "covaliu-cons", auctionObs(40, ladder, 0, 36, rich)); got != 0 {
		t.Errorf("cons store 36: %d, want 0 (NoTokenBid since c4d3c06)", got)
	}
	if got := amountP(t, "covaliu-13e4", `{"ShareBase": 0.9, "ShareLo": 0.15, "Alpha": 0.6, "SkipQuantile": 0.9}`,
		auctionObs(40, ladder, 0, 36, rich)); got != 2_640 {
		t.Errorf("cons@13e4 store 36: %d", got)
	}
	// params override on top of a preset, unknown fields refused
	s, err := core.New("covaliu-13e4", []byte(`{"Alpha":0.6375,"TokenFrac":0.1,"LeadShiftMs":100}`), 1)
	if err != nil {
		t.Fatal(err)
	}
	if b := s.(*bot); b.p.Alpha != 0.6375 || b.p.TokenFrac != 0.1 || b.p.LeadShiftMs != 100 || b.p.SkipQuantile != 0.84 {
		t.Errorf("override: %+v", b.p)
	}
	if _, err := core.New("covaliu-13e4", []byte(`{"alpah":1}`), 1); err == nil {
		t.Error("unknown field accepted")
	}
}

func TestSnipeTiming(t *testing.T) {
	s, _ := core.New("covaliu-13e4", nil, 1)
	o := auctionObs(40, ladder, 0, 40, rich)
	end := o.Open[0].EndsAtMs
	// First round, no closed round yet (coarse clock), no RTT sample (60 ms): lead = 60/2 + 50 + 40 + 250/2 = 245.
	// Far from the deadline: wake 150 ms before the fire time (their loop: wait > 200 ms -> wait - 150).
	acts, wake := s.Act(o)
	if len(acts) != 0 || wake != end-245-150 {
		t.Fatalf("early: acts %+v wake %d, want none and %d", acts, wake, end-395)
	}
	o.Why, o.NowMs = core.WhyTimer, wake
	if acts, wake = s.Act(o); len(acts) != 0 || wake != end-245 {
		t.Fatalf("second wake: acts %+v wake %d, want %d", acts, wake, end-245)
	}
	o.NowMs = wake
	acts, _ = s.Act(o)
	a := zootest.RequireBid(t, o, acts)
	if a.Amount != 66_000+jit {
		t.Fatalf("snipe amount %d", a.Amount)
	}
	// One snipe per round.
	o.NowMs += 50
	if acts, _ = s.Act(o); len(acts) != 0 {
		t.Fatalf("second snipe: %+v", acts)
	}
	// The result comes back 100 ms after sending: RTT 100 (first sample). Next round, the clock is precise
	// (a round closed): lead = 100/2 + 50 = 100.
	o2 := auctionObs(40, ladder, 0, 39, rich)
	o2.NowMs = o.NowMs + 50
	o2.Results = []core.Result{{Action: a, OK: true}}
	o2.Closed = append(o2.Closed, core.Round{ID: 1040, StoreID: 40, Winner: "rival-1", PricePaid: 70_000})
	o2.Stores[39].Owner = "rival-1"
	o2.Open[0].EndsAtMs = o2.NowMs + 9_000
	if _, wake = s.Act(o2); wake != o2.Open[0].EndsAtMs-100-150 {
		t.Fatalf("precise clock: wake %d, want %d", wake, o2.Open[0].EndsAtMs-250)
	}
	// With no store and <= 4 stores left to auction the lead grows by 120 ms (critical).
	s3, _ := core.New("covaliu-13e4", nil, 1)
	o3 := auctionObs(40, ladder, 30, 37, rich)
	o3.Open[0].EndsAtMs = o3.NowMs + 9_000
	for i := 31; i <= 36; i++ { // 31..36 sold too: 38..40 left = 3 <= 4
		o3.Stores[i-1].Owner = fmt.Sprintf("rival-%d", i-15)
	}
	if _, wake = s3.Act(o3); wake != o3.Open[0].EndsAtMs-(30+50+120)-150 {
		t.Fatalf("critical: wake %d, want %d", wake, o3.Open[0].EndsAtMs-350)
	}
}

func TestSureWinAtOpenProbeAndSafety(t *testing.T) {
	// Every rival at 40,000: the guaranteed-mode bid G = 40,001 is a sure win -> sent at the first sight.
	s, _ := core.New("covaliu-13e4", nil, 1)
	o := auctionObs(40, ladder, 0, 40, func(int) int64 { return 40_000 })
	acts, _ := s.Act(o)
	if a := zootest.RequireBid(t, o, acts); a.Amount != 40_001 {
		t.Fatalf("sure win at open: %d", a.Amount)
	}
	// A token store already led above our token cap: amount 0 -> at fire time an equal-bid probe of the high.
	s2, _ := core.New("covaliu-13e4", nil, 1)
	o2 := auctionObs(40, ladder, 0, 5, rich)
	o2.Closed = []core.Round{{ID: 1, StoreID: 99}}
	o2.Open[0].HighBid, o2.Open[0].Leader = 5_000, "rival-3"
	o2.NowMs = o2.Open[0].EndsAtMs - 80
	acts, _ = s2.Act(o2)
	if len(acts) != 1 || acts[0].Kind != core.Bid || acts[0].Amount != 5_000 {
		t.Fatalf("probe: %+v", acts)
	}
	b := s2.(*bot)
	o2.NowMs += 60
	o2.Results = []core.Result{{Action: acts[0], Code: "BID_TOO_LOW"}}
	s2.Act(o2)
	if b.safety != 42 {
		t.Fatalf("refused probe: safety %v, want 50-8", b.safety)
	}
	o2.Results = []core.Result{{Action: core.Action{Kind: core.Bid, Round: 7, Amount: 9}, Code: "ROUND_EXPIRED"}}
	s2.Act(o2)
	if b.safety != 102 {
		t.Fatalf("late bid: safety %v, want 42+60", b.safety)
	}
}

func TestTickZero(t *testing.T) {
	// covaliu (8a00ea1): t = 0 < ContestTicks 3 makes the order contested, so it offers list + PremiumK = 19
	// (strat/brain.go contestedOrder and OnTick's `offered += b.Cfg.PremiumK`); cost 298 x 19 x 5 = 28,310.
	tickZero(t, "covaliu-13e4", 19)
	// covaliu-d9ff: no premium, list price 18.
	tickZero(t, "covaliu-d9ff", 18)
}

func tickZero(t *testing.T, name string, wantPrice int64) {
	t.Helper()
	// zootest world: we own store 2 (zones 1 and 2, rating 3), rivals own 1 and 3; suppliers 18/20/25 -> avg 21,
	// R = 63. Cap 5 -> T = round(5 / 0.1) = 50.
	s, _ := core.New(name, nil, 1)
	o := zootest.Playing(true)
	acts, _ := s.Act(o)
	zootest.RequirePlay(t, o, acts)
	// Empty shelf: hold price ceil(63) + 1 = 64 (brain.go:153-155, 393-394).
	// Unconstrained price search (brain.go:337-445, horizon min(55, 49) = 49, prior rival average 0.39 R):
	// best price 34 with willing 242 (pools 300 + 225) -> flow = 242 x 1.03 = 249.26, desired = flow +
	// (0.39 flow - 0)/2 = 297.87 -> gap 298 >= minQty max(6, ceil(0.12 flow) = 30); cheapest supplier with
	// free >= 298 x 1.05 is #1 (18); duration min(MaxDuration(50) = 5, 50 - 0 + 1) = 5; cost 26,820 <= 69,500.
	var price, sign *core.Action
	for i := range acts {
		switch acts[i].Kind {
		case core.SetPrice:
			price = &acts[i]
		case core.Sign:
			sign = &acts[i]
		}
	}
	if price == nil || price.Store != 2 || price.Price != 64 {
		t.Fatalf("hold price: %+v", acts)
	}
	if sign == nil || sign.Supplier != 1 || sign.Store != 2 || sign.Qty != 298 || sign.Price != wantPrice || sign.Dur != 5 {
		t.Fatalf("%s tick-0 contract: %+v", name, acts)
	}
	// Called again for the same tick (results, timers): nothing.
	o.Why = core.WhyResults
	if acts, _ := s.Act(o); len(acts) != 0 {
		t.Fatalf("acted twice on tick 0: %+v", acts)
	}
}

// Neighbor (8a00ea1, ON with NeighborMin 2) changes nothing until weak teams own two stores. At 8a00ea1 weak teams
// came only from between-round intel; since d893444 (13e49ff) the live runner also detects them in the auction
// (LiveWeak, covaliu_v2_test.go). With no lead seen yet, every version bids the d9ff9a4 numbers.
func TestNeighborGate(t *testing.T) {
	for _, name := range []string{"covaliu-13e4", "covaliu-8a00", "covaliu-d9ff"} {
		if got := amount(t, name, auctionObs(40, ladder, 0, 40, rich)); got != 66_000+jit {
			t.Errorf("%s: top store bid %d, want 66,014", name, got)
		}
		if got := amount(t, name, auctionObs(40, ladder, 0, 1, rich)); got != 3_300 {
			t.Errorf("%s: token bid %d, want 3,300", name, got)
		}
	}
}
