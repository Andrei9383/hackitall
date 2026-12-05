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
//
// ra7van-v2 (card #118, report team/reports/2026-12-05-rival-ra7van-v2.md): their HEAD 4847a8f (2026-12-05 19:00
// local; config defaults of deed88b), the v2 fields of Params with the presetV2 values. New since ccc7270:
// auction counter-strategies (value arbitrage vs the 'sort by shelf + population' crowd, early-round patience,
// bid = expected best rival bid + 1, monopoly denial, cash-poor rivals discounted), valuation v2 (zone share **
// 0.5, store value capped by its shelf), queue-aware supply (a contract stuck 2 ticks is cancelled and re-bought,
// its drill treated as crowded for 8 ticks), every threshold relative to the starting cash (reserve 6 % per store,
// at most 35 % in all; premium 4 % of the price; cash floor 2 %), must-win with no store after 40 % of the
// auction, endgame = 5 % of the game, and fallbacks for servers without zones[].storeIds. Left out: the rating
// bounds widened from observed ratings (only matters with custom rating bounds), the product category taken from
// the suppliers (core has one product), the membership cache across games (memory/<host>__zones.json), the
// 'sorter' auction mode (not their default) and the recorder (a separate tool, never decides).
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
	// v2 = their HEAD 4847a8f (config.py defaults of deed88b, card #118). Each field below keeps the ccc7270
	// behaviour of `ra7van` at its default value; the ra7van-v2 preset sets their new defaults.
	ReserveMinFrac      float64 `json:"ReserveMinFrac"`      // > 0: reserve per store >= this share of the starting cash (replaces ReserveMinPerStore)
	ReserveMaxFrac      float64 `json:"ReserveMaxFrac"`      // > 0: the whole reserve <= this share of the starting cash
	UrgentAfterProgress float64 `json:"UrgentAfterProgress"` // no store yet after this share of the auction => must-win (> 1 = never)
	WeakCashWeight      float64 `json:"WeakCashWeight"`      // < 1: weight of a rival store whose owner has less cash than one store's reserve
	ArbitrageStrength   float64 `json:"ArbitrageStrength"`   // pay more where 'sort by shelf + population' under-rates a store
	PatienceBonus       float64 `json:"PatienceBonus"`       // extra value ratio required early (fades out by 60 % of the auction)
	SmartAmount         bool    `json:"SmartAmount"`         // bid the expected best rival bid + 1 (capped by our cap)
	RivalPriorFrac      float64 `json:"RivalPriorFrac"`      // share of cash a rival is assumed to bid before 3 observations
	DenialWeight        float64 `json:"DenialWeight"`        // value of taking the last free store of a zone one rival holds
	ValuationV2         bool    `json:"ValuationV2"`         // zone share ** ShareExponent, store value capped by its shelf
	ShareExponent       float64 `json:"ShareExponent"`
	ShelfCapValue       bool    `json:"ShelfCapValue"`
	SupplierPremiumFrac float64 `json:"SupplierPremiumFrac"` // > 0: premium = max(1, round(frac x price)) (replaces SupplierPremium)
	MinCashReserveFrac  float64 `json:"MinCashReserveFrac"`  // > 0: cash kept = frac x starting cash (replaces MinCashReserve)
	QueueAwareSupply    bool    `json:"QueueAwareSupply"`    // a queued contract stops counting after 2 ticks, is cancelled, the drill is 'crowded'
	ContestedTicks      int     `json:"ContestedTicks"`
	EndgameFrac         float64 `json:"EndgameFrac"` // > 0: endgame = max(5, frac x game end) ticks (replaces EndgameTicks)
	// CodeV2: the code-only changes of a42526e..4847a8f (no flag of theirs): late-overbid window max(700 ms,
	// 3 x poll), game length from the cap with no 'whole game' case, no bid without free budget, the overflow
	// rebuy cost = qty x price x left / duration, and the membership fallbacks for servers without storeIds
	// (zones learned from auction rounds, missing members counted as average, unknown store = average store).
	CodeV2 bool `json:"CodeV2"`

	// Trial imitation (card #132, off by default; ra7van-trial): the six Razvan houses of the organizers' trial
	// games bid 283-1,300 ms before the end, the same moment for all six (the lead is drawn per round).
	BidLeadLoMs float64 `json:"BidLeadLoMs"`
	BidLeadHiMs float64 `json:"BidLeadHiMs"` // > 0: replaces SnipeMarginMs for the first bid of a round
	// Scrim imitation (card #143, off by default; ra7van-scrim): the tick-0 ladder's shortest tranche (0 = theirs,
	// max(LadderMinDuration, X/3)); the scrim S2 houses signed 6-11-tick opening contracts (trial: 14-21).
	OpeningDFloor int `json:"OpeningDFloor"`

	// v3 (card #144, file v3.go): their main 4fa67f4 and branch fix-meci15 62ad816. Every field keeps the v2
	// behaviour at its zero value; the ra7van-v3 / ra7van-v3-fix presets set theirs.
	ClockSyncV2              bool    `json:"ClockSyncV2"`              // server offset = lower envelope of a short linear fit (timing.py)
	ClockDriftV3             bool    `json:"ClockDriftV3"`             // fix: only an upward jump restarts the fit; send earlier by the drift uncertainty
	AdaptiveMargin           bool    `json:"AdaptiveMargin"`           // send lead = srtt + k x rttvar + reserve (RFC 6298 style, k = 1)
	BargainBids              bool    `json:"BargainBids"`              // with no store held, a store patience skips gets a small cap
	BargainFrac              float64 `json:"BargainFrac"`              // bargain cap = this x the normal cash cap x min(1, ratio)
	BargainMinRatio          float64 `json:"BargainMinRatio"`          // never below this value ratio
	OpeningCashFloorDuration int     `json:"OpeningCashFloorDuration"` // > 0: floor of the cash-limited opening's contract length
	PriceHoldTicks           float64 `json:"PriceHoldTicks"`           // > 0: hold the price if the MPC gain < this x one tick's profit
	ReserveV2                bool    `json:"ReserveV2"`                // fix: reserve = 6 ticks of realistic demand, at most 20 % of b0
	BigStoreBudget           bool    `json:"BigStoreBudget"`           // fix: keep money for a top store (2+ zones or crowd percentile >= 0.8)
	AmountV2                 bool    `json:"AmountV2"`                 // fix: snipe amount = visible high x (1 + learned late-raise markup)
	RatingContest            bool    `json:"RatingContest"`            // fix: early undercut in crowded zones, never above avg while rated lower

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

		UrgentAfterProgress: 99, WeakCashWeight: 1.0, RivalPriorFrac: 0.6, ShareExponent: 1.0, ContestedTicks: 8,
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

	// ra7van-v2 (card #118): their HEAD 4847a8f with its default config (deed88b's tuning; their README: "the
	// default config is the one chosen by tuning, no --config needed"). Counter-strategies, valuation v2,
	// queue-aware supply, every threshold relative to the starting cash, the rival bid model on.
	presetV2 = `{"ReserveMinFrac": 0.06, "ReserveMaxFrac": 0.35, "UrgentAfterProgress": 0.4, "RivalBidModel": true,
		"ArbitrageStrength": 0.8, "PatienceBonus": 0.5, "SmartAmount": true, "RivalPriorFrac": 0.6, "DenialWeight": 0.3,
		"WeakCashWeight": 0.85, "ValuationV2": true, "ShareExponent": 0.5, "ShelfCapValue": true,
		"SupplierPremiumFrac": 0.04, "MinCashReserveFrac": 0.02, "QueueAwareSupply": true, "ContestedTicks": 8,
		"EndgameFrac": 0.05, "CodeV2": true}`
	// ra7van-v2-cur: v2 with their previous valuation (configs/trial_cur.json, one of the configs they ran on the
	// organizers' trial server): equal zone split, no shelf cap, no queue-aware supply.
	presetV2Cur = `{"ValuationV2": false, "ShareExponent": 1.0, "ShelfCapValue": false, "QueueAwareSupply": false}`
	// ra7van-trial (card #132): v2 as the six "Team C" houses played it on the organizers' trial server
	// (team/reports/trial/zoo.md): first bids 283-1,300 ms before the end, shared by the six seats. The caps
	// (0.55 x 65,000 = 35,750 on store 1) and the late start (no bid before ~round 15) are v2's own.
	presetTrial = `{"BidLeadLoMs": 283, "BidLeadHiMs": 1300}`
	// ra7van-v3 (card #144): their main 4fa67f4 (2026-12-05 20:45Z) with its default config (configs/safe_new.json
	// = {}): v2 + clock_sync_v2, adaptive_margin, bargain_bids, opening_cash_floor_duration 6, price_hold_ticks 0.5.
	// Their adaptive_budget, two_shot, rating_floor and multizone_priority are off by default (their 6 Dec test:
	// adaptive budget spent 84-88k for a lower score, the rating floor priced 29-34 instead of ~43): not ported.
	presetV3 = `{"ClockSyncV2": true, "AdaptiveMargin": true, "BargainBids": true, "BargainFrac": 0.35,
		"BargainMinRatio": 0.4, "OpeningCashFloorDuration": 6, "PriceHoldTicks": 0.5}`
	// ra7van-v3-fix: + branch fix-meci15 62ad816 with configs/fix_all.json (their game-15 fixes; sse_refresh has no
	// effect in the sim, friendly_teams is for their own practice games and empty in competition).
	presetV3Fix = `{"ClockDriftV3": true, "AmountV2": true, "ReserveV2": true, "BigStoreBudget": true, "RatingContest": true}`
	// ra7van-scrim (card #143): Razvan Nord / Sud of the scrimmage "Scouting #2" (card #136, scout2.md 2.4): the
	// same code with a newer auction setup: bidding from r6 / r9 of 26 (trial: after ~40 %), bids 1.0-1.4 s before
	// the end, a tick-0 ladder of 6-11 ticks. Its caps (37,172 on store 1 = 0.57 x the 65,000 free; 55,816 = all
	// of the free cash on store 2) are v2's own budget once it bids early enough to still have that cash.
	presetScrim = `{"BidLeadLoMs": 1000, "BidLeadHiMs": 1400, "PatienceBonus": 0.15, "OpeningDFloor": 6}`
)

func init() {
	register("ra7van")
	register("ra7van-r2", presetR2)
	register("ra7van-share45", presetShareLo)
	register("ra7van-share65", presetShareHi)
	register("ra7van-snipe150", presetSnipe150)
	register("ra7van-snipe400", presetSnipe400)
	register("ra7van-aggr", presetAggr)
	register("ra7van-v2", presetV2)
	register("ra7van-v2-cur", presetV2, presetV2Cur)
	register("ra7van-trial", presetV2, presetTrial)
	register("ra7van-v3", presetV2, presetV3)
	register("ra7van-v3-fix", presetV2, presetV3, presetV3Fix)
	register("ra7van-scrim", presetV2, presetScrim)
}

func register(name string, presets ...string) {
	core.Register(name, func(raw json.RawMessage, seed int64) (core.Strategy, error) {
		p := DefaultParams()
		for _, preset := range presets {
			if err := decode(json.RawMessage(preset), &p); err != nil {
				return nil, err
			}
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
