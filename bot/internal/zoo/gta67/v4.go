package gta67

import (
	"math"
	"sort"

	"hackitall/bot/internal/core"
)

// ---- 70e0c2c (card #145): adaptive supply, the leaderboard dial ----

// stockShare (spice.go:451-457): the share of cash one tick of ordering may prepay.
func (s *Strategy) stockShare() float64 {
	if s.p.SupCashAdapt && s.cashFrac > 0 {
		return s.cashFrac
	}
	return s.p.CashForStock
}

// chasePrice (pricing.go:50-56): in chase mode the default-branch price is cut, never near cost. The other branches
// of setPriceRule do not read p, so cutting it before the call is the same.
func (s *Strategy) chasePrice(p float64, e econ) float64 {
	if s.posMode != 1 {
		return p
	}
	cut := s.p.PosChaseCut
	if cut <= 0 {
		cut = 0.04
	}
	return math.Max(e.cEff*1.05, p*(1-cut))
}

// bufferFor (supply.go:43-62): TargetBuffer x the store's thermostat x the leaderboard mode; flags a stockout.
func (s *Strategy) bufferFor(sup *supplyTick, st core.MyStore, t int64) float64 {
	buf := s.p.TargetBuffer
	if st.Stock == 0 && t > 3 {
		sup.stockout = true
	}
	if s.p.SupBufferAdapt {
		if s.bufMult == nil {
			s.bufMult = map[int64]float64{}
		}
		m := adaptBufMult(s.bufMult[st.ID], st.Stock, st.Shelf, t)
		s.bufMult[st.ID] = m
		buf *= m
	}
	switch s.posMode {
	case 1:
		buf *= 1.2
	case -1:
		buf *= 0.85
	}
	return buf
}

// adaptBufMult (supply.go:290-303).
func adaptBufMult(m float64, inv, shelf int, t int64) float64 {
	if m <= 0 {
		m = 1
	}
	switch {
	case inv == 0 && t > 3:
		m *= 1.15
	case shelf > 0 && float64(inv) >= 0.8*float64(shelf):
		m *= 0.85
	}
	return math.Max(0.5, math.Min(2.5, m))
}

// adaptCashShare (supply.go:305-315).
func adaptCashShare(cur, base float64, starved bool) float64 {
	if cur <= 0 {
		cur = base
	}
	if starved {
		return math.Min(math.Min(0.95, 1.5*base), cur*1.1)
	}
	return math.Max(base, cur*0.97)
}

// standingMode (supply.go:317-343): +1 chase outside the top 3 and under 80 % of the 3rd; -1 safe in the top 3 and
// 15 % above the 4th; only after the first quarter of the game.
func standingMode(lb []core.Team, me string, t, T int64) int {
	if T <= 0 || t*4 < T || len(lb) < 4 {
		return 0
	}
	sorted := append([]core.Team(nil), lb...)
	sort.Slice(sorted, func(i, j int) bool { return sorted[i].Score > sorted[j].Score })
	rank := -1
	for i, e := range sorted {
		if e.Name == me {
			rank = i
		}
	}
	if rank < 0 {
		return 0
	}
	mine := float64(sorted[rank].Score)
	switch {
	case rank >= 3 && mine < 0.8*float64(sorted[2].Score):
		return 1
	case rank < 3 && mine >= 1.15*float64(sorted[3].Score):
		return -1
	}
	return 0
}
