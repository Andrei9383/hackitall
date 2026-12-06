package mapgen

import (
	"math"
	"math/rand"

	"hackitall/bot/internal/core"
	"hackitall/bot/maps"
)

// Card #128: the organizers' trial server (2026-12-05) and a recipe of its shape.
//
// These entries are selectable by name or tag (league --suite trial) but are NOT part of Suite() / "all": the
// catalogue, bot/maps/suite and every result that rotates through "all" stay as they were.
//
//   - trial         t40a + t40c: the two 40-store, 20-house maps the trial games were played on (500 ticks, max 2)
//   - trial-default the trial's Default game (= bot/maps/default.json; played with max 1 store, 300 ticks)
//   - trial-edge    m2 + m3: two other 40-store maps on the trial server that no exported game used (3 drills at
//     1/5/7 with 8 zones of 6 stores; 70 zones, 69 of them 20-people monopolies/duopolies)
//   - triallike     a generator recipe matching t40a/t40c (new random instance per variant)
//   - trial24       t24: 'T Twenty-Four', the map of a rival-hosted test game (card #134, 12 houses, 500 ticks x 2 s,
//     max 2): the same generator at 24 stores (2 per house, ~330 people per house)
//   - trial26       t26: 'T Twenty-Six', the map of the second rival-hosted test game (card #136, 13 houses, 500 ticks
//     x 2 s, max 2): the same generator at 26 stores (2 per house, ~384 people per house)
//   - trial-scrim   t24 + t26
//   - s40           s40: 'Sunday40', the map of two 20-house practice games on a rival's server (card #152, games 7
//     and 12, 500 ticks x 2 s, 10 s rounds, max 2): 14 zones, 40 stores, 14 of them in 2 zones
//   - pb13          pb13: 'practice-base-20261218', practice game 13 on the same server (card #152): 12 zones, 40
//     stores, three 2-zone stores of ~350 customers (median store ~120)
//   - pb20 / pb17   practice games 20 / 17 on the same server (card #160): the final field's latest bots
//
// The fixed trial maps are the same for every variant: the league's variety comes from seats and seeds.
func trialEntries() []SuiteMap {
	fixed := func(file string) func(int64) core.MapDef {
		t, ok := maps.TrialByFile(file)
		if !ok {
			panic("mapgen: no trial map " + file)
		}
		return func(int64) core.MapDef { return t.Map }
	}
	return []SuiteMap{
		{Name: "trial-t40a", Tags: []string{"trial", "trial-all"},
			Desc:     "organizers' trial map 'T Forty A': 40 stores, 12 zones (350–760), 78/22 % 1/2-zone, 7 drills 18–24, cap/d 1.25",
			Stresses: "the real thing: the shape of Sunday's maps", Build: fixed("t40a")},
		{Name: "trial-t40c", Tags: []string{"trial", "trial-all"},
			Desc:     "organizers' trial map 'T Forty Std C': 40 stores, 12 zones (360–700), 82/18 % 1/2-zone, 7 drills 19–26, cap/d 1.25",
			Stresses: "the real thing: a second draw of the same generator", Build: fixed("t40c")},
		{Name: "trial-default", Tags: []string{"trial-default", "trial-all"},
			Desc:     "the trial's Default game map (identical to bot/maps/default.json)",
			Stresses: "trial game 1 (max 1 store, 300 ticks)", Build: fixed("default-trial")},
		{Name: "trial-m2", Tags: []string{"trial-edge", "trial-all"},
			Desc:     "40-store map found on the trial server, never played: 8 zones × 6 stores (60–1010 people), 3 drills at 1/5/7, cap/d 0.75, shelves 30–3220",
			Stresses: "tiny wholesale prices (reservation ≈ 13), contested supply, huge shelf spread", Build: fixed("m2")},
		{Name: "trial-m3", Tags: []string{"trial-edge", "trial-all"},
			Desc:     "40-store map found on the trial server, never played: 70 zones, 69 of 20 people, one of 1,040 with a single store, stores in 1–4 zones, shelves 20–790",
			Stresses: "one super-store worth more than the rest of the map; DNQ risk in an auction of crumbs", Build: fixed("m3")},
		{Name: "trial-t24", Tags: []string{"trial24", "trial-scrim"},
			Desc:     "rival-hosted test map 'T Twenty-Four' (card #134): 24 stores, 8 zones (340–610), 75/25 % 1/2-zone, 7 drills 18–26, cap/d 1.25",
			Stresses: "the organizers' generator at 12 houses: six 2-zone stores decide the ranking", Build: fixed("t24")},
		{Name: "trial-t26", Tags: []string{"trial26", "trial-scrim"},
			Desc:     "rival-hosted test map 'T Twenty-Six' (card #136): 26 stores, 8 zones (470–740), 69/31 % 1/2-zone, 7 drills 20–25 (two at 20), cap/d 1.25",
			Stresses: "13 houses x 2 slots = 26 stores: no late bargains for 2-zone stores, efficiency decides", Build: fixed("t26")},
		{Name: "trial-s40", Tags: []string{"s40", "trial-all"},
			Desc:     "practice-server map 'Sunday40' (card #152): 40 stores, 14 zones (371–664), 65/35 % 1/2-zone, 7 drills 18–24, cap/d 1.25",
			Stresses: "the most Sunday-like map seen: 20 houses x 2 slots = 40 stores, so the tail of the sale is cheap", Build: fixed("s40")},
		{Name: "trial-pb13", Tags: []string{"pb13", "trial-all"},
			Desc:     "practice-server map 'practice-base-20261218' (card #152, game 13): 40 stores, 12 zones, three 2-zone stores of ~350 customers, 7 drills 18–24, cap/d 1.25",
			Stresses: "a few dominant stores: who gets one of the three ~350-customer stores decides the podium", Build: fixed("pb13")},
		{Name: "trial-pb20", Tags: []string{"pb20", "trial-all"},
			Desc:     "practice-server map 'practice-base-20261224' (card #160, game 20): 40 stores, 13 zones (353-640), 11 of them in 2 zones, 7 cheap drills 18-21, cap/d 1.25",
			Stresses: "the final field's last practice: cheap drills (18-21) and a low price level (~29 mid-game)", Build: fixed("pb20")},
		{Name: "trial-pb17", Tags: []string{"pb17", "trial-all"},
			Desc:     "practice-server map 'practice-base-20261222' (card #160, game 17): 40 stores, 12 zones (405-731), 7 drills 18-24, cap/d 1.25",
			Stresses: "a practice of the final field with 3 dead houses: 10 stores unsold", Build: fixed("pb17")},
		{Name: "trial-like", Tags: []string{"triallike"},
			Desc:     "generator recipe of the trial maps: 40 stores, ~12 zones of ~4, 80/20 % 1/2-zone, ~6,300 people (±8 % per variant, zones ±40 %), shelf = largest zone's population, 7 drills @ 22 ± 20 % with capacity independent of price (±20 %), cap/d 1.25",
			Stresses: "many instances of Sunday's most likely shape", Build: trialLike},
	}
}

// trialLike follows what t40a/t40c show (arena/trial/compare.py): the organizers' generator with 40 stores, where
// unlike Default (and our org/finals40 recipes) a drill's capacity does not follow its price, and a shelf is
// exactly the population of the store's largest zone.
func trialLike(v int64) core.MapDef {
	rng := rand.New(rand.NewSource(suiteSeed("trial-like", v)))
	pop := int(math.Round(6300*(1+0.08*(2*rng.Float64()-1))/10) * 10)
	return BuildSpec("trial-like", Spec{Stores: 40, TargetPerZone: 4, ZonesPerStore: []float64{0.8, 0.2},
		Population: pop, PopVariation: 0.40, ShelfMode: "zonepop-exact", ShelfMin: 20, ShelfMax: 1 << 30,
		Drills:       []DrillGroup{{Count: 7, Price: 22, PriceVar: 0.2, CapShare: 1, CapMode: "jitter"}},
		CapacityMult: 1.25 * core.DefDemandPerCustomer / 1.66}, rng.Int63())
}
