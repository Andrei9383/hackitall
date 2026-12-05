package spice

import (
	"encoding/json"
	"os"
	"reflect"
	"strings"
	"testing"

	"hackitall/bot/internal/core"
)

// saleWorld: zones A (400 people), B (300), C (300). Stores 1 (A+B) and 2 (B+C) serve two zones, 3-6 serve A,
// 7-10 serve C. Houses us, r1, r2, r3 with 100k each, two stores at most. The round of store onSale is open
// with 10 s to go.
func saleWorld(onSale int64) *core.Obs {
	o := world()
	o.Phase, o.Why = core.Auction, core.WhyAuction
	o.Zones = []core.Zone{
		{ID: 1, Name: "A", Population: 400, Stores: []int64{1, 3, 4, 5, 6}},
		{ID: 2, Name: "B", Population: 300, Stores: []int64{1, 2}},
		{ID: 3, Name: "C", Population: 300, Stores: []int64{2, 7, 8, 9, 10}},
	}
	o.Stores = nil
	for id := int64(1); id <= 10; id++ {
		zs := []int64{1}
		switch {
		case id == 1:
			zs = []int64{1, 2}
		case id == 2:
			zs = []int64{2, 3}
		case id >= 7:
			zs = []int64{3}
		}
		o.Stores = append(o.Stores, core.Store{ID: id, Name: "s", Shelf: 300, Zones: zs, ZonesKnown: true,
			Rating: 3, PublicPrice: -1})
	}
	o.Open = []core.Round{{ID: 100 + onSale, StoreID: onSale, EndsAtMs: o.NowMs + 10_000, Open: true}}
	return o
}

// sold closes the round of a store: to a house (its store count and cash follow) or to nobody ("").
func sold(o *core.Obs, store int64, to string, price int64) {
	o.Closed = append(o.Closed, core.Round{ID: 100 + store, StoreID: store, HighBid: price, Leader: to, Winner: to,
		PricePaid: price})
	if to == "" {
		return
	}
	o.Stores[store-1].Owner = to
	for i := range o.Teams {
		if o.Teams[i].Name == to {
			o.Teams[i].Stores++
			o.Teams[i].Balance -= price
			if to == o.Me {
				o.Balance -= price
			}
		}
	}
}

func team(o *core.Obs, name string) *core.Team {
	for i := range o.Teams {
		if o.Teams[i].Name == name {
			return &o.Teams[i]
		}
	}
	return nil
}

func lead(o *core.Obs, name string, bid int64) {
	o.Open[0].Leader, o.Open[0].HighBid = name, bid
}

const (
	rule1 = `{"guardSlotPanic": true, "guardFailsafeRounds": 3}`
	rule2 = `{"guardDiscipline": true}`
	rule3 = `{"guardRoomPrice": true}`
)

// mustGuard: a spice with params on top of bot/params/guard-off.json and auction-v2-off.json, so that each rule
// is tested alone and mustGuard(t, "") is the bot without any guard rule (main before card #57 turned rules 1 and
// 3 on) and without the auction v2 of card #60.
func mustGuard(t *testing.T, params string) *Spice {
	t.Helper()
	m := readParamsMap(t, "../../params/guard-off.json")
	for k, v := range readParamsMap(t, "../../params/auction-v2-off.json") { // card #60: the guard rules alone
		m[k] = v
	}
	if params != "" {
		var extra map[string]any
		if err := json.Unmarshal([]byte(params), &extra); err != nil {
			t.Fatal(err)
		}
		for k, v := range extra {
			m[k] = v
		}
	}
	raw, err := json.Marshal(m)
	if err != nil {
		t.Fatal(err)
	}
	return mustNew(t, string(raw))
}

func readParamsMap(t *testing.T, path string) map[string]any {
	t.Helper()
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var m map[string]any
	if err := json.Unmarshal(raw, &m); err != nil {
		t.Fatalf("%s: %v", path, err)
	}
	return m
}

func parseFile(t *testing.T, path string) Params {
	t.Helper()
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	p, err := ParseParams(raw)
	if err != nil {
		t.Fatalf("%s: %v", path, err)
	}
	return p
}

// Card #61: rules 1, 2 and 3 are on by default (= guard2.json); guard-r13.json pins the defaults of card #57
// (rules 1 and 3, rule 2 and its switches off); guard-off.json is the rollback (every rule off = the defaults
// before #57); the other files pin every guard key, so they keep their meaning whatever the defaults are.
func TestGuardDefaults(t *testing.T) {
	p := DefaultParams()
	if !p.GuardSlotPanic || p.GuardSlotMargin != 2 || p.GuardFailsafeRounds != 3 || !p.GuardDiscipline ||
		p.GuardWantTol != 0.1 || p.GuardDisciplineSlack != 1 || !p.GuardRoomPrice || p.GuardMu != 0.1 ||
		p.GuardAlphaMax != 0.8 || p.GuardCompTol != 0.25 || !p.GuardReach || p.GuardHeldStrict ||
		p.GuardEndReserve != 5 || p.GuardLossLimit != 0 {
		t.Fatalf("defaults: rules 1, 2 and 3 on (guard2.json): %+v", p)
	}
	if g2 := parseFile(t, "../../params/guard2.json"); !reflect.DeepEqual(g2, p) {
		t.Fatalf("DefaultParams() differs from guard2.json: %+v", g2)
	}
	// guard-r13.json = the defaults of card #57 (main before #61).
	r13 := parseFile(t, "../../params/guard-r13.json")
	old := p
	old.GuardDiscipline, old.GuardDisciplineSlack, old.GuardReach, old.GuardEndReserve = false, 0, false, 0
	if !reflect.DeepEqual(r13, old) {
		t.Fatalf("guard-r13.json is not the two-rule set (rules 1 and 3): %+v", r13)
	}
	off := parseFile(t, "../../params/guard-off.json")
	before := old
	before.GuardSlotPanic, before.GuardFailsafeRounds, before.GuardRoomPrice = false, 0, false
	if !reflect.DeepEqual(off, before) {
		t.Fatalf("guard-off.json is not the defaults with every guard rule off: %+v", off)
	}
	r3 := parseFile(t, "../../params/guard-r3.json")
	only3 := before
	only3.GuardRoomPrice = true
	if !reflect.DeepEqual(r3, only3) {
		t.Fatalf("guard-r3.json: rule 3 only: %+v", r3)
	}
	g := parseFile(t, "../../params/guard.json")
	all := p
	all.GuardEndReserve = 0
	if !reflect.DeepEqual(g, all) {
		t.Fatalf("guard.json: every rule on, no end reserve: %+v", g)
	}
	// Every guard file pins all the guard keys: its meaning does not depend on DefaultParams().
	keys := guardKeys()
	for _, name := range []string{"guard2.json", "guard-r13.json", "guard-off.json", "guard-r3.json", "guard.json"} {
		m := readParamsMap(t, "../../params/"+name)
		for _, k := range keys {
			if _, ok := m[k]; !ok {
				t.Errorf("%s does not pin %s", name, k)
			}
		}
	}
}

// guardKeys: the JSON names of every Guard* parameter.
func guardKeys() []string {
	var keys []string
	ty := reflect.TypeOf(Params{})
	for i := 0; i < ty.NumField(); i++ {
		if f := ty.Field(i); strings.HasPrefix(f.Name, "Guard") {
			keys = append(keys, f.Tag.Get("json"))
		}
	}
	return keys
}

// (a) filler/creeper game 17: four stores left (one on sale, three to come), no store yet, and the rivals
// have two free slots between them: two stores are guaranteed. Main panics (half the cash at once); the guard
// stays calm and puts the minimum bid on a round nobody has bid on.
func recordedA() *core.Obs {
	o := saleWorld(6)
	sold(o, 3, "r1", 30_000)
	sold(o, 4, "r1", 30_000)
	sold(o, 7, "r2", 30_000)
	sold(o, 8, "r2", 30_000)
	sold(o, 5, "", 0)
	sold(o, 9, "", 0)
	return o // left: 6 (open), 1, 2, 10; r3 has 2 free slots
}

func TestGuardSlotAwarePanicRecordedA(t *testing.T) {
	main := mustGuard(t, "")
	o := recordedA()
	ix := newIndex(o)
	if v := main.auctionView(o, ix); !v.desperate {
		t.Fatal("main: desperate expected with 3 chances left")
	}
	// Main (#47): no bid until the retry-safe desperate window, then its whole survival cap.
	acts, wake := main.Act(o)
	desp := o.Open[0].EndsAtMs - maxInt64(main.p.SnipeLeadMs, cooldownMs(o)+600)
	if len(kinds(acts, core.Bid)) != 0 || wake != desp {
		t.Fatalf("main: wait for the desperate window: %v wake %d", acts, wake)
	}
	o.NowMs = wake
	acts, _ = main.Act(o)
	if b := kinds(acts, core.Bid); len(b) != 1 || b[0].Amount < 30_000 {
		t.Fatalf("main panics with a large bid: %v", acts)
	}

	g := mustGuard(t, rule1)
	o = recordedA()
	ix = newIndex(o)
	if v := g.auctionView(o, ix); v.desperate {
		t.Fatal("guard: 4 stores left, rivals' free slots 2: not desperate")
	}
	acts, _ = g.Act(o)
	if b := kinds(acts, core.Bid); len(b) != 1 || b[0].Amount != 1 {
		t.Fatalf("guard failsafe: the minimum bid at once on a round nobody bid on: %v", acts)
	}
	if g.rep["aguard_calm"] != 1 || g.rep["aguard_failsafe"] != 1 {
		t.Fatalf("report: %v", g.rep)
	}

	// A rival already bid: no early bid; wait for the snipe, and never above the normal cap.
	g = mustGuard(t, rule1)
	o = recordedA()
	lead(o, "r3", 500)
	acts, wake = g.Act(o)
	if len(kinds(acts, core.Bid)) != 0 || wake != o.Open[0].EndsAtMs-g.p.SnipeLeadMs {
		t.Fatalf("guard with a rival bid: no bid until the snipe: %v wake %d", acts, wake)
	}
	o.NowMs = wake
	ix = newIndex(o)
	v := g.auctionView(o, ix)
	cap := g.bidCap(o, ix, &v, &o.Open[0])
	acts, _ = g.Act(o)
	if b := kinds(acts, core.Bid); len(b) != 1 || b[0].Amount > cap || cap > 30_000 {
		t.Fatalf("calm: normal cap %d, bids %v", cap, b)
	}
	// A rival above our normal cap: let it take the store (it uses one of its free slots).
	g = mustGuard(t, rule1)
	o = recordedA()
	lead(o, "r3", 30_000)
	o.NowMs = o.Open[0].EndsAtMs - 100
	if acts, _ := g.Act(o); len(kinds(acts, core.Bid)) != 0 {
		t.Fatalf("calm: no bid above the normal cap: %v", acts)
	}
}

func TestGuardPanicsWhenRivalsCanAbsorbEverything(t *testing.T) {
	g := mustGuard(t, rule1)
	o := recordedA()
	// r2 only bought one: free slots 3, stores left 4 -> S-F = 1 < margin 2.
	o.Stores[8-1].Owner = ""
	team(o, "r2").Stores--
	o.Closed[3].Winner, o.Closed[3].Leader = "", ""
	if v := g.auctionView(o, newIndex(o)); !v.desperate {
		t.Fatal("S-F = 1 below the margin: desperate")
	}
	// Standings unknown: fall back to main's rule.
	o = recordedA()
	for i := range o.Teams {
		o.Teams[i].Balance = 0
	}
	if v := g.auctionView(o, newIndex(o)); !v.desperate {
		t.Fatal("no balances: main's rule")
	}
}

func TestGuardFailsafeOnlyInTheLastRoundsWithoutStore(t *testing.T) {
	g := mustGuard(t, rule1)
	o := saleWorld(6) // nine stores to come: not the end of the sale
	acts, _ := g.Act(o)
	if len(kinds(acts, core.Bid)) != 0 {
		t.Fatalf("no failsafe bid early in the sale: %v", acts)
	}
	// Outbid after the failsafe bid: the normal snipe comes back.
	g = mustGuard(t, rule1)
	o = recordedA()
	acts, _ = g.Act(o)
	b := kinds(acts, core.Bid)
	o.Why, o.NowMs = core.WhyResults, o.NowMs+600
	o.Results = []core.Result{{Action: b[0], OK: true}}
	lead(o, "r3", 2)
	acts, wake := g.Act(o)
	// The snipe lead adapts to the measured round trip (#47): here the result came 600 ms after the bid.
	if len(kinds(acts, core.Bid)) != 0 || wake != o.Open[0].EndsAtMs-g.effectiveSnipeLead(o, cooldownMs(o)) {
		t.Fatalf("outbid: wait for the snipe: %v wake %d", acts, wake)
	}
	o.NowMs, o.Results = wake, nil
	acts, _ = g.Act(o)
	if nb := kinds(acts, core.Bid); len(nb) != 1 || nb[0].Amount <= 2 {
		t.Fatalf("snipe after the failsafe was outbid: %v", acts)
	}
}

// (b) whale game 8: no store, a one-zone store on sale while the two-zone stores are still to come. Main takes
// it; the guard keeps the slots when the leftovers can still fill them.
func recordedB(rivalsFull bool) *core.Obs {
	o := saleWorld(3)
	o.NowMs = o.Open[0].EndsAtMs - 100 // snipe time
	if rivalsFull {
		sold(o, 7, "r1", 20_000)
		sold(o, 8, "r1", 20_000)
		sold(o, 9, "r2", 20_000)
		sold(o, 10, "r2", 20_000)
	} else {
		// every round sold so far, one store each: stores left - 1 - rivals' free slots = 1 = our slots - 1
		sold(o, 7, "r1", 20_000)
		sold(o, 9, "r2", 20_000)
		sold(o, 8, "", 0)
		sold(o, 10, "", 0)
	}
	return o // left: 3 (open, one zone), 1 and 2 (two zones), 4, 5, 6
}

func TestGuardSlotDisciplineRecordedB(t *testing.T) {
	main := mustGuard(t, "")
	o := recordedB(true)
	if acts, _ := main.Act(o); len(kinds(acts, core.Bid)) != 1 {
		t.Fatalf("main buys the one-zone store: %v", acts)
	}
	g := mustGuard(t, rule2)
	o = recordedB(true)
	if acts, _ := g.Act(o); len(kinds(acts, core.Bid)) != 0 || g.rep["aguard_veto"] != 1 {
		t.Fatalf("guard: leftovers fill both slots (5 - 2 >= 2): no bid on a store outside the best two: %v %v", acts, g.rep)
	}
	// The two-zone store itself is wanted.
	o = recordedB(true)
	o.Open[0].StoreID = 1
	if acts, _ := g.Act(o); len(kinds(acts, core.Bid)) != 1 {
		t.Fatalf("a wanted store is never vetoed: %v", acts)
	}

	// Leftovers fill only one slot: slack 0 falls back to main, slack 1 keeps the slot.
	g = mustGuard(t, rule2)
	o = recordedB(false)
	if acts, _ := g.Act(o); len(kinds(acts, core.Bid)) != 1 {
		t.Fatalf("slack 0: not safe, bid as main: %v", acts)
	}
	g = mustGuard(t, `{"guardDiscipline": true, "guardDisciplineSlack": 1}`)
	o = recordedB(false)
	if acts, _ := g.Act(o); len(kinds(acts, core.Bid)) != 0 {
		t.Fatalf("slack 1: one slot may stay at risk: %v", acts)
	}
}

func TestGuardDisciplineNeverRisksNoStore(t *testing.T) {
	slack := `{"guardDiscipline": true, "guardDisciplineSlack": 2}`
	// No rival full, two stores unsold: stores left 6, free slots 5 -> nothing guaranteed after a skip.
	g := mustGuard(t, slack)
	o := saleWorld(3)
	o.NowMs = o.Open[0].EndsAtMs - 100
	sold(o, 7, "r1", 20_000)
	for _, id := range []int64{8, 9, 10} {
		sold(o, id, "", 0)
	}
	if acts, _ := g.Act(o); len(kinds(acts, core.Bid)) != 1 {
		t.Fatalf("no store and nothing guaranteed after a skip: bid: %v", acts)
	}
	// The end of the sale with no store: never veto.
	g = mustGuard(t, slack)
	o = saleWorld(3)
	o.NowMs = o.Open[0].EndsAtMs - 100
	sold(o, 7, "r1", 20_000)
	sold(o, 8, "r1", 20_000)
	sold(o, 9, "r2", 20_000)
	sold(o, 10, "r2", 20_000)
	sold(o, 4, "r3", 20_000)
	sold(o, 5, "r3", 20_000)
	sold(o, 6, "", 0) // left: 3 (open), 1, 2: two chances besides this one
	if acts, _ := g.Act(o); len(kinds(acts, core.Bid)) != 1 {
		t.Fatalf("end of the sale without a store: bid: %v", acts)
	}
	// With one store, one slot may stay empty: the veto applies.
	g = mustGuard(t, `{"guardDiscipline": true, "guardDisciplineSlack": 1}`)
	o = recordedB(false)
	sold(o, 4, "us", 5_000)
	if acts, _ := g.Act(o); len(kinds(acts, core.Bid)) != 0 {
		t.Fatalf("one store held, a one-zone store vs two-zone stores to come: veto: %v", acts)
	}
}

// (c) the room pays more than our cap for two-zone stores: a rival stands above our cap. Main cannot bid; the
// guard follows the room on a wanted store, within alphaMax x V and the budget.
func TestGuardRoomPriceRecordedC(t *testing.T) {
	base := `{"alpha": 0.3}` // caps of 32-40k on two-zone stores, as recorded
	main := mustGuard(t, base)
	o := saleWorld(1)
	ix := newIndex(o)
	v := main.auctionView(o, ix)
	mainCap := main.bidCap(o, ix, &v, &o.Open[0])
	high := mainCap + 2_000
	o.NowMs = o.Open[0].EndsAtMs - 100
	lead(o, "r1", high)
	if acts, _ := main.Act(o); len(kinds(acts, core.Bid)) != 0 {
		t.Fatalf("main: high bid %d above its cap %d, no bid expected: %v", high, mainCap, acts)
	}

	g := mustGuard(t, `{"alpha": 0.3, "guardRoomPrice": true}`)
	acts, _ := g.Act(o)
	b := kinds(acts, core.Bid)
	ix = newIndex(o)
	v = g.auctionView(o, ix)
	val := g.m.storeValue(ix, ix.store[1], v.closed)
	want := int64(1.1 * float64(high))
	if len(b) != 1 || b[0].Amount <= high || b[0].Amount < want-1 || float64(b[0].Amount) > g.p.GuardAlphaMax*val {
		t.Fatalf("guard: high %d, want >= %d (V %.0f): %v", high, want, val, acts)
	}
	if g.rep["aguard_raise"] != 1 {
		t.Fatalf("report: %v", g.rep)
	}
	// Not for a store outside the best two.
	g = mustGuard(t, `{"alpha": 0.3, "guardRoomPrice": true}`)
	o = saleWorld(3)
	ix = newIndex(o)
	v = g.auctionView(o, ix)
	c0 := mustGuard(t, base).bidCap(o, ix, &v, &o.Open[0])
	if c := g.bidCap(o, ix, &v, &o.Open[0]); c != c0 {
		t.Fatalf("one-zone store: cap %d, main %d", c, c0)
	}
}

func TestGuardPredictFromComparableStores(t *testing.T) {
	g := mustGuard(t, rule3)
	o := saleWorld(1)
	sold(o, 2, "r2", 40_000) // the other two-zone store
	sold(o, 7, "r3", 45_000) // a one-zone store: not comparable
	lead(o, "r1", 10_000)
	predict := func() float64 {
		ix := newIndex(o)
		v := g.auctionView(o, ix)
		g.guardObserve(o, ix, &v)
		return g.guardPredict(o, ix, &v, &o.Open[0], ix.store[1])
	}
	if p := predict(); p != 40_000 {
		t.Fatalf("r2 paid 40k for a comparable store and can still buy: predicted %v", p)
	}
	team(o, "r2").Balance = 25_000
	if p := predict(); p != 25_000 {
		t.Fatalf("bounded by r2's cash: %v", p)
	}
	team(o, "r2").Stores = 2
	if p := predict(); p != 10_000 {
		t.Fatalf("r2 is full: only the standing bid counts: %v", p)
	}
}

func TestGuardBudgetKeepsTheOtherSlot(t *testing.T) {
	g := mustGuard(t, `{"alpha": 0.3, "guardRoomPrice": true, "guardAlphaMax": 5}`)
	o := saleWorld(1)
	o.NowMs = o.Open[0].EndsAtMs - 100
	lead(o, "r1", 90_000)
	ix := newIndex(o)
	v := g.auctionView(o, ix)
	g.guardObserve(o, ix, &v)
	cap := g.bidCap(o, ix, &v, &o.Open[0])
	minBid := int64(1)
	if left := o.Balance - cap - 2*v.wc - minBid; cap <= 0 || left < 0 {
		t.Fatalf("cap %d leaves %d for two stores' working capital and the second slot", cap, left)
	}
	if float64(cap) > g.p.FirstStoreBudgetFrac*float64(o.Balance-2*v.wc)+1 &&
		float64(cap) > 0.75*float64(o.Balance) {
		t.Fatalf("first store takes too much: %d", cap)
	}
}

// Hidden zones, every rule on, a whole sale of rounds: no panic, never two bids at once on a round, a store
// in the end.
func TestGuardWholeSaleHiddenZones(t *testing.T) {
	g := mustGuard(t, `{"guardSlotPanic": true, "guardFailsafeRounds": 3, "guardDiscipline": true,
		"guardDisciplineSlack": 1, "guardRoomPrice": true}`)
	o := saleWorld(1)
	for i := range o.Stores {
		o.Stores[i].ZonesKnown = false
		o.Stores[i].Zones = nil
	}
	rivals := []string{"r1", "r2", "r3"}
	won := 0
	for id := int64(1); id <= 10; id++ {
		o.Open = []core.Round{{ID: 100 + id, StoreID: id, EndsAtMs: o.NowMs + 10_000, Open: true}}
		o.Stores[id-1].Zones, o.Stores[id-1].ZonesKnown = saleWorld(1).Stores[id-1].Zones, true
		var mine *core.Action
		for now := o.NowMs; now < o.Open[0].EndsAtMs; now += 250 {
			o.NowMs = now
			acts, _ := g.Act(o)
			o.Results = nil
			for _, a := range kinds(acts, core.Bid) {
				a := a
				if a.Amount <= o.Open[0].HighBid {
					t.Fatalf("bid %d not above %d", a.Amount, o.Open[0].HighBid)
				}
				mine = &a
				o.Results = append(o.Results, core.Result{Action: a, OK: true})
				lead(o, o.Me, a.Amount)
			}
			// Rivals with a free slot outbid us once on every two-zone store and on half the others.
			if mine != nil && o.Open[0].Leader == o.Me && (id <= 2 || id%2 == 0) {
				for _, r := range rivals {
					if team(o, r).Stores < 2 {
						lead(o, r, o.Open[0].HighBid+1_000)
						mine = nil
						break
					}
				}
			}
		}
		o.NowMs = o.Open[0].EndsAtMs + 300
		w := o.Open[0].Leader
		if w == o.Me {
			won++
		}
		sold(o, id, w, o.Open[0].HighBid)
	}
	if g.rep["panics"] != 0 {
		t.Fatalf("panics: %v", g.rep)
	}
	if won == 0 {
		t.Fatalf("no store: %v", g.rep)
	}
}

// allin room: rivals that showed 88k on a two-zone store, with free slots and the cash, take the two-zone
// stores still to come; with GuardReach the best store we can hope to win is wanted, not vetoed while we wait
// for stores we would lose.
func TestGuardReachLeavesOutStoresRivalsWillOutbid(t *testing.T) {
	setup := func() *core.Obs {
		o := saleWorld(3) // a one-zone store on sale; stores 1 and 2 (two zones) to come
		o.NowMs = o.Open[0].EndsAtMs - 100
		sold(o, 7, "r1", 20_000)
		sold(o, 9, "r2", 20_000)
		sold(o, 8, "", 0)
		sold(o, 10, "", 0)
		return o
	}
	slack := `{"guardDiscipline": true, "guardDisciplineSlack": 1`
	g := mustGuard(t, slack+`}`)
	if acts, _ := g.Act(setup()); len(kinds(acts, core.Bid)) != 0 {
		t.Fatalf("without reach: veto while the two-zone stores are to come: %v", acts)
	}
	g = mustGuard(t, slack+`, "guardReach": true}`)
	o := setup()
	// r1 and r3 showed 88k on the two-zone stores (comparable quality) and can pay it again.
	gd, ix := g.guardState(), newIndex(o)
	gd.q[1], gd.q[2] = g.m.expectedCustomers(ix, &o.Stores[0], nil), g.m.expectedCustomers(ix, &o.Stores[1], nil)
	gd.show(o, "r1", 1, 88_000)
	gd.show(o, "r3", 2, 88_000)
	if acts, _ := g.Act(o); len(kinds(acts, core.Bid)) != 1 {
		t.Fatalf("with reach: both two-zone stores go to rivals ready to pay 88k: bid on the best we can win: %v %v", acts, gd.reach)
	}
	// One rival only, and one slot left: the rival takes one two-zone store, the other is the best in reach:
	// veto the one-zone store.
	g = mustGuard(t, slack+`, "guardReach": true}`)
	o = setup()
	sold(o, 4, "us", 5_000)
	gd = g.guardState()
	gd.q[1], gd.q[2] = g.m.expectedCustomers(ix, &o.Stores[0], nil), g.m.expectedCustomers(ix, &o.Stores[1], nil)
	gd.show(o, "r3", 2, 88_000)
	if acts, _ := g.Act(o); len(kinds(acts, core.Bid)) != 0 {
		t.Fatalf("one 88k rival takes one two-zone store, the other is in reach: veto: %v %v", acts, gd.reach)
	}
}

// Seed 2, finals40-13 game 28 (control, driver, whale, jammer at T=50): one cheap store held, rule 2 with slack 1
// kept vetoing (later >= 0) and the second slot was never filled. GuardHeldStrict: with a store held, veto only
// when the leftovers alone fill the free slot.
func TestGuardHeldStrictRecordedSeed2(t *testing.T) {
	const slack = `{"guardDiscipline": true, "guardDisciplineSlack": 1`
	held := func(rivalsFull bool) *core.Obs {
		o := recordedB(rivalsFull)
		sold(o, 4, "us", 3_000)
		return o
	}
	// stores left 5 (3 open, 1, 2, 5, 6), rivals' free slots 4: later = 0, one slot to fill.
	g := mustGuard(t, slack+`}`)
	if acts, _ := g.Act(held(false)); len(kinds(acts, core.Bid)) != 0 {
		t.Fatalf("slack 1 with a store held: the second slot is put at risk (veto): %v", acts)
	}
	g = mustGuard(t, slack+`, "guardHeldStrict": true}`)
	if acts, _ := g.Act(held(false)); len(kinds(acts, core.Bid)) != 1 || g.rep["aguard_veto"] != 0 {
		t.Fatalf("strict: nothing guaranteed after a skip, bid as main: %v %v", acts, g.rep)
	}
	// Rivals full: later = 5 - 1 - 2 = 2 >= 1 free slot: the strict guarantee holds, the veto stays.
	g = mustGuard(t, slack+`, "guardHeldStrict": true}`)
	if acts, _ := g.Act(held(true)); len(kinds(acts, core.Bid)) != 0 || g.rep["aguard_veto"] != 1 {
		t.Fatalf("strict: leftovers fill the slot anyway: veto: %v %v", acts, g.rep)
	}
	// With no store the slack still applies (recorded situation (b)).
	g = mustGuard(t, slack+`, "guardHeldStrict": true}`)
	if acts, _ := g.Act(recordedB(false)); len(kinds(acts, core.Bid)) != 0 {
		t.Fatalf("strict changes nothing without a store: %v", acts)
	}
}

// Seed 2, allin games 13 and 15 at T=50: no store, rule 2 vetoed 29-32 rounds, the veto stopped only when
// #47's desperate window opened, and the desperate bid paid 92-94k for a one-zone store. GuardEndReserve: with no
// store the veto stops that many rounds before the window, so a store can be bought at the normal cap.
func TestGuardEndReserveRecordedSeed2(t *testing.T) {
	endgame := func() *core.Obs {
		o := saleWorld(9) // a one-zone store on sale, the two-zone stores 1 and 2 to come
		o.NowMs = o.Open[0].EndsAtMs - 100
		sold(o, 3, "r1", 20_000)
		sold(o, 4, "r1", 20_000)
		sold(o, 7, "r2", 20_000)
		sold(o, 8, "r2", 20_000)
		return o // left 6 (9 open; 1, 2, 5, 6, 10): 5 chances besides this one, rivals' free slots 2, later 3
	}
	const slack = `{"guardDiscipline": true, "guardDisciplineSlack": 1`
	for _, c := range []struct {
		params string
		bids   int
	}{
		{slack + `}`, 0},                       // main's window is 3 rounds: 5 left, veto
		{slack + `, "guardEndReserve": 1}`, 0}, // 3 + 1 < 5: veto
		{slack + `, "guardEndReserve": 2}`, 1}, // 3 + 2 >= 5: a store first
		{slack + `, "guardEndReserve": 5}`, 1},
	} {
		g := mustGuard(t, c.params)
		o := endgame()
		if v := g.auctionView(o, newIndex(o)); v.desperate {
			t.Fatal("not yet in the desperate window")
		}
		if acts, _ := g.Act(o); len(kinds(acts, core.Bid)) != c.bids {
			t.Fatalf("%s: %d bids expected: %v", c.params, c.bids, acts)
		}
	}
}

// GuardLossLimit: a wanted round we bid on goes to a rival; at the limit rule 2 falls silent for the sale.
func TestGuardLossLimitStopsTheVeto(t *testing.T) {
	play := func(params string) (*Spice, []core.Action) {
		g := mustGuard(t, params)
		o := saleWorld(1) // the best store on sale, we hold one store already
		o.NowMs = o.Open[0].EndsAtMs - 100
		for _, x := range []struct {
			store int64
			to    string
		}{{4, "us"}, {7, "r1"}, {8, "r1"}, {9, "r2"}, {10, "r2"}} {
			sold(o, x.store, x.to, 20_000)
		}
		acts, _ := g.Act(o)
		if b := kinds(acts, core.Bid); len(b) != 1 || b[0].Round != 101 {
			t.Fatalf("the best store is wanted: bid: %v", acts)
		}
		// r3 takes it above our bid; a one-zone store is on sale next, store 2 still to come.
		o2 := saleWorld(3)
		for _, x := range []struct {
			store int64
			to    string
		}{{4, "us"}, {7, "r1"}, {8, "r1"}, {9, "r2"}, {10, "r2"}, {1, "r3"}} {
			sold(o2, x.store, x.to, 20_000)
		}
		o2.Closed[len(o2.Closed)-1].HighBid, o2.Closed[len(o2.Closed)-1].PricePaid = 60_000, 60_000
		o2.NowMs = o.NowMs + 20_000
		o2.Open[0].EndsAtMs = o2.NowMs + 100
		acts, _ = g.Act(o2)
		return g, acts
	}
	g, acts := play(`{"guardDiscipline": true, "guardDisciplineSlack": 1}`)
	if len(kinds(acts, core.Bid)) != 0 || g.rep["aguard_veto"] != 1 {
		t.Fatalf("no limit: the one-zone store is vetoed: %v %v", acts, g.rep)
	}
	g, acts = play(`{"guardDiscipline": true, "guardDisciplineSlack": 1, "guardLossLimit": 1}`)
	if len(kinds(acts, core.Bid)) != 1 || g.rep["aguard_lost"] != 1 || g.rep["aguard_veto"] != 0 {
		t.Fatalf("limit 1 reached: bid as main: %v %v", acts, g.rep)
	}
	g, acts = play(`{"guardDiscipline": true, "guardDisciplineSlack": 1, "guardLossLimit": 2}`)
	if len(kinds(acts, core.Bid)) != 0 || g.rep["aguard_lost"] != 1 {
		t.Fatalf("limit 2, one loss: veto: %v %v", acts, g.rep)
	}
}
