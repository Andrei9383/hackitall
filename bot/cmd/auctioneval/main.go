// Command auctioneval (card #78) measures the auction offline, in the fast simulator.
//
//	auctioneval --lineup "spice:1+vanilla-gemini-v2:5+..." --suite finals40 --preset finals --map-visible --games 64 --seed 78000
//
// Part 1, the premise: do quality-adjusted store prices fall over the sale sequence? Per game, log(price) is
// fitted on log(customers) over the stores sold above the minimum bid; the residual (the store's price
// relative to what the game paid for its quality) is averaged by position in the sale, by the share of houses
// that already own a store, and by the winner's store count. Also: bid as a share of the winner's cash.
//
// Part 2, the predictions: the first lineup entry must be spice. At the first sight of every round it reports,
// for every store still for sale, the top rival bid each price model predicts (spice.LadderProbe); after the
// game the prediction is compared with what the store went for (a rival's winning price, the top rival bid
// spice saw when it won the store itself, the minimum bid when no rival bid). MAE and bias per model, by sale
// position. At the last look before each round closes it also reports the cap and the bid/skip decision each
// model would give: how often a model would change spice's decision.
//
// Game i uses seed+i, the same map, seating, latencies and strategy seeds as bot/cmd/league with the same flags.
package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"math"
	"math/rand"
	"os"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"sync"

	_ "hackitall/bot/internal/all"
	"hackitall/bot/internal/core"
	"hackitall/bot/internal/sim"
	"hackitall/bot/internal/spice"
	"hackitall/bot/maps"
)

type entry struct {
	name, label string
	params      json.RawMessage
	count       int
}

type multi []string

func (m *multi) String() string     { return strings.Join(*m, ",") }
func (m *multi) Set(s string) error { *m = append(*m, s); return nil }

// roundRow is one auction round of one game (part 1).
type roundRow struct {
	game, pos, n  int
	q             float64 // static customers: population of its zones / stores of the zone
	price         int64
	winner        string
	winnerIsUs    bool
	winnerStores  int     // the winner's stores before the round
	winnerCash    int64   // the winner's cash before the round
	ownedShare    float64 // share of houses owning >= 1 store before the round
	zeroHouses    int     // houses with no store before the round
	freeSlots     int     // free slots of every house before the round
	left          int     // stores left, this one included
	resid         float64 // log price - fitted log price for its quality (sold above the minimum only)
	hasResid      bool
	ppcNorm       float64 // price per customer / the game's median price per customer
	minBid        int64
	cashShare     float64 // price / winner's cash before
	rivalCashLeft int64   // cash of every house with a free slot (except the winner? no: all) before the round
}

// gameData is one game's output for both parts.
type gameData struct {
	rows   []roundRow
	probes []spice.LadderSnap
	high   map[int64]int64 // store id -> top rival bid spice saw
	ids    map[string]int64
	won    map[string]string // store name -> winner
	price  map[string]int64
	minBid int64
	us     string
	score  int64
}

func main() {
	lineup := flag.String("lineup", "spice:1+vanilla-gemini-v2:5+vanilla-opus-v2:5+vanilla-gemini:3+vanilla-opus:2+creeper:1+profitmax:1+scavenger:1+sniper:1", "lineup, the first entry is us")
	games := flag.Int("games", 32, "games")
	seed := flag.Int64("seed", 78000, "seed of the first game")
	suiteSel := flag.String("suite", "finals40", "map suite")
	ticks := flag.Int("ticks", 500, "playingTicks")
	latency := flag.String("latency", "20-120", "one-way latency per house, ms: min-max")
	jitter := flag.Int64("jitter", 10, "jitter ms")
	skew := flag.Int64("clock-skew", 10, "clock skew ms")
	mapVisible := flag.Bool("map-visible", false, "every store's zones are known before the auction")
	hideTicks := flag.Bool("hide-ticks", false, "strategies are not told the game length")
	preset := flag.String("preset", "finals", "finals | arena | ''")
	workers := flag.Int("workers", 0, "parallel games (default $LAB_CPUS, else all cores)")
	probe := flag.Bool("probe", true, "part 2: attach the ladder probe to us (us must be spice)")
	verbose := flag.Bool("v", false, "print every round of the first game")
	var sets multi
	flag.Var(&sets, "set", "game setting override name=value")
	flag.Parse()

	switch *preset {
	case "":
	case "arena":
		sets = append([]string{"auctionRoundDurationSeconds=2", "tickIntervalMs=200"}, sets...)
		*hideTicks = true
	case "finals":
		sets = append([]string{"auctionRoundDurationSeconds=10", "tickIntervalMs=2000", "auctionStrategy=SEQUENTIAL"}, sets...)
		*hideTicks = true
	default:
		fatal(fmt.Errorf("--preset %q", *preset))
	}
	entries, err := parseLineup(*lineup)
	if err != nil {
		fatal(err)
	}
	latMin, latMax, err := parseRange(*latency)
	if err != nil {
		fatal(err)
	}
	var suite []maps.SuiteEntry
	if *suiteSel != "" {
		if suite, err = maps.Suite(*suiteSel); err != nil {
			fatal(err)
		}
	}
	n := *workers
	if n <= 0 {
		if v, _ := strconv.Atoi(os.Getenv("LAB_CPUS")); v > 0 {
			n = v
		} else {
			n = runtime.NumCPU()
		}
	}

	out := make([]*gameData, *games)
	var mu sync.Mutex
	var firstErr error
	jobs := make(chan int)
	var wg sync.WaitGroup
	for w := 0; w < n; w++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for gi := range jobs {
				gd, e := playGame(gi, *seed, entries, suite, *ticks, sets, latMin, latMax, *skew, *jitter, *mapVisible, *hideTicks, *probe)
				mu.Lock()
				if e != nil && firstErr == nil {
					firstErr = e
				}
				out[gi] = gd
				mu.Unlock()
			}
		}()
	}
	for gi := 0; gi < *games; gi++ {
		jobs <- gi
	}
	close(jobs)
	wg.Wait()
	if firstErr != nil {
		fatal(firstErr)
	}
	fmt.Printf("auctioneval: %d games, seed %d, suite %s, ticks %d, preset %s, map visible %v, jitter %d, skew %d\nlineup %s\n\n",
		*games, *seed, *suiteSel, *ticks, *preset, *mapVisible, *jitter, *skew, *lineup)
	if *verbose && len(out) > 0 && out[0] != nil {
		for _, r := range out[0].rows {
			fmt.Printf("  pos %2d/%d q %6.1f price %6d winner %-22s st %d cash %6d share %.2f resid %+.2f owned %.2f\n",
				r.pos, r.n, r.q, r.price, r.winner, r.winnerStores, r.winnerCash, r.cashShare, r.resid, r.ownedShare)
		}
	}
	var tot int64
	for _, g := range out {
		if g != nil {
			tot += g.score
		}
	}
	fmt.Printf("us total score %d over %d games\n\n", tot, len(out))
	part1(out)
	if *probe {
		part2(out)
	}
}

func playGame(gi int, seed int64, entries []entry, suite []maps.SuiteEntry, ticks int, sets []string,
	latMin, latMax, skew, jitter int64, mapVisible, hideTicks, probe bool) (*gameData, error) {
	gseed := seed + int64(gi)
	rng := rand.New(rand.NewSource(gseed))
	m, cfg := maps.Default(), core.DefaultGameConfig()
	if len(suite) > 0 {
		m = suite[gi%len(suite)].Build(int64(1 + gi/len(suite)))
	}
	if ticks > 0 {
		cfg.PlayingTicks = ticks
	}
	if err := applySets(&cfg, sets); err != nil {
		return nil, err
	}
	gd := &gameData{high: map[int64]int64{}, won: map[string]string{}, price: map[string]int64{}, minBid: cfg.AuctionMinBid}
	var houses []sim.House
	named := map[string]int{}
	var us *spice.Spice
	for ei, en := range entries {
		for k := 0; k < en.count; k++ {
			s, err := core.New(en.name, en.params, rng.Int63())
			if err != nil {
				return nil, err
			}
			named[en.name]++
			h := sim.House{Name: fmt.Sprintf("%s-%d", en.name, named[en.name]), Strategy: s, LatencyMs: latMin + rng.Int63n(latMax-latMin+1)}
			if skew > 0 {
				h.ClockSkewMs = rng.Int63n(2*skew+1) - skew
			}
			if ei == 0 && k == 0 {
				gd.us = h.Name
				if sp, ok := s.(*spice.Spice); ok && probe {
					us = sp
					sp.SetLadderProbe(func(snap spice.LadderSnap) { gd.probes = append(gd.probes, snap) })
				}
			}
			houses = append(houses, h)
		}
	}
	rng.Shuffle(len(houses), func(i, j int) { houses[i], houses[j] = houses[j], houses[i] })
	r, err := sim.Run(m, cfg, houses, sim.Options{Seed: gseed, MapVisible: mapVisible, HideTicks: hideTicks, JitterMs: jitter})
	if err != nil {
		return nil, err
	}
	if us != nil {
		gd.high, gd.ids = us.LadderRivalHigh()
	}
	for _, h := range r.Houses {
		if h.Name == gd.us {
			gd.score = h.Score
		}
	}
	// Static customers of every store.
	nst := map[string]int{}
	for _, z := range m.Zones {
		for _, s := range z.Stores {
			nst[s] += 0
		}
	}
	q := map[string]float64{}
	for _, z := range m.Zones {
		for _, s := range z.Stores {
			q[s] += float64(z.Population) / float64(len(z.Stores))
		}
	}
	// Replay the auction: each house's stores and cash before each round.
	cash, stores := map[string]int64{}, map[string]int{}
	for _, h := range houses {
		cash[h.Name] = cfg.StartingBalance
	}
	maxS := cfg.AuctionMaxStoresPerTeam
	nRounds := len(r.Rounds)
	var ppcs []float64
	for pos, rr := range r.Rounds {
		row := roundRow{game: gi, pos: pos, n: nRounds, q: q[rr.Store], price: rr.Price, winner: rr.Winner, minBid: cfg.AuctionMinBid,
			left: nRounds - pos}
		zero, owned, free := 0, 0, 0
		var cashLeft int64
		for _, h := range houses {
			if stores[h.Name] == 0 {
				zero++
			} else {
				owned++
			}
			if f := maxS - stores[h.Name]; f > 0 {
				free += f
				cashLeft += cash[h.Name]
			}
		}
		row.zeroHouses, row.freeSlots, row.rivalCashLeft = zero, free, cashLeft
		row.ownedShare = float64(owned) / float64(len(houses))
		if rr.Winner != "" {
			row.winnerIsUs = rr.Winner == gd.us
			row.winnerStores = stores[rr.Winner]
			row.winnerCash = cash[rr.Winner]
			if row.winnerCash > 0 {
				row.cashShare = float64(rr.Price) / float64(row.winnerCash)
			}
			cash[rr.Winner] -= rr.Price
			stores[rr.Winner]++
			gd.won[rr.Store] = rr.Winner
			if rr.Price > cfg.AuctionMinBid && row.q > 0 {
				ppcs = append(ppcs, float64(rr.Price)/row.q)
			}
		}
		gd.price[rr.Store] = rr.Price
		gd.rows = append(gd.rows, row)
	}
	// Quality adjustment: OLS log price on log customers over the stores sold above the minimum bid.
	var xs, ys []float64
	for _, row := range gd.rows {
		if row.winner != "" && row.price > row.minBid && row.q > 0 {
			xs, ys = append(xs, math.Log(row.q)), append(ys, math.Log(float64(row.price)))
		}
	}
	a, b := ols(xs, ys)
	med := median(ppcs)
	for i := range gd.rows {
		row := &gd.rows[i]
		if row.winner != "" && row.price > row.minBid && row.q > 0 && len(xs) >= 4 {
			row.resid, row.hasResid = math.Log(float64(row.price))-(a+b*math.Log(row.q)), true
		}
		if med > 0 && row.q > 0 {
			row.ppcNorm = float64(row.price) / row.q / med
		}
	}
	return gd, nil
}

// ---------- part 1 ----------

type acc struct {
	n         int
	sum, sum2 float64
}

func (a *acc) add(x float64) { a.n++; a.sum += x; a.sum2 += x * x }
func (a *acc) mean() float64 {
	if a.n == 0 {
		return math.NaN()
	}
	return a.sum / float64(a.n)
}
func (a *acc) ci() float64 {
	if a.n < 2 {
		return math.NaN()
	}
	m := a.mean()
	v := (a.sum2 - float64(a.n)*m*m) / float64(a.n-1)
	return 1.96 * math.Sqrt(math.Max(0, v)/float64(a.n))
}

func part1(out []*gameData) {
	const buckets = 5
	var byPos [buckets]acc
	var byPosRival [buckets]acc
	var ppcPos [buckets]acc
	var minPos, cntPos [buckets]int
	byOwned := map[int]*acc{}
	byWinSt := map[int]*acc{}
	shareSt := map[int]*acc{}
	ppcSt := map[int]*acc{}
	var allQ []float64
	for _, g := range out {
		if g == nil {
			continue
		}
		for _, r := range g.rows {
			allQ = append(allQ, r.q)
		}
	}
	for _, g := range out {
		if g == nil {
			continue
		}
		for _, r := range g.rows {
			bk := r.pos * buckets / r.n
			cntPos[bk]++
			if r.winner == "" || r.price <= r.minBid {
				minPos[bk]++
			}
			if r.hasResid {
				byPos[bk].add(r.resid)
				if !r.winnerIsUs {
					byPosRival[bk].add(r.resid)
				}
				ob := int(r.ownedShare * 4)
				if ob > 3 {
					ob = 3
				}
				if byOwned[ob] == nil {
					byOwned[ob] = &acc{}
				}
				byOwned[ob].add(r.resid)
				if byWinSt[r.winnerStores] == nil {
					byWinSt[r.winnerStores] = &acc{}
				}
				byWinSt[r.winnerStores].add(r.resid)
			}
			if r.ppcNorm > 0 && r.winner != "" {
				ppcPos[bk].add(r.ppcNorm)
			}
			if r.winner != "" && !r.winnerIsUs && r.price > r.minBid {
				if shareSt[r.winnerStores] == nil {
					shareSt[r.winnerStores], ppcSt[r.winnerStores] = &acc{}, &acc{}
				}
				shareSt[r.winnerStores].add(r.cashShare)
				ppcSt[r.winnerStores].add(r.ppcNorm)
			}
		}
	}
	fmt.Println("PART 1: quality-adjusted price over the sale (residual of log price on log customers, per game; 0 = the game's average for that quality)")
	fmt.Printf("%-14s %6s %18s %18s %16s %10s\n", "sale position", "rounds", "resid all", "resid rival-won", "ppc/median", "unsold|min")
	for bk := 0; bk < buckets; bk++ {
		fmt.Printf("%3d-%3d%%       %6d %+8.3f ±%.3f   %+8.3f ±%.3f   %6.2f ±%.2f   %5.1f%%\n", bk*100/buckets, (bk+1)*100/buckets, cntPos[bk],
			byPos[bk].mean(), byPos[bk].ci(), byPosRival[bk].mean(), byPosRival[bk].ci(), ppcPos[bk].mean(), ppcPos[bk].ci(),
			100*float64(minPos[bk])/math.Max(1, float64(cntPos[bk])))
	}
	fmt.Println("\nby share of houses already owning a store:")
	for ob := 0; ob < 4; ob++ {
		if a := byOwned[ob]; a != nil {
			fmt.Printf("  %3d-%3d%%  n=%5d resid %+.3f ±%.3f\n", ob*25, (ob+1)*25, a.n, a.mean(), a.ci())
		}
	}
	fmt.Println("\nby the winner's store count before the round:")
	for st := 0; st < 4; st++ {
		if a := byWinSt[st]; a != nil {
			fmt.Printf("  %d stores  n=%5d resid %+.3f ±%.3f", st, a.n, a.mean(), a.ci())
			if s := shareSt[st]; s != nil {
				fmt.Printf("   rival winners: price/cash %.3f ±%.3f  ppc/median %.2f ±%.2f (n=%d)", s.mean(), s.ci(), ppcSt[st].mean(), ppcSt[st].ci(), s.n)
			}
			fmt.Println()
		}
	}
	fmt.Println()
}

// ---------- part 2 ----------

func part2(out []*gameData) {
	type key struct {
		model, subset string
		bk            int
	}
	errs := map[key]*acc{}
	abs := map[key]*acc{}
	logAbs := map[key]*acc{}
	models := map[string]bool{}
	const buckets = 5
	count := map[string]int{}
	flips := map[string]int{}
	flipBidToSkip := map[string]int{}
	flipSkipToBid := map[string]int{}
	capDiff := map[string]*acc{}
	nDec := 0
	amtDiff := map[string]*acc{}
	winFlips, gainWins, wins := map[string]int{}, map[string]int{}, map[string]int{}
	paid := map[string]float64{}
	type top2 struct {
		n, capOK, nBid, win, worthOK int
		price, cap, amt, worth       float64
	}
	t2 := map[string]*top2{}
	for _, g := range out {
		if g == nil {
			continue
		}
		name := map[int64]string{}
		for nm, id := range g.ids {
			name[id] = nm
		}
		firstPreds := map[int64][]spice.LadderPred{}
		for _, sn := range g.probes {
			if len(sn.Preds) > 0 && firstPreds[sn.Round] == nil {
				firstPreds[sn.Round] = sn.Preds
			}
		}
		first := map[int64]bool{}
		last := map[int64]spice.LadderSnap{}
		for _, sn := range g.probes {
			if sn.Decision != nil {
				last[sn.Round] = sn
			}
			if first[sn.Round] || len(sn.Preds) == 0 {
				continue
			}
			first[sn.Round] = true
			for _, p := range sn.Preds {
				nm := name[p.StoreID]
				if nm == "" {
					continue
				}
				target, cens := targetOf(g, nm, p.StoreID)
				bk := sn.Closed * buckets / max(1, sn.Closed+sn.Left)
				if bk >= buckets {
					bk = buckets - 1
				}
				subsets := []string{"all"}
				if !cens {
					subsets = append(subsets, "uncensored")
				}
				if p.Open {
					subsets = append(subsets, "open")
					if w := g.won[nm]; w != "" && w != g.us {
						subsets = append(subsets, "open w:"+stratOf(w))
					}
					rank := 0
					for _, o := range sn.Preds {
						if o.Pi > p.Pi {
							rank++
						}
					}
					if rank < 2 {
						subsets = append(subsets, "open top2")
					}
				} else {
					subsets = append(subsets, "future")
					if !cens {
						subsets = append(subsets, "future-unc")
					}
				}
				for _, sub := range subsets {
					count[sub]++
				}
				for m, pr := range p.Price {
					models[m] = true
					for _, sub := range subsets {
						for _, b := range []int{bk, -1} {
							k := key{m, sub, b}
							if errs[k] == nil {
								errs[k], abs[k], logAbs[k] = &acc{}, &acc{}, &acc{}
							}
							e := pr - target
							errs[k].add(e)
							abs[k].add(math.Abs(e))
							logAbs[k].add(math.Abs(math.Log(math.Max(1, pr)) - math.Log(math.Max(1, target))))
						}
					}
				}
			}
		}
		for rid, sn := range last {
			nDec++
			base := sn.Decision["M0"]
			// The open store's outcome: the top rival bid on it (its winning price, or what spice saw).
			var top float64
			var openPi float64
			for _, p := range firstPreds[rid] {
				if p.Open {
					top, _ = targetOf(g, name[p.StoreID], p.StoreID)
					openPi = p.Pi
				}
			}
			rank, openName := 0, ""
			for _, p := range firstPreds[rid] {
				if p.Open {
					openName = name[p.StoreID]
				}
				if p.Pi > openPi {
					rank++
				}
			}
			if w := g.won[openName]; rank < 2 && w != "" && w != g.us {
				for m, d := range sn.Decision {
					if t2[m] == nil {
						t2[m] = &top2{}
					}
					t := t2[m]
					t.n++
					t.price += top
					t.cap += d.Cap
					t.worth += d.Worth
					if d.Cap > top {
						t.capOK++
					}
					if d.Worth > top {
						t.worthOK++
					}
					if d.Bid {
						t.amt += float64(d.Amount)
						t.nBid++
						if float64(d.Amount) > top {
							t.win++
						}
					}
				}
			}
			baseWin := base.Bid && float64(base.Amount) > top
			for m, d := range sn.Decision {
				win := d.Bid && float64(d.Amount) > top
				if amtDiff[m] == nil {
					amtDiff[m] = &acc{}
				}
				if d.Bid && base.Bid {
					amtDiff[m].add(float64(d.Amount - base.Amount))
				}
				if win != baseWin {
					winFlips[m]++
					if win {
						gainWins[m]++
					}
				}
				if win {
					paid[m] += float64(d.Amount)
					wins[m]++
				}
			}
			for m, d := range sn.Decision {
				models[m] = true
				if capDiff[m] == nil {
					capDiff[m] = &acc{}
				}
				capDiff[m].add(d.Cap - base.Cap)
				if d.Bid != base.Bid {
					flips[m]++
					if base.Bid {
						flipBidToSkip[m]++
					} else {
						flipSkipToBid[m]++
					}
				}
			}
		}
	}
	var ms []string
	for m := range models {
		ms = append(ms, m)
	}
	sort.Strings(ms)
	fmt.Println("PART 2: predicted top rival bid vs outcome. Target: a rival's winning price; the minimum bid if unsold; when spice")
	fmt.Println("won, the top rival bid it saw (censored, a lower bound). open = the round on sale (drives the bid amount),")
	fmt.Println("future = the stores still to come (drive the cap through v2Worth).")
	for _, sub := range []string{"all", "uncensored", "open", "future", "future-unc"} {
		fmt.Printf("\n[%s] %d store-round predictions\n", sub, count[sub])
		fmt.Printf("%-6s %18s %18s %9s |", "model", "MAE", "bias", "|log|")
		for bk := 0; bk < buckets; bk++ {
			fmt.Printf(" %5s%3d%%", "bias", bk*100/buckets)
		}
		fmt.Println()
		for _, m := range ms {
			k := key{m, sub, -1}
			if abs[k] == nil {
				continue
			}
			fmt.Printf("%-6s %9.0f ±%6.0f %9.0f ±%6.0f %9.3f |", m, abs[k].mean(), abs[k].ci(), errs[k].mean(), errs[k].ci(), logAbs[k].mean())
			for bk := 0; bk < buckets; bk++ {
				if a := errs[key{m, sub, bk}]; a != nil {
					fmt.Printf(" %+9.0f", a.mean())
				} else {
					fmt.Printf(" %9s", "-")
				}
			}
			fmt.Println()
		}
	}
	var extra []string
	for sub, n := range count {
		if strings.HasPrefix(sub, "open ") && n >= 5 {
			extra = append(extra, sub)
		}
	}
	sort.Strings(extra)
	fmt.Println("\nOPEN STORE by who won it (winner's strategy, offline diagnostics only) and spice's top-2 targets by pi:")
	for _, sub := range extra {
		fmt.Printf("[%s] n=%d:", sub, count[sub])
		for _, m := range []string{"M0", "S0", "M6", "S6", "SQ", "SP", "MS", "SS"} {
			if a := abs[key{m, sub, -1}]; a != nil {
				fmt.Printf("  %s %.0f/%+.0f", m, a.mean(), errs[key{m, sub, -1}].mean())
			}
		}
		fmt.Println("   (MAE/bias)")
	}
	fmt.Printf("\nDECISIONS at the last look before each round closed while spice did not lead it (%d rounds):\n", nDec)
	for _, m := range ms {
		if capDiff[m] == nil {
			continue
		}
		fmt.Printf("%-6s flips %4d (%5.1f%%): bid->skip %3d, skip->bid %3d; cap - M0 cap %+7.0f ±%.0f\n", m, flips[m],
			100*float64(flips[m])/math.Max(1, float64(nDec)), flipBidToSkip[m], flipSkipToBid[m], capDiff[m].mean(), capDiff[m].ci())
	}
	fmt.Println("\nBID AMOUNT at that look (vs the top rival bid on the store; static: the room's bids as they were):")
	for _, m := range ms {
		if amtDiff[m] == nil {
			continue
		}
		fmt.Printf("%-6s amount - M0 amount %+7.0f ±%5.0f; would win %4d rounds (%d flips vs M0, %d gained), mean price %.0f\n", m,
			amtDiff[m].mean(), amtDiff[m].ci(), wins[m], winFlips[m], gainWins[m], paid[m]/math.Max(1, float64(wins[m])))
	}
	fmt.Println("\nTOP-2 TARGETS LOST to a rival (open store among spice's two highest pi, a rival won it): could spice have")
	fmt.Println("valued it above the winning price (worth = v2Worth), afforded it (cap = bidCap: worth, budget guards, cash), and")
	fmt.Println("would its bid have beaten it (static)?")
	for _, m := range ms {
		t := t2[m]
		if t == nil || t.n == 0 {
			continue
		}
		fmt.Printf("%-6s n %3d  price %7.0f  worth %7.0f  worth>price %5.1f%%  cap %7.0f  cap>price %5.1f%%  bid %5.1f%%  amount %7.0f  would win %5.1f%%\n", m, t.n,
			t.price/float64(t.n), t.worth/float64(t.n), 100*float64(t.worthOK)/float64(t.n), t.cap/float64(t.n), 100*float64(t.capOK)/float64(t.n), 100*float64(t.nBid)/float64(t.n),
			t.amt/math.Max(1, float64(t.nBid)), 100*float64(t.win)/float64(t.n))
	}
	for _, m := range ms {
		if a := abs[key{m, "all", -1}]; a != nil {
			fmt.Printf("LAB_METRIC mae_%s=%.0f\n", strings.ToLower(m), a.mean())
		}
		if a := abs[key{m, "future-unc", -1}]; a != nil {
			fmt.Printf("LAB_METRIC maefu_%s=%.0f\n", strings.ToLower(m), a.mean())
		}
	}
}

// targetOf: what a store went for, as the top rival bid. censored = spice won it.
func targetOf(g *gameData, store string, id int64) (float64, bool) {
	w := g.won[store]
	minBid := float64(max(1, g.minBid))
	switch {
	case w == "":
		return math.Max(minBid, float64(g.high[id])), false
	case w == g.us:
		return math.Max(minBid, float64(g.high[id])), true
	default:
		return math.Max(minBid, float64(g.price[store])), false
	}
}

// ---------- helpers ----------

// stratOf: a house name without its copy number (covaliu-3 -> covaliu).
func stratOf(house string) string {
	if i := strings.LastIndexByte(house, '-'); i > 0 {
		if _, err := strconv.Atoi(house[i+1:]); err == nil {
			return house[:i]
		}
	}
	return house
}

func ols(x, y []float64) (a, b float64) {
	n := float64(len(x))
	if n < 2 {
		return 0, 0
	}
	var sx, sy, sxx, sxy float64
	for i := range x {
		sx += x[i]
		sy += y[i]
		sxx += x[i] * x[i]
		sxy += x[i] * y[i]
	}
	d := n*sxx - sx*sx
	if d == 0 {
		return sy / n, 0
	}
	b = (n*sxy - sx*sy) / d
	a = (sy - b*sx) / n
	return a, b
}

func median(xs []float64) float64 {
	if len(xs) == 0 {
		return 0
	}
	c := append([]float64(nil), xs...)
	sort.Float64s(c)
	if len(c)%2 == 1 {
		return c[len(c)/2]
	}
	return (c[len(c)/2-1] + c[len(c)/2]) / 2
}

func parseLineup(s string) ([]entry, error) {
	var out []entry
	for _, part := range strings.FieldsFunc(s, func(r rune) bool { return r == ',' || r == '+' }) {
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}
		e := entry{count: 1}
		if i := strings.LastIndex(part, ":"); i >= 0 {
			c, err := strconv.Atoi(part[i+1:])
			if err != nil || c < 1 {
				return nil, fmt.Errorf("lineup %q: bad count", part)
			}
			e.count, part = c, part[:i]
		}
		e.label = part
		if i := strings.Index(part, "@"); i >= 0 {
			raw, err := os.ReadFile(part[i+1:])
			if err != nil {
				return nil, err
			}
			e.params, part = raw, part[:i]
		}
		e.name = part
		if _, err := core.New(e.name, e.params, 1); err != nil {
			return nil, err
		}
		out = append(out, e)
	}
	if len(out) == 0 {
		return nil, fmt.Errorf("empty lineup")
	}
	return out, nil
}

func parseRange(s string) (int64, int64, error) {
	lo, hi, ok := strings.Cut(s, "-")
	a, err1 := strconv.ParseInt(lo, 10, 64)
	b := a
	var err2 error
	if ok {
		b, err2 = strconv.ParseInt(hi, 10, 64)
	}
	if err1 != nil || err2 != nil || a < 0 || b < a {
		return 0, 0, fmt.Errorf("bad range %q", s)
	}
	return a, b, nil
}

func applySets(cfg *core.GameConfig, sets []string) error {
	if len(sets) == 0 {
		return nil
	}
	raw, _ := json.Marshal(cfg)
	fields := map[string]json.RawMessage{}
	_ = json.Unmarshal(raw, &fields)
	for _, kv := range sets {
		k, v, ok := strings.Cut(kv, "=")
		if _, known := fields[k]; !ok || !known {
			return fmt.Errorf("--set %q: unknown game setting", kv)
		}
		if !json.Valid([]byte(v)) {
			v = strconv.Quote(v)
		}
		fields[k] = json.RawMessage(v)
	}
	raw, _ = json.Marshal(fields)
	return json.Unmarshal(raw, cfg)
}

func fatal(err error) {
	fmt.Fprintln(os.Stderr, "auctioneval:", err)
	os.Exit(1)
}
