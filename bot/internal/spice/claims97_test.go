package spice

import (
	"math"
	"reflect"
	"testing"

	"hackitall/bot/internal/core"
)

// Card #97, claim E1: a rival's outbid (never paid) bid cannot inflate spice's v2 room price. v2Observe
// (auction_guard.go v2Observe, the closed-round loop) learns the room's and each rival's price per customer
// from the price the WINNER paid only; an outbid leader only reaches w.leaders / earlyHigh (the contested and
// whale tests). guardObserve (rule 3's memory, g.show) does keep every leader's high, outbid ones included.
//
// In SEQUENTIAL an outbid high is always below the round's final price (every accepted bid exceeds the
// previous high, AuctionService.placeBid), and the engine cannot close a SEQUENTIAL round FALLBACK in normal
// play (closeRound skips the top bidder only when it is ineligible or cannot pay, and neither its store count
// nor its balance can change while the only open round runs). FALLBACK needs ZONE_PARALLEL (or an admin
// action); there the closed event carries the unpaid top bid and no price (live/world.go, sim/auction.go
// public), and spice keeps it out of the room price too (TestClaim97FallbackHighNotInRoom).

// observe97 runs spice's two auction observers exactly as auction() does, without deciding a bid.
func observe97(s *Spice, o *core.Obs) {
	ix := newIndex(o)
	v := s.auctionView(o, ix)
	s.guardObserve(o, ix, &v)
	s.v2Observe(o, ix, &v)
}

// claim97Arm plays round 1 (store onSale1): optionally r1 leads early at x, then r2 leads late at y and wins
// paying y. Then the round of store next opens (10 s left).
func claim97Arm(t *testing.T, outbid bool, onSale1, next, x, y int64) (*Spice, *core.Obs) {
	t.Helper()
	s := mustNew(t, "")
	o := saleWorld(onSale1)
	end := o.Open[0].EndsAtMs
	if outbid {
		o.NowMs = end - 8_000 // early: more than half the round left
		lead(o, "r1", x)
		observe97(s, o)
	}
	o.NowMs = end - 1_000
	lead(o, "r2", y)
	observe97(s, o)
	o.NowMs = end + 10
	sold(o, onSale1, "r2", y)
	o.Open = []core.Round{{ID: 100 + next, StoreID: next, EndsAtMs: o.NowMs + 10_000, Open: true}}
	observe97(s, o)
	return s, o
}

func TestClaim97OutbidBidNotInRoomPrice(t *testing.T) {
	const x, y = 30_000, 40_000
	s, o := claim97Arm(t, true, 1, 2, x, y)
	w := s.v2State()
	q := w.q[1]
	if q <= 0 {
		t.Fatalf("no expected customers recorded for store 1")
	}
	if len(w.room) != 1 || math.Abs(w.room[0]-float64(y)/q) > 1e-9 {
		t.Fatalf("room = %v, want exactly [%v] (the paid %d / q %.2f)", w.room, float64(y)/q, y, q)
	}
	if _, ok := w.ppc["r1"]; ok {
		t.Fatalf("the outbid r1 got a price history: %v", w.ppc["r1"])
	}
	if len(w.ppc["r2"]) != 1 || w.ppc["r2"][0] != w.room[0] {
		t.Fatalf("r2's history %v, want [%v]", w.ppc["r2"], w.room[0])
	}
	// Rule 3's memory does keep the outbid high, bounded by what the round finally cost.
	if g := s.gd; g == nil || g.shown["r1"][1] != x || g.shown["r2"][1] != y {
		t.Fatalf("g.shown = %v", s.gd.shown)
	}
	_ = o
}

// The same history with and without r1's outbid bid: the next round's v2 cap, bid cap and the decisive bid
// spice sends must not move. Checked for a comparable next store (2: two zones like store 1, the store whose
// customers are within GuardCompTol of store 1's) and a smaller one (3).
func TestClaim97OutbidBidDoesNotMoveNextCap(t *testing.T) {
	for _, next := range []int64{2, 3} {
		for _, x := range []int64{20_000, 39_999} {
			with, ow := claim97Arm(t, true, 1, next, x, 40_000)
			without, oo := claim97Arm(t, false, 1, next, x, 40_000)
			if !reflect.DeepEqual(with.v2State().room, without.v2State().room) ||
				!reflect.DeepEqual(with.v2State().ppc, without.v2State().ppc) {
				t.Fatalf("next %d x %d: room/ppc differ: %v %v vs %v %v", next, x, with.v2State().room,
					with.v2State().ppc, without.v2State().room, without.v2State().ppc)
			}
			capOf := func(s *Spice, o *core.Obs) (int64, float64) {
				ix := newIndex(o)
				v := s.auctionView(o, ix)
				st := ix.store[o.Open[0].StoreID]
				return s.bidCap(o, ix, &v, &o.Open[0]), s.v2Cap(o, ix, &v, &o.Open[0], st)
			}
			bw, vw := capOf(with, ow)
			bo, vo := capOf(without, oo)
			t.Logf("next store %d, outbid x %d: bidCap %d / %d, v2Cap %.1f / %.1f", next, x, bw, bo, vw, vo)
			if bw != bo || vw != vo {
				t.Errorf("next store %d, outbid x %d: bidCap %d vs %d, v2Cap %.1f vs %.1f", next, x, bw, bo, vw, vo)
			}
			// The decisive bid: call spice at its snipe time in both arms.
			lead := with.effectiveSnipeLead(ow, cooldownMs(ow))
			ow.NowMs = ow.Open[0].EndsAtMs - lead
			oo.NowMs = ow.NowMs
			aw, _ := with.Act(ow)
			ao, _ := without.Act(oo)
			t.Logf("  decisive bids %v / %v", kinds(aw, core.Bid), kinds(ao, core.Bid))
			if len(kinds(ao, core.Bid)) == 0 {
				t.Errorf("next store %d: no decisive bid to compare", next)
			}
			if !reflect.DeepEqual(kinds(aw, core.Bid), kinds(ao, core.Bid)) {
				t.Errorf("next store %d, outbid x %d: decisive bids differ: %v vs %v", next, x, kinds(aw, core.Bid),
					kinds(ao, core.Bid))
			}
		}
	}
}

// FALLBACK (ZONE_PARALLEL): the closed event names the unpaid top bidder as leader with its high bid; the
// winner (from the store's owner) paid an unknown lower price (PricePaid 0). Neither enters the room price.
func TestClaim97FallbackHighNotInRoom(t *testing.T) {
	s := mustNew(t, "")
	o := saleWorld(1)
	end := o.Open[0].EndsAtMs
	o.NowMs = end - 1_000
	lead(o, "r1", 60_000)
	observe97(s, o)
	o.NowMs = end + 10
	o.Closed = append(o.Closed, core.Round{ID: 101, StoreID: 1, HighBid: 60_000, Leader: "r1", Winner: "r2",
		Outcome: "FALLBACK"})
	o.Stores[0].Owner = "r2"
	team(o, "r2").Stores++
	o.Open = []core.Round{{ID: 102, StoreID: 2, EndsAtMs: o.NowMs + 10_000, Open: true}}
	observe97(s, o)
	w := s.v2State()
	if len(w.room) != 0 || len(w.ppc) != 0 {
		t.Fatalf("FALLBACK: room %v ppc %v, want both empty (no paid price known)", w.room, w.ppc)
	}
	// Rule 3's memory keeps the unpaid 60k: in ZONE_PARALLEL it can raise guardPredict for r1 (pinned here so
	// that a change to it is deliberate).
	if s.gd.shown["r1"][1] != 60_000 {
		t.Fatalf("g.shown[r1] = %v", s.gd.shown["r1"])
	}
	// A FALLBACK round whose price is known (sim with a paid price, or a future server) counts the PAID price.
	s2 := mustNew(t, "")
	o2 := saleWorld(1)
	observe97(s2, o2) // the round open: its expected customers are recorded
	o2.NowMs = o2.Open[0].EndsAtMs + 10
	o2.Closed = append(o2.Closed, core.Round{ID: 101, StoreID: 1, HighBid: 60_000, Leader: "r1", Winner: "r2",
		PricePaid: 20_000, Outcome: "FALLBACK"})
	o2.Stores[0].Owner = "r2"
	o2.Open = []core.Round{{ID: 102, StoreID: 2, EndsAtMs: o2.NowMs + 10_000, Open: true}}
	observe97(s2, o2)
	w2 := s2.v2State()
	if len(w2.room) != 1 || math.Abs(w2.room[0]-20_000/w2.q[1]) > 1e-9 || len(w2.ppc["r1"]) != 0 {
		t.Fatalf("known FALLBACK price: room %v (q %.2f) ppc %v", w2.room, w2.q[1], w2.ppc)
	}
}

// The one path where an outbid bid changes the room: the early-whale filter of v2Observe. A winner whose
// price was placed with more than half the round left, above 25% of the starting cash, with no other leader
// at 60% of it and no free slot left, is kept out of the room. A rival's outbid early bid at >= 60% of the
// whale's price counts as "someone near it", so the (paid) whale price enters the room. The unpaid bid itself
// never enters: it can only let a real paid price in. Pinned so that a change is deliberate.
func TestClaim97OutbidBidGatesWhaleFilter(t *testing.T) {
	arm := func(outbid int64) (*Spice, *v2room) {
		s := mustNew(t, "")
		o := saleWorld(1)
		end := o.Open[0].EndsAtMs
		if outbid > 0 {
			o.NowMs = end - 8_000
			lead(o, "r1", outbid)
			observe97(s, o)
		}
		o.NowMs = end - 7_000
		lead(o, "r2", 40_000)
		observe97(s, o)
		o.NowMs = end + 10
		sold(o, 1, "r2", 40_000)
		team(o, "r2").Stores = 2 // full: it cannot pay such a price again
		o.Open = []core.Round{{ID: 102, StoreID: 2, EndsAtMs: o.NowMs + 10_000, Open: true}}
		observe97(s, o)
		return s, s.v2State()
	}
	for _, tc := range []struct {
		outbid  int64
		inRoom  bool
		whaleCt float64
	}{{0, false, 1}, {23_999, false, 1}, {24_000, true, 0}, {39_999, true, 0}} {
		s, w := arm(tc.outbid)
		if (len(w.room) == 1) != tc.inRoom || s.rep["av2_whale"] != tc.whaleCt || len(w.ppc["r2"]) != 1 ||
			len(w.ppc["r1"]) != 0 {
			t.Errorf("outbid %d: room %v whale %v ppc %v", tc.outbid, w.room, s.rep["av2_whale"], w.ppc)
		}
		if tc.inRoom && math.Abs(w.room[0]-40_000/w.q[1]) > 1e-9 {
			t.Errorf("outbid %d: room %v, want the paid 40000/q", tc.outbid, w.room)
		}
	}
}

// Where an outbid bid DOES move a later cap: rule 3's memory (g.shown) at the end of the sale with no store.
// bidCap's v2 branch takes max(v2Cap, guardCap) when we hold nothing and chancesLeft <= DNQSafetyRounds + 2,
// and guardPredict there is the most any rival with a free slot has led at on a store of comparable size,
// outbid leads included. In SEQUENTIAL the winner of that round paid more than the outbid lead, so the outbid
// lead only matters when the winner can no longer bid (full or broke) and the outbid rival still can. Here:
// r2 (one store already) wins store 1 at 90k and is full; r1 led store 1 early at x and was outbid. Store 2
// (comparable) is on sale with 4 chances left (3 < 4 <= 5: not desperate, guardCap active).
//
// Pinned on auction v2 without the ladder (ladderOff, card #147): with ladder-sq-v2's depletion ladder
// (ladderPrice 2) the alternatives' prices raise v2Cap 64,653 -> 71,602, above every outbid raise, and the
// guardCap branch never binds.
func TestClaim97OutbidBidEndOfSaleGuardCap(t *testing.T) {
	arm := func(x int64) (cap int64, v2c float64, reach []float64, desperate bool) {
		s := mustNew(t, ladderOff)
		o := saleWorld(1)
		team(o, "r2").Stores = 1
		end := o.Open[0].EndsAtMs
		if x > 0 {
			o.NowMs = end - 8_000
			lead(o, "r1", x)
			observe97(s, o)
		}
		o.NowMs = end - 1_000
		lead(o, "r2", 90_000)
		observe97(s, o)
		o.NowMs = end + 10
		sold(o, 1, "r2", 90_000)
		for id := int64(3); id <= 6; id++ {
			sold(o, id, "", 0)
		}
		o.Open = []core.Round{{ID: 102, StoreID: 2, EndsAtMs: o.NowMs + 10_000, Open: true}}
		observe97(s, o)
		ix := newIndex(o)
		v := s.auctionView(o, ix)
		if got := chancesLeft(o, &v); got != 4 {
			t.Fatalf("chances left %d, want 4", got)
		}
		return s.bidCap(o, ix, &v, &o.Open[0]), s.v2Cap(o, ix, &v, &o.Open[0], ix.store[2]),
			append([]float64(nil), s.gd.reach...), v.desperate
	}
	base, baseV2, baseReach, desp := arm(0)
	if desp {
		t.Fatalf("desperate: the scenario must test the guardCap branch")
	}
	t.Logf("no outbid lead: bidCap %d (v2Cap %.0f), reach %v", base, baseV2, baseReach)
	var plateau int64
	for _, x := range []int64{20_000, 40_000, 50_000, 60_000, 70_000, 89_999} {
		cap, v2c, reach, _ := arm(x)
		t.Logf("r1 outbid at %d: bidCap %d (%+d, %+.1f%%), v2Cap %.0f, reach %v", x, cap, cap-base,
			100*float64(cap-base)/float64(base), v2c, reach)
		if v2c != baseV2 || !reflect.DeepEqual(reach, baseReach) {
			t.Errorf("x %d: v2Cap %.0f -> %.0f, reach %v -> %v (neither may see outbid bids here)", x, baseV2, v2c,
				baseReach, reach)
		}
		// Pinned (measured 2026-12-05: base 44599; x 50k -> 55000, 60k -> 66000, 70k and 89,999 -> 67441, the
		// GuardAlphaMax x V / budget bound): below base/1.1 nothing moves, then the cap is 1.1 x the outbid
		// lead, up to a bound that does not depend on x.
		raise := int64(math.Round(1.1 * float64(x)))
		switch {
		case float64(raise) <= baseV2:
			if cap != base {
				t.Errorf("x %d: bidCap %d, want the unmoved %d", x, cap, base)
			}
		case x <= 60_000:
			if cap != raise {
				t.Errorf("x %d: bidCap %d, want 1.1 x x = %d", x, cap, raise)
			}
		default:
			if plateau == 0 {
				plateau = cap
			}
			if cap != plateau || cap >= raise || cap <= base {
				t.Errorf("x %d: bidCap %d, want the bound (%d), below 1.1 x x = %d", x, cap, plateau, raise)
			}
		}
	}
}
