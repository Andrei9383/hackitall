package sim

import (
	"fmt"
	"math/rand"
	"sort"

	"hackitall/bot/internal/core"
)

// House is one participant of a simulated game.
type House struct {
	Name      string
	Strategy  core.Strategy
	LatencyMs int64 // one way: what it observes is this old, its actions arrive this much later (min 1)
	// ClockSkewMs: the house's estimate of the server clock (Obs.NowMs, its timers) minus the real one. The
	// live driver estimates the server clock from 1 s HTTP Date headers: tens of ms off, differently per house.
	ClockSkewMs int64
	// Tick0Fast (only with Options.Tick0Window): the house's live driver opens PLAYING with the opening book: it
	// calls its strategy for tick 0 as soon as the last round's CLOSED event arrives, after one REST round trip
	// (the contract duration probe). false: the classic driver (after the CLOSED event a GET /leaderboard, a GET
	// /game/state poll that sees PLAYING, the tick-0 REST refresh, then every SetPrice before any Sign: four round
	// trips before its signs leave, and no tick-0 call at all when its poll already finds tick 1).
	Tick0Fast bool
	// JitterMs: this house's message jitter (see Options.JitterMs); 0 = Options.JitterMs. Diverse rooms (#105)
	// give each house a network class: a slow house's messages also vary more.
	JitterMs int64
}

// Award presets an auction result (skips the auction): used to replay a recorded game.
type Award struct {
	Store string
	House string
	Price int64
}

// Options of a run.
type Options struct {
	Seed       int64
	MapVisible bool // true: every store's zones are known from the start (the server has map data)
	HideTicks  bool // true: strategies are not told the game length (Settings.PlayingTicks stays 0)
	Trace      bool // record every tick's balances, scores, ratings and stock
	// JitterMs: every message (an observation, an action reaching the server, its result) takes a random
	// 0..JitterMs on top of the house's latency, in order. On the real server the response times of 20
	// houses hitting it at once vary by tens of ms, so which house is first to a round changes every time.
	JitterMs int64
	Awards   []Award // if set, no auction: these houses own these stores at these prices
	// BidLog: every round's result lists every bid attempt that reached it (RoundResult.Log): who, how much,
	// how many ms before the deadline, and the refusal code. Off by default (it makes --out lines bigger).
	BidLog bool
	// Tick0Window (card #104): the race for tick 0. The engine starts its tick scheduler together with the auction
	// poller, so the first PLAYING tick comes 50..TickIntervalMs after the last round closes (uniform here), and
	// a house's tick-0 call needs REST round trips first (House.Tick0Fast). Contracts signed before the first tick
	// all compete by offered price for drill capacity at tick 1; later ones queue behind contracts already ACTIVE
	// (Telemetry.Tick0Signs counts the first kind). Off: every house always makes tick 0 (it observes PLAYING
	// detectDelayMs after it starts and the first tick comes a full TickIntervalMs later), as before the card.
	Tick0Window bool
}

// HouseResult is the outcome for one house.
type HouseResult struct {
	Name        string             `json:"name"`
	Strategy    string             `json:"strategy"`
	Score       int64              `json:"score"`
	Rank        int                `json:"rank"` // houses without a store (DNQ) rank below every house with one
	Class       string             `json:"class,omitempty"`
	Balance     int64              `json:"balance"`
	Revenue     int64              `json:"revenue"`
	StockValue  int64              `json:"stockValue"`
	RefundValue int64              `json:"refundValue"`
	Stores      int                `json:"stores"`
	Customers   int                `json:"customers"` // population of its zones / stores of the zone, at the start
	Tel         Telemetry          `json:"telemetry"`
	Report      map[string]float64 `json:"report,omitempty"`
	StoreList   []StoreResult      `json:"storeResults,omitempty"`
}

// StoreResult is one owned store's whole game: what it cost, earned and left behind (the leak report's input).
// Profit = Revenue - Paid - Supply + EndRefund + StockValue: its share of the house's score minus the starting balance.
type StoreResult struct {
	Name          string  `json:"name"`
	Zones         int     `json:"zones"`
	Shelf         int     `json:"shelf"`
	Customers     int     `json:"customers"` // population of its zones / stores of the zone
	Paid          int64   `json:"paid"`      // auction price
	Supply        int64   `json:"supply"`    // contracts signed for it, net of refunds received
	Revenue       int64   `json:"revenue"`
	EndRefund     int64   `json:"endRefund"`  // refund value of its live contracts at the end (counted in the score)
	StockValue    int64   `json:"stockValue"` // leftover units at the cheapest listed price (counted in the score)
	EndStock      int     `json:"endStock"`
	Profit        int64   `json:"profit"`
	Sold          int64   `json:"sold"`
	Willing       int64   `json:"willing"`       // units wanted at its prices
	Pool          int64   `json:"pool"`          // units wanted at price 0 (its customers' whole demand)
	Delivered     int64   `json:"delivered"`     // units that reached its shelf
	Overflow      int64   `json:"overflow"`      // units paid for and destroyed (shelf full)
	DeliveryValue int64   `json:"deliveryValue"` // contract price of its deliveries (overflow included): Supply - EndRefund - this = paid for nothing
	StockoutTicks int64   `json:"stockoutTicks"`
	ZeroTicks     int64   `json:"zeroDemandTicks"`
	SoldTicks     int64   `json:"soldTicks"`
	Rating        float64 `json:"rating"`       // final
	LeaderRating  float64 `json:"leaderRating"` // best final rating of another house's store sharing one of its zones (0: none)
}

// RoundResult is one auction round.
type RoundResult struct {
	Store  string `json:"store"`
	Zones  int    `json:"zones"`
	Winner string `json:"winner,omitempty"`
	Price  int64  `json:"price"`
	Bids   int    `json:"bids"`
	// For the overpay analysis (card #81): the highest bid by a house other than the winner (0: none), how many
	// distinct houses bid, and, at the close, how many other houses still had a free slot and at least the
	// minimum bid in cash (Able) and the most cash any of them had (AbleCash): what the winner could know.
	Second   int64    `json:"second,omitempty"`
	Bidders  int      `json:"bidders,omitempty"`
	Able     int      `json:"able"`
	AbleCash int64    `json:"ableCash,omitempty"`
	Log      []BidLog `json:"log,omitempty"` // Options.BidLog (card #79)
}

// BidLog is one bid attempt on a round, in arrival order (Options.BidLog).
type BidLog struct {
	House  string `json:"h"`
	Amount int64  `json:"a"`
	LeftMs int64  `json:"left"`           // ms before the round's deadline when the server handled it
	Code   string `json:"code,omitempty"` // empty: accepted
}

// TickTrace is the state after one tick (houses and stores in input / map order).
type TickTrace struct {
	Tick    int64     `json:"tick"`
	Balance []int64   `json:"balance"`
	Score   []int64   `json:"score"`
	Rating  []float64 `json:"rating"`
	Stock   []int     `json:"stock"`
	// Per store (card #77): owner (house index, -1 none), price in force, units sold, willing demand and the
	// price term of its rating change at this tick's shopping (price -1 = never set); per zone: the units-weighted average price
	// (0 = fewer than two sellers, no price term).
	Owner      []int     `json:"owner,omitempty"`
	Price      []int64   `json:"price,omitempty"`
	Sold       []int     `json:"sold,omitempty"`
	Willing    []int     `json:"willing,omitempty"`
	PriceDelta []float64 `json:"priceDelta,omitempty"`
	ZoneAvg    []float64 `json:"zoneAvg,omitempty"`
}

// Result of a game.
type Result struct {
	Houses []HouseResult `json:"houses"`
	Rounds []RoundResult `json:"rounds,omitempty"`
	Ticks  int64         `json:"ticks"`
	Trace  []TickTrace   `json:"trace,omitempty"`
	// Prices of the game: the average listed supplier price, the cheapest one (the value of stock in the score)
	// and the reservation price k × wholesale above which nobody buys.
	Wholesale   float64 `json:"wholesale"`
	MinPrice    int64   `json:"minPrice"`
	Reservation float64 `json:"reservation"`
}

// pub is what every house may see, as of one broadcast (an auction poll or a tick).
type pub struct {
	phase  core.Phase
	tick   int64
	stores []core.Store
	zones  []core.Zone
	sups   []core.Supplier
	teams  []core.Team
	open   []core.Round
	closed []core.Round
}

const (
	evPoll = iota
	evTick
	evObserve
	evTimer
	evArrive
	evResult
	evBroadcast
)

type event struct {
	at, seq int64
	kind    int
	h       int
	why     core.Why
	pub     *pub
	gen     int
	acts    []core.Action
	ress    []core.Result
}

type runner struct {
	g    *game
	au   *auction
	opt  Options
	now  int64
	seq  int64
	heap []event

	revealed   []bool    // store's zones are public
	storeZones [][]int64 // per store: its zone ids
	zoneFull   []core.Zone
	sawPar     bool
	trace      []TickTrace
	srv        *rand.Rand // server timing noise, apart from the auction order
}

const (
	maxCallsPerWindow = 64 // Act calls a house gets between two server broadcasts
	detectDelayMs     = 50 // noticing PLAYING at tick 0 takes a state poll
	bidMarginMs       = 25 // the live driver's margin over the bid cooldown (live/driver.go worker)
	// The real server's auction poll does work before its effects are seen (measured with arena/botlog.py
	// --rounds: auction events reach the bots within about ±10 ms of the round start + k x 250 ms):
	// opening a round takes openDelay after the scheduled poll, a broadcast leaves snapDelay after the poll
	// or after the opening. Without them a bid timed for a poll boundary (T-500 ms) always misses that
	// poll's broadcast here, while on the server it is a coin toss.
	openDelayMinMs, openDelayMaxMs = 4, 16
	snapDelayMinMs, snapDelayMaxMs = 1, 7
	restMinMs, restMaxMs           = 10, 60 // server time of a REST read while 20 houses hit it at once
	tick0MinMs                     = 50     // Options.Tick0Window: the first tick comes at least this long after PLAYING starts
	tick0Seed                      = 0x7101c0
)

// Run plays one game and returns the result. The same inputs give the same result.
func Run(m core.MapDef, cfg core.GameConfig, houses []House, opt Options) (*Result, error) {
	if len(houses) == 0 || len(m.Stores) == 0 || len(m.Zones) == 0 || len(m.Suppliers) == 0 {
		return nil, fmt.Errorf("sim: need houses, stores, zones and suppliers")
	}
	if cfg.PlayingTicks <= 0 || cfg.TickIntervalMs <= 0 || cfg.AuctionPollIntervalMs <= 0 {
		return nil, fmt.Errorf("sim: playingTicks, tickIntervalMs and auctionPollIntervalMs must be positive")
	}
	hs := make([]*house, len(houses))
	for i, h := range houses {
		lat := h.LatencyMs
		if lat < 1 {
			lat = 1
		}
		hs[i] = &house{idx: i, name: h.Name, strat: h.Strategy, lat: lat, skew: h.ClockSkewMs, jit: h.JitterMs, bidSent: -1e9, fast0: h.Tick0Fast}
	}
	g := newGame(m, cfg, hs)
	rn := &runner{g: g, opt: opt}
	rn.prepare()
	rng := rand.New(rand.NewSource(opt.Seed))
	rn.srv = rand.New(rand.NewSource(opt.Seed ^ 0x5e5e5e))
	between := func(lo, hi int64) int64 { return lo + rn.srv.Int63n(hi-lo+1) }

	// LOBBY: every strategy sees the world once.
	lobby := rn.snapshot()
	for _, h := range hs {
		h.view = lobby
		rn.callAct(h, core.WhyStart, true)
	}

	rn.now = 1000
	if len(opt.Awards) > 0 {
		if err := rn.award(opt.Awards); err != nil {
			return nil, err
		}
		rn.startPlaying()
	} else {
		g.phase = core.Auction
		rn.au = newAuction(g, rng)
		rn.au.openDelay = func() int64 { return between(openDelayMinMs, openDelayMaxMs) }
		rn.au.logBids = opt.BidLog
		rn.au.poll(g, rn.now) // opens the first round or batch
		rn.push(event{at: rn.now + rn.au.opened + between(snapDelayMinMs, snapDelayMaxMs), kind: evBroadcast, gen: 1})
		rn.push(event{at: rn.now + cfg.AuctionPollIntervalMs, kind: evPoll})
	}

	for len(rn.heap) > 0 && g.phase != core.Finished {
		e := rn.pop()
		rn.now = e.at
		switch e.kind {
		case evPoll:
			if rn.au.poll(g, rn.now) {
				rn.startPlaying()
				continue
			}
			if rn.au.dirty {
				ev := event{at: rn.now + max(rn.au.opened, 0) + between(snapDelayMinMs, snapDelayMaxMs), kind: evBroadcast}
				if rn.au.opened >= 0 {
					ev.gen = 1 // a round opened
				}
				rn.push(ev)
			}
			rn.push(event{at: rn.now + cfg.AuctionPollIntervalMs, kind: evPoll})
		case evBroadcast:
			if g.phase == core.Auction && rn.au.dirty {
				rn.broadcastAuction(e.gen == 1)
			}
		case evTick:
			g.step()
			if opt.Trace {
				rn.record()
			}
			if g.tick >= int64(cfg.PlayingTicks) {
				g.phase = core.Finished
				break
			}
			rn.broadcast(core.WhyTick, 0)
			rn.push(event{at: rn.now + cfg.TickIntervalMs, kind: evTick})
		case evObserve:
			h := hs[e.h]
			if rn.opt.Tick0Window && h.view.phase == core.Playing && e.pub.tick < h.view.tick {
				// Never replace a newer view with an older one. Cannot happen while a house's observations stay
				// in order (deliver): a tick-0 observation that lands after the first tick still comes before
				// the tick-1 broadcast, which waits behind it (see startPlaying). Defensive only.
				continue
			}
			h.view = e.pub
			h.calls = 0
			rn.callAct(h, e.why, false)
		case evTimer:
			if h := hs[e.h]; e.gen == h.timerGen {
				rn.callAct(h, core.WhyTimer, false)
			}
		case evArrive:
			h := hs[e.h]
			ress := make([]core.Result, len(e.acts))
			for i, a := range e.acts {
				ress[i] = g.apply(h, a, rn.now, rn.au)
			}
			rn.push(event{at: rn.deliver(h, &h.resAt, rn.now+h.lat), kind: evResult, h: e.h, ress: ress})
		case evResult:
			h := hs[e.h]
			h.results = append(h.results, e.ress...)
			rn.callAct(h, core.WhyResults, false)
		}
	}

	// FINISHED: one last look for every strategy (its actions are ignored), then the standings.
	final := rn.snapshot()
	for _, h := range hs {
		h.view = final
		rn.callAct(h, core.WhyTick, true)
	}
	return rn.result(m), nil
}

func (rn *runner) prepare() {
	g := rn.g
	rn.revealed = make([]bool, len(g.stores))
	rn.storeZones = make([][]int64, len(g.stores))
	for si := range g.stores {
		for _, zi := range g.stores[si].zones {
			rn.storeZones[si] = append(rn.storeZones[si], g.zones[zi].id)
		}
		rn.revealed[si] = rn.opt.MapVisible
	}
	for zi := range g.zones {
		z := &g.zones[zi]
		ids := make([]int64, len(z.stores))
		for i, si := range z.stores {
			ids[i] = g.stores[si].id
		}
		rn.zoneFull = append(rn.zoneFull, core.Zone{ID: z.id, Name: z.name, Population: z.pop, Stores: ids})
	}
}

func (rn *runner) award(aw []Award) error {
	g := rn.g
	for _, a := range aw {
		si, hi := -1, -1
		for i := range g.stores {
			if g.stores[i].name == a.Store {
				si = i
			}
		}
		for i, h := range g.houses {
			if h.name == a.House {
				hi = i
			}
		}
		if si < 0 || hi < 0 {
			return fmt.Errorf("sim: award %q to %q: unknown store or house", a.Store, a.House)
		}
		h := g.houses[hi]
		g.stores[si].owner = hi
		g.stores[si].acc.paid = a.Price
		h.owned = append(h.owned, si)
		h.balance -= a.Price
		h.tel.AuctionSpend += a.Price
	}
	return nil
}

func (rn *runner) startPlaying() {
	g := rn.g
	g.phase = core.Playing
	g.tick = 0
	for i := range rn.revealed {
		rn.revealed[i] = true
	}
	// The live driver probes the contract duration cap for every house when PLAYING starts (a refused
	// sign costs nothing) and, without a game-length hint, sets PlayingTicks = cap / 0.1. Do the same, or a
	// strategy that relies on the driver never learns the game length here and the league misjudges it.
	for _, h := range rn.g.houses {
		h.durKnown = true
	}
	if rn.opt.Tick0Window {
		rn.startPlayingWindow()
		return
	}
	rn.broadcast(core.WhyTick, detectDelayMs)
	rn.push(event{at: rn.now + g.cfg.TickIntervalMs, kind: evTick})
}

// startPlayingWindow is startPlaying's tick-0 race (Options.Tick0Window): the first tick after tick0Plan's delay,
// and each house's tick-0 observation (one snapshot, taken now) when tick0Plan says it makes a tick-0 call. That
// observation shares the house's ordered observation stream with the tick broadcasts, like the live driver's
// single event loop, which is busy with the tick-0 REST reads when the tick-1 event arrives: a tick-0 call that
// lands after the first tick still happens, with a world that says tick 0 (its signs then apply at tick 1 on the
// server, as on the engine), and the tick-1 view follows right after it. A house without a tick-0 call keeps its
// auction view until the tick-1 broadcast, which it acts on as usual.
func (rn *runner) startPlayingWindow() {
	g := rn.g
	lat := make([]int64, len(g.houses))
	fast := make([]bool, len(g.houses))
	for i, h := range g.houses {
		lat[i], fast[i] = h.lat, h.fast0
	}
	w, obs := tick0Plan(rn.opt.Seed, g.cfg.TickIntervalMs, lat, fast)
	snap := rn.snapshot()
	for i, h := range g.houses {
		if obs[i] >= 0 {
			rn.push(event{at: rn.deliver(h, &h.obsAt, rn.now+obs[i]), kind: evObserve, h: h.idx, why: core.WhyTick, pub: snap})
		}
	}
	if rn.au != nil {
		rn.au.dirty = false
	}
	rn.push(event{at: rn.now + w, kind: evTick})
}

// tick0Plan draws one game's race for tick 0 (Options.Tick0Window), in ms after PLAYING starts (= the auction
// poll that closed the last round): w, when the first tick comes, uniform in [tick0MinMs, tickMs] (the engine's
// tick scheduler runs since the auction started, not since PLAYING), and when each house's tick-0 observation
// reaches it, -1 for none. A REST round trip takes 2 x latency + restMinMs..restMaxMs of server time.
//   - fast (the opening book): the CLOSED event of the last round (latency), one round trip (the duration probe).
//   - classic: the CLOSED event, a GET /leaderboard and a GET /game/state poll; when the server reads that poll at
//     or after the first tick (its answer arrives one latency later), the house sees PLAYING at tick >= 1 and makes
//     no tick-0 call. Else two more round trips (the tick-0 refresh, and the SetPrice actions the worker sends
//     before any Sign, folded in so its signs leave when they do on the live driver).
//
// Every draw comes from its own source (seed ^ tick0Seed), so the game's other random streams do not move, and
// four round trips are drawn per house whatever its driver, so one house switching driver leaves w and every
// other house's times unchanged (paired A/B arms).
func tick0Plan(seed, tickMs int64, lat []int64, fast []bool) (w int64, obs []int64) {
	src := rand.New(rand.NewSource(seed ^ tick0Seed))
	w = tickMs
	if tickMs > tick0MinMs {
		w = tick0MinMs + src.Int63n(tickMs-tick0MinMs+1)
	}
	obs = make([]int64, len(lat))
	for i, l := range lat {
		var trip [4]int64
		for k := range trip {
			trip[k] = 2*l + restMinMs + src.Int63n(restMaxMs-restMinMs+1)
		}
		switch poll := l + trip[0] + trip[1]; {
		case fast[i]:
			obs[i] = l + trip[0]
		case poll-l >= w: // the server read the poll at the first tick or later
			obs[i] = -1
		default:
			obs[i] = poll + trip[2] + trip[3]
		}
	}
	return w, obs
}

func (rn *runner) broadcast(why core.Why, extraDelay int64) {
	snap := rn.snapshot()
	for _, h := range rn.g.houses {
		rn.push(event{at: rn.deliver(h, &h.obsAt, rn.now+h.lat+extraDelay), kind: evObserve, h: h.idx, why: why, pub: snap})
	}
	if rn.au != nil {
		rn.au.dirty = false
	}
}

// broadcastAuction: the auction state as the houses get it. When a round opens, the live driver sees it
// only after one or two REST round trips: the closed event before it makes it fetch the leaderboard (and,
// with no round open, poll the game state); at the auction's start it fetches its balance and the
// leaderboard. Measured with arena/botlog.py --rounds: a round's first event is handled ~80 ms after it opened.
func (rn *runner) broadcastAuction(opened bool) {
	snap := rn.snapshot()
	for _, h := range rn.g.houses {
		at := rn.now + h.lat
		if opened {
			trips := 1 + rn.srv.Intn(2)
			for k := 0; k < trips; k++ {
				at += 2*h.lat + restMinMs + rn.srv.Int63n(restMaxMs-restMinMs+1)
			}
		}
		rn.push(event{at: rn.deliver(h, &h.obsAt, at), kind: evObserve, h: h.idx, why: core.WhyAuction, pub: snap})
	}
	rn.au.dirty = false
}

func (rn *runner) snapshot() *pub {
	g := rn.g
	p := &pub{phase: g.phase, tick: g.tick}
	allKnown := true
	if rn.au != nil && g.phase == core.Auction {
		for _, r := range rn.au.rounds {
			if r.status != rPending {
				rn.revealed[r.store] = true
			}
		}
	}
	p.stores = make([]core.Store, len(g.stores))
	for i := range g.stores {
		s := &g.stores[i]
		cs := core.Store{ID: s.id, Name: s.name, Shelf: s.shelf, Rating: s.rating, PublicPrice: -1}
		if s.owner >= 0 {
			cs.Owner = g.houses[s.owner].name
		}
		if rn.revealed[i] {
			cs.Zones, cs.ZonesKnown = rn.storeZones[i], true
		} else {
			allKnown = false
		}
		if g.cfg.PublicStoreVisibility && s.price >= 0 {
			cs.PublicPrice = s.price
		}
		p.stores[i] = cs
	}
	if allKnown {
		p.zones = rn.zoneFull
	} else {
		p.zones = make([]core.Zone, len(g.zones))
		for zi := range g.zones {
			z := rn.zoneFull[zi]
			var ids []int64
			for _, si := range g.zones[zi].stores {
				if rn.revealed[si] {
					ids = append(ids, g.stores[si].id)
				}
			}
			z.Stores = ids
			p.zones[zi] = z
		}
	}
	p.sups = make([]core.Supplier, len(g.sups))
	for i := range g.sups {
		sp := &g.sups[i]
		p.sups[i] = core.Supplier{ID: sp.id, Name: sp.name, Price: sp.price, Capacity: sp.cap, Used: sp.used, Queued: -1}
	}
	if g.cfg.ExposeQueuedDemand {
		for i := range p.sups {
			p.sups[i].Queued = 0
		}
		for _, c := range g.contracts {
			if c.status == cQueued {
				p.sups[c.sup].Queued += c.qty
			}
		}
	}
	p.teams = make([]core.Team, len(g.houses))
	for i, h := range g.houses {
		t := core.Team{Name: h.name, Balance: h.balance, Revenue: h.revenue, Stores: len(h.owned), Score: h.balance}
		if g.phase == core.Playing || g.phase == core.Finished {
			t.Score = g.score(h).score
			if len(h.owned) == 0 {
				t.Class = "DNQ"
			}
		}
		p.teams[i] = t
	}
	if rn.au != nil {
		for _, r := range rn.au.rounds {
			if r.status == rOpen {
				p.open = append(p.open, rn.au.public(g, r))
			}
		}
		if len(p.open) > 1 {
			rn.sawPar = true
		}
		p.closed = rn.au.closed[:len(rn.au.closed):len(rn.au.closed)]
	}
	return p
}

// callAct builds the house's observation and lets its strategy act. observeOnly: actions and timers are ignored.
func (rn *runner) callAct(h *house, why core.Why, observeOnly bool) {
	g := rn.g
	if !observeOnly {
		if g.phase == core.Finished {
			return
		}
		if h.calls++; h.calls > maxCallsPerWindow {
			return
		}
	}
	v := h.view
	o := &h.obs
	o.Why, o.Phase, o.Tick, o.NowMs = why, v.phase, v.tick, rn.now+h.skew
	o.Me, o.Balance = h.name, h.balance
	cfg := &g.cfg
	o.Set = core.Settings{StartingBalance: cfg.StartingBalance, RoundSeconds: cfg.AuctionRoundDurationSeconds,
		BidCooldownMs: cfg.AuctionBidCooldownMs, PollIntervalMs: cfg.AuctionPollIntervalMs, MaxStores: cfg.AuctionMaxStoresPerTeam,
		MinBid: cfg.AuctionMinBid, MaxBid: cfg.AuctionMaxBid, Parallel: rn.sawPar}
	if !rn.opt.HideTicks {
		o.Set.PlayingTicks = cfg.PlayingTicks
	}
	if h.durKnown {
		o.Set.MaxContractDur = cfg.MaxContractDuration()
		if o.Set.PlayingTicks == 0 {
			o.Set.PlayingTicks = int(float64(o.Set.MaxContractDur) / core.DefMaxDurFraction)
		}
	}
	if v.phase == core.Playing || v.phase == core.Finished {
		o.Set.TickMs = cfg.TickIntervalMs
	}
	// Public data: copied so a strategy that sorts or edits its Obs cannot disturb the others.
	o.Zones = append(o.Zones[:0], v.zones...)
	o.Stores = append(o.Stores[:0], v.stores...)
	o.Suppliers = append(o.Suppliers[:0], v.sups...)
	o.Teams = append(o.Teams[:0], v.teams...)
	o.Open = append(o.Open[:0], v.open...)
	o.Closed = v.closed
	// Private data: current.
	o.Mine = o.Mine[:0]
	for _, si := range h.owned {
		s := &g.stores[si]
		o.Mine = append(o.Mine, core.MyStore{ID: s.id, Stock: s.stock, Shelf: s.shelf, Rating: s.rating, Price: s.price})
	}
	o.Contracts = o.Contracts[:0]
	for _, c := range g.contracts {
		if c.house != h.idx || c.status == cDone {
			continue
		}
		st := core.Queued
		if c.status == cActive {
			st = core.Active
		}
		o.Contracts = append(o.Contracts, core.Contract{ID: c.id, SupplierID: g.sups[c.sup].id, StoreID: g.stores[c.store].id,
			Qty: c.qty, Price: c.price, Duration: c.dur, StartTick: c.start, EndTick: c.end, Status: st, Tag: c.tag})
	}
	o.Results = h.results
	h.results = nil

	acts, wake := safeAct(h, o)
	if observeOnly {
		return
	}
	h.timerGen++
	if wake > 0 {
		wake -= h.skew // its clock -> the server's
		if wake <= rn.now {
			wake = rn.now + 1
		}
		rn.push(event{at: wake, kind: evTimer, h: h.idx, gen: h.timerGen})
	}
	// The live driver sends a bid no sooner than the cooldown + 25 ms after its previous one (it waits rather
	// than be refused), and actions in order: what follows a held bid waits with it.
	at, batch := rn.now, []core.Action(nil)
	for _, a := range acts {
		if a.Kind == core.Bid {
			if next := h.bidSent + g.cfg.AuctionBidCooldownMs + bidMarginMs; next > at {
				if len(batch) > 0 {
					rn.push(event{at: rn.deliver(h, &h.actAt, at+h.lat), kind: evArrive, h: h.idx, acts: batch})
					batch = nil
				}
				at = next
			}
			h.bidSent = at
		}
		batch = append(batch, a)
	}
	if len(batch) > 0 {
		rn.push(event{at: rn.deliver(h, &h.actAt, at+h.lat), kind: evArrive, h: h.idx, acts: batch})
	}
}

// deliver: when a message of house h sent to arrive at `at` arrives, with jitter and after the previous one of
// its stream.
func (rn *runner) deliver(h *house, last *int64, at int64) int64 {
	jit := rn.opt.JitterMs
	if h.jit > 0 {
		jit = h.jit
	}
	if jit > 0 {
		at += rn.srv.Int63n(jit + 1)
	}
	if at < *last {
		at = *last
	}
	*last = at
	return at
}

// safeAct: a strategy that panics loses its move, not the game.
func safeAct(h *house, o *core.Obs) (acts []core.Action, wake int64) {
	defer func() {
		if r := recover(); r != nil {
			h.tel.Panics++
			acts, wake = nil, 0
		}
	}()
	return h.strat.Act(o)
}

func (rn *runner) record() {
	g := rn.g
	t := TickTrace{Tick: g.tick}
	for _, h := range g.houses {
		t.Balance = append(t.Balance, h.balance)
		t.Score = append(t.Score, g.score(h).score)
	}
	for i := range g.stores {
		s := &g.stores[i]
		t.Rating = append(t.Rating, s.rating)
		t.Stock = append(t.Stock, s.stock)
		t.Owner = append(t.Owner, s.owner)
		t.Price = append(t.Price, s.price)
		t.Sold = append(t.Sold, s.sold)
		t.Willing = append(t.Willing, s.demanded)
		t.PriceDelta = append(t.PriceDelta, s.priceDelta)
	}
	for i := range g.zones {
		t.ZoneAvg = append(t.ZoneAvg, g.zones[i].avg)
	}
	rn.trace = append(rn.trace, t)
}

func (rn *runner) result(m core.MapDef) *Result {
	g := rn.g
	res := &Result{Ticks: g.tick, Trace: rn.trace, Wholesale: g.wholesale, MinPrice: g.minPrice,
		Reservation: g.cfg.DemandElasticityK * g.wholesale}
	for _, h := range g.houses {
		p := g.score(h)
		hr := HouseResult{Name: h.name, Strategy: h.strat.Name(), Score: p.score, Balance: h.balance, Revenue: h.revenue,
			StockValue: p.stock, RefundValue: p.refunds, Stores: len(h.owned), Tel: h.tel}
		if len(h.owned) == 0 {
			hr.Class = "DNQ"
		}
		var rating float64
		for _, si := range h.owned {
			s := &g.stores[si]
			hr.StoreList = append(hr.StoreList, g.storeResult(si))
			rating += s.rating
			for _, zi := range s.zones {
				hr.Customers += g.zones[zi].pop / len(g.zones[zi].stores)
			}
		}
		if len(h.owned) > 0 {
			hr.Tel.FinalRating = rating / float64(len(h.owned))
		}
		if rep, ok := h.strat.(core.Reporter); ok {
			hr.Report = safeReport(rep)
		}
		res.Houses = append(res.Houses, hr)
	}
	order := make([]int, len(res.Houses))
	for i := range order {
		order[i] = i
	}
	sort.SliceStable(order, func(a, b int) bool {
		x, y := res.Houses[order[a]], res.Houses[order[b]]
		if (x.Class == "") != (y.Class == "") {
			return x.Class == ""
		}
		return x.Score > y.Score
	})
	for rank, i := range order {
		res.Houses[i].Rank = rank + 1
	}
	if rn.au != nil {
		for _, r := range rn.au.rounds {
			rr := RoundResult{Store: g.stores[r.store].name, Zones: len(g.stores[r.store].zones), Price: r.paid, Bids: len(r.bids)}
			if r.winner >= 0 {
				rr.Winner = g.houses[r.winner].name
			}
			for _, a := range r.log {
				rr.Log = append(rr.Log, BidLog{House: g.houses[a.house].name, Amount: a.amount, LeftMs: r.end - a.at, Code: a.code})
			}
			seen := map[int]bool{}
			for _, b := range r.bids {
				seen[b.house] = true
				if b.house != r.winner && b.amount > rr.Second {
					rr.Second = b.amount
				}
			}
			rr.Bidders, rr.Able, rr.AbleCash = len(seen), r.able, r.ableCash
			res.Rounds = append(res.Rounds, rr)
		}
	}
	return res
}

func safeReport(r core.Reporter) (out map[string]float64) {
	defer func() {
		if recover() != nil {
			out = nil
		}
	}()
	return r.Report()
}

// A small binary heap of events ordered by (time, insertion).
func (rn *runner) push(e event) {
	rn.seq++
	e.seq = rn.seq
	h := append(rn.heap, e)
	i := len(h) - 1
	for i > 0 {
		p := (i - 1) / 2
		if !less(&h[i], &h[p]) {
			break
		}
		h[i], h[p] = h[p], h[i]
		i = p
	}
	rn.heap = h
}

func (rn *runner) pop() event {
	h := rn.heap
	top := h[0]
	n := len(h) - 1
	h[0] = h[n]
	h[n] = event{}
	h = h[:n]
	for i := 0; ; {
		l, r, m := 2*i+1, 2*i+2, i
		if l < n && less(&h[l], &h[m]) {
			m = l
		}
		if r < n && less(&h[r], &h[m]) {
			m = r
		}
		if m == i {
			break
		}
		h[i], h[m] = h[m], h[i]
		i = m
	}
	rn.heap = h
	return top
}

func less(a, b *event) bool {
	if a.at != b.at {
		return a.at < b.at
	}
	return a.seq < b.seq
}

// storeResult is the whole-game accounting of one owned store.
func (g *game) storeResult(si int) StoreResult {
	s := &g.stores[si]
	a := s.acc
	sr := StoreResult{Name: s.name, Zones: len(s.zones), Shelf: s.shelf, Paid: a.paid, Supply: a.supply,
		Revenue: a.revenue, EndStock: s.stock, StockValue: int64(s.stock) * g.minPrice, Sold: a.sold,
		Willing: a.willing, Pool: a.pool, Delivered: a.delivered, Overflow: a.overflow, DeliveryValue: a.deliveryValue,
		StockoutTicks: a.stockoutTicks, ZeroTicks: a.zeroTicks, SoldTicks: a.soldTicks, Rating: s.rating}
	for _, c := range g.contracts {
		if c.store == si && c.status != cDone {
			sr.EndRefund += g.refund(c)
		}
	}
	sr.Profit = sr.Revenue - sr.Paid - sr.Supply + sr.EndRefund + sr.StockValue
	for _, zi := range s.zones {
		sr.Customers += g.zones[zi].pop / len(g.zones[zi].stores)
		for _, oi := range g.zones[zi].stores {
			o := &g.stores[oi]
			if o.owner >= 0 && o.owner != s.owner && o.rating > sr.LeaderRating {
				sr.LeaderRating = o.rating
			}
		}
	}
	return sr
}
