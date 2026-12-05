package main

// Optional player reads (card #126): what the seat could read beyond the stream and the snapshots (the map,
// rivals' stores, the supplier links), from the scout's meta "visibility" and "read" records and the replies
// themselves. The report says plainly when a source was not visible.

import (
	"encoding/json"
	"fmt"
	"sort"
	"strings"
)

// ReadOutcome is the last recorded outcome of one optional read.
type ReadOutcome struct {
	Result, Via string // ok, hidden, refused, ended (refused once the game was over); state, probe, request
	Status      int
	Later       string // a non-ok outcome recorded after an ok one (kept: the ok one is what the game showed)
}

// Link is one ACTIVE supplier link: a drill supplying a store for a house.
type Link struct {
	Supplier, Store int64
	Team            string
}

// LinkSnap is one /admin/supplier-links reply.
type LinkSnap struct {
	Tick  int64
	Links []Link
}

type readsInfo struct {
	Flags      map[string]any // visibility records: flag -> true if ever true, else false, nil = never reported
	Reads      map[string]ReadOutcome
	MapID      int64
	MapFetches int
	MapData    bool // the map reply carried renderer data
	LinkSnaps  []LinkSnap
}

func (r *Room) onMeta(event string, data json.RawMessage) {
	switch event {
	case "visibility":
		var v map[string]any
		if json.Unmarshal(data, &v) != nil {
			return
		}
		if r.R.Flags == nil {
			r.R.Flags = map[string]any{}
		}
		for k, x := range v {
			if old, ok := r.R.Flags[k].(bool); ok && old {
				continue // true once is what the game showed (a finished game reports the engine's defaults)
			}
			if _, isBool := x.(bool); isBool || r.R.Flags[k] == nil {
				r.R.Flags[k] = x
			}
		}
	case "read":
		var m struct {
			Read, Result, Via string
			Status            int
		}
		if json.Unmarshal(data, &m) == nil && m.Read != "" {
			if r.R.Reads == nil {
				r.R.Reads = map[string]ReadOutcome{}
			}
			if old, ok := r.R.Reads[m.Read]; ok && old.Result == "ok" && m.Result != "ok" {
				old.Later = m.Result
				r.R.Reads[m.Read] = old
				return
			}
			r.R.Reads[m.Read] = ReadOutcome{Result: m.Result, Via: m.Via, Status: m.Status}
		}
	}
}

func (r *Room) onMap(data json.RawMessage) {
	var m struct {
		MapID *int64           `json:"mapId"`
		Data  *json.RawMessage `json:"data"`
	}
	if json.Unmarshal(data, &m) != nil {
		return
	}
	r.R.MapFetches++
	if m.MapID != nil {
		r.R.MapID = *m.MapID
	}
	if m.Data != nil && string(*m.Data) != "null" {
		r.R.MapData = true
	}
}

func (r *Room) onLinks(data json.RawMessage, tick int64) {
	var ls []struct {
		SupplierID int64  `json:"supplierId"`
		StoreID    int64  `json:"storeId"`
		TeamName   string `json:"teamName"`
		Status     string `json:"status"`
	}
	if json.Unmarshal(data, &ls) != nil {
		return
	}
	snap := LinkSnap{Tick: tick}
	for _, l := range ls {
		if l.Status != "" && !strings.EqualFold(l.Status, "ACTIVE") {
			continue // spectator/admin also see QUEUED ones; a player sees ACTIVE only
		}
		snap.Links = append(snap.Links, Link{l.SupplierID, l.StoreID, l.TeamName})
	}
	if n := len(r.R.LinkSnaps); n > 0 && r.R.LinkSnaps[n-1].Tick == tick {
		r.R.LinkSnaps[n-1] = snap // several seats' logs: one snapshot per tick
		return
	}
	r.R.LinkSnaps = append(r.R.LinkSnaps, snap)
	r.Visible.Suppliers = true
}

func (r *Room) supName(id int64) string {
	if s, ok := r.Suppliers[id]; ok && s.Name != "" {
		return fmt.Sprintf("%s (%d)", s.Name, s.Price)
	}
	return fmt.Sprintf("drill %d", id)
}

func (r *Room) storeName(id int64) string {
	if s, ok := r.Stores[id]; ok && s.Name != "" {
		return s.Name
	}
	return fmt.Sprintf("store %d", id)
}

// readStatus: one line per source for "What this seat could read".
func (r *Room) readStatus(read string, ok func() string) string {
	o, has := r.R.Reads[read]
	switch {
	case has && o.Result == "ok" && o.Later != "":
		return ok() + " (then refused: the game ended or the host turned it off)"
	case has && o.Result == "ok":
		return ok()
	case has && o.Result == "hidden" && o.Via == "state":
		return "**not visible**: the server's /game/state says it is hidden from players (not asked)"
	case has && o.Result == "hidden":
		return "**not visible**: a rival store's detail carried no inventory or prices"
	case has && o.Result == "refused":
		return fmt.Sprintf("**not visible**: refused (HTTP %d), not asked again", o.Status)
	case has:
		return "**not visible** (" + o.Result + ")"
	}
	return ""
}

// renderReads writes "What this seat could read".
func (r *Room) renderReads(b *strings.Builder) {
	w := func(f string, a ...any) { fmt.Fprintf(b, f, a...) }
	w("## What this seat could read\n\n")
	if r.R.Reads == nil && r.R.Flags == nil && r.R.MapFetches == 0 && len(r.R.LinkSnaps) == 0 {
		w("No read records in this log (recorded before card #126 or by a privileged recorder): see the line above.\n\n")
		return
	}
	w("| source | status |\n|---|---|\n")
	stores := r.readStatus("stores", func() string {
		n := 0
		for _, s := range r.Stores {
			if len(s.Stock) > 0 && s.Owner != "" && !r.us(s.Owner) {
				n++
			}
		}
		return fmt.Sprintf("visible: %d rival stores' stock and prices polled every snapshot", n)
	})
	if stores == "" {
		stores = "unknown (no rival store was probed)"
		if r.Visible.Inventory {
			stores = "visible (spectator/admin recorder)"
		}
	}
	w("| rivals' stock and prices (/stores/{id}) | %s |\n", stores)
	links := r.readStatus("links", func() string {
		return fmt.Sprintf("visible: %d snapshots", len(r.R.LinkSnaps))
	})
	if links == "" {
		links = "not asked"
		if len(r.R.LinkSnaps) > 0 {
			links = fmt.Sprintf("visible: %d snapshots (spectator/admin recorder)", len(r.R.LinkSnaps))
		}
	}
	w("| supplier links: which drill supplies which store (/admin/supplier-links) | %s |\n", links)
	mp := r.readStatus("map", func() string {
		d := "no map data"
		if r.R.MapData {
			d = "with map data"
		}
		return fmt.Sprintf("visible: map %d, %s, fetched %d times", r.R.MapID, d, r.R.MapFetches)
	})
	if mp == "" {
		mp = "**not fetched**"
		if r.R.MapFetches > 0 {
			mp = fmt.Sprintf("visible: map %d, fetched %d times", r.R.MapID, r.R.MapFetches)
		}
	}
	w("| map (/game/map) | %s |\n", mp)
	if r.R.Flags != nil {
		var ks []string
		for k := range r.R.Flags {
			ks = append(ks, k)
		}
		sort.Strings(ks)
		var fs []string
		for _, k := range ks {
			v := "not reported"
			if x, ok := r.R.Flags[k].(bool); ok {
				v = fmt.Sprint(x)
			}
			fs = append(fs, k+" "+v)
		}
		w("| flags the server reported in /game/state (true if ever true) | %s |\n", strings.Join(fs, ", "))
	}
	w("\n")
}

// renderLinks writes the supplier links per house: which drills supply which store over time, and switches.
func (r *Room) renderLinks(b *strings.Builder) {
	if len(r.R.LinkSnaps) == 0 {
		return
	}
	w := func(f string, a ...any) { fmt.Fprintf(b, f, a...) }
	type key struct {
		team  string
		store int64
	}
	seq := map[key][]string{} // "t5 Cheap Drill (20)" each time the store's drill set changed
	last := map[key]string{}
	switches := map[key]int{}
	drills := map[string]map[int64]int{}
	for _, sn := range r.R.LinkSnaps {
		cur := map[key][]int64{}
		for _, l := range sn.Links {
			k := key{l.Team, l.Store}
			if !containsID(cur[k], l.Supplier) {
				cur[k] = append(cur[k], l.Supplier)
			}
			if drills[l.Team] == nil {
				drills[l.Team] = map[int64]int{}
			}
			drills[l.Team][l.Supplier]++
		}
		for k, ids := range cur {
			sort.Slice(ids, func(i, j int) bool { return ids[i] < ids[j] })
			var ns []string
			for _, id := range ids {
				ns = append(ns, r.supName(id))
			}
			set := strings.Join(ns, " + ")
			if last[k] != set {
				if last[k] != "" {
					switches[k]++
				}
				last[k] = set
				if len(seq[k]) < 8 {
					seq[k] = append(seq[k], fmt.Sprintf("t%d %s", sn.Tick, set))
				}
			}
		}
	}
	var keys []key
	for k := range seq {
		keys = append(keys, k)
	}
	sort.Slice(keys, func(i, j int) bool {
		if keys[i].team != keys[j].team {
			return keys[i].team < keys[j].team
		}
		return keys[i].store < keys[j].store
	})
	w("## Supplier links (%d snapshots)\n\n", len(r.R.LinkSnaps))
	w("Which drill supplied which store (ACTIVE contracts), each time the set changed; a switch is a change of drills for a store.\n\n")
	w("| house | store | drills over time | switches |\n|---|---|---|---|\n")
	for _, k := range keys {
		team := k.team
		if r.us(team) {
			team += " [us]"
		}
		w("| %s | %s | %s | %d |\n", team, r.storeName(k.store), strings.Join(seq[k], "; "), switches[k])
	}
	w("\n")
}
