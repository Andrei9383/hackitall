package mapgen

// The map suite: named maps that together span every way a map can differ, so a bot change is judged on all
// of them and we see WHERE it breaks, not only a mean. The three final maps are unknown (and all different
// from Default): the "likely" maps follow the organizers' generator, the others push one axis each to an
// extreme the engine still accepts. Catalogue and rationale: team/maps.md. A map is built from a variant
// number, so every entry has as many random instances as wanted; variant 1 is the one written to bot/maps/suite.

import (
	"fmt"
	"math"
	"math/rand"
	"sort"
	"strings"

	"hackitall/bot/internal/core"
)

// SuiteMap is one entry of the suite.
type SuiteMap struct {
	Name     string
	Tags     []string // "likely" = the organizers' generator; the rest name the axis it stresses
	Desc     string   // what it looks like
	Stresses string   // what it tests in a bot
	Build    func(variant int64) core.MapDef
}

// Spec describes a map more freely than Params: any number of zones per store, dead stores, empty zones,
// shelf modes and groups of drills. Build follows it; the suite entries are Specs and transforms.
type Spec struct {
	Stores           int
	Zones            int       // 0: memberships / TargetStoresPerZone
	TargetPerZone    float64   // stores per zone when Zones is 0
	ZonesPerStore    []float64 // weights of 1, 2, 3, … zones per store (default {1})
	MinStoresPerZone int       // 0 = 2 (the organizers forbid monopolies); 1 allows them
	Population       int       // total over the zones with people
	PopVariation     float64   // ± fraction per zone, as the organizers' generator
	PopWeights       []float64 // explicit relative weights instead (cycled over the zones)
	EmptyZones       int       // extra zones with population 0 (they get stores like the others)
	JunkStores       int       // extra stores that serve only zones with population 0: in the auction, worth nothing
	// (a store in NO zone is not in the game at all: GameService.resolveMapStores)
	ShelfTicks   float64 // shelf ≈ this many ticks of the store's full demand (default 2)
	ShelfJitter  float64 // ± fraction (default 0.25)
	ShelfMode    string  // "demand" (default), "zonepop" (as Default: ≈ population of its largest zone), "zonepop-exact" (= it, as the trial maps), "flat" (= ShelfFlat), "inverse" (big shelves on small stores)
	ShelfFlat    int
	ShelfMin     int // default 200 (as Default's 220–440)
	ShelfMax     int // default 600
	Drills       []DrillGroup
	CapacityMult float64 // total capacity = CapacityMult × population × 1.66 (organizers: 1.13)
}

// DrillGroup is a set of suppliers sharing a price level and a share of the total capacity.
type DrillGroup struct {
	Count    int
	Price    float64 // base price per unit
	PriceVar float64 // ± fraction
	CapShare float64 // share of the total capacity (shares are normalized)
	CapMode  string  // "price" (capacity ∝ price, as Default), "equal", "random", "jitter" (1 ± 20 %, independent of price, as the trial maps)
}

// Organizer drills: 7 drills at 22 ± 20 %.
func orgDrills(n int, price, v float64) []DrillGroup {
	return []DrillGroup{{Count: n, Price: price, PriceVar: v, CapShare: 1, CapMode: "price"}}
}

// BuildSpec makes a map from a spec. Invariants: every zone (with people) has at least MinStoresPerZone stores
// when there are enough memberships, a store's zones are distinct, names are unique.
func BuildSpec(name string, s Spec, seed int64) core.MapDef {
	rng := rand.New(rand.NewSource(seed))
	if s.Stores < 1 {
		s.Stores = 1
	}
	if len(s.ZonesPerStore) == 0 {
		s.ZonesPerStore = []float64{1}
	}
	minPer := s.MinStoresPerZone
	if minPer <= 0 {
		minPer = 2
	}
	// Zones per store: deal the distribution exactly (largest remainder), then shuffle.
	k := dealCounts(s.Stores, s.ZonesPerStore)
	perStore := []int{}
	for i, c := range k {
		for j := 0; j < c; j++ {
			perStore = append(perStore, i+1)
		}
	}
	rng.Shuffle(len(perStore), func(i, j int) { perStore[i], perStore[j] = perStore[j], perStore[i] })
	memberships := 0
	for _, c := range perStore {
		memberships += c
	}
	nZones := s.Zones
	if nZones <= 0 {
		t := s.TargetPerZone
		if t <= 0 {
			t = 4
		}
		nZones = int(math.Round(float64(memberships) / t))
	}
	nZones += s.EmptyZones
	if nZones < 1 {
		nZones = 1
	}
	if nZones*minPer > memberships && memberships/minPer >= 1 {
		nZones = memberships / minPer
	}
	maxK := 0
	for _, c := range perStore {
		if c > maxK {
			maxK = c
		}
	}
	if nZones < maxK { // a store cannot serve more zones than exist
		for i := range perStore {
			if perStore[i] > nZones {
				perStore[i] = nZones
			}
		}
	}

	zoneStores := make([][]int, nZones)
	storeZones := make([][]int, s.Stores)
	for st, c := range perStore {
		for j := 0; j < c; j++ {
			best := -1
			for z := range zoneStores {
				if contains(storeZones[st], z) {
					continue
				}
				if best < 0 || len(zoneStores[z]) < len(zoneStores[best]) ||
					(len(zoneStores[z]) == len(zoneStores[best]) && rng.Intn(2) == 0) {
					best = z
				}
			}
			if best < 0 {
				break
			}
			zoneStores[best] = append(zoneStores[best], st)
			storeZones[st] = append(storeZones[st], best)
		}
	}

	// Populations: the last EmptyZones zones (in a random position) have nobody.
	empty := map[int]bool{}
	for _, z := range rng.Perm(nZones)[:min(s.EmptyZones, nZones-1)] {
		empty[z] = true
	}
	pops := make([]int, nZones)
	weights := make([]float64, nZones)
	sum := 0.0
	wi := 0
	for z := range weights {
		if empty[z] {
			continue
		}
		if len(s.PopWeights) > 0 {
			weights[z] = s.PopWeights[wi%len(s.PopWeights)]
			wi++
		} else {
			weights[z] = 1 + s.PopVariation*(2*rng.Float64()-1)
		}
		sum += weights[z]
	}
	left := s.Population
	last := -1
	for z := range pops {
		if empty[z] {
			continue
		}
		pops[z] = int(math.Round(float64(s.Population) * weights[z] / sum))
		if s.Population >= 2000 {
			pops[z] = int(math.Round(float64(s.Population)*weights[z]/sum/10) * 10)
		}
		if pops[z] < 1 {
			pops[z] = 1
		}
		left -= pops[z]
		last = z
	}
	if last >= 0 && pops[last]+left >= 1 {
		pops[last] += left
	}

	names := newNamer(rng)
	m := core.MapDef{Name: name}
	nStores := s.Stores + s.JunkStores
	storeNames := make([]string, nStores)
	for i := range storeNames {
		storeNames[i] = names.store()
	}
	// Junk stores: 2–4 per extra zone with nobody in it.
	for st := s.Stores; st < nStores; {
		n := min(nStores-st, 2+rng.Intn(3))
		if nStores-st-n == 1 {
			n++
		}
		z := []int{}
		for j := 0; j < n; j++ {
			z = append(z, st+j)
		}
		zoneStores = append(zoneStores, z)
		pops = append(pops, 0)
		st += n
	}
	for z := range zoneStores {
		zn := core.MapZone{Name: names.zone(), Population: pops[z], Stores: []string{}}
		sort.Ints(zoneStores[z])
		for _, st := range zoneStores[z] {
			zn.Stores = append(zn.Stores, storeNames[st])
		}
		m.Zones = append(m.Zones, zn)
	}

	// Shelves.
	demand := make([]float64, nStores)
	lo, hi := math.Inf(1), 0.0
	for st := 0; st < s.Stores; st++ {
		for _, z := range storeZones[st] {
			demand[st] += float64(pops[z]) / float64(len(zoneStores[z])) * 1.5
		}
		lo, hi = math.Min(lo, demand[st]), math.Max(hi, demand[st])
	}
	shelfTicks, jitter := s.ShelfTicks, s.ShelfJitter
	if shelfTicks <= 0 {
		shelfTicks = 2
	}
	if jitter == 0 {
		jitter = 0.25
	}
	sMin, sMax := s.ShelfMin, s.ShelfMax
	if sMin <= 0 {
		sMin = 200
	}
	if sMax <= 0 {
		sMax = 600
	}
	for st := 0; st < nStores; st++ {
		d := demand[st]
		switch {
		case s.ShelfMode == "inverse" && st < s.Stores:
			d = lo + hi - d
		case st >= s.Stores: // junk store: a normal-looking shelf
			d = (lo + hi) / 2
		}
		v := d * shelfTicks * (1 + jitter*(2*rng.Float64()-1))
		switch s.ShelfMode {
		case "flat":
			v = float64(s.ShelfFlat)
		case "zonepop", "zonepop-exact":
			zp := 0
			for _, z := range storeZones[min(st, s.Stores-1)] {
				zp = max(zp, pops[z])
			}
			if st >= s.Stores || zp == 0 { // junk store / only empty zones: looks like any other
				zp = s.Population / max(1, nZones)
			}
			if s.ShelfMode == "zonepop" {
				v = float64(zp) * (1 + 0.1*(2*rng.Float64()-1))
			} else {
				v = float64(zp)
			}
		}
		shelf := int(math.Round(v))
		if shelf >= 100 {
			shelf = int(math.Round(v/10) * 10)
		}
		shelf = max(sMin, min(sMax, shelf))
		m.Stores = append(m.Stores, core.MapStore{Name: storeNames[st], ShelfCapacity: max(1, shelf)})
	}
	// Junk stores sit at random positions of the list, not at the end.
	rng.Shuffle(len(m.Stores), func(i, j int) { m.Stores[i], m.Stores[j] = m.Stores[j], m.Stores[i] })
	rng.Shuffle(len(m.Zones), func(i, j int) { m.Zones[i], m.Zones[j] = m.Zones[j], m.Zones[i] })

	capMult := s.CapacityMult
	if capMult <= 0 {
		capMult = 1.13
	}
	addDrills(&m, rng, names, s.Drills, capMult*float64(s.Population)*1.66)
	return m
}

// addDrills adds drill groups sharing capTotal units per tick.
func addDrills(m *core.MapDef, rng *rand.Rand, names *namer, groups []DrillGroup, capTotal float64) {
	if len(groups) == 0 {
		groups = orgDrills(7, 22, 0.2)
	}
	shareSum := 0.0
	for _, g := range groups {
		shareSum += g.CapShare
	}
	for _, g := range groups {
		groupCap := capTotal * g.CapShare / shareSum
		prices := make([]int64, g.Count)
		weights := make([]float64, g.Count)
		wsum := 0.0
		for i := range prices {
			prices[i] = max(1, int64(math.Round(g.Price*(1+g.PriceVar*(2*rng.Float64()-1)))))
			switch g.CapMode {
			case "equal":
				weights[i] = 1
			case "random":
				weights[i] = 0.2 + rng.Float64()
			case "jitter":
				weights[i] = 1 + 0.2*(2*rng.Float64()-1)
			default:
				weights[i] = float64(prices[i])
			}
			wsum += weights[i]
		}
		for i := range prices {
			c := max(1, int(math.Round(groupCap*weights[i]/wsum)))
			m.Suppliers = append(m.Suppliers, core.MapSupplier{Name: names.supplier(), PricePerUnit: prices[i], CapacityPerTick: c})
		}
	}
	rng.Shuffle(len(m.Suppliers), func(i, j int) { m.Suppliers[i], m.Suppliers[j] = m.Suppliers[j], m.Suppliers[i] })
}

// dealCounts splits n into len(w) integer counts in proportion to the weights (largest remainder).
func dealCounts(n int, w []float64) []int {
	sum := 0.0
	for _, v := range w {
		sum += v
	}
	out := make([]int, len(w))
	type rem struct {
		i int
		r float64
	}
	rems := []rem{}
	left := n
	for i, v := range w {
		x := float64(n) * v / sum
		out[i] = int(math.Floor(x))
		left -= out[i]
		rems = append(rems, rem{i, x - math.Floor(x)})
	}
	sort.SliceStable(rems, func(a, b int) bool { return rems[a].r > rems[b].r })
	for j := 0; j < left; j++ {
		out[rems[j%len(rems)].i]++
	}
	return out
}

func contains(xs []int, x int) bool {
	for _, v := range xs {
		if v == x {
			return true
		}
	}
	return false
}

// org is the organizers' generator for a number of players, as a Spec.
func org(players int) Spec {
	return Spec{Stores: players * 3, TargetPerZone: 4, ZonesPerStore: []float64{0.79, 0.21},
		Population: players * 335, PopVariation: 0.37, Drills: orgDrills(7, 22, 0.2), CapacityMult: 1.13,
		ShelfMode: "zonepop", ShelfMin: 20, ShelfMax: 1 << 30}
}

func spec(name string, s Spec) func(int64) core.MapDef {
	return func(v int64) core.MapDef { return BuildSpec(name, s, suiteSeed(name, v)) }
}

func suiteSeed(name string, v int64) int64 {
	h := int64(1469598103934665603)
	for _, c := range name {
		h = (h ^ int64(c)) * 1099511628211
	}
	return h ^ (v * 2654435761)
}

func with(s Spec, f func(*Spec)) Spec { f(&s); return s }

// Suite is the catalogue (stable order; names are stable too: results refer to them).
func Suite() []SuiteMap {
	o20 := org(20)
	entries := []SuiteMap{
		// ---- likely: the organizers' generator (generation.json) for different player counts ----
		{Name: "org-8", Tags: []string{"likely"}, Desc: "organizers' generator for 8 players: Default-sized (24 stores) but a new draw",
			Stresses: "a 20-house room on a map made for 8: 24 stores, max 2 each, so the auction is a fight; DNQ risk",
			Build:    spec("org-8", org(8))},
		{Name: "org-12", Tags: []string{"likely"}, Desc: "organizers' generator, 12 players (36 stores)",
			Stresses: "moderate store scarcity", Build: spec("org-12", org(12))},
		{Name: "org-16", Tags: []string{"likely"}, Desc: "organizers' generator, 16 players (48 stores)",
			Stresses: "slightly scarce stores", Build: spec("org-16", org(16))},
		{Name: "org-20", Tags: []string{"likely"}, Desc: "organizers' generator, 20 players (60 stores, ~15 zones, 6,700 people)",
			Stresses: "the most likely final: one map per house count", Build: spec("org-20", o20)},
		{Name: "org-24", Tags: []string{"likely"}, Desc: "organizers' generator, 24 players (72 stores)",
			Stresses: "some stores stay cheap or unsold", Build: spec("org-24", org(24))},
		{Name: "org-30", Tags: []string{"likely"}, Desc: "organizers' generator, 30 players (90 stores)",
			Stresses: "plenty of stores: picking well beats paying more", Build: spec("org-30", org(30))},
		{Name: "org-20-renamed", Tags: []string{"likely", "robust"},
			Desc:     "org-20 with names as a server that already holds Default would rename them (\"X 2\", Default's own names)",
			Stresses: "name collisions are renamed on upload: never match stores/zones/drills by a remembered name",
			Build: func(v int64) core.MapDef {
				m := spec("org-20-renamed", o20)(v)
				return renameLikeServer(m)
			}},
		{Name: "org-20-tight", Tags: []string{"likely", "topology"},
			Desc:     "organizers' generator with 3 stores per zone and 30 % two-zone stores",
			Stresses: "fewer rivals per zone, more shared shelves",
			Build:    spec("org-20-tight", with(o20, func(s *Spec) { s.TargetPerZone = 3; s.ZonesPerStore = []float64{0.7, 0.3} }))},

		// ---- realistic: generation.json knobs drawn in plausible ranges, appended below (realisticMaps) ----

		// ---- scale: houses vs stores (the league plays 20 houses unless told otherwise) ----
		{Name: "crowded", Tags: []string{"scale"}, Desc: "12 stores, ~4 zones, 6,700 people, for a room of 20",
			Stresses: "most houses get nothing: DNQ avoidance, bidding wars, 8+ houses with 100k and no store",
			Build:    spec("crowded", with(org(4), func(s *Spec) { s.Population = 20 * 335 }))},
		{Name: "tiny", Tags: []string{"scale"}, Desc: "4 stores, 2 zones, 1 drill",
			Stresses: "extreme scarcity: 16 of 20 houses DNQ; a bot that waits to snipe may never win",
			Build: spec("tiny", Spec{Stores: 4, Zones: 2, Population: 1200, PopVariation: 0.2,
				Drills: orgDrills(1, 22, 0), CapacityMult: 1.13, ShelfMode: "zonepop", ShelfMax: 1 << 30})},
		{Name: "sparse", Tags: []string{"scale"}, Desc: "120 stores, 30 zones, 13,400 people, 10 drills",
			Stresses: "stores go for the minimum bid; store choice matters more than price; long auction (120 rounds)",
			Build:    spec("sparse", with(org(40), func(s *Spec) { s.Drills = orgDrills(10, 22, 0.2) }))},
		{Name: "huge", Tags: []string{"scale"}, Desc: "240 stores, 60 zones, 26,800 people, 30 drills",
			Stresses: "performance: bot loops over stores, zones, drills every tick; long auction",
			Build:    spec("huge", with(org(80), func(s *Spec) { s.Drills = orgDrills(30, 22, 0.25) }))},

		// ---- drills: supply level, structure and price level ----
		{Name: "scarce", Tags: []string{"supply"}, Desc: "org-20 with drills at 27 % of the organizers' capacity (≈ a third of the demand at price 0, about what is willing at a normal price)",
			Stresses: "queue fights: offer premiums, all-or-nothing activation, stockouts and rating",
			Build:    spec("scarce", with(o20, func(s *Spec) { s.CapacityMult = 0.3 }))},
		{Name: "starved", Tags: []string{"supply"}, Desc: "org-20 with drills at 9 % of the organizers' capacity",
			Stresses: "most stores never get stock; prepaid contracts that never activate; cancel/refund logic",
			Build:    spec("starved", with(o20, func(s *Spec) { s.CapacityMult = 0.1 }))},
		{Name: "glut", Tags: []string{"supply"}, Desc: "org-20 with 4× the capacity",
			Stresses: "no queues: the game is pricing and shelves; overflow destruction if over-ordering",
			Build:    spec("glut", with(o20, func(s *Spec) { s.CapacityMult = 4.5 }))},
		{Name: "one-drill", Tags: []string{"supply"}, Desc: "org-20 with a single drill (organizers' capacity)",
			Stresses: "every house in one queue: offered price decides everything; no drill choice",
			Build:    spec("one-drill", with(o20, func(s *Spec) { s.Drills = orgDrills(1, 22, 0) }))},
		{Name: "one-drill-scarce", Tags: []string{"supply", "trap"}, Desc: "org-20 with a single drill at 44 % of the organizers' capacity",
			Stresses: "single all-or-nothing queue that cannot serve everyone: offer escalation, 1-unit pebble blockers, queued money expiring (andrei/neon)",
			Build:    spec("one-drill-scarce", with(o20, func(s *Spec) { s.Drills = orgDrills(1, 22, 0); s.CapacityMult = 0.5 }))},
		{Name: "many-small-drills", Tags: []string{"supply"}, Desc: "org-20 with 60 small drills",
			Stresses: "orders must be split over many drills; 256 live-contract limit; per-drill loops",
			Build:    spec("many-small-drills", with(o20, func(s *Spec) { s.Drills = orgDrills(60, 22, 0.2) }))},
		{Name: "cheap-pebble", Tags: []string{"supply"}, Desc: "org-20 drills plus one drill at ~40 % of the price with tiny capacity",
			Stresses: "everyone rushes the cheap drill at tick 0; collisions, queued money expiring",
			Build: spec("cheap-pebble", with(o20, func(s *Spec) {
				s.Drills = []DrillGroup{{Count: 7, Price: 22, PriceVar: 0.2, CapShare: 0.98, CapMode: "price"},
					{Count: 1, Price: 9, CapShare: 0.02, CapMode: "equal"}}
			}))},
		{Name: "avg-trap-low", Tags: []string{"supply", "trap"},
			Desc:     "six tiny drills at 6–10 and two big drills at 40: the reservation price uses the PLAIN average of drill prices",
			Stresses: "reservation k×avg ≈ 3×16 = 48, barely above the big drills' 40: once the cheap capacity is gone, selling is break-even or a loss",
			Build: spec("avg-trap-low", with(o20, func(s *Spec) {
				s.Drills = []DrillGroup{{Count: 6, Price: 8, PriceVar: 0.25, CapShare: 0.12, CapMode: "equal"},
					{Count: 2, Price: 40, PriceVar: 0.05, CapShare: 0.88, CapMode: "equal"}}
			}))},
		{Name: "avg-trap-high", Tags: []string{"supply", "trap"},
			Desc:     "normal drills plus two tiny drills at 150: the plain average jumps, so the reservation price is ~3× the usual",
			Stresses: "customers accept very high prices: a bot that caps prices from the cheapest drill leaves money on the table",
			Build: spec("avg-trap-high", with(o20, func(s *Spec) {
				s.Drills = []DrillGroup{{Count: 7, Price: 22, PriceVar: 0.2, CapShare: 0.99, CapMode: "price"},
					{Count: 2, Price: 150, PriceVar: 0.1, CapShare: 0.01, CapMode: "equal"}}
			}))},
		{Name: "two-tier", Tags: []string{"supply"}, Desc: "one cheap drill with a quarter of the capacity, three expensive ones (×1.8) with the rest",
			Stresses: "who gets the cheap drill wins; renewal overlap and offer premiums on a contested drill",
			Build: spec("two-tier", with(o20, func(s *Spec) {
				s.Drills = []DrillGroup{{Count: 1, Price: 15, CapShare: 0.25, CapMode: "equal"},
					{Count: 3, Price: 30, PriceVar: 0.1, CapShare: 0.75, CapMode: "equal"}}
			}))},
		{Name: "wide-spread", Tags: []string{"supply"}, Desc: "9 drills priced 5 to 60",
			Stresses: "cost ranking, which drills are worth using at all",
			Build: spec("wide-spread", with(o20, func(s *Spec) {
				s.Drills = []DrillGroup{{Count: 9, Price: 32, PriceVar: 0.85, CapShare: 1, CapMode: "random"}}
			}))},
		{Name: "flat-prices", Tags: []string{"supply"}, Desc: "7 drills all priced exactly 22",
			Stresses: "ties everywhere: equal offers have no documented queue order; drill choice by capacity only",
			Build:    spec("flat-prices", with(o20, func(s *Spec) { s.Drills = orgDrills(7, 22, 0) }))},
		{Name: "penny", Tags: []string{"supply", "robust"}, Desc: "org-20 with drill prices 1–3",
			Stresses: "integer rounding: reservation ~6, margins of 1–2 credits, price steps of 1 are 20 %",
			Build:    spec("penny", with(o20, func(s *Spec) { s.Drills = orgDrills(7, 2, 0.5) }))},
		{Name: "rich", Tags: []string{"supply"}, Desc: "org-20 with drill prices ~400",
			Stresses: "contracts cost 18× more: 100k buys little stock, auction spend vs working capital, cash-limited ordering",
			Build:    spec("rich", with(o20, func(s *Spec) { s.Drills = orgDrills(7, 400, 0.2) }))},

		// ---- zones: who serves whom ----
		{Name: "no-overlap", Tags: []string{"topology"}, Desc: "org-20, every store in exactly one zone",
			Stresses: "no shared shelves", Build: spec("no-overlap", with(o20, func(s *Spec) { s.ZonesPerStore = []float64{1} }))},
		{Name: "heavy-overlap", Tags: []string{"topology"}, Desc: "org-20 with 30 % one-zone, 40 % two-zone, 30 % three-zone stores",
			Stresses: "shelf shared by several zones, one price and rating for all of them; zone value of multi-zone stores",
			Build:    spec("heavy-overlap", with(o20, func(s *Spec) { s.ZonesPerStore = []float64{0.3, 0.4, 0.3} }))},
		{Name: "hub", Tags: []string{"topology"}, Desc: "org-20 plus two hub stores that serve every zone",
			Stresses: "a super-store worth far more than the rest: does the bot value it right, and outbid for it?",
			Build: func(v int64) core.MapDef {
				m := spec("hub", o20)(v)
				return addHubs(m, 2, v)
			}},
		{Name: "duopolies", Tags: []string{"topology"}, Desc: "every zone has exactly 2 stores, every store 1 zone (60 stores, 30 zones)",
			Stresses: "head-to-head pricing in every zone, rating war with one rival",
			Build:    spec("duopolies", with(o20, func(s *Spec) { s.ZonesPerStore = []float64{1}; s.Zones = 30 }))},
		{Name: "monopolies", Tags: []string{"topology"}, Desc: "half the zones have a single store (organizers' generator forbids it; the server accepts it)",
			Stresses: "a monopoly store's rating has no price term (needs ≥ 2 sellers): price at the monopoly optimum",
			Build: spec("monopolies", with(o20, func(s *Spec) {
				s.ZonesPerStore = []float64{1}
				s.MinStoresPerZone = 1
				s.TargetPerZone = 1.5
			}))},
		{Name: "islands", Tags: []string{"topology"}, Desc: "every store is alone in its own zone (60 zones)",
			Stresses: "no competition after the auction: pure monopoly pricing; store value = its zone's population",
			Build:    spec("islands", with(o20, func(s *Spec) { s.ZonesPerStore = []float64{1}; s.MinStoresPerZone = 1; s.Zones = 60 }))},
		{Name: "mega-zone", Tags: []string{"topology"}, Desc: "one zone with all 40 stores",
			Stresses: "every owned store competes with every other; zone average price is the whole market",
			Build: spec("mega-zone", Spec{Stores: 40, Zones: 1, Population: 6700, Drills: orgDrills(7, 22, 0.2),
				CapacityMult: 1.13, ShelfTicks: 3})},
		{Name: "skewed-pop", Tags: []string{"topology"}, Desc: "org-20 where one zone holds ~half the population",
			Stresses: "store values differ 10×: the auction must price by zone population, not uniformly",
			Build:    spec("skewed-pop", with(o20, func(s *Spec) { s.PopWeights = []float64{14, 1, 1, 1, 1, 1, 1, 1, 1, 1, 1, 1, 1, 1, 1} }))},
		{Name: "dead-weight", Tags: []string{"topology", "trap"},
			Desc:     "org-20 plus 6 junk stores (only in zones with population 0) and 3 empty zones among the normal ones",
			Stresses: "stores worth nothing (no customers ever) or less than they look (a two-zone store whose second zone is empty): never bid on them, never stock them",
			Build:    spec("dead-weight", with(o20, func(s *Spec) { s.JunkStores = 6; s.EmptyZones = 3 }))},
		{Name: "hidden-junk", Tags: []string{"topology", "trap"},
			Desc:     "org-12 plus 24 junk stores in zones with population 0 (40 % of the auction is worthless)",
			Stresses: "the round's zoneNames name a zone whose population is 0 (readable from /game/state): never pay for it; under DNQ pressure a 1-credit junk store does classify you",
			Build:    spec("hidden-junk", with(org(12), func(s *Spec) { s.JunkStores = 24 }))},
		{Name: "bridge-pump", Tags: []string{"topology", "trap"},
			Desc:     "4 rich core zones (4 stores each) and 8 small feeder zones (2 stores each, ~1:5 population); each feeder shares one bridge store with a core zone",
			Stresses: "cross-zone rating pump (rating is per store, shared by its zones; the zone average counts stores, not houses): feeder pricing moves the bridge store's rating in the core zone (andrei/neon, I15)",
			Build:    bridgePump},
		{Name: "mixed-density", Tags: []string{"topology"},
			Desc:     "zones of very different sizes: 2, 3, 6, 8 and 12 stores, population not in proportion",
			Stresses: "rivals per zone vary 2–12: per-zone competition estimates, store value = population / rivals (andrei/neon)",
			Build:    mixedDensity},

		// ---- shelves ----
		{Name: "tiny-shelves", Tags: []string{"shelf"}, Desc: "org-20 with shelves of ~0.4 ticks of demand (min 10)",
			Stresses: "stock overflow is destroyed: deliveries must fit the shelf every tick; stockouts → rating",
			Build:    spec("tiny-shelves", with(o20, func(s *Spec) { s.ShelfMode = "demand"; s.ShelfTicks = 0.4; s.ShelfMin = 10; s.ShelfMax = 200 }))},
		{Name: "huge-shelves", Tags: []string{"shelf"}, Desc: "org-20 with shelves of ~15 ticks of demand",
			Stresses: "stockpiling is possible: end-of-game stock valued at the cheapest drill price",
			Build:    spec("huge-shelves", with(o20, func(s *Spec) { s.ShelfMode = "demand"; s.ShelfTicks = 15; s.ShelfMin = 200; s.ShelfMax = 20000 }))},
		{Name: "inverse-shelves", Tags: []string{"shelf", "trap"}, Desc: "org-20 where small stores have big shelves and big stores small ones",
			Stresses: "shelf size is not a proxy for store value",
			Build:    spec("inverse-shelves", with(o20, func(s *Spec) { s.ShelfMode = "inverse"; s.ShelfTicks = 2.5; s.ShelfMin = 40; s.ShelfMax = 2000 }))},

		// ---- robustness ----
		{Name: "odd-names", Tags: []string{"robust"}, Desc: "org-12 with unicode, quotes, YAML-special characters, numbers and 100-char names",
			Stresses: "parsing and name handling (JSON, logs, maps keyed by name)",
			Build:    func(v int64) core.MapDef { return oddNames(spec("odd-names", org(12))(v)) }},
		{Name: "big-numbers", Tags: []string{"robust"}, Desc: "org-8 scaled up: 2.7 million people, shelves 100k+, capacities millions",
			Stresses: "overflow and float precision in demand, money and quantities; quantities beyond int32 in bot maths",
			Build:    spec("big-numbers", with(org(8), func(s *Spec) { s.Population = 8 * 335 * 1000; s.ShelfMax = 2_000_000 }))},
		{Name: "minimal", Tags: []string{"robust"}, Desc: "org-8 shrunk: 8–20 people per zone, shelf ≥ 1, drill capacities of a few units",
			Stresses: "rounding to zero: zero customers, zero willing demand, 1-unit orders",
			Build:    spec("minimal", with(org(8), func(s *Spec) { s.Population = 100; s.ShelfMin = 1 }))},
	}
	entries = append(entries, realisticMaps()...)
	return append(entries, finals40Maps()...)
}

// realisticMaps: 24 playable maps for a ~20-house room. real-01..real-16 are draws of the organizers'
// generator knobs near Default; real-17..real-24 add broader non-extreme final-round themes (mildly
// contested supply, tiered drills, higher/lower wholesale prices, metro+suburbs, 3/4-zone crossroads,
// tighter/roomier shelves, duopoly-leaning districts). This is what to tune on; the other tags are
// regression checks.
func realisticMaps() []SuiteMap {
	var out []SuiteMap
	for i := 1; i <= 16; i++ {
		rng := rand.New(rand.NewSource(int64(i)*104729 + 7))
		players := 14 + rng.Intn(13)
		sp := Spec{
			Stores:        int(math.Round(float64(players) * (2.5 + rng.Float64()))),
			TargetPerZone: 3 + 2*rng.Float64(),
			PopVariation:  0.2 + 0.25*rng.Float64(),
			Population:    players * (280 + rng.Intn(120)),
			CapacityMult:  0.8 + 0.7*rng.Float64(),
			ShelfMode:     "zonepop", ShelfMin: 20, ShelfMax: 1 << 30,
		}
		two := 0.1 + 0.25*rng.Float64()
		three := 0.0
		if rng.Intn(3) == 0 {
			three = 0.05
		}
		sp.ZonesPerStore = []float64{1 - two - three, two, three}
		sp.Drills = orgDrills(5+rng.Intn(6), []float64{18, 22, 22, 26}[rng.Intn(4)], 0.1+0.2*rng.Float64())
		name := fmt.Sprintf("real-%02d", i)
		out = append(out, SuiteMap{Name: name, Tags: []string{"realistic"},
			Desc: fmt.Sprintf("organizers' generator, %d players, %d stores, ~%.1f stores/zone, %.0f %% multi-zone, %d drills, capacity ×%.2f",
				players, sp.Stores, sp.TargetPerZone, 100*(two+three), sp.Drills[0].Count, sp.CapacityMult),
			Stresses: "plausible final: tune on these",
			Build:    spec(name, sp)})
	}

	themed := []SuiteMap{
		{Name: "real-17", Tags: []string{"realistic"},
			Desc:     "contested normal supply: 56 stores, ~3.8/zone, 25 % two-zone, 7 drills @ 22 ± 20 %, capacity ×0.52 (cap/d ≈ 0.58)",
			Stresses: "plausible final with mildly tight supply: cheap drills fill up so offer premiums and overlap renewal matter without starving the map",
			Build: spec("real-17", Spec{
				Stores: 56, TargetPerZone: 3.8, ZonesPerStore: []float64{0.75, 0.25},
				Population: 6700, PopVariation: 0.35, Drills: orgDrills(7, 22, 0.2), CapacityMult: 0.52,
				ShelfMode: "zonepop", ShelfMin: 20, ShelfMax: 1 << 30,
			})},
		{Name: "real-18", Tags: []string{"realistic"},
			Desc:     "tiered realistic drills: 60 stores, ~4/zone, 8 drills in 3 bands (2 @ 15, 3 @ 22, 3 @ 30), capacity ×0.65 (cap/d ≈ 0.72)",
			Stresses: "plausible final with tiered wholesale costs: fighting for cheap drills pays while expensive ones stay profitable",
			Build: spec("real-18", Spec{
				Stores: 60, TargetPerZone: 4.0, ZonesPerStore: []float64{0.78, 0.22},
				Population: 6700, PopVariation: 0.35, CapacityMult: 0.65,
				Drills: []DrillGroup{
					{Count: 2, Price: 15, PriceVar: 0.1, CapShare: 0.25, CapMode: "equal"},
					{Count: 3, Price: 22, PriceVar: 0.1, CapShare: 0.45, CapMode: "equal"},
					{Count: 3, Price: 30, PriceVar: 0.1, CapShare: 0.30, CapMode: "equal"},
				},
				ShelfMode: "zonepop", ShelfMin: 20, ShelfMax: 1 << 30,
			})},
		{Name: "real-19", Tags: []string{"realistic"},
			Desc:     "higher wholesale cost: 54 stores, ~3.8/zone, 7 drills @ 34 ± 20 % (R ≈ 102), capacity ×1.05",
			Stresses: "plausible final with ~1.5× higher spice cost: contract prepayments press against 100k working capital and auction budget",
			Build: spec("real-19", Spec{
				Stores: 54, TargetPerZone: 3.8, ZonesPerStore: []float64{0.75, 0.25},
				Population: 6400, PopVariation: 0.35, Drills: orgDrills(7, 34, 0.2), CapacityMult: 1.05,
				ShelfMode: "zonepop", ShelfMin: 20, ShelfMax: 1 << 30,
			})},
		{Name: "real-20", Tags: []string{"realistic"},
			Desc:     "compact lower-cost town: 44 stores, ~3.5/zone, 4,600 people, 6 drills @ 14 ± 20 % (R ≈ 42), capacity ×1.00",
			Stresses: "plausible final with tighter auction (44 stores) and lower operating profit relative to 100k start cash: auction discipline matters",
			Build: spec("real-20", Spec{
				Stores: 44, TargetPerZone: 3.5, ZonesPerStore: []float64{0.80, 0.20},
				Population: 4600, PopVariation: 0.30, Drills: orgDrills(6, 14, 0.2), CapacityMult: 1.00,
				ShelfMode: "zonepop", ShelfMin: 20, ShelfMax: 1 << 30,
			})},
		{Name: "real-21", Tags: []string{"realistic"},
			Desc:     "metro core + suburbs: 58 stores, ~4.2/zone, 7,600 people with 3 rich downtown zones (~3–5× outer suburbs), 28 % multi-zone",
			Stresses: "plausible final with uneven city geography: population-weighted store valuation and selective bidding drive big score spread",
			Build: spec("real-21", Spec{
				Stores: 58, TargetPerZone: 4.2, ZonesPerStore: []float64{0.72, 0.24, 0.04},
				Population: 7600, PopWeights: []float64{3.0, 2.5, 2.2, 1.4, 1.2, 1.0, 0.9, 0.8, 0.7, 0.6, 0.6, 0.5, 0.5, 0.4, 0.4, 0.4, 0.4, 0.4},
				Drills: orgDrills(7, 22, 0.2), CapacityMult: 0.95,
				ShelfMode: "zonepop", ShelfMin: 20, ShelfMax: 1 << 30,
			})},
		{Name: "real-22", Tags: []string{"realistic"},
			Desc:     "crossroads overlap: 56 stores, ~4.5/zone, 55/30/12/3 % 1–4 zone stores, 8 equal-cap drills @ 21 ± 25 %, capacity ×0.90",
			Stresses: "plausible final using the generator's 3- and 4-zone crossroads stores: super-store valuation and shared-shelf pricing",
			Build: spec("real-22", Spec{
				Stores: 56, TargetPerZone: 4.5, ZonesPerStore: []float64{0.55, 0.30, 0.12, 0.03},
				Population: 6800, PopVariation: 0.35, CapacityMult: 0.90,
				Drills:    []DrillGroup{{Count: 8, Price: 21, PriceVar: 0.25, CapShare: 1, CapMode: "equal"}},
				ShelfMode: "zonepop", ShelfMin: 20, ShelfMax: 1 << 30,
			})},
		{Name: "real-23", Tags: []string{"realistic"},
			Desc:     "tight-normal shelves & few drills: 52 stores, ~3.5/zone, shelves ≈ 1.35 ticks of demand, 4 drills @ 23 ± 18 %, capacity ×0.75",
			Stresses: "plausible final with leaner shelves and fewer larger drills: overflow/stockout discipline and chunking under moderate contention",
			Build: spec("real-23", Spec{
				Stores: 52, TargetPerZone: 3.5, ZonesPerStore: []float64{0.78, 0.22},
				Population: 6600, PopVariation: 0.35, Drills: orgDrills(4, 23, 0.18), CapacityMult: 0.75,
				ShelfMode: "demand", ShelfTicks: 1.35, ShelfJitter: 0.20, ShelfMin: 120, ShelfMax: 800,
			})},
		{Name: "real-24", Tags: []string{"realistic"},
			Desc:     "duopoly-leaning & roomy shelves: 50 stores, ~2.5/zone, shelves ≈ 3.5 ticks of demand, 12 drills @ 20 ± 25 %, capacity ×1.15",
			Stresses: "plausible final with small 2–3 store zones, roomy shelves for buffering, and many drills to split across",
			Build: spec("real-24", Spec{
				Stores: 50, TargetPerZone: 2.5, ZonesPerStore: []float64{0.82, 0.18},
				Population: 6400, PopVariation: 0.35, CapacityMult: 1.15,
				Drills:    []DrillGroup{{Count: 12, Price: 20, PriceVar: 0.25, CapShare: 1, CapMode: "random"}},
				ShelfMode: "demand", ShelfTicks: 3.5, ShelfJitter: 0.20, ShelfMin: 250, ShelfMax: 1500,
			})},
	}
	return append(out, themed...)
}

// finals40Maps: 16 diverse, non-extreme playable maps with EXACTLY 40 stores (confirmed by SAP organizers
// for the 3 Sunday final rounds, max 2 stores/team => scarcity ≈ 1.0 for ~20 teams, playingTicks ≈ 500).
// Primary benchmark & tuning pack for #16/#19/#20/#21.
func finals40Maps() []SuiteMap {
	return []SuiteMap{
		{Name: "finals40-01", Tags: []string{"finals40"},
			Desc:     "40-store organizer baseline: ~4/zone, 79/21 % 1/2-zone, 6,700 people, 7 drills @ 22 ± 20 %, capacity ×1.13",
			Stresses: "confirmed finals baseline (40 stores, 20 houses => scarcity ≈ 1.0): zero surplus stores, DNQ & bidding balance",
			Build: spec("finals40-01", Spec{
				Stores: 40, TargetPerZone: 4.0, ZonesPerStore: []float64{0.79, 0.21},
				Population: 6700, PopVariation: 0.37, Drills: orgDrills(7, 22, 0.2), CapacityMult: 1.13,
				ShelfMode: "zonepop", ShelfMin: 20, ShelfMax: 1 << 30,
			})},
		{Name: "finals40-02", Tags: []string{"finals40"},
			Desc:     "40-store compact population: ~4/zone, 4,700 people (~14p pop scale), 7 drills @ 22 ± 20 %, capacity ×1.13",
			Stresses: "40-store finals with lower population: 100k starting cash matters more relative to operating profit",
			Build: spec("finals40-02", Spec{
				Stores: 40, TargetPerZone: 4.0, ZonesPerStore: []float64{0.79, 0.21},
				Population: 4700, PopVariation: 0.35, Drills: orgDrills(7, 22, 0.2), CapacityMult: 1.13,
				ShelfMode: "zonepop", ShelfMin: 20, ShelfMax: 1 << 30,
			})},
		{Name: "finals40-03", Tags: []string{"finals40"},
			Desc:     "40-store high-pop metro: ~4/zone, 8,200 people (~410/house), 7 drills @ 22 ± 20 %, capacity ×1.10",
			Stresses: "40-store finals with heavy demand: operating profit dominates 100k start cash fast; store quality beats thrift",
			Build: spec("finals40-03", Spec{
				Stores: 40, TargetPerZone: 4.0, ZonesPerStore: []float64{0.75, 0.25},
				Population: 8200, PopVariation: 0.35, Drills: orgDrills(7, 22, 0.2), CapacityMult: 1.10,
				ShelfMode: "zonepop", ShelfMin: 20, ShelfMax: 1 << 30,
			})},
		{Name: "finals40-04", Tags: []string{"finals40"},
			Desc:     "40-store mildly contested supply: ~3.8/zone, 25 % two-zone, 6,700 people, 7 drills @ 22 ± 20 %, capacity ×0.55 (cap/d ≈ 0.61)",
			Stresses: "40-store finals where cheap drills genuinely fill up: offer premiums and overlap renewal matter without starving the map",
			Build: spec("finals40-04", Spec{
				Stores: 40, TargetPerZone: 3.8, ZonesPerStore: []float64{0.75, 0.25},
				Population: 6700, PopVariation: 0.35, Drills: orgDrills(7, 22, 0.2), CapacityMult: 0.55,
				ShelfMode: "zonepop", ShelfMin: 20, ShelfMax: 1 << 30,
			})},
		{Name: "finals40-05", Tags: []string{"finals40"},
			Desc:     "40-store tight-contested supply: ~4/zone, 6,400 people, 6 drills @ 21 ± 22 %, capacity ×0.45 (cap/d ≈ 0.50)",
			Stresses: "40-store finals under tight-normal drill contention: dynamic offer escalation, tranche sizing, and queue discipline",
			Build: spec("finals40-05", Spec{
				Stores: 40, TargetPerZone: 4.0, ZonesPerStore: []float64{0.78, 0.22},
				Population: 6400, PopVariation: 0.35, Drills: orgDrills(6, 21, 0.22), CapacityMult: 0.45,
				ShelfMode: "zonepop", ShelfMin: 20, ShelfMax: 1 << 30,
			})},
		{Name: "finals40-06", Tags: []string{"finals40"},
			Desc:     "40-store abundant supply: ~4/zone, 6,700 people, 8 drills @ 22 ± 20 %, capacity ×1.65 (cap/d ≈ 1.83)",
			Stresses: "40-store finals with zero queue friction: pure auction valuation, long-game reputation warfare, and shelf sizing",
			Build: spec("finals40-06", Spec{
				Stores: 40, TargetPerZone: 4.0, ZonesPerStore: []float64{0.78, 0.22},
				Population: 6700, PopVariation: 0.35, Drills: orgDrills(8, 22, 0.2), CapacityMult: 1.65,
				ShelfMode: "zonepop", ShelfMin: 20, ShelfMax: 1 << 30,
			})},
		{Name: "finals40-07", Tags: []string{"finals40"},
			Desc:     "40-store tiered drills: ~4/zone, 6,700 people, 8 drills in 3 bands (2 @ 15, 3 @ 22, 3 @ 30), capacity ×0.68 (cap/d ≈ 0.75)",
			Stresses: "40-store finals with tiered wholesale costs: winning cheap 15-credit drill slots pays big while 30-credit drills stay profitable",
			Build: spec("finals40-07", Spec{
				Stores: 40, TargetPerZone: 4.0, ZonesPerStore: []float64{0.78, 0.22},
				Population: 6700, PopVariation: 0.35, CapacityMult: 0.68,
				Drills: []DrillGroup{
					{Count: 2, Price: 15, PriceVar: 0.1, CapShare: 0.25, CapMode: "equal"},
					{Count: 3, Price: 22, PriceVar: 0.1, CapShare: 0.45, CapMode: "equal"},
					{Count: 3, Price: 30, PriceVar: 0.1, CapShare: 0.30, CapMode: "equal"},
				},
				ShelfMode: "zonepop", ShelfMin: 20, ShelfMax: 1 << 30,
			})},
		{Name: "finals40-08", Tags: []string{"finals40"},
			Desc:     "40-store higher wholesale cost: ~3.8/zone, 6,500 people, 7 drills @ 34 ± 20 % (R ≈ 100), capacity ×1.05",
			Stresses: "40-store finals with ~1.5× higher spice cost: tick-0 duration ramping (maxDur ≈ 50 at T=500) and auction/working-capital tradeoff",
			Build: spec("finals40-08", Spec{
				Stores: 40, TargetPerZone: 3.8, ZonesPerStore: []float64{0.75, 0.25},
				Population: 6500, PopVariation: 0.35, Drills: orgDrills(7, 34, 0.2), CapacityMult: 1.05,
				ShelfMode: "zonepop", ShelfMin: 20, ShelfMax: 1 << 30,
			})},
		{Name: "finals40-09", Tags: []string{"finals40"},
			Desc:     "40-store lower wholesale cost: ~3.8/zone, 5,800 people, 6 drills @ 14 ± 20 % (R ≈ 42), capacity ×1.05",
			Stresses: "40-store finals with cheaper spice and tighter margins: auction thrift and low offer premiums",
			Build: spec("finals40-09", Spec{
				Stores: 40, TargetPerZone: 3.8, ZonesPerStore: []float64{0.80, 0.20},
				Population: 5800, PopVariation: 0.30, Drills: orgDrills(6, 14, 0.2), CapacityMult: 1.05,
				ShelfMode: "zonepop", ShelfMin: 20, ShelfMax: 1 << 30,
			})},
		{Name: "finals40-10", Tags: []string{"finals40"},
			Desc:     "40-store metro core + suburbs: ~4/zone, 7,200 people with 3 rich downtown zones (~3–5× outer suburbs), 25 % two-zone",
			Stresses: "40-store finals with uneven city geography: population-weighted store valuation in a zero-surplus auction",
			Build: spec("finals40-10", Spec{
				Stores: 40, TargetPerZone: 4.0, ZonesPerStore: []float64{0.75, 0.25},
				Population: 7200, PopWeights: []float64{3.0, 2.5, 2.2, 1.3, 1.1, 1.0, 0.9, 0.8, 0.7, 0.6, 0.5, 0.5},
				Drills: orgDrills(7, 22, 0.2), CapacityMult: 0.95,
				ShelfMode: "zonepop", ShelfMin: 20, ShelfMax: 1 << 30,
			})},
		{Name: "finals40-11", Tags: []string{"finals40"},
			Desc:     "40-store crossroads overlap: ~4.5/zone, 55/30/12/3 % 1–4 zone stores, 6,700 people, 8 equal-cap drills @ 21 ± 25 %, capacity ×0.92",
			Stresses: "40-store finals with 3- and 4-zone crossroads super-stores: high-value bidding and multi-zone shared-shelf pricing",
			Build: spec("finals40-11", Spec{
				Stores: 40, TargetPerZone: 4.5, ZonesPerStore: []float64{0.55, 0.30, 0.12, 0.03},
				Population: 6700, PopVariation: 0.35, CapacityMult: 0.92,
				Drills:    []DrillGroup{{Count: 8, Price: 21, PriceVar: 0.25, CapShare: 1, CapMode: "equal"}},
				ShelfMode: "zonepop", ShelfMin: 20, ShelfMax: 1 << 30,
			})},
		{Name: "finals40-12", Tags: []string{"finals40"},
			Desc:     "40-store clean single-zone: 10 zones × 4 stores, no multi-zone overlap, 6,700 people (PopVar 45 %), 7 drills @ 22 ± 20 %",
			Stresses: "40-store finals with zero overlap: pure zone-population valuation and clean per-zone rating competition",
			Build: spec("finals40-12", Spec{
				Stores: 40, Zones: 10, ZonesPerStore: []float64{1},
				Population: 6700, PopVariation: 0.45, Drills: orgDrills(7, 22, 0.2), CapacityMult: 1.05,
				ShelfMode: "zonepop", ShelfMin: 20, ShelfMax: 1 << 30,
			})},
		{Name: "finals40-13", Tags: []string{"finals40"},
			Desc:     "40-store duopoly/triopoly districts: ~2.6/zone (~18 small zones), 18 % two-zone, 6,400 people, 7 drills @ 22 ± 20 %, capacity ×1.00",
			Stresses: "40-store finals with small 2–3 store zones: intense head-to-head rating battles and Rating-Lock Blitz at T=500",
			Build: spec("finals40-13", Spec{
				Stores: 40, TargetPerZone: 2.6, ZonesPerStore: []float64{0.82, 0.18},
				Population: 6400, PopVariation: 0.35, Drills: orgDrills(7, 22, 0.2), CapacityMult: 1.00,
				ShelfMode: "zonepop", ShelfMin: 20, ShelfMax: 1 << 30,
			})},
		{Name: "finals40-14", Tags: []string{"finals40"},
			Desc:     "40-store crowded districts: ~5.5/zone (~9 large zones), 28 % two-zone, 6,800 people, 8 drills @ 22 ± 20 %, capacity ×1.05",
			Stresses: "40-store finals with 5–6 rivals per zone: weaker single-store zone-average influence and slower rating leverage",
			Build: spec("finals40-14", Spec{
				Stores: 40, TargetPerZone: 5.5, ZonesPerStore: []float64{0.72, 0.28},
				Population: 6800, PopVariation: 0.35, Drills: orgDrills(8, 22, 0.2), CapacityMult: 1.05,
				ShelfMode: "zonepop", ShelfMin: 20, ShelfMax: 1 << 30,
			})},
		{Name: "finals40-15", Tags: []string{"finals40"},
			Desc:     "40-store tighter shelves & few drills: ~3.8/zone, shelves ≈ 1.35 ticks of demand, 4 drills @ 23 ± 18 %, capacity ×0.78",
			Stresses: "40-store finals with leaner shelves and 4 big drills: overflow/stockout discipline and chunking under moderate contention",
			Build: spec("finals40-15", Spec{
				Stores: 40, TargetPerZone: 3.8, ZonesPerStore: []float64{0.78, 0.22},
				Population: 6600, PopVariation: 0.35, Drills: orgDrills(4, 23, 0.18), CapacityMult: 0.78,
				ShelfMode: "demand", ShelfTicks: 1.35, ShelfJitter: 0.20, ShelfMin: 120, ShelfMax: 900,
			})},
		{Name: "finals40-16", Tags: []string{"finals40"},
			Desc:     "40-store roomy shelves & many drills: ~3.5/zone, shelves ≈ 3.5 ticks of demand, 12 random-cap drills @ 20 ± 30 %, capacity ×1.15",
			Stresses: "40-store finals with roomy shelves for buffering and 12 varied drills to rank and split across",
			Build: spec("finals40-16", Spec{
				Stores: 40, TargetPerZone: 3.5, ZonesPerStore: []float64{0.78, 0.22},
				Population: 6600, PopVariation: 0.35, CapacityMult: 1.15,
				Drills:    []DrillGroup{{Count: 12, Price: 20, PriceVar: 0.30, CapShare: 1, CapMode: "random"}},
				ShelfMode: "demand", ShelfTicks: 3.5, ShelfJitter: 0.20, ShelfMin: 250, ShelfMax: 1600,
			})},
	}
}

// SuiteByName finds a suite entry (the extra entries of trialEntries included).
func SuiteByName(name string) (SuiteMap, bool) {
	for _, e := range append(Suite(), trialEntries()...) {
		if e.Name == name {
			return e, true
		}
	}
	return SuiteMap{}, false
}

// SelectSuite picks entries by "all", tags or names (comma-separated, mixed). "all" is Suite(); the trial
// entries (trialEntries: tags trial, trial-default, trial-edge, trial-all, triallike) are only picked by name or tag.
func SelectSuite(sel string) ([]SuiteMap, error) {
	all := Suite()
	if sel == "" || sel == "all" {
		return all, nil
	}
	all = append(all, trialEntries()...)
	var out []SuiteMap
	seen := map[string]bool{}
	for _, w := range strings.Split(sel, ",") {
		w = strings.TrimSpace(w)
		found := false
		for _, e := range all {
			if e.Name == w || hasTag(e, w) {
				found = true
				if !seen[e.Name] {
					seen[e.Name] = true
					out = append(out, e)
				}
			}
		}
		if !found {
			return nil, fmt.Errorf("suite: no map or tag %q", w)
		}
	}
	return out, nil
}

func hasTag(e SuiteMap, t string) bool {
	for _, x := range e.Tags {
		if x == t {
			return true
		}
	}
	return false
}

// addHubs adds n stores that serve every zone with people.
func addHubs(m core.MapDef, n int, v int64) core.MapDef {
	rng := rand.New(rand.NewSource(v + 99))
	names := newNamer(rng)
	used := map[string]bool{}
	for _, s := range m.Stores {
		used[s.Name] = true
	}
	for i := 0; i < n; i++ {
		name := names.store()
		for used[name] {
			name = names.store()
		}
		used[name] = true
		m.Stores = append(m.Stores, core.MapStore{Name: name, ShelfCapacity: 1500})
		for z := range m.Zones {
			if m.Zones[z].Population > 0 {
				m.Zones[z].Stores = append(m.Zones[z].Stores, name)
			}
		}
	}
	rng.Shuffle(len(m.Stores), func(i, j int) { m.Stores[i], m.Stores[j] = m.Stores[j], m.Stores[i] })
	return m
}

// renameLikeServer renames as an upload onto a server that already holds Default does: names taken by
// Default's stores/zones/drills get " 2"; we also reuse Default's names to make that happen.
func renameLikeServer(m core.MapDef) core.MapDef {
	defStores := []string{"Goldsand Trading Post", "Dustveil Trade Depot", "Addax Dry Goods", "Sandgrouse Caravan Market",
		"Aloe Water Market", "Sunstone Trading Post", "Juniper Water Market", "Cinder Night Market"}
	ren := map[string]string{}
	for i := range m.Stores {
		var n string
		if i < len(defStores) {
			n = defStores[i] + " 2" // what the server makes of a colliding name
		} else if i%3 == 0 {
			n = fmt.Sprintf("%s %d", m.Stores[i].Name, 2+i%4)
		} else {
			continue
		}
		ren[m.Stores[i].Name] = n
		m.Stores[i].Name = n
	}
	for z := range m.Zones {
		for j, s := range m.Zones[z].Stores {
			if n, ok := ren[s]; ok {
				m.Zones[z].Stores[j] = n
			}
		}
		if z%2 == 0 {
			m.Zones[z].Name += " 2"
		}
	}
	for i := range m.Suppliers {
		if i%2 == 1 {
			m.Suppliers[i].Name += " 3"
		}
	}
	return m
}

// oddNames gives stores, zones and drills names that break naive parsing.
func oddNames(m core.MapDef) core.MapDef {
	odd := []string{
		"Ünïcødé Bazaar ☀", "O'Brien's \"Spice\" Shop", "Key: Value Market", "# Not A Comment", "- Dash Depot",
		"123", "0", "true", "null", "Tab\tStore", "Back\\slash Post", "Ω", "Sand & Salt <b>Market</b>",
		strings.Repeat("Long", 25), "名前の店", "Comma, Shop", "[Bracket] {Brace}", "Emoji 🐪 Caravan",
	}
	ren := map[string]string{}
	for i := range m.Stores {
		if i < len(odd) {
			ren[m.Stores[i].Name] = odd[i]
			m.Stores[i].Name = odd[i]
		}
	}
	// two stores whose names differ only in case
	if len(m.Stores) > len(odd)+1 {
		a := m.Stores[len(odd)].Name
		b := strings.ToUpper(a)
		ren[m.Stores[len(odd)+1].Name] = b
		m.Stores[len(odd)+1].Name = b
	}
	for z := range m.Zones {
		for j, s := range m.Zones[z].Stores {
			if n, ok := ren[s]; ok {
				m.Zones[z].Stores[j] = n
			}
		}
	}
	zoneOdd := []string{"Zone: One", "ゾーン", "\"Quoted\" Reach", "999"}
	for z := range m.Zones {
		if z < len(zoneOdd) {
			m.Zones[z].Name = zoneOdd[z]
		}
	}
	supOdd := []string{"Drill #1", "Drill: Two", "ドリル"}
	for i := range m.Suppliers {
		if i < len(supOdd) {
			m.Suppliers[i].Name = supOdd[i]
		}
	}
	return m
}

// Validate checks the rules the server applies on upload (MapUploadService + MapNumericValidator) with the
// default demand settings. An empty result means the server accepts the map.
func Validate(m core.MapDef) []string {
	var errs []string
	bad := func(f string, a ...any) { errs = append(errs, fmt.Sprintf(f, a...)) }
	if strings.TrimSpace(m.Name) == "" {
		bad("map name is blank")
	}
	if len(m.Stores) == 0 || len(m.Zones) == 0 || len(m.Suppliers) == 0 {
		bad("needs at least one store, zone and supplier")
	}
	const intMax = math.MaxInt32
	stores := map[string]int64{}
	for _, s := range m.Stores {
		if _, dup := stores[s.Name]; dup {
			bad("duplicate store %q", s.Name)
		}
		if s.ShelfCapacity <= 0 || s.ShelfCapacity > intMax {
			bad("store %q: shelf %d", s.Name, s.ShelfCapacity)
		}
		if len(s.Name) > 255 {
			bad("store %q: name over 255 bytes", s.Name)
		}
		stores[s.Name] = 0
	}
	for _, z := range m.Zones {
		if z.Population < 0 || z.Population > intMax {
			bad("zone %q: population %d", z.Name, z.Population)
		}
		demand := int64(math.Round(float64(z.Population) * core.DefDemandPerCustomer * 3)) // margin for shifted settings
		seen := map[string]bool{}
		for _, s := range z.Stores {
			if seen[s] {
				bad("zone %q: duplicate store %q", z.Name, s)
			}
			seen[s] = true
			if _, ok := stores[s]; !ok {
				bad("zone %q: unknown store %q", z.Name, s)
				continue
			}
			stores[s] += demand
			if stores[s] > intMax {
				bad("store %q: combined demand %d over int32", s, stores[s])
			}
		}
	}
	for _, s := range m.Suppliers {
		if s.CapacityPerTick <= 0 || s.CapacityPerTick > intMax || s.PricePerUnit <= 0 {
			bad("supplier %q: capacity %d price %d", s.Name, s.CapacityPerTick, s.PricePerUnit)
		}
	}
	return errs
}

// Profile summarizes a map in numbers a strategy cares about (for the catalogue and the per-map report).
type Profile struct {
	Zones, Stores, Suppliers  int
	Population                int
	Capacity                  int
	DemandAtZero              float64 // population × 1.5
	CapacityRatio             float64 // capacity / demand at price 0
	DeadStores, EmptyZones    int
	MonopolyZones, MaxPerZone int
	MultiZoneStores           int
	MinPrice, MaxPrice        int64
	AvgPrice                  float64 // plain mean: the engine's wholesale reference (reservation = k × this)
	CapWeightedPrice          float64
	ShelfMin, ShelfMax        int
}

func Describe(m core.MapDef) Profile {
	p := Profile{Zones: len(m.Zones), Stores: len(m.Stores), Suppliers: len(m.Suppliers), ShelfMin: math.MaxInt}
	served := map[string]int{}
	reach := map[string]int{}
	for _, z := range m.Zones {
		for _, s := range z.Stores {
			reach[s] += z.Population
		}
		p.Population += z.Population
		if z.Population == 0 {
			p.EmptyZones++
		}
		if len(z.Stores) == 1 && z.Population > 0 {
			p.MonopolyZones++
		}
		p.MaxPerZone = max(p.MaxPerZone, len(z.Stores))
		for _, s := range z.Stores {
			served[s]++
		}
	}
	for _, s := range m.Stores {
		if reach[s.Name] == 0 {
			p.DeadStores++ // no customers ever (zones with population 0 only, or no zone)
		}
		if served[s.Name] > 1 {
			p.MultiZoneStores++
		}
		p.ShelfMin, p.ShelfMax = min(p.ShelfMin, s.ShelfCapacity), max(p.ShelfMax, s.ShelfCapacity)
	}
	sum, wsum := 0.0, 0.0
	for i, s := range m.Suppliers {
		p.Capacity += s.CapacityPerTick
		sum += float64(s.PricePerUnit)
		wsum += float64(s.PricePerUnit) * float64(s.CapacityPerTick)
		if i == 0 || s.PricePerUnit < p.MinPrice {
			p.MinPrice = s.PricePerUnit
		}
		p.MaxPrice = max(p.MaxPrice, s.PricePerUnit)
	}
	if p.Suppliers > 0 {
		p.AvgPrice = sum / float64(p.Suppliers)
	}
	if p.Capacity > 0 {
		p.CapWeightedPrice = wsum / float64(p.Capacity)
	}
	p.DemandAtZero = float64(p.Population) * core.DefDemandPerCustomer
	if p.DemandAtZero > 0 {
		p.CapacityRatio = float64(p.Capacity) / p.DemandAtZero
	}
	return p
}

// bridgePump: rich core zones, small feeder zones, each feeder linked to a core zone by a two-zone bridge store.
func bridgePump(v int64) core.MapDef {
	rng := rand.New(rand.NewSource(suiteSeed("bridge-pump", v)))
	names := newNamer(rng)
	m := core.MapDef{Name: "bridge-pump"}
	newStore := func(shelf int) string {
		n := names.store()
		m.Stores = append(m.Stores, core.MapStore{Name: n, ShelfCapacity: shelf})
		return n
	}
	pop := 0
	var cores []int
	for c := 0; c < 4; c++ {
		p := 1100 + rng.Intn(300)
		z := core.MapZone{Name: names.zone(), Population: p}
		for j := 0; j < 4; j++ {
			z.Stores = append(z.Stores, newStore(int(float64(p)*(0.9+0.2*rng.Float64()))/10*10))
		}
		m.Zones = append(m.Zones, z)
		cores = append(cores, len(m.Zones)-1)
		pop += p
	}
	for f := 0; f < 8; f++ {
		p := 200 + rng.Intn(80)
		c := cores[f%4]
		bridge := newStore(int(float64(m.Zones[c].Population)*(0.9+0.2*rng.Float64())) / 10 * 10)
		m.Zones[c].Stores = append(m.Zones[c].Stores, bridge)
		local := newStore(max(100, p/10*10))
		m.Zones = append(m.Zones, core.MapZone{Name: names.zone(), Population: p, Stores: []string{bridge, local}})
		pop += p
	}
	rng.Shuffle(len(m.Stores), func(i, j int) { m.Stores[i], m.Stores[j] = m.Stores[j], m.Stores[i] })
	rng.Shuffle(len(m.Zones), func(i, j int) { m.Zones[i], m.Zones[j] = m.Zones[j], m.Zones[i] })
	addDrills(&m, rng, names, nil, 1.13*float64(pop)*1.66)
	return m
}

// mixedDensity: zones with 2 to 12 stores, populations drawn independently of the store count.
func mixedDensity(v int64) core.MapDef {
	rng := rand.New(rand.NewSource(suiteSeed("mixed-density", v)))
	names := newNamer(rng)
	m := core.MapDef{Name: "mixed-density"}
	sizes := []int{2, 2, 2, 3, 3, 6, 6, 8, 8, 12}
	rng.Shuffle(len(sizes), func(i, j int) { sizes[i], sizes[j] = sizes[j], sizes[i] })
	pop := 0
	var all []string
	for _, n := range sizes {
		p := 300 + rng.Intn(1100)
		z := core.MapZone{Name: names.zone(), Population: p}
		for j := 0; j < n; j++ {
			name := names.store()
			m.Stores = append(m.Stores, core.MapStore{Name: name, ShelfCapacity: max(100, int(float64(p)*(0.9+0.2*rng.Float64()))/10*10)})
			z.Stores = append(z.Stores, name)
			all = append(all, name)
		}
		m.Zones = append(m.Zones, z)
		pop += p
	}
	// a few stores also serve a second zone
	for k := 0; k < 8; k++ {
		st := all[rng.Intn(len(all))]
		z := &m.Zones[rng.Intn(len(m.Zones))]
		dup := false
		for _, x := range z.Stores {
			dup = dup || x == st
		}
		if !dup {
			z.Stores = append(z.Stores, st)
		}
	}
	rng.Shuffle(len(m.Stores), func(i, j int) { m.Stores[i], m.Stores[j] = m.Stores[j], m.Stores[i] })
	addDrills(&m, rng, names, nil, 1.13*float64(pop)*1.66)
	return m
}
