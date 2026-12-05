package spice

import "hackitall/bot/internal/core"

// AuctionReserveForTest (card #80) returns, for spice with default params seeing o: the working-capital
// reserve wc of the auction (model.workingCapital) and whether the never-DNQ panic (desperate) is on.
func AuctionReserveForTest(st core.Strategy, o *core.Obs) (wc int64, desperate bool) {
	s, ok := st.(*Spice)
	if !ok {
		return 0, false
	}
	ix := newIndex(o)
	v := s.auctionView(o, ix)
	return v.wc, v.desperate
}

// LadderFitForTest (card #113): the room fit of rivalCond 2 (log price = a + b log customers) over the rivals' wins
// digested so far (without the uncontested ones when LadderFitFloor > 0), the number of wins digested, and the
// room's median price per customer (auction v2's).
func LadderFitForTest(st core.Strategy) (a, b float64, ok bool, wins int, roomPPC float64) {
	s, isSpice := st.(*Spice)
	if !isSpice || s.ld == nil {
		return 0, 0, false, 0, 0
	}
	f := s.ld.stats(s.p.LadderFitFloor)
	if s.p.LadderFitFloor > 0 {
		f2 := *f
		f2.fitA, f2.fitB, f2.fitOK = f.robA, f.robB, f.robOK
		f = &f2
	}
	if s.gd != nil && s.gd.v2 != nil {
		roomPPC = median(s.gd.v2.room)
	}
	return f.fitA, f.fitB, f.fitOK, len(s.ld.wins), roomPPC
}
