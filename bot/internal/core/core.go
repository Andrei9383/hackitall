// Package core is the contract between a strategy and whatever drives it.
//
// Two drivers call the same strategies:
//   - the live driver (internal/live): the organizers' server over SSE + REST;
//   - the fast simulator (internal/sim): an in-process copy of the engine's rules, thousands of games per second.
//
// A strategy is a deterministic function of what it has observed: no network, no wall clock, no goroutines,
// no global random source (use the seed given to its Factory). That is what lets the simulator reproduce a game
// and lets a bot that was tuned in the simulator run unchanged on Sunday.
//
// The rules behind every field are in team/strategy.md and team/contracts/bot-core.md.
// Changing this file is a team event (lab announce): the drivers, our strategy and the zoo all build on it.
package core

import (
	"encoding/json"
	"fmt"
	"sort"
	"sync"
)

// Phase of the game as the server reports it.
type Phase string

const (
	Lobby    Phase = "LOBBY"
	Auction  Phase = "AUCTION"
	Playing  Phase = "PLAYING"
	Finished Phase = "FINISHED"
)

// Settings of the running game. Zero means "not known (yet)": strategies must work with their own defaults then.
type Settings struct {
	// Readable from GET /game/state (auctionSettings).
	StartingBalance int64
	RoundSeconds    int
	BidCooldownMs   int64
	PollIntervalMs  int64 // the server's auction poll: rounds open and auction events leave on this grid
	MaxStores       int
	MinBid, MaxBid  int64

	// Not in the player API: a hint from the operator (--ticks) or what the driver learned during the game.
	PlayingTicks   int   // game length; from the hint, else estimated from MaxContractDur (10x by default)
	MaxContractDur int   // longest durationTicks the server accepts; from the hint, else from a refused probe at tick 0
	TickMs         int64 // measured between tick events
	Parallel       bool  // several auction rounds open at once (ZONE_PARALLEL)
}

// Zone is a tribe: a population shared by the owned stores that serve it, in proportion to their rating.
type Zone struct {
	ID         int64
	Name       string
	Population int
	Stores     []int64 // members known so far; complete once MembershipKnown
}

// Store is an outpost, ours or not. Zones is filled from the map data when the server has it, from each
// auction round (zone names of the store on sale) and completely from the first zone-stats event in PLAYING.
type Store struct {
	ID         int64
	Name       string
	Shelf      int // 0 until known (GET /stores/{id} or its auction round)
	Zones      []int64
	ZonesKnown bool
	Owner      string  // team name; "" = unowned
	Rating     float64 // public
	// Only when the game shows rivals' prices (publicStoreVisibility); otherwise -1.
	PublicPrice int64
}

// Supplier is a drill. Used counts ACTIVE contracts only. Queued is -1 unless the game exposes it.
type Supplier struct {
	ID       int64
	Name     string
	Price    int64 // listed price: the lowest offer it accepts
	Capacity int
	Used     int
	Queued   int
}

// Contract states.
const (
	Queued = "QUEUED"
	Active = "ACTIVE"
)

// Contract is one of our live (QUEUED or ACTIVE) supply contracts.
// Deliveries: StartTick+1 .. EndTick. EndTick = submit tick + Duration, whatever the time spent queued.
type Contract struct {
	ID         int64
	SupplierID int64
	StoreID    int64
	Qty        int
	Price      int64 // offered price per unit per tick
	Duration   int
	StartTick  int64 // -1 while QUEUED
	EndTick    int64
	Status     string
	Tag        string // the Tag of the Sign action that created it ("" if unknown, e.g. after a restart)
}

// MyStore is the private state of a store we own, after the last completed tick.
type MyStore struct {
	ID     int64
	Stock  int
	Shelf  int
	Rating float64
	Price  int64 // the price the server currently holds for it; -1 = never set (sells for free!)
}

// Team is the public standing of a house (tick leaderboard; GET /leaderboard during the auction).
type Team struct {
	Name    string
	Score   int64
	Balance int64 // rivals' cash is public: it bounds what they can still bid
	Revenue int64 // cumulative; its per-tick change is a rival's sales that tick
	Stores  int   // owned stores
	Class   string
}

// Round is one auction round (one store).
type Round struct {
	ID        int64
	StoreID   int64
	HighBid   int64
	Leader    string
	EndsAtMs  int64 // server clock, epoch ms. Deadlines never extend.
	Open      bool
	Outcome   string // when closed: HIGH_BIDDER, FALLBACK, NO_BIDS, NO_WINNER
	Winner    string // when closed: the store's owner ("" = unsold)
	PricePaid int64  // when closed and known
}

// Why a strategy is being called.
type Why int

const (
	WhyStart   Why = iota // first call of a game (LOBBY or later, also after a restart mid-game)
	WhyAuction            // an auction round opened, changed or closed
	WhyTick               // a tick completed. Tick 0 is delivered once, as soon as PLAYING starts: act on it
	WhyResults            // results of earlier actions arrived (Obs.Results)
	WhyTimer              // the wake-up the strategy asked for
)

// Obs is everything the strategy may know, as of now. The driver owns it; the strategy must not keep
// pointers into it between calls (copy what it needs).
type Obs struct {
	Why   Why
	Phase Phase
	Tick  int64 // last completed tick. 0 during the auction and until the first tick of PLAYING
	NowMs int64 // the driver's estimate of the server clock (epoch ms); the simulated clock in the simulator

	Me      string
	Balance int64
	Set     Settings

	Zones     []Zone
	Stores    []Store // every store of the map
	Suppliers []Supplier
	Teams     []Team

	Mine      []MyStore
	Contracts []Contract

	Open   []Round // rounds open now
	Closed []Round // rounds closed so far, oldest first

	Results []Result // results of this strategy's actions since its previous call
}

// Kind of action.
type Kind int

const (
	Bid      Kind = iota // Round, Amount
	SetPrice             // Store, Price (allowed in AUCTION and PLAYING on a store we own)
	Sign                 // Supplier, Store, Qty, Price (offered), Dur
	Cancel               // Contract
)

// Action is one request to the server. All amounts are integers (the server refuses anything else).
type Action struct {
	Kind     Kind
	Round    int64
	Amount   int64
	Store    int64
	Price    int64
	Supplier int64
	Qty      int
	Dur      int
	Contract int64
	Tag      string // free text: copied to the Result, to the Contract a Sign creates, and to the logs
}

// Result of an action. Code is the server's error code or message key when it was refused
// (e.g. BID_TOO_LOW, ALREADY_LEADING, ROUND_EXPIRED, STORE_LIMIT_REACHED, INSUFFICIENT_FUNDS, CONTRACT_LIMIT,
// DURATION_LIMIT with Limit set, WRONG_PHASE, RATE_LIMITED with RetryMs set, NETWORK).
type Result struct {
	Action     Action
	OK         bool
	Code       string
	Msg        string
	Limit      int   // DURATION_LIMIT: the longest duration the server accepts
	RetryMs    int64 // RATE_LIMITED
	ContractID int64 // Sign accepted
}

// Strategy plays one game for one house.
//
// Act is called whenever something changed (see Why). It returns the actions to send now and, optionally,
// the server-clock time (epoch ms) at which it wants to be called again with WhyTimer even if nothing
// changes; 0 = no timer. Timers are how a bid is placed a chosen number of milliseconds before a deadline.
// The driver sends the actions in order and reports each outcome in a later Obs.Results.
type Strategy interface {
	Name() string
	Act(o *Obs) (actions []Action, wakeAtMs int64)
}

// Reporter is optional: counters a strategy wants in the match telemetry (leak accounting, estimates...).
type Reporter interface {
	Report() map[string]float64
}

// Factory builds a strategy from its parameters (JSON object; nil or empty = defaults) and a seed.
type Factory func(params json.RawMessage, seed int64) (Strategy, error)

var (
	regMu    sync.RWMutex
	registry = map[string]Factory{}
)

// Register makes a strategy available by name (call it from the package's init).
func Register(name string, f Factory) {
	regMu.Lock()
	defer regMu.Unlock()
	if _, dup := registry[name]; dup {
		panic("core: strategy registered twice: " + name)
	}
	registry[name] = f
}

// New builds the named strategy.
func New(name string, params json.RawMessage, seed int64) (Strategy, error) {
	regMu.RLock()
	f, ok := registry[name]
	regMu.RUnlock()
	if !ok {
		return nil, fmt.Errorf("core: unknown strategy %q (have %v)", name, Names())
	}
	return f(params, seed)
}

// Names lists the registered strategies.
func Names() []string {
	regMu.RLock()
	defer regMu.RUnlock()
	out := make([]string, 0, len(registry))
	for n := range registry {
		out = append(out, n)
	}
	sort.Strings(out)
	return out
}
