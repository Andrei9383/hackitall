package oscillator

import (
	"math"
	"testing"

	"hackitall/bot/internal/core"
	_ "hackitall/bot/internal/zoo/vanilla-opus-v2"
	"hackitall/bot/internal/zoo/zootest"
)

func newBot(t *testing.T, params string) core.Strategy {
	t.Helper()
	s, err := core.New("oscillator", []byte(params), 1)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := core.New("oscillator", []byte(`{"nope":1}`), 1); err == nil {
		t.Fatal("unknown param accepted")
	}
	return s
}

func TestBids(t *testing.T) {
	s := newBot(t, "")
	o := zootest.Auction(1000)
	acts, _ := s.Act(o)
	zootest.RequireBid(t, o, acts)
}

func price(t *testing.T, acts []core.Action) int64 {
	t.Helper()
	for _, a := range acts {
		if a.Kind == core.SetPrice && a.Store == 2 {
			return a.Price
		}
	}
	t.Fatalf("no price for store 2: %+v", acts)
	return 0
}

// With the simple house as the brain (its price is the monopoly price, ~44): cut ticks at the brain's price
// × 0.7, shield ticks at 1,000,000, alternating; the brain's supply goes through.
func TestAlternates(t *testing.T) {
	s := newBot(t, `{"base":""}`)
	o := zootest.Playing(true)
	o.Mine[0].Stock = 100
	acts, _ := s.Act(o) // selling tick 1: cut
	zootest.RequirePlay(t, o, acts)
	w, _ := s.(*bot).px.Want(2)
	cut := int64(math.Round(float64(w) * 0.7))
	if p := price(t, acts); w < 40 || p != cut {
		t.Fatalf("cut price %d, brain's %d, want %d", p, w, cut)
	}
	for tick, want := range []int64{1_000_000, cut, 1_000_000} {
		o := zootest.Playing(true)
		o.Tick = int64(tick + 1)
		o.Mine[0].Stock = 100
		if p := price(t, mustAct(s, o)); p != want {
			t.Fatalf("tick %d: price %d, want %d", o.Tick, p, want)
		}
	}
	if rep := s.(core.Reporter).Report(); rep["shieldTicks"] != 2 || rep["cutTicks"] != 2 || rep["nbr:rival"] != 1 {
		t.Fatalf("report %+v", rep)
	}
}

func mustAct(s core.Strategy, o *core.Obs) []core.Action {
	acts, _ := s.Act(o)
	return acts
}

// With vanilla-opus-v2 as the brain the cut price is below the brain's own price (which the brain keeps
// sending to the oscillator, not to the server) and the shield price follows.
func TestOpusBrain(t *testing.T) {
	s := newBot(t, "")
	o := zootest.Playing(true)
	o.Mine[0].Stock = 200
	acts, _ := s.Act(o)
	p := price(t, acts)
	want, ok := s.(*bot).px.Want(2)
	if !ok || want >= 1_000_000 || p >= want || p < 1 {
		t.Fatalf("cut price %d, brain's %d (%v)", p, want, ok)
	}
	o = zootest.Playing(true)
	o.Tick, o.Mine[0].Stock, o.Mine[0].Price = 1, 150, p
	if p := price(t, mustAct(s, o)); p != 1_000_000 {
		t.Fatalf("shield price %d", p)
	}
}
