package spice

import (
	"math"
	"testing"

	"hackitall/bot/internal/core"
)

// A one-zone game with the engine's tick order, enough to check the closed loop of the three policies
// (the real simulator is card #8): our store against three always-stocked rivals with fixed prices.
type mini struct {
	t          *testing.T
	ticks      int
	maxDur     int
	dpc, k     float64
	rivalPrice int64
	hint       bool // the bot is told the game length

	tick      int64
	balance   int64
	stock     int
	price     int64
	rating    float64
	rivals    [3]float64
	contracts []core.Contract
	nextID    int64
	used      map[int64]int

	sold, destroyed, stockouts, free, pastEnd, unitsBought int
	revenue                                                int64
}

func (g *mini) obs(why core.Why, res []core.Result) *core.Obs {
	o := &core.Obs{Why: why, Phase: core.Playing, Tick: g.tick, Me: "us", Balance: g.balance, Results: res,
		Set:   core.Settings{StartingBalance: 100_000, MaxStores: 2, BidCooldownMs: 500, MinBid: 1, MaxBid: 1_000_000},
		Zones: []core.Zone{{ID: 1, Population: 480, Stores: []int64{1, 2, 3, 4}}},
		Suppliers: []core.Supplier{{ID: 1, Price: 18, Capacity: 600, Used: g.used[1], Queued: -1},
			{ID: 2, Price: 22, Capacity: 700, Used: g.used[2], Queued: -1}, {ID: 3, Price: 26, Capacity: 700, Used: g.used[3], Queued: -1}},
		Teams: []core.Team{{Name: "us", Balance: g.balance, Revenue: g.revenue, Stores: 1}, {Name: "r", Stores: 2, Balance: 50_000}},
		Mine:  []core.MyStore{{ID: 1, Stock: g.stock, Shelf: 300, Rating: g.rating, Price: g.price}},
	}
	if g.hint {
		o.Set.PlayingTicks = g.ticks
	}
	o.Stores = []core.Store{{ID: 1, Shelf: 300, Zones: []int64{1}, ZonesKnown: true, Owner: "us", Rating: g.rating, PublicPrice: -1}}
	for i, r := range g.rivals {
		o.Stores = append(o.Stores, core.Store{ID: int64(i + 2), Shelf: 300, Zones: []int64{1}, ZonesKnown: true,
			Owner: "r", Rating: r, PublicPrice: -1})
	}
	o.Contracts = append(o.Contracts, g.contracts...)
	return o
}

func (g *mini) apply(a core.Action) core.Result {
	r := core.Result{Action: a, OK: true}
	switch a.Kind {
	case core.SetPrice:
		g.price = a.Price
	case core.Sign:
		if a.Dur > g.maxDur {
			return core.Result{Action: a, Code: "DURATION_LIMIT", Limit: g.maxDur}
		}
		cost := a.Price * int64(a.Qty) * int64(a.Dur)
		if cost > g.balance || a.Qty < 1 || a.Dur < 1 {
			return core.Result{Action: a, Code: "INSUFFICIENT_FUNDS"}
		}
		g.balance -= cost
		g.nextID++
		g.contracts = append(g.contracts, core.Contract{ID: g.nextID, SupplierID: a.Supplier, StoreID: a.Store,
			Qty: a.Qty, Price: a.Price, Duration: a.Dur, StartTick: -1, EndTick: g.tick + int64(a.Dur),
			Status: core.Queued, Tag: a.Tag})
		if g.tick+int64(a.Dur) > int64(g.ticks)+1 { // T+1 is the end-of-game overrun
			g.pastEnd++
		}
		r.ContractID = g.nextID
	case core.Cancel:
		for i, c := range g.contracts {
			if c.ID == a.Contract {
				g.balance += core.Refund(c.Price, c.Qty, c.Duration, c.StartTick, c.EndTick, g.tick, 20)
				if c.Status == core.Active {
					g.used[c.SupplierID] -= c.Qty
				}
				g.contracts = append(g.contracts[:i], g.contracts[i+1:]...)
				return r
			}
		}
		return core.Result{Action: a, Code: "NOT_FOUND"}
	}
	return r
}

func (g *mini) step() {
	g.tick++
	t := g.tick
	for _, c := range g.contracts { // deliver
		if c.Status == core.Active {
			n := c.Qty
			if g.stock+n > 300 {
				g.destroyed += g.stock + n - 300
				n = 300 - g.stock
			}
			g.stock += n
			g.unitsBought += n
		}
	}
	var keep []core.Contract
	for _, c := range g.contracts { // expire queued, activate, expire active
		switch {
		case c.Status == core.Queued && t >= c.EndTick:
			continue
		case c.Status == core.Queued:
			c.Status, c.StartTick = core.Active, t
			g.used[c.SupplierID] += c.Qty
		case t >= c.EndTick:
			g.used[c.SupplierID] -= c.Qty
			continue
		}
		keep = append(keep, c)
	}
	g.contracts = keep
	// shop
	res := g.k * 22
	sum := g.rating + g.rivals[0] + g.rivals[1] + g.rivals[2]
	price := g.price
	if price < 0 {
		price = 0
		g.free++
	}
	willing := core.WillingDemand(core.Customers(480, g.rating, sum), g.dpc, price, res)
	sold := willing
	if sold > g.stock {
		sold = g.stock
	}
	if willing > sold {
		g.stockouts++
	}
	g.stock -= sold
	g.sold += sold
	g.revenue += int64(sold) * price
	g.balance += int64(sold) * price
	units, value := float64(sold), float64(sold)*float64(price)
	var rsold [3]int
	for i, r := range g.rivals {
		rsold[i] = core.WillingDemand(core.Customers(480, r, sum), g.dpc, g.rivalPrice, res)
		units += float64(rsold[i])
		value += float64(rsold[i]) * float64(g.rivalPrice)
	}
	avg := value / math.Max(1, units)
	clamp := func(x float64) float64 { return math.Min(5, math.Max(0.5, x)) }
	if sold > 0 {
		g.rating = clamp(g.rating + core.FulfillmentDelta(willing, sold, 0.8, 0.02, 0.05) + 0.05*(avg-float64(price))/avg)
	} else {
		g.rating = clamp(g.rating + core.FulfillmentDelta(willing, sold, 0.8, 0.02, 0.05))
	}
	for i := range g.rivals {
		if rsold[i] > 0 {
			g.rivals[i] = clamp(g.rivals[i] + 0.004 + 0.05*(avg-float64(g.rivalPrice))/avg)
		}
	}
}

func (g *mini) play(s *Spice) {
	g.balance, g.price, g.rating, g.rivals, g.used = 40_000, -1, 3, [3]float64{3, 3, 3}, map[int64]int{}
	// The store was won in the auction: the strategy prices it before PLAYING.
	o := g.obs(core.WhyAuction, nil)
	o.Phase, o.Mine = core.Auction, nil
	acts, _ := s.Act(o)
	for _, a := range acts {
		g.apply(a)
	}
	for {
		why, res := core.WhyTick, []core.Result(nil)
		for i := 0; ; i++ {
			acts, _ := s.Act(g.obs(why, res))
			if len(acts) == 0 {
				break
			}
			if i > 16 {
				g.t.Fatalf("tick %d: the strategy keeps acting: %v", g.tick, acts)
			}
			res = res[:0]
			for _, a := range acts {
				res = append(res, g.apply(a))
			}
			why = core.WhyResults
		}
		if g.tick >= int64(g.ticks) {
			return
		}
		g.step()
	}
}

func (g *mini) score() int64 {
	v := g.balance + int64(g.stock)*18
	for _, c := range g.contracts {
		v += core.Refund(c.Price, c.Qty, c.Duration, c.StartTick, c.EndTick, g.tick, 20)
	}
	return v
}

func TestMiniGameClosedLoop(t *testing.T) {
	for _, tc := range []struct {
		name       string
		g          mini
		params     string
		minProfit  int64
		calibrates bool
	}{
		{"default settings, 50 ticks, told the length", mini{ticks: 50, maxDur: 5, dpc: 1.5, k: 3, rivalPrice: 40, hint: true}, "", 25_000, false},
		{"50 ticks, length unknown (probe)", mini{ticks: 50, maxDur: 5, dpc: 1.5, k: 3, rivalPrice: 40}, "", 25_000, false},
		{"300 ticks against cheap rivals", mini{ticks: 300, maxDur: 30, dpc: 1.5, k: 3, rivalPrice: 30, hint: true}, "", 60_000, false},
		{"shifted demand: 2 per customer, k = 4", mini{ticks: 100, maxDur: 10, dpc: 2, k: 4, rivalPrice: 50, hint: true}, "", 80_000, true},
		{"no cancel trick", mini{ticks: 50, maxDur: 5, dpc: 1.5, k: 3, rivalPrice: 40, hint: true}, `{"cancelLast": false}`, 20_000, false},
	} {
		g := tc.g
		g.t = t
		s := mustNew(t, tc.params)
		g.play(s)
		profit := g.score() - 40_000
		rep := s.Report()
		t.Logf("%s: profit %d, sold %d of %d bought, destroyed %d, stockout ticks %d, rating %.2f (rivals %.2f), end stock %d, "+
			"live contracts %d, dpc %.2f reservation %.1f, cancels %.0f penalty %.0f, shield ticks %.0f",
			tc.name, profit, g.sold, g.unitsBought, g.destroyed, g.stockouts, g.rating, g.rivals[0], g.stock,
			len(g.contracts), rep["dpc"], rep["reservation"], rep["cancels"], rep["cancel_penalty"], rep["shield_ticks"])
		if g.free > 0 {
			t.Errorf("%s: %d ticks without a price", tc.name, g.free)
		}
		// A handful may be lost while the demand model is still wrong (the shifted case); never a habit.
		if g.destroyed*200 > g.unitsBought {
			t.Errorf("%s: %d units destroyed by overflow", tc.name, g.destroyed)
		}
		if g.stockouts > 2 {
			t.Errorf("%s: %d stockout ticks", tc.name, g.stockouts)
		}
		if tc.g.hint && g.pastEnd > 0 {
			t.Errorf("%s: %d contracts end after the game", tc.name, g.pastEnd)
		}
		if profit < tc.minProfit {
			t.Errorf("%s: profit %d below %d", tc.name, profit, tc.minProfit)
		}
		if rep["panics"] != 0 {
			t.Errorf("%s: panics", tc.name)
		}
		if tc.calibrates && (math.Abs(rep["dpc"]-tc.g.dpc) > 0.15 || math.Abs(rep["reservation"]-tc.g.k*22) > 4) {
			// dpc within 0.15: the exact price search visits fewer distinct prices, so the fit is a little looser.
			t.Errorf("%s: calibration dpc %.2f reservation %.1f", tc.name, rep["dpc"], rep["reservation"])
		}
	}
}
