package vanillagpt

import (
	"testing"

	"hackitall/bot/internal/core"
)

// Card #13 acceptance: the bot bids in an auction Obs, and signs a contract
// and sets a price in a PLAYING Obs. Added by the integrator, not by the
// author model: it only checks the bot acts, not how well.

func acceptanceWorld() core.Obs {
	return core.Obs{
		Me:      "us",
		Balance: 100_000,
		Set:     core.Settings{StartingBalance: 100_000, PlayingTicks: 50, MaxStores: 2, BidCooldownMs: 500, MinBid: 1, MaxBid: 1_000_000},
		Zones: []core.Zone{
			{ID: 1, Name: "A", Population: 300, Stores: []int64{10, 11}},
			{ID: 2, Name: "B", Population: 200, Stores: []int64{11, 12}},
		},
		Stores: []core.Store{
			{ID: 10, Shelf: 200, Zones: []int64{1}, ZonesKnown: true, Rating: 3, PublicPrice: -1},
			{ID: 11, Shelf: 200, Zones: []int64{1, 2}, ZonesKnown: true, Rating: 3, PublicPrice: -1},
			{ID: 12, Shelf: 200, Zones: []int64{2}, ZonesKnown: true, Rating: 3, PublicPrice: -1},
		},
		Suppliers: []core.Supplier{
			{ID: 100, Price: 18, Capacity: 500, Queued: -1},
			{ID: 101, Price: 22, Capacity: 500, Queued: -1},
		},
	}
}

func TestAcceptanceBidsInAuction(t *testing.T) {
	house := newHouse(t)
	o := acceptanceWorld()
	o.Why, o.Phase, o.NowMs = core.WhyAuction, core.Auction, 1_000_000
	o.Open = []core.Round{{ID: 7, StoreID: 11, HighBid: 100, Leader: "them", EndsAtMs: 1_008_000, Open: true}}

	// It may bid now or ask to be woken before the round closes; follow timers until it bids.
	var bid *core.Action
	for i := 0; i < 20 && bid == nil; i++ {
		acts, wake := house.Act(&o)
		for j := range acts {
			if acts[j].Kind == core.Bid {
				bid = &acts[j]
			}
		}
		if bid != nil {
			break
		}
		if wake <= o.NowMs || wake >= o.Open[0].EndsAtMs {
			t.Fatalf("no bid and no timer before the round closes (wake %d)", wake)
		}
		o.NowMs, o.Why = wake, core.WhyTimer
	}
	if bid == nil {
		t.Fatal("never bid in the auction")
	}
	if bid.Round != 7 || bid.Amount <= 100 || bid.Amount > o.Balance {
		t.Fatalf("want a legal bid above 100 on round 7, got %+v", *bid)
	}
}

func TestAcceptanceSignsAndPricesInPlaying(t *testing.T) {
	house := newHouse(t)
	o := acceptanceWorld()
	o.Stores[1].Owner = "us"
	o.Stores[0].Owner = "them"
	o.Why, o.Phase, o.Tick = core.WhyTick, core.Playing, 0
	o.Set.MaxContractDur = 10
	o.Mine = []core.MyStore{{ID: 11, Stock: 0, Shelf: 200, Rating: 3, Price: -1}}

	acts, _ := house.Act(&o)
	var priced, signed bool
	for _, a := range acts {
		switch a.Kind {
		case core.SetPrice:
			priced = priced || (a.Store == 11 && a.Price > 0)
		case core.Sign:
			signed = signed || (a.Store == 11 && a.Qty > 0 && a.Price > 0 && a.Dur >= 1)
		}
	}
	if !priced || !signed {
		t.Fatalf("want a price and a contract for store 11, got %+v", acts)
	}
}
