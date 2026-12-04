package mapgen

import (
	"math"
	"testing"

	"hackitall/bot/internal/core"
)

func check(t *testing.T, m core.MapDef) {
	t.Helper()
	stores := map[string]int{}
	for _, s := range m.Stores {
		if _, dup := stores[s.Name]; dup {
			t.Fatalf("%s: duplicate store %q", m.Name, s.Name)
		}
		if s.ShelfCapacity <= 0 {
			t.Fatalf("%s: shelf %d", m.Name, s.ShelfCapacity)
		}
		stores[s.Name] = 0
	}
	zoneNames := map[string]bool{}
	for _, z := range m.Zones {
		if zoneNames[z.Name] {
			t.Fatalf("%s: duplicate zone %q", m.Name, z.Name)
		}
		zoneNames[z.Name] = true
		if len(z.Stores) < 2 {
			t.Fatalf("%s: zone %q has %d stores (monopoly)", m.Name, z.Name, len(z.Stores))
		}
		if z.Population <= 0 {
			t.Fatalf("%s: zone %q population %d", m.Name, z.Name, z.Population)
		}
		seen := map[string]bool{}
		for _, s := range z.Stores {
			if seen[s] {
				t.Fatalf("%s: store %q twice in zone %q", m.Name, s, z.Name)
			}
			seen[s] = true
			if _, ok := stores[s]; !ok {
				t.Fatalf("%s: zone %q lists unknown store %q", m.Name, z.Name, s)
			}
			stores[s]++
		}
	}
	for s, n := range stores {
		if n < 1 || n > 2 {
			t.Fatalf("%s: store %q serves %d zones", m.Name, s, n)
		}
	}
	if len(m.Suppliers) == 0 {
		t.Fatalf("%s: no suppliers", m.Name)
	}
	for _, sp := range m.Suppliers {
		if sp.PricePerUnit < 1 || sp.CapacityPerTick < 1 {
			t.Fatalf("%s: supplier %+v", m.Name, sp)
		}
	}
}

// With 8 players the organizers' settings give a map shaped like Default:
// 24 stores, 2,680 population, 5,027 units of capacity, prices around 22.
func TestOrganizersSettingsMatchDefault(t *testing.T) {
	for seed := int64(1); seed <= 50; seed++ {
		m := Generate(Organizers(8), seed)
		check(t, m)
		pop, capacity := 0, 0
		for _, z := range m.Zones {
			pop += z.Population
		}
		for _, s := range m.Suppliers {
			capacity += s.CapacityPerTick
			if s.PricePerUnit < 17 || s.PricePerUnit > 27 {
				t.Fatalf("price %d outside 22 ± 20 %%", s.PricePerUnit)
			}
		}
		if len(m.Stores) != 24 || pop != 2680 || math.Abs(float64(capacity)-5027) > 2 || len(m.Suppliers) != 7 {
			t.Fatalf("seed %d: %d stores, %d population, %d capacity, %d suppliers", seed, len(m.Stores), pop, capacity, len(m.Suppliers))
		}
		if len(m.Zones) < 6 || len(m.Zones) > 9 {
			t.Fatalf("seed %d: %d zones", seed, len(m.Zones))
		}
	}
}

func TestScenariosAreValidAndVaried(t *testing.T) {
	families := map[string]int{}
	ticks := map[int]bool{}
	parallel := 0
	for seed := int64(0); seed < 400; seed++ {
		m, cfg, fam := ScenarioFamily(seed)
		check(t, m)
		families[fam]++
		ticks[cfg.PlayingTicks] = true
		if cfg.AuctionStrategy == "ZONE_PARALLEL" {
			parallel++
		}
		if cfg.MaxContractDuration() < 1 || cfg.AuctionMaxStoresPerTeam < 1 || cfg.StartingBalance <= 0 {
			t.Fatalf("seed %d: bad config %+v", seed, cfg)
		}
		m2, cfg2 := Scenario(seed)
		if m2.Name != m.Name || cfg2 != cfg || len(m2.Stores) != len(m.Stores) {
			t.Fatalf("seed %d: not deterministic", seed)
		}
	}
	if len(families) != 3 || len(ticks) < 6 || parallel < 80 || parallel > 200 {
		t.Fatalf("families %v, %d game lengths, %d parallel", families, len(ticks), parallel)
	}
}
