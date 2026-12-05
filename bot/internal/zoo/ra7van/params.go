// Package ra7van is a port of team Ra7van's public Spice Rush bot (github.com/Ra7van/HackITall, Python package
// spicebot/spicebot, HEAD ccc7270, 2026-12-05 15:17 local; the strategy code is unchanged since ce74410, 14:21) to
// the core contract, as a zoo opponent (card #102). Their code was run once, locally in a loopback-only
// sandbox, only to check this port against it (report team/reports/2026-12-05-rival-ra7van.md, section 3). File and
// line references in comments are to their spicebot/spicebot/*.py at ccc7270.
//
// What it does (strategie/02_PLAN_IMPLEMENTARE.md):
//   - auction (auction.py): a marginal value per store in customer-equivalents, from the zone populations, a
//     rival-weight model (pending stores weigh the chance they are sold) and a zone-completion bonus
//     (pair_completion_prob x the synergy of owning both stores of a zone); a cash cap from the free budget
//     (balance - a working-capital reserve), 0.55 + 0.20 x clamp(ratio - 1, 0, 1) of it for the first of two
//     stores; the cap never above what any eligible rival can pay + 1; one planned snipe at deadline - RTT p95 -
//     260 ms, re-bid (at the cap) on BID_TOO_LOW only when time allows; aggressiveness +0.05 after each round
//     won by a last-700-ms overbid; an optional rival bid model (p90 bid/balance of each rival x 1.15).
//   - pricing (pricing.py, model.py): per store and tick an MPC over a 16-price grid between 1.12 x unit cost and
//     0.9 x R, plus the current price, the shelf-scarcity price (+1, +2) and a freeze; each candidate is held
//     constant to the horizon in a forward model of the zone (exact Java rounding, the engine's rating rules), in
//     two scenarios (rivals static, weight 0.75; rivals undercut the zone average, weight 0.25), with a terminal
//     value; endgame (last 25 ticks) maximises one-tick profit; an overflow guard dumps toward the volume that
//     fits on the shelf.
//   - supply (supply.py): a tick-0 ladder of three tranches (X, 3/4 X, 1/2 X ticks, X = the contract-length
//     limit) rotated over the near-cheapest suppliers, a per-tick deficit order, cancellation of long-queued
//     contracts and of contracts whose deliveries overflow the shelf when that saves money.
//   - estimators (estimators.py): demand per customer and k from its own sales (OLS), zone average prices from
//     its own rating changes, rival prices from theirs, rival service from public revenue.
//
// Approximations (what core.Obs does not give, or what a deterministic strategy cannot do):
//   - Wall-clock timing. The MPC horizon adapts to the measured decision time (pricing.py:28-36): here a
//     deterministic cost model (MpcUsBase + MpcUsPerStore x stores in the zone model, per simulated tick, in
//     CPython microseconds) replaces the clock. RTT quantiles are RTTMs (their fallbacks are 50/60 ms).
//   - The clock offset is measured as theirs (first sight of a fresh round vs its start), on Obs.NowMs.
//   - Synchronous REST: contracts are assumed accepted when sent (pending, removed again on a refusal) and the
//     balance is charged at once, as their _submit does; the BID_TOO_LOW message is not parsed, the next attempt
//     reads the high bid from Obs.
//   - The duration probe (supply.py:41-63): Obs.Settings.MaxContractDur, which the driver learns the same way.
//     The game length is never read from Settings.PlayingTicks: like theirs, it is 10 x the limit (+9).
//   - Cross-game memory (memory/*.json: rival bid fractions, learned snipe margin and aggressiveness): one
//     simulated game has no earlier game. ra7van-r2 stands for a later round (see presets).
package ra7van

import (
	"encoding/json"
	"strings"

	"hackitall/bot/internal/core"
)

// Params = their BotConfig (config.py:9-71, field names in CamelCase) + the timing model.
type Params struct {
	AssumedPlayingTicks int     `json:"AssumedPlayingTicks"`
	AssumedK            float64 `json:"AssumedK"`
	AssumedDpc          float64 `json:"AssumedDpc"`
	FreezePrice         int64   `json:"FreezePrice"`

	CompetitiveMarginFactor float64 `json:"CompetitiveMarginFactor"`
	WeakRivalWeight         float64 `json:"WeakRivalWeight"`
	PairCompletionProb      float64 `json:"PairCompletionProb"`
	ReserveBootTicks        int     `json:"ReserveBootTicks"`
	ReserveMinPerStore      int64   `json:"ReserveMinPerStore"`
	FirstStoreBudgetShare   float64 `json:"FirstStoreBudgetShare"`
	GreatStoreBonusShare    float64 `json:"GreatStoreBonusShare"`
	BidAggressiveness       float64 `json:"BidAggressiveness"`
	BidIncrement            int64   `json:"BidIncrement"`
	SnipeMarginMs           float64 `json:"SnipeMarginMs"`
	SnipeMinLeadMs          float64 `json:"SnipeMinLeadMs"`
	MinValueRatioToBid      float64 `json:"MinValueRatioToBid"`
	RivalBidModel           bool    `json:"RivalBidModel"`
	RivalBidSafety          float64 `json:"RivalBidSafety"`
	RivalModelMinSamples    int     `json:"RivalModelMinSamples"`

	SupplierPremium        int64   `json:"SupplierPremium"`
	MaxPremiumOverNext     int64   `json:"MaxPremiumOverNext"`
	OpeningTranches        int     `json:"OpeningTranches"`
	LadderMinDuration      int     `json:"LadderMinDuration"`
	DemandBuffer           float64 `json:"DemandBuffer"`
	StockTargetTicks       float64 `json:"StockTargetTicks"`
	MinCashReserve         int64   `json:"MinCashReserve"`
	QueuedPatienceTicks    int     `json:"QueuedPatienceTicks"`
	QueuedWaitFrac         float64 `json:"QueuedWaitFrac"`
	CapacitySafety         float64 `json:"CapacitySafety"`
	OverflowCancelTicks    int     `json:"OverflowCancelTicks"`
	OverflowCancelFrac     float64 `json:"OverflowCancelFrac"`
	OverflowCancelMinUnits int     `json:"OverflowCancelMinUnits"`
	OpeningSpreadPct       float64 `json:"OpeningSpreadPct"`

	MpcHorizon         int     `json:"MpcHorizon"`
	MpcFullHorizon     bool    `json:"MpcFullHorizon"`
	MpcHorizonMax      int     `json:"MpcHorizonMax"`
	MpcHorizonStart    int     `json:"MpcHorizonStart"`
	OpeningPriceFactor float64 `json:"OpeningPriceFactor"`
	MpcTimeBudgetMs    float64 `json:"MpcTimeBudgetMs"`
	MpcGrid            int     `json:"MpcGrid"`
	MpcStockAware      bool    `json:"MpcStockAware"`
	MpcRefine          bool    `json:"MpcRefine"`
	MpcBudgetAuto      bool    `json:"MpcBudgetAuto"`
	MpcBudgetFrac      float64 `json:"MpcBudgetFrac"`
	MpcTerminalWeight  float64 `json:"MpcTerminalWeight"`
	RivalReactivity    float64 `json:"RivalReactivity"`
	PriceFloorMarkup   float64 `json:"PriceFloorMarkup"`
	PriceCeilingFrac   float64 `json:"PriceCeilingFrac"`
	PriceChangeMinGain float64 `json:"PriceChangeMinGain"`
	EndgameTicks       int     `json:"EndgameTicks"`
	DefendFreeze       bool    `json:"DefendFreeze"`

	// Timing model (not theirs, see the package comment).
	RTTMs         float64 `json:"RTTMs"`         // their RTT quantiles (fallback 50 ms p90 / 60 ms p95)
	MpcUsBase     float64 `json:"MpcUsBase"`     // CPython cost of one simulated tick, fixed part (µs)
	MpcUsPerStore float64 `json:"MpcUsPerStore"` // + per store in the zone model (µs)
}

// DefaultParams is their BotConfig() (config.py:9-71 @ccc7270), which `python -m spicebot` runs without --config.
func DefaultParams() Params {
	return Params{
		AssumedPlayingTicks: 500, AssumedK: 3.0, AssumedDpc: 1.5, FreezePrice: 999_999,

		CompetitiveMarginFactor: 0.6, WeakRivalWeight: 1.0, PairCompletionProb: 0.45, ReserveBootTicks: 10,
		ReserveMinPerStore: 6_000, FirstStoreBudgetShare: 0.55, GreatStoreBonusShare: 0.20, BidAggressiveness: 0.85,
		BidIncrement: 1, SnipeMarginMs: 260, SnipeMinLeadMs: 60, MinValueRatioToBid: 0.6, RivalBidModel: false,
		RivalBidSafety: 1.15, RivalModelMinSamples: 3,

		SupplierPremium: 1, MaxPremiumOverNext: 0, OpeningTranches: 3, LadderMinDuration: 6, DemandBuffer: 0.08,
		StockTargetTicks: 0.6, MinCashReserve: 2_000, QueuedPatienceTicks: 1, QueuedWaitFrac: 1.0, CapacitySafety: 1.5,
		OverflowCancelTicks: 2, OverflowCancelFrac: 0.03, OverflowCancelMinUnits: 5, OpeningSpreadPct: 0.10,

		MpcHorizon: 60, MpcFullHorizon: true, MpcHorizonMax: 400, MpcHorizonStart: 150, OpeningPriceFactor: 0.9,
		MpcTimeBudgetMs: 700, MpcGrid: 16, MpcStockAware: true, MpcRefine: false, MpcBudgetAuto: true,
		MpcBudgetFrac: 0.4, MpcTerminalWeight: 1.0, RivalReactivity: 0.25, PriceFloorMarkup: 1.12,
		PriceCeilingFrac: 0.9, PriceChangeMinGain: 0.01, EndgameTicks: 25, DefendFreeze: true,

		RTTMs: 50, MpcUsBase: 5, MpcUsPerStore: 6,
	}
}

const (
	// ra7van-r2: a later round of the same day. Their plan turns the rival bid model on from round 2
	// (02_PLAN_IMPLEMENTARE.md, configs/rivalmodel.json, r3_all.json); their memory carries the learned
	// aggressiveness (+0.05 per late overbid seen, capped at 1: in a field of snipers it reaches 1 in round 1).
	presetR2 = `{"RivalBidModel": true, "BidAggressiveness": 1.0}`
	// Perturbed copies (the repo may be a bait, team rule): store-1 share +-0.1, snipe margin 150 / 400 ms.
	presetShareLo  = `{"FirstStoreBudgetShare": 0.45}`
	presetShareHi  = `{"FirstStoreBudgetShare": 0.65}`
	presetSnipe150 = `{"SnipeMarginMs": 150}`
	presetSnipe400 = `{"SnipeMarginMs": 400}`
	// Their own A/B configs (spicebot/configs/*.json): aggr = all-in bids, no rival reactivity.
	presetAggr = `{"BidAggressiveness": 1.0, "RivalReactivity": 0.0, "FirstStoreBudgetShare": 0.7}`
)

func init() {
	register("ra7van", "")
	register("ra7van-r2", presetR2)
	register("ra7van-share45", presetShareLo)
	register("ra7van-share65", presetShareHi)
	register("ra7van-snipe150", presetSnipe150)
	register("ra7van-snipe400", presetSnipe400)
	register("ra7van-aggr", presetAggr)
}

func register(name, preset string) {
	core.Register(name, func(raw json.RawMessage, seed int64) (core.Strategy, error) {
		p := DefaultParams()
		if err := decode(json.RawMessage(preset), &p); err != nil {
			return nil, err
		}
		if err := decode(raw, &p); err != nil {
			return nil, err
		}
		return newBot(name, p), nil
	})
}

// decode reads JSON over the values already in p; unknown fields are an error.
func decode(raw json.RawMessage, p *Params) error {
	if len(raw) == 0 || strings.TrimSpace(string(raw)) == "null" {
		return nil
	}
	dec := json.NewDecoder(strings.NewReader(string(raw)))
	dec.DisallowUnknownFields()
	return dec.Decode(p)
}
