package main

import (
	"encoding/json"
	"regexp"
	"sort"
	"strconv"
	"strings"

	"hackitall/bot/internal/core"
	"hackitall/bot/internal/scoutlog"
)

// world is what the scout knows, built from the stream and the REST snapshots; obs() turns it into the
// core.Obs the decoy reads. Every parse is tolerant: a payload that does not decode is ignored (it is in the
// log anyway).
type world struct {
	me       string
	game     string
	phase    core.Phase
	tick     int64
	set      core.Settings
	balance  int64
	sawPlay  bool
	finished bool

	stores     map[int64]*core.Store
	storeByNm  map[string]int64
	zones      map[int64]*core.Zone
	zoneByNm   map[string]int64
	suppliers  []core.Supplier
	teams      []core.Team
	mine       map[int64]*core.MyStore
	myPrice    map[int64]int64
	contracts  []core.Contract
	rounds     map[int64]*core.Round
	closed     []core.Round
	closedSeen map[int64]bool
	category   string
	tier       string
	zoneNames  map[int64][]string // store -> zone names from auction events (older servers send no storeIds)
}

func newWorld() *world {
	return &world{phase: core.Lobby, stores: map[int64]*core.Store{}, storeByNm: map[string]int64{},
		zones: map[int64]*core.Zone{}, zoneByNm: map[string]int64{}, mine: map[int64]*core.MyStore{},
		myPrice: map[int64]int64{}, rounds: map[int64]*core.Round{}, closedSeen: map[int64]bool{},
		zoneNames: map[int64][]string{}}
}

// newGame keeps the identity and the map but forgets everything about the previous game.
func (w *world) newGame() {
	nw := newWorld()
	nw.me = w.me
	*w = *nw
}

func (w *world) store(id int64) *core.Store {
	s, ok := w.stores[id]
	if !ok {
		s = &core.Store{ID: id, PublicPrice: -1}
		w.stores[id] = s
	}
	return s
}

func (w *world) zone(id int64) *core.Zone {
	z, ok := w.zones[id]
	if !ok {
		z = &core.Zone{ID: id}
		w.zones[id] = z
	}
	return z
}

func phaseOf(s string) (core.Phase, bool) {
	switch p := core.Phase(strings.ToUpper(s)); p {
	case core.Lobby, core.Auction, core.Playing, core.Finished:
		return p, true
	}
	return "", false
}

func (w *world) setPhase(p core.Phase) {
	w.phase = p
	if p == core.Playing {
		w.sawPlay = true
	}
	if p == core.Finished {
		w.finished = true
	}
}

// ---- stream events ----

func (w *world) onTick(data []byte) bool {
	var t scoutlog.Tick
	if json.Unmarshal(data, &t) != nil {
		return false
	}
	if p, ok := phaseOf(t.Phase); ok {
		w.setPhase(p)
	}
	if t.Tick > w.tick || w.phase == core.Playing {
		w.tick = t.Tick
	}
	if len(t.Leaderboard) > 0 {
		w.setStandings(t.Leaderboard)
	}
	return true
}

func (w *world) setStandings(ss []scoutlog.Standing) {
	stores := map[string]int{}
	for _, s := range w.stores {
		if s.Owner != "" {
			stores[s.Owner]++
		}
	}
	w.teams = w.teams[:0]
	for _, s := range ss {
		w.teams = append(w.teams, core.Team{Name: s.TeamName, Score: s.Score, Balance: s.Balance,
			Revenue: s.TotalRevenue, Stores: stores[s.TeamName], Class: s.Classification})
		if s.TeamName == w.me && w.me != "" {
			w.balance = s.Balance
		}
	}
}

// onAuction returns the round and whether it just closed.
func (w *world) onAuction(data []byte) (*core.Round, bool) {
	var a scoutlog.Auction
	if json.Unmarshal(data, &a) != nil || a.RoundID == 0 {
		return nil, false
	}
	if w.phase == core.Lobby || w.phase == core.Finished {
		w.setPhase(core.Auction)
	}
	sid, ok := w.storeByNm[a.StoreName]
	if !ok {
		sid = -a.RoundID // unknown store name (yet): a stand-in id until /game/state names it
		s := w.store(sid)
		s.Name = a.StoreName
		w.storeByNm[a.StoreName] = sid
	}
	s := w.store(sid)
	if a.ShelfCapacity > 0 {
		s.Shelf = a.ShelfCapacity
	}
	if len(a.ZoneNames) > 0 {
		w.zoneNames[sid] = append([]string(nil), a.ZoneNames...)
		w.setZonesByName(sid)
	}
	r, ok := w.rounds[a.RoundID]
	if !ok {
		r = &core.Round{ID: a.RoundID}
		w.rounds[a.RoundID] = r
	}
	r.StoreID, r.HighBid, r.Leader, r.EndsAtMs = sid, a.HighBid, a.Leader, a.EndsAtMs
	closedNow := false
	if strings.EqualFold(a.Status, "CLOSED") {
		r.Open = false
		r.Outcome = a.WinOutcome
		if a.WinOutcome == "HIGH_BIDDER" {
			r.Winner, r.PricePaid = a.Leader, a.HighBid
			s.Owner = a.Leader
		}
		if !w.closedSeen[r.ID] {
			w.closedSeen[r.ID] = true
			w.closed = append(w.closed, *r)
			closedNow = true
		}
		if sid > 0 {
			w.syncMine()
		}
	} else {
		r.Open = true
	}
	return r, closedNow
}

func (w *world) onZoneStats(data []byte) bool {
	var z scoutlog.ZoneStats
	if json.Unmarshal(data, &z) != nil {
		return false
	}
	member := map[int64][]int64{}
	for _, zs := range z.Zones {
		zn := w.zone(zs.ZoneID)
		zn.Name, zn.Population = zs.ZoneName, zs.Population
		w.zoneByNm[zs.ZoneName] = zs.ZoneID
		zn.Stores = zn.Stores[:0]
		for _, st := range zs.Stores {
			w.adopt(st.StoreName, st.StoreID)
			zn.Stores = append(zn.Stores, st.StoreID)
			s := w.store(st.StoreID)
			s.Name, s.Rating, s.Owner = st.StoreName, st.Rating, st.OwnerTeam
			w.storeByNm[st.StoreName] = st.StoreID
			member[st.StoreID] = append(member[st.StoreID], zs.ZoneID)
		}
	}
	for id, zs := range member {
		s := w.store(id)
		s.Zones, s.ZonesKnown = zs, true
	}
	w.resolveZoneNames()
	w.syncMine()
	return true
}

// adopt moves a stand-in store (a negative id made up from an auction event before the store's id was known)
// to its real id.
func (w *world) adopt(name string, id int64) {
	old, ok := w.storeByNm[name]
	if !ok || old >= 0 || id <= 0 {
		return
	}
	if tmp, ok := w.stores[old]; ok {
		real := w.store(id)
		if real.Shelf == 0 {
			real.Shelf = tmp.Shelf
		}
		if real.Name == "" {
			real.Name = tmp.Name
		}
		delete(w.stores, old)
	}
	if zn, ok := w.zoneNames[old]; ok {
		w.zoneNames[id] = zn
		delete(w.zoneNames, old)
	}
	for _, r := range w.rounds {
		if r.StoreID == old {
			r.StoreID = id
		}
	}
	for i := range w.closed {
		if w.closed[i].StoreID == old {
			w.closed[i].StoreID = id
		}
	}
	for _, z := range w.zones {
		for i, sid := range z.Stores {
			if sid == old {
				z.Stores[i] = id
			}
		}
	}
	w.storeByNm[name] = id
}

// setZonesByName gives a store the zones its auction event named, when /game/state had no storeIds (older
// servers) and zone-stats has not listed it yet. It never overrides membership from a complete source.
func (w *world) setZonesByName(id int64) {
	s := w.store(id)
	names := w.zoneNames[id]
	if s.ZonesKnown || len(names) == 0 {
		return
	}
	var ids []int64
	for _, n := range names {
		zid, ok := w.zoneByNm[n]
		if !ok {
			continue
		}
		ids = append(ids, zid)
		z := w.zone(zid)
		if !containsID(z.Stores, id) {
			z.Stores = append(z.Stores, id)
		}
	}
	if len(ids) == 0 {
		return
	}
	sort.Slice(ids, func(i, j int) bool { return ids[i] < ids[j] })
	s.Zones = ids
	s.ZonesKnown = len(ids) == len(names)
}

func (w *world) resolveZoneNames() {
	for id := range w.zoneNames {
		w.setZonesByName(id)
	}
}

func containsID(xs []int64, x int64) bool {
	for _, v := range xs {
		if v == x {
			return true
		}
	}
	return false
}

func (w *world) onMarket(data []byte) bool {
	var m scoutlog.Market
	if json.Unmarshal(data, &m) != nil {
		return false
	}
	seen := map[int64]bool{}
	for _, s := range m.Stores {
		seen[s.StoreID] = true
		ms, ok := w.mine[s.StoreID]
		if !ok {
			ms = &core.MyStore{ID: s.StoreID, Price: -1}
			w.mine[s.StoreID] = ms
		}
		ms.Rating, ms.Shelf, ms.Stock = s.Rating, s.ShelfCapacity, s.UsedShelfSpace
		if p, ok := w.myPrice[s.StoreID]; ok {
			ms.Price = p
		}
		st := w.store(s.StoreID)
		st.Name, st.Owner = s.StoreName, w.me
		if s.ShelfCapacity > 0 {
			st.Shelf = s.ShelfCapacity
		}
		w.storeByNm[s.StoreName] = s.StoreID
	}
	for id := range w.mine {
		if !seen[id] {
			delete(w.mine, id)
		}
	}
	w.syncMine()
	return true
}

// syncMine adds the stores the public data says we own (won in the auction: the market event only comes in
// PLAYING) to our stores, and drops stores someone else owns.
func (w *world) syncMine() {
	if w.me == "" {
		return
	}
	for id, s := range w.stores {
		if id <= 0 {
			continue
		}
		if s.Owner == w.me {
			if _, ok := w.mine[id]; !ok {
				m := &core.MyStore{ID: id, Shelf: s.Shelf, Rating: s.Rating, Price: -1}
				if p, ok := w.myPrice[id]; ok {
					m.Price = p
				}
				w.mine[id] = m
			}
		} else if s.Owner != "" {
			delete(w.mine, id)
		}
	}
}

func (w *world) onContracts(data []byte) bool {
	var c scoutlog.Contracts
	if json.Unmarshal(data, &c) != nil {
		return false
	}
	w.contracts = w.contracts[:0]
	for _, k := range c.Contracts {
		start := int64(-1)
		if k.StartTick != nil {
			start = *k.StartTick
		}
		w.contracts = append(w.contracts, core.Contract{ID: k.ContractID, SupplierID: k.SupplierID, StoreID: k.StoreID,
			Qty: k.QuantityPerTick, Price: k.OfferedPrice, Duration: k.DurationTicks, StartTick: start, EndTick: k.EndTick,
			Status: strings.ToUpper(k.Status)})
	}
	return true
}

// ---- REST snapshots ----

func (w *world) onState(data []byte) bool {
	var st scoutlog.State
	if json.Unmarshal(data, &st) != nil {
		return false
	}
	if st.GameName != "" && st.GameName != w.game {
		w.game = st.GameName
	}
	if p, ok := phaseOf(st.Phase); ok && p != w.phase {
		// The stream is the faster source; only take the snapshot's phase when it moves forward or a new game began.
		if order(p) > order(w.phase) || (w.phase == core.Finished && p != core.Finished) {
			w.setPhase(p)
		}
	}
	if a := st.AuctionSettings; a != nil {
		w.set.StartingBalance, w.set.RoundSeconds, w.set.PollIntervalMs = a.StartingBalance, a.RoundDurationSeconds, a.PollIntervalMs
		w.set.BidCooldownMs, w.set.MaxStores, w.set.MinBid, w.set.MaxBid = a.BidCooldownMs, a.MaxStoresPerTeam, a.MinBid, a.MaxBid
	}
	for _, z := range st.Zones {
		zn := w.zone(z.ID)
		zn.Name, zn.Population = z.Name, z.Population
		w.zoneByNm[z.Name] = z.ID
		if z.StoreIDs != nil {
			zn.Stores = append(zn.Stores[:0], z.StoreIDs...)
		}
	}
	member := map[int64][]int64{}
	for _, z := range st.Zones {
		for _, id := range z.StoreIDs {
			member[id] = append(member[id], z.ID)
		}
	}
	for _, s := range st.Stores {
		w.adopt(s.Name, s.ID) // a stand-in from an auction event: move it
		x := w.store(s.ID)
		x.Name, x.Rating, x.Owner = s.Name, s.Rating, s.Owner
		w.storeByNm[s.Name] = s.ID
		if zs, ok := member[s.ID]; ok {
			x.Zones, x.ZonesKnown = zs, true
		}
		if s.Pricing != nil && len(*s.Pricing) > 0 {
			p := (*s.Pricing)[0].Price
			if s.Owner == w.me && w.me != "" {
				w.myPrice[s.ID] = p
				if m, ok := w.mine[s.ID]; ok {
					m.Price = p
				}
			} else {
				x.PublicPrice = p
			}
		}
	}
	w.resolveZoneNames()
	w.syncMine()
	// FALLBACK rounds: the owner tells who won.
	for i := range w.closed {
		c := &w.closed[i]
		if c.Winner == "" && c.Outcome == "FALLBACK" {
			if s, ok := w.stores[c.StoreID]; ok && s.Owner != "" {
				c.Winner = s.Owner
			}
		}
	}
	return true
}

func order(p core.Phase) int {
	switch p {
	case core.Lobby:
		return 0
	case core.Auction:
		return 1
	case core.Playing:
		return 2
	case core.Finished:
		return 3
	}
	return -1
}

func (w *world) onSuppliers(data []byte) bool {
	var ss []scoutlog.Supplier
	if json.Unmarshal(data, &ss) != nil {
		return false
	}
	w.suppliers = w.suppliers[:0]
	capBy := map[[2]string]int{}
	for _, s := range ss {
		q := -1
		if s.QueuedQuantity != nil {
			q = int(*s.QueuedQuantity)
		}
		w.suppliers = append(w.suppliers, core.Supplier{ID: s.ID, Name: s.Name, Price: s.PricePerUnit,
			Capacity: s.CapacityPerTick, Used: s.UsedCapacity, Queued: q})
		if s.ProductCategory != "" && s.QualityTier != "" {
			capBy[[2]string{s.ProductCategory, s.QualityTier}] += max(1, s.CapacityPerTick)
		}
	}
	best, bestCap := [2]string{}, -1
	for k, c := range capBy {
		if c > bestCap || (c == bestCap && k[0]+k[1] < best[0]+best[1]) {
			best, bestCap = k, c
		}
	}
	if bestCap > 0 {
		w.category, w.tier = best[0], best[1]
	}
	return true
}

func (w *world) onLeaderboard(data []byte) bool {
	var ss []scoutlog.Standing
	if json.Unmarshal(data, &ss) != nil {
		return false
	}
	w.setStandings(ss)
	return true
}

func (w *world) onStoreDetail(data []byte) bool {
	var d scoutlog.StoreDetail
	if json.Unmarshal(data, &d) != nil || d.ID == 0 {
		return false
	}
	w.adopt(d.Name, d.ID)
	s := w.store(d.ID)
	s.Name, s.Rating, s.Owner = d.Name, d.Rating, d.Owner
	w.storeByNm[d.Name] = d.ID
	if d.ShelfCapacity > 0 {
		s.Shelf = d.ShelfCapacity
	}
	return true
}

func (w *world) onMe(data []byte) bool {
	var m scoutlog.TeamMe
	if json.Unmarshal(data, &m) != nil || m.TeamName == "" {
		return false
	}
	w.me = m.TeamName
	if w.balance == 0 {
		w.balance = m.Balance
	}
	return true
}

// ---- the decoy's view ----

func (w *world) obs(why core.Why, nowMs int64, results []core.Result) *core.Obs {
	o := &core.Obs{Why: why, Phase: w.phase, Tick: w.tick, NowMs: nowMs, Me: w.me, Balance: w.balance, Set: w.set,
		Results: results}
	if o.Phase != core.Playing && o.Phase != core.Finished {
		o.Tick = 0
	}
	zids := make([]int64, 0, len(w.zones))
	for id := range w.zones {
		zids = append(zids, id)
	}
	sort.Slice(zids, func(i, j int) bool { return zids[i] < zids[j] })
	for _, id := range zids {
		z := *w.zones[id]
		z.Stores = append([]int64(nil), z.Stores...)
		o.Zones = append(o.Zones, z)
	}
	sids := make([]int64, 0, len(w.stores))
	for id := range w.stores {
		sids = append(sids, id)
	}
	sort.Slice(sids, func(i, j int) bool { return sids[i] < sids[j] })
	for _, id := range sids {
		s := *w.stores[id]
		s.Zones = append([]int64(nil), s.Zones...)
		o.Stores = append(o.Stores, s)
	}
	o.Suppliers = append(o.Suppliers, w.suppliers...)
	o.Teams = append(o.Teams, w.teams...)
	mids := make([]int64, 0, len(w.mine))
	for id := range w.mine {
		mids = append(mids, id)
	}
	sort.Slice(mids, func(i, j int) bool { return mids[i] < mids[j] })
	for _, id := range mids {
		o.Mine = append(o.Mine, *w.mine[id])
	}
	o.Contracts = append(o.Contracts, w.contracts...)
	rids := make([]int64, 0, len(w.rounds))
	for id, r := range w.rounds {
		if r.Open {
			rids = append(rids, id)
		}
	}
	sort.Slice(rids, func(i, j int) bool { return rids[i] < rids[j] })
	for _, id := range rids {
		o.Open = append(o.Open, *w.rounds[id])
	}
	if len(o.Open) > 1 {
		o.Set.Parallel = true
	}
	o.Closed = append(o.Closed, w.closed...)
	return o
}

// ---- action results ----

var durLimitRE = regexp.MustCompile(`(?i)limit of (\d+) ticks`)

// toResult turns a write's HTTP outcome into the decoy's core.Result.
func toResult(a core.Action, status int, body []byte, err error) core.Result {
	r := core.Result{Action: a, OK: err == nil && status >= 200 && status < 300}
	if r.OK {
		return r
	}
	if status == 0 {
		r.Code = "NETWORK"
		if err != nil {
			r.Msg = err.Error()
		}
		return r
	}
	var e struct {
		Code         string            `json:"code"`
		Error        string            `json:"error"`
		Errors       map[string]string `json:"errors"`
		RetryAfterMs int64             `json:"retryAfterMs"`
	}
	_ = json.Unmarshal(body, &e)
	r.Code, r.Msg = e.Code, e.Error
	if r.Msg == "" {
		for k, v := range e.Errors {
			r.Msg += k + ": " + v + "; "
		}
	}
	if status == 429 && r.Code != "CONTRACT_LIMIT" {
		r.Code, r.RetryMs = "RATE_LIMITED", e.RetryAfterMs
		if r.RetryMs <= 0 {
			r.RetryMs = 1000
		}
	}
	if m := durLimitRE.FindStringSubmatch(r.Msg); m != nil {
		if n, err := strconv.Atoi(m[1]); err == nil && n > 0 {
			r.Code, r.Limit = "DURATION_LIMIT", n
		}
	}
	if r.Code == "" {
		low := strings.ToLower(r.Msg)
		switch {
		case strings.Contains(low, "insufficient"):
			r.Code = "INSUFFICIENT_FUNDS"
		default:
			r.Code = "HTTP_" + strconv.Itoa(status)
		}
	}
	return r
}
