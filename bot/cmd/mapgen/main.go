// Command mapgen writes a generated map (and its game settings) for the arena and the simulator.
//
//	mapgen --scenario 7 --out /tmp/s7          → /tmp/s7.json (core.MapDef), /tmp/s7.zip (server upload), /tmp/s7.config.json
//	mapgen --players 20 --seed 3 --out /tmp/m  → a map with the organizers' settings for 20 players (default game settings)
//	mapgen --suite list                         → the map suite's catalogue, with each map's numbers
//	mapgen --suite markdown                     → the catalogue as a markdown table (team/maps.md)
//	mapgen --suite all --dir bot/maps/suite     → every suite map (variant 1) as <name>.json + <name>.zip
//	mapgen --suite hub,supply --variant 4 --dir /tmp/v4 → selected maps / tags, another random instance
//	mapgen --from maps/trial/t40a.json --out maps/trial/t40a → the server-upload ZIP of an existing map JSON
package main

import (
	"archive/zip"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"strconv"
	"strings"

	"hackitall/bot/internal/core"
	"hackitall/bot/internal/mapgen"
	"hackitall/bot/maps"
)

func main() {
	scenario := flag.Int64("scenario", -1, "scenario seed (map + game settings); -1 = use --players/--seed")
	players := flag.Int("players", 20, "players, with the organizers' generator settings")
	seed := flag.Int64("seed", 1, "map seed")
	out := flag.String("out", "map", "output path without extension")
	suite := flag.String("suite", "", "suite maps: list | all | tags and names, comma-separated")
	variant := flag.Int64("variant", 1, "suite variant (random instance) to build")
	dir := flag.String("dir", "maps/suite", "directory for --suite files")
	from := flag.String("from", "", "a map JSON (core.MapDef): validate it and write --out.zip (server upload)")
	flag.Parse()

	if *from != "" {
		m, err := maps.Load(*from)
		must(err)
		if errs := mapgen.Validate(m); len(errs) > 0 {
			must(fmt.Errorf("%s: the server would refuse it: %v", *from, errs))
		}
		must(writeZip(*out+".zip", m))
		p := mapgen.Describe(m)
		fmt.Printf("%s.zip: %d zones, %d stores, %d suppliers, population %d, capacity %d (cap/d %.2f)\n", *out,
			p.Zones, p.Stores, p.Suppliers, p.Population, p.Capacity, p.CapacityRatio)
		return
	}

	if *suite == "markdown" {
		for _, e := range mapgen.Suite() {
			fmt.Printf("| `%s` | %s | %s | %s |\n", e.Name, strings.Join(e.Tags, ", "), e.Desc, e.Stresses)
		}
		return
	}
	if *suite != "" {
		must(writeSuite(*suite, *variant, *dir))
		return
	}

	var m core.MapDef
	cfg := core.DefaultGameConfig()
	family := mapgen.FamilyOrganizers
	if *scenario >= 0 {
		m, cfg, family = mapgen.ScenarioFamily(*scenario)
	} else {
		m = mapgen.Generate(mapgen.Organizers(*players), *seed)
	}
	must(writeJSON(*out+".json", m))
	must(writeJSON(*out+".config.json", map[string]any{"config": cfg, "family": family,
		"houses": mapgen.Houses(m, *scenario+*seed)}))
	must(writeZip(*out+".zip", m))
	pop, capacity := 0, 0
	for _, z := range m.Zones {
		pop += z.Population
	}
	for _, s := range m.Suppliers {
		capacity += s.CapacityPerTick
	}
	fmt.Printf("%s: %d zones, %d stores, %d suppliers, population %d, capacity %d; %d ticks, %s, max %d stores, family %s\n",
		m.Name, len(m.Zones), len(m.Stores), len(m.Suppliers), pop, capacity, cfg.PlayingTicks, cfg.AuctionStrategy,
		cfg.AuctionMaxStoresPerTeam, family)
}

func writeSuite(sel string, variant int64, dir string) error {
	list := sel == "list"
	if list {
		sel = "all"
	}
	entries, err := mapgen.SelectSuite(sel)
	if err != nil {
		return err
	}
	if !list {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return err
		}
	}
	fmt.Printf("%-18s %-16s %5s %6s %4s %7s %8s %5s %9s %7s %5s %5s %5s %11s\n", "map", "tags", "zones", "stores", "drl",
		"people", "capacity", "cap/d", "price", "avg×3", "multi", "mono", "dead", "shelves")
	for _, e := range entries {
		m := e.Build(variant)
		if errs := mapgen.Validate(m); len(errs) > 0 {
			return fmt.Errorf("%s: the server would refuse it: %v", e.Name, errs)
		}
		p := mapgen.Describe(m)
		fmt.Printf("%-18s %-16s %5d %6d %4d %7d %8d %5.2f %4d–%-4d %7.0f %5d %5d %5d %5d–%-5d\n", e.Name, strings.Join(e.Tags, ","),
			p.Zones, p.Stores, p.Suppliers, p.Population, p.Capacity, p.CapacityRatio, p.MinPrice, p.MaxPrice, 3*p.AvgPrice,
			p.MultiZoneStores, p.MonopolyZones, p.DeadStores, p.ShelfMin, p.ShelfMax)
		if list {
			continue
		}
		base := dir + "/" + e.Name
		if variant != 1 {
			base = fmt.Sprintf("%s/%s.v%d", dir, e.Name, variant)
		}
		if err := writeJSON(base+".json", m); err != nil {
			return err
		}
		if err := writeZip(base+".zip", m); err != nil {
			return err
		}
	}
	return nil
}

func writeJSON(path string, v any) error {
	raw, err := json.MarshalIndent(v, "", " ")
	if err != nil {
		return err
	}
	return os.WriteFile(path, raw, 0o644)
}

// writeZip writes the server's upload format: map.yaml, stores.yaml, zones.yaml, suppliers.yaml.
func writeZip(path string, m core.MapDef) error {
	f, err := os.Create(path)
	if err != nil {
		return err
	}
	defer f.Close()
	z := zip.NewWriter(f)
	q := strconv.Quote
	files := map[string]string{"map.yaml": "name: " + q(m.Name) + "\ndescription: " + q("generated by bot/cmd/mapgen") + "\n"}
	var b strings.Builder
	b.WriteString("stores:\n")
	for _, s := range m.Stores {
		fmt.Fprintf(&b, "  - name: %s\n    shelfCapacity: %d\n", q(s.Name), s.ShelfCapacity)
	}
	files["stores.yaml"] = b.String()
	b.Reset()
	b.WriteString("zones:\n")
	for _, zn := range m.Zones {
		fmt.Fprintf(&b, "  - name: %s\n    population: %d\n    stores:\n", q(zn.Name), zn.Population)
		for _, s := range zn.Stores {
			fmt.Fprintf(&b, "      - %s\n", q(s))
		}
	}
	files["zones.yaml"] = b.String()
	b.Reset()
	b.WriteString("suppliers:\n")
	for _, s := range m.Suppliers {
		fmt.Fprintf(&b, "  - name: %s\n    productCategory: PRODUCE\n    qualityTier: STANDARD\n    pricePerUnit: %d\n    capacityPerTick: %d\n",
			q(s.Name), s.PricePerUnit, s.CapacityPerTick)
	}
	files["suppliers.yaml"] = b.String()
	for _, name := range []string{"map.yaml", "stores.yaml", "zones.yaml", "suppliers.yaml"} {
		w, err := z.Create(name)
		if err != nil {
			return err
		}
		if _, err := w.Write([]byte(files[name])); err != nil {
			return err
		}
	}
	return z.Close()
}

func must(err error) {
	if err != nil {
		fmt.Fprintln(os.Stderr, "mapgen:", err)
		os.Exit(1)
	}
}
