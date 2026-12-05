package sim

import (
	"math/rand"
	"sort"

	"hackitall/bot/internal/core"
)

const (
	rPending = iota
	rOpen
	rClosed
)

type bid struct {
	house  int
	amount int64
	at     int64
}

// attempt is one bid that reached an open round (Options.BidLog), accepted or refused (Code).
type attempt struct {
	house  int
	amount int64
	at     int64
	code   string
}

type round struct {
	id         int64
	store      int
	batch      int
	status     int
	start, end int64
	bids       []bid     // each accepted bid is higher than the one before
	log        []attempt // with Options.BidLog: every attempt that reached the round, accepted or not
	winner     int       // house index, -1
	paid       int64
	outcome    string
	able       int   // at the close: other houses with a free slot and >= the minimum bid in cash
	ableCash   int64 // the most cash of those
}

type auction struct {
	parallel bool
	rounds   []*round // in id order = opening order (sequential) or batch order (parallel)
	dirty    bool     // something changed since the last broadcast
	closed   []core.Round
	// openDelay is the server's work between the scheduled poll and the instant a round opens (closing the
	// previous round, debiting the winner): the deadline is that much after the poll, so a round closes at
	// the poll after its deadline (2.25 s per 2 s round on the real server). nil = 0.
	openDelay func() int64
	opened    int64 // the open delay of the last poll that opened rounds, -1 if it opened none
	logBids   bool  // Options.BidLog: keep every attempt on a round (RoundResult.Log)
}

// newAuction creates the rounds. SEQUENTIAL: the server iterates a hash set of stores, so the order is
// unrelated to the map order: shuffled here. ZONE_PARALLEL: one batch per zone (a store goes with its
// lowest zone), a batch of one store is merged into the next batch (GameService.calculateBatches).
func newAuction(g *game, rng *rand.Rand) *auction {
	au := &auction{parallel: g.cfg.AuctionStrategy == "ZONE_PARALLEL"}
	add := func(si, batch int) {
		au.rounds = append(au.rounds, &round{id: int64(len(au.rounds) + 1), store: si, batch: batch, winner: -1})
	}
	if !au.parallel {
		order := rng.Perm(len(g.stores))
		for _, si := range order {
			if len(g.stores[si].zones) > 0 { // only stores that belong to a zone are in the game
				add(si, 0)
			}
		}
		return au
	}
	assigned := make([]bool, len(g.stores))
	var batches [][]int
	for zi := range g.zones {
		var b []int
		for _, si := range g.zones[zi].stores {
			if !assigned[si] {
				assigned[si] = true
				b = append(b, si)
			}
		}
		if len(b) > 0 {
			batches = append(batches, b)
		}
	}
	for changed := true; changed && len(batches) > 1; {
		changed = false
		for i := range batches {
			if len(batches[i]) == 1 {
				into := i + 1
				if into >= len(batches) {
					into = i - 1
				}
				batches[into] = append(batches[into], batches[i]...)
				batches = append(batches[:i], batches[i+1:]...)
				changed = true
				break
			}
		}
	}
	for bi, b := range batches {
		for _, si := range b {
			add(si, bi)
		}
	}
	return au
}

func (au *auction) find(id int64) *round {
	if id < 1 || id > int64(len(au.rounds)) {
		return nil
	}
	return au.rounds[id-1]
}

func (r *round) high() (bid, bool) {
	if len(r.bids) == 0 {
		return bid{}, false
	}
	return r.bids[len(r.bids)-1], true
}

// bid mirrors AuctionService.placeBid; the cooldown is consumed by every attempt that gets that far.
func (au *auction) bid(g *game, h *house, a core.Action, now int64) core.Result {
	res := au.placeBid(g, h, a, now)
	if au.logBids && res.Code != "RATE_LIMITED" {
		if r := au.find(a.Round); r != nil && r.status == rOpen {
			r.log = append(r.log, attempt{house: h.idx, amount: a.Amount, at: now, code: res.Code})
		}
	}
	return res
}

func (au *auction) placeBid(g *game, h *house, a core.Action, now int64) core.Result {
	res := core.Result{Action: a}
	fail := func(code string) core.Result {
		res.Code = code
		h.tel.Rejected++
		return res
	}
	if wait := g.cfg.AuctionBidCooldownMs - (now - h.lastBid); wait > 0 {
		res.RetryMs = wait
		return fail("RATE_LIMITED")
	}
	h.lastBid = now
	if a.Amount < g.cfg.AuctionMinBid || a.Amount > g.cfg.AuctionMaxBid {
		return fail("BID_OUT_OF_RANGE")
	}
	r := au.find(a.Round)
	if r == nil || r.status != rOpen {
		return fail("NO_OPEN_ROUND")
	}
	if now >= r.end {
		return fail("ROUND_EXPIRED")
	}
	if len(h.owned) >= g.cfg.AuctionMaxStoresPerTeam {
		return fail("STORE_LIMIT_REACHED")
	}
	if hb, ok := r.high(); ok {
		if a.Amount <= hb.amount {
			return fail("BID_TOO_LOW")
		}
		if hb.house == h.idx {
			return fail("ALREADY_LEADING")
		}
	}
	if h.balance < a.Amount {
		return fail("INSUFFICIENT_FUNDS")
	}
	r.bids = append(r.bids, bid{h.idx, a.Amount, now})
	au.dirty = true
	res.OK = true
	return res
}

// close awards the store: bids from the highest down, the first house below the store limit that can pay.
func (au *auction) close(g *game, r *round) {
	skipped := false
	for i := len(r.bids) - 1; i >= 0; i-- {
		b := r.bids[i]
		h := g.houses[b.house]
		if len(h.owned) >= g.cfg.AuctionMaxStoresPerTeam || h.balance < b.amount {
			skipped = true
			continue
		}
		h.balance -= b.amount
		h.tel.AuctionSpend += b.amount
		h.owned = append(h.owned, r.store)
		g.stores[r.store].owner = h.idx
		g.stores[r.store].acc.paid = b.amount
		r.winner, r.paid = h.idx, b.amount
		r.outcome = "HIGH_BIDDER"
		if skipped {
			r.outcome = "FALLBACK"
		}
		break
	}
	for _, h := range g.houses {
		if h.idx != r.winner && len(h.owned) < g.cfg.AuctionMaxStoresPerTeam && h.balance >= g.cfg.AuctionMinBid {
			r.able++
			r.ableCash = max(r.ableCash, h.balance)
		}
	}
	if r.winner < 0 {
		r.outcome = "NO_WINNER"
		if len(r.bids) == 0 {
			r.outcome = "NO_BIDS"
		}
	}
	r.status = rClosed
	au.closed = append(au.closed, au.public(g, r))
	au.dirty = true
}

func (au *auction) open(r *round, now int64, seconds int) {
	r.status = rOpen
	r.start = now
	r.end = now + int64(seconds)*1000
	au.dirty = true
}

// poll is one auction scheduler step at server time now. It reports whether every round is closed.
func (au *auction) poll(g *game, now int64) (done bool) {
	au.opened = -1
	var open []*round
	firstPending := -1
	for i, r := range au.rounds {
		switch r.status {
		case rOpen:
			open = append(open, r)
		case rPending:
			if firstPending < 0 {
				firstPending = i
			}
		}
	}
	expired := len(open) > 0
	for _, r := range open {
		if now < r.end {
			expired = false
		}
	}
	if len(open) > 0 && !expired {
		return false
	}
	// Close: the highest leading bid first, ties to the earlier bid, rounds without bids last.
	sort.SliceStable(open, func(i, j int) bool {
		a, aok := open[i].high()
		b, bok := open[j].high()
		if aok != bok {
			return aok
		}
		if a.amount != b.amount {
			return a.amount > b.amount
		}
		return a.at < b.at
	})
	for _, r := range open {
		au.close(g, r)
	}
	if firstPending < 0 {
		return true
	}
	au.opened = 0
	if au.openDelay != nil {
		au.opened = au.openDelay()
	}
	if !au.parallel {
		au.open(au.rounds[firstPending], now+au.opened, g.cfg.AuctionRoundDurationSeconds)
		return false
	}
	batch := au.rounds[firstPending].batch
	for _, r := range au.rounds {
		if r.status == rPending && r.batch == batch {
			au.open(r, now+au.opened, g.cfg.AuctionRoundDurationSeconds)
		}
	}
	return false
}

func (au *auction) public(g *game, r *round) core.Round {
	out := core.Round{ID: r.id, StoreID: g.stores[r.store].id, EndsAtMs: r.end, Open: r.status == rOpen, Outcome: r.outcome}
	if hb, ok := r.high(); ok {
		out.HighBid = hb.amount
		out.Leader = g.houses[hb.house].name
	}
	if r.winner >= 0 {
		out.Winner = g.houses[r.winner].name
		// What the live driver can know: the closed event carries only the high bid, so on FALLBACK the
		// payer comes from the store's owner and the price it paid is unknown (live/world.go, driver.go).
		if r.outcome != "FALLBACK" {
			out.PricePaid = r.paid
		}
	}
	return out
}
