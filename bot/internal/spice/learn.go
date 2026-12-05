package spice

import (
	"math"

	"hackitall/bot/internal/core"
)

// Card #83: diagnostics of the demand learning (report only, no behaviour). They answer whether stock-capped
// ticks bias the demand line, how often the no-sale rescue fires and how long a store stays frozen (stock on
// the shelf, a selling price, nothing sold).

type learnDiag struct {
	selling     int // observed selling ticks (price below the shield) of our stores
	censored    int // of them, ticks the shelf ran dry (sales are a lower bound of demand)
	floorRaises int // censored ticks that raised the demand per customer (lower-bound update)
	samples     int // clean ticks added to the demand-line fit
	noSale      int // ticks with stock left, a selling price and nothing sold (noSaleTick)
	rescues     int // NoSaleRescue resets of the demand line and the rivals' average
	maxStreak   int // longest run of consecutive no-sale ticks of one store
}

// report copies the diagnostics into the strategy report.
func (d *learnDiag) report(rep map[string]float64) {
	rep["learn_selling_ticks"] = float64(d.selling)
	rep["learn_censored_ticks"] = float64(d.censored)
	rep["learn_floor_raises"] = float64(d.floorRaises)
	rep["learn_samples"] = float64(d.samples)
	rep["nosale_ticks"] = float64(d.noSale)
	rep["nosale_rescues"] = float64(d.rescues)
	rep["nosale_max_streak"] = float64(d.maxStreak)
}

// prior returns v when set (> 0), else the engine default d.
func prior(v, d float64) float64 {
	if v > 0 {
		return v
	}
	return d
}

func (m *model) priorK() float64   { return prior(m.p.ElasticityKPrior, core.DefElasticityK) }
func (m *model) priorDpc() float64 { return prior(m.p.DemandPerCustPrior, core.DefDemandPerCustomer) }

// ---- NoSaleDescent (card #83) ----
//
// A tick with stock on the shelf, our price confirmed in force and no sale says only that the reservation price
// is at most that price (the engine's demand has no noise: willing = round(pool x max(0, 1 - p/R))). Such a
// tick is a censored observation: fitting its 0 as a point on the demand line pulls the line up at high prices
// (R too high, the next price too high, another zero: the freeze). With NoSaleDescent the zero is kept out of the
// fit, the store's price stays below the lowest price nobody bought at, and after a no-sale tick the price
// descends geometrically toward the cheapest supplier price until something sells. Measured trigger: k well
// below 3 (scenario k=2.24, dpc=1.12: 48 ticks of 48 without a sale, the default line's monopoly price being
// above the real reservation price).

// descentStep is the share of the distance to the floor kept after each no-sale tick.
const descentStep = 0.8

// noSaleSeen records a confirmed no-sale tick at price p for the store.
func (t *track) noSaleSeen(p int64) {
	if t.zeroTop <= 0 || p < t.zeroTop {
		t.zeroTop = p
	}
	t.descentFrom = p
}

// saleSeen records a tick that sold at price p.
func (t *track) saleSeen(p int64) {
	t.descentFrom = 0
	if t.zeroTop > 0 && p >= t.zeroTop {
		t.zeroTop = 0 // somebody bought at or above the bound: it was a rounding artefact
	}
}

// noSaleCap applies NoSaleDescent to a chosen price (shield: the search chose not to sell).
func (s *Spice) noSaleCap(ix *index, t *track, price int64, shield bool) (int64, bool) {
	if !s.p.NoSaleDescent {
		return price, shield
	}
	floor := ix.minPrice + 1
	if t.descentFrom > 0 && t.descentFrom > floor && t.noSale >= s.p.NoSaleDescentAfter {
		c := floor + int64(math.Floor(descentStep*float64(t.descentFrom-floor)))
		if c < t.descentFrom && (shield || price > c) {
			price, shield = c, false
		}
	}
	if s.p.NoSaleBoundCap && !shield && t.zeroTop > 0 && price >= t.zeroTop && t.zeroTop-1 >= floor {
		price = t.zeroTop - 1
	}
	return price, shield
}
