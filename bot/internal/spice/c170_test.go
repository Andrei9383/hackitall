package spice

import (
	"testing"

	"hackitall/bot/internal/core"
)

// Card #170: neon turn 8's five claims about #166 x #168, each checked with the fix off (the claim) and on (fix170).

func c170New(t *testing.T, fix int, extra string) *Spice {
	t.Helper()
	p := "{" + domOff + `, "concFrac": 0.92, "partnerCapFrac": 0.08, "partnerHeatN": 1, "partnerWindow": 1,
		"harvFloorLo": 0.03, "harvSweep": true, "harvPatience": true, "domFirstLeadMs": 700`
	if extra != "" {
		p += ", " + extra
	}
	s := mustNew(t, p+"}")
	s.p.Fix170 = fix
	return s
}

func TestC170Params(t *testing.T) {
	if DefaultParams().Fix170 != 0 {
		t.Fatal("card #170 ships off")
	}
	for _, bad := range []string{`{"fix170": -1}`, `{"fix170": 32}`} {
		if _, err := ParseParams([]byte(bad)); err == nil {
			t.Errorf("%s must be refused", bad)
		}
	}
}

// Claim 1: a two-zone store below #159's premium threshold (1.6 x the median v2Pi) is taken by partnerCap at 8k.
// World: saleWorld + store 11 on zones A and C (two zones, smaller than 1 and 2); the threshold is set between
// store 11 and store 2, so 1 and 2 are #159-premium and 11 is a two-zone "non-premium" store.
func TestC170Claim1TwoZonePartner(t *testing.T) {
	build := func() *core.Obs {
		o := crowd(saleWorld(3))
		o.Stores = append(o.Stores, core.Store{ID: 11, Name: "s", Shelf: 300, Zones: []int64{1, 3}, ZonesKnown: true,
			Rating: 3, PublicPrice: -1})
		o.Zones[0].Stores = append(o.Zones[0].Stores, 11)
		o.Zones[2].Stores = append(o.Zones[2].Stores, 11)
		sold(o, 1, "r1", 85_000) // a hot premium close
		o.Open = []core.Round{{ID: 111, StoreID: 11, EndsAtMs: o.NowMs + 10_000, Open: true}}
		return o
	}
	for _, fix := range []int{0, 1} {
		s := c170New(t, fix, "")
		o := build()
		ix := newIndex(o)
		v := s.auctionView(o, ix)
		var pis []float64
		for i := range o.Stores {
			pis = append(pis, s.v2Pi(ix, &v, &o.Stores[i]))
		}
		med := median(pis)
		p11, p2 := s.v2Pi(ix, &v, ix.store[11]), s.v2Pi(ix, &v, ix.store[2])
		if !(p11 < p2) {
			t.Fatalf("world: store 11 (%v) must be below store 2 (%v)", p11, p2)
		}
		s.p.ConcPremMult = (p11 + p2) / 2 / med
		s.gd = nil // drop the room cache
		cp, ok := s.partnerCap(o, ix, &v, &o.Open[0])
		if fix == 0 && (!ok || cp != 8_000) {
			t.Fatalf("claim 1 (fix off): the two-zone store 11 is capped as a partner at 8k: %d %v", cp, ok)
		}
		if fix == 1 && ok {
			t.Fatalf("fix 1: a two-zone store is never a partner: %d", cp)
		}
	}
}

// Claim 2: the partner bid is exactly 3,000 (nobody bid) or 1.12 x high + 25.
func TestC170Claim2PartnerJitter(t *testing.T) {
	o := crowd(saleWorld(3))
	sold(o, 2, "r1", 85_000)
	r := &o.Open[0]
	if a := c170New(t, 0, "").partnerAmount(o, r, 1, 8_000); a != 3_000 {
		t.Fatalf("claim 2 (fix off): exactly 3,000: %d", a)
	}
	s := c170New(t, 2, "")
	a := s.partnerAmount(o, r, 1, 8_000)
	if a < 3_001 || a > 3_200 {
		t.Fatalf("fix 2: 3,000 + 1..200: %d", a)
	}
	if b := s.partnerAmount(o, r, 1, 8_000); b != a {
		t.Fatalf("fix 2: drawn once per round: %d then %d", a, b)
	}
	if b := s.partnerAmount(o, r, 1, 3_050); b > 3_050 {
		t.Fatalf("fix 2: never above the cap: %d", b)
	}
}

// Claim 3a: 1c counts rival teams, not their slots: one rival with two free slots and twice our spendable cash
// can take both premium stores still to come, yet 1c waits (a one-store ending).
func TestC170Claim3aHarvWaitSlots(t *testing.T) {
	build := func() *core.Obs {
		o := crowd(saleWorld(3))
		sold(o, 4, "us", 50_000) // we hold a one-zone store, 50k left; premium stores 1 and 2 are still to come
		for _, n := range []string{"r2", "r3", "r4", "r5", "r6"} {
			team(o, n).Balance = 10_000
		}
		team(o, "r1").Balance = 100_000 // two free slots
		return o
	}
	o := build()
	s0 := c170New(t, 0, "")
	ix, v := harvCtx(s0, o)
	spend := o.Balance - v.committed - 2*v.wc
	if 100_000 < 2*spend {
		t.Fatalf("world: r1 must hold twice our spendable cash (%d)", spend)
	}
	if !s0.harvWait(o, ix, &v, ix.store[3]) {
		t.Fatal("claim 3a (fix off): one rich rival < two premium stores: 1c waits")
	}
	s4 := c170New(t, 4, "")
	ix, v = harvCtx(s4, o)
	if s4.harvWait(o, ix, &v, ix.store[3]) {
		t.Fatal("fix 4: r1 can fill two slots at our cash: take the store on sale")
	}
	team(o, "r1").Stores = 1 // one free slot: it can take only one of the two
	ix, v = harvCtx(s4, o)
	if !s4.harvWait(o, ix, &v, ix.store[3]) {
		t.Fatal("fix 4: r1 with one free slot leaves a premium store: wait")
	}
}

// Claim 3b ("no guard against a second one-zone store after the partner"): 1c is that guard; it applies holding a
// 3k one-zone partner when the rivals cannot out-cash us on the premium stores to come.
func TestC170Claim3bPatienceAfterPartner(t *testing.T) {
	o := crowd(saleWorld(3))
	sold(o, 4, "us", 3_000)
	for _, n := range []string{"r1", "r2", "r3", "r4", "r5", "r6"} {
		team(o, n).Balance = 20_000
	}
	s := c170New(t, 0, "")
	ix, v := harvCtx(s, o)
	if !s.harvWait(o, ix, &v, ix.store[3]) {
		t.Fatal("holding the partner, poor rivals, two premium stores to come: 1c skips a second one-zone store")
	}
}

// Claim 4: on a 1b sweep round #159's gate still fires concLead (700 ms with a cold RTT) and records concBid.
func TestC170Claim4SweptNotConc(t *testing.T) {
	for _, fix := range []int{0, 8} {
		o := crowd(saleWorld(1))
		sold(o, 2, "r1", 85_000)
		s := c170New(t, fix, "")
		ix := newIndex(o)
		v := s.auctionView(o, ix)
		r := &o.Open[0]
		s.rttMs = 0
		s.harv().swept[r.ID] = true // what harvVeto leaves when 1b lifts rule 2's veto
		lead := s.concLead(o, ix, &v, r, 300)
		_ = s.concAmount(o, ix, &v, r, 3_100, 7)
		_, rec := s.guardState().concBid[r.ID]
		if fix == 0 && (lead != 700 || !rec) {
			t.Fatalf("claim 4 (fix off): lead %d (want 700), concBid recorded %v", lead, rec)
		}
		if fix == 8 && (lead != 300 || rec) {
			t.Fatalf("fix 8: a swept round is not #159's: lead %d, concBid %v", lead, rec)
		}
	}
}

// Claim 5: partnerCap acts holding no store in the endgame window where bidCap's no-store safety applies
// (chancesLeft <= DNQSafetyRounds + 2 but not yet desperate), and ignores MaxBid.
func TestC170Claim5Endgame(t *testing.T) {
	build := func() *core.Obs {
		o := crowd(saleWorld(3))
		sold(o, 1, "r1", 85_000)
		for i, st := range []int64{5, 6, 7, 8} {
			sold(o, st, []string{"r2", "r3", "r4", "r5"}[i], 2_000)
		}
		return o // store 3 open; 2, 4, 9, 10 to come: chancesLeft 4
	}
	for _, fix := range []int{0, 16} {
		s := c170New(t, fix, "")
		o := build()
		ix := newIndex(o)
		v := s.auctionView(o, ix)
		if chancesLeft(o, &v) != 4 || v.desperate || chancesLeft(o, &v) > s.p.DNQSafetyRounds+2 {
			t.Fatalf("world: chancesLeft %d desperate %v", chancesLeft(o, &v), v.desperate)
		}
		_, ok := s.partnerCap(o, ix, &v, &o.Open[0])
		if fix == 0 && !ok {
			t.Fatal("claim 5 (fix off): partnerCap takes the round in the no-store endgame window")
		}
		if fix == 16 && ok {
			t.Fatal("fix 16: bidCap's endgame safety decides")
		}
	}
	o := crowd(saleWorld(3))
	sold(o, 2, "r1", 85_000)
	o.Set.MaxBid = 5_000
	for _, fix := range []int{0, 16} {
		s := c170New(t, fix, "")
		ix := newIndex(o)
		v := s.auctionView(o, ix)
		cp, ok := s.partnerCap(o, ix, &v, &o.Open[0])
		if fix == 0 && (!ok || cp != 8_000) {
			t.Fatalf("claim 5 (fix off): cap 8k above MaxBid 5k: %d %v", cp, ok)
		}
		if fix == 16 && (!ok || cp != 5_000) {
			t.Fatalf("fix 16: clamped to MaxBid: %d %v", cp, ok)
		}
	}
}
