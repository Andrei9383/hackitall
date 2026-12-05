package main

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"hackitall/bot/internal/scoutlog"
)

// rivalStoreGets counts GET /stores/{id} of the rival's stores (11 and 12 in the fake game) beyond the LOBBY
// pass over every store.
func rivalStoreGets(reqs []fakeReq) int {
	n := 0
	for _, r := range reqs {
		if r.Method == http.MethodGet && (r.Path == "/stores/11" || r.Path == "/stores/12") {
			n++
		}
	}
	return n - 2 // the LOBBY pass over every store (shelf sizes) is not a rival poll
}

func visibility(t *testing.T, recs []scoutlog.Record) map[string]any {
	t.Helper()
	var last map[string]any
	for _, r := range recs {
		if r.Kind == "meta" && r.Event == "visibility" {
			last = nil
			if err := json.Unmarshal(r.Data, &last); err != nil {
				t.Fatal(err)
			}
		}
	}
	if last == nil {
		t.Fatal("no visibility record")
	}
	return last
}

// onlyGets: every request outside the game's writes is a GET, and no player request carries the admin header.
func onlyGets(t *testing.T, reqs []fakeReq) {
	t.Helper()
	for _, r := range reqs {
		if r.Header.Get("X-Admin-Secret") != "" {
			t.Errorf("admin header in player mode: %s %s", r.Method, r.Path)
		}
		if (r.Path == "/game/map" || r.Path == "/admin/supplier-links") && r.Method != http.MethodGet {
			t.Errorf("%s %s", r.Method, r.Path)
		}
	}
}

// Everything visible (public stores, supplier links for players): the seat reads the map every phase, polls
// the rival's stores every snapshot and the supplier links every snapshot, and says so in the log.
func TestPlayerReadsVisible(t *testing.T) {
	t.Parallel()
	g := newFakeGame(t)
	g.public, g.links = true, true
	recs := runFake(t, g, options{})
	reqs := g.requests()
	auditWire(t, reqs)
	onlyGets(t, reqs)
	if n := countReq(reqs, "GET", "/game/map"); n < 3 {
		t.Errorf("%d map reads, want one per phase (LOBBY, AUCTION, PLAYING, FINISHED)", n)
	}
	if n := rivalStoreGets(reqs); n < 5 {
		t.Errorf("%d rival store polls, want one per snapshot", n)
	}
	if n := countReq(reqs, "GET", "/admin/supplier-links"); n < 5 {
		t.Errorf("%d supplier-link reads, want one per snapshot", n)
	}
	v := visibility(t, recs) // the last one: FINISHED reports the engine's defaults and is not recorded
	if v["supplierAssociations"] != true || v["rivalPrices"] != true {
		t.Errorf("visibility %v", v)
	}
	notes := strings.Join(metaNotes(recs, "read"), " | ")
	for _, want := range []string{"map: ok", "stores: ok", "links: ok", "links: refused after the game ended"} {
		if !strings.Contains(notes, want) {
			t.Errorf("read notes %q lack %q", notes, want)
		}
	}
	if strings.Contains(notes, "not asked again") {
		t.Errorf("the end-of-game 403 was taken for a refusal: %q", notes)
	}
}

// Nothing visible (the engine's defaults): no supplier-link request at all (the state says they are hidden),
// at most one rival store probe per phase, and the log says what was hidden.
func TestPlayerReadsHidden(t *testing.T) {
	t.Parallel()
	g := newFakeGame(t)
	recs := runFake(t, g, options{})
	reqs := g.requests()
	auditWire(t, reqs)
	onlyGets(t, reqs)
	if n := countReq(reqs, "GET", "/admin/supplier-links"); n != 0 {
		t.Errorf("%d supplier-link reads while /game/state says hidden", n)
	}
	if n := rivalStoreGets(reqs); n > 2 {
		t.Errorf("%d rival store reads with private stores, want at most one probe", n)
	}
	if n := countReq(reqs, "GET", "/game/map"); n < 3 {
		t.Errorf("%d map reads", n)
	}
	v := visibility(t, recs)
	if v["supplierAssociations"] != false || v["rivalPrices"] != false {
		t.Errorf("visibility %v", v)
	}
	notes := strings.Join(metaNotes(recs, "read"), " | ")
	for _, want := range []string{"links: hidden", "stores: hidden", "map: ok"} {
		if !strings.Contains(notes, want) {
			t.Errorf("read notes %q lack %q", notes, want)
		}
	}
}

// A server that does not report the flag and refuses the links (403): asked once, refused, never again.
func TestPlayerLinksRefused(t *testing.T) {
	t.Parallel()
	g := newFakeGame(t)
	g.noFlags = true
	recs := runFake(t, g, options{})
	reqs := g.requests()
	onlyGets(t, reqs)
	if n := countReq(reqs, "GET", "/admin/supplier-links"); n != 1 {
		t.Errorf("%d supplier-link reads, want exactly one (then stop on 403)", n)
	}
	notes := strings.Join(metaNotes(recs, "read"), " | ")
	if !strings.Contains(notes, "links: refused: HTTP 403") || strings.Count(notes, "links:") != 1 {
		t.Errorf("read notes %q", notes)
	}
}
