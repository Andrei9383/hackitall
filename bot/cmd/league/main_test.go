package main

import (
	"math/rand"
	"reflect"
	"testing"

	"hackitall/bot/internal/core"
	"hackitall/bot/internal/sim"
	"hackitall/bot/internal/zoo/kit/diverse"
	"hackitall/bot/maps"
)

func playDiverse(t *testing.T, us entry, gseed int64) (*sim.Result, []string) {
	t.Helper()
	suite, err := maps.Suite("finals40")
	if err != nil {
		t.Fatal(err)
	}
	g, err := diverse.Generate(gseed)
	if err != nil {
		t.Fatal(err)
	}
	rng := rand.New(rand.NewSource(gseed))
	houses, labels, err := diverseHouses(g, us, rng)
	if err != nil {
		t.Fatal(err)
	}
	rng.Shuffle(len(houses), func(i, j int) {
		houses[i], houses[j] = houses[j], houses[i]
		labels[i], labels[j] = labels[j], labels[i]
	})
	cfg := core.DefaultGameConfig()
	cfg.PlayingTicks = 40
	if err := applySets(&cfg, []string{"auctionRoundDurationSeconds=10", "tickIntervalMs=2000", "auctionStrategy=SEQUENTIAL"}); err != nil {
		t.Fatal(err)
	}
	r, err := sim.Run(suite[int(gseed)%len(suite)].Build(1), cfg, houses, sim.Options{Seed: gseed, MapVisible: true, HideTicks: true})
	if err != nil {
		t.Fatal(err)
	}
	return r, labels
}

// A/A = 0: the same seed plays the same diverse game; "us" is <strategy>-1 and the field does not depend on us.
func TestDiverseGameAA(t *testing.T) {
	us := entry{name: "spice", label: "spice", count: 1}
	for _, s := range []int64{105, 106} {
		a, la := playDiverse(t, us, s)
		b, lb := playDiverse(t, us, s)
		if !reflect.DeepEqual(a, b) || !reflect.DeepEqual(la, lb) {
			t.Fatalf("seed %d: two plays differ", s)
		}
		found := false
		for i, h := range a.Houses {
			if la[i] == "spice" {
				found = found || h.Name == "spice-1"
			}
		}
		if !found {
			t.Fatalf("seed %d: us is not spice-1", s)
		}
	}
	// Another strategy in our seat: the same field (labels, names, latencies) around it.
	g, _ := diverse.Generate(105)
	h1, l1, _ := diverseHouses(g, us, rand.New(rand.NewSource(105)))
	h2, l2, _ := diverseHouses(g, entry{name: "ref", label: "ref", count: 1}, rand.New(rand.NewSource(105)))
	if !reflect.DeepEqual(l1[1:], l2[1:]) || len(h1) != len(h2) {
		t.Fatal("the field changed with our seat")
	}
	for i := 1; i < len(h1); i++ {
		if h1[i].Name != h2[i].Name || h1[i].LatencyMs != h2[i].LatencyMs || h1[i].JitterMs != h2[i].JitterMs ||
			h1[i].ClockSkewMs != h2[i].ClockSkewMs {
			t.Fatalf("seat %d differs: %+v vs %+v", i, h1[i], h2[i])
		}
	}
}
