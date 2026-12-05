package scoutlog

import "encoding/json"

// Typed views of the server's payloads (spicerush/game-server/.../dto, api/GameController.java), written for
// this package only. Unknown fields are ignored; nullable ones are pointers.

// Standing is one house in a tick event's leaderboard and in GET /leaderboard.
type Standing struct {
	TeamName       string `json:"teamName"`
	Score          int64  `json:"score"`
	Balance        int64  `json:"balance"`
	TotalRevenue   int64  `json:"totalRevenue"`
	Classification string `json:"classificationStatus"`
	DsqReason      string `json:"dsqReason"`
}

// Tick is the "tick" event.
type Tick struct {
	Tick        int64      `json:"tick"`
	Phase       string     `json:"phase"`
	Leaderboard []Standing `json:"leaderboard"`
}

// Auction is the "auction" event: one round's state, sent when it changes (sampled on the server's auction
// poll, so two bids inside one poll show only the second) and once when it closes.
type Auction struct {
	RoundID       int64    `json:"roundId"`
	StoreName     string   `json:"storeName"`
	ShelfCapacity int      `json:"shelfCapacity"`
	HighBid       int64    `json:"currentHighBid"`
	Leader        string   `json:"currentLeader"`
	EndsAtMs      int64    `json:"endsAtEpochMs"`
	Restricted    bool     `json:"restricted"`
	Status        string   `json:"status"`
	ZoneNames     []string `json:"zoneNames"`
	WinOutcome    string   `json:"winOutcome"`
}

// ZoneStats is the "zone-stats" event (every tick of PLAYING).
type ZoneStats struct {
	Zones []struct {
		ZoneID     int64  `json:"zoneId"`
		ZoneName   string `json:"zoneName"`
		Population int    `json:"population"`
		Stores     []struct {
			StoreID   int64   `json:"storeId"`
			StoreName string  `json:"storeName"`
			Rating    float64 `json:"rating"`
			OwnerTeam string  `json:"ownerTeam"`
		} `json:"stores"`
	} `json:"zones"`
}

// Item is one product line of a store's inventory.
type Item struct {
	ProductCategory string `json:"productCategory"`
	QualityTier     string `json:"qualityTier"`
	Quantity        int    `json:"quantity"`
}

// Market is the "market" event: our own stores.
type Market struct {
	Stores []struct {
		StoreID        int64   `json:"storeId"`
		StoreName      string  `json:"storeName"`
		Rating         float64 `json:"rating"`
		ShelfCapacity  int     `json:"shelfCapacity"`
		UsedShelfSpace int     `json:"usedShelfSpace"`
		Inventory      []Item  `json:"inventory"`
	} `json:"stores"`
}

// Contract is one of our live contracts in the "contracts" event.
type Contract struct {
	ContractID      int64  `json:"contractId"`
	SupplierID      int64  `json:"supplierId"`
	StoreID         int64  `json:"storeId"`
	QuantityPerTick int    `json:"quantityPerTick"`
	OfferedPrice    int64  `json:"offeredPrice"`
	DurationTicks   int    `json:"durationTicks"`
	StartTick       *int64 `json:"startTick"`
	EndTick         int64  `json:"endTick"`
	Status          string `json:"status"`
}

// Contracts is the "contracts" event: our live contracts and the ids that ended.
type Contracts struct {
	Contracts []Contract `json:"contracts"`
	Expired   []int64    `json:"expired"`
	Cancelled []int64    `json:"cancelled"`
}

// Price is one product price of a store.
type Price struct {
	ProductCategory string `json:"productCategory"`
	QualityTier     string `json:"qualityTier"`
	Price           int64  `json:"price"`
}

// State is GET /game/state.
type State struct {
	Phase           string `json:"phase"`
	GameName        string `json:"gameName"`
	Tick            int64  `json:"tick"`
	AuctionSettings *struct {
		StartingBalance      int64 `json:"startingBalance"`
		RoundDurationSeconds int   `json:"roundDurationSeconds"`
		PollIntervalMs       int64 `json:"pollIntervalMs"`
		BidCooldownMs        int64 `json:"bidCooldownMs"`
		MaxStoresPerTeam     int   `json:"maxStoresPerTeam"`
		MinBid               int64 `json:"minBid"`
		MaxBid               int64 `json:"maxBid"`
	} `json:"auctionSettings"`
	TeamDisplayNames map[string]string `json:"teamDisplayNames"`
	LobbyTeams       []struct {
		Name        string `json:"name"`
		DisplayName string `json:"displayName"`
		Connected   bool   `json:"connected"`
	} `json:"lobbyTeams"`
	StoreRevenueVisible         *bool `json:"storeRevenueVisible"`
	StoreRevenueSummaryVisible  *bool `json:"storeRevenueSummaryVisible"`
	SupplierAssociationsVisible *bool `json:"supplierAssociationsVisible"`
	Stores                      []struct {
		ID         int64            `json:"id"`
		Name       string           `json:"name"`
		Rating     float64          `json:"rating"`
		Owner      string           `json:"owner"`
		Pricing    *[]Price         `json:"pricing"`    // null = not visible to this viewer
		Financials *json.RawMessage `json:"financials"` // null unless revenue visibility
	} `json:"stores"`
	Zones []struct {
		ID         int64   `json:"id"`
		Name       string  `json:"name"`
		Population int     `json:"population"`
		StoreIDs   []int64 `json:"storeIds"`
	} `json:"zones"`
}

// Supplier is one entry of GET /suppliers.
type Supplier struct {
	ID              int64     `json:"id"`
	Name            string    `json:"name"`
	ProductCategory string    `json:"productCategory"`
	QualityTier     string    `json:"qualityTier"`
	PricePerUnit    int64     `json:"pricePerUnit"`
	CapacityPerTick int       `json:"capacityPerTick"`
	UsedCapacity    int       `json:"usedCapacity"`
	ActiveTeams     *[]string `json:"activeTeams"`    // null unless supplier-association visibility
	QueuedQuantity  *int64    `json:"queuedQuantity"` // absent unless exposeQueuedDemand
}

// StoreDetail is GET /stores/{id}.
type StoreDetail struct {
	ID            int64            `json:"id"`
	Name          string           `json:"name"`
	Rating        float64          `json:"rating"`
	ShelfCapacity int              `json:"shelfCapacity"`
	Owner         string           `json:"owner"`
	Inventory     *[]Item          `json:"inventory"`
	Pricing       *[]Price         `json:"pricing"`
	Financials    *json.RawMessage `json:"financials"`
}

// Link is one entry of GET /admin/supplier-links (spectator/admin, or players when visible).
type Link struct {
	SupplierID int64  `json:"supplierId"`
	StoreID    int64  `json:"storeId"`
	TeamName   string `json:"teamName"`
	Status     string `json:"status"`
}

// TeamMe is GET /teams/me.
type TeamMe struct {
	TeamName    string `json:"teamName"`
	DisplayName string `json:"displayName"`
	Balance     int64  `json:"balance"`
}
