// Package live drives a core.Strategy against the organizers' server: SSE in, REST out.
//
// One goroutine (Run's loop) owns the World and calls the strategy; a worker goroutine sends the actions
// (see worker for the order) and reports the outcomes back to the loop; the client's stream goroutine reads
// SSE and reconnects; the per-tick GET /suppliers and the periodic reads (watchdog, leaderboard, the poll for
// PLAYING, the connection warm-up) run in their own goroutines and hand their answers to the loop, so the loop
// never waits on the network while a bid wake-up is due (card #65). The call order is the one in
// team/contracts/bot-core.md.
package live

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"runtime/debug"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"hackitall/bot/internal/client"
	"hackitall/bot/internal/core"
)

type Options struct {
	Server, APIKey string
	Strategy       core.Strategy
	TicksHint      int    // game length, when the operator knows it (0 = unknown)
	LogDir         string // JSONL event log directory ("" = none)
	ExitOnFinish   bool   // return once a game this process saw running is FINISHED
	NoClockClamp   bool   // round-open clock samples not clamped to the Date-header bounds (card #65 off)
	// Card #137 (clockdrift.go): a drifting / stepped server clock.
	NoClockDrift       bool   // never switch to the drift model (the clock as before card #137)
	ClockDriftMarginMs int64  // with the drift model on, bids land this much earlier
	NoClockDateSteps   bool   // with the drift model on, Date headers only ever move bids earlier
	ClockStepSafetyMs  int64  // a step back found by a Date header is applied this much short (0 = default, < 0 = none)
	NoClockFailEarly   bool   // the drift model as card #137 left it (card #149's fail-early changes off)
	ClockRevert        string // card #149's single switches put back as #137 had them (comma list, --clock-revert)
	// ClockUnsteadyMarginMs: bids land this much earlier before the drift model can decide, while the Date
	// headers show an unsteady server clock (Clock.UnsteadyMarginMs).
	ClockUnsteadyMarginMs int64
	// FastTick0 (card #104): the tick-0 opening book. The last auction round's CLOSED event is the start of
	// PLAYING; the tick-0 call goes out right after the duration probe, with what the auction left (our stores,
	// the suppliers, the balance), and the REST refresh runs in the background; Signs no longer wait for the
	// SetPrices of their group. false = the classic path (reads first, then the call; prices before signs).
	FastTick0 bool
}

type Driver struct {
	opt   Options
	c     *client.Client
	clock *Clock
	w     *World
	log   *EventLog

	bidCooldownMs atomic.Int64            // copy of Set.BidCooldownMs for the worker
	bids          atomic.Pointer[bidBook] // this game's bid timings (card #97); the worker adds, the loop reports
	priceFails    atomic.Int64            // refused price writes this process (card #97 alarm)
	settingsSeen  string                  // the game settings line last logged (card #97)

	actCh   chan []core.Action // one strategy call's actions per element
	resCh   chan []core.Result // one dispatched group's outcomes per element, in action order
	supCh   chan supResult
	asyncCh chan asyncResult // answers of the background reads (startAsync)

	blockMu      sync.Mutex // worker side: Retry-After pause shared by the parallel senders
	blockedUntil time.Time

	results []core.Result // waiting for the next strategy call
	wakeAt  int64         // server ms; 0 = none

	watchEvery time.Duration // watchdog period (3 s)

	gameName      string
	sawLive       bool
	started       bool
	tick0Done     bool
	tickDelivered int64
	pendingTick   int64 // -1 = none
	tickDeadline  time.Time
	gotZone       bool
	gotMarket     bool
	gotContracts  bool
	gotSuppliers  bool
	supInFlight   bool      // an async GET /suppliers has not answered yet
	supSeq        int64     // last GET /suppliers issued
	supApplied    int64     // newest GET /suppliers applied to the World
	lastCloseAt   time.Time // local receive time of the last CLOSED auction event of a round we saw open
	lastTickAt    time.Time
	pollUntil     time.Time
	pollNext      time.Time
	idleSet       time.Duration // stream idle limit last given to the client
	mapTried      bool
	probed        bool
	shelfFetched  map[int64]bool

	epoch      int64            // bumped by resetGame: background answers from an older game are dropped
	asyncBusy  [asyncKinds]bool // a background read of this kind is in flight
	asyncAgain [asyncKinds]bool // ... and another one was wanted meanwhile
	fallbacks  map[int64]bool   // rounds closed FALLBACK whose owner a background GET /game/state will tell
	refreshDue time.Time        // a stream-connect refresh deferred away from a bid wake-up (zero = none)
	warmAt     time.Time        // when to warm the REST connection for the next wake-up (zero = none)
	warmFor    int64            // the wake-up (server ms) the last warm-up was scheduled for
	lastWarm   time.Time        // when the last warm-up was sent

	driftLogged bool // the operator line last said the clock drift model was on (card #137)
	// FastTick0 (card #104)
	fastWait   bool      // the tick-0 call waits for the duration probe's answer
	bgPending  bool      // the fast path's background refresh starts after the tick-0 call (kickBgRefresh)
	fastAt     time.Time // when the fast tick-0 path started (log timing)
	writesSent int64     // Sign/Cancel actions handed to the worker (loop side)
	writesDone int64     // their results handled: equal = no balance-changing write in flight
}

// quietBeforeWake: no blocking request on the loop this close to a bid wake-up (card #65): a 300 ms GET at
// T-400 ms pushed the decisive bid (aimed ~175 ms before the deadline) past it.
const quietBeforeWake = 1500 * time.Millisecond

func New(opt Options) *Driver {
	clock, _ := newClock149(&Clock{NoClamp: opt.NoClockClamp, NoDrift: opt.NoClockDrift, DriftMarginMs: opt.ClockDriftMarginMs,
		NoDateSteps: opt.NoClockDateSteps, UnsteadyMarginMs: opt.ClockUnsteadyMarginMs, StepSafetyMs: opt.ClockStepSafetyMs},
		!opt.NoClockFailEarly, opt.ClockRevert) // main checks ClockRevert (CheckClockRevert)
	d := &Driver{
		opt:     opt,
		c:       client.New(opt.Server, opt.APIKey),
		clock:   clock,
		log:     NewEventLog(opt.LogDir),
		actCh:   make(chan []core.Action, 4096),
		resCh:   make(chan []core.Result, 4096),
		supCh:   make(chan supResult, 16),
		asyncCh: make(chan asyncResult, 64),

		// Card #149: not a whole number of seconds, so the watchdog's Date headers sweep the server's sub-second
		// phase (a 3 s period samples one phase: the Date bounds then miss a drift that stays inside one second).
		watchEvery: 3137 * time.Millisecond,
	}
	d.c.OnResponse = d.clock.Observe
	d.resetGame()
	return d
}

func (d *Driver) resetGame() {
	me := ""
	if d.w != nil {
		me = d.w.Me
	}
	d.w = NewWorld()
	d.w.Me = me
	d.bids.Store(newBidBook())
	if d.opt.TicksHint > 0 {
		d.w.Set.PlayingTicks = d.opt.TicksHint
		d.w.Set.MaxContractDur = max(1, int(float64(d.opt.TicksHint)*core.DefMaxDurFraction))
	}
	d.results, d.wakeAt = nil, 0
	d.started, d.tick0Done, d.sawLive = false, false, false
	d.tickDelivered, d.pendingTick = -1, -1
	d.mapTried, d.probed = false, false
	d.shelfFetched = map[int64]bool{}
	d.lastCloseAt = time.Time{}
	d.epoch++
	d.fallbacks = map[int64]bool{}
	d.refreshDue, d.warmAt, d.warmFor = time.Time{}, time.Time{}, 0
	d.fastWait, d.fastAt, d.bgPending = false, time.Time{}, false
	d.settingsSeen = ""
}

// Run plays until ctx is cancelled or (with ExitOnFinish) the game finishes.
func (d *Driver) Run(ctx context.Context) error {
	defer d.log.Close()
	// Identify (also marks the team active in LOBBY). Retry until the server answers.
	for backoff := time.Second; ; {
		me, err := d.c.Me(ctx)
		if err == nil {
			d.w.ApplyMe(me)
			slog.Info("identified", "team", me.TeamName, "balance", me.Balance)
			break
		}
		slog.Warn("GET /teams/me failed, retrying", "err", err, "in", backoff)
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(backoff):
		}
		backoff = min(backoff*2, 8*time.Second)
	}

	go d.worker(ctx)
	events := d.c.Stream(ctx)
	watchdog := time.NewTicker(d.watchEvery)
	defer watchdog.Stop()
	timer := time.NewTimer(time.Hour)
	defer timer.Stop()

	for {
		timer.Reset(d.nextDeadline())
		select {
		case <-ctx.Done():
			return ctx.Err()
		case ev, ok := <-events:
			if !ok {
				return ctx.Err()
			}
			d.handleEvent(ctx, ev)
		case s := <-d.supCh:
			d.onSuppliers(ctx, s)
		case a := <-d.asyncCh:
			d.onAsync(ctx, a)
		case rs := <-d.resCh:
			d.onResults(ctx, rs)
		case <-timer.C:
			d.handleTimers(ctx)
		case <-watchdog.C:
			d.watch(ctx)
		}
		d.runDeferredRefresh(ctx)
		d.log.Flush()
		if idle := d.streamIdle(); idle != d.idleSet {
			d.idleSet = idle
			d.c.SetStreamIdle(idle)
		}
		if d.opt.ExitOnFinish && d.sawLive && d.w.Phase == core.Finished {
			slog.Info("game finished", "tick", d.w.Tick, "balance", d.w.Balance)
			d.drainResults(ctx)
			return nil
		}
	}
}

// streamIdle is how long the stream may stay silent before the client drops and reopens it: while PLAYING a
// tick is due every TickMs, so 4 ticks without any event (at least 10 s) mean a dead stream; otherwise the
// client's default, a few server heartbeats (0).
func (d *Driver) streamIdle() time.Duration {
	if d.w.Phase == core.Playing && d.w.Set.TickMs > 0 {
		return max(4*time.Duration(d.w.Set.TickMs)*time.Millisecond, 10*time.Second)
	}
	return 0
}

func (d *Driver) nextDeadline() time.Duration {
	next := time.Now().Add(time.Hour)
	if d.wakeAt > 0 {
		t := time.UnixMilli(d.clock.LocalAt(d.wakeAt))
		if t.Before(next) {
			next = t
		}
	}
	if d.pendingTick >= 0 && d.tickDeadline.Before(next) {
		next = d.tickDeadline
	}
	if !d.pollNext.IsZero() && d.pollNext.Before(next) {
		next = d.pollNext
	}
	if !d.warmAt.IsZero() && d.warmAt.Before(next) {
		next = d.warmAt
	}
	if !d.refreshDue.IsZero() {
		// Re-check once the wake-up is past (or at the latest maxRefreshDefer after the deferral).
		t := d.refreshDue.Add(maxRefreshDefer)
		if d.wakeAt > 0 {
			if w := time.UnixMilli(d.clock.LocalAt(d.wakeAt)).Add(50 * time.Millisecond); w.Before(t) {
				t = w
			}
		}
		if t.Before(next) {
			next = t
		}
	}
	dt := time.Until(next)
	if dt < 0 {
		dt = 0
	}
	return dt
}

// ---------------------------------------------------------------- state refresh

// refresh rebuilds the world from REST (startup, reconnect, tick 0, watchdog).
func (d *Driver) refresh(ctx context.Context, full bool) { d.refreshWith(ctx, full, false) }

// tick0FetchTimeout bounds the tick-0 reads: past it the first call goes out with what the auction left.
const tick0FetchTimeout = 4 * time.Second

// refreshWith sends the reads in parallel (they used to go one after another: ~5 round trips, plus one per
// batch of stores) and applies them in the old order once all have answered: game state (a new game resets the
// world and starts over), identity and balance, suppliers, leaderboard, map, stores. Stores the game state
// shows to be ours that were not fetched yet follow in a second batch.
//
// tick0 (startPlaying): no leaderboard wait (it is read in the background), a bound on the wait, and the
// contract duration probe alongside when a store and a supplier are already known (it needs nothing else).
func (d *Driver) refreshWith(ctx context.Context, full, tick0 bool) {
	rctx := ctx
	if tick0 {
		var cancel context.CancelFunc
		rctx, cancel = context.WithTimeout(ctx, tick0FetchTimeout)
		defer cancel()
	}
	var (
		wg     sync.WaitGroup
		gs     *client.GameState
		gsErr  error
		me     *client.TeamInfo
		meErr  error
		ss     []client.Supplier
		ssErr  error
		lb     []client.LeaderboardEntry
		lbErr  error = errSkipped
		gm     *client.GameMap
		gmErr  error = errSkipped
		stores []*client.StoreDetail
		probe  *core.Result
	)
	run := func(f func()) {
		wg.Add(1)
		go func() { defer wg.Done(); f() }()
	}
	d.supSeq++
	seq := d.supSeq
	run(func() { gs, gsErr = d.c.GameState(rctx) })
	run(func() { me, meErr = d.c.Me(rctx) })
	run(func() { ss, ssErr = d.c.Suppliers(rctx) })
	if !tick0 {
		run(func() { lb, lbErr = d.c.Leaderboard(rctx) })
	}
	mapAsked := !d.mapTried
	if mapAsked {
		d.mapTried = true
		run(func() { gm, gmErr = d.c.Map(rctx) })
	}
	ids := d.storesToFetch(full, nil)
	if len(ids) > 0 {
		run(func() { stores = d.fetchStores(rctx, ids) })
	}
	if tick0 {
		if a, ok := d.probeAction(); ok {
			run(func() { r := d.sendProbe(ctx, a); probe = &r })
		}
	}
	wg.Wait()
	if probe != nil {
		d.applyProbe(*probe)
	}

	if gsErr != nil {
		slog.Warn("GET /game/state failed", "err", gsErr)
		if mapAsked {
			d.mapTried = false // its answer is dropped with the rest: the next refresh asks again
		}
		return
	}
	if gs.GameName != d.gameName {
		if d.gameName != "" && d.sawLive && d.opt.ExitOnFinish {
			// The game we played is no longer the server's active one: once FINISHED, /game/state reports no
			// game (gameName null), or the next one. It is over. Taking it for a new game reset sawLive and kept
			// a bot whose stream missed the FINISHED tick running forever (rehearsal, card #64).
			slog.Info("game over: no longer the server's active game", "game", d.gameName, "now", gs.GameName)
			d.w.Phase = core.Finished
			return
		}
		reset := d.gameName != ""
		if reset {
			slog.Info("new game", "name", gs.GameName)
			d.resetGame()
		}
		d.gameName = gs.GameName
		name := gs.GameName
		if name == "" {
			name = "nogame"
		}
		d.log.Open(fmt.Sprintf("%s_%s", time.Now().Format("20060102-150405"), name), d.w.Me)
		if reset {
			d.refreshWith(ctx, full, tick0) // everything above was read for the old world
			return
		}
	}
	d.w.ApplyGameState(gs)
	d.log.Write("rest", "game/state", gs)
	if d.w.Phase == core.Auction || d.w.Phase == core.Playing {
		d.sawLive = true
	}
	if meErr == nil {
		d.w.ApplyMe(me)
	}
	if ssErr == nil && seq > d.supApplied {
		d.supApplied = seq
		d.w.ApplySuppliers(ss)
		d.log.Write("rest", "suppliers", ss)
		d.syncProduct(ss)
	}
	d.noteSettings(gs, ss, ssErr == nil)
	if lbErr == nil {
		d.w.ApplyLeaderboard(lb)
	}
	if gmErr == nil {
		d.w.ApplyMap(gm)
		d.log.Write("rest", "game/map", gm)
	}
	got := map[int64]bool{}
	for _, sd := range stores {
		d.w.ApplyStore(sd)
		d.shelfFetched[sd.Id] = true
		got[sd.Id] = true
	}
	for _, id := range ids {
		got[id] = true // asked already (answered or not): not again in this refresh
	}
	if more := d.storesToFetch(full, got); len(more) > 0 {
		for _, sd := range d.fetchStores(rctx, more) {
			d.w.ApplyStore(sd)
			d.shelfFetched[sd.Id] = true
		}
	}
	if tick0 {
		d.startAsync(ctx, asyncLeaderboard)
	}
	if !d.started {
		d.started = true
		d.call(ctx, core.WhyStart)
	}
}

// errSkipped marks a read refreshWith did not send.
var errSkipped = fmt.Errorf("not requested")

// storesToFetch lists the stores a refresh reads: ours, and with full every store whose shelf is unknown
// (skip: already asked in this refresh).
func (d *Driver) storesToFetch(full bool, skip map[int64]bool) []int64 {
	mine := map[int64]bool{}
	for _, id := range d.w.MyStoreIDs() {
		mine[id] = true
	}
	var ids []int64
	for _, id := range d.w.StoreIDs() {
		if skip[id] {
			continue
		}
		if mine[id] || (full && !d.shelfFetched[id] && !d.w.ShelfKnown(id)) {
			ids = append(ids, id)
		}
	}
	return ids
}

// fetchStores reads GET /stores/{id} for every id, 8 at a time, and returns the ones that answered (in id
// order). The caller applies them: the World stays owned by the loop goroutine.
func (d *Driver) fetchStores(ctx context.Context, ids []int64) []*client.StoreDetail {
	out := make([]*client.StoreDetail, len(ids))
	sem := make(chan struct{}, 8)
	var wg sync.WaitGroup
	for i, id := range ids {
		wg.Add(1)
		sem <- struct{}{}
		go func() {
			defer func() { <-sem; wg.Done() }()
			if sd, err := d.c.Store(ctx, id); err == nil {
				out[i] = sd
			}
		}()
	}
	wg.Wait()
	res := out[:0]
	for _, sd := range out {
		if sd != nil {
			res = append(res, sd)
		}
	}
	return res
}

// watch is the safety net: phase changes we might have missed on the stream. Its GET /game/state runs in the
// background (applyWatch takes the answer): it never holds the loop while a bid wake-up is due.
func (d *Driver) watch(ctx context.Context) { d.startAsync(ctx, asyncWatch) }

func (d *Driver) applyWatch(ctx context.Context, gs *client.GameState) {
	ph := phaseOf(gs.Phase)
	if ph == core.Finished && d.sawLive {
		d.w.Phase = core.Finished // before the name check: a FINISHED game is no longer active (gameName null)
		return
	}
	if gs.GameName != d.gameName {
		d.refresh(ctx, true)
		return
	}
	prev := d.w.Phase
	switch {
	case ph == core.Playing && !d.tick0Done && gs.Tick == 0:
		if d.opt.FastTick0 {
			d.fastPlaying(ctx, "watch")
		} else {
			d.startPlaying(ctx)
		}
	case ph == core.Playing && prev != core.Playing:
		d.tick0Done = true
		d.w.Phase = core.Playing
		d.w.CloseAllRounds()
	case ph == core.Auction:
		d.sawLive = true
		if prev == core.Lobby {
			d.w.Phase = core.Auction
		}
	}
}

// startPlaying delivers tick 0: PLAYING has begun and the first tick has not happened yet.
func (d *Driver) startPlaying(ctx context.Context) {
	if d.tick0Done {
		return
	}
	d.tick0Done = true
	d.pollUntil, d.pollNext = time.Time{}, time.Time{}
	d.warmAt = time.Time{}
	d.w.CloseAllRounds()
	d.refreshWith(ctx, false, true)
	d.w.Phase = core.Playing
	d.sawLive = true
	slog.Info("PLAYING: tick 0", "stores", d.w.MyStoreIDs(), "balance", d.w.Balance)
	d.log.Write("driver", "tick0", nil)
	d.reportBids()
	d.probeDuration(ctx) // the store or the supplier became known only now (no-op once probed)
	d.tickDelivered = 0
	d.call(ctx, core.WhyTick)
}

// ---------------------------------------------------------------- fast tick 0 (card #104)

// The engine's tick scheduler and auction poller start together at the auction's start, and tick() does
// nothing until PLAYING: the first PLAYING tick fires 0-TickMs after the poll that closed the last round
// (whose CLOSED event is the start of PLAYING, see World.AuctionOver). Every contract submitted before that
// tick competes for the empty drills at tick 1 by offered price; one submitted after it queues behind the
// ACTIVE ones, which are never displaced. The classic path spent ~5 round trips (GET /leaderboard on the
// CLOSED event, the poll for PLAYING, the tick-0 refresh, the SetPrice phase before the Signs) and made tick 0
// in 3 of 16 engine runs (#81). The fast path needs one: the duration probe (the strategy needs the cap).

// fastProbeRetry: a probe that reaches the server before the PLAYING commit is applied (the CLOSED event is
// sent from the same commit, microseconds earlier) is refused WRONG_PHASE: retry this often, this many times.
const (
	fastProbeRetry = 25 * time.Millisecond
	fastProbeTries = 40
)

// fastPlaying starts PLAYING at tick 0 without blocking reads: what the auction left is all the tick-0 call
// needs (our stores, their shelves and zones from the rounds, the suppliers read before, the balance), the
// duration probe goes out at once and the call follows its answer; the REST refresh runs in the background,
// started only once the tick-0 call has handed its writes to the worker. It falls back to the classic
// startPlaying (reads first) whenever what the auction left is not enough: see fastFallback.
func (d *Driver) fastPlaying(ctx context.Context, why string) {
	if d.tick0Done {
		return
	}
	if reason := d.fastFallback(why); reason != "" {
		slog.Info("fast tick 0: classic path", "why", why, "reason", reason)
		d.log.Write("driver", "tick0-fast-fallback", map[string]any{"why": why, "reason": reason,
			"stores": len(d.w.MyStoreIDs()), "suppliers": len(d.w.suppliers), "open": d.w.OpenRounds()})
		d.startPlaying(ctx)
		return
	}
	d.tick0Done = true
	d.fastAt = time.Now()
	d.pollUntil, d.pollNext = time.Time{}, time.Time{}
	d.warmAt = time.Time{}
	d.wakeAt = 0 // an auction timer has nothing left to do
	d.w.CloseAllRounds()
	d.w.Phase = core.Playing
	d.w.Tick = 0
	d.w.ClearSupplierLoad()
	d.sawLive = true
	d.tickDelivered = 0
	if b := d.w.AuctionBalance(); b >= 0 && b < d.w.Balance {
		d.w.Balance = b // the last round's price, if we won it, is not in any read yet
	}
	slog.Info("PLAYING: tick 0 (fast)", "why", why, "stores", d.w.MyStoreIDs(), "balance", d.w.Balance)
	d.log.Write("driver", "tick0-fast", map[string]any{"why": why, "stores": d.w.MyStoreIDs(), "balance": d.w.Balance,
		"maxDur": d.w.Set.MaxContractDur})
	d.reportBids()
	// The background refresh waits for the tick-0 call (kickBgRefresh): its 5-13 GETs sent now would take the
	// warm keep-alive connection from the probe and the Signs, which would dial new ones (review #353).
	d.bgPending = true
	if d.w.Set.MaxContractDur > 0 { // known already (the operator's --ticks hint)
		d.fastCall(ctx)
		return
	}
	a, ok := d.probeAction()
	if !ok {
		d.fastCall(ctx)
		return
	}
	d.fastWait = true
	d.asyncBusy[asyncProbe] = true
	epoch := d.epoch
	go func() {
		var r core.Result
		for try := 0; try < fastProbeTries; try++ {
			r = d.sendProbe(ctx, a)
			if r.Code != "WRONG_PHASE" || ctx.Err() != nil {
				break
			}
			sleepCtx(ctx, fastProbeRetry)
		}
		select {
		case d.asyncCh <- asyncResult{kind: asyncProbe, epoch: epoch, probe: &r}:
		case <-ctx.Done():
		}
	}()
}

// fastFallback says why the fast path must not run ("" = it may):
//   - no store of ours or no known supplier: nothing to sign from what the auction left;
//   - the PLAYING phase was seen by the watch's GET /game/state while a round is still open here (its CLOSED
//     event has not arrived): closing it locally would drop a round we lead (store missing, balance too high);
//   - the auction's spending is unknown (a FALLBACK round that may be ours, no starting balance): the balance
//     would be the pre-close read, and a FALLBACK-won store would be missing from the tick-0 call.
func (d *Driver) fastFallback(why string) string {
	switch {
	case len(d.w.MyStoreIDs()) == 0:
		return "no-store"
	case len(d.w.suppliers) == 0:
		return "no-supplier"
	case why == "watch" && d.w.OpenRounds() > 0:
		return "round-open"
	case d.w.AuctionBalance() < 0:
		return "auction-balance-unknown"
	}
	return ""
}

// kickBgRefresh starts the fast path's background refresh once, after the tick-0 call (or when that call is
// no longer due).
func (d *Driver) kickBgRefresh(ctx context.Context) {
	if !d.bgPending {
		return
	}
	d.bgPending = false
	d.startBgRefresh(ctx)
}

// applyFastProbe takes the probe's answer and makes the tick-0 call. A probe that did not tell the cap (an
// error, a timeout) is sent again at the next tick (onTick); a refused real Sign tells it as well.
func (d *Driver) applyFastProbe(ctx context.Context, r *core.Result) {
	if r == nil {
		return
	}
	d.applyProbe(*r)
	if r.Code != "DURATION_LIMIT" {
		d.probed = false
		slog.Warn("fast tick 0: duration probe failed", "code", r.Code, "msg", r.Msg)
	}
	if d.fastWait {
		d.fastCall(ctx)
	}
	d.kickBgRefresh(ctx) // tick 1 came first, or the call was undone
}

// fastCall is the tick-0 call of the fast path (once), then the background refresh.
func (d *Driver) fastCall(ctx context.Context) {
	d.fastWait = false
	defer d.kickBgRefresh(ctx)
	if d.w.Phase != core.Playing || d.w.Tick != 0 || d.tickDelivered != 0 {
		return // tick 1 came first: its own call follows its events
	}
	d.log.Write("driver", "tick0", map[string]any{"fast": true, "ms": time.Since(d.fastAt).Milliseconds()})
	d.call(ctx, core.WhyTick)
}

// bgRefresh is the background refresh of the fast tick-0 path: the same reads as refreshWith.
type bgRefresh struct {
	seq      int64 // GET /suppliers sequence number
	writes   int64 // d.writesSent when the reads were sent
	done     int64 // d.writesDone then: below writes = a write was in flight (the reads may precede it)
	mapAsked bool
	gs       *client.GameState
	gsErr    error
	me       *client.TeamInfo
	meErr    error
	ss       []client.Supplier
	ssErr    error
	lb       []client.LeaderboardEntry
	lbErr    error
	gm       *client.GameMap
	gmErr    error
	stores   []*client.StoreDetail
}

// startBgRefresh reads the game state, identity, suppliers, leaderboard, the map (once) and our stores in
// parallel, off the loop; applyBgRefresh takes the answers.
func (d *Driver) startBgRefresh(ctx context.Context) {
	if d.asyncBusy[asyncRefresh] {
		return
	}
	d.asyncBusy[asyncRefresh] = true
	d.supSeq++
	b := &bgRefresh{seq: d.supSeq, writes: d.writesSent, done: d.writesDone, mapAsked: !d.mapTried, gmErr: errSkipped}
	if b.mapAsked {
		d.mapTried = true
	}
	ids := d.w.MyStoreIDs()
	epoch := d.epoch
	go func() {
		rctx, cancel := context.WithTimeout(ctx, asyncTimeout)
		defer cancel()
		var wg sync.WaitGroup
		run := func(f func()) {
			wg.Add(1)
			go func() { defer wg.Done(); f() }()
		}
		run(func() { b.gs, b.gsErr = d.c.GameState(rctx) })
		run(func() { b.me, b.meErr = d.c.Me(rctx) })
		run(func() { b.ss, b.ssErr = d.c.Suppliers(rctx) })
		run(func() { b.lb, b.lbErr = d.c.Leaderboard(rctx) })
		if b.mapAsked {
			run(func() { b.gm, b.gmErr = d.c.Map(rctx) })
		}
		if len(ids) > 0 {
			run(func() { b.stores = d.fetchStores(rctx, ids) })
		}
		wg.Wait()
		select {
		case d.asyncCh <- asyncResult{kind: asyncRefresh, epoch: epoch, ref: b, err: b.gsErr}:
		case <-ctx.Done():
		}
	}()
}

// balanceFresh: a balance read sent when d.writesSent was writes and d.writesDone was done is current only if no
// balance-changing write (Sign, Cancel) was in flight then (done == writes: the server had answered every one
// before the reads left; the fast tick-0 refresh starts right after its Signs are handed to the worker) and
// none was handed to the worker since. Otherwise the World's own bookkeeping (NoteAccepted) is newer than the
// read, which may predate some of our accepted signs (or include some whose result is still on its way:
// debited twice).
func (d *Driver) balanceFresh(writes, done int64) bool {
	return done == writes && d.writesSent == writes && d.writesDone == d.writesSent
}

// applyBgRefresh applies the background refresh like refreshWith does, except that the balance is taken only
// when no write raced the reads, and nothing calls the strategy (its next call sees the result).
func (d *Driver) applyBgRefresh(ctx context.Context, b *bgRefresh) {
	if b == nil {
		return
	}
	if b.gsErr != nil {
		slog.Warn("fast tick 0: background GET /game/state failed", "err", b.gsErr)
		if b.mapAsked {
			d.mapTried = false
		}
		return
	}
	if b.gs.GameName != d.gameName {
		d.refresh(ctx, true) // another game: the classic refresh handles it
		return
	}
	if ph := phaseOf(b.gs.Phase); ph == core.Auction && d.w.Tick == 0 {
		// Cannot happen with the engine (the last CLOSED event follows the PLAYING commit): undo, poll as before.
		slog.Error("fast tick 0: the server is still in AUCTION; back to polling for PLAYING")
		d.log.Write("driver", "tick0-fast-undo", nil)
		d.tick0Done, d.fastWait = false, false
		d.w.Phase = core.Auction
		d.pollUntil, d.pollNext = time.Now().Add(5*time.Second), time.Now()
		return
	}
	fresh := d.balanceFresh(b.writes, b.done)
	bal := d.w.Balance
	tick := d.w.Tick
	d.w.ApplyGameState(b.gs)
	d.log.Write("rest", "game/state", b.gs)
	if b.meErr == nil {
		d.w.ApplyMe(b.me)
	}
	if b.ssErr == nil && b.seq > d.supApplied {
		d.supApplied = b.seq
		d.w.ApplySuppliers(b.ss)
		d.log.Write("rest", "suppliers", b.ss)
		d.syncProduct(b.ss)
	}
	d.noteSettings(b.gs, b.ss, b.ssErr == nil)
	if b.lbErr == nil {
		d.w.ApplyLeaderboard(b.lb)
	}
	if !fresh {
		d.w.Balance = bal
	}
	if d.w.Tick < tick {
		d.w.Tick = tick
	}
	if b.gmErr == nil {
		d.w.ApplyMap(b.gm)
		d.log.Write("rest", "game/map", b.gm)
	}
	for _, sd := range b.stores {
		d.w.ApplyStore(sd)
		d.shelfFetched[sd.Id] = true
	}
	server := int64(-1) // the balance the read saw (before or after our tick-0 signs reached the server)
	if b.meErr == nil {
		server = b.me.Balance
	}
	d.log.Write("driver", "tick0-refresh", map[string]any{"ms": time.Since(d.fastAt).Milliseconds(), "fresh": fresh,
		"balance": d.w.Balance, "server": server})
}

// probeDuration learns the contract duration cap (and from it the game length, when there is no hint): a
// contract far over any possible cap is refused with "...the limit of N ticks" and costs nothing. It needs
// a store of ours; without one there is nothing to sign anyway.
func (d *Driver) probeDuration(ctx context.Context) {
	if a, ok := d.probeAction(); ok {
		d.applyProbe(d.sendProbe(ctx, a))
	}
}

// probeAction is the probe contract, once per game, when a store of ours and a supplier are known (it marks
// the probe as sent).
func (d *Driver) probeAction() (core.Action, bool) {
	if d.probed {
		return core.Action{}, false
	}
	stores := d.w.MyStoreIDs()
	if len(stores) == 0 || len(d.w.suppliers) == 0 {
		return core.Action{}, false
	}
	d.probed = true
	sup := d.w.suppliers[0]
	return core.Action{Kind: core.Sign, Supplier: sup.ID, Store: stores[0], Qty: 1, Price: sup.Price,
		Dur: 1_000_000_000, Tag: "probe"}, true
}

// sendProbe sends the probe (any goroutine: it touches no state but the log).
func (d *Driver) sendProbe(ctx context.Context, a core.Action) core.Result {
	rctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	r := toResult(a, d.send(rctx, a))
	d.log.Write("probe", "duration", r)
	return r
}

func (d *Driver) applyProbe(r core.Result) {
	if r.Code == "DURATION_LIMIT" && r.Limit > 0 {
		d.w.Set.MaxContractDur = r.Limit
		if d.opt.TicksHint == 0 {
			d.w.Set.PlayingTicks = int(float64(r.Limit) / core.DefMaxDurFraction)
		}
		slog.Info("contract duration cap", "ticks", r.Limit, "game ticks (est.)", d.w.Set.PlayingTicks)
	} else if r.OK {
		slog.Error("duration probe was accepted (unexpected)", "result", r) // cannot happen: cap <= 100000 ticks
	}
}

// ---------------------------------------------------------------- background reads

type asyncKind int

const (
	asyncWatch       asyncKind = iota // GET /game/state, the watchdog (applyWatch)
	asyncPoll                         // GET /game/state, the poll for PLAYING after the last round (applyPoll)
	asyncLeaderboard                  // GET /leaderboard (balances), after a round closes
	asyncFallback                     // GET /game/state, the owner of a store won by FALLBACK
	asyncWarm                         // a cheap GET before a bid wake-up: a live pooled connection for the bid
	asyncProbe                        // the duration probe of the fast tick-0 path (applyFastProbe)
	asyncRefresh                      // the fast tick-0 path's REST refresh, in the background (applyBgRefresh)
	asyncKinds
)

// asyncResult is the answer to one background read.
type asyncResult struct {
	kind  asyncKind
	epoch int64
	gs    *client.GameState
	lb    []client.LeaderboardEntry
	err   error
	probe *core.Result
	ref   *bgRefresh
}

const asyncTimeout = 5 * time.Second

// startAsync sends a background read of this kind (at most one at a time per kind: when one is in flight, a
// fresh one follows its answer). The answer reaches the loop on asyncCh (onAsync).
func (d *Driver) startAsync(ctx context.Context, kind asyncKind) {
	if d.asyncBusy[kind] {
		d.asyncAgain[kind] = kind != asyncWarm
		return
	}
	d.asyncBusy[kind] = true
	epoch := d.epoch
	go func() {
		rctx, cancel := context.WithTimeout(ctx, asyncTimeout)
		defer cancel()
		a := asyncResult{kind: kind, epoch: epoch}
		switch kind {
		case asyncWatch, asyncPoll, asyncFallback:
			a.gs, a.err = d.c.GameState(rctx)
		case asyncLeaderboard:
			a.lb, a.err = d.c.Leaderboard(rctx)
		case asyncWarm:
			a.err = d.c.Warm(rctx)
		}
		select {
		case d.asyncCh <- a:
		case <-ctx.Done():
		}
	}()
}

// onAsync applies a background answer on the loop goroutine (which owns the World). Answers sent before a
// game reset are dropped.
func (d *Driver) onAsync(ctx context.Context, a asyncResult) {
	d.asyncBusy[a.kind] = false
	again := d.asyncAgain[a.kind]
	d.asyncAgain[a.kind] = false
	if a.err != nil {
		slog.Debug("background read failed", "kind", int(a.kind), "err", a.err)
	}
	if a.epoch == d.epoch {
		switch a.kind {
		case asyncProbe:
			d.applyFastProbe(ctx, a.probe)
		case asyncRefresh:
			d.applyBgRefresh(ctx, a.ref)
		case asyncWatch:
			if a.err == nil {
				d.applyWatch(ctx, a.gs)
			}
		case asyncPoll:
			d.applyPoll(ctx, a.gs, a.err)
		case asyncLeaderboard:
			if a.err == nil {
				d.w.ApplyLeaderboard(a.lb)
			}
		case asyncFallback:
			d.applyFallback(ctx, a.gs, a.err)
		case asyncWarm:
			if a.err == nil {
				d.log.Write("driver", "warm", map[string]int64{"rtt": d.clock.RTT()})
			}
		}
	}
	if again && a.kind != asyncProbe && a.kind != asyncRefresh {
		d.startAsync(ctx, a.kind)
	}
}

// ---------------------------------------------------------------- events

func (d *Driver) handleEvent(ctx context.Context, ev client.RawEvent) {
	if ev.Name == "" {
		d.lastCloseAt = time.Time{} // a round seen first after a reconnect may have been open for seconds
		slog.Info("stream connected")
		d.log.Write("driver", "connected", nil)
		if d.started && d.nearWake() {
			// A reconnect just before a bid: the stream brings the auction state; the REST reload waits until
			// the wake-up has been served (runDeferredRefresh).
			if d.refreshDue.IsZero() {
				d.refreshDue = time.Now()
			}
			d.log.Write("driver", "refresh-deferred", nil)
			return
		}
		d.refreshDue = time.Time{}
		d.refresh(ctx, true)
		return
	}
	if ev.Name == "heartbeat" {
		return
	}
	d.log.Write("event", ev.Name, ev.Data)
	switch ev.Name {
	case "tick":
		var t client.TickEvent
		if json.Unmarshal(ev.Data, &t) != nil {
			return
		}
		d.onTick(ctx, &t)
	case "auction":
		var a client.AuctionEvent
		if json.Unmarshal(ev.Data, &a) != nil {
			return
		}
		d.onAuction(ctx, &a, eventTime(ev))
	case "market":
		var m client.MarketEvent
		if json.Unmarshal(ev.Data, &m) == nil {
			d.w.ApplyMarket(&m)
			d.gotMarket = true
		}
	case "contracts":
		var c client.ContractsEvent
		if json.Unmarshal(ev.Data, &c) == nil {
			d.w.ApplyContracts(&c)
			d.gotContracts = true
		}
	case "zone-stats":
		var z client.ZoneStatsEvent
		if json.Unmarshal(ev.Data, &z) == nil {
			d.w.ApplyZoneStats(&z)
			d.gotZone = true
		}
	}
	d.maybeDeliver(ctx)
}

// eventTime is when the stream goroutine read the event (not when the loop got to it).
func eventTime(ev client.RawEvent) time.Time {
	if ev.LocalMs > 0 {
		return time.UnixMilli(ev.LocalMs)
	}
	return time.Now()
}

// maybeDeliver calls the strategy for the pending tick once all of its data is in.
func (d *Driver) maybeDeliver(ctx context.Context) {
	if d.pendingTick >= 0 && d.gotMarket && d.gotContracts && d.gotZone && d.gotSuppliers {
		d.deliverTick(ctx)
	}
}

func (d *Driver) onTick(ctx context.Context, t *client.TickEvent) {
	ph := phaseOf(t.Phase)
	if ph == core.Playing || ph == core.Auction {
		d.sawLive = true
	}
	if d.pendingTick >= 0 && t.Tick > d.pendingTick {
		d.deliverTick(ctx) // the previous tick's events were incomplete: go with what we have
	}
	d.w.ApplyTick(t)
	if ph == core.Finished {
		return
	}
	if ph != core.Playing {
		return
	}
	if t.Tick == 0 {
		d.startPlaying(ctx)
		return
	}
	d.tick0Done = true
	d.w.CloseAllRounds()
	d.reportBids() // once per game (no-op after tick 0 reported it)
	if t.Tick <= d.tickDelivered {
		return // a snapshot of a tick we already handled
	}
	now := time.Now()
	if !d.lastTickAt.IsZero() && t.Tick == d.tickDelivered+1 {
		ms := now.Sub(d.lastTickAt).Milliseconds()
		if d.w.Set.TickMs == 0 {
			d.w.Set.TickMs = ms
		} else {
			d.w.Set.TickMs = (d.w.Set.TickMs*3 + ms) / 4
		}
	}
	d.lastTickAt = now
	d.probeDuration(ctx) // joined mid-game (restart): learn the cap before the next call
	d.pendingTick = t.Tick
	d.gotZone, d.gotMarket, d.gotContracts, d.gotSuppliers = false, false, false, false
	wait := 400 * time.Millisecond
	if d.w.Set.TickMs > 0 {
		wait = time.Duration(d.w.Set.TickMs*35/100) * time.Millisecond
	}
	d.tickDeadline = now.Add(wait)
	d.fetchSuppliers(ctx, t.Tick)
}

// supResult is the answer to one asynchronous GET /suppliers.
type supResult struct {
	tick, seq int64
	ss        []client.Supplier
	err       error
}

// fetchSuppliers starts GET /suppliers for a tick without blocking the loop: the tick's SSE events are read
// meanwhile, and the strategy is called once both are in (or at the tick deadline). At most one request is in
// flight: when the previous one has not answered yet, the server is slow and this tick does not wait for it.
func (d *Driver) fetchSuppliers(ctx context.Context, tick int64) {
	if d.supInFlight {
		d.gotSuppliers = true
		return
	}
	d.supInFlight = true
	d.supSeq++
	seq := d.supSeq
	go func() {
		rctx, cancel := context.WithTimeout(ctx, 5*time.Second)
		ss, err := d.c.Suppliers(rctx)
		cancel()
		select {
		case d.supCh <- supResult{tick: tick, seq: seq, ss: ss, err: err}:
		case <-ctx.Done():
		}
	}()
}

// onSuppliers applies an async GET /suppliers answer (on the loop goroutine, which owns the World).
func (d *Driver) onSuppliers(ctx context.Context, s supResult) {
	d.supInFlight = false
	if s.err == nil && s.seq > d.supApplied {
		d.supApplied = s.seq
		d.w.ApplySuppliers(s.ss)
		d.log.Write("rest", "suppliers", s.ss) // drill load per tick, for arena/roundlog.py
		d.syncProduct(s.ss)
	} else if s.err != nil {
		slog.Debug("GET /suppliers failed", "err", s.err)
	}
	if s.tick == d.pendingTick {
		d.gotSuppliers = true // also on error: waiting longer would not help
		d.maybeDeliver(ctx)
	}
}

func (d *Driver) deliverTick(ctx context.Context) {
	if d.pendingTick < 0 {
		return
	}
	d.tickDelivered = d.pendingTick
	d.pendingTick = -1
	d.call(ctx, core.WhyTick)
}

// freshOpenWindow: the OPEN event of the next round follows the previous round's CLOSED event within the same
// server auctionTick, i.e. milliseconds apart; anything later is not a round that opened just now.
const freshOpenWindow = time.Second

func (d *Driver) onAuction(ctx context.Context, a *client.AuctionEvent, recv time.Time) {
	d.sawLive = true
	d.bids.Load().setEnd(a.RoundId, a.EndsAtEpochMs)
	d.calibrate(a, recv)
	if _, ok := d.w.storeByNm[a.StoreName]; !ok {
		d.refresh(ctx, false) // a store we have not seen: reload the map
	} else if d.w.Phase == core.Lobby {
		// The auction just started: starting balances were assigned now.
		if me, err := d.c.Me(ctx); err == nil {
			d.w.ApplyMe(me)
		}
		if lb, err := d.c.Leaderboard(ctx); err == nil {
			d.w.ApplyLeaderboard(lb)
		}
	}
	r := d.w.ApplyAuction(a, d.clock.Now())
	if !r.Open && d.opt.FastTick0 && !d.tick0Done && d.w.Phase != core.Playing && d.w.Phase != core.Finished && d.w.AuctionOver() {
		// The last round closed: PLAYING has started (card #104). No read before the tick-0 call.
		d.fastPlaying(ctx, "last-close")
		return
	}
	if !r.Open {
		if d.nearWake() {
			// Another round's decisive bid is due (several rounds open, ZONE_PARALLEL): the reads go to the
			// background (card #65); a slow GET here used to hold the loop (10 s client timeout) past the bid.
			// The strategy sees this close now and the FALLBACK owner in a second call (applyFallback).
			d.startAsync(ctx, asyncLeaderboard)
			if r.Outcome == "FALLBACK" && r.StoreID != 0 {
				d.fallbacks[r.ID] = true
				d.startAsync(ctx, asyncFallback)
			}
		} else {
			// No bid due soon: read now, so that the call below sees the balances and the FALLBACK owner (the
			// strategy learns from each closed round once).
			if lb, err := d.c.Leaderboard(ctx); err == nil {
				d.w.ApplyLeaderboard(lb)
			}
			if r.Outcome == "FALLBACK" {
				if gs, err := d.c.GameState(ctx); err == nil {
					d.w.ApplyGameState(gs)
					if r.StoreID != 0 {
						r.Winner = d.w.stores[r.StoreID].Owner
					}
				}
			}
		}
		if d.w.OpenRounds() == 0 {
			// Maybe the last round: poll for PLAYING so that we act at tick 0.
			d.pollUntil = time.Now().Add(5 * time.Second)
			d.pollNext = time.Now()
		}
	} else {
		d.pollUntil, d.pollNext = time.Time{}, time.Time{}
	}
	d.call(ctx, core.WhyAuction)
}

// calibrate feeds the clock with the first OPEN event of a round that opened right after the previous round
// closed (see Clock.ObserveRoundOpen). The first round of an auction and rounds first seen after a
// (re)connect are skipped: their opening instant is unknown.
func (d *Driver) calibrate(a *client.AuctionEvent, recv time.Time) {
	r, seen := d.w.rounds[a.RoundId]
	if !strings.EqualFold(a.Status, "OPEN") {
		if seen && r.Open { // a round we watched close live
			d.lastCloseAt = recv
		}
		return
	}
	if seen || d.lastCloseAt.IsZero() {
		return
	}
	if dt := recv.Sub(d.lastCloseAt); dt < 0 || dt > freshOpenWindow {
		return
	}
	used := d.clock.ObserveRoundOpen(a.EndsAtEpochMs, d.w.Set.RoundSeconds, recv)
	if used || d.clock.DriftOn() {
		rec := d.clock.DriftInfo() // card #137: drift model state (driftPpm, model, steps, jump, pending, ...)
		rec["round"], rec["offset"], rec["unc"] = a.RoundId, d.clock.Offset(), d.clock.Uncertainty()
		rec["rtt"], rec["clamp"] = d.clock.RTT(), d.clock.LastOpenClamp()
		d.log.Write("driver", "clock-open", rec)
		if on := rec["model"] == 1; on != d.driftLogged {
			d.driftLogged = on
			slog.Warn("server clock", "driftModel", on, "driftPpm", rec["driftPpm"], "steps", rec["steps"],
				"stepMs", rec["step"], "dateRestarts", rec["restarts"])
		}
	}
}

func (d *Driver) handleTimers(ctx context.Context) {
	now := time.Now()
	if d.pendingTick >= 0 && !now.Before(d.tickDeadline) {
		d.log.Write("driver", "tick-timeout", map[string]bool{"zone": d.gotZone, "market": d.gotMarket,
			"contracts": d.gotContracts, "suppliers": d.gotSuppliers})
		d.deliverTick(ctx)
	}
	if !d.pollNext.IsZero() && !now.Before(d.pollNext) {
		d.pollNext = time.Time{}
		if d.w.OpenRounds() == 0 && !d.tick0Done {
			d.startAsync(ctx, asyncPoll) // applyPoll
		}
	}
	if d.wakeAt > 0 && d.clock.Now() >= d.wakeAt {
		d.wakeAt = 0
		d.call(ctx, core.WhyTimer)
	}
	if !d.warmAt.IsZero() && !time.Now().Before(d.warmAt) {
		d.warmAt = time.Time{}
		if d.w.Phase == core.Auction && d.wakeAt > 0 {
			d.lastWarm = time.Now()
			d.startAsync(ctx, asyncWarm)
		}
	}
}

// applyPoll takes the answer of the poll for PLAYING (after the last round closed).
func (d *Driver) applyPoll(ctx context.Context, gs *client.GameState, err error) {
	if d.tick0Done || d.w.OpenRounds() > 0 {
		return
	}
	ph := core.Auction
	if err == nil {
		ph = phaseOf(gs.Phase)
	}
	switch ph {
	case core.Playing:
		if gs.Tick == 0 && d.opt.FastTick0 {
			d.fastPlaying(ctx, "poll")
		} else if gs.Tick == 0 {
			d.startPlaying(ctx)
		} else {
			d.tick0Done = true
		}
	case core.Auction:
		if time.Now().Before(d.pollUntil) {
			d.pollNext = time.Now().Add(50 * time.Millisecond)
		}
	}
}

// applyFallback: a round closed FALLBACK (someone with a lower bid won); /game/state tells the owner.
func (d *Driver) applyFallback(ctx context.Context, gs *client.GameState, err error) {
	if err != nil || len(d.fallbacks) == 0 {
		return
	}
	d.w.ApplyGameState(gs)
	for id := range d.fallbacks {
		if r := d.w.rounds[id]; r != nil && r.StoreID != 0 {
			if st := d.w.stores[r.StoreID]; st != nil {
				r.Winner = st.Owner
			}
		}
		delete(d.fallbacks, id)
	}
	if d.w.Phase == core.Auction {
		d.call(ctx, core.WhyAuction)
	}
}

// nearWake: a bid wake-up is due within quietBeforeWake (or overdue).
func (d *Driver) nearWake() bool {
	return d.w.Phase == core.Auction && d.wakeAt > 0 &&
		d.wakeAt-d.clock.Now() < quietBeforeWake.Milliseconds()
}

// maxRefreshDefer: a deferred stream-connect refresh waits at most this long, even if wake-ups keep coming.
const maxRefreshDefer = 3 * time.Second

// runDeferredRefresh runs the stream-connect refresh that handleEvent deferred, once no wake-up is near.
func (d *Driver) runDeferredRefresh(ctx context.Context) {
	if d.refreshDue.IsZero() || (d.nearWake() && time.Since(d.refreshDue) < maxRefreshDefer) {
		return
	}
	d.refreshDue = time.Time{}
	d.refresh(ctx, true)
}

// Warm-up (card #65): a pooled keep-alive connection can be closed by the server or a proxy (idle timeout,
// N requests per connection); a bid that has to reconnect pays 1 RTT (TCP) + 1-2 RTT (TLS). A cheap GET
// warmLead before a bid wake-up leaves a live connection at the top of the pool (Go reuses the most recent).
const (
	warmLead    = 600 * time.Millisecond
	warmMinLead = 350 * time.Millisecond // closer than this, a warm-up would race the bid itself
	warmEvery   = time.Second            // at most one warm-up per second
)

// scheduleWarm plans the warm-up for the wake-up the strategy just asked for (auction only).
func (d *Driver) scheduleWarm() {
	if d.w.Phase != core.Auction || d.wakeAt <= 0 || d.wakeAt != d.warmFor {
		d.warmAt = time.Time{} // planned for another wake-up: it could land right next to this one's bid
	}
	if d.w.Phase != core.Auction || d.wakeAt <= 0 || d.wakeAt == d.warmFor {
		return
	}
	wake := time.UnixMilli(d.clock.LocalAt(d.wakeAt))
	at := wake.Add(-warmLead)
	now := time.Now()
	if time.Until(wake) < warmMinLead || now.Sub(d.lastWarm) < warmEvery && at.Sub(d.lastWarm) < warmEvery {
		return
	}
	if at.Before(now) {
		at = now
	}
	d.warmFor, d.warmAt = d.wakeAt, at
}

// ---------------------------------------------------------------- strategy calls

// onResults takes every outcome that is ready, re-reads the balance at most once (for all the accepted
// cancels among them: one GET /me per cancel blocked the loop for a round trip each) and calls the strategy.
func (d *Driver) onResults(ctx context.Context, rs []core.Result) {
	needMe := d.handleResults(rs)
	for more := true; more; {
		select {
		case rs := <-d.resCh:
			needMe = d.handleResults(rs) || needMe
		default:
			more = false
		}
	}
	if needMe {
		d.refreshMe(ctx)
	}
	d.call(ctx, core.WhyResults)
}

// handleResults records a group of outcomes; it reports whether the balance must be re-read (an accepted
// cancel: the refund is the server's to compute). The caller reads it once for everything it drained.
func (d *Driver) handleResults(rs []core.Result) (needMe bool) {
	for _, r := range rs {
		if d.handleResult(r) {
			needMe = true
		}
	}
	return needMe
}

func (d *Driver) refreshMe(ctx context.Context) {
	if me, err := d.c.Me(ctx); err == nil {
		d.w.ApplyMe(me)
	}
}

func (d *Driver) handleResult(r core.Result) (needMe bool) {
	if r.Action.Kind == core.Sign || r.Action.Kind == core.Cancel {
		d.writesDone++
	}
	if r.OK {
		if id := d.w.NoteAccepted(r.Action); id > 0 {
			r.ContractID = id
		}
		needMe = r.Action.Kind == core.Cancel
	}
	if r.Code == "DURATION_LIMIT" && r.Limit > 0 {
		d.w.Set.MaxContractDur = r.Limit
		if d.opt.TicksHint == 0 && d.w.Set.PlayingTicks == 0 {
			d.w.Set.PlayingTicks = int(float64(r.Limit) / core.DefMaxDurFraction)
		}
	}
	d.results = append(d.results, r)
	return needMe
}

func (d *Driver) drainResults(ctx context.Context) {
	deadline := time.After(2 * time.Second)
	needMe := false
	defer func() {
		if needMe {
			d.refreshMe(ctx)
		}
	}()
	for {
		select {
		case rs := <-d.resCh:
			needMe = d.handleResults(rs) || needMe
		case <-deadline:
			return
		default:
			if len(d.actCh) == 0 {
				return
			}
			time.Sleep(20 * time.Millisecond)
		}
	}
}

func (d *Driver) call(ctx context.Context, why core.Why) {
	if d.w.Me == "" {
		return
	}
	d.bidCooldownMs.Store(d.w.Set.BidCooldownMs)
	o := d.w.Obs(why, d.clock.Now(), d.results)
	d.results = nil
	acts, wake := d.safeAct(o)
	prices := map[int64]int64{}
	for _, m := range o.Mine {
		prices[m.ID] = m.Price
	}
	d.log.Write("call", whyName(why), map[string]any{"tick": o.Tick, "phase": o.Phase, "now": o.NowMs,
		"balance": o.Balance, "prices": prices, "contracts": len(o.Contracts), "maxDur": o.Set.MaxContractDur,
		"results": len(o.Results), "actions": acts, "wake": wake})
	d.wakeAt = wake // every call replaces the timer; 0 clears it
	d.scheduleWarm()
	if d.w.Phase == core.Finished {
		return
	}
	if len(acts) == 0 {
		return
	}
	for _, a := range acts {
		if a.Kind == core.Sign || a.Kind == core.Cancel {
			d.writesSent++
		}
	}
	select {
	case d.actCh <- slices.Clone(acts):
	case <-ctx.Done():
	}
}

func (d *Driver) safeAct(o *core.Obs) (acts []core.Action, wake int64) {
	defer func() {
		if p := recover(); p != nil {
			slog.Error("strategy panic", "panic", p, "stack", string(debug.Stack()))
			d.log.Write("driver", "panic", fmt.Sprint(p))
			acts, wake = nil, 0
		}
	}()
	return d.opt.Strategy.Act(o)
}

func whyName(w core.Why) string {
	switch w {
	case core.WhyStart:
		return "start"
	case core.WhyAuction:
		return "auction"
	case core.WhyTick:
		return "tick"
	case core.WhyResults:
		return "results"
	case core.WhyTimer:
		return "timer"
	}
	return "?"
}

// ---------------------------------------------------------------- actions

const (
	maxParallelSends = 8   // concurrent requests per phase (like fetchStores)
	maxBatch         = 512 // actions taken from the queue at once
)

// worker sends the actions. It takes everything queued (one or more strategy calls) and dispatches it:
//   - bids one at a time, in order, at least bidCooldownMs+25ms apart (the server rate-limits them);
//   - the other actions between two bids form a group, sent in two parallel phases: first every Cancel and
//     SetPrice, then, once those have all answered, every Sign. Refunds of cancelled contracts are on the
//     books before the new contracts debit cash, and new prices are live at once. Signs of one group race
//     each other on the server (cash, supplier capacity): the strategy must not rely on their order.
//
// Every request waits out a Retry-After pause (RATE_LIMITED). Each group's outcomes reach the loop in one
// message, in the order of the actions, so the strategy sees them in one results call.
func (d *Driver) worker(ctx context.Context) {
	var lastBid time.Time
	for {
		var batch []core.Action
		select {
		case <-ctx.Done():
			return
		case batch = <-d.actCh:
		}
	drain:
		for len(batch) < maxBatch {
			select {
			case more := <-d.actCh:
				batch = append(batch, more...)
			default:
				break drain
			}
		}
		if !d.dispatch(ctx, batch, &lastBid) {
			return
		}
	}
}

// dispatch sends one batch (see worker); false once ctx is done.
func (d *Driver) dispatch(ctx context.Context, batch []core.Action, lastBid *time.Time) bool {
	var group []core.Action
	for _, a := range batch {
		if a.Kind != core.Bid {
			group = append(group, a)
			continue
		}
		if len(group) > 0 {
			if !d.deliver(ctx, d.sendGroup(ctx, group)) {
				return false
			}
			group = nil
		}
		if !d.deliver(ctx, []core.Result{d.sendBid(ctx, a, lastBid)}) {
			return false
		}
	}
	if len(group) > 0 {
		return d.deliver(ctx, d.sendGroup(ctx, group))
	}
	return true
}

func (d *Driver) deliver(ctx context.Context, rs []core.Result) bool {
	select {
	case d.resCh <- rs:
		return true
	case <-ctx.Done():
		return false
	}
}

// sendBid sends one bid after the cooldown since the previous one.
func (d *Driver) sendBid(ctx context.Context, a core.Action, lastBid *time.Time) core.Result {
	d.waitUnblocked(ctx)
	cd := time.Duration(d.bidCooldownMs.Load()) * time.Millisecond
	if cd <= 0 {
		cd = 500 * time.Millisecond
	}
	if w := time.Until(lastBid.Add(cd + 25*time.Millisecond)); w > 0 { // margin: the server admits on its own clock
		sleepCtx(ctx, w)
	}
	*lastBid = time.Now()
	return d.sendOne(ctx, a)
}

// sendGroup sends Cancels and SetPrices in parallel, then Signs in parallel; results in action order.
// With FastTick0 (card #104) only the Cancels go first (their refunds pay for the Signs); the Signs, then
// the SetPrices, follow in one parallel phase: a sign no longer waits a round trip for the prices.
func (d *Driver) sendGroup(ctx context.Context, group []core.Action) []core.Result {
	res := make([]core.Result, len(group))
	var first, second []int
	if d.opt.FastTick0 {
		var prices []int
		for i, a := range group {
			switch a.Kind {
			case core.Cancel:
				first = append(first, i)
			case core.Sign:
				second = append(second, i)
			default:
				prices = append(prices, i)
			}
		}
		second = append(second, prices...)
	} else {
		for i, a := range group {
			if a.Kind == core.Sign {
				second = append(second, i)
			} else {
				first = append(first, i)
			}
		}
	}
	d.sendParallel(ctx, group, first, res)
	d.sendParallel(ctx, group, second, res)
	return res
}

func (d *Driver) sendParallel(ctx context.Context, group []core.Action, idx []int, res []core.Result) {
	if len(idx) == 1 {
		d.waitUnblocked(ctx)
		res[idx[0]] = d.sendOne(ctx, group[idx[0]])
		return
	}
	sem := make(chan struct{}, maxParallelSends)
	var wg sync.WaitGroup
	for _, i := range idx {
		wg.Add(1)
		sem <- struct{}{}
		go func() {
			defer func() { <-sem; wg.Done() }()
			d.waitUnblocked(ctx) // after a RATE_LIMITED answer, the requests not yet sent wait
			res[i] = d.sendOne(ctx, group[i])
		}()
	}
	wg.Wait()
}

// sendOne sends one action and records a Retry-After pause.
func (d *Driver) sendOne(ctx context.Context, a core.Action) core.Result {
	rctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	var ci map[string]int64
	if a.Kind == core.Bid {
		ci = d.clock.DriftInfo() // card #149: the clock's state as the bid goes out (rehearse.py prints it)
	}
	sent := time.Now()
	srvSent := sent.UnixMilli() + d.clock.Offset()
	err := d.send(rctx, a)
	rtt := time.Since(sent).Milliseconds()
	cancel()
	r := toResult(a, err)
	if r.Code == "RATE_LIMITED" {
		d.blockFor(time.Duration(r.RetryMs) * time.Millisecond)
	}
	if a.Kind == core.Bid {
		code := r.Code
		if r.OK {
			code = "OK"
		}
		bt := d.bids.Load().add(a.Round, bidTiming{SentMs: sent.UnixMilli(), SrvSentMs: srvSent, RttMs: rtt, Code: code})
		d.log.Write("action", "bid", struct {
			core.Result
			Timing bidTiming        `json:"timing"`
			Clock  map[string]int64 `json:"clock,omitempty"`
		}{r, bt, ci})
	} else {
		d.log.Write("action", kindName(a.Kind), r)
	}
	if a.Kind == core.SetPrice && !r.OK {
		d.alarmPrice(a, r)
	}
	if !r.OK {
		slog.Debug("action refused", "kind", kindName(a.Kind), "code", r.Code, "msg", r.Msg)
	}
	return r
}

func (d *Driver) blockFor(w time.Duration) {
	until := time.Now().Add(w)
	d.blockMu.Lock()
	if until.After(d.blockedUntil) {
		d.blockedUntil = until
	}
	d.blockMu.Unlock()
}

func (d *Driver) waitUnblocked(ctx context.Context) {
	d.blockMu.Lock()
	until := d.blockedUntil
	d.blockMu.Unlock()
	if w := time.Until(until); w > 0 {
		sleepCtx(ctx, w)
	}
}

func (d *Driver) send(ctx context.Context, a core.Action) error {
	switch a.Kind {
	case core.Bid:
		return d.c.Bid(ctx, a.Round, a.Amount)
	case core.SetPrice:
		return d.c.SetPrice(ctx, a.Store, a.Price)
	case core.Sign:
		return d.c.Sign(ctx, client.ContractRequest{SupplierId: a.Supplier, StoreId: a.Store,
			QuantityPerTick: a.Qty, OfferedPrice: a.Price, DurationTicks: a.Dur})
	case core.Cancel:
		return d.c.Cancel(ctx, a.Contract)
	}
	return fmt.Errorf("unknown action kind %d", a.Kind)
}

func kindName(k core.Kind) string {
	switch k {
	case core.Bid:
		return "bid"
	case core.SetPrice:
		return "price"
	case core.Sign:
		return "sign"
	case core.Cancel:
		return "cancel"
	}
	return "?"
}

func sleepCtx(ctx context.Context, d time.Duration) {
	select {
	case <-ctx.Done():
	case <-time.After(d):
	}
}

// reportBids writes the auction's bid timing summary once per game (card #97): the event log gets the
// numbers, the operator one line, and a warning when the snipe needs more lead (bidSummary.ShiftMs).
func (d *Driver) reportBids() {
	s := d.bids.Load().takeReport()
	if s == nil {
		return
	}
	d.log.Write("driver", "bidstats", s)
	slog.Info("auction bids", "bids", s.Bids, "rttP50", s.RttP50, "rttP95", s.RttP95, "late", s.Late,
		"lateRttP95", s.LateP95, "leadP50", s.LeadP50, "marginP5", s.MarginP5, "minLeft", s.MinLeft,
		"expired", s.Expired, "codes", s.Codes)
	if s.ShiftMs > 0 || s.LateExp > 0 {
		slog.Warn("SNIPE MARGIN: late bids landed too close to the deadline; for the next round raise "+
			"hiddenTargetMs by shiftMs (cap 230 total; see team/reports/2026-12-05-97-sunday-defenses.md)",
			"shiftMs", s.ShiftMs, "lateExpired", s.LateExp, "marginP5", s.MarginP5)
	}
}

// syncProduct makes SetPrice name the product the drills sell (card #97): the local engine's catalog has one
// product (PRODUCE/STANDARD), but the server refuses a price for any product outside the production catalog,
// and a store whose price write fails keeps its old price, or sells for free if it never had one.
func (d *Driver) syncProduct(ss []client.Supplier) {
	cat, tier, n, ok := client.ProductOf(ss)
	if !ok {
		return
	}
	oldCat, oldTier := d.c.Product()
	if cat == oldCat && tier == oldTier {
		return
	}
	d.c.SetProduct(cat, tier)
	d.log.Write("driver", "product", map[string]any{"category": cat, "tier": tier, "products": n,
		"was": oldCat + "/" + oldTier})
	lvl := slog.LevelInfo
	if cat != client.DefaultProductCategory || tier != client.DefaultQualityTier || n > 1 {
		lvl = slog.LevelWarn // not the local engine's catalog: worth a look at the first price results
	}
	slog.Log(context.Background(), lvl, "PRODUCT: prices now name the drills' product", "category", cat,
		"tier", tier, "productsListed", n, "was", oldCat+"/"+oldTier)
}

// alarmPrice: a refused price write is an emergency (card #97): the store keeps its old price, or sells its
// stock for nothing if it never had one. Loud for the first ones, then every 20th.
func (d *Driver) alarmPrice(a core.Action, r core.Result) {
	n := d.priceFails.Add(1)
	cat, tier := d.c.Product()
	d.log.Write("driver", "price-fail", map[string]any{"store": a.Store, "price": a.Price, "code": r.Code,
		"msg": r.Msg, "product": cat + "/" + tier, "n": n})
	if n <= 5 || n%20 == 0 {
		slog.Error("PRICE WRITE REFUSED: the store keeps its old price, or sells for FREE if it never had one",
			"store", a.Store, "price", a.Price, "code", r.Code, "msg", r.Msg, "product", cat+"/"+tier, "failures", n)
	}
}

// noteSettings logs the game's visibility settings once they are known and whenever they change (card #97):
// publicStoreVisibility shows rivals' prices in /game/state, exposeQueuedDemand adds queuedQuantity to
// /suppliers. Both change what spice reads (UsePublicPrice, QueuedVisibility and their card #97 guards).
func (d *Driver) noteSettings(gs *client.GameState, ss []client.Supplier, haveSup bool) {
	if gs == nil {
		return
	}
	public := false
	for _, st := range gs.Stores {
		if st.Pricing != nil && st.Owner != d.w.Me {
			public = true
			break
		}
	}
	queued := "unknown"
	if haveSup && len(ss) > 0 {
		queued = "false"
		for _, s := range ss {
			if s.QueuedQuantity != nil {
				queued = "true"
				break
			}
		}
	}
	flag := func(b *bool) string {
		if b == nil {
			return "unknown"
		}
		return fmt.Sprint(*b)
	}
	line := fmt.Sprintf("publicStoreVisibility=%v exposeQueuedDemand=%s storeRevenueVisible=%s "+
		"storeRevenueSummaryVisible=%s supplierAssociationsVisible=%s", public, queued,
		flag(gs.StoreRevenueVisible), flag(gs.StoreRevenueSummaryVisible), flag(gs.SupplierAssociationsVisible))
	if line == d.settingsSeen || len(gs.Stores) == 0 {
		return
	}
	d.settingsSeen = line
	d.log.Write("driver", "settings", line)
	if public || queued == "true" {
		slog.Warn("GAME SETTINGS: a visibility flag is ON (note it; spice's card #97 guards phantomPriceGuard/stuckQueueGuard are off unless the params turn them on)", "settings", line)
	} else {
		slog.Info("game settings", "settings", line)
	}
}
