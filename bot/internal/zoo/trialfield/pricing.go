package trialfield

import (
	"math"

	"hackitall/bot/internal/core"
	"hackitall/bot/internal/zoo/kit"
)

// Pricing: the tick-0 price of the family, then the family's measured price curve (a multiple of the cheapest
// list price per tenth of the game), reached through a warm-up descent, with the measured oscillation; a
// scarcity bump when the shelf will not cover the expected sales; a shield price while empty (teamd).

// curveAt interpolates the curve at a fraction of the game (points at the centre of each tenth).
func curveAt(curve []float64, frac float64) float64 {
	n := len(curve)
	if n == 0 {
		return 2
	}
	if n == 1 {
		return curve[0]
	}
	x := frac*float64(n) - 0.5
	if x <= 0 {
		return curve[0]
	}
	if x >= float64(n-1) {
		return curve[n-1]
	}
	i := int(x)
	f := x - float64(i)
	return curve[i]*(1-f) + curve[i+1]*f
}

// target is the steady price of a store at tick t.
func (b *bot) target(o *core.Obs, m core.MyStore, T int64) int64 {
	c := float64(cheapest(o))
	if b.p.CurveRefR > 0 { // card #143: the curve on R / CurveRefR (R = 3 x average list) instead of the cheapest drill
		c = kit.Reservation(o) / b.p.CurveRefR
	}
	frac := (float64(o.Tick) + 0.5) / float64(T)
	p := c * curveAt(b.p.Curve, frac)
	if b.p.RatingGain > 0 && m.Rating > b.p.RatingKnee {
		p += b.p.RatingGain * (m.Rating - b.p.RatingKnee)
	}
	return int64(math.Round(p))
}

func (b *bot) tick0Price(o *core.Obs, m core.MyStore, T int64) int64 {
	R := kit.Reservation(o)
	switch b.p.Tick0Mode {
	case "ceilR":
		return int64(math.Ceil(R))
	case "ceilR1":
		return int64(math.Ceil(R)) + 1
	case "shield":
		return int64(b.p.Tick0Value)
	case "ceilRx": // regular / Diana v2: 3 x ceil(R) (189 / 207 on the trial maps, 210 on T Twenty-Four)
		return int64(b.p.Tick0Value) * int64(math.Ceil(R))
	case "ceilkR1": // Regular / Team A v2: ceil(k x R) + 1 (198 / 189 / 207 / 210 / 205 in the five exports, card #136)
		return int64(math.Ceil(b.p.Tick0Value*R-1e-9)) + 1
	case "avg9":
		return int64(b.p.Tick0Value) * int64(math.Round(kit.AvgListed(o)))
	case "fracR":
		return int64(math.Round(b.p.Tick0Value * R))
	case "cheapestAdd":
		return cheapest(o) + int64(b.p.Tick0Value)
	case "none":
		return 0
	}
	return b.target(o, m, T)
}

// nextDelivery: units our live contracts deliver to a store at tick u.
func (b *bot) delivery(o *core.Obs, store, u int64) int {
	n := 0
	for _, c := range o.Contracts {
		if c.StoreID != store || b.pendingCancel(o, c.ID) {
			continue
		}
		start := c.StartTick
		if start < 0 {
			if c.EndTick-int64(c.Duration) < o.Tick && b.p.CancelStuck {
				continue // queued for a tick already: it is being cancelled
			}
			start = o.Tick + 1
		}
		if start+1 <= u && u <= c.EndTick {
			n += c.Qty
		}
	}
	return n
}

func (b *bot) pricing(o *core.Obs) []core.Action {
	if len(o.Mine) == 0 || len(o.Suppliers) == 0 {
		return nil
	}
	if o.Tick == 0 && !b.p.Tick0Supply {
		return nil // teamd: nothing at all at tick 0
	}
	T := estT(o)
	var acts []core.Action
	for _, m := range o.Mine {
		p := b.priceFor(o, m, T)
		if p <= 0 {
			continue
		}
		p = min(max(p, 1), 1_000_000)
		last, had := b.lastPrice[m.ID]
		b.lastPrice[m.ID] = p
		if had && b.priced[m.ID] && last == p {
			continue
		}
		b.priced[m.ID] = true
		acts = append(acts, core.Action{Kind: core.SetPrice, Store: m.ID, Price: p})
		b.stats["priceChanges"]++
	}
	return acts
}

func (b *bot) priceFor(o *core.Obs, m core.MyStore, T int64) int64 {
	if b.p.FixedAdd > 0 {
		return cheapest(o) + b.p.FixedAdd
	}
	t := o.Tick
	if !b.priced[m.ID] && (t == 0 || b.p.Tick0Mode == "shield") && b.p.Tick0Mode != "curve" {
		if p := b.tick0Price(o, m, T); p > 0 || t == 0 {
			return p
		}
	}
	tgt := b.target(o, m, T)
	next := b.delivery(o, m.ID, t+1)
	if b.p.ShieldEmpty && m.Stock == 0 && next == 0 {
		return b.p.ShieldPrice
	}
	prev, had := b.lastPrice[m.ID]
	if b.p.ShieldEmpty && !b.stocked[m.ID] {
		// out of the shield for the first time: start high and walk down (teamd: 57-67, then -1..-5 a tick)
		b.stocked[m.ID] = true
		prev, had = int64(math.Round(float64(tgt)*1.6)), true
	}
	p := tgt
	warm := false
	if had && b.p.WarmupStep > 0 && prev > tgt && prev < b.p.ShieldPrice {
		p = prev - int64(math.Round(b.p.WarmupStep))
		if b.p.WarmupNoise > 0 {
			p += b.Rng.Int63n(2*b.p.WarmupNoise+1) - b.p.WarmupNoise
		}
		if p < tgt {
			p = tgt
		}
		warm = p > tgt
	}
	if !warm && b.p.OscProb > 0 && b.p.OscAmp > 0 && b.Rng.Float64() < b.p.OscProb {
		if b.Rng.Intn(2) == 0 {
			p += b.p.OscAmp
		} else {
			p -= b.p.OscAmp
		}
	}
	if b.p.ScarceBump > 0 && float64(m.Stock+next) < b.need(o, m, p) {
		if bump := int64(math.Round(float64(tgt) * (1 + b.p.ScarceBump))); p < bump {
			p = bump
		}
	}
	return p
}
