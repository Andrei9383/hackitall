package main

// Optional player reads (card #126): everything a player key may read beyond the stream and the snapshots.
//   - GET /game/map once per phase and after every stream (re)connect.
//   - GET /stores/{id} of every owned store each snapshot, when the game makes stores public (rivals' prices in
//     /game/state, or a rival store's detail with inventory); bounded by --store-poll and --max-rps.
//   - GET /admin/supplier-links when the game shows supplier links to players (the engine's
//     playerSupplierAssociationsVisibility, reported as supplierAssociationsVisible in /game/state): tried once
//     per phase, then every snapshot while it answers 2xx; a refusal (4xx) stops it for the game. When
//     /game/state says the links are hidden it is never asked (the engine checks exactly that flag: the request
//     could only be refused).
//
// Every flag the server reported and every optional read's outcome is a meta record ("visibility", "read"), so
// the report can say what was visible and what was not. Reads only: GET, whitelisted paths, no admin secret in
// player mode.

import (
	"encoding/json"
	"fmt"
	"strings"

	"hackitall/bot/internal/core"
	"hackitall/bot/internal/scoutlog"
)

// tri: 0 unknown, 1 yes, -1 no.
type tri int8

type reads struct {
	flags      string            // last recorded visibility record
	stores     tri               // rivals' store details (inventory, prices) readable
	links      tri               // /admin/supplier-links readable by this key
	linksAsked map[string]bool   // phase -> tried once
	probed     map[string]bool   // phase -> a rival store probed once
	mapAt      map[string]bool   // phase -> map fetched
	said       map[string]string // read -> last outcome recorded
}

func newReads() *reads {
	return &reads{linksAsked: map[string]bool{}, probed: map[string]bool{}, mapAt: map[string]bool{}, said: map[string]string{}}
}

// note records a read's outcome once per change: data {read, result (ok, hidden, refused), via (state, probe,
// request), status} for the report (short words: the report cuts every string to 32 characters), and a note
// for a human reading the raw log.
func (s *scout) note(read, result, via string, status int, text string) {
	key := fmt.Sprint(result, via, status)
	if s.rd.said[read] == key {
		return
	}
	s.rd.said[read] = key
	data, _ := json.Marshal(map[string]any{"read": read, "result": result, "via": via, "status": status})
	s.rec.Write(scoutlog.Record{Kind: "meta", Event: "read", Note: read + ": " + text, Data: data})
}

// wantMap asks for the map when this phase has none yet (force: after a stream reconnect).
func (s *scout) wantMap(force bool) {
	p := string(s.w.phase)
	if force || !s.rd.mapAt[p] {
		s.rd.mapAt[p] = true
		s.request(pMap)
	}
}

// snapshotKinds: what a tick snapshot fetches.
func (s *scout) snapshotKinds() int {
	k := pState | pSuppliers | pLeaderboard
	if s.privileged() || s.rd.stores > 0 {
		k |= pOwnedStores
	}
	if s.privileged() || s.rd.links > 0 {
		k |= pLinks
	}
	return k
}

// onStateReads reads the visibility flags of a 2xx /game/state and decides the optional reads.
func (s *scout) onStateReads(data []byte) {
	var st scoutlog.State
	if json.Unmarshal(data, &st) != nil {
		return
	}
	s.wantMap(false)
	if s.w.phase == core.Finished {
		return // the engine has no active game any more: it reports its defaults (everything hidden)
	}
	rivalStores, rivalPrices := 0, 0
	var probe int64
	for _, x := range st.Stores {
		if x.Owner == "" || x.Owner == s.w.me {
			continue
		}
		rivalStores++
		if probe == 0 {
			probe = x.ID
		}
		if x.Pricing != nil {
			rivalPrices++
		}
	}
	flag := func(b *bool) any {
		if b == nil {
			return nil // not reported by this server
		}
		return *b
	}
	v := map[string]any{"storeRevenue": flag(st.StoreRevenueVisible), "storeRevenueSummary": flag(st.StoreRevenueSummaryVisible),
		"supplierAssociations": flag(st.SupplierAssociationsVisible), "rivalPrices": nil}
	if rivalStores > 0 {
		v["rivalPrices"] = rivalPrices > 0
	}
	if b, err := json.Marshal(v); err == nil && string(b) != s.rd.flags {
		s.rd.flags = string(b)
		s.rec.Write(scoutlog.Record{Kind: "meta", Event: "visibility", Data: b})
	}
	if s.privileged() {
		return
	}
	p := string(s.w.phase)
	if rivalPrices > 0 && s.rd.stores <= 0 {
		s.rd.stores = 1
		s.note("stores", "ok", "state", 0, "ok: rivals' prices in /game/state, polling owned stores")
	}
	if s.rd.stores == 0 && probe != 0 && !s.rd.probed[p] && s.storeJobs != nil {
		s.rd.probed[p] = true
		select {
		case s.storeJobs <- []int64{probe}:
		default:
		}
	}
	switch sa := st.SupplierAssociationsVisible; {
	case s.rd.links < 0:
	case sa != nil && !*sa:
		s.rd.links = -1
		s.note("links", "hidden", "state", 0, "hidden: /game/state reports supplier links not visible to players, not asked")
	case s.rd.links == 0 && !s.rd.linksAsked[p]:
		s.rd.linksAsked[p] = true
		s.request(pLinks)
	}
}

// onReadReply handles the optional reads' answers (any status); it runs before onReply.
func (s *scout) onReadReply(r reply) {
	switch {
	case r.path == "/game/map":
		if r.status/100 == 2 {
			s.note("map", "ok", "request", r.status, "ok")
		} else {
			s.note("map", "refused", "request", r.status, fmt.Sprintf("refused: HTTP %d", r.status))
		}
	case r.path == "/admin/supplier-links" && !s.privileged():
		switch {
		case r.status/100 == 2:
			if s.rd.links <= 0 {
				s.rd.links = 1
				s.note("links", "ok", "request", r.status, "ok: polling every snapshot")
			}
		case s.rd.links < 0: // already settled (a request that was in flight)
		case r.status/100 == 4 && s.rd.links > 0:
			// After 2xx answers: the game is over (the engine has no active game and falls back to its defaults;
			// the stream may not have said FINISHED yet) or the host turned the links off.
			s.rd.links = -1
			s.note("links", "ended", "request", r.status, fmt.Sprintf("refused after the game ended: HTTP %d", r.status))
		case r.status/100 == 4:
			s.rd.links = -1
			s.note("links", "refused", "request", r.status, fmt.Sprintf("refused: HTTP %d, not asked again this game", r.status))
		}
	case strings.HasPrefix(r.path, "/stores/") && !s.privileged() && r.status/100 == 2 && s.rd.stores == 0:
		var d struct {
			Owner     string           `json:"owner"`
			Inventory *json.RawMessage `json:"inventory"`
		}
		if json.Unmarshal(r.data, &d) != nil || d.Owner == "" || d.Owner == s.w.me {
			return
		}
		if d.Inventory != nil {
			s.rd.stores = 1
			s.note("stores", "ok", "probe", r.status, "ok: a rival store's detail shows its inventory, polling owned stores")
		} else {
			s.rd.stores = -1
			s.note("stores", "hidden", "probe", r.status, "hidden: a rival store's detail has no inventory or prices")
		}
	}
}

// resetReads: a new game on the same server.
func (s *scout) resetReads() { s.rd = newReads() }
