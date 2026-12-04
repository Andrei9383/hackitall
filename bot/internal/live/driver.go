// Package live drives a core.Strategy against the organizers' server: SSE in, REST out.
//
// One goroutine (Run's loop) owns the World and calls the strategy; a worker goroutine sends the actions
// in order and reports each outcome back to the loop; the client's stream goroutine reads SSE and reconnects.
// The call order is the one in team/contracts/bot-core.md.
package live

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"runtime/debug"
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
}

type Driver struct {
	opt   Options
	c     *client.Client
	clock *Clock
	w     *World
	log   *EventLog

	bidCooldownMs atomic.Int64 // copy of Set.BidCooldownMs for the worker

	actCh chan core.Action
	resCh chan core.Result

	results []core.Result // waiting for the next strategy call
	wakeAt  int64         // server ms; 0 = none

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
	lastTickAt    time.Time
	pollUntil     time.Time
	pollNext      time.Time
	mapTried      bool
	probed        bool
	shelfFetched  map[int64]bool
}

func New(opt Options) *Driver {
	d := &Driver{
		opt:   opt,
		c:     client.New(opt.Server, opt.APIKey),
		clock: &Clock{},
		log:   NewEventLog(opt.LogDir),
		actCh: make(chan core.Action, 4096),
		resCh: make(chan core.Result, 4096),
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
	if d.opt.TicksHint > 0 {
		d.w.Set.PlayingTicks = d.opt.TicksHint
		d.w.Set.MaxContractDur = max(1, int(float64(d.opt.TicksHint)*core.DefMaxDurFraction))
	}
	d.results, d.wakeAt = nil, 0
	d.started, d.tick0Done, d.sawLive = false, false, false
	d.tickDelivered, d.pendingTick = -1, -1
	d.mapTried, d.probed = false, false
	d.shelfFetched = map[int64]bool{}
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
	watchdog := time.NewTicker(3 * time.Second)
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
		case r := <-d.resCh:
			d.handleResult(ctx, r)
			for more := true; more; {
				select {
				case r := <-d.resCh:
					d.handleResult(ctx, r)
				default:
					more = false
				}
			}
			d.call(ctx, core.WhyResults)
		case <-timer.C:
			d.handleTimers(ctx)
		case <-watchdog.C:
			d.watch(ctx)
		}
		d.log.Flush()
		if d.opt.ExitOnFinish && d.sawLive && d.w.Phase == core.Finished {
			slog.Info("game finished", "tick", d.w.Tick, "balance", d.w.Balance)
			d.drainResults(ctx)
			return nil
		}
	}
}

func (d *Driver) nextDeadline() time.Duration {
	next := time.Now().Add(time.Hour)
	if d.wakeAt > 0 {
		t := time.UnixMilli(d.wakeAt - d.clock.Offset())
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
	dt := time.Until(next)
	if dt < 0 {
		dt = 0
	}
	return dt
}

// ---------------------------------------------------------------- state refresh

// refresh rebuilds the world from REST (startup, reconnect, tick 0, watchdog).
func (d *Driver) refresh(ctx context.Context, full bool) {
	gs, err := d.c.GameState(ctx)
	if err != nil {
		slog.Warn("GET /game/state failed", "err", err)
		return
	}
	if gs.GameName != d.gameName {
		if d.gameName != "" {
			slog.Info("new game", "name", gs.GameName)
			d.resetGame()
		}
		d.gameName = gs.GameName
		name := gs.GameName
		if name == "" {
			name = "nogame"
		}
		d.log.Open(fmt.Sprintf("%s_%s", time.Now().Format("20060102-150405"), name), d.w.Me)
	}
	d.w.ApplyGameState(gs)
	d.log.Write("rest", "game/state", gs)
	if d.w.Phase == core.Auction || d.w.Phase == core.Playing {
		d.sawLive = true
	}
	if me, err := d.c.Me(ctx); err == nil {
		d.w.ApplyMe(me)
	}
	if ss, err := d.c.Suppliers(ctx); err == nil {
		d.w.ApplySuppliers(ss)
		d.log.Write("rest", "suppliers", ss)
	}
	if lb, err := d.c.Leaderboard(ctx); err == nil {
		d.w.ApplyLeaderboard(lb)
	}
	if !d.mapTried {
		d.mapTried = true
		if m, err := d.c.Map(ctx); err == nil {
			d.w.ApplyMap(m)
			d.log.Write("rest", "game/map", m)
		}
	}
	mine := map[int64]bool{}
	for _, id := range d.w.MyStoreIDs() {
		mine[id] = true
	}
	var ids []int64
	for _, id := range d.w.StoreIDs() {
		if mine[id] || (full && !d.shelfFetched[id] && !d.w.ShelfKnown(id)) {
			ids = append(ids, id)
		}
	}
	// In parallel: one after another, 40 stores at 100 ms round trip kept a restarted bot blind for 4 s
	// before its first strategy call (rehearsal, card #18).
	for _, sd := range d.fetchStores(ctx, ids) {
		d.w.ApplyStore(sd)
		d.shelfFetched[sd.Id] = true
	}
	if !d.started {
		d.started = true
		d.call(ctx, core.WhyStart)
	}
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

// watch is the safety net: phase changes we might have missed on the stream.
func (d *Driver) watch(ctx context.Context) {
	gs, err := d.c.GameState(ctx)
	if err != nil {
		return
	}
	if gs.GameName != d.gameName {
		d.refresh(ctx, true)
		return
	}
	prev := d.w.Phase
	ph := phaseOf(gs.Phase)
	switch {
	case ph == core.Finished && d.sawLive:
		d.w.Phase = core.Finished
	case ph == core.Playing && !d.tick0Done && gs.Tick == 0:
		d.startPlaying(ctx)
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
	d.w.CloseAllRounds()
	d.refresh(ctx, false)
	d.w.Phase = core.Playing
	d.sawLive = true
	slog.Info("PLAYING: tick 0", "stores", d.w.MyStoreIDs(), "balance", d.w.Balance)
	d.log.Write("driver", "tick0", nil)
	d.probeDuration(ctx)
	d.tickDelivered = 0
	d.call(ctx, core.WhyTick)
}

// probeDuration learns the contract duration cap (and from it the game length, when there is no hint): a
// contract far over any possible cap is refused with "...the limit of N ticks" and costs nothing. It needs
// a store of ours; without one there is nothing to sign anyway.
func (d *Driver) probeDuration(ctx context.Context) {
	if d.probed {
		return
	}
	stores := d.w.MyStoreIDs()
	if len(stores) == 0 || len(d.w.suppliers) == 0 {
		return
	}
	d.probed = true
	sup := d.w.suppliers[0]
	a := core.Action{Kind: core.Sign, Supplier: sup.ID, Store: stores[0], Qty: 1, Price: sup.Price,
		Dur: 1_000_000_000, Tag: "probe"}
	rctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	r := toResult(a, d.send(rctx, a))
	cancel()
	d.log.Write("probe", "duration", r)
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

// ---------------------------------------------------------------- events

func (d *Driver) handleEvent(ctx context.Context, ev client.RawEvent) {
	if ev.Name == "" {
		slog.Info("stream connected")
		d.log.Write("driver", "connected", nil)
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
		d.onAuction(ctx, &a)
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
	if d.pendingTick >= 0 && d.gotMarket && d.gotContracts && d.gotZone {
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
	d.gotZone, d.gotMarket, d.gotContracts = false, false, false
	wait := 400 * time.Millisecond
	if d.w.Set.TickMs > 0 {
		wait = time.Duration(d.w.Set.TickMs*35/100) * time.Millisecond
	}
	d.tickDeadline = now.Add(wait)
	if ss, err := d.c.Suppliers(ctx); err == nil {
		d.w.ApplySuppliers(ss)
		d.log.Write("rest", "suppliers", ss) // drill load per tick, for arena/roundlog.py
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

func (d *Driver) onAuction(ctx context.Context, a *client.AuctionEvent) {
	d.sawLive = true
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
	if !r.Open {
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

func (d *Driver) handleTimers(ctx context.Context) {
	now := time.Now()
	if d.pendingTick >= 0 && !now.Before(d.tickDeadline) {
		d.log.Write("driver", "tick-timeout", map[string]bool{"zone": d.gotZone, "market": d.gotMarket, "contracts": d.gotContracts})
		d.deliverTick(ctx)
	}
	if !d.pollNext.IsZero() && !now.Before(d.pollNext) {
		d.pollNext = time.Time{}
		if d.w.OpenRounds() == 0 && !d.tick0Done {
			if gs, err := d.c.GameState(ctx); err == nil {
				switch phaseOf(gs.Phase) {
				case core.Playing:
					if gs.Tick == 0 {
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
		}
	}
	if d.wakeAt > 0 && d.clock.Now() >= d.wakeAt {
		d.wakeAt = 0
		d.call(ctx, core.WhyTimer)
	}
}

// ---------------------------------------------------------------- strategy calls

func (d *Driver) handleResult(ctx context.Context, r core.Result) {
	if r.OK {
		if id := d.w.NoteAccepted(r.Action); id > 0 {
			r.ContractID = id
		}
		if r.Action.Kind == core.Cancel {
			if me, err := d.c.Me(ctx); err == nil { // the refund is the server's to compute
				d.w.ApplyMe(me)
			}
		}
	}
	if r.Code == "DURATION_LIMIT" && r.Limit > 0 {
		d.w.Set.MaxContractDur = r.Limit
		if d.opt.TicksHint == 0 && d.w.Set.PlayingTicks == 0 {
			d.w.Set.PlayingTicks = int(float64(r.Limit) / core.DefMaxDurFraction)
		}
	}
	d.results = append(d.results, r)
}

func (d *Driver) drainResults(ctx context.Context) {
	deadline := time.After(2 * time.Second)
	for {
		select {
		case r := <-d.resCh:
			d.handleResult(ctx, r)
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
	if d.w.Phase == core.Finished {
		return
	}
	for _, a := range acts {
		select {
		case d.actCh <- a:
		case <-ctx.Done():
			return
		}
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

// worker sends the actions in order: bids respect the cooldown, every write respects Retry-After.
func (d *Driver) worker(ctx context.Context) {
	var lastBid, blockedUntil time.Time
	for {
		var a core.Action
		select {
		case <-ctx.Done():
			return
		case a = <-d.actCh:
		}
		if w := time.Until(blockedUntil); w > 0 {
			sleepCtx(ctx, w)
		}
		if a.Kind == core.Bid {
			cd := time.Duration(d.bidCooldownMs.Load()) * time.Millisecond
			if cd <= 0 {
				cd = 500 * time.Millisecond
			}
			if w := time.Until(lastBid.Add(cd + 25*time.Millisecond)); w > 0 { // margin: the server admits on its own clock
				sleepCtx(ctx, w)
			}
			lastBid = time.Now()
		}
		rctx, cancel := context.WithTimeout(ctx, 5*time.Second)
		err := d.send(rctx, a)
		cancel()
		r := toResult(a, err)
		if r.Code == "RATE_LIMITED" {
			blockedUntil = time.Now().Add(time.Duration(r.RetryMs) * time.Millisecond)
		}
		d.log.Write("action", kindName(a.Kind), r)
		if !r.OK {
			slog.Debug("action refused", "kind", kindName(a.Kind), "code", r.Code, "msg", r.Msg)
		}
		select {
		case d.resCh <- r:
		case <-ctx.Done():
			return
		}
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
