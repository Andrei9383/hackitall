package live

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"hackitall/bot/internal/client"
	"hackitall/bot/internal/core"
)

// Card #104: the fast tick-0 path (Options.FastTick0).

// fast0Server records every request (arrival and answer times) and answers: reads after readDelay (PLAYING tick
// 0, store 1 ours), the duration probe (a contract of 10^9 ticks) refused with the cap after writeDelay (the
// first wrongPhase probes refused WRONG_PHASE), other contracts and prices accepted after writeDelay.
type fast0Server struct {
	readDelay, writeDelay time.Duration
	wrongPhase            atomic.Int32
	balance               atomic.Int64
	phase                 string // of GET /game/state (default PLAYING)

	mu   sync.Mutex
	reqs []fast0Req
}

type fast0Req struct {
	key        string // "GET /game/state", "probe", "sign", "price", ...
	start, end time.Time
}

func (s *fast0Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	start := time.Now()
	key := r.Method + " " + r.URL.Path
	body, _ := io.ReadAll(r.Body)
	delay := s.readDelay
	if r.Method != http.MethodGet {
		delay = s.writeDelay
	}
	switch {
	case r.Method == http.MethodPost && r.URL.Path == "/contracts":
		var c client.ContractRequest
		_ = json.Unmarshal(body, &c)
		key = "sign"
		if c.DurationTicks >= 1_000_000 {
			key = "probe"
		}
	case r.Method == http.MethodPut:
		key = "price"
	}
	select {
	case <-r.Context().Done():
		return
	case <-time.After(delay):
	}
	defer func() {
		s.mu.Lock()
		s.reqs = append(s.reqs, fast0Req{key: key, start: start, end: time.Now()})
		s.mu.Unlock()
	}()
	w.Header().Set("Content-Type", "application/json")
	phase := s.phase
	if phase == "" {
		phase = "PLAYING"
	}
	switch key {
	case "probe":
		if s.wrongPhase.Add(-1) >= 0 {
			w.WriteHeader(http.StatusConflict)
			fmt.Fprint(w, `{"code":"WRONG_PHASE","error":"Supplier contracts are only available during PLAYING"}`)
			return
		}
		w.WriteHeader(http.StatusBadRequest)
		fmt.Fprint(w, `{"error":"Contract duration must not exceed the limit of 20 ticks"}`)
	case "sign", "price":
		fmt.Fprint(w, `{}`)
	case "GET /game/state":
		fmt.Fprintf(w, `{"phase":%q,"gameName":"g","tick":0,
			"auctionSettings":{"startingBalance":100000,"roundDurationSeconds":10,"bidCooldownMs":500,"maxStoresPerTeam":2},
			"stores":[{"id":1,"name":"A","owner":"us"},{"id":2,"name":"B","owner":"x"}],
			"zones":[{"id":10,"name":"Z1","population":300}]}`, phase)
	case "GET /teams/me":
		fmt.Fprintf(w, `{"teamName":"us","balance":%d}`, s.balance.Load())
	case "GET /suppliers":
		fmt.Fprint(w, `[{"id":5,"name":"S","pricePerUnit":18,"capacityPerTick":500,"usedCapacity":0}]`)
	case "GET /leaderboard":
		fmt.Fprintf(w, `[{"teamName":"us","score":%d,"balance":%d}]`, s.balance.Load(), s.balance.Load())
	case "GET /stores/1":
		fmt.Fprint(w, `{"id":1,"name":"A","shelfCapacity":300,"owner":"us"}`)
	default:
		w.WriteHeader(http.StatusNotFound)
		fmt.Fprint(w, `{"error":"not here"}`)
	}
}

func (s *fast0Server) all(key string) []fast0Req {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []fast0Req
	for _, q := range s.reqs {
		if key == "" || q.key == key {
			out = append(out, q)
		}
	}
	return out
}

// bookStrategy: at tick 0 of PLAYING it prices store 1 and signs one contract for it at the duration cap; it
// records what each call saw.
type bookStrategy struct {
	mu    sync.Mutex
	calls []bookCall
}

type bookCall struct {
	why     core.Why
	phase   core.Phase
	tick    int64
	maxDur  int
	balance int64
	used    int
	mine    int
	at      time.Time
}

func (s *bookStrategy) Name() string { return "book" }
func (s *bookStrategy) Act(o *core.Obs) ([]core.Action, int64) {
	s.mu.Lock()
	defer s.mu.Unlock()
	c := bookCall{why: o.Why, phase: o.Phase, tick: o.Tick, maxDur: o.Set.MaxContractDur, balance: o.Balance,
		mine: len(o.Mine), at: time.Now()}
	for _, sp := range o.Suppliers {
		c.used += sp.Used
	}
	s.calls = append(s.calls, c)
	if o.Phase == core.Playing && o.Tick == 0 && o.Why == core.WhyTick && o.Set.MaxContractDur > 0 {
		return []core.Action{
			{Kind: core.SetPrice, Store: 1, Price: 40, Tag: "p"},
			{Kind: core.Sign, Supplier: 5, Store: 1, Qty: 10, Price: 18, Dur: o.Set.MaxContractDur, Tag: "open"},
		}, 0
	}
	return nil, 0
}

func (s *bookStrategy) tick0Calls() []bookCall {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []bookCall
	for _, c := range s.calls {
		if c.why == core.WhyTick && c.phase == core.Playing && c.tick == 0 {
			out = append(out, c)
		}
	}
	return out
}

func (s *bookStrategy) n(why core.Why) int {
	s.mu.Lock()
	defer s.mu.Unlock()
	n := 0
	for _, c := range s.calls {
		if c.why == why {
			n++
		}
	}
	return n
}

// auctionEnd builds a fast driver at the end of an auction: stores A (1) and B (2), one supplier read in LOBBY
// (with a stale load of 40), round 1 (store A) won by us for 30,000, round 2 (store B) open, and a balance that
// does not show the 30,000 yet (the leaderboard read after round 1 has not landed).
func auctionEnd(t *testing.T, s *fast0Server) (*Driver, *bookStrategy, context.Context) {
	t.Helper()
	ts := httptest.NewServer(s)
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(func() { cancel(); ts.Close() })
	st := &bookStrategy{}
	d := New(Options{Server: ts.URL, APIKey: "k", Strategy: st, FastTick0: true})
	d.w.Me = "us"
	d.w.ApplyGameState(must[client.GameState](t, `{"phase":"AUCTION","gameName":"g","tick":0,
		"auctionSettings":{"startingBalance":100000,"roundDurationSeconds":10,"bidCooldownMs":500,"maxStoresPerTeam":2},
		"stores":[{"id":1,"name":"A"},{"id":2,"name":"B"}],
		"zones":[{"id":10,"name":"Z1","population":300}]}`))
	d.w.ApplySuppliers([]client.Supplier{{Id: 5, Name: "S", PricePerUnit: 18, CapacityPerTick: 500, UsedCapacity: 40}})
	d.w.Balance = 100000
	d.gameName, d.started, d.sawLive, d.mapTried = "g", true, true, true
	end := time.Now().UnixMilli()
	d.w.ApplyAuction(must[client.AuctionEvent](t, fmt.Sprintf(`{"roundId":1,"storeName":"A","shelfCapacity":300,
		"currentHighBid":30000,"currentLeader":"us","endsAtEpochMs":%d,"status":"CLOSED","winOutcome":"HIGH_BIDDER",
		"zoneNames":["Z1"]}`, end-10000)), end)
	d.w.ApplyAuction(must[client.AuctionEvent](t, fmt.Sprintf(`{"roundId":2,"storeName":"B","shelfCapacity":250,
		"currentHighBid":20000,"currentLeader":"x","endsAtEpochMs":%d,"status":"OPEN","zoneNames":["Z1"]}`, end)), end)
	s.balance.Store(70000) // the server's balance: 100,000 - our 30,000
	return d, st, ctx
}

// lastClose is the CLOSED event of round 2, the last one.
func lastClose() client.RawEvent {
	return ev("auction", fmt.Sprintf(`{"roundId":2,"storeName":"B","shelfCapacity":250,"currentHighBid":20000,
		"currentLeader":"x","endsAtEpochMs":%d,"status":"CLOSED","winOutcome":"HIGH_BIDDER","zoneNames":["Z1"]}`,
		time.Now().UnixMilli()))
}

// pumpAsync applies background answers until kind has been applied.
func pumpAsync(t *testing.T, d *Driver, ctx context.Context, kind asyncKind, within time.Duration) {
	t.Helper()
	deadline := time.After(within)
	for {
		select {
		case a := <-d.asyncCh:
			d.onAsync(ctx, a)
			if a.kind == kind {
				return
			}
		case <-deadline:
			t.Fatalf("no background answer of kind %d within %v", kind, within)
		}
	}
}

// The last round's CLOSED event starts PLAYING: the probe is the first request, the tick-0 call follows its
// answer (with the cap, the auction's balance and empty drills) long before the slow reads answer, and the
// Sign does not wait for the SetPrice. The background refresh lands after the Sign went out: it must not put
// back the pre-sign balance.
func TestFastTick0SignsBeforeReads(t *testing.T) {
	s := &fast0Server{readDelay: 400 * time.Millisecond, writeDelay: 40 * time.Millisecond}
	d, st, ctx := auctionEnd(t, s)
	startWorker(d, ctx)

	t0 := time.Now()
	d.handleEvent(ctx, lastClose())
	if el := time.Since(t0); el > 250*time.Millisecond {
		t.Fatalf("the CLOSED event held the loop %v (no blocking read before the tick-0 call)", el)
	}
	if !d.tick0Done || d.w.Phase != core.Playing || st.n(core.WhyAuction) != 0 {
		t.Fatalf("tick0Done %v phase %v auction calls %d", d.tick0Done, d.w.Phase, st.n(core.WhyAuction))
	}
	pumpAsync(t, d, ctx, asyncProbe, 2*time.Second)
	calls := st.tick0Calls()
	if len(calls) != 1 {
		t.Fatalf("tick-0 calls: %d", len(calls))
	}
	c := calls[0]
	if c.maxDur != 20 || d.w.Set.PlayingTicks != 200 {
		t.Fatalf("tick-0 call saw cap %d (game %d), want 20 (200)", c.maxDur, d.w.Set.PlayingTicks)
	}
	if c.balance != 70000 || c.used != 0 || c.mine != 1 {
		t.Fatalf("tick-0 call saw balance %d (want 70000), drill load %d (want 0), stores %d (want 1)", c.balance, c.used, c.mine)
	}
	if el := c.at.Sub(t0); el > 350*time.Millisecond { // after a blocking read: >= 440 ms
		t.Fatalf("tick-0 call %v after the CLOSED event (probe round trip 40 ms; reads take 400 ms)", el)
	}
	rs := recvRes(t, d)
	if len(rs) != 2 || !rs[0].OK || !rs[1].OK {
		t.Fatalf("results %+v", rs)
	}
	sign, price := s.all("sign"), s.all("price")
	if len(sign) != 1 || len(price) != 1 || len(s.all("probe")) != 1 {
		t.Fatalf("requests %+v", s.all(""))
	}
	if sign[0].start.After(price[0].end) {
		t.Fatal("the Sign waited for the SetPrice")
	}
	firstRead := time.Time{}
	for _, q := range s.all("") {
		if q.key[:4] == "GET " && (firstRead.IsZero() || q.end.Before(firstRead)) {
			firstRead = q.end
		}
	}
	if !firstRead.IsZero() && sign[0].start.After(firstRead) {
		t.Fatalf("the Sign left at %v, after the first read answered at %v", sign[0].start, firstRead)
	}
	d.onResults(ctx, rs)
	want := int64(70000 - 18*10*20)
	if d.w.Balance != want {
		t.Fatalf("balance after the accepted sign %d, want %d", d.w.Balance, want)
	}
	pumpAsync(t, d, ctx, asyncRefresh, 3*time.Second)
	if d.w.Balance != want {
		t.Fatalf("the background refresh (read before the sign) set the balance to %d, want %d", d.w.Balance, want)
	}
	if st.n(core.WhyTick) != 1 { // the refresh calls nothing; the results call is WhyResults
		t.Fatalf("WhyTick calls %d, want 1", st.n(core.WhyTick))
	}
}

// A probe that reaches the server before the PLAYING commit is refused WRONG_PHASE and sent again.
func TestFastTick0ProbeRetriesWrongPhase(t *testing.T) {
	s := &fast0Server{readDelay: 5 * time.Millisecond, writeDelay: 5 * time.Millisecond}
	s.wrongPhase.Store(2)
	d, st, ctx := auctionEnd(t, s)
	d.handleEvent(ctx, lastClose())
	pumpAsync(t, d, ctx, asyncProbe, 2*time.Second)
	if n := len(s.all("probe")); n != 3 {
		t.Fatalf("probes %d, want 3 (2 refused WRONG_PHASE)", n)
	}
	calls := st.tick0Calls()
	if len(calls) != 1 || calls[0].maxDur != 20 {
		t.Fatalf("tick-0 calls %+v", calls)
	}
}

// A CLOSED event while another store has had no round (or one is open) is not the end of the auction.
func TestFastTick0NotBeforeTheLastRound(t *testing.T) {
	s := &fast0Server{readDelay: time.Millisecond, writeDelay: time.Millisecond}
	d, st, ctx := auctionEnd(t, s)
	d.w.ApplyGameState(must[client.GameState](t, `{"phase":"AUCTION","gameName":"g","tick":0,
		"stores":[{"id":1,"name":"A"},{"id":2,"name":"B"},{"id":3,"name":"C"}],"zones":[]}`))
	d.handleEvent(ctx, lastClose())
	if d.tick0Done || d.w.Phase != core.Auction || len(s.all("probe")) != 0 {
		t.Fatalf("tick0Done %v phase %v probes %d: store C has had no round yet", d.tick0Done, d.w.Phase, len(s.all("probe")))
	}
	if st.n(core.WhyAuction) != 1 || d.pollNext.IsZero() {
		t.Fatalf("auction calls %d, poll armed %v: the classic path (poll for PLAYING)", st.n(core.WhyAuction), !d.pollNext.IsZero())
	}
}

// Without a store of ours (or a known supplier) the fast path falls back to the classic one: reads first.
func TestFastTick0FallbackWithoutStore(t *testing.T) {
	s := &fast0Server{readDelay: 20 * time.Millisecond, writeDelay: time.Millisecond}
	d, st, ctx := auctionEnd(t, s)
	d.w.stores[1].Owner = "y"
	d.w.rounds[1].Winner = "y"
	d.w.syncMine()
	s.balance.Store(100000)
	d.handleEvent(ctx, lastClose())
	if !d.tick0Done || st.n(core.WhyTick) != 1 {
		t.Fatalf("tick0Done %v, tick calls %d", d.tick0Done, st.n(core.WhyTick))
	}
	if len(s.all("GET /game/state")) != 1 {
		t.Fatalf("classic tick 0 reads the game state first: %+v", s.all(""))
	}
}

// Tick 1 arrives before the probe's answer: no late tick-0 call (tick 1's own call follows its events).
func TestFastTick0TickOneBeforeProbe(t *testing.T) {
	s := &fast0Server{readDelay: 5 * time.Millisecond, writeDelay: 200 * time.Millisecond}
	d, st, ctx := auctionEnd(t, s)
	d.handleEvent(ctx, lastClose())
	sseTick(d, ctx, 1)
	pumpAsync(t, d, ctx, asyncProbe, 2*time.Second)
	if n := len(st.tick0Calls()); n != 0 {
		t.Fatalf("tick-0 calls %d after tick 1 began", n)
	}
	if d.w.Set.MaxContractDur != 20 {
		t.Fatalf("cap %d: the late probe answer still counts", d.w.Set.MaxContractDur)
	}
}

// The background refresh lands with no write since its reads: it is taken whole (the balance too).
func TestFastTick0RefreshFreshBalance(t *testing.T) {
	s := &fast0Server{readDelay: 5 * time.Millisecond, writeDelay: 5 * time.Millisecond}
	d, _, ctx := auctionEnd(t, s)
	d.opt.Strategy = &recStrategy{} // signs nothing
	s.balance.Store(65000)          // e.g. a FALLBACK price we could not see
	d.handleEvent(ctx, lastClose())
	pumpAsync(t, d, ctx, asyncRefresh, 2*time.Second)
	if d.w.Balance != 65000 {
		t.Fatalf("balance %d, want the server's 65000", d.w.Balance)
	}
}

// The server still in AUCTION (cannot happen with the engine): undo, back to polling.
func TestFastTick0UndoWhenStillAuction(t *testing.T) {
	s := &fast0Server{readDelay: 5 * time.Millisecond, writeDelay: 50 * time.Millisecond, phase: "AUCTION"}
	d, _, ctx := auctionEnd(t, s)
	d.opt.Strategy = &recStrategy{}
	d.handleEvent(ctx, lastClose())
	pumpAsync(t, d, ctx, asyncRefresh, 2*time.Second)
	if d.tick0Done || d.w.Phase != core.Auction || d.pollNext.IsZero() {
		t.Fatalf("tick0Done %v phase %v poll armed %v", d.tick0Done, d.w.Phase, !d.pollNext.IsZero())
	}
}

// Reconcile: an accepted Sign and the server's contracts event can come in either order, and a Sign whose
// answer was lost (timeout, network) can still have been executed. The World must hold each contract once,
// so the strategy never signs it again.
func TestFastTick0ReconcileContracts(t *testing.T) {
	sign := core.Action{Kind: core.Sign, Supplier: 5, Store: 1, Qty: 10, Price: 18, Dur: 20, Tag: "open"}
	event := func(w *World, id int64) {
		w.ApplyContracts(&client.ContractsEvent{Contracts: []client.ContractState{{ContractId: id, SupplierId: 5,
			StoreId: 1, QuantityPerTick: 10, OfferedPrice: 18, DurationTicks: 20, EndTick: 20, Status: core.Queued}}})
	}
	count := func(w *World) int { return len(w.Obs(core.WhyTick, 0, nil).Contracts) }
	newDrv := func() *Driver {
		d := New(Options{Strategy: &recStrategy{}, FastTick0: true})
		d.w.Me, d.w.Tick, d.w.Phase = "us", 1, core.Playing
		return d
	}

	// Answer first, then the event.
	d := newDrv()
	d.writesSent = 1
	d.handleResult(core.Result{Action: sign, OK: true})
	event(d.w, 77)
	if n := count(d.w); n != 1 || d.w.contracts[77] == nil || d.w.contracts[77].Tag != "open" {
		t.Fatalf("answer then event: %d contracts %+v", n, d.w.contracts)
	}
	if !d.balanceFresh(1, 1) {
		t.Fatal("no write in flight after its result (reads sent after it)")
	}
	if d.balanceFresh(1, 0) {
		t.Fatal("reads sent while the write was in flight may precede it: never fresh")
	}

	// Event first, then the answer.
	d = newDrv()
	d.writesSent = 1
	event(d.w, 78)
	if d.balanceFresh(1, 1) {
		t.Fatal("a write is in flight until its result is handled")
	}
	d.handleResult(core.Result{Action: sign, OK: true})
	if n := count(d.w); n != 1 || d.w.contracts[78].Tag != "open" {
		t.Fatalf("event then answer: %d contracts %+v", n, d.w.contracts)
	}

	// The answer was lost (network error) but the server signed it: the event shows it, once.
	d = newDrv()
	d.writesSent = 1
	d.handleResult(core.Result{Action: sign, Code: "NETWORK", Msg: "timeout"})
	event(d.w, 79)
	if n := count(d.w); n != 1 || d.w.contracts[79] == nil {
		t.Fatalf("lost answer: %d contracts %+v", n, d.w.contracts)
	}
	event(d.w, 79) // the next tick's event again
	if n := count(d.w); n != 1 {
		t.Fatalf("lost answer, second event: %d contracts", n)
	}
}

// With FastTick0 the worker sends Cancels first, then Signs and SetPrices together; without Cancels everything
// goes at once.
func TestSendGroupFastOrder(t *testing.T) {
	f := &fakeServer{writeDelay: 60 * time.Millisecond}
	d, _, ctx := newTestDriver(t, f)
	d.opt.FastTick0 = true
	startWorker(d, ctx)

	d.actCh <- []core.Action{
		{Kind: core.SetPrice, Store: 1, Price: 40, Tag: "p1"},
		{Kind: core.Sign, Supplier: 5, Store: 1, Qty: 1, Price: 18, Dur: 3, Tag: "s1"},
	}
	rs := recvRes(t, d)
	if len(rs) != 2 || rs[0].Action.Tag != "p1" || rs[1].Action.Tag != "s1" {
		t.Fatalf("results %+v", rs)
	}
	ps, ss := f.recs("price"), f.recs("sign")
	if len(ps) != 1 || len(ss) != 1 || ss[0].start.After(ps[0].end) {
		t.Fatalf("sign %+v waited for price %+v", ss, ps)
	}

	d.actCh <- []core.Action{
		{Kind: core.SetPrice, Store: 1, Price: 41, Tag: "p2"},
		{Kind: core.Cancel, Contract: 11, Tag: "c1"},
		{Kind: core.Sign, Supplier: 5, Store: 1, Qty: 1, Price: 18, Dur: 3, Tag: "s2"},
	}
	rs = recvRes(t, d)
	if len(rs) != 3 || rs[1].Action.Tag != "c1" {
		t.Fatalf("results %+v", rs)
	}
	c, s2 := f.recs("cancel")[0], f.recs("sign")[1]
	if s2.start.Before(c.end) {
		t.Fatal("a sign left before the cancel of its group answered")
	}
}

// Review fix (1), #337/#353: the last round closed FALLBACK (its owner and price are not in the event, it may be
// ours): the auction's spending is unknown, so the fast path would sign from a stale balance and miss a
// FALLBACK-won store. The classic path reads first.
func TestFastTick0FallbackWhenAuctionBalanceUnknown(t *testing.T) {
	s := &fast0Server{readDelay: 20 * time.Millisecond, writeDelay: time.Millisecond}
	d, st, ctx := auctionEnd(t, s)
	d.handleEvent(ctx, ev("auction", fmt.Sprintf(`{"roundId":2,"storeName":"B","shelfCapacity":250,"currentHighBid":0,
		"endsAtEpochMs":%d,"status":"CLOSED","winOutcome":"FALLBACK","zoneNames":["Z1"]}`, time.Now().UnixMilli())))
	if d.w.AuctionBalance() >= 0 {
		t.Fatalf("AuctionBalance %d after a FALLBACK close, want -1", d.w.AuctionBalance())
	}
	if !d.tick0Done || !d.fastAt.IsZero() {
		t.Fatalf("tick0Done %v, fast path used %v: want the classic tick 0", d.tick0Done, !d.fastAt.IsZero())
	}
	calls := st.tick0Calls()
	if len(calls) != 1 || calls[0].balance != 70000 {
		t.Fatalf("tick-0 calls %+v, want one with the server's balance 70000", calls)
	}
	if gs := s.all("GET /game/state"); len(gs) == 0 || calls[0].at.Before(gs[0].end) {
		t.Fatalf("classic tick 0 calls the strategy after its reads: call at %v, reads %+v", calls[0].at, s.all(""))
	}
}

// Review fix (2): the watch's GET /game/state says PLAYING while round 2 is still open here (its CLOSED event
// has not arrived): the classic path, which reads who won it, not the fast one, which would close it blind.
// With every round closed, the watch takes the fast path.
func TestFastTick0WatchWithOpenRound(t *testing.T) {
	playing := func(t *testing.T) *client.GameState {
		return must[client.GameState](t, `{"phase":"PLAYING","gameName":"g","tick":0,
			"auctionSettings":{"startingBalance":100000,"roundDurationSeconds":10,"bidCooldownMs":500,"maxStoresPerTeam":2},
			"stores":[{"id":1,"name":"A","owner":"us"},{"id":2,"name":"B","owner":"x"}],
			"zones":[{"id":10,"name":"Z1","population":300}]}`)
	}
	t.Run("round open", func(t *testing.T) {
		s := &fast0Server{readDelay: 5 * time.Millisecond, writeDelay: time.Millisecond}
		d, st, ctx := auctionEnd(t, s)
		if d.w.OpenRounds() != 1 {
			t.Fatalf("open rounds %d, want 1", d.w.OpenRounds())
		}
		d.applyWatch(ctx, playing(t))
		if !d.tick0Done || !d.fastAt.IsZero() {
			t.Fatalf("tick0Done %v, fast path used %v: want the classic tick 0", d.tick0Done, !d.fastAt.IsZero())
		}
		if len(st.tick0Calls()) != 1 || len(s.all("GET /game/state")) == 0 {
			t.Fatalf("tick-0 calls %d, reads %+v", len(st.tick0Calls()), s.all(""))
		}
	})
	t.Run("all closed", func(t *testing.T) {
		s := &fast0Server{readDelay: 5 * time.Millisecond, writeDelay: time.Millisecond}
		d, st, ctx := auctionEnd(t, s)
		d.w.ApplyAuction(must[client.AuctionEvent](t, fmt.Sprintf(`{"roundId":2,"storeName":"B","shelfCapacity":250,
			"currentHighBid":20000,"currentLeader":"x","endsAtEpochMs":%d,"status":"CLOSED","winOutcome":"HIGH_BIDDER",
			"zoneNames":["Z1"]}`, time.Now().UnixMilli())), time.Now().UnixMilli())
		d.applyWatch(ctx, playing(t))
		if !d.tick0Done || d.fastAt.IsZero() {
			t.Fatalf("tick0Done %v, fast path used %v: want the fast tick 0", d.tick0Done, !d.fastAt.IsZero())
		}
		pumpAsync(t, d, ctx, asyncProbe, 2*time.Second)
		if c := st.tick0Calls(); len(c) != 1 || c[0].balance != 70000 {
			t.Fatalf("tick-0 calls %+v", c)
		}
	})
}

// Review fix (3): the background refresh's reads leave only after the tick-0 call handed its writes to the
// worker (they would otherwise take the warm connection from the probe and the Signs), with or without the
// probe, and still when tick 1 came before the probe's answer.
func TestFastTick0RefreshAfterTheCall(t *testing.T) {
	firstGet := func(s *fast0Server) time.Time {
		var at time.Time
		for _, q := range s.all("") {
			if len(q.key) > 4 && q.key[:4] == "GET " && (at.IsZero() || q.start.Before(at)) {
				at = q.start
			}
		}
		return at
	}
	t.Run("probe", func(t *testing.T) {
		s := &fast0Server{readDelay: 5 * time.Millisecond, writeDelay: 60 * time.Millisecond}
		d, st, ctx := auctionEnd(t, s)
		startWorker(d, ctx)
		d.handleEvent(ctx, lastClose())
		if d.asyncBusy[asyncRefresh] || !d.bgPending {
			t.Fatal("the background refresh started before the probe's answer")
		}
		pumpAsync(t, d, ctx, asyncProbe, 2*time.Second)
		calls := st.tick0Calls()
		if len(calls) != 1 {
			t.Fatalf("tick-0 calls %d", len(calls))
		}
		pumpAsync(t, d, ctx, asyncRefresh, 2*time.Second)
		probe, get := s.all("probe"), firstGet(s)
		if len(probe) != 1 || get.IsZero() || get.Before(probe[0].end) || get.Before(calls[0].at) {
			t.Fatalf("first read at %v; probe answered %v, tick-0 call %v", get, probe, calls[0].at)
		}
		if d.bgPending {
			t.Fatal("bgPending left set")
		}
		recvRes(t, d)
	})
	t.Run("cap known", func(t *testing.T) {
		s := &fast0Server{readDelay: 5 * time.Millisecond, writeDelay: 60 * time.Millisecond}
		d, st, ctx := auctionEnd(t, s)
		d.w.Set.MaxContractDur = 20 // the operator's --ticks hint
		startWorker(d, ctx)
		d.handleEvent(ctx, lastClose())
		calls := st.tick0Calls()
		if len(calls) != 1 || !d.asyncBusy[asyncRefresh] {
			t.Fatalf("tick-0 calls %d, refresh started %v: both at once", len(calls), d.asyncBusy[asyncRefresh])
		}
		pumpAsync(t, d, ctx, asyncRefresh, 2*time.Second)
		if get := firstGet(s); get.IsZero() || get.Before(calls[0].at) {
			t.Fatalf("first read at %v, before the tick-0 call at %v", get, calls[0].at)
		}
		recvRes(t, d)
	})
	t.Run("tick 1 first", func(t *testing.T) {
		s := &fast0Server{readDelay: 5 * time.Millisecond, writeDelay: 200 * time.Millisecond}
		d, st, ctx := auctionEnd(t, s)
		d.handleEvent(ctx, lastClose())
		sseTick(d, ctx, 1)
		pumpAsync(t, d, ctx, asyncRefresh, 2*time.Second) // the probe's answer starts it
		if len(st.tick0Calls()) != 0 || d.bgPending {
			t.Fatalf("tick-0 calls %d, bgPending %v", len(st.tick0Calls()), d.bgPending)
		}
	})
}
