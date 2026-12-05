package ra7van

import (
	"math"
	"testing"
)

// Expected numbers are their timing.py / auction.py formulas at 62ad816, evaluated by hand.

func TestV3PresetsRegister(t *testing.T) {
	for _, n := range []string{"ra7van-v3", "ra7van-v3-fix"} {
		b := newTestBot(t, n, "")
		if !b.p.AdaptiveMargin || !b.p.BargainBids || b.p.PriceHoldTicks != 0.5 || !b.p.SmartAmount {
			t.Fatalf("%s: v2 + v3 fields not set: %+v", n, b.p)
		}
		if fix := n == "ra7van-v3-fix"; b.p.AmountV2 != fix || b.p.ReserveV2 != fix || b.p.BigStoreBudget != fix {
			t.Fatalf("%s: fix fields wrong", n)
		}
	}
	if b := newTestBot(t, "ra7van-v2", ""); b.p.AdaptiveMargin || b.p.BargainBids || b.p.PriceHoldTicks != 0 {
		t.Fatal("ra7van-v2 must not get v3 fields")
	}
}

func TestDeadlineRttLead(t *testing.T) {
	// RTT 50: seeded by the warm pings -> srtt 50, rttvar 25, reserve 40: lead 115, but before any bid sample at
	// least rtt + margin = 50 + 260 = 310. After one bid: srtt 50, rttvar 25 -> 115; after many: -> 90.
	b := newTestBot(t, "ra7van-v3", "")
	a := b.auc
	ends := 100_000.0
	if got := a.sendLeadMs(ends, 0); got != 310 {
		t.Fatalf("first lead %v, want 310", got)
	}
	a.dr.onBid(50, false)
	if got := a.sendLeadMs(ends, 0); got != 115 {
		t.Fatalf("lead after one bid %v, want 115", got)
	}
	for i := 0; i < 60; i++ {
		a.dr.onBid(50, false)
	}
	if got := a.sendLeadMs(ends, 0); math.Abs(got-90) > 0.01 {
		t.Fatalf("steady lead %v, want 90", got)
	}
	a.dr.onBid(50, true) // late: the reserve doubles to 80
	if got := a.sendLeadMs(ends, 0); math.Abs(got-130) > 0.01 {
		t.Fatalf("lead after a late bid %v, want 130", got)
	}
}

func TestClockSyncDrift(t *testing.T) {
	// server 5 % fast: d falls 50 ms per 1,000 ms. Not drift-aware: the 490 ms fall between 9.8 s rounds is a
	// 'jump' -> a reset every round. Drift-aware: learned, prediction on the line.
	for _, aware := range []bool{false, true} {
		c := newClockSync(aware)
		for i := 0; i < 6; i++ {
			local := float64(i) * 9800
			c.add(local, local*1.05)
		}
		if aware {
			if c.resets != 0 || !c.learned || math.Abs(c.slope+0.05) > 1e-9 {
				t.Fatalf("aware: resets %d slope %v", c.resets, c.slope)
			}
			if p, _ := c.predict(60_000); math.Abs(p+3000) > 1e-6 {
				t.Fatalf("aware: predict %v, want -3000", p)
			}
		} else if c.resets != 5 {
			t.Fatalf("not aware: resets %d, want 5", c.resets)
		}
	}
}

func TestSnipeAmountV2(t *testing.T) {
	b := newTestBot(t, "ra7van-v3-fix", "")
	a := b.auc
	pl := &roundPlan{cap: 30_000, amount: 1, m: 0.25, floor: 9_000, v2: true}
	if got := a.snipeAmount(pl, 10_000); got != 12_500 {
		t.Fatalf("high 10k: %d, want 12,500", got)
	}
	if got := a.snipeAmount(pl, 0); got != 9_000 {
		t.Fatalf("empty round: %d, want the floor 9,000", got)
	}
	if got := a.snipeAmount(pl, 28_000); got != 30_000 {
		t.Fatalf("high 28k: %d, want the cap 30,000", got)
	}
	if got := a.amountMargin(); got != 0.25 {
		t.Fatalf("prior margin %v", got)
	}
}

func TestBargainPlan(t *testing.T) {
	// free 20,000, share min(0.85, 0.55) -> base 11,000; cap = int(11,000.000000000002 x 0.35 x 0.5) = 1,924 (Python float too); amount minBid.
	b := newTestBot(t, "ra7van-v3", "")
	o := auctionObs(40, 40, 30)
	b.w.load(o)
	pl := b.auc.bargainPlan(1040, 40, o.Open[0].EndsAtMs, 20_000, 100_000, 0.5)
	if pl == nil || pl.cap != 1924 || pl.amount != 1 || !pl.bargain {
		t.Fatalf("bargain plan %+v", pl)
	}
}
