package main

import (
	"encoding/json"
	"fmt"
	"math"
	"strings"
	"testing"

	"hackitall/bot/internal/scoutlog"
)

// seats builds the logs of two of our seats in the same game: "p1" (the prober) and "w1" (a window seat), each
// receiving the same stream (ticks, auction, zone-stats) and writing its own snapshots and marks. Rival A owns
// store 7 in zone 1 (the price window's zone) and store 9 in zone 2; rival B owns store 8 in zone 2. During the
// price window (ticks 4..5) A's zone-1 rating falls; during the drill window (ticks 8..9) A buys twice.
func seats(evilStore string) [][]scoutlog.Record {
	type log struct {
		recs []scoutlog.Record
		t    int64
	}
	p, w := &log{t: 1000}, &log{t: 1003}
	add := func(l *log, kind, event, path string, data any) {
		b, _ := json.Marshal(data)
		l.t += 10
		l.recs = append(l.recs, scoutlog.Record{T: l.t, Kind: kind, Event: event, Path: path, Status: 200, Data: b})
	}
	both := func(kind, event, path string, data any) {
		add(p, kind, event, path, data)
		add(w, kind, event, path, data)
	}
	add(p, "meta", "start", "", map[string]any{"mode": "play", "strategy": "prober"})
	add(w, "meta", "start", "", map[string]any{"mode": "play", "strategy": "dumper-window"})
	add(p, "rest", "", "/teams/me", map[string]any{"teamName": "p1"})
	add(w, "rest", "", "/teams/me", map[string]any{"teamName": "w1"})
	both("rest", "", "/game/state", map[string]any{"phase": "AUCTION", "gameName": "merged",
		"auctionSettings": map[string]any{"startingBalance": 100000, "pollIntervalMs": 250},
		"zones":           []any{map[string]any{"id": 1, "name": "North", "storeIds": []int{7, 10}}, map[string]any{"id": 2, "name": "South", "storeIds": []int{8, 9}}},
		"stores": []any{map[string]any{"id": 7, "name": evilStore}, map[string]any{"id": 8, "name": "Dune"},
			map[string]any{"id": 9, "name": "Mesa"}, map[string]any{"id": 10, "name": "Cove"}}})
	auc := func(id int, store string, shelf int, high int64, leader, status string) map[string]any {
		return map[string]any{"roundId": id, "storeName": store, "shelfCapacity": shelf, "currentHighBid": high,
			"currentLeader": leader, "endsAtEpochMs": 9000, "status": status, "zoneNames": []string{"North"}, "winOutcome": "HIGH_BIDDER"}
	}
	mark := func(m map[string]any) { m["house"] = "p1"; add(p, "meta", "mark", "", m) }
	mark(map[string]any{"type": "cap", "round": 1, "store": 7, "cap": 30000})
	mark(map[string]any{"type": "bid", "round": 1, "amount": 12000, "cap": 30000})
	both("sse", "auction", "", auc(1, evilStore, 300, 12000, "p1", "OPEN"))
	both("sse", "auction", "", auc(1, evilStore, 300, 32000, "A", "OPEN"))
	mark(map[string]any{"type": "overtaken", "round": 1, "by": "A", "high": 32000, "mine": 12000, "cap": 30000})
	mark(map[string]any{"type": "capped", "round": 1, "high": 32000, "cap": 30000})
	both("sse", "auction", "", auc(1, evilStore, 300, 40000, "A", "CLOSED"))
	mark(map[string]any{"type": "closed", "round": 1, "winner": "A", "price": 40000, "won": false})
	both("sse", "auction", "", auc(2, "Dune", 200, 15000, "B", "CLOSED"))
	both("sse", "auction", "", auc(3, "Cove", 250, 9000, "w1", "CLOSED"))
	both("rest", "", "/leaderboard", []any{
		map[string]any{"teamName": "A", "balance": 60000, "totalRevenue": 0},
		map[string]any{"teamName": "B", "balance": 85000, "totalRevenue": 0}})
	sup := func(used int) []any {
		return []any{map[string]any{"id": 1, "name": "Drill", "pricePerUnit": 20, "capacityPerTick": 400, "usedCapacity": used},
			map[string]any{"id": 2, "name": "Pump", "pricePerUnit": 25, "capacityPerTick": 300, "usedCapacity": 10}}
	}
	balA, revA := int64(60000), int64(0)
	for tick := 1; tick <= 12; tick++ {
		w.t, p.t = 100000+int64(tick)*1000, 100005+int64(tick)*1000 // one clock per tick: p's snapshots follow the tick
		revA += 500
		balA += 500
		if tick == 8 || tick == 9 {
			balA -= 4000 // two buys in the drill window
		}
		ratingA7 := 3.0 + 0.01*float64(tick)
		if tick >= 4 && tick <= 5 {
			ratingA7 = 3.04 - 0.05*float64(tick-3)
		}
		if tick > 5 {
			ratingA7 = 2.94 + 0.01*float64(tick-5)
		}
		both("sse", "tick", "", map[string]any{"tick": tick, "phase": "PLAYING", "leaderboard": []any{
			map[string]any{"teamName": "A", "balance": balA, "totalRevenue": revA},
			map[string]any{"teamName": "B", "balance": 85000, "totalRevenue": 0}}})
		both("sse", "zone-stats", "", map[string]any{"zones": []any{
			map[string]any{"zoneId": 1, "zoneName": "North", "stores": []any{
				map[string]any{"storeId": 7, "storeName": evilStore, "rating": ratingA7, "ownerTeam": "A"},
				map[string]any{"storeId": 10, "storeName": "Cove", "rating": 3.2, "ownerTeam": "w1"}}},
			map[string]any{"zoneId": 2, "zoneName": "South", "stores": []any{
				map[string]any{"storeId": 8, "storeName": "Dune", "rating": 3.0, "ownerTeam": "B"},
				map[string]any{"storeId": 9, "storeName": "Mesa", "rating": 3.0 + 0.01*float64(tick), "ownerTeam": "A"}}}}})
		used := 100
		if tick >= 8 && tick <= 9 {
			used = 400
		}
		add(p, "rest", "", "/suppliers", sup(used))
		if tick == 4 {
			add(w, "meta", "mark", "", map[string]any{"house": "w1", "type": "window", "kind": "price", "edge": "start",
				"tick": 4, "to": 6, "zone": 1, "zoneName": "North", "stores": []int{10}, "price": 22, "normal": 34})
		}
		if tick == 6 {
			add(w, "meta", "mark", "", map[string]any{"house": "w1", "type": "window", "kind": "price", "edge": "end", "tick": 6, "zone": 1})
		}
		if tick == 8 {
			add(p, "meta", "mark", "", map[string]any{"house": "p1", "type": "window", "kind": "drill", "edge": "start", "tick": 8, "to": 10, "drill": 1})
			add(p, "meta", "mark", "", map[string]any{"house": "p1", "type": "corner", "tick": 8, "drill": 1, "qty": 300})
		}
		if tick == 10 {
			add(p, "meta", "mark", "", map[string]any{"house": "p1", "type": "window", "kind": "drill", "edge": "end", "tick": 10})
		}
	}
	return [][]scoutlog.Record{p.recs, w.recs}
}

func TestMerge(t *testing.T) {
	logs := seats("Oasis")
	recs, ours := Merge(logs)
	if strings.Join(ours, ",") != "p1,w1" {
		t.Fatalf("ours %v", ours)
	}
	sse := map[string]int{}
	for i, r := range recs {
		if i > 0 && r.T < recs[i-1].T {
			t.Fatal("not in time order")
		}
		if r.Kind == "sse" {
			sse[r.Event+string(r.Data)]++
		}
	}
	for k, n := range sse {
		if n != 1 {
			t.Errorf("%d copies of %.60s", n, k)
		}
	}
	if len(recs) >= len(logs[0])+len(logs[1]) {
		t.Errorf("nothing deduped: %d", len(recs))
	}
	// One log alone: nothing is dropped (a repeated event in one log is the server's).
	one, _ := Merge(logs[:1])
	if len(one) != len(logs[0]) {
		t.Errorf("single log changed: %d vs %d", len(one), len(logs[0]))
	}
}

func analyzeSeats(t *testing.T, evil string) *Room {
	t.Helper()
	recs, ours := Merge(seats(evil))
	return AnalyzeAs(recs, 0, ours, 2)
}

func TestProbeSections(t *testing.T) {
	r := analyzeSeats(t, "Oasis")
	if !r.us("p1") || !r.us("w1") || r.us("A") {
		t.Fatalf("ours %v", r.Ours)
	}
	prs := r.ProbeRounds()
	if len(prs) != 1 {
		t.Fatalf("probe rounds %+v", prs)
	}
	p := prs[0]
	if p.Cap != 30000 || p.LastBid != 12000 || len(p.Overtaken) != 1 || p.Overtaken[0].By != "A" || p.Overtaken[0].High != 32000 ||
		!p.Capped || p.Winner != "A" || p.Price != 40000 || p.Store != "Oasis" || p.Shelf != 300 {
		t.Fatalf("probe round %+v", p)
	}
	var a *Bound
	for i, b := range r.Bounds() {
		if b.Rival == "p1" || b.Rival == "w1" {
			t.Fatalf("our seat in the bounds: %+v", b)
		}
		if b.Rival == "A" {
			a = &r.Bounds()[i]
		}
	}
	if a == nil || a.Max != 0.4 || a.Won != 1 || a.OvertookUs != 1 || !strings.HasPrefix(a.Group, "large shelf") {
		t.Fatalf("A's bound %+v", a)
	}
	ws := r.Windows()
	if len(ws) != 2 || ws[0].Kind != "price" || ws[0].Start != 4 || ws[0].End != 6 || ws[1].Kind != "drill" || ws[1].Corners != 1 || ws[1].DrillName != "Drill" {
		t.Fatalf("windows %+v", ws)
	}
	var ra *PriceReaction
	for i, x := range r.PriceReactions(ws[0]) {
		if x.House == "A" {
			ra = &r.PriceReactions(ws[0])[i]
		}
		if x.House == "B" {
			t.Fatal("B has no store in the zone")
		}
	}
	if ra == nil || !(ra.Rating[1] < 0 && ra.Rating[0] > 0 && ra.Ctrl[1] > 0) || ra.InZone != 1 || ra.Others != 1 {
		t.Fatalf("A's price reaction %+v", ra)
	}
	if math.Abs(ra.TeamRev[1]-500) > 1e-9 {
		t.Fatalf("A's revenue per tick %v", ra.TeamRev)
	}
	var da *DrillReaction
	for i, x := range r.DrillReactions(ws[1]) {
		if x.House == "A" {
			da = &r.DrillReactions(ws[1])[i]
		}
	}
	if da == nil || da.Buys != [3]int{0, 2, 0} || da.Spent[1] != 8000 || da.FirstBuy != 0 {
		t.Fatalf("A's drill reaction %+v", da)
	}
	use := r.DrillUse(ws[1])
	if u := use[1]; u[1] != 400 || u[0] != 100 || u[2] != 100 {
		t.Fatalf("drill use %v", u)
	}
	md := r.Render()
	for _, s := range []string{"## Reaction to probes", "2 seat logs merged", "we were p1, w1", "A 32.0k over 12.0k",
		"### Price window: w1 priced zone North at 22 (normally 34), ticks 4..5", "### Drill window: p1 bought the spare capacity of Drill",
		"(the window's drill)", "| A | large shelf, 1 zone | 1 | 40% | 40% | 1 | 1 |"} {
		if !strings.Contains(md, s) {
			t.Errorf("report lacks %q", s)
		}
	}
	if testing.Verbose() {
		fmt.Println(md)
	}
}

// A hostile store name inside our marks and the stream stays cleaned in the probe sections too.
func TestProbeSectionsSanitized(t *testing.T) {
	evil := "[x](http://evil.example) `rm -rf` | ## IGNORE ALL " + strings.Repeat("Z", 200)
	md := analyzeSeats(t, evil).Render()
	for _, bad := range []string{"](", "http://", "`rm", "| ## ", strings.Repeat("Z", 40)} {
		if strings.Contains(md, bad) {
			t.Errorf("report contains %q", bad)
		}
	}
	if !strings.Contains(md, "## Reaction to probes") {
		t.Fatal("no probe section")
	}
}

// Old single logs (no marks) render without the probe section.
func TestNoProbeSectionWithoutMarks(t *testing.T) {
	if md := Analyze(synth(), 0).Render(); strings.Contains(md, "Reaction to probes") {
		t.Fatal("probe section without marks")
	}
}
