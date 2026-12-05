package spice

import (
	"math"

	"hackitall/bot/internal/core"
)

// Whale flag (card #96): an offense switch, OFF by default (WhaleFlagFrac 0), meant to be turned on between rounds
// when round 1 shows rivals that walk away from a round once its early high is large (arena/whalewatch.py).
//
// Some LLM-written bots carry a "let the whale overpay" rule against the reference bot's early 30 % bid: zoo
// vanilla-gemini-v2/v3 skip a round whose visible high is >= 22 % of the starting balance while >= max(10,
// stores/2) stores are still to come, unless the store is a "mega" store. A visible bid of 30 % of the starting
// balance at round open, on a store we would pay that much for anyway, takes those bidders out of the round.
//
// The structural risk: a held flag makes us the round's leader, the leader cannot raise, so our hidden snipe does
// not fire, and a late sniper takes the store at flag + its jump where the snipe would have won. WhaleFlagMaxSnipe
// keeps the flag close to what we would snipe at (the window a late sniper can use stays narrow), and
// WhaleFlagStopOnLoss stops flagging once a flagged round is lost.

// whaleFlagAmount is the flag we would show on round r now, or 0 when no flag is due. cap is the round's bid cap
// and base the smallest valid bid.
func (s *Spice) whaleFlagAmount(o *core.Obs, ix *index, v *auctionView, r *core.Round, b *bidState, base, cap int64) int64 {
	if s.p.WhaleFlagFrac <= 0 || b.flagged || v.desperate || (s.p.WhaleFlagStopOnLoss && s.flagLost > 0) {
		return 0
	}
	if v.ri.known && v.ri.slots == 0 {
		return 0 // nobody else can buy: the minimum wins
	}
	start := o.Set.StartingBalance
	if start <= 0 {
		start = 100_000
	}
	flag := int64(math.Ceil(s.p.WhaleFlagFrac * float64(start)))
	if v.toCome < max(10, len(o.Stores)/2) || r.HighBid >= flag || base > flag || flag > cap {
		return 0
	}
	if float64(cap) < s.p.WhaleFlagCapMult*float64(flag) {
		return 0
	}
	if st := ix.store[r.StoreID]; st != nil && s.p.AuctionOptV2 {
		// The sealed snipe we would send instead (report: snipe / flag on the rounds a flag is due).
		snipe := float64(s.v2Best(o, ix, v, r, st, base, cap))
		ratio := snipe / float64(flag)
		s.rep["whale_due"]++
		s.rep["whale_due_snipe_ratio_sum"] += ratio
		switch {
		case ratio < 0.85:
			s.rep["whale_due_snipe_below_085"]++
		case ratio > 1.15:
			s.rep["whale_due_snipe_above_115"]++
		}
		if s.p.WhaleFlagMaxSnipe > 0 && snipe > s.p.WhaleFlagMaxSnipe*float64(flag) {
			s.rep["whale_skip_snipe_high"]++
			return 0
		}
		if s.p.WhaleFlagMinSnipe > 0 && snipe < s.p.WhaleFlagMinSnipe*float64(flag) {
			s.rep["whale_skip_snipe_low"]++
			return 0
		}
	}
	return flag
}

// whaleFlagClosed counts the outcome of every flagged round that closed since the last call (report and
// WhaleFlagStopOnLoss).
func (s *Spice) whaleFlagClosed(o *core.Obs) {
	if s.p.WhaleFlagFrac <= 0 {
		return
	}
	for i := range o.Closed {
		r := &o.Closed[i]
		b := s.bids[r.ID]
		if b == nil || !b.flagged || b.flagDone {
			continue
		}
		b.flagDone = true
		switch {
		case r.Winner == o.Me && o.Me != "":
			s.rep["whale_flag_won"]++
			if !b.flagFollowed {
				s.rep["whale_flag_won_at_flag"]++ // nobody answered the flag: we paid the flag
			}
		case b.flagFollowed:
			s.rep["whale_flag_lost_after_snipe"]++ // outbid early, our snipe fired and lost
			s.flagLost++
		default:
			s.rep["whale_flag_lost_held"]++ // outbid after our snipe time while the flag led: the structural risk
			s.flagLost++
		}
	}
}
