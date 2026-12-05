// Package sim is an in-process copy of the game server's rules: one whole game (auction, PLAYING, score)
// between core strategies in milliseconds instead of minutes.
//
// The rules mirror spicerush/game-server/.../service: SimulationEngine (tick order, shopping, ratings),
// ContractService and ContractRefundCalculator (contracts), AuctionService (bids, closing), ScoringService.
// Where this file and the server disagree the server is right: fix it here (the fidelity card checks it).
package sim

import (
	"sort"

	"hackitall/bot/internal/core"
)

type store struct {
	id     int64
	name   string
	shelf  int
	zones  []int // indexes into game.zones, ascending (= zone id order)
	owner  int   // house index; -1 = unowned
	rating float64
	price  int64 // -1 = never set (the server sells at 0)
	stock  int

	// scratch for one tick of shopping, aligned with zones
	pool, willing, take []int
	sold, demanded      int
	priceDelta          float64

	acc storeAcc // whole-game totals, export only (never read by the rules)
}

// storeAcc is one store's whole-game accounting, for the leak report (StoreResult).
type storeAcc struct {
	paid                     int64 // auction price
	supply                   int64 // contracts signed for it, net of refunds
	revenue                  int64
	sold, willing, pool      int64 // units: sold, wanted at its price, wanted at price 0
	delivered, overflow      int64
	deliveryValue            int64 // contract price of its deliveries (overflow included)
	stockoutTicks, zeroTicks int64
	soldTicks                int64 // ticks with at least one unit sold
}

type zone struct {
	id     int64
	name   string
	pop    int
	stores []int
	avg    float64 // last shopping's units-weighted average price (0 = no price term), trace only
}

type supplier struct {
	id        int64
	name      string
	price     int64
	cap, used int
}

const (
	cQueued = iota
	cActive
	cDone
)

type contract struct {
	id                 int64
	house, sup, store  int
	qty                int
	price              int64
	dur                int
	submit, start, end int64 // start = -1 while queued
	status             int
	tag                string
}

// Telemetry is what the engine itself can count for a house, whatever its strategy reports.
type Telemetry struct {
	AuctionSpend    int64   `json:"auctionSpend"`
	ContractSpend   int64   `json:"contractSpend"`   // prepaid, before refunds
	Refunds         int64   `json:"refunds"`         // cash back from cancellations
	CancelPenalty   int64   `json:"cancelPenalty"`   // the 20 % kept on cancellations
	ExpiredInQueue  int64   `json:"expiredInQueue"`  // prepaid cost of contracts that never activated
	Delivered       int64   `json:"delivered"`       // units that reached a shelf
	Overflow        int64   `json:"overflow"`        // units paid for and destroyed (shelf full)
	Sold            int64   `json:"sold"`            // units
	Willing         int64   `json:"willing"`         // units customers wanted at our prices
	StockoutTicks   int64   `json:"stockoutTicks"`   // store-ticks with sold < 80 % of willing
	ZeroDemandTicks int64   `json:"zeroDemandTicks"` // store-ticks with no willing demand (shield or overpriced)
	FreeUnits       int64   `json:"freeUnits"`       // units sold at price 0
	QueuedTicks     int64   `json:"queuedTicks"`     // contract-ticks spent waiting in a drill queue
	DeliveryValue   int64   `json:"deliveryValue"`   // contract price of every delivery made (overflow included)
	Rejected        int64   `json:"rejected"`        // refused actions
	Panics          int64   `json:"panics"`
	FinalRating     float64 `json:"finalRating"` // mean rating of owned stores at the end
	// Tick0Signs: contracts signed while PLAYING was at tick 0, before the first tick: they all compete by offered
	// price for drill capacity at tick 1, while later ones queue behind contracts already ACTIVE (card #104).
	// A house "made tick 0" when this is > 0 (with Options.Tick0Window it may not).
	Tick0Signs int64 `json:"tick0Signs,omitempty"`

	// Card #95: what offering above the listed price bought. Premium = (offer - listed) x qty x duration of a
	// signed contract (prepaid, before refunds). At its first activation pass (the tick after signing) a premium
	// contract either activated although it would have at the listed price too (others held fixed: same queue,
	// it goes behind every offer above the listed price and behind equal offers signed before it) = idle;
	// activated only thanks to the premium = decisive; or did not activate = missed. The rest of the spend was
	// cancelled before that pass.
	PremiumSpend      int64 `json:"premiumSpend,omitempty"`
	PremiumIdle       int64 `json:"premiumIdle,omitempty"`
	PremiumDecisive   int64 `json:"premiumDecisive,omitempty"`
	PremiumMissed     int64 `json:"premiumMissed,omitempty"`
	PremiumT0         int64 `json:"premiumT0,omitempty"`         // signed at tick 0 (every class)
	PremiumT0Decisive int64 `json:"premiumT0Decisive,omitempty"` // signed at tick 0 and decisive
}

type house struct {
	idx      int
	name     string
	strat    core.Strategy
	lat      int64
	skew     int64 // its clock minus the server's
	jit      int64 // its message jitter, ms (0 = Options.JitterMs)
	bidSent  int64 // driver: when it last sent a bid (server time), -1e9 before the first
	obsAt    int64 // last delivery of each message stream (they stay in order)
	actAt    int64
	resAt    int64
	balance  int64
	revenue  int64
	owned    []int
	lastBid  int64 // server time of the last bid attempt
	total    int   // contracts ever submitted
	durKnown bool
	fast0    bool // House.Tick0Fast
	tel      Telemetry

	// driver side
	view     *pub
	results  []core.Result
	timerGen int
	calls    int
	obs      core.Obs
}

type game struct {
	cfg       core.GameConfig
	stores    []store
	zones     []zone
	sups      []supplier
	houses    []*house
	contracts []*contract // live (queued or active), in id order
	nextID    int64
	tick      int64
	phase     core.Phase
	wholesale float64 // average listed supplier price
	minPrice  int64   // cheapest listed price: the value of stock in the score

	queueBuf []*contract
	freeBuf  []int // card #95 telemetry: free capacity per supplier at the start of the activation pass
}

func newGame(m core.MapDef, cfg core.GameConfig, houses []*house) *game {
	g := &game{cfg: cfg, houses: houses, phase: core.Lobby, nextID: 1}
	byName := map[string]int{}
	for i, s := range m.Stores {
		g.stores = append(g.stores, store{id: int64(i + 1), name: s.Name, shelf: s.ShelfCapacity, owner: -1,
			rating: cfg.InitialRating, price: -1})
		byName[s.Name] = i
	}
	for i, z := range m.Zones {
		zn := zone{id: int64(i + 1), name: z.Name, pop: z.Population}
		for _, sn := range z.Stores {
			si, ok := byName[sn]
			if !ok {
				continue
			}
			zn.stores = append(zn.stores, si)
			g.stores[si].zones = append(g.stores[si].zones, i)
		}
		g.zones = append(g.zones, zn)
	}
	for i := range g.stores {
		s := &g.stores[i]
		n := len(s.zones)
		s.pool, s.willing, s.take = make([]int, n), make([]int, n), make([]int, n)
	}
	var sum float64
	for i, s := range m.Suppliers {
		g.sups = append(g.sups, supplier{id: int64(i + 1), name: s.Name, price: s.PricePerUnit, cap: s.CapacityPerTick})
		sum += float64(s.PricePerUnit)
		if i == 0 || s.PricePerUnit < g.minPrice {
			g.minPrice = s.PricePerUnit
		}
	}
	if len(m.Suppliers) > 0 {
		g.wholesale = sum / float64(len(m.Suppliers))
	}
	for _, h := range houses {
		h.balance = cfg.StartingBalance
		h.lastBid = -1 << 60
	}
	return g
}

// step runs one tick in the server's order: deliver, expire queued, activate, expire active, shop, re-rate.
func (g *game) step() {
	g.tick++
	t := g.tick

	// 1. Deliveries from contracts that were ACTIVE when the tick began, capped by shelf space.
	for _, c := range g.contracts {
		if c.status != cActive {
			continue
		}
		s := &g.stores[c.store]
		tel := &g.houses[c.house].tel
		n := c.qty
		if free := s.shelf - s.stock; n > free {
			n = free
		}
		if n < 0 {
			n = 0
		}
		s.stock += n
		tel.Delivered += int64(n)
		tel.Overflow += int64(c.qty - n)
		s.acc.delivered += int64(n)
		s.acc.overflow += int64(c.qty - n)
		s.acc.deliveryValue += c.price * int64(c.qty)
		tel.DeliveryValue += c.price * int64(c.qty)
	}

	// 2. Queue: expire overdue requests, then activate per supplier, highest offer first, whole quantity or nothing.
	queued := g.queueBuf[:0]
	for _, c := range g.contracts {
		if c.status != cQueued {
			continue
		}
		if t >= c.end {
			c.status = cDone
			g.houses[c.house].tel.ExpiredInQueue += c.price * int64(c.qty) * int64(c.dur)
			continue
		}
		queued = append(queued, c)
	}
	// Stable: equal offers keep submission (id) order.
	sort.SliceStable(queued, func(i, j int) bool { return queued[i].price > queued[j].price })
	activatedNow := t
	if cap(g.freeBuf) < len(g.sups) {
		g.freeBuf = make([]int, len(g.sups))
	}
	free0 := g.freeBuf[:len(g.sups)]
	for i := range g.sups {
		free0[i] = g.sups[i].cap - g.sups[i].used
	}
	for _, c := range queued {
		sp := &g.sups[c.sup]
		if sp.cap-sp.used >= c.qty {
			c.status = cActive
			c.start = activatedNow
			sp.used += c.qty
		} else {
			g.houses[c.house].tel.QueuedTicks++
		}
	}
	g.premiumTelemetry(queued, free0, t)
	g.queueBuf = queued[:0]

	// 3. ACTIVE contracts that were active before this tick expire at endTick and free their capacity.
	live := g.contracts[:0]
	for _, c := range g.contracts {
		if c.status == cActive && c.start < t && t >= c.end {
			c.status = cDone
			g.sups[c.sup].used -= c.qty
		}
		if c.status != cDone {
			live = append(live, c)
		}
	}
	for i := len(live); i < len(g.contracts); i++ {
		g.contracts[i] = nil
	}
	g.contracts = live

	g.shop()
}

// premiumTelemetry (card #95) classifies the premium of every contract at its first activation pass (telemetry
// only: it changes nothing). queued is the pass's queue in activation order, free0 the free capacity per
// supplier before it.
func (g *game) premiumTelemetry(queued []*contract, free0 []int, t int64) {
	for _, c := range queued {
		listed := g.sups[c.sup].price
		if c.submit != t-1 || c.price <= listed {
			continue
		}
		prem := (c.price - listed) * int64(c.qty) * int64(c.dur)
		tel := &g.houses[c.house].tel
		switch {
		case c.start != t:
			tel.PremiumMissed += prem
		case activatesAt(queued, c, free0[c.sup], listed):
			tel.PremiumIdle += prem
		default:
			tel.PremiumDecisive += prem
			if c.submit == 0 {
				tel.PremiumT0Decisive += prem
			}
		}
	}
}

// activatesAt: would c activate in this pass at the offer `price` (lower than its own), the rest of the queue
// unchanged? It then comes after every offer above `price` and after equal offers with a lower id.
func activatesAt(queued []*contract, c *contract, free int, price int64) bool {
	for _, q := range queued {
		if q == c || q.sup != c.sup || q.price < price || (q.price == price && q.id > c.id) {
			continue
		}
		if q.qty <= free {
			free -= q.qty
		}
	}
	return c.qty <= free
}

func (g *game) shop() {
	cfg := &g.cfg
	// Customers and demand pools: each zone's population split over its owned stores by rating.
	for zi := range g.zones {
		z := &g.zones[zi]
		total, owned := 0.0, 0
		for _, si := range z.stores {
			if g.stores[si].owner >= 0 {
				total += g.stores[si].rating
				owned++
			}
		}
		if owned == 0 {
			continue
		}
		for _, si := range z.stores {
			s := &g.stores[si]
			if s.owner < 0 {
				continue
			}
			customers := z.pop / owned
			if total > 0 {
				customers = core.JavaRound(float64(z.pop) * s.rating / total)
			}
			for k, szi := range s.zones {
				if szi == zi {
					s.pool[k] = core.JavaRound(float64(customers) * cfg.DemandPerCustomer)
					break
				}
			}
		}
	}

	// Each store: willing demand per zone at its price, the shared shelf split in proportion.
	reservation := cfg.DemandElasticityK * g.wholesale
	for si := range g.stores {
		s := &g.stores[si]
		s.sold, s.demanded, s.priceDelta = 0, 0, 0
		if s.owner < 0 {
			continue
		}
		h := g.houses[s.owner]
		price := s.price
		if price < 0 {
			price = 0
		}
		fraction := 1.0
		if reservation > 0 {
			fraction = 1 - float64(price)/reservation
			if fraction < 0 {
				fraction = 0
			}
		}
		for k := range s.zones {
			s.willing[k] = core.JavaRound(float64(s.pool[k]) * fraction)
			if s.willing[k] > s.pool[k] {
				s.willing[k] = s.pool[k]
			}
			s.demanded += s.willing[k]
		}
		allocate(s.stock, s.willing, s.take)
		for k := range s.zones {
			s.sold += s.take[k]
			s.acc.pool += int64(s.pool[k])
		}
		s.stock -= s.sold
		rev := price * int64(s.sold)
		h.balance += rev
		h.revenue += rev
		h.tel.Sold += int64(s.sold)
		h.tel.Willing += int64(s.demanded)
		s.acc.revenue += rev
		s.acc.sold += int64(s.sold)
		s.acc.willing += int64(s.demanded)
		if s.sold > 0 {
			s.acc.soldTicks++
		}
		if price == 0 {
			h.tel.FreeUnits += int64(s.sold)
		}
		if s.demanded == 0 {
			h.tel.ZeroDemandTicks++
			s.acc.zeroTicks++
		} else if float64(s.sold) < cfg.FulfillmentTarget*float64(s.demanded) {
			h.tel.StockoutTicks++
			s.acc.stockoutTicks++
		}
	}

	// Price term: per zone, against the units-weighted average price, only when at least two stores sold there.
	for zi := range g.zones {
		z := &g.zones[zi]
		z.avg = 0
		sellers, units, value := 0, 0, 0.0
		for _, si := range z.stores {
			s := &g.stores[si]
			if s.owner < 0 {
				continue
			}
			if q := s.take[zonePos(s, zi)]; q > 0 {
				sellers++
				units += q
				value += float64(maxInt64(s.price, 0)) * float64(q)
			}
		}
		if sellers < 2 || units == 0 {
			continue
		}
		avg := value / float64(units)
		z.avg = avg
		if avg == 0 {
			continue
		}
		for _, si := range z.stores {
			s := &g.stores[si]
			if s.owner < 0 {
				continue
			}
			q := s.take[zonePos(s, zi)]
			if q == 0 {
				continue
			}
			diff := (avg - float64(maxInt64(s.price, 0))) / avg
			s.priceDelta += float64(q) / float64(s.sold) * diff * cfg.RatingDeltaScale
		}
	}

	// Re-rate every owned store once.
	for si := range g.stores {
		s := &g.stores[si]
		if s.owner < 0 {
			continue
		}
		d := core.FulfillmentDelta(s.demanded, s.sold, cfg.FulfillmentTarget, cfg.FulfillmentRewardScale, cfg.StockoutPenaltyScale) + s.priceDelta
		r := s.rating + d
		if r > cfg.MaxRating {
			r = cfg.MaxRating
		}
		if r < cfg.MinRating {
			r = cfg.MinRating
		}
		s.rating = r
		for k := range s.take {
			s.take[k], s.pool[k] = 0, 0
		}
	}
}

func zonePos(s *store, zi int) int {
	for k, z := range s.zones {
		if z == zi {
			return k
		}
	}
	return 0
}

func maxInt64(a, b int64) int64 {
	if a > b {
		return a
	}
	return b
}

// allocate splits stock over demands in proportion, whole units, leftovers to the largest remainders
// (ties to the lower index). Mirrors SimulationEngine.allocateStock.
func allocate(stock int, demand, out []int) {
	var total int64
	for i, d := range demand {
		total += int64(d)
		out[i] = 0
	}
	if total == 0 || stock <= 0 {
		return
	}
	available := int64(stock)
	if available > total {
		available = total
	}
	leftover := available
	type rem struct {
		r int64
		i int
	}
	var buf [8]rem
	rems := buf[:0]
	for i, d := range demand {
		num := available * int64(d)
		out[i] = int(num / total)
		leftover -= int64(out[i])
		rems = append(rems, rem{num % total, i})
	}
	sort.SliceStable(rems, func(a, b int) bool { return rems[a].r > rems[b].r })
	for i := int64(0); i < leftover; i++ {
		out[rems[i].i]++
	}
}

// refund of a live contract if cancelled now (also its value in the score).
func (g *game) refund(c *contract) int64 {
	return core.Refund(c.price, c.qty, c.dur, c.start, c.end, g.tick, g.cfg.ContractCancelPenaltyPct)
}

type scoreParts struct{ score, stock, refunds int64 }

func (g *game) score(h *house) scoreParts {
	var p scoreParts
	for _, si := range h.owned {
		p.stock += int64(g.stores[si].stock) * g.minPrice
	}
	for _, c := range g.contracts {
		if c.house == h.idx && c.status != cDone {
			p.refunds += g.refund(c)
		}
	}
	p.score = h.balance + p.stock + p.refunds
	return p
}

// Limits of the server that do not change per game (application.yml).
const (
	maxLiveContracts  = 256
	maxTotalContracts = 5000
	maxPrice          = 1_000_000
)

// apply executes one action for a house at server time now and returns what the server would answer.
func (g *game) apply(h *house, a core.Action, now int64, au *auction) core.Result {
	r := core.Result{Action: a}
	fail := func(code string) core.Result {
		r.Code = code
		h.tel.Rejected++
		return r
	}
	switch a.Kind {
	case core.Bid:
		if g.phase != core.Auction {
			return fail("WRONG_PHASE")
		}
		return au.bid(g, h, a, now)

	case core.SetPrice:
		if g.phase != core.Auction && g.phase != core.Playing {
			return fail("WRONG_PHASE")
		}
		si := g.storeIndex(a.Store)
		if si < 0 || g.stores[si].owner != h.idx {
			return fail("NOT_OWNER")
		}
		if a.Price < 1 || a.Price > maxPrice {
			return fail("INVALID_PRICE")
		}
		g.stores[si].price = a.Price
		r.OK = true
		return r

	case core.Sign:
		if g.phase != core.Playing {
			return fail("WRONG_PHASE")
		}
		si := g.storeIndex(a.Store)
		pi := g.supIndex(a.Supplier)
		if pi < 0 || si < 0 {
			return fail("NOT_FOUND")
		}
		if g.stores[si].owner != h.idx {
			return fail("NOT_OWNER")
		}
		if a.Price <= 0 || a.Qty <= 0 || a.Dur <= 0 {
			return fail("INVALID")
		}
		sp := &g.sups[pi]
		if a.Price < sp.price {
			return fail("PRICE_TOO_LOW")
		}
		if a.Price > maxPrice {
			return fail("INVALID")
		}
		if a.Qty > sp.cap {
			return fail("QTY_TOO_HIGH")
		}
		if limit := g.cfg.MaxContractDuration(); a.Dur > limit {
			r.Limit = limit
			h.durKnown = true
			return fail("DURATION_LIMIT")
		}
		if h.total >= maxTotalContracts {
			return fail("CONTRACT_LIMIT")
		}
		live := 0
		for _, c := range g.contracts {
			if c.house == h.idx && c.status != cDone {
				live++
			}
		}
		if live >= maxLiveContracts {
			return fail("CONTRACT_LIMIT")
		}
		cost := a.Price * int64(a.Qty) * int64(a.Dur)
		if h.balance < cost {
			return fail("INSUFFICIENT_FUNDS")
		}
		h.balance -= cost
		h.total++
		h.tel.ContractSpend += cost
		if a.Price > sp.price {
			prem := (a.Price - sp.price) * int64(a.Qty) * int64(a.Dur)
			h.tel.PremiumSpend += prem
			if g.tick == 0 {
				h.tel.PremiumT0 += prem
			}
		}
		g.stores[si].acc.supply += cost
		c := &contract{id: g.nextID, house: h.idx, sup: pi, store: si, qty: a.Qty, price: a.Price, dur: a.Dur,
			submit: g.tick, start: -1, end: g.tick + int64(a.Dur), status: cQueued, tag: a.Tag}
		g.nextID++
		g.contracts = append(g.contracts, c)
		if g.tick == 0 {
			h.tel.Tick0Signs++
		}
		r.OK, r.ContractID = true, c.id
		return r

	case core.Cancel:
		if g.phase != core.Playing {
			return fail("WRONG_PHASE")
		}
		for _, c := range g.contracts {
			if c.id != a.Contract || c.status == cDone {
				continue
			}
			if c.house != h.idx {
				return fail("NOT_OWNER")
			}
			refund := g.refund(c)
			full := c.price * int64(c.qty) * int64(c.dur)
			remaining := full
			if c.start >= 0 {
				left := int64(c.dur) - (g.tick - c.start)
				if left < 0 {
					left = 0
				}
				remaining = c.price * int64(c.qty) * left
			}
			if c.status == cActive {
				g.sups[c.sup].used -= c.qty
			}
			c.status = cDone
			h.balance += refund
			h.tel.Refunds += refund
			g.stores[c.store].acc.supply -= refund
			if c.start >= 0 || g.tick < c.end {
				h.tel.CancelPenalty += remaining - refund
			}
			r.OK = true
			return r
		}
		return fail("NOT_FOUND")
	}
	return fail("INVALID")
}

func (g *game) storeIndex(id int64) int {
	if id < 1 || id > int64(len(g.stores)) {
		return -1
	}
	return int(id - 1)
}

func (g *game) supIndex(id int64) int {
	if id < 1 || id > int64(len(g.sups)) {
		return -1
	}
	return int(id - 1)
}
