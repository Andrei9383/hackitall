package main

// Card #140: the fixes from comparing scoutreport with a host's full export of the same games.

import (
	"encoding/json"
	"math"
	"strings"
	"testing"

	"hackitall/bot/internal/scoutlog"
)

type recB struct {
	recs []scoutlog.Record
}

func (b *recB) add(t int64, kind, event, path string, data any) {
	raw, _ := json.Marshal(data)
	b.recs = append(b.recs, scoutlog.Record{T: t, Kind: kind, Event: event, Path: path, Status: 200, Data: raw})
}

func (b *recB) state(t int64, roundSec int) {
	b.add(t, "rest", "", "/game/state", map[string]any{"phase": "AUCTION", "gameName": "g",
		"auctionSettings": map[string]any{"startingBalance": 100000, "pollIntervalMs": 250, "roundDurationSeconds": roundSec}})
}

func (b *recB) auction(t, rid, ends, high int64, leader, status string) {
	b.add(t, "sse", "auction", "", map[string]any{"roundId": rid, "storeName": "S", "shelfCapacity": 300,
		"currentHighBid": high, "currentLeader": leader, "endsAtEpochMs": ends, "status": status,
		"zoneNames": []string{"Z"}, "winOutcome": map[bool]any{true: "HIGH_BIDDER", false: nil}[status == "CLOSED"]})
}

func (b *recB) tick(t, tick int64, bal map[string][2]int64) {
	var lb []any
	for n, v := range bal {
		lb = append(lb, map[string]any{"teamName": n, "balance": v[0], "totalRevenue": v[1], "score": v[0]})
	}
	b.add(t, "sse", "tick", "", map[string]any{"tick": tick, "phase": "PLAYING", "leaderboard": lb})
}

// The server's clock runs ahead of ours by 800 ms at the round's opening and gains 4.5 % (431 ms by the close).
// A bid we receive 7 s after the opening was placed 2,685 ms before the end on the server's clock; the raw
// endsAt - receive time says 3,800.
func TestLadderClockSkew(t *testing.T) {
	var b recB
	const t0, D = int64(1_000_000), int64(10_000)
	ends := t0 + 800 + D
	b.state(t0-100, 10)
	b.auction(t0, 1, ends, 0, "", "OPEN")
	b.auction(t0+7000, 1, ends, 5000, "A", "OPEN")
	b.auction(t0+9569, 1, ends, 6000, "B", "CLOSED") // B's bid landed after the last OPEN poll
	r := Analyze(b.recs, 0)
	ro := r.Rounds[0]
	if ro.Timing != "open+close" || len(ro.Obs) != 2 {
		t.Fatalf("timing %q obs %+v", ro.Timing, ro.Obs)
	}
	if got := ro.Obs[0].Left; math.Abs(float64(got-2685)) > 2 {
		t.Errorf("A's bid: %d ms before the end, want 2685 (raw would be 3800)", got)
	}
	if !ro.Obs[1].AtClose || ro.Obs[1].Left != 125 {
		t.Errorf("B's bid should be 'at close' (half a poll): %+v", ro.Obs[1])
	}
	md := r.Render()
	for _, s := range []string{"A 5.0k @2.7", "B 6.0k at close"} {
		if !strings.Contains(md, s) {
			t.Errorf("ladder lacks %q", s)
		}
	}
	var pa, pb *Profile
	for _, p := range r.Profiles() {
		switch p.Name {
		case "A":
			pa = p
		case "B":
			pb = p
		}
	}
	if pa == nil || pb == nil || pa.LateBids != 0 || pb.LateBids != 1 {
		t.Errorf("late bids: A %+v B %+v", pa, pb)
	}
}

// Only one reference: no round length (open unusable) -> the CLOSED event's offset; a first event that already
// shows a bid (we joined late) is not an opening.
func TestLadderOneReference(t *testing.T) {
	var b recB
	b.state(0, 0) // round length unknown
	b.auction(1000, 1, 11800, 0, "", "OPEN")
	b.auction(8000, 1, 11800, 5000, "A", "OPEN")
	b.auction(10500, 1, 11800, 5000, "A", "CLOSED") // offset 1300
	b.auction(20000, 2, 31000, 4000, "A", "OPEN")   // joined late: first event already has a bid
	r := Analyze(b.recs, 0)
	if ro := r.Rounds[0]; ro.Timing != "close" || ro.Obs[0].Left != 11800-(8000+1300) {
		t.Errorf("round 1: %q %+v", ro.Timing, ro.Obs)
	}
	if ro := r.Rounds[1]; ro.OpenT != 0 || ro.Timing != "none" || ro.Obs[0].Left != 11000 {
		t.Errorf("round 2: open %d %q %+v", ro.OpenT, ro.Timing, ro.Obs)
	}
	if !strings.Contains(r.Render(), "(uncorrected receive times)") {
		t.Error("round 2 not marked uncorrected")
	}
}

// Three rounds, the third with a 1.4 s clock step back inside it: flagged, the other two not.
func TestLadderClockStep(t *testing.T) {
	var b recB
	b.state(0, 10)
	start := int64(100_000)
	for i, offC := range []int64{1231, 1231, 800 + 431 - 1400} {
		rid := int64(i + 1)
		t0 := start + int64(i)*20_000
		ends := t0 + 800 + 10_000
		b.auction(t0, rid, ends, 0, "", "OPEN")
		b.auction(t0+5000, rid, ends, 1000, "A", "OPEN")
		b.auction(ends-offC, rid, ends, 1000, "A", "CLOSED")
	}
	r := Analyze(b.recs, 0)
	for i, ro := range r.Rounds {
		if (ro.ClockStep != 0) != (i == 2) {
			t.Errorf("round %d: step %d", i+1, ro.ClockStep)
		}
	}
	if s := r.Rounds[2].ClockStep; s > -1300 || s < -1500 {
		t.Errorf("step %d, want about -1400", s)
	}
	if !strings.Contains(r.Render(), "clock step -1.4 s in this round") {
		t.Error("step round not labelled")
	}
	// the bid 5 s in (of an 11 s open-to-close span): offset 800 + 431 x 5/11 if the step came after it (left 4.80 s),
	// -169 - 431 x 6/11 if before (6.20 s)
	o := r.Rounds[2].Obs[0]
	if math.Abs(float64(o.Lo-4804)) > 3 || math.Abs(float64(o.Hi-6203)) > 3 || o.Left < o.Lo || o.Left > o.Hi {
		t.Errorf("step range %+v", o)
	}
	if !strings.Contains(r.Render(), "A 1.0k @4.8-6.2") {
		t.Error("range not rendered")
	}
	if o := r.Rounds[0].Obs[0]; o.Lo != 0 || o.Hi != 0 {
		t.Errorf("range in a round without a step: %+v", o)
	}
}

// The refusal names the cap past MaxText runes: it must be read from the raw payload. Only the number leaves.
func TestDurCapFromRawPayload(t *testing.T) {
	recs := synth()
	msg := "Contract duration must not exceed the limit of 50 ticks"
	if len(Clean(msg)) >= len(msg) || strings.Contains(Clean(msg), "50") {
		t.Fatalf("the test needs a message that Clean cuts before the number: %q", Clean(msg))
	}
	recs = append(recs, scoutlog.Record{Kind: "act", Method: "POST", Path: "/contracts", Status: 400,
		Data: json.RawMessage(`{"error":"` + msg + `"}`)})
	r := Analyze(recs, 0)
	if r.DurCap != 50 {
		t.Fatalf("DurCap %d, want 50", r.DurCap)
	}
	if lo, hi, ok := r.GameTicks(); !ok || lo != 500 || hi != 509 {
		t.Errorf("game ticks %d-%d %v", lo, hi, ok)
	}
	if md := r.Render(); !strings.Contains(md, "duration cap **50 ticks**") || !strings.Contains(md, "**500-509 PLAYING ticks**") {
		t.Error("report lacks the cap and the game length")
	}
	// hostile or absurd caps are ignored; the rest of the message never reaches the report unsanitized
	for _, bad := range []string{`{"error":"limit of 99999999999 ticks"}`, `{"error":"limit of 0 ticks"}`, `{"error":"limit of x ticks"}`} {
		r := Analyze(append(synth(), scoutlog.Record{Kind: "act", Status: 400, Data: json.RawMessage(bad)}), 0)
		if r.DurCap != 0 {
			t.Errorf("%s gave cap %d", bad, r.DurCap)
		}
	}
	evil := scoutlog.Record{Kind: "act", Status: 400, Err: "limit of 7 ticks [x](http://evil) ```"}
	r = Analyze(append(synth(), evil), 0)
	if md := r.Render(); r.DurCap != 7 || strings.Contains(md, "](") || strings.Contains(md, "```") {
		t.Errorf("cap %d from Err; report leaks markup", r.DurCap)
	}
}

// A reconnect mid-tick: the server sends a snapshot of the current tick whose balances already include the
// contracts signed since the tick. It must not anchor a spend (S1: 6 wrong ticks around tick 376).
func TestReplayTickAfterReconnect(t *testing.T) {
	var b recB
	b.add(1, "conn", "open", "", nil)
	b.tick(2000, 1, map[string][2]int64{"A": {50000, 0}})
	b.tick(4000, 2, map[string][2]int64{"A": {50500, 500}})
	b.add(4800, "conn", "open", "", nil)
	b.tick(4806, 2, map[string][2]int64{"A": {40500, 500}}) // replay of tick 2 with a 10k buy inside: ignored
	b.tick(6000, 3, map[string][2]int64{"A": {41000, 1000}})
	b.add(6900, "conn", "open", "", nil)
	b.tick(6905, 3, map[string][2]int64{"A": {41000, 1000}})  // replay of a tick we have: ignored
	b.add(7900, "conn", "open", "", nil)                      // missed tick 4's event during the gap
	b.tick(7905, 4, map[string][2]int64{"A": {35500, 1500}})  // snapshot mid-tick 4: 6k bought since the tick
	b.tick(10000, 5, map[string][2]int64{"A": {36000, 2000}}) // tick 5: normal
	b.tick(12000, 6, map[string][2]int64{"A": {34500, 2500}}) // a 2k buy at tick 6
	r := Analyze(b.recs, 0)
	a := r.Teams["A"]
	if a.Balance[2] != 50500 || a.Balance[3] != 41000 {
		t.Errorf("a replay overwrote a tick: %v", a.Balance)
	}
	if !r.Replay[4] || r.Replay[2] || r.Replay[3] || len(r.Replay) != 1 {
		t.Errorf("replay ticks %v", r.Replay)
	}
	want := []Spend{{Tick: 3, Amount: 10000}, {Tick: 6, Amount: 2000}} // nothing at 4 or 5
	if len(a.Spends) != len(want) {
		t.Fatalf("spends %+v, want %+v", a.Spends, want)
	}
	for i := range want {
		if a.Spends[i] != want[i] {
			t.Errorf("spend %d %+v want %+v", i, a.Spends[i], want[i])
		}
	}
}

// A house registered in the lobby that never played is left out of the profiles and named once.
func TestPhantomLobbyHouse(t *testing.T) {
	recs := synth()
	var b recB
	b.add(1001, "rest", "", "/leaderboard", []any{map[string]any{"teamName": "Ghost 1", "balance": 0}})
	recs = append(b.recs, recs...)
	r := Analyze(recs, 0)
	if len(r.Phantoms) != 1 || r.Phantoms[0] != "Ghost 1" {
		t.Fatalf("phantoms %v", r.Phantoms)
	}
	for _, p := range r.Profiles() {
		if p.Name == "Ghost 1" {
			t.Error("phantom has a profile")
		}
	}
	md := r.Render()
	if !strings.Contains(md, "In the lobby but never in the game (left out below): Ghost 1.") || strings.Contains(md, ". Ghost 1\n") {
		t.Error("phantom line missing")
	}
	// no PLAYING tick seen (log of the auction only): nobody is called a phantom
	var c recB
	c.add(1, "rest", "", "/leaderboard", []any{map[string]any{"teamName": "Ghost 1", "balance": 0}})
	if r := Analyze(c.recs, 0); len(r.Phantoms) != 0 {
		t.Errorf("phantoms without a game: %v", r.Phantoms)
	}
}

// zonesFromRounds used to skip the shelf when the store's zones were already known (the "shelf 0" bug).
func TestShelfFromRoundsWhenZonesKnown(t *testing.T) {
	var b recB
	b.add(1, "sse", "auction", "", map[string]any{"roundId": 1, "storeName": "Mesa", "shelfCapacity": 250,
		"status": "CLOSED", "winOutcome": "NO_BIDS", "zoneNames": []string{"Y"}, "endsAtEpochMs": 5})
	b.add(2, "rest", "", "/game/state", map[string]any{"phase": "PLAYING", "zones": []any{map[string]any{"id": 2, "name": "Y", "storeIds": []int{8}}},
		"stores": []any{map[string]any{"id": 8, "name": "Mesa"}}})
	r := Analyze(b.recs, 0)
	if s := r.Stores[8]; s == nil || s.Shelf != 250 || len(s.Zones) != 1 {
		t.Errorf("Mesa %+v", s)
	}
}

func TestLatencyThreshold(t *testing.T) {
	var xs []latObs
	for d := 20.0; d <= 700; d += 20 {
		xs = append(xs, latObs{d, d > 230})
	}
	xs = append(xs, latObs{150, true}) // one outlier
	l := threshold(xs)
	if l.Below || l.Above || l.Ms < 220 || l.Ms > 240 || l.Fit < 0.95 {
		t.Errorf("latency %+v, want ~230", l)
	}
	all := []latObs{{100, true}, {300, true}, {500, true}}
	if l := threshold(all); !l.Below || l.Ms != 100 || latCell(l) != "<100" {
		t.Errorf("always visible: %+v", l)
	}
	none := []latObs{{100, false}, {300, false}}
	if l := threshold(none); !l.Above || latCell(l) != ">300" {
		t.Errorf("never visible: %+v", l)
	}
}

// End to end: one poll per tick at a delay that cycles 60..660 ms; house F signs within 100 ms of each tick,
// house S after 400 ms; both buy every tick.
func TestLatencyFromPolls(t *testing.T) {
	var b recB
	bal := map[string]int64{"F": 100000, "S": 100000}
	b.add(1, "rest", "", "/leaderboard", []any{map[string]any{"teamName": "F", "balance": bal["F"]}, map[string]any{"teamName": "S", "balance": bal["S"]}})
	for tk := int64(1); tk <= 40; tk++ {
		t0 := tk * 2000
		b.tick(t0, tk, map[string][2]int64{"F": {bal["F"], 0}, "S": {bal["S"], 0}})
		delay := 60 + (tk*37)%600
		seen := map[string]int64{}
		for n, l := range map[string]int64{"F": 100, "S": 400} {
			seen[n] = bal[n]
			if delay > l {
				seen[n] = bal[n] - 1000
			}
			bal[n] -= 1000
		}
		b.recs = append(b.recs, scoutlog.Record{T: t0 + delay + 5, Kind: "rest", Path: "/leaderboard", Status: 200, Ms: 10,
			Data: mustRaw([]any{map[string]any{"teamName": "F", "balance": seen["F"]}, map[string]any{"teamName": "S", "balance": seen["S"]}})})
	}
	r := Analyze(b.recs, 0)
	f, s := r.Lat["F"], r.Lat["S"]
	if f == nil || s == nil {
		t.Fatalf("latencies %v", r.Lat)
	}
	if f.Ms < 80 || f.Ms > 125 || s.Ms < 380 || s.Ms > 425 || f.Fit < 1 || s.Fit < 1 {
		t.Errorf("F %+v S %+v", f, s)
	}
	if md := r.Render(); !strings.Contains(md, "reacts (ms after tick)") || !strings.Contains(md, "**Reaction.**") {
		t.Error("latency column missing")
	}
}

func mustRaw(v any) json.RawMessage {
	b, _ := json.Marshal(v)
	return b
}
