package live

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"hackitall/bot/internal/client"
	"hackitall/bot/internal/core"
)

// Card #65, task 4: tick 0 reads in parallel, the duration probe alongside them.

// tick0Server answers every request after rtt: /game/state in PLAYING tick 0 with store 1 ours, a duration
// probe refused with the cap, and records when each request arrived.
type tick0Server struct {
	rtt  time.Duration
	mu   sync.Mutex
	hits map[string][]time.Time
}

func (s *tick0Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	s.hits[r.Method+" "+r.URL.Path] = append(s.hits[r.Method+" "+r.URL.Path], time.Now())
	s.mu.Unlock()
	select {
	case <-r.Context().Done():
		return
	case <-time.After(s.rtt):
	}
	w.Header().Set("Content-Type", "application/json")
	switch {
	case r.URL.Path == "/game/state":
		fmt.Fprint(w, `{"phase":"PLAYING","gameName":"g","tick":0,
			"auctionSettings":{"roundDurationSeconds":10,"bidCooldownMs":500,"maxStoresPerTeam":2},
			"stores":[{"id":1,"name":"A","owner":"us"},{"id":2,"name":"B","owner":"x"}],
			"zones":[{"id":10,"name":"Z1","population":300}]}`)
	case r.URL.Path == "/teams/me":
		fmt.Fprint(w, `{"teamName":"us","balance":80000}`)
	case r.URL.Path == "/suppliers":
		fmt.Fprint(w, `[{"id":5,"name":"S","pricePerUnit":18,"capacityPerTick":500,"usedCapacity":0}]`)
	case r.URL.Path == "/leaderboard":
		fmt.Fprint(w, `[]`)
	case r.URL.Path == "/stores/1":
		fmt.Fprint(w, `{"id":1,"name":"A","shelfCapacity":300,"owner":"us"}`)
	case r.Method == http.MethodPost && r.URL.Path == "/contracts":
		w.WriteHeader(http.StatusBadRequest)
		fmt.Fprint(w, `{"code":"VALIDATION","error":"durationTicks exceeds the limit of 20 ticks"}`)
	default:
		w.WriteHeader(http.StatusNotFound)
		fmt.Fprint(w, `{"error":"not here"}`)
	}
}

func (s *tick0Server) n(key string) int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.hits[key])
}

// capStrategy records the duration cap and the balance each call saw.
type capStrategy struct {
	recStrategy
	maxDur  []int
	balance []int64
}

func (s *capStrategy) Act(o *core.Obs) ([]core.Action, int64) {
	s.recStrategy.Act(o)
	s.mu.Lock()
	s.maxDur = append(s.maxDur, o.Set.MaxContractDur)
	s.balance = append(s.balance, o.Balance)
	s.mu.Unlock()
	return nil, 0
}

func TestTick0Parallel(t *testing.T) {
	const rtt = 100 * time.Millisecond
	srv := &tick0Server{rtt: rtt, hits: map[string][]time.Time{}}
	ts := httptest.NewServer(srv)
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(func() { cancel(); ts.Close() })
	st := &capStrategy{}
	d := New(Options{Server: ts.URL, APIKey: "k", Strategy: st})
	d.w.Me = "us"
	// The end of the auction: the world knows the map, the supplier, and that we won store A.
	d.w.ApplyGameState(must[client.GameState](t, `{"phase":"AUCTION","gameName":"g","tick":0,
		"auctionSettings":{"roundDurationSeconds":10,"bidCooldownMs":500,"maxStoresPerTeam":2},
		"stores":[{"id":1,"name":"A","owner":"us"},{"id":2,"name":"B"}],
		"zones":[{"id":10,"name":"Z1","population":300}]}`))
	d.w.ApplySuppliers([]client.Supplier{{Id: 5, Name: "S", PricePerUnit: 18, CapacityPerTick: 500}})
	d.gameName, d.started, d.sawLive, d.mapTried = "g", true, true, true

	t0 := time.Now()
	d.startPlaying(ctx)
	elapsed := time.Since(t0)
	if st.n(core.WhyTick) != 1 {
		t.Fatalf("tick-0 calls %d", st.n(core.WhyTick))
	}
	// Serial it was ~6 round trips (state, me, suppliers, leaderboard, stores, probe); now one.
	if elapsed > 4*rtt { // parallel: 2 round trips; serial: 6 (2 of slack for a loaded machine, card #149)
		t.Fatalf("tick 0 took %v (round trip %v): not parallel", elapsed, rtt)
	}
	st.mu.Lock()
	gotDur, gotBal := st.maxDur[len(st.maxDur)-1], st.balance[len(st.balance)-1]
	st.mu.Unlock()
	if gotDur != 20 || d.w.Set.PlayingTicks != 200 {
		t.Fatalf("tick-0 call saw duration cap %d (playing ticks %d), want 20 (200): the probe answer first", gotDur, d.w.Set.PlayingTicks)
	}
	if gotBal != 80000 {
		t.Fatalf("tick-0 call saw balance %d, want 80000", gotBal)
	}
	for _, k := range []string{"GET /game/state", "GET /teams/me", "GET /suppliers", "GET /stores/1", "POST /contracts"} {
		if srv.n(k) != 1 {
			t.Fatalf("%s sent %d times", k, srv.n(k))
		}
	}
	// The leaderboard is read in the background, after the call.
	select {
	case a := <-d.asyncCh:
		if a.kind != asyncLeaderboard {
			t.Fatalf("background read %v", a.kind)
		}
		d.onAsync(ctx, a)
	case <-time.After(2 * time.Second):
		t.Fatal("no background leaderboard read")
	}
}

// Store and supplier unknown before tick 0 (a restart right at the start): the probe follows the reads.
func TestTick0ProbeAfterReadsWhenNothingKnown(t *testing.T) {
	srv := &tick0Server{rtt: 20 * time.Millisecond, hits: map[string][]time.Time{}}
	ts := httptest.NewServer(srv)
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(func() { cancel(); ts.Close() })
	st := &capStrategy{}
	d := New(Options{Server: ts.URL, APIKey: "k", Strategy: st})
	d.w.Me = "us"
	d.gameName, d.started, d.sawLive, d.mapTried = "g", true, true, true
	d.startPlaying(ctx)
	if srv.n("POST /contracts") != 1 || d.w.Set.MaxContractDur != 20 {
		t.Fatalf("probe %d, cap %d", srv.n("POST /contracts"), d.w.Set.MaxContractDur)
	}
	st.mu.Lock()
	defer st.mu.Unlock()
	if st.maxDur[len(st.maxDur)-1] != 20 {
		t.Fatal("tick-0 call before the probe answered")
	}
	if srv.n("GET /stores/1") != 1 {
		t.Fatalf("our store (known only from /game/state) fetched %d times", srv.n("GET /stores/1"))
	}
}

// The startup refresh reads in parallel too: the map's stores (unknown before /game/state) come in a second batch.
func TestRefreshParallelStartup(t *testing.T) {
	const rtt = 100 * time.Millisecond
	srv := &tick0Server{rtt: rtt, hits: map[string][]time.Time{}}
	ts := httptest.NewServer(srv)
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(func() { cancel(); ts.Close() })
	st := &capStrategy{}
	d := New(Options{Server: ts.URL, APIKey: "k", Strategy: st})
	d.w.Me = "us"
	t0 := time.Now()
	d.refresh(ctx, true)
	elapsed := time.Since(t0)
	if st.n(core.WhyStart) != 1 || d.gameName != "g" {
		t.Fatalf("start calls %d, game %q", st.n(core.WhyStart), d.gameName)
	}
	// state, me, suppliers, leaderboard, map at once, then the stores: 2 round trips (was 6).
	if elapsed > 4*rtt { // 2 of slack for a loaded machine (card #149)
		t.Fatalf("startup refresh took %v (round trip %v)", elapsed, rtt)
	}
	if srv.n("GET /stores/1") != 1 || srv.n("GET /stores/2") != 1 || srv.n("GET /game/map") != 1 {
		t.Fatalf("stores 1:%d 2:%d map:%d", srv.n("GET /stores/1"), srv.n("GET /stores/2"), srv.n("GET /game/map"))
	}
	if !d.w.ShelfKnown(1) {
		t.Fatal("store 1's shelf not applied")
	}
}

// GET /game/state fails at startup: the map read sent alongside is dropped with it, and the next refresh
// asks for the map again (it used to be marked as tried: never read that game).
func TestRefreshRetriesMapAfterFailedState(t *testing.T) {
	srv := &failStateOnce{tick0Server: &tick0Server{rtt: 5 * time.Millisecond, hits: map[string][]time.Time{}}}
	ts := httptest.NewServer(srv)
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(func() { cancel(); ts.Close() })
	d := New(Options{Server: ts.URL, APIKey: "k", Strategy: &capStrategy{}})
	d.w.Me = "us"
	d.refresh(ctx, true)
	if d.started || srv.n("GET /game/map") != 1 {
		t.Fatalf("first refresh: started %v, map reads %d", d.started, srv.n("GET /game/map"))
	}
	d.refresh(ctx, true)
	if !d.started || srv.n("GET /game/map") != 2 {
		t.Fatalf("second refresh: started %v, map reads %d, want the map asked again", d.started, srv.n("GET /game/map"))
	}
	d.refresh(ctx, true)
	if srv.n("GET /game/map") != 2 {
		t.Fatalf("map read %d times: once answered with the state it is not asked again", srv.n("GET /game/map"))
	}
}

// failStateOnce answers the first GET /game/state with a 500.
type failStateOnce struct {
	*tick0Server
	failed atomic.Bool
}

func (f *failStateOnce) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path == "/game/state" && f.failed.CompareAndSwap(false, true) {
		w.WriteHeader(http.StatusInternalServerError)
		fmt.Fprint(w, `{"error":"boom"}`)
		return
	}
	f.tick0Server.ServeHTTP(w, r)
}
