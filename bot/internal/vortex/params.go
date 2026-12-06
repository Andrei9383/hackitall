package vortex

import (
	"bytes"
	"encoding/json"
	"fmt"
	"math"
)

// Params controls every tunable aspect of the Vortex strategy.
type Params struct {
	// ---- Auction ----
	DefaultHorizon    float64 `json:"defaultHorizon"`    // effective ticks used to value stores when T is hidden
	ValueRealization  float64 `json:"valueRealization"`  // fraction of theoretical steady-state profit realized
	OurRatingMult     float64 `json:"ourRatingMult"`     // assumed steady-state ourRating / avgRivalRating in contested zones
	CompMarginFrac    float64 `json:"compMarginFrac"`    // contested zone margin as fraction of monopoly margin
	MonopolyBonus     float64 `json:"monopolyBonus"`     // extra multiplier for 0-rival monopoly zones (beyond margin ratio)
	WCReserveTicks    float64 `json:"wcReserveTicks"`    // lean working-capital ticks reserved per game (total, not per-slot bloated)
	MinWCReserve      int64   `json:"minWCReserve"`      // hard floor on post-auction cash reserve (scaled by startCash/100k)
	MaxWCReserve      int64   `json:"maxWCReserve"`      // hard cap on post-auction cash reserve (scaled by startCash/100k)
	PremiumPiRatio    float64 `json:"premiumPiRatio"`    // store is Premium if zones>=2 or pi >= ratio * medianPi
	PriorPremShare    float64 `json:"priorPremShare"`    // Bayesian prior bid/cash on scarce Premium stores before data
	PriorStdShare     float64 `json:"priorStdShare"`     // Bayesian prior bid/cash on Standard stores before data
	SealedSigma       float64 `json:"sealedSigma"`       // log-normal bid uncertainty for seen rivals
	UnseenSigma       float64 `json:"unseenSigma"`       // log-normal bid uncertainty for unseen rivals
	UseEmpSigma       bool    `json:"useEmpSigma"`       // use empirical tier sigma instead of fixed UnseenSigma
	MinTierSigma      float64 `json:"minTierSigma"`      // floor on empirical tier log-std
	MaxTierSigma      float64 `json:"maxTierSigma"`      // ceiling on empirical tier log-std
	DPRollouts        int     `json:"dpRollouts"`        // Monte Carlo sale-order trajectories in 2-slot portfolio DP
	DPCashBins        int     `json:"dpCashBins"`        // cash discretization bins in portfolio DP
	RolloutNoise      float64 `json:"rolloutNoise"`      // per-store noise multiplier inside DP rollouts (0.75 = v1, 0 = deterministic)
	EndgameUrgency    bool    `json:"endgameUrgency"`    // boost rival bids in final rounds when storesLeft <= rivalSlots+1
	SmartDesperate    bool    `json:"smartDesperate"`    // active-rival panic check + 52% cap on unbid non-prem rounds with >=2 chances
	ScarceSlot2Frac   float64 `json:"scarceSlot2Frac"`   // when g==0 & holding==0, reserve this fraction of stdTopPrice1 for slot 2 (capped at 30% spendable)
	FinalSlotWC       int64   `json:"finalSlotWC"`       // reduced WC reserve when holding >=1 store (0 = same as leanWC)
	LowCashNoShield   int64   `json:"lowCashNoShield"`   // never shield with stock when Balance < this (prevents cash deadlock!)
	FutureOverpay     float64 `json:"futureOverpay"`     // multiplier on future simulated rival price (accounts for sealed uncertainty)
	FutureContestedW  float64 `json:"futureContestedW"`  // win-probability discount on future contested stores in DP
	QuietStdPartScale float64 `json:"quietStdPartScale"` // unseen rival participation scale on 0-bid Standard rounds
	HiddenTargetMs    int64   `json:"hiddenTargetMs"`    // target ms before deadline for hidden-window snipe
	SnipeRTTMult      float64 `json:"snipeRTTMult"`      // one-way RTT multiplier for snipe lead
	SnipeTailMarginMs int64   `json:"snipeTailMarginMs"` // clock-error safety margin for tail-aware lead
	SnipeFailsafeN    int     `json:"snipeFailsafeN"`    // late misses before widening snipe lead
	SnipeMissWindow   int     `json:"snipeMissWindow"`   // sliding window for snipe misses
	DNQSafetyRounds   int     `json:"dnqSafetyRounds"`   // desperate mode rounds left with 0 stores
	SlotPanicMargin   int     `json:"slotPanicMargin"`   // panic only when S - F < this
	FailsafeRounds    int     `json:"failsafeRounds"`    // early min-bid failsafe rounds with 0 stores

	// ---- Pricing & World Model ----
	UseBellmanPricing bool    `json:"useBellmanPricing"` // solve exact 1D Bellman rating DP instead of linear shadow price
	BellmanHorizon    int     `json:"bellmanHorizon"`    // max DP horizon ticks
	BellmanGamma      float64 `json:"bellmanGamma"`      // per-tick discount in Bellman DP
	BellmanStep       float64 `json:"bellmanStep"`       // rating grid step (0.1 -> 46 states)
	BellmanRefresh    int     `json:"bellmanRefresh"`    // re-solve Bellman table every N ticks (or on >3% rivalAvg shift)
	RepWeight         float64 `json:"repWeight"`         // multiplier on rating continuation value
	MaxUndercut       float64 `json:"maxUndercut"`       // max undercut below rivalAvg
	MinMargin         float64 `json:"minMargin"`         // min margin above unit cost
	PriorAvgFrac      float64 `json:"priorAvgFrac"`      // prior rival avg price / reservation
	AvgSmooth         float64 `json:"avgSmooth"`         // EWMA smoothing on uncensored rivalAvg
	CapProbeEnabled   bool    `json:"capProbeEnabled"`   // active +1/+2 probing when pinned at rating 5.0
	CapProbeInterval  int     `json:"capProbeInterval"`  // ticks pinned at 5.0 before probing +1
	DeadRivalEnabled  bool    `json:"deadRivalEnabled"`  // detect dead/shielded rivals via dRev==0 and rating delta
	DeadRivalTicks    int     `json:"deadRivalTicks"`    // consecutive zero-rev ticks to classify rival inactive
	SoftEndgamePrice  bool    `json:"softEndgamePrice"`  // harvest rating smoothly toward estimated T=10*maxDur
	ScaleCalibrate    bool    `json:"scaleCalibrate"`    // calibrate stockout penalty and fulfillment reward scales
	ProbeTicks        int     `json:"probeTicks"`        // early demand-line probe ticks
	ProbeSpread       float64 `json:"probeSpread"`       // demand-line probe spread
	NoSaleRescue      int     `json:"noSaleRescue"`      // ticks of 0 sales with stock before resetting demand line

	// ---- Supply ----
	CancelLast       bool    `json:"cancelLast"`       // cancel at endTick-1 when refund > last delivery
	SoftEndgameSup   bool    `json:"softEndgameSup"`   // cap contract dur to estT-tick+1 (EndOverrun) when T hidden
	EndOverrun       bool    `json:"endOverrun"`       // end contracts at T+1 when refund > 1 tick
	BufferTicks      float64 `json:"bufferTicks"`      // target shelf buffer in ticks of demand
	BufferAdjust     float64 `json:"bufferAdjust"`     // ticks over which excess stock drains
	TopUpDur         int     `json:"topUpDur"`         // short top-up duration (5 ticks = 1.13x cost vs 3 ticks = 1.40x)
	Tick0Premium     int64   `json:"tick0Premium"`     // max premium at tick 0 on drills < clearingPrice
	MaxPremium       int64   `json:"maxPremium"`       // normal max learned premium
	ScarceOfferPrem  int64   `json:"scarceOfferPrem"`  // offer premium on scarce/sliver maps
	ScarceBusyPrem   int64   `json:"scarceBusyPrem"`   // busy premium on scarce/sliver maps
	ScarceMaxPrem    int64   `json:"scarceMaxPrem"`    // max premium on scarce/sliver maps
	TightSupply      bool    `json:"tightSupply"`      // micro-tranches + adaptive bump on tight cheap drills
	TightUtil        float64 `json:"tightUtil"`        // drill utilization threshold for tight mode
	TightTrancheQty  int     `json:"tightTrancheQty"`  // max units per tight micro-tranche
	TightMaxTranches int     `json:"tightMaxTranches"` // max tight tranches per store per tick
	TightDecayTicks  int     `json:"tightDecayTicks"`  // clean ticks before tight bump steps down
	TrancheQty       int     `json:"trancheQty"`       // normal tranche size
	MaxTranches      int     `json:"maxTranches"`      // normal max tranches per store per tick
	MinTranche       int     `json:"minTranche"`       // minimum tranche units
	FreeSlack        float64 `json:"freeSlack"`        // pebble margin left at drill
	CashReserve      int64   `json:"cashReserve"`      // min cash kept unspent during PLAYING
	LowCashBootstrap bool    `json:"lowCashBootstrap"` // smart short-dur bootstrap when starting PLAYING with low cash
	OverflowCancel   bool    `json:"overflowCancel"`   // cancel small active tranche if projected overflow > 1.15*pen
	PenaltyPrior     int     `json:"penaltyPrior"`     // initial cancel penalty prior (%)
	FreeCancelPct    int     `json:"freeCancelPct"`    // cancel penalty <= this is treated as free
	RoomDemandFrac   float64 `json:"roomDemandFrac"`   // assumed room demand fraction for clearingPrice
	AvoidTicks       int     `json:"avoidTicks"`       // base avoid ticks after a cap miss
	MaxAvoidTicks    int     `json:"maxAvoidTicks"`    // cap on avoid duration (prevents 48-tick lockouts)
	BlindAfterTicks  int     `json:"blindAfterTicks"`  // empty ticks before blind queueing

	// ---- Card #172 hardening (all off by default = vortex as card #165 left it; bot/params/vortex-sunday.json) ----
	FirstLeadMs     int64   `json:"firstLeadMs"`     // live: before any bid round trip is measured, snipes fire at least this early (spice DomFirstLeadMs)
	DPCache         bool    `json:"dpCache"`         // reuse solveRoundDP's continuation tables while their inputs are unchanged (same bids)
	FixDeadEarly    bool    `json:"fixDeadEarly"`    // neon: count zero-revenue / idle ticks only once some house has sold (no tick-2 "all dead")
	FixAnyCash      bool    `json:"fixAnyCash"`      // neon: decide anyCash before the rival loop (a broke rival listed first is not given full cash)
	FixInitLatch    bool    `json:"fixInitLatch"`    // neon: map tiers are computed again until suppliers are known (no medPi = 0 latch)
	AnchorFloorFrac float64 `json:"anchorFloorFrac"` // neon 1-credit trap: a DP bid below this x starting cash is raised to it (if still worth it)
	DespJitter      bool    `json:"despJitter"`      // neon: an all-in desperate bid is lowered by 1..19 so clones do not tie
	ClaimFree0      int     `json:"claimFree0"`      // one-store fix: with 0 stores and <= this many other stores left, claim unbid rounds at the base
	CashGuard       bool    `json:"cashGuard"`       // auction cash <= starting cash - our closed wins' prices (a stale balance cannot overspend)

	// ---- Card #175 forensics fixes (all off by default) ----
	LiveOwnProb    float64 `json:"liveOwnProb"`    // >0: a store still to come is owned with prob min(1, this x rivals' free slots / stores to come)
	StarveNoShield int64   `json:"starveNoShield"` // >0: never shield a store with stock when cash < this and no units are coming to it
	DeadBrokeRival float64 `json:"deadBrokeRival"` // >0: in the auction, a rival with cash < this x cheapest supplier price is dead: its stores are not rivals

	// ---- Card #174 PLAYING-phase breakthroughs (all off/0 by default) ----
	ExactBellman       bool    `json:"exactBellman"`       // exact multi-scale horizon up to left-1, gamma=1, repW=1 (no 260-tick truncation or 1.25x endgame distortion)
	Bellman2D          bool    `json:"bellman2D"`          // exact 2D Bellman DP over (r_us, r_riv): models rival rating suppression, dump-then-pin, and endgame harvest
	RivalDrain         float64 `json:"rivalDrain"`         // weight on rival rating loss (for 2D Bellman damping [default 1.0 when bellman2D] or 1D analytical drain)
	DumpFloorFrac      float64 `json:"dumpFloorFrac"`      // when > 0 with bellman2D/rivalDrain, allow candidate prices down to max(1, cost*dumpFloorFrac) when cash & horizon permit
	MaxDumpTicks       int     `json:"maxDumpTicks"`       // card #174: stock-conserving surgical dump cap (max below-cost crush ticks per store + live effectiveness check)
	DumpCapMult        float64 `json:"dumpCapMult"`        // card #174: multiplier on steady-state pin demand for dumpCap during crush (0 = 1.0; e.g. 1.35 or 1.55)
	DumpSlideStop      bool    `json:"dumpSlideStop"`      // card #174: sliding 5-tick rival-drop early stopper + T-scaled dump budget + earlier 20k cash gate
	DumpOwnSync        bool    `json:"dumpOwnSync"`        // card #174: synchronized joint dumping for sibling stores sharing a zone (never asymmetric self-crush)
	EndStockDrain      bool    `json:"endStockDrain"`      // card #174: drain shelf buffer cleanly in the final 10 ticks and avoid over-signing past remaining demand
	CashShadow         float64 `json:"cashShadow"`         // card #174: early low-cash ramp-up shadow (>0 scales repW down while Balance<15k so stores sell instead of deadlocking)
	BellmanRivalReact  float64 `json:"bellmanRivalReact"`  // assumed fraction [0,1) rivals shift toward our undercut inside 2D Bellman (conservatism vs adaptive rivals)
	DeadlockBreak      bool    `json:"deadlockBreak"`      // disable shielding when avail>0, due2==0, no incoming deliveries anywhere, and cash cannot fund a refill
	FastCapProbe       bool    `json:"fastCapProbe"`       // immediately step up cap probe (+1,+2,+4,+6) while pinned at 5.0; use pre-shopping rival ratings in rivalAverage
	SmartDeadRival     bool    `json:"smartDeadRival"`     // instant dead-team detection via Score==Balance + sticky storeIdle at 0.50 floor
	SmartBoot          bool    `json:"smartBoot"`          // low-cash tick 0-3 bootstrap: fund 1 store fully first at dur 2..6 instead of splitting into deadlocking scraps
	BufPipeFix         bool    `json:"bufPipeFix"`         // multi-tick buffer pipeline projection + deadband hysteresis + endgame buffer drain (eliminates 5-tick churn)
	BufTopUpDur        int     `json:"bufTopUpDur"`        // override TopUpDur for buffer top-ups when > 0 (e.g. 8 or 10)
	FreedSlot          bool    `json:"freedSlot"`          // add capacity freed by our own cancels this tick back into usableOf so we reclaim cheap-drill slots
	TightAdaptiveDecay int     `json:"tightAdaptiveDecay"` // max adaptive decay period on tight drills after repeated misses at the same decayed offer (e.g. 16)
	ProactiveOverflow  bool    `json:"proactiveOverflow"`  // cancel redundant active contracts on projected multi-tick overflow before shelf fills
}

// DefaultParams returns Vortex's mathematically derived baseline parameters.
func DefaultParams() Params {
	return Params{
		// Auction
		DefaultHorizon:    260,
		ValueRealization:  0.75,
		OurRatingMult:     1.25,
		CompMarginFrac:    0.78,
		MonopolyBonus:     0.12,
		WCReserveTicks:    1.2,
		MinWCReserve:      3500,
		MaxWCReserve:      7500,
		PremiumPiRatio:    1.35,
		PriorPremShare:    0.58,
		PriorStdShare:     0.16,
		SealedSigma:       0.28,
		UnseenSigma:       0.42,
		UseEmpSigma:       false,
		MinTierSigma:      0.20,
		MaxTierSigma:      0.42,
		DPRollouts:        20,
		DPCashBins:        25,
		RolloutNoise:      0.75,
		EndgameUrgency:    true,
		SmartDesperate:    true,
		ScarceSlot2Frac:   0.0,
		FinalSlotWC:       0,
		LowCashNoShield:   0,
		FutureOverpay:     1.06,
		FutureContestedW:  0.88,
		QuietStdPartScale: 0.55,
		HiddenTargetMs:    175,
		SnipeRTTMult:      1.5,
		SnipeTailMarginMs: 75,
		SnipeFailsafeN:    2,
		SnipeMissWindow:   6,
		DNQSafetyRounds:   3,
		SlotPanicMargin:   2,
		FailsafeRounds:    3,

		// Pricing & World Model
		UseBellmanPricing: true,
		BellmanHorizon:    260,
		BellmanGamma:      0.9985,
		BellmanStep:       0.1,
		BellmanRefresh:    4,
		RepWeight:         1.25,
		MaxUndercut:       0.22,
		MinMargin:         0.01,
		PriorAvgFrac:      0.54,
		AvgSmooth:         0.45,
		CapProbeEnabled:   true,
		CapProbeInterval:  7,
		DeadRivalEnabled:  true,
		DeadRivalTicks:    2,
		SoftEndgamePrice:  true,
		ScaleCalibrate:    true,
		ProbeTicks:        2,
		ProbeSpread:       0.08,
		NoSaleRescue:      3,

		// Supply
		CancelLast:       true,
		SoftEndgameSup:   true,
		EndOverrun:       true,
		BufferTicks:      0.55,
		BufferAdjust:     3.0,
		TopUpDur:         5,
		Tick0Premium:     4,
		MaxPremium:       2,
		ScarceOfferPrem:  1,
		ScarceBusyPrem:   2,
		ScarceMaxPrem:    6,
		TightSupply:      true,
		TightUtil:        0.80,
		TightTrancheQty:  20,
		TightMaxTranches: 8,
		TightDecayTicks:  2,
		TrancheQty:       80,
		MaxTranches:      3,
		MinTranche:       5,
		FreeSlack:        0.08,
		CashReserve:      200,
		LowCashBootstrap: true,
		OverflowCancel:   true,
		PenaltyPrior:     20,
		FreeCancelPct:    5,
		RoomDemandFrac:   0.52,
		AvoidTicks:       2,
		MaxAvoidTicks:    6,
		BlindAfterTicks:  2,
	}
}

// ParseParams decodes a JSON overlay onto DefaultParams, rejecting unknown fields and values that would divide by
// zero or make NaNs (card #172, neon turn 9).
func ParseParams(raw json.RawMessage) (Params, error) {
	p := DefaultParams()
	if len(bytes.TrimSpace(raw)) == 0 {
		return p, nil
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&p); err != nil {
		return p, fmt.Errorf("vortex params: %w", err)
	}
	if err := p.validate(); err != nil {
		return p, fmt.Errorf("vortex params: %w", err)
	}
	return p, nil
}

func (p *Params) validate() error {
	pos := []struct {
		name string
		v    float64
	}{
		{"sealedSigma", p.SealedSigma}, {"unseenSigma", p.UnseenSigma}, {"bellmanStep", p.BellmanStep},
		{"bufferAdjust", p.BufferAdjust}, {"defaultHorizon", p.DefaultHorizon}, {"valueRealization", p.ValueRealization},
		{"bellmanGamma", p.BellmanGamma}, {"minTierSigma", p.MinTierSigma}, {"maxTierSigma", p.MaxTierSigma},
	}
	for _, x := range pos {
		if !(x.v > 0) || math.IsInf(x.v, 0) {
			return fmt.Errorf("%s = %v: must be > 0", x.name, x.v)
		}
	}
	nonneg := []struct {
		name string
		v    float64
	}{
		{"ourRatingMult", p.OurRatingMult}, {"compMarginFrac", p.CompMarginFrac}, {"monopolyBonus", p.MonopolyBonus},
		{"wcReserveTicks", p.WCReserveTicks}, {"minWCReserve", float64(p.MinWCReserve)}, {"maxWCReserve", float64(p.MaxWCReserve)},
		{"premiumPiRatio", p.PremiumPiRatio}, {"priorPremShare", p.PriorPremShare}, {"priorStdShare", p.PriorStdShare},
		{"rolloutNoise", p.RolloutNoise}, {"futureOverpay", p.FutureOverpay}, {"futureContestedW", p.FutureContestedW},
		{"quietStdPartScale", p.QuietStdPartScale}, {"snipeRTTMult", p.SnipeRTTMult}, {"repWeight", p.RepWeight},
		{"bufferTicks", p.BufferTicks}, {"avgSmooth", p.AvgSmooth}, {"priorAvgFrac", p.PriorAvgFrac},
		{"roomDemandFrac", p.RoomDemandFrac}, {"anchorFloorFrac", p.AnchorFloorFrac}, {"firstLeadMs", float64(p.FirstLeadMs)},
		{"liveOwnProb", p.LiveOwnProb}, {"deadBrokeRival", p.DeadBrokeRival}, {"starveNoShield", float64(p.StarveNoShield)},
		{"rivalDrain", p.RivalDrain}, {"dumpFloorFrac", p.DumpFloorFrac}, {"dumpCapMult", p.DumpCapMult}, {"bellmanRivalReact", p.BellmanRivalReact}, {"cashShadow", p.CashShadow},
	}
	for _, x := range nonneg {
		if !(x.v >= 0) || math.IsInf(x.v, 0) {
			return fmt.Errorf("%s = %v: must be >= 0", x.name, x.v)
		}
	}
	if p.BellmanRivalReact >= 1 {
		return fmt.Errorf("bellmanRivalReact %v: want < 1", p.BellmanRivalReact)
	}
	if p.BufTopUpDur < 0 || p.TightAdaptiveDecay < 0 || p.MaxDumpTicks < 0 {
		return fmt.Errorf("negative count (bufTopUpDur, tightAdaptiveDecay, maxDumpTicks)")
	}
	if p.MaxWCReserve < p.MinWCReserve {
		return fmt.Errorf("maxWCReserve %d < minWCReserve %d", p.MaxWCReserve, p.MinWCReserve)
	}
	if p.BellmanStep > 4.5 || p.BellmanGamma > 1 {
		return fmt.Errorf("bellmanStep %v (want <= 4.5) / bellmanGamma %v (want <= 1)", p.BellmanStep, p.BellmanGamma)
	}
	if p.AnchorFloorFrac > 0.5 {
		return fmt.Errorf("anchorFloorFrac %v: want <= 0.5", p.AnchorFloorFrac)
	}
	if p.DPRollouts < 0 || p.DPCashBins < 0 || p.BellmanHorizon < 0 || p.BellmanRefresh < 0 || p.TrancheQty < 0 ||
		p.TightTrancheQty < 0 || p.MinTranche < 0 || p.TopUpDur < 0 {
		return fmt.Errorf("negative count (dpRollouts, dpCashBins, bellmanHorizon, bellmanRefresh, trancheQty, tightTrancheQty, minTranche, topUpDur)")
	}
	return nil
}
