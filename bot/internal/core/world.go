package core

// What the organizers choose for a game: the map and the settings. Used by the simulator, the map
// generator, the league and the arena glue. A strategy never sees these directly: it sees Obs.

// MapDef is a map as the server's upload format describes it (map.yaml, stores.yaml, zones.yaml,
// suppliers.yaml), in one JSON object with the same field names.
type MapDef struct {
	Name      string        `json:"name"`
	Stores    []MapStore    `json:"stores"`
	Zones     []MapZone     `json:"zones"`
	Suppliers []MapSupplier `json:"suppliers"`
}

type MapStore struct {
	Name          string `json:"name"`
	ShelfCapacity int    `json:"shelfCapacity"`
}

type MapZone struct {
	Name       string   `json:"name"`
	Population int      `json:"population"`
	Stores     []string `json:"stores"` // store names; a store may be in several zones
}

type MapSupplier struct {
	Name            string `json:"name"`
	PricePerUnit    int64  `json:"pricePerUnit"`
	CapacityPerTick int    `json:"capacityPerTick"`
}

// GameConfig holds every per-game setting of the engine (the fields of POST /admin/game/init, same names).
type GameConfig struct {
	PlayingTicks                int     `json:"playingTicks"`
	TickIntervalMs              int64   `json:"tickIntervalMs"`
	AuctionRoundDurationSeconds int     `json:"auctionRoundDurationSeconds"`
	AuctionStrategy             string  `json:"auctionStrategy"` // SEQUENTIAL or ZONE_PARALLEL
	AuctionPollIntervalMs       int64   `json:"auctionPollIntervalMs"`
	AuctionBidCooldownMs        int64   `json:"auctionBidCooldownMs"`
	AuctionMaxStoresPerTeam     int     `json:"auctionMaxStoresPerTeam"`
	AuctionMinBid               int64   `json:"auctionMinBid"`
	AuctionMaxBid               int64   `json:"auctionMaxBid"`
	StartingBalance             int64   `json:"startingBalance"`
	ContractCancelPenaltyPct    int     `json:"contractCancelPenaltyPercent"`
	MaxContractDurationFraction float64 `json:"maxContractDurationFraction"`
	InitialRating               float64 `json:"initialRating"`
	MinRating                   float64 `json:"minRating"`
	MaxRating                   float64 `json:"maxRating"`
	DemandPerCustomer           float64 `json:"demandPerCustomer"`
	FulfillmentTarget           float64 `json:"fulfillmentTarget"`
	FulfillmentRewardScale      float64 `json:"fulfillmentRewardScale"`
	StockoutPenaltyScale        float64 `json:"stockoutPenaltyScale"`
	RatingDeltaScale            float64 `json:"ratingDeltaScale"`
	DemandElasticityK           float64 `json:"demandElasticityK"`
	PublicStoreVisibility       bool    `json:"publicStoreVisibility"`
	ExposeQueuedDemand          bool    `json:"exposeQueuedDemand"`
}

// DefaultGameConfig is the server's defaults with the local practice game length (50 ticks of 2 s).
func DefaultGameConfig() GameConfig {
	return GameConfig{
		PlayingTicks:                50,
		TickIntervalMs:              2000,
		AuctionRoundDurationSeconds: 10,
		AuctionStrategy:             "SEQUENTIAL",
		AuctionPollIntervalMs:       250,
		AuctionBidCooldownMs:        500,
		AuctionMaxStoresPerTeam:     2,
		AuctionMinBid:               1,
		AuctionMaxBid:               1_000_000,
		StartingBalance:             100_000,
		ContractCancelPenaltyPct:    DefCancelPenaltyPct,
		MaxContractDurationFraction: DefMaxDurFraction,
		InitialRating:               DefInitialRating,
		MinRating:                   DefMinRating,
		MaxRating:                   DefMaxRating,
		DemandPerCustomer:           DefDemandPerCustomer,
		FulfillmentTarget:           DefFulfillmentTarget,
		FulfillmentRewardScale:      DefFulfillReward,
		StockoutPenaltyScale:        DefStockoutPenalty,
		RatingDeltaScale:            DefRatingDeltaScale,
		DemandElasticityK:           DefElasticityK,
	}
}

// MaxContractDuration is the server's cap: max(1, min(playingTicks, floor(playingTicks * fraction))).
func (g GameConfig) MaxContractDuration() int {
	d := int(float64(g.PlayingTicks) * g.MaxContractDurationFraction)
	if d > g.PlayingTicks {
		d = g.PlayingTicks
	}
	if d < 1 {
		d = 1
	}
	return d
}
