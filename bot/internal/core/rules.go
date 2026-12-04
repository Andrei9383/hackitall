package core

import "math"

// The engine's arithmetic, in one place, so the simulator and every strategy compute the same numbers
// as the server (spicerush/game-server/.../service/SimulationEngine.java, ContractRefundCalculator.java).

// Defaults of the settings a player cannot read. The organizers may change them: strategies calibrate
// them from their own sales and rating changes, and fall back to these.
const (
	DefDemandPerCustomer = 1.5
	DefElasticityK       = 3.0
	DefFulfillmentTarget = 0.8
	DefFulfillReward     = 0.02
	DefStockoutPenalty   = 0.05
	DefRatingDeltaScale  = 0.05
	DefInitialRating     = 3.0
	DefMinRating         = 0.5
	DefMaxRating         = 5.0
	DefCancelPenaltyPct  = 20
	DefMaxDurFraction    = 0.1
)

// JavaRound is Java's Math.round for the non-negative values the engine rounds: floor(x + 0.5).
func JavaRound(x float64) int {
	return int(math.Floor(x + 0.5))
}

// Customers a store gets from a zone: round(population * rating / sum of the ratings of the zone's owned stores).
func Customers(population int, rating, ratingSum float64) int {
	if ratingSum <= 0 {
		return 0
	}
	return JavaRound(float64(population) * rating / ratingSum)
}

// WillingDemand of a zone's customers at a price: round(round(customers*perCustomer) * max(0, 1 - price/reservation)).
// reservation = k * average listed supplier price.
func WillingDemand(customers int, perCustomer float64, price int64, reservation float64) int {
	pool := JavaRound(float64(customers) * perCustomer)
	if reservation <= 0 {
		return pool
	}
	return JavaRound(float64(pool) * math.Max(0, 1-float64(price)/reservation))
}

// Refund of a contract cancelled when the last completed tick is `tick` (also its value in the score).
// startTick < 0 means QUEUED. A QUEUED contract is worth its full duration until endTick, then nothing;
// an ACTIVE one is worth duration - (tick - startTick) ticks: one more than the deliveries it still owes.
func Refund(price int64, qty, duration int, startTick, endTick, tick int64, penaltyPct int) int64 {
	if startTick < 0 && tick >= endTick {
		return 0
	}
	perTick := price * int64(qty)
	remaining := int64(duration)
	if startTick >= 0 {
		remaining = int64(duration) - (tick - startTick)
		if remaining < 0 {
			remaining = 0
		}
	}
	cost := perTick * remaining
	penalty := cost/100*int64(penaltyPct) + (cost%100)*int64(penaltyPct)/100
	refund := cost - penalty
	if original := perTick * int64(duration); refund > original {
		refund = original
	}
	if refund < 0 {
		refund = 0
	}
	return refund
}

// FulfillmentDelta is the rating change from serving `sold` of `willing` units this tick.
func FulfillmentDelta(willing, sold int, target, reward, penalty float64) float64 {
	if willing <= 0 {
		return 0
	}
	f := float64(sold) / float64(willing)
	if f >= target {
		return (f - target) * reward
	}
	return -(target - f) * penalty
}
