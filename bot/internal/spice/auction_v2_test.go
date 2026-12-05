package spice

import (
	"math"
	"strconv"
	"testing"

	"hackitall/bot/internal/core"
)

// Card #60 (auction v2): hidden-window snipe (N2), shelf-capped profit rate (N3b), opportunity-cost cap (N3)
// and the log-normal sealed-bid optimizer (N4).

// v2Off turns every card #60 switch off: main + #57.
const v2Off = `{"hiddenWindowSnipe": false, "auctionShelfCap": false, "auctionOptV2": false}`

func TestV2Defaults(t *testing.T) {
	p := DefaultParams()
	if !p.HiddenWindowSnipe || p.HiddenTargetMs != 175 || !p.AuctionShelfCap || !p.AuctionOptV2 ||
		p.AuctionHorizon != 70 || p.SealedBidSigma != 0.30 || p.WinProbPrior != 0.50 {
		t.Fatalf("card #60 defaults: %+v", p)
	}
	off := parseFile(t, "../../params/auction-v2-off.json")
	want := p
	want.HiddenWindowSnipe, want.AuctionShelfCap, want.AuctionOptV2 = false, false, false
	if off != want {
		t.Fatalf("auction-v2-off.json is not the defaults with the three v2 switches off: %+v", off)
	}
	for _, bad := range []string{`{"auctionHorizon": 0}`, `{"sealedBidSigma": 0}`, `{"winProbPrior": 0}`,
		`{"winProbPrior": 1.5}`, `{"hiddenTargetMs": -1}`} {
		if _, err := ParseParams([]byte(bad)); err == nil {
			t.Errorf("%s must be refused", bad)
		}
	}
}

// ---- N2: hidden-window lead ----

func TestV2HiddenWindowLead(t *testing.T) {
	o := auctionWorld()
	for _, tc := range []struct {
		name    string
		roundS  int
		rtt     float64
		want    int64
		failure int // snipe misses
	}{
		{"10 s round, no RTT yet: 60 ms prior", 10, 0, 90 + 175, 0},
		{"2 s arena round, no RTT yet: 25 ms prior", 2, 0, 38 + 175, 0},
		{"low RTT 40 ms", 10, 40, 30 + 175, 0},
		{"finals RTT 140 ms", 10, 140, 105 + 175, 0},
		{"high RTT 600 ms", 10, 600, 450 + 175, 0},
		{"huge RTT on a 2 s round: clamped to half the round", 2, 3000, 1000, 0},
		{"two genuine expiries widen by 150", 10, 140, 105 + 175 + 150, 2},
		{"three expiries widen by 300", 10, 140, 105 + 175 + 300, 3},
	} {
		s := mustNew(t, `{"snipeTailLead": false}`) // card #60's formula; card #65's tail: TestTailLead*
		o.Set.RoundSeconds = tc.roundS
		s.rttMs, s.snipeMisses = tc.rtt, tc.failure
		if got := s.effectiveSnipeLead(o, 500); got != tc.want {
			t.Errorf("%s: lead %d, want %d", tc.name, got, tc.want)
		}
	}
	// Never below 120 ms.
	s := mustNew(t, `{"hiddenTargetMs": 0, "snipeTailLead": false}`)
	o.Set.RoundSeconds = 10
	if got := s.effectiveSnipeLead(o, 500); got != 120 {
		t.Errorf("floor: lead %d, want 120", got)
	}
	// Off: main's lead.
	s = mustNew(t, v2Off)
	if got := s.effectiveSnipeLead(o, 500); got != 350 {
		t.Errorf("v2 off: lead %d, want 350", got)
	}
}

// Under the finals latency model (one-way 20-120 ms, +0-10 ms jitter, +-10 ms clock skew), a bid sent at
// deadline - lead arrives after the 250 ms poll (no rival sees it in time) and well before the deadline.
func TestV2HiddenWindowArrivalUnderFinalsLatency(t *testing.T) {
	o := auctionWorld()
	o.Set.RoundSeconds = 10
	for oneWay := 20.0; oneWay <= 120; oneWay += 5 {
		s := mustNew(t, "")
		s.rttMs = 2 * oneWay
		lead := s.effectiveSnipeLead(o, 500)
		for _, noise := range []float64{-10, 0, 10, 20} { // skew -10..+10 plus jitter 0..10
			arrival := float64(lead) - (oneWay + noise) // ms before the deadline
			if arrival >= 250 || arrival < 150 {
				t.Errorf("one-way %.0f (%+.0f): lead %d arrives %.0f ms before the deadline", oneWay, noise, lead, arrival)
			}
		}
	}
}

// ZONE_PARALLEL: the best store still bids last, the others one cooldown earlier each.
func TestV2ParallelStaggerKeepsBestStoreLast(t *testing.T) {
	s := mustNew(t, "")
	o := saleWorld(1)
	o.Set.Parallel = true
	end := o.Open[0].EndsAtMs
	o.Open = append(o.Open, core.Round{ID: 103, StoreID: 3, EndsAtMs: end, Open: true})
	_, wake := s.Act(o)
	lead := s.effectiveSnipeLead(o, cooldownMs(o))
	// Store 3 (weaker) is either skipped (no surplus over the alternatives) or fires one cooldown earlier.
	if wake != end-lead && wake != end-lead-(cooldownMs(o)+50) {
		t.Fatalf("wake %d, want %d or %d", wake, end-lead, end-lead-(cooldownMs(o)+50))
	}
	o.NowMs = end - lead
	acts, _ := s.Act(o)
	if b := kinds(acts, core.Bid); len(b) != 1 || b[0].Round != 101 {
		t.Fatalf("the best store bids at the hidden-window time: %v", acts)
	}
}

// ---- N3b: shelf-capped profit rate ----

func TestV2StoreProfitPerTickShelfCap(t *testing.T) {
	s := mustNew(t, "")
	o := saleWorld(1)
	ix := newIndex(o)
	r, c := s.m.reservation(ix), s.m.unitCost(ix)
	cust := 300.0
	free := s.m.storeProfitPerTick(ix, cust, 1000)
	if want := cust * s.m.profitPerCustomer(ix, s.m.monopolyPrice(ix)); math.Abs(free-want) > 1e-6*want {
		t.Fatalf("unconstrained shelf: %v, want %v", free, want)
	}
	if unknown := s.m.storeProfitPerTick(ix, cust, 0); math.Abs(unknown-free) > 1e-6*free {
		t.Fatalf("shelf unknown (0): %v, want %v", unknown, free)
	}
	tiny := s.m.storeProfitPerTick(ix, cust, 20)
	if !(tiny > 0 && tiny < free/2) {
		t.Fatalf("shelf 20 binds: %v vs %v", tiny, free)
	}
	// The closed form is the best price under the shelf: brute force (p - c) min(q(p), shelf).
	for _, shelf := range []int{5, 20, 60, 150, 300} {
		pool := cust * s.m.dpc
		best := 0.0
		for p := c; p <= r; p += 0.01 {
			q := math.Min(pool*math.Max(0, 1-p/r), float64(shelf))
			best = math.Max(best, (p-c)*q)
		}
		if got := s.m.storeProfitPerTick(ix, cust, shelf); math.Abs(got-best) > 0.01*best+1 {
			t.Errorf("shelf %d: %v, brute force %v", shelf, got, best)
		}
	}
	// Off: the shelf is ignored, and the auction value is main's.
	off := mustNew(t, v2Off)
	if got := off.m.storeProfitPerTick(ix, cust, 20); math.Abs(got-free) > 1e-6*free {
		t.Fatalf("AuctionShelfCap off: %v, want %v", got, free)
	}
	st := *ix.store[1]
	st.Shelf = 20
	v := off.auctionView(o, ix)
	vOn := s.auctionView(o, ix)
	if s.auctionStoreValue(ix, &vOn, &st) >= off.auctionStoreValue(ix, &v, &st) {
		t.Fatal("a tiny shelf must lower the store's auction value")
	}
}

// ---- N3: opportunity-cost cap ----

// abundant: 10 stores, rivals' free slots 6: three stores are guaranteed leftovers.
func TestV2CapAbundantMap(t *testing.T) {
	s := mustNew(t, "")
	o := saleWorld(1)
	ix := newIndex(o)
	v := s.auctionView(o, ix)
	super := s.bidCap(o, ix, &v, &o.Open[0])
	wc := s.m.workingCapital(ix)
	if super < 50_000 || super > o.Balance-2*wc {
		t.Fatalf("super store (two zones): cap %d, want high but keeping two working capitals (%d)", super, wc)
	}
	o = saleWorld(3)
	ix = newIndex(o)
	v = s.auctionView(o, ix)
	if weak := s.bidCap(o, ix, &v, &o.Open[0]); weak >= super/4 {
		t.Fatalf("weak one-zone store early in an abundant sale: cap %d (super %d)", weak, super)
	}
	// Order independence: the cap of a store does not depend on which of two open rounds is evaluated first.
	o = saleWorld(1)
	o.Open = append(o.Open, core.Round{ID: 102, StoreID: 2, EndsAtMs: o.Open[0].EndsAtMs, Open: true})
	ix = newIndex(o)
	v = s.auctionView(o, ix)
	a1, a2 := s.bidCap(o, ix, &v, &o.Open[0]), s.bidCap(o, ix, &v, &o.Open[1])
	if b2, b1 := s.bidCap(o, ix, &v, &o.Open[1]), s.bidCap(o, ix, &v, &o.Open[0]); a1 != b1 || a2 != b2 {
		t.Fatalf("caps depend on the evaluation order: (%d,%d) vs (%d,%d)", a1, a2, b1, b2)
	}
}

// cheap drill (finals40-09-like): R = k*avgPrice drops so standalone pi drops, yet once the room shows
// real-credit bids on closed rounds, v2 tracks the room clearing price instead of collapsing 40% below market.
func TestV2CapCheapDrillMap(t *testing.T) {
	s := mustNew(t, "")
	cheap := saleWorld(1) // super-store on sale
	for i := range cheap.Suppliers {
		cheap.Suppliers[i].Price = 12 + int64(i%3)
	}
	// Show the room paying 35k for comparable stores.
	sold(cheap, 2, "r1", 35_000)
	ix := newIndex(cheap)
	v := s.auctionView(cheap, ix)
	s.guardObserve(cheap, ix, &v)
	c := s.bidCap(cheap, ix, &v, &cheap.Open[0])
	wc := s.m.workingCapital(ix)
	if c < 25_000 || c > cheap.Balance-2*wc {
		t.Fatalf("cheap drill super-store with 35k room history: cap %d (balance %d, wc %d)", c, cheap.Balance, wc)
	}
	worth, avail := s.v2Worth(cheap, ix, &v, ix.store[1])
	if float64(c) > math.Min(worth, avail)+1 {
		t.Fatalf("cap %d above min(worth %.0f, avail %.0f)", c, worth, avail)
	}
}

// scarce: few stores left for rivals' free slots (no guaranteed leftover): the weak store's cap is not starved.
func TestV2CapScarceMap(t *testing.T) {
	s := mustNew(t, "")
	o := saleWorld(3)
	ix := newIndex(o)
	v := s.auctionView(o, ix)
	abundant := s.bidCap(o, ix, &v, &o.Open[0])
	o = saleWorld(3)
	sold(o, 8, "", 0)
	sold(o, 9, "", 0)
	sold(o, 10, "", 0) // left: 1-7 (S = 7), rivals' free slots 6: S-1-F = 0 < k = 2
	ix = newIndex(o)
	v = s.auctionView(o, ix)
	if v.desperate {
		t.Fatal("six chances left: not desperate")
	}
	scarce := s.bidCap(o, ix, &v, &o.Open[0])
	if scarce <= abundant || scarce < 10_000 {
		t.Fatalf("scarce map: weak store cap %d, abundant %d", scarce, abundant)
	}
}

// ---- N4: sealed-bid optimizer ----

// sealedWorld: store 1 on sale, every rival seen paying `market` for it (price per customer history).
func sealedWorld(t *testing.T, horizon float64, market float64) (*Spice, *core.Obs, *index, auctionView, int64, float64) {
	s := mustNew(t, `{"auctionHorizon": `+strconv.FormatFloat(horizon, 'f', -1, 64)+`}`)
	o := saleWorld(1)
	ix := newIndex(o)
	v := s.auctionView(o, ix)
	q := s.m.expectedCustomers(ix, ix.store[1], v.closed)
	for _, r := range []string{"r1", "r2", "r3"} {
		s.v2State().ppc[r] = []float64{market / q}
	}
	worth, _ := s.v2Worth(o, ix, &v, ix.store[1])
	return s, o, ix, v, s.bidCap(o, ix, &v, &o.Open[0]), worth
}

func TestV2SealedBidShadesWhenCapNearMarket(t *testing.T) {
	const market = 30_000
	s, o, ix, v, cap, worth := sealedWorld(t, 20, market)
	if worth < market || worth > 1.3*market {
		t.Fatalf("setup: worth %.0f should be just above the market %d", worth, market)
	}
	amt := s.v2Amount(o, ix, &v, &o.Open[0], nil, 1, cap, 1)
	if amt >= cap-500 || amt < market*9/10 {
		t.Fatalf("cap %d near the market %d: shade, got %d", cap, market, amt)
	}
}

func TestV2SealedBidDecisiveWhenCapFarAboveMarket(t *testing.T) {
	const market = 30_000
	s, o, ix, v, cap, worth := sealedWorld(t, 120, market)
	if worth < 3*market {
		t.Fatalf("setup: worth %.0f should be far above the market", worth)
	}
	amt := s.v2Amount(o, ix, &v, &o.Open[0], nil, 1, cap, 1)
	if amt < market*14/10 || amt > cap {
		t.Fatalf("cap %d far above the market %d: bid decisively, got %d", cap, market, amt)
	}
	// Through the whole Act at the hidden-window time.
	o.NowMs = o.Open[0].EndsAtMs - s.effectiveSnipeLead(o, cooldownMs(o))
	acts, _ := s.Act(o)
	if b := kinds(acts, core.Bid); len(b) != 1 || b[0].Amount < market*14/10 || b[0].Amount > cap {
		t.Fatalf("Act: %v (cap %d)", acts, cap)
	}
}

func TestV2SealedBidLeaderCannotRaiseAndRecovery(t *testing.T) {
	s := mustNew(t, "")
	o := saleWorld(1)
	// Only r1 can still buy, and it leads: it cannot raise, so one credit above it wins.
	team(o, "r2").Stores, team(o, "r3").Stores = 2, 2
	lead(o, "r1", 20_000)
	ix := newIndex(o)
	v := s.auctionView(o, ix)
	cap := s.bidCap(o, ix, &v, &o.Open[0])
	base := effectiveBase(o, &o.Open[0], nil)
	amt := s.v2Amount(o, ix, &v, &o.Open[0], nil, base, cap, base)
	if amt < base || amt > base+19 {
		t.Fatalf("the leader cannot raise: bid %d, base %d", amt, base)
	}
	// After a BID_TOO_LOW the optimizer never bids below main's recovery step.
	b := &bidState{lowHits: 1, floor: 20_000}
	legacy := base + (cap-base)*8/10
	if amt := s.v2Amount(o, ix, &v, &o.Open[0], b, base, cap, legacy); amt < legacy || amt > cap {
		t.Fatalf("recovery: %d, want >= %d and <= cap %d", amt, legacy, cap)
	}
}

// Copies of spice in self-play never tie: the jitter depends on the seed, stays within the cap.
func TestV2SealedBidJitter(t *testing.T) {
	seen := map[int64]bool{}
	for seed := int64(1); seed <= 8; seed++ {
		s, err := New([]byte(`{"auctionHorizon": 20}`), seed)
		if err != nil {
			t.Fatal(err)
		}
		o := saleWorld(1)
		ix := newIndex(o)
		v := s.auctionView(o, ix)
		q := s.m.expectedCustomers(ix, ix.store[1], v.closed)
		for _, r := range []string{"r1", "r2", "r3"} {
			s.v2State().ppc[r] = []float64{30_000 / q}
		}
		cap := s.bidCap(o, ix, &v, &o.Open[0])
		amt := s.v2Amount(o, ix, &v, &o.Open[0], nil, 1, cap, 1)
		if amt > cap {
			t.Fatalf("seed %d: %d above cap %d", seed, amt, cap)
		}
		seen[amt] = true
	}
	if len(seen) < 3 {
		t.Fatalf("jitter: only %d different bids over 8 seeds", len(seen))
	}
}

// ---- room model ----

func TestV2ObserveWhaleFilterAndWinRate(t *testing.T) {
	s := mustNew(t, "")
	o := saleWorld(1)
	ix := newIndex(o)
	v := s.auctionView(o, ix)
	// r1 places 40k with 8 s of 10 left, nobody near it: an early whale.
	lead(o, "r1", 40_000)
	s.v2Observe(o, ix, &v)
	sold(o, 1, "r1", 40_000)
	team(o, "r1").Stores = 2 // and it is full now
	o.Open = nil
	ix = newIndex(o)
	v = s.auctionView(o, ix)
	s.v2Observe(o, ix, &v)
	w := s.v2State()
	if len(w.ppc["r1"]) != 1 || len(w.room) != 0 || s.rep["av2_whale"] != 1 {
		t.Fatalf("whale: own %v room %v rep %v", w.ppc["r1"], w.room, s.rep)
	}
	// A late market-clearing price goes into the room's history.
	o.Open = []core.Round{{ID: 102, StoreID: 2, EndsAtMs: o.NowMs + 10_000, Open: true}}
	o.NowMs = o.Open[0].EndsAtMs - 200
	lead(o, "r2", 25_000)
	ix = newIndex(o)
	v = s.auctionView(o, ix)
	s.v2Observe(o, ix, &v)
	sold(o, 2, "r2", 25_000)
	o.Open = nil
	ix = newIndex(o)
	v = s.auctionView(o, ix)
	s.v2Observe(o, ix, &v)
	if len(w.room) != 1 {
		t.Fatalf("late price: room %v", w.room)
	}
	// Win rate: two contested losses in a row cut omega hard, a win raises it; clamped to [0.25, 0.85].
	w.omega = 0.5
	for id := int64(3); id <= 4; id++ {
		s.bids[100+id] = &bidState{amount: 10_000, highAt: 5_000}
		sold(o, id, "r3", 12_000)
	}
	ix = newIndex(o)
	v = s.auctionView(o, ix)
	s.v2Observe(o, ix, &v)
	if w.omega >= 0.5*0.8*0.8 || w.omega < 0.25 {
		t.Fatalf("after two losses: omega %v", w.omega)
	}
	low := w.omega
	s.bids[105] = &bidState{amount: 10_000, highAt: 5_000}
	sold(o, 5, "us", 10_000)
	ix = newIndex(o)
	v = s.auctionView(o, ix)
	s.v2Observe(o, ix, &v)
	if w.omega <= low || w.omega > 0.85 {
		t.Fatalf("after a win: omega %v (was %v)", w.omega, low)
	}
}

// ---- safety: never end without a store ----

func TestV2KeepsAntiDNQGuarantees(t *testing.T) {
	// Desperate (rivals can absorb every store left): the survival cap, immediately against a rival bid.
	s := mustNew(t, "")
	o := auctionWorld()
	for i, id := range []int64{1, 2, 3} {
		o.Stores[id-1].Owner = o.Teams[1+i].Name
		o.Teams[1+i].Stores = 1
		o.Closed = append(o.Closed, core.Round{ID: id, StoreID: id, Winner: o.Teams[1+i].Name})
	}
	o.Open[0].HighBid, o.Open[0].Leader = 30_000, "r1"
	acts, _ := s.Act(o)
	want := o.Balance - s.m.workingCapital(newIndex(o))
	if b := kinds(acts, core.Bid); len(b) != 1 || b[0].Amount != want {
		t.Fatalf("desperate: all-in %d at once, got %v", want, acts)
	}
	// Calm (rule 1) near the end with no store: the failsafe minimum bid on an unbid round.
	s = mustNew(t, "")
	o = recordedA()
	acts, _ = s.Act(o)
	if b := kinds(acts, core.Bid); len(b) != 1 || b[0].Amount != 1 {
		t.Fatalf("failsafe: %v", acts)
	}
	// End window with no store: even a store with no surplus over the alternatives gets a cap >= the base.
	s = mustNew(t, "")
	o = recordedA()
	lead(o, "r3", 500)
	ix := newIndex(o)
	v := s.auctionView(o, ix)
	if c := s.bidCap(o, ix, &v, &o.Open[0]); c < 501 {
		t.Fatalf("end window: cap %d below the base", c)
	}
}

// A whole sale against rivals that outbid us on the best stores: we still end with a store, never bid twice at
// once on a round, never bid above our cash.
func TestV2WholeSaleEndsWithAStore(t *testing.T) {
	for _, hidden := range []bool{false, true} {
		s := mustNew(t, "")
		o := saleWorld(1)
		if hidden {
			for i := range o.Stores {
				o.Stores[i].ZonesKnown, o.Stores[i].Zones = false, nil
			}
		}
		rivals := []string{"r1", "r2", "r3"}
		won := 0
		for id := int64(1); id <= 10; id++ {
			o.Open = []core.Round{{ID: 100 + id, StoreID: id, EndsAtMs: o.NowMs + 10_000, Open: true}}
			if hidden {
				o.Stores[id-1].Zones, o.Stores[id-1].ZonesKnown = saleWorld(1).Stores[id-1].Zones, true
			}
			for now := o.NowMs; now < o.Open[0].EndsAtMs; now += 50 {
				o.NowMs = now
				acts, _ := s.Act(o)
				o.Results = nil
				for _, a := range kinds(acts, core.Bid) {
					if a.Amount <= o.Open[0].HighBid || a.Amount > o.Balance {
						t.Fatalf("bid %d (high %d, balance %d)", a.Amount, o.Open[0].HighBid, o.Balance)
					}
					o.Results = append(o.Results, core.Result{Action: a, OK: true})
					lead(o, o.Me, a.Amount)
				}
			}
			// Hidden-window snipers: a rival with a free slot beats us on every store but the last three.
			if o.Open[0].Leader == o.Me && id <= 7 {
				for _, r := range rivals {
					if team(o, r).Stores < 2 {
						lead(o, r, o.Open[0].HighBid+1_000)
						break
					}
				}
			}
			o.NowMs = o.Open[0].EndsAtMs + 300
			if o.Open[0].Leader == o.Me {
				won++
			}
			sold(o, id, o.Open[0].Leader, o.Open[0].HighBid)
		}
		if s.rep["panics"] != 0 || won == 0 {
			t.Fatalf("hidden zones %v: won %d, report %v", hidden, won, s.rep)
		}
	}
}

// ---- backward compatibility ----

// With the three switches off, the auction is main + #57: main's lead, main's cap (Alpha x V, rule 3) and
// main's value formula, and no v2 state.
func TestV2OffIsMain(t *testing.T) {
	s := mustNew(t, v2Off)
	o := saleWorld(1)
	o.Stores[0].Shelf = 20
	ix := newIndex(o)
	v := s.auctionView(o, ix)
	st := ix.store[1]
	if got := s.effectiveSnipeLead(o, 500); got != s.p.SnipeLeadMs {
		t.Fatalf("lead %d", got)
	}
	tt, _ := s.m.totalTicks(o)
	if tt > s.p.AuctionRefTicks {
		tt = s.p.AuctionRefTicks
	}
	mc := s.marginalCustomers(ix, &v, st)
	want := float64(tt-2) * mc * s.m.profitPerCustomer(ix, s.m.monopolyPrice(ix)) * s.p.ValueRealization
	if got := s.auctionStoreValue(ix, &v, st); got != want {
		t.Fatalf("value %v, main %v", got, want)
	}
	free := o.Balance - v.committed
	main := s.guardCap(o, ix, &v, &o.Open[0], st, s.legacyCap(o, ix, &v, st, free))
	main = math.Min(math.Min(main, float64(v.ri.maxCash+1)), float64(free))
	if got := s.bidCap(o, ix, &v, &o.Open[0]); got != int64(main) {
		t.Fatalf("cap %d, main %d", got, int64(main))
	}
	o.NowMs = o.Open[0].EndsAtMs - s.p.SnipeLeadMs
	if _, _ = s.Act(o); s.gd != nil && s.gd.v2 != nil {
		t.Fatal("v2 state built with AuctionOptV2 off")
	}
	if s.rep["av2_bids"] != 0 {
		t.Fatalf("v2 optimizer used: %v", s.rep)
	}
}
