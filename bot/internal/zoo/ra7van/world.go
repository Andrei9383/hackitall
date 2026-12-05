package ra7van

import (
	"sort"

	"hackitall/bot/internal/core"
)

// state.py: the World, rebuilt from each Obs (their SSE/REST snapshots) plus the per-tick histories.

type store struct {
	id     int64
	shelf  int
	zones  []int64
	rating float64
	owner  string
}

type zone struct {
	id     int64
	pop    int
	stores []int64
}

type lbSnap struct{ score, balance, revenue int64 }

type world struct {
	me       string
	tick     int64
	stores   map[int64]*store
	storeIDs []int64 // sorted
	zones    map[int64]*zone
	zoneIDs  []int64 // sorted
	sups     []core.Supplier
	teams    []core.Team
	balance  int64
	set      core.Settings

	myPrices   map[int64]int64
	priceHist  map[int64]map[int64]int64
	invHist    map[int64]map[int64]int
	ratingHist map[int64]map[int64]float64
	lbHist     map[int64]map[string]lbSnap
	mine       map[int64]core.MyStore
	contracts  []core.Contract // live (QUEUED, ACTIVE)
	closed     []core.Round
	closedSet  map[int64]bool // store ids of closed rounds

	learnRoundZones bool // CodeV2 (state.learn_store_zones @4847a8f): a store's zones from its auction round too
}

func newWorld() *world {
	return &world{stores: map[int64]*store{}, zones: map[int64]*zone{}, myPrices: map[int64]int64{},
		priceHist: map[int64]map[int64]int64{}, invHist: map[int64]map[int64]int{},
		ratingHist: map[int64]map[int64]float64{}, lbHist: map[int64]map[string]lbSnap{}, mine: map[int64]core.MyStore{},
		closedSet: map[int64]bool{}}
}

// load copies what the Obs shows (apply_game_state, refresh_suppliers, on_market, on_contracts).
func (w *world) load(o *core.Obs) {
	w.me, w.tick, w.set = o.Me, o.Tick, o.Set
	w.balance = o.Balance
	w.storeIDs = w.storeIDs[:0]
	for _, s := range o.Stores {
		st := w.stores[s.ID]
		if st == nil {
			st = &store{id: s.ID}
			w.stores[s.ID] = st
		}
		st.rating, st.owner = s.Rating, s.Owner
		if s.Shelf > 0 {
			st.shelf = s.Shelf
		}
		st.zones = st.zones[:0]
		w.storeIDs = append(w.storeIDs, s.ID)
	}
	sort.Slice(w.storeIDs, func(i, j int) bool { return w.storeIDs[i] < w.storeIDs[j] })
	w.zoneIDs = w.zoneIDs[:0]
	for _, z := range o.Zones {
		zz := w.zones[z.ID]
		if zz == nil {
			zz = &zone{id: z.ID}
			w.zones[z.ID] = zz
		}
		zz.pop = z.Population
		zz.stores = append(zz.stores[:0], z.Stores...)
		for _, sid := range z.Stores {
			if st := w.stores[sid]; st != nil {
				st.zones = append(st.zones, z.ID)
			}
		}
		w.zoneIDs = append(w.zoneIDs, z.ID)
	}
	sort.Slice(w.zoneIDs, func(i, j int) bool { return w.zoneIDs[i] < w.zoneIDs[j] })
	if w.learnRoundZones {
		for _, s := range o.Stores {
			st := w.stores[s.ID]
			for _, zid := range s.Zones {
				zz := w.zones[zid]
				if zz == nil || containsID(st.zones, zid) {
					continue
				}
				st.zones = append(st.zones, zid)
				if !containsID(zz.stores, s.ID) {
					zz.stores = append(zz.stores, s.ID)
				}
			}
		}
	}
	for _, st := range w.stores {
		sort.Slice(st.zones, func(i, j int) bool { return st.zones[i] < st.zones[j] })
	}
	w.sups = append(w.sups[:0], o.Suppliers...)
	w.teams = append(w.teams[:0], o.Teams...)
	for k := range w.mine {
		delete(w.mine, k)
	}
	for _, m := range o.Mine {
		w.mine[m.ID] = m
		if st := w.stores[m.ID]; st != nil {
			st.owner = w.me
			if m.Shelf > 0 {
				st.shelf = m.Shelf
			}
		}
	}
	w.contracts = w.contracts[:0]
	for _, c := range o.Contracts {
		if c.Status == core.Queued || c.Status == core.Active {
			w.contracts = append(w.contracts, c)
		}
	}
	w.closed = append(w.closed[:0], o.Closed...)
	for _, r := range o.Closed {
		w.closedSet[r.StoreID] = true
	}
}

// record keeps the per-tick histories (on_tick leaderboard, on_zone_stats ratings, on_market inventory).
func (w *world) record(t int64) {
	lb := map[string]lbSnap{}
	for _, tm := range w.teams {
		lb[tm.Name] = lbSnap{tm.Score, tm.Balance, tm.Revenue}
	}
	w.lbHist[t] = lb
	rs := map[int64]float64{}
	for _, sid := range w.storeIDs {
		if st := w.stores[sid]; st.owner != "" {
			rs[sid] = st.rating
		}
	}
	w.ratingHist[t] = rs
	inv := map[int64]int{}
	for sid, m := range w.mine {
		inv[sid] = m.Stock
	}
	w.invHist[t] = inv
}

func containsID(xs []int64, id int64) bool {
	for _, x := range xs {
		if x == id {
			return true
		}
	}
	return false
}

// membershipCoverage (state.py @4847a8f): the share of stores whose zones are known.
func (w *world) membershipCoverage() float64 {
	if len(w.stores) == 0 {
		return 0
	}
	n := 0
	for _, st := range w.stores {
		if len(st.zones) > 0 {
			n++
		}
	}
	return float64(n) / float64(len(w.stores))
}

func (w *world) avgWholesale() float64 { // state.py:177-181
	if len(w.sups) == 0 {
		return 20
	}
	s := 0.0
	for _, sp := range w.sups {
		s += float64(sp.Price)
	}
	return s / float64(len(w.sups))
}

func (w *world) cMin() int64 { // state.py:183-185
	var m int64
	for i, sp := range w.sups {
		if i == 0 || sp.Price < m {
			m = sp.Price
		}
	}
	return m
}

func (w *world) myStoreIDs() []int64 {
	var out []int64
	for _, sid := range w.storeIDs {
		if w.stores[sid].owner != "" && w.stores[sid].owner == w.me {
			out = append(out, sid)
		}
	}
	return out
}

func (w *world) storesOf(team string) int {
	n := 0
	for _, sid := range w.storeIDs {
		if w.stores[sid].owner == team {
			n++
		}
	}
	return n
}

func (w *world) zoneOwnedMembers(zid int64) []int64 {
	var out []int64
	for _, sid := range w.zones[zid].stores {
		if st := w.stores[sid]; st != nil && st.owner != "" {
			out = append(out, sid)
		}
	}
	return out
}

// ratingsAt: ratings in force during shopping of `tick` = after tick-1 (state.py:203-208).
func (w *world) ratingsAt(t int64) map[int64]float64 {
	if h := w.ratingHist[t-1]; len(h) > 0 {
		return h
	}
	return w.currentRatings()
}

func (w *world) currentRatings() map[int64]float64 {
	rs := make(map[int64]float64, len(w.stores))
	for sid, st := range w.stores {
		rs[sid] = st.rating
	}
	return rs
}

func (w *world) live(storeID int64) []core.Contract {
	var out []core.Contract
	for _, c := range w.contracts {
		if storeID == 0 || c.StoreID == storeID {
			out = append(out, c)
		}
	}
	return out
}

func (w *world) supplier(id int64) *core.Supplier {
	for i := range w.sups {
		if w.sups[i].ID == id {
			return &w.sups[i]
		}
	}
	return nil
}

func free(s *core.Supplier) int { return s.Capacity - s.Used }
