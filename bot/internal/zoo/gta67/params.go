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

// Defaults = their Default() with best.json on top, clamped as their Load does.
func Defaults() Params {
	p := defaults()
	if err := json.Unmarshal(bestJSON, &p); err != nil {
		panic("gta67: embedded best.json: " + err.Error())
	}
	clamp(&p)
	return p
}

// parse overlays a lineup's JSON (gta67@file.json) on the defaults; unknown keys are an error.
func parse(raw json.RawMessage) (Params, error) {
	p := Defaults()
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
}
