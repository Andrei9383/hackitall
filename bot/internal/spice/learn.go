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

// ---- RewardCalibrate (card #83) ----
//
// The fulfillment reward scale matters (DB-changelog scales on the likely maps: knowing reward = 0.03 instead of
// assuming 0.02 is worth +2.3..2.9% total score on held-out seeds), but the sole sellers calibrateScales needs do
// not exist there (every zone has two owned stores or more). A store that is the only one *selling* in each of
// its zones this tick has no price term either: its rise is (fulfilled - target) x reward, exactly
// (1 - target) x reward when it served everyone. The other stores' public ratings show they sold nothing: their
// change is exactly 0 (nobody willing at their price) or exactly -target x stockoutPenaltyScale (willing demand,
// empty shelf). Early ticks, when most shelves are still empty, give many such samples.

// idleTol is the tolerance of an "exactly" on rating changes (the engine's doubles, as the feed reports them).
const idleTol = 1e-7

// soldNothing: the store's rating change this tick is that of a store that sold nothing.
func (m *model) soldNothing(st *core.Store, prev float64) bool {
	dr := st.Rating - prev
	if prev <= core.DefMinRating+1e-6 || prev >= core.DefMaxRating-1e-6 {
		return false // a clamp hides the change
	}
	if math.Abs(dr) < idleTol {
		return true
	}
	drop := core.DefFulfillmentTarget * m.stockoutPen()
	return math.Abs(dr+drop) < idleTol && prev-drop > core.DefMinRating+1e-6
}

// rewardFromLoneSellers adds a reward-scale sample for every store that rose while every other owned store of its
// zones sold nothing. Needs the stockout penalty scale (ScaleCalibrate measures it at tick 1, else the prior).
func (m *model) rewardFromLoneSellers(ix *index) {
	ps, o := m.pub, ix.o
	target := core.DefFulfillmentTarget
	for i := range o.Stores {
		st := &o.Stores[i]
		prev, ok := ps.prevRating[st.ID]
		if st.Owner == "" || !ok || !st.ZonesKnown || len(st.Zones) == 0 {
			continue
		}
		dr := st.Rating - prev
		if dr <= 1e-4 || st.Rating >= core.DefMaxRating-1e-9 || prev <= core.DefMinRating+1e-9 {
			continue
		}
		lone := true
		for _, zid := range st.Zones {
			z := ix.zone[zid]
			if z == nil {
				lone = false
				break
			}
			for _, sid := range z.Stores {
				r := ix.store[sid]
				if sid == st.ID || r == nil || r.Owner == "" {
					continue
				}
				p2, ok2 := ps.prevRating[sid]
				if !ok2 || !m.soldNothing(r, p2) {
					lone = false
					break
				}
			}
			if !lone {
				break
			}
		}
		if lone {
			ps.rewardSamples = appendCapped(ps.rewardSamples, dr/(1-target), 64)
		}
	}
}
