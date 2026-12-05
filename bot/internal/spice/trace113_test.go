package spice_test

// Card #113 diagnostic (skipped unless C113_TRACE is set): replays one league game with the ladder probe attached
// (the setup of bot/cmd/league with --preset finals --map-visible: latencies 20-120 ms, clock skew ±10 ms, jitter
// 10 ms, the game length hidden) and prints, per auction round: the store on sale, its static customers, who won it
// at what price, our top bid attempt, and for each probe model (M0 = main's auction v2, SQ = ladder-sq) spice's cap,
// worth, H x pi, rule 2's "wanted" and the price that model gives the best stores still to come.
//
//	C113_TRACE=1 C113_LINEUP='spice@/abs/bot/params/ladder-sq.json:1+...' C113_SEED=86000 C113_GAME=40 \
//	    C113_SUITE=finals40 C113_TICKS=500 go test ./internal/spice -run TestTrace113 -v
//
// The decisions are the last look before the round closed, at the state of the game being played (the first lineup
// entry's params decide what spice actually does). C113_MODELS (default "M0,SQ") picks the models; C113_TOP (default
// 4) how many stores to come are shown.

import (
	"encoding/json"
	"fmt"
	"math"
	"math/rand"
	"os"
	"sort"
	"strconv"
	"strings"
	"testing"

	_ "hackitall/bot/internal/all"
	"hackitall/bot/internal/core"
	"hackitall/bot/internal/sim"
	"hackitall/bot/internal/spice"
	"hackitall/bot/maps"
)

func env113(k, d string) string {
	if v := os.Getenv(k); v != "" {
		return v
	}
	return d
}

func TestTrace113(t *testing.T) {
	if os.Getenv("C113_TRACE") == "" {
		t.Skip("diagnostic: set C113_TRACE=1")
	}
	lineup := env113("C113_LINEUP", "spice:1+vanilla-gemini-v2:5+vanilla-opus-v2:5+vanilla-gemini:3+vanilla-opus:2+creeper:1+profitmax:1+scavenger:1+sniper:1")
	seed, _ := strconv.ParseInt(env113("C113_SEED", "86000"), 10, 64)
	gi, _ := strconv.Atoi(env113("C113_GAME", "0"))
	ticks, _ := strconv.Atoi(env113("C113_TICKS", "500"))
	nTop, _ := strconv.Atoi(env113("C113_TOP", "4"))
	models := strings.Split(env113("C113_MODELS", "M0,SQ"), ",")
	suite, err := maps.Suite(env113("C113_SUITE", "finals40"))
	if err != nil {
		t.Fatal(err)
	}
	gseed := seed + int64(gi)
	rng := rand.New(rand.NewSource(gseed))
	m, cfg := suite[gi%len(suite)].Build(int64(1+gi/len(suite))), core.DefaultGameConfig()
	cfg.PlayingTicks = ticks
	cfg.AuctionRoundDurationSeconds, cfg.TickIntervalMs, cfg.AuctionStrategy = 10, 2000, "SEQUENTIAL"
	var houses []sim.House
	named := map[string]int{}
	var snaps []spice.LadderSnap
	fits := map[int64]string{} // round -> the room fit when it was first seen
	var usSp *spice.Spice
	usName := ""
	for _, part := range strings.FieldsFunc(lineup, func(r rune) bool { return r == ',' || r == '+' }) {
		count := 1
		if i := strings.LastIndex(part, ":"); i >= 0 {
			count, _ = strconv.Atoi(part[i+1:])
			part = part[:i]
		}
		var params json.RawMessage
		if i := strings.Index(part, "@"); i >= 0 {
			raw, err := os.ReadFile(part[i+1:])
			if err != nil {
				t.Fatal(err)
			}
			params, part = raw, part[:i]
		}
		for k := 0; k < count; k++ {
			s, err := core.New(part, params, rng.Int63())
			if err != nil {
				t.Fatal(err)
			}
			named[part]++
			h := sim.House{Name: fmt.Sprintf("%s-%d", part, named[part]), Strategy: s, LatencyMs: 20 + rng.Int63n(101)}
			h.ClockSkewMs = rng.Int63n(21) - 10
			if usName == "" {
				usName = h.Name
				if sp, ok := s.(*spice.Spice); ok {
					usSp = sp
					sp.SetLadderProbe(func(snap spice.LadderSnap) {
						snaps = append(snaps, snap)
						if _, ok := fits[snap.Round]; !ok {
							a, b, ok, n, ppc := spice.LadderFitForTest(sp)
							fits[snap.Round] = fmt.Sprintf("fit ok=%v n=%d a=%.2f b=%.2f -> q100 %.0f q300 %.0f | room ppc %.1f -> q100 %.0f q300 %.0f",
								ok, n, a, b, math.Exp(a+b*math.Log(100)), math.Exp(a+b*math.Log(300)), ppc, 100*ppc, 300*ppc)
						}
					})
				}
			}
			houses = append(houses, h)
		}
	}
	rng.Shuffle(len(houses), func(i, j int) { houses[i], houses[j] = houses[j], houses[i] })
	res, err := sim.Run(m, cfg, houses, sim.Options{Seed: gseed, MapVisible: true, HideTicks: true, JitterMs: 10, BidLog: true})
	if err != nil {
		t.Fatal(err)
	}
	q := map[string]float64{}
	for _, z := range m.Zones {
		for _, s := range z.Stores {
			q[s] += float64(z.Population) / float64(len(z.Stores))
		}
	}
	idName := map[int64]string{}
	if usSp != nil {
		_, ids := usSp.LadderRivalHigh()
		for n, id := range ids {
			idName[id] = n
		}
	}
	type view struct {
		preds []spice.LadderPred
		dec   map[string]spice.LadderDecision
	}
	byStore := map[string]*view{}
	open := map[int64]string{}
	for _, s := range snaps {
		for _, p := range s.Preds {
			if p.Open {
				open[s.Round] = idName[p.StoreID]
			}
		}
		n := open[s.Round]
		if n == "" {
			continue
		}
		v := byStore[n]
		if v == nil {
			v = &view{}
			byStore[n] = v
		}
		if s.Preds != nil {
			v.preds = s.Preds
		}
		if s.Decision != nil {
			v.dec = s.Decision
		}
	}
	for _, h := range res.Houses {
		if h.Name == usName {
			fmt.Printf("us %s score %d stores %d customers %v\n", h.Name, h.Score, h.Stores, h.Customers)
		}
	}
	for i, rr := range res.Rounds {
		ours := int64(0)
		for _, b := range rr.Log {
			if b.House == usName && b.Amount > ours {
				ours = b.Amount
			}
		}
		fmt.Printf("r%02d %-24s q %5.0f winner %-20s price %6d | our top %6d\n", i, rr.Store, q[rr.Store], rr.Winner, rr.Price, ours)
		s := byStore[rr.Store]
		if s == nil {
			continue
		}
		for rid, n := range open {
			if n == rr.Store && fits[rid] != "" {
				fmt.Println("     " + fits[rid])
			}
		}
		var top []spice.LadderPred
		for _, p := range s.preds {
			if !p.Open {
				top = append(top, p)
			}
		}
		sort.Slice(top, func(a, b int) bool { return top[a].Q > top[b].Q })
		if len(top) > nTop {
			top = top[:nTop]
		}
		for _, mn := range models {
			line := fmt.Sprintf("     %-3s", mn)
			if d, ok := s.dec[mn]; ok {
				line += fmt.Sprintf(" cap %6.0f worth %7.0f hpi %7.0f want %-5v bid %-5v amt %6d", d.Cap, d.Worth, d.HPi, d.Wanted, d.Bid, d.Amount)
			} else {
				line += strings.Repeat(" ", 77)
			}
			for _, p := range top {
				line += fmt.Sprintf(" | %s q%4.0f %6.0f", strings.Fields(idName[p.StoreID] + " ?")[0][:3], p.Q, p.Price[mn])
			}
			fmt.Println(line)
		}
		if ours > 0 && rr.Winner != usName {
			line := fmt.Sprintf("LOST r%02d q %4.0f price %6d ours %6d", i, q[rr.Store], rr.Price, ours)
			for _, mn := range models {
				if d, ok := s.dec[mn]; ok {
					line += fmt.Sprintf(" | %s cap %6.0f amt %6d", mn, d.Cap, d.Amount)
				}
			}
			fmt.Println(line)
		}
	}
}
