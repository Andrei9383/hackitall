package faulty

import (
	"encoding/json"
	"testing"

	"hackitall/bot/internal/core"
	"hackitall/bot/internal/sim"
	_ "hackitall/bot/internal/zoo/filler"
	_ "hackitall/bot/internal/zoo/trialfield"
	_ "hackitall/bot/internal/zoo/vanilla-gemini-v3"
	_ "hackitall/bot/internal/zoo/vanilla-opus-v2"
	"hackitall/bot/internal/zoo/zootest"
	"hackitall/bot/maps"
)

// stub does everything every time: a bid on each open round, a price and a contract for each store.
type stub struct{ calls int }

func (s *stub) Name() string { return "faulty-stub" }
func (s *stub) Act(o *core.Obs) ([]core.Action, int64) {
	s.calls++
	var acts []core.Action
	for _, r := range o.Open {
		acts = append(acts, core.Action{Kind: core.Bid, Round: r.ID, Amount: r.HighBid + 1})
	}
	for _, m := range o.Mine {
		acts = append(acts, core.Action{Kind: core.SetPrice, Store: m.ID, Price: 40},
			core.Action{Kind: core.Sign, Store: m.ID, Supplier: 1, Qty: 10, Price: 18, Dur: 2})
	}
	return acts, o.NowMs + 100
}

func init() {
	core.Register("faulty-stub", func(json.RawMessage, int64) (core.Strategy, error) { return &stub{}, nil })
}

func mk(t *testing.T, mode, raw string, seed int64) *Bot {
	t.Helper()
	params := `{"inner":"faulty-stub"`
	if raw != "" {
		params += "," + raw
	}
	b, err := New(mode, json.RawMessage(params+"}"), seed)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func count(acts []core.Action, k core.Kind) int {
	n := 0
	for _, a := range acts {
		if a.Kind == k {
			n++
		}
	}
	return n
}

func TestRegisteredAndDefaultInner(t *testing.T) {
	for _, m := range []string{Crash, OneStore, NoServe, Timeout, Kill} {
		s, err := core.New("faulty-"+m, nil, 3)
		if err != nil {
			t.Fatal(err)
		}
		if s.(*Bot).p.Inner != DefaultInner {
			t.Fatalf("%s: inner %q", m, s.(*Bot).p.Inner)
		}
	}
	if _, err := core.New("faulty-crash", json.RawMessage(`{"inner":"vanilla-opus-v2"}`), 1); err != nil {
		t.Fatal(err)
	}
	if _, err := core.New("faulty-crash", json.RawMessage(`{"skipMin":0.9,"skipMax":0.1}`), 1); err == nil {
		t.Fatal("bad range accepted")
	}
	if _, err := core.New("faulty-crash", json.RawMessage(`{"nope":1}`), 1); err == nil {
		t.Fatal("unknown field accepted")
	}
}

func TestCrashInAuctionStaysDead(t *testing.T) {
	b := mk(t, Crash, `"auctionCrashProb":1`, 5)
	o := zootest.Auction(9000)
	o.Me = "me"
	// Close as many rounds as there are stores: past any crash point.
	for i := 0; i < len(o.Stores); i++ {
		o.Closed = append(o.Closed, core.Round{ID: int64(100 + i)})
	}
	if acts, wake := b.Act(o); len(acts) != 0 || wake != 0 {
		t.Fatalf("crashed bot acted: %+v %d", acts, wake)
	}
	if acts, _ := b.Act(zootest.Playing(true)); len(acts) != 0 {
		t.Fatalf("crashed bot acted in PLAYING: %+v", acts)
	}
}

func TestCrashInPlayingAtSeedRandomTick(t *testing.T) {
	ticks := map[int64]bool{}
	for seed := int64(1); seed <= 20; seed++ {
		b := mk(t, Crash, `"auctionCrashProb":0`, seed)
		if acts, _ := b.Act(zootest.Auction(9000)); count(acts, core.Bid) == 0 {
			t.Fatal("no bid before the crash")
		}
		var at int64 = -1
		for tick := int64(0); tick <= 50; tick++ {
			o := zootest.Playing(true)
			o.Tick = tick
			acts, _ := b.Act(o)
			if len(acts) == 0 && at < 0 {
				at = tick
			}
			if at >= 0 && len(acts) != 0 {
				t.Fatalf("seed %d: acted at tick %d after crashing at %d", seed, tick, at)
			}
		}
		if at < 0 || at > 50 {
			t.Fatalf("seed %d: no crash within the 50-tick game (at %d)", seed, at)
		}
		ticks[at] = true
	}
	if len(ticks) < 5 {
		t.Fatalf("crash ticks are not seed-random: %v", ticks)
	}
}

// Card #152: faulty-kill plays until killTick, then never again; killed-<inner> wraps that inner.
func TestKillStopsAtTheTick(t *testing.T) {
	b := mk(t, Kill, `"killTick":7`, 1)
	if acts, _ := b.Act(zootest.Auction(9000)); count(acts, core.Bid) == 0 {
		t.Fatal("no bid in the auction")
	}
	for tick := int64(0); tick <= 20; tick++ {
		o := zootest.Playing(true)
		o.Tick = tick
		acts, _ := b.Act(o)
		if (tick < 7) != (len(acts) > 0) {
			t.Fatalf("tick %d: %d actions", tick, len(acts))
		}
	}
	for _, in := range KilledInners {
		s, err := core.New("killed-"+in, json.RawMessage(`{"killTick":12}`), 1)
		if err != nil {
			t.Fatal(err)
		}
		if p := s.(*Bot).p; p.Inner != in || p.KillTick != 12 || s.(*Bot).mode != Kill {
			t.Fatalf("killed-%s: %+v", in, p)
		}
	}
	if s, err := core.New("onestore-trial-moto2-s2", nil, 1); err != nil || s.(*Bot).mode != OneStore || s.(*Bot).p.Inner != "trial-moto2-s2" {
		t.Fatalf("onestore-trial-moto2-s2: %v", err)
	}
	if s, _ := core.New("killed-filler", nil, 1); s.(*Bot).p.KillTick != 230 {
		t.Fatal("default kill tick")
	}
}

func TestOneStoreStopsBiddingAfterAStore(t *testing.T) {
	b := mk(t, OneStore, "", 1)
	o := zootest.Auction(9000)
	o.Me = "me"
	if acts, _ := b.Act(o); count(acts, core.Bid) != 1 {
		t.Fatalf("no bid with no store: %+v", acts)
	}
	o.Closed = append(o.Closed, core.Round{ID: 9, StoreID: 4, Winner: "me", PricePaid: 5})
	if acts, _ := b.Act(o); count(acts, core.Bid) != 0 {
		t.Fatalf("bid after winning a store: %+v", acts)
	}
	o2 := zootest.Auction(9000)
	o2.Me = "me"
	o2.Open = append(o2.Open, core.Round{ID: 7, StoreID: 3, HighBid: 50, Leader: "me", Open: true, EndsAtMs: o2.NowMs + 9000})
	if acts, _ := b.Act(o2); count(acts, core.Bid) != 0 {
		t.Fatalf("bid while leading a round: %+v", acts)
	}
	if acts, _ := b.Act(zootest.Playing(true)); count(acts, core.SetPrice) != 1 || count(acts, core.Sign) != 1 {
		t.Fatalf("onestore must still operate its store: %+v", acts)
	}
}

func TestNoServeOnlyBids(t *testing.T) {
	b := mk(t, NoServe, "", 1)
	if acts, _ := b.Act(zootest.Auction(9000)); count(acts, core.Bid) != 1 {
		t.Fatalf("noserve must bid: %+v", acts)
	}
	if acts, _ := b.Act(zootest.Playing(true)); len(acts) != 0 {
		t.Fatalf("noserve priced or signed: %+v", acts)
	}
}

func TestTimeoutSkipsAFractionOfCalls(t *testing.T) {
	b := mk(t, Timeout, `"skipMin":0.5,"skipMax":0.5`, 9)
	in := b.inner.(*stub)
	lost := 0
	for i := 0; i < 1000; i++ {
		if acts, wake := b.Act(zootest.Auction(9000)); len(acts) == 0 && wake == 0 {
			lost++
		}
	}
	if lost < 420 || lost > 580 || in.calls != 1000-lost {
		t.Fatalf("lost %d of 1000 calls, inner saw %d (want ~500)", lost, in.calls)
	}
	// Per-game fractions differ by seed.
	seen := map[float64]bool{}
	for seed := int64(1); seed <= 5; seed++ {
		seen[mk(t, Timeout, "", seed).skip] = true
	}
	if len(seen) < 5 {
		t.Fatal("skip fraction is not seed-random")
	}
}

// In a full simulated game every variant plays legally and shows its fault.
func TestFaultsInASimulatedGame(t *testing.T) {
	m := maps.Default()
	cfg := core.DefaultGameConfig()
	names := []string{"faulty-crash", "faulty-onestore", "faulty-noserve", "faulty-timeout", "vanilla-opus-v2"}
	var hs []sim.House
	for i := 0; i < 20; i++ {
		n := names[i%len(names)]
		s, err := core.New(n, nil, int64(i+1))
		if err != nil {
			t.Fatal(err)
		}
		hs = append(hs, sim.House{Name: n + "-" + string(rune('a'+i)), Strategy: s, LatencyMs: 30})
	}
	r, err := sim.Run(m, cfg, hs, sim.Options{Seed: 11})
	if err != nil {
		t.Fatal(err)
	}
	for _, h := range r.Houses {
		name := h.Name[:len(h.Name)-2]
		if name == "faulty-onestore" && h.Stores > 1 {
			t.Errorf("%s owns %d stores", h.Name, h.Stores)
		}
		if name == "faulty-noserve" && (h.Revenue != 0 || h.Tel.ContractSpend != 0) {
			t.Errorf("%s sold %d / spent %d on contracts", h.Name, h.Revenue, h.Tel.ContractSpend)
		}
	}
}
