package spice_test

// Card #86 diagnostic (skipped unless C86_TRACE is set): replays one league game with the ladder probe attached
// and prints, per auction round, the store on sale, who won it at what price, and what the ladder priced the
// best stores still to come at (models SQ and SS, i.e. ladder-sq / ladder-ss), plus spice's cap and worth for
// the store on sale. Game i of a run uses seed+i, the same map, seating, latencies and strategy seeds as
// bot/cmd/league (the setup is bot/cmd/auctioneval's playGame).
//
//	C86_TRACE=1 C86_LINEUP='spice@/abs/ladder-sq.json:1+...' C86_SEED=41 C86_GAME=20 C86_TICKS=500 \
//	    go test ./internal/spice -run TestTrace86 -v
//
// C86_MODELS (default "SQ,SS") picks the probe models shown.

import (
	"encoding/json"
	"fmt"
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

func env86(k, d string) string {
	if v := os.Getenv(k); v != "" {
		return v
	}
	return d
}

func TestTrace86(t *testing.T) {
	if os.Getenv("C86_TRACE") == "" {
		t.Skip("diagnostic: set C86_TRACE=1")
	}
	lineup := env86("C86_LINEUP", "spice:1+vanilla-gemini-v2:5+vanilla-opus-v2:5+vanilla-gemini:3+vanilla-opus:2+creeper:1+profitmax:1+scavenger:1+sniper:1")
	seed, _ := strconv.ParseInt(env86("C86_SEED", "41"), 10, 64)
	gi, _ := strconv.Atoi(env86("C86_GAME", "0"))
	ticks, _ := strconv.Atoi(env86("C86_TICKS", "500"))
	models := strings.Split(env86("C86_MODELS", "SQ,SS"), ",")
	suite, err := maps.Suite(env86("C86_SUITE", "finals40"))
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
	var usSp *spice.Spice
	usName := ""
	first := true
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
			if first {
				usName = h.Name
				if sp, ok := s.(*spice.Spice); ok {
					usSp = sp
					sp.SetLadderProbe(func(snap spice.LadderSnap) { snaps = append(snaps, snap) })
				}
				first = false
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
	// Per store on sale: the first-sight predictions and the last decision before it closed.
	type view struct {
		preds []spice.LadderPred
		dec   map[string]spice.LadderDecision
	}
	byStore := map[string]*view{}
	open := map[int64]string{}
	for _, s := range snaps {
		if s.Preds != nil {
			for _, p := range s.Preds {
				if p.Open {
					open[s.Round] = idName[p.StoreID]
				}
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
		fmt.Printf("r%02d %-24s q %5.0f winner %-22s price %6d second %6d\n", i, rr.Store, q[rr.Store], rr.Winner, rr.Price, rr.Second)
		ours := int64(0)
		for _, b := range rr.Log {
			if b.House == usName && b.Amount > ours {
				ours = b.Amount
			}
		}
		if ours > 0 {
			fmt.Printf("     our top bid %d\n", ours)
		}
		if s := byStore[rr.Store]; s != nil {
			var top []spice.LadderPred
			for _, p := range s.preds {
				if !p.Open {
					top = append(top, p)
				}
			}
			sort.Slice(top, func(a, b int) bool { return top[a].Q > top[b].Q })
			if len(top) > 4 {
				top = top[:4]
			}
			for _, mn := range models {
				line := fmt.Sprintf("     %-3s", mn)
				if d, ok := s.dec[mn]; ok {
					line += fmt.Sprintf(" cap %6.0f worth %7.0f bid %-5v", d.Cap, d.Worth, d.Bid)
				} else {
					line += "                                   "
				}
				for _, p := range top {
					line += fmt.Sprintf(" | q%4.0f %6.0f", p.Q, p.Price[mn])
				}
				fmt.Println(line)
			}
		}
	}
}
