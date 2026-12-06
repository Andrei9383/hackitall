// Package gta67 is a port of team GTA67's public Spice Rush bot ("spicebot", style C, params/best.json) to the core
// contract, as an opponent for the league: github.com/FilipClaudiuAndrei/GTA67, branch spicebot-local, a34e81f
// (2026-12-05 07:37Z). File and line references in comments are to their spicebot/ tree at that commit. Read with
// cat/grep only: their code was never built or run here.
//
// What maps one to one: the bid ceiling (maxBidFloat), the step / last-shot bid rule, the snipe window, the
// opponent profiler and its shark rule, the economics (W, R, cEff, p*), the price rule (undercut, rating-driven
// multiplier, rationing, endgame, 1,000,000 when empty), the demand estimator, cancel-and-roll, the supply sizing
// and chunking, the queue overbid, endgame contract lengths.
//
// Approximations (what core.Obs does not give, or what their goroutines do that a deterministic strategy cannot):
//   - Their auction loop wakes on a 100 ms wall-clock ticker (spice.go:166) and reads the last SSE snapshot: here
//     a timer on a 100 ms grid with a phase drawn from the seed, acting on the last broadcast in Obs. Bids are
//     never placed on the broadcast itself, only on ticker polls. A bid in flight blocks the loop (their PlaceBid
//     is synchronous): no new bid until its Result arrives.
//   - Their clock is the laptop's (no offset correction, spice.go:240): Obs.NowMs, which carries the simulated
//     clock skew.
//   - Zones of a store are learned from auction events (snap.StoreZones): here, the zones of stores whose round has
//     been seen (open or closed). Exact store counts per zone (zones[].storeIds, spice.go:374-381) are used when
//     every store's zones are known (--map-visible, as on Sunday's server); otherwise their estimate.
//   - Their balance is refreshed every 2 s during the auction (GET /teams/me): here Obs.Balance (current).
//   - Their OnTick runs on the SSE tick event, which the engine sends before zone-stats and market
//     (SimulationEngine.broadcastEvents): their snapshot may lag one tick on stock and ratings. Here every tick
//     call sees that tick's data. No trade at the tick-0 call (they have no tick-0 event), see ActAtTick0.
//   - Rival prices (publicStoreVisibility): Store.PublicPrice when the game shows it.
//   - Cross-game memory (--memory): it only matters through the shark count for teams not yet seen bidding in this
//     game, and only for teams labelled "shark"; one simulated game has no earlier game: fresh each game.
//   - Synchronous REST: a refused contract does not stop the chunk loop (their loop breaks on the first error).
//
// Version 2 (card #88): the same package also registers
//   - gta67-v2-auc: their spicebot-local at 2638b41 with params/auction-v2.json (commit 30e8eac "auction v2": a
//     20 ms ticker, an RTT-aware final shot at max(250 ms, 2 x RTT) before close, no bid whose cooldown would block
//     it, a shrunk relative store score, a market-rate cap, a rival-cash cap and a DNQ ramp; auction.go there).
//   - gta67-v2: the same plus branch clod's adaptive supplier contracts (b727769 supply.go), switched on with OUR
//     guessed values (clod-on.json): their repo has no commit with both, nor a file that turns clod's flags on.
//
// Version 3 (card #119):
//   - gta67-v3: their spicebot at b0f2f92 with params/competition.json (= two-phase-fix.json), what COMPETE.md
//     plays: auction v2 + a two-phase auction (no store yet: full bids only on the top 30% of the map by static
//     score, 0.3x elsewhere; one store: 0.5x until 70% of the rounds closed), clod's supply flags at their tuned
//     values (contract budget 0.8, rush 0.2, premium 0.1, quiet duration 0.6), one stock budget per tick shared
//     by the stores, an overflow cancel at 90% shelf, and Ana's pricing (damped rating reader, undercut scaled
//     by the share of contested customers and the time left, list price where no rival shares a zone, a rival
//     sheet that ignores rivals both price-aggressive and out of stock).
//   - gta67-v3-loop: branch feat/claudiu-loop 7817d47, params/clod-short-contested.json: the same plus every
//     anti-queue flag (stuck memory 20, cancel after 1 tick, effective-price pick, queue-aware capacity, half of
//     the free capacity per order, an adaptive premium up to 0.4, the won stores' stock in the auction reserve,
//     reserve for 0.3 x D ticks, contested contracts half as long).
//     AucMarketMemory needs their memory-market.json from earlier games: MarketPriorFrac/MarketPriorGames (0 = their
//     first game).
//
// Approximations added for v2: the RTT is the house clock from a bid to its Result (theirs: the PlaceBid HTTP
// call); rival cash is Obs.Teams copied at most every 2 s (their GET /leaderboard in the 2 s refresh,
// auction.go:36-42); a store's relative score for the market rate is taken on the first call that sees its
// round (theirs: the first 20 ms poll, auction.go:49-51); contract submissions and cancellations are assumed to
// succeed when the slot / capacity counters are updated (theirs are synchronous).
package gta67

import (
	"encoding/json"
	"math"
	"math/rand"

	"hackitall/bot/internal/core"
)

func init() {
	core.Register("gta67", New)
	core.Register("gta67-v2-auc", variant("gta67-v2-auc", auctionV2JSON))
	core.Register("gta67-v2", variant("gta67-v2", auctionV2JSON, clodOnJSON))
	core.Register("gta67-v3", variant("gta67-v3", competitionJSON))
	core.Register("gta67-v3-loop", variant("gta67-v3-loop", loopJSON))
	core.Register("gta67-v4", variant("gta67-v4", competitionV4JSON, codeV4JSON))
	core.Register("gta67-v4-adaptive", variant("gta67-v4-adaptive", adaptiveV4JSON, codeV4JSON))
	core.Register("gta67-v4-hybrid", variant("gta67-v4-hybrid", hybridV4JSON, codeV4JSON))
}

// Strategy is one GTA67 house.
type Strategy struct {
	p    Params
	name string

	// auction (SpiceStrategy fields, spice.go:46-76)
	phase     int64           // offset of the 100 ms ticker grid, in [0, PollMs)
	roundMs   int64           // round length learned from the longest time-left seen
	nextBidAt int64           // bid cooldown + 50 ms (spice.go:276)
	myBid     map[int64]int64 // round -> our last accepted bid
	inFlight  bool            // a bid sent, its result not back yet (their HTTP call blocks the loop)
	inRound   int64
	inAmount  int64
	prof      *profiler
	lastHigh  map[int64]int64 // round -> high bid of the last open event seen (their ActiveAuctions)
	nClosed   int             // closed rounds already given to the profiler

	// auction v2 (aucState, 2638b41 auction.go:390-395)
	rttMs  float64           // EWMA of bid round trips (0 = none measured yet)
	sentAt int64             // house clock when the bid in flight was sent
	relBy  map[int64]float64 // store -> first relative score (after shrink)
	cashBy map[string]int64  // team -> balance, as of cashAt
	cashAt int64             // 0 = never read
	// b0f2f92
	startBal      int64   // first balance seen while valuing a store (aucState.startBal)
	premium       float64 // SupPremiumAdapt: current supplier premium (0 = not started)
	stuckEMA      float64 // SupPremiumAdapt: smoothed stuck contracts per tick
	subEMA        float64 // SupPremiumAdapt: smoothed submissions per tick
	lastSubmitted int
	stuckAt       map[int64]int64 // SupStuckMemory: supplier -> last tick one of our contracts was stuck there
	posMode       int               // PosAdapt: -1 safe, 0 normal, +1 chase
	bufMult       map[int64]float64 // SupBufferAdapt: per store multiplier on TargetBuffer
	cashFrac      float64           // SupCashAdapt: current stock cash share (0 = not started)
	rivals        rivalSheet      // PrcRivalSheet
	// clod supply (b727769 spice.go:75-76)
	supplyPrev      map[int64]int
	supplySubmitted int

	// trading
	cfgD, cfgK float64 // demand constants in use (cfg.DemandPerCust, cfg.ElasticityK), learned live
	maxDur     int
	lastTick   int64
	lastPrice  map[int64]int64
	mult       map[int64]float64
	prevRating map[int64]float64
	est        *estimator
	prevInv    map[int64]int
	prevDel1   map[int64]int
	prevTick   map[int64]int64
	pending    []sub
	visChecked bool
	visible    bool
	probing    bool
	probeTick  int64
	rep        map[string]float64
}

// sub is a contract we submitted that is not in Obs.Contracts yet (spice.go:852-856).
type sub struct {
	store    int64
	qty, dur int
	tick     int64
	tag      string
	answered bool
}

// New builds a GTA67 house: their defaults with best.json, then the lineup's JSON on top.
func New(raw json.RawMessage, seed int64) (core.Strategy, error) {
	p, err := parse(raw)
	if err != nil {
		return nil, err
	}
	return build("gta67", p, seed), nil
}

// variant: a registered name whose defaults are their Default() with these files on top; the lineup's JSON last.
func variant(name string, files ...[]byte) core.Factory {
	return func(raw json.RawMessage, seed int64) (core.Strategy, error) {
		p, err := parseOn(layered(files...), raw)
		if err != nil {
			return nil, err
		}
		return build(name, p, seed), nil
	}
}

func build(name string, p Params, seed int64) *Strategy {
	rng := rand.New(rand.NewSource(seed))
	return &Strategy{
		p: p, name: name, phase: rng.Int63n(p.pollMs()), myBid: map[int64]int64{}, prof: newProfiler(p.ProfileWindow),
		lastHigh: map[int64]int64{}, cfgD: p.DemandPerCust, cfgK: p.ElasticityK, lastTick: -1,
		lastPrice: map[int64]int64{}, mult: map[int64]float64{}, prevRating: map[int64]float64{},
		est: newEstimator(20), prevInv: map[int64]int{}, prevDel1: map[int64]int{}, prevTick: map[int64]int64{},
		rep: map[string]float64{}, relBy: map[int64]float64{},
	}
}

// pollMs is the period of their auction ticker: AucPollMs when set (2638b41 auction.go:19-22), else 100 ms.
func (p Params) pollMs() int64 {
	if p.AucPollMs > 0 {
		return p.AucPollMs
	}
	return p.PollMs
}

func (s *Strategy) Name() string { return s.name }

// Report: counters for the match telemetry.
func (s *Strategy) Report() map[string]float64 {
	out := make(map[string]float64, len(s.rep)+2)
	for k, v := range s.rep {
		out[k] = v
	}
	out["max_dur"] = float64(s.maxDur)
	out["rtt_ms"] = s.rttMs
	out["dpc"], out["k"] = s.cfgD, s.cfgK
	return out
}

// Act dispatches like their two goroutines: the auction loop until PLAYING, OnTick on each tick after that.
func (s *Strategy) Act(o *core.Obs) ([]core.Action, int64) {
	s.results(o)
	switch o.Phase {
	case core.Playing:
		if o.Why != core.WhyTick {
			return nil, 0
		}
		if o.Tick == 0 && !s.p.ActAtTick0 {
			return nil, 0
		}
		return s.onTick(o), 0
	case core.Finished:
		return nil, 0
	default:
		return s.auctionCall(o)
	}
}

// results digests the answers to earlier actions (their REST calls were synchronous).
func (s *Strategy) results(o *core.Obs) {
	for _, r := range o.Results {
		a := r.Action
		switch a.Kind {
		case core.Bid:
			if s.inFlight && a.Round == s.inRound {
				s.inFlight = false
				s.observeRTT(o.NowMs - s.sentAt) // measured on success and on refusal (auction.go:117-122)
				if r.OK {
					s.myBid[a.Round] = s.inAmount // spice.go:282
				} else {
					s.rep["bids_refused"]++
				}
			}
		case core.SetPrice:
			if !r.OK && s.lastPrice[a.Store] == a.Price {
				delete(s.lastPrice, a.Store) // their setPrice keeps lastPrice only on success (spice.go:779-784)
			}
		case core.Sign:
			if r.Code == "DURATION_LIMIT" && r.Limit > 0 {
				s.maxDur = r.Limit // spice.go:695-697, 720-723
			}
			if a.Tag == "probe" {
				s.probing = false
				if s.maxDur == 0 { // the refusal did not name the cap: their estimate (spice.go:725-728)
					s.maxDur = int(math.Max(2, math.Floor(float64(s.p.ExpectedTicks)*s.p.DurationFraction)))
				}
				continue
			}
			for i := range s.pending {
				if s.pending[i].tag == a.Tag && !s.pending[i].answered {
					s.pending[i].answered = true
					if !r.OK {
						s.rep["sign_refused"]++
						s.pending[i].qty = 0
					}
					break
				}
			}
		}
	}
}
