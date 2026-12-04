// Package kit is the shared plumbing of the hand-made zoo bots: what every legal bot needs (duration cap
// probe, bid cooldown, prices sent once, rolling supply contracts, market estimates). Each archetype in
// bot/internal/zoo/<name> only decides what makes it a caricature: how it bids and how it prices.
//
// Not our strategy and not tuned: deliberately plain estimates with default settings.
package kit

import (
	"encoding/json"
	"math"
	"math/rand"
	"strings"

	"hackitall/bot/internal/core"
)

// ProbeDur is longer than any duration cap (playingTicks ≤ 100,000): the server refuses it before charging
// and names the cap.
const ProbeDur = 1_000_000

// Base holds the state every bot needs. Embed it.
type Base struct {
	Rng *rand.Rand

	capDur    int
	probing   bool
	probeTick int64
	lastBid   int64
	retryAt   int64
	cancelled map[int64]bool
	signedAt  map[int64]int64 // store -> tick of our last Sign for it
	sentPrice map[int64]int64 // store -> last price we sent
}

// NewBase seeds a bot's private random source.
func NewBase(seed int64) Base {
	return Base{Rng: rand.New(rand.NewSource(seed)), lastBid: -1 << 60, signedAt: map[int64]int64{},
		cancelled: map[int64]bool{}, sentPrice: map[int64]int64{}}
}

// Jitter returns v × (1 ± f), uniformly: copies of a bot do not act identically.
func (b *Base) Jitter(v, f float64) float64 { return v * (1 + f*(2*b.Rng.Float64()-1)) }

// Decode reads JSON params over the defaults already in p; unknown fields are an error.
func Decode(raw json.RawMessage, p any) error {
	if len(raw) == 0 || strings.TrimSpace(string(raw)) == "null" {
		return nil
	}
	dec := json.NewDecoder(strings.NewReader(string(raw)))
	dec.DisallowUnknownFields()
	return dec.Decode(p)
}

// Observe reads the results of earlier actions. Call it first in every Act.
func (b *Base) Observe(o *core.Obs) {
	for _, r := range o.Results {
		switch {
		case r.Code == "DURATION_LIMIT" && r.Limit > 0:
			b.capDur, b.probing = r.Limit, false
		case r.Code == "RATE_LIMITED":
			b.retryAt = o.NowMs + r.RetryMs + 30
		case r.Action.Kind == core.Sign && r.Action.Tag == "probe":
			b.probing = false // refused for another reason: try again next tick
		}
	}
}

// MaxDur is the longest contract the server accepts, 0 while unknown.
func (b *Base) MaxDur(o *core.Obs) int {
	if o.Set.MaxContractDur > 0 {
		return o.Set.MaxContractDur
	}
	return b.capDur
}

// Probe asks the server for the duration cap with a contract it is sure to refuse (no charge).
func (b *Base) Probe(o *core.Obs) []core.Action {
	if b.probing && o.Tick < b.probeTick+2 {
		return nil
	}
	if len(o.Mine) == 0 || len(o.Suppliers) == 0 || o.Phase != core.Playing {
		return nil
	}
	b.probing, b.probeTick = true, o.Tick
	sp := Cheapest(o)
	return []core.Action{{Kind: core.Sign, Supplier: sp.ID, Store: o.Mine[0].ID, Qty: 1, Price: sp.Price, Dur: ProbeDur, Tag: "probe"}}
}

// ---- market estimates (default settings; the zoo does not calibrate) ----

// AvgListed is the average listed supplier price; Reservation = k × that.
func AvgListed(o *core.Obs) float64 {
	if len(o.Suppliers) == 0 {
		return 0
	}
	s := 0.0
	for _, sp := range o.Suppliers {
		s += float64(sp.Price)
	}
	return s / float64(len(o.Suppliers))
}

func Reservation(o *core.Obs) float64 { return core.DefElasticityK * AvgListed(o) }

// Cheapest listed supplier.
func Cheapest(o *core.Obs) core.Supplier {
	best := o.Suppliers[0]
	for _, sp := range o.Suppliers {
		if sp.Price < best.Price {
			best = sp
		}
	}
	return best
}

// PStar is the profit-maximizing price (R + c) / 2 for a unit cost c.
func PStar(o *core.Obs, cost float64) int64 {
	return int64(math.Round((Reservation(o) + cost) / 2))
}

// Ticks is the game length, or def when nobody told us.
func Ticks(o *core.Obs, def int) int {
	if o.Set.PlayingTicks > 0 {
		return o.Set.PlayingTicks
	}
	return def
}

func findStore(o *core.Obs, id int64) (core.Store, bool) {
	for _, s := range o.Stores {
		if s.ID == id {
			return s, true
		}
	}
	return core.Store{}, false
}

func findZone(o *core.Obs, id int64) (core.Zone, bool) {
	for _, z := range o.Zones {
		if z.ID == id {
			return z, true
		}
	}
	return core.Zone{}, false
}

// typicalStoresPerZone guesses how many stores share a zone (zone member lists are partial during the auction).
func typicalStoresPerZone(o *core.Obs) float64 {
	if len(o.Zones) == 0 {
		return 1
	}
	return math.Max(1, 1.2*float64(len(o.Stores))/float64(len(o.Zones)))
}

func totalPop(o *core.Obs) int {
	t := 0
	for _, z := range o.Zones {
		t += z.Population
	}
	return t
}

// AvgCustomers is the customers of a typical store when every store is owned.
func AvgCustomers(o *core.Obs) float64 {
	if len(o.Stores) == 0 {
		return 0
	}
	return 1.2 * float64(totalPop(o)) / float64(len(o.Stores))
}

// Customers a store can expect if every store of its zones is owned at equal ratings.
func Customers(o *core.Obs, storeID int64) float64 {
	st, ok := findStore(o, storeID)
	if !ok || !st.ZonesKnown || len(st.Zones) == 0 {
		return AvgCustomers(o)
	}
	typ := typicalStoresPerZone(o)
	c := 0.0
	for _, zid := range st.Zones {
		z, ok := findZone(o, zid)
		if !ok {
			continue
		}
		n := math.Max(float64(len(z.Stores)), typ)
		c += float64(z.Population) / n
	}
	return c
}

// ZoneCount of a store (0 = unknown).
func ZoneCount(o *core.Obs, storeID int64) int {
	if st, ok := findStore(o, storeID); ok && st.ZonesKnown {
		return len(st.Zones)
	}
	return 0
}

// Value is a store's profit over the game at the profit-maximizing price, before the auction price.
func Value(o *core.Obs, storeID int64) float64 {
	r := Reservation(o)
	c := AvgListed(o) * 1.15
	if r <= c {
		return 0
	}
	perCustomer := core.DefDemandPerCustomer * (r - c) * (r - c) / (4 * r)
	return float64(Ticks(o, 50)) * Customers(o, storeID) * perCustomer
}

// ExpectedSales of one of our stores at a price, from the public ratings and owners.
func ExpectedSales(o *core.Obs, storeID, price int64) int {
	res := Reservation(o)
	rating := map[int64]float64{}
	for _, st := range o.Stores {
		if st.Owner != "" {
			rating[st.ID] = st.Rating
		}
	}
	if _, ok := rating[storeID]; !ok {
		rating[storeID] = core.DefInitialRating
	}
	total, found := 0, false
	for _, z := range o.Zones {
		sum, mine := 0.0, false
		for _, id := range z.Stores {
			sum += rating[id]
			if id == storeID {
				mine = true
			}
		}
		if !mine {
			continue
		}
		found = true
		total += core.WillingDemand(core.Customers(z.Population, rating[storeID], sum), core.DefDemandPerCustomer, price, res)
	}
	if !found {
		total = core.WillingDemand(int(AvgCustomers(o)), core.DefDemandPerCustomer, price, res)
	}
	return total
}

// ---- prices ----

// Prices sends a price for every store we own whose wanted price differs from the last one sent.
func (b *Base) Prices(o *core.Obs, want func(m core.MyStore) int64) []core.Action {
	var acts []core.Action
	for _, m := range o.Mine {
		p := want(m)
		if p < 1 {
			p = 1
		}
		if p > 1_000_000 {
			p = 1_000_000
		}
		if last, ok := b.sentPrice[m.ID]; (ok && last == p) || (!ok && m.Price == p) {
			continue
		}
		b.sentPrice[m.ID] = p
		acts = append(acts, core.Action{Kind: core.SetPrice, Store: m.ID, Price: p})
	}
	return acts
}

// ---- auction ----

// MaxStores per house (2 when the setting is unknown).
func MaxStores(o *core.Obs) int {
	if o.Set.MaxStores > 0 {
		return o.Set.MaxStores
	}
	return 2
}

// Leading counts the open rounds we lead and the cash those bids would take.
func Leading(o *core.Obs) (n int, cash int64) {
	for _, r := range o.Open {
		if r.Leader == o.Me {
			n++
			cash += r.HighBid
		}
	}
	return
}

// Holding = stores owned + rounds we lead.
func Holding(o *core.Obs) int {
	n, _ := Leading(o)
	return len(o.Mine) + n
}

// RoundsLeft = rounds still open or not opened yet.
func RoundsLeft(o *core.Obs) int {
	n := len(o.Stores) - len(o.Closed)
	if n < 0 {
		n = 0
	}
	return n
}

// Spendable is the cash we can still put into one more store, keeping reserve per store for its first contracts.
func Spendable(o *core.Obs, reservePerStore int64) int64 {
	_, committed := Leading(o)
	return o.Balance - committed - reservePerStore*int64(Holding(o)+1)
}

// BidReady reports whether a bid now would pass the cooldown, else when to come back.
func (b *Base) BidReady(o *core.Obs) (bool, int64) {
	cd := o.Set.BidCooldownMs
	if cd <= 0 {
		cd = 500
	}
	next := b.lastBid + cd + 30
	if b.retryAt > next {
		next = b.retryAt
	}
	if o.NowMs >= next {
		return true, 0
	}
	return false, next
}

// Bid builds a legal bid (integer, above the high bid, within bounds and cash) or reports that none fits.
func (b *Base) Bid(o *core.Obs, r core.Round, amount int64) (core.Action, bool) {
	if amount <= r.HighBid {
		amount = r.HighBid + 1
	}
	if o.Set.MinBid > 0 && amount < o.Set.MinBid {
		amount = o.Set.MinBid
	}
	if amount < 1 || amount > o.Balance || (o.Set.MaxBid > 0 && amount > o.Set.MaxBid) {
		return core.Action{}, false
	}
	b.lastBid = o.NowMs
	return core.Action{Kind: core.Bid, Round: r.ID, Amount: amount}, true
}

// Wake returns the earlier of two wake-up times (0 = none).
func Wake(a, c int64) int64 {
	if a == 0 || (c != 0 && c < a) {
		return c
	}
	return a
}

// OnceBid is the plainest auction: one bid of amount per round (capped by what it can spend), until it
// holds its stores. bidOn remembers the rounds it already bid on.
func (b *Base) OnceBid(o *core.Obs, bidOn map[int64]bool, amount, reservePerStore int64) ([]core.Action, int64) {
	if acts, wake, ok := b.Rescue(o, PanicRounds(o), reservePerStore); ok {
		return acts, wake
	}
	if Holding(o) >= MaxStores(o) {
		return nil, 0
	}
	ready, wake := b.BidReady(o)
	if !ready {
		return nil, wake
	}
	for _, r := range o.Open {
		if r.Leader == o.Me || bidOn[r.ID] {
			continue
		}
		amt := amount
		if sp := Spendable(o, reservePerStore); amt > sp {
			amt = sp
		}
		if amt <= r.HighBid {
			continue
		}
		if a, ok := b.Bid(o, r, amt); ok {
			bidOn[r.ID] = true
			return []core.Action{a}, o.NowMs + o.Set.BidCooldownMs + 50
		}
	}
	return nil, 0
}

// UnitCost is what a delivered unit costs a store: the dearest live contract's offer × D/(D−1)
// (D paid, D−1 delivered), else the average listed price × 1.25.
func UnitCost(o *core.Obs, storeID int64) float64 {
	c := 0.0
	for _, k := range o.Contracts {
		if k.StoreID == storeID && k.Duration > 1 {
			c = math.Max(c, float64(k.Price)*float64(k.Duration)/float64(k.Duration-1))
		}
	}
	if c == 0 {
		c = 1.25 * AvgListed(o)
	}
	return c
}

// Reserve is the cash to keep per store for its first contracts: share × the starting cash, and at least
// about ten ticks of a typical store's sales at the average listed price (fewer in short games).
func Reserve(o *core.Obs, share float64) int64 {
	r := share * float64(o.Set.StartingBalance)
	ticks := math.Min(10, math.Max(2, float64(Ticks(o, 50))/10))
	need := ticks * AvgCustomers(o) * core.DefDemandPerCustomer * 0.4 * AvgListed(o)
	return int64(math.Max(r, need))
}

// Rescue keeps a bot from finishing the auction without a store (DNQ ranks below everyone): with no store
// and at most panicRounds rounds left, it raises on the cheapest open round, up to half the starting cash.
// handled = false means no rescue is needed and the bot's own policy applies.
func (b *Base) Rescue(o *core.Obs, panicRounds int, reserve int64) (acts []core.Action, wake int64, handled bool) {
	if Holding(o) > 0 || RoundsLeft(o) > panicRounds {
		return nil, 0, false
	}
	ready, next := b.BidReady(o)
	if !ready {
		return nil, next, true
	}
	var best core.Round
	found := false
	for _, r := range o.Open {
		if o.NowMs < r.EndsAtMs && (!found || r.HighBid < best.HighBid) {
			best, found = r, true
		}
	}
	if !found {
		return nil, 0, true
	}
	amt := best.HighBid + 1 + best.HighBid/20
	if amt > Spendable(o, reserve) || amt > o.Set.StartingBalance/2 {
		return nil, 0, true
	}
	if a, ok := b.Bid(o, best, amt); ok {
		return []core.Action{a}, o.NowMs + o.Set.BidCooldownMs + 50, true
	}
	return nil, 0, true
}

// PanicRounds is when the rescue starts by default: two chances per store slot, plus two, plus the rounds
// open at once (in a parallel auction a whole batch closes together).
func PanicRounds(o *core.Obs) int {
	n := 2*MaxStores(o) + 2
	if len(o.Open) > 1 {
		n += 2 * len(o.Open)
	}
	return n
}
