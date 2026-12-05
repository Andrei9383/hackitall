// Package client mirrors the game server's JSON API (REST + SSE). It knows nothing about strategies.
// Field names follow the server's Java records (spicerush/game-server/.../dto, api/GameController.java).
package client

import "encoding/json"

// --- SSE events (GET /stream) ---

type TickEvent struct {
	Tick        int64              `json:"tick"`
	Phase       string             `json:"phase"`
	Leaderboard []LeaderboardEntry `json:"leaderboard"`
}

// LeaderboardEntry is one house's public standing (tick event and GET /leaderboard).
type LeaderboardEntry struct {
	TeamName             string `json:"teamName"`
	Score                int64  `json:"score"`
	Balance              int64  `json:"balance"`
	TotalRevenue         int64  `json:"totalRevenue"`
	ClassificationStatus string `json:"classificationStatus"`
	DsqReason            string `json:"dsqReason"`
}

type AuctionEvent struct {
	RoundId        int64    `json:"roundId"`
	StoreName      string   `json:"storeName"`
	ShelfCapacity  int      `json:"shelfCapacity"`
	CurrentHighBid int64    `json:"currentHighBid"`
	CurrentLeader  string   `json:"currentLeader"`
	EndsAtEpochMs  int64    `json:"endsAtEpochMs"`
	Restricted     bool     `json:"restricted"`
	Status         string   `json:"status"` // OPEN or CLOSED
	ZoneNames      []string `json:"zoneNames"`
	WinOutcome     string   `json:"winOutcome"` // CLOSED only: HIGH_BIDDER, FALLBACK, NO_BIDS, NO_WINNER
}

type MarketEvent struct {
	Stores []StoreState `json:"stores"`
}

type StoreState struct {
	StoreId        int64           `json:"storeId"`
	StoreName      string          `json:"storeName"`
	Rating         float64         `json:"rating"`
	ShelfCapacity  int             `json:"shelfCapacity"`
	UsedShelfSpace int             `json:"usedShelfSpace"`
	Inventory      []InventoryItem `json:"inventory"`
}

type InventoryItem struct {
	ProductCategory string `json:"productCategory"`
	QualityTier     string `json:"qualityTier"`
	Quantity        int    `json:"quantity"`
}

type ContractsEvent struct {
	Contracts []ContractState `json:"contracts"`
	Expired   []int64         `json:"expired"`
	Cancelled []int64         `json:"cancelled"`
}

type ContractState struct {
	ContractId      int64  `json:"contractId"`
	SupplierId      int64  `json:"supplierId"`
	SupplierName    string `json:"supplierName"`
	StoreId         int64  `json:"storeId"`
	QuantityPerTick int    `json:"quantityPerTick"`
	OfferedPrice    int64  `json:"offeredPrice"`
	DurationTicks   int    `json:"durationTicks"`
	StartTick       *int64 `json:"startTick"` // null while QUEUED
	EndTick         int64  `json:"endTick"`
	Status          string `json:"status"`
}

type ZoneStatsEvent struct {
	Zones []ZoneStat `json:"zones"`
}

type ZoneStat struct {
	ZoneId     int64       `json:"zoneId"`
	ZoneName   string      `json:"zoneName"`
	Population int         `json:"population"`
	Stores     []StoreStat `json:"stores"`
}

type StoreStat struct {
	StoreId   int64   `json:"storeId"`
	StoreName string  `json:"storeName"`
	Rating    float64 `json:"rating"`
	OwnerTeam string  `json:"ownerTeam"`
}

// --- REST reads ---

type TeamInfo struct {
	TeamName    string `json:"teamName"`
	DisplayName string `json:"displayName"`
	Balance     int64  `json:"balance"`
}

type AuctionSettings struct {
	StartingBalance      int64 `json:"startingBalance"`
	RoundDurationSeconds int   `json:"roundDurationSeconds"`
	PollIntervalMs       int64 `json:"pollIntervalMs"`
	BidCooldownMs        int64 `json:"bidCooldownMs"`
	MaxStoresPerTeam     int   `json:"maxStoresPerTeam"`
	MinBid               int64 `json:"minBid"`
	MaxBid               int64 `json:"maxBid"`
}

type PriceEntry struct {
	ProductCategory string `json:"productCategory"`
	QualityTier     string `json:"qualityTier"`
	Price           int64  `json:"price"`
}

// GameState is GET /game/state.
type GameState struct {
	Phase           string           `json:"phase"`
	GameName        string           `json:"gameName"`
	MapId           *int64           `json:"mapId"`
	Tick            int64            `json:"tick"`
	AuctionSettings *AuctionSettings `json:"auctionSettings"`
	Stores          []StateStore     `json:"stores"`
	Zones           []StateZone      `json:"zones"`

	// Visibility flags of the game for this viewer (card #97 logs them at game start; nil = not sent).
	StoreRevenueVisible         *bool `json:"storeRevenueVisible"`
	StoreRevenueSummaryVisible  *bool `json:"storeRevenueSummaryVisible"`
	SupplierAssociationsVisible *bool `json:"supplierAssociationsVisible"`
}

type StateStore struct {
	Id      int64         `json:"id"`
	Name    string        `json:"name"`
	Rating  float64       `json:"rating"`
	Owner   string        `json:"owner"`
	Pricing *[]PriceEntry `json:"pricing"` // null = not visible to us
}

type StateZone struct {
	Id         int64   `json:"id"`
	Name       string  `json:"name"`
	Population int     `json:"population"`
	StoreIds   []int64 `json:"storeIds"` // organizer API change (#88): nil = older server without the field
}

// StoreDetail is GET /stores/{id}.
type StoreDetail struct {
	Id            int64            `json:"id"`
	Name          string           `json:"name"`
	Rating        float64          `json:"rating"`
	ShelfCapacity int              `json:"shelfCapacity"`
	Owner         string           `json:"owner"`
	Inventory     *[]InventoryItem `json:"inventory"`
	Pricing       *[]PriceEntry    `json:"pricing"`
}

type Supplier struct {
	Id              int64  `json:"id"`
	Name            string `json:"name"`
	ProductCategory string `json:"productCategory"`
	QualityTier     string `json:"qualityTier"`
	PricePerUnit    int64  `json:"pricePerUnit"`
	CapacityPerTick int    `json:"capacityPerTick"`
	UsedCapacity    int    `json:"usedCapacity"`
	QueuedQuantity  *int64 `json:"queuedQuantity"` // only when the game exposes queued demand
}

// GameMap is GET /game/map. Data is the renderer geometry, or null.
type GameMap struct {
	MapId *int64   `json:"mapId"`
	Data  *MapData `json:"data"`
}

type MapData struct {
	Stores []MapStore       `json:"stores"`
	Zones  []map[string]any `json:"zones"`
}

type MapStore struct {
	Name          string   `json:"name"`
	ShelfCapacity int      `json:"shelfCapacity"`
	Zones         []string `json:"zones"`
}

// --- REST writes ---

type BidRequest struct {
	RoundId int64 `json:"roundId"`
	Amount  int64 `json:"amount"`
}

type ContractRequest struct {
	SupplierId      int64 `json:"supplierId"`
	StoreId         int64 `json:"storeId"`
	QuantityPerTick int   `json:"quantityPerTick"`
	OfferedPrice    int64 `json:"offeredPrice"`
	DurationTicks   int   `json:"durationTicks"`
}

type PricingRequest struct {
	ProductCategory string `json:"productCategory"`
	QualityTier     string `json:"qualityTier"`
	Price           int64  `json:"price"`
}

// ErrorBody is what the server returns on a refusal: {code, error}, {error}, or {errors: {field: msg}}.
type ErrorBody struct {
	Code         string            `json:"code"`
	Error        string            `json:"error"`
	Errors       map[string]string `json:"errors"`
	RetryAfterMs int64             `json:"retryAfterMs"`
}

// RawEvent is one SSE event as received. Name "" with Data "connected" marks a (re)connect.
type RawEvent struct {
	Name    string
	Data    json.RawMessage
	LocalMs int64
}
