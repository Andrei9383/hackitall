package main

import (
	"encoding/json"
	"fmt"
	"math/rand"
	"os"
	"sort"
	"testing"

	"hackitall/bot/internal/core"
	"hackitall/bot/internal/sim"
)

func TestZZDiagCollapse(t *testing.T) {
	if os.Getenv("DIAG_COLLAPSE") == "" {
		t.Skip()
	}
	rooms, err := readRooms(findFile("tune/gauntlet/sunday-bal.json"))
	if err != nil {
		t.Fatal(err)
	}
	netJitterMs, netSkewMs = 10, 10
	testVariantBase = 1000 + 100*(139854%100000)
	eps, err := makeEpisodes(rooms, 108, 139854*1_000_003+500_000, 500, true, 0)
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range eps {
		if e.seed != 139854919568 {
			continue
		}
		for _, pf := range []string{"tune/gauntlet/tuned/t9080.json", "tune/gauntlet/tuned/t9080-c163.json"} {
			base := readJSONMap("params/default.json")
			for k, v := range readJSONMap(pf) {
				base[k] = v
			}
			params, _ := json.Marshal(base)
			us, _ := core.New("spice", params, e.seeds[0])
			houses := []sim.House{{Name: "us", Strategy: us, LatencyMs: e.lats[0]}}
			for k, o := range e.opps {
				s, _ := core.New(o.name, o.params, e.seeds[k+1])
				houses = append(houses, sim.House{Name: fmt.Sprintf("o%d", k), Strategy: s, LatencyMs: e.lats[k+1]})
			}
			for k := range houses {
				if k < len(e.skews) {
					houses[k].ClockSkewMs = e.skews[k]
				}
				if k < len(e.jits) {
					houses[k].JitterMs = e.jits[k]
				}
			}
			r := rand.New(rand.NewSource(e.seed))
			perm := r.Perm(len(houses))
			seated := make([]sim.House, len(houses))
			for to, from := range perm {
				seated[to] = houses[from]
			}
			res, err := sim.Run(e.m, e.cfg, seated, sim.Options{Seed: e.seed, MapVisible: e.room.Visible, HideTicks: e.hide, JitterMs: netJitterMs})
			if err != nil {
				t.Fatal(err)
			}
			for _, h := range res.Houses {
				if h.Name == "us" {
					fmt.Printf("DIAG %s rank %d score %d\n", pf, h.Rank, h.Score)
				}
			}
			rep := us.(interface{ Report() map[string]float64 }).Report()
			var ks []string
			for k := range rep {
				ks = append(ks, k)
			}
			sort.Strings(ks)
			for _, k := range ks {
				fmt.Printf("REP %s %s=%.0f\n", pf, k, rep[k])
			}
		}
	}
}
