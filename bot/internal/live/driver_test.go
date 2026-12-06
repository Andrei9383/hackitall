package live

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"slices"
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
	// supDelay and the limits leave >= 200 ms for scheduling hiccups on a loaded machine (card #149): a blocking
	// GET /suppliers would still take the whole 400 ms.
	f := &fakeServer{supDelay: 400 * time.Millisecond}
	d, st, ctx := newTestDriver(t, f)
	playing(d, 4, 1000)

	t0 := time.Now()
	sseTick(d, ctx, 5)
	if dt := time.Since(t0); dt > 200*time.Millisecond {
		t.Fatalf("onTick blocked %v on GET /suppliers", dt)
	}
	sseRest(d, ctx) // the tick's SSE events are handled while /suppliers is in flight
	if dt := time.Since(t0); dt > 200*time.Millisecond {
		t.Fatalf("SSE events waited %v", dt)
	}
	if d.tickDelivered != 4 || st.n(core.WhyTick) != 0 {
		t.Fatal("tick delivered before /suppliers answered")
	}
	d.onSuppliers(ctx, recvSup(t, d, time.Second))
	if d.tickDelivered != 5 || st.n(core.WhyTick) != 1 {
		t.Fatalf("tick not delivered once everything is in: delivered=%d calls=%d", d.tickDelivered, st.n(core.WhyTick))
	}
	if dt := time.Since(t0); dt > f.supDelay+250*time.Millisecond {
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
	f := &fakeServer{writeDelay: 100 * time.Millisecond}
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
	// Sequential would be 6 x 100 ms; two parallel phases are ~2 x 100 ms (200 ms of slack for a loaded machine).
	if elapsed > 400*time.Millisecond {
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
	d.refreshMe(ctx)                       // an HTTP response: RTT and Date for the clock (the fake server's clock is ours)
	const trueErr = 7                      // ms: the samples below are off by this much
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

// ---------------------------------------------------------------- 5. stream replaced (card #64)

// streamServer is fakeServer plus GET /game/state and a GET /stream the test drives by hand: each /stream
// request's connection is hijacked and handed to the test, which writes the raw chunked SSE response.
type streamServer struct {
	*fakeServer
	state   atomic.Value // string: the /game/state body
	streams chan *hijacked
	busy    atomic.Int32 // >0: answer that many /stream requests 503 STREAM_BUSY first
}

type hijacked struct {
	conn net.Conn
	rd   *bufio.Reader
}

func (s *streamServer) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	switch r.URL.Path {
	case "/stream":
		if s.busy.Add(-1) >= 0 { // the engine, while another stream with our key is still closing
			w.Header().Set("Content-Type", "application/json")
			w.Header().Set("Retry-After", "1")
			w.WriteHeader(http.StatusServiceUnavailable)
			fmt.Fprint(w, `{"code":"STREAM_BUSY","error":"Previous stream is still closing; retry shortly"}`)
			return
		}
		conn, brw, err := w.(http.Hijacker).Hijack()
		if err != nil {
			panic(err)
		}
		s.streams <- &hijacked{conn: conn, rd: brw.Reader}
	case "/game/state":
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprint(w, s.state.Load().(string))
	default:
		s.fakeServer.ServeHTTP(w, r)
	}
}

func (h *hijacked) head() {
	fmt.Fprint(h.conn, "HTTP/1.1 200 \r\nContent-Type: text/event-stream\r\nTransfer-Encoding: chunked\r\n\r\n")
}

func (h *hijacked) event(name, data string) {
	body := fmt.Sprintf("event:%s\ndata:%s\n\n", name, data)
	fmt.Fprintf(h.conn, "%x\r\n%s\r\n", len(body), body)
}

// tickEvents: one tick's events, the way the server sends them.
func (h *hijacked) tickEvents(tick int64) {
	h.event("tick", fmt.Sprintf(`{"tick":%d,"phase":"PLAYING","leaderboard":[]}`, tick))
	h.event("market", `{"stores":[]}`)
	h.event("contracts", `{"contracts":[],"expired":[],"cancelled":[]}`)
	h.event("zone-stats", `{"zones":[]}`)
}

// replaced ends the response cleanly (the last chunk): the engine completes our emitter when another client
// opens /stream with our key (SseService.register: "replaced"). The socket stays open and whatever the bot
// sends on it is swallowed: a byte-level relay (arena/rehearse.py's proxy) pipes a stream until the server
// closes its side, which a keep-alive server does not do.
func (h *hijacked) replaced() {
	fmt.Fprint(h.conn, "0\r\n\r\n")
	go io.Copy(io.Discard, h.rd)
}

func gameStateJSON(phase, name string, tick int64) string {
	n := "null"
	if name != "" {
		n = fmt.Sprintf("%q", name)
	}
	return fmt.Sprintf(`{"phase":%q,"gameName":%s,"tick":%d,
		"auctionSettings":{"roundDurationSeconds":10,"bidCooldownMs":500,"maxStoresPerTeam":2},
		"stores":[{"id":1,"name":"A","owner":null}],"zones":[{"id":10,"name":"Z1","population":300}]}`, phase, n, tick)
}

// pricer sets a price on every tick call: each tick it acts on shows up as a PUT on the server.
type pricer struct{ recStrategy }

func (p *pricer) Act(o *core.Obs) ([]core.Action, int64) {
	p.recStrategy.Act(o)
	if o.Why == core.WhyTick {
		return []core.Action{{Kind: core.SetPrice, Store: 1, Price: 40 + o.Tick}}, 0
	}
	return nil, 0
}

func (p *pricer) ticks() []int64 {
	p.mu.Lock()
	defer p.mu.Unlock()
	var out []int64
	for _, c := range p.calls {
		if c.why == core.WhyTick {
			out = append(out, c.tick)
		}
	}
	return out
}

// runLive starts a whole driver (Run: stream, loop, worker) against a streamServer.
func runLive(t *testing.T) (*streamServer, *pricer, <-chan error) {
	t.Helper()
	s := &streamServer{fakeServer: &fakeServer{}, streams: make(chan *hijacked, 8)}
	s.balance.Store(100000)
	s.state.Store(gameStateJSON("PLAYING", "g", 1))
	ts := httptest.NewServer(s)
	t.Cleanup(ts.Close)
	ctx, cancel := context.WithCancel(context.Background())
	st := &pricer{}
	d := New(Options{Server: ts.URL, APIKey: "k", Strategy: st, ExitOnFinish: true})
	done := make(chan error, 1)
	go func() { done <- d.Run(ctx) }()
	t.Cleanup(cancel)
	return s, st, done
}

func nextHijacked(t *testing.T, s *streamServer, within time.Duration) *hijacked {
	t.Helper()
	select {
	case h := <-s.streams:
		t.Cleanup(func() { h.conn.Close() })
		return h
	case <-time.After(within):
		t.Fatalf("the driver opened no new stream within %v", within)
	}
	return nil
}

func waitFor(t *testing.T, within time.Duration, what string, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(within)
	for !cond() {
		if time.Now().After(deadline) {
			t.Fatalf("timed out after %v waiting for %s", within, what)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

// actedOn: the strategy was called for the tick and every tick call's price reached the server.
func actedOn(st *pricer, s *streamServer, tick int64) func() bool {
	return func() bool {
		return slices.Contains(st.ticks(), tick) && len(s.recs("price")) >= len(st.ticks())
	}
}

// Rehearsal fault "second-stream": another client opens /stream with our key, the server ends ours cleanly
// and refuses us while the other one is closing; the driver must reopen its stream, act on the next ticks and
// exit when the game finishes.
func TestStreamReplacedReconnectsAndExits(t *testing.T) {
	s, st, done := runLive(t)

	s1 := nextHijacked(t, s, 3*time.Second)
	s1.head()
	s1.tickEvents(1)
	waitFor(t, 3*time.Second, "an action on tick 1", actedOn(st, s, 1))

	s.busy.Store(1)
	s.state.Store(gameStateJSON("PLAYING", "g", 2))
	s1.replaced()
	t0 := time.Now()
	s2 := nextHijacked(t, s, 5*time.Second) // 1 s after the end, then 1 s after the 503
	s2.head()
	s2.tickEvents(2)
	waitFor(t, 3*time.Second, "an action on tick 2, after the reconnect", actedOn(st, s, 2))
	t.Logf("acting again %v after the stream was replaced", time.Since(t0).Round(time.Millisecond))

	s2.event("tick", `{"tick":3,"phase":"FINISHED","leaderboard":[]}`)
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("Run: %v", err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("the driver did not exit after FINISHED")
	}
	if got := st.ticks(); !slices.Equal(got, []int64{1, 2}) {
		t.Fatalf("tick calls %v, want [1 2]", got)
	}
}

// The stream misses the end of the game (silent, never closed): the watchdog's /game/state must end the run,
// not start waiting for a "new game". After FINISHED the server has no active game (gameName null); or the
// organizers already set up the next one, which a fresh process plays (the restart loop relies on exit 0).
func TestExitsWhenGameGoneWhileBlind(t *testing.T) {
	for _, c := range []struct{ phase, name string }{{"FINISHED", ""}, {"LOBBY", "g2"}} {
		t.Run(c.phase+"_"+c.name, func(t *testing.T) {
			s, st, done := runLive(t)
			s1 := nextHijacked(t, s, 3*time.Second)
			s1.head()
			s1.tickEvents(1)
			waitFor(t, 3*time.Second, "an action on tick 1", actedOn(st, s, 1))

			s.state.Store(gameStateJSON(c.phase, c.name, 0))
			select {
			case err := <-done:
				if err != nil {
					t.Fatalf("Run: %v", err)
				}
			case <-time.After(5 * time.Second): // watchdog: every 3 s
				t.Fatal("the driver did not exit once its game was no longer the server's active one")
			}
		})
	}
}

func TestStreamIdleWhilePlaying(t *testing.T) {
	d := New(Options{Server: "http://127.0.0.1:1", APIKey: "k"})
	if d.streamIdle() != 0 {
		t.Fatal("lobby: want the client default")
	}
	playing(d, 5, 2000)
	if got := d.streamIdle(); got != 10*time.Second {
		t.Fatalf("2 s ticks: %v, want the 10 s floor", got)
	}
	d.w.Set.TickMs = 5000
	if got := d.streamIdle(); got != 20*time.Second {
		t.Fatalf("5 s ticks: %v, want 4 ticks", got)
	}
	d.w.Phase = core.Finished
	if d.streamIdle() != 0 {
		t.Fatal("finished: want the client default")
	}
}
