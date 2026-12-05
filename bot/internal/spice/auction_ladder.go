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
//   5 = the room's top bid as a function of customers and of the room's phase (the share of rivals that own a
//   store): log price = a + b log customers + c phase, fitted on the rivals' wins; in the ladder walk the phase
//   rises when a rival takes its first store (rivals with no store are taken to win first).
//   6 = a rival's own share of its cash: a rival that won a round before bids the median of its own price /
//   cash-before times the cash it holds now (in the ladder walk, the cash left after each win); a rival with no
//   win yet keeps auction v2's bid. Learned from the closed rounds only (a sealed sniper that bids a fixed share
//   of its balance shows it on its first win).
//   7 = 3 for the rivals seen leading or winning a round; auction v2's bid for the others (a rival that never
//   bid, e.g. crashed or idle, is not priced as share x its untouched cash).
//
// LadderProbe (offline evaluation only, bot/cmd/auctioneval): nil in play.

type ladder struct {
	probe    func(LadderSnap)
	force    *ladderModel             // the evaluation's model override (probe only)
	teamAt   map[int64]map[string]tst // round -> rivals' stores and cash while it was open
	roomAt   map[int64][3]float64     // round -> rivals' spendable cash, customers still for sale and phase while it was open
	seen     map[int64]bool           // rounds the probe has reported (evaluation)
	done     map[int64]bool           // closed rounds digested
	wins     []ladderWin              // rivals' wins
	high     map[int64]int64          // store -> top rival bid seen on its round
	ids      map[string]int64         // store name -> id (evaluation)
	inflNow  float64                  // rivals' spendable cash / customers still for sale, this call
	phaseNow float64                  // share of rivals owning a store, this call
	st       *ladderStats             // what the wins say (stats)
	cache    map[int64]float64        // store -> ladder price, for cacheKey
	cacheKey [4]int64
	act      map[string]bool // rivals seen leading a round or winning one (RivalCond 7)
}

type tst struct {
	stores int
	cash   int64
}

// ladderWin is a round a rival won: its stores and cash before, the price, the store's expected customers.
type ladderWin struct {
	name   string
	stores int
	cash   float64
	price  float64
	q      float64
	infl   float64 // rivals' spendable cash / customers still for sale, when it was open (0 = unknown)
	phase  float64 // share of rivals owning a store, when it was open
}

// ladderModel is one way to price the stores still for sale: the rival bid model and the walk.
type ladderModel struct {
	rival int // 0 = auction v2 (v2Rivals), 1 = store-count conditioned, 2 = room fit on customers, 3 = cash share, 4 = inflation, 5 = room fit on customers and phase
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
	Amount     int64   // the decisive bid it would send (v2Amount), 0 = none
	HPi        float64 // H x pi of the store on sale (Worth = HPi - the reference alternative's surplus; card #113)
	Wanted     bool    // rule 2: among the best still for sale that we can hope to win (card #113)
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
	{"MP", ladderModel{rival: 5}},
	{"SP", ladderModel{rival: 5, walk: 2}},
	{"M6", ladderModel{rival: 6}},
	{"S6", ladderModel{rival: 6, walk: 2}},
	{"S7", ladderModel{rival: 7, walk: 2}},
}

func (s *Spice) ladderState() *ladder {
	if s.ld == nil {
		s.ld = &ladder{teamAt: map[int64]map[string]tst{}, roomAt: map[int64][3]float64{}, seen: map[int64]bool{},
			done: map[int64]bool{}, high: map[int64]int64{}, ids: map[string]int64{}, act: map[string]bool{}}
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
	if s.ldScarce == 2 {
		return ladderModel{}
	}
	return ladderModel{rival: s.p.RivalCond, walk: s.p.LadderPrice}
}

func (s *Spice) ladderActive() bool {
	if s.ld != nil && s.ld.probe != nil {
		return true
	}
	return s.ldScarce != 2 && (s.p.LadderPrice != 0 || s.p.RivalCond != 0)
}

// ladderGate decides once per game, at the first auction call that sees the map and the room, whether the ladder
// plays (LadderMinSph, card #147): off when the map has fewer than LadderMinSph stores per house.
func (s *Spice) ladderGate(o *core.Obs) {
	if s.ldScarce != 0 || len(o.Stores) == 0 || len(o.Teams) == 0 {
		return
	}
	s.ldScarce = 1
	if s.p.LadderMinSph > 0 && float64(len(o.Stores)) < s.p.LadderMinSph*float64(len(o.Teams)) {
		s.ldScarce = 2
	}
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
	ld.phaseNow = ladderPhase(o)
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
			ld.roomAt[r.ID] = [3]float64{c, q, ld.phaseNow}
		}
		if r.Leader != "" && r.Leader != o.Me && r.HighBid > ld.high[r.StoreID] {
			ld.high[r.StoreID] = r.HighBid
		}
		if r.Leader != "" && r.Leader != o.Me {
			ld.act[r.Leader] = true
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
		if r.Leader != "" && r.Leader != o.Me {
			ld.act[r.Leader] = true
		}
		if r.Winner != "" && r.Winner != o.Me {
			ld.act[r.Winner] = true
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
		lw := ladderWin{name: name, stores: before.stores, cash: float64(before.cash), price: float64(bid), q: q}
		if rm, ok := ld.roomAt[r.ID]; ok && rm[1] > 0 {
			lw.infl, lw.phase = rm[0]/rm[1], rm[2]
		}
		ld.wins = append(ld.wins, lw)
	}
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

// ladderPhase: the share of the rivals that own at least one store.
func ladderPhase(o *core.Obs) float64 {
	n, own := 0, 0
	for i := range o.Teams {
		t := &o.Teams[i]
		if !bidder(o, t) {
			continue
		}
		n++
		if t.Stores > 0 {
			own++
		}
	}
	if n == 0 {
		return 0
	}
	return float64(own) / float64(n)
}

// ladderStats is what the rivals' wins say, recomputed when a win is added.
type ladderStats struct {
	n          int        // wins digested
	ppc        [2]float64 // median price per customer of wins made with 0 / >= 1 store
	nppc       [2]int
	share      [3]float64 // median price / cash-before of wins made with 0 / >= 1 / any store
	nshare     [3]int
	fitA, fitB float64 // log price = a + b log customers (b within [0.3, 1.2])
	fitOK      bool    // at least 4 wins
	robA, robB float64 // the same fit without the uncontested wins (LadderFitFloor, card #113)
	robOK      bool    // at least 4 wins left
	robN       int     // wins left in it
	lambda     float64 // median price / (customers x rivals' cash / customers left)
	nLambda    int
	phA, phB   float64 // log price = phA + phB log customers + phC phase (phC within [-3, 0.5])
	phC        float64
	phOK       bool               // at least 6 wins
	ownShare   map[string]float64 // rival -> median price / cash-before of its own wins
}

// stats: floor = LadderFitFloor (constant in a game; 0 = no robust fit).
func (ld *ladder) stats(floor float64) *ladderStats {
	if ld.st != nil && ld.st.n == len(ld.wins) {
		return ld.st
	}
	st := &ladderStats{n: len(ld.wins)}
	var ppc [2][]float64
	var share [3][]float64
	var lam, xs, ys, ps []float64
	for _, w := range ld.wins {
		k := 0
		if w.stores > 0 {
			k = 1
		}
		if w.q > 0 {
			ppc[k] = append(ppc[k], w.price/w.q)
			if w.price > 1 {
				xs, ys, ps = append(xs, math.Log(w.q)), append(ys, math.Log(w.price)), append(ps, w.phase)
			}
			if w.infl > 0 {
				lam = append(lam, w.price/(w.q*w.infl))
			}
		}
		if w.cash > 0 {
			share[k] = append(share[k], w.price/w.cash)
			share[2] = append(share[2], w.price/w.cash)
		}
	}
	for k := 0; k < 2; k++ {
		st.ppc[k], st.nppc[k] = median(ppc[k]), len(ppc[k])
	}
	for k := 0; k < 3; k++ {
		st.share[k], st.nshare[k] = median(share[k]), len(share[k])
	}
	st.lambda, st.nLambda = median(lam), len(lam)
	own := map[string][]float64{}
	for _, w := range ld.wins {
		if w.cash > 0 && w.name != "" {
			own[w.name] = append(own[w.name], w.price/w.cash)
		}
	}
	st.ownShare = make(map[string]float64, len(own))
	for k, xs := range own {
		st.ownShare[k] = median(xs)
	}
	st.fitA, st.fitB, st.fitOK = fitLogLog(xs, ys)
	if floor > 0 {
		// Card #113: without the wins far below the room's going rate per customer (uncontested leftovers):
		// price per customer under floor x the upper quartile of the wins' prices per customer.
		lp := make([]float64, len(xs))
		for i := range xs {
			lp[i] = ys[i] - xs[i] // log(price per customer)
		}
		cut := math.Log(floor) + upperQuartile(lp) // robust while up to 3/4 of the wins are leftovers
		var rx, ry []float64
		for i := range xs {
			if lp[i] >= cut {
				rx, ry = append(rx, xs[i]), append(ry, ys[i])
			}
		}
		st.robA, st.robB, st.robOK = fitLogLog(rx, ry)
		st.robN = len(rx)
	}
	if len(xs) >= 6 {
		st.phA, st.phB, st.phC, st.phOK = fitPhase(xs, ps, ys)
	}
	ld.st = st
	return st
}

// upperQuartile: the 75th percentile (nearest rank below) of xs, 0 for none.
func upperQuartile(xs []float64) float64 {
	if len(xs) == 0 {
		return 0
	}
	c := append([]float64(nil), xs...)
	sort.Float64s(c)
	return c[3*(len(c)-1)/4]
}

// fitLogLog: least squares y = a + b x over at least 4 points, b within [0.3, 1.2] (1 when x does not vary).
func fitLogLog(xs, ys []float64) (a, b float64, ok bool) {
	n := float64(len(xs))
	if n < 4 {
		return 0, 0, false
	}
	var sx, sy, sxx, sxy float64
	for i := range xs {
		sx, sy, sxx, sxy = sx+xs[i], sy+ys[i], sxx+xs[i]*xs[i], sxy+xs[i]*ys[i]
	}
	b = 1
	if d := n*sxx - sx*sx; d > 1e-9 {
		b = (n*sxy - sx*sy) / d
	}
	b = math.Min(1.2, math.Max(0.3, b))
	return (sy - b*sx) / n, b, true
}

// fitPhase: least squares y = a + b x + c p, b within [0.3, 1.2] and c within [-3, 0.5] (refitted with the
// clamped one fixed); ok = false when the design is degenerate.
func fitPhase(x, p, y []float64) (a, b, c float64, ok bool) {
	n := float64(len(x))
	var sx, sp, sy, sxx, spp, sxp, sxy, spy float64
	for i := range x {
		sx, sp, sy = sx+x[i], sp+p[i], sy+y[i]
		sxx, spp, sxp = sxx+x[i]*x[i], spp+p[i]*p[i], sxp+x[i]*p[i]
		sxy, spy = sxy+x[i]*y[i], spy+p[i]*y[i]
	}
	// Centered normal equations for (b, c).
	cxx, cpp, cxp := sxx-sx*sx/n, spp-sp*sp/n, sxp-sx*sp/n
	cxy, cpy := sxy-sx*sy/n, spy-sp*sy/n
	det := cxx*cpp - cxp*cxp
	switch {
	case det > 1e-9:
		b = (cxy*cpp - cpy*cxp) / det
		c = (cpy*cxx - cxy*cxp) / det
	case cxx > 1e-9:
		b, c = cxy/cxx, 0
	default:
		return 0, 0, 0, false
	}
	clampB := math.Min(1.2, math.Max(0.3, b))
	clampC := math.Min(0.5, math.Max(-3, c))
	if clampB != b && cpp > 1e-9 {
		c = (cpy - clampB*cxp) / cpp
	} else if clampC != c && cxx > 1e-9 {
		b = (cxy - clampC*cxp) / cxx
	}
	b, c = math.Min(1.2, math.Max(0.3, b)), math.Min(0.5, math.Max(-3, c))
	a = (sy - b*sx - c*sp) / n
	return a, b, c, true
}

// rivalBidModel: one rival's bid on a store (q customers) under rival model `model`, given its store count and
// cash; ok = false when the model has too little data (auction v2's bid applies). ownMed = the median of its
// own prices per customer (0 = none; all made before it held a store). amt: asked for the decisive bid's win
// probability (v2Best via v2Rivals), not for an alternative store's price (the ladder walk, or v2Rivals from the
// cap's paths when ladderPrice is 0); only LadderFitScope reads it.
func (s *Spice) rivalBidModel(model int, name string, stores int, cash, ownMed, room, q float64, amt bool) (bid float64, ok bool) {
	if q <= 0 {
		return 0, false
	}
	ld := s.ladderState()
	st := ld.stats(s.p.LadderFitFloor)
	k := 0
	if stores > 0 {
		k = 1
	}
	switch model {
	case 1:
		switch {
		case ownMed > 0:
			bid = ownMed * q
			if k == 1 && st.nppc[0] >= 2 && st.nppc[1] >= 2 && st.ppc[0] > 0 {
				bid *= st.ppc[1] / st.ppc[0] // its own price was paid with no store; with one it pays what one-store winners pay
			}
		case st.nppc[k] >= 2:
			bid = st.ppc[k] * q
		case room > 0:
			bid = room * q
		}
		return bid, bid > 0
	case 2:
		if s.robustFit(amt) {
			if st.robOK {
				return math.Exp(st.robA + st.robB*math.Log(q)), true
			}
			return 0, false
		}
		if st.fitOK {
			return math.Exp(st.fitA + st.fitB*math.Log(q)), true
		}
	case 3:
		sh, n := st.share[k], st.nshare[k]
		if n < 2 {
			sh, n = st.share[2], st.nshare[2]
		}
		if n >= 2 && cash > 0 && !math.IsInf(cash, 1) {
			return sh * cash, true
		}
	case 4:
		if st.nLambda >= 2 && ld.inflNow > 0 {
			return st.lambda * q * ld.inflNow, true
		}
	case 5:
		if st.phOK {
			return math.Exp(st.phA + st.phB*math.Log(q) + st.phC*ld.phaseNow), true
		}
	case 7:
		if !ld.act[name] {
			return 0, false // never seen leading or winning a round (idle, crashed, or not bidding): auction v2's bid
		}
		return s.rivalBidModel(3, name, stores, cash, ownMed, room, q, amt)
	case 6:
		if sh, ok := st.ownShare[name]; ok && cash > 0 && !math.IsInf(cash, 1) {
			return sh * cash, true
		}
	}
	return 0, false
}

// robustFit: whether the room fit without the uncontested wins applies here (LadderFitFloor, LadderFitScope; amt =
// asked for the decisive bid rather than for an alternative's price).
func (s *Spice) robustFit(amt bool) bool {
	if s.p.LadderFitFloor <= 0 {
		return false
	}
	switch s.p.LadderFitScope {
	case 1:
		return amt
	case 2:
		return !amt
	}
	return true
}

// ladderRivalBid is the hook in v2Rivals: a rival's predicted bid under the model in force; ok = false keeps
// auction v2's. amt: see rivalBidModel.
func (s *Spice) ladderRivalBid(t *core.Team, own []float64, room, q float64, amt bool) (bid float64, seen, ok bool) {
	m := s.ladderModelNow()
	if m.rival == 0 {
		return 0, false, false
	}
	bid, ok = s.rivalBidModel(m.rival, t.Name, t.Stores, float64(t.Balance), median(own), room, q, amt)
	return bid, len(own) > 0, ok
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
		id    int64
		q, pi float64
		open  bool
		top   float64 // auction v2's top predicted bid (walk 0)
	}
	var items []item
	for i := range o.Stores {
		x := &o.Stores[i]
		if x.Owner != "" || v.closed[x.ID] || v.ourStores[x.ID] {
			continue
		}
		it := item{id: x.ID, q: s.m.expectedCustomers(ix, x, v.closed), pi: s.v2Pi(ix, v, x), open: open[x.ID]}
		if m.walk == 0 {
			if rs := s.v2Rivals(o, ix, v, x, H, it.pi, false); len(rs) > 0 { // the cap's prices
				it.top = rs[0].bid
			}
		}
		items = append(items, it)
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
			if i >= g {
				p = math.Max(minBid, it.top)
			}
			out[it.id] = p
		}
		return out
	}
	// The ladder: each rival's slots, cash and store count, consumed store by store; its bid follows its state.
	w := s.v2State()
	room := s.v2RoomMedian(o, v, w)
	prior := 0.35 * H
	priorCap := math.Inf(1)
	if sb := o.Set.StartingBalance; sb > 0 {
		priorCap = 0.45 * float64(sb)
	}
	type riv struct {
		name          string
		slots, stores int
		cash, ownMed  float64
	}
	var base []riv
	maxS := maxStores(o)
	for i := range o.Teams {
		t := &o.Teams[i]
		if !bidder(o, t) || maxS-t.Stores <= 0 {
			continue
		}
		cash := math.Inf(1)
		if v.ri.known {
			if t.Balance < int64(minBid) {
				continue
			}
			cash = float64(t.Balance)
		}
		base = append(base, riv{name: t.Name, slots: maxS - t.Stores, stores: t.Stores, cash: cash, ownMed: median(w.ppc[t.Name])})
	}
	bidOf := func(r *riv, it *item) float64 {
		b, ok := s.rivalBidModel(m.rival, r.name, r.stores, r.cash, r.ownMed, room, it.q, false)
		if !ok {
			switch {
			case r.ownMed > 0 && it.q > 0:
				b = r.ownMed * it.q
			case room > 0 && it.q > 0:
				b = room * it.q
			default:
				b = math.Min(prior*it.pi, priorCap)
			}
		}
		return math.Min(b, r.cash)
	}
	st := s.ladderState().stats(s.p.LadderFitFloor)
	infl := m.rival == 4 && st.nLambda >= 2
	phased := m.rival == 5 && st.phOK
	nBidders, owning0 := 0, 0
	for i := range o.Teams {
		if t := &o.Teams[i]; bidder(o, t) {
			nBidders++
			if t.Stores > 0 {
				owning0++
			}
		}
	}
	rs := make([]riv, len(base))
	walk := func(order []int, sum map[int64]float64) {
		copy(rs, base)
		owning := owning0
		cashLeft, custLeft := 0.0, 0.0
		for _, r := range rs {
			if !math.IsInf(r.cash, 1) {
				cashLeft += r.cash
			}
		}
		for i := range items {
			custLeft += items[i].q
		}
		for _, i := range order {
			it := &items[i]
			best, bi := minBid, -1
			for j := range rs {
				r := &rs[j]
				if r.slots <= 0 || r.cash < minBid {
					continue
				}
				var b float64
				switch {
				case infl && custLeft > 0 && cashLeft > 0:
					b = math.Min(st.lambda*it.q*cashLeft/custLeft, r.cash) // the price follows the cash and customers left
				case phased && it.q > 0 && nBidders > 0:
					ph := float64(owning) / float64(nBidders)
					b = math.Min(math.Exp(st.phA+st.phB*math.Log(it.q)+st.phC*ph), r.cash)
				default:
					b = bidOf(r, it)
				}
				// Equal room-level bids: a rival with no store first (it fears ending without one).
				if b > best || (phased && bi >= 0 && b == best && r.stores == 0 && rs[bi].stores > 0) {
					best, bi = b, j
				}
			}
			custLeft -= it.q
			if bi >= 0 {
				r := &rs[bi]
				if r.stores == 0 {
					owning++
				}
				r.slots--
				r.stores++
				r.cash -= best
				cashLeft -= best
				if r.slots <= 0 && !math.IsInf(r.cash, 1) {
					cashLeft -= r.cash
				}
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
			d := LadderDecision{Cap: float64(c), Worth: w, Bid: c >= base, HPi: s.v2Horizon(o) * s.v2Pi(ix, v, st),
				Wanted: s.guardWanted(o, v, s.auctionStoreValue(ix, v, st))}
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
