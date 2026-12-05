// Package cornerer is an adversarial zoo bot: at tick 0 and whenever its contracts run out it buys the
// WHOLE free capacity of the cheapest drills at listed + 2..4 (above the usual listed + 1, so it activates
// first), with the longest contracts its cash allows, far beyond its own demand. What its shelves cannot
// hold is destroyed; the point is that nobody else gets the cheap supply and must queue or buy dearer.
//
// Otherwise a competent house: the brain (advkit, vanilla-opus-v2 by default) plays the whole game, with
// its own normal supply; it does not see the corner contracts (only the cash they took).
//
// priceMult > 0 and != 1 scales every price the brain sets (the rumoured "buy everything, sell at double"
// rival of card #93 is drills = all + priceMult 2; bot/params/zoo/hoarder-*.json).
//
// Card #98 adds switches for the broader readings of that rumour (bot/params/zoo/rush-*.json):
//   - rush > 0: "buy at first" in the auction. The brain's bids are replaced by bids at round open on every
//     store while a slot is free, up to rush x the starting cash per store (raised again when outbid).
//   - cornerUntil > 0: grab the drills only in the opening (ticks < cornerUntil; 1 = tick 0 only).
//   - priceMode "cost": price = priceMult x what a delivered unit cost the store ("sell at double what I
//     paid"), instead of priceMult x the brain's price.
//   - priceFrom > 0: the brain's own price until that tick, the multiplied price from then on (squeeze:
//     sell normally while rivals are short of stock, then charge double).
package cornerer

import (
	"encoding/json"
	"fmt"
	"math"
	"math/rand"
	"sort"

	"hackitall/bot/internal/core"
	"hackitall/bot/internal/zoo/advkit"
	"hackitall/bot/internal/zoo/kit"
)

// Params of cornerer.
type Params struct {
	advkit.Common
	Drills  int     `json:"drills"`  // corner up to this many of the cheapest drills
	Premium int64   `json:"premium"` // offered price = listed + premium; 0 = a random 2..4 per copy
	Keep    float64 `json:"keep"`    // cash never spent on cornering, share of the starting cash
	Chunks  int     `json:"chunks"`  // split each store's share of a drill into this many contracts
	// PriceMult scales the brain's SetPrice actions (0 or 1 = unchanged), at least 1 credit.
	PriceMult float64 `json:"priceMult"`
	// PriceMode: "" = brain x PriceMult; "cost" = PriceMult x the store's unit cost (needs PriceMult > 0).
	PriceMode string `json:"priceMode"`
	// PriceFrom: the multiplier applies from this tick on (0 = always).
	PriceFrom int64 `json:"priceFrom"`
	// CornerUntil: corner only on ticks before this one (0 = all game).
	CornerUntil int64 `json:"cornerUntil"`
	// Rush: > 0 = bid at round open on the first stores, up to this share of the starting cash per store.
	Rush float64 `json:"rush"`
}

type bot struct {
	advkit.Marks
	p      Params
	brain  core.Strategy
	rusher *advkit.House      // the opening bidder when Rush > 0
	set    map[int64][2]int64 // store -> {price, tick} of our last cost-mode SetPrice
	rng    *rand.Rand
	end    int64          // tick the current corner contracts end (0 = none)
	cancel map[int64]bool // stuck corner contracts already cancelled
}

const tag = "corner"

func init() {
	core.Register("cornerer", func(raw json.RawMessage, seed int64) (core.Strategy, error) {
		p := Params{Common: advkit.DefCommon(), Drills: 2, Keep: 0.05, Chunks: 3}
		if err := advkit.Decode(raw, &p); err != nil {
			return nil, err
		}
		b := &bot{Marks: advkit.NewMarks(), brain: advkit.NewBrain(p.Common, seed), cancel: map[int64]bool{},
			rng: rand.New(rand.NewSource(seed))}
		if p.Premium <= 0 {
			p.Premium = 2 + b.rng.Int63n(3)
		}
		if p.PriceMode != "" && p.PriceMode != "brain" && p.PriceMode != "cost" {
			return nil, fmt.Errorf("cornerer: priceMode %q (want brain or cost)", p.PriceMode)
		}
		if p.Rush > 0 { // bids the moment a round opens, value no object: the share of cash binds
			b.rusher = advkit.NewHouse(seed+31, advkit.Auction{Alpha: 1000, MaxShare: p.Rush, LeadMs: 1 << 40, Reserve: p.Reserve})
			b.rusher.A.LeadMs = 1 << 40 // NewHouse jitters it; any value above the round length bids at once
		}
		b.set = map[int64][2]int64{}
		b.p = p
		return b, nil
	})
}

func (b *bot) Name() string { return "cornerer" }

type grab struct {
	sp  core.Supplier
	qty int
}

// corner signs, for each of the cheapest drills, its free capacity (counting our own contracts that end
// now as free), split over our stores, all with one duration: the longest the cash allows.
func (b *bot) corner(o *core.Obs) []core.Action {
	maxDur := o.Set.MaxContractDur
	if b.p.CornerUntil > 0 && o.Tick >= b.p.CornerUntil {
		return nil
	}
	if maxDur < 2 || len(o.Mine) == 0 || (b.end > 0 && o.Tick+1 < b.end) {
		return nil
	}
	if t := int64(o.Set.PlayingTicks); t > 0 && o.Tick+int64(maxDur) > t {
		maxDur = int(t - o.Tick)
	}
	if maxDur < 2 {
		return nil
	}
	sups := append([]core.Supplier(nil), o.Suppliers...)
	sort.SliceStable(sups, func(i, j int) bool { return sups[i].Price < sups[j].Price })
	var gs []grab
	for _, sp := range sups {
		if len(gs) >= b.p.Drills {
			break
		}
		free := sp.Capacity - sp.Used
		for _, c := range o.Contracts {
			if c.SupplierID == sp.ID && c.Status == core.Active && c.EndTick <= o.Tick+1 {
				free += c.Qty
			}
		}
		if free > 0 {
			gs = append(gs, grab{sp, free})
		}
	}
	budget := o.Balance - int64(b.p.Keep*float64(o.Set.StartingBalance))
	perTick := func() int64 {
		s := int64(0)
		for _, g := range gs {
			s += (g.sp.Price + b.p.Premium) * int64(g.qty)
		}
		return s
	}
	for len(gs) > 1 && perTick()*2 > budget { // drop the dearest drills until two ticks are affordable
		gs = gs[:len(gs)-1]
	}
	if len(gs) == 0 || budget <= 0 {
		return nil
	}
	if perTick()*2 > budget { // even one drill for two ticks is too dear: take what we can
		gs[0].qty = int(budget / (2 * (gs[0].sp.Price + b.p.Premium)))
		if gs[0].qty < 1 {
			return nil
		}
	}
	dur := int(budget / perTick())
	if dur > maxDur {
		dur = maxDur
	}
	var acts []core.Action
	units := 0
	parts := len(o.Mine) * b.p.Chunks // chunks: a rival's unit taken first no longer blocks the whole order
	if parts < 1 {
		parts = 1
	}
	for _, g := range gs {
		left := g.qty
		for i := 0; i < parts; i++ {
			q := left / (parts - i)
			if q < 1 {
				continue
			}
			left -= q
			units += q
			acts = append(acts, core.Action{Kind: core.Sign, Supplier: g.sp.ID, Store: o.Mine[i%len(o.Mine)].ID, Qty: q,
				Price: g.sp.Price + b.p.Premium, Dur: dur, Tag: tag})
		}
	}
	if len(acts) > 0 {
		b.end = o.Tick + int64(dur)
		b.C["corners"]++
		b.C["cornerUnitTicks"] += float64(units * dur)
	}
	return acts
}

func (b *bot) Act(o *core.Obs) ([]core.Action, int64) {
	var acts []core.Action
	if o.Phase == core.Playing && len(o.Suppliers) > 0 {
		b.NoteNeighbours(o, advkit.MyIDs(o))
		for _, c := range o.Contracts { // a chunk still queued two ticks after signing may expire unpaid: 80 % back
			if c.Tag == tag && c.Status == core.Queued && o.Tick > c.EndTick-int64(c.Duration)+1 && !b.cancel[c.ID] {
				b.cancel[c.ID] = true
				b.C["cornerCancels"]++
				acts = append(acts, core.Action{Kind: core.Cancel, Contract: c.ID, Tag: tag})
			}
		}
		acts = append(acts, b.corner(o)...) // before the brain's contracts: the corner is paid first
	}
	h := advkit.Hide(o, tag)
	m := b.p.PriceMult
	on := m > 0 && m != 1 && (b.p.PriceFrom <= 0 || (o.Phase == core.Playing && o.Tick >= b.p.PriceFrom))
	cost := b.p.PriceMode == "cost" && m > 0
	scale := on && !cost
	if scale { // the brain sees its own prices unscaled, so it does not compound the multiplier
		h.Mine = append([]core.MyStore(nil), h.Mine...)
		for i := range h.Mine {
			if h.Mine[i].Price > 0 {
				h.Mine[i].Price = max(1, int64(math.Round(float64(h.Mine[i].Price)/m)))
			}
		}
		rs := append([]core.Result(nil), h.Results...)
		for i := range rs {
			if rs[i].Action.Kind == core.SetPrice {
				rs[i].Action.Price = max(1, int64(math.Round(float64(rs[i].Action.Price)/m)))
			}
		}
		h.Results = rs
	}
	a, wake := b.brain.Act(h)
	if b.rusher != nil && o.Phase == core.Auction { // the opening bidder replaces the brain's bids
		a = advkit.Drop(a, func(x core.Action) bool { return x.Kind == core.Bid })
		b.rusher.Observe(o)
		ra, rw := b.rusher.Bids(o)
		a = append(a, ra...)
		if rw > 0 && (wake <= 0 || rw < wake) {
			wake = rw
		}
	}
	switch {
	case scale:
		for i := range a {
			if a[i].Kind == core.SetPrice {
				a[i].Price = max(1, int64(math.Round(float64(a[i].Price)*m)))
			}
		}
	case cost && (b.p.PriceFrom <= 0 || o.Phase == core.Playing && o.Tick >= b.p.PriceFrom):
		a = advkit.Drop(a, func(x core.Action) bool { return x.Kind == core.SetPrice })
		a = append(a, b.costPrices(o)...)
	}
	return append(acts, a...), wake
}

// costPrices: price = PriceMult x what a delivered unit costs each store (its live contracts, the corner's
// included, else 1.25 x the average listed price), set again only when it changes or on a new tick.
func (b *bot) costPrices(o *core.Obs) []core.Action {
	var acts []core.Action
	for _, st := range o.Mine {
		p := max(1, int64(math.Round(b.p.PriceMult*kit.UnitCost(o, st.ID))))
		if last, ok := b.set[st.ID]; st.Price == p || ok && last[0] == p && last[1] == o.Tick {
			continue
		}
		b.set[st.ID] = [2]int64{p, o.Tick}
		acts = append(acts, core.Action{Kind: core.SetPrice, Store: st.ID, Price: p})
	}
	return acts
}
