package ra7van

import (
	"math"
	"sort"
)

// v3 (card #144): their main 4fa67f4 (timing.py, the bargain plan, the price-hold rule, the opening floor) and
// branch fix-meci15 62ad816 (clock_drift_v3, amount_v2, reserve_v2, big_store_budget, rating_contest). File and
// line references are to spicebot/spicebot/*.py at 62ad816. Left out: adaptive_budget, two_shot, rating_floor and
// multizone_priority (off in both configs), sse_refresh and the dedicated bid connection (transport only), the
// cross-game memory of late_jumps / big_prices / clock_slope (one simulated game: they start empty, as in their
// first game on a server) and friendly_teams (their practice games only).

// clockSync (timing.py ClockSync): d = local - server from (receive time, server time) samples; within a segment
// a line (clock rate drift), the prediction is the lower envelope projected to now.
type clockSync struct {
	jumpMs, maxSlope float64
	window           int
	driftAware       bool
	learned          bool
	uncLearned       float64
	seg              [][2]float64 // (local ms, d)
	slope            float64
	resets           int
}

func newClockSync(driftAware bool) *clockSync {
	return &clockSync{jumpMs: 250, window: 6, maxSlope: 0.1, driftAware: driftAware, uncLearned: 0.005}
}

func (c *clockSync) fit() float64 {
	n := len(c.seg)
	if n < 2 || c.seg[n-1][0]-c.seg[0][0] < 500 {
		return c.slope
	}
	mx, my := 0.0, 0.0
	for _, p := range c.seg {
		mx += p[0]
		my += p[1]
	}
	mx /= float64(n)
	my /= float64(n)
	sxx, sxy := 0.0, 0.0
	for _, p := range c.seg {
		sxx += (p[0] - mx) * (p[0] - mx)
		sxy += (p[0] - mx) * (p[1] - my)
	}
	if sxx <= 0 {
		return c.slope
	}
	return math.Max(-c.maxSlope, math.Min(c.maxSlope, sxy/sxx))
}

func (c *clockSync) predict(local float64) (float64, bool) {
	if len(c.seg) == 0 {
		return 0, false
	}
	b := c.fit()
	best := math.Inf(1)
	for _, p := range c.seg {
		best = math.Min(best, p[1]+b*(local-p[0]))
	}
	return best, true
}

func (c *clockSync) isJump(local, d, pred float64) bool {
	if !c.driftAware {
		return math.Abs(d-pred) > c.jumpMs
	}
	if d-pred > c.jumpMs {
		return true // server clock stepped back
	}
	dt := math.Max(0, local-c.seg[len(c.seg)-1][0])
	return pred-d > c.jumpMs+c.maxSlope*dt
}

func (c *clockSync) add(local, server float64) {
	d := local - server
	if pred, ok := c.predict(local); ok && c.isJump(local, d, pred) {
		c.seg = c.seg[:0]
		c.resets++
	}
	c.seg = append(c.seg, [2]float64{local, d})
	if len(c.seg) > c.window {
		c.seg = c.seg[len(c.seg)-c.window:]
	}
	if len(c.seg) >= 2 && c.seg[len(c.seg)-1][0]-c.seg[0][0] >= 500 {
		c.slope = c.fit()
		c.learned = true
	}
}

// uncertainty (fix-meci15): how far the server clock may have moved from the prediction since the last sample.
func (c *clockSync) uncertainty(local float64) float64 {
	if len(c.seg) == 0 {
		return 0
	}
	rate := c.maxSlope
	if c.learned {
		rate = c.uncLearned
	}
	return rate * math.Max(0, local-c.seg[len(c.seg)-1][0])
}

// deadlineRtt (timing.py DeadlineRtt): RFC 6298 smoothed bid RTT + a reserve that doubles on a late bid. Their bot
// keeps it across games; one simulated game starts it fresh.
type deadlineRtt struct {
	srtt, rttvar float64
	has          bool
	samples      int
	reserve      float64
}

const (
	amAlpha, amBeta                       = 0.125, 0.25
	amReserveMin, amReserveMax, amDecay   = 40.0, 600.0, 10.0
	amKMin, amLeadMaxPolls, amWarmPings   = 1.0, 4.0, 3
	amountQ, amountMPrior, amountMMin     = 0.9, 0.25, 0.1
	amountMMax, amountMustMult, amountFlr = 1.0, 2.0, 0.3
	amountMinObs                          = 8
	bigQ, bigShare, bigPricePrior         = 0.8, 0.85, 0.55
	reserveBootTicksV2, reserveMaxFracV2  = 6, 0.20
	contestFrac, contestUndercut          = 0.4, 0.03
	contestBehind, contestMinRivals       = 0.05, 2
	abTopQuality                          = 0.9
)

func (d *deadlineRtt) seed(rtt float64) {
	if d.samples == 0 && rtt > 0 {
		if !d.has {
			d.srtt, d.rttvar, d.has = rtt, rtt/2, true
		} else {
			d.srtt = math.Min(d.srtt, rtt)
		}
	}
}

func (d *deadlineRtt) onBid(dur float64, expired bool) {
	if dur > 0 {
		if d.samples == 0 {
			d.srtt, d.rttvar, d.has = dur, dur/2, true
		} else {
			d.rttvar = (1-amBeta)*d.rttvar + amBeta*math.Abs(d.srtt-dur)
			d.srtt = (1-amAlpha)*d.srtt + amAlpha*dur
		}
		d.samples++
	}
	if expired {
		d.reserve = math.Min(amReserveMax, d.reserve*2)
	} else {
		d.reserve = math.Max(amReserveMin, d.reserve-amDecay)
	}
}

// sendLeadMs (auction.py _send_lead_ms): how long before the server deadline the snipe leaves. k = am_k_min
// (their desperation d is 0 without adaptive_budget); the warm pings seed the estimator before the first bid.
func (a *auction) sendLeadMs(roundEnds, now float64) float64 {
	base := a.p.RTTMs + a.p.SnipeMarginMs
	if !a.p.AdaptiveMargin {
		return base
	}
	if roundEnds-a.serverNow(now) > 1500 {
		a.dr.seed(a.p.RTTMs) // ping_bid(3): three GETs on the bid connection
	}
	if !a.dr.has {
		return base
	}
	lead := a.dr.srtt + amKMin*a.dr.rttvar + a.dr.reserve
	if a.dr.samples == 0 {
		lead = math.Max(lead, base)
	}
	poll := float64(a.w.set.PollIntervalMs)
	if poll == 0 {
		poll = 250
	}
	return math.Max(a.p.SnipeMinLeadMs, math.Min(amLeadMaxPolls*poll, lead))
}

func (a *auction) serverNow(now float64) float64 { return now - a.serverOffsetAt(now) }

// serverOffsetAt: clock_sync_v2 prediction when there is one, else the old estimate.
func (a *auction) serverOffsetAt(now float64) float64 {
	if a.p.ClockSyncV2 {
		if o, ok := a.clock.predict(now); ok {
			return o
		}
	}
	return a.serverOffset()
}

// sendAt: the local time of the snipe for a server send time (_sleep_until_server, re-read while waiting).
func (a *auction) sendAt(sendSrv, now float64) int64 {
	t := sendSrv + a.serverOffsetAt(now)
	if a.p.ClockDriftV3 && a.p.ClockSyncV2 {
		t -= a.clock.uncertainty(now)
	}
	return int64(t)
}

// bargainPlan (auction.py _bargain_plan, non-adaptive budget): bid minBid, raise to high + 1 at the deadline,
// up to a small cap. Only while we hold no store.
func (a *auction) bargainPlan(rid, sid, endsAt, free, balance int64, ratio float64) *roundPlan {
	base := float64(free) * math.Min(0.85, a.p.FirstStoreBudgetShare)
	capv := int64(base * a.p.BargainFrac * math.Min(1, ratio))
	capv = min(capv, balance)
	mb := a.minBid()
	if capv < mb {
		return nil
	}
	a.rep["bargain_plans"]++
	return &roundPlan{round: rid, store: sid, endsAt: endsAt, cap: capv, amount: mb, bargain: true}
}

// ------------------------------------------------------------------ big-store budget (fix-meci15)

func (a *auction) isBig(sid int64) bool {
	st := a.w.stores[sid]
	return st != nil && (len(st.zones) >= 2 || a.consensusScore(sid) >= bigQ)
}

func (a *auction) expectedBigPrice(b0 int64) int64 {
	frac := bigPricePrior
	if len(a.bigPrices) >= 2 {
		xs := append([]float64(nil), a.bigPrices...)
		sort.Float64s(xs)
		frac = xs[len(xs)/2]
	}
	return int64(frac * float64(b0))
}

// bigStoreCap (_big_store_cap): ok=false = no rule; big=true = the store is a top store.
func (a *auction) bigStoreCap(sid int64, need int, free, b0, cashCap int64) (capv int64, big, ok bool) {
	for _, x := range a.w.myStoreIDs() {
		if a.isBig(x) {
			return 0, false, false
		}
	}
	if a.isBig(sid) {
		return max(cashCap, int64(float64(free)*bigShare)), true, true
	}
	if need < 2 {
		return 0, false, false
	}
	left := false
	for x := range a.pendingStores(sid) {
		if a.isBig(x) {
			left = true
			break
		}
	}
	if !left {
		return 0, false, false
	}
	keep := a.expectedBigPrice(b0)
	if float64(keep) > float64(free)*bigShare {
		return 0, false, false
	}
	return min(cashCap, max(0, free-keep)), false, true
}

func (a *auction) recordBigPrice(sid, price int64, winner string) {
	b0 := a.w.set.StartingBalance
	if b0 <= 0 || price <= 0 || winner == "" || !a.isBig(sid) {
		return
	}
	a.bigPrices = append(a.bigPrices, float64(price)/float64(b0))
	if len(a.bigPrices) > 50 {
		a.bigPrices = a.bigPrices[len(a.bigPrices)-50:]
	}
}

// ------------------------------------------------------------------ amount v2 (fix-meci15)

type histPt struct {
	recv   float64
	high   int64
	leader string
}

func (a *auction) seenWindowMs() float64 {
	poll := float64(a.w.set.PollIntervalMs)
	if poll == 0 {
		poll = 250
	}
	return poll + a.p.SnipeMinLeadMs
}

func (a *auction) amountMargin() float64 {
	m := amountMPrior
	if len(a.lateJumps) >= amountMinObs {
		xs := append([]float64(nil), a.lateJumps...)
		sort.Float64s(xs)
		m = xs[min(len(xs)-1, int(amountQ*float64(len(xs)-1)))]
	}
	return math.Max(amountMMin, math.Min(amountMMax, m))
}

func (a *auction) recordJump(rid, endsAt, final int64, winner string, now float64) {
	hist := a.roundHist[rid]
	delete(a.roundHist, rid)
	if final <= 0 || winner == "" || winner == a.w.me {
		return
	}
	cut := float64(endsAt) + a.serverOffsetAt(now) - a.seenWindowMs()
	var seen int64
	for _, h := range hist {
		if h.recv <= cut && h.leader != a.w.me && h.high > seen {
			seen = h.high
		}
	}
	if seen > 0 {
		a.lateJumps = append(a.lateJumps, math.Max(0, float64(final)/float64(seen)-1))
		if len(a.lateJumps) > 200 {
			a.lateJumps = a.lateJumps[len(a.lateJumps)-200:]
		}
	}
}

func (a *auction) snipeAmount(pl *roundPlan, high int64) int64 {
	inc := a.p.BidIncrement
	var x int64
	if high > 0 {
		x = max(high+inc, int64(math.Ceil(float64(high)*(1+pl.m))))
	} else {
		x = max(a.minBid(), pl.floor)
	}
	x = max(x, pl.amount)
	if x > pl.cap && high+inc <= pl.cap {
		x = pl.cap
	}
	return x
}

// ------------------------------------------------------------------ pricing: rating_contest (fix-meci15)

func (pr *pricing) contestPrice(sid, p int64, avail int, u float64, t, end int64, ratings map[int64]float64) int64 {
	mine := map[int64]bool{}
	for _, x := range pr.w.myStoreIDs() {
		mine[x] = true
	}
	zones := pr.w.stores[sid].zones
	var rivals []int64
	crowded := 0
	for _, z := range zones {
		n := 0
		for _, m := range pr.w.zoneOwnedMembers(z) {
			if !mine[m] {
				rivals = append(rivals, m)
				n++
			}
		}
		crowded = max(crowded, n)
	}
	if len(rivals) == 0 {
		return p
	}
	avg, okAvg := 0.0, false
	for _, z := range zones {
		if v := pr.est.zoneAvg[z]; v != 0 && (!okAvg || v < avg) {
			avg, okAvg = v, true
		}
	}
	if !okAvg {
		return p
	}
	rating := func(m int64) float64 {
		if r, ok := ratings[m]; ok {
			return r
		}
		return pr.w.stores[m].rating
	}
	ours := rating(sid)
	best := math.Inf(-1)
	for _, m := range rivals {
		best = math.Max(best, rating(m))
	}
	const rmax = 5.0
	capv, has := 0.0, false
	if float64(t) < contestFrac*float64(max(1, end)) && crowded >= contestMinRivals && ours < rmax-1e-6 {
		capv, has = avg*(1-contestUndercut), true
	}
	if ours < best-contestBehind && (!has || avg < capv) {
		capv, has = avg, true
	}
	if !has {
		return p
	}
	q := int64(math.Max(capv, u*pr.p.PriceFloorMarkup))
	if q >= p {
		return p
	}
	if pr.est.willingFor(sid, float64(q), pr.w.tick+1, ratings) > avail {
		fit, ok := pr.priceForVolumeMax(sid, avail, ratings)
		if !ok {
			return p
		}
		q = max(q, fit)
	}
	if q >= p {
		return p
	}
	return q
}
