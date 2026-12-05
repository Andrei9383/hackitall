package sim

import (
	"math"
	"reflect"
	"testing"
	"time"

	"hackitall/bot/internal/core"
	_ "hackitall/bot/internal/sim/baseline"
	"hackitall/bot/maps"
)

func testHouses(n int) []*house {
	hs := make([]*house, n)
	for i := range hs {
		hs[i] = &house{idx: i, name: string(rune('A' + i)), lat: 1}
	}
	return hs
}

// The manual's worked example ("How Ratings Work"): one zone of 200, two stores rated 3.0, wholesale 20.
func TestManualShoppingAndRating(t *testing.T) {
	m := core.MapDef{
		Stores:    []core.MapStore{{Name: "A", ShelfCapacity: 500}, {Name: "B", ShelfCapacity: 500}},
		Zones:     []core.MapZone{{Name: "Z", Population: 200, Stores: []string{"A", "B"}}},
		Suppliers: []core.MapSupplier{{Name: "S", PricePerUnit: 20, CapacityPerTick: 1000}},
	}
	hs := testHouses(2)
	g := newGame(m, core.DefaultGameConfig(), hs)
	g.phase = core.Playing
	for i := range g.stores {
		g.stores[i].owner = i
		hs[i].owned = []int{i}
	}
	g.stores[0].price, g.stores[0].stock = 20, 80
	g.stores[1].price, g.stores[1].stock = 40, 50
	b0, b1 := hs[0].balance, hs[1].balance
	g.step()
	if got := hs[0].balance - b0; got != 1600 {
		t.Errorf("A revenue = %d, want 1600", got)
	}
	if got := hs[1].balance - b1; got != 2000 {
		t.Errorf("B revenue = %d, want 2000", got)
	}
	if hs[0].tel.Willing != 100 || hs[1].tel.Willing != 50 {
		t.Errorf("willing = %d / %d, want 100 / 50", hs[0].tel.Willing, hs[1].tel.Willing)
	}
	if g.stores[0].stock != 0 || g.stores[1].stock != 0 {
		t.Errorf("stock left: %d %d", g.stores[0].stock, g.stores[1].stock)
	}
	avg := (80.0*20 + 50*40) / 130
	wantA := 3 + 0 + (avg-20)/avg*0.05
	wantB := 3 + 0.004 + (avg-40)/avg*0.05
	if math.Abs(g.stores[0].rating-wantA) > 1e-12 || math.Abs(wantA-3.013889) > 1e-6 {
		t.Errorf("A rating = %.9f, want %.9f", g.stores[0].rating, wantA)
	}
	if math.Abs(g.stores[1].rating-wantB) > 1e-12 || math.Abs(wantB-2.981778) > 1e-6 {
		t.Errorf("B rating = %.9f, want %.9f", g.stores[1].rating, wantB)
	}
}

func TestAllocateManualExample(t *testing.T) {
	out := make([]int, 2)
	allocate(7, []int{40, 60}, out)
	if out[0] != 3 || out[1] != 4 {
		t.Fatalf("7 units over 40/60 = %v, want [3 4]", out)
	}
	allocate(500, []int{40, 60}, out)
	if out[0] != 40 || out[1] != 60 {
		t.Fatalf("ample stock = %v", out)
	}
	allocate(1, []int{5, 5}, out) // tie: the lower index gets it
	if out[0] != 1 || out[1] != 0 {
		t.Fatalf("tie = %v", out)
	}
}

func oneStoreGame(t *testing.T, houses int, supplierCap int) (*game, []*house) {
	t.Helper()
	m := core.MapDef{
		Zones:     []core.MapZone{{Name: "Z", Population: 100}},
		Suppliers: []core.MapSupplier{{Name: "S", PricePerUnit: 50, CapacityPerTick: supplierCap}},
	}
	for i := 0; i < houses; i++ {
		n := string(rune('A' + i))
		m.Stores = append(m.Stores, core.MapStore{Name: n, ShelfCapacity: 10_000})
		m.Zones[0].Stores = append(m.Zones[0].Stores, n)
	}
	hs := testHouses(houses)
	cfg := core.DefaultGameConfig()
	cfg.PlayingTicks = 100 // duration cap 10
	g := newGame(m, cfg, hs)
	g.phase = core.Playing
	for i := range g.stores {
		g.stores[i].owner = i
		g.stores[i].price = 1_000_000 // nobody buys: stock only moves by deliveries
		hs[i].owned = []int{i}
	}
	return g, hs
}

// The manual's timing example: 10 units at 50 for 5 ticks, submitted after tick 10.
func TestManualContractTimingAndRefund(t *testing.T) {
	g, hs := oneStoreGame(t, 1, 1000)
	g.tick = 10
	h := hs[0]
	before := h.balance
	r := g.apply(h, core.Action{Kind: core.Sign, Supplier: 1, Store: 1, Qty: 10, Price: 50, Dur: 5}, 0, nil)
	if !r.OK || before-h.balance != 2500 {
		t.Fatalf("sign: %+v, paid %d", r, before-h.balance)
	}
	c := g.contracts[0]
	if c.end != 15 || c.status != cQueued {
		t.Fatalf("endTick %d status %d", c.end, c.status)
	}
	g.step() // tick 11: activates, no delivery yet
	if c.status != cActive || c.start != 11 || g.stores[0].stock != 0 || g.sups[0].used != 10 {
		t.Fatalf("after tick 11: status %d start %d stock %d used %d", c.status, c.start, g.stores[0].stock, g.sups[0].used)
	}
	g.step() // 12
	g.step() // 13
	if g.stores[0].stock != 20 {
		t.Fatalf("stock after tick 13 = %d, want 20", g.stores[0].stock)
	}
	if got := g.refund(c); got != 1200 {
		t.Fatalf("refund after tick 13 = %d, want 1200", got)
	}
	if got := g.score(h).score; got != h.balance+20*50+1200 {
		t.Fatalf("score = %d", got)
	}
	g.step() // 14
	g.step() // 15: last delivery, then expiry
	if g.stores[0].stock != 40 || len(g.contracts) != 0 || g.sups[0].used != 0 {
		t.Fatalf("after tick 15: stock %d contracts %d used %d", g.stores[0].stock, len(g.contracts), g.sups[0].used)
	}

	// durationTicks 1 expires in the queue: nothing delivered, nothing refunded.
	r = g.apply(h, core.Action{Kind: core.Sign, Supplier: 1, Store: 1, Qty: 10, Price: 50, Dur: 1}, 0, nil)
	if !r.OK {
		t.Fatal(r)
	}
	g.step()
	if g.stores[0].stock != 40 || len(g.contracts) != 0 || h.tel.ExpiredInQueue != 500 {
		t.Fatalf("duration 1: stock %d contracts %d expired %d", g.stores[0].stock, len(g.contracts), h.tel.ExpiredInQueue)
	}

	// Over the cap: refused, names the limit, costs nothing.
	bal := h.balance
	r = g.apply(h, core.Action{Kind: core.Sign, Supplier: 1, Store: 1, Qty: 1, Price: 50, Dur: 1_000_000}, 0, nil)
	if r.OK || r.Code != "DURATION_LIMIT" || r.Limit != 10 || h.balance != bal {
		t.Fatalf("probe: %+v", r)
	}
}

func TestCancelRefundsAndFreesCapacity(t *testing.T) {
	g, hs := oneStoreGame(t, 1, 1000)
	h := hs[0]
	g.apply(h, core.Action{Kind: core.Sign, Supplier: 1, Store: 1, Qty: 10, Price: 50, Dur: 5}, 0, nil) // end 5
	for i := 0; i < 4; i++ {
		g.step() // active at 1, delivers 2, 3, 4
	}
	id := g.contracts[0].id
	bal := h.balance
	r := g.apply(h, core.Action{Kind: core.Cancel, Contract: id}, 0, nil)
	// After tick 4 = endTick-1: one delivery left, two ticks refunded at 80 %.
	if !r.OK || h.balance-bal != 800 || g.sups[0].used != 0 || g.stores[0].stock != 30 {
		t.Fatalf("cancel: %+v refund %d used %d stock %d", r, h.balance-bal, g.sups[0].used, g.stores[0].stock)
	}
	g.step()
	if g.stores[0].stock != 30 {
		t.Fatalf("a cancelled contract delivered: stock %d", g.stores[0].stock)
	}
	if r := g.apply(h, core.Action{Kind: core.Cancel, Contract: id}, 0, nil); r.OK {
		t.Fatal("cancelled twice")
	}
}

func TestQueueByOfferWholeQuantityNoDisplacement(t *testing.T) {
	g, hs := oneStoreGame(t, 3, 100)
	sign := func(h int, qty int, price int64) *contract {
		r := g.apply(hs[h], core.Action{Kind: core.Sign, Supplier: 1, Store: int64(h + 1), Qty: qty, Price: price, Dur: 5}, 0, nil)
		if !r.OK {
			t.Fatalf("sign: %+v", r)
		}
		return g.contracts[len(g.contracts)-1]
	}
	low := sign(0, 60, 50)  // first, at the listed price
	high := sign(1, 70, 55) // later, higher offer: goes first
	small := sign(2, 30, 50)
	g.step()
	if high.status != cActive || low.status != cQueued || small.status != cActive {
		t.Fatalf("high %d low %d small %d (want active, queued, active)", high.status, low.status, small.status)
	}
	// A higher offer does not displace an ACTIVE contract.
	top := sign(0, 50, 99)
	g.step()
	if top.status != cQueued || g.sups[0].used != 100 {
		t.Fatalf("top %d used %d", top.status, g.sups[0].used)
	}
	if hs[0].tel.QueuedTicks == 0 {
		t.Fatal("queued ticks not counted")
	}
}

func TestAuctionRules(t *testing.T) {
	g, hs := oneStoreGame(t, 3, 100)
	for i := range g.stores {
		g.stores[i].owner = -1
		hs[i].owned = nil
	}
	g.phase = core.Auction
	g.cfg.AuctionMaxStoresPerTeam = 1
	au := &auction{}
	for i := range g.stores {
		au.rounds = append(au.rounds, &round{id: int64(i + 1), store: i, winner: -1})
	}
	au.poll(g, 0) // opens round 1 until 10,000
	bid := func(h int, round int64, amount, now int64) core.Result {
		return au.bid(g, hs[h], core.Action{Kind: core.Bid, Round: round, Amount: amount}, now)
	}
	if r := bid(0, 1, 100, 0); !r.OK {
		t.Fatal(r)
	}
	if r := bid(0, 1, 200, 100); r.Code != "RATE_LIMITED" || r.RetryMs != 400 {
		t.Fatalf("cooldown: %+v", r)
	}
	if r := bid(0, 1, 200, 600); r.Code != "ALREADY_LEADING" {
		t.Fatalf("leader raising: %+v", r)
	}
	if r := bid(1, 1, 100, 600); r.Code != "BID_TOO_LOW" {
		t.Fatalf("equal bid: %+v", r)
	}
	if r := bid(1, 1, 99_999_999, 1200); r.Code != "BID_OUT_OF_RANGE" {
		t.Fatalf("range: %+v", r)
	}
	if r := bid(1, 1, 200_000, 1800); r.Code != "INSUFFICIENT_FUNDS" {
		t.Fatalf("funds: %+v", r)
	}
	if r := bid(1, 1, 60_000, 2400); !r.OK {
		t.Fatal(r)
	}
	if r := bid(2, 1, 70_000, 10_000); r.Code != "ROUND_EXPIRED" {
		t.Fatalf("deadline: %+v", r)
	}
	if done := au.poll(g, 10_000); done {
		t.Fatal("auction over too early")
	}
	if g.stores[0].owner != 1 || hs[1].balance != 40_000 || au.rounds[1].status != rOpen {
		t.Fatalf("round 1: owner %d balance %d", g.stores[0].owner, hs[1].balance)
	}
	// Round 2: house B leads again but is at the store limit; A's lower bid wins as FALLBACK.
	if r := bid(0, 2, 10, 11_000); !r.OK {
		t.Fatal(r)
	}
	if r := bid(1, 2, 20, 11_000); r.Code != "STORE_LIMIT_REACHED" {
		t.Fatalf("store limit: %+v", r)
	}
	// Force the situation the server handles at closing: a top bid from a house that can no longer win.
	au.rounds[1].bids = append(au.rounds[1].bids, bid2(1, 500))
	au.poll(g, 20_000)
	if g.stores[1].owner != 0 || au.rounds[1].outcome != "FALLBACK" || hs[0].balance != 100_000-10 {
		t.Fatalf("fallback: owner %d outcome %s", g.stores[1].owner, au.rounds[1].outcome)
	}
	if done := au.poll(g, 30_000); !done || au.rounds[2].outcome != "NO_BIDS" || g.stores[2].owner != -1 {
		t.Fatalf("last round: done %v outcome %s", done, au.rounds[2].outcome)
	}
}

func bid2(house int, amount int64) bid { return bid{house: house, amount: amount} }

func loadDefault(t testing.TB) core.MapDef {
	t.Helper()
	return maps.Default()
}

func baselines(t testing.TB, n int) []House {
	t.Helper()
	hs := make([]House, n)
	for i := range hs {
		s, err := core.New("baseline", nil, int64(i+1))
		if err != nil {
			t.Fatal(err)
		}
		hs[i] = House{Name: "h" + string(rune('a'+i)), Strategy: s, LatencyMs: int64(20 + 7*i)}
	}
	return hs
}

func TestFullGameIsPlayableAndDeterministic(t *testing.T) {
	m := loadDefault(t)
	cfg := core.DefaultGameConfig()
	run := func() *Result {
		r, err := Run(m, cfg, baselines(t, 20), Options{Seed: 7, Trace: true})
		if err != nil {
			t.Fatal(err)
		}
		return r
	}
	a, b := run(), run()
	if !reflect.DeepEqual(a, b) {
		t.Fatal("same inputs, different results")
	}
	if a.Ticks != 50 || len(a.Trace) != 50 || len(a.Rounds) != 24 {
		t.Fatalf("ticks %d trace %d rounds %d", a.Ticks, len(a.Trace), len(a.Rounds))
	}
	owners, sold := 0, int64(0)
	for _, h := range a.Houses {
		if h.Stores > 0 {
			owners++
			sold += h.Tel.Sold
			if h.Tel.Delivered == 0 || h.Revenue == 0 {
				t.Errorf("%s owns %d stores but delivered %d, revenue %d", h.Name, h.Stores, h.Tel.Delivered, h.Revenue)
			}
			if h.Tel.FreeUnits != 0 {
				t.Errorf("%s gave away %d units", h.Name, h.Tel.FreeUnits)
			}
		} else if h.Class != "DNQ" || h.Score != cfg.StartingBalance {
			t.Errorf("%s has no store: class %q score %d", h.Name, h.Class, h.Score)
		}
		if h.Tel.Panics != 0 {
			t.Errorf("%s panicked", h.Name)
		}
	}
	if owners < 12 || sold == 0 {
		t.Fatalf("owners %d sold %d", owners, sold)
	}
	// Money is conserved: score = start - auction - contracts + refunds + revenue + stock value + refund value.
	for _, h := range a.Houses {
		want := cfg.StartingBalance - h.Tel.AuctionSpend - h.Tel.ContractSpend + h.Tel.Refunds + h.Revenue + h.StockValue + h.RefundValue
		if h.Score != want {
			t.Errorf("%s: score %d, accounting %d", h.Name, h.Score, want)
		}
	}
}

func TestParallelAuctionAndHiddenSettings(t *testing.T) {
	m := loadDefault(t)
	cfg := core.DefaultGameConfig()
	cfg.AuctionStrategy = "ZONE_PARALLEL"
	r, err := Run(m, cfg, baselines(t, 12), Options{Seed: 3, HideTicks: true})
	if err != nil {
		t.Fatal(err)
	}
	owned := 0
	for _, h := range r.Houses {
		owned += h.Stores
		if h.Stores > cfg.AuctionMaxStoresPerTeam {
			t.Errorf("%s owns %d stores", h.Name, h.Stores)
		}
		if h.Stores > 0 && h.Tel.Delivered == 0 {
			t.Errorf("%s never got stock without the game length hint", h.Name)
		}
	}
	if owned == 0 {
		t.Fatal("nobody won a store in the parallel auction")
	}
}

func TestSpeed(t *testing.T) {
	m := loadDefault(t)
	cfg := core.DefaultGameConfig()
	cfg.PlayingTicks = 300
	hs := baselines(t, 20)
	start := time.Now()
	if _, err := Run(m, cfg, hs, Options{Seed: 1}); err != nil {
		t.Fatal(err)
	}
	if d := time.Since(start); d > 2*time.Second {
		t.Fatalf("20 houses x 300 ticks took %v", d)
	} else {
		t.Logf("20 houses x 300 ticks: %v", d)
	}
}

func BenchmarkGame300(b *testing.B) {
	m := loadDefault(b)
	cfg := core.DefaultGameConfig()
	cfg.PlayingTicks = 300
	for i := 0; i < b.N; i++ {
		if _, err := Run(m, cfg, baselines(b, 20), Options{Seed: int64(i)}); err != nil {
			b.Fatal(err)
		}
	}
}

// eager bids 1 above the high bid of every open round on every call and records what it saw.
type eager struct {
	firstEnd, firstSeen int64 // deadline of the first round, its clock when it first saw it
	lastEnd             int64
	refused             map[string]int
}

func (e *eager) Name() string { return "eager" }
func (e *eager) Act(o *core.Obs) ([]core.Action, int64) {
	for _, r := range o.Results {
		if !r.OK {
			e.refused[r.Code]++
		}
	}
	var acts []core.Action
	for _, r := range o.Open {
		if e.firstEnd == 0 {
			e.firstEnd, e.firstSeen = r.EndsAtMs, o.NowMs
		}
		e.lastEnd = r.EndsAtMs
		acts = append(acts, core.Action{Kind: core.Bid, Round: r.ID, Amount: r.HighBid + 1})
	}
	return acts, 0
}

// The server opens a round a few ms after its poll (so it closes at the poll after its deadline), the driver
// handles a new round only after a REST round trip, its clock is skewed, and it paces its bids instead of
// being refused for the cooldown.
func TestAuctionTiming(t *testing.T) {
	m := loadDefault(t)
	cfg := core.DefaultGameConfig()
	cfg.AuctionRoundDurationSeconds = 2
	run := func(skew int64) (*eager, *eager) {
		a, b := &eager{refused: map[string]int{}}, &eager{refused: map[string]int{}}
		_, err := Run(m, cfg, []House{{Name: "a", Strategy: a, LatencyMs: 1, ClockSkewMs: skew}, {Name: "b", Strategy: b, LatencyMs: 1}},
			Options{Seed: 1, JitterMs: 5})
		if err != nil {
			t.Fatal(err)
		}
		if a.refused["RATE_LIMITED"] > 0 || b.refused["RATE_LIMITED"] > 0 {
			t.Errorf("rate limited: %v %v", a.refused, b.refused)
		}
		return a, b
	}
	_, b := run(0)
	start := b.firstEnd - 2000
	if start <= 1000 || start > 1000+openDelayMaxMs {
		t.Errorf("first round opened at %d, want just after the poll at 1000", start)
	}
	if d := b.firstSeen - start; d < restMinMs || d > 2*(restMaxMs+2+5)+10 {
		t.Errorf("first round seen %d ms after it opened", d)
	}
	if per := float64(b.lastEnd-b.firstEnd) / float64(len(m.Stores)-1); per < 2240 || per > 2260 {
		t.Errorf("%.0f ms per round, want 2250 (closed at the poll after the deadline)", per)
	}
	if a, _ := run(40); a.firstSeen-(a.firstEnd-2000) < 40+restMinMs {
		t.Errorf("a house 40 ms ahead saw the first round at %d on its clock, %d after the opening", a.firstSeen, a.firstSeen-(a.firstEnd-2000))
	}
}

// Per-store accounting (StoreResult) adds up to each house's score: the leak report relies on it.
func TestStoreResultsAddUpToScore(t *testing.T) {
	m := maps.Default()
	cfg := core.DefaultGameConfig()
	cfg.PlayingTicks = 120
	r, err := Run(m, cfg, baselines(t, 20), Options{Seed: 11})
	if err != nil {
		t.Fatal(err)
	}
	owned := 0
	for _, h := range r.Houses {
		if len(h.StoreList) != h.Stores {
			t.Fatalf("%s: %d store results for %d stores", h.Name, len(h.StoreList), h.Stores)
		}
		var profit, revenue, paid int64
		for _, s := range h.StoreList {
			profit += s.Profit
			revenue += s.Revenue
			paid += s.Paid
			if s.Sold > s.Willing || s.Willing > s.Pool {
				t.Fatalf("%s/%s: sold %d, willing %d, pool %d", h.Name, s.Name, s.Sold, s.Willing, s.Pool)
			}
		}
		if got, want := profit, h.Score-cfg.StartingBalance; got != want {
			t.Fatalf("%s: store profits %d, score - start %d", h.Name, got, want)
		}
		if revenue != h.Revenue || paid != h.Tel.AuctionSpend {
			t.Fatalf("%s: revenue %d/%d, paid %d/%d", h.Name, revenue, h.Revenue, paid, h.Tel.AuctionSpend)
		}
		owned += h.Stores
	}
	if owned == 0 || r.Reservation <= 0 || r.MinPrice <= 0 {
		t.Fatalf("owned %d, reservation %v, min price %d", owned, r.Reservation, r.MinPrice)
	}
}

// Card #95 telemetry: the premium of a contract at its first activation pass is idle (it would have activated at
// the listed price too), decisive (only thanks to the premium) or missed (it did not activate); results unchanged.
func TestPremiumTelemetry(t *testing.T) {
	g, hs := oneStoreGame(t, 3, 100)
	sign := func(h int, qty int, price int64) *contract {
		r := g.apply(hs[h], core.Action{Kind: core.Sign, Supplier: 1, Store: int64(h + 1), Qty: qty, Price: price, Dur: 5}, 0, nil)
		if !r.OK {
			t.Fatalf("sign: %+v", r)
		}
		return g.contracts[len(g.contracts)-1]
	}
	sign(0, 30, 52) // premium 2: fits beside the others at 50 too -> idle
	sign(1, 40, 50)
	g.step()
	if hs[0].tel.PremiumSpend != 2*30*5 || hs[0].tel.PremiumT0 != 2*30*5 || hs[0].tel.PremiumIdle != 2*30*5 ||
		hs[0].tel.PremiumDecisive != 0 || hs[0].tel.PremiumMissed != 0 || hs[1].tel.PremiumSpend != 0 {
		t.Fatalf("idle: %+v / %+v", hs[0].tel, hs[1].tel)
	}
	// 30 free: a 20 at the listed price signed first, a 25 at +3 later. At 50 the 25 would queue behind the 20.
	sign(1, 20, 50)
	late := sign(2, 25, 53)
	g.step()
	if late.status != cActive || hs[2].tel.PremiumDecisive != 3*25*5 || hs[2].tel.PremiumIdle != 0 ||
		hs[2].tel.PremiumT0Decisive != 0 {
		t.Fatalf("decisive: status %d %+v", late.status, hs[2].tel)
	}
	// Nothing free: a +9 offer waits anyway -> missed.
	top := sign(0, 10, 59)
	g.step()
	if top.status != cQueued || hs[0].tel.PremiumMissed != 9*10*5 {
		t.Fatalf("missed: status %d %+v", top.status, hs[0].tel)
	}
}
