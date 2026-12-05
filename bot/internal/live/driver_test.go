package live

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"hackitall/bot/internal/client"
	"hackitall/bot/internal/core"
)

// ---------------------------------------------------------------- fakes

// fakeServer answers the REST calls the driver makes and records every write.
type fakeServer struct {
	supDelay   time.Duration
	writeDelay time.Duration
	balance    atomic.Int64
	rateLimit  atomic.Int64 // >0: the next SetPrice answers 429 with this retryAfterMs

	supCalls, meCalls atomic.Int32

	mu       sync.Mutex
	writes   []writeRec
	inflight int
	maxIn    map[string]int // most concurrent writes seen, per kind
}

type writeRec struct {
	kind       string // bid, cancel, sign, price
	id         string // path id or tag-ish detail
	start, end time.Time
}

func (f *fakeServer) sleep(r *http.Request, d time.Duration) {
	select {
	case <-r.Context().Done():
	case <-time.After(d):
	}
}

func (f *fakeServer) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	switch {
	case r.Method == http.MethodGet && r.URL.Path == "/suppliers":
		f.supCalls.Add(1)
		f.sleep(r, f.supDelay)
		fmt.Fprint(w, `[{"id":5,"name":"S","pricePerUnit":18,"capacityPerTick":500,"usedCapacity":40}]`)
	case r.Method == http.MethodGet && r.URL.Path == "/teams/me":
		f.meCalls.Add(1)
		fmt.Fprintf(w, `{"teamName":"us","balance":%d}`, f.balance.Load())
	case r.Method == http.MethodGet && r.URL.Path == "/leaderboard":
		fmt.Fprint(w, `[]`)
	case r.Method == http.MethodGet:
		w.WriteHeader(http.StatusNotFound)
		fmt.Fprint(w, `{"error":"not here"}`)
	default:
		kind := map[string]string{http.MethodPost: "sign", http.MethodDelete: "cancel", http.MethodPut: "price"}[r.Method]
		if r.URL.Path == "/auction/bid" {
			kind = "bid"
		}
		rec := writeRec{kind: kind, id: r.URL.Path, start: time.Now()}
		f.mu.Lock()
		f.inflight++
		if f.maxIn == nil {
			f.maxIn = map[string]int{}
		}
		if f.inflight > f.maxIn[kind] {
			f.maxIn[kind] = f.inflight
		}
		f.mu.Unlock()
		f.sleep(r, f.writeDelay)
		limited := kind == "price" && f.rateLimit.Swap(0) > 0
		rec.end = time.Now()
		f.mu.Lock()
		f.inflight--
		f.writes = append(f.writes, rec)
		f.mu.Unlock()
		if limited {
			w.WriteHeader(http.StatusTooManyRequests)
			fmt.Fprint(w, `{"code":"RATE_LIMITED","error":"slow down","retryAfterMs":200}`)
			return
		}
		fmt.Fprint(w, `{}`)
	}
}

func (f *fakeServer) recs(kind string) []writeRec {
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []writeRec
	for _, w := range f.writes {
		if kind == "" || w.kind == kind {
			out = append(out, w)
		}
	}
	return out
}

// recStrategy records every call.
type recStrategy struct {
	mu    sync.Mutex
	calls []recCall
}

type recCall struct {
	why     core.Why
	tick    int64
	results []core.Result
	balance int64
}

func (s *recStrategy) Name() string { return "rec" }
func (s *recStrategy) Act(o *core.Obs) ([]core.Action, int64) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.calls = append(s.calls, recCall{why: o.Why, tick: o.Tick, results: o.Results, balance: o.Balance})
	return nil, 0
}
func (s *recStrategy) n(why core.Why) int {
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

func newTestDriver(t *testing.T, f *fakeServer) (*Driver, *recStrategy, context.Context) {
	t.Helper()
	ts := httptest.NewServer(f)
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(func() { cancel(); ts.Close() })
	st := &recStrategy{}
	d := New(Options{Server: ts.URL, APIKey: "k", Strategy: st})
	d.w.Me = "us"
	return d, st, ctx
}

func ev(name, data string) client.RawEvent {
	return client.RawEvent{Name: name, Data: json.RawMessage(data), LocalMs: time.Now().UnixMilli()}
}

// playing puts the driver in PLAYING with tick `tick` already delivered.
func playing(d *Driver, tick int64, tickMs int64) {
	d.w.Phase = core.Playing
	d.w.Tick = tick
	d.tick0Done, d.sawLive, d.started, d.probed = true, true, true, true
	d.tickDelivered = tick
	d.w.Set.TickMs = tickMs
}

func sseTick(d *Driver, ctx context.Context, tick int64) {
	d.handleEvent(ctx, ev("tick", fmt.Sprintf(`{"tick":%d,"phase":"PLAYING"}`, tick)))
}

func sseRest(d *Driver, ctx context.Context) {
	d.handleEvent(ctx, ev("market", `{"stores":[]}`))
	d.handleEvent(ctx, ev("contracts", `{"contracts":[]}`))
	d.handleEvent(ctx, ev("zone-stats", `{"zones":[]}`))
}

func recvSup(t *testing.T, d *Driver, within time.Duration) supResult {
	t.Helper()
	select {
	case s := <-d.supCh:
		return s
	case <-time.After(within):
		t.Fatal("no GET /suppliers answer")
	}
	return supResult{}
}

// ---------------------------------------------------------------- 1. async GET /suppliers

func TestSuppliersAsync(t *testing.T) {
	f := &fakeServer{supDelay: 150 * time.Millisecond}
	d, st, ctx := newTestDriver(t, f)
	playing(d, 4, 1000)

	t0 := time.Now()
	sseTick(d, ctx, 5)
	if dt := time.Since(t0); dt > 60*time.Millisecond {
		t.Fatalf("onTick blocked %v on GET /suppliers", dt)
	}
	sseRest(d, ctx) // the tick's SSE events are handled while /suppliers is in flight
	if dt := time.Since(t0); dt > 80*time.Millisecond {
		t.Fatalf("SSE events waited %v", dt)
	}
	if d.tickDelivered != 4 || st.n(core.WhyTick) != 0 {
		t.Fatal("tick delivered before /suppliers answered")
	}
	d.onSuppliers(ctx, recvSup(t, d, time.Second))
	if d.tickDelivered != 5 || st.n(core.WhyTick) != 1 {
		t.Fatalf("tick not delivered once everything is in: delivered=%d calls=%d", d.tickDelivered, st.n(core.WhyTick))
	}
	if dt := time.Since(t0); dt > f.supDelay+100*time.Millisecond {
		t.Fatalf("tick took %v, want ~%v (parallel, no added latency)", dt, f.supDelay)
	}
	if len(d.w.suppliers) != 1 || d.w.suppliers[0].ID != 5 {
		t.Fatalf("suppliers not applied before the call: %+v", d.w.suppliers)
	}
	if f.supCalls.Load() != 1 {
		t.Fatalf("supplier calls %d", f.supCalls.Load())
	}
}

// Suppliers answer first, SSE events later: delivered on the last SSE event.
func TestSuppliersBeforeEvents(t *testing.T) {
	f := &fakeServer{}
	d, st, ctx := newTestDriver(t, f)
	playing(d, 4, 1000)
	sseTick(d, ctx, 5)
	d.onSuppliers(ctx, recvSup(t, d, time.Second))
	if st.n(core.WhyTick) != 0 {
		t.Fatal("delivered without the SSE events")
	}
	sseRest(d, ctx)
	if d.tickDelivered != 5 || st.n(core.WhyTick) != 1 {
		t.Fatal("not delivered on the last SSE event")
	}
}

func TestSuppliersDeadlineFallback(t *testing.T) {
	f := &fakeServer{supDelay: 400 * time.Millisecond}
	d, st, ctx := newTestDriver(t, f)
	playing(d, 4, 100) // deadline = 35 ms after the tick event

	sseTick(d, ctx, 5)
	sseRest(d, ctx)
	if st.n(core.WhyTick) != 0 {
		t.Fatal("delivered without /suppliers before the deadline")
	}
	time.Sleep(time.Until(d.tickDeadline) + 5*time.Millisecond)
	d.handleTimers(ctx)
	if d.tickDelivered != 5 || st.n(core.WhyTick) != 1 {
		t.Fatal("deadline did not deliver the tick")
	}

	// Tick 6 arrives while tick 5's /suppliers is still in flight: no second request, no waiting for it.
	sseTick(d, ctx, 6)
	sseRest(d, ctx)
	if d.tickDelivered != 6 || st.n(core.WhyTick) != 2 {
		t.Fatal("tick 6 waited for a slow /suppliers")
	}
	if f.supCalls.Load() != 1 {
		t.Fatalf("%d concurrent /suppliers requests, want 1", f.supCalls.Load())
	}

	// The late answer is applied (for the next call) without a second delivery.
	d.onSuppliers(ctx, recvSup(t, d, time.Second))
	if st.n(core.WhyTick) != 2 || d.supInFlight {
		t.Fatal("late answer redelivered or left in flight")
	}
	if len(d.w.suppliers) != 1 {
		t.Fatal("late answer not applied")
	}
	// A stale answer (older request) never overwrites a newer one.
	d.onSuppliers(ctx, supResult{tick: 3, seq: 0, ss: nil})
	if len(d.w.suppliers) != 1 {
		t.Fatal("stale /suppliers answer applied")
	}
}

// ---------------------------------------------------------------- 2. two-phase parallel dispatch

func startWorker(d *Driver, ctx context.Context) { go d.worker(ctx) }

func recvRes(t *testing.T, d *Driver) []core.Result {
	t.Helper()
	select {
	case rs := <-d.resCh:
		return rs
	case <-time.After(5 * time.Second):
		t.Fatal("no results")
	}
	return nil
}

func TestTwoPhaseDispatch(t *testing.T) {
	f := &fakeServer{writeDelay: 60 * time.Millisecond}
	d, _, ctx := newTestDriver(t, f)
	startWorker(d, ctx)

	batch := []core.Action{
		{Kind: core.Sign, Supplier: 5, Store: 1, Qty: 1, Price: 18, Dur: 3, Tag: "s1"},
		{Kind: core.Cancel, Contract: 11, Tag: "c1"},
		{Kind: core.SetPrice, Store: 1, Price: 40, Tag: "p1"},
		{Kind: core.Cancel, Contract: 12, Tag: "c2"},
		{Kind: core.Sign, Supplier: 5, Store: 2, Qty: 1, Price: 18, Dur: 3, Tag: "s2"},
		{Kind: core.Cancel, Contract: 13, Tag: "c3"},
	}
	t0 := time.Now()
	d.actCh <- batch
	rs := recvRes(t, d)
	elapsed := time.Since(t0)
	if len(rs) != len(batch) {
		t.Fatalf("one message with all %d results, got %d", len(batch), len(rs))
	}
	for i := range rs {
		if rs[i].Action.Tag != batch[i].Tag || !rs[i].OK {
			t.Fatalf("result %d: %+v, want action %s in batch order", i, rs[i], batch[i].Tag)
		}
	}
	// Sequential would be 6 x 60 ms; two parallel phases are ~2 x 60 ms.
	if elapsed > 250*time.Millisecond {
		t.Fatalf("dispatch took %v: not parallel", elapsed)
	}
	var lastP1 time.Time
	for _, w := range append(f.recs("cancel"), f.recs("price")...) {
		if w.end.After(lastP1) {
			lastP1 = w.end
		}
	}
	signs := f.recs("sign")
	if len(signs) != 2 || len(f.recs("cancel")) != 3 || len(f.recs("price")) != 1 {
		t.Fatalf("writes: %+v", f.recs(""))
	}
	for _, s := range signs {
		if s.start.Before(lastP1) {
			t.Fatalf("a sign started at %v, before phase 1 ended at %v", s.start, lastP1)
		}
	}
	f.mu.Lock()
	p1, p2 := max(f.maxIn["cancel"], f.maxIn["price"]), f.maxIn["sign"]
	f.mu.Unlock()
	if p1 < 3 || p2 < 2 {
		t.Fatalf("concurrency: phase 1 %d (want >= 3), phase 2 %d (want 2)", p1, p2)
	}
}

func TestBidsSerializedWithCooldown(t *testing.T) {
	f := &fakeServer{writeDelay: 10 * time.Millisecond}
	d, _, ctx := newTestDriver(t, f)
	d.bidCooldownMs.Store(100)
	startWorker(d, ctx)

	d.actCh <- []core.Action{
		{Kind: core.Bid, Round: 1, Amount: 10, Tag: "b1"},
		{Kind: core.Bid, Round: 1, Amount: 20, Tag: "b2"},
		{Kind: core.Cancel, Contract: 7, Tag: "c"},
		{Kind: core.Bid, Round: 2, Amount: 30, Tag: "b3"},
	}
	var got []string
	for len(got) < 4 {
		for _, r := range recvRes(t, d) {
			got = append(got, r.Action.Tag)
		}
	}
	if strings.Join(got, ",") != "b1,b2,c,b3" {
		t.Fatalf("result order %v", got)
	}
	bids := f.recs("bid")
	if len(bids) != 3 {
		t.Fatalf("bids %d", len(bids))
	}
	for i := 1; i < len(bids); i++ {
		if gap := bids[i].start.Sub(bids[i-1].start); gap < 115*time.Millisecond {
			t.Fatalf("bids %d and %d only %v apart (cooldown 100 ms + 25 ms)", i-1, i, gap)
		}
		if bids[i].start.Before(bids[i-1].end) {
			t.Fatal("bids overlapped")
		}
	}
	f.mu.Lock()
	maxBid := f.maxIn["bid"]
	f.mu.Unlock()
	if maxBid != 1 {
		t.Fatalf("bids in flight at once: %d", maxBid)
	}
	c := f.recs("cancel")[0]
	if c.start.Before(bids[1].end) || bids[2].start.Before(c.end) {
		t.Fatal("the cancel between bids 2 and 3 was not sent between them")
	}
}

func TestRateLimitPausesLaterRequests(t *testing.T) {
	f := &fakeServer{}
	f.rateLimit.Store(1)
	d, _, ctx := newTestDriver(t, f)
	startWorker(d, ctx)

	d.actCh <- []core.Action{
		{Kind: core.SetPrice, Store: 1, Price: 40, Tag: "p"},
		{Kind: core.Sign, Supplier: 5, Store: 1, Qty: 1, Price: 18, Dur: 3, Tag: "s"},
	}
	rs := recvRes(t, d)
	if rs[0].Code != "RATE_LIMITED" || rs[0].RetryMs != 200 || !rs[1].OK {
		t.Fatalf("results %+v", rs)
	}
	p, s := f.recs("price")[0], f.recs("sign")[0]
	if gap := s.start.Sub(p.end); gap < 190*time.Millisecond {
		t.Fatalf("sign sent %v after a 200 ms Retry-After", gap)
	}
	// The next batch also waits out a fresh pause.
	f.rateLimit.Store(1)
	d.actCh <- []core.Action{{Kind: core.SetPrice, Store: 1, Price: 41, Tag: "p2"}}
	recvRes(t, d)
	d.actCh <- []core.Action{{Kind: core.Cancel, Contract: 3, Tag: "c"}}
	recvRes(t, d)
	ps := f.recs("price")
	if gap := f.recs("cancel")[0].start.Sub(ps[len(ps)-1].end); gap < 190*time.Millisecond {
		t.Fatalf("next batch sent %v after a 200 ms Retry-After", gap)
	}
}

// ---------------------------------------------------------------- 3. one GET /me for many cancels

func TestCoalescedMe(t *testing.T) {
	f := &fakeServer{}
	f.balance.Store(123456)
	d, st, ctx := newTestDriver(t, f)
	playing(d, 10, 1000)
	d.w.Balance = 1000

	c := func(id int64, ok bool) core.Result {
		r := core.Result{Action: core.Action{Kind: core.Cancel, Contract: id}, OK: ok}
		if !ok {
			r.Code = "HTTP_409"
		}
		return r
	}
	// Three accepted cancels in one group, one more (and a refused one) in a second group already queued.
	d.resCh <- []core.Result{c(2, true), c(3, false)}
	d.onResults(ctx, []core.Result{c(1, true), {Action: core.Action{Kind: core.SetPrice, Store: 1, Price: 5}, OK: true}, c(4, true), c(5, true)})
	if n := f.meCalls.Load(); n != 1 {
		t.Fatalf("GET /me calls: %d, want 1", n)
	}
	if st.n(core.WhyResults) != 1 {
		t.Fatalf("results calls: %d, want 1", st.n(core.WhyResults))
	}
	last := st.calls[len(st.calls)-1]
	if len(last.results) != 6 || last.balance != 123456 {
		t.Fatalf("call: %d results, balance %d", len(last.results), last.balance)
	}

	// No accepted cancel: no GET /me.
	d.onResults(ctx, []core.Result{c(9, false), {Action: core.Action{Kind: core.Sign}, OK: true}})
	if n := f.meCalls.Load(); n != 1 {
		t.Fatalf("GET /me without an accepted cancel: %d calls", n)
	}
}

// The worker's outcome for three cancels of one call arrives as one message: one /me, one strategy call.
func TestCancelsEndToEnd(t *testing.T) {
	f := &fakeServer{writeDelay: 20 * time.Millisecond}
	d, st, ctx := newTestDriver(t, f)
	playing(d, 10, 1000)
	startWorker(d, ctx)
	d.actCh <- []core.Action{{Kind: core.Cancel, Contract: 1}, {Kind: core.Cancel, Contract: 2}, {Kind: core.Cancel, Contract: 3}}
	d.onResults(ctx, recvRes(t, d))
	if f.meCalls.Load() != 1 || st.n(core.WhyResults) != 1 || len(st.calls[0].results) != 3 {
		t.Fatalf("me=%d results calls=%d", f.meCalls.Load(), st.n(core.WhyResults))
	}
}

// ---------------------------------------------------------------- 4. round-open clock calibration

// observeDates feeds Date headers of a server whose clock is local+off, with the given round trip.
func observeDates(c *Clock, off, rtt int64, n int) {
	base := time.Now().UnixMilli()
	for i := range n {
		sent := base + int64(i)*137 // varied sub-second phases
		recv := sent + rtt
		srv := sent + rtt/2 + off
		c.Observe(sent, recv, time.UnixMilli(srv/1000*1000))
	}
}

func TestClockRoundOpenAccuracy(t *testing.T) {
	const off, rtt = int64(3456), int64(40)
	c := &Clock{}
	observeDates(c, off, rtt, 3) // few Date headers: still coarse
	dateErr := c.Offset() - off
	now := time.Now().UnixMilli()
	jitter := []int64{3, -4, 6, -2, 0, 5, -5, 1, 2, -3}
	for i, j := range jitter {
		serverOpen := now + int64(i)*10_500 + off
		// broadcast ~10 ms after the opening, one way 20 ms, plus network jitter
		recv := serverOpen + openBroadcastLagMs + rtt/2 + j - off
		if !c.ObserveRoundOpen(serverOpen+10_000, 10, time.UnixMilli(recv)) {
			t.Fatalf("sample %d rejected", i)
		}
	}
	if e := c.Offset() - off; e < -5 || e > 5 {
		t.Fatalf("offset error %d ms with round openings (Date headers alone: %d ms)", e, dateErr)
	}
	if c.RoundOpenSamples() != len(jitter) || c.Uncertainty() > 15 {
		t.Fatalf("samples %d, uncertainty %d", c.RoundOpenSamples(), c.Uncertainty())
	}
	// One late sample (a stalled event) does not move the median.
	c.ObserveRoundOpen(now+off+10_000, 10, time.UnixMilli(now+openBroadcastLagMs+rtt/2+700))
	if e := c.Offset() - off; e < -5 || e > 5 {
		t.Fatalf("offset moved by an outlier: error %d", e)
	}
}

func TestClockRoundOpenRejects(t *testing.T) {
	c := &Clock{}
	observeDates(c, 0, 20, 5)
	now := time.Now()
	if c.ObserveRoundOpen(0, 10, now) || c.ObserveRoundOpen(now.UnixMilli()+10_000, 0, now) {
		t.Fatal("accepted without endsAt or round length")
	}
	// A round that had been open for 5 s (seen first after a reconnect) is far from the Date estimate.
	if c.ObserveRoundOpen(now.UnixMilli()+5_000, 10, now) {
		t.Fatal("accepted a round opened 5 s ago")
	}
	if c.RoundOpenSamples() != 0 {
		t.Fatal("samples recorded")
	}
	// Without any HTTP response yet, a sample is taken as is (one way unknown: 0).
	c2 := &Clock{}
	if !c2.ObserveRoundOpen(now.UnixMilli()+10_000+250, 10, now) || c2.Offset() != 250+openBroadcastLagMs {
		t.Fatalf("offset %d", c2.Offset())
	}
}

func auctionEv(round int64, store, status string, endsAt int64, recv time.Time) client.RawEvent {
	return client.RawEvent{Name: "auction", LocalMs: recv.UnixMilli(), Data: json.RawMessage(fmt.Sprintf(
		`{"roundId":%d,"storeName":%q,"shelfCapacity":300,"currentHighBid":0,"endsAtEpochMs":%d,"status":%q,"zoneNames":["Z1"]}`,
		round, store, endsAt, status))}
}

func TestDriverRoundOpenCalibration(t *testing.T) {
	f := &fakeServer{}
	d, _, ctx := newTestDriver(t, f)
	d.w.ApplyGameState(must[client.GameState](t, `{"phase":"AUCTION","gameName":"g","tick":0,
		"auctionSettings":{"roundDurationSeconds":10,"bidCooldownMs":500,"maxStoresPerTeam":2},
		"stores":[{"id":1,"name":"A"},{"id":2,"name":"B"},{"id":3,"name":"C"},{"id":4,"name":"D"}],
		"zones":[{"id":10,"name":"Z1","population":300}]}`))
	d.gameName = "g"
	d.refreshMe(ctx) // an HTTP response: RTT and Date for the clock (the fake server's clock is ours)
	const trueErr = 7 // ms: the samples below are off by this much
	openAt := func(recv time.Time) int64 { // endsAt of a round whose OPEN event we receive at recv
		return recv.UnixMilli() - openBroadcastLagMs - d.clock.RTT()/2 + trueErr + 10_000
	}

	// Round 1 opens: the first round of the auction, no CLOSED before it: skipped.
	now := time.Now()
	d.handleEvent(ctx, auctionEv(1, "A", "OPEN", openAt(now), now))
	if d.clock.RoundOpenSamples() != 0 {
		t.Fatal("calibrated on the first round of the auction")
	}
	// Round 1 closes, round 2 opens in the same server auctionTick: a sample.
	now = time.Now()
	d.handleEvent(ctx, auctionEv(1, "A", "CLOSED", openAt(now)-10_000, now))
	d.handleEvent(ctx, auctionEv(2, "B", "OPEN", openAt(now.Add(3*time.Millisecond)), now.Add(3*time.Millisecond)))
	if d.clock.RoundOpenSamples() != 1 {
		t.Fatal("no sample on a fresh round opening")
	}
	if e := d.clock.Offset() - trueErr; e < -1 || e > 1 {
		t.Fatalf("offset %d, want %d", d.clock.Offset(), trueErr)
	}
	// A bid update on round 2 (not its first event): skipped.
	d.handleEvent(ctx, auctionEv(2, "B", "OPEN", openAt(now), time.Now().Add(2*time.Second)))
	if d.clock.RoundOpenSamples() != 1 {
		t.Fatal("calibrated on a bid update")
	}
	// Reconnect mid-round: round 3 is seen for the first time, 4 s after it opened: skipped.
	d.handleEvent(ctx, ev("", `"connected"`))
	now = time.Now()
	d.handleEvent(ctx, auctionEv(3, "C", "OPEN", openAt(now)-4_000, now))
	if d.clock.RoundOpenSamples() != 1 {
		t.Fatal("calibrated on a round seen first after a reconnect")
	}
	// Round 3 closes; round 4's OPEN comes 2 s later (not the same auctionTick): skipped.
	now = time.Now()
	d.handleEvent(ctx, auctionEv(3, "C", "CLOSED", openAt(now)-10_000, now))
	later := now.Add(2 * time.Second)
	d.handleEvent(ctx, auctionEv(4, "D", "OPEN", openAt(later), later))
	if d.clock.RoundOpenSamples() != 1 {
		t.Fatal("calibrated on an OPEN long after the last CLOSED")
	}
}
