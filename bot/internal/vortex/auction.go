package vortex

import (
	"encoding/binary"
	"hash/fnv"
	"math"
	"math/rand"
	"sort"
	"time"

	"hackitall/bot/internal/core"
)

type bidState struct {
	amount   int64
	highAt   int64
	floor    int64
	sentAtMs int64
	endsAtMs int64
	lowHits  int
	pending  bool
	ok       bool
	dead     bool
	snipe    bool
	retries  int
}

const (
	defaultPollMs = 250.0
	netRTTSamples = 8
	jitterCapMs   = 400.0
	minPhasePairs = 56
)

type netStats struct {
	rtt      []float64
	period   float64
	round    int64
	sc, ss   float64
	n        int
	num, den float64
}

func (n *netStats) addRTT(rtt float64) {
	n.rtt = append(n.rtt, rtt)
	if len(n.rtt) > netRTTSamples {
		n.rtt = n.rtt[len(n.rtt)-netRTTSamples:]
	}
}

func (n *netStats) rttQuantile(q float64) float64 {
	if len(n.rtt) == 0 {
		return 0
	}
	x := append([]float64(nil), n.rtt...)
	sort.Float64s(x)
	k := int(math.Ceil(q*float64(len(x)))) - 1
	return x[maxInt(0, minInt(k, len(x)-1))]
}

func (n *netStats) jitter(period float64) (float64, bool) {
	if period != n.period {
		return 0, false
	}
	num, den := n.num, n.den
	if n.n > 1 {
		num += n.sc*n.sc + n.ss*n.ss - float64(n.n)
		den += float64(n.n * (n.n - 1))
	}
	if den < minPhasePairs {
		return 0, false
	}
	rho2 := num / den
	if rho2 <= 0.25*0.25 {
		return jitterCapMs, true
	}
	rho := math.Sqrt(math.Min(rho2, 1))
	lo, hi := 0.0, 0.8*period
	for i := 0; i < 40; i++ {
		mid := (lo + hi) / 2
		x := math.Pi * mid / period
		if math.Sin(x)/x > rho {
			lo = mid
		} else {
			hi = mid
		}
	}
	return (lo + hi) / 2, true
}

func pollPeriod(o *core.Obs) float64 {
	if o.Set.PollIntervalMs > 0 {
		return float64(o.Set.PollIntervalMs)
	}
	return defaultPollMs
}

func (v *Vortex) observeBroadcast(o *core.Obs) {
	if o.Why != core.WhyAuction || o.Set.RoundSeconds <= 0 || len(o.Open) == 0 {
		return
	}
	r := &o.Open[0]
	for i := range o.Open {
		if o.Open[i].ID < r.ID {
			r = &o.Open[i]
		}
	}
	if r.EndsAtMs <= 0 || o.NowMs <= 0 || o.NowMs > r.EndsAtMs+2000 {
		return
	}
	n := &v.net
	p := pollPeriod(o)
	if p != n.period {
		n.period, n.round, n.sc, n.ss, n.n, n.num, n.den = p, 0, 0, 0, 0, 0, 0
	}
	if r.ID != n.round {
		if n.n > 1 {
			n.num += n.sc*n.sc + n.ss*n.ss - float64(n.n)
			n.den += float64(n.n * (n.n - 1))
		}
		n.round, n.sc, n.ss, n.n = r.ID, 0, 0, 0
	}
	start := r.EndsAtMs - int64(o.Set.RoundSeconds)*1000
	ph := math.Mod(float64(o.NowMs-start), p)
	a := 2 * math.Pi * ph / p
	n.sc += math.Cos(a)
	n.ss += math.Sin(a)
	n.n++
}

func (v *Vortex) hiddenSnipeLead(o *core.Obs) int64 {
	oneWay := 60.0
	if o.Set.RoundSeconds > 0 && o.Set.RoundSeconds <= 3 {
		oneWay = 25
	}
	if v.rttMs > 0 {
		oneWay = 0.5 * v.rttMs
	}
	hidden := int64(math.Round(oneWay*v.p.SnipeRTTMult)) + v.p.HiddenTargetMs
	period := pollPeriod(o)
	jit, haveJit := v.net.jitter(period)
	var high float64
	if v.rttMs > 0 {
		capped := int64(math.Round(oneWay + math.Max(period, defaultPollMs) - 20))
		if capped < hidden {
			hidden = maxInt64(capped, v.p.HiddenTargetMs)
		}
		high = 0.5 * v.net.rttQuantile(0.9)
		if haveJit {
			high = math.Max(high, math.Max(oneWay+0.4*jit, 0.5*v.net.rttQuantile(0)+0.9*jit))
		}
	} else {
		high = oneWay
		if haveJit {
			high += 0.9 * jit
		}
	}
	lead := maxInt64(hidden, int64(math.Round(high))+v.p.SnipeTailMarginMs)
	if v.p.SnipeFailsafeN > 0 && v.snipeMisses >= v.p.SnipeFailsafeN {
		lead += int64(v.snipeMisses-v.p.SnipeFailsafeN+1) * 150
	}
	maxLead := int64(2500)
	if o.Set.RoundSeconds > 0 {
		if half := int64(o.Set.RoundSeconds) * 500; half < maxLead {
			maxLead = half
		}
	}
	if lead > maxLead {
		lead = maxLead
	}
	if lead < 120 {
		lead = 120
	}
	// Card #172: no bid round trip measured yet -> the 60 ms one-way prior may be far too short on a slow link
	// (neon: 150-300 ms). Fire the first snipes at least FirstLeadMs early, as spice's DomFirstLeadMs does.
	if v.rttMs <= 0 && v.p.FirstLeadMs > lead {
		lead = minInt64(v.p.FirstLeadMs, maxLead)
	}
	return lead
}

// ---- Auction memory: tiered room & per-rival statistics ----

type teamSnap struct {
	stores int
	cash   int64
}

type tierObs struct {
	winner  string
	stores  int
	cash    float64
	price   float64
	pi      float64
	premium bool
}

type auctionMem struct {
	done       map[int64]bool
	teamAt     map[int64]map[string]teamSnap
	storePiAt  map[int64]float64
	storePrem  map[int64]bool
	obs        []tierObs
	ownPremSh  map[string][]float64 // rival -> bid/cashBefore on Premium stores
	ownStdSh   map[string][]float64 // rival -> bid/cashBefore on Standard stores
	everBid    map[string]bool
	livePremHi []float64 // live standing high bids on Premium rounds (even before round 1 closes)
	liveStdHi  []float64
	liveSeen   map[int64]int64 // round -> highest recorded live bid
	medPi      float64         // map median store standalone pi
	hasMultiZ  bool            // map has both 1-zone and >=2-zone stores
	initDone   bool
}

func (v *Vortex) mem() *auctionMem {
	if v.am == nil {
		v.am = &auctionMem{
			done:      map[int64]bool{},
			teamAt:    map[int64]map[string]teamSnap{},
			storePiAt: map[int64]float64{},
			storePrem: map[int64]bool{},
			ownPremSh: map[string][]float64{},
			ownStdSh:  map[string][]float64{},
			everBid:   map[string]bool{},
			liveSeen:  map[int64]int64{},
		}
	}
	return v.am
}

func (v *Vortex) initMapTiers(o *core.Obs, ix *index, closed map[int64]bool) {
	am := v.mem()
	has1, has2 := false, false
	pis := make([]float64, 0, len(o.Stores))
	for i := range o.Stores {
		st := &o.Stores[i]
		if st.ZonesKnown {
			if len(st.Zones) == 1 {
				has1 = true
			} else if len(st.Zones) >= 2 {
				has2 = true
			}
		}
		pis = append(pis, v.m.economicPi(ix, closed, st.ID))
	}
	am.hasMultiZ = has1 && has2
	am.medPi = medianFloat(pis)
	// Card #172 FixInitLatch (neon): without suppliers economicPi is 0 for every store, so medPi = 0 would stay
	// latched for the whole auction; compute the tiers again on the next call instead.
	am.initDone = !v.p.FixInitLatch || (len(o.Suppliers) > 0 && am.medPi > 0)
}

func (v *Vortex) isPremium(st *core.Store, pi float64) bool {
	am := v.mem()
	if st == nil {
		return false
	}
	if am.hasMultiZ && st.ZonesKnown && len(st.Zones) >= 2 && (am.medPi <= 0 || pi >= 1.15*am.medPi) {
		return true
	}
	if am.medPi > 0 && pi >= v.p.PremiumPiRatio*am.medPi {
		return true
	}
	return false
}

func (v *Vortex) observeAuction(o *core.Obs, ix *index, closed map[int64]bool) {
	am := v.mem()
	if !am.initDone && len(o.Stores) > 0 {
		v.initMapTiers(o, ix, closed)
	}
	for i := range o.Open {
		r := &o.Open[i]
		if _, ok := am.teamAt[r.ID]; !ok {
			m := make(map[string]teamSnap, len(o.Teams))
			for j := range o.Teams {
				t := &o.Teams[j]
				if t.Name != o.Me {
					m[t.Name] = teamSnap{t.Stores, t.Balance}
				}
			}
			am.teamAt[r.ID] = m
		}
		if st := ix.store[r.StoreID]; st != nil {
			pi := v.m.economicPi(ix, closed, st.ID)
			am.storePiAt[r.StoreID] = pi
			am.storePrem[r.StoreID] = v.isPremium(st, pi)
		}
		if r.Leader != "" && r.Leader != o.Me && r.HighBid > 0 {
			am.everBid[r.Leader] = true
			if r.HighBid > am.liveSeen[r.ID] {
				am.liveSeen[r.ID] = r.HighBid
				if am.storePrem[r.StoreID] {
					am.livePremHi = append(am.livePremHi, float64(r.HighBid))
				} else {
					am.liveStdHi = append(am.liveStdHi, float64(r.HighBid))
				}
			}
		}
	}
	for i := range o.Closed {
		r := &o.Closed[i]
		if am.done[r.ID] {
			continue
		}
		am.done[r.ID] = true
		if r.Leader != "" && r.Leader != o.Me {
			am.everBid[r.Leader] = true
		}
		if r.Winner != "" && r.Winner != o.Me {
			am.everBid[r.Winner] = true
		}
		name, bid := r.Winner, r.PricePaid
		if bid <= 0 && r.Winner != "" && r.Winner == r.Leader {
			bid = r.HighBid
		}
		if name == "" || name == o.Me || bid <= 0 {
			continue
		}
		pi := am.storePiAt[r.StoreID]
		prem := am.storePrem[r.StoreID]
		if pi <= 0 {
			if st := ix.store[r.StoreID]; st != nil {
				pi = v.m.economicPi(ix, closed, st.ID)
				prem = v.isPremium(st, pi)
			}
		}
		snap, ok := am.teamAt[r.ID][name]
		if !ok {
			// Fallback if we joined mid-round
			snap = teamSnap{stores: 0, cash: o.Set.StartingBalance}
		}
		if snap.cash <= 0 {
			snap.cash = maxInt64(bid, o.Set.StartingBalance)
		}
		sh := float64(bid) / float64(snap.cash)
		if sh > 1 {
			sh = 1
		}
		am.obs = append(am.obs, tierObs{
			winner:  name,
			stores:  snap.stores,
			cash:    float64(snap.cash),
			price:   float64(bid),
			pi:      pi,
			premium: prem,
		})
		if prem {
			am.ownPremSh[name] = append(am.ownPremSh[name], sh)
		} else {
			am.ownStdSh[name] = append(am.ownStdSh[name], sh)
		}
	}
}

// tierStats summarizes observed clearing prices separately for Premium and Standard tiers.
type tierStats struct {
	premTopPrice float64 // representative top clearing price on Premium stores
	premTopShare float64 // representative price / cashBefore on Premium stores
	premSigma    float64 // empirical log-std of Premium clearing prices (clamped)
	premRefPi    float64
	premN        int

	stdTopPrice0 float64 // Standard clearing price (winner had 0 stores)
	stdTopPrice1 float64 // Standard clearing price (winner had >=1 store)
	stdTopShare  float64
	stdSigma     float64 // empirical log-std of Standard clearing prices (clamped)
	stdRefPi     float64
	stdN         int
}

func (v *Vortex) computeTierStats(o *core.Obs, premLeft, richRivals int) tierStats {
	am := v.mem()
	sb := float64(o.Set.StartingBalance)
	if sb <= 0 {
		sb = 100000
	}
	var premP, premSh, premPi []float64
	var stdP0, stdP1, stdSh, stdPi []float64
	for _, ob := range am.obs {
		if ob.premium {
			premP = append(premP, ob.price)
			premSh = append(premSh, ob.price/math.Max(1, ob.cash))
			if ob.pi > 0 {
				premPi = append(premPi, ob.pi)
			}
		} else {
			if ob.stores == 0 {
				stdP0 = append(stdP0, ob.price)
			} else {
				stdP1 = append(stdP1, ob.price)
			}
			stdSh = append(stdSh, ob.price/math.Max(1, ob.cash))
			if ob.pi > 0 {
				stdPi = append(stdPi, ob.pi)
			}
		}
	}

	ts := tierStats{
		premN: len(premP),
		stdN:  len(stdSh),
	}

	// Prior for Premium tier: scarce premium stores (more rich rivals than premium stores) command higher bids
	priorPrem := v.p.PriorPremShare * sb
	if premLeft > 0 && richRivals <= premLeft {
		priorPrem *= 0.65 // abundant premium stores: softer prior
	}
	// If we saw a live standing high bid on a Premium round before any closed, respect it!
	if len(am.livePremHi) > 0 {
		maxLive := 0.0
		for _, h := range am.livePremHi {
			if h > maxLive {
				maxLive = h
			}
		}
		if maxLive > priorPrem {
			priorPrem = maxLive * 1.05
		}
	}

	if len(premP) > 0 {
		// Filter out near-free uncontested leftovers (< 10% of upper quartile) so late cheap leftovers don't poison contested estimates
		q75 := quantileFloat(premP, 0.75)
		var contP, contSh, contPi []float64
		for i, p := range premP {
			if p >= 0.15*q75 {
				contP = append(contP, p)
				contSh = append(contSh, premSh[i])
				if i < len(premPi) {
					contPi = append(contPi, premPi[i])
				}
			}
		}
		if len(contP) == 0 {
			contP, contSh, contPi = premP, premSh, premPi
		}
		obsMedP := medianFloat(contP)
		obsMedSh := medianFloat(contSh)
		// Smooth Bayesian blend: weight 1 prior + n observations
		w := float64(len(contP))
		ts.premTopPrice = (priorPrem + w*obsMedP) / (1 + w)
		ts.premTopShare = (v.p.PriorPremShare + w*obsMedSh) / (1 + w)
		ts.premRefPi = medianFloat(contPi)
		ts.premSigma = v.p.UnseenSigma
		if v.p.UseEmpSigma {
			ts.premSigma = empLogStd(contP, v.p.UnseenSigma, v.p.MinTierSigma, v.p.MaxTierSigma)
		}
	} else {
		ts.premTopPrice = priorPrem
		ts.premTopShare = priorPrem / sb
		ts.premRefPi = am.medPi * 1.8
		ts.premSigma = v.p.UnseenSigma
	}

	priorStd := v.p.PriorStdShare * sb
	allStd := append(append([]float64(nil), stdP0...), stdP1...)
	if len(allStd) > 0 {
		medAll := medianFloat(allStd)
		w := float64(len(allStd))
		ts.stdTopPrice0 = (priorStd + w*medAll) / (1 + w)
		if len(stdP0) >= 2 {
			ts.stdTopPrice0 = medianFloat(stdP0)
		}
		if len(stdP1) >= 2 {
			ts.stdTopPrice1 = medianFloat(stdP1)
		} else {
			ts.stdTopPrice1 = ts.stdTopPrice0 * 0.75
		}
		ts.stdTopShare = (v.p.PriorStdShare + w*medianFloat(stdSh)) / (1 + w)
		ts.stdRefPi = medianFloat(stdPi)
		ts.stdSigma = v.p.UnseenSigma
		if v.p.UseEmpSigma {
			ts.stdSigma = empLogStd(allStd, v.p.UnseenSigma, v.p.MinTierSigma, v.p.MaxTierSigma)
		}
	} else {
		ts.stdTopPrice0 = priorStd
		ts.stdTopPrice1 = priorStd * 0.75
		ts.stdTopShare = v.p.PriorStdShare
		ts.stdRefPi = am.medPi
		ts.stdSigma = v.p.UnseenSigma
	}
	if ts.premRefPi <= 0 {
		ts.premRefPi = math.Max(1, am.medPi*1.8)
	}
	if ts.stdRefPi <= 0 {
		ts.stdRefPi = math.Max(1, am.medPi)
	}
	return ts
}

// invNormCDF approximates Phi^{-1}(p) for p in (0, 1) (Acklam's rational approximation).
func invNormCDF(p float64) float64 {
	if p <= 1e-12 {
		return -7
	}
	if p >= 1-1e-12 {
		return 7
	}
	const (
		a1 = -3.969683028665376e+01
		a2 = 2.209460984245205e+02
		a3 = -2.759285104469687e+02
		a4 = 1.383577518672690e+02
		a5 = -3.066479806614716e+01
		a6 = 2.506628277459239e+00

		b1 = -5.447609879822406e+01
		b2 = 1.615858368580409e+02
		b3 = -1.556989798598866e+02
		b4 = 6.680131188771972e+01
		b5 = -1.328068155288572e+01

		c1 = -7.784894002430293e-03
		c2 = -3.223964580411365e-01
		c3 = -2.400758277161838e+00
		c4 = -2.549732539343734e+00
		c5 = 4.374664141464968e+00
		c6 = 2.938163982698783e+00

		d1 = 7.784695709041462e-03
		d2 = 3.224671290700398e-01
		d3 = 2.445134137142996e+00
		d4 = 3.754408661907416e+00
	)
	const pLow, pHigh = 0.02425, 1 - 0.02425
	var q, r float64
	if p < pLow {
		q = math.Sqrt(-2 * math.Log(p))
		return (((((c1*q+c2)*q+c3)*q+c4)*q+c5)*q + c6) / ((((d1*q+d2)*q+d3)*q+d4)*q + 1)
	}
	if p <= pHigh {
		q = p - 0.5
		r = q * q
		return (((((a1*r+a2)*r+a3)*r+a4)*r+a5)*r + a6) * q / (((((b1*r+b2)*r+b3)*r+b4)*r+b5)*r + 1)
	}
	q = math.Sqrt(-2 * math.Log(1-p))
	return -(((((c1*q+c2)*q+c3)*q+c4)*q+c5)*q + c6) / ((((d1*q+d2)*q+d3)*q+d4)*q + 1)
}

func normCDF(z float64) float64 { return 0.5 * math.Erfc(-z/math.Sqrt2) }

// ---- Core Auction State & Portfolio Backward-DP ----

type rivalAgent struct {
	name   string
	slots  int
	stores int
	cash   float64
	seen   bool
	premSh float64 // own median premium bid/cash (0 = unseen)
	stdSh  float64 // own median standard bid/cash (0 = unseen)
}

type remStore struct {
	id   int64
	pi   float64 // standalone economic pi (or marginal pi if holding 1 store)
	prem bool
}

func (v *Vortex) auctionHorizon(o *core.Obs) float64 {
	if t := o.Set.PlayingTicks; t > 0 {
		return math.Min(420, math.Max(25, float64(t-2)))
	}
	return v.p.DefaultHorizon
}

// leanWC computes the lean total working capital to keep out of the auction (NOT per-slot bloated!).
func (v *Vortex) leanWC(o *core.Obs, ix *index) int64 {
	sb := o.Set.StartingBalance
	scale := 1.0
	if sb > 0 && sb != 100000 {
		scale = float64(sb) / 100000.0
	}
	minR := int64(math.Ceil(float64(v.p.MinWCReserve) * scale))
	maxR := int64(math.Ceil(float64(v.p.MaxWCReserve) * scale))
	if len(o.Suppliers) == 0 {
		return minR
	}
	r := v.m.reservation(ix)
	p := v.m.monopolyPrice(ix)
	if r <= 0 {
		return minR
	}
	// One store's 1-tick supply cost at neutral customers
	units := v.m.neutralCustomers(ix) * v.m.dpc * math.Max(0.1, 1-p/r)
	wc := int64(math.Ceil(units * float64(ix.minPrice) * v.p.WCReserveTicks * scale))
	if wc < minR {
		wc = minR
	}
	if wc > maxR {
		wc = maxR
	}
	return wc
}

func bidder(o *core.Obs, t *core.Team) bool {
	return t.Name != o.Me && t.Class != "DNS" && t.Class != "DSQ"
}

func believedLeading(o *core.Obs, r *core.Round, b *bidState) bool {
	if r.Leader == o.Me && o.Me != "" {
		return true
	}
	if b == nil || !(b.ok || b.pending) {
		return false
	}
	return r.HighBid < b.amount || (r.HighBid == b.amount && r.Leader == "")
}

func minValidBid(o *core.Obs, r *core.Round) int64 {
	b := r.HighBid + 1
	if o.Set.MinBid > b {
		b = o.Set.MinBid
	}
	if b < 1 {
		b = 1
	}
	return b
}

func effectiveBase(o *core.Obs, r *core.Round, b *bidState) int64 {
	base := minValidBid(o, r)
	if b != nil && b.floor+1 > base {
		base = b.floor + 1
	}
	return base
}

func cooldownMs(o *core.Obs) int64 {
	if o.Set.BidCooldownMs > 0 {
		return o.Set.BidCooldownMs
	}
	return 500
}

func (v *Vortex) bid(id int64) *bidState {
	b := v.bids[id]
	if b == nil {
		b = &bidState{}
		v.bids[id] = b
	}
	return b
}

// rivalTargetBid predicts one rival's individual latent bid on a store (deconvolved so the max of nActive
// rivals matches the observed room top clearing price in that tier).
func (v *Vortex) rivalTargetBid(ra *rivalAgent, ts *tierStats, pi float64, prem bool, deconMult float64, endgameUrgency bool) (mu, sigma float64) {
	if prem {
		qScale := math.Pow(math.Max(0.3, math.Min(3.0, pi/math.Max(1, ts.premRefPi))), 0.45)
		roomTop := math.Min(ra.cash, math.Max(ts.premTopPrice*qScale, ts.premTopShare*ra.cash*0.92))
		if endgameUrgency && ra.stores == 0 {
			roomTop = math.Max(roomTop, 0.80*ra.cash)
		}
		if ra.premSh > 0 {
			own := ra.premSh * ra.cash
			return math.Min(ra.cash, 0.72*own+0.28*roomTop*deconMult), math.Min(v.p.SealedSigma, ts.premSigma)
		}
		return math.Min(ra.cash, roomTop*deconMult), ts.premSigma
	}
	// Standard tier
	qScale := math.Pow(math.Max(0.3, math.Min(2.5, pi/math.Max(1, ts.stdRefPi))), 0.60)
	baseTop := ts.stdTopPrice0
	if ra.stores > 0 {
		baseTop = ts.stdTopPrice1
	}
	roomTop := math.Min(ra.cash, baseTop*qScale)
	if endgameUrgency {
		if ra.stores == 0 {
			roomTop = math.Max(roomTop, 0.78*ra.cash)
		} else {
			roomTop = math.Max(roomTop, 0.55*ra.cash)
		}
	}
	if ra.stdSh > 0 {
		own := ra.stdSh * ra.cash
		if endgameUrgency {
			own = math.Max(own, roomTop)
		}
		return math.Min(ra.cash, 0.70*own+0.30*roomTop*deconMult), math.Min(v.p.SealedSigma, ts.stdSigma)
	}
	return math.Min(ra.cash, roomTop*deconMult), ts.stdSigma
}

// solveRoundDP runs the 2-slot Monte Carlo Backward-DP over remaining stores to compute:
//   - U1[bin]: expected best 1-slot continuation value with remaining cash bin (given we ALSO hold `withStore` if >0),
//   - U2[bin]: expected best 2-slot continuation value with remaining cash bin (passing on current store),
// and picks the exact EV-maximizing bid b* in [base, spendable] for the current round `r`.
// Returns (bestBid, shouldBid).
func (v *Vortex) solveRoundDP(
	o *core.Obs,
	ix *index,
	r *core.Round,
	curSt *core.Store,
	closed map[int64]bool,
	ourOwned []int64,
	rivals []rivalAgent,
	ts *tierStats,
	base, spendable int64,
	slotsLeft int,
) (int64, bool) {
	if spendable < base || slotsLeft <= 0 || curSt == nil {
		return 0, false
	}
	H := v.auctionHorizon(o)
	minBidF := float64(maxInt64(o.Set.MinBid, 1))
	sb := float64(o.Set.StartingBalance)
	if sb <= 0 {
		sb = 100000
	}

	// Build list of OTHER unsold stores still to come (excluding curSt and stores we already own/lead)
	ourSet := make(map[int64]bool, len(ourOwned)+1)
	for _, id := range ourOwned {
		ourSet[id] = true
	}
	var rem []remStore
	curPiBase := v.m.economicPi(ix, closed, curSt.ID)
	curPrem := v.isPremium(curSt, curPiBase)

	// Exact marginal value of curSt given already-owned stores
	var curVal float64
	if len(ourOwned) == 0 {
		curVal = H * curPiBase
	} else {
		baseBundle := v.m.economicPi(ix, closed, ourOwned...)
		withCur := append(append([]int64(nil), ourOwned...), curSt.ID)
		curVal = H * (v.m.economicPi(ix, closed, withCur...) - baseBundle)
	}

	// For remaining stores, compute marginal value:
	//   - remValSame: marginal value if we PASS curSt (keep ourOwned)
	//   - remValAfter: marginal value if we WIN curSt (own ourOwned + curSt)
	withCurIDs := append(append([]int64(nil), ourOwned...), curSt.ID)
	baseOwnedPi := 0.0
	if len(ourOwned) > 0 {
		baseOwnedPi = v.m.economicPi(ix, closed, ourOwned...)
	}
	withCurPi := v.m.economicPi(ix, closed, withCurIDs...)

	var remValPass []float64
	var remValWin []float64
	for i := range o.Stores {
		st := &o.Stores[i]
		if st.ID == curSt.ID || st.Owner != "" || closed[st.ID] || ourSet[st.ID] {
			continue
		}
		piSolo := v.m.economicPi(ix, closed, st.ID)
		rem = append(rem, remStore{id: st.ID, pi: piSolo, prem: v.isPremium(st, piSolo)})
		if len(ourOwned) == 0 {
			remValPass = append(remValPass, H*piSolo)
		} else {
			ids := append(append([]int64(nil), ourOwned...), st.ID)
			remValPass = append(remValPass, H*(v.m.economicPi(ix, closed, ids...)-baseOwnedPi))
		}
		if slotsLeft >= 2 {
			idsW := append(append([]int64(nil), withCurIDs...), st.ID)
			remValWin = append(remValWin, H*(v.m.economicPi(ix, closed, idsW...)-withCurPi))
		}
	}

	// Cash grid for DP: 0 .. spendable in BINS steps
	bins := v.p.DPCashBins
	if bins < 10 {
		bins = 10
	}
	stepC := float64(spendable) / float64(bins)
	if stepC < 1 {
		stepC = 1
	}

	u1After := make([]float64, bins+1) // continuation value with 1 slot left AFTER winning curSt
	uPass := make([]float64, bins+1)   // continuation value with `slotsLeft` slots if we PASS curSt

	nRem := len(rem)
	// Card #172 DPCache: the rollouts below depend only on these inputs (their RNG is seeded from them too), and the
	// driver calls us on every auction broadcast and again at the snipe wake-up. Same key -> same tables, same bid.
	var key uint64
	cached := false
	t0 := time.Now()
	v.rep["dp_calls"]++
	if v.p.DPCache && nRem > 0 {
		key = dpKey(len(o.Closed), curSt.ID, slotsLeft, bins, spendable, minBidF, sb, rem, remValPass, remValWin, rivals, ts)
		if v.dpc == nil || v.dpcClosed != len(o.Closed) {
			v.dpc, v.dpcClosed = map[uint64][2][]float64{}, len(o.Closed)
		}
		if e, ok := v.dpc[key]; ok {
			u1After, uPass, cached = e[0], e[1], true
			v.rep["dp_hits"]++
		}
	}
	if nRem > 0 && !cached {
		rollouts := v.p.DPRollouts
		if rollouts < 4 {
			rollouts = 4
		}
		// Deterministic RNG per (closed count, curSt.ID, slotsLeft)
		rng := rand.New(rand.NewSource(int64(len(o.Closed))*1000003 + curSt.ID*7919 + int64(slotsLeft)*31))

		// Count contesting rivals for order-statistic deconvolution
		nRich := 0
		for i := range rivals {
			if rivals[i].slots > 0 && rivals[i].cash >= 0.45*sb {
				nRich++
			}
		}
		kPrem := math.Max(1, math.Min(6, float64(nRich)))
		kStd := math.Max(1, math.Min(6, float64(len(rivals))))
		deconPrem := math.Exp(-ts.premSigma * invNormCDF(math.Pow(0.5, 1.0/kPrem)))
		deconStd := math.Exp(-ts.stdSigma * invNormCDF(math.Pow(0.5, 1.0/kStd)))

		order := make([]int, nRem)
		for i := range order {
			order[i] = i
		}
		simRivals := make([]rivalAgent, len(rivals))
		simPrice := make([]float64, nRem)
		simCont := make([]bool, nRem)

		// DP buffers
		w1 := make([]float64, bins+1)
		w1Next := make([]float64, bins+1)
		w2 := make([]float64, bins+1)
		w2Next := make([]float64, bins+1)
		w1After := make([]float64, bins+1)
		w1AfterNext := make([]float64, bins+1)

		for m := 0; m < rollouts; m++ {
			rng.Shuffle(nRem, func(a, b int) { order[a], order[b] = order[b], order[a] })
			copy(simRivals, rivals)
			heatMult := 1.0
			if v.p.RolloutNoise <= 0 {
				zRoll := math.Max(-1.2, math.Min(1.2, rng.NormFloat64()))
				heatMult = math.Exp(zRoll * 0.12)
			}
			simSlotsLeft := 0
			for j := range simRivals {
				simSlotsLeft += simRivals[j].slots
			}

			// Forward pass: simulate rival depletion along this random sale order
			for stepIdx, ri := range order {
				st := &rem[ri]
				decon := deconStd
				if st.prem {
					decon = deconPrem
				}
				remHere := nRem - stepIdx
				urgent := v.p.EndgameUrgency && remHere <= simSlotsLeft+1 && remHere <= 5
				bestBid := minBidF
				bestR := -1
				for j := range simRivals {
					ra := &simRivals[j]
					if ra.slots <= 0 || ra.cash < minBidF {
						continue
					}
					mu, sig := v.rivalTargetBid(ra, ts, st.pi, st.prem, decon, urgent)
					var b float64
					if v.p.RolloutNoise > 0 {
						z := math.Max(-1.8, math.Min(1.8, rng.NormFloat64()))
						b = math.Min(ra.cash, mu*math.Exp(z*sig*v.p.RolloutNoise))
					} else {
						b = math.Min(ra.cash, mu*heatMult)
					}
					if b > bestBid {
						bestBid = b
						bestR = j
					}
				}
				if v.p.EndgameUrgency && bestR >= 0 && remHere <= simSlotsLeft && bestBid < 0.45*ts.stdTopPrice1 {
					bestBid = math.Min(simRivals[bestR].cash, math.Max(bestBid, 0.45*ts.stdTopPrice1))
				}
				simPrice[stepIdx] = bestBid
				simCont[stepIdx] = bestR >= 0 && bestBid > minBidF*1.5
				if bestR >= 0 {
					simRivals[bestR].slots--
					simRivals[bestR].stores++
					simRivals[bestR].cash -= bestBid
					simSlotsLeft--
				}
			}

			// Backward DP pass along the same sale order
			for c := 0; c <= bins; c++ {
				w1Next[c], w2Next[c], w1AfterNext[c] = 0, 0, 0
			}
			for stepIdx := nRem - 1; stepIdx >= 0; stepIdx-- {
				ri := order[stepIdx]
				pRaw := simPrice[stepIdx]
				effP := minBidF
				winW := 1.0
				if simCont[stepIdx] {
					effP = pRaw * v.p.FutureOverpay
					winW = v.p.FutureContestedW
				}
				costBins := int(math.Ceil(effP / stepC))
				vPass := remValPass[ri]

				// 1-slot DP (passing curSt when slotsLeft==1, or slot-2 after winning an earlier store when slotsLeft>=2)
				for c := 0; c <= bins; c++ {
					best := w1Next[c]
					if c >= costBins {
						cand := winW*(vPass-effP) + (1-winW)*w1Next[c]
						if cand > best {
							best = cand
						}
					}
					w1[c] = best
				}
				if slotsLeft >= 2 {
					vWin := remValWin[ri]
					for c := 0; c <= bins; c++ {
						// Continuation after winning curSt (1 slot left, marginal value relative to curSt)
						bestA := w1AfterNext[c]
						if c >= costBins {
							candA := winW*(vWin-effP) + (1-winW)*w1AfterNext[c]
							if candA > bestA {
								bestA = candA
							}
						}
						w1After[c] = bestA

						// 2-slot continuation if we pass curSt
						best2 := w2Next[c]
						if c >= costBins {
							remC := c - costBins
							cand2 := winW*(vPass-effP+w1Next[remC]) + (1-winW)*w2Next[c]
							if cand2 > best2 {
								best2 = cand2
							}
						}
						w2[c] = best2
					}
				}
				copy(w1Next, w1)
				if slotsLeft >= 2 {
					copy(w1AfterNext, w1After)
					copy(w2Next, w2)
				}
			}

			for c := 0; c <= bins; c++ {
				if slotsLeft >= 2 {
					u1After[c] += w1AfterNext[c]
					uPass[c] += w2Next[c]
				} else {
					uPass[c] += w1Next[c]
				}
			}
		}
		invM := 1.0 / float64(rollouts)
		for c := 0; c <= bins; c++ {
			u1After[c] *= invM
			uPass[c] *= invM
		}
		if v.p.DPCache {
			v.dpc[key] = [2][]float64{u1After, uPass}
		}
	}
	if us := float64(time.Since(t0).Microseconds()); us > v.rep["dp_us_max"] {
		v.rep["dp_us_max"] = us
	}

	interp := func(arr []float64, cashRem float64) float64 {
		if cashRem <= 0 {
			return arr[0]
		}
		f := cashRem / stepC
		i := int(f)
		if i >= bins {
			return arr[bins]
		}
		t := f - float64(i)
		return arr[i]*(1-t) + arr[i+1]*t
	}

	// Build exact current-round win probability G(b) over rivals who can still contest this round
	type contRival struct {
		mu    float64
		sigma float64
		cash  float64
		seen  bool
	}
	var contest []contRival
	storesLeft := nRem + 1
	totalRivSlots := 0
	for i := range rivals {
		totalRivSlots += rivals[i].slots
	}
	endgameUrg := v.p.EndgameUrgency && storesLeft <= totalRivSlots+2 && storesLeft <= 5

	// Deconvolution count for current round
	ableCount := 0
	for i := range rivals {
		ra := &rivals[i]
		if ra.name == r.Leader || ra.slots <= 0 || ra.cash < float64(base) {
			continue
		}
		if curPrem && !endgameUrg && ra.cash < 0.35*sb && ts.premTopPrice > 0.45*sb {
			continue // broke rivals can't contest hot premium rounds
		}
		ableCount++
	}
	kCur := math.Max(1, math.Min(6, float64(ableCount)))
	curTierSig := ts.stdSigma
	if curPrem {
		curTierSig = ts.premSigma
	}
	deconCur := math.Exp(-curTierSig * invNormCDF(math.Pow(0.5, 1.0/kCur)))

	for i := range rivals {
		ra := &rivals[i]
		if ra.name == r.Leader || ra.slots <= 0 || ra.cash < float64(base) {
			continue
		}
		mu, sig := v.rivalTargetBid(ra, ts, curPiBase, curPrem, deconCur, endgameUrg)
		contest = append(contest, contRival{
			mu:    math.Max(1, mu),
			sigma: sig,
			cash:  ra.cash,
			seen:  ra.seen,
		})
	}
	// Sort strongest predicted rivals first and keep top 6
	sort.SliceStable(contest, func(a, b int) bool { return contest[a].mu > contest[b].mu })
	if len(contest) > 6 {
		contest = contest[:6]
	}

	// Participation probability of unseen rivals on this round
	part := math.Min(1.0, 3.0/float64(maxInt(1, storesLeft)))
	if endgameUrg {
		part = 1.0
	} else if curPrem {
		// Count how many unsold stores are better than curSt
		rank := 0
		for i := range rem {
			if rem[i].pi > curPiBase {
				rank++
			}
		}
		part = math.Max(part, math.Min(1.0, 2.2/float64(rank+2)))
	} else if r.HighBid == 0 {
		// Nobody placed an open bid during the whole round on a Standard store:
		// open/ladder bidders already passed; only sealed snipers might still bid!
		part *= v.p.QuietStdPartScale
	}

	winProb := func(b float64) float64 {
		p := 1.0
		for _, cr := range contest {
			f := 1.0
			if b <= cr.cash {
				f = normCDF((math.Log(b) - math.Log(cr.mu)) / cr.sigma)
			}
			if !cr.seen {
				f = 1 - part*(1-f)
			}
			p *= f
		}
		return p
	}

	// Card #173: FutureHaircut > 0 discounts both continuation values (a store now vs a modelled future one).
	fh := 1 - v.p.FutureHaircut
	passVal := fh * uPass[bins] // EV of passing on this round with full `spendable` cash

	// Optional scarce-map slot-2 protection: when there are NO guaranteed leftovers (g <= 0)
	// and we hold 0 stores (need 2), keep enough cash for a standard slot-2 store unless curSt is mega-dominant.
	bidMax := spendable
	if v.p.ScarceSlot2Frac > 0 && slotsLeft >= 2 && len(ourOwned) == 0 && storesLeft-1-totalRivSlots <= 0 {
		bestOtherPi := 0.0
		for i := range rem {
			if rem[i].pi > bestOtherPi {
				bestOtherPi = rem[i].pi
			}
		}
		if bestOtherPi <= 0 || curPiBase < 2.2*bestOtherPi {
			res2 := int64(math.Ceil(math.Min(0.30*float64(spendable), v.p.ScarceSlot2Frac*ts.stdTopPrice1)))
			if spendable-res2 >= base {
				bidMax = spendable - res2
			}
		}
	}

	// Evaluate candidate bids in [base, bidMax]
	const gridN = 80
	cands := make([]int64, 0, gridN+16)
	cands = append(cands, base, bidMax)
	for i := 1; i < gridN; i++ {
		cands = append(cands, base+(bidMax-base)*int64(i)/gridN)
	}
	// Add key breakpoints: just above predicted rival bids and richest rival cash
	for _, cr := range contest {
		if t := int64(math.Ceil(cr.mu)) + 1; t > base && t < bidMax {
			cands = append(cands, t)
		}
		if t := int64(math.Ceil(cr.cash)) + 1; t > base && t < bidMax {
			cands = append(cands, t)
		}
	}

	bestBid := int64(0)
	bestEV := passVal // must strictly beat passing!
	for _, c := range cands {
		if c < base || c > bidMax {
			continue
		}
		winVal := curVal - float64(c)
		if slotsLeft >= 2 {
			winVal += fh * interp(u1After, float64(spendable-c))
		}
		if winVal <= passVal {
			continue
		}
		g := winProb(float64(c))
		ev := g*winVal + (1-g)*passVal
		if ev > bestEV || (ev == bestEV && bestBid > 0 && c < bestBid) {
			bestEV = ev
			bestBid = c
		}
	}
	if bestBid <= 0 {
		return 0, false
	}
	// Card #172 (neon, the 1-credit trap): for unseen rivals winProb is flat at low bids (only part x their lognormal
	// mass, far above), so the DP can pick a bid of a few credits on a store worth tens of thousands and hand it to
	// any cheap anchor bidder. Raise such a bid to AnchorFloorFrac x starting cash when that still beats passing.
	if v.p.AnchorFloorFrac > 0 {
		floor := int64(math.Ceil(v.p.AnchorFloorFrac * sb))
		if floor > bidMax {
			floor = bidMax
		}
		if bestBid < floor {
			winVal := curVal - float64(floor)
			if slotsLeft >= 2 {
				winVal += fh * interp(u1After, float64(spendable-floor))
			}
			if winVal > passVal {
				v.rep["anchor_floor"]++
				bestBid = floor
			}
		}
	}
	return bestBid, true
}

func (v *Vortex) auction(o *core.Obs, ix *index) (acts []core.Action, wake int64) {
	if len(o.Open) == 0 || len(o.Stores) == 0 {
		return nil, 0
	}
	v.observeBroadcast(o)

	closed := make(map[int64]bool, len(o.Closed))
	for _, r := range o.Closed {
		closed[r.StoreID] = true
	}
	v.observeAuction(o, ix, closed)

	// Current holdings and committed cash
	ourOwned := append([]int64(nil), ix.owned...)
	leading := 0
	var committed int64
	openSet := make(map[int64]bool, len(o.Open))
	for i := range o.Open {
		r := &o.Open[i]
		openSet[r.StoreID] = true
		if b := v.bids[r.ID]; believedLeading(o, r, b) {
			leading++
			amt := r.HighBid
			if b != nil && b.amount > amt {
				amt = b.amount
			}
			committed += amt
			ourOwned = append(ourOwned, r.StoreID)
		}
	}
	holding := len(ix.owned) + leading
	maxS := maxStores(o)
	if holding >= maxS {
		return nil, 0
	}
	slotsLeft := maxS - holding

	// Count stores to come & rival slots / cash
	toCome := 0
	premLeft := 0
	for i := range o.Stores {
		st := &o.Stores[i]
		if st.Owner != "" || closed[st.ID] {
			continue
		}
		if !openSet[st.ID] {
			toCome++
		}
		pi := v.m.economicPi(ix, closed, st.ID)
		if v.isPremium(st, pi) {
			premLeft++
		}
	}

	minBid := maxInt64(o.Set.MinBid, 1)
	sb := float64(o.Set.StartingBalance)
	if sb <= 0 {
		sb = 100000
	}
	am := v.mem()
	var rivalList []rivalAgent
	rivalSlots := 0
	var maxRivalCash int64
	anyCash := false
	richRivals := 0
	if v.p.FixAnyCash {
		// Card #172 (neon): decide whether balances are known before the loop, so a broke rival listed before the
		// first one with cash is skipped instead of being given the full starting cash.
		for i := range o.Teams {
			if o.Teams[i].Name != o.Me && o.Teams[i].Balance > 0 {
				anyCash = true
			}
		}
	}
	for i := range o.Teams {
		t := &o.Teams[i]
		if t.Name == o.Me {
			continue
		}
		if t.Balance > 0 {
			anyCash = true
		}
		if !bidder(o, t) {
			continue
		}
		f := maxS - t.Stores
		if f <= 0 {
			continue
		}
		if anyCash && t.Balance < minBid {
			continue
		}
		rivalSlots += f
		if t.Balance > maxRivalCash {
			maxRivalCash = t.Balance
		}
		cashF := float64(t.Balance)
		if !anyCash {
			cashF = sb
		}
		if cashF >= 0.55*sb {
			richRivals++
		}
		rivalList = append(rivalList, rivalAgent{
			name:   t.Name,
			slots:  f,
			stores: t.Stores,
			cash:   cashF,
			seen:   am.everBid[t.Name],
			premSh: medianFloat(am.ownPremSh[t.Name]),
			stdSh:  medianFloat(am.ownStdSh[t.Name]),
		})
	}

	ts := v.computeTierStats(o, premLeft, richRivals)
	storesLeft := toCome + len(o.Open)
	chances := storesLeft - 1

	// Hard DNQ safety invariant (0.0% DNQ guaranteed!)
	activeRivalSlots := rivalSlots
	if v.p.SmartDesperate {
		activeRivalSlots = 0
		for i := range rivalList {
			if len(o.Closed) >= 12 && !rivalList[i].seen && rivalList[i].stores == 0 {
				continue
			}
			activeRivalSlots += rivalList[i].slots
		}
	}
	desperate := false
	if holding == 0 {
		if chances <= v.p.DNQSafetyRounds {
			if !anyCash || storesLeft-activeRivalSlots < v.p.SlotPanicMargin || (v.p.SmartDesperate && chances <= 1) {
				desperate = true
			}
		}
	}

	wc := v.leanWC(o, ix)
	if holding >= 1 && v.p.FinalSlotWC > 0 {
		scale := 1.0
		if o.Set.StartingBalance > 0 && o.Set.StartingBalance != 100000 {
			scale = float64(o.Set.StartingBalance) / 100000.0
		}
		finalWC := int64(math.Ceil(float64(v.p.FinalSlotWC) * scale))
		if finalWC < wc {
			wc = finalWC
		}
	}
	bal := o.Balance
	if v.p.CashGuard && o.Set.StartingBalance > 0 {
		// Card #172: our cash cannot exceed the starting cash minus what our closed wins cost. A balance read before
		// the leaderboard caught up with a close (slow link, async refresh near a wake-up) would otherwise count the
		// price of the store just won as still spendable.
		paid := int64(0)
		for i := range o.Closed {
			if o.Closed[i].Winner == o.Me && o.Me != "" {
				paid += o.Closed[i].PricePaid
			}
		}
		if c := o.Set.StartingBalance - paid; c < bal {
			bal = c
			v.rep["cash_guard"]++
		}
	}
	free := bal - committed
	spendable := free - wc
	if desperate {
		spendable = maxInt64(free-wc/2, free/2)
	}
	if v.p.FinalSlotWC > 0 && spendable < minBid && free >= minBid {
		spendable = minBid
	}
	if anyCash && rivalSlots > 0 && maxRivalCash+1 < spendable {
		spendable = maxRivalCash + 1
	}
	if o.Set.MaxBid > 0 && o.Set.MaxBid < spendable {
		spendable = o.Set.MaxBid
	}
	if spendable > free {
		spendable = free
	}

	now, cool := o.NowMs, cooldownMs(o)
	lead := v.hiddenSnipeLead(o)

	setWake := func(t int64) {
		if t > now && (wake == 0 || t < wake) {
			wake = t
		}
	}

	// Sort open rounds by standalone pi descending
	type openItem struct {
		r  core.Round
		st *core.Store
		pi float64
	}
	var items []openItem
	for _, r := range o.Open {
		b := v.bids[r.ID]
		if (b != nil && b.dead) || believedLeading(o, &r, b) {
			continue
		}
		if r.EndsAtMs > 0 && now >= r.EndsAtMs {
			continue
		}
		st := ix.store[r.StoreID]
		if st == nil {
			continue
		}
		items = append(items, openItem{r: r, st: st, pi: v.m.economicPi(ix, closed, st.ID)})
	}
	sort.SliceStable(items, func(a, b int) bool {
		if items[a].pi != items[b].pi {
			return items[a].pi > items[b].pi
		}
		return items[a].r.ID < items[b].r.ID
	})

	lastStore := chances <= 0
	sent := false
	for i, it := range items {
		r := it.r
		b := v.bid(r.ID)
		if b.pending {
			continue
		}
		base := effectiveBase(o, &r, b)
		if base > spendable {
			continue
		}

		// Determine if we want to bid on this round, and if so, how much
		var amount int64
		var want bool
		switch {
		case anyCash && rivalSlots == 0:
			amount, want = base, true
		case desperate:
			if v.p.SmartDesperate && chances >= 2 && r.HighBid == 0 && !v.isPremium(it.st, it.pi) {
				amount = maxInt64(base, spendable*52/100)
			} else {
				amount = spendable
			}
			want = true
		default:
			amount, want = v.solveRoundDP(o, ix, &r, it.st, closed, ourOwned, rivalList, &ts, base, spendable, slotsLeft)
		}

		// Failsafe on last few rounds with 0 stores and no bids yet: claim immediately at minimum bid
		safe := !desperate && holding == 0 && chances <= v.p.FailsafeRounds && r.HighBid == 0 && r.Leader == ""
		if safe && !want {
			want = true
			amount = base
		}
		// Card #172 (one-store endings): the DP's pass value stays optimistic while premium rounds clear above what
		// we can pay, so with 0 stores it let unbid rounds go by and later went all-in in the desperate rounds,
		// leaving nothing for slot 2. With ClaimFree0 > 0, an unbid round is claimed at the base (at snipe time,
		// jittered) while we hold nothing and at most ClaimFree0 other stores are left.
		if !want && !desperate && holding == 0 && v.p.ClaimFree0 > 0 && chances <= v.p.ClaimFree0 &&
			r.HighBid == 0 && r.Leader == "" {
			want, amount = true, base
			v.rep["claim_free"]++
		}
		// Card #173 (cheap shot, the barbell's anchor): early on the DP passes every store (its pass value is
		// optimistic), so decent stores go to sealed anchor bids of ~2 % of the cash. With CheapShotFrac > 0, while we
		// hold fewer than CheapShotMaxHold stores (default 1), a store whose economic pi is >= CheapShotQ x the map
		// median gets a snipe of CheapShotFrac x starting cash when the DP passes and nobody bid that much yet.
		if !want && !desperate && v.p.CheapShotFrac > 0 && holding < maxInt(1, v.p.CheapShotMaxHold) {
			am := v.mem()
			shot := maxInt64(base, int64(math.Ceil(v.p.CheapShotFrac*sb)))
			if am.medPi > 0 && it.pi >= v.p.CheapShotQ*am.medPi && shot <= spendable && r.HighBid < shot {
				want, amount = true, shot
				v.rep["cheap_shot"]++
			}
		}
		if !want {
			continue
		}

		// After BID_TOO_LOW, step up aggressively toward spendable if DP bid is below base
		if b.lowHits > 0 && amount < base {
			amount = base
		}
		if b.lowHits >= 2 && desperate {
			amount = spendable
		}

		fire := r.EndsAtMs - lead - int64(i)*(cool+50)
		var late bool
		if desperate {
			if lastStore || r.HighBid > 0 || b.lowHits > 0 || r.EndsAtMs == 0 {
				late = true
			} else {
				fireDesp := r.EndsAtMs - maxInt64(lead, cool+600) - int64(i)*(cool+50)
				if now >= fireDesp {
					late = true
				} else {
					setWake(fireDesp)
					continue
				}
			}
		} else {
			late = r.EndsAtMs == 0 || now >= fire || b.lowHits > 0
		}

		if !late && !safe {
			setWake(fire)
			continue
		}
		if sent || now < v.nextBidMs {
			setWake(maxInt64(v.nextBidMs, now+1))
			continue
		}

		if safe && !late {
			amount = base
		} else if !desperate && !(anyCash && rivalSlots == 0) {
			// Anti-tie jitter (never tie a clone)
			if amount < spendable-20 {
				amount += 1 + int64(v.rng.Intn(19))
			}
		} else if desperate && v.p.DespJitter && amount >= spendable-20 && spendable-base > 40 {
			// Card #172 (neon): the all-in desperate bid had no jitter, so two copies tied on free - wc/2.
			amount = spendable - 1 - int64(v.rng.Intn(19))
		}
		if amount > spendable {
			amount = spendable
		}
		if amount < base {
			continue
		}

		acts = append(acts, core.Action{Kind: core.Bid, Round: r.ID, Amount: amount, Tag: "bid"})
		b.amount, b.highAt, b.sentAtMs, b.endsAtMs = amount, r.HighBid, now, r.EndsAtMs
		b.pending, b.ok, b.snipe = true, false, r.EndsAtMs > 0 && now >= fire
		if safe && !late {
			setWake(fire)
		}
		v.nextBidMs = now + cool
		v.rep["bids"]++
		sent = true
		break
	}
	return acts, wake
}

func (v *Vortex) bidResult(o *core.Obs, r core.Result) {
	b := v.bids[r.Action.Round]
	if b == nil {
		return
	}
	if b.sentAtMs > 0 && o.NowMs > b.sentAtMs {
		rtt := float64(o.NowMs - b.sentAtMs)
		if rtt > 0 && rtt < 5000 {
			v.net.addRTT(rtt)
			if v.rttMs <= 0 {
				v.rttMs = rtt
			} else {
				v.rttMs += 0.3 * (rtt - v.rttMs)
			}
		}
	}
	b.pending = false
	if r.OK {
		b.ok = true
		b.lowHits = 0
		b.retries = 0
		if b.snipe {
			v.recordSnipe(false)
		}
		return
	}
	switch r.Code {
	case "BID_TOO_LOW":
		if r.Action.Amount > b.floor {
			b.floor = r.Action.Amount
		}
		b.lowHits++
		if b.snipe {
			v.recordSnipe(false)
		}
	case "ROUND_EXPIRED":
		b.dead = true
		if b.snipe {
			v.recordSnipe(true)
			v.rep["snipe_expired"]++
		}
	case "ALREADY_LEADING":
		b.ok = true
	case "STORE_LIMIT_REACHED", "NO_OPEN_ROUND", "WRONG_PHASE":
		b.dead = true
	case "RATE_LIMITED":
		if r.RetryMs > 0 {
			v.nextBidMs = o.NowMs + r.RetryMs
		}
		b.retries++
		if b.retries >= 4 {
			b.dead = true
		}
	default:
		b.retries++
		if b.retries >= 3 {
			b.dead = true
		}
	}
}

func (v *Vortex) recordSnipe(expired bool) {
	w := v.p.SnipeMissWindow
	if w <= 0 {
		if expired {
			v.snipeMisses++
		} else {
			v.snipeMisses = 0
		}
		return
	}
	v.snipeHist = append(v.snipeHist, expired)
	if len(v.snipeHist) > w {
		v.snipeHist = v.snipeHist[len(v.snipeHist)-w:]
	}
	n := 0
	for _, e := range v.snipeHist {
		if e {
			n++
		}
	}
	v.snipeMisses = n
}

func medianFloat(xs []float64) float64 {
	if len(xs) == 0 {
		return 0
	}
	c := append([]float64(nil), xs...)
	sort.Float64s(c)
	n := len(c)
	if n%2 == 1 {
		return c[n/2]
	}
	return (c[n/2-1] + c[n/2]) / 2
}

func quantileFloat(xs []float64, q float64) float64 {
	if len(xs) == 0 {
		return 0
	}
	c := append([]float64(nil), xs...)
	sort.Float64s(c)
	idx := int(math.Floor(q * float64(len(c)-1)))
	if idx < 0 {
		idx = 0
	}
	if idx >= len(c) {
		idx = len(c) - 1
	}
	return c[idx]
}

// empLogStd estimates log-normal sigma from observed clearing prices, shrunk toward priorSigma and clamped.
func empLogStd(xs []float64, priorSigma, lo, hi float64) float64 {
	if len(xs) < 2 {
		return priorSigma
	}
	var sum, sum2 float64
	n := 0.0
	for _, x := range xs {
		if x <= 1 {
			continue
		}
		l := math.Log(x)
		sum += l
		sum2 += l * l
		n++
	}
	if n < 2 {
		return priorSigma
	}
	mean := sum / n
	variance := math.Max(0, (sum2-n*mean*mean)/(n-1))
	// Bayesian shrinkage toward prior variance (weight 2 prior pseudo-observations)
	shrinkVar := (2*priorSigma*priorSigma + (n-1)*variance) / (2 + n - 1)
	s := math.Sqrt(shrinkVar)
	if lo > 0 && s < lo {
		s = lo
	}
	if hi > 0 && s > hi {
		s = hi
	}
	return s
}

// dpKey hashes every input of solveRoundDP's rollouts (card #172 DPCache).
func dpKey(nClosed int, cur int64, slotsLeft, bins int, spendable int64, minBid, sb float64, rem []remStore,
	pass, win []float64, rivals []rivalAgent, ts *tierStats) uint64 {
	h := fnv.New64a()
	var b [8]byte
	i64 := func(x int64) { binary.LittleEndian.PutUint64(b[:], uint64(x)); h.Write(b[:]) }
	f64 := func(x float64) { binary.LittleEndian.PutUint64(b[:], math.Float64bits(x)); h.Write(b[:]) }
	i64(int64(nClosed))
	i64(cur)
	i64(int64(slotsLeft))
	i64(int64(bins))
	i64(spendable)
	f64(minBid)
	f64(sb)
	i64(int64(len(rem)))
	for _, r := range rem {
		i64(r.id)
		f64(r.pi)
		if r.prem {
			i64(1)
		} else {
			i64(0)
		}
	}
	for _, x := range pass {
		f64(x)
	}
	i64(int64(len(win)))
	for _, x := range win {
		f64(x)
	}
	i64(int64(len(rivals)))
	for _, r := range rivals {
		h.Write([]byte(r.name))
		i64(int64(r.slots))
		i64(int64(r.stores))
		f64(r.cash)
		f64(r.premSh)
		f64(r.stdSh)
		if r.seen {
			i64(1)
		} else {
			i64(0)
		}
	}
	for _, x := range []float64{ts.premTopPrice, ts.premTopShare, ts.premSigma, ts.premRefPi, ts.stdTopPrice0,
		ts.stdTopPrice1, ts.stdTopShare, ts.stdSigma, ts.stdRefPi} {
		f64(x)
	}
	i64(int64(ts.premN))
	i64(int64(ts.stdN))
	return h.Sum64()
}
