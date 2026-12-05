package spice

import (
	"testing"

	"hackitall/bot/internal/core"
)

func TestSlot1BudgetGuardPreventsStore1Overpay(t *testing.T) {
	// Finals40-like auction: 40 stores, 20 houses, max 2 stores each -> g = 40 - 1 - 38 = 1.
	// Without Slot1BudgetGuard, g >= k-1 skipped FirstStoreBudgetFrac and allowed spending ~85k on store #1.
	// With Slot1BudgetGuard, store #1 is capped at FirstStoreBudgetFrac (0.50) of spendable cash.
	o := &core.Obs{
		Phase:   core.Auction,
		Me:      "us",
		Balance: 100000,
		Set:     core.Settings{MaxStores: 2, MinBid: 1, RoundSeconds: 10, StartingBalance: 100000},
		Suppliers: []core.Supplier{
			{ID: 1, Price: 15, Capacity: 5000},
		},
		Zones: []core.Zone{
			{ID: 1, Population: 1000},
		},
	}
	for i := int64(1); i <= 40; i++ {
		z := []int64{1}
		if i == 1 {
			o.Stores = append(o.Stores, core.Store{ID: i, Shelf: 1000, Zones: z, ZonesKnown: true, Rating: 3})
		} else {
			o.Stores = append(o.Stores, core.Store{ID: i, Shelf: 300, Zones: z, ZonesKnown: true, Rating: 3})
		}
		o.Zones[0].Stores = append(o.Zones[0].Stores, i)
	}
	o.Teams = append(o.Teams, core.Team{Name: "us", Balance: 100000})
	for i := 1; i <= 19; i++ {
		o.Teams = append(o.Teams, core.Team{Name: "r" + string(rune('a'+i)), Balance: 100000})
	}
	o.Open = []core.Round{{ID: 1, StoreID: 1, HighBid: 0, EndsAtMs: 10000}}

	sOn := mustNew(t, "")
	ix := newIndex(o)
	vOn := sOn.auctionView(o, ix)
	_, availOn := sOn.v2Worth(o, ix, &vOn, &o.Stores[0])

	sOff := mustNew(t, `{"slot1BudgetGuard": false}`)
	vOff := sOff.auctionView(o, ix)
	_, availOff := sOff.v2Worth(o, ix, &vOff, &o.Stores[0])

	if availOn >= 55000 {
		t.Fatalf("Slot1BudgetGuard should cap store #1 near 50%% of spendable cash, got %.0f", availOn)
	}
	if availOff <= availOn+20000 {
		t.Fatalf("without Slot1BudgetGuard avail should be much higher: on=%.0f off=%.0f", availOn, availOff)
	}
}

func TestHighPenGuardProtectsLowCashTick0(t *testing.T) {
	// Low post-auction cash (< 30% of starting balance) with unmeasured penalty at tick 0 must trigger
	// partial short protection so a queued contract cannot bankrupt us if cancel penalty is 100%.
	o := world()
	o.Tick = 0
	o.Balance = 15000
	o.Set.StartingBalance = 100000
	o.Set.MaxContractDur = 50
	o.Set.PlayingTicks = 200
	own(o, 1, 0, 1_000_000, 2, 3)

	s := mustNew(t, "")
	acts, _ := s.Act(o)
	var spend int64
	for _, a := range kinds(acts, core.Sign) {
		if a.Tag == penProbeTag {
			continue
		}
		if a.Dur > shortMax {
			t.Fatalf("HighPenGuard low-cash tick 0 must cap duration to <= %d, got %+v", shortMax, a)
		}
		spend += a.Price * int64(a.Qty) * int64(a.Dur)
	}
	if spend > 9000 {
		t.Fatalf("HighPenGuard low-cash tick 0 spent %d out of 15000 (must keep reserve)", spend)
	}
}
