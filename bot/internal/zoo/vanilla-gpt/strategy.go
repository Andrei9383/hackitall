// Package vanillagpt implements the vanilla-gpt Spice Rush house.
package vanillagpt

import (
	"encoding/json"
	"fmt"
	"math"

	"hackitall/bot/internal/core"
)

const name = "vanilla-gpt"

type params struct {
	BidLeadMs    int64   `json:"bidLeadMs"`
	BidBudget    float64 `json:"bidBudget"`
	ContractSpan int     `json:"contractSpan"`
}

type strategy struct {
	params params

	bids      map[int64]bidAttempt
	nextBid   int64
	priced    map[int64]int64
	priceTick int64

	tradeTick   int64
	durationCap int
	probed      bool
	pressure    map[int64]float64
	cancelled   map[int64]int64
	lastOrder   map[orderKey]bool
	lastOrderAt int64
	previous    map[int64]saleForecast
	rivalFactor map[int64]float64
	teamRevenue map[string]int64
	rivalSales  map[string]float64
	samples     []demandSample
	reservation float64
	demandScale float64
	sampledTick int64
}

var _ core.Strategy = (*strategy)(nil)

func init() { core.Register(name, newStrategy) }

func newStrategy(raw json.RawMessage, _ int64) (core.Strategy, error) {
	p := params{BidBudget: 0.87, ContractSpan: 60}
	if len(raw) != 0 {
		var fields map[string]json.RawMessage
		if err := json.Unmarshal(raw, &fields); err != nil {
			return nil, err
		}
		if fields == nil {
			return nil, fmt.Errorf("%s parameters must be a JSON object", name)
		}
		for key, value := range fields {
			var dst any
			switch key {
			case "bidLeadMs":
				dst = &p.BidLeadMs
			case "bidBudget":
				dst = &p.BidBudget
			case "contractSpan":
				dst = &p.ContractSpan
			default:
				return nil, fmt.Errorf("%s: unknown parameter %q", name, key)
			}
			if string(value) == "null" {
				return nil, fmt.Errorf("%s: %s requires a number", name, key)
			}
			if err := json.Unmarshal(value, dst); err != nil {
				return nil, fmt.Errorf("%s: %s: %w", name, key, err)
			}
		}
	}
	if p.BidLeadMs < 0 || p.BidBudget <= 0 || p.BidBudget >= 1 || p.ContractSpan < 2 || p.ContractSpan > 256 {
		return nil, fmt.Errorf("%s: bidLeadMs must be nonnegative, bidBudget between 0 and 1, and contractSpan between 2 and 256", name)
	}
	return &strategy{
		params: p, bids: make(map[int64]bidAttempt), priced: make(map[int64]int64),
		tradeTick: -1, priceTick: -1, sampledTick: -1, lastOrderAt: -1,
		pressure: make(map[int64]float64), cancelled: make(map[int64]int64), lastOrder: make(map[orderKey]bool),
		previous: make(map[int64]saleForecast), rivalFactor: make(map[int64]float64),
		teamRevenue: make(map[string]int64), rivalSales: make(map[string]float64), demandScale: core.DefDemandPerCustomer,
	}, nil
}

func (s *strategy) Name() string { return name }

func (s *strategy) Act(o *core.Obs) ([]core.Action, int64) {
	switch o.Phase {
	case core.Auction:
		return s.auction(o)
	case core.Playing:
		return s.trade(o), 0
	default:
		return nil, 0
	}
}

func wholesale(o *core.Obs) (average float64, cheapest int64, capacity int) {
	var count int
	for _, supplier := range o.Suppliers {
		if supplier.Price <= 0 || supplier.Capacity <= 0 {
			continue
		}
		average += float64(supplier.Price)
		count++
		capacity += supplier.Capacity
		if cheapest == 0 || supplier.Price < cheapest {
			cheapest = supplier.Price
		}
	}
	if count != 0 {
		average /= float64(count)
	}
	return
}

func positive[T ~int | ~int64 | ~float64](x, fallback T) T {
	if x > 0 {
		return x
	}
	return fallback
}

func bounded(x, low, high float64) float64 { return max(low, min(x, high)) }

func retailPrice(p float64) int64 { return int64(bounded(math.Round(p), 1, 1_000_000)) }

func forecastLength(o *core.Obs) int {
	return positive(o.Set.PlayingTicks, positive(o.Set.MaxContractDur, 5)*10)
}
