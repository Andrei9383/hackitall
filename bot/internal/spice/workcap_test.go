package spice

import (
	"fmt"
	"testing"

	"hackitall/bot/internal/core"
)

// Card #80: what every auction path leaves for the first contracts. For each path the cap of a bid is checked
// against the cash it must keep (free = balance - committed; wc = model.workingCapital, 3 ticks of flow on a
// neutral store):
//
//	never-DNQ panic (desperate, no store yet)        keeps min(wc, free/2)
//	end of the sale with no store (v2 end window)     keeps wc
//	normal bid, first store (v2 / legacy, any rule)   keeps wc x (holding+1) (plus the next slot's reserve)
//	second store                                      keeps wc x 2
//
// richest-rival+1, MaxBid and the free-slot minimum only lower a cap. Across cash levels, stores on sale and
// every parameter set the team ships (default, v2 off, guard rules off), no cap leaves less than its floor.
func TestAuctionPathsLeaveWorkingCapital(t *testing.T) {
	sets := map[string]string{"default": "", "v2off": v2Off, "slot1off": `{"slot1BudgetGuard": false}`}
	minLeft := map[string]float64{}
	for name, params := range sets {
		for _, owned := range []int{0, 1} {
			for _, scene := range []string{"calm", "last", "richRival"} {
				for _, bal := range []int64{100_000, 60_000, 30_000, 15_000, 8_000} {
					for onSale := int64(2); onSale <= 10; onSale++ {
						s := mustNew(t, params)
						o := saleWorld(onSale)
						o.Balance, o.Teams[0].Balance = bal, bal
						if owned == 1 {
							sold(o, 1, "us", 0)
						}
						switch scene {
						case "last": // every other store is gone: the last chance of the sale
							for id := int64(2); id <= 10; id++ {
								if id != onSale && o.Stores[id-1].Owner == "" {
									o.Closed = append(o.Closed, core.Round{ID: 100 + id, StoreID: id})
									o.Stores[id-1].Owner = "x" // closed to nobody / someone outside the standings
								}
							}
						case "richRival": // a rival with a free slot holds more cash than we do
							team(o, "r1").Balance = 1_000_000
						}
						ix := newIndex(o)
						v := s.auctionView(o, ix)
						c := s.bidCap(o, ix, &v, &o.Open[0])
						free := o.Balance - v.committed
						left := free - c
						var floor int64
						path := "normal"
						switch {
						case v.desperate:
							path = "desperate"
							floor = minI64(v.wc, free/2)
						case v.holding == 0:
							floor = v.wc
						default:
							floor = v.wc * int64(v.holding+1)
						}
						if floor > free {
							floor = free // nothing to spend: the cap must be 0
						}
						key := fmt.Sprintf("%s/%s/held%d", name, path, owned)
						r := float64(left) / float64(maxI64(v.wc, 1))
						if old, ok := minLeft[key]; !ok || r < old {
							minLeft[key] = r
						}
						if c > 0 && left < floor {
							t.Errorf("%s %s owned=%d bal=%d store=%d: cap %d leaves %d < floor %d (wc %d)",
								name, scene, owned, bal, onSale, c, left, floor, v.wc)
						}
					}
				}
			}
		}
	}
	for k, r := range minLeft {
		t.Logf("%-28s worst leftover = %.2f x wc (test world wc = %d)", k, r, mustNew(t, "").m.workingCapital(newIndex(saleWorld(2))))
	}
}
