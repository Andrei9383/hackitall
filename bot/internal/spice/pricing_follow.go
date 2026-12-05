package spice

import (
	"math"
	"strings"

	"hackitall/bot/internal/core"
)

// Follower-aware rating value (card #77). The price search values the rating change of a candidate price
// with the rivals' average price rp held where it is. Against a rival that prices relative to the zone
// average (zoo warrior: (1 - u) x average; creeper/capholder through their rating controllers; every
// rating-aware bot partly), a cut below rp is answered: rp comes down too, and once it has, our price is as
// far above the average as before (u x V/q, V the rivals' units, q ours), with a lower margin. In follower
// zones the search therefore lets rp respond to the zone average its candidate price makes:
//
//	rp(p) = rp0 x (A(p) / A0)^beta,  V(p) = V0 x (1 - rp(p)/R) / (1 - rp0/R),
//	A(p)  = (V(p) rp(p) + own units x own price + q p) / (V(p) + own units + q)   (fixed point),
//
// A0 the zone average at the price in force p0. beta = 1 is the card's steady state (the relative premium
// does not depend on our level, only on the unit split); beta = 0 is the old search. FollowGainCut instead
// (the card's cheap variant) discounts positive price terms in follower zones.

// followZ is the per-zone part of a zview.
type followZ struct {
	follow bool    // a follower zone
	beta   float64 // follow elasticity used in the search (0 = rp fixed)
	a0     float64 // the zone average at the price in force (with rp0 and our units at p0)
}

// followS is the per-search part of a search.
type followS struct {
	gainCut float64
}

// followSetup marks the follower zones of a search and their reference averages.
func (s *Spice) followSetup(sr *search, ix *index, id int64) {
	if s.p.FollowMode == 0 || sr.r <= 0 {
		return
	}
	sr.gainCut = s.p.FollowGainCut
	t := s.m.track(id)
	p0 := float64(t.lastSell)
	if p0 <= 0 || p0 >= sr.r {
		p0 = sr.ref
	}
	if p0 <= 0 || p0 >= sr.r {
		p0 = sr.rivalAvg
	}
	for i := range sr.zones {
		z := &sr.zones[i]
		if z.rivalVol <= 0 {
			continue
		}
		var beta float64
		switch s.p.FollowMode {
		case 1:
			beta = s.p.FollowBeta
		case 2:
			b, ok := s.measuredBeta(id, z.zone)
			if !ok || b < s.p.FollowMinBeta {
				continue
			}
			beta = math.Min(b, s.p.FollowBeta)
		case 3:
			// EXPERIMENT ONLY (upper bound of any detection): followers known by the zoo house name; beta is
			// FollowBeta x their rating share among the zone's rivals. Never in a submitted params file.
			sh := s.oracleFollowShare(ix, id, z.zone)
			if sh <= 0 {
				continue
			}
			beta = s.p.FollowBeta * sh
		}
		z.follow, z.beta = true, beta
		rp := sr.rivalAvg
		if z.rivalPrice > 0 {
			rp = z.rivalPrice
		}
		q0 := float64(core.JavaRound(float64(z.pool) * math.Max(0, 1-p0/sr.r)))
		if den := z.rivalVol + z.ownVol + q0; den > 0 && rp > 0 {
			z.a0 = (z.rivalVol*rp + z.ownVol*z.ownPrice + q0*p0) / den
		}
	}
}

// zoneAvg is the zone's sales-weighted average price when we sell q units at p (rp the rivals' average as
// estimated now): with rp fixed, or in a follower zone with rp and the rivals' units responding (fixed point).
func (sr *search) zoneAvg(z *zview, rp, q, p float64) float64 {
	fixed := (z.rivalVol*rp + z.ownVol*z.ownPrice + q*p) / (z.rivalVol + z.ownVol + q)
	if z.beta <= 0 || z.a0 <= 0 || rp <= 0 || sr.r <= 0 || z.rivalVol <= 0 {
		return fixed
	}
	base := math.Max(0.02, 1-rp/sr.r)
	f := func(a float64) float64 { // the average the rivals' response to average a gives, minus a
		ratio := a / z.a0
		if z.beta != 1 {
			ratio = math.Pow(ratio, z.beta)
		}
		rpk := math.Min(rp*ratio, sr.r)
		vk := z.rivalVol * math.Max(0.02, 1-rpk/sr.r) / base
		return (vk*rpk+z.ownVol*z.ownPrice+q*p)/(vk+z.ownVol+q) - a
	}
	// f falls with a (slope above -1, below 0): secant steps from the fixed-rp average.
	a0, f0 := fixed, f(fixed)
	a1 := a0 + f0
	f1 := f(a1)
	for k := 0; k < 10 && math.Abs(f1) > 1e-9*a1 && f1 != f0; k++ {
		a2 := a1 - f1*(a1-a0)/(f1-f0)
		if a2 <= 0 || math.IsNaN(a2) {
			break
		}
		a0, f0 = a1, f1
		a1, f1 = a2, f(a2)
	}
	if a1 <= 0 || math.IsNaN(a1) {
		return fixed
	}
	return a1
}

// followTerm is the credited part of one zone's price term (FollowGainCut on gains in follower zones).
func (sr *search) followTerm(z *zview, term float64) float64 {
	if z.follow && term > 0 && sr.gainCut > 0 {
		return term * (1 - sr.gainCut)
	}
	return term
}

// measuredBeta is the follow elasticity measured for the rivals of one of our stores in a zone (mode 2).
func (s *Spice) measuredBeta(id, zone int64) (float64, bool) {
	return 0, false
}

// oracleFollowShare (mode 3, experiment only): the rating share, among the zone's other houses' stores, of
// those owned by a zoo follower (warrior, creeper, capholder: they price relative to the zone average).
func (s *Spice) oracleFollowShare(ix *index, id, zone int64) float64 {
	zn := ix.zone[zone]
	if zn == nil {
		return 0
	}
	tot, fol := 0.0, 0.0
	for _, sid := range zn.Stores {
		st := ix.store[sid]
		if sid == id || st == nil || st.Owner == "" || st.Owner == ix.o.Me || ix.isMine(sid) {
			continue
		}
		tot += st.Rating
		for _, pre := range []string{"warrior", "creeper", "capholder"} {
			if strings.HasPrefix(st.Owner, pre) {
				fol += st.Rating
				break
			}
		}
	}
	if tot <= 0 {
		return 0
	}
	return fol / tot
}
