package live

import (
	"regexp"
	"sort"
	"strconv"
	"strings"

	"hackitall/bot/internal/client"
	"hackitall/bot/internal/core"
)

// World is everything the driver knows about the game, built from REST reads and SSE events.
// It is owned by the driver's loop goroutine; Obs() hands a fresh copy to the strategy.
type World struct {
	Me      string
	Phase   core.Phase
	Tick    int64
	Balance int64
	Set     core.Settings

	zones      map[int64]*core.Zone
	zoneByName map[string]int64
	stores     map[int64]*core.Store
	storeByNm  map[string]int64
	suppliers  []core.Supplier
	teams      map[string]*core.Team
	teamOrder  []string

	mine      map[int64]*core.MyStore
	contracts map[int64]*core.Contract
	ended     map[int64]bool // EXPIRED/CANCELLED ids: never resurrect them

	rounds map[int64]*core.Round
	closed []int64 // round ids in closing order

	// An accepted Sign becomes a provisional contract (negative id) until the contracts event shows the real
	// one; a real contract that shows up before its Sign's response waits in unclaimed. Both by contract terms.
	provisional map[string][]int64
	unclaimed   map[string][]int64
	nextProv    int64
	tags        map[int64]string
}

func NewWorld() *World {
	return &World{
		Phase:       core.Lobby,
		zones:       map[int64]*core.Zone{},
		zoneByName:  map[string]int64{},
		stores:      map[int64]*core.Store{},
		storeByNm:   map[string]int64{},
		teams:       map[string]*core.Team{},
		mine:        map[int64]*core.MyStore{},
		contracts:   map[int64]*core.Contract{},
		ended:       map[int64]bool{},
		rounds:      map[int64]*core.Round{},
		provisional: map[string][]int64{},
		unclaimed:   map[string][]int64{},
		tags:        map[int64]string{},
	}
}

func phaseOf(s string) core.Phase {
	switch strings.ToUpper(s) {
	case "AUCTION":
		return core.Auction
	case "PLAYING":
		return core.Playing
	case "FINISHED":
		return core.Finished
	}
	return core.Lobby
}

// ---------------------------------------------------------------- REST

func (w *World) ApplyMe(m *client.TeamInfo) {
	w.Me = m.TeamName
	w.Balance = m.Balance
}

func (w *World) ApplyGameState(g *client.GameState) {
	w.Phase = phaseOf(g.Phase)
	if g.Tick > w.Tick || w.Phase != core.Playing {
		w.Tick = g.Tick
	}
	if a := g.AuctionSettings; a != nil {
		w.Set.StartingBalance = a.StartingBalance
		w.Set.RoundSeconds = a.RoundDurationSeconds
		w.Set.BidCooldownMs = a.BidCooldownMs
		w.Set.PollIntervalMs = a.PollIntervalMs
		w.Set.MaxStores = a.MaxStoresPerTeam
		w.Set.MinBid, w.Set.MaxBid = a.MinBid, a.MaxBid
	}
	members, haveIDs := map[int64][]int64{}, false // store -> zones, from zones[].storeIds
	for _, z := range g.Zones {
		zz := w.zone(z.Id)
		zz.Name, zz.Population = z.Name, z.Population
		w.zoneByName[z.Name] = z.Id
		if z.StoreIds == nil {
			continue
		}
		haveIDs = true
		zz.Stores = append(zz.Stores[:0], z.StoreIds...)
		sort.Slice(zz.Stores, func(i, j int) bool { return zz.Stores[i] < zz.Stores[j] })
		for _, sid := range z.StoreIds {
			members[sid] = append(members[sid], z.Id)
		}
	}
	if haveIDs {
		// The server lists every zone with its stores: a store in none of them has no zones.
		for _, s := range g.Stores {
			if _, ok := members[s.Id]; !ok {
				members[s.Id] = []int64{}
			}
		}
		for sid, zs := range members {
			st := w.store(sid)
			sort.Slice(zs, func(i, j int) bool { return zs[i] < zs[j] })
			st.Zones, st.ZonesKnown = zs, true
		}
	}
	for _, s := range g.Stores {
		st := w.store(s.Id)
		st.Name, st.Rating, st.Owner = s.Name, s.Rating, s.Owner
		w.storeByNm[s.Name] = s.Id
		if s.Pricing != nil {
			if p, ok := producePrice(*s.Pricing); ok {
				if s.Owner == w.Me && w.Me != "" {
					w.myStore(s.Id).Price = p
				} else {
					st.PublicPrice = p
				}
			}
		}
	}
	w.syncMine()
}

func (w *World) ApplyStore(d *client.StoreDetail) {
	st := w.store(d.Id)
	st.Name, st.Rating, st.Owner = d.Name, d.Rating, d.Owner
	if d.ShelfCapacity > 0 {
		st.Shelf = d.ShelfCapacity
	}
	if d.Name != "" {
		w.storeByNm[d.Name] = d.Id
	}
	if d.Owner == w.Me && w.Me != "" {
		ms := w.myStore(d.Id)
		ms.Shelf, ms.Rating = st.Shelf, d.Rating
		if d.Inventory != nil {
			ms.Stock = stockOf(*d.Inventory)
		}
		if d.Pricing != nil {
			if p, ok := producePrice(*d.Pricing); ok {
				ms.Price = p
			}
		}
	} else if d.Pricing != nil {
		if p, ok := producePrice(*d.Pricing); ok {
			st.PublicPrice = p
		}
	}
}

func (w *World) ApplySuppliers(ss []client.Supplier) {
	w.suppliers = w.suppliers[:0]
	for _, s := range ss {
		q := -1
		if s.QueuedQuantity != nil {
			q = int(*s.QueuedQuantity)
		}
		w.suppliers = append(w.suppliers, core.Supplier{ID: s.Id, Name: s.Name, Price: s.PricePerUnit,
			Capacity: s.CapacityPerTick, Used: s.UsedCapacity, Queued: q})
	}
}

func (w *World) ApplyLeaderboard(lb []client.LeaderboardEntry) {
	for _, e := range lb {
		t, ok := w.teams[e.TeamName]
		if !ok {
			t = &core.Team{Name: e.TeamName}
			w.teams[e.TeamName] = t
			w.teamOrder = append(w.teamOrder, e.TeamName)
		}
		t.Score, t.Balance, t.Revenue, t.Class = e.Score, e.Balance, e.TotalRevenue, e.ClassificationStatus
		if e.TeamName == w.Me {
			w.Balance = e.Balance
		}
	}
}

// ApplyMap reads store→zone membership from the renderer data, when the server has it.
func (w *World) ApplyMap(m *client.GameMap) {
	if m == nil || m.Data == nil {
		return
	}
	for _, s := range m.Data.Stores {
		id, ok := w.storeByNm[s.Name]
		if !ok {
			continue
		}
		st := w.store(id)
		if s.ShelfCapacity > 0 && st.Shelf == 0 {
			st.Shelf = s.ShelfCapacity
		}
		w.setZonesByName(id, s.Zones, true)
	}
}

// ---------------------------------------------------------------- SSE

// ApplyTick returns true when the tick number moved forward.
func (w *World) ApplyTick(t *client.TickEvent) bool {
	w.Phase = phaseOf(t.Phase)
	w.ApplyLeaderboard(t.Leaderboard)
	moved := t.Tick > w.Tick
	if t.Tick >= w.Tick {
		w.Tick = t.Tick
	}
	return moved
}

// ApplyAuction updates the round; it returns the round.
func (w *World) ApplyAuction(a *client.AuctionEvent, nowMs int64) *core.Round {
	if w.Phase == core.Lobby {
		w.Phase = core.Auction
	}
	r, ok := w.rounds[a.RoundId]
	if !ok {
		r = &core.Round{ID: a.RoundId}
		w.rounds[a.RoundId] = r
	}
	if id, ok := w.storeByNm[a.StoreName]; ok {
		r.StoreID = id
		st := w.store(id)
		if a.ShelfCapacity > 0 {
			st.Shelf = a.ShelfCapacity
		}
		if len(a.ZoneNames) > 0 {
			w.setZonesByName(id, a.ZoneNames, false)
		}
	}
	r.HighBid, r.Leader, r.EndsAtMs = a.CurrentHighBid, a.CurrentLeader, a.EndsAtEpochMs
	wasOpen := r.Open
	r.Open = strings.EqualFold(a.Status, "OPEN")
	if !r.Open {
		if r.Outcome == "" || wasOpen {
			r.Outcome = a.WinOutcome
			switch a.WinOutcome {
			case "HIGH_BIDDER":
				r.Winner, r.PricePaid = a.CurrentLeader, a.CurrentHighBid
			case "FALLBACK":
				// Someone with a lower bid won: the owner comes from /game/state or zone-stats.
			default:
				r.Winner = ""
			}
			if !containsID(w.closed, r.ID) {
				w.closed = append(w.closed, r.ID)
			}
		}
		if r.Winner != "" && r.StoreID != 0 {
			w.store(r.StoreID).Owner = r.Winner
			w.syncMine()
		}
	}
	open := 0
	for _, rr := range w.rounds {
		if rr.Open {
			open++
		}
	}
	if open > 1 {
		w.Set.Parallel = true
	}
	return r
}

func (w *World) OpenRounds() int {
	n := 0
	for _, r := range w.rounds {
		if r.Open {
			n++
		}
	}
	return n
}

// CloseAllRounds marks every open round closed (the auction is over).
func (w *World) CloseAllRounds() {
	for _, r := range w.rounds {
		r.Open = false
	}
}

// AuctionOver: every store of the map has had its round close while we watched, and none is open. The engine
// closes the last round and switches the game to PLAYING in the same poll transaction (SimulationEngine
// auctionTick: closeRound, then allRoundsClosed -> startGame), and sends the CLOSED event after that commit:
// the last round's CLOSED event is the start of PLAYING (card #104). False whenever in doubt (a round whose
// store we could not name, rounds missed before a restart, no store list yet): the caller then polls.
func (w *World) AuctionOver() bool {
	if len(w.stores) == 0 {
		return false
	}
	closed := map[int64]bool{}
	for _, r := range w.rounds {
		if r.Open {
			return false
		}
		if r.StoreID != 0 {
			closed[r.StoreID] = true
		}
	}
	for id := range w.stores {
		if !closed[id] {
			return false
		}
	}
	return true
}

// AuctionBalance is the starting balance minus the price of every round we won, the only spending before
// PLAYING; -1 when it cannot be known (no starting balance, or a FALLBACK round that may be ours: its price is
// not in the event).
func (w *World) AuctionBalance() int64 {
	if w.Set.StartingBalance <= 0 || w.Me == "" {
		return -1
	}
	b := w.Set.StartingBalance
	for _, r := range w.rounds {
		if r.Open {
			continue
		}
		if r.Outcome == "FALLBACK" && (r.Winner == "" || r.Winner == w.Me) {
			return -1
		}
		if r.Winner == w.Me {
			b -= r.PricePaid
		}
	}
	return b
}

// ClearSupplierLoad: no drill has any load when PLAYING starts (the auction start resets every supplier's used
// capacity and no contract can be signed before PLAYING), whatever an older read (e.g. in LOBBY, left over from
// the previous game) said.
func (w *World) ClearSupplierLoad() {
	for i := range w.suppliers {
		w.suppliers[i].Used = 0
		if w.suppliers[i].Queued > 0 {
			w.suppliers[i].Queued = 0
		}
	}
}

func (w *World) ApplyMarket(m *client.MarketEvent) {
	seen := map[int64]bool{}
	for _, s := range m.Stores {
		seen[s.StoreId] = true
		st := w.store(s.StoreId)
		st.Name, st.Rating, st.Owner = s.StoreName, s.Rating, w.Me
		if s.ShelfCapacity > 0 {
			st.Shelf = s.ShelfCapacity
		}
		if s.StoreName != "" {
			w.storeByNm[s.StoreName] = s.StoreId
		}
		ms := w.myStore(s.StoreId)
		ms.Shelf, ms.Rating = s.ShelfCapacity, s.Rating
		ms.Stock = stockOf(s.Inventory)
	}
	for id := range w.mine {
		if !seen[id] {
			delete(w.mine, id)
		}
	}
}

func (w *World) ApplyContracts(c *client.ContractsEvent) {
	for _, id := range c.Expired {
		w.ended[id] = true
		delete(w.contracts, id)
	}
	for _, id := range c.Cancelled {
		w.ended[id] = true
		delete(w.contracts, id)
	}
	live := map[int64]bool{}
	for _, cs := range c.Contracts {
		if w.ended[cs.ContractId] || (cs.Status != core.Queued && cs.Status != core.Active) {
			continue
		}
		live[cs.ContractId] = true
		k, ok := w.contracts[cs.ContractId]
		if !ok {
			k = &core.Contract{ID: cs.ContractId, Tag: w.tags[cs.ContractId]}
			w.contracts[cs.ContractId] = k
			if _, known := w.tags[cs.ContractId]; !known {
				key := termsKey(cs.SupplierId, cs.StoreId, cs.QuantityPerTick, cs.OfferedPrice, cs.DurationTicks)
				if q := w.provisional[key]; len(q) > 0 {
					// The contract of an accepted Sign: replace the provisional one, keep its tag.
					k.Tag = w.contracts[q[0]].Tag
					delete(w.contracts, q[0])
					w.provisional[key] = q[1:]
				} else {
					w.unclaimed[key] = append(w.unclaimed[key], cs.ContractId)
				}
				w.tags[cs.ContractId] = k.Tag
			}
		}
		k.SupplierID, k.StoreID, k.Qty, k.Price, k.Duration = cs.SupplierId, cs.StoreId, cs.QuantityPerTick, cs.OfferedPrice, cs.DurationTicks
		k.StartTick = -1
		if cs.StartTick != nil {
			k.StartTick = *cs.StartTick
		}
		k.EndTick, k.Status = cs.EndTick, cs.Status
	}
	// The event carries the full live list: anything missing is no longer live (provisional ones stay).
	for id, k := range w.contracts {
		if id > 0 && !live[id] {
			delete(w.contracts, id)
		}
		// A provisional contract the server never showed (missed event): gone after two ticks.
		if id < 0 && k.EndTick-int64(k.Duration) < w.Tick-1 {
			delete(w.contracts, id)
			key := termsKey(k.SupplierID, k.StoreID, k.Qty, k.Price, k.Duration)
			w.provisional[key] = removeID(w.provisional[key], id)
		}
	}
}

func (w *World) ApplyZoneStats(z *client.ZoneStatsEvent) {
	members := map[int64][]int64{} // store -> zones
	for _, zs := range z.Zones {
		zz := w.zone(zs.ZoneId)
		zz.Name, zz.Population = zs.ZoneName, zs.Population
		w.zoneByName[zs.ZoneName] = zs.ZoneId
		zz.Stores = zz.Stores[:0]
		for _, s := range zs.Stores {
			st := w.store(s.StoreId)
			st.Name, st.Rating, st.Owner = s.StoreName, s.Rating, s.OwnerTeam
			w.storeByNm[s.StoreName] = s.StoreId
			zz.Stores = append(zz.Stores, s.StoreId)
			members[s.StoreId] = append(members[s.StoreId], zs.ZoneId)
		}
	}
	for sid, zs := range members {
		st := w.store(sid)
		sort.Slice(zs, func(i, j int) bool { return zs[i] < zs[j] })
		st.Zones, st.ZonesKnown = zs, true
	}
	w.syncMine()
}

// ---------------------------------------------------------------- actions

// NoteAccepted makes the private state include an accepted action, as the simulator does: a Sign is paid
// now and its contract is live (QUEUED) at once. It returns the contract id when the server's contracts
// event already showed it (0 otherwise: it will replace a provisional contract when it arrives).
func (w *World) NoteAccepted(a core.Action) (contractID int64) {
	switch a.Kind {
	case core.SetPrice:
		if ms, ok := w.mine[a.Store]; ok {
			ms.Price = a.Price
		}
	case core.Sign:
		w.Balance -= a.Price * int64(a.Qty) * int64(a.Dur)
		key := termsKey(a.Supplier, a.Store, a.Qty, a.Price, a.Dur)
		if q := w.unclaimed[key]; len(q) > 0 {
			id := q[0]
			w.unclaimed[key] = q[1:]
			w.tags[id] = a.Tag
			if c, ok := w.contracts[id]; ok {
				c.Tag = a.Tag
			}
			return id
		}
		w.nextProv--
		id := w.nextProv
		w.contracts[id] = &core.Contract{ID: id, SupplierID: a.Supplier, StoreID: a.Store, Qty: a.Qty, Price: a.Price,
			Duration: a.Dur, StartTick: -1, EndTick: w.Tick + int64(a.Dur), Status: core.Queued, Tag: a.Tag}
		w.provisional[key] = append(w.provisional[key], id)
	case core.Cancel:
		delete(w.contracts, a.Contract)
		w.ended[a.Contract] = true
	}
	return 0
}

// ---------------------------------------------------------------- Obs

func (w *World) Obs(why core.Why, nowMs int64, results []core.Result) *core.Obs {
	o := &core.Obs{Why: why, Phase: w.Phase, Tick: w.Tick, NowMs: nowMs, Me: w.Me, Balance: w.Balance,
		Set: w.Set, Results: results}
	for _, id := range sortedKeys(w.zones) {
		z := *w.zones[id]
		z.Stores = append([]int64(nil), z.Stores...)
		o.Zones = append(o.Zones, z)
	}
	owned := map[string]int{}
	for _, id := range sortedKeys(w.stores) {
		s := *w.stores[id]
		s.Zones = append([]int64(nil), s.Zones...)
		o.Stores = append(o.Stores, s)
		if s.Owner != "" {
			owned[s.Owner]++
		}
	}
	o.Suppliers = append([]core.Supplier(nil), w.suppliers...)
	for _, name := range w.teamOrder {
		t := *w.teams[name]
		t.Stores = owned[name]
		o.Teams = append(o.Teams, t)
	}
	for _, id := range sortedKeys(w.mine) {
		o.Mine = append(o.Mine, *w.mine[id])
	}
	for _, id := range sortedKeys(w.contracts) {
		o.Contracts = append(o.Contracts, *w.contracts[id])
	}
	for _, id := range sortedKeys(w.rounds) {
		if r := w.rounds[id]; r.Open {
			o.Open = append(o.Open, *r)
		}
	}
	for _, id := range w.closed {
		if r := w.rounds[id]; !r.Open {
			o.Closed = append(o.Closed, *r)
		}
	}
	return o
}

// MyStoreIDs lists the stores we own, by id.
func (w *World) MyStoreIDs() []int64 {
	var ids []int64
	for _, id := range sortedKeys(w.stores) {
		if w.stores[id].Owner == w.Me && w.Me != "" {
			ids = append(ids, id)
		}
	}
	return ids
}

func (w *World) StoreIDs() []int64 { return sortedKeys(w.stores) }

func (w *World) ShelfKnown(id int64) bool {
	s, ok := w.stores[id]
	return ok && s.Shelf > 0
}

// ---------------------------------------------------------------- helpers

func (w *World) zone(id int64) *core.Zone {
	z, ok := w.zones[id]
	if !ok {
		z = &core.Zone{ID: id}
		w.zones[id] = z
	}
	return z
}

func (w *World) store(id int64) *core.Store {
	s, ok := w.stores[id]
	if !ok {
		s = &core.Store{ID: id, PublicPrice: -1}
		w.stores[id] = s
	}
	return s
}

func (w *World) myStore(id int64) *core.MyStore {
	m, ok := w.mine[id]
	if !ok {
		m = &core.MyStore{ID: id, Price: -1}
		if s, ok := w.stores[id]; ok {
			m.Shelf, m.Rating = s.Shelf, s.Rating
		}
		w.mine[id] = m
	}
	return m
}

// syncMine makes Mine follow store ownership (a store we just won appears with Price -1).
func (w *World) syncMine() {
	if w.Me == "" {
		return
	}
	for id, s := range w.stores {
		if s.Owner == w.Me {
			m := w.myStore(id)
			if m.Shelf == 0 {
				m.Shelf = s.Shelf
			}
			if m.Rating == 0 {
				m.Rating = s.Rating
			}
		} else if _, ok := w.mine[id]; ok && s.Owner != "" {
			delete(w.mine, id)
		}
	}
}

func (w *World) setZonesByName(storeID int64, names []string, complete bool) {
	st := w.store(storeID)
	if st.ZonesKnown && !complete {
		return
	}
	var ids []int64
	for _, n := range names {
		zid, ok := w.zoneByName[n]
		if !ok {
			continue
		}
		ids = append(ids, zid)
		z := w.zone(zid)
		if !containsID(z.Stores, storeID) {
			z.Stores = append(z.Stores, storeID)
			sort.Slice(z.Stores, func(i, j int) bool { return z.Stores[i] < z.Stores[j] })
		}
	}
	if len(ids) == 0 {
		return
	}
	sort.Slice(ids, func(i, j int) bool { return ids[i] < ids[j] })
	st.Zones = ids
	st.ZonesKnown = len(ids) == len(names)
}

func producePrice(ps []client.PriceEntry) (int64, bool) {
	for _, p := range ps {
		if p.ProductCategory == "" || strings.EqualFold(p.ProductCategory, "PRODUCE") {
			return p.Price, true
		}
	}
	if len(ps) > 0 {
		return ps[0].Price, true
	}
	return 0, false
}

func stockOf(inv []client.InventoryItem) int {
	n := 0
	for _, i := range inv {
		n += i.Quantity
	}
	return n
}

func termsKey(sup, store int64, qty int, price int64, dur int) string {
	return strconv.FormatInt(sup, 10) + "/" + strconv.FormatInt(store, 10) + "/" + strconv.Itoa(qty) + "/" +
		strconv.FormatInt(price, 10) + "/" + strconv.Itoa(dur)
}

func removeID(xs []int64, x int64) []int64 {
	out := xs[:0]
	for _, v := range xs {
		if v != x {
			out = append(out, v)
		}
	}
	return out
}

func containsID(xs []int64, x int64) bool {
	for _, v := range xs {
		if v == x {
			return true
		}
	}
	return false
}

func sortedKeys[V any](m map[int64]V) []int64 {
	ks := make([]int64, 0, len(m))
	for k := range m {
		ks = append(ks, k)
	}
	sort.Slice(ks, func(i, j int) bool { return ks[i] < ks[j] })
	return ks
}

var durLimitRE = regexp.MustCompile(`(?i)limit of (\d+) ticks`)

// ParseDurationLimit extracts N from the server's "Contract duration must not exceed the limit of N ticks".
func ParseDurationLimit(msg string) (int, bool) {
	m := durLimitRE.FindStringSubmatch(msg)
	if m == nil {
		return 0, false
	}
	n, err := strconv.Atoi(m[1])
	return n, err == nil && n > 0
}
