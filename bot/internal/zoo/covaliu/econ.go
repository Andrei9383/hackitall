package covaliu

import "math"

// Port of covaliu's spicebot/internal/game/econ.go @ d9ff9a4: their copy of the engine's formulas, kept as
// they wrote it (their Customers falls back to pop/owned when the rating sum is 0, unlike core.Customers).
// Their live runner starts from DefaultParams and only overwrites MaxStoresPerTeam and StartingBalance from
// the auction settings (runner.go:102, 254-257): demand, k and rating scales are never calibrated.

type gameParams struct {
	DemandPerCustomer   float64
	K                   float64
	FulfillmentTarget   float64
	RewardScale         float64
	PenaltyScale        float64
	RatingDeltaScale    float64
	MinRating           float64
	MaxRating           float64
	InitialRating       float64
	CancelPenaltyPct    int64
	MaxContractFraction float64
	StartingBalance     int64
	MaxStoresPerTeam    int
}

func defaultGameParams() gameParams {
	return gameParams{
		DemandPerCustomer:   1.5,
		K:                   3,
		FulfillmentTarget:   0.8,
		RewardScale:         0.02,
		PenaltyScale:        0.05,
		RatingDeltaScale:    0.05,
		MinRating:           0.5,
		MaxRating:           5.0,
		InitialRating:       3.0,
		CancelPenaltyPct:    20,
		MaxContractFraction: 0.1,
		StartingBalance:     100000,
		MaxStoresPerTeam:    2,
	}
}

func jRound(x float64) int64 { return int64(math.Floor(x + 0.5)) }

func customers(pop int, rating, totalRating float64, ownedInZone int) int {
	if totalRating > 0 {
		return int(jRound(float64(pop) * rating / totalRating))
	}
	return pop / ownedInZone
}

func (p gameParams) Pool(customers int) int {
	return int(jRound(float64(customers) * p.DemandPerCustomer))
}

func (p gameParams) Reservation(avgWholesale float64) float64 { return p.K * avgWholesale }

func (p gameParams) Fraction(price int64, avgWholesale float64) float64 {
	if avgWholesale <= 0 || p.K <= 0 {
		return 1
	}
	return math.Max(0, 1-float64(price)/(p.K*avgWholesale))
}

func willing(pool int, fraction float64) int { return int(jRound(float64(pool) * fraction)) }

func (p gameParams) FulfillmentDelta(demanded, sold int) float64 {
	if demanded <= 0 {
		return 0
	}
	f := float64(sold) / float64(demanded)
	if f >= p.FulfillmentTarget {
		return (f - p.FulfillmentTarget) * p.RewardScale
	}
	return -(p.FulfillmentTarget - f) * p.PenaltyScale
}

func (p gameParams) Clamp(r float64) float64 { return math.Min(p.MaxRating, math.Max(p.MinRating, r)) }

func (p gameParams) MaxDuration(playingTicks int64) int64 {
	capF := int64(math.Floor(float64(playingTicks) * p.MaxContractFraction))
	m := playingTicks
	if capF < m {
		m = capF
	}
	if m < 1 {
		m = 1
	}
	return m
}

// allocateStock: proportional whole-unit shares, leftovers to the largest remainders, ties to the lower index.
func allocateStock(stock int, demand []int) []int {
	alloc := make([]int, len(demand))
	var total int64
	for _, d := range demand {
		total += int64(d)
	}
	if total == 0 || stock == 0 {
		return alloc
	}
	available := int64(stock)
	if total < available {
		available = total
	}
	leftover := available
	rem := make([]int64, len(demand))
	idx := make([]int, len(demand))
	for i, d := range demand {
		num := available * int64(d)
		alloc[i] = int(num / total)
		leftover -= int64(alloc[i])
		rem[i] = num % total
		idx[i] = i
	}
	for i := 1; i < len(idx); i++ {
		for j := i; j > 0; j-- {
			a, b := idx[j-1], idx[j]
			if rem[b] > rem[a] || (rem[b] == rem[a] && b < a) {
				idx[j-1], idx[j] = b, a
			} else {
				break
			}
		}
	}
	for i := int64(0); i < leftover; i++ {
		alloc[idx[i]]++
	}
	return alloc
}

// contract mirrors their game.Contract.
type contract struct {
	ID            int64
	SupplierID    int64
	StoreID       int64
	Qty           int
	OfferedPrice  int64
	Duration      int64
	SubmittedTick int64
	StartTick     int64 // -1 while QUEUED
	EndTick       int64
	Status        string
}

func refund(c *contract, currentTick int64, penaltyPct int64) int64 {
	if c.StartTick < 0 && currentTick >= c.EndTick {
		return 0
	}
	costPerTick := c.OfferedPrice * int64(c.Qty)
	original := costPerTick * c.Duration
	remaining := c.Duration
	if c.StartTick >= 0 {
		elapsed := currentTick - c.StartTick
		remaining = c.Duration - elapsed
		if remaining < 0 {
			remaining = 0
		}
	}
	remCost := costPerTick * remaining
	penalty := (remCost/100)*penaltyPct + (remCost%100)*penaltyPct/100
	v := remCost - penalty
	if v > original {
		v = original
	}
	if v < 0 {
		v = 0
	}
	return v
}
