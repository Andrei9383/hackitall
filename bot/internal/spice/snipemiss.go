package spice

// Card #137: what feeds the snipe failsafe (SnipeFailsafeN, effectiveSnipeLead / hiddenSnipeLead).

// snipeHit: the server accepted our bid (or said we already lead). Only a bid sent in its snipe window says our
// deadline timing works; with SnipeMissWindow 0, any accepted bid clears the misses (before card #137).
func (s *Spice) snipeHit(b *bidState) {
	if s.p.SnipeMissWindow <= 0 {
		s.snipeMisses = 0
		return
	}
	if b.snipe {
		s.snipeRecord(false)
	}
}

// snipeMiss: the round was over when our bid arrived (ROUND_EXPIRED, NO_OPEN_ROUND, ROUND_CLOSED).
func (s *Spice) snipeMiss() {
	if s.p.SnipeMissWindow <= 0 {
		s.snipeMisses++
		return
	}
	s.snipeRecord(true)
}

// snipeRecord keeps the last SnipeMissWindow snipe results; snipeMisses = the misses among them.
func (s *Spice) snipeRecord(miss bool) {
	s.snipeHist = append(s.snipeHist, miss)
	if n := len(s.snipeHist) - s.p.SnipeMissWindow; n > 0 {
		s.snipeHist = append(s.snipeHist[:0], s.snipeHist[n:]...)
	}
	s.snipeMisses = 0
	for _, m := range s.snipeHist {
		if m {
			s.snipeMisses++
		}
	}
}
