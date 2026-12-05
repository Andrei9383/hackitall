package covaliu

import (
	"math"
	"sort"
)

// Port of covaliu's spicebot/internal/strat/types.go + brain.go @ d9ff9a4 (their line numbers in comments).
// Pricing (exact search over every integer price with a rating-value term), supply (one supplier per order,
// cash shared across stores), stuck-contract cancels. Telemetry (StoreDecision) is dropped; the Act calls go
// to a collector that turns them into core actions (see strategy.go).

type zoneInfo struct {
	ID     int64
	Name   string
	Pop    int
	Stores []int64
}

type storeInfo struct {
	ID     int64
	Name   string
	Shelf  int
	Zones  []int64
	Rating float64
	Owner  string
}

type supplierInfo struct {
	ID    int64
	Name  string
	Price int64
	Cap   int
	Used  int
}

type teamInfo struct {
	Name    string
	Score   int64
	Balance int64
	Revenue int64
}

// obs is their strat.Obs (types.go:43-62); OracleZoneAvg (simulator only) is dropped.
type obs struct {
	Tick         int64
	PlayingTicks int64
	Me           string
	Balance      int64
	Params       gameParams

	Zones        []zoneInfo
	Stores       map[int64]*storeInfo
	Participants map[string]bool
	Suppliers    []supplierInfo
	Teams        []teamInfo

	MyInv     map[int64]int
	Contracts []contract
}

func (o *obs) AvgWholesale() float64 {
	if len(o.Suppliers) == 0 {
		return 0
	}
	s := 0.0
	for _, x := range o.Suppliers {
		s += float64(x.Price)
	}
	return s / float64(len(o.Suppliers))
}

func (o *obs) MinWholesale() int64 {
	var m int64
	for i, x := range o.Suppliers {
		if i == 0 || x.Price < m {
			m = x.Price
		}
	}
	return m
}

func (o *obs) MyStores() []int64 {
	var ids []int64
	for id, s := range o.Stores {
		if s.Owner == o.Me {
			ids = append(ids, id)
		}
	}
	sort.Slice(ids, func(i, j int) bool { return ids[i] < ids[j] })
	return ids
}

func (o *obs) OwnedParticipating(z *zoneInfo) []int64 {
	var out []int64
	for _, sid := range z.Stores {
		s := o.Stores[sid]
		if s != nil && s.Owner != "" && o.Participants[s.Owner] {
			out = append(out, sid)
		}
	}
	return out
}

func (o *obs) Zone(id int64) *zoneInfo {
	for i := range o.Zones {
		if o.Zones[i].ID == id {
			return &o.Zones[i]
		}
	}
	return nil
}

// act is their strat.Act (types.go:118-122).
type act interface {
	SetPrice(storeID, price int64) error
	Submit(supplierID, storeID int64, qty int, offeredPrice, duration int64) error
	Cancel(contractID int64) error
}

type brain struct {
	Cfg Params

	prev      *obs
	prices    map[int64]int64
	zoneAvg   map[int64]float64
	noComp    map[int64]int
	congested map[int64]int64
	contested map[int64]int64
	renewPrem map[int64]int64
	lastSold  map[int64]int
	ratingMul float64
}

func newBrain(cfg Params) *brain {
	return &brain{Cfg: cfg, prices: map[int64]int64{}, zoneAvg: map[int64]float64{}, noComp: map[int64]int{},
		congested: map[int64]int64{}, contested: map[int64]int64{}, renewPrem: map[int64]int64{}, lastSold: map[int64]int{},
		ratingMul: 1}
}

// holdPrice (brain.go:153-155): at/above the reservation price willing demand is 0.
func holdPrice(avgWholesale float64, p gameParams) int64 {
	return int64(math.Ceil(p.Reservation(avgWholesale))) + 1
}

func zonePools(o *obs, sid int64) (zones []int64, pools []int) {
	st := o.Stores[sid]
	zs := append([]int64(nil), st.Zones...)
	sort.Slice(zs, func(i, j int) bool { return zs[i] < zs[j] })
	for _, zid := range zs {
		z := o.Zone(zid)
		if z == nil {
			continue
		}
		owned := o.OwnedParticipating(z)
		total := 0.0
		for _, x := range owned {
			total += o.Stores[x].Rating
		}
		cust := customers(z.Pop, st.Rating, total, max(1, len(owned)))
		zones = append(zones, zid)
		pools = append(pools, o.Params.Pool(cust))
	}
	return
}

func rivalUnits(o *obs, zid, me int64, avg, R float64) float64 {
	z := o.Zone(zid)
	owned := o.OwnedParticipating(z)
	total := 0.0
	for _, x := range owned {
		total += o.Stores[x].Rating
	}
	u := 0.0
	for _, x := range owned {
		if x == me {
			continue
		}
		cust := customers(z.Pop, o.Stores[x].Rating, total, len(owned))
		u += float64(o.Params.Pool(cust)) * math.Max(0, 1-avg/R)
	}
	return u
}

func deliveriesAt(cs []contract, store, now, at int64) int {
	d := 0
	for _, c := range cs {
		if c.StoreID != store {
			continue
		}
		switch c.Status {
		case "ACTIVE":
			if at <= c.EndTick {
				d += c.Qty
			}
		case "QUEUED":
			if at >= now+2 && at <= c.EndTick {
				d += c.Qty
			}
		}
	}
	return d
}

func activeDeliveries(cs []contract, store int64) int {
	d := 0
	for _, c := range cs {
		if c.StoreID == store && c.Status == "ACTIVE" {
			d += c.Qty
		}
	}
	return d
}

func (b *brain) playingTicks(o *obs) int64 {
	if o.PlayingTicks > 0 {
		return o.PlayingTicks
	}
	return 500
}

// estimate (brain.go:238-325): rivals' average price per zone, inverted from our own rating change.
func (b *brain) estimate(o *obs) {
	pr := b.prev
	if pr == nil {
		return
	}
	R := o.Params.Reservation(o.AvgWholesale())
	for _, sid := range o.MyStores() {
		ps, ok := pr.Stores[sid]
		if !ok || ps.Owner != o.Me {
			continue
		}
		price, ok := b.prices[sid]
		if !ok {
			continue
		}
		zones, pools := zonePools(pr, sid)
		frac := o.Params.Fraction(price, pr.AvgWholesale())
		W := 0
		wz := make([]int, len(pools))
		for i, p := range pools {
			wz[i] = min(willing(p, frac), p)
			W += wz[i]
		}
		inv0 := pr.MyInv[sid]
		del := min(activeDeliveries(pr.Contracts, sid), ps.Shelf-inv0)
		sold := inv0 + max(del, 0) - o.MyInv[sid]
		if sold < 0 {
			b.lastSold[sid] = -1
			continue
		}
		b.lastSold[sid] = sold
		f := o.Params.FulfillmentDelta(W, sold)
		r0, r1 := ps.Rating, o.Stores[sid].Rating
		bound := 0
		if r1 >= o.Params.MaxRating-1e-9 {
			bound = 1
		} else if r1 <= o.Params.MinRating+1e-9 {
			bound = -1
		}
		if sold == 0 || (bound != 0 && !b.Cfg.CapBound) {
			continue
		}
		pa := r1 - r0 - f
		if bound == 0 && math.Abs(pa) < 1e-12 {
			for _, z := range zones {
				b.noComp[z]++
			}
			continue
		}
		x := pa / o.Params.RatingDeltaScale
		if x >= 1 || (bound != 0 && x <= -50) {
			continue
		}
		aIncl := float64(price) / (1 - x)
		for i, z := range zones {
			b.noComp[z] = 0
			sz := float64(sold) * float64(wz[i]) / math.Max(1, float64(W))
			ao := aIncl
			for it := 0; it < 12; it++ {
				uo := rivalUnits(pr, z, sid, ao, R)
				if uo < 1 {
					break
				}
				ao = (aIncl*(uo+sz) - float64(price)*sz) / uo
				ao = math.Max(1, math.Min(R, ao))
			}
			if bound != 0 {
				if old, ok := b.zoneAvg[z]; !ok {
					if bound > 0 {
						b.zoneAvg[z] = ao
					}
				} else if (bound > 0 && old < ao) || (bound < 0 && old > ao) {
					b.zoneAvg[z] = ao
				}
				continue
			}
			if old, ok := b.zoneAvg[z]; ok {
				b.zoneAvg[z] = b.Cfg.EMA*ao + (1-b.Cfg.EMA)*old
			} else {
				b.zoneAvg[z] = ao
			}
		}
	}
}

type priceEval struct {
	price int64
	obj   float64
	will  int
	sold  int
	dR    float64
}

// bestPrice (brain.go:337-445): revenue + value of kept stock + value of the rating change, every integer
// price from the cheapest supplier to ceil(R)+1; with an empty shelf, the hold price.
func (b *brain) bestPrice(o *obs, sid int64, stock, room int, cKeep float64, horizon float64) priceEval {
	p := o.Params
	avgW := o.AvgWholesale()
	R := p.Reservation(avgW)
	st := o.Stores[sid]
	r := st.Rating
	zones, pools := zonePools(o, sid)

	cMarg := math.Max(cKeep, float64(o.MinWholesale()))
	unitMargin := math.Max(0, (R-cMarg)*(R-cMarg)/(4*R))
	dProfitDr := 0.0
	type zctx struct {
		hasRivals bool
		ao, uo    float64
	}
	zc := make([]zctx, len(zones))
	for i, zid := range zones {
		z := o.Zone(zid)
		owned := o.OwnedParticipating(z)
		S := 0.0
		for _, x := range owned {
			S += o.Stores[x].Rating
		}
		if S > 0 {
			dProfitDr += float64(z.Pop) * (S - r) / (S * S) * p.DemandPerCustomer * unitMargin
		}
		rivals := 0
		for _, x := range owned {
			if x != sid {
				rivals++
			}
		}
		ao, ok := b.zoneAvg[zid]
		if !ok {
			ao = b.Cfg.PriorAvgFrac * R
		}
		uo := rivalUnits(o, zid, sid, ao, R)
		zc[i] = zctx{hasRivals: rivals > 0 && b.noComp[zid] < 3 && uo >= 1, ao: ao, uo: uo}
	}

	best := priceEval{obj: math.Inf(-1)}
	lo := o.MinWholesale()
	hi := int64(math.Ceil(R)) + 1
	if b.Cfg.NoT1Fix {
		if b.Cfg.FixedPrice > 0 {
			if stock > 0 {
				lo, hi = b.Cfg.FixedPrice, b.Cfg.FixedPrice
			} else {
				lo = hi
			}
		}
	} else if stock <= 0 {
		lo = hi
	} else if b.Cfg.FixedPrice > 0 {
		lo, hi = b.Cfg.FixedPrice, b.Cfg.FixedPrice
	}
	if b.Cfg.PredTicks > 0 && o.Tick < b.Cfg.PredTicks && stock > 0 && b.Cfg.FixedPrice == 0 {
		pp := int64(math.Round(b.Cfg.PredFrac * R))
		if pp <= o.MinWholesale() {
			pp = o.MinWholesale() + 1
		}
		lo, hi = pp, pp
	}
	for price := lo; price <= hi; price++ {
		frac := p.Fraction(price, avgW)
		wz := make([]int, len(pools))
		W := 0
		for i, pl := range pools {
			wz[i] = min(willing(pl, frac), pl)
			W += wz[i]
		}
		alloc := allocateStock(stock, wz)
		sold := 0
		for _, a := range alloc {
			sold += a
		}
		left := stock - sold
		kept := min(left, max(room, 0))
		obj := float64(price)*float64(sold) + cKeep*float64(kept)
		f := p.FulfillmentDelta(W, sold)
		pa := 0.0
		if sold > 0 {
			for i := range zones {
				if alloc[i] == 0 || !zc[i].hasRivals {
					continue
				}
				s := float64(alloc[i])
				a := (zc[i].ao*zc[i].uo + float64(price)*s) / (zc[i].uo + s)
				if a > 0 {
					pa += s * (a - float64(price)) / a * p.RatingDeltaScale
				}
			}
			pa /= float64(sold)
		}
		nr := p.Clamp(r + f + pa)
		dR := nr - r
		obj += dR * horizon * b.Cfg.RatingWeight * dProfitDr * b.ratingMul
		if obj > best.obj+1e-9 || (!b.Cfg.NoT1Fix && obj >= best.obj-1e-9) {
			best = priceEval{price: price, obj: obj, will: W, sold: sold, dR: dR}
		}
	}
	return best
}

// onTick (brain.go:448-586): once per completed tick and once at PLAYING start with Tick 0.
func (b *brain) onTick(o *obs, a act) {
	b.estimate(o)
	T := b.playingTicks(o)
	t := o.Tick
	if t >= T {
		b.prev = o
		return
	}
	p := o.Params
	minW := float64(o.MinWholesale())
	balance := o.Balance

	live := make([]contract, 0, len(o.Contracts))
	for _, c := range o.Contracts {
		stuck := c.Status == "QUEUED" && t-c.SubmittedTick >= b.Cfg.StuckTicks && c.EndTick > t+1
		doomed := b.Cfg.CancelDoomed && c.Status == "QUEUED" && c.EndTick > t &&
			float64(c.EndTick-t-1) <= b.Cfg.DoomFrac*float64(c.Duration)
		if stuck || doomed {
			if err := a.Cancel(c.ID); err == nil {
				balance += refund(&c, t, p.CancelPenaltyPct)
				if stuck && b.Cfg.RenewK > 0 && b.Cfg.RenewEsc && c.OfferedPrice > b.listPrice(o, c.SupplierID) {
					b.renewPrem[c.SupplierID]++
				} else if b.Cfg.ContestAfterStuck && b.Cfg.PremiumK > 0 && c.OfferedPrice <= b.listPrice(o, c.SupplierID) {
					b.contested[c.SupplierID] = t + 25
				} else {
					b.congested[c.SupplierID] = t + 25
				}
				continue
			}
		}
		live = append(live, c)
	}

	remaining := float64(T - (t + 1))
	horizon := math.Max(0, math.Min(b.Cfg.RatingHorizon, remaining))
	if b.Cfg.EndKappa > 0 && b.Cfg.RatingWeight > 0 { // 349f509, brain.go:525-527 @c4d3c06 (OFF)
		horizon = math.Min(horizon, b.Cfg.EndKappa*remaining/b.Cfg.RatingWeight)
	}
	lastTick := t+1 >= T

	renewable := map[int64]int{}
	if b.Cfg.RenewK > 0 {
		for _, c := range live {
			if c.Status == "ACTIVE" && c.EndTick == t+1 {
				renewable[c.SupplierID] += c.Qty
			}
		}
	}
	b.ratingMul = 1
	if b.Cfg.CashShadow > 0 {
		b.ratingMul = b.cashShadow(o, live, balance, horizon)
	}
	var reqs []supplyReq
	pending := map[int64]int{}
	for _, c := range live {
		if c.Status == "QUEUED" {
			pending[c.SupplierID] += c.Qty
		}
	}

	for _, sid := range o.MyStores() {
		st := o.Stores[sid]
		inv := o.MyInv[sid]
		next := min(activeDeliveries(live, sid), st.Shelf-inv)
		stock := inv + max(next, 0)
		del2 := deliveriesAt(live, sid, t, t+2)
		cKeep := float64(b.replacementCost(o))
		room := st.Shelf - del2
		if lastTick {
			cKeep, room = minW, stock
		}
		ev := b.bestPrice(o, sid, stock, room, cKeep, horizon)
		unc := b.bestPrice(o, sid, 1<<20, 1<<20, float64(b.replacementCost(o)), horizon)
		if cur, ok := b.prices[sid]; !ok || cur != ev.price {
			if err := a.SetPrice(sid, ev.price); err == nil {
				b.prices[sid] = ev.price
			}
		}

		flow := float64(unc.will) * b.Cfg.FlowMult
		left := float64(stock - ev.sold)
		desired := flow + (b.Cfg.BufferTicks*flow-left)/2
		desired = math.Min(desired, float64(st.Shelf)-left)
		gap := int(math.Round(desired)) - del2
		minQty := max(b.Cfg.MinContractQty, int(math.Ceil(b.Cfg.MinQtyFrac*flow)))
		endLimit := T - t
		if b.Cfg.EndAtTPlus1 {
			endLimit++
		}
		maxDur := p.MaxDuration(T)
		dur := min(maxDur, endLimit)
		if gap >= minQty && dur >= 2 && (!b.Cfg.NoLateSubmit || t+2 <= T) { // NoLateSubmit: 349f509 (OFF)
			for _, pk := range b.pickSuppliers(o, gap, minQty, pending, renewable, t, dur) {
				sup := pk.sup
				offered := sup.Price
				chunks := 1
				if pk.renew {
					offered += pk.prem
					renewable[sup.ID] -= pk.qty
				} else if b.contestedOrder(sup, pk.qty, pending[sup.ID], t, dur) {
					offered += b.Cfg.PremiumK
					chunks = max(1, min(b.Cfg.Chunks, pk.qty))
				}
				pending[sup.ID] += pk.qty
				for k := 0; k < chunks; k++ {
					q := pk.qty / chunks
					if k < pk.qty%chunks {
						q++
					}
					reqs = append(reqs, supplyReq{store: sid, sup: sup.ID, price: offered, qty: q, dur: dur})
				}
			}
		}
	}
	b.submitAll(a, reqs, balance-b.Cfg.CashReserve)
	b.prev = o
}

func (b *brain) cashShadow(o *obs, live []contract, balance int64, horizon float64) float64 {
	minW := float64(o.MinWholesale())
	need := 0.0
	have := float64(balance)
	for _, sid := range o.MyStores() {
		unc := b.bestPrice(o, sid, 1<<20, 1<<20, float64(b.replacementCost(o)), horizon)
		need += minW * float64(unc.will) * b.Cfg.FlowMult * float64(max(b.Cfg.MinDur, 2))
		have += minW * float64(o.MyInv[sid])
	}
	for _, c := range live {
		left := c.EndTick - max(o.Tick, c.StartTick)
		if c.Status == "QUEUED" {
			left = c.EndTick - o.Tick - 1
		}
		if left > 0 {
			have += minW * float64(c.Qty) * float64(left)
		}
	}
	if need <= 0 {
		return 1
	}
	m := math.Max(0, math.Min(1, have/need))
	return math.Pow(m, b.Cfg.CashShadow)
}

type supplyReq struct {
	store, sup int64
	price      int64
	qty        int
	dur        int64
}

// submitAll (brain.go:625-659): shares scarce cash across stores: first shorten durations (down to MinDur),
// then scale quantities.
func (b *brain) submitAll(a act, reqs []supplyReq, avail int64) {
	if len(reqs) == 0 || avail <= 0 {
		return
	}
	var perTick, full int64
	for _, r := range reqs {
		perTick += r.price * int64(r.qty)
		full += r.price * int64(r.qty) * r.dur
	}
	if full > avail {
		common := avail / perTick
		minDur := int64(max(b.Cfg.MinDur, 2))
		for i := range reqs {
			r := &reqs[i]
			if common >= minDur {
				r.dur = min(r.dur, common)
			} else {
				r.dur = min(r.dur, minDur)
				r.qty = int(float64(avail) * float64(r.price*int64(r.qty)) / float64(perTick) / float64(r.price*r.dur))
			}
		}
	}
	for _, r := range reqs {
		if r.qty < 1 || r.dur < 2 {
			continue
		}
		_ = a.Submit(r.sup, r.store, r.qty, r.price, r.dur)
	}
}

func (b *brain) replacementCost(o *obs) int64 {
	best := int64(0)
	for _, s := range o.Suppliers {
		if s.Cap-s.Used < 1 {
			continue
		}
		if best == 0 || s.Price < best {
			best = s.Price
		}
	}
	if best == 0 {
		best = o.MinWholesale()
	}
	return best
}

func (b *brain) listPrice(o *obs, supplierID int64) int64 {
	for _, s := range o.Suppliers {
		if s.ID == supplierID {
			return s.Price
		}
	}
	return 0
}

func (b *brain) contestedOrder(s *supplierInfo, qty, pending int, t, dur int64) bool {
	if b.Cfg.PremiumK <= 0 && b.Cfg.Chunks <= 1 {
		return false
	}
	if t < b.Cfg.ContestTicks || dur <= b.Cfg.ContestShortDur {
		return true
	}
	if until, ok := b.contested[s.ID]; ok && until > t {
		return true
	}
	return b.Cfg.ContestUtil > 0 && s.Cap > 0 && float64(s.Used+pending+qty) >= b.Cfg.ContestUtil*float64(s.Cap)
}

type pick struct {
	sup   *supplierInfo
	qty   int
	renew bool
	prem  int64
}

func (b *brain) pickSuppliers(o *obs, qty, minQty int, pending, renewable map[int64]int, t, dur int64) []pick {
	if !b.Cfg.SplitOrders {
		alt := b.pickSupplier(o, qty, pending, t)
		if r, prem := b.pickRenewal(o, qty, pending, renewable, t, dur, alt); r != nil {
			return []pick{{sup: r, qty: qty, renew: true, prem: prem}}
		}
		if alt != nil {
			return []pick{{sup: alt, qty: qty}}
		}
		return nil
	}
	sups := append([]supplierInfo(nil), o.Suppliers...)
	sort.SliceStable(sups, func(i, j int) bool { return sups[i].Price < sups[j].Price })
	var out []pick
	left := qty
	for i := range sups {
		if left <= 0 {
			break
		}
		s := &sups[i]
		if until, ok := b.congested[s.ID]; ok && until > t {
			continue
		}
		free := s.Cap - s.Used - pending[s.ID]
		usable := int(math.Floor(float64(free) / (1 + b.Cfg.SupplierSafety)))
		if usable >= left {
			out = append(out, pick{sup: s, qty: left})
			left = 0
		} else if usable >= minQty {
			out = append(out, pick{sup: s, qty: usable})
			left -= usable
		}
	}
	return out
}

func (b *brain) pickRenewal(o *obs, qty int, pending, renewable map[int64]int, t, dur int64, alt *supplierInfo) (*supplierInfo, int64) {
	if b.Cfg.RenewK <= 0 || dur < 5 {
		return nil, 0
	}
	var ceil int64
	if alt != nil {
		ceil = alt.Price
	} else {
		for _, s := range o.Suppliers {
			ceil = max(ceil, s.Price+1)
		}
	}
	var best *supplierInfo
	var bestPrem int64
	for i := range o.Suppliers {
		s := &o.Suppliers[i]
		if renewable[s.ID] <= 0 {
			continue
		}
		if until, ok := b.congested[s.ID]; ok && until > t {
			continue
		}
		prem := b.Cfg.RenewK + b.renewPrem[s.ID]
		if s.Price+prem >= ceil {
			continue
		}
		free := s.Cap - s.Used - pending[s.ID] + renewable[s.ID]
		if float64(free) < float64(qty)*(1+b.Cfg.SupplierSafety) {
			continue
		}
		if best == nil || s.Price+prem < best.Price+bestPrem {
			best, bestPrem = s, prem
		}
	}
	return best, bestPrem
}

// pickSupplier (brain.go:787-801): the cheapest supplier not marked congested with free >= qty*(1+safety).
func (b *brain) pickSupplier(o *obs, qty int, pending map[int64]int, t int64) *supplierInfo {
	sups := append([]supplierInfo(nil), o.Suppliers...)
	sort.SliceStable(sups, func(i, j int) bool { return sups[i].Price < sups[j].Price })
	for i := range sups {
		s := &sups[i]
		if until, ok := b.congested[s.ID]; ok && until > t {
			continue
		}
		free := s.Cap - s.Used - pending[s.ID]
		if float64(free) >= float64(qty)*(1+b.Cfg.SupplierSafety) {
			return s
		}
	}
	return nil
}
