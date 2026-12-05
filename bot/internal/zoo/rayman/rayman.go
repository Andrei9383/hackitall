// Package rayman ports team raymanandrei's public bot to the zoo (card #120).
//
// Source: github.com/raymanandrei/SpiceRush, folder weak_bot/ (module github.com/hackathon/smartbot), read at
// 46c5025 (2026-12-05 14:57 local). Their default strategy is "smart" (internal/strategy/smart.go); this
// package is that strategy, decision for decision. Function names follow theirs (smart.go line numbers in
// the comments) so the two can be read side by side.
//
// What it does:
//   - Auction: values a store at 0.55 x (units/tick x margin x T), units/tick = min(0.52 x 1.5 x the store's
//     share of its zones' population (population / stores in the zone, summed over its zones), shelf),
//     margin = 0.45 x reservation price - cheapest drill, reservation price = round(3 x mean listed drill
//     price). A store below the median of the unsold stores gets 35 % of that. The cap is also limited by
//     cash minus a working-capital reserve (max(15 % of starting cash, max(shelf x 2, 40) x cheapest drill x
//     slots left)). It bids only in the last 600-1200 ms of a round (wider with parallel rounds), one unit
//     above the high bid, never while leading, one bid per cooldown.
//   - Pricing: 0.50 x reservation in a zone of its own, 0.42 x with a rival nearby (0.47 x once its rating
//     is above 3.6 and 0.25 above the best rival), raised so willing demand never exceeds the stock that
//     will be on the shelf (anti-stockout), the reservation price with no stock, a liquidation price on
//     the last tick.
//   - Supply: one contract per store at a time (a new one only when nothing covers tick+2), 0.55 x the
//     store's max demand per tick capped by shelf room, duration 10 % of T (learned down from a refused
//     duration), the cheapest drill with free capacity (+1 on its price when capacity is tight, +2 when all
//     are full); a queued contract that cannot deliver or waited 2 ticks behind a full drill is cancelled.
//
// Port notes (approximations):
//   - Game length: their --playing-ticks flag (default 50) is not needed: T is the game's length when the
//     driver knows it (Settings.PlayingTicks, given or estimated from the duration cap), else the
//     playingTicks parameter (50 = their default; rayman-t500 = an operator who passed 500).
//   - Timing: their strategy runs on every SSE event and on a 150 ms ticker during the auction; the port
//     asks for a wake-up when a round's snipe window opens and every 150 ms inside it. Their bid result is
//     synchronous; here a refusal arrives in a later call (same effect: 409 codes drop the round, a
//     RATE_LIMITED retry-after delays the next bid).
//   - Zone membership: theirs comes from GET /game/state zones[].storeIds (complete when the server sends
//     it); the port uses the zones' known members plus each store's own zone list.
//   - Their first PLAYING decision is on the first tick event (tick 1): the port also skips tick 0 except
//     for the defensive opening price of a store won in the last round.
//   - A contract refused for its duration is re-sent at once with the server's limit, as theirs does.
package rayman

import (
	"bytes"
	"encoding/json"
	"math"
	"sort"

	"hackitall/bot/internal/core"
)

// Params of the port. JSON names; unknown fields are an error.
type Params struct {
	PlayingTicks      int     `json:"playingTicks"`      // --playing-ticks when the game length is not known (0 = unknown)
	ElasticityK       float64 `json:"elasticityK"`       // --elasticity-k
	DemandPerCustomer float64 `json:"demandPerCustomer"` // --demand-per-customer
	MaxContractFrac   float64 `json:"maxContractFrac"`   // --max-contract-frac
}

// DefaultParams are their CLI defaults.
func DefaultParams() Params {
	return Params{PlayingTicks: 50, ElasticityK: 3.0, DemandPerCustomer: 1.5, MaxContractFrac: 0.1}
}

func init() {
	register("rayman", "")
	register("rayman-t500", `{"playingTicks": 500}`)
}

func register(name, preset string) {
	core.Register(name, func(raw json.RawMessage, _ int64) (core.Strategy, error) {
		p := DefaultParams()
		if err := decode(json.RawMessage(preset), &p); err != nil {
			return nil, err
		}
		if err := decode(raw, &p); err != nil {
			return nil, err
		}
		// NewSmart's guards.
		if p.ElasticityK <= 0 {
			p.ElasticityK = 3.0
		}
		if p.DemandPerCustomer <= 0 {
			p.DemandPerCustomer = 1.5
		}
		if p.MaxContractFrac <= 0 || p.MaxContractFrac > 1 {
			p.MaxContractFrac = 0.1
		}
		return newBot(name, p), nil
	})
}

func decode(raw json.RawMessage, p *Params) error {
	if len(bytes.TrimSpace(raw)) == 0 || string(bytes.TrimSpace(raw)) == "null" {
		return nil
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	return dec.Decode(p)
}

type bot struct {
	name string
	p    Params

	o    *core.Obs
	acts []core.Action

	lastProcessedTick int64
	lastBidAt         int64
	nextAllowedBidAt  int64
	failedBidRounds   map[int64]bool
	lastSetPrice      map[int64]int64
	queuedSinceTick   map[int64]int64
	durLimit          int   // learned from a refused duration (0 = none yet)
	lastT             int64 // the game's length last seen in Act (0 = never known); only Report reads it
	cutoffOff         bool  // the game ran past T: end-game logic off (handlePlaying)

	rep map[string]float64
}

func newBot(name string, p Params) *bot {
	return &bot{
		name: name, p: p, lastProcessedTick: -1, lastBidAt: math.MinInt64 / 2,
		failedBidRounds: map[int64]bool{}, lastSetPrice: map[int64]int64{}, queuedSinceTick: map[int64]int64{},
		rep: map[string]float64{},
	}
}

func (b *bot) Name() string { return b.name }

func (b *bot) Report() map[string]float64 {
	out := make(map[string]float64, len(b.rep)+2)
	for k, v := range b.rep {
		out[k] = v
	}
	out["max_dur"] = float64(b.maxDur())
	out["ticks_used"] = float64(b.ticks())
	return out
}

// ticks is T: the game's length when the driver knows it, else the --playing-ticks value (0 = unknown).
// Outside Act (Report) the last T seen in Act stands in for the game's; inside Act only the current obs counts.
func (b *bot) ticks() int64 {
	if b.o != nil && b.o.Set.PlayingTicks > 0 {
		return int64(b.o.Set.PlayingTicks)
	}
	if b.o == nil && b.lastT > 0 {
		return b.lastT
	}
	return int64(b.p.PlayingTicks)
}

func (b *bot) ticksKnown() bool { return b.ticks() > 0 && !b.cutoffOff }

// maxDur is knownMaxDur (NewSmart: floor(T x frac) in [1, T], 5 when T is unknown; lowered by a refusal).
func (b *bot) maxDur() int {
	d := 5
	if t := b.ticks(); t > 0 {
		d = int(math.Floor(float64(t) * b.p.MaxContractFrac))
		if d < 1 {
			d = 1
		}
		if int64(d) > t {
			d = int(t)
		}
	}
	if b.durLimit > 0 && b.durLimit < d {
		d = b.durLimit
	}
	return d
}

func (b *bot) Act(o *core.Obs) ([]core.Action, int64) {
	b.o = o
	if o.Set.PlayingTicks > 0 {
		b.lastT = int64(o.Set.PlayingTicks)
	}
	b.acts = b.acts[:0]
	b.results(o)
	var wake int64
	switch o.Phase {
	case core.Lobby:
	case core.Auction:
		wake = b.handleAuction(o)
	case core.Playing:
		if o.Tick == 0 {
			b.ensureInitialStorePrices(o, b.reservationPrice(o.Suppliers))
		} else if o.Why == core.WhyTick && o.Tick != b.lastProcessedTick {
			b.lastProcessedTick = o.Tick
			b.handlePlaying(o)
		}
	}
	b.o = nil
	out := make([]core.Action, len(b.acts))
	copy(out, b.acts)
	return out, wake
}

// results: what their synchronous error handling does, applied when the refusal arrives.
func (b *bot) results(o *core.Obs) {
	for _, r := range o.Results {
		a := r.Action
		switch a.Kind {
		case core.Bid:
			if r.OK {
				b.rep["bids_ok"]++
				continue
			}
			b.rep["bids_refused"]++
			switch r.Code {
			case "RATE_LIMITED":
				if r.RetryMs > 0 {
					b.nextAllowedBidAt = o.NowMs + r.RetryMs + 40
				}
			case "STORE_CAP_REACHED", "STORE_LIMIT_REACHED", "ALREADY_LEADING", "ROUND_EXPIRED", "ROUND_CLOSED",
				"NO_OPEN_ROUND", "WRONG_ROUND", "WRONG_PHASE", "OUTSIDE_GAME", "GAME_RESET": // HTTP 409
				b.failedBidRounds[a.Round] = true
			}
		case core.SetPrice:
			if !r.OK && b.lastSetPrice[a.Store] == a.Price {
				delete(b.lastSetPrice, a.Store) // theirs records the price only on success
			}
		case core.Sign:
			if r.OK {
				b.rep["signs"]++
				continue
			}
			b.rep["signs_refused"]++
			// manageContracts: auto-discover the duration limit and retry once.
			if r.Code == "DURATION_LIMIT" && r.Limit >= 2 && r.Limit < a.Dur && a.Tag == "rm-sign" {
				b.durLimit = r.Limit
				a.Dur = r.Limit
				a.Tag = "rm-sign-retry"
				b.acts = append(b.acts, a)
			}
		case core.Cancel:
			if r.OK {
				b.rep["cancels"]++
				delete(b.queuedSinceTick, a.Contract)
			}
		}
	}
}

// --- Economy & valuation (smart.go:146-230) ---

func wholesaleStats(sups []core.Supplier) (minPrice int64, avg float64) {
	if len(sups) == 0 {
		return 20, 20.0
	}
	minPrice = math.MaxInt64
	var sum int64
	for _, s := range sups {
		if s.Price < minPrice {
			minPrice = s.Price
		}
		sum += s.Price
	}
	return minPrice, float64(sum) / float64(len(sups))
}

func (b *bot) reservationPrice(sups []core.Supplier) int64 {
	minW, avgW := wholesaleStats(sups)
	res := int64(math.Round(b.p.ElasticityK * avgW))
	if res < minW*2 {
		res = minW * 2
	}
	if res < 10 {
		res = 10
	}
	return res
}

func storeByID(o *core.Obs, id int64) *core.Store {
	for i := range o.Stores {
		if o.Stores[i].ID == id {
			return &o.Stores[i]
		}
	}
	return nil
}

func containsID(ids []int64, id int64) bool {
	for _, x := range ids {
		if x == id {
			return true
		}
	}
	return false
}

// zoneMembers: the zone's stores as their GET /game/state storeIds would list them.
func zoneMembers(o *core.Obs, z *core.Zone) []int64 {
	out := append([]int64(nil), z.Stores...)
	for i := range o.Stores {
		if containsID(o.Stores[i].Zones, z.ID) && !containsID(out, o.Stores[i].ID) {
			out = append(out, o.Stores[i].ID)
		}
	}
	return out
}

// storeZones (storeZonesForNameOrID): the zones that list the store, else the store's zones from its round.
func storeZones(o *core.Obs, sid int64) []*core.Zone {
	var out []*core.Zone
	st := storeByID(o, sid)
	for i := range o.Zones {
		z := &o.Zones[i]
		if containsID(z.Stores, sid) || (st != nil && containsID(st.Zones, z.ID)) {
			out = append(out, z)
		}
	}
	return out
}

func (b *bot) estimateStoreLifetimeProfit(o *core.Obs, sid int64, shelfCap int) float64 {
	zones := storeZones(o, sid)
	if len(zones) == 0 {
		return float64(shelfCap) * 8.0 * float64(max(b.ticks(), 50))
	}
	var estCustomers float64
	for _, z := range zones {
		n := max(len(zoneMembers(o, z)), 1)
		estCustomers += float64(z.Population) / float64(n)
	}
	estMaxDemand := estCustomers * b.p.DemandPerCustomer
	eff := math.Min(estMaxDemand*0.52, float64(shelfCap))
	if eff < 1 {
		eff = 1
	}
	minW, _ := wholesaleStats(o.Suppliers)
	res := float64(b.reservationPrice(o.Suppliers))
	margin := math.Max(1.0, res*0.45-float64(minW))
	t := b.ticks()
	if t <= 0 {
		t = 50
	}
	return eff * margin * float64(t)
}

// --- Auction (smart.go:234-457) ---

type settings struct {
	cooldownMs, minBid, maxBidCap, roundMs, startBal int64
	maxStores                                        int
}

func auctionSettings(o *core.Obs) settings {
	s := settings{cooldownMs: 500, maxStores: 2, minBid: 1, maxBidCap: 1_000_000, roundMs: 10_000, startBal: o.Balance}
	if o.Set.BidCooldownMs > 0 {
		s.cooldownMs = o.Set.BidCooldownMs
	}
	if o.Set.MaxStores > 0 {
		s.maxStores = o.Set.MaxStores
	}
	if o.Set.MinBid > 0 {
		s.minBid = o.Set.MinBid
	}
	if o.Set.MaxBid > 0 {
		s.maxBidCap = o.Set.MaxBid
	}
	if o.Set.RoundSeconds > 0 {
		s.roundMs = int64(o.Set.RoundSeconds) * 1000
	}
	if o.Set.StartingBalance > 0 {
		s.startBal = o.Set.StartingBalance
	}
	return s
}

func (b *bot) ownedIDs(o *core.Obs) map[int64]bool {
	owned := map[int64]bool{}
	for _, m := range o.Mine {
		owned[m.ID] = true
	}
	for _, s := range o.Stores {
		if s.Owner != "" && s.Owner == o.Me {
			owned[s.ID] = true
		}
	}
	for _, r := range o.Closed {
		if r.Winner != "" && r.Winner == o.Me {
			owned[r.StoreID] = true
		}
	}
	return owned
}

func (b *bot) countOwnedAndLeading(o *core.Obs) (owned, leading int) {
	ids := b.ownedIDs(o)
	for _, r := range o.Open {
		if r.Leader == o.Me && !ids[r.StoreID] {
			leading++
		}
	}
	return len(ids), leading
}

func (b *bot) handleAuction(o *core.Obs) int64 {
	b.ensureInitialStorePrices(o, b.reservationPrice(o.Suppliers))
	if len(o.Open) == 0 {
		return 0
	}
	now := o.NowMs
	s := auctionSettings(o)
	open := append([]core.Round(nil), o.Open...)
	sort.Slice(open, func(i, j int) bool {
		if open[i].EndsAtMs == open[j].EndsAtMs {
			return open[i].ID < open[j].ID
		}
		return open[i].EndsAtMs < open[j].EndsAtMs
	})
	snipeWindowMs := min(1200, max(600, s.roundMs/3))
	if len(open) > 1 {
		parallel := int64(len(open))*(s.cooldownMs+150) + 800
		if parallel > snipeWindowMs {
			snipeWindowMs = min(parallel, max(snipeWindowMs, s.roundMs-500))
		}
	}
	// wake: their 150 ms ticker, needed only once a window is open; before that, at the window's start.
	var wake int64
	setWake := func(t int64) {
		if t > now && (wake == 0 || t < wake) {
			wake = t
		}
	}
	for _, r := range open {
		left := r.EndsAtMs - now
		if left <= 100 {
			continue
		}
		if left > snipeWindowMs {
			setWake(r.EndsAtMs - snipeWindowMs)
		} else {
			setWake(now + 150)
		}
	}
	if now < b.nextAllowedBidAt || now-b.lastBidAt < s.cooldownMs+40 {
		return wake
	}
	ownedCount, leadingCount := b.countOwnedAndLeading(o)
	for _, r := range open {
		if r.Leader == o.Me || b.failedBidRounds[r.ID] {
			continue
		}
		if ownedCount+leadingCount >= s.maxStores { // rounds are never restricted in this engine
			continue
		}
		left := r.EndsAtMs - now
		if left <= 100 || left > snipeWindowMs {
			continue
		}
		maxBid := b.computeMaxBid(o, r, ownedCount, s)
		amount := max(r.HighBid+1, s.minBid)
		if amount > maxBid {
			b.rep["bid_skips_cap"]++
			continue
		}
		b.lastBidAt = now
		b.acts = append(b.acts, core.Action{Kind: core.Bid, Round: r.ID, Amount: amount, Tag: "rm-bid"})
		b.rep["bids"]++
		return wake // respect the cooldown before any other round
	}
	return wake
}

func (b *bot) computeMaxBid(o *core.Obs, r core.Round, ownedCount int, s settings) int64 {
	minW, _ := wholesaleStats(o.Suppliers)
	shelf := 0
	if st := storeByID(o, r.StoreID); st != nil {
		shelf = st.Shelf
	}
	slotsLeft := max(1, s.maxStores-ownedCount)
	perStore := max(int64(shelf)*minW*2, minW*40)
	minWC := max(int64(float64(s.startBal)*0.15), perStore*int64(slotsLeft))
	affordable := o.Balance - minWC
	if affordable <= 0 {
		return 0
	}
	life := b.estimateStoreLifetimeProfit(o, r.StoreID, shelf)
	economicMax := int64(life * 0.55)
	var unowned []float64
	for _, ws := range o.Stores {
		if ws.Owner != "" {
			continue
		}
		c := ws.Shelf
		if c <= 0 {
			c = shelf
		}
		unowned = append(unowned, b.estimateStoreLifetimeProfit(o, ws.ID, c))
	}
	if len(unowned) > s.maxStores*2 {
		sort.Float64s(unowned)
		if life < unowned[len(unowned)/2] {
			economicMax = int64(float64(economicMax) * 0.35)
		}
	}
	res := min(affordable, economicMax, s.maxBidCap)
	return max(res, 0)
}

func (b *bot) ensureInitialStorePrices(o *core.Obs, resPrice int64) {
	ids := b.ownedIDs(o)
	sorted := make([]int64, 0, len(ids))
	for id := range ids {
		sorted = append(sorted, id)
	}
	sort.Slice(sorted, func(i, j int) bool { return sorted[i] < sorted[j] })
	for _, id := range sorted {
		if _, set := b.lastSetPrice[id]; set {
			continue
		}
		b.acts = append(b.acts, core.Action{Kind: core.SetPrice, Store: id, Price: resPrice, Tag: "rm-price0"})
		b.lastSetPrice[id] = resPrice
	}
}

// --- PLAYING (smart.go:461-907) ---

func (b *bot) handlePlaying(o *core.Obs) {
	if t := b.ticks(); !b.cutoffOff && t > 0 && o.Tick >= t {
		b.cutoffOff = true
	}
	if len(o.Mine) == 0 {
		return
	}
	b.cleanupStuckContracts(o)
	b.manageContracts(o)
	b.managePricing(o)
}

func (b *bot) cleanupStuckContracts(o *core.Obs) {
	freeOf := map[int64]int{}
	for _, s := range o.Suppliers {
		freeOf[s.ID] = s.Capacity - s.Used
	}
	for _, c := range o.Contracts {
		if c.Status != core.Queued {
			delete(b.queuedSinceTick, c.ID)
			continue
		}
		if _, seen := b.queuedSinceTick[c.ID]; !seen {
			b.queuedSinceTick[c.ID] = o.Tick
		}
		cannotDeliver := c.EndTick <= o.Tick+1
		waited := o.Tick - b.queuedSinceTick[c.ID]
		stuck := waited >= 2 && freeOf[c.SupplierID] < c.Qty
		if cannotDeliver || stuck {
			b.acts = append(b.acts, core.Action{Kind: core.Cancel, Contract: c.ID, Tag: "rm-cancel"})
		}
	}
}

func (b *bot) manageContracts(o *core.Obs) {
	if len(o.Suppliers) == 0 {
		return
	}
	known := b.ticksKnown()
	var remaining int64
	if known {
		remaining = b.ticks() - o.Tick
		if remaining < 2 {
			return
		}
	}
	resPrice := b.reservationPrice(o.Suppliers)
	cash := o.Balance
	sups := append([]core.Supplier(nil), o.Suppliers...)
	sort.SliceStable(sups, func(i, j int) bool {
		if sups[i].Price == sups[j].Price {
			return sups[i].Capacity-sups[i].Used > sups[j].Capacity-sups[j].Used
		}
		return sups[i].Price < sups[j].Price
	})
	freeCap := make(map[int64]int, len(sups))
	for _, s := range sups {
		freeCap[s.ID] = max(0, s.Capacity-s.Used)
	}
	for _, st := range o.Mine {
		stock := st.Stock
		maxDemand := b.estimateStoreMaxDemand(o, st)
		if maxDemand < 1 {
			maxDemand = float64(st.Shelf)
		}
		deliveringNext, covered := 0, false
		for _, c := range o.Contracts {
			if c.StoreID != st.ID {
				continue
			}
			if c.Status == core.Queued && c.EndTick >= o.Tick+2 {
				covered = true
			}
			if c.Status == core.Active {
				if c.EndTick >= o.Tick+1 {
					deliveringNext += c.Qty
				}
				if c.EndTick >= o.Tick+2 {
					covered = true
				}
			}
		}
		if covered {
			continue
		}
		desired := int(math.Round(maxDemand * 0.55))
		desired = min(max(desired, 1), st.Shelf)
		expected := max(stock+deliveringNext-int(math.Round(maxDemand*0.45)), 0)
		maxSafe := st.Shelf - expected
		if maxSafe <= 0 {
			continue
		}
		desired = min(desired, maxSafe)
		md := b.maxDur()
		if known {
			need := int(math.Ceil(maxDemand*0.50*float64(remaining))) - (stock + deliveringNext)
			if need <= 0 {
				continue
			}
			deliverable := min(md-1, int(remaining)-1)
			if deliverable >= 1 && desired*deliverable > need+desired/2 {
				adj := max(int(math.Ceil(float64(need)/float64(deliverable))), 1)
				desired = min(desired, adj)
			}
		}
		dur := max(md, 2)
		if known && int64(dur) > remaining {
			dur = int(remaining)
		}
		if dur < 2 {
			continue
		}
		a, ok := b.pickSupplierAndBuildContract(sups, freeCap, st.ID, desired, dur, resPrice, cash)
		if !ok {
			continue
		}
		b.acts = append(b.acts, a)
		cash -= a.Price * int64(a.Qty) * int64(a.Dur)
		freeCap[a.Supplier] = max(0, freeCap[a.Supplier]-a.Qty)
	}
}

func (b *bot) pickSupplierAndBuildContract(sups []core.Supplier, freeCap map[int64]int, storeID int64, desired, dur int,
	resPrice, cash int64) (core.Action, bool) {
	maxOffer := max(resPrice/2-1, 1)
	var chosen *core.Supplier
	qty := desired
	var offered int64
	for i := range sups { // 1. the cheapest drill with room for the whole order
		s := &sups[i]
		if s.Price > maxOffer {
			continue
		}
		if freeCap[s.ID] >= desired {
			chosen, offered = s, s.Price
			if freeCap[s.ID] < desired*2 && s.Price+1 < maxOffer {
				offered = s.Price + 1
			}
			break
		}
	}
	if chosen == nil { // 2. the cheapest drill with some room
		for i := range sups {
			s := &sups[i]
			if s.Price > maxOffer || freeCap[s.ID] <= 0 {
				continue
			}
			chosen = s
			qty = min(desired, freeCap[s.ID])
			offered = s.Price + 1
			if offered > maxOffer {
				offered = s.Price
			}
			break
		}
	}
	if chosen == nil { // 3. every drill full: queue on the cheapest
		s := &sups[0]
		if s.Price <= maxOffer && s.Capacity > 0 {
			chosen = s
			qty = min(desired, s.Capacity)
			offered = min(maxOffer, s.Price+2)
		}
	}
	if chosen == nil || qty <= 0 {
		return core.Action{}, false
	}
	if offered*int64(qty)*int64(dur) > cash {
		if mq := int(cash / (offered * int64(dur))); mq >= 1 {
			qty = mq
		} else {
			dur = min(int(cash/offered), b.maxDur())
			if dur < 2 {
				return core.Action{}, false
			}
			qty = 1
		}
	}
	return core.Action{Kind: core.Sign, Supplier: chosen.ID, Store: storeID, Qty: qty, Price: offered, Dur: dur,
		Tag: "rm-sign"}, true
}

func (b *bot) managePricing(o *core.Obs) {
	minW, _ := wholesaleStats(o.Suppliers)
	resPrice := b.reservationPrice(o.Suppliers)
	for _, st := range o.Mine {
		next := 0
		for _, c := range o.Contracts {
			if c.StoreID == st.ID && c.Status == core.Active && c.EndTick >= o.Tick+1 {
				next += c.Qty
			}
		}
		maxDemand := b.estimateStoreMaxDemand(o, st)
		target := b.computeOptimalPrice(o, st, st.Stock, st.Stock+next, maxDemand, minW, resPrice)
		if prev, ok := b.lastSetPrice[st.ID]; ok && prev == target {
			continue
		}
		b.acts = append(b.acts, core.Action{Kind: core.SetPrice, Store: st.ID, Price: target, Tag: "rm-price"})
		b.lastSetPrice[st.ID] = target
	}
}

func (b *bot) computeOptimalPrice(o *core.Obs, st core.MyStore, stock, availNext int, maxDemand float64, minW,
	resPrice int64) int64 {
	if availNext <= 0 {
		return resPrice
	}
	hasRival, best := rivalStatsForStore(o, st.ID)
	baseFrac := 0.50
	if hasRival {
		if st.Rating < 3.6 || st.Rating <= best+0.25 {
			baseFrac = 0.42
		} else {
			baseFrac = 0.47
		}
	}
	base := int64(math.Round(float64(resPrice) * baseFrac))
	floor := minW + 2
	if floor >= resPrice {
		floor = minW + 1
	}
	base = max(base, floor)
	if base >= resPrice {
		base = resPrice - 1
	}
	if maxDemand <= 0 {
		return base
	}
	isLast := b.ticksKnown() && b.ticks()-o.Tick == 1
	willing := int(math.Round(maxDemand * math.Max(0, 1.0-float64(base)/float64(resPrice))))
	if isLast {
		if willing < stock {
			liq := max(int64(math.Floor(float64(resPrice)*(1.0-float64(stock)/maxDemand))), minW+1)
			if liq < base {
				return liq
			}
		}
		return base
	}
	if willing > availNext {
		protect := max(int64(math.Ceil(float64(resPrice)*(1.0-float64(availNext)/maxDemand))), base)
		if protect >= resPrice {
			protect = resPrice - 1
		}
		return protect
	}
	return base
}

// estimateStoreMaxDemand: the store's rating share of each zone it serves (owned stores only) x 1.5.
func (b *bot) estimateStoreMaxDemand(o *core.Obs, st core.MyStore) float64 {
	var total float64
	for i := range o.Zones {
		z := &o.Zones[i]
		var sum float64
		in := false
		for _, id := range zoneMembers(o, z) {
			if id == st.ID {
				in = true
			}
			if s := storeByID(o, id); s != nil && s.Owner != "" {
				r := s.Rating
				if id == st.ID {
					r = st.Rating
				}
				sum += r
			}
		}
		if !in || sum <= 0 {
			continue
		}
		cust := math.Round(float64(z.Population) * st.Rating / sum)
		total += math.Round(cust * b.p.DemandPerCustomer)
	}
	return total
}

func rivalStatsForStore(o *core.Obs, sid int64) (hasRival bool, best float64) {
	for i := range o.Zones {
		z := &o.Zones[i]
		members := zoneMembers(o, z)
		if !containsID(members, sid) {
			continue
		}
		for _, id := range members {
			if s := storeByID(o, id); s != nil && s.Owner != "" && s.Owner != o.Me {
				hasRival = true
				if s.Rating > best {
					best = s.Rating
				}
			}
		}
	}
	return hasRival, best
}
