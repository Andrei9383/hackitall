package spice

import (
	"bytes"
	"encoding/json"
	"fmt"

	"hackitall/bot/internal/core"
)

// Params are every tunable number of the strategy, in one JSON object (bot/params/*.json).
// A missing field keeps its default; an unknown field is an error (a typo in a tuned file must not pass).
// The defaults are first guesses from team/strategy.md: the experiment cards (#19-#21) and the tuner set them.
type Params struct {
	// ---- world model ----

	// Game length assumed when the operator gave no hint and the duration cap is not known yet.
	DefaultTicks int `json:"defaultTicks"`
	// Share of the textbook store profit (everyone at the monopoly price, equal ratings) we expect to realize.
	ValueRealization float64 `json:"valueRealization"`
	// Zone average price assumed before we measured it, as a fraction of the reservation price.
	PriorAvgFrac float64 `json:"priorAvgFrac"`
	// Weight of a new zone-average measurement in its running estimate (0..1).
	AvgSmooth float64 `json:"avgSmooth"`
	// Rival stores assumed in a zone whose members we do not know yet.
	AssumedZoneRivals float64 `json:"assumedZoneRivals"`

	// ---- auction (card #19: auction.go, auction_value.go) ----

	// Game length used to value stores while it is unknown (blind auction). Undervaluing a long game loses
	// the auction; overvaluing a short one only overpays: assume a long game.
	BlindTicks int `json:"blindTicks"`
	// Room price expected before any round closed, as a fraction of the starting balance.
	PriorPriceFrac float64 `json:"priorPriceFrac"`
	// Price trend per round assumed until 6 rounds closed (then learned, within [0.85, 1.03]).
	PriceTrend float64 `json:"priceTrend"`
	// Prior elasticity of a store's price to its value (price ~ (V / median V)^this; then learned, within [0, 1.5]).
	PriceValueElasticity float64 `json:"priceValueElasticity"`
	// Future prices rise with live scarcity: x (sigma_j / sigma_now)^this, sigma = active rival slots / stores left.
	PriceScarcityElasticity float64 `json:"priceScarcityElasticity"`
	// ... but at most to this multiple of today's price level.
	ScarcityRiseCap float64 `json:"scarcityRiseCap"`
	// A rival that neither led nor won a round once this share of the stores was auctioned is not counted as
	// demand (absent teams keep their cash forever). Patient snipers lead late: keep it well above 0.25.
	InactiveAfterFrac float64 `json:"inactiveAfterFrac"`
	// Chance that a future attempt at the room's price wins, before scarcity and our losses scale it.
	WinProbBase float64 `json:"winProbBase"`
	// Each round we bid on and lost multiplies that chance by LossDecay (we are being outbid: wait less).
	LossDecay float64 `json:"lossDecay"`
	// Cost of ending the auction without a store (DNQ), in units of the starting balance.
	DNQPenalty float64 `json:"dnqPenalty"`
	// The first bid starts at PriceMarkup x the room's expected price (at least the minimum valid bid) ...
	PriceMarkup float64 `json:"priceMarkup"`
	// ... and sits this far between that and our cap (0 = the room price, 1 = the cap).
	SnipeShade float64 `json:"snipeShade"`
	// Bid the amount that maximizes P(win) x (cap - bid) against the competing bids of the last rounds
	// (false: fixed SnipeShade / RecoveryShade).
	ShadeFromBids bool `json:"shadeFromBids"`
	// After we led and were outbid, bid again (an ascending fight up to our cap); false = only when urgent.
	OutbidRecovery bool `json:"outbidRecovery"`
	// After a refusal or being outbid: the next bid sits this far between the high bid and our cap.
	RecoveryShade float64 `json:"recoveryShade"`
	// The last bid goes at EndsAt - lead, lead = max(SnipeLeadMs, LeadRTTMult x round trip + LeadMarginMs);
	// the first bid one cooldown (or round trip) + LeadMarginMs earlier, so a recovery bid still fits.
	SnipeLeadMs  int64   `json:"snipeLeadMs"`
	LeadRTTMult  float64 `json:"leadRttMult"`
	LeadMarginMs int64   `json:"leadMarginMs"`
	// With no store yet: at most this many chances left (or fewer than the active rivals with no store and at
	// least our cash) = bid everything we can afford, at once; at most this many plus those rivals = bid the cap.
	DNQSafetyRounds int `json:"dnqSafetyRounds"`
	// Cash kept per store for its first contracts: this many ticks of expected purchases.
	WorkingCapitalTicks int `json:"workingCapitalTicks"`

	// ---- pricing ----

	// Weight of the reputation discount (0 = monopoly price, 1 = the formula of strategy.md 4.3).
	RepWeight float64 `json:"repWeight"`
	// Ticks of future profit a rating point is credited with, at most (ratings saturate; keeps the discount sane).
	RepHorizonCap int `json:"repHorizonCap"`
	// Never price more than this fraction below the zone average.
	MaxUndercut float64 `json:"maxUndercut"`
	// Never price below unit cost x (1 + MinMargin).
	MinMargin float64 `json:"minMargin"`
	// Shield price = ceil(ShieldFactor x estimated reservation price) + ShieldMargin (covers a wrong k).
	ShieldFactor float64 `json:"shieldFactor"`
	ShieldMargin int64   `json:"shieldMargin"`
	// With short stock, raise the price to clear the shelf, but not beyond zone average x (1 + this).
	ClearMaxOverAvg float64 `json:"clearMaxOverAvg"`
	// Selling ticks per store used to probe the demand line, alternating price x (1 -/+ ProbeSpread).
	ProbeTicks  int     `json:"probeTicks"`
	ProbeSpread float64 `json:"probeSpread"`

	// ---- supply ----

	// Cancel an ACTIVE contract after tick endTick-1 (refund of 2 ticks for 1 delivery) when stock covers the tick.
	CancelLast bool `json:"cancelLast"`
	// Offer = listed price + OfferPremium (queue priority on the cheap drill).
	OfferPremium int64 `json:"offerPremium"`
	// Target shelf stock after shopping, in ticks of expected sales.
	BufferTicks float64 `json:"bufferTicks"`
	// The gap to the target stock is closed over this many ticks.
	BufferAdjustTicks float64 `json:"bufferAdjustTicks"`
	// Contracted flow = expected sales x (1 + SupplyMargin).
	SupplyMargin float64 `json:"supplyMargin"`
	// Contracts signed per store per tick, at most; smallest contract worth signing (units per tick).
	MaxTranches int `json:"maxTranches"`
	MinTranche  int `json:"minTranche"`
	// Longest contract we sign, in ticks; 0 = the server's cap.
	DurCap int `json:"durCap"`
	// Duration used while the server's cap is unknown (the probe failed and no hint).
	FallbackDur int `json:"fallbackDur"`
	// Cash never spent on contracts.
	CashReserve int64 `json:"cashReserve"`
	// A drill that left us queued is avoided for this many ticks (doubled at each repeat, at most 16x).
	AvoidTicks int `json:"avoidTicks"`
	// After this many ticks with no stock, no incoming contract and no visible free capacity, queue anyway.
	BlindAfterTicks int `json:"blindAfterTicks"`

	// ---- supply tactics (card #21) ----

	// Cancel penalty (percent) assumed until our own cancels measured it (it is not readable). Only one small
	// "probe" cancel is ever decided on it; every later cancel uses the measured value.
	PenaltyPrior int `json:"penaltyPrior"`
	// Premium over the listed price at tick 0 on drills cheaper than the estimated clearing price (everyone
	// signs at once there). Elsewhere OfferPremium applies to contested drills and UncontestedPremium to the rest.
	Tick0Premium       int64 `json:"tick0Premium"`
	UncontestedPremium int64 `json:"uncontestedPremium"`
	// On a contested drill at least BusyUtil full, offer BusyPremium (the crowd there offers +1/+2).
	BusyPremium int64   `json:"busyPremium"`
	BusyUtil    float64 `json:"busyUtil"`
	// Shortest contract when cash is short (below it the quantity shrinks instead).
	MinCashDur int `json:"minCashDur"`
	// Highest premium over the listed price ever offered (learned escalation after being queued).
	MaxPremium int64 `json:"maxPremium"`
	// A learned premium falls back by one after this many ticks without being queued at that drill.
	PremDecayTicks int `json:"premDecayTicks"`
	// Share of the population's demand pool the whole room buys: sets the clearing drill price
	// (drills cheaper than it are contested).
	RoomDemandFrac float64 `json:"roomDemandFrac"`
	// Never take more than (1 - FreeSlack) of a drill's visible free capacity in one contract (a "pebble"
	// signed ahead of us would make an exact fit queue, all or nothing); contracts are split above TrancheQty.
	FreeSlack  float64 `json:"freeSlack"`
	TrancheQty int     `json:"trancheQty"`
	// A queued contract that missed its activation is no longer counted as supply (a replacement is signed);
	// it is kept as an option and cancelled only when it can no longer deliver (or cash is needed), at most
	// MaxQueueCancels such early cancels per store in 10 ticks.
	MaxQueueCancels int `json:"maxQueueCancels"`
	// Last contracts of the game end at T+1 (refund value counted in the score) when the penalty is below 50%.
	EndOverrun bool `json:"endOverrun"`
	// When the measured penalty is at most FreeCancelPct, a queued contract costs (almost) nothing to cancel:
	// a missed one is cancelled at once and offers carry no busy premium or escalation (queueing is free).
	FreeCancelPct int `json:"freeCancelPct"`
}

// DefaultParams are the values used without a parameter file (also bot/params/default.json).
func DefaultParams() Params {
	return Params{
		DefaultTicks:      50,
		ValueRealization:  0.6,
		PriorAvgFrac:      0.55,
		AvgSmooth:         0.5,
		AssumedZoneRivals: 3,

		BlindTicks:              500,
		PriorPriceFrac:          0.5,
		PriceTrend:              0.97,
		PriceValueElasticity:    0.6,
		PriceScarcityElasticity: 1,
		ScarcityRiseCap:         1.5,
		InactiveAfterFrac:       0.5,
		WinProbBase:             0.5,
		LossDecay:               0.95,
		DNQPenalty:              3,
		PriceMarkup:             1,
		SnipeShade:              0.3,
		ShadeFromBids:           true,
		OutbidRecovery:          false,
		RecoveryShade:           0.5,
		SnipeLeadMs:             500,
		LeadRTTMult:             1,
		LeadMarginMs:            100,
		DNQSafetyRounds:         3,
		WorkingCapitalTicks:     3,

		RepWeight:       1,
		RepHorizonCap:   100,
		MaxUndercut:     0.15,
		MinMargin:       0.05,
		ShieldFactor:    2,
		ShieldMargin:    1,
		ClearMaxOverAvg: 0.3,
		ProbeTicks:      2,
		ProbeSpread:     0.08,

		CancelLast:        true,
		OfferPremium:      1,
		BufferTicks:       1,
		BufferAdjustTicks: 3,
		SupplyMargin:      0.05,
		MaxTranches:       3,
		MinTranche:        5,
		DurCap:            0,
		FallbackDur:       5,
		CashReserve:       200,
		AvoidTicks:        3,
		BlindAfterTicks:   2,

		PenaltyPrior:       core.DefCancelPenaltyPct,
		Tick0Premium:       2,
		UncontestedPremium: 0,
		BusyPremium:        2,
		BusyUtil:           0.6,
		MinCashDur:         5,
		MaxPremium:         6,
		PremDecayTicks:     10,
		RoomDemandFrac:     0.5,
		FreeSlack:          0.1,
		TrancheQty:         80,
		MaxQueueCancels:    2,
		EndOverrun:         true,
		FreeCancelPct:      5,
	}
}

// ParseParams reads a parameter object on top of the defaults.
func ParseParams(raw json.RawMessage) (Params, error) {
	p := DefaultParams()
	if len(bytes.TrimSpace(raw)) == 0 || string(bytes.TrimSpace(raw)) == "null" {
		return p, nil
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&p); err != nil {
		return p, fmt.Errorf("spice params: %w", err)
	}
	return p, p.validate()
}

func (p Params) validate() error {
	switch {
	case p.SnipeShade < 0, p.SnipeShade > 1, p.RepWeight < 0, p.MaxUndercut < 0, p.MaxUndercut >= 1,
		p.AvgSmooth < 0, p.AvgSmooth > 1, p.ShieldFactor < 1, p.BufferAdjustTicks <= 0, p.MaxTranches < 1,
		p.MinTranche < 1, p.DefaultTicks < 1, p.FallbackDur < 2, p.WorkingCapitalTicks < 1, p.SnipeLeadMs < 0,
		p.PriorAvgFrac <= 0, p.PriorAvgFrac >= 1, p.ValueRealization <= 0,
		p.BlindTicks < 1, p.PriorPriceFrac < 0, p.PriceTrend <= 0, p.PriceValueElasticity < 0, p.PriceScarcityElasticity < 0, p.ScarcityRiseCap < 1, p.InactiveAfterFrac < 0, p.InactiveAfterFrac > 1, p.WinProbBase <= 0,
		p.WinProbBase > 1, p.LossDecay <= 0, p.LossDecay > 1, p.DNQPenalty < 0, p.PriceMarkup < 0, p.LeadRTTMult < 0,
		p.LeadMarginMs < 0, p.DNQSafetyRounds < 0, p.RecoveryShade <= 0, p.RecoveryShade > 1,
		p.PenaltyPrior < 0, p.PenaltyPrior > 100, p.Tick0Premium < 0,
		p.UncontestedPremium < 0, p.MaxPremium < 0, p.PremDecayTicks < 1, p.RoomDemandFrac <= 0, p.FreeSlack < 0,
		p.FreeSlack >= 1, p.TrancheQty < 1, p.MaxQueueCancels < 0, p.AvoidTicks < 0,
		p.FreeCancelPct < 0, p.FreeCancelPct > 100:
		return fmt.Errorf("spice params: a value is out of range: %+v", p)
	}
	return nil
}
