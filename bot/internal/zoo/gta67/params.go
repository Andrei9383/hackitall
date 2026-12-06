package gta67

import (
	_ "embed"
	"encoding/json"
	"math"

	"hackitall/bot/internal/zoo/kit"
)

// Params mirrors their internal/params.Params field for field, with the same JSON keys (their files have no json
// tags, so the keys are the Go field names): their own params/best.json or backup-r026.json load unchanged.
// The fields after the marker are their command-line flags (SpiceConfig in strategy/spice.go), plus three knobs of
// this port.
type Params struct {
	// Auction bidding (params.go:20-31)
	BidStep            float64
	LastShotJump       float64
	LastShotMarginMs   int64
	SnipeFrac          float64
	BudgetCap          float64
	ValueCap           float64
	ReserveSafety      float64
	EarlyPessimismFrac float64
	BidAggression      float64
	SharkAvoid         float64
	Picky              float64
	ProfileWindow      int

	// Style multipliers (params.go:33-39)
	AHighRel, AMidRel float64
	AHigh, AMid, ALow float64
	BEarly            float64
	BLateFrac         float64
	BSolo             float64
	CMin, CMax        float64

	// Trading (params.go:41-58)
	Undercut        float64
	TargetBuffer    float64
	TargetSmoothing float64
	MinOrderFrac    float64
	CashForStock    float64
	InitDuration    int
	EndgameTicks    int64
	ChunkQty        int
	CancelAndRoll   bool
	QueueOverbid    float64
	PriceAtCost     bool
	PriceStep       float64
	MinPriceMult    float64
	MinMargin       float64
	LearnDemand     bool
	LearnRate       float64

	// Auction v2 (2638b41 params.go:59-69, commit 30e8eac). Their defaults keep the a34e81f behaviour.
	AucPollMs      int64   // auction loop period in ms (0 = 100)
	AucTiming      bool    // RTT-aware final shot; skip bids whose cooldown would block it
	AucFinalMs     int64   // final shot when msLeft <= max(AucFinalMs, 2 x RTT)
	AucShrink      float64 // rel = 1 + AucShrink x (rel - 1) (1 = off)
	AucDNQFrac     float64 // no store after this fraction of rounds: raise the cap (0 = off)
	AucDNQRamp     float64 // extra cap multiplier reached when every round is gone
	AucMarket      bool    // cap at what rivals paid per unit of relative score (contrarian)
	AucMarketMult  float64 // cap = AucMarketMult x market rate x rel
	AucMarketMin   int     // closed rounds with a price needed before the market cap applies
	AucRivalBudget bool    // never bid more than the richest rival with a free slot + 1 (GET /leaderboard)

	// Adaptive supplier contracts (branch clod, b727769 params.go:59-65). All off by default.
	SupCreditCancelled bool
	SupSplitOrders     bool
	SupContractBudget  float64 // fraction of the server's documented contract limits to use; 0 = off
	SupRushThreshold   float64 // rise in a supplier's utilization that signals a rush; 0 = off
	SupRushPremium     float64 // most over list to offer when supply is contested
	SupQuietDuration   float64 // fraction of the allowed duration to use without a rush; 0 = off
	SupProtectShelf    bool    // reserve shelf space for deliveries even if sales stop

	// b0f2f92 params.go:70-93 (two-phase auction, anti-queue supply) and 7817d47 (SupContestedDuration). Off by default.
	AucTwoPhase          bool    // first store: only top stores at full price; second store: cheap until late
	AucTopFrac           float64 // phase 1: "top" = this best fraction of the map's stores (static score)
	AucOffTop            float64 // phase 1: bid multiplier outside the top
	AucSecondMult        float64 // phase 2: bid multiplier on the second store before AucSecondLate
	AucSecondLate        float64 // phase 2: after this fraction of rounds, bid the second store normally
	AucMarketMemory      bool    // seed the market cap with earlier games' prices (--memory; see MarketPrior*)
	SupTickBudget        bool    // one stock budget per tick (cash x CashForStock), shared across stores
	SupOverflowCancel    float64 // shelf fill at which the longest ACTIVE contract of the store is cancelled (0 = off)
	SupStuckMemory       int     // ticks a supplier where our contract got stuck counts as contested (0 = off)
	SupStuckAfter        int     // cancel a contract still QUEUED this many ticks after submit (0 = 2)
	SupEffectivePick     bool    // pick the supplier by the price we would really offer
	SupQueueAware        bool    // count a supplier's queued quantity as used capacity
	SupFreeShare         float64 // order at most this share of a supplier's free capacity (0 = off)
	AucKeepWon           bool    // auction reserve also keeps first-stock cash for stores already won
	AucReserveDurFrac    float64 // reserve for max(InitDuration, this x D) ticks (0 = off)
	SupPremiumAdapt      bool    // thermostat on the supplier premium from the stuck rate
	SupPremiumMax        float64 // bound of the adapted premium (0 = 0.5)
	SupContestedDuration float64 // fraction of the duration to prepay at contested suppliers (0 = off)
	// 70e0c2c (card #145, v4.go)
	SupBufferAdapt bool    // per store thermostat: empty shelf -> TargetBuffer x1.15, shelf 80 % full -> x0.85 (0.5x..2.5x)
	SupCashAdapt   bool    // thermostat: raise the stock cash share while cash blocks orders for empty shelves
	AucReactive    bool    // not ported (params/reactive.json only; COMPETE.md never names it)
	PosAdapt       bool    // leaderboard dial: outside the top 3 and far behind -> chase; safely top 3 -> safe
	PosChaseCut    float64 // chase mode price cut (0 = 0.04)
	CodeV4         bool    // ours: the code-only changes of 95449f0 (SupFreeShare claims the supplier for the tick;
	// every supplier contested while the stuck rate > 15 %), so the older names keep their behaviour

	// Pricing (Ana, b0f2f92 params.go:95-104)
	PrcDamped          bool
	PrcScaleUndercut   bool
	PrcSolo            bool
	PrcRivalSheet      bool
	PrcNoiseRatio      float64 // minimum relative rating movement
	PrcStepScale       float64
	PrcHighRatingRatio float64 // fraction of the maximum rating (5)
	PrcLateFraction    float64 // remaining fraction at which downward reactions stop

	// ---- their flags (cmd/bot/main.go:35-48), at their defaults ----
	Style            string  // --strategy: A, B or C (compete.sh default C)
	PlayingTicks     int64   // --playing-ticks: 0 = estimate T from the contract cap (compete.sh passes none)
	ExpectedTicks    int64   // --expected-ticks: T assumed during the auction
	ElasticityK      float64 // --elasticity-k
	DemandPerCust    float64 // --demand-per-customer
	DurationFraction float64 // --duration-fraction
	CancelPenalty    float64 // --cancel-penalty

	// ---- this port ----
	// UseTicksHint: take Settings.PlayingTicks as --playing-ticks when the driver knows it (their launcher never
	// passes it; the finals presets hide T anyway).
	UseTicksHint bool
	// ActAtTick0: trade on the tick-0 call. Their OnTick runs on the first SSE tick event (tick 1): the engine
	// sends no tick event when PLAYING starts (SimulationEngine.tick broadcasts after each tick).
	ActAtTick0 bool
	// PollMs: period of their auction loop's wall-clock ticker (spice.go:166).
	PollMs int64
	// MarketPriorFrac, MarketPriorGames stand for their memory-market.json (AucMarketMemory): the median price per
	// unit of relative score / starting balance seen in MarketPriorGames earlier games. 0 = no earlier game (a
	// fresh --memory, i.e. their first game of the day).
	MarketPriorFrac  float64
	MarketPriorGames int
}

// defaults reproduces their params.Default() (params.go:61-73) and flag defaults (main.go:35-48).
func defaults() Params {
	return Params{
		BidStep: 0.10, LastShotJump: 0.30, LastShotMarginMs: 400, SnipeFrac: 0.5,
		BudgetCap: 0.70, ValueCap: 0.50, ReserveSafety: 1.2, EarlyPessimismFrac: 1.0 / 3, BidAggression: 1,
		SharkAvoid: 0.6, Picky: 0.7, ProfileWindow: 5,
		AHighRel: 1.2, AMidRel: 0.9, AHigh: 1.6, AMid: 0.8, ALow: 0.3,
		BEarly: 0.4, BLateFrac: 0.5, BSolo: 1.3, CMin: 0.4, CMax: 1.3,
		Undercut: 0.05, TargetBuffer: 0.5, TargetSmoothing: 3, MinOrderFrac: 0.05,
		CashForStock: 0.6, InitDuration: 5, EndgameTicks: 3, ChunkQty: 50, CancelAndRoll: true,
		PriceStep: 0.03, MinPriceMult: 0.3, MinMargin: 0.05, LearnDemand: true, LearnRate: 0.2,
		AucFinalMs: 250, AucShrink: 1, AucDNQRamp: 1, AucMarketMult: 1.3, AucMarketMin: 3, // 2638b41 params.go:83
		PrcNoiseRatio: .005, PrcStepScale: .5, PrcHighRatingRatio: .9, PrcLateFraction: .1, // b0f2f92 params.go:116-119
		AucTopFrac: 0.3, AucOffTop: 0.3, AucSecondMult: 0.5, AucSecondLate: 0.7,

		Style: "C", PlayingTicks: 0, ExpectedTicks: 500, ElasticityK: 3.0, DemandPerCust: 1.5,
		DurationFraction: 0.1, CancelPenalty: 0.2,

		PollMs: 100,
	}
}

// bestJSON is their params/best.json at a34e81f (night1 candidate p2_r021), what their launcher loads on competition
// day (CLAUDE.md:34: compete.sh --params params/best.json).
//
//go:embed best.json
var bestJSON []byte

// auctionV2JSON is their params/auction-v2.json at 2638b41 (commit 30e8eac): best.json plus the auction v2 flags.
//
//go:embed auction-v2.json
var auctionV2JSON []byte

// clodOnJSON switches on clod's supply flags (b727769). Their repo ships no file that does: every value here is
// OUR guess, taken from their own tests (supply_strategy_test.go:26, :37, :57, :97-98) where a test sets one, and
// SupQuietDuration 0.5 (no test sets it).
//
//go:embed clod-on.json
var clodOnJSON []byte

// competitionJSON is their params/competition.json at b0f2f92 (= two-phase-fix.json), what COMPETE.md plays.
//
//go:embed competition.json
var competitionJSON []byte

// competitionV4JSON is their params/competition.json at 70e0c2c (= anti-queue-reserve.json: their night2e league,
// mean rank 5.6 vs 14.7 for two-phase-fix); adaptiveV4JSON their params/adaptive.json (COMPETE.md's between-games
// switch for empty shelves / stuck orders); codeV4JSON is ours (CodeV4 on).
//
//go:embed competition-v4.json
var competitionV4JSON []byte

//go:embed adaptive-v4.json
var adaptiveV4JSON []byte

//go:embed code-v4.json
var codeV4JSON []byte

// hybridV4JSON is their params/claudiu-final.json on branch claudiu-final 18df7bc (2026-12-06 00:19Z): competition-v4
// plus SupContestedDuration 0.75 (contested contracts 3/4 as long). Their backup; the launcher default there,
// anca-championship.json, is byte-for-byte competition-v4 (= gta67-v4).
//
//go:embed hybrid-v4.json
var hybridV4JSON []byte

// loopJSON is params/clod-short-contested.json on branch feat/claudiu-loop (7817d47): the kept candidate of
// their LOOP-LOG.md batch 3 (every anti-queue flag on, SupContestedDuration 0.5).
//
//go:embed clod-short-contested.json
var loopJSON []byte

// Defaults = their Default() with best.json on top, clamped as their Load does.
func Defaults() Params { return layered(bestJSON) }

// layered: their Default(), then each embedded file in turn (Load reads one file over Default(); the second layer
// is ours, for the clod flags), clamped.
func layered(files ...[]byte) Params {
	p := defaults()
	for _, f := range files {
		if err := json.Unmarshal(f, &p); err != nil {
			panic("gta67: embedded params: " + err.Error())
		}
	}
	clamp(&p)
	return p
}

// parse overlays a lineup's JSON (gta67@file.json) on the defaults; unknown keys are an error.
func parse(raw json.RawMessage) (Params, error) { return parseOn(Defaults(), raw) }

// parseOn overlays a lineup's JSON on base.
func parseOn(base Params, raw json.RawMessage) (Params, error) {
	p := base
	if err := kit.Decode(raw, &p); err != nil {
		return p, err
	}
	clamp(&p)
	if p.Style != "A" && p.Style != "B" && p.Style != "C" {
		p.Style = "C"
	}
	if p.PollMs < 1 {
		p.PollMs = 100
	}
	if p.ExpectedTicks < 1 {
		p.ExpectedTicks = 500
	}
	if p.DurationFraction <= 0 {
		p.DurationFraction = 0.1
	}
	if p.ElasticityK <= 0 {
		p.ElasticityK = 3
	}
	if p.DemandPerCust <= 0 {
		p.DemandPerCust = 1.5
	}
	return p, nil
}

// clamp is their clampLoadedParams (params.go:93-183) without the warnings.
func clamp(p *Params) {
	def := defaults()
	cf := func(v *float64, lo, hi, fallback float64) {
		switch {
		case math.IsNaN(*v) || math.IsInf(*v, 0):
			*v = fallback
		case *v < lo:
			*v = lo
		case *v > hi:
			*v = hi
		}
	}
	ci := func(v *int, lo, hi int) { *v = min(max(*v, lo), hi) }
	ci64 := func(v *int64, lo, hi int64) { *v = min(max(*v, lo), hi) }

	cf(&p.BidStep, 0.01, 1.0, def.BidStep)
	cf(&p.LastShotJump, 0.0, 2.0, def.LastShotJump)
	ci64(&p.LastShotMarginMs, 0, 5000)
	cf(&p.SnipeFrac, 0.0, 1.0, def.SnipeFrac)
	cf(&p.BudgetCap, 0.05, 1.0, def.BudgetCap)
	cf(&p.ValueCap, 0.05, 2.0, def.ValueCap)
	cf(&p.ReserveSafety, 0.5, 5.0, def.ReserveSafety)
	cf(&p.EarlyPessimismFrac, 0.0, 1.0, def.EarlyPessimismFrac)
	cf(&p.BidAggression, 0.1, 3.0, def.BidAggression)
	cf(&p.SharkAvoid, 0.1, 1.5, def.SharkAvoid)
	cf(&p.Picky, 0.1, 1.5, def.Picky)
	ci(&p.ProfileWindow, 1, 50)

	cf(&p.AHighRel, 0.5, 3.0, def.AHighRel)
	cf(&p.AMidRel, 0.2, 2.5, def.AMidRel)
	if p.AMidRel > p.AHighRel {
		p.AMidRel = p.AHighRel
	}
	cf(&p.AHigh, 0.2, 3.0, def.AHigh)
	cf(&p.AMid, 0.1, 2.5, def.AMid)
	cf(&p.ALow, 0.05, 2.0, def.ALow)
	cf(&p.BEarly, 0.05, 2.0, def.BEarly)
	cf(&p.BLateFrac, 0.0, 1.0, def.BLateFrac)
	cf(&p.BSolo, 0.5, 3.0, def.BSolo)
	cf(&p.CMin, 0.1, 2.0, def.CMin)
	cf(&p.CMax, 0.2, 3.0, def.CMax)
	if p.CMin > p.CMax {
		p.CMin = p.CMax
	}

	cf(&p.Undercut, 0.0, 0.5, def.Undercut)
	cf(&p.TargetBuffer, 0.0, 5.0, def.TargetBuffer)
	cf(&p.TargetSmoothing, 1.0, 20.0, def.TargetSmoothing)
	cf(&p.MinOrderFrac, 0.0, 0.5, def.MinOrderFrac)
	cf(&p.CashForStock, 0.05, 1.0, def.CashForStock)
	ci(&p.InitDuration, 2, 50)
	ci64(&p.EndgameTicks, 0, 50)
	ci(&p.ChunkQty, 1, 2000)
	cf(&p.QueueOverbid, 0.0, 0.5, def.QueueOverbid)
	p.PriceAtCost = false // reserved for their --persona warrior
	cf(&p.PriceStep, 0.0, 0.25, def.PriceStep)
	cf(&p.MinPriceMult, 0.10, 1.0, def.MinPriceMult)
	cf(&p.MinMargin, 0.01, 2.0, def.MinMargin)
	cf(&p.LearnRate, 0.0, 1.0, def.LearnRate)

	// 2638b41 params.go:196-202
	ci64(&p.AucPollMs, 0, 1000)
	ci64(&p.AucFinalMs, 50, 3000)
	cf(&p.AucShrink, 0.0, 1.0, def.AucShrink)
	cf(&p.AucDNQFrac, 0.0, 1.0, def.AucDNQFrac)
	cf(&p.AucDNQRamp, 0.0, 5.0, def.AucDNQRamp)
	cf(&p.AucMarketMult, 0.5, 5.0, def.AucMarketMult)
	ci(&p.AucMarketMin, 1, 40)
	// b727769 params.go:137-141
	cf(&p.SupContractBudget, 0, 1, def.SupContractBudget)
	cf(&p.SupRushThreshold, 0, 1, def.SupRushThreshold)
	cf(&p.SupRushPremium, 0, 1, def.SupRushPremium)
	cf(&p.SupQuietDuration, 0, 1, def.SupQuietDuration)
	// b0f2f92 params.go:182-189, 7817d47
	cf(&p.SupOverflowCancel, 0, 1, def.SupOverflowCancel)
	p.SupStuckMemory = max(0, p.SupStuckMemory)
	p.SupStuckAfter = max(0, p.SupStuckAfter)
	cf(&p.SupPremiumMax, 0, 1, def.SupPremiumMax)
	cf(&p.SupFreeShare, 0, 1, def.SupFreeShare)
	cf(&p.AucReserveDurFrac, 0, 1, def.AucReserveDurFrac)
	cf(&p.SupContestedDuration, 0, 1, def.SupContestedDuration)
	// b0f2f92 params.go:240-243, 255-258
	cf(&p.PrcNoiseRatio, 0, 1, def.PrcNoiseRatio)
	cf(&p.PrcStepScale, 0, 1, def.PrcStepScale)
	cf(&p.PrcHighRatingRatio, 0, 1, def.PrcHighRatingRatio)
	cf(&p.PrcLateFraction, 0, 1, def.PrcLateFraction)
	cf(&p.AucTopFrac, 0, 1, def.AucTopFrac)
	cf(&p.AucOffTop, 0, 1, def.AucOffTop)
	cf(&p.AucSecondMult, 0, 1, def.AucSecondMult)
	cf(&p.AucSecondLate, 0, 1, def.AucSecondLate)
	cf(&p.MarketPriorFrac, 0, 1, 0)
	p.MarketPriorGames = max(0, p.MarketPriorGames)
}
