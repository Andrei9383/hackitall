// Package creeper is a zoo caricature of the patient undercutter: it stays a little under its zones'
// average price for the whole game, profitably (unlike dumper, which sells barely above cost). Rival prices
// are hidden, so it steers by its own rating: one tick's rating change is about +0.004 (served demand)
// + 0.05 × (average − price) / average, so it nudges its price until its rating climbs by Climb per tick
// (≈ 8 % under the average by default). In a long game that compounds to 5.0 while houses priced above
// the average sink; a house that cannot see prices only notices a slow loss of rating.
//
// The same controller with other defaults is capholder (bot/internal/zoo/capholder): Register builds both.
package creeper

import (
	"encoding/json"
	"math"

	"hackitall/bot/internal/core"
	"hackitall/bot/internal/zoo/kit"
)

// Params of the controller.
type Params struct {
	Climb      float64 `json:"climb"`      // wanted rating change per tick below CapAt
	Gain       float64 `json:"gain"`       // share of the estimated price error corrected per tick
	MaxStep    float64 `json:"maxStep"`    // largest relative price change per tick
	CapAt      float64 `json:"capAt"`      // at or above this rating, stop undercutting
	Raise      float64 `json:"raise"`      // and raise the price by this share per tick (0 = hold)
	EndShare   float64 `json:"endShare"`   // the last max(3, EndShare × game length) ticks: price (R + c) / 2 (0 = never)
	MinShare   float64 `json:"minShare"`   // never below this share of (R + c) / 2: it follows a falling average only so far
	Under      float64 `json:"under"`      // when rivals' prices are public: this share under their average
	StartShare float64 `json:"startShare"` // first price, × the reservation price
	BidShare   float64 `json:"bidShare"`   // auction: bid this share of the starting cash, once per round
	Buffer     float64 `json:"buffer"`     // order expected sales × (1 + buffer)
}

// Defaults of creeper.
func Defaults() Params {
	return Params{Climb: 0.008, Gain: 0.5, MaxStep: 0.05, CapAt: 4.99, Raise: 0, EndShare: 0, MinShare: 0.75, Under: 0.08,
		StartShare: 0.47, BidShare: 0.3, Buffer: 0.2}
}

// Bot is the controller; exported for capholder.
type Bot struct {
	kit.Base
	name     string
	p        Params
	bidOn    map[int64]bool
	price    map[int64]float64
	prev     map[int64]float64
	lastTick int64
}

// Register registers a strategy name running this controller with the given defaults.
func Register(name string, def Params) {
	core.Register(name, func(raw json.RawMessage, seed int64) (core.Strategy, error) {
		p := def
		if err := kit.Decode(raw, &p); err != nil {
			return nil, err
		}
		b := &Bot{Base: kit.NewBase(seed), name: name, bidOn: map[int64]bool{}, price: map[int64]float64{},
			prev: map[int64]float64{}, lastTick: -1}
		p.BidShare = b.Jitter(p.BidShare, 0.2)
		p.Climb = b.Jitter(p.Climb, 0.15)
		b.p = p
		return b, nil
	})
}

func init() { Register("creeper", Defaults()) }

func (b *Bot) Name() string { return b.name }

func (b *Bot) Act(o *core.Obs) ([]core.Action, int64) {
	b.Observe(o)
	if o.Phase == core.Playing && o.Why == core.WhyTick && o.Tick != b.lastTick {
		b.lastTick = o.Tick
		for _, m := range o.Mine {
			b.price[m.ID] = b.next(o, m)
			b.prev[m.ID] = m.Rating
		}
	}
	acts := b.Prices(o, func(m core.MyStore) int64 { return b.sell(o, m.ID) })
	switch o.Phase {
	case core.Auction:
		a, wake := b.OnceBid(o, b.bidOn, int64(b.p.BidShare*float64(o.Set.StartingBalance)), kit.Reserve(o, 0.08))
		return append(acts, a...), wake
	case core.Playing:
		return append(acts, b.Supply(o, func(id int64) int64 { return b.sell(o, id) },
			kit.Supply{QtyFactor: 1 + b.p.Buffer, CancelStuck: true, Spread: true})...), 0
	}
	return acts, 0
}

func (b *Bot) sell(o *core.Obs, store int64) int64 {
	if p, ok := b.price[store]; ok {
		return int64(math.Round(p))
	}
	return int64(math.Round(b.p.StartShare * kit.Reservation(o)))
}

// next is the price for the coming tick.
func (b *Bot) next(o *core.Obs, m core.MyStore) float64 {
	cost := kit.UnitCost(o, m.ID)
	res := kit.Reservation(o)
	pstar := float64(kit.PStar(o, cost))
	lo, hi := math.Max(1.05*cost, b.p.MinShare*pstar), 0.95*res
	clamp := func(p float64) float64 { return math.Max(lo, math.Min(hi, p)) }
	if t := kit.Ticks(o, 0); t > 0 && b.p.EndShare > 0 &&
		float64(o.Tick) >= float64(t)-math.Max(3, b.p.EndShare*float64(t)) {
		return pstar // ratings only buy future customers: none left to buy
	}
	rivals, sum, n := false, 0.0, 0
	for _, z := range o.Zones {
		in := false
		for _, id := range z.Stores {
			in = in || id == m.ID
		}
		if !in {
			continue
		}
		for _, id := range z.Stores {
			for _, s := range o.Stores {
				if s.ID == id && id != m.ID && s.Owner != "" && s.Owner != o.Me {
					rivals = true
					if s.PublicPrice >= 0 {
						sum += float64(s.PublicPrice)
						n++
					}
				}
			}
		}
	}
	if !rivals {
		return pstar // alone: the rating does not change the customer split
	}
	if n > 0 {
		return clamp((1 - b.p.Under) * sum / float64(n))
	}
	p, ok := b.price[m.ID]
	if !ok {
		return clamp(b.p.StartShare * res)
	}
	prev, seen := b.prev[m.ID]
	switch {
	case !seen:
	case m.Rating >= b.p.CapAt:
		p *= 1 + b.p.Raise
	case m.Stock == 0:
		// the shelf ran dry: the rating fell for supply, not for price
	default:
		step := b.p.Gain * (b.p.Climb - (m.Rating - prev)) / core.DefRatingDeltaScale
		step = math.Max(-b.p.MaxStep, math.Min(b.p.MaxStep, step))
		p *= 1 - step
	}
	return clamp(p)
}
