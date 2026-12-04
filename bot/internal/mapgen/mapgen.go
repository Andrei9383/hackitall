// Package mapgen makes maps and game settings like the ones the organizers can produce.
//
// The organizers' generator is not in the repo, only its settings for the Default map
// (spicerush/game-server/src/main/resources/config/generation.json): 8 players, 3 stores and 335 population
// per player (±37 %), about 4 stores per zone, 79 % of stores in one zone and 21 % in two, no zone with a
// single store, 7 suppliers priced 22 ± 20 %, total capacity = 1.13 × population × 1.66.
// Generate follows those settings; Scenario randomizes around them so we never tune for one map.
package mapgen

import (
	"fmt"
	"math"
	"math/rand"
	"sort"

	"hackitall/bot/internal/core"
	"hackitall/bot/maps"
)

// Params of the generator (the organizers' names where they exist).
type Params struct {
	Players             int     `json:"players"`
	StoresPerPlayer     float64 `json:"storesPerPlayer"`
	PopulationPerPlayer int     `json:"populationPerPlayer"`
	PopulationVariation float64 `json:"populationVariation"` // ± fraction per zone
	TargetStoresPerZone float64 `json:"targetStoresPerZone"`
	TwoZoneShare        float64 `json:"twoZoneShare"` // share of stores that serve two zones
	SupplierCount       int     `json:"supplierCount"`
	BasePrice           int64   `json:"basePrice"`
	PriceVariation      float64 `json:"priceVariation"`     // ± fraction
	CapacityMultiplier  float64 `json:"capacityMultiplier"` // × population × DemandPerCustomer
	DemandPerCustomer   float64 `json:"demandPerCustomer"`  // the generator's own (1.66), only for capacity
	ShelfTicks          float64 `json:"shelfTicks"`         // shelf ≈ this many ticks of the store's full demand
}

// Organizers returns the settings the Default map was generated with, for a number of players.
func Organizers(players int) Params {
	return Params{Players: players, StoresPerPlayer: 3, PopulationPerPlayer: 335, PopulationVariation: 0.37,
		TargetStoresPerZone: 4, TwoZoneShare: 0.21, SupplierCount: 7, BasePrice: 22, PriceVariation: 0.2,
		CapacityMultiplier: 1.13, DemandPerCustomer: 1.66, ShelfTicks: 2}
}

// Generate makes a map. Invariants: every store serves at least one zone, every zone has at least two stores,
// a two-zone store serves two different zones, names are unique.
func Generate(p Params, seed int64) core.MapDef {
	rng := rand.New(rand.NewSource(seed))
	if p.Players < 2 {
		p.Players = 2
	}
	nStores := int(math.Round(float64(p.Players) * p.StoresPerPlayer))
	if nStores < 4 {
		nStores = 4
	}
	twoZone := int(math.Round(float64(nStores) * p.TwoZoneShare))
	memberships := nStores + twoZone
	nZones := int(math.Round(float64(memberships) / math.Max(2, p.TargetStoresPerZone)))
	if nZones < 2 {
		nZones = 2
	}
	if nZones > memberships/2 {
		nZones = memberships / 2
	}
	if twoZone > 0 && nZones < 2 {
		twoZone = 0
	}

	// Populations: total = players × populationPerPlayer, each zone within ± variation of the mean.
	total := p.Players * p.PopulationPerPlayer
	weights := make([]float64, nZones)
	sum := 0.0
	for i := range weights {
		weights[i] = 1 + p.PopulationVariation*(2*rng.Float64()-1)
		sum += weights[i]
	}
	pops := make([]int, nZones)
	left := total
	for i := range pops {
		pops[i] = int(math.Round(float64(total)*weights[i]/sum/10) * 10)
		if pops[i] < 50 {
			pops[i] = 50
		}
		left -= pops[i]
	}
	pops[rng.Intn(nZones)] += left
	for i := range pops {
		if pops[i] < 50 {
			pops[i] = 50
		}
	}

	// Store → zones: deal memberships so every zone gets at least two stores and sizes stay close.
	zoneStores := make([][]int, nZones)
	order := rng.Perm(nStores)
	isTwo := map[int]bool{}
	for _, s := range order[:twoZone] {
		isTwo[s] = true
	}
	smallest := func(exclude int) int {
		best := -1
		for z := range zoneStores {
			if z == exclude {
				continue
			}
			if best < 0 || len(zoneStores[z]) < len(zoneStores[best]) ||
				(len(zoneStores[z]) == len(zoneStores[best]) && rng.Intn(2) == 0) {
				best = z
			}
		}
		return best
	}
	storeZones := make([][]int, nStores)
	for _, s := range order {
		z := smallest(-1)
		zoneStores[z] = append(zoneStores[z], s)
		storeZones[s] = append(storeZones[s], z)
		if isTwo[s] {
			z2 := smallest(z)
			zoneStores[z2] = append(zoneStores[z2], s)
			storeZones[s] = append(storeZones[s], z2)
		}
	}

	m := core.MapDef{Name: fmt.Sprintf("gen-%d", seed)}
	names := newNamer(rng)
	storeNames := make([]string, nStores)
	for s := range storeNames {
		storeNames[s] = names.store()
	}
	for z := range zoneStores {
		zn := core.MapZone{Name: names.zone(), Population: pops[z]}
		sort.Ints(zoneStores[z])
		for _, s := range zoneStores[z] {
			zn.Stores = append(zn.Stores, storeNames[s])
		}
		m.Zones = append(m.Zones, zn)
	}
	for s := range storeNames {
		demand := 0.0
		for _, z := range storeZones[s] {
			demand += float64(pops[z]) / float64(len(zoneStores[z])) * 1.5
		}
		shelf := int(math.Round(demand*p.ShelfTicks*(0.8+0.5*rng.Float64())/10) * 10)
		if shelf < 200 {
			shelf = 200
		}
		if shelf > 600 {
			shelf = 600
		}
		m.Stores = append(m.Stores, core.MapStore{Name: storeNames[s], ShelfCapacity: shelf})
	}

	// Suppliers: prices around the base, capacity in proportion to price (cheap drills are smaller, as on Default).
	capTotal := float64(total) * p.CapacityMultiplier * p.DemandPerCustomer
	prices := make([]int64, p.SupplierCount)
	psum := 0.0
	for i := range prices {
		f := 1 + p.PriceVariation*(2*rng.Float64()-1)
		prices[i] = int64(math.Round(float64(p.BasePrice) * f))
		if prices[i] < 1 {
			prices[i] = 1
		}
		psum += float64(prices[i])
	}
	capLeft := int(math.Round(capTotal))
	for i, pr := range prices {
		c := int(math.Round(capTotal * float64(pr) / psum))
		if i == len(prices)-1 {
			c = capLeft
		}
		if c < 1 {
			c = 1
		}
		capLeft -= c
		m.Suppliers = append(m.Suppliers, core.MapSupplier{Name: names.supplier(), PricePerUnit: pr, CapacityPerTick: c})
	}
	return m
}

// Family of a scenario: what it stresses.
const (
	FamilyOrganizers = "organizers" // the organizers' settings, defaults everywhere
	FamilyShifted    = "shifted"    // demand / rating / contract settings changed from the defaults
	FamilyScarce     = "scarce"     // drills short of demand
)

// Scenario makes a map and game settings from a seed: the organizers' generator for 12–24 houses, every
// setting the organizers can choose varied within plausible bounds. Families rotate with the seed.
func Scenario(seed int64) (core.MapDef, core.GameConfig) {
	m, cfg, _ := ScenarioFamily(seed)
	return m, cfg
}

// ScenarioFamily is Scenario plus the family name.
func ScenarioFamily(seed int64) (core.MapDef, core.GameConfig, string) {
	rng := rand.New(rand.NewSource(seed*7919 + 17))
	family := []string{FamilyOrganizers, FamilyOrganizers, FamilyShifted, FamilyScarce}[int(uint64(seed)%4)]
	p := Organizers(12 + rng.Intn(13))
	p.StoresPerPlayer = 2 + 2*rng.Float64()
	p.TwoZoneShare = 0.1 + 0.25*rng.Float64()
	p.TargetStoresPerZone = 3 + 2*rng.Float64()
	p.PriceVariation = 0.1 + 0.2*rng.Float64()
	p.SupplierCount = 5 + rng.Intn(5)
	switch family {
	case FamilyScarce:
		p.CapacityMultiplier = 0.35 + 0.4*rng.Float64() // 0.6–1.4× of the full demand at price 0
	default:
		p.CapacityMultiplier = 0.8 + 0.6*rng.Float64()
	}
	m := Generate(p, rng.Int63())
	m.Name = fmt.Sprintf("scenario-%d-%s", seed, family)

	cfg := core.DefaultGameConfig()
	cfg.PlayingTicks = []int{50, 50, 100, 200, 400, 900, 1800}[rng.Intn(7)]
	cfg.AuctionMaxStoresPerTeam = []int{1, 2, 2, 2, 3}[rng.Intn(5)]
	cfg.AuctionRoundDurationSeconds = 5 + rng.Intn(11)
	if rng.Intn(3) == 0 {
		cfg.AuctionStrategy = "ZONE_PARALLEL"
	}
	cfg.StartingBalance = []int64{50_000, 100_000, 100_000, 200_000}[rng.Intn(4)]
	if family == FamilyShifted {
		cfg.DemandPerCustomer = 0.8 + 1.4*rng.Float64()
		cfg.DemandElasticityK = 2 + 2*rng.Float64()
		cfg.FulfillmentRewardScale = 0.01 + 0.03*rng.Float64()
		cfg.StockoutPenaltyScale = 0.02 + 0.08*rng.Float64()
		cfg.RatingDeltaScale = 0.02 + 0.08*rng.Float64()
		cfg.ContractCancelPenaltyPct = []int{10, 20, 30, 50}[rng.Intn(4)]
		cfg.MaxContractDurationFraction = []float64{0.05, 0.1, 0.1, 0.2}[rng.Intn(4)]
		cfg.InitialRating = 2.5 + rng.Float64()
	}
	return m, cfg, family
}

func init() {
	maps.Scenario = Scenario
	maps.Suite = func(sel string) ([]maps.SuiteEntry, error) {
		es, err := SelectSuite(sel)
		var out []maps.SuiteEntry
		for _, e := range es {
			out = append(out, maps.SuiteEntry{Name: e.Name, Tags: e.Tags, Build: e.Build})
		}
		return out, err
	}
}

// Houses a scenario is meant for: about as many as its stores divided by stores per player.
func Houses(m core.MapDef, seed int64) int {
	rng := rand.New(rand.NewSource(seed))
	n := int(math.Round(float64(len(m.Stores)) / (2 + 2*rng.Float64())))
	if n < 4 {
		n = 4
	}
	return n
}

type namer struct {
	rng  *rand.Rand
	used map[string]bool
}

func newNamer(rng *rand.Rand) *namer { return &namer{rng: rng, used: map[string]bool{}} }

var (
	nameA = []string{"Amber", "Basalt", "Cinder", "Dune", "Ember", "Flint", "Gazelle", "Hoopoe", "Juniper", "Kestrel",
		"Lantern", "Mirage", "Ochre", "Saffron", "Salt", "Sunwake", "Thorn", "Umber", "Viper", "Wadi"}
	nameStore = []string{"Trading Post", "Market", "Depot", "Salt Shop", "Waystation", "Outfitter", "Exchange", "Bazaar"}
	nameZone  = []string{"Basin", "Ridge", "Hollow", "Reach", "Pass", "Refuge", "Plateau", "Cistern"}
	nameSup   = []string{"Caravan", "Supply Cooperative", "Carriers", "Trade Combine", "Spice Company"}
)

func (n *namer) pick(b []string) string {
	for i := 0; ; i++ {
		s := nameA[n.rng.Intn(len(nameA))] + " " + b[n.rng.Intn(len(b))]
		if i > 50 {
			s = fmt.Sprintf("%s %d", s, i)
		}
		if !n.used[s] {
			n.used[s] = true
			return s
		}
	}
}

func (n *namer) store() string    { return n.pick(nameStore) }
func (n *namer) zone() string     { return n.pick(nameZone) }
func (n *namer) supplier() string { return n.pick(nameSup) }
