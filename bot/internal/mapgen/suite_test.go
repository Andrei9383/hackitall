package mapgen

import (
	"strings"
	"testing"
)

func TestSuiteValid(t *testing.T) {
	names := map[string]bool{}
	for _, e := range Suite() {
		if names[e.Name] {
			t.Fatalf("duplicate suite name %q", e.Name)
		}
		names[e.Name] = true
		if len(e.Tags) == 0 || e.Desc == "" || e.Stresses == "" {
			t.Errorf("%s: needs tags, desc and stresses", e.Name)
		}
		for v := int64(1); v <= 5; v++ {
			m := e.Build(v)
			if errs := Validate(m); len(errs) > 0 {
				t.Errorf("%s variant %d: %s", e.Name, v, strings.Join(errs, "; "))
			}
		}
		// deterministic
		a, b := e.Build(3), e.Build(3)
		if Describe(a) != Describe(b) || a.Stores[0].Name != b.Stores[0].Name {
			t.Errorf("%s: not deterministic", e.Name)
		}
	}
}

func TestSuiteLikelyMatchesOrganizers(t *testing.T) {
	e, _ := SuiteByName("org-8")
	p := Describe(e.Build(1))
	if p.Stores != 24 || p.Population != 2680 || p.Capacity < 4900 || p.Capacity > 5150 {
		t.Fatalf("org-8 should be Default-sized: %+v", p)
	}
	if p.MonopolyZones != 0 || p.DeadStores != 0 {
		t.Fatalf("org-8: %+v", p)
	}
}

func TestSuiteTraits(t *testing.T) {
	get := func(n string) Profile { e, _ := SuiteByName(n); return Describe(e.Build(1)) }
	if p := get("dead-weight"); p.DeadStores < 6 || p.EmptyZones < 3 {
		t.Errorf("dead-weight: %+v", p)
	}
	if p := get("islands"); p.MonopolyZones != 60 {
		t.Errorf("islands: %+v", p)
	}
	if p := get("monopolies"); p.MonopolyZones == 0 {
		t.Errorf("monopolies: %+v", p)
	}
	if p := get("mega-zone"); p.Zones != 1 || p.MaxPerZone != 40 {
		t.Errorf("mega-zone: %+v", p)
	}
	if p := get("hub"); p.MaxPerZone < 5 {
		t.Errorf("hub: %+v", p)
	}
	if p := get("avg-trap-low"); p.AvgPrice*3 > 1.4*p.CapWeightedPrice {
		t.Errorf("avg-trap-low: reservation %.0f vs weighted cost %.0f", 3*p.AvgPrice, p.CapWeightedPrice)
	}
	if p := get("scarce"); p.CapacityRatio > 0.6 {
		t.Errorf("scarce: %+v", p)
	}
	if p := get("duopolies"); p.MaxPerZone != 2 || p.MonopolyZones != 0 {
		t.Errorf("duopolies: %+v", p)
	}
	// Realistic pack: 24 playable non-extreme maps spanning contested supply, price levels, and shelves.
	reals, err := SelectSuite("realistic")
	if err != nil || len(reals) != 24 {
		t.Fatalf("realistic tag: got %d (err %v), want 24", len(reals), err)
	}
	if p := get("real-17"); p.CapacityRatio < 0.50 || p.CapacityRatio > 0.70 {
		t.Errorf("real-17 should be mildly contested normal supply: %+v", p)
	}
	if p := get("real-19"); p.AvgPrice < 28 || p.AvgPrice > 42 {
		t.Errorf("real-19 should have moderately higher wholesale prices: %+v", p)
	}
	if p := get("real-20"); p.AvgPrice < 10 || p.AvgPrice > 18 {
		t.Errorf("real-20 should have moderately lower wholesale prices: %+v", p)
	}
	for _, e := range reals {
		p := Describe(e.Build(1))
		if p.DeadStores != 0 || p.EmptyZones != 0 || p.MonopolyZones != 0 {
			t.Errorf("%s should be a clean playable map: %+v", e.Name, p)
		}
	}
	// Confirmed finals40 pack: 16 diverse, non-extreme maps with EXACTLY 40 stores each.
	f40, err := SelectSuite("finals40")
	if err != nil || len(f40) != 16 {
		t.Fatalf("finals40 tag: got %d (err %v), want 16", len(f40), err)
	}
	for _, e := range f40 {
		for v := int64(1); v <= 3; v++ {
			p := Describe(e.Build(v))
			if p.Stores != 40 || p.DeadStores != 0 || p.EmptyZones != 0 || p.MonopolyZones != 0 {
				t.Errorf("%s v%d must have exactly 40 clean stores: %+v", e.Name, v, p)
			}
		}
	}
	if p := get("finals40-04"); p.CapacityRatio < 0.55 || p.CapacityRatio > 0.70 {
		t.Errorf("finals40-04 should be mildly contested: %+v", p)
	}
	if p := get("finals40-05"); p.CapacityRatio < 0.42 || p.CapacityRatio > 0.58 {
		t.Errorf("finals40-05 should be tight-contested: %+v", p)
	}
	if p := get("finals40-08"); p.AvgPrice < 28 || p.AvgPrice > 42 {
		t.Errorf("finals40-08 should have higher wholesale cost: %+v", p)
	}
	if p := get("finals40-09"); p.AvgPrice < 10 || p.AvgPrice > 18 {
		t.Errorf("finals40-09 should have lower wholesale cost: %+v", p)
	}
}
