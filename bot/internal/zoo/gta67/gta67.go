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
package gta67

import (
	"encoding/json"
	"math"
	"math/rand"

	"hackitall/bot/internal/core"
)

func init() { core.Register("gta67", New) }

// Strategy is one GTA67 house.
type Strategy struct {
	p Params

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
	rng := rand.New(rand.NewSource(seed))
	return &Strategy{
		p: p, phase: rng.Int63n(p.PollMs), myBid: map[int64]int64{}, prof: newProfiler(p.ProfileWindow),
		lastHigh: map[int64]int64{}, cfgD: p.DemandPerCust, cfgK: p.ElasticityK, lastTick: -1,
		lastPrice: map[int64]int64{}, mult: map[int64]float64{}, prevRating: map[int64]float64{},
		est: newEstimator(20), prevInv: map[int64]int{}, prevDel1: map[int64]int{}, prevTick: map[int64]int64{},
		rep: map[string]float64{},
	}, nil
}

func (s *Strategy) Name() string { return "gta67" }

// Report: counters for the match telemetry.
func (s *Strategy) Report() map[string]float64 {
	out := make(map[string]float64, len(s.rep)+2)
	for k, v := range s.rep {
		out[k] = v
	}
	out["max_dur"] = float64(s.maxDur)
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
