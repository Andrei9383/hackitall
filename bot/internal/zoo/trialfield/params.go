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
//   - trial-regular     Team A 5/6: tick-0 price ceil(3R)+1; small bids in most rounds 2-3 s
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
//     Diana of that game runs Regular's code (tick-0 ceil(3R)+1, trimmed to T): seat it as trial-regular.
//   - trial-regular-s2 / trial-andrei-s2 / trial-moto2-s2 / trial-wildcard1: the newest versions seen in the
//     scrimmage "Scouting #2" (card #136, profiles-scout2.json; card #143): Team A's late single bids (200-260 ms,
//     from 60 % of the sale, never answered), Andrei 2's one sealed bid per round (330-920 ms), Moto 2's single
//     "visible high + 800" shot 40-90 ms before the end, Wildcard 1's all-in rounds 1-2 (+3..+9 answers).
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
	// FracShift (card #139, regime-flip rooms): added to the first-store caps (FirstFracLo/Hi, CapHi, Alpha), clamped
	// to [0.01, 1]: the field bids that much more (or less) of its cash on the stores it wants. 0 = as fitted.
	FracShift    float64 `json:"FracShift"`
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
	SnipeAdd       int64   `json:"SnipeAdd"`     // > 0: the "final" step bids high + this when not leading (moto2-s2: 800)
	RaiseAddHi     int64   `json:"RaiseAddHi"`   // > RaiseAdd: answers add uniform [RaiseAdd, RaiseAddHi] (wildcard1: +3..+9)
	TokenBid       int64   `json:"TokenBid"`     // teame: bid this on a round nobody bid on (0 = never)
	TokenLeadMs    float64 `json:"TokenLeadMs"`  // ... this many ms before the deadline
	TokenFrac      float64 `json:"TokenFrac"`    // teamd: token bid share of the balance on weak stores
	BargainBelow   float64 `json:"BargainBelow"` // teamd: a round whose high bid is under this share of the start cash
	BargainMult    float64 `json:"BargainMult"`  // ... gets high x this, any time in the auction
	WeakFrac       float64 `json:"WeakFrac"`     // teamd: bid on weak stores with <= LastRounds left (share of the start cash)

	// ---- pricing ----
	Tick0Mode   string    `json:"Tick0Mode"`  // ceilR | ceilR1 | ceilkR1 | ceilRx | shield | avg9 | fracR | cheapestAdd | curve
	Tick0Value  float64   `json:"Tick0Value"` // shield price, fracR fraction, cheapestAdd addend, avg9 multiplier
	Curve       []float64 `json:"Curve"`      // price / cheapest list price per tenth of the game (realised prices, G2/G3 mean)
	CurveRefR   float64   `json:"CurveRefR"`  // > 0: Curve is read on R / CurveRefR, not on the cheapest list price (card #143, below)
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

	// card #160: practice game 20 (map pb20, cheapest drill 18), realised price / 18 per tenth of the game, per family
	// (the first tenth of Diana's is 2.24 with its ceil(3R)+1 opening; the curve starts after that warm-up).
	curvePb20Diana  = []float64{1.90, 1.54, 1.45, 1.46, 1.55, 1.66, 1.78, 1.89, 2.00, 2.09} // 26 at t100-200, 39 at the end
	curvePb20Greek  = []float64{1.70, 1.66, 1.67, 1.67, 1.70, 1.73, 1.76, 1.81, 1.97, 2.02} // the seven Greek-letter seats
	curvePb20Stefan = []float64{1.72, 1.65, 1.64, 1.66, 1.67, 1.70, 1.73, 1.78, 1.85, 2.04}
	curvePb20Erik   = []float64{1.77, 1.48, 1.44, 1.44, 1.45, 1.52, 1.69, 1.85, 1.97, 2.10} // Erikobot-1
	curvePb20Wild2  = []float64{1.71, 1.67, 1.66, 1.72, 1.78, 1.85, 1.92, 1.98, 2.05, 2.12} // Wildcard2
	curvePb20Sniper = []float64{1.63, 1.55, 1.59, 1.60, 1.59, 1.54, 1.60, 1.77, 1.94, 2.05}
)

// R / cheapest list price of the maps the curves were measured on (card #143): the trial maps t40a / t40c (3.476 /
// 3.609) and the scrim map t24 (3.857, Andrei and Moto). The real houses priced ~36 on all four maps and on t26
// (3.386): with the curve on the cheapest drill the imitations priced 38-42 on t26; on R / ref, 34-37.
const (
	refTrial = 3.54
	refT24   = 3.857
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
		p.Tick0Mode, p.Tick0Value = "ceilkR1", 3 // ceil(3R)+1: 198 / 189 / 207 / 210 / 205 in all five exports (card #136; 3 x ceil(R) gave 204 in S2)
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
	case "teamd-s1": // ioan 1 (scrim S1 8th, 1.36M): Team D's code bidding from r2, 4.1-5.8 s before the end, small amounts
		p, _ = preset("teamd")
		p.Family = "teamd"
		p.StartProgress = 0.05
		p.FirstFracLo, p.FirstFracHi = 0.06, 0.08 // stores at 7,068 and 3,930; repeated 1,506 bids
		p.TokenFrac = 0.015
		p.WeakFrac = 0.04
		p.LeadLoMs, p.LeadHiMs = 4100, 5800
		p.CurveRefR = refTrial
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
		p.CurveRefR = refT24 // card #143: its path 34 -> 39 is the same on t24 and t26 (R-based, = the old curve on t24)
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
		p.SecondProg, p.SecondFracLo, p.SecondFracHi = 0.6, 0.19, 0.21 // second store 3,658 of 18,205 (card #143: was 0.03-0.045 of the balance, never won)
		p.SecondLeadLoMs, p.SecondLeadHiMs = 300, 1500
		p.Tick0Mode, p.Tick0Value = "fracR", 0.56 // 39 at tick 0, 38 median (1.17 x its zone)
		p.Curve = curveMoto
		p.CurveRefR = refT24 // card #143: R-based (= the old curve on t24; 36 on t26 as measured)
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
		p.SecondProg, p.SecondFracLo, p.SecondFracHi = 0.6, 0.075, 0.09 // 2,917 of 35,649 on an uncontested leftover (card #143: was 0.025-0.035)
		p.SecondLeadLoMs, p.SecondLeadHiMs = 700, 900
		p.Tick0Mode, p.Tick0Value = "fracR", 0.98 // 66 / 70
		p.Curve = curveMoto
		p.CurveRefR = refT24
		p.OscProb, p.OscAmp = 0.35, 1
		p.Durs = []int{6, 6, 6, 6, 6, 50} // 273 six-tick + 52 fifty-tick
		p.DrillRank = 1
	// ---- scrimmage "Scouting #2" (map T Twenty-Six, 13 houses; card #136 profiles-scout2.json, card #143) ----
	case "regular-s2": // Diana 1 / Wildcard 2 (S2 1st / 4th): Regular's supply and price, one late single bid per round
		p, _ = preset("regular")
		p.Family = family
		p.StartProgress = 0.6                       // first bid r16-17 of 26, with 70-100k
		p.ValueMin = 0.35                           // Regular's "good store"
		p.FirstFracLo, p.FirstFracHi = 0.60, 0.70   // 56,142 / 56,201 on a 2z store (r17), 62,875 (r19); caps 0.63-0.71
		p.CapBase = 0.5                             // a 1z store gets ~0.75 of that: 37,696 (r20)
		p.SecondFracLo, p.SecondFracHi = 0.68, 0.72 // 44,469 of 62,304 (r23)
		p.LeadLoMs, p.LeadHiMs = 200, 260           // 202-256 ms before the end
		p.AnswerProb = 0                            // never answers
		p.CurveRefR = refTrial
	case "regular-s1": // Diana 1 / Wildcard 2 (S1 2nd / 4th, "diana_v2"): the same, one bid 1.0-1.6 s before the end
		p, _ = preset("regular-s2")
		p.Family = "regular-s2"
		p.StartProgress = 0.3                     // Diana 1's 2z store 66,343; Wildcard 2's 65,815 in r24 of 24
		p.FirstFracLo, p.FirstFracHi = 0.62, 0.70 // 66k of 100k on a 2z store
		p.LeadLoMs, p.LeadHiMs = 1000, 1600
	case "regular-pb": // card #152, practice game 13 (map pb13): Diana 1-3 put 0.88-0.91 x cash on the three top 2-zone stores (r9-r20 of 40)
		p, _ = preset("regular-s2")
		p.Family = "regular-s2"
		p.StartProgress = 0                       // first-store bids in r9, r10, r20
		p.ValueMin = 0.9                          // only the stores of >= 0.9 x the top customer share (the three 346-351 ones)
		p.FirstFracLo, p.FirstFracHi = 0.88, 0.91 // 88,039 / 88,088 / 91,358
		p.CapBase = 1                             // the full fraction on those stores
	// ---- card #160: practice game 20 (map pb20, 19 houses, every team's latest bot) ----
	case "regular-pb20": // Diana 1-3: a cheap 1-zone store (3.5-7.4k, r13-16) + one top 2-zone store sealed at 0.73-0.85 x cash 0.24-0.86 s before the end
		p, _ = preset("regular")
		p.Family = "regular-pb20"
		p.ValueMin = 0.78                            // the top 2-zone stores (shares 250-318 of a top 318)
		p.FirstFracLo, p.FirstFracHi = 0.73, 0.85    // 84,863 of 100,000; 76,230 of 92,570; 70,598 of 96,413
		p.SecondFracLo, p.SecondFracHi = 0.035, 0.14 // the cheap store: 3,587 / 5,482 / 7,430 won, 13,146-13,245 lost
		p.SecondProg = 0
		p.LeadLoMs, p.LeadHiMs = 240, 900 // 244 / 366 / 832 / 857 ms
		p.SecondLeadLoMs, p.SecondLeadHiMs = 300, 900
		p.LastRounds = 4 // no top store with <= 4 rounds left: the cap on any store
		p.AnswerProb = 0
		p.Curve = curvePb20Diana
		p.CurveRefR = 0
	case "erik-pb20": // Erikobot-1 (7th): 92,000 = 0.92 x cash on the round-1 2-zone store (share 284 of 318) 0.53 s before the end, 830 in r2
		p, _ = preset("regular-pb20")
		p.ValueMin = 0.85
		p.FirstFracLo, p.FirstFracHi = 0.90, 0.93
		p.SecondFracLo, p.SecondFracHi = 0.08, 0.12
		p.LeadLoMs, p.LeadHiMs = 500, 560
		p.Curve = curvePb20Erik
	case "andrei-pb20z": // alphaZ (2nd): one sealed bid ~1.96 s before the end, 0.79-0.81 x cash on a 2-zone store; 785 for a leftover
		p, _ = preset("andrei-s2")
		p.ValueMin = 0.78
		p.FirstFracLo, p.FirstFracHi = 0.78, 0.82 // 81,342 lost (r8), 78,657 won (r12)
		p.LeadLoMs, p.LeadHiMs = 1900, 2000
		p.SecondProg = 0.5
		p.SecondFracLo, p.SecondFracHi = 0.03, 0.05 // 785 of ~21,300 (r28, alone)
		p.SecondLeadLoMs, p.SecondLeadHiMs = 1900, 2000
		p.Curve = curvePb20Greek
		p.CurveRefR = 0
	case "andrei-pb20pi": // pi (6th): exactly 0.7 x cash, sealed 0.26-0.33 s before the end (70,000 on a 2-zone r22; 21,000 r33)
		p, _ = preset("andrei-s2")
		p.ValueMin = 0.78
		p.FirstFracLo, p.FirstFracHi = 0.70, 0.70
		p.LeadLoMs, p.LeadHiMs = 260, 330
		p.SecondProg = 0.5
		p.SecondFracLo, p.SecondFracHi = 0.70, 0.70
		p.SecondLeadLoMs, p.SecondLeadHiMs = 260, 330
		p.Curve = curvePb20Greek
		p.CurveRefR = 0
	case "andrei-pb20b": // beta (5th) / Sniper (8th): an open ladder from round open to ~0.47 x cash, any store of >= 0.45 x the top share
		p, _ = preset("andrei")
		p.ValueMin = 0.45
		p.FirstFracLo, p.FirstFracHi = 0.45, 0.50 // beta 46,712 (r1), 47,849 (r22); won 26,034 / 23,878 late
		p.Curve = curvePb20Greek
		p.CurveRefR = 0
	case "stefan-pb20": // Stefan 1-3: one sealed bid 60-100 ms before the end at 0.74-0.86 x cash; 50-tick qty ~14 at list + 1
		p, _ = preset("andrei-s2")
		p.ValueMin = 0.75
		p.FirstFracLo, p.FirstFracHi = 0.74, 0.86 // 73,717 / 85,230 / 78,178 of 100,000
		p.LeadLoMs, p.LeadHiMs = 60, 100
		p.SecondProg = 0.6
		p.SecondFracLo, p.SecondFracHi = 0.27, 0.60 // 15,787 of 26,283 (27 ms); 5,935 of 21,822 (110 ms)
		p.SecondLeadLoMs, p.SecondLeadHiMs = 30, 110
		p.QtyMin, p.QtyMax = 10, 18
		p.Premium = 1
		p.Curve = curvePb20Stefan
		p.CurveRefR = 0
	case "andrei-s2": // Andrei 2 (S2 2nd): Andrei's supply and price, one sealed bid per round 330-920 ms before the end
		p, _ = preset("andrei")
		p.Family = family
		p.FirstFracLo, p.FirstFracHi = 0.76, 0.80 // 78,424 on a 2z store (r4)
		p.SecondProg = 0.5
		p.SecondFracLo, p.SecondFracHi = 0.565, 0.565 // the repeated 12,204 of ~21,600 (won r25 unopposed)
		p.LeadLoMs, p.LeadHiMs = 330, 920
		p.SecondLeadLoMs, p.SecondLeadHiMs = 330, 920
		p.AnswerProb = 0
	case "moto2-s2": // Moto 2 (S2 6th): Moto 2's supply and price; no early bid, one shot at the visible high + 800
		p, _ = preset("moto2")
		p.Family = family
		p.SnipeMult, p.SnipeAdd = 0, 800 // 58,572 = 57,772 + 800 at 48 ms (r16); 19,484 = 18,684 + 800 at 541 ms (r21)
		p.LeadLoMs, p.LeadHiMs = 40, 90  //
		p.SecondProg = 0.6               // second store from r16 of 26
		p.SecondFracLo, p.SecondFracHi = 0.45, 0.5
		p.SecondLeadLoMs, p.SecondLeadHiMs = 300, 600
		p.AnswerProb = 0
	case "allin": // Wildcard 1 (S2 8th): all its cash in rounds 1-2, answering every raise with +3..+9
		p.OpenFrac = 0.2
		p.OpenLeadLoMs, p.OpenLeadHiMs = 2500, 4500
		p.FirstFracLo, p.FirstFracHi = 0.5, 0.6       // won r1 at 33,937 after Diana 2's ladder
		p.SecondFracLo, p.SecondFracHi = 0.994, 0.996 // r2: 65,679 of 66,063 (99,616 of 100,000 spent)
		p.RaiseAdd, p.RaiseAddHi = 3, 9
		p.AnswerProb, p.AnswerLoMs, p.AnswerHiMs, p.AnswerMinLeft = 1, 60, 220, 20
		p.Tick0Mode = "ceilR1" // 69 = ceil(R)+1
		p.Curve = curveRegular // median 37 = 1.85 x cheapest, 2.2 x late (rationed ~65 in ticks 1-10)
		p.CurveRefR = refTrial
		p.OscProb, p.OscAmp = 0.2, 1
		p.EarlyUntil, p.EarlyDur = 15, 3 // 3-tick bootstrap contracts on 24 coins
		p.Durs = []int{0}
		p.Lead = 3
		p.CancelLast = 0.9
		p.TrimEnd = 1
		p.KeepSupply = 0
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
		{"trial-regular-s2", "regular-s2"}, {"trial-andrei-s2", "andrei-s2"}, {"trial-moto2-s2", "moto2-s2"},
		{"trial-wildcard1", "allin"}, {"trial-regular-s1", "regular-s1"}, {"trial-teamd-s1", "teamd-s1"},
		{"trial-regular-pb", "regular-pb"},
		{"trial-regular-pb20", "regular-pb20"}, {"trial-erik-pb20", "erik-pb20"}, {"trial-andrei-pb20z", "andrei-pb20z"},
		{"trial-andrei-pb20pi", "andrei-pb20pi"}, {"trial-andrei-pb20b", "andrei-pb20b"}, {"trial-stefan-pb20", "stefan-pb20"},
	} {
		name, family := n.name, n.family
		register(name, family, 0)
		if p, _ := preset(family); p.CurveRefR == 0 && p.Curve != nil {
			// card #143: "<name>-r" = the same house with its price curve on R / refTrial (the scrim and Sunday v2 rooms)
			register(name+"-r", family, refTrial)
		}
	}
}

// pb20Stress: card #160's stress copies "<name>-pb20s" of the trialfield names seated in trialfield-pb20-stress: the
// real seat's price curve (practice game 20, on the cheapest drill) and FreeMargin 0 (the cheapest drills run ~full,
// as in the export), like card #152's s40 stress (team/reports/trial/s40.md).
var pb20Stress = []struct {
	name, family string
	curve        []float64
}{
	{"trial-regular-pb20", "regular-pb20", curvePb20Diana}, {"trial-erik-pb20", "erik-pb20", curvePb20Erik},
	{"trial-andrei-pb20z", "andrei-pb20z", curvePb20Greek}, {"trial-andrei-pb20pi", "andrei-pb20pi", curvePb20Greek},
	{"trial-andrei-pb20b", "andrei-pb20b", curvePb20Greek}, {"trial-stefan-pb20", "stefan-pb20", curvePb20Stefan},
	{"trial-andrei", "andrei", curvePb20Greek}, {"trial-andrei-s2", "andrei-s2", curvePb20Greek},
	{"trial-regular-s2", "regular-s2", curvePb20Wild2}, {"trial-sniper-pb20", "andrei-pb20b", curvePb20Sniper},
}

func init() {
	// trial-sniper-pb20: the Sniper seat of practice game 20 (andrei-pb20b's ladder on Sniper's own price curve)
	core.Register("trial-sniper-pb20", func(raw json.RawMessage, seed int64) (core.Strategy, error) {
		p, _ := preset("andrei-pb20b")
		p.Curve = curvePb20Sniper
		if err := kit.Decode(raw, &p); err != nil {
			return nil, fmt.Errorf("trial-sniper-pb20: %w", err)
		}
		return newBot("trial-sniper-pb20", p, seed), nil
	})
	for _, s := range pb20Stress {
		s := s
		name := s.name + "-pb20s"
		core.Register(name, func(raw json.RawMessage, seed int64) (core.Strategy, error) {
			p, err := preset(s.family)
			if err != nil {
				return nil, err
			}
			p.Curve, p.CurveRefR, p.FreeMargin = s.curve, 0, 0
			if err := kit.Decode(raw, &p); err != nil {
				return nil, fmt.Errorf("%s: %w", name, err)
			}
			return newBot(name, p, seed), nil
		})
	}
}

func register(name, family string, ref float64) {
	core.Register(name, func(raw json.RawMessage, seed int64) (core.Strategy, error) {
		p, err := preset(family)
		if err != nil {
			return nil, err
		}
		if ref > 0 {
			p.CurveRefR = ref
		}
		if err := kit.Decode(raw, &p); err != nil {
			return nil, fmt.Errorf("%s: %w", name, err)
		}
		return newBot(name, p, seed), nil
	})
}
