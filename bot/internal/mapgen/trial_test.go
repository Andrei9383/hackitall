package mapgen

import (
	"math"
	"strings"
	"testing"

	"hackitall/bot/maps"
)

func TestTrialEntries(t *testing.T) {
	for _, e := range trialEntries() {
		if len(e.Tags) == 0 || e.Desc == "" || e.Stresses == "" {
			t.Errorf("%s: needs tags, desc and stresses", e.Name)
		}
		if _, dup := SuiteByName(e.Name); !dup {
			t.Errorf("%s: SuiteByName misses it", e.Name)
		}
		for v := int64(1); v <= 4; v++ {
			if errs := Validate(e.Build(v)); len(errs) > 0 {
				t.Errorf("%s variant %d: %s", e.Name, v, strings.Join(errs, "; "))
			}
		}
	}
	for _, e := range Suite() { // "all" and the committed catalogue stay as they were
		if strings.HasPrefix(e.Name, "trial") {
			t.Fatalf("%s is in Suite()", e.Name)
		}
	}
	got, err := SelectSuite("trial")
	if err != nil || len(got) != 2 || got[0].Name != "trial-t40a" || got[1].Name != "trial-t40c" {
		t.Fatalf("trial = %v, %v", got, err)
	}
	if sc, err := SelectSuite("trial-scrim"); err != nil || len(sc) != 2 || sc[0].Name != "trial-t24" || sc[1].Name != "trial-t26" {
		t.Fatalf("trial-scrim = %v, %v", sc, err)
	}
	if s40, err := SelectSuite("s40"); err != nil || len(s40) != 1 || s40[0].Name != "trial-s40" {
		t.Fatalf("s40 = %v, %v", s40, err)
	}
	if all, _ := SelectSuite("all"); len(all) != len(Suite()) {
		t.Fatalf("all changed")
	}
}

func TestTrialMapsMatchExport(t *testing.T) {
	for _, c := range []struct {
		file           string
		zones, stores  int
		pop, capacity  int
		minP, maxP     int64
		multi          int
		ticks, maxStor int
	}{
		{"t40a", 12, 40, 6260, 11742, 18, 24, 9, 500, 2},
		{"t40c", 12, 40, 6320, 11855, 19, 26, 7, 500, 2},
		{"default-trial", 8, 24, 2680, 5027, 18, 24, 5, 300, 1},
		{"t24", 8, 24, 3950, 7410, 18, 26, 6, 500, 2},
		{"t26", 8, 26, 4990, 9361, 20, 25, 8, 500, 2},
		{"s40", 14, 40, 6701, 12566, 18, 24, 14, 500, 2},
		{"pb20", 13, 40, 6702, 12567, 18, 21, 11, 500, 2},
		{"pb17", 12, 40, 6701, 12568, 18, 24, 10, 500, 2},
	} {
		tm, ok := maps.TrialByFile(c.file)
		if !ok || tm.Config == nil {
			t.Fatalf("%s: missing (or its config)", c.file)
		}
		p := Describe(tm.Map)
		if p.Zones != c.zones || p.Stores != c.stores || p.Population != c.pop || p.Capacity != c.capacity ||
			p.MinPrice != c.minP || p.MaxPrice != c.maxP || p.MultiZoneStores != c.multi || p.MonopolyZones != 0 {
			t.Errorf("%s: %+v", c.file, p)
		}
		if tm.Config.PlayingTicks != c.ticks || tm.Config.AuctionMaxStoresPerTeam != c.maxStor ||
			tm.Config.StartingBalance != 100000 || tm.Config.DemandPerCustomer != 1.5 || tm.Config.DemandElasticityK != 3 {
			t.Errorf("%s config: %+v", c.file, *tm.Config)
		}
	}
	d, _ := maps.TrialByFile("default-trial")
	def := maps.Default()
	d.Map.Name = def.Name
	if Describe(d.Map) != Describe(def) {
		t.Errorf("the trial Default differs from bot/maps/default.json")
	}
}

func TestTrialLikeShape(t *testing.T) {
	for v := int64(1); v <= 8; v++ {
		m := trialLike(v)
		p := Describe(m)
		if p.Stores != 40 || p.Zones < 11 || p.Zones > 13 || p.Suppliers != 7 || math.Abs(p.CapacityRatio-1.25) > 0.01 ||
			p.MonopolyZones != 0 || p.Population < 5790 || p.Population > 6810 {
			t.Errorf("variant %d: %+v", v, p)
		}
		pop := map[string]int{}
		for _, z := range m.Zones {
			for _, s := range z.Stores {
				pop[s] = max(pop[s], z.Population)
			}
		}
		for _, s := range m.Stores {
			if s.ShelfCapacity != pop[s.Name] {
				t.Fatalf("variant %d: %s shelf %d, largest zone %d", v, s.Name, s.ShelfCapacity, pop[s.Name])
			}
		}
	}
}
