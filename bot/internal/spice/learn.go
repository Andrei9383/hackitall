package spice

import "hackitall/bot/internal/core"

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
