package covaliu

import (
	"testing"

	"hackitall/bot/internal/core"
)

// Card #103: covaliu's HEAD c4d3c06 (2026-12-05 15:09 local). Numbers derived by hand from their code at c4d3c06:
// strat/auction.go DefaultAuctionOpts 113-125, BidAmountOpts 396-512 (HardScarce 399-408, token gate 497,
// alpha 510), orDef 651-656. Fixtures (auctionObs, ladder, jit) are covaliu_test.go's.

func amountP(t *testing.T, name, params string, o *core.Obs) int64 {
	t.Helper()
	b := newBot_(t, name, params)
	return b.br.bidAmount(b.view(o, o.Open[0]))
}

func TestDefaultsC4d3c06(t *testing.T) {
	p := newBot_(t, "covaliu", "").p
	if !p.NoTokenBid || !p.InferWeak {
		t.Errorf("covaliu: NoTokenBid %v InferWeak %v, want both on (f7e44c7, 418e9ed)", p.NoTokenBid, p.InferWeak)
	}
	if p.HardScarceK != 0 || p.TokenSecondOnly || p.TokenMinQ != 0 || p.EndKappa != 0 || p.NoLateSubmit || p.OpenOnly {
		t.Errorf("covaliu: an OFF knob is on: %+v", p)
	}
	if q := newBot_(t, "covaliu-13e4", "").p; q.NoTokenBid || q.InferWeak || !q.LiveWeak || !q.SplitOrders {
		t.Errorf("covaliu-13e4 must be the 13e49ff default: %+v", q)
	}
	// #89's variants stay on the 13e49ff base so their measurements still apply
	for _, name := range []string{"covaliu-open", "covaliu-zone"} {
		if q := newBot_(t, name, "").p; q.NoTokenBid || q.InferWeak {
			t.Errorf("%s moved off the 13e49ff base", name)
		}
	}
	for _, name := range []string{"covaliu-open2", "covaliu-hard", "covaliu-snipermax", "covaliu-opengreedy", "covaliu-twofast"} {
		if _, err := core.New(name, nil, 1); err != nil {
			t.Errorf("%s: %v", name, err)
		}
	}
}

func TestNoTokenByDefault(t *testing.T) {
	// plentiful 40-store ladder: store 34 (quant 0.825 < 0.84) was a 3,300 token at 13e49ff; now 0. The top store is
	// unchanged: 0.75 x 88,000 + jitter.
	if got := amount(t, "covaliu", auctionObs(40, ladder, 0, 34, rich)); got != 0 {
		t.Errorf("store 34: bid %d, want 0", got)
	}
	if got := amount(t, "covaliu", auctionObs(40, ladder, 0, 40, rich)); got != 66_000+jit {
		t.Errorf("store 40: bid %d, want 66,014", got)
	}
}

func TestTokenKnobs(t *testing.T) {
	// TokenSecondOnly: no token while we own nothing; after a win the second-slot token comes back
	// (0.75 x 0.05 x 21,986 = 824, as TestBidAmountAfterFirstWin).
	if got := amountP(t, "covaliu-13e4", `{"TokenSecondOnly":true}`, auctionObs(40, ladder, 0, 34, rich)); got != 0 {
		t.Errorf("TokenSecondOnly, no store: %d, want 0", got)
	}
	o := auctionObs(40, ladder, 0, 1, rich)
	o.Balance, o.Teams[0].Balance = 33_986, 33_986
	o.Stores[39].Owner = me
	o.Closed = append(o.Closed, core.Round{ID: 1040, StoreID: 40, Winner: me, PricePaid: 66_014})
	if got := amountP(t, "covaliu-13e4", `{"TokenSecondOnly":true}`, o); got != 824 {
		t.Errorf("TokenSecondOnly, one store: %d, want 824", got)
	}
	// TokenMinQ 0.5: store 1 (value 110, mean 305, q 0.36) gets nothing; store 34 (q 1.44) keeps its 3,300 token.
	if got := amountP(t, "covaliu-13e4", `{"TokenMinQ":0.5}`, auctionObs(40, ladder, 0, 1, rich)); got != 0 {
		t.Errorf("TokenMinQ store 1: %d, want 0", got)
	}
	if got := amountP(t, "covaliu-13e4", `{"TokenMinQ":0.5}`, auctionObs(40, ladder, 0, 34, rich)); got != 3_300 {
		t.Errorf("TokenMinQ store 34: %d, want 3,300", got)
	}
}

func TestHardScarce(t *testing.T) {
	flat := func(int) int { return 300 }
	// 30 stores, 20 teams x 2 = kappa 1.33 >= 1.2 -> hard profile: share clamp(0.5 x q=1) = 0.5 -> W = 44,000,
	// alpha 0.9 -> 39,600 + jitter. Default: 0.375 x 88,000 x 0.75 = 24,750 + jitter.
	if got := amount(t, "covaliu-hard", auctionObs(30, flat, 0, 1, rich)); got != 39_600+jit {
		t.Errorf("hard scarce: %d, want %d", got, 39_600+jit)
	}
	if got := amount(t, "covaliu", auctionObs(30, flat, 0, 1, rich)); got != 24_750+jit {
		t.Errorf("default scarce: %d, want %d", got, 24_750+jit)
	}
	// 40 stores: kappa 1.0 < 1.2 -> the knob does nothing (top store 66,014 as the default).
	if got := amount(t, "covaliu-hard", auctionObs(40, ladder, 0, 40, rich)); got != 66_000+jit {
		t.Errorf("hard, plentiful: %d", got)
	}
}
