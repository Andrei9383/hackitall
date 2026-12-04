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
}
