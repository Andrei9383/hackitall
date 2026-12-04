package spice

import (
	"bytes"
	"encoding/json"
	"fmt"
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

	// ---- auction ----

	// Bid cap for a store = Alpha x its value V (before the cash limits).
	Alpha float64 `json:"alpha"`
	// A store is "wanted" when it is in the top (free slots x Greed / stores left) of what is still for sale.
	Greed float64 `json:"greed"`
	// Cap multiplier for stores that are not wanted: we still take them when they are cheap.
	BargainFactor float64 `json:"bargainFactor"`
	// Share of the bidding budget the first store may take while we still want a second one.
	FirstStoreBudgetFrac float64 `json:"firstStoreBudgetFrac"`
	// Cap multiplier while more stores remain than every house's free slots together (prices collapse later).
	CollapseFactor float64 `json:"collapseFactor"`
	// The decisive bid is sent this many ms (server clock) before the round's deadline.
	SnipeLeadMs int64 `json:"snipeLeadMs"`
	// Where the decisive bid sits between "high bid + 1" (0) and our cap (1).
	SnipeShade float64 `json:"snipeShade"`
	// Early insurance bid as a fraction of the cap, placed once when a round opens; 0 = none.
	// Off by default: the leader cannot raise, so leading with a low bid blocks our own late bid.
	EarlyBidFrac float64 `json:"earlyBidFrac"`
	// With no store yet and at most this many stores still to come, bid everything we can afford, at once.
	DNQSafetyRounds int `json:"dnqSafetyRounds"`
	// Cash kept per store for its first contracts: this many ticks of expected purchases.
	WorkingCapitalTicks int `json:"workingCapitalTicks"`

	// ---- pricing ----

	// Weight of the reputation discount (0 = monopoly price, 1 = the formula of strategy.md 4.3).
	RepWeight float64 `json:"repWeight"`
	// Ticks of future profit a rating point is credited with, at most (ratings saturate; keeps the discount sane).
	RepHorizonCap int `json:"repHorizonCap"`
	// ... and at most this fraction of the game's length (0 = no such limit): a rating lead fades as rivals
	// climb too, faster in short games (league, card #20: 0.3 beats a fixed 100 at 50 and 200 ticks on finals40;
	// above 100 ticks of horizon finals40 loses at 500 ticks, the Default map gains: the cap stays 100).
	RepHorizonGame float64 `json:"repHorizonGame"`
	// Never price more than this fraction below the zone average.
	MaxUndercut float64 `json:"maxUndercut"`
	// Never price below unit cost x (1 + MinMargin).
	MinMargin float64 `json:"minMargin"`
	// Shield price = ceil(ShieldFactor x estimated reservation price) + ShieldMargin (covers a wrong k).
	ShieldFactor float64 `json:"shieldFactor"`
	ShieldMargin int64   `json:"shieldMargin"`
	// Unused since the exact price search (#20) weighs short stock itself; kept so older files still load.
	ClearMaxOverAvg float64 `json:"clearMaxOverAvg"`
	// Rivals' units sold in a zone = this x their customers' willing demand at their average price
	// (below 1 when rivals often run out of stock).
	RivalVolFactor float64 `json:"rivalVolFactor"`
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
	// A queued contract is cancelled when (deliveries left if it activated next tick) x this < 0.8 x duration.
	QueueValueFactor float64 `json:"queueValueFactor"`
	// A drill that left us queued is avoided for this many ticks.
	AvoidTicks int `json:"avoidTicks"`
	// After this many ticks with no stock, no incoming contract and no visible free capacity, queue anyway.
	BlindAfterTicks int `json:"blindAfterTicks"`
}

// DefaultParams are the values used without a parameter file (also bot/params/default.json).
func DefaultParams() Params {
	return Params{
		DefaultTicks:      50,
		ValueRealization:  0.8,
		PriorAvgFrac:      0.55,
		AvgSmooth:         0.5,
		AssumedZoneRivals: 3,

		Alpha:                0.5,
		Greed:                3,
		BargainFactor:        0.3,
		FirstStoreBudgetFrac: 0.6,
		CollapseFactor:       0.5,
		SnipeLeadMs:          350,
		SnipeShade:           0.5,
		EarlyBidFrac:         0,
		DNQSafetyRounds:      3,
		WorkingCapitalTicks:  3,

		RepWeight:       1,
		RepHorizonCap:   100,
		RepHorizonGame:  0.3,
		MaxUndercut:     0.15,
		MinMargin:       0.05,
		ShieldFactor:    2,
		ShieldMargin:    1,
		ClearMaxOverAvg: 0.3,
		RivalVolFactor:  1,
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
		QueueValueFactor:  1,
		AvoidTicks:        3,
		BlindAfterTicks:   2,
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
	case p.Alpha < 0, p.SnipeShade < 0, p.SnipeShade > 1, p.RepWeight < 0, p.MaxUndercut < 0, p.MaxUndercut >= 1,
		p.AvgSmooth < 0, p.AvgSmooth > 1, p.ShieldFactor < 1, p.BufferAdjustTicks <= 0, p.MaxTranches < 1,
		p.MinTranche < 1, p.DefaultTicks < 1, p.FallbackDur < 2, p.WorkingCapitalTicks < 1, p.SnipeLeadMs < 0,
		p.PriorAvgFrac <= 0, p.PriorAvgFrac >= 1, p.ValueRealization <= 0, p.FirstStoreBudgetFrac <= 0,
		p.FirstStoreBudgetFrac > 1, p.RivalVolFactor < 0, p.RepHorizonGame < 0:
		return fmt.Errorf("spice params: a value is out of range: %+v", p)
	}
	return nil
}
