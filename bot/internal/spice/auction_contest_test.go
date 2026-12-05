package spice

import (
	"math"
	"testing"

	"hackitall/bot/internal/core"
)

// Card #86: per-rival contest model (auction_contest.go), each part on hand-built auction states.

func TestContestDefaultsOff(t *testing.T) {
	p := DefaultParams()
	if p.LiveRounds != 0 || p.TopBuyers != 0 || p.HoldLosses != 0 {
		t.Fatalf("card #86 switches must be off: liveRounds %d topBuyers %d holdLosses %d", p.LiveRounds, p.TopBuyers, p.HoldLosses)
	}
	for _, bad := range []string{`{"liveRounds": -1}`, `{"liveFactor": 1.5}`, `{"topBuyers": 3}`, `{"topBuyerShare": 0}`,
		`{"topBuyerCash": 1.2}`, `{"holdLosses": -1}`, `{"holdRatio": 0.9}`, `{"holdBudgetFrac": 0}`, `{"holdMu": -0.1}`} {
		if _, err := ParseParams([]byte(bad)); err == nil {
			t.Errorf("%s must be refused", bad)
		}
	}
	s := mustNew(t, `{"ladderPrice": 2, "rivalCond": 2}`)
	o := saleWorld(1)
	s.contestObserve(o)
	sold(o, 1, "r1", 66_000)
	o.Open = []core.Round{{ID: 102, StoreID: 2, EndsAtMs: o.NowMs + 10_000, Open: true}}
	s.contestObserve(o)
	if s.ct != nil {
		t.Fatal("defaults: no contest state is kept")
	}
	ix := newIndex(o)
	v := s.auctionView(o, ix)
	if s.dormant("r2") {
		t.Fatal("defaults: nobody is dormant")
	}
	if _, ok := s.holdLevel(o, ix, &v, ix.store[2]); ok {
		t.Fatal("defaults: no hold")
	}
}

// openNext closes nothing: it puts store id on sale (round 100+id) with 10 s to go.
func openNext(o *core.Obs, id int64) {
	o.Open = []core.Round{{ID: 100 + id, StoreID: id, EndsAtMs: o.NowMs + 10_000, Open: true}}
}

func TestLivenessDormantAndRestore(t *testing.T) {
	s := mustNew(t, `{"liveRounds": 3}`)
	o := saleWorld(1)
	team(o, "r3").Stores = 2 // full: never eligible
	lead(o, "r2", 500)       // r2 is seen bidding once
	for id := int64(1); id <= 3; id++ {
		s.contestObserve(o)
		if id == 1 {
			o.Open[0].Leader, o.Open[0].HighBid = "", 0
		}
		sold(o, id, "", 0) // nobody buys
		openNext(o, id+1)
	}
	s.contestObserve(o)
	if s.ct.elig["r1"] != 3 || s.ct.elig["r3"] != 0 {
		t.Fatalf("eligible rounds: r1 %d (want 3), r3 %d (want 0: no free slot)", s.ct.elig["r1"], s.ct.elig["r3"])
	}
	if !s.dormant("r1") {
		t.Fatal("r1: 3 rounds with a free slot and the cash, never seen bidding: dormant")
	}
	if s.dormant("r2") || s.dormant("r3") {
		t.Fatal("r2 bid once, r3 had no slot: neither is dormant")
	}
	// Fewer rounds than K: not yet.
	s2 := mustNew(t, `{"liveRounds": 4}`)
	s2.ct = s.ct
	if s2.dormant("r1") {
		t.Fatal("liveRounds 4: 3 eligible rounds are not enough")
	}
	// Its first bid seen restores it for good, even after more silent rounds.
	lead(o, "r1", 10)
	s.contestObserve(o)
	sold(o, 4, "", 0)
	openNext(o, 5)
	s.contestObserve(o)
	if s.dormant("r1") {
		t.Fatal("r1 led a round: restored")
	}
}

// The dormant discount lowers the sealed bid, and only through the rivals' contest probability.
func TestLivenessLowersTheSealedBid(t *testing.T) {
	play := func(params string) (int64, *Spice) {
		s := mustNew(t, params)
		o := saleWorld(1)
		for id := int64(1); id <= 3; id++ {
			s.contestObserve(o)
			sold(o, id, "", 0)
			openNext(o, id+1)
		}
		s.contestObserve(o)
		ix := newIndex(o)
		v := s.auctionView(o, ix)
		cap := s.bidCap(o, ix, &v, &o.Open[0])
		return s.v2Amount(o, ix, &v, &o.Open[0], nil, 1, cap, 1), s
	}
	base, _ := play(`{"auctionHorizon": 40}`)
	live, s := play(`{"auctionHorizon": 40, "liveRounds": 3}`)
	if !s.dormant("r1") || !s.dormant("r2") || !s.dormant("r3") {
		t.Fatal("setup: every rival is dormant")
	}
	if live >= base {
		t.Fatalf("every rival dormant: bid %d should be below %d", live, base)
	}
	same, _ := play(`{"auctionHorizon": 40, "liveRounds": 3, "liveFactor": 1}`)
	if same != base {
		t.Fatalf("liveFactor 1 is no discount: %d vs %d", same, base)
	}
}

// topWorld: r1 bought store 1 for 66k out of its fresh 100k (a big win); r2 and r3 are fresh with free slots.
func topWorld(t *testing.T, params string) (*Spice, *core.Obs, *index, auctionView) {
	s := mustNew(t, params)
	o := saleWorld(1)
	s.contestObserve(o)
	sold(o, 1, "r1", 66_000)
	openNext(o, 2)
	s.contestObserve(o)
	ix := newIndex(o)
	v := s.auctionView(o, ix)
	return s, o, ix, v
}

func TestTopBuyersPriceTheBestStores(t *testing.T) {
	off, o, ix, v := topWorld(t, `{"ladderPrice": 2, "rivalCond": 2}`)
	on, _, _, _ := topWorld(t, `{"ladderPrice": 2, "rivalCond": 2, "topBuyers": 1}`)
	if on.ct.freshWins != 1 || len(on.ct.big) != 1 || math.Abs(on.ct.big[0]-0.66) > 1e-9 || !on.ct.bigBy["r1"] {
		t.Fatalf("big wins: fresh %d big %v by %v", on.ct.freshWins, on.ct.big, on.ct.bigBy)
	}
	// Best stores still for sale by expected customers: store 2 (two zones) is on sale; then the A stores.
	type pr struct{ off, on float64 }
	got := map[int64]pr{}
	for id := int64(2); id <= 10; id++ {
		a, ok1 := off.ladderAltPrice(o, ix, &v, ix.store[id])
		b, ok2 := on.ladderAltPrice(o, ix, &v, ix.store[id])
		if !ok1 || !ok2 {
			t.Fatalf("store %d not priced", id)
		}
		if b < a-1e-6 {
			t.Errorf("store %d: top buyers never lower the ladder: %.0f < %.0f", id, b, a)
		}
		got[id] = pr{a, b}
	}
	// n = 2 fresh rivals, p = 1/(1+1): P(M>=1) = 0.75 on the best store, P(M>=2) = 0.25 on the second.
	best := got[2]
	if want := 0.75*0.66*100_000 + 0.25*best.off; best.off < want && math.Abs(best.on-want) > 1 {
		t.Errorf("best store: %.0f, want %.0f (ladder %.0f)", best.on, want, best.off)
	}
	raised := 0
	for _, x := range got {
		if x.on > x.off+1e-6 {
			raised++
		}
	}
	if raised > 2 {
		t.Errorf("two fresh rivals raise at most two stores, raised %d", raised)
	}
	// No big win seen: nothing changes.
	quiet, o2, ix2, v2 := topWorld(t, `{"ladderPrice": 2, "rivalCond": 2, "topBuyers": 1, "topBuyerShare": 0.7}`)
	for id := int64(2); id <= 10; id++ {
		a, _ := off.ladderAltPrice(o2, ix2, &v2, ix2.store[id])
		b, _ := quiet.ladderAltPrice(o2, ix2, &v2, ix2.store[id])
		if a != b {
			t.Fatalf("store %d: no win above 70%% of the cash, yet %.0f vs %.0f", id, b, a)
		}
	}
	// Spent rivals are no top buyers.
	spent, o3, _, _ := topWorld(t, `{"ladderPrice": 2, "rivalCond": 2, "topBuyers": 1}`)
	team(o3, "r2").Balance, team(o3, "r3").Balance = 50_000, 50_000
	ix3 := newIndex(o3)
	v3 := spent.auctionView(o3, ix3)
	o3.NowMs++ // new cache key
	for id := int64(2); id <= 10; id++ {
		a, _ := off.ladderAltPrice(o3, ix3, &v3, ix3.store[id])
		b, _ := spent.ladderAltPrice(o3, ix3, &v3, ix3.store[id])
		if b > a+1e-6 {
			t.Fatalf("store %d: no rival holds 90%% of its cash, yet raised %.0f > %.0f", id, b, a)
		}
	}
}

func TestBinomSurvival(t *testing.T) {
	s := binomSurvival(2, 0.5)
	want := []float64{1, 0.75, 0.25}
	for j := range want {
		if math.Abs(s[j]-want[j]) > 1e-12 {
			t.Fatalf("P(M>=%d) = %v, want %v", j, s[j], want[j])
		}
	}
	if s := binomSurvival(0, 0.3); len(s) != 1 || s[0] != 1 {
		t.Fatalf("n=0: %v", s)
	}
}

// holdWorld: we bid 40k on stores 1 and 2 and lost both at 66k to r1 and r2; store id is on sale.
func holdWorld(t *testing.T, params string, onSale int64) (*Spice, *core.Obs, *index, auctionView) {
	s := mustNew(t, params)
	o := saleWorld(1)
	for id := int64(1); id <= 2; id++ {
		s.contestObserve(o)
		s.bids[100+id] = &bidState{amount: 40_000}
		sold(o, id, []string{"", "r1", "r2"}[id], 66_000)
		openNext(o, id+1)
	}
	if onSale != 3 {
		openNext(o, onSale)
	}
	s.contestObserve(o)
	ix := newIndex(o)
	v := s.auctionView(o, ix)
	return s, o, ix, v
}

func TestHoldRaisesCapAndBidOnTopTargets(t *testing.T) {
	const params = `{"auctionHorizon": 200, "holdLosses": 2}`
	s, o, ix, v := holdWorld(t, params, 3)
	if len(s.ct.losses) != 2 {
		t.Fatalf("losses at >= 1.25x our bid: %v", s.ct.losses)
	}
	level, ok := s.holdLevel(o, ix, &v, ix.store[3])
	if !ok || math.Abs(level-1.05*66_000) > 1e-6 {
		t.Fatalf("store 3 (a best store left): hold %v at %.0f, want 69300", ok, level)
	}
	base, _, _, _ := holdWorld(t, `{"auctionHorizon": 200}`, 3)
	capOff := base.bidCap(o, ix, &v, &o.Open[0])
	capOn := s.bidCap(o, ix, &v, &o.Open[0])
	if capOn <= capOff {
		t.Fatalf("hold: cap %d should rise above %d", capOn, capOff)
	}
	if capOn > int64(math.Ceil(level)) {
		t.Fatalf("hold: cap %d above the hold level %.0f", capOn, level)
	}
	free := o.Balance - v.committed
	if float64(capOn) > 0.8*float64(free-2*v.wc)+1 {
		t.Fatalf("hold: cap %d above the budget fraction of %d (wc %d)", capOn, free, v.wc)
	}
	amt := s.holdAmount(o, ix, &v, &o.Open[0], capOn, 1)
	if amt != capOn && amt < int64(level) {
		t.Fatalf("hold: decisive bid %d, want >= %.0f or the cap %d", amt, level, capOn)
	}
	// A C store, with four A stores better than it, is not a top-2 target.
	s7, o7, ix7, v7 := holdWorld(t, params, 7)
	if _, ok := s7.holdLevel(o7, ix7, &v7, ix7.store[7]); ok {
		t.Fatal("store 7 is not among our two best: no hold")
	}
	// One loss is not enough.
	s1, o1, ix1, v1 := holdWorld(t, `{"auctionHorizon": 200, "holdLosses": 3}`, 3)
	if _, ok := s1.holdLevel(o1, ix1, &v1, ix1.store[3]); ok {
		t.Fatal("holdLosses 3: two losses do not hold")
	}
	// No rival with a free slot can pay that much any more: no hold.
	sp, op, _, _ := holdWorld(t, params, 3)
	team(op, "r3").Balance = 30_000
	team(op, "r1").Stores, team(op, "r2").Stores = 2, 2
	ixp := newIndex(op)
	vp := sp.auctionView(op, ixp)
	if _, ok := sp.holdLevel(op, ixp, &vp, ixp.store[3]); ok {
		t.Fatal("rivals spent: no hold")
	}
	// holdByWinners: r1 and r2 won at 66k and have 34k left; r3 (100k) never beat us: no hold.
	sw, ow, ixw, vw := holdWorld(t, `{"auctionHorizon": 200, "holdLosses": 2, "holdByWinners": true}`, 3)
	if !sw.ct.lossBy["r1"] || !sw.ct.lossBy["r2"] || sw.ct.lossBy["r3"] {
		t.Fatalf("loss winners: %v", sw.ct.lossBy)
	}
	if _, ok := sw.holdLevel(ow, ixw, &vw, ixw.store[3]); ok {
		t.Fatal("holdByWinners: the winners cannot pay 66k again: no hold")
	}
	team(ow, "r1").Balance = 90_000
	ixw = newIndex(ow)
	vw = sw.auctionView(ow, ixw)
	if _, ok := sw.holdLevel(ow, ixw, &vw, ixw.store[3]); !ok {
		t.Fatal("holdByWinners: r1 can pay 66k again: hold")
	}
	// A loss at less than 1.25x our bid does not count.
	sc := mustNew(t, `{"holdLosses": 1}`)
	oc := saleWorld(1)
	sc.contestObserve(oc)
	sc.bids[101] = &bidState{amount: 60_000}
	sold(oc, 1, "r1", 66_000)
	openNext(oc, 2)
	sc.contestObserve(oc)
	if len(sc.ct.losses) != 0 {
		t.Fatalf("66k over our 60k is not a big loss: %v", sc.ct.losses)
	}
}
