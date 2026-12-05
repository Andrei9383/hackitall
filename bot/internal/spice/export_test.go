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
