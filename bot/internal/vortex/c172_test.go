package vortex

import (
	"encoding/json"
	"math"
	"testing"

	"hackitall/bot/internal/core"
	"hackitall/bot/internal/mapgen"
	"hackitall/bot/internal/sim"
	_ "hackitall/bot/internal/sim/baseline"
)

// Neon turn 9: no house can sell before the first deliveries, so with DeadRivalTicks = 2 every rival looked dead at
// tick 2. FixDeadEarly counts only once some house has had revenue.
func TestC172DeadRivalTick2(t *testing.T) {
	for _, fix := range []bool{false, true} {
		p := DefaultParams()
		p.FixDeadEarly = fix
		m := newModel(&p)
		st := core.Store{ID: 7, Owner: "r1", Rating: 3.0, Zones: []int64{1}, ZonesKnown: true}
		for tick := int64(0); tick <= 2; tick++ {
			o := &core.Obs{Phase: core.Playing, Tick: tick, Me: "us",
				Teams:  []core.Team{{Name: "us"}, {Name: "r1"}, {Name: "r2"}},
				Stores: []core.Store{st}}
			m.observePublic(newIndex(o))
		}
		dead := m.isRivalStoreInactive(&st)
		if dead == fix {
			t.Errorf("FixDeadEarly=%v: rival dead at tick 2 = %v", fix, dead)
		}
		// Once the market is on, a rival without revenue is still detected.
		if fix {
			for tick := int64(3); tick <= 6; tick++ {
				o := &core.Obs{Phase: core.Playing, Tick: tick, Me: "us",
					Teams:  []core.Team{{Name: "us", Revenue: 100 * tick}, {Name: "r1"}, {Name: "r2", Revenue: 50 * tick}},
					Stores: []core.Store{st}}
				m.observePublic(newIndex(o))
			}
			if !m.isRivalStoreInactive(&st) {
				t.Errorf("FixDeadEarly: a rival with no revenue after the market started is not detected")
			}
		}
	}
}

// Neon: initMapTiers latched medPi = 0 when the first call had no suppliers.
func TestC172InitLatch(t *testing.T) {
	m, _ := mapgen.Scenario(42)
	_ = m
	for _, fix := range []bool{false, true} {
		p := DefaultParams()
		p.FixInitLatch = fix
		v := &Vortex{p: p, rep: map[string]float64{}, bids: map[int64]*bidState{}}
		v.m = newModel(&v.p)
		o := &core.Obs{Phase: core.Auction, Stores: []core.Store{{ID: 1, Zones: []int64{1}, ZonesKnown: true}}}
		v.observeAuction(o, newIndex(o), map[int64]bool{})
		if v.mem().initDone == fix {
			t.Errorf("FixInitLatch=%v: initDone after a call without suppliers = %v", fix, v.mem().initDone)
		}
	}
}

func TestC172BellLookupNaN(t *testing.T) {
	sr := &search{bellV: []float64{1, 2, 3}, bellStep: 0.1}
	for _, r := range []float64{math.NaN(), math.Inf(-1), math.Inf(1), -5, 0.5, 0.55, 5} {
		_ = sr.bellLookup(r) // must not panic
	}
	if got := sr.bellLookup(math.NaN()); got != 1 {
		t.Fatalf("NaN rating: %v, want bellV[0]", got)
	}
	sr.bellStep = 0
	_ = sr.bellLookup(1.0)
}

func TestC172ParamsValidation(t *testing.T) {
	for _, bad := range []string{`{"bufferAdjust":0}`, `{"sealedSigma":0}`, `{"bellmanStep":-1}`, `{"unseenSigma":-0.1}`,
		`{"minWCReserve":9000,"maxWCReserve":8000}`, `{"anchorFloorFrac":0.9}`, `{"dpRollouts":-1}`} {
		if _, err := ParseParams(json.RawMessage(bad)); err == nil {
			t.Errorf("%s: want an error", bad)
		}
	}
	if _, err := ParseParams(json.RawMessage(`{"rolloutNoise":0,"lowCashNoShield":12000,"dpCache":true}`)); err != nil {
		t.Fatal(err)
	}
}

// DPCache must not change a single bid: same game, same score, with and without it; and it must hit.
func TestC172DPCacheSameGame(t *testing.T) {
	play := func(cache bool) (int64, map[string]float64) {
		m, cfg := mapgen.Scenario(7)
		cfg.PlayingTicks = 40
		cfg.AuctionRoundDurationSeconds = 3
		cfg.TickIntervalMs = 200
		raw, _ := json.Marshal(map[string]any{"dpCache": cache})
		v, err := New(raw, 11)
		if err != nil {
			t.Fatal(err)
		}
		houses := []sim.House{{Name: "vortex-1", Strategy: v, LatencyMs: 40}}
		for i := 1; i < 8; i++ {
			b, err := core.New("baseline", nil, int64(300+i))
			if err != nil {
				t.Fatal(err)
			}
			houses = append(houses, sim.House{Name: "b" + string(rune('a'+i)), Strategy: b, LatencyMs: 50})
		}
		res, err := sim.Run(m, cfg, houses, sim.Options{Seed: 7, MapVisible: true, HideTicks: true, JitterMs: 20})
		if err != nil {
			t.Fatal(err)
		}
		for _, h := range res.Houses {
			if h.Name == "vortex-1" {
				return h.Score, v.Report()
			}
		}
		return 0, nil
	}
	s0, r0 := play(false)
	s1, r1 := play(true)
	if s0 != s1 || r0["bids"] != r1["bids"] || r0["auction_spend"] != r1["auction_spend"] {
		t.Fatalf("cache changed the game: score %d vs %d, bids %v vs %v, spend %v vs %v", s0, s1, r0["bids"], r1["bids"],
			r0["auction_spend"], r1["auction_spend"])
	}
	if r1["dp_hits"] == 0 || r0["dp_hits"] != 0 {
		t.Fatalf("dp hits: off %v, on %v (calls %v)", r0["dp_hits"], r1["dp_hits"], r1["dp_calls"])
	}
	t.Logf("dp calls %v hits %v, max %v us (off: max %v us)", r1["dp_calls"], r1["dp_hits"], r1["dp_us_max"], r0["dp_us_max"])
}

// Cold RTT: the first snipe fires FirstLeadMs early; once a round trip is known the normal lead is back.
func TestC172FirstLead(t *testing.T) {
	p := DefaultParams()
	p.FirstLeadMs = 700
	v := &Vortex{p: p, rep: map[string]float64{}}
	o := &core.Obs{Set: core.Settings{RoundSeconds: 10, PollIntervalMs: 250}}
	if got := v.hiddenSnipeLead(o); got != 700 {
		t.Fatalf("cold lead %d, want 700", got)
	}
	v.rttMs = 80
	if got := v.hiddenSnipeLead(o); got >= 700 {
		t.Fatalf("warm lead %d, want the normal lead", got)
	}
	o.Set.RoundSeconds = 1
	v.rttMs = 0
	if got := v.hiddenSnipeLead(o); got > 500 {
		t.Fatalf("1 s rounds: cold lead %d exceeds half the round", got)
	}
}
