package main

import (
	"reflect"
	"testing"
)

// Card #105: diverse rooms draw their field per episode seed, deterministically, with 16-24 houses.
func TestDiverseRoomsEpisodes(t *testing.T) {
	rooms, err := builtinRooms("diverse")
	if err != nil || len(rooms) != 2 {
		t.Fatalf("diverse rooms: %v %d", err, len(rooms))
	}
	a, err := makeEpisodes(rooms, 40, 105, 600, false, 0)
	if err != nil {
		t.Fatal(err)
	}
	b, _ := makeEpisodes(rooms, 40, 105, 600, false, 0)
	sizes := map[int]bool{}
	for i, e := range a {
		n := 1 + len(e.opps)
		if n < 16 || n > 24 || len(e.lats) != n || len(e.seeds) != n {
			t.Fatalf("episode %d: %d houses, %d latencies, %d seeds", i, n, len(e.lats), len(e.seeds))
		}
		if e.cfg.PlayingTicks != 500 || len(e.m.Stores) == 0 || !e.hide {
			t.Fatalf("episode %d: ticks %d, %d stores, hidden %v", i, e.cfg.PlayingTicks, len(e.m.Stores), e.hide)
		}
		sizes[n] = true
		if !reflect.DeepEqual(e.opps, b[i].opps) || !reflect.DeepEqual(e.lats, b[i].lats) || e.m.Name != b[i].m.Name {
			t.Fatalf("episode %d differs between two builds", i)
		}
	}
	if len(sizes) < 3 {
		t.Fatalf("house counts %v: not diverse", sizes)
	}
}
