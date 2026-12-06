package main

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"sort"
	"strings"
	"time"

	"hackitall/bot/internal/client"
	"hackitall/bot/internal/live"
)

// runCheck is `bot --check`: one look at the server with our key before a round, without playing.
// It prints identity, phase, auction settings, round trip and clock offset, and returns the problems found
// (empty = fit to play). It never opens the event stream unless asked: a second stream with our key would
// replace the stream of a bot that is already running.
func runCheck(ctx context.Context, server, apiKey string, n int, withStream bool) []string {
	var problems []string
	fail := func(format string, a ...any) {
		problems = append(problems, fmt.Sprintf(format, a...))
		fmt.Printf("  PROBLEM: "+format+"\n", a...)
	}
	c := client.New(server, apiKey)
	clock := &live.Clock{}
	dates := 0
	c.OnResponse = func(sent, recv int64, d time.Time) {
		dates++
		clock.Observe(sent, recv, d)
	}
	fmt.Printf("server   %s\n", server)

	me, err := c.Me(ctx)
	if err != nil {
		fail("GET /teams/me: %v (wrong URL or key?)", err)
		return problems
	}
	fmt.Printf("team     %s (%s), balance %d\n", me.TeamName, me.DisplayName, me.Balance)
	if me.TeamName == "" {
		fail("GET /teams/me returned no team name")
	}

	gs, err := c.GameState(ctx)
	if err != nil {
		fail("GET /game/state: %v", err)
		return problems
	}
	mine := 0
	for _, s := range gs.Stores {
		if s.Owner == me.TeamName {
			mine++
		}
	}
	fmt.Printf("game     %q phase %s tick %d: %d stores (%d ours), %d zones\n", gs.GameName, gs.Phase, gs.Tick,
		len(gs.Stores), mine, len(gs.Zones))
	withIDs := 0
	for _, z := range gs.Zones {
		if z.StoreIds != nil {
			withIDs++
		}
	}
	pick := "vortex"
	if withIDs == 0 {
		pick = "spice (rc2c-fix30)"
	}
	fmt.Printf("zones    %d of %d list storeIds: --strategy auto would play %s\n", withIDs, len(gs.Zones), pick)
	switch gs.Phase {
	case "LOBBY", "AUCTION", "PLAYING", "FINISHED":
	default:
		fail("unknown phase %q", gs.Phase)
	}
	if gs.Phase == "AUCTION" || gs.Phase == "PLAYING" {
		fmt.Println("  note: the game is already running: start the bot now (it joins mid-game)")
	}
	if a := gs.AuctionSettings; a != nil {
		fmt.Printf("auction  balance %d, rounds %d s, cooldown %d ms, poll %d ms, max %d stores/team, bids %d..%d\n",
			a.StartingBalance, a.RoundDurationSeconds, a.BidCooldownMs, a.PollIntervalMs, a.MaxStoresPerTeam, a.MinBid, a.MaxBid)
		if a.MaxStoresPerTeam <= 0 || a.RoundDurationSeconds <= 0 {
			fail("auction settings look empty: %+v", *a)
		}
	} else if gs.Phase != "FINISHED" {
		fail("no auctionSettings in /game/state")
	}
	if len(gs.Stores) == 0 && gs.Phase != "FINISHED" {
		fail("no stores in /game/state (no game published yet?)")
	}
	if ss, err := c.Suppliers(ctx); err != nil {
		fail("GET /suppliers: %v", err)
	} else {
		fmt.Printf("drills   %d\n", len(ss))
	}
	if lb, err := c.Leaderboard(ctx); err != nil {
		fail("GET /leaderboard: %v", err)
	} else {
		in := false
		for _, e := range lb {
			if e.TeamName == me.TeamName {
				in = true
			}
		}
		fmt.Printf("board    %d houses, we are listed: %v\n", len(lb), in)
	}

	// Round trip: n small GETs, one after another (the connection is kept alive, as the bot's is).
	var rtts []float64
	errs := 0
	for i := 0; i < n; i++ {
		t0 := time.Now()
		if _, err := c.Me(ctx); err != nil {
			errs++
			fmt.Printf("  request %d: %v\n", i+1, err)
		} else {
			rtts = append(rtts, float64(time.Since(t0).Microseconds())/1000)
		}
		time.Sleep(50 * time.Millisecond)
	}
	if len(rtts) > 0 {
		first := rtts[0]
		sort.Float64s(rtts)
		med, p95 := rtts[len(rtts)/2], rtts[min(len(rtts)-1, int(float64(len(rtts))*0.95))]
		fmt.Printf("rtt      median %.0f ms, p95 %.0f ms, max %.0f ms, first %.0f ms (%d requests, %d failed)\n",
			med, p95, rtts[len(rtts)-1], first, n, errs)
		if p95 > 1000 {
			fail("p95 round trip %.0f ms: bids near the deadline will miss; use another network", p95)
		}
	}
	if errs > 0 {
		fail("%d of %d requests failed", errs, n)
	}
	if dates == 0 {
		fail("no Date header in the responses: the bot cannot estimate the server clock")
	} else {
		off, unc := clock.Offset(), clock.Uncertainty()
		fmt.Printf("clock    server - local = %+d ms (± %d ms)\n", off, unc)
		if off > 2000 || off < -2000 {
			fmt.Println("  note: local clock is off by more than 2 s; the bot compensates, but check NTP")
		}
	}

	if withStream {
		checkStream(ctx, server, apiKey, fail)
	}
	return problems
}

// checkStream opens /stream for a few seconds and reports the first events. It replaces the stream of any
// bot running with the same key (that bot reconnects by itself), so it is opt-in.
func checkStream(ctx context.Context, server, apiKey string, fail func(string, ...any)) {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	req, _ := http.NewRequestWithContext(ctx, http.MethodGet, strings.TrimRight(server, "/")+"/stream", nil)
	req.Header.Set("Accept", "text/event-stream")
	req.Header.Set("X-Api-Key", apiKey)
	t0 := time.Now()
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		fail("GET /stream: %v", err)
		return
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		b, _ := io.ReadAll(io.LimitReader(resp.Body, 300))
		fail("GET /stream: HTTP %d %s", resp.StatusCode, strings.TrimSpace(string(b)))
		return
	}
	buf := make([]byte, 64<<10)
	var events []string
	for len(events) < 3 {
		k, err := resp.Body.Read(buf)
		for _, line := range strings.Split(string(buf[:k]), "\n") {
			if strings.HasPrefix(line, "event:") {
				events = append(events, strings.TrimSpace(line[6:]))
			}
		}
		if err != nil {
			break
		}
	}
	fmt.Printf("stream   open in %d ms, events %v\n", time.Since(t0).Milliseconds(), events)
}
