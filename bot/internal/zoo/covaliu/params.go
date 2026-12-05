// Package covaliu is a port of team covaliu's Spice Rush bot (github.com/CovaliuMihai-Sarmis/hackitall,
// spicebot/, the code their live binary runs: cmd/bot -> internal/live -> internal/strat) to our core interface, as
// a zoo opponent. Ported from d9ff9a4 (card #75), brought to 8a00ea1 (#75), then to their HEAD 13e49ff (2026-12-05
// 11:13Z, card #89). What their live bot runs changed twice after 8a00ea1:
//   - d893444: DefaultConfig gains ContestAfterStuck, SplitOrders and CashShadow 1 (strat/brain.go:104-111 @13e49ff);
//   - d893444: the live runner fills WeakTeams during the auction (live/auction.go:36-40, 432-470 @13e49ff): a team
//     that took a lead > 2 s before a deadline and never in the last second is "weak", so Neighbor (ON since
//     12c906d, gated by NeighborMin 2) acts from round 1. Ported as LiveWeak (not their name).
//
// Brought to their HEAD c4d3c06 (2026-12-05 15:09 local, card #103): DefaultAuctionOpts now adds NoTokenBid (f7e44c7,
// 14:03) and InferWeak (418e9ed, 14:47); new OFF knobs TokenSecondOnly/TokenMinQ (9ace7a6), HardScarce* (0b07128),
// EndKappa/NoLateSubmit/HarvestLast (349f509; HarvestLast is not ported: OFF and in no archetype of theirs). Their
// live ZONE_PARALLEL path (349f509, c4d3c06) only acts when the organizers run parallel rounds; our sim runs them
// sequentially, so it is not ported. Report: team/reports/2026-12-05-rival-covaliu-v3.md.
//
// At 13e49ff, DefaultAuctionOpts had not changed (strat/auction.go:94-102 @13e49ff). Their fix "live bot ignored auction knobs
// from --cfg" (0387257) only matters when a knob is set: since then config.local.json / --cfg can switch any
// AuctionOpts knob on Sunday without a new build. Analysis: team/reports/2026-12-05-rival-covaliu-v2.md (#89) on top
// of team/reports/2026-12-05-rival-covaliu.md (#75).
//
// Registered names:
//   - covaliu:         their DefaultConfig + DefaultAuctionOpts + live runner at c4d3c06 (what `spicebot --loop` runs:
//     playbook/enabled.json is [], ZIUA_CONCURSULUI.md:44);
//   - covaliu-13e4:    the same at 13e49ff (the `covaliu` of card #89: token bids, no InferWeak);
//   - covaliu-8a00:    the same at 8a00ea1 (the old `covaliu`, card #75);
//   - covaliu-d9ff:    the same at d9ff9a4 (no supplier premium, no Neighbor);
//   - covaliu-agg / covaliu-cons: covaliu + playbook/aggressive_auction.json / conservative_auction.json;
//   - knob variants, each one of their OFF knobs as their own A/B queue or archetype sets it (cmd/sim/main.go,
//     tuning/ab/queue-c3.sh @13e49ff): covaliu-notoken (NoTokenBid, their A/B "tokenbid" wins 3/3 cells),
//     covaliu-open (OpenOnly), covaliu-opentok (OpenOnly + NoTokenBid, "the likely Sunday combo", RESEARCH.md),
//     covaliu-zone (ZonePlan 0.3, A/B "zoneplan"), covaliu-maxwant (archetype eOneStore), covaliu-late (eLateOnly).
//
// Params (JSON, unknown fields refused) use their Config / AuctionOpts field names, so their playbook files and A/B
// configs load as they are, plus the live-runner timing knobs, LiveWeak, and two perturbation knobs (TokenFrac,
// LeadShiftMs) that are not theirs: they exist so a lineup can test perturbed copies (covaliu@bot/params/zoo/x.json).
// TokenFrac 0 behaves like their NoTokenBid.
package covaliu

import (
	"encoding/json"
	"strings"

	"hackitall/bot/internal/core"
)

// Params = their strat.Config (strat/brain.go:11-85) + strat.AuctionOpts (strat/auction.go:12-90 @13e49ff) + live timing.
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

	// supplier queue knobs (PremiumK/Contest* ON since aa1e104, ContestAfterStuck/SplitOrders since d893444)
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

	// playing-phase levers (349f509, OFF): EndKappa caps the rating horizon near the end; NoLateSubmit never submits at T-1
	EndKappa     float64 `json:"EndKappa"`
	NoLateSubmit bool    `json:"NoLateSubmit"`

	// testing / experiments (OFF in their DefaultConfig, but CashShadow 1 since d893444)
	FixedPrice int64   `json:"FixedPrice"`
	NoT1Fix    bool    `json:"NoT1Fix"`
	PredTicks  int64   `json:"PredTicks"`
	PredFrac   float64 `json:"PredFrac"`
	CashShadow float64 `json:"CashShadow"`
	CapBound   bool    `json:"CapBound"`

	// AuctionOpts (DefaultAuctionOpts, strat/auction.go:94-102 @13e49ff: ExactCap, ExactFailsafe, GuarFrac 1, Jitter 37, Neighbor, NeighborMin 2)
	ExactCap      bool    `json:"ExactCap"`
	ExactFailsafe bool    `json:"ExactFailsafe"`
	GuarFrac      float64 `json:"GuarFrac"`
	Jitter        int64   `json:"Jitter"`
	JitterSkip    bool    `json:"JitterSkip"`
	SoldOnly      bool    `json:"SoldOnly"`
	Neighbor      bool    `json:"Neighbor"`
	WeakW         float64 `json:"WeakW"`
	NeighborMin   int     `json:"NeighborMin"` // 8a00ea1: Neighbor only once weak teams own >= this many stores

	// AuctionOpts knobs, all OFF in DefaultAuctionOpts at 13e49ff (strat/auction.go:28-89 @13e49ff).
	NoTokenBid       bool    `json:"NoTokenBid"`       // no token bid on a skipped store (returns 0)
	Monopoly         float64 `json:"Monopoly"`         // value bonus for a store in a zone where we own one
	AdaptivePatience bool    `json:"AdaptivePatience"` // selective field -> no tokens, share x PatienceShare
	PatienceMin      int     `json:"PatienceMin"`
	PatienceU        float64 `json:"PatienceU"`
	PatienceP        float64 `json:"PatienceP"`
	PatienceShare    float64 `json:"PatienceShare"`
	OpenOnly         bool    `json:"OpenOnly"`    // bid once when the round opens, never snipe (live/auction.go:359-399)
	InferWeak        bool    `json:"InferWeak"`   // weak = spending like the reference bot (0.3 x balance or 1)
	ExpectSold       bool    `json:"ExpectSold"`  // unsold-yet stores weigh their observed chance of selling
	ExpectPrior      float64 `json:"ExpectPrior"` // virtual sales per half (0 = 3)
	MaxWant          int     `json:"MaxWant"`     // want at most this many stores
	LateOnly         float64 `json:"LateOnly"`    // no bids (but the failsafe) while rounds left > LateOnly x stores
	MultiZone        float64 `json:"MultiZone"`   // value x (1 + MultiZone) for a store in 2+ zones
	ZonePlan         float64 `json:"ZonePlan"`    // last slot reserved for a rival-free zone of ours (auction_plan.go)
	ZonePlanSkip     float64 `json:"ZonePlanSkip"`

	// c4d3c06 knobs, OFF in DefaultAuctionOpts (strat/auction.go:85-98 @c4d3c06).
	TokenSecondOnly  bool    `json:"TokenSecondOnly"`  // token bids only once we own a store
	TokenMinQ        float64 `json:"TokenMinQ"`        // no token on a store worth < TokenMinQ x the mean
	HardScarceK      float64 `json:"HardScarceK"`      // kappa threshold for the harder scarce profile (0 = off)
	HardShareBase    float64 `json:"HardShareBase"`    // 0 = 0.5
	HardShareHi      float64 `json:"HardShareHi"`      // 0 = 0.65
	HardAlpha        float64 `json:"HardAlpha"`        // 0 = 0.9
	HardFailsafeFrac float64 `json:"HardFailsafeFrac"` // 0 = 0.35

	// LiveWeak (not their name): the live runner's in-auction weak-team detection (d893444, live/auction.go:432-470
	// @13e49ff) fills the view's WeakTeams. ON at 13e49ff; their intel would override it from round 2, never here.
	LiveWeak bool `json:"LiveWeak"`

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

// DefaultParams is their DefaultConfig (strat/brain.go:87-113 @13e49ff) + DefaultAuctionOpts (strat/auction.go:94-102
// @13e49ff, unchanged since 8a00ea1) + live defaults (LiveWeak since d893444).
func DefaultParams() Params {
	return Params{
		RatingHorizon: 55, RatingWeight: 3.08, PriorAvgFrac: 0.39, EMA: 0.36,
		FlowMult: 1.03, BufferTicks: 0.39, MinContractQty: 6, MinQtyFrac: 0.12, CashReserve: 500,
		StuckTicks: 3, MinDur: 5, SupplierSafety: 0.05, EndAtTPlus1: true,
		AuctionReserve: 12000, ShareBase: 1.15, ShareLo: 0.21, ShareHi: 1.0, Alpha: 0.75, SkipQuantile: 0.84,
		FailsafeFrac: 0.26, ScarceRatio: 1.03, ScarceSkip: 0.0, ScarceShareBase: 0.375, ScarceShareHi: 0.49,
		FailsafeMargin: 2, FailsafeKeep: 3000,
		PremiumK: 1, ContestUtil: 0.7, ContestTicks: 3, // aa1e104: +1 over list on contested drills and at ticks 0-2
		ContestAfterStuck: true, SplitOrders: true, // d893444 (A/B "supplyall")
		CashShadow: 1, // d893444 (A/B "cashshadow": neutral, insurance after an expensive auction)

		ExactCap: true, ExactFailsafe: true, GuarFrac: 1, Jitter: 37,
		Neighbor: true, NeighborMin: 2, // 12c906d
		LiveWeak:   true, // d893444
		NoTokenBid: true, // f7e44c7 (A/B tokenbid >= default 6/6)
		InferWeak:  true, // 418e9ed (A/B inferweak-r1: default/weak 5.65 -> 4.66)

		SafetyMs: 50, SafetyMinMs: 25, SafetyMaxMs: 600, SafetyUpMs: 60, SafetyDownMs: 8,
		CoarseExtraMs: 40, CriticalExtraMs: 120, DefaultRTTMs: 60, PollMs: 250, Probe: true, SureWinAtOpen: true,

		TokenFrac: 0.05,
	}
}

// Presets: their spicebot/playbook/*.json, verbatim.
const (
	presetAggressive   = `{"ShareBase": 1.45, "ShareHi": 1.0, "Alpha": 0.9, "SkipQuantile": 0.7, "FailsafeFrac": 0.35, "ScarceShareBase": 0.5, "ScarceShareHi": 0.65}`
	presetConservative = `{"ShareBase": 0.9, "ShareLo": 0.15, "Alpha": 0.6, "SkipQuantile": 0.9, "ScarceShareBase": 0.3, "ScarceShareHi": 0.4}`
	// Their defaults at 13e49ff (2026-12-05 11:13Z), before f7e44c7 and 418e9ed: card #89's `covaliu`.
	preset13e4 = `{"NoTokenBid": false, "InferWeak": false}`
	// Their defaults at 8a00ea1 (2026-12-05 10:22Z), before d893444: card #75's `covaliu`.
	preset8a00 = `{"ContestAfterStuck": false, "SplitOrders": false, "CashShadow": 0, "LiveWeak": false, "NoTokenBid": false, "InferWeak": false}`
	// Their defaults at d9ff9a4 (2026-12-05 09:18Z), before aa1e104 and 12c906d.
	presetD9ff = `{"PremiumK": 0, "ContestUtil": 0, "ContestTicks": 0, "Neighbor": false, "NeighborMin": 0,
		"ContestAfterStuck": false, "SplitOrders": false, "CashShadow": 0, "LiveWeak": false, "NoTokenBid": false, "InferWeak": false}`

	// Knob variants as their own A/B queues and archetypes set them at 13e49ff (tuning/ab/queue-c3.sh:9-12 and
	// cmd/sim/main.go:86-87: eOneStore, eLateOnly), kept on the 13e49ff base so card #89's numbers still apply.
	presetNoToken = `{"NoTokenBid": true, "InferWeak": false}`
	presetOpen    = `{"OpenOnly": true, "NoTokenBid": false, "InferWeak": false}`
	presetOpenTok = `{"OpenOnly": true, "NoTokenBid": true, "InferWeak": false}`
	presetZone    = `{"ZonePlan": 0.3, "NoTokenBid": false, "InferWeak": false}`
	presetMaxWant = `{"MaxWant": 1, "SkipQuantile": 0.9, "NoTokenBid": true, "Alpha": 1.0, "InferWeak": false}`
	presetLate    = `{"LateOnly": 0.3, "NoTokenBid": true, "InferWeak": false}`

	// c4d3c06: knob variants on the new default, and the strongest archetypes of their simulator
	// (BOTI.md, 14:45: eConserv rank 5.71, eAggr 5.73, eOpenGreedy 6.00, eSniperMax 6.16 of 54; their default ~10-11).
	// covaliu-agg / covaliu-cons above are eAggr / eConserv (same JSON) on today's base.
	presetOpenNew   = `{"OpenOnly": true}`                                                               // queue-c4 "opentok on new default"
	presetHard      = `{"HardScarceK": 1.2}`                                                             // eScAggr; ed235f0: default map 11.04 -> 4.01
	presetSniperMax = `{"Alpha": 1.0, "ShareBase": 2.0, "ShareHi": 1.0, "NoTokenBid": true}`             // eSniperMax
	presetOpenGrdy  = `{"RatingWeight": 0.3, "Alpha": 1, "NoTokenBid": true, "OpenOnly": true}`          // eOpenGreedy (early = bids at open)
	presetTwoFast   = `{"SkipQuantile": 0, "ScarceShareBase": 0.7, "ScarceShareHi": 0.9, "Alpha": 0.95}` // eTwoFast
)

func init() {
	register("covaliu", "")
	register("covaliu-13e4", preset13e4)
	register("covaliu-8a00", preset8a00)
	register("covaliu-d9ff", presetD9ff)
	register("covaliu-agg", presetAggressive)
	register("covaliu-cons", presetConservative)
	register("covaliu-notoken", presetNoToken)
	register("covaliu-open", presetOpen)
	register("covaliu-opentok", presetOpenTok)
	register("covaliu-zone", presetZone)
	register("covaliu-maxwant", presetMaxWant)
	register("covaliu-late", presetLate)
	register("covaliu-open2", presetOpenNew)
	register("covaliu-hard", presetHard)
	register("covaliu-snipermax", presetSniperMax)
	register("covaliu-opengreedy", presetOpenGrdy)
	register("covaliu-twofast", presetTwoFast)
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
