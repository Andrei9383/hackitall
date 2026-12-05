package spice_test

// Card #80: the "cash cliff" experiment (rival covaliu measured that their bot, left with 3k after the auction,
// ends at 0.18M where 5k left ends at 2.11M). This replays a real league game with the auction result fixed
// (sim.Options.Awards) and only spice's price changed, so spice starts PLAYING with exactly R cash on the same
// stores, same rivals, same seats. It is an experiment, not a unit test: it runs only with SPICE_CASHCLIFF set.
//
//	SPICE_CASHCLIFF=1 CC_ROOMS=control,allin CC_TICKS=50,500 CC_GAMES=16 CC_SEED=80000 \
//	  go test ./internal/spice -run TestCashCliff -v -timeout 60m
//
// Variants: "own" = spice keeps the stores it won; "one" = spice keeps only the store it paid most for (the other
// stays unsold), as in covaliu's measurement. Reported per R: mean score, paired change vs R = CC_REF (default
// 40000) in the same game, games below -25 % of that reference, the tick-0/1 contract spend and the spend of the
// first 10 ticks (sign cost = price x qty x duration, as sent).

import (
	"encoding/json"
	"fmt"
	"math"
	"math/rand"
	"os"
	"sort"
	"strconv"
	"strings"
	"sync"
	"testing"

	_ "hackitall/bot/internal/all"
	"hackitall/bot/internal/core"
	"hackitall/bot/internal/sim"
	"hackitall/bot/internal/spice"
	"hackitall/bot/maps"
)

type ccMeter struct {
	core.Strategy
	t01, t10 int64
	trace    bool
	wc       int64 // auction working-capital reserve at the last auction call
	desp     bool  // the never-DNQ panic was on in some auction call
}

func (m *ccMeter) Act(o *core.Obs) ([]core.Action, int64) {
	if o.Phase == core.Auction && len(o.Open) > 0 {
		if wc, d := spice.AuctionReserveForTest(m.Strategy, o); wc > 0 {
			m.wc = wc
			m.desp = m.desp || d
		}
	}
	acts, wake := m.Strategy.Act(o)
	if m.trace && o.Phase == core.Playing && o.Tick <= 120 {
		nq, na := 0, 0
		for _, c := range o.Contracts {
			if c.Status == core.Queued {
				nq++
			} else if c.Status == core.Active {
				na++
			}
		}
		stock := []int{}
		for _, ms := range o.Mine {
			stock = append(stock, ms.Stock)
		}
		if o.Why == core.WhyTick {
			price := []int64{}
			for _, ms := range o.Mine {
				price = append(price, ms.Price)
			}
			fmt.Printf("CCT t=%d bal=%d q=%d a=%d stock=%v price=%v acts=%d\n", o.Tick, o.Balance, nq, na, stock, price, len(acts))
		}
		for _, a := range acts {
			switch a.Kind {
			case core.Sign:
				fmt.Printf("CCT t=%d bal=%d q=%d a=%d stock=%v SIGN sup=%d store=%d qty=%d price=%d dur=%d cost=%d\n", o.Tick, o.Balance, nq, na, stock, a.Supplier, a.Store, a.Qty, a.Price, a.Dur, a.Price*int64(a.Qty)*int64(a.Dur))
			case core.Cancel:
				fmt.Printf("CCT t=%d bal=%d q=%d a=%d stock=%v CANCEL %d %s\n", o.Tick, o.Balance, nq, na, stock, a.Contract, a.Tag)
			case core.SetPrice:
				fmt.Printf("CCT t=%d bal=%d q=%d a=%d stock=%v PRICE store=%d %d\n", o.Tick, o.Balance, nq, na, stock, a.Store, a.Price)
			}
		}
	}
	if o.Phase == core.Playing {
		for _, a := range acts {
			if a.Kind == core.Sign {
				c := a.Price * int64(a.Qty) * int64(a.Dur)
				if o.Tick <= 1 {
					m.t01 += c
				}
				if o.Tick <= 10 {
					m.t10 += c
				}
			}
		}
	}
	return acts, wake
}

func ccEnvInts(name, def string) []int64 {
	v := os.Getenv(name)
	if v == "" {
		v = def
	}
	var out []int64
	for _, s := range strings.Split(v, ",") {
		n, err := strconv.ParseInt(strings.TrimSpace(s), 10, 64)
		if err == nil {
			out = append(out, n)
		}
	}
	return out
}

// ccLineup is arena/gauntlet.py's room lineup with spice in the first seat.
func ccLineup(room string) [][2]interface{} {
	mid := [][2]interface{}{{"vanilla-opus-v2", 5}}
	switch room {
	case "control":
	case "mirror":
		mid = [][2]interface{}{{"spice", 4}, {"vanilla-opus-v2", 1}}
	default:
		mid = [][2]interface{}{{room, 4}, {"vanilla-opus-v2", 1}}
	}
	l := [][2]interface{}{{"spice", 1}, {"vanilla-gemini-v2", 5}}
	l = append(l, mid...)
	return append(l, [][2]interface{}{{"vanilla-gemini", 3}, {"vanilla-opus", 2}, {"creeper", 1}, {"profitmax", 1},
		{"scavenger", 1}, {"sniper", 1}}...)
}

// ccHouses builds the houses exactly as bot/cmd/league does for game seed gseed (latency 20-120, skew 10).
func ccHouses(t *testing.T, room string, gseed int64) []sim.House {
	rng := rand.New(rand.NewSource(gseed))
	var hs []sim.House
	named := map[string]int{}
	for _, en := range ccLineup(room) {
		name, count := en[0].(string), en[1].(int)
		var params json.RawMessage
		if n, path, ok := strings.Cut(name, "@"); ok { // an adversary with params: covaliu@../../params/zoo/x.json
			raw, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			name, params = n, raw
		}
		for k := 0; k < count; k++ {
			s, err := core.New(name, params, rng.Int63())
			if err != nil {
				t.Fatal(err)
			}
			named[name]++
			h := sim.House{Name: fmt.Sprintf("%s-%d", name, named[name]), Strategy: s, LatencyMs: 20 + rng.Int63n(101)}
			h.ClockSkewMs = rng.Int63n(21) - 10
			hs = append(hs, h)
		}
	}
	rng.Shuffle(len(hs), func(i, j int) { hs[i], hs[j] = hs[j], hs[i] })
	return hs
}

type ccCell struct {
	score, rank, chg, t01, t10, cash []float64
	tail                             int
}

func TestCashCliff(t *testing.T) {
	if os.Getenv("SPICE_CASHCLIFF") == "" {
		t.Skip("experiment: set SPICE_CASHCLIFF=1")
	}
	rooms := strings.Split(envOr("CC_ROOMS", "control,allin"), ",")
	ticks := ccEnvInts("CC_TICKS", "50,500")
	games := int(ccEnvInts("CC_GAMES", "8")[0])
	seed := ccEnvInts("CC_SEED", "80000")[0]
	rs := ccEnvInts("CC_R", "-1,1000,2000,3000,4000,5000,8000,15000,25000,40000,200000") // -1 = natural
	ref := ccEnvInts("CC_REF", "40000")[0]
	suite, err := maps.Suite(envOr("CC_SUITE", "finals40"))
	if err != nil {
		t.Fatal(err)
	}
	variants := strings.Split(envOr("CC_VARIANTS", "own,one"), ",")
	workers := 8
	if v, _ := strconv.Atoi(os.Getenv("LAB_CPUS")); v > 0 {
		workers = v
	}

	type key struct {
		room, variant string
		T, R          int64
	}
	type gameKey struct {
		room, variant string
		T, gi         int64
	}
	cells := map[key]*ccCell{}
	refScore := map[gameKey]float64{}
	scores := map[key]map[int64]float64{}
	natCash := map[[2]interface{}][]float64{}
	var mu sync.Mutex
	type job struct {
		room string
		T    int64
		gi   int
	}
	jobs := make(chan job)
	var wg sync.WaitGroup
	for w := 0; w < workers; w++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for j := range jobs {
				gseed := seed + int64(j.gi)
				m := suite[j.gi%len(suite)].Build(int64(1 + j.gi/len(suite)))
				cfg := core.DefaultGameConfig()
				cfg.PlayingTicks = int(j.T)
				opt := sim.Options{Seed: gseed, MapVisible: true, HideTicks: true, JitterMs: 10}
				oh := ccHouses(t, j.room, gseed)
				var om *ccMeter
				for i := range oh {
					if oh[i].Name == "spice-1" {
						om = &ccMeter{Strategy: oh[i].Strategy}
						oh[i].Strategy = om
					}
				}
				orig, err := sim.Run(m, cfg, oh, opt)
				if err != nil {
					t.Error(err)
					continue
				}
				var base, mine []sim.Award
				for _, r := range orig.Rounds {
					if r.Winner == "" {
						continue
					}
					a := sim.Award{Store: r.Store, House: r.Winner, Price: r.Price}
					if r.Winner == "spice-1" {
						mine = append(mine, a)
					} else {
						base = append(base, a)
					}
				}
				var paid int64
				for _, a := range mine {
					paid += a.Price
				}
				mu.Lock()
				natCash[[2]interface{}{j.room, j.T}] = append(natCash[[2]interface{}{j.room, j.T}], float64(cfg.StartingBalance-paid))
				for _, h := range orig.Houses {
					if h.Name == "spice-1" {
						fmt.Printf("CCN room=%s T=%d game=%d map=%s stores=%d cash=%d wc=%d desperate=%v score=%d rank=%d\n", j.room, j.T, j.gi,
							m.Name, len(mine), cfg.StartingBalance-paid, om.wc, om.desp, h.Score, h.Rank)
					}
				}
				mu.Unlock()
				if len(mine) == 0 {
					continue // DNQ in the original game: nothing to replay
				}
				sort.Slice(mine, func(a, b int) bool { return mine[a].Price > mine[b].Price })
				for _, variant := range variants {
					sel := mine
					if variant == "one" {
						sel = mine[:1]
					}
					var selPaid int64
					for _, a := range sel {
						selPaid += a.Price
					}
					for _, R := range rs {
						target := cfg.StartingBalance - R
						if R < 0 {
							target = selPaid // R < 0: what spice really paid for these stores
						}
						aw := append([]sim.Award(nil), base...)
						var sum int64
						for i, a := range sel {
							p := target / int64(len(sel))
							if selPaid > 0 {
								p = int64(math.Round(float64(a.Price) * float64(target) / float64(selPaid)))
							}
							if i == len(sel)-1 {
								p = target - sum
							}
							sum += p
							aw = append(aw, sim.Award{Store: a.Store, House: a.House, Price: p})
						}
						hs := ccHouses(t, j.room, gseed)
						var meter *ccMeter
						for i := range hs {
							if hs[i].Name == "spice-1" {
								meter = &ccMeter{Strategy: hs[i].Strategy,
									trace: os.Getenv("CC_TRACE") == fmt.Sprintf("%s/%d/%s/%d/%d", j.room, j.T, variant, R, j.gi)}
								hs[i].Strategy = meter
							}
						}
						o2 := opt
						o2.Awards = aw
						res, err := sim.Run(m, cfg, hs, o2)
						if err != nil {
							t.Error(err)
							continue
						}
						for _, h := range res.Houses {
							if h.Name != "spice-1" {
								continue
							}
							k := key{j.room, variant, j.T, R}
							mu.Lock()
							c := cells[k]
							if c == nil {
								c = &ccCell{}
								cells[k] = c
								scores[k] = map[int64]float64{}
							}
							c.score = append(c.score, float64(h.Score))
							c.cash = append(c.cash, float64(cfg.StartingBalance-target))
							c.rank = append(c.rank, float64(h.Rank))
							c.t01 = append(c.t01, float64(meter.t01))
							c.t10 = append(c.t10, float64(meter.t10))
							scores[k][int64(j.gi)] = float64(h.Score)
							if os.Getenv("CC_VERBOSE") != "" {
								fmt.Printf("CCG %s T=%d %s R=%d game=%d stores=%d score=%d rank=%d t01=%d t10=%d sold=%d stockout=%d rating=%.2f rejected=%d pen=%d\n",
									j.room, j.T, variant, R, j.gi, h.Stores, h.Score, h.Rank, meter.t01, meter.t10, h.Tel.Sold,
									h.Tel.StockoutTicks, h.Tel.FinalRating, h.Tel.Rejected, h.Tel.CancelPenalty)
							}
							if R == ref {
								refScore[gameKey{j.room, variant, j.T, int64(j.gi)}] = float64(h.Score)
							}
							mu.Unlock()
						}
					}
				}
			}
		}()
	}
	for _, room := range rooms {
		for _, T := range ticks {
			for gi := 0; gi < games; gi++ {
				jobs <- job{room, T, gi}
			}
		}
	}
	close(jobs)
	wg.Wait()

	var keys []key
	for k := range cells {
		keys = append(keys, k)
	}
	sort.Slice(keys, func(a, b int) bool {
		x, y := keys[a], keys[b]
		if x.room != y.room {
			return x.room < y.room
		}
		if x.T != y.T {
			return x.T < y.T
		}
		if x.variant != y.variant {
			return x.variant < y.variant
		}
		return x.R < y.R
	})
	for _, room := range rooms {
		for _, T := range ticks {
			nc := natCash[[2]interface{}{room, T}]
			sort.Float64s(nc)
			if len(nc) > 0 {
				fmt.Printf("CC natural post-auction cash room=%s T=%d: n=%d min=%.0f p10=%.0f median=%.0f mean=%.0f\n",
					room, T, len(nc), nc[0], nc[len(nc)/10], nc[len(nc)/2], mean(nc))
			}
		}
	}
	fmt.Printf("CC %-9s %4s %-4s %6s %3s %8s %10s %10s %6s %9s %9s %5s %9s %9s\n", "room", "T", "var", "R", "n", "cash",
		"score", "score-cash", "rank", "chg_ref", "ci95", "tail", "sign_t01", "sign_t10")
	for _, k := range keys {
		c := cells[k]
		var chg []float64
		tail := 0
		for gi, s := range scores[k] {
			if r, ok := refScore[gameKey{k.room, k.variant, k.T, gi}]; ok && r != 0 {
				x := (s - r) / math.Abs(r)
				chg = append(chg, x)
				if x < -0.25 {
					tail++
				}
			}
		}
		m, ci := meanCI95(chg)
		fmt.Printf("CC %-9s %4d %-4s %6d %3d %8.0f %10.0f %10.0f %6.2f %+8.1f%% %8.1f%% %5d %9.0f %9.0f\n", k.room, k.T,
			k.variant, k.R, len(c.score), mean(c.cash), mean(c.score), mean(c.score)-mean(c.cash), mean(c.rank), 100*m,
			100*ci, tail, mean(c.t01), mean(c.t10))
	}
}

func envOr(k, d string) string {
	if v := os.Getenv(k); v != "" {
		return v
	}
	return d
}

func mean(x []float64) float64 {
	if len(x) == 0 {
		return 0
	}
	s := 0.0
	for _, v := range x {
		s += v
	}
	return s / float64(len(x))
}

func meanCI95(x []float64) (float64, float64) {
	n := float64(len(x))
	if n < 2 {
		return mean(x), 0
	}
	m := mean(x)
	v := 0.0
	for _, y := range x {
		v += (y - m) * (y - m)
	}
	return m, 1.96 * math.Sqrt(v/(n-1)/n)
}
