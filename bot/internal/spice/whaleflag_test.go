package spice

import (
	"testing"

	"hackitall/bot/internal/core"
)

// Card #96: the whale flag (whaleflag.go), off by default.

const flagOn = `{"whaleFlagFrac": 0.30, "whaleFlagCapMult": 1.5}`

// flagWorld: 24 stores, four houses with 100k each, the round of store `onSale` open with 10 s to go and nothing
// closed yet (23 stores to come: the first half of the sale). Store 1 is a big store alone in a big zone (worth
// far more than the others, cap >= 45k), the other 23 share five ordinary zones.
func flagWorld(onSale int64) *core.Obs {
	o := world()
	o.Phase, o.Why = core.Auction, core.WhyAuction
	o.Zones = []core.Zone{{ID: 1, Name: "Z1", Population: 1000, Stores: []int64{1}}}
	o.Stores = []core.Store{{ID: 1, Name: "s", Shelf: 500, Zones: []int64{1}, ZonesKnown: true, Rating: 3,
		PublicPrice: -1}}
	id := int64(2)
	for z := int64(2); z <= 6; z++ {
		zone := core.Zone{ID: z, Name: "Z" + string(rune('0'+z)), Population: 400}
		for k := 0; k < 5 && id <= 24; k++ {
			zone.Stores = append(zone.Stores, id)
			o.Stores = append(o.Stores, core.Store{ID: id, Name: "s", Shelf: 300, Zones: []int64{z}, ZonesKnown: true,
				Rating: 3, PublicPrice: -1})
			id++
		}
		o.Zones = append(o.Zones, zone)
	}
	o.Open = []core.Round{{ID: 100 + onSale, StoreID: onSale, EndsAtMs: o.NowMs + 10_000, Open: true}}
	return o
}

// roundCap is the bid cap spice computes for the open round (the same call path as the auction).
func roundCap(t *testing.T, s *Spice, o *core.Obs) int64 {
	t.Helper()
	ix := newIndex(o)
	v := s.auctionView(o, ix)
	s.guardObserve(o, ix, &v)
	s.v2Observe(o, ix, &v)
	return s.bidCap(o, ix, &v, &o.Open[0])
}

func bidsOf(acts []core.Action) []core.Action { return kinds(acts, core.Bid) }

func TestWhaleFlagParams(t *testing.T) {
	p := DefaultParams()
	if p.WhaleFlagFrac != 0 || p.WhaleFlagCapMult != 1.5 || p.WhaleFlagMaxSnipe != 0 || p.WhaleFlagMinSnipe != 0 ||
		p.WhaleFlagStopOnLoss {
		t.Fatalf("card #96 defaults (flag off): %+v", p)
	}
	for _, bad := range []string{`{"whaleFlagFrac": -0.1}`, `{"whaleFlagFrac": 1}`, `{"whaleFlagCapMult": -1}`,
		`{"whaleFlagMaxSnipe": -1}`, `{"whaleFlagMinSnipe": -1}`} {
		if _, err := ParseParams([]byte(bad)); err == nil {
			t.Errorf("%s must be refused", bad)
		}
	}
	for _, f := range []string{"../../params/whaleflag-30.json", "../../params/whaleflag-30-lo.json", "../../params/whaleflag-30-hi.json", "../../params/whaleflag-30-stop.json"} {
		if q := parseFile(t, f); q.WhaleFlagFrac != 0.30 {
			t.Errorf("%s: whaleFlagFrac %v, want 0.30", f, q.WhaleFlagFrac)
		}
	}
}

// Off by default: at round open spice only schedules its snipe. On: a visible 30 % flag at once.
func TestWhaleFlagAtRoundOpen(t *testing.T) {
	o := flagWorld(1)
	off := mustNew(t, "")
	if c := roundCap(t, mustNew(t, ""), o); c < 45_000 {
		t.Fatalf("test world: cap %d on the best store, want >= 1.5 x 30k", c)
	}
	acts, wake := off.Act(o)
	if b := bidsOf(acts); len(b) != 0 || wake <= o.NowMs {
		t.Fatalf("default: no bid at round open, a wake-up for the snipe: %v wake %d", acts, wake)
	}
	if off.rep["whale_flags"] != 0 {
		t.Fatal("default: no flag counted")
	}
	on := mustNew(t, flagOn)
	acts, wake = on.Act(o)
	b := bidsOf(acts)
	if len(b) != 1 || b[0].Amount != 30_000 || b[0].Tag != "flag" || b[0].Round != 101 {
		t.Fatalf("flag on: one 30k flag at round open, got %v", acts)
	}
	// Store 1 of this world (1,000 people alone; the others share 400-people zones five ways) is a dominant store
	// (rho ~4.2 >= domLeadRatio 3): with no RTT measured yet, card #131 fires its first snipe domFirstLeadMs early.
	lead := on.effectiveSnipeLead(o, cooldownMs(o))
	if on.p.DomFirstLeadMs > lead {
		lead = on.p.DomFirstLeadMs
	}
	if fire := o.Open[0].EndsAtMs - lead; wake != fire {
		t.Fatalf("after the flag, wake at the snipe time %d, got %d", fire, wake)
	}
	// A starting balance other than 100k scales the flag.
	o2 := flagWorld(1)
	o2.Set.StartingBalance, o2.Balance = 200_000, 200_000
	for i := range o2.Teams {
		o2.Teams[i].Balance = 200_000
	}
	acts, _ = mustNew(t, flagOn).Act(o2)
	if b := bidsOf(acts); len(b) != 1 || b[0].Amount != 60_000 {
		t.Fatalf("200k start: flag 60k, got %v", acts)
	}
}

// The flag is only shown in the first half of the sale, on a round whose high is below it, on a target whose cap
// is at least WhaleFlagCapMult x the flag.
func TestWhaleFlagFilters(t *testing.T) {
	// Second half: 13 of 24 stores closed (unsold), 10 to come < max(10, 12) = 12.
	o := flagWorld(14)
	for id := int64(1); id <= 13; id++ {
		sold(o, id, "", 0)
	}
	acts, _ := mustNew(t, flagOn).Act(o)
	for _, a := range bidsOf(acts) {
		if a.Tag == "flag" {
			t.Fatalf("second half of the sale: no flag, got %v", acts)
		}
	}
	// High already at the flag.
	o = flagWorld(1)
	o.Open[0].HighBid, o.Open[0].Leader = 30_000, "r1"
	acts, _ = mustNew(t, flagOn).Act(o)
	for _, a := range bidsOf(acts) {
		if a.Tag == "flag" {
			t.Fatalf("high bid at the flag: no flag, got %v", acts)
		}
	}
	// Cap filter: a weak store (cap below 1.5 x 30k) or a huge multiplier.
	o = flagWorld(1)
	acts, _ = mustNew(t, `{"whaleFlagFrac": 0.30, "whaleFlagCapMult": 100}`).Act(o)
	if len(bidsOf(acts)) != 0 {
		t.Fatalf("cap below the multiplier: no flag, got %v", acts)
	}
	// Nobody else can buy: no flag (the minimum wins).
	o = flagWorld(1)
	for i := range o.Teams[1:] {
		o.Teams[1+i].Stores = 2
	}
	acts, _ = mustNew(t, flagOn).Act(o)
	for _, a := range bidsOf(acts) {
		if a.Tag == "flag" {
			t.Fatalf("no rival slot: no flag, got %v", acts)
		}
	}
}

// WhaleFlagMaxSnipe / MinSnipe compare the flag with the sealed snipe the optimizer would send.
func TestWhaleFlagSnipeBand(t *testing.T) {
	o := flagWorld(1)
	s := mustNew(t, `{"whaleFlagFrac": 0.30, "whaleFlagMaxSnipe": 0.01}`)
	if acts, _ := s.Act(o); len(bidsOf(acts)) != 0 || s.rep["whale_skip_snipe_high"] != 1 {
		t.Fatalf("snipe above 0.01 x flag: no flag, got %v (%v)", acts, s.rep)
	}
	s = mustNew(t, `{"whaleFlagFrac": 0.30, "whaleFlagMinSnipe": 100}`)
	if acts, _ := s.Act(o); len(bidsOf(acts)) != 0 || s.rep["whale_skip_snipe_low"] != 1 {
		t.Fatalf("snipe below 100 x flag: no flag, got %v (%v)", acts, s.rep)
	}
	s = mustNew(t, `{"whaleFlagFrac": 0.30, "whaleFlagMaxSnipe": 100, "whaleFlagMinSnipe": 0.01}`)
	if acts, _ := s.Act(o); len(bidsOf(acts)) != 1 {
		t.Fatalf("wide band: the flag, got %v", acts)
	}
}

// v2Best is v2Amount's optimizer without side effects: no random draw, no report key, same answer twice; and
// v2Amount = v2Best + 1..19 below cap - 20, else v2Best (the identity check of the report proves the refactor
// game for game).
func TestV2BestIsPureAndMatchesV2Amount(t *testing.T) {
	for _, rivalCash := range []int64{100_000, 50_000} {
		o := flagWorld(1)
		for i := range o.Teams[1:] {
			o.Teams[1+i].Balance = rivalCash
		}
		s := mustNew(t, "")
		ix := newIndex(o)
		v := s.auctionView(o, ix)
		s.guardObserve(o, ix, &v)
		s.v2Observe(o, ix, &v)
		r := &o.Open[0]
		c := s.bidCap(o, ix, &v, r)
		base := effectiveBase(o, r, nil)
		nrep := len(s.rep)
		best := s.v2Best(o, ix, &v, r, ix.store[r.StoreID], base, c)
		if again := s.v2Best(o, ix, &v, r, ix.store[r.StoreID], base, c); again != best || len(s.rep) != nrep {
			t.Fatalf("v2Best not pure: %d then %d, report %d -> %d keys", best, again, nrep, len(s.rep))
		}
		if draw, fresh := s.rng.Int63(), mustNew(t, "").rng.Int63(); draw != fresh {
			t.Fatal("v2Best consumed a random draw")
		}
		got := s.v2Amount(o, ix, &v, r, nil, base, c, base)
		if best < c-20 {
			if got < best+1 || got > best+19 {
				t.Errorf("rival cash %d: v2Amount %d, v2Best %d, cap %d", rivalCash, got, best, c)
			}
		} else if got != min(best, c) {
			t.Errorf("rival cash %d: v2Amount %d, v2Best %d, cap %d", rivalCash, got, best, c)
		}
	}
}

// Outbid before our snipe time: the normal snipe fires (and is counted as a follow-up); held: no bid, and a loss
// of the held flag is counted as such.
func TestWhaleFlagFollowUpAndOutcome(t *testing.T) {
	o := flagWorld(1)
	s := mustNew(t, `{"whaleFlagFrac": 0.30, "whaleFlagStopOnLoss": true}`)
	acts, fire := s.Act(o)
	if len(bidsOf(acts)) != 1 {
		t.Fatalf("flag expected: %v", acts)
	}
	s.Act(resultsObs(o, core.Result{Action: bidsOf(acts)[0], OK: true}))
	// Held at the snipe time: we lead, no bid.
	o.NowMs = fire
	o.Open[0].HighBid, o.Open[0].Leader = 30_000, "us"
	if acts, _ := s.Act(o); len(bidsOf(acts)) != 0 {
		t.Fatalf("leading with the flag: no bid, got %v", acts)
	}
	// Taken by a late sniper: counted as a held loss; StopOnLoss blocks the next flag.
	o.Open = nil
	sold(o, 1, "r1", 33_000)
	o.Open = []core.Round{{ID: 102, StoreID: 2, EndsAtMs: o.NowMs + 10_000, Open: true}}
	acts, _ = s.Act(o)
	if s.rep["whale_flag_lost_held"] != 1 || s.flagLost != 1 {
		t.Fatalf("held loss counted once: %v", s.rep)
	}
	for _, a := range bidsOf(acts) {
		if a.Tag == "flag" {
			t.Fatalf("stop on loss: no second flag, got %v", acts)
		}
	}
	// Without StopOnLoss the next round is flagged; outbid early, the snipe follows.
	o = flagWorld(1)
	s = mustNew(t, flagOn)
	acts, fire = s.Act(o)
	s.Act(resultsObs(o, core.Result{Action: bidsOf(acts)[0], OK: true}))
	o.Open[0].HighBid, o.Open[0].Leader = 35_000, "r2"
	o.NowMs = fire
	acts, _ = s.Act(o)
	b := bidsOf(acts)
	if len(b) != 1 || b[0].Tag != "bid" || b[0].Amount <= 35_000 {
		t.Fatalf("outbid before the snipe time: the normal snipe, got %v", acts)
	}
	if !s.bids[101].flagFollowed {
		t.Fatal("the snipe after the flag is marked")
	}
	s.Act(resultsObs(o, core.Result{Action: b[0], OK: true}))
	o.Open = nil
	sold(o, 1, "us", b[0].Amount)
	o.Open = []core.Round{{ID: 102, StoreID: 2, EndsAtMs: o.NowMs + 10_000, Open: true}}
	s.Act(o)
	if s.rep["whale_flag_won"] != 1 || s.rep["whale_flag_won_at_flag"] != 0 {
		t.Fatalf("won after the snipe: %v", s.rep)
	}
}

// resultsObs is o delivering the results of earlier actions.
func resultsObs(o *core.Obs, rs ...core.Result) *core.Obs {
	c := *o
	c.Why = core.WhyResults
	c.Results = rs
	return &c
}
