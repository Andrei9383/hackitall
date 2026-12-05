package main

import (
	"encoding/json"
	"fmt"
	"math"
	"regexp"
	"sort"
	"strconv"
	"strings"

	"hackitall/bot/internal/scoutlog"
)

// Room is everything the profiler pulls out of one scout log.
type Room struct {
	Mode       string
	Me         string          // the first of our houses ("" = unknown)
	Ours       map[string]bool // every house of ours (several seats: card #126)
	Logs       int             // seat logs merged into this room
	Marks      []Mark          // our strategies' marks: prober bids, window edges (card #126)
	Game       string
	Records    int
	Bad        int
	SpanMs     int64
	Start      int64 // starting cash (auctionSettings)
	PollMs     int64
	RoundSec   int
	MaxStores  int
	Reconnects int
	Visible    struct{ Prices, Revenue, Suppliers, Queued, Inventory bool }
	DurCap     int       // from our own refused contract, 0 = unknown
	R          readsInfo // optional player reads: flags, outcomes, map, supplier links (reads.go)

	Stores    map[int64]*StoreInfo
	storeByNm map[string]int64
	ZoneName  map[int64]string
	Suppliers map[int64]*SupInfo
	Rounds    []*RoundObs
	roundByID map[int64]*RoundObs
	Teams     map[string]*Team
	Ticks     []int64 // PLAYING ticks seen, ascending
	SupSnaps  []SupSnap
	Lobby     map[string]bool // last LOBBY snapshot: connected or not
	Actions   []Action
}

type StoreInfo struct {
	ID      int64
	Name    string
	Shelf   int
	Zones   []int64
	Owner   string            // last known
	Rating  map[int64]float64 // tick -> rating (zone-stats)
	Price   map[int64]int64   // tick -> price, when visible (-1 = visible but unpriced)
	Stock   map[int64]int     // tick -> units on the shelf, when visible
	OwnerAt map[int64]string  // tick -> owner (zone-stats)
	Revenue map[int64]float64 // tick -> totalRevenue (financials), when visible
}

type SupInfo struct {
	ID       int64
	Name     string
	Price    int64
	Capacity int
}

type SupSnap struct {
	Tick   int64
	Used   map[int64]int
	Queued map[int64]int64
	Teams  map[int64][]string // supplier -> teams with ACTIVE contracts (when visible)
}

// RoundObs is one auction round as the stream showed it.
type RoundObs struct {
	ID       int64
	Index    int // order in which it opened
	Store    string
	Shelf    int
	Zones    []string
	EndsAt   int64
	Obs      []BidObs // every change of (high, leader), in order
	Closed   bool
	Outcome  string
	Winner   string
	Price    int64 // known for HIGH_BIDDER
	ClosedAt int64
}

// BidObs is one observed high bid: the server shows the high bid and its leader, sampled on its auction poll.
type BidObs struct {
	T, Left int64 // receive time; ms before the round's end
	Amount  int64
	Leader  string
	Raise   int64 // over the previous observed high (0 for the first)
}

// Team is one rival (or us) over the game.
type Team struct {
	Name     string
	Display  string
	Score    map[int64]int64
	Balance  map[int64]int64
	Revenue  map[int64]int64
	Class    string
	PreBal   int64 // balance in the last snapshot before PLAYING (after the auction), -1 = unknown
	PreRev   int64
	Spends   []Spend
	StoresAt map[int64]bool
}

// Spend is a cash drop not explained by revenue between two consecutive ticks: prepaid contracts (or a refund
// when negative). Matches are listed-price decompositions against drills whose used capacity rose.
type Spend struct {
	Tick    int64
	Amount  int64
	Matches []string
}

// Action is one of our writes.
type Action struct {
	T      int64
	Method string
	Path   string
	Status int
	Req    string
	Note   string
	Resp   string
}

var storePath = regexp.MustCompile(`^/stores/(\d+)$`)
var simplePath = regexp.MustCompile(`^/[a-z/-]+(/\d+)?(/pricing)?$`)
var durLimit = regexp.MustCompile(`(?i)limit of (\d+) ticks`)

func (r *Room) addOurs(name string) {
	if name == "" {
		return
	}
	if r.Me == "" {
		r.Me = name
	}
	r.Ours[name] = true
}

func newRoom() *Room {
	return &Room{Ours: map[string]bool{}, Stores: map[int64]*StoreInfo{}, storeByNm: map[string]int64{}, ZoneName: map[int64]string{},
		Suppliers: map[int64]*SupInfo{}, roundByID: map[int64]*RoundObs{}, Teams: map[string]*Team{},
		Lobby: map[string]bool{}}
}

func (r *Room) store(id int64) *StoreInfo {
	s, ok := r.Stores[id]
	if !ok {
		s = &StoreInfo{ID: id, Rating: map[int64]float64{}, Price: map[int64]int64{}, Stock: map[int64]int{},
			OwnerAt: map[int64]string{}, Revenue: map[int64]float64{}}
		r.Stores[id] = s
	}
	return s
}

func (r *Room) team(name string) *Team {
	t, ok := r.Teams[name]
	if !ok {
		t = &Team{Name: name, Score: map[int64]int64{}, Balance: map[int64]int64{}, Revenue: map[int64]int64{},
			PreBal: -1, StoresAt: map[int64]bool{}}
		r.Teams[name] = t
	}
	return t
}

// Analyze builds the room from one log. It never fails on a payload it cannot read: it skips it.
func Analyze(recs []scoutlog.Record, bad int) *Room { return AnalyzeAs(recs, bad, nil, 1) }

// us reports whether a house is one of ours.
func (r *Room) us(name string) bool { return name != "" && r.Ours[name] }

// AnalyzeAs builds the room from (merged) records, with our houses known in advance (from Merge or --me).
func AnalyzeAs(recs []scoutlog.Record, bad int, ours []string, logs int) *Room {
	recs = cleanRecords(recs) // every string in the log is untrusted: see sanitize.go
	r := newRoom()
	r.Records, r.Bad, r.Logs = len(recs), bad, logs
	for _, n := range ours {
		r.addOurs(n)
	}
	modes := map[string]int{}
	if len(recs) > 0 {
		r.SpanMs = recs[len(recs)-1].T - recs[0].T
	}
	phase := "LOBBY"
	tick := int64(-1)
	playing := false
	for _, rec := range recs {
		switch rec.Kind {
		case "meta":
			if rec.Event == "start" {
				var m struct {
					Mode     string `json:"mode"`
					Strategy string `json:"strategy"`
				}
				if json.Unmarshal(rec.Data, &m) == nil {
					mode := m.Mode
					if m.Strategy != "" {
						mode += " " + m.Strategy
					}
					modes[mode]++
				}
			}
			r.onMeta(rec.Event, rec.Data)
			if rec.Event == "mark" {
				var m map[string]any
				if json.Unmarshal(rec.Data, &m) == nil {
					r.Marks = append(r.Marks, Mark{T: rec.T, M: m})
				}
			}
		case "conn":
			if rec.Event == "open" {
				r.Reconnects++
			}
		case "sse":
			switch rec.Event {
			case "tick":
				var t scoutlog.Tick
				if json.Unmarshal(rec.Data, &t) != nil {
					continue
				}
				if t.Phase != "" {
					phase = t.Phase
				}
				if phase == "PLAYING" || phase == "FINISHED" {
					if !playing && phase == "PLAYING" {
						playing = true
					}
					tick = t.Tick
					r.addTick(t.Tick)
					for _, s := range t.Leaderboard {
						tm := r.team(s.TeamName)
						tm.Score[t.Tick], tm.Balance[t.Tick], tm.Revenue[t.Tick] = s.Score, s.Balance, s.TotalRevenue
						tm.Class = s.Classification
					}
				}
			case "auction":
				var a scoutlog.Auction
				if json.Unmarshal(rec.Data, &a) != nil || a.RoundID == 0 {
					continue
				}
				if phase == "LOBBY" {
					phase = "AUCTION"
				}
				r.onAuction(rec.T, a)
			case "zone-stats":
				var z scoutlog.ZoneStats
				if json.Unmarshal(rec.Data, &z) != nil {
					continue
				}
				for _, zn := range z.Zones {
					r.ZoneName[zn.ZoneID] = zn.ZoneName
					for _, st := range zn.Stores {
						s := r.store(st.StoreID)
						s.Name = st.StoreName
						r.storeByNm[st.StoreName] = st.StoreID
						if !containsID(s.Zones, zn.ZoneID) {
							s.Zones = append(s.Zones, zn.ZoneID)
						}
						if tick >= 0 {
							s.Rating[tick], s.OwnerAt[tick] = st.Rating, st.OwnerTeam
							if st.OwnerTeam != "" {
								r.team(st.OwnerTeam).StoresAt[st.StoreID] = true
							}
						}
						if st.OwnerTeam != "" {
							s.Owner = st.OwnerTeam
						}
					}
				}
			}
		case "rest":
			if rec.Status < 200 || rec.Status >= 300 {
				continue
			}
			r.onRest(rec, phase, tick, playing)
		case "act":
			a := Action{T: rec.T, Method: rec.Method, Path: rec.Path, Status: rec.Status, Req: compact(rec.Req), Note: rec.Note, Resp: compact(rec.Data)}
			if rec.Err != "" {
				a.Resp = rec.Err
			}
			r.Actions = append(r.Actions, a)
			if m := durLimit.FindStringSubmatch(string(rec.Data)); m != nil {
				r.DurCap, _ = strconv.Atoi(m[1])
			}
		}
	}
	var ms []string
	for m, n := range modes {
		if n > 1 {
			m = fmt.Sprintf("%s x%d", m, n)
		}
		ms = append(ms, m)
	}
	sort.Strings(ms)
	r.Mode = strings.Join(ms, ", ")
	r.zonesFromRounds()
	for _, t := range r.Teams {
		t.Spends = r.inferSpends(t)
	}
	return r
}

// zonesFromRounds: older servers send /game/state zones without storeIds, and zone-stats may not list every
// store; the auction events name each store's zones.
func (r *Room) zonesFromRounds() {
	byName := map[string]int64{}
	for id, n := range r.ZoneName {
		byName[n] = id
	}
	for _, ro := range r.Rounds {
		id, ok := r.storeByNm[ro.Store]
		if !ok {
			continue
		}
		s := r.store(id)
		if len(s.Zones) > 0 {
			continue
		}
		for _, n := range ro.Zones {
			if zid, ok := byName[n]; ok && !containsID(s.Zones, zid) {
				s.Zones = append(s.Zones, zid)
			}
		}
		if s.Shelf == 0 {
			s.Shelf = ro.Shelf
		}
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

func compact(raw json.RawMessage) string {
	s := strings.TrimSpace(string(raw))
	if len(s) > 160 {
		s = s[:160] + "…"
	}
	return s
}

func (r *Room) addTick(t int64) {
	n := len(r.Ticks)
	if n == 0 || r.Ticks[n-1] < t {
		r.Ticks = append(r.Ticks, t)
		return
	}
	i := sort.Search(n, func(i int) bool { return r.Ticks[i] >= t })
	if i < n && r.Ticks[i] == t {
		return
	}
	r.Ticks = append(r.Ticks, 0)
	copy(r.Ticks[i+1:], r.Ticks[i:])
	r.Ticks[i] = t
}

func (r *Room) onAuction(at int64, a scoutlog.Auction) {
	ro, ok := r.roundByID[a.RoundID]
	if !ok {
		ro = &RoundObs{ID: a.RoundID, Index: len(r.Rounds)}
		r.roundByID[a.RoundID] = ro
		r.Rounds = append(r.Rounds, ro)
	}
	ro.Store, ro.Shelf, ro.Zones, ro.EndsAt = a.StoreName, a.ShelfCapacity, a.ZoneNames, a.EndsAtMs
	if id, ok := r.storeByNm[a.StoreName]; ok && a.ShelfCapacity > 0 {
		r.store(id).Shelf = a.ShelfCapacity
	}
	if a.HighBid > 0 {
		var prev int64
		if n := len(ro.Obs); n > 0 {
			prev = ro.Obs[n-1].Amount
		}
		if len(ro.Obs) == 0 || a.HighBid != prev || a.Leader != ro.Obs[len(ro.Obs)-1].Leader {
			raise := int64(0)
			if len(ro.Obs) > 0 {
				raise = a.HighBid - prev
			}
			ro.Obs = append(ro.Obs, BidObs{T: at, Left: a.EndsAtMs - at, Amount: a.HighBid, Leader: a.Leader, Raise: raise})
		}
	}
	if strings.EqualFold(a.Status, "CLOSED") && !ro.Closed {
		ro.Closed, ro.Outcome, ro.ClosedAt = true, a.WinOutcome, at
		if a.WinOutcome == "HIGH_BIDDER" {
			ro.Winner, ro.Price = a.Leader, a.HighBid
		}
	}
}

func (r *Room) onRest(rec scoutlog.Record, phase string, tick int64, playing bool) {
	switch {
	case rec.Path == "/teams/me":
		var m scoutlog.TeamMe
		if json.Unmarshal(rec.Data, &m) == nil && m.TeamName != "" {
			r.addOurs(m.TeamName)
		}
	case rec.Path == "/game/state":
		var st scoutlog.State
		if json.Unmarshal(rec.Data, &st) != nil {
			return
		}
		if st.GameName != "" {
			r.Game = st.GameName
		}
		if a := st.AuctionSettings; a != nil {
			r.Start, r.PollMs, r.RoundSec, r.MaxStores = a.StartingBalance, a.PollIntervalMs, a.RoundDurationSeconds, a.MaxStoresPerTeam
		}
		for n, d := range st.TeamDisplayNames {
			if d != "" && d != n {
				r.team(n).Display = d
			}
		}
		if st.Phase == "LOBBY" && st.LobbyTeams != nil {
			for _, lt := range st.LobbyTeams {
				r.Lobby[lt.Name] = lt.Connected
			}
		}
		if st.StoreRevenueVisible != nil && *st.StoreRevenueVisible {
			r.Visible.Revenue = true
		}
		if st.SupplierAssociationsVisible != nil && *st.SupplierAssociationsVisible {
			r.Visible.Suppliers = true
		}
		for _, z := range st.Zones {
			r.ZoneName[z.ID] = z.Name
			for _, id := range z.StoreIDs {
				s := r.store(id)
				if !containsID(s.Zones, z.ID) {
					s.Zones = append(s.Zones, z.ID)
				}
			}
		}
		for _, s := range st.Stores {
			x := r.store(s.ID)
			x.Name = s.Name
			r.storeByNm[s.Name] = s.ID
			if s.Owner != "" {
				x.Owner = s.Owner
			}
			if tick < 0 {
				continue
			}
			if s.Pricing != nil && s.Owner != "" && !r.us(s.Owner) {
				r.Visible.Prices = true
			}
			if s.Pricing != nil && s.Owner != "" {
				if len(*s.Pricing) == 0 {
					x.Price[tick] = -1
				} else {
					x.Price[tick] = (*s.Pricing)[0].Price
				}
			}
			if s.Financials != nil {
				var f struct {
					TotalRevenue *float64 `json:"totalRevenue"`
				}
				if json.Unmarshal(*s.Financials, &f) == nil && f.TotalRevenue != nil {
					x.Revenue[tick] = *f.TotalRevenue
				}
			}
		}
	case rec.Path == "/suppliers":
		var ss []scoutlog.Supplier
		if json.Unmarshal(rec.Data, &ss) != nil {
			return
		}
		snap := SupSnap{Tick: tick, Used: map[int64]int{}, Queued: map[int64]int64{}, Teams: map[int64][]string{}}
		if !playing {
			snap.Tick = -1
		}
		for _, s := range ss {
			r.Suppliers[s.ID] = &SupInfo{ID: s.ID, Name: s.Name, Price: s.PricePerUnit, Capacity: s.CapacityPerTick}
			snap.Used[s.ID] = s.UsedCapacity
			if s.QueuedQuantity != nil {
				r.Visible.Queued = true
				snap.Queued[s.ID] = *s.QueuedQuantity
			}
			if s.ActiveTeams != nil {
				r.Visible.Suppliers = true
				snap.Teams[s.ID] = *s.ActiveTeams
			}
		}
		r.SupSnaps = append(r.SupSnaps, snap)
	case rec.Path == "/leaderboard":
		var ss []scoutlog.Standing
		if json.Unmarshal(rec.Data, &ss) != nil {
			return
		}
		for _, s := range ss {
			t := r.team(s.TeamName)
			if !playing {
				t.PreBal, t.PreRev = s.Balance, s.TotalRevenue
			}
			if s.Classification != "" {
				t.Class = s.Classification
			}
		}
	case rec.Path == "/game/map":
		r.onMap(rec.Data)
	case rec.Path == "/admin/supplier-links":
		r.onLinks(rec.Data, tick)
	case storePath.MatchString(rec.Path):
		var d scoutlog.StoreDetail
		if json.Unmarshal(rec.Data, &d) != nil || d.ID == 0 {
			return
		}
		s := r.store(d.ID)
		s.Name = d.Name
		r.storeByNm[d.Name] = d.ID
		if d.ShelfCapacity > 0 {
			s.Shelf = d.ShelfCapacity
		}
		if d.Owner != "" {
			s.Owner = d.Owner
		}
		if tick >= 0 && d.Inventory != nil && d.Owner != "" {
			if !r.us(d.Owner) {
				r.Visible.Inventory = true
			}
			n := 0
			for _, it := range *d.Inventory {
				n += it.Quantity
			}
			s.Stock[tick] = n
		}
		if tick >= 0 && d.Pricing != nil && d.Owner != "" {
			if !r.us(d.Owner) {
				r.Visible.Prices = true
			}
			if len(*d.Pricing) == 0 {
				s.Price[tick] = -1
			} else {
				s.Price[tick] = (*d.Pricing)[0].Price
			}
		}
	}
}

// inferSpends finds the cash a team paid out between consecutive ticks that its revenue does not explain:
// spend = (revenue now - revenue before) - (balance now - balance before). The only other balance changes in
// PLAYING are contract prepayments (out) and cancellation refunds (in), so a positive spend is prepaid
// contracts. The first tick is compared with the last snapshot before PLAYING when there is one.
func (r *Room) inferSpends(t *Team) []Spend {
	var out []Spend
	prevB, prevR, prevT, have := t.PreBal, t.PreRev, int64(-1), t.PreBal >= 0
	for _, tk := range r.Ticks {
		b, ok := t.Balance[tk]
		if !ok {
			have = false
			continue
		}
		rv := t.Revenue[tk]
		if have && (prevT < 0 || tk == prevT+1) {
			if s := (rv - prevR) - (b - prevB); s != 0 {
				out = append(out, Spend{Tick: tk, Amount: s, Matches: r.decompose(s, tk)})
			}
		}
		prevB, prevR, prevT, have = b, rv, tk, true
	}
	return out
}

// decompose explains a prepayment S paid by tick t as listed price x units x ticks, using drills whose used
// capacity rose between the snapshots around t (a contract becomes ACTIVE the tick after it is signed).
// A premium over the listed price, or two contracts in one tick, will not match: then nothing is listed.
func (r *Room) decompose(s int64, t int64) []string {
	if s <= 0 {
		return nil
	}
	before, after := r.snapAt(t-1), r.snapAt(t+1)
	if before == nil || after == nil {
		return nil
	}
	var out []string
	ids := make([]int64, 0, len(r.Suppliers))
	for id := range r.Suppliers {
		ids = append(ids, id)
	}
	sort.Slice(ids, func(i, j int) bool { return ids[i] < ids[j] })
	for _, id := range ids {
		sp := r.Suppliers[id]
		jump := after.Used[id] - before.Used[id]
		if jump <= 0 || sp.Price <= 0 {
			continue
		}
		if unit := sp.Price * int64(jump); s%unit == 0 {
			d := s / unit
			if d >= 1 && (r.DurCap == 0 || d <= int64(r.DurCap)) {
				out = append(out, fmt.Sprintf("%s: %d/tick x %d ticks at %d", sp.Name, jump, d, sp.Price))
			}
		}
	}
	return out
}

// snapAt is the supplier snapshot taken at tick t (the last one taken at t), nil if none.
func (r *Room) snapAt(t int64) *SupSnap {
	var best *SupSnap
	for i := range r.SupSnaps {
		if r.SupSnaps[i].Tick == t {
			best = &r.SupSnaps[i]
		}
	}
	return best
}

// ---- small stats ----

func median(xs []float64) float64 {
	if len(xs) == 0 {
		return math.NaN()
	}
	s := append([]float64(nil), xs...)
	sort.Float64s(s)
	if len(s)%2 == 1 {
		return s[len(s)/2]
	}
	return (s[len(s)/2-1] + s[len(s)/2]) / 2
}

func mean(xs []float64) float64 {
	if len(xs) == 0 {
		return math.NaN()
	}
	t := 0.0
	for _, x := range xs {
		t += x
	}
	return t / float64(len(xs))
}
