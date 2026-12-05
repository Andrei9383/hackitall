package main

// A small fake game server for whole-run tests of the scout (card #126): LOBBY, a short sequential auction
// with one rival who outbids us up to a cap, a short PLAYING phase, FINISHED. It records every request it gets
// (method, path, query, headers, body) so a test can audit what the scout puts on the wire.

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"hackitall/bot/internal/scoutlog"
)

type fakeReq struct {
	Method, Path, Query string
	Header              http.Header
	Body                string
}

type fakeRound struct {
	id, store      int64
	name           string
	shelf          int
	start, end     time.Time
	high           int64
	leader         string
	closed, mailed bool
}

type fakeGame struct {
	t      *testing.T
	me     string
	rival  string
	rivCap int64 // the rival outbids us by 500 up to this
	taken  map[string]bool
	// Visibility (the engine's game settings): public stores (prices in /game/state, inventory and prices in
	// /stores/{id} for every store), supplier links for players (/admin/supplier-links answers 200, else 403),
	// and whether /game/state reports the supplierAssociationsVisible flag at all (an older server may not).
	public, links, noFlags bool

	mu        sync.Mutex
	reqs      []fakeReq
	t0        time.Time
	lobby     time.Duration
	roundDur  time.Duration
	tickDur   time.Duration
	ticks     int
	rounds    []*fakeRound
	owner     map[int64]string
	price     map[int64]int64
	contracts []map[string]any
	nextCID   int64
	balance   int64
	display   string
	srv       *httptest.Server
}

func newFakeGame(t *testing.T) *fakeGame {
	g := &fakeGame{t: t, me: "house-a", rival: "rival-b", rivCap: 30_000, taken: map[string]bool{"TAKEN NAME": true},
		lobby: 400 * time.Millisecond, roundDur: 3 * time.Second, tickDur: 120 * time.Millisecond, ticks: 14,
		owner: map[int64]string{}, price: map[int64]int64{}, nextCID: 1, balance: 100_000}
	g.t0 = time.Now()
	start := g.t0.Add(g.lobby)
	for i, st := range []struct {
		id    int64
		name  string
		shelf int
	}{{11, "Oasis Market", 300}, {12, "Dune Depot", 200}, {13, "Mesa Hall", 250}} {
		r := &fakeRound{id: int64(i + 1), store: st.id, name: st.name, shelf: st.shelf}
		r.start = start.Add(time.Duration(i) * g.roundDur)
		r.end = r.start.Add(g.roundDur)
		g.rounds = append(g.rounds, r)
	}
	g.srv = httptest.NewServer(http.HandlerFunc(g.serve))
	t.Cleanup(g.srv.Close)
	return g
}

func (g *fakeGame) auctionEnd() time.Time { return g.rounds[len(g.rounds)-1].end }

// phase and tick now (call with mu held).
func (g *fakeGame) phase() (string, int) {
	now := time.Now()
	switch {
	case now.Before(g.t0.Add(g.lobby)):
		return "LOBBY", 0
	case now.Before(g.auctionEnd()):
		return "AUCTION", 0
	}
	tk := int(now.Sub(g.auctionEnd()) / g.tickDur)
	if tk >= g.ticks {
		return "FINISHED", g.ticks
	}
	return "PLAYING", tk
}

// settle closes finished rounds (call with mu held).
func (g *fakeGame) settle() {
	now := time.Now()
	for _, r := range g.rounds {
		if !r.closed && !now.Before(r.end) {
			r.closed = true
			if r.leader != "" {
				g.owner[r.store] = r.leader
				if r.leader == g.me {
					g.balance -= r.high
				}
			}
		}
	}
}

func (g *fakeGame) requests() []fakeReq {
	g.mu.Lock()
	defer g.mu.Unlock()
	return append([]fakeReq(nil), g.reqs...)
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func (g *fakeGame) serve(w http.ResponseWriter, r *http.Request) {
	body, _ := io.ReadAll(io.LimitReader(r.Body, 1<<20))
	g.mu.Lock()
	g.reqs = append(g.reqs, fakeReq{r.Method, r.URL.Path, r.URL.RawQuery, r.Header.Clone(), string(body)})
	g.settle()
	ph, tick := g.phase()
	g.mu.Unlock()
	if r.Header.Get("X-Api-Key") != "k" {
		writeJSON(w, 401, map[string]string{"error": "bad key"})
		return
	}
	path := r.URL.Path
	switch {
	case r.Method == http.MethodGet && path == "/stream":
		g.stream(w, r)
	case path == "/teams/me" && r.Method == http.MethodGet:
		g.mu.Lock()
		writeJSON(w, 200, map[string]any{"teamName": g.me, "displayName": g.display, "balance": g.balance})
		g.mu.Unlock()
	case path == "/teams/me" && r.Method == http.MethodPut:
		var b struct {
			DisplayName string `json:"displayName"`
		}
		_ = json.Unmarshal(body, &b)
		g.mu.Lock()
		defer g.mu.Unlock()
		switch {
		case ph != "LOBBY":
			writeJSON(w, 409, map[string]string{"error": "Display names can only be changed in the lobby"})
		case g.taken[strings.ToUpper(strings.TrimSpace(b.DisplayName))]:
			writeJSON(w, 409, map[string]string{"code": "DISPLAY_NAME_TAKEN", "error": "Display name is already used or reserved by another team"})
		default:
			g.display = b.DisplayName
			writeJSON(w, 200, map[string]any{"teamName": g.me, "displayName": g.display, "balance": g.balance})
		}
	case path == "/game/state":
		writeJSON(w, 200, g.state(ph, tick))
	case path == "/game/map" && r.Method == http.MethodGet:
		writeJSON(w, 200, map[string]any{"mapId": 7, "data": map[string]any{"name": "Fake Basin", "width": 4, "height": 3}})
	case path == "/admin/supplier-links" && r.Method == http.MethodGet:
		g.mu.Lock()
		links, own := g.links, map[int64]string{}
		for id, o := range g.owner {
			own[id] = o
		}
		g.mu.Unlock()
		if !links || ph == "FINISHED" { // like the engine: no active game after FINISHED, so its defaults
			writeJSON(w, 403, map[string]string{"error": "Supplier links are not visible to this viewer"})
			return
		}
		out := []map[string]any{}
		for id, o := range own {
			sup := 1
			if tick > g.ticks/2 && o == g.rival {
				sup = 2 // the rival switches drills halfway
			}
			out = append(out, map[string]any{"supplierId": sup, "storeId": id, "teamName": o, "status": "ACTIVE"})
		}
		writeJSON(w, 200, out)
	case path == "/suppliers":
		writeJSON(w, 200, []map[string]any{
			{"id": 1, "name": "Cheap Drill", "productCategory": "PRODUCE", "qualityTier": "STANDARD", "pricePerUnit": 20, "capacityPerTick": 400, "usedCapacity": 30},
			{"id": 2, "name": "Dear Drill", "productCategory": "PRODUCE", "qualityTier": "STANDARD", "pricePerUnit": 24, "capacityPerTick": 300, "usedCapacity": 0}})
	case path == "/leaderboard":
		writeJSON(w, 200, g.standings())
	case strings.HasPrefix(path, "/stores/") && r.Method == http.MethodGet:
		id, _ := strconv.ParseInt(strings.TrimPrefix(path, "/stores/"), 10, 64)
		for _, rd := range g.rounds {
			if rd.store == id {
				g.mu.Lock()
				d := map[string]any{"id": id, "name": rd.name, "rating": 3, "shelfCapacity": rd.shelf, "owner": g.owner[id]}
				if g.public || g.owner[id] == g.me {
					d["inventory"] = []map[string]any{{"productCategory": "PRODUCE", "qualityTier": "STANDARD", "quantity": 40 + tick}}
					d["pricing"] = []map[string]any{{"productCategory": "PRODUCE", "qualityTier": "STANDARD", "price": 30 + tick%3}}
				}
				writeJSON(w, 200, d)
				g.mu.Unlock()
				return
			}
		}
		writeJSON(w, 404, map[string]string{"error": "no store"})
	case strings.HasPrefix(path, "/stores/") && strings.HasSuffix(path, "/pricing") && r.Method == http.MethodPut:
		id, _ := strconv.ParseInt(strings.TrimSuffix(strings.TrimPrefix(path, "/stores/"), "/pricing"), 10, 64)
		var b struct {
			Price int64 `json:"price"`
		}
		_ = json.Unmarshal(body, &b)
		g.mu.Lock()
		g.price[id] = b.Price
		g.mu.Unlock()
		w.WriteHeader(200)
	case path == "/auction/bid" && r.Method == http.MethodPost:
		var b struct {
			RoundID int64 `json:"roundId"`
			Amount  int64 `json:"amount"`
		}
		_ = json.Unmarshal(body, &b)
		g.mu.Lock()
		defer g.mu.Unlock()
		for _, rd := range g.rounds {
			if rd.id == b.RoundID && !rd.closed && !time.Now().Before(rd.start) {
				if b.Amount <= rd.high {
					writeJSON(w, 409, map[string]string{"code": "BID_TOO_LOW", "error": "bid too low"})
					return
				}
				rd.high, rd.leader = b.Amount, g.me
				// The rival answers at once, while it is under its cap (not on the last round: we must win one).
				if rd.id != int64(len(g.rounds)) && b.Amount+500 <= g.rivCap {
					rd.high, rd.leader = b.Amount+500, g.rival
				}
				w.WriteHeader(200)
				return
			}
		}
		writeJSON(w, 409, map[string]string{"code": "ROUND_EXPIRED", "error": "no such open round"})
	case path == "/contracts" && r.Method == http.MethodPost:
		var b map[string]any
		_ = json.Unmarshal(body, &b)
		dur, _ := b["durationTicks"].(float64)
		if dur > 8 {
			writeJSON(w, 400, map[string]string{"error": "Contract duration must not exceed the limit of 8 ticks"})
			return
		}
		g.mu.Lock()
		b["contractId"] = g.nextCID
		b["status"] = "ACTIVE"
		b["startTick"] = tick
		b["endTick"] = tick + int(dur)
		g.nextCID++
		g.contracts = append(g.contracts, b)
		g.mu.Unlock()
		w.WriteHeader(200)
	case strings.HasPrefix(path, "/contracts/") && r.Method == http.MethodDelete:
		w.WriteHeader(200)
	default:
		writeJSON(w, 404, map[string]string{"error": "not found"})
	}
}

func (g *fakeGame) standings() []map[string]any {
	g.mu.Lock()
	defer g.mu.Unlock()
	return []map[string]any{
		{"teamName": g.me, "score": g.balance, "balance": g.balance, "totalRevenue": 0, "classificationStatus": "QUALIFIED"},
		{"teamName": g.rival, "score": 70_000, "balance": 70_000, "totalRevenue": 0, "classificationStatus": "QUALIFIED"}}
}

func (g *fakeGame) state(ph string, tick int) map[string]any {
	g.mu.Lock()
	defer g.mu.Unlock()
	var stores []map[string]any
	for _, rd := range g.rounds {
		st := map[string]any{"id": rd.store, "name": rd.name, "rating": 3, "owner": g.owner[rd.store], "pricing": nil}
		if g.public && ph != "FINISHED" || g.owner[rd.store] == g.me {
			st["pricing"] = []map[string]any{{"productCategory": "PRODUCE", "qualityTier": "STANDARD", "price": 30 + tick%3}}
		}
		stores = append(stores, st)
	}
	m := map[string]any{"phase": ph, "gameName": "practice", "tick": tick, "storeRevenueVisible": false,
		"storeRevenueSummaryVisible": false, "supplierAssociationsVisible": g.links && ph != "FINISHED",
		"auctionSettings": map[string]any{"startingBalance": 100_000, "roundDurationSeconds": int(g.roundDur / time.Second),
			"pollIntervalMs": 100, "bidCooldownMs": 100, "maxStoresPerTeam": 2, "minBid": 1, "maxBid": 1_000_000},
		"zones": []map[string]any{{"id": 1, "name": "North", "population": 900, "storeIds": []int64{11, 12}},
			{"id": 2, "name": "South", "population": 700, "storeIds": []int64{12, 13}}},
		"stores": stores}
	if g.noFlags {
		delete(m, "supplierAssociationsVisible")
	}
	return m
}

func sse(w http.ResponseWriter, name string, v any) {
	b, _ := json.Marshal(v)
	fmt.Fprintf(w, "event: %s\ndata: %s\n\n", name, b)
}

// stream sends auction events while rounds are open (and once when each closes), then per tick: tick,
// zone-stats, market and contracts; then FINISHED.
func (g *fakeGame) stream(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "text/event-stream")
	fl := w.(http.Flusher)
	lastTick := -1
	lastSent := map[int64]string{}
	tk := time.NewTicker(40 * time.Millisecond)
	defer tk.Stop()
	for {
		select {
		case <-r.Context().Done():
			return
		case <-tk.C:
		}
		g.mu.Lock()
		g.settle()
		ph, tick := g.phase()
		for _, rd := range g.rounds {
			if time.Now().Before(rd.start) || rd.mailed {
				continue
			}
			ev := map[string]any{"roundId": rd.id, "storeName": rd.name, "shelfCapacity": rd.shelf, "currentHighBid": rd.high,
				"currentLeader": rd.leader, "endsAtEpochMs": rd.end.UnixMilli(), "status": "OPEN", "zoneNames": []string{"North"}}
			if rd.closed {
				ev["status"], rd.mailed = "CLOSED", true
				ev["winOutcome"] = "NO_BIDS"
				if rd.leader != "" {
					ev["winOutcome"] = "HIGH_BIDDER"
				}
			}
			key := fmt.Sprint(ev)
			if lastSent[rd.id] != key {
				lastSent[rd.id] = key
				sse(w, "auction", ev)
			}
		}
		g.mu.Unlock()
		if (ph == "PLAYING" || ph == "FINISHED") && tick != lastTick {
			lastTick = tick
			sse(w, "tick", map[string]any{"tick": tick, "phase": ph, "leaderboard": g.standings()})
			g.mu.Lock()
			var zs []map[string]any
			for _, z := range []struct {
				id   int64
				name string
				ids  []int64
			}{{1, "North", []int64{11, 12}}, {2, "South", []int64{12, 13}}} {
				var ss []map[string]any
				for _, id := range z.ids {
					ss = append(ss, map[string]any{"storeId": id, "storeName": fmt.Sprint(id), "rating": 3.0, "ownerTeam": g.owner[id]})
				}
				zs = append(zs, map[string]any{"zoneId": z.id, "zoneName": z.name, "population": 800, "stores": ss})
			}
			var mine []map[string]any
			for _, rd := range g.rounds {
				if g.owner[rd.store] == g.me {
					mine = append(mine, map[string]any{"storeId": rd.store, "storeName": rd.name, "rating": 3.0,
						"shelfCapacity": rd.shelf, "usedShelfSpace": 10})
				}
			}
			cs := append([]map[string]any(nil), g.contracts...)
			g.mu.Unlock()
			sse(w, "zone-stats", map[string]any{"zones": zs})
			sse(w, "market", map[string]any{"stores": mine})
			sse(w, "contracts", map[string]any{"contracts": cs})
		}
		fl.Flush()
		if ph == "FINISHED" {
			<-r.Context().Done()
			return
		}
	}
}

// runFake runs a whole scout against the fake game and returns the log's records.
func runFake(t *testing.T, g *fakeGame, o options) []scoutlog.Record {
	t.Helper()
	o.url, o.key = g.srv.URL, "k"
	if o.maxRPS == 0 {
		o.maxRPS = 200
	}
	if o.pollMs == 0 {
		o.pollMs = 100
	}
	if o.storePoll == 0 {
		o.storePoll = 80
	}
	o.logPath = filepath.Join(t.TempDir(), "h.jsonl")
	rec, err := scoutlog.Create(o.logPath)
	if err != nil {
		t.Fatal(err)
	}
	s, err := newScout(o, rec)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	if err := s.run(ctx); err != nil {
		t.Fatalf("run: %v", err)
	}
	rec.Close()
	recs, _, err := scoutlog.ReadFile(o.logPath)
	if err != nil {
		t.Fatal(err)
	}
	return recs
}
