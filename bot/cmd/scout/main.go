// Command scout joins an unofficial scrimmage as a decoy house and records everything the player API shows
// about the other houses (card #116). It shares nothing with our real bot: its own minimal client (client.go),
// its own driver (this file) and the decoy strategy (bot/internal/zoo/decoy).
//
//	scout --url http://HOST:8080 --key TEAM_KEY --log scrim.jsonl            decoy + recorder
//	scout --url http://HOST:8080 --key TEAM_KEY --log scrim.jsonl --no-act   record only, never bid/sign/price
//	scout --url http://localhost:8080 --key SPECTATOR_KEY --spectator --log s.jsonl   when we host: all prices/stock
//	scout --url http://localhost:8080 --admin-secret SECRET --log a.jsonl    when we host: the admin read view
//
// The key may come from $SCOUT_KEY instead of --key. Then: scoutreport --log scrim.jsonl > profile.md
//
// What it records (JSONL, bot/internal/scoutlog): every server-sent event with its local receive time (ms);
// GET /game/state, /suppliers and /leaderboard about once per tick (every few seconds in LOBBY/AUCTION, and
// after every auction round closes); /game/map once per phase and after every stream reconnect; in
// spectator/admin mode also /stores/{id} of every owned store and /admin/supplier-links each tick, and in player
// mode the same when the game makes them visible (reads.go); which flags and reads were visible (meta records);
// every write the decoy makes with the server's answer. One SSE stream per key:
// a scout and another bot must never share a key (the newer stream replaces the older).
package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"hackitall/bot/internal/core"
	"hackitall/bot/internal/scoutlog"
	_ "hackitall/bot/internal/zoo/decoy" // registers "decoy"
)

type options struct {
	url, key, admin, logPath, params string
	display, fallbacks               string
	strategy                         string
	seed                             int64
	spectator, noAct, keep           bool
	maxRPS                           float64
	pollMs                           int64
	storePoll                        int
	ticks                            int
}

func main() {
	var o options
	flag.StringVar(&o.url, "url", "http://localhost:8080", "server base URL")
	flag.StringVar(&o.key, "key", os.Getenv("SCOUT_KEY"), "API key (default $SCOUT_KEY)")
	flag.StringVar(&o.admin, "admin-secret", "", "recorder only, as the host: read with X-Admin-Secret instead of a key")
	flag.StringVar(&o.logPath, "log", "", "JSONL log file (default house-logs/house-<time>.jsonl; raw server data: keep it out of git)")
	flag.BoolVar(&o.spectator, "spectator", false, "recorder only (the key is the Spectator team's): never acts, also polls every owned store and the supplier links")
	flag.BoolVar(&o.noAct, "no-act", false, "connect and record but never bid, sign or price (pure observation)")
	flag.BoolVar(&o.keep, "keep", false, "keep running after FINISHED and record the next game too")
	flag.Float64Var(&o.maxRPS, "max-rps", 20, "at most this many REST requests per second (server limit: 1000/s, 100 writes/s)")
	flag.Int64Var(&o.pollMs, "poll-ms", 1000, "at most one snapshot (state, suppliers, leaderboard) per this many ms")
	flag.IntVar(&o.storePoll, "store-poll", 80, "GET /stores/{id} for at most this many owned stores per snapshot (spectator/admin, or a player when stores are public; 0 = none)")
	flag.StringVar(&o.strategy, "strategy", strategies[0], "what this seat plays: "+strings.Join(strategies, ", "))
	flag.StringVar(&o.params, "params", "", "the strategy's params as a JSON object (unknown keys are refused), e.g. '{\"capHi\":0.5}'")
	flag.StringVar(&o.params, "decoy", "", "same as --params (kept for older launch lines)")
	flag.Int64Var(&o.seed, "seed", 1, "the strategy's seed (prober cap draws, jitter of bargain/creeper)")
	flag.IntVar(&o.ticks, "ticks", 0, "game length if announced (the decoy then never signs past the end); 0 = unknown")
	flag.StringVar(&o.display, "display-name", "", "in LOBBY only: PUT /teams/me with this display name (ASCII, at most 40 characters); never fails the run")
	flag.StringVar(&o.fallbacks, "display-fallbacks", "II,v2,X", "comma-separated suffixes tried as 'NAME SUFFIX', in order, when the name is taken")
	flag.Parse()
	if o.key == "" && o.admin == "" {
		fatal("need --key (or $SCOUT_KEY) or --admin-secret")
	}
	if o.admin != "" {
		o.spectator = true // the admin view is a recorder too
	}
	base, err := checkBase(o.url)
	if err != nil {
		fatal(err.Error())
	}
	o.url = base
	if o.strategy == "" {
		o.strategy = strategies[0]
	}
	if _, err := buildStrategy(o.strategy, o.params, o.seed); err != nil {
		fatal(err.Error()) // a typo in the strategy or its params: refuse before anything is sent
	}
	if o.display != "" {
		if _, err := validName(o.display); err != nil {
			fatal(err.Error()) // a typo or a give-away word: refuse before anything is sent
		}
	}
	if o.logPath == "" {
		// house-logs/ is gitignored at any depth: the raw log holds whatever the host sent.
		o.logPath = filepath.Join("house-logs", "house-"+time.Now().Format("20060102-150405")+".jsonl")
	}
	if err := os.MkdirAll(filepath.Dir(o.logPath), 0o700); err != nil {
		fatal(err.Error())
	}
	rec, err := scoutlog.Create(o.logPath)
	if err != nil {
		fatal(err.Error())
	}
	defer rec.Close()
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	s, err := newScout(o, rec)
	if err != nil {
		fatal(err.Error())
	}
	err = s.run(ctx)
	rec.Write(scoutlog.Record{Kind: "meta", Event: "stop", Note: errString(err)})
	fmt.Fprintf(os.Stderr, "house: %d records in %s\n", rec.Lines(), o.logPath)
}

func fatal(msg string) {
	fmt.Fprintln(os.Stderr, "house:", msg)
	os.Exit(2)
}

func errString(err error) string {
	if err == nil {
		return ""
	}
	return err.Error()
}

// snapshot kinds the poller fetches.
const (
	pMe = 1 << iota
	pState
	pSuppliers
	pLeaderboard
	pAllStores   // GET /stores/{id} for every store once (shelf sizes, for the decoy and the report)
	pOwnedStores // spectator/admin: every owned store (inventory, prices)
	pLinks       // /admin/supplier-links: spectator/admin, or a player when the game shows links (reads.go)
	pMap         // /game/map: once per phase and after a stream reconnect
)

type reply struct {
	path   string
	status int
	data   []byte
}

type scout struct {
	o     options
	rec   *scoutlog.Writer
	api   *api
	w     *world
	strat core.Strategy
	act   bool

	pollReq   chan int
	replies   chan reply
	storeJobs chan []int64
	rd        *reads // optional player reads and what was visible (reads.go)

	nameTried bool   // the display name was handled for this game (set, refused, or too late)
	shownAs   string // the display name the server took ("" = none)
}

func newScout(o options, rec *scoutlog.Writer) (*scout, error) {
	if o.strategy == "" {
		o.strategy = strategies[0]
	}
	s := &scout{o: o, rec: rec, api: newAPI(o.url, o.key, o.admin, o.maxRPS, rec), w: newWorld(),
		act: !o.spectator && !o.noAct, pollReq: make(chan int, 1), replies: make(chan reply, 256),
		storeJobs: make(chan []int64, 4), rd: newReads()}
	if s.act {
		if err := s.newStrategy(); err != nil {
			return nil, err
		}
	}
	host := o.url
	if u, err := url.Parse(o.url); err == nil {
		host = u.Host
	}
	mode := "play"
	switch {
	case o.admin != "":
		mode = "admin"
	case o.spectator:
		mode = "spectator"
	case o.noAct:
		mode = "observe"
	}
	meta, _ := json.Marshal(map[string]any{"mode": mode, "host": host, "strategy": o.strategy, "params": o.params, "seed": o.seed, "maxRps": o.maxRPS,
		"pollMs": o.pollMs, "ticks": o.ticks, "version": 1})
	rec.Write(scoutlog.Record{Kind: "meta", Event: "start", Data: meta})
	return s, nil
}

func (s *scout) newStrategy() error {
	st, err := buildStrategy(s.o.strategy, s.o.params, s.o.seed)
	if err != nil {
		return err
	}
	s.strat = st
	return nil
}

// maybeName sets the display name once, at the first snapshot: in LOBBY it tries the candidates; later it only
// logs that the lobby was missed (the engine refuses a name outside LOBBY).
func (s *scout) maybeName(ctx context.Context) {
	if s.nameTried || s.o.display == "" || s.privileged() {
		return
	}
	s.nameTried = true
	if s.w.phase != core.Lobby {
		s.rec.Write(scoutlog.Record{Kind: "meta", Event: "display-name", Note: "skipped: joined in " + string(s.w.phase) + ", names change only in LOBBY"})
		return
	}
	s.shownAs = s.setDisplayName(ctx)
}

// logMarks writes the strategy's marks (bids, overtakes, window edges) as meta "mark" records, each with the
// house that made it (several seats' logs are merged by the report).
func (s *scout) logMarks() {
	m, ok := s.strat.(marker)
	if !ok {
		return
	}
	for _, mk := range m.Marks() {
		mk["house"] = s.w.me
		data, err := json.Marshal(mk)
		if err == nil {
			s.rec.Write(scoutlog.Record{Kind: "meta", Event: "mark", Data: data})
		}
	}
}

func (s *scout) privileged() bool { return s.o.spectator || s.o.admin != "" }

// request asks the poller for a snapshot (coalesced with a pending one).
func (s *scout) request(kinds int) {
	if !s.privileged() && s.rd.links < 0 {
		kinds &^= pLinks // refused once, or hidden per /game/state: a player never asks again this game
	}
	for {
		select {
		case s.pollReq <- kinds:
			return
		default:
		}
		select {
		case old := <-s.pollReq:
			kinds |= old
		default:
		}
	}
}

// poller fetches snapshots, at most one per pollMs, and hands the bodies back to the main loop.
func (s *scout) poller(ctx context.Context) {
	var last time.Time
	for {
		var kinds int
		select {
		case <-ctx.Done():
			return
		case kinds = <-s.pollReq:
		}
		if d := time.Duration(s.o.pollMs)*time.Millisecond - time.Since(last); d > 0 && kinds&^(pMe|pAllStores) != 0 {
			if !sleep(ctx, d) {
				return
			}
			select { // merge whatever arrived meanwhile
			case more := <-s.pollReq:
				kinds |= more
			default:
			}
		}
		last = time.Now()
		get := func(path string) {
			st, data, err := s.api.call(ctx, http.MethodGet, path, nil, "")
			if err == nil {
				select {
				case s.replies <- reply{path, st, data}:
				case <-ctx.Done():
				}
			}
		}
		if kinds&pMe != 0 && s.o.admin == "" {
			get("/teams/me")
		}
		if kinds&pState != 0 {
			get("/game/state")
		}
		if kinds&pSuppliers != 0 {
			get("/suppliers")
		}
		if kinds&pLeaderboard != 0 && s.o.admin == "" { // not an admin read: 401 with the secret
			get("/leaderboard")
		}
		if kinds&pLinks != 0 {
			get("/admin/supplier-links")
		}
		if kinds&pMap != 0 {
			get("/game/map")
		}
		if kinds&(pAllStores|pOwnedStores) != 0 { // the main loop knows the stores: it picks the ids
			select {
			case s.replies <- reply{path: "?stores", status: kinds & (pAllStores | pOwnedStores)}:
			case <-ctx.Done():
				return
			}
		}
	}
}

func (s *scout) run(ctx context.Context) error {
	events := make(chan event, 4096)
	go s.api.stream(ctx, events, 8, 45*time.Second)
	go s.poller(ctx)
	storeJobs := s.storeJobs
	go s.storePoller(ctx, storeJobs)

	s.request(pMe | pState | pSuppliers | pLeaderboard | pAllStores)
	periodic := time.NewTicker(3 * time.Second)
	defer periodic.Stop()
	var timer *time.Timer
	var timerC <-chan time.Time
	var results []core.Result
	started, allStoresDone := false, false
	finishedAt := time.Time{}

	call := func(why core.Why) {
		if !s.act || s.strat == nil || s.w.me == "" || len(s.w.stores) == 0 {
			return
		}
		if !started {
			started, why = true, core.WhyStart
		}
		for i := 0; i < 6; i++ {
			o := s.w.obs(why, s.api.nowMs(), results)
			if s.o.ticks > 0 {
				o.Set.PlayingTicks = s.o.ticks
			}
			results = nil
			acts, wake := s.strat.Act(o)
			s.logMarks()
			if timer != nil {
				timer.Stop()
				timer, timerC = nil, nil
			}
			if wake > 0 {
				d := time.Duration(wake-s.api.nowMs()) * time.Millisecond
				if d < 0 {
					d = 0
				}
				timer = time.NewTimer(d)
				timerC = timer.C
			}
			if len(acts) == 0 {
				return
			}
			for _, a := range acts {
				results = append(results, s.do(ctx, a))
			}
			why = core.WhyResults
		}
	}

	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case ev := <-events:
			s.onEvent(ev, call)
		case r := <-s.replies:
			if r.path == "?stores" {
				var ids []int64
				for id, st := range s.w.stores {
					if id <= 0 {
						continue
					}
					if r.status&pAllStores != 0 && !allStoresDone {
						ids = append(ids, id)
					} else if r.status&pOwnedStores != 0 && st.Owner != "" && len(ids) < s.o.storePoll {
						ids = append(ids, id)
					}
				}
				if r.status&pAllStores != 0 && len(ids) > 0 {
					allStoresDone = true
				}
				if len(ids) > 0 {
					select {
					case storeJobs <- ids:
					default:
					}
				}
				continue
			}
			s.onReadReply(r)
			s.onReply(r)
			if r.path == "/game/state" && r.status/100 == 2 {
				s.onStateReads(r.data)
				s.maybeName(ctx)
			}
			if r.path == "/game/state" && !allStoresDone && len(s.w.stores) > 0 {
				s.request(pAllStores)
			}
		case <-periodic.C:
			switch s.w.phase {
			case core.Lobby:
				s.request(pState)
			case core.Auction:
				s.request(pState | pLeaderboard)
			case core.Playing:
				// ticks drive the snapshots; this only covers a silent stream
				s.request(pState | pLeaderboard)
			}
			if s.w.me == "" && s.o.admin == "" {
				s.request(pMe)
			}
		case <-timerC:
			timer, timerC = nil, nil
			call(core.WhyTimer)
		}
		if s.w.finished && s.w.sawPlay {
			if finishedAt.IsZero() {
				finishedAt = time.Now()
				s.rec.Write(scoutlog.Record{Kind: "meta", Event: "finished", Note: s.w.game})
				s.request(s.snapshotKinds())
			} else if time.Since(finishedAt) > 4*time.Second {
				if !s.o.keep {
					return nil
				}
				if s.w.phase != core.Finished {
					s.rec.Write(scoutlog.Record{Kind: "meta", Event: "new-game"})
					s.w.newGame()
					finishedAt, started, allStoresDone = time.Time{}, false, false
					s.resetReads()
					if s.act {
						_ = s.newStrategy()
					}
				}
			}
		}
	}
}

func (s *scout) storePoller(ctx context.Context, jobs <-chan []int64) {
	for {
		select {
		case <-ctx.Done():
			return
		case ids := <-jobs:
			for _, id := range ids {
				st, data, err := s.api.call(ctx, http.MethodGet, fmt.Sprintf("/stores/%d", id), nil, "")
				if err == nil {
					select {
					case s.replies <- reply{fmt.Sprintf("/stores/%d", id), st, data}:
					case <-ctx.Done():
						return
					}
				}
			}
		}
	}
}

func (s *scout) onEvent(ev event, call func(core.Why)) {
	w := s.w
	if ev.conn { // the stream (re)connected: whatever was missed, fetch the map and a snapshot again
		s.wantMap(true)
		s.request(pState)
		return
	}
	switch ev.name {
	case "tick":
		before := w.phase
		if w.onTick(ev.data) {
			if w.phase == core.Playing || w.phase == core.Finished {
				s.request(s.snapshotKinds())
			}
			if before != w.phase {
				s.rec.Write(scoutlog.Record{Kind: "meta", Event: "phase", Note: string(w.phase)})
				s.request(pState | pSuppliers)
			}
			if w.phase == core.Playing {
				call(core.WhyTick)
			}
		}
	case "auction":
		before := w.phase
		if r, closed := w.onAuction(ev.data); r != nil {
			if before != w.phase {
				s.rec.Write(scoutlog.Record{Kind: "meta", Event: "phase", Note: string(w.phase)})
				s.request(pState | pSuppliers | pLeaderboard)
			}
			if closed {
				s.request(pState | pLeaderboard)
			}
			call(core.WhyAuction)
		}
	case "zone-stats":
		w.onZoneStats(ev.data)
	case "market":
		w.onMarket(ev.data)
	case "contracts":
		w.onContracts(ev.data)
	}
}

func (s *scout) onReply(r reply) {
	if r.status < 200 || r.status >= 300 {
		return
	}
	w := s.w
	switch {
	case r.path == "/teams/me":
		w.onMe(r.data)
	case r.path == "/game/state":
		before := w.phase
		w.onState(r.data)
		if before != w.phase {
			s.rec.Write(scoutlog.Record{Kind: "meta", Event: "phase", Note: string(w.phase) + " (snapshot)"})
		}
	case r.path == "/suppliers":
		w.onSuppliers(r.data)
	case r.path == "/leaderboard":
		w.onLeaderboard(r.data)
	case strings.HasPrefix(r.path, "/stores/"):
		w.onStoreDetail(r.data)
	}
}

// do sends one of the decoy's actions and returns its result for the decoy.
func (s *scout) do(ctx context.Context, a core.Action) core.Result {
	var method, path string
	var body any
	switch a.Kind {
	case core.Bid:
		method, path = http.MethodPost, "/auction/bid"
		body = map[string]int64{"roundId": a.Round, "amount": a.Amount}
	case core.SetPrice:
		cat, tier := s.w.category, s.w.tier
		if cat == "" {
			cat, tier = "PRODUCE", "STANDARD" // the engine's only catalog product until /suppliers names one
		}
		method, path = http.MethodPut, fmt.Sprintf("/stores/%d/pricing", a.Store)
		body = map[string]any{"productCategory": cat, "qualityTier": tier, "price": a.Price}
	case core.Sign:
		method, path = http.MethodPost, "/contracts"
		body = map[string]any{"supplierId": a.Supplier, "storeId": a.Store, "quantityPerTick": a.Qty,
			"offeredPrice": a.Price, "durationTicks": a.Dur}
	case core.Cancel:
		method, path = http.MethodDelete, fmt.Sprintf("/contracts/%d", a.Contract)
	default:
		return core.Result{Action: a, Code: "UNKNOWN_ACTION"}
	}
	st, data, err := s.api.call(ctx, method, path, body, a.Tag)
	r := toResult(a, st, data, err)
	if r.OK && a.Kind == core.SetPrice {
		s.w.myPrice[a.Store] = a.Price
		if m, ok := s.w.mine[a.Store]; ok {
			m.Price = a.Price
		}
	}
	return r
}
