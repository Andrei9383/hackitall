// Package covaliu is a port of team covaliu's Spice Rush bot (github.com/CovaliuMihai-Sarmis/hackitall,
// spicebot/, the code their live binary runs: cmd/bot -> internal/live -> internal/strat) to our core interface, as
// a zoo opponent. Ported from d9ff9a4, then brought to their HEAD 8a00ea1 (2026-12-05 10:22Z): the only changes to
// what their live bot runs are the +1 supplier premium (aa1e104) and Neighbor gated by NeighborMin 2 (12c906d),
// which is inert until weak teams are known (from between-round intel, never in round 1). Analysis and every
// approximation: team/reports/2026-12-05-rival-covaliu.md.
//
// Four registered names:
//   - covaliu:      their DefaultConfig + DefaultAuctionOpts + live timing defaults at 8a00ea1 (what
//     `spicebot --loop` runs: playbook/enabled.json is [], so their between-round intel never changes the config);
//   - covaliu-d9ff: the same at d9ff9a4 (no supplier premium, no Neighbor);
//   - covaliu-agg:  covaliu + playbook/aggressive_auction.json;
//   - covaliu-cons: covaliu + playbook/conservative_auction.json.
//
// Params (JSON, unknown fields refused) use their Config / AuctionOpts field names, so their playbook files load
// as they are, plus the live-runner timing knobs and two perturbation knobs (TokenFrac, LeadShiftMs) that are
// not theirs: they exist so a lineup can test perturbed copies (covaliu@bot/params/zoo/x.json). TokenFrac 0 is
// their AuctionOpts.NoTokenBid (OFF at 8a00ea1).
package covaliu

import (
	"encoding/json"
	"strings"

	"hackitall/bot/internal/core"
)

// Params = their strat.Config (brain.go:11-85) + strat.AuctionOpts (auction.go:12-34) + live timing.
type Params struct {
	// pricing
	RatingHorizon float64 `json:"RatingHorizon"`
	RatingWeight  float64 `json:"RatingWeight"`
	PriorAvgFrac  float64 `json:"PriorAvgFrac"`
	EMA           float64 `json:"EMA"`

	// supply
	FlowMult       float64 `json:"FlowMult"`
	BufferTicks    float64 `json:"BufferTicks"`
	MinContractQty int     `json:"MinContractQty"`
	MinQtyFrac     float64 `json:"MinQtyFrac"`
	CashReserve    int64   `json:"CashReserve"`
	StuckTicks     int64   `json:"StuckTicks"`
	MinDur         int     `json:"MinDur"`
	SupplierSafety float64 `json:"SupplierSafety"`
	EndAtTPlus1    bool    `json:"EndAtTPlus1"`

	// supplier queue knobs (all OFF in their DefaultConfig)
	ContestUtil       float64 `json:"ContestUtil"`
	ContestTicks      int64   `json:"ContestTicks"`
	ContestShortDur   int64   `json:"ContestShortDur"`
	ContestAfterStuck bool    `json:"ContestAfterStuck"`
	PremiumK          int64   `json:"PremiumK"`
	Chunks            int     `json:"Chunks"`
	SplitOrders       bool    `json:"SplitOrders"`
	CancelDoomed      bool    `json:"CancelDoomed"`
	DoomFrac          float64 `json:"DoomFrac"`
	RenewK            int64   `json:"RenewK"`
	RenewEsc          bool    `json:"RenewEsc"`

	// auction
	AuctionReserve  int64   `json:"AuctionReserve"`
	ShareBase       float64 `json:"ShareBase"`
	ShareLo         float64 `json:"ShareLo"`
	ShareHi         float64 `json:"ShareHi"`
	Alpha           float64 `json:"Alpha"`
	SkipQuantile    float64 `json:"SkipQuantile"`
	ScarceRatio     float64 `json:"ScarceRatio"`
	ScarceSkip      float64 `json:"ScarceSkip"`
	ScarceShareBase float64 `json:"ScarceShareBase"`
	ScarceShareHi   float64 `json:"ScarceShareHi"`
	FailsafeFrac    float64 `json:"FailsafeFrac"`
	FailsafeMargin  int     `json:"FailsafeMargin"`
	FailsafeKeep    int64   `json:"FailsafeKeep"`

	// testing / experiments (all OFF in their DefaultConfig)
	FixedPrice int64   `json:"FixedPrice"`
	NoT1Fix    bool    `json:"NoT1Fix"`
	PredTicks  int64   `json:"PredTicks"`
	PredFrac   float64 `json:"PredFrac"`
	CashShadow float64 `json:"CashShadow"`
	CapBound   bool    `json:"CapBound"`

	// AuctionOpts (DefaultAuctionOpts, auction.go:43: ExactCap, ExactFailsafe, GuarFrac 1, Jitter 37)
	ExactCap      bool    `json:"ExactCap"`
	ExactFailsafe bool    `json:"ExactFailsafe"`
	GuarFrac      float64 `json:"GuarFrac"`
	Jitter        int64   `json:"Jitter"`
	JitterSkip    bool    `json:"JitterSkip"`
	SoldOnly      bool    `json:"SoldOnly"`
	Neighbor      bool    `json:"Neighbor"`
	WeakW         float64 `json:"WeakW"`
	NeighborMin   int     `json:"NeighborMin"` // 8a00ea1: Neighbor only once weak teams own >= this many stores

	// Live timing (live/auction.go, cmd/bot/main.go:41, api/client.go:41-58).
	SafetyMs        float64 `json:"SafetyMs"`        // initial snipe safety margin (--safety-ms, default 50)
	SafetyMinMs     float64 `json:"SafetyMinMs"`     // floor of the adaptation (25)
	SafetyMaxMs     float64 `json:"SafetyMaxMs"`     // ceiling (600)
	SafetyUpMs      float64 `json:"SafetyUpMs"`      // + on ROUND_EXPIRED / ROUND_CLOSED / NO_OPEN_ROUND (60)
	SafetyDownMs    float64 `json:"SafetyDownMs"`    // - on a refused deadline probe or STORE_LIMIT_REACHED (8)
	CoarseExtraMs   float64 `json:"CoarseExtraMs"`   // + lead while the clock offset is coarse (40)
	CriticalExtraMs float64 `json:"CriticalExtraMs"` // + lead with no store and <= 4 stores left (120)
	DefaultRTTMs    float64 `json:"DefaultRTTMs"`    // RTT before any measurement (60)
	PollMs          float64 `json:"PollMs"`          // server poll interval assumed for the coarse offset (250)
	Probe           bool    `json:"Probe"`           // equal-bid deadline probe when not bidding (true)
	SureWinAtOpen   bool    `json:"SureWinAtOpen"`   // send a sure-win bid at round open (true)

	// Perturbation knobs (not theirs; defaults reproduce their code exactly).
	TokenFrac   float64 `json:"TokenFrac"`   // share of spend in a skipped-store token bid (their literal 0.05)
	LeadShiftMs float64 `json:"LeadShiftMs"` // added to the snipe lead: > 0 fires earlier, < 0 later
}

// DefaultParams is their DefaultConfig (brain.go:87-105 at 8a00ea1) + DefaultAuctionOpts (auction.go:70-78 at
// 8a00ea1) + live defaults.
func DefaultParams() Params {
	return Params{
		RatingHorizon: 55, RatingWeight: 3.08, PriorAvgFrac: 0.39, EMA: 0.36,
		FlowMult: 1.03, BufferTicks: 0.39, MinContractQty: 6, MinQtyFrac: 0.12, CashReserve: 500,
		StuckTicks: 3, MinDur: 5, SupplierSafety: 0.05, EndAtTPlus1: true,
		AuctionReserve: 12000, ShareBase: 1.15, ShareLo: 0.21, ShareHi: 1.0, Alpha: 0.75, SkipQuantile: 0.84,
		FailsafeFrac: 0.26, ScarceRatio: 1.03, ScarceSkip: 0.0, ScarceShareBase: 0.375, ScarceShareHi: 0.49,
		FailsafeMargin: 2, FailsafeKeep: 3000,
		PremiumK: 1, ContestUtil: 0.7, ContestTicks: 3, // aa1e104: +1 over list on contested drills and at ticks 0-2

		ExactCap: true, ExactFailsafe: true, GuarFrac: 1, Jitter: 37,
		Neighbor: true, NeighborMin: 2, // 12c906d

		SafetyMs: 50, SafetyMinMs: 25, SafetyMaxMs: 600, SafetyUpMs: 60, SafetyDownMs: 8,
		CoarseExtraMs: 40, CriticalExtraMs: 120, DefaultRTTMs: 60, PollMs: 250, Probe: true, SureWinAtOpen: true,

		TokenFrac: 0.05,
	}
}

// Presets: their spicebot/playbook/*.json, verbatim.
const (
	presetAggressive   = `{"ShareBase": 1.45, "ShareHi": 1.0, "Alpha": 0.9, "SkipQuantile": 0.7, "FailsafeFrac": 0.35, "ScarceShareBase": 0.5, "ScarceShareHi": 0.65}`
	presetConservative = `{"ShareBase": 0.9, "ShareLo": 0.15, "Alpha": 0.6, "SkipQuantile": 0.9, "ScarceShareBase": 0.3, "ScarceShareHi": 0.4}`
	// Their defaults at d9ff9a4 (2026-12-05 09:18Z), before aa1e104 and 12c906d.
	presetD9ff = `{"PremiumK": 0, "ContestUtil": 0, "ContestTicks": 0, "Neighbor": false, "NeighborMin": 0}`
)

func init() {
	register("covaliu", "")
	register("covaliu-d9ff", presetD9ff)
	register("covaliu-agg", presetAggressive)
	register("covaliu-cons", presetConservative)
}

func register(name, preset string) {
	core.Register(name, func(raw json.RawMessage, seed int64) (core.Strategy, error) {
		p := DefaultParams()
		if preset != "" {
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
