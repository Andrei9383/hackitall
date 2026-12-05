package spice

import (
	"math"
	"math/rand"
	"sort"

	"hackitall/bot/internal/core"
)

// Card #78: the price of the stores still for sale.
//
// Auction v2 (auction_guard.go, v2Worth) prices every alternative store at the top bid predicted for it from
// today's room (v2Rivals: per rival its own median price per customer x customers, else the room's, capped by
// its cash), as if every rival with a free slot were still there when that store comes up. Two changes, each
// behind its own parameter (0 = auction v2 unchanged):
//
//   LadderPrice (C1): 1 = depletion ladder in value order: the round on sale now first, then the other stores by
//   expected customers, best first; each store goes to the rival with the highest predicted bid that still has a
//   free slot and the cash, at that bid; the winner loses a slot and that cash. 2 = the same over LadderOrders
//   random sale orders (the sale order is not public), the mean price per store.
//
//   RivalCond (C2): how one rival's bid is predicted. 1 = conditioned on its store count: a rival with no store
//   bids from the fear of ending without one, a rival with one store does not; the room's price per customer is
//   kept apart for winners with 0 and with 1 store, and a rival's own history (made with 0 stores) is scaled by
//   the ratio of the two when it holds one. 2 = the room's top bid as a function of customers (log price fitted
//   on log customers over the rivals' wins), the same for every rival: no maximum over noisy per-rival guesses.
//   3 = a share of the rival's cash: the median price / cash-before of the rivals' wins with its store count.
//   4 = inflation (fantasy-draft): lambda x customers x (cash of the rivals with a free slot / customers still
//   for sale), lambda = the median of the same ratio over the rounds closed; in the ladder walk the cash and the
//   customers left shrink store by store.
//
// LadderProbe (offline evaluation only, bot/cmd/auctioneval): nil in play.

type ladder struct {
	probe    func(LadderSnap)
	force    *ladderModel             // the evaluation's model override (probe only)
	teamAt   map[int64]map[string]tst // round -> rivals' stores and cash while it was open
	roomAt   map[int64][2]float64     // round -> rivals' spendable cash and customers still for sale while it was open
	seen     map[int64]bool           // rounds the probe has reported (evaluation)
	done     map[int64]bool           // closed rounds digested
	wins     []ladderWin              // rivals' wins
	high     map[int64]int64          // store -> top rival bid seen on its round
	ids      map[string]int64         // store name -> id (evaluation)
	inflNow  float64                  // rivals' spendable cash / customers still for sale, this call
	cache    map[int64]float64        // store -> ladder price, for cacheKey
	cacheKey [4]int64
}

type tst struct {
	stores int
	cash   int64
}

// ladderWin is a round a rival won: its stores and cash before, the price, the store's expected customers.
type ladderWin struct {
	stores int
	cash   float64
	price  float64
	q      float64
	infl   float64 // rivals' spendable cash / customers still for sale, when it was open (0 = unknown)
}

// ladderModel is one way to price the stores still for sale: the rival bid model and the walk.
type ladderModel struct {
	rival int // 0 = auction v2 (v2Rivals), 1 = store-count conditioned, 2 = room fit on customers, 3 = cash share, 4 = inflation
	walk  int // 0 = every store at its top predicted bid (auction v2), 1 = ladder in value order, 2 = sampled orders
	raw   bool
}

// LadderPred is one store still for sale and the top rival bid each model predicts for it.
type LadderPred struct {
	StoreID int64
	Open    bool
	Q, Pi   float64
	Price   map[string]float64
}

// LadderDecision is what spice would do on the round on sale under one model.
type LadderDecision struct {
	Cap, Worth float64
	Bid        bool
	Amount     int64 // the decisive bid it would send (v2Amount), 0 = none
}

// LadderSnap is the probe's view of one auction call.
type LadderSnap struct {
	Round         int64 // the round on sale
	Closed, Left  int   // rounds closed before it; stores left, it included
	Free, Holding int   // rivals' free slots; our stores + rounds we lead
	Preds         []LadderPred
	Decision      map[string]LadderDecision
}

// ladderModels are the models the probe reports, by name.
var ladderModels = []struct {
	name string
	m    ladderModel
}{
	{"M0", ladderModel{}},
	{"M0raw", ladderModel{raw: true}},
	{"L0", ladderModel{walk: 1}},
	{"S0", ladderModel{walk: 2}},
	{"MC", ladderModel{rival: 1}},
	{"LC", ladderModel{rival: 1, walk: 1}},
	{"SC", ladderModel{rival: 1, walk: 2}},
	{"MQ", ladderModel{rival: 2}},
	{"LQ", ladderModel{rival: 2, walk: 1}},
	{"SQ", ladderModel{rival: 2, walk: 2}},
	{"MS", ladderModel{rival: 3}},
	{"SS", ladderModel{rival: 3, walk: 2}},
	{"MI", ladderModel{rival: 4}},
	{"LI", ladderModel{rival: 4, walk: 1}},
	{"SI", ladderModel{rival: 4, walk: 2}},
}

func (s *Spice) ladderState() *ladder {
	if s.ld == nil {
		s.ld = &ladder{teamAt: map[int64]map[string]tst{}, roomAt: map[int64][2]float64{}, seen: map[int64]bool{},
			done: map[int64]bool{}, high: map[int64]int64{}, ids: map[string]int64{}}
	}
	return s.ld
}

// SetLadderProbe attaches the offline evaluation's probe (bot/cmd/auctioneval).
func (s *Spice) SetLadderProbe(f func(LadderSnap)) { s.ladderState().probe = f }

// LadderRivalHigh: per store the top rival bid seen on its round, and the store ids by name (evaluation).
func (s *Spice) LadderRivalHigh() (map[int64]int64, map[string]int64) {
	ld := s.ladderState()
	return ld.high, ld.ids
}

// model in force: the evaluation's override, else the parameters.
func (s *Spice) ladderModelNow() ladderModel {
	if s.ld != nil && s.ld.force != nil {
		return *s.ld.force
	}
	return ladderModel{rival: s.p.RivalCond, walk: s.p.LadderPrice}
}

func (s *Spice) ladderActive() bool {
	return s.p.LadderPrice != 0 || s.p.RivalCond != 0 || (s.ld != nil && s.ld.probe != nil)
}

// ladderObserve is the hook at the start of each auction call (after v2Observe): it records the rivals' stores
// and cash while each round is open and digests the rounds that closed.
func (s *Spice) ladderObserve(o *core.Obs, ix *index, v *auctionView) {
	if !s.ladderActive() {
		return
	}
	ld := s.ladderState()
	for i := range o.Stores {
		ld.ids[o.Stores[i].Name] = o.Stores[i].ID
	}
	if c, q := s.ladderRoom(o, ix, v); q > 0 {
		ld.inflNow = c / q
	} else {
		ld.inflNow = 0
	}
	for i := range o.Open {
		r := &o.Open[i]
		m := map[string]tst{}
		for j := range o.Teams {
			t := &o.Teams[j]
			if t.Name != o.Me {
				m[t.Name] = tst{t.Stores, t.Balance}
			}
		}
		ld.teamAt[r.ID] = m
		if c, q := s.ladderRoom(o, ix, v); q > 0 {
			ld.roomAt[r.ID] = [2]float64{c, q}
		}
		if r.Leader != "" && r.Leader != o.Me && r.HighBid > ld.high[r.StoreID] {
			ld.high[r.StoreID] = r.HighBid
		}
	}
	w := s.v2State()
	for i := range o.Closed {
		r := &o.Closed[i]
		if ld.done[r.ID] {
			continue
		}
		ld.done[r.ID] = true
		if r.Leader != "" && r.Leader != o.Me && r.HighBid > ld.high[r.StoreID] {
			ld.high[r.StoreID] = r.HighBid
		}
		name, bid := r.Winner, r.PricePaid
		if bid <= 0 && r.Winner != "" && r.Winner == r.Leader {
			bid = r.HighBid
		}
		if name == "" || name == o.Me || bid <= 0 {
			continue
		}
		if bid > ld.high[r.StoreID] {
			ld.high[r.StoreID] = bid
		}
		q := w.q[r.StoreID]
		if q <= 0 {
			if st := ix.store[r.StoreID]; st != nil {
				q = s.m.expectedCustomers(ix, st, v.closed)
			}
		}
		before, ok := ld.teamAt[r.ID][name]
		if q <= 0 || !ok {
			continue
		}
		lw := ladderWin{stores: before.stores, cash: float64(before.cash), price: float64(bid), q: q}
		if rm, ok := ld.roomAt[r.ID]; ok && rm[1] > 0 {
			lw.infl = rm[0] / rm[1]
		}
		ld.wins = append(ld.wins, lw)
	}
}

// roomFit: log price = a + b log q over the rivals' wins (b within [0.3, 1.2]); ok = false with fewer than 4.
func (ld *ladder) roomFit() (a, b float64, ok bool) {
	var xs, ys []float64
	for _, w := range ld.wins {
		if w.price > 1 && w.q > 0 {
			xs, ys = append(xs, math.Log(w.q)), append(ys, math.Log(w.price))
		}
	}
	if len(xs) < 4 {
		return 0, 0, false
	}
	n := float64(len(xs))
	var sx, sy, sxx, sxy float64
	for i := range xs {
		sx, sy, sxx, sxy = sx+xs[i], sy+ys[i], sxx+xs[i]*xs[i], sxy+xs[i]*ys[i]
	}
	b = 1
	if d := n*sxx - sx*sx; d > 1e-9 {
		b = (n*sxy - sx*sy) / d
	}
	b = math.Min(1.2, math.Max(0.3, b))
	a = (sy - b*sx) / n
	return a, b, true
}

// regimePPC: the median price per customer of the rivals' wins made with this many stores (n samples).
func (ld *ladder) regimePPC(stores int) (float64, int) {
	var xs []float64
	for _, w := range ld.wins {
		if w.stores == stores {
			xs = append(xs, w.price/w.q)
		}
	}
	return median(xs), len(xs)
}

// ladderRoom: the cash of the rivals that can still buy (cash of each with a free slot) and the expected
// customers of every store still for sale (not ours).
func (s *Spice) ladderRoom(o *core.Obs, ix *index, v *auctionView) (cash, cust float64) {
	maxS := maxStores(o)
	minBid := maxInt64(o.Set.MinBid, 1)
	for i := range o.Teams {
		t := &o.Teams[i]
		if bidder(o, t) && maxS-t.Stores > 0 && t.Balance >= minBid {
			cash += float64(t.Balance)
		}
	}
	for i := range o.Stores {
		x := &o.Stores[i]
		if x.Owner == "" && !v.closed[x.ID] && !v.ourStores[x.ID] {
			cust += s.m.expectedCustomers(ix, x, v.closed)
		}
	}
	return cash, cust
}

// regimeShare: the median price / cash-before of the rivals' wins made with this many stores (-1: all).
func (ld *ladder) regimeShare(stores int) (float64, int) {
	var xs []float64
	for _, w := range ld.wins {
		if (stores < 0 || w.stores == stores) && w.cash > 0 {
			xs = append(xs, w.price/w.cash)
		}
	}
	return median(xs), len(xs)
}

// lambda: the median of price / (customers x rivals' cash / customers left) over the rivals' wins (n samples).
func (ld *ladder) lambda() (float64, int) {
	var xs []float64
	for _, w := range ld.wins {
		if w.infl > 0 && w.q > 0 {
			xs = append(xs, w.price/(w.q*w.infl))
		}
	}
	return median(xs), len(xs)
}

// rivalBidCond (C2, RivalCond=1): one rival's bid on a store with q customers, conditioned on its store count.
// own = its own prices per customer (all made before it held a store), room = the room's (auction v2).
func (s *Spice) rivalBidCond(t *core.Team, own []float64, room, q float64) (bid float64, seen bool) {
	ld := s.ladderState()
	p0, n0 := ld.regimePPC(0)
	p1, n1 := ld.regimePPC(1)
	switch {
	case len(own) > 0 && q > 0:
		bid, seen = median(own)*q, true
		if t.Stores >= 1 && n0 >= 2 && n1 >= 2 && p0 > 0 {
			bid *= p1 / p0 // its own price was paid with no store; with one it pays what one-store winners pay
		}
	case q > 0 && t.Stores == 0 && n0 >= 2:
		bid = p0 * q
	case q > 0 && t.Stores >= 1 && n1 >= 2:
		bid = p1 * q
	case room > 0 && q > 0:
		bid = room * q
	}
	return bid, seen
}

// ladderRivalBid is the hook in v2Rivals: a rival's predicted bid under the model in force; ok = false keeps
// auction v2's.
func (s *Spice) ladderRivalBid(t *core.Team, own []float64, room, q float64) (bid float64, seen, ok bool) {
	m := s.ladderModelNow()
	switch m.rival {
	case 1:
		bid, seen = s.rivalBidCond(t, own, room, q)
		return bid, seen, bid > 0
	case 2:
		if a, b, fit := s.ladderState().roomFit(); fit && q > 0 {
			return math.Exp(a + b*math.Log(q)), len(own) > 0, true
		}
	case 3:
		ld := s.ladderState()
		sh, n := ld.regimeShare(t.Stores)
		if n < 2 {
			sh, n = ld.regimeShare(-1)
		}
		if n >= 2 && t.Balance > 0 {
			return sh * float64(t.Balance), len(own) > 0, true
		}
	case 4:
		ld := s.ladderState()
		if lam, n := ld.lambda(); n >= 2 && q > 0 && ld.inflNow > 0 {
			return lam * q * ld.inflNow, len(own) > 0, true
		}
	}
	return 0, false, false
}

// ladderPrices: the predicted top rival bid of every store still for sale (not ours), under model m.
func (s *Spice) ladderPrices(o *core.Obs, ix *index, v *auctionView, m ladderModel) map[int64]float64 {
	H := s.v2Horizon(o)
	minBid := float64(maxInt64(o.Set.MinBid, 1))
	open := map[int64]bool{}
	for i := range o.Open {
		open[o.Open[i].StoreID] = true
	}
	type item struct {
		id     int64
		st     *core.Store
		q, pi  float64
		open   bool
		rivals []rivalBid
	}
	var items []item
	for i := range o.Stores {
		x := &o.Stores[i]
		if x.Owner != "" || v.closed[x.ID] || v.ourStores[x.ID] {
			continue
		}
		pi := s.v2Pi(ix, v, x)
		items = append(items, item{id: x.ID, st: x, q: s.m.expectedCustomers(ix, x, v.closed), pi: pi, open: open[x.ID],
			rivals: s.v2Rivals(o, ix, v, x, H, pi)})
	}
	out := make(map[int64]float64, len(items))
	if m.walk == 0 {
		// Auction v2: every store at its top predicted bid; the g = S-1-F lowest-pi ones at the minimum.
		sort.SliceStable(items, func(a, b int) bool { return items[a].pi < items[b].pi })
		left, F, ok := guardSlots(o, v)
		g := 0
		if ok && !m.raw {
			g = left - 1 - F
		}
		for i, it := range items {
			p := minBid
			if i >= g && len(it.rivals) > 0 {
				p = math.Max(minBid, it.rivals[0].bid)
			}
			out[it.id] = p
		}
		return out
	}
	// The ladder: rivals' slots and cash, consumed store by store.
	type riv struct {
		slots int
		cash  float64
	}
	base := map[string]riv{}
	maxS := maxStores(o)
	for i := range o.Teams {
		t := &o.Teams[i]
		if !bidder(o, t) || maxS-t.Stores <= 0 {
			continue
		}
		cash := math.Inf(1)
		if v.ri.known {
			cash = float64(t.Balance)
		}
		base[t.Name] = riv{maxS - t.Stores, cash}
	}
	lam, nLam := s.ladderState().lambda()
	infl := m.rival == 4 && nLam >= 2
	walk := func(order []int, sum map[int64]float64) {
		rs := make(map[string]riv, len(base))
		cashLeft, custLeft := 0.0, 0.0
		for k, x := range base {
			rs[k] = x
			if x.cash >= minBid && !math.IsInf(x.cash, 1) {
				cashLeft += x.cash
			}
		}
		for i := range items {
			custLeft += items[i].q
		}
		for _, i := range order {
			it := &items[i]
			best, bestName := minBid, ""
			if infl && custLeft > 0 && cashLeft > 0 {
				// Inflation ladder: the price follows the cash and the customers still on the board.
				p := lam * it.q * cashLeft / custLeft
				for _, rb := range it.rivals {
					if x, ok := rs[rb.name]; ok && x.slots > 0 && x.cash >= minBid && math.Min(p, x.cash) > best {
						best, bestName = math.Min(p, x.cash), rb.name
					}
				}
				custLeft -= it.q
				if bestName != "" {
					x := rs[bestName]
					x.slots--
					x.cash -= best
					cashLeft -= best
					if x.slots <= 0 {
						cashLeft -= x.cash
					}
					rs[bestName] = x
				}
				sum[it.id] += best
				continue
			}
			custLeft -= it.q
			for _, rb := range it.rivals {
				x, ok := rs[rb.name]
				if !ok || x.slots <= 0 || x.cash < minBid {
					continue
				}
				if b := math.Min(rb.bid, x.cash); b > best {
					best, bestName = b, rb.name
				}
			}
			if bestName != "" {
				x := rs[bestName]
				x.slots--
				x.cash -= best
				rs[bestName] = x
			}
			sum[it.id] += best
		}
	}
	// Order: the rounds on sale now first, then by expected customers (best first).
	idx := make([]int, len(items))
	for i := range idx {
		idx[i] = i
	}
	sort.SliceStable(idx, func(a, b int) bool {
		ia, ib := &items[idx[a]], &items[idx[b]]
		if ia.open != ib.open {
			return ia.open
		}
		if ia.q != ib.q {
			return ia.q > ib.q
		}
		return ia.id < ib.id
	})
	if m.walk == 1 {
		walk(idx, out)
		return out
	}
	nOpen := 0
	for _, i := range idx {
		if items[i].open {
			nOpen++
		}
	}
	K := s.p.LadderOrders
	if K < 1 {
		K = 1
	}
	rng := rand.New(rand.NewSource(int64(len(o.Closed))*7919 + int64(len(items))))
	order := append([]int(nil), idx...)
	for k := 0; k < K; k++ {
		rest := order[nOpen:]
		rng.Shuffle(len(rest), func(a, b int) { rest[a], rest[b] = rest[b], rest[a] })
		walk(order, out)
	}
	for id := range out {
		out[id] /= float64(K)
	}
	return out
}

// ladderAltPrice is the hook in v2Worth: the price of alternative store x under the model in force; ok = false
// keeps auction v2's (the top predicted bid now).
func (s *Spice) ladderAltPrice(o *core.Obs, ix *index, v *auctionView, x *core.Store) (float64, bool) {
	m := s.ladderModelNow()
	if m.walk == 0 {
		return 0, false
	}
	ld := s.ladderState()
	key := [4]int64{o.NowMs, int64(len(o.Closed)), firstOpen(o), int64(m.rival*10+m.walk) + int64(len(v.ourStores))*100}
	if ld.cache == nil || ld.cacheKey != key {
		ld.cache, ld.cacheKey = s.ladderPrices(o, ix, v, m), key
	}
	p, ok := ld.cache[x.ID]
	return p, ok
}

// ladderProbe reports every model's predictions (first sight of a round) and decisions (every call while we
// do not lead it). Evaluation only: it changes nothing in play (the override is restored).
func (s *Spice) ladderProbe(o *core.Obs, ix *index, v *auctionView) {
	ld := s.ld
	if ld == nil || ld.probe == nil || len(o.Open) == 0 || v.holding >= maxStores(o) {
		return
	}
	r := &o.Open[0]
	st := ix.store[r.StoreID]
	if st == nil || r.EndsAtMs > 0 && o.NowMs >= r.EndsAtMs {
		return
	}
	defer func() { ld.force = nil; ld.cache = nil }()
	left, free, _ := guardSlots(o, v)
	snap := LadderSnap{Round: r.ID, Closed: len(o.Closed), Left: left, Free: free, Holding: v.holding,
		Decision: map[string]LadderDecision{}}
	if !ld.seen[r.ID] {
		ld.seen[r.ID] = true
		preds := map[int64]*LadderPred{}
		var order []int64
		for _, lm := range ladderModels {
			m := lm.m
			ld.force, ld.cache = &m, nil
			for id, p := range s.ladderPrices(o, ix, v, m) {
				lp := preds[id]
				if lp == nil {
					x := ix.store[id]
					lp = &LadderPred{StoreID: id, Open: id == r.StoreID, Q: s.m.expectedCustomers(ix, x, v.closed),
						Pi: s.v2Pi(ix, v, x), Price: map[string]float64{}}
					preds[id] = lp
					order = append(order, id)
				}
				lp.Price[lm.name] = p
			}
		}
		for _, id := range order {
			snap.Preds = append(snap.Preds, *preds[id])
		}
	}
	if b := s.bids[r.ID]; !believedLeading(o, r, b) && !(b != nil && b.dead) {
		base := effectiveBase(o, r, b)
		keep := s.rng
		defer func() { s.rng = keep }()
		for _, lm := range ladderModels {
			m := lm.m
			ld.force, ld.cache = &m, nil
			c := s.bidCap(o, ix, v, r)
			w, _ := s.v2Worth(o, ix, v, st)
			d := LadderDecision{Cap: float64(c), Worth: w, Bid: c >= base}
			if d.Bid {
				s.rng = rand.New(rand.NewSource(r.ID)) // the optimizer's tie jitter, without touching ours
				legacy := base + int64(math.Round(s.p.SnipeShade*float64(c-base)))
				d.Amount = s.v2Amount(o, ix, v, r, b, base, c, legacy)
			}
			snap.Decision[lm.name] = d
		}
	} else {
		snap.Decision = nil
	}
	ld.force, ld.cache = nil, nil
	ld.probe(snap)
}
