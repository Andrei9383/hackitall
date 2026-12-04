// Command replay checks the simulator against a real match: it reads the match the arena played on the real
// engine (results.json + every house's live-driver log), replays the same auction outcome and the same
// actions at the same ticks in internal/sim, and compares every tick: balances, scores, store ratings, stock.
//
//	replay --match arena-out/<time>            (arena/fidelity.py runs it after each real match)
//
// Exit code 0 and "divergences 0" when the simulator reproduces the match. The first divergences are printed
// with both values. Everything is matched by name (store, supplier and contract ids differ).
package main

import (
	"bufio"
	"encoding/json"
	"flag"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"hackitall/bot/internal/client"
	"hackitall/bot/internal/core"
	"hackitall/bot/internal/sim"
	"hackitall/bot/internal/zoo/replay"
)

type record struct {
	T    int64           `json:"t"`
	Kind string          `json:"kind"`
	Name string          `json:"name"`
	Data json.RawMessage `json:"data"`
}

type loggedResult struct {
	Action core.Action
	OK     bool
	Code   string
}

type houseLog struct {
	name string
	recs []record
}

// per-tick truth from the logs
type tickTruth struct {
	lb      map[string]client.LeaderboardEntry
	ratings map[string]float64 // store name -> rating (zone-stats)
	stock   map[string]int     // store name -> stock (owner's market event)
	phase   string
}

type action struct {
	house  int
	t      int64
	window int64
	act    core.Action
	server int64 // server contract id (Sign: matched; Cancel: target)
	ambig  bool
}

var (
	verbose = flag.Bool("v", false, "print every divergence, not only the first ones")
	maxShow = flag.Int("show", 20, "divergences to print")
	tol     = flag.Float64("tol", 1e-9, "rating tolerance")
)

func main() {
	match := flag.String("match", "", "arena output directory (results.json, bots/<house>/*.jsonl)")
	flag.Parse()
	if *match == "" {
		fatal(fmt.Errorf("--match is required"))
	}
	var res struct {
		Houses []struct {
			Name string `json:"name"`
			Kind string `json:"kind"`
		} `json:"houses"`
		Init json.RawMessage `json:"init"`
	}
	must(readJSON(filepath.Join(*match, "results.json"), &res))
	if len(res.Init) == 0 {
		fatal(fmt.Errorf("results.json has no \"init\" (arena.py too old)"))
	}
	cfg := core.DefaultGameConfig()
	must(json.Unmarshal(res.Init, &cfg))

	var logs []houseLog
	for _, h := range res.Houses {
		// The driver may start a second file (a game name seen late, a restart): merge them in time order.
		files, _ := filepath.Glob(filepath.Join(*match, "bots", h.Name, "*.jsonl"))
		if len(files) == 0 {
			fatal(fmt.Errorf("house %s: no log (only houses running our binary are logged)", h.Name))
		}
		var recs []record
		for _, f := range files {
			r, err := readLog(f)
			must(err)
			recs = append(recs, r...)
		}
		sort.SliceStable(recs, func(i, j int) bool { return recs[i].T < recs[j].T })
		logs = append(logs, houseLog{name: h.Name, recs: recs})
	}

	m, storeByID, supByID := buildMap(logs)
	simStore := map[string]int64{}
	for i, s := range m.Stores {
		simStore[s.Name] = int64(i + 1)
	}
	simSup := map[string]int64{}
	for i, s := range m.Suppliers {
		simSup[s.Name] = int64(i + 1)
	}

	awards, owners := buildAwards(logs, cfg)
	truth := buildTruth(logs, owners)
	acts, stats := buildActions(logs)

	// Scripts: one per house, actions in server order within each tick window.
	byWindow := map[int64][]*action{}
	for i := range acts {
		byWindow[acts[i].window] = append(byWindow[acts[i].window], &acts[i])
	}
	steps := make([][]replay.Step, len(logs))
	for w, list := range byWindow {
		sort.SliceStable(list, func(i, j int) bool { return list[i].t < list[j].t })
		// Signs: the server's contract ids give their exact order.
		var signPos []int
		var signs []*action
		for i, a := range list {
			if a.act.Kind == core.Sign && a.server > 0 {
				signPos = append(signPos, i)
				signs = append(signs, a)
			}
		}
		sort.SliceStable(signs, func(i, j int) bool { return signs[i].server < signs[j].server })
		for k, p := range signPos {
			list[p] = signs[k]
		}
		for slot, a := range list {
			st := replay.Step{Tick: w, Slot: slot, Action: a.act}
			switch a.act.Kind {
			case core.Sign:
				st.Action.Store = simStore[storeByID[a.act.Store]]
				st.Action.Supplier = simSup[supByID[a.act.Supplier]]
				st.Action.Tag = fmt.Sprintf("c%d", a.server)
			case core.SetPrice:
				st.Action.Store = simStore[storeByID[a.act.Store]]
			case core.Cancel:
				st.CancelTag = fmt.Sprintf("c%d", a.server)
			}
			steps[a.house] = append(steps[a.house], st)
		}
	}
	strats := make([]*replay.Strategy, len(logs))
	houses := make([]sim.House, len(logs))
	for i, l := range logs {
		strats[i] = replay.New(l.name, steps[i])
		houses[i] = sim.House{Name: l.name, Strategy: strats[i], LatencyMs: 1}
	}
	if cfg.TickIntervalMs < 300 {
		cfg.TickIntervalMs = 300 // the simulated clock only orders events; leave room for the slots
	}
	out, err := sim.Run(m, cfg, houses, sim.Options{Seed: 1, Awards: awards, Trace: true})
	must(err)

	fmt.Printf("map %s: %d zones, %d stores, %d suppliers; %d houses, %d ticks; %d actions replayed "+
		"(%d sign timings taken from contract end ticks, %d near a tick boundary)\n",
		m.Name, len(m.Zones), len(m.Stores), len(m.Suppliers), len(logs), cfg.PlayingTicks, len(acts), stats.corrected, stats.ambiguous)

	n := compare(out, truth, logs, m)
	refused := 0
	for _, s := range strats {
		for _, f := range s.Failures {
			refused++
			if refused <= *maxShow {
				fmt.Printf("REFUSED %s: %s\n", s.Name(), f)
			}
		}
		for _, u := range s.Unsent {
			refused++
			if refused <= *maxShow {
				fmt.Printf("UNSENT %s: after tick %d %+v (%s)\n", s.Name(), u.Tick, u.Action, u.CancelTag)
			}
		}
	}
	n += refused
	an := checkAuction(logs, cfg, owners)
	n += an
	fmt.Printf("divergences %d\n", n)
	fmt.Printf("LAB_METRIC divergences=%d\n", n)
	fmt.Printf("LAB_METRIC refused_in_sim=%d\n", refused)
	fmt.Printf("LAB_METRIC auction_divergences=%d\n", an)
	fmt.Printf("LAB_METRIC actions=%d\n", len(acts))
	fmt.Printf("LAB_METRIC near_boundary=%d\n", stats.ambiguous)
	if n > 0 {
		os.Exit(2)
	}
}

// buildMap reconstructs the map the server used, from what the bots saw: zones and membership (zone-stats),
// populations, shelves (auction rounds and market), suppliers. Order = server ids.
func buildMap(logs []houseLog) (core.MapDef, map[int64]string, map[int64]string) {
	storeByID := map[int64]string{}
	supByID := map[int64]string{}
	shelf := map[string]int{}
	var zs *client.ZoneStatsEvent
	var sups []client.Supplier
	mapName := ""
	for _, l := range logs {
		for _, r := range l.recs {
			switch {
			case r.Kind == "rest" && r.Name == "game/state":
				var gs client.GameState
				if json.Unmarshal(r.Data, &gs) == nil {
					for _, s := range gs.Stores {
						storeByID[s.Id] = s.Name
					}
					if gs.GameName != "" {
						mapName = gs.GameName
					}
				}
			case r.Kind == "rest" && r.Name == "suppliers":
				var ss []client.Supplier
				if json.Unmarshal(r.Data, &ss) == nil && len(ss) > 0 {
					sups = ss
				}
			case r.Kind == "event" && r.Name == "auction":
				var ae client.AuctionEvent
				if json.Unmarshal(r.Data, &ae) == nil && ae.ShelfCapacity > 0 {
					shelf[ae.StoreName] = ae.ShelfCapacity
				}
			case r.Kind == "event" && r.Name == "market":
				var me client.MarketEvent
				if json.Unmarshal(r.Data, &me) == nil {
					for _, s := range me.Stores {
						shelf[s.StoreName] = s.ShelfCapacity
					}
				}
			case r.Kind == "event" && r.Name == "zone-stats" && zs == nil:
				var z client.ZoneStatsEvent
				if json.Unmarshal(r.Data, &z) == nil && len(z.Zones) > 0 {
					zs = &z
				}
			}
		}
	}
	if zs == nil || len(sups) == 0 {
		fatal(fmt.Errorf("logs have no zone-stats or supplier list"))
	}
	m := core.MapDef{Name: mapName}
	zones := append([]client.ZoneStat(nil), zs.Zones...)
	sort.Slice(zones, func(i, j int) bool { return zones[i].ZoneId < zones[j].ZoneId })
	inZone := map[int64]string{}
	for _, z := range zones {
		mz := core.MapZone{Name: z.ZoneName, Population: z.Population}
		for _, s := range z.Stores {
			mz.Stores = append(mz.Stores, s.StoreName)
			inZone[s.StoreId] = s.StoreName
			storeByID[s.StoreId] = s.StoreName
		}
		m.Zones = append(m.Zones, mz)
	}
	ids := make([]int64, 0, len(inZone))
	for id := range inZone {
		ids = append(ids, id)
	}
	sort.Slice(ids, func(i, j int) bool { return ids[i] < ids[j] })
	for _, id := range ids {
		name := inZone[id]
		if shelf[name] == 0 {
			fatal(fmt.Errorf("shelf capacity of %q not seen in the logs", name))
		}
		m.Stores = append(m.Stores, core.MapStore{Name: name, ShelfCapacity: shelf[name]})
	}
	sort.Slice(sups, func(i, j int) bool { return sups[i].Id < sups[j].Id })
	for _, s := range sups {
		supByID[s.Id] = s.Name
		m.Suppliers = append(m.Suppliers, core.MapSupplier{Name: s.Name, PricePerUnit: s.PricePerUnit, CapacityPerTick: s.CapacityPerTick})
	}
	return m, storeByID, supByID
}

// buildAwards: owners from zone-stats; what each house paid = starting balance − its balance when PLAYING began
// (its first call in PLAYING comes before it can sign anything). A house's total goes on its first store.
func buildAwards(logs []houseLog, cfg core.GameConfig) ([]sim.Award, map[string]string) {
	owners := map[string]string{}
	for _, l := range logs {
		for _, r := range l.recs {
			if r.Kind == "event" && r.Name == "zone-stats" {
				var z client.ZoneStatsEvent
				if json.Unmarshal(r.Data, &z) == nil {
					for _, zn := range z.Zones {
						for _, s := range zn.Stores {
							if s.OwnerTeam != "" {
								owners[s.StoreName] = s.OwnerTeam
							}
						}
					}
				}
			}
		}
	}
	paid := map[string]int64{}
	for _, l := range logs {
		for _, r := range l.recs {
			if r.Kind != "call" {
				continue
			}
			var c struct {
				Phase   string `json:"phase"`
				Balance int64  `json:"balance"`
			}
			if json.Unmarshal(r.Data, &c) == nil && c.Phase == string(core.Playing) {
				paid[l.name] = cfg.StartingBalance - c.Balance
				break
			}
		}
	}
	names := make([]string, 0, len(owners))
	for s := range owners {
		names = append(names, s)
	}
	sort.Strings(names)
	var aw []sim.Award
	done := map[string]bool{}
	for _, s := range names {
		h := owners[s]
		a := sim.Award{Store: s, House: h}
		if !done[h] {
			a.Price, done[h] = paid[h], true
		}
		aw = append(aw, a)
	}
	return aw, owners
}

func buildTruth(logs []houseLog, owners map[string]string) map[int64]*tickTruth {
	truth := map[int64]*tickTruth{}
	get := func(t int64) *tickTruth {
		if truth[t] == nil {
			truth[t] = &tickTruth{ratings: map[string]float64{}, stock: map[string]int{}}
		}
		return truth[t]
	}
	for _, l := range logs {
		cur := int64(-1)
		for _, r := range l.recs {
			if r.Kind != "event" {
				continue
			}
			switch r.Name {
			case "tick":
				var te client.TickEvent
				if json.Unmarshal(r.Data, &te) != nil || te.Tick == 0 {
					continue
				}
				cur = te.Tick
				tt := get(cur)
				tt.phase = te.Phase
				if tt.lb == nil {
					tt.lb = map[string]client.LeaderboardEntry{}
					for _, e := range te.Leaderboard {
						tt.lb[e.TeamName] = e
					}
				}
			case "zone-stats":
				if cur < 1 {
					continue
				}
				var z client.ZoneStatsEvent
				if json.Unmarshal(r.Data, &z) == nil {
					for _, zn := range z.Zones {
						for _, s := range zn.Stores {
							get(cur).ratings[s.StoreName] = s.Rating
						}
					}
				}
			case "market":
				if cur < 1 {
					continue
				}
				var me client.MarketEvent
				if json.Unmarshal(r.Data, &me) == nil {
					for _, s := range me.Stores {
						if owners[s.StoreName] == l.name {
							get(cur).stock[s.StoreName] = s.UsedShelfSpace
						}
					}
				}
			}
		}
	}
	return truth
}

type actionStats struct{ corrected, ambiguous int }

// buildActions: every accepted SetPrice, Sign and Cancel, with the tick after which the server applied it.
// The window is the last tick event the house had received when the result came back; a Sign's exact tick is
// its contract's endTick − duration (from the contracts events), which also gives the server's contract id.
func buildActions(logs []houseLog) ([]action, actionStats) {
	var out []action
	var st actionStats
	for hi, l := range logs {
		type seen struct {
			c       client.ContractState
			matched bool
		}
		var contracts []*seen
		byID := map[int64]*seen{}
		lastTick, lastTickT := int64(0), int64(0)
		var mine []action
		for _, r := range l.recs {
			switch {
			case r.Kind == "event" && r.Name == "tick":
				var te client.TickEvent
				if json.Unmarshal(r.Data, &te) == nil {
					lastTick, lastTickT = te.Tick, r.T
				}
			case r.Kind == "event" && r.Name == "contracts":
				var ce client.ContractsEvent
				if json.Unmarshal(r.Data, &ce) == nil {
					for _, c := range ce.Contracts {
						if byID[c.ContractId] == nil {
							s := &seen{c: c}
							byID[c.ContractId] = s
							contracts = append(contracts, s)
						}
					}
				}
			case r.Kind == "action":
				var lr loggedResult
				if json.Unmarshal(r.Data, &lr) != nil || !lr.OK {
					continue
				}
				k := lr.Action.Kind
				if k != core.Sign && k != core.SetPrice && k != core.Cancel {
					continue
				}
				a := action{house: hi, t: r.T, window: lastTick, act: lr.Action, ambig: lastTickT > 0 && r.T-lastTickT < 15}
				if k == core.Cancel {
					a.server = lr.Action.Contract
				}
				mine = append(mine, a)
			}
		}
		// Match signs to the contracts the server reported (in order; same terms, nearest submit tick).
		for i := range mine {
			a := &mine[i]
			if a.act.Kind != core.Sign {
				continue
			}
			var best *seen
			for _, s := range contracts {
				c := s.c
				if s.matched || c.StoreId != a.act.Store || c.SupplierId != a.act.Supplier || c.QuantityPerTick != a.act.Qty ||
					c.OfferedPrice != a.act.Price || c.DurationTicks != a.act.Dur {
					continue
				}
				sub := c.EndTick - int64(c.DurationTicks)
				if sub < a.window-1 || sub > a.window+1 {
					continue
				}
				if best == nil || abs(sub-a.window) < abs(best.c.EndTick-int64(best.c.DurationTicks)-a.window) {
					best = s
				}
			}
			if best != nil {
				best.matched = true
				a.server = best.c.ContractId
				if sub := best.c.EndTick - int64(best.c.DurationTicks); sub != a.window {
					a.window = sub
					st.corrected++
				}
			}
		}
		for _, a := range mine {
			if a.ambig {
				st.ambiguous++
			}
		}
		out = append(out, mine...)
	}
	return out, st
}

func compare(out *sim.Result, truth map[int64]*tickTruth, logs []houseLog, m core.MapDef) int {
	n := 0
	report := func(format string, args ...any) {
		n++
		if *verbose || n <= *maxShow {
			fmt.Printf("DIVERGE "+format+"\n", args...)
		}
	}
	storeIdx := map[string]int{}
	for i, s := range m.Stores {
		storeIdx[s.Name] = i
	}
	compared := 0
	for _, tr := range out.Trace {
		tt := truth[tr.Tick]
		if tt == nil {
			report("tick %d: no real data", tr.Tick)
			continue
		}
		compared++
		for i, l := range logs {
			e, ok := tt.lb[l.name]
			if !ok {
				continue
			}
			if e.Balance != tr.Balance[i] {
				report("tick %d %s balance: real %d sim %d (Δ %d)", tr.Tick, l.name, e.Balance, tr.Balance[i], tr.Balance[i]-e.Balance)
			}
			if e.Score != tr.Score[i] {
				report("tick %d %s score: real %d sim %d (Δ %d)", tr.Tick, l.name, e.Score, tr.Score[i], tr.Score[i]-e.Score)
			}
		}
		names := make([]string, 0, len(tt.ratings))
		for s := range tt.ratings {
			names = append(names, s)
		}
		sort.Strings(names)
		for _, s := range names {
			if math.Abs(tt.ratings[s]-tr.Rating[storeIdx[s]]) > *tol {
				report("tick %d %s rating: real %.12f sim %.12f", tr.Tick, s, tt.ratings[s], tr.Rating[storeIdx[s]])
			}
		}
		names = names[:0]
		for s := range tt.stock {
			names = append(names, s)
		}
		sort.Strings(names)
		for _, s := range names {
			if tt.stock[s] != tr.Stock[storeIdx[s]] {
				report("tick %d %s stock: real %d sim %d", tr.Tick, s, tt.stock[s], tr.Stock[storeIdx[s]])
			}
		}
	}
	fmt.Printf("compared %d ticks\n", compared)
	return n
}

func abs(x int64) int64 {
	if x < 0 {
		return -x
	}
	return x
}

func readLog(path string) ([]record, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	var recs []record
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 1<<20), 1<<26)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" {
			continue
		}
		var r record
		if err := json.Unmarshal([]byte(line), &r); err != nil {
			continue // a line cut by a kill
		}
		recs = append(recs, r)
	}
	return recs, sc.Err()
}

func readJSON(path string, v any) error {
	raw, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	return json.Unmarshal(raw, v)
}

func must(err error) {
	if err != nil {
		fatal(err)
	}
}

func fatal(err error) {
	fmt.Fprintln(os.Stderr, "replay:", err)
	fmt.Println("LAB_METRIC divergences=-1")
	os.Exit(1)
}

// checkAuction replays the simulator's close rule (internal/sim auction.close: bids from the highest down,
// the first house below the store limit that can pay, first-price) on the bids every house logged, in the
// order the rounds closed, and compares with the server: high bid and leader of the closed event, outcome,
// the store's owner (zone-stats) and what each house paid in total.
func checkAuction(logs []houseLog, cfg core.GameConfig, owners map[string]string) int {
	type bidRec struct {
		house  string
		amount int64
	}
	type roundRec struct {
		store, outcome, leader string
		high                   int64
		closedAt               int64
		bids                   []bidRec
	}
	rounds := map[int64]*roundRec{}
	get := func(id int64) *roundRec {
		if rounds[id] == nil {
			rounds[id] = &roundRec{}
		}
		return rounds[id]
	}
	paidReal := map[string]int64{}
	for _, l := range logs {
		for _, r := range l.recs {
			switch {
			case r.Kind == "event" && r.Name == "auction":
				var ae client.AuctionEvent
				if json.Unmarshal(r.Data, &ae) != nil {
					continue
				}
				rr := get(ae.RoundId)
				rr.store = ae.StoreName
				if strings.EqualFold(ae.Status, "CLOSED") && (rr.closedAt == 0 || r.T < rr.closedAt) {
					rr.closedAt, rr.outcome, rr.leader, rr.high = r.T, ae.WinOutcome, ae.CurrentLeader, ae.CurrentHighBid
				}
			case r.Kind == "action":
				var lr loggedResult
				if json.Unmarshal(r.Data, &lr) == nil && lr.OK && lr.Action.Kind == core.Bid {
					get(lr.Action.Round).bids = append(get(lr.Action.Round).bids, bidRec{l.name, lr.Action.Amount})
				}
			case r.Kind == "call" && paidReal[l.name] == 0:
				var c struct {
					Phase   string `json:"phase"`
					Balance int64  `json:"balance"`
				}
				if json.Unmarshal(r.Data, &c) == nil && c.Phase == string(core.Playing) {
					paidReal[l.name] = cfg.StartingBalance - c.Balance
				}
			}
		}
	}
	var order []*roundRec
	for _, rr := range rounds {
		if rr.closedAt > 0 {
			order = append(order, rr)
		}
	}
	sort.Slice(order, func(i, j int) bool { return order[i].closedAt < order[j].closedAt })
	balance, owned, paid := map[string]int64{}, map[string]int{}, map[string]int64{}
	for _, l := range logs {
		balance[l.name] = cfg.StartingBalance
	}
	n := 0
	report := func(format string, args ...any) {
		n++
		if n <= *maxShow {
			fmt.Printf("AUCTION "+format+"\n", args...)
		}
	}
	for _, rr := range order {
		sort.SliceStable(rr.bids, func(i, j int) bool { return rr.bids[i].amount < rr.bids[j].amount })
		var high bidRec
		if k := len(rr.bids); k > 0 {
			high = rr.bids[k-1]
		}
		if high.amount != rr.high || (high.amount > 0 && high.house != rr.leader) {
			report("%s: closed with high bid %d by %q, logged bids say %d by %q", rr.store, rr.high, rr.leader, high.amount, high.house)
		}
		winner, outcome, skipped := "", "NO_BIDS", false
		if len(rr.bids) > 0 {
			outcome = "NO_WINNER"
		}
		for i := len(rr.bids) - 1; i >= 0; i-- {
			b := rr.bids[i]
			if owned[b.house] >= cfg.AuctionMaxStoresPerTeam || balance[b.house] < b.amount {
				skipped = true
				continue
			}
			winner, outcome = b.house, "HIGH_BIDDER"
			if skipped {
				outcome = "FALLBACK"
			}
			balance[b.house] -= b.amount
			paid[b.house] += b.amount
			owned[b.house]++
			break
		}
		if outcome != rr.outcome || winner != owners[rr.store] {
			report("%s: server %s won by %q, close rule gives %s won by %q", rr.store, rr.outcome, owners[rr.store], outcome, winner)
		}
	}
	for _, l := range logs {
		if paid[l.name] != paidReal[l.name] {
			report("%s paid %d in the auction, close rule gives %d", l.name, paidReal[l.name], paid[l.name])
		}
	}
	fmt.Printf("auction: %d rounds closed, %d bids checked\n", len(order), func() int {
		k := 0
		for _, rr := range order {
			k += len(rr.bids)
		}
		return k
	}())
	return n
}
