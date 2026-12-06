package vortex

import (
	"math"
	"sort"

	"hackitall/bot/internal/core"
)

// index is a fast per-call lookup over an observation.
type index struct {
	o        *core.Obs
	store    map[int64]*core.Store
	zone     map[int64]*core.Zone
	mine     map[int64]*core.MyStore
	avgPrice float64
	minPrice int64
	broke    map[string]bool // card #175 deadOwner cache (per Obs)
	maxPrice int64
	totalPop int
	owned    []int64
}

func newIndex(o *core.Obs) *index {
	ix := &index{
		o:     o,
		store: make(map[int64]*core.Store, len(o.Stores)),
		zone:  make(map[int64]*core.Zone, len(o.Zones)),
		mine:  make(map[int64]*core.MyStore, len(o.Mine)),
	}
	for i := range o.Stores {
		st := &o.Stores[i]
		ix.store[st.ID] = st
		if o.Me != "" && st.Owner == o.Me {
			ix.owned = append(ix.owned, st.ID)
		}
	}
	for i := range o.Zones {
		z := &o.Zones[i]
		ix.zone[z.ID] = z
		ix.totalPop += z.Population
	}
	for i := range o.Mine {
		my := &o.Mine[i]
		ix.mine[my.ID] = my
		if st, ok := ix.store[my.ID]; !ok || st.Owner != o.Me {
			ix.owned = append(ix.owned, my.ID)
		}
	}
	sort.Slice(ix.owned, func(a, b int) bool { return ix.owned[a] < ix.owned[b] })
	// dedup
	if len(ix.owned) > 1 {
		out := ix.owned[:1]
		for _, id := range ix.owned[1:] {
			if id != out[len(out)-1] {
				out = append(out, id)
			}
		}
		ix.owned = out
	}
	var sum int64
	for i, sp := range o.Suppliers {
		sum += sp.Price
		if i == 0 || sp.Price < ix.minPrice {
			ix.minPrice = sp.Price
		}
		if sp.Price > ix.maxPrice {
			ix.maxPrice = sp.Price
		}
	}
	if n := len(o.Suppliers); n > 0 {
		ix.avgPrice = float64(sum) / float64(n)
	}
	return ix
}

func (ix *index) isMine(id int64) bool {
	i := sort.Search(len(ix.owned), func(i int) bool { return ix.owned[i] >= id })
	return i < len(ix.owned) && ix.owned[i] == id
}

type zc struct {
	zone int64
	cust int
}

type sample struct{ price, perCustomer float64 }

// track holds per-store online state for pricing, learning, and cap-edge probing.
type track struct {
	havePrev   bool
	prevStock  int
	prevRating float64
	dueNext    int
	priceNext  int64
	custNext   []zc
	rivalsNext int

	avg      float64
	rivalAvg float64
	ref      float64
	refStart float64
	refTick  int64
	noComp   bool
	noSale   int
	probes   int
	starved  int

	probeTick   int64
	probePrice  int64
	starvedTick int64

	// Demand realization history
	predNext  float64
	salesHist []int
	predHist  []float64
	salesEWMA float64
	predEWMA  float64
	custLast  int

	// NoSaleDescent
	zeroTop     int64
	descentFrom int64

	// Cap-edge probing (active tracking of rising rival prices while pinned at rating 5.0)
	capTicks      int   // consecutive ticks ending at rating 5.0
	capProbeTick  int64 // tick we last launched a cap probe
	capProbePrice int64 // price chosen by cap probe for current tick
	capProbeStep  int64 // current step size (+1, +2, ...)
	capProbeFast  bool  // card #174 FastCapProbe: last probe stayed pinned at 5.0 -> probe again next tick
	shieldRun     int   // card #174 DeadlockBreak: consecutive ticks shielded with stock on shelf
	dumpTicks     int       // card #174 MaxDumpTicks: cumulative below-cost crush ticks on this store
	dumpStartRivR float64
	dumpRivHist   []float64 // card #174 DumpSlideStop: active rival rating history on dump ticks
	dumpAborted   bool
	effDrain      float64 // card #174: online-calibrated rival-drain effectiveness in [0, 1]
	effDrainInit  bool
	prevRivR      float64
	prevPredDrRiv float64
	prevUndercut  bool
	lastSellPrice int64

	// Cached Bellman value table for this store
	bellTick       int64
	bellRival      float64
	bellCost       float64
	bellRev        float64
	bellLeft       int
	bellV          []float64 // V(r) on grid [MinRating .. MaxRating]
	bellNextV      []float64 // V_{t+1}(r) used for current step evaluation
	bell2DNextV    []float64 // card #174 Bellman2D: V_{t+1}(r_us, r_riv) flat [nR * nRv]
	bell2DNR       int
	bell2DNRv      int
	bell2DStepR    float64
	bell2DStepRv   float64
	bell2DRivR     float64
	bell2DLo       int64
	bell2DEffDrain float64
}

const (
	salesHistN = 10
	salesAlpha = 0.30
	custJump   = 0.15
)

func (t *track) recordSales(sold int, pred float64, cust int) {
	if pred <= 0 {
		return
	}
	if len(t.salesHist) == 0 {
		t.salesEWMA, t.predEWMA = float64(sold), pred
	} else {
		t.salesEWMA += salesAlpha * (float64(sold) - t.salesEWMA)
		t.predEWMA += salesAlpha * (pred - t.predEWMA)
	}
	t.salesHist = append(t.salesHist, sold)
	t.predHist = append(t.predHist, pred)
	if n := len(t.salesHist); n > salesHistN {
		t.salesHist = t.salesHist[n-salesHistN:]
		t.predHist = t.predHist[n-salesHistN:]
	}
	t.custLast = cust
}

// publicTracker tracks every rival house's live revenue and store ratings to detect
// dead/shielded rivals and calibrate hidden rating scales.
type publicTracker struct {
	prevTick   int64
	prevRating map[int64]float64
	shopRating map[int64]float64 // card #174 FastCapProbe: pre-shopping ratings from the tick that just settled
	prevRev    map[string]int64

	zeroRevRun  map[string]int  // rival team -> consecutive ticks with dRev == 0
	deadByScore map[string]bool // card #174 SmartDeadRival: Score == Balance (0 stock, 0 live contracts)
	storeIdle   map[int64]int   // rival store -> consecutive ticks soldNothing from rating delta
	marketOn    bool            // card #172 FixDeadEarly: some house had revenue at the previous tick

	penSamples    []float64
	rewardSamples []float64
}

func newPublicTracker() *publicTracker {
	return &publicTracker{
		prevTick:    -1,
		prevRating:  map[int64]float64{},
		shopRating:  map[int64]float64{},
		prevRev:     map[string]int64{},
		zeroRevRun:  map[string]int{},
		deadByScore: map[string]bool{},
		storeIdle:   map[int64]int{},
	}
}

type model struct {
	p *Params

	dpc        float64
	resv       float64
	calibrated bool
	samples    []sample

	learnedMaxDur int
	tracks        map[int64]*track
	penPct        int
	ticksHinted   bool

	rewardScale float64
	penScale    float64
	pub         *publicTracker
}

func newModel(p *Params) *model {
	return &model{
		p:      p,
		dpc:    core.DefDemandPerCustomer,
		tracks: map[int64]*track{},
		penPct: p.PenaltyPrior,
		pub:    newPublicTracker(),
	}
}

func (m *model) track(id int64) *track {
	t := m.tracks[id]
	if t == nil {
		t = &track{
			priceNext:    -1,
			probeTick:    -1,
			starvedTick:  -1,
			refTick:      -1,
			capProbeTick: -100,
			bellTick:     -100,
		}
		m.tracks[id] = t
	}
	return t
}

func (m *model) fulfillReward() float64 {
	if m.rewardScale > 0 {
		return m.rewardScale
	}
	return core.DefFulfillReward
}

func (m *model) stockoutPen() float64 {
	if m.penScale > 0 {
		return m.penScale
	}
	return core.DefStockoutPenalty
}

func (m *model) ratingDeltaScale() float64 {
	return core.DefRatingDeltaScale
}

func (m *model) reservation(ix *index) float64 {
	if m.resv > 0 {
		return m.resv
	}
	return core.DefElasticityK * ix.avgPrice
}

func (m *model) maxDur(o *core.Obs) int {
	if o.Set.MaxContractDur > 0 {
		return o.Set.MaxContractDur
	}
	return m.learnedMaxDur
}

func isCapEstimate(t, d int) bool {
	f := float64(d) / core.DefMaxDurFraction
	return t == int(f) || t == int(math.Round(f))
}

// horizon returns (totalTicks, hardKnown, softEstimate).
func (m *model) horizon(o *core.Obs) (total int, known, soft bool) {
	d := m.maxDur(o)
	if o.Set.PlayingTicks > 0 && d == 0 {
		m.ticksHinted = true
	}
	switch {
	case o.Set.PlayingTicks > 0:
		total, known = o.Set.PlayingTicks, true
		soft = !m.ticksHinted && d > 0 && isCapEstimate(o.Set.PlayingTicks, d)
	case d > 0:
		total = int(math.Round(float64(d) / core.DefMaxDurFraction))
		soft = true
	default:
		total = int(math.Round(m.p.DefaultHorizon))
		if total < 50 {
			total = 50
		}
		soft = true
	}
	if soft && int(o.Tick) >= total {
		total = maxInt(total, int(o.Tick)+maxInt(2*maxInt(d, 5), int(o.Tick)/4))
	}
	return total, known, soft
}

func (m *model) totalTicks(o *core.Obs) (int, bool) {
	t, known, _ := m.horizon(o)
	return t, known
}

func (m *model) ticksLeft(o *core.Obs) int {
	t, _ := m.totalTicks(o)
	left := t - int(o.Tick)
	if left < 0 {
		left = 0
	}
	return left
}

func (m *model) lastTick(o *core.Obs) bool {
	t, _, soft := m.horizon(o)
	if soft {
		return false
	}
	return t-int(o.Tick) <= 1
}

func (m *model) planDur(o *core.Obs) int {
	d := m.maxDur(o)
	if d <= 0 {
		d = 5
	}
	if t, known, soft := m.horizon(o); known || (soft && m.p.SoftEndgameSup && int(o.Tick) < t) {
		if left := t - int(o.Tick); left > 0 && d > left {
			d = left
		}
	}
	return d
}

func cancelLastPays(d, penPct int) bool {
	return d >= 3 && 2*float64(100-penPct)*float64(d-1) > 100*float64(d)
}

func (m *model) costFactor(d int) float64 {
	switch {
	case d >= 3 && m.p.CancelLast && cancelLastPays(d, m.penPct):
		return (float64(d) - 2*(1-float64(m.penPct)/100)) / float64(d-2)
	case d >= 2:
		return float64(d) / float64(d-1)
	}
	return 2
}

func (m *model) unitCost(ix *index) float64 {
	o := ix.o
	if len(o.Suppliers) == 0 {
		return 0
	}
	best := int64(-1)
	for i := range o.Suppliers {
		sp := &o.Suppliers[i]
		if sp.Capacity-sp.Used < m.p.MinTranche {
			continue
		}
		if best < 0 || sp.Price < best {
			best = sp.Price
		}
	}
	if best < 0 {
		best = ix.minPrice
	}
	d := m.maxDur(o)
	if d <= 0 {
		d = 50
	}
	return float64(best) * m.costFactor(d)
}

func (m *model) monopolyPrice(ix *index) float64 {
	return (m.reservation(ix) + m.unitCost(ix)) / 2
}

func maxStores(o *core.Obs) int {
	if o.Set.MaxStores > 0 {
		return o.Set.MaxStores
	}
	return 2
}

func (m *model) ownProb(o *core.Obs) float64 {
	if len(o.Teams) == 0 || len(o.Stores) == 0 {
		return 1
	}
	return math.Min(1, float64(len(o.Teams)*maxStores(o))/float64(len(o.Stores)))
}

// liveOwnProb is the chance that a store still to be auctioned ends up owned by a rival, as used to value zone
// competition. Card #175: ownProb assumes every store is sold when houses x slots >= stores, but in the trial
// fields 5-10 of 40 stores go unsold (one-store bots, broke houses), and the stores that won the losses we lost
// were exactly those whose zone-mates went unsold. With LiveOwnProb > 0, during the auction the chance is
// LiveOwnProb x (free slots of the rivals that can still pay) / (stores still to come), capped at 1.
func (m *model) liveOwnProb(o *core.Obs) float64 {
	base := m.ownProb(o)
	if m.p.LiveOwnProb <= 0 || o.Phase != core.Auction || len(o.Stores) == 0 {
		return base
	}
	maxS := maxStores(o)
	anyCash := false
	for i := range o.Teams {
		if o.Teams[i].Name != o.Me && o.Teams[i].Balance > 0 {
			anyCash = true
			break
		}
	}
	minBid := o.Set.MinBid
	if minBid < 1 {
		minBid = 1
	}
	free := 0
	for i := range o.Teams {
		t := &o.Teams[i]
		if !bidder(o, t) || (anyCash && t.Balance < minBid) {
			continue
		}
		if f := maxS - t.Stores; f > 0 {
			free += f
		}
	}
	closed := make(map[int64]bool, len(o.Closed))
	for i := range o.Closed {
		closed[o.Closed[i].StoreID] = true
	}
	toCome := 0
	for i := range o.Stores {
		if o.Stores[i].Owner == "" && !closed[o.Stores[i].ID] {
			toCome++
		}
	}
	if toCome <= 0 {
		return base
	}
	return math.Max(0, math.Min(1, m.p.LiveOwnProb*float64(free)/float64(toCome)))
}

// deadOwner reports whether a rival house can never sell again (card #175, coordinator's e-pb17-p25 diagnosis): during
// the auction a house whose cash is below DeadBrokeRival x the cheapest supplier price cannot sign a contract, so
// it never has stock and its stores are not rivals. Only when balances are known (some rival has cash > 0).
func (m *model) deadOwner(ix *index, name string) bool {
	o := ix.o
	if m.p.DeadBrokeRival <= 0 || o.Phase != core.Auction || name == "" || name == o.Me || ix.minPrice <= 0 {
		return false
	}
	if ix.broke == nil {
		ix.broke = map[string]bool{}
		known := false
		for i := range o.Teams {
			if o.Teams[i].Name != o.Me && o.Teams[i].Balance > 0 {
				known = true
				break
			}
		}
		if known {
			thr := m.p.DeadBrokeRival * float64(ix.minPrice)
			for i := range o.Teams {
				t := &o.Teams[i]
				if t.Name != o.Me && float64(t.Balance) < thr {
					ix.broke[t.Name] = true
				}
			}
		}
	}
	return ix.broke[name]
}

func (m *model) neutralCustomers(ix *index) float64 {
	o := ix.o
	if len(o.Stores) == 0 {
		return 0
	}
	owned := math.Max(1, float64(len(o.Stores))*m.ownProb(o))
	return float64(ix.totalPop) / owned
}

// expectedCustomers computes baseline equal-rating expected customers for a store.
func (m *model) expectedCustomers(ix *index, st *core.Store, closed map[int64]bool) float64 {
	if st == nil || !st.ZonesKnown || len(st.Zones) == 0 {
		return m.neutralCustomers(ix)
	}
	prob := m.liveOwnProb(ix.o)
	unknown := false
	for i := range ix.o.Stores {
		if !ix.o.Stores[i].ZonesKnown {
			unknown = true
			break
		}
	}
	total := 0.0
	for _, zid := range st.Zones {
		z := ix.zone[zid]
		if z == nil {
			continue
		}
		rivals := 0.0
		for _, sid := range z.Stores {
			if sid == st.ID {
				continue
			}
			r := ix.store[sid]
			switch {
			case r == nil:
			case r.Owner != "":
				if !m.deadOwner(ix, r.Owner) {
					rivals++
				}
			case closed[sid]:
			default:
				rivals += prob
			}
		}
		if unknown {
			rivals = math.Max(rivals, 3.0*prob)
		}
		total += float64(z.Population) / (1 + rivals)
	}
	return total
}

// economicPi computes true steady-state operating profit per tick of owning the set of stores `ownedSet`
// (1 or 2+ stores), accounting for:
//   - Equilibrium rating advantage (OurRatingMult ~ 1.25x average rival in contested zones),
//   - Monopoly margin vs contested margin (0 rivals -> full monopoly p* + MonopolyBonus),
//   - Realistic shelf binding at competitive selling volume (not just monopoly volume),
//   - Exact joint-zone interaction (monopoly completion bonus & contested overlap concavity).
func (m *model) economicPi(ix *index, closed map[int64]bool, storeIDs ...int64) float64 {
	r := m.reservation(ix)
	c := m.unitCost(ix)
	if r <= 0 || r <= c {
		return 0
	}
	prob := m.liveOwnProb(ix.o)
	unknown := false
	for i := range ix.o.Stores {
		if !ix.o.Stores[i].ZonesKnown {
			unknown = true
			break
		}
	}
	// Map of stores in our candidate bundle
	inSet := make(map[int64]bool, len(storeIDs))
	oursInZone := make(map[int64]int)
	for _, sid := range storeIDs {
		if inSet[sid] {
			continue
		}
		inSet[sid] = true
		if st := ix.store[sid]; st != nil && st.ZonesKnown {
			for _, zid := range st.Zones {
				oursInZone[zid]++
			}
		}
	}

	pMono := (r + c) / 2
	qFracMono := math.Max(0, 1-pMono/r)
	marginMono := math.Max(0, pMono-c)

	// Competitive steady-state price: rivals typically sit around 0.52-0.57*R, we harvest slightly above (~1.08x)
	// while holding rating 5.0. Use CompMarginFrac to model the effective per-customer profit ratio.
	pComp := math.Max(c+1, math.Min(pMono, 0.57*r))
	qFracComp := math.Max(0.05, 1-pComp/r)
	// Effective profit per customer-tick in contested vs monopoly zones
	profCustMono := m.dpc * qFracMono * marginMono * (1 + m.p.MonopolyBonus)
	profCustComp := m.dpc * qFracMono * marginMono * m.p.CompMarginFrac

	totalPi := 0.0
	for _, sid := range storeIDs {
		st := ix.store[sid]
		if st == nil {
			continue
		}
		if !st.ZonesKnown || len(st.Zones) == 0 {
			cust := m.neutralCustomers(ix)
			pi := cust * profCustComp
			if st.Shelf > 0 {
				pool := cust * m.dpc
				if pool*qFracComp > float64(st.Shelf) {
					bind := math.Min(r, math.Max(pComp, r*(1-float64(st.Shelf)/pool)))
					pi = math.Min(pi, float64(st.Shelf)*math.Max(0, bind-c))
				}
			}
			totalPi += pi
			continue
		}

		var custMono, custComp float64
		for _, zid := range st.Zones {
			z := ix.zone[zid]
			if z == nil {
				continue
			}
			ours := float64(oursInZone[zid])
			rivals := 0.0
			for _, otherID := range z.Stores {
				if inSet[otherID] {
					continue
				}
				ost := ix.store[otherID]
				switch {
				case ost == nil:
				case ost.Owner != "":
					if !m.deadOwner(ix, ost.Owner) {
						rivals++
					}
				case closed[otherID]:
				default:
					rivals += prob
				}
			}
			if unknown {
				rivals = math.Max(rivals, 3.0*prob)
			}
			if rivals < 1e-6 && !unknown {
				// True zone monopoly! Split equally among our stores in this zone.
				custMono += float64(z.Population) / ours
			} else {
				// Contested zone: each of our stores holds ~OurRatingMult relative to each rival
				share := m.p.OurRatingMult / (ours*m.p.OurRatingMult + rivals)
				custComp += float64(z.Population) * share
			}
		}

		// Store-level profit before shelf cap
		rawPi := custMono*profCustMono + custComp*profCustComp
		if st.Shelf > 0 {
			// Check shelf saturation at realistic selling volume (higher volume at competitive prices!)
			estVol := custMono*m.dpc*qFracMono + custComp*m.dpc*qFracComp
			if estVol > float64(st.Shelf) {
				// Shelf binds: we raise price to clear exactly st.Shelf units
				totPool := (custMono + custComp) * m.dpc
				pBind := math.Min(r, math.Max(pComp, r*(1-float64(st.Shelf)/totPool)))
				boundPi := float64(st.Shelf) * math.Max(0, pBind-c)
				if boundPi < rawPi {
					rawPi = boundPi
				}
			}
		}
		totalPi += rawPi
	}
	return totalPi * m.p.ValueRealization
}

// isRivalStoreInactive reports whether a rival store is detected as dead/shielded/non-selling.
func (m *model) isRivalStoreInactive(st *core.Store) bool {
	if !m.p.DeadRivalEnabled || m.pub == nil || st == nil || st.Owner == "" {
		return false
	}
	if m.p.SmartDeadRival && m.pub.deadByScore[st.Owner] {
		return true
	}
	if m.pub.zeroRevRun[st.Owner] >= m.p.DeadRivalTicks {
		return true
	}
	if m.pub.storeIdle[st.ID] >= m.p.DeadRivalTicks {
		return true
	}
	return false
}

// observePublic digests public ratings and team revenues once per tick.
func (m *model) observePublic(ix *index) {
	ps, o := m.pub, ix.o
	if ps == nil {
		return
	}
	if o.Phase == core.Playing && ps.prevTick >= 0 && o.Tick == ps.prevTick+1 {
		// Card #172 (neon turn 9): nobody can sell before the first deliveries, so every rival's revenue is flat for the
		// first ticks and DeadRivalTicks = 2 called the whole field dead at tick 2. With FixDeadEarly, runs only count
		// once some house had revenue at the previous tick.
		counting := !m.p.FixDeadEarly || ps.marketOn
		// 1. Dead/shielded rival tracking from revenue changes
		for _, tm := range o.Teams {
			if !counting {
				break
			}
			if tm.Name == o.Me {
				continue
			}
			if prev, ok := ps.prevRev[tm.Name]; ok {
				if tm.Revenue <= prev {
					ps.zeroRevRun[tm.Name]++
				} else {
					ps.zeroRevRun[tm.Name] = 0
				}
			}
		}
		// 2. Per-store idle tracking & scale calibration
		target := core.DefFulfillmentTarget
		for i := range o.Stores {
			st := &o.Stores[i]
			prev, ok := ps.prevRating[st.ID]
			if st.Owner == "" || !ok {
				continue
			}
			dr := st.Rating - prev
			if st.Owner != o.Me && counting {
				if m.soldNothing(st, prev) {
					ps.storeIdle[st.ID]++
				} else if m.p.SmartDeadRival && prev <= core.DefMinRating+1e-6 && st.Rating <= core.DefMinRating+1e-6 && ps.storeIdle[st.ID] > 0 {
					ps.storeIdle[st.ID]++
				} else {
					ps.storeIdle[st.ID] = 0
				}
			}
			if m.p.ScaleCalibrate {
				switch {
				case o.Tick == 1 && dr < -1e-4 && st.Rating > core.DefMinRating+1e-9:
					ps.penSamples = appendCap(ps.penSamples, -dr/target, 64)
				case o.Tick >= 2 && dr > 1e-4 && st.Rating < core.DefMaxRating-1e-9 && prev > core.DefMinRating+1e-9 &&
					soleSeller(ix, st):
					ps.rewardSamples = appendCap(ps.rewardSamples, dr/(1-target), 64)
				}
			}
		}
		if m.p.ScaleCalibrate {
			if v, n := modeOf(ps.penSamples); n >= 1 && v > 0 && v <= 1 && (n >= 2 || len(ps.penSamples) == 1) {
				m.penScale = v
			}
			if o.Tick >= 2 {
				m.rewardFromLoneSellers(ix)
			}
			if v, n := modeOf(ps.rewardSamples); n >= 3 && v > 0 && v <= 1 {
				m.rewardScale = v
			}
		}
	}
	ps.prevTick = o.Tick
	if m.p.FastCapProbe || (m.p.Bellman2D && m.p.MaxDumpTicks > 0) {
		for k := range ps.shopRating {
			delete(ps.shopRating, k)
		}
		for k, v := range ps.prevRating {
			ps.shopRating[k] = v
		}
	}
	for k := range ps.prevRating {
		delete(ps.prevRating, k)
	}
	for i := range o.Stores {
		if st := &o.Stores[i]; st.Owner != "" {
			ps.prevRating[st.ID] = st.Rating
		}
	}
	for k := range ps.prevRev {
		delete(ps.prevRev, k)
	}
	if m.p.SmartDeadRival {
		for k := range ps.deadByScore {
			delete(ps.deadByScore, k)
		}
	}
	for _, tm := range o.Teams {
		ps.prevRev[tm.Name] = tm.Revenue
		if tm.Revenue > 0 && o.Phase == core.Playing {
			ps.marketOn = true
		}
	}
	if m.p.SmartDeadRival && o.Phase == core.Playing && ps.marketOn {
		for _, tm := range o.Teams {
			if tm.Name != o.Me && tm.Score <= tm.Balance {
				ps.deadByScore[tm.Name] = true
			}
		}
	}
}

func (m *model) soldNothing(st *core.Store, prev float64) bool {
	dr := st.Rating - prev
	if prev <= core.DefMinRating+1e-6 || prev >= core.DefMaxRating-1e-6 {
		return false
	}
	if math.Abs(dr) < 1e-7 {
		return true
	}
	drop := core.DefFulfillmentTarget * m.stockoutPen()
	return math.Abs(dr+drop) < 1e-7 && prev-drop > core.DefMinRating+1e-6
}

func soleSeller(ix *index, st *core.Store) bool {
	if !st.ZonesKnown || len(st.Zones) == 0 {
		return false
	}
	for _, zid := range st.Zones {
		z := ix.zone[zid]
		if z == nil {
			return false
		}
		for _, sid := range z.Stores {
			if r := ix.store[sid]; sid != st.ID && r != nil && r.Owner != "" {
				return false
			}
		}
	}
	return true
}

func (m *model) rewardFromLoneSellers(ix *index) {
	ps, o := m.pub, ix.o
	target := core.DefFulfillmentTarget
	for i := range o.Stores {
		st := &o.Stores[i]
		prev, ok := ps.prevRating[st.ID]
		if st.Owner == "" || !ok || !st.ZonesKnown || len(st.Zones) == 0 {
			continue
		}
		dr := st.Rating - prev
		if dr <= 1e-4 || st.Rating >= core.DefMaxRating-1e-9 || prev <= core.DefMinRating+1e-9 {
			continue
		}
		lone := true
		for _, zid := range st.Zones {
			z := ix.zone[zid]
			if z == nil {
				lone = false
				break
			}
			for _, sid := range z.Stores {
				r := ix.store[sid]
				if sid == st.ID || r == nil || r.Owner == "" {
					continue
				}
				p2, ok2 := ps.prevRating[sid]
				if !ok2 || !m.soldNothing(r, p2) {
					lone = false
					break
				}
			}
			if !lone {
				break
			}
		}
		if lone {
			ps.rewardSamples = appendCap(ps.rewardSamples, dr/(1-target), 64)
		}
	}
}

func appendCap(a []float64, v float64, n int) []float64 {
	a = append(a, v)
	if len(a) > n {
		a = a[len(a)-n:]
	}
	return a
}

func modeOf(a []float64) (float64, int) {
	if len(a) == 0 {
		return 0, 0
	}
	keys := make([]int64, len(a))
	for i, v := range a {
		keys[i] = int64(math.Round(v * 1e6))
	}
	sort.Slice(keys, func(i, j int) bool { return keys[i] < keys[j] })
	best, bestN := keys[0], 0
	for i := 0; i < len(keys); {
		j := i
		for j < len(keys) && keys[j] == keys[i] {
			j++
		}
		if j-i >= bestN {
			best, bestN = keys[i], j-i
		}
		i = j
	}
	return float64(best) / 1e6, bestN
}

// customers returns per-zone customer counts, total, dC/dr (from rivals only), and active rival count.
func (m *model) customers(ix *index, st *core.Store, rating float64) (per []zc, total int, dCdr float64, rivals int) {
	seen := map[int64]bool{}
	for _, zid := range st.Zones {
		z := ix.zone[zid]
		if z == nil {
			continue
		}
		others, rivalRating := 0.0, 0.0
		for _, sid := range z.Stores {
			if sid == st.ID {
				continue
			}
			if r := ix.store[sid]; r != nil && r.Owner != "" {
				others += r.Rating
				if r.Owner == ix.o.Me || ix.isMine(sid) {
					continue
				}
				rivalRating += r.Rating
				if !seen[sid] {
					seen[sid] = true
					rivals++
				}
			}
		}
		c := core.Customers(z.Population, rating, rating+others)
		per = append(per, zc{zid, c})
		total += c
		if sum := rating + others; sum > 0 {
			dCdr += float64(z.Population) * rivalRating / (sum * sum)
		}
	}
	return
}

func (m *model) pool(per []zc) int {
	n := 0
	for _, c := range per {
		n += core.JavaRound(float64(c.cust) * m.dpc)
	}
	return n
}

func (m *model) willing(ix *index, per []zc, price int64) int {
	r := m.reservation(ix)
	n := 0
	for _, c := range per {
		n += core.WillingDemand(c.cust, m.dpc, price, r)
	}
	return n
}

func (m *model) demandEst(t *track, pl *plan) (qHat, qLo, qHi float64) {
	qPlan := float64(pl.sales)
	if qPlan <= 0 {
		return 0, 0, 0
	}
	n := len(t.salesHist)
	cust := 0
	for _, c := range pl.per {
		cust += c.cust
	}
	jump := t.custLast > 0 && math.Abs(float64(cust-t.custLast)) > custJump*float64(t.custLast)
	climbing := pl.rating < core.DefMaxRating-0.1 && n < 3
	if n == 0 || climbing || jump || t.predEWMA <= 0 {
		return qPlan, qPlan, qPlan
	}
	ratio := t.salesEWMA / t.predEWMA
	qHat = qPlan
	if ratio < 1 && pl.shelf > 0 && float64(pl.stock) >= 0.60*float64(pl.shelf) {
		qHat = qPlan * math.Max(ratio, 0.75)
	}
	if n < 3 {
		return qHat, qHat * 0.96, math.Max(qHat, qPlan)
	}
	rs := make([]float64, 0, n)
	for i := range t.salesHist {
		rs = append(rs, float64(t.salesHist[i])/t.predHist[i])
	}
	sort.Float64s(rs)
	p20 := rs[int(math.Floor(0.2*float64(n-1)))]
	p80 := rs[int(math.Ceil(0.8*float64(n-1)))]
	return qHat, math.Min(qHat, qPlan*p20), math.Max(qHat, qPlan*p80)
}

func (m *model) addSample(ix *index, price, perCustomer float64) {
	m.samples = append(m.samples, sample{price, perCustomer})
	if len(m.samples) > 24 {
		m.samples = m.samples[len(m.samples)-24:]
	}
	var n, sx, sy, sxx, sxy float64
	lo, hi := math.Inf(1), math.Inf(-1)
	for _, s := range m.samples {
		n++
		sx += s.price
		sy += s.perCustomer
		sxx += s.price * s.price
		sxy += s.price * s.perCustomer
		lo, hi = math.Min(lo, s.price), math.Max(hi, s.price)
	}
	den := n*sxx - sx*sx
	if n < 2 || hi-lo < 2 || den <= 0 {
		return
	}
	b := (n*sxy - sx*sy) / den
	a := (sy - b*sx) / n
	if b >= 0 || a <= 0.05 || a > 50 {
		return
	}
	r := -a / b
	if r <= float64(ix.maxPrice) || r > 50*math.Max(1, ix.avgPrice) {
		return
	}
	m.dpc, m.resv, m.calibrated = a, r, true
}

func (m *model) observe(ix *index, id int64, stock, shelf int, rating float64, shieldFrom int64) (sold, destroyed int, stockedOut bool) {
	t := m.track(id)
	if !t.havePrev {
		return 0, 0, false
	}
	avail := t.prevStock + t.dueNext
	if shelf > 0 && avail > shelf {
		destroyed = avail - shelf
		avail = shelf
	}
	sold = avail - stock
	if sold < 0 {
		sold = 0
	}
	price := t.priceNext
	custTotal := 0
	for _, c := range t.custNext {
		custTotal += c.cust
	}
	if price >= shieldFrom && price < maxLegalPrice && sold == 0 && avail > 0 && stock == avail && custTotal > 0 {
		if avail >= m.defaultWilling(ix, t.custNext) {
			m.noSaleTick(t)
		}
	}
	if price < 0 || price >= shieldFrom {
		t.capTicks = 0
		if avail > 0 && price >= shieldFrom {
			t.shieldRun++
		} else {
			t.shieldRun = 0
		}
		return sold, destroyed, false
	}
	t.shieldRun = 0
	t.lastSellPrice = price
	if m.p.MaxDumpTicks > 0 && float64(price) < m.unitCost(ix) {
		t.dumpTicks++
		if m.p.DumpSlideStop {
			if curR := m.storeCrushableRivR(ix, id); curR > 0 {
				t.dumpRivHist = append(t.dumpRivHist, curR)
			} else {
				t.dumpRivHist = append(t.dumpRivHist, core.DefMinRating)
			}
		}
	}
	// Online rival-drain calibration: compare observed rating change of CRUSHABLE rivals (>0.65) against predicted drRiv
	// (Never count rivals already pinned at the 0.50 floor as "failed drain"!)
	if m.p.Bellman2D && m.p.MaxDumpTicks > 0 {
		if !t.effDrainInit {
			t.effDrain = 1.0
			t.effDrainInit = true
		}
		if t.prevUndercut && t.prevRivR > core.DefMinRating+0.20 && t.prevPredDrRiv < -0.004 {
			curR := m.storeCrushableRivR(ix, id)
			if curR > 0 {
				actualDrop := t.prevRivR - curR
				predDrop := -t.prevPredDrRiv
				obsRatio := 0.0
				if actualDrop > 0 && predDrop > 1e-6 {
					obsRatio = math.Min(1.0, actualDrop/predDrop)
				}
				t.effDrain = 0.85*t.effDrain + 0.15*obsRatio
				if t.effDrain < 0.25 {
					t.dumpAborted = true
				}
			}
		}
		t.prevUndercut = false
	}
	limited := stock == 0
	willingEst := m.willing(ix, t.custNext, price)
	stockedOut = limited && willingEst > sold

	zeroCensored := false
	if !limited && sold == 0 && stock == avail && custTotal > 0 {
		m.noSaleTick(t)
		if my := ix.mine[id]; my != nil && my.Price == price && price > 0 {
			if t.zeroTop <= 0 || price < t.zeroTop {
				t.zeroTop = price
			}
			t.descentFrom = price
			zeroCensored = true
		}
	} else if sold > 0 {
		t.noSale = 0
		t.descentFrom = 0
		if t.zeroTop > 0 && price >= t.zeroTop {
			t.zeroTop = 0
		}
	}

	if !limited && custTotal > 0 && !zeroCensored {
		m.addSample(ix, float64(price), float64(sold)/float64(custTotal))
	}
	if r := m.reservation(ix); limited && custTotal > 0 && float64(price) < r {
		if floor := float64(sold) / float64(custTotal) / (1 - float64(price)/r); floor > m.dpc {
			m.dpc = math.Min(floor*1.04, 50)
		}
	}

	ful := (1 - core.DefFulfillmentTarget) * m.fulfillReward()
	if limited {
		ful = core.FulfillmentDelta(willingEst, sold, core.DefFulfillmentTarget, m.fulfillReward(), m.stockoutPen())
	}
	scale := m.ratingDeltaScale()

	wasCapProbe := t.capProbeTick == ix.o.Tick-1 && t.capProbePrice == price
	if rating >= core.DefMaxRating-1e-9 {
		t.capTicks++
		if wasCapProbe {
			// Probe stayed pinned at 5.0! Rival avg is even higher than we thought: nudge upward aggressively!
			if m.p.FastCapProbe {
				t.capProbeFast = true
				if t.capProbeStep < 1 {
					t.capProbeStep = 2
				} else if t.capProbeStep < 6 {
					t.capProbeStep *= 2
					if t.capProbeStep > 6 {
						t.capProbeStep = 6
					}
				}
			} else if t.capProbeStep < 3 {
				t.capProbeStep++
			}
		}
	} else {
		t.capTicks = 0
		t.capProbeFast = false
		if wasCapProbe {
			t.capProbeStep = 1
		}
	}

	if sold > 0 && rating > core.DefMinRating+1e-9 && rating < core.DefMaxRating-1e-9 {
		x := (rating - t.prevRating - ful) / scale
		switch {
		case math.Abs(x) < 1e-6 && t.avg > 0 && math.Abs(float64(price)-t.avg) <= math.Max(1, 0.02*t.avg) && t.rivalsNext > 0:
		case math.Abs(x) < 1e-6:
			t.noComp = t.rivalsNext == 0 || !limited
		case x < 0.9 && x > -1000 && !limited:
			t.noComp = false
			est := float64(price) / (1 - x)
			ra := m.rivalAverage(ix, id, t, price, sold, x)
			if wasCapProbe && ra > 0 {
				// Exact uncensored reading right off the cap edge: snap immediately!
				t.avg = est
				t.rivalAvg = ra
			} else {
				if t.avg <= 0 {
					t.avg = est
				} else {
					t.avg += m.p.AvgSmooth * (est - t.avg)
				}
				if ra > 0 {
					if t.rivalAvg <= 0 {
						t.rivalAvg = ra
					} else {
						t.rivalAvg += m.p.AvgSmooth * (ra - t.rivalAvg)
					}
				}
			}
		}
	} else if sold > 0 && !limited && t.rivalsNext > 0 {
		m.censoredRating(ix, id, t, price, sold, rating, ful, scale, wasCapProbe)
	}
	return sold, destroyed, stockedOut
}

func (m *model) censoredRating(ix *index, id int64, t *track, price int64, sold int, rating, ful, scale float64, wasCapProbe bool) {
	x0 := (rating - t.prevRating - ful) / scale
	w := m.contestedShare(ix, id, t, price)
	if w <= 0 {
		return
	}
	cur := t.rivalAvg
	if cur <= 0 {
		cur = m.p.PriorAvgFrac * m.reservation(ix)
	}
	ra := m.rivalAverage(ix, id, t, price, sold, x0)
	if rating >= core.DefMaxRating-1e-9 {
		if x0/w < 1 {
			if lb := float64(price) / (1 - x0/w); t.avg > 0 && t.avg < lb {
				t.avg = lb
			}
		}
		if ra > 0 && cur < ra {
			nudge := 0.40
			if wasCapProbe {
				nudge = 0.85
			}
			t.rivalAvg = cur + nudge*(ra-cur)
		}
		return
	}
	floor := 0.5 * m.unitCost(ix)
	nw := 0.95 * cur
	if ra > 0 && cur > ra {
		nw = math.Min(nw, cur+0.35*(ra-cur))
	}
	t.rivalAvg = math.Max(floor, nw)
	if t.avg > 0 {
		t.avg = math.Max(floor, 0.95*t.avg)
	}
}

func (m *model) contestedShare(ix *index, id int64, t *track, price int64) float64 {
	r := m.reservation(ix)
	total, contested := 0.0, 0.0
	for _, c := range t.custNext {
		q := float64(core.WillingDemand(c.cust, m.dpc, price, r))
		total += q
		if z := ix.zone[c.zone]; z != nil && m.zoneHasActiveRival(ix, z, id) {
			contested += q
		}
	}
	if total <= 0 {
		return 0
	}
	return contested / total
}

func (m *model) zoneHasActiveRival(ix *index, z *core.Zone, id int64) bool {
	for _, sid := range z.Stores {
		st := ix.store[sid]
		if sid == id || st == nil || st.Owner == "" || st.Owner == ix.o.Me || ix.isMine(sid) {
			continue
		}
		if m.isRivalStoreInactive(st) {
			continue
		}
		return true
	}
	return false
}

func (m *model) storeCrushableRivR(ix *index, id int64) float64 {
	st := ix.store[id]
	if st == nil || len(st.Zones) == 0 {
		return 0
	}
	num, den := 0.0, 0.0
	for _, zid := range st.Zones {
		zn := ix.zone[zid]
		if zn == nil {
			continue
		}
		sumR, cnt := 0.0, 0.0
		for _, sid := range zn.Stores {
			x := ix.store[sid]
			if sid == id || x == nil || x.Owner == "" || x.Owner == ix.o.Me || ix.isMine(sid) || m.isRivalStoreInactive(x) {
				continue
			}
			// Check pre-shopping rating if available; skip rivals already floored at 0.50!
			prevR := x.Rating
			if m.pub != nil {
				if pr, ok := m.pub.shopRating[sid]; ok && pr > 0 {
					prevR = pr
				}
			}
			if prevR <= core.DefMinRating+0.15 {
				continue
			}
			sumR += x.Rating
			cnt++
		}
		if cnt > 0 {
			num += float64(zn.Population) * (sumR / cnt)
			den += float64(zn.Population)
		}
	}
	if den <= 0 {
		return 0
	}
	return num / den
}

func (m *model) noSaleTick(t *track) {
	t.noSale++
	if n := m.p.NoSaleRescue; n > 0 && t.noSale%n == 0 {
		m.resv, m.samples = 0, nil
		t.rivalAvg, t.avg = 0, 0
	}
}

func (m *model) defaultWilling(ix *index, per []zc) int {
	r := core.DefElasticityK * ix.avgPrice
	if r <= 0 {
		return 0
	}
	p := int64(math.Round((r + m.unitCost(ix)) / 2))
	n := 0
	for _, c := range per {
		n += core.WillingDemand(c.cust, core.DefDemandPerCustomer, p, r)
	}
	return n
}

func (m *model) rivalAverage(ix *index, id int64, t *track, price int64, sold int, x float64) float64 {
	r := m.reservation(ix)
	if sold <= 0 || r <= 0 || price <= 0 {
		return 0
	}
	type zq struct{ q, nr, ownQ, ownV float64 }
	var zs []zq
	total := 0.0
	for _, c := range t.custNext {
		q := float64(core.WillingDemand(c.cust, m.dpc, price, r))
		z := zq{q: q}
		if zn := ix.zone[c.zone]; zn != nil {
			// Compute active rivals' customer share explicitly
			sumR := 0.0
			activeRivR := 0.0
			for _, sid := range zn.Stores {
				st := ix.store[sid]
				if st == nil || st.Owner == "" {
					continue
				}
				rr := st.Rating
				if m.p.FastCapProbe && m.pub != nil {
					if pr, ok := m.pub.shopRating[sid]; ok && pr > 0 {
						rr = pr
					}
				}
				sumR += rr
				if sid != id && st.Owner != ix.o.Me && !ix.isMine(sid) && !m.isRivalStoreInactive(st) {
					activeRivR += rr
				}
			}
			for _, o2 := range ix.owned {
				t2 := m.tracks[o2]
				if o2 == id || t2 == nil || !zoneHas(zn, o2) {
					continue
				}
				for _, c2 := range t2.custNext {
					if c2.zone != c.zone {
						continue
					}
					if p2 := t2.priceNext; p2 > 0 && float64(p2) < r {
						u := float64(core.WillingDemand(c2.cust, m.dpc, p2, r))
						z.ownQ += u
						z.ownV += u * float64(p2)
					}
				}
			}
			if sumR > 0 && activeRivR > 0 {
				z.nr = float64(zn.Population) * activeRivR / sumR
			}
		}
		zs = append(zs, z)
		total += q
	}
	if total <= 0 {
		return 0
	}
	p := float64(price)
	a := t.rivalAvg
	if a <= 0 {
		a = p / math.Max(0.1, 1-x)
	}
	vol := make([]float64, len(zs))
	for iter := 0; iter < 3; iter++ {
		reach, own := 0.0, 0.0
		for i, z := range zs {
			vol[i] = z.nr * m.dpc * math.Max(0.02, 1-a/r)
			if z.q <= 0 {
				continue
			}
			switch {
			case vol[i] > 0:
				reach += z.q / total
			case z.ownQ > 0:
				avg := (z.ownV + z.q*p) / (z.ownQ + z.q)
				own += z.q / total * (1 - p/avg)
			}
		}
		if reach == 0 || x >= reach+own-1e-9 {
			return 0
		}
		f := func(a float64) float64 {
			sum := 0.0
			for i, z := range zs {
				if z.q <= 0 || (vol[i] <= 0 && z.ownQ <= 0) {
					continue
				}
				avg := (vol[i]*a + z.ownV + z.q*p) / (vol[i] + z.ownQ + z.q)
				sum += z.q / total * (1 - p/avg)
			}
			return sum
		}
		lo, hi := 0.01, 50*r
		if f(lo) > x {
			a = lo
			continue
		}
		for k := 0; k < 45; k++ {
			mid := (lo + hi) / 2
			if f(mid) < x {
				lo = mid
			} else {
				hi = mid
			}
		}
		a = (lo + hi) / 2
	}
	return a
}

func (m *model) zonePublicRivalPrice(ix *index, z *core.Zone, rating func(int64) float64, exclude int64) (avg, units float64, ok bool) {
	r := m.reservation(ix)
	if r <= 0 {
		return 0, 0, false
	}
	sum := 0.0
	for _, sid := range z.Stores {
		if st := ix.store[sid]; st != nil && st.Owner != "" {
			sum += rating(sid)
		}
	}
	var num float64
	n := 0
	for _, sid := range z.Stores {
		st := ix.store[sid]
		if sid == exclude || st == nil || st.Owner == "" || st.Owner == ix.o.Me || ix.isMine(sid) {
			continue
		}
		if m.isRivalStoreInactive(st) {
			continue
		}
		if st.PublicPrice <= 0 {
			return 0, 0, false
		}
		n++
		q := float64(core.WillingDemand(core.Customers(z.Population, rating(sid), sum), m.dpc, st.PublicPrice, r))
		num += q * float64(st.PublicPrice)
		units += q
	}
	if n == 0 {
		return 0, 0, false
	}
	if units <= 0 {
		return 0, 0, true
	}
	return num / units, units, true
}

func zoneHas(z *core.Zone, id int64) bool {
	for _, sid := range z.Stores {
		if sid == id {
			return true
		}
	}
	return false
}
