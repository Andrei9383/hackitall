package live

import (
	"context"
	"encoding/json"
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

// Card #65, task 1: no blocking request on the loop while a bid wake-up is due.

// slowServer is a streamServer whose reads can be slow, counting the requests per path.
type slowServer struct {
	*streamServer
	stateDelay, lbDelay atomic.Int64 // ms
	mu                  sync.Mutex
	hits                map[string]int
	bidAt               []time.Time
}

func newSlowServer() *slowServer {
	s := &slowServer{streamServer: &streamServer{fakeServer: &fakeServer{}, streams: make(chan *hijacked, 8)},
		hits: map[string]int{}}
	s.balance.Store(100000)
	s.state.Store(`{"phase":"AUCTION","gameName":"g","tick":0,
		"auctionSettings":{"roundDurationSeconds":10,"bidCooldownMs":500,"maxStoresPerTeam":2},
		"stores":[{"id":1,"name":"A","owner":null},{"id":2,"name":"B","owner":null}],
		"zones":[{"id":10,"name":"Z1","population":300}]}`)
	return s
}

func (s *slowServer) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	s.hits[r.URL.Path]++
	if r.URL.Path == "/auction/bid" {
		s.bidAt = append(s.bidAt, time.Now())
	}
	s.mu.Unlock()
	switch r.URL.Path {
	case "/game/state":
		s.sleep(r, time.Duration(s.stateDelay.Load())*time.Millisecond)
	case "/leaderboard":
		s.sleep(r, time.Duration(s.lbDelay.Load())*time.Millisecond)
	}
	s.streamServer.ServeHTTP(w, r)
}

func (s *slowServer) hit(path string) int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.hits[path]
}

func (s *slowServer) bids() []time.Time {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]time.Time(nil), s.bidAt...)
}

func newSlowDriver(t *testing.T, s *slowServer, st core.Strategy) (*Driver, context.Context) {
	t.Helper()
	ts := httptest.NewServer(s)
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(func() { cancel(); ts.Close() })
	d := New(Options{Server: ts.URL, APIKey: "k", Strategy: st})
	d.w.Me = "us"
	return d, ctx
}

// auctionDriver puts the driver in the AUCTION phase with stores A..D on the map.
func auctionDriver(t *testing.T, d *Driver) {
	t.Helper()
	d.w.ApplyGameState(must[client.GameState](t, `{"phase":"AUCTION","gameName":"g","tick":0,
		"auctionSettings":{"roundDurationSeconds":10,"bidCooldownMs":500,"maxStoresPerTeam":2},
		"stores":[{"id":1,"name":"A"},{"id":2,"name":"B"},{"id":3,"name":"C"},{"id":4,"name":"D"}],
		"zones":[{"id":10,"name":"Z1","population":300}]}`))
	d.gameName, d.started, d.sawLive = "g", true, true
}

func TestReadsOffTheLoop(t *testing.T) {
	s := newSlowServer()
	s.stateDelay.Store(600)
	s.lbDelay.Store(600)
	st := &recStrategy{}
	d, ctx := newSlowDriver(t, s, st)
	auctionDriver(t, d)

	t0 := time.Now()
	d.watch(ctx)
	now := time.Now()
	d.handleEvent(ctx, auctionEv(1, "A", "OPEN", now.UnixMilli()+5000, now))
	d.wakeAt = d.clock.Now() + 1000 // another round's bid is due in 1 s
	d.handleEvent(ctx, auctionEv(1, "A", "CLOSED", now.UnixMilli()+5000, now))
	if dt := time.Since(t0); dt > 300*time.Millisecond {
		t.Fatalf("watchdog + CLOSED held the loop %v (reads take 600 ms)", dt)
	}
	if st.n(core.WhyAuction) != 2 {
		t.Fatalf("strategy calls %d, want 2 (not waiting for the reads)", st.n(core.WhyAuction))
	}
	// A second watchdog tick while the first read is in flight: no second request.
	d.watch(ctx)
	// The answers come back to the loop and are applied there.
	got := map[asyncKind]bool{}
	for len(got) < 2 {
		select {
		case a := <-d.asyncCh:
			d.onAsync(ctx, a)
			got[a.kind] = true
		case <-time.After(3 * time.Second):
			t.Fatalf("background answers: %v", got)
		}
	}
	if !got[asyncWatch] || !got[asyncLeaderboard] {
		t.Fatalf("answers %v", got)
	}
	// The second watchdog request followed the first one's answer.
	select {
	case a := <-d.asyncCh:
		if a.kind != asyncWatch {
			t.Fatalf("unexpected %v", a.kind)
		}
		d.onAsync(ctx, a)
	case <-time.After(3 * time.Second):
		t.Fatal("the watchdog request wanted meanwhile was not sent")
	}
	if n := s.hit("/game/state"); n != 2 {
		t.Fatalf("GET /game/state %d times, want 2 (one in flight at a time)", n)
	}
	// An answer from before a game reset is dropped.
	d.resetGame()
	d.w.Me = "us"
	d.onAsync(ctx, asyncResult{kind: asyncWatch, epoch: d.epoch - 1, gs: must[client.GameState](t, gameStateJSON("FINISHED", "g", 9))})
	if d.w.Phase == core.Finished {
		t.Fatal("a stale watchdog answer was applied")
	}
}

// sniper asks to be woken at bidAfter after the first auction call and bids then.
type sniper struct {
	recStrategy
	bidAfter int64
	mu2      sync.Mutex
	wakeAt   int64
	openAt   time.Time
	sent     bool
}

func (s *sniper) Act(o *core.Obs) ([]core.Action, int64) {
	s.recStrategy.Act(o)
	s.mu2.Lock()
	defer s.mu2.Unlock()
	if len(o.Open) == 0 || s.sent {
		return nil, 0
	}
	if s.wakeAt == 0 {
		s.wakeAt, s.openAt = o.NowMs+s.bidAfter, time.Now()
	}
	if o.NowMs >= s.wakeAt {
		s.sent = true
		return []core.Action{{Kind: core.Bid, Round: o.Open[0].ID, Amount: 10}}, 0
	}
	return nil, s.wakeAt
}

func (s *sniper) opened() time.Time {
	s.mu2.Lock()
	defer s.mu2.Unlock()
	return s.openAt
}

// The whole driver: a round opens, the strategy asks for a wake-up 1.2 s later; 0.8 s in, a round closes
// (GET /leaderboard), and the watchdog reads /game/state every 250 ms; both answer in 700 ms. The bid must
// leave on time (it used to wait for them: up to 0.7 s late).
func TestBidOnTimeDuringSlowReads(t *testing.T) {
	s := newSlowServer()
	st := &sniper{bidAfter: 1200}
	d, ctx := newSlowDriver(t, s, st)
	d.clock.opens = []int64{0}            // the fake server's clock is ours: no Date-header drift in the wake-up
	d.watchEvery = 250 * time.Millisecond // a watchdog GET /game/state (700 ms) always in flight
	done := make(chan error, 1)
	go func() { done <- d.Run(ctx) }()
	h := nextHijacked(t, s.streamServer, 5*time.Second)
	h.head()
	waitFor(t, 3*time.Second, "the start call", func() bool { return st.n(core.WhyStart) == 1 })
	s.stateDelay.Store(700)
	s.lbDelay.Store(700)

	now := time.Now()
	h.event("auction", fmt.Sprintf(`{"roundId":7,"storeName":"A","shelfCapacity":300,"currentHighBid":0,"endsAtEpochMs":%d,"status":"OPEN","zoneNames":["Z1"]}`, now.UnixMilli()+10_000))
	waitFor(t, time.Second, "the round's first call", func() bool { return !st.opened().IsZero() })
	time.Sleep(time.Until(st.opened().Add(800 * time.Millisecond)))
	// Another round (parallel auction) closes: GET /leaderboard. And a watchdog read (the ticker's).
	h.event("auction", fmt.Sprintf(`{"roundId":6,"storeName":"B","shelfCapacity":300,"currentHighBid":5,"currentLeader":"x","endsAtEpochMs":%d,"status":"CLOSED","winOutcome":"HIGH_BIDDER","zoneNames":["Z1"]}`, now.UnixMilli()))
	waitFor(t, time.Second, "GET /leaderboard", func() bool { return s.hit("/leaderboard") >= 1 })

	waitFor(t, 3*time.Second, "the bid", func() bool { return len(s.bids()) == 1 })
	late := s.bids()[0].Sub(st.opened()) - 1200*time.Millisecond
	if late > 350*time.Millisecond || late < -250*time.Millisecond { // a slow read holding it: >= 500 ms late
		t.Fatalf("bid sent %v after its wake-up (a slow read held the loop?)", late)
	}
	select {
	case err := <-done:
		t.Fatalf("driver stopped: %v", err)
	default:
	}
}

// A stream reconnect just before a bid wake-up: the REST reload waits until the wake-up was served.
func TestRefreshDeferredNearWake(t *testing.T) {
	s := newSlowServer()
	st := &recStrategy{}
	d, ctx := newSlowDriver(t, s, st)
	auctionDriver(t, d)
	d.wakeAt = d.clock.Now() + 800
	d.handleEvent(ctx, ev("", `"connected"`))
	if n := s.hit("/game/state"); n != 0 || d.refreshDue.IsZero() {
		t.Fatalf("refresh not deferred: %d GET /game/state", n)
	}
	d.runDeferredRefresh(ctx)
	if s.hit("/game/state") != 0 {
		t.Fatal("deferred refresh ran while the wake-up is near")
	}
	// The wake-up fired (the strategy asked for nothing more): the refresh runs.
	d.wakeAt = 0
	d.runDeferredRefresh(ctx)
	if n := s.hit("/game/state"); n != 1 || !d.refreshDue.IsZero() {
		t.Fatalf("deferred refresh: %d GET /game/state", n)
	}
	// Far from any wake-up a reconnect refreshes at once.
	d.wakeAt = d.clock.Now() + 5000
	d.handleEvent(ctx, ev("", `"connected"`))
	if n := s.hit("/game/state"); n != 2 {
		t.Fatalf("refresh far from a wake-up: %d GET /game/state, want 2", n)
	}
	// Wake-ups that keep coming do not defer it for ever.
	d.wakeAt = d.clock.Now() + 800
	d.handleEvent(ctx, ev("", `"connected"`))
	d.refreshDue = time.Now().Add(-maxRefreshDefer)
	d.runDeferredRefresh(ctx)
	if n := s.hit("/game/state"); n != 3 {
		t.Fatalf("refresh deferred past maxRefreshDefer: %d GET /game/state, want 3", n)
	}
}

// The poll for PLAYING after the last round runs in the background and starts tick 0 on its answer.
func TestPollForPlayingAsync(t *testing.T) {
	s := newSlowServer()
	s.stateDelay.Store(600)
	st := &recStrategy{}
	d, ctx := newSlowDriver(t, s, st)
	auctionDriver(t, d)
	now := time.Now()
	d.handleEvent(ctx, auctionEv(1, "A", "OPEN", now.UnixMilli()+5000, now))
	s.state.Store(gameStateJSON("PLAYING", "g", 0))
	t0 := time.Now()
	d.handleEvent(ctx, auctionEv(1, "A", "CLOSED", now.UnixMilli()+5000, now)) // no round left open: poll
	d.handleTimers(ctx)
	if dt := time.Since(t0); dt > 300*time.Millisecond {
		t.Fatalf("poll held the loop %v (the poll takes 600 ms)", dt)
	}
	for !d.tick0Done {
		select {
		case a := <-d.asyncCh:
			d.onAsync(ctx, a)
		case <-time.After(3 * time.Second):
			t.Fatal("tick 0 not started from the poll's answer")
		}
	}
	if st.n(core.WhyTick) != 1 {
		t.Fatalf("tick calls %d", st.n(core.WhyTick))
	}
}

// A round closes with no bid due soon: the leaderboard and the FALLBACK owner are read before the strategy's
// call, as before card #65 (the strategy learns from each closed round once). Near a bid wake-up they come in
// the background, the owner with a second call.
func TestClosedReadsSyncUnlessNearWake(t *testing.T) {
	s := newSlowServer()
	s.state.Store(`{"phase":"AUCTION","gameName":"g","tick":0,
		"auctionSettings":{"roundDurationSeconds":10,"bidCooldownMs":500,"maxStoresPerTeam":2},
		"stores":[{"id":1,"name":"A","owner":"rival"},{"id":2,"name":"B","owner":null}],
		"zones":[{"id":10,"name":"Z1","population":300}]}`)
	st := &winnerStrategy{}
	d, ctx := newSlowDriver(t, s, st)
	auctionDriver(t, d)
	now := time.Now()
	fallback := func(id int64, store string) client.RawEvent {
		return client.RawEvent{Name: "auction", LocalMs: now.UnixMilli(), Data: json.RawMessage(fmt.Sprintf(
			`{"roundId":%d,"storeName":%q,"shelfCapacity":300,"currentHighBid":50,"currentLeader":"broke","endsAtEpochMs":%d,"status":"CLOSED","winOutcome":"FALLBACK","zoneNames":["Z1"]}`,
			id, store, now.UnixMilli()))}
	}
	d.handleEvent(ctx, auctionEv(1, "A", "OPEN", now.UnixMilli()+5000, now))
	d.handleEvent(ctx, fallback(1, "A"))
	if s.hit("/leaderboard") != 1 || s.hit("/game/state") != 1 {
		t.Fatalf("no wake-up near: leaderboard %d, game state %d, want 1 and 1 before the call", s.hit("/leaderboard"), s.hit("/game/state"))
	}
	if w := st.winner(1); w != "rival" {
		t.Fatalf("the CLOSED call saw winner %q, want rival", w)
	}

	// Near a wake-up: the call comes first (winner unknown), then a second call once /game/state answered.
	s.state.Store(`{"phase":"AUCTION","gameName":"g","tick":0,
		"auctionSettings":{"roundDurationSeconds":10,"bidCooldownMs":500,"maxStoresPerTeam":2},
		"stores":[{"id":1,"name":"A","owner":"rival"},{"id":2,"name":"B","owner":"other"}],
		"zones":[{"id":10,"name":"Z1","population":300}]}`)
	d.handleEvent(ctx, auctionEv(2, "B", "OPEN", now.UnixMilli()+5000, now))
	d.wakeAt = d.clock.Now() + 800
	calls := st.n(core.WhyAuction)
	d.handleEvent(ctx, fallback(2, "B"))
	if st.n(core.WhyAuction) != calls+1 || st.winner(2) != "" {
		t.Fatalf("near a wake-up: calls %d -> %d, winner %q", calls, st.n(core.WhyAuction), st.winner(2))
	}
	for st.winner(2) == "" {
		select {
		case a := <-d.asyncCh:
			d.onAsync(ctx, a)
		case <-time.After(3 * time.Second):
			t.Fatal("the FALLBACK owner never reached the strategy")
		}
	}
	if st.winner(2) != "other" {
		t.Fatalf("winner %q, want other", st.winner(2))
	}
}

// winnerStrategy records the latest winner it saw for each closed round.
type winnerStrategy struct {
	recStrategy
	mu2 sync.Mutex
	won map[int64]string
}

func (s *winnerStrategy) Act(o *core.Obs) ([]core.Action, int64) {
	s.recStrategy.Act(o)
	s.mu2.Lock()
	defer s.mu2.Unlock()
	if s.won == nil {
		s.won = map[int64]string{}
	}
	for _, r := range o.Closed {
		s.won[r.ID] = r.Winner
	}
	return nil, 0
}

func (s *winnerStrategy) winner(id int64) string {
	s.mu2.Lock()
	defer s.mu2.Unlock()
	return s.won[id]
}
