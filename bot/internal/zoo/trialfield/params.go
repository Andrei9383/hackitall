// Package trialfield imitates the houses seen on the organizers' TRIAL server on 2026-12-05 (games G2 on map
// t40a and G3 on map t40c: 20 houses, 500 ticks, max 2 stores), from the measurements of card #127
// (team/reports/trial/2026-12-05-trial-profiles.md, profiles.json, game{2,3}-profile.json) and the raw admin
// exports (auction bids with ms timestamps, contracts, price changes, sales). Card #132.
//
// None of these teams' code is known: every family is a set of rules written to reproduce what was measured
// (who bids on which stores, how much, how many ms before the deadline, whether it answers an outbid; contract
// durations, quantities, premiums, cadence, cancels and end-of-game trimming; tick-0 price, the price level over
// the game as a multiple of the cheapest drill, how often it changes). Every behaviour is a Params field with
// the measured value as its default, so perturbed copies are one JSON file away
// (league --lineup trial-diana@bot/params/zoo/x.json:2).
//
// Registered names (team/reports/trial/zoo.md has the fidelity table):
//   - trial-ph-bench    ph0en1x id 8 "benchmark_ph0en1x" (2nd G2, 1st G3): one bid of 0.8 x (balance - 12,000) =
//     70,400 on THE top-population store ~190-270 ms before the end, a cheap second store in the last 3 rounds;
//     32-tick contracts cut to what the cash pays for (the measured 3-4-tick start, 32 ticks from ~t80), never
//     trimmed at the end; ceil(R) at tick 0, then ~1.8 x cheapest rising to ~2.3 x.
//   - trial-ph-sniper   ph0en1x id 7 (1st G2): a pop-rank 4-7 store sniped at 0.55 x balance 23-28 ms before the end.
//   - trial-ph-ladder   ph0en1x id 11: no bid before 40 % of the auction, then a top-10 store; qty-6 30-tick
//     contracts at list + 3, about one per tick; ceil(R) + 1 at tick 0 walked down 1 per tick.
//   - trial-ph-ladder43 ph0en1x id 12 (G3 only): the same from round 1, 43-tick contracts at list + 1.
//   - trial-ph-mid      ph0en1x id 9: cheap opening bids, a 0.6 x balance bid on a top-8 store; 23-tick contracts;
//     prices ~2.2 x cheapest (15-21 % over its zone).
//   - trial-ph-weak     ph0en1x id 10: bids from round 1 and escalates; one 18-tick qty-17 contract per store,
//     renewed on expiry: starved (stockouts on ~88 % of ticks), 17th / 18th.
//   - trial-diana       Team A 1/2: 1,000,000 at tick 0; first store 0.38-0.485 x balance 1-2.6 s before the end,
//     second store = balance - 12,000; 40- and 8-tick contracts cancelled at EndTick-1, last ones end at T+1.
//   - trial-regular     Team A 5/6: tick-0 price 3 x ceil(R) (= 9 x round(avg list) on the trial maps); small bids in most rounds 2-3 s
//     before the end, answers half of the outbids (x1.03), jumps to a value cap ~1 s before the end; 50-tick
//     contracts cancelled at EndTick-1, trimmed to end at T.
//   - trial-apex        Team A 3/4: 5,000 at round open, +500 per outbid; full-shelf 5-tick contracts it can
//     afford once; fixed price cheapest + 2. Loses money.
//   - trial-teamd       Team D 1 (4th/5th): bids only in the last ~30 % of the auction, one bid per round;
//     nothing at tick 0; 50-tick contracts cancelled at EndTick-1, trimmed to T; 1,000,000 until stocked.
//   - trial-teame       Team E 1 (15th): high x 1.06 then a jump to its cap; bids 2 on a round nobody bid on;
//     30-tick contracts on the 2nd-cheapest drill; price held near 0.525 R, rising late.
//   - trial-andrei / trial-moto2 / trial-moto1: the new families of the rival-hosted scrimmage "Scouting #1"
//     (card #134, profiles-scout1.json): Andrei's open ladder from round open on 2-zone stores only (answers to
//     ~0.82 x cash, 50-tick qty 9-15 ladder at list); Moto 2's late bids + a +1.3 % snipe ~70 ms before the end
//     (20-tick +3 contracts, never cancels); Moto 1's single 0.64 x cash jump (6- and 50-tick contracts).
//     Diana of that game runs Regular's code (tick-0 3 x ceil(R), trimmed to T): seat it as trial-regular.
//
// Approximations: the bots act on the simulator's Obs (no wall clock): "ms before the end" is aimed at with a
// timer at deadline - lead - RTT/2 (RTT measured from our own actions); randomness comes from the seed.
// Prices follow the measured per-decile price curve of the family (realised price / cheapest list price, mean
// of G2 and G3) plus the measured oscillation; they do not model each team's unknown pricing logic.
package trialfield

import (
	"encoding/json"
	"fmt"

	"hackitall/bot/internal/core"
	"hackitall/bot/internal/zoo/kit"
)

// Params of one house. Durations in ticks, times in ms, fractions of the current balance unless noted.
type Params struct {
	Family string `json:"Family"` // auction policy: bench sniper ladder mid weak diana regular apex teamd teame

	// ---- auction ----
	DefaultRTTMs float64 `json:"DefaultRTTMs"` // round trip before any measurement
	Rescue       bool    `json:"Rescue"`       // no store and <= 2 x maxStores + 2 rounds left: raise on the cheapest round (no DNQ in G2/G3)

	Reserve int64   `json:"Reserve"` // bench / ladder: first bid <= Alpha x (balance - Reserve)
	Alpha   float64 `json:"Alpha"`

	TargetRankLo  int     `json:"TargetRankLo"`  // first store: pop rank band (1 = most customers per store)
	TargetRankHi  int     `json:"TargetRankHi"`  //
	FallbackRank  int     `json:"FallbackRank"`  // first store, after FallbackProgress with none: pop rank <= this
	FallbackProg  float64 `json:"FallbackProg"`  //
	StartProgress float64 `json:"StartProgress"` // no first-store bid before this share of the rounds has closed

	FirstFracLo  float64 `json:"FirstFracLo"` // first-store cap, uniform per round
	FirstFracHi  float64 `json:"FirstFracHi"`
	BidPerPop    float64 `json:"BidPerPop"`    // ladder: first bid = BidPerPop x pop share (capped by Alpha x (balance - Reserve))
	SecondFracLo float64 `json:"SecondFracLo"` // second-store cap, uniform per round
	SecondFracHi float64 `json:"SecondFracHi"`
	SecondProg   float64 `json:"SecondProg"`   // second store: no bid before this share of the rounds
	SecondLate   int     `json:"SecondLate"`   // bench: second store only when rounds left (this one included) <= this
	SecondRank   int     `json:"SecondRank"`   // second store: pop rank <= this (0 = any)
	SecondLastFr float64 `json:"SecondLastFr"` // mid: with <= LastRounds rounds left, a final second-store bid of this share
	LastRounds   int     `json:"LastRounds"`

	LeadLoMs       float64 `json:"LeadLoMs"` // the decisive (first-store) bid lands this many ms before the deadline
	LeadHiMs       float64 `json:"LeadHiMs"`
	SecondLeadLoMs float64 `json:"SecondLeadLoMs"` // second-store / later bids
	SecondLeadHiMs float64 `json:"SecondLeadHiMs"`
	OpenLeadLoMs   float64 `json:"OpenLeadLoMs"` // opening bids
	OpenLeadHiMs   float64 `json:"OpenLeadHiMs"`
	MidLeadLoMs    float64 `json:"MidLeadLoMs"` // weak: the middle step
	MidLeadHiMs    float64 `json:"MidLeadHiMs"`
	OpenProb       float64 `json:"OpenProb"`      // chance of an opening bid in a round it targets
	OpenFrac       float64 `json:"OpenFrac"`      // opening bid as a share of the round's cap
	OpenFracLo     float64 `json:"OpenFracLo"`    // mid, second store: opening bid share of the balance, uniform
	OpenFracHi     float64 `json:"OpenFracHi"`    //
	RaiseMult      float64 `json:"RaiseMult"`     // answer to an outbid: high x RaiseMult (capped; 0 = the cap itself)
	RaiseMult2     float64 `json:"RaiseMult2"`    // mid: the same for the second store
	RaiseAdd       int64   `json:"RaiseAdd"`      // ... or high + RaiseAdd (apex)
	AnswerProb     float64 `json:"AnswerProb"`    // chance it answers an outbid
	AnswerLoMs     float64 `json:"AnswerLoMs"`    // delay of the answer after it sees the outbid
	AnswerHiMs     float64 `json:"AnswerHiMs"`    //
	AnswerMinLeft  float64 `json:"AnswerMinLeft"` // no answer with fewer ms left than this
	MinShelfFrac   float64 `json:"MinShelfFrac"`  // diana: only stores with shelf >= this x the largest shelf
	ValueMin       float64 `json:"ValueMin"`      // regular / teamd / teame: "good" store = pop share / max pop share >= this
	CapHi          float64 `json:"CapHi"`         // regular: cap = balance x CapHi x (1 - CapDecay x progress) x (CapBase + (1-CapBase) x value)
	CapDecay       float64 `json:"CapDecay"`
	CapBase        float64 `json:"CapBase"`
	KeepCash       int64   `json:"KeepCash"`      // diana: second store bid = balance - KeepCash
	OpenFixed      int64   `json:"OpenFixed"`     // apex: opening bid
	OpenDelayLoMs  float64 `json:"OpenDelayLoMs"` // apex: opening bid this long after the round opened
	OpenDelayHiMs  float64 `json:"OpenDelayHiMs"`
	SnipeMult      float64 `json:"SnipeMult"`    // > 0: the "final" step bids high x this when not leading (moto2: 1.013)
	TokenBid       int64   `json:"TokenBid"`     // teame: bid this on a round nobody bid on (0 = never)
	TokenLeadMs    float64 `json:"TokenLeadMs"`  // ... this many ms before the deadline
	TokenFrac      float64 `json:"TokenFrac"`    // teamd: token bid share of the balance on weak stores
	BargainBelow   float64 `json:"BargainBelow"` // teamd: a round whose high bid is under this share of the start cash
	BargainMult    float64 `json:"BargainMult"`  // ... gets high x this, any time in the auction
	WeakFrac       float64 `json:"WeakFrac"`     // teamd: bid on weak stores with <= LastRounds left (share of the start cash)

	// ---- pricing ----
	Tick0Mode   string    `json:"Tick0Mode"`  // ceilR | ceilR1 | shield | avg9 | fracR | cheapestAdd | curve
	Tick0Value  float64   `json:"Tick0Value"` // shield price, fracR fraction, cheapestAdd addend, avg9 multiplier
	Curve       []float64 `json:"Curve"`      // price / cheapest list price per tenth of the game (realised prices, G2/G3 mean)
	RatingGain  float64   `json:"RatingGain"` // + this many price units per rating point above RatingKnee
	RatingKnee  float64   `json:"RatingKnee"`
	OscProb     float64   `json:"OscProb"`     // chance per tick of a move off the curve
	OscAmp      int64     `json:"OscAmp"`      // ... by +-this
	WarmupStep  float64   `json:"WarmupStep"`  // max price drop per tick from the tick-0 price to the curve (0 = jump)
	WarmupNoise int64     `json:"WarmupNoise"` // +-noise on warm-up prices
	ShieldEmpty bool      `json:"ShieldEmpty"` // price ShieldPrice while the store is empty and nothing arrives next tick
	ShieldPrice int64     `json:"ShieldPrice"`
	ScarceBump  float64   `json:"ScarceBump"` // stock + next delivery < expected sales: price x (1 + this)
	FixedAdd    int64     `json:"FixedAdd"`   // apex: price = cheapest + FixedAdd, set once (FixedAdd > 0)

	// ---- supply ----
	SupplyMode    string  `json:"SupplyMode"`    // flow | apex
	Tick0Supply   bool    `json:"Tick0Supply"`   // sign at tick 0 (teamd: from tick 1)
	Tick0Dur      int     `json:"Tick0Dur"`      // tick-0 contracts (0 = as EarlyDur)
	Tick0Split    int     `json:"Tick0Split"`    // tick-0 order split over this many contracts / drills
	Tick0Premium  int64   `json:"Tick0Premium"`  //
	Tick0QtyMult  float64 `json:"Tick0QtyMult"`  // tick-0 qty = expected sales x this
	Tick0OneStore bool    `json:"Tick0OneStore"` // teame: the long tick-0 contract only on the first store
	EarlyUntil    int     `json:"EarlyUntil"`    // ticks < EarlyUntil sign EarlyDur
	EarlyDur      int     `json:"EarlyDur"`
	Durs          []int   `json:"Durs"`     // later contracts cycle through these (0 = the duration cap)
	Lead          int     `json:"Lead"`     // sign when the projected stock goes short within this many ticks
	Buffer        float64 `json:"Buffer"`   // need = expected sales x (1 + Buffer)
	QtyFixed      int     `json:"QtyFixed"` // every contract this qty (ladder, weak); 0 = the flow deficit
	QtyMin        int     `json:"QtyMin"`
	QtyMax        int     `json:"QtyMax"`        // 0 = shelf
	MaxSignsTick  int     `json:"MaxSignsTick"`  // per tick, house-wide (0 = no limit)
	MaxSignsStore int     `json:"MaxSignsStore"` // per tick and store
	OnePerStore   bool    `json:"OnePerStore"`   // weak: a store gets a new contract only when it has none live
	Premium       int64   `json:"Premium"`
	DrillRank     int     `json:"DrillRank"`     // 0 = cheapest drill with room, 1 = second cheapest...
	FreeMargin    float64 `json:"FreeMargin"`    // a drill counts as having room only past this share of its capacity (Used lags same-tick signings)
	Spread0       int     `json:"Spread0"`       // tick 0 (every drill looks empty): a random drill among this many from DrillRank
	CancelStuck   bool    `json:"CancelStuck"`   // a contract still queued a tick after signing is cancelled (80 % back), its drill avoided 3 ticks
	CancelLast    float64 `json:"CancelLast"`    // share of contracts cancelled at tick EndTick-1
	TrimEnd       int     `json:"TrimEnd"`       // -1 = never trim; else contracts end by T + TrimEnd (T = 10 x duration cap)
	KeepSupply    int64   `json:"KeepSupply"`    // cash never spent on contracts
	MinDur        int     `json:"MinDur"`        // short of cash, durations shrink to this before quantities do (a D-tick contract delivers D-1 times)
	OneStoreUntil int     `json:"OneStoreUntil"` // teamd: only the first store is supplied before this tick
	ApexEveryLo   int     `json:"ApexEveryLo"`   // apex: a full-shelf contract attempt every Lo..Hi ticks
	ApexEveryHi   int     `json:"ApexEveryHi"`
	ApexDur       int     `json:"ApexDur"`
}

// Measured price curves (realised revenue / units sold per tenth of the game, divided by the cheapest list price;
// mean of G2 and G3; arena/trial data, see the zoo report).
var (
	curveBench   = []float64{1.85, 1.77, 1.78, 1.84, 1.92, 1.98, 2.06, 2.19, 2.29, 2.33}
	curveSniper  = []float64{2.02, 2.00, 2.00, 2.00, 2.02, 2.03, 2.09, 2.12, 2.18, 2.23}
	curveLadder  = []float64{2.17, 1.95, 1.95, 1.97, 2.03, 2.03, 2.07, 2.07, 2.13, 2.24}
	curveLadder4 = []float64{1.99, 1.96, 1.94, 1.96, 2.01, 2.04, 2.06, 2.09, 2.12, 2.27}
	curveMid     = []float64{2.26, 2.22, 2.20, 2.19, 2.18, 2.18, 2.20, 2.19, 2.18, 2.19}
	curveWeak    = []float64{2.71, 2.57, 2.49, 2.42, 2.35, 2.35, 2.35, 2.33, 2.34, 2.35}
	curveDiana   = []float64{1.84, 1.68, 1.78, 1.88, 1.94, 2.02, 2.09, 2.21, 2.26, 2.31}
	curveRegular = []float64{1.90, 1.85, 1.85, 1.85, 1.86, 1.89, 2.08, 2.17, 2.23, 2.26}
	curveTeamD   = []float64{2.12, 2.00, 2.00, 2.00, 2.02, 2.03, 2.01, 2.12, 2.17, 2.23}
	curveTeamE   = []float64{1.86, 1.86, 1.88, 1.89, 1.92, 1.94, 1.97, 2.03, 2.14, 2.25}
	curveAndrei  = []float64{1.89, 1.92, 1.94, 1.97, 2.00, 2.03, 2.06, 2.08, 2.11, 2.17} // 34 from t25, +1 per ~93 ticks
	curveMoto    = []float64{2.11, 2.11, 2.11, 2.11, 2.11, 2.11, 2.11, 2.11, 2.11, 2.11} // 38 on cheapest 18
)

// base: what most families share (overridden per family below).
func base() Params {
	return Params{
		DefaultRTTMs: 60, Rescue: true, Reserve: 12_000, Alpha: 0.8,
		AnswerMinLeft: 60, OpenProb: 1, RaiseMult: 1.05, CapBase: 0.7,
		Tick0Mode: "curve", WarmupStep: 0, ShieldPrice: 1_000_000, ScarceBump: 0.15,
		SupplyMode: "flow", Tick0Supply: true, Tick0Split: 1, Tick0QtyMult: 1, Durs: []int{0}, Lead: 2,
		Buffer: 0.05, QtyMin: 1, MaxSignsStore: 2, TrimEnd: -1, KeepSupply: 500, MinDur: 3, FreeMargin: 0.1, Spread0: 3, CancelStuck: true,
	}
}

func preset(family string) (Params, error) {
	p := base()
	p.Family = family
	switch family {
	case "bench": // ph0en1x id 8, benchmark_ph0en1x: G1 3rd, G2 2nd, G3 1st
		p.TargetRankLo, p.TargetRankHi = 1, 1
		p.LeadLoMs, p.LeadHiMs = 186, 268
		p.SecondLate = 3
		p.SecondFracLo, p.SecondFracHi = 0.52, 0.55 // 15,560 / 16,020 of 29,600
		p.SecondLeadLoMs, p.SecondLeadHiMs = 186, 1063
		p.Tick0Mode = "ceilR"
		p.Curve = curveBench
		p.WarmupStep, p.WarmupNoise = 8, 4
		p.OscProb, p.OscAmp = 0.30, 1
		p.EarlyUntil, p.EarlyDur = 0, 0 // phase 1 (3-4-tick chunks to ~t80, growing to 32) is cash: fitCash shortens Durs to what the cash covers
		p.Durs = []int{32}
		p.Lead = 5 // re-up 3-7 ticks before cover ends
		p.Buffer = 0.10
	case "sniper": // ph0en1x id 7: G2 1st
		p.TargetRankLo, p.TargetRankHi = 4, 7
		p.FallbackRank, p.FallbackProg = 16, 0.5
		p.FirstFracLo, p.FirstFracHi = 0.55, 0.56 // 55,159 / 56,068
		p.LeadLoMs, p.LeadHiMs = 23, 28
		p.SecondProg, p.SecondRank = 0.7, 16
		p.SecondFracLo, p.SecondFracHi = 0.52, 0.82 // 22,723 of 43,932 / 36,841 of 44,841
		p.SecondLeadLoMs, p.SecondLeadHiMs = 69, 1031
		p.Tick0Mode = "ceilR"
		p.Curve = curveSniper
		p.WarmupStep, p.WarmupNoise = 10, 6
		p.OscProb, p.OscAmp = 0.15, 1
		p.EarlyUntil, p.EarlyDur = 0, 0
		p.Durs = []int{32}
		p.Lead = 7
		p.Buffer = 0.10
	case "ladder", "ladder43": // ph0en1x id 11 (G1 1st, G2 10th, G3 3rd) / id 12 (G3 6th)
		p.TargetRankLo, p.TargetRankHi = 1, 10
		p.FallbackRank, p.FallbackProg = 20, 0.6
		p.StartProgress = 0.4
		p.BidPerPop = 225 // 39,913 on 190 people, 64,417 on 285
		p.LeadLoMs, p.LeadHiMs = 149, 308
		p.SecondProg = 0.55
		p.SecondFracLo, p.SecondFracHi = 0.59, 0.61 // 35,785 of 60,087; 21,583 of 35,583
		p.SecondLeadLoMs, p.SecondLeadHiMs = 124, 1250
		p.Tick0Mode = "ceilR1"
		p.Curve = curveLadder
		p.WarmupStep = 1
		p.OscProb, p.OscAmp = 0.06, 1
		p.Durs = []int{30}
		p.QtyFixed = 6
		p.MaxSignsTick = 3 // 565-670 contracts, up to 3 a tick, qty 6 (12 = two at once)
		p.Premium = 3
		p.Lead = 6
		if family == "ladder43" {
			p.StartProgress = 0
			p.BidPerPop = 248 // 78,741 on 318 people
			p.Alpha = 0.9
			p.SecondFracLo, p.SecondFracHi = 0.62, 0.65 // 13,146-13,838 of 21,259
			p.Curve = curveLadder4
			p.Durs = []int{43}
			p.Premium = 1
		}
	case "mid": // ph0en1x id 9: G1 4th, G2 12th, G3 9th
		p.TargetRankLo, p.TargetRankHi = 1, 8
		p.FallbackRank, p.FallbackProg = 20, 0.5
		p.FirstFracLo, p.FirstFracHi = 0.59, 0.665 // 59,208 / 60,322; 66,451 lost
		p.LeadLoMs, p.LeadHiMs = 480, 870
		p.OpenProb, p.OpenFrac = 0.5, 0.55
		p.OpenLeadLoMs, p.OpenLeadHiMs = 1690, 2420
		p.RaiseMult, p.RaiseMult2, p.AnswerProb, p.AnswerLoMs, p.AnswerHiMs = 1.25, 1.06, 0.44, 200, 330
		p.SecondProg = 0.5
		p.SecondFracLo, p.SecondFracHi = 0.28, 0.32
		p.OpenFracLo, p.OpenFracHi = 0.07, 0.27 // 2.9-10.8k opening bids
		p.SecondRank = 30
		p.SecondLastFr, p.LastRounds = 0.535, 6 // 21,240 of 39,678 at 198 ms
		p.SecondLeadLoMs, p.SecondLeadHiMs = 190, 450
		p.Tick0Mode = "ceilR"
		p.Curve = curveMid
		p.WarmupStep, p.WarmupNoise = 8, 2
		p.OscProb, p.OscAmp = 0.27, 1
		p.Durs = []int{23}
		p.QtyMin, p.QtyMax = 19, 28 // qty med 19 / 28: a ladder of small 22-24-tick contracts
		p.Lead = 6
	case "weak": // ph0en1x id 10: G1 10th, G2 17th, G3 18th; starved
		p.FirstFracLo, p.FirstFracHi = 0.34, 0.36 // 24,260 / 34,639 caps
		p.SecondFracLo, p.SecondFracHi = 0.47, 0.51
		p.OpenLeadLoMs, p.OpenLeadHiMs = 1480, 1640
		p.MidLeadLoMs, p.MidLeadHiMs = 780, 1010
		p.LeadLoMs, p.LeadHiMs = 86, 450
		p.OpenFrac = 0.5
		p.Tick0Mode = "fracR"
		p.Tick0Value = 0.66 // 40-44 at R 62.6-68.6
		p.Curve = curveWeak
		p.OscProb, p.OscAmp = 0.43, 2
		p.Durs = []int{18}
		p.QtyFixed = 17
		p.OnePerStore = true
		p.Premium = 1
		p.Lead = 1
	case "diana": // Team A 1/2: 7th-12th
		p.MinShelfFrac = 0.7
		p.FirstFracLo, p.FirstFracHi = 0.38, 0.485
		p.KeepCash = 12_000
		p.LeadLoMs, p.LeadHiMs = 734, 2600
		p.RaiseMult, p.AnswerProb, p.AnswerLoMs, p.AnswerHiMs, p.AnswerMinLeft = 0, 0.25, 150, 400, 600
		p.Tick0Mode, p.Tick0Value = "shield", 1_000_000
		p.Curve = curveDiana
		p.OscProb, p.OscAmp = 0.30, 2
		p.Tick0Dur, p.Tick0Split, p.Tick0Premium = 3, 2, 1
		p.EarlyUntil, p.EarlyDur = 30, 3 // 67 of its 234 contracts are 3-tick (G3)
		p.Durs = []int{40, 8}
		p.Lead = 3
		p.CancelLast = 0.9
		p.TrimEnd = 1
	case "regular": // Team A 5/6: 5th-16th
		p.CapHi, p.CapDecay, p.CapBase = 0.58, 0.5, 0.7
		p.ValueMin = 0.35
		p.OpenFrac = 0.5
		p.OpenLeadLoMs, p.OpenLeadHiMs = 1880, 2800
		p.LeadLoMs, p.LeadHiMs = 730, 1500
		p.RaiseMult, p.AnswerProb, p.AnswerLoMs, p.AnswerHiMs = 1.03, 0.5, 183, 398
		p.Tick0Mode, p.Tick0Value = "ceilRx", 3 // 3 x ceil(R): 189 / 207 trial, 210 scrim S1 (9 x avg list fits the trial only)
		p.Curve = curveRegular
		p.OscProb, p.OscAmp = 0.10, 1
		p.Tick0Dur, p.Tick0QtyMult = 30, 1
		p.Durs = []int{0}
		p.QtyMax = 17 // qty med 10 / 17, 148-181 contracts
		p.Premium = 2
		p.Lead = 2
		p.CancelLast = 0.95
		p.TrimEnd = 0
	case "apex": // Team A 3/4: 19th-20th, loses money
		p.OpenFixed, p.RaiseAdd = 5_000, 500
		p.OpenDelayLoMs, p.OpenDelayHiMs = 134, 635
		p.AnswerProb, p.AnswerLoMs, p.AnswerHiMs, p.AnswerMinLeft = 0.94, 250, 320, 20
		p.FirstFracLo, p.FirstFracHi = 0.34, 0.38
		p.Rescue = false
		p.FixedAdd = 2
		p.SupplyMode = "apex"
		p.ApexEveryLo, p.ApexEveryHi, p.ApexDur = 4, 8, 5
		p.DrillRank = 2
	case "teamd": // Team D 1: 4th / 5th
		p.StartProgress = 0.7
		p.ValueMin = 0.35
		p.FirstFracLo, p.FirstFracHi = 0.31, 0.44 // 30,859 ; 37,525-44,258
		p.TokenFrac = 0.02
		p.WeakFrac, p.LastRounds = 0.13, 6         // 13,000
		p.BargainBelow, p.BargainMult = 0.02, 1.14 // 1,808 over 1,584
		p.LeadLoMs, p.LeadHiMs = 134, 1297
		p.Tick0Mode, p.Tick0Value = "shield", 1_000_000
		p.Curve = curveTeamD
		p.ShieldEmpty = true
		p.WarmupStep, p.WarmupNoise = 3, 2 // 67 -> 39 in ~10 ticks once stocked
		p.OscProb, p.OscAmp = 0.40, 1
		p.Tick0Supply = false
		p.Durs = []int{0}
		p.OneStoreUntil = 20
		p.QtyMin, p.QtyMax = 5, 10 // qty med 9-10, 114-140 contracts
		p.Lead = 2
		p.CancelLast = 0.95
		p.TrimEnd = 0
	case "teame": // Team E 1: 15th / 15th
		p.FirstFracLo, p.FirstFracHi = 0.25, 0.54   // caps 25,000 / 53,710
		p.SecondFracLo, p.SecondFracHi = 0.36, 0.40 // 28,817 of 75,000
		p.ValueMin = 0.45
		p.RaiseMult = 1.06
		p.OpenLeadLoMs, p.OpenLeadHiMs = 1000, 1630
		p.LeadLoMs, p.LeadHiMs = 128, 900
		p.TokenBid, p.TokenLeadMs = 2, 800
		p.Tick0Mode, p.Tick0Value = "fracR", 0.525
		p.Curve = curveTeamE
		p.Tick0Dur, p.Tick0OneStore = 27, true
		p.EarlyUntil, p.EarlyDur = 10, 3
		p.Durs = []int{30}
		p.QtyMin, p.QtyMax = 15, 24 // qty med 23-24
		p.DrillRank = 1
		p.Lead = 3
		p.TrimEnd = 0
	// ---- scrimmage "Scouting #1" (rival-hosted, map T Twenty-Four, 12 houses; card #134 profiles-scout1.json) ----
	case "andrei": // Andrei 1/2/3: 1st (3.22M), 7th, 10th
		p.ValueMin = 0.85                         // only the 2-zone stores (customers at equal share >= ~250)
		p.FirstFracLo, p.FirstFracHi = 0.80, 0.86 // caps 80,749 / 85,459 / 55,600 of 69,268
		p.OpenFixed = 50                          // 50 at round open (+50-650 ms), then x1.3-1.5 per answer
		p.OpenDelayLoMs, p.OpenDelayHiMs = 50, 650
		p.RaiseMult = 1.4
		p.AnswerProb, p.AnswerLoMs, p.AnswerHiMs, p.AnswerMinLeft = 0.8, 80, 570, 20
		p.Tick0Mode, p.Tick0Value = "fracR", 1.05 // 73 = ceil(1.05 R)
		p.Curve = curveAndrei
		p.OscProb, p.OscAmp = 0.06, 1
		p.OneStoreUntil = 1 // tick 0: six equal contracts on one store, the duration the cash allows
		p.Spread0 = 1
		p.Durs = []int{0} // then 50-tick (cap) qty 9-15 at list on the cheapest drill, ~1 a tick a store
		p.QtyMin, p.QtyMax = 9, 15
		p.MaxSignsStore = 1
		p.CancelLast = 0.97
		p.TrimEnd = 1
	case "moto2": // Moto 2: 3rd (2.41M)
		p.ValueMin = 0.85
		p.FirstFracLo, p.FirstFracHi = 0.80, 0.84 // cap 0.82 x cash
		p.OpenLeadLoMs, p.OpenLeadHiMs = 2000, 3100
		p.RaiseMult = 1.05
		p.AnswerProb, p.AnswerLoMs, p.AnswerHiMs = 1, 150, 400
		p.LeadLoMs, p.LeadHiMs = 60, 80 // the snipe: 81,795 at -69 ms over 80,749
		p.SnipeMult = 1.013
		p.SecondProg, p.SecondFracLo, p.SecondFracHi = 0.6, 0.03, 0.045 // second store 3,658
		p.SecondLeadLoMs, p.SecondLeadHiMs = 300, 1500
		p.Tick0Mode, p.Tick0Value = "fracR", 0.56 // 39 at tick 0, 38 median (1.17 x its zone)
		p.Curve = curveMoto
		p.OscProb, p.OscAmp = 0.24, 1
		p.Durs = []int{20} // 20-tick only, qty ~8, ~2 a tick, +3 on the cheapest drills, never cancels
		p.QtyMin, p.QtyMax = 6, 10
		p.Premium = 3
		p.CancelStuck = false
	case "moto1": // Moto 1: 5th (1.84M)
		p.ValueMin = 0.85
		p.FirstFracLo, p.FirstFracHi = 0.62, 0.66
		p.RaiseMult, p.OpenFrac = 3.95, 0.64 // one jump: 64,351 = 3.95 x the high = 0.64 x cash
		p.LeadLoMs, p.LeadHiMs = 800, 1400
		p.SecondProg, p.SecondFracLo, p.SecondFracHi = 0.6, 0.025, 0.035 // 2,917 on an uncontested leftover
		p.SecondLeadLoMs, p.SecondLeadHiMs = 700, 900
		p.Tick0Mode, p.Tick0Value = "fracR", 0.98 // 66 / 70
		p.Curve = curveMoto
		p.OscProb, p.OscAmp = 0.35, 1
		p.Durs = []int{6, 6, 6, 6, 6, 50} // 273 six-tick + 52 fifty-tick
		p.DrillRank = 1
	default:
		return p, fmt.Errorf("trialfield: unknown family %q", family)
	}
	return p, nil
}

func init() {
	for _, n := range []struct{ name, family string }{
		{"trial-ph-bench", "bench"}, {"trial-ph-sniper", "sniper"}, {"trial-ph-ladder", "ladder"},
		{"trial-ph-ladder43", "ladder43"}, {"trial-ph-mid", "mid"}, {"trial-ph-weak", "weak"},
		{"trial-diana", "diana"}, {"trial-regular", "regular"}, {"trial-apex", "apex"},
		{"trial-teamd", "teamd"}, {"trial-teame", "teame"},
		{"trial-andrei", "andrei"}, {"trial-moto2", "moto2"}, {"trial-moto1", "moto1"},
	} {
		name, family := n.name, n.family
		core.Register(name, func(raw json.RawMessage, seed int64) (core.Strategy, error) {
			p, err := preset(family)
			if err != nil {
				return nil, err
			}
			if err := kit.Decode(raw, &p); err != nil {
				return nil, fmt.Errorf("%s: %w", name, err)
			}
			return newBot(name, p, seed), nil
		})
	}
}
