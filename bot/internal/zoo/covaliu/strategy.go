package covaliu

import (
	"math"
	"sort"
	"strconv"

	"hackitall/bot/internal/core"
)

// The core adapter: what their live runner (internal/live/runner.go, auction.go) does around the brain.
//
// Auction, per round (live/auction.go:88-220, 340-415; at 13e49ff also 36-40, 343-470):
//   - at the first sight of an open round, with every rival's balance known (GET /leaderboard there,
//     Obs.Teams here), a bid that is a sure win (>= G = richest rival with a free slot + 1, and affordable) is
//     sent at once (SureWinAtOpen); otherwise
//   - one snipe per round at fire time, then BidAmount on the latest view; when it says 0 and someone else
//     leads, an equal bid (always refused BID_TOO_LOW) probes the deadline;
//   - the safety margin adapts: +60 ms on ROUND_EXPIRED/ROUND_CLOSED/NO_OPEN_ROUND (max 600), -8 ms on a
//     refused probe or STORE_LIMIT_REACHED (min 25);
//   - every change of leader is noted (early > 2 s before the deadline, snipe < 1 s or at the close): teams that
//     led early and never sniped are the view's WeakTeams (LiveWeak), which turns Neighbor on once they own 2 stores;
//   - OpenOnly (OFF in their default) replaces all of the above by one bid at round open.
//
// Fire time. Theirs, in their local clock: endsAt + offset - (RTT + safety [+40 coarse clock] [+120 critical]),
// where offset is the minimum of (local arrival of a round's first SSE frame - round start), i.e. clock offset +
// one-way delay of the frame, and RTT is an EWMA (4/5 old) of their request round trips, 60 ms before any.
// Here Obs.NowMs is already the server clock (the driver's job), so the one-way delay their offset carries is
// approximated by RTT/2 (an SSE push travels one way): fire = endsAt - (RTT/2 + safety + extras) in server
// time, and the bid lands about `safety` before the deadline, as theirs does. RTT is measured the same way
// (EWMA 4/5, 60 ms default) from our own actions: NowMs when sent -> NowMs when the Result arrives. Before the
// first closed round their offset is coarse (first round opened by the admin call, broadcast at the next poll,
// sample corrected by a whole poll interval): that fires (poll - p) + 40 ms earlier for an unknown p in
// [0, poll]; we use the expectation poll/2 + 40.
//
// PLAYING: the brain runs once per completed tick (WhyTick), tick 0 included. The game length is their probe
// T = round(cap / 0.1) (runner.go:650-686; the driver probes the cap: Set.MaxContractDur), else
// Set.PlayingTicks, else 500 (brain default), raised to t+1 whenever a tick t >= T completes (never-freeze
// guard, runner.go:722-725). A store won in the auction gets the hold price ceil(R)+1 at once (afterClose).

type roundState struct {
	seen   bool
	done   bool
	coarse bool
}

type bot struct {
	name string
	p    Params
	br   *brain

	rounds  map[int64]*roundState
	safety  float64
	rttMs   float64 // 0 = no sample yet
	sent    map[string]int64
	probes  map[string]bool
	seq     int64
	decided int64
	tGuard  int64

	// in-auction weak-team detection (LiveWeak; their live/auction.go:36-40, 432-470 @13e49ff)
	lastLeader map[int64]string // round -> leader at the last call ("" = none)
	closedSeen map[int64]bool
	leadEarly  map[string]bool // took a lead > 2 s before a deadline
	leadSnipe  map[string]bool // took a lead in the last second, or seen first as the winner of a closed round

	stats map[string]float64
}

func newBot(name string, p Params) *bot {
	return &bot{name: name, p: p, br: newBrain(p), rounds: map[int64]*roundState{}, safety: p.SafetyMs,
		sent: map[string]int64{}, probes: map[string]bool{}, decided: -1, stats: map[string]float64{},
		lastLeader: map[int64]string{}, closedSeen: map[int64]bool{}, leadEarly: map[string]bool{}, leadSnipe: map[string]bool{}}
}

func (b *bot) Name() string { return b.name }

// Report: auction counters for the match telemetry.
func (b *bot) Report() map[string]float64 {
	out := make(map[string]float64, len(b.stats)+2)
	for k, v := range b.stats {
		out[k] = v
	}
	out["safetyMs"] = b.safety
	out["rttMs"] = b.rtt()
	out["weakTeams"] = float64(len(b.weakTeams()))
	return out
}

func (b *bot) rtt() float64 {
	if b.rttMs <= 0 {
		return b.p.DefaultRTTMs
	}
	return b.rttMs
}

func (b *bot) tag() string {
	b.seq++
	return "cv" + strconv.FormatInt(b.seq, 10)
}

func (b *bot) Act(o *core.Obs) ([]core.Action, int64) {
	b.results(o)
	switch o.Phase {
	case core.Auction:
		b.noteLeads(o)
		acts := b.holdPrices(o)
		a, wake := b.auction(o)
		acts = append(acts, a...)
		b.stamp(o, acts)
		return acts, wake
	case core.Playing:
		if o.Why != core.WhyTick || o.Tick <= b.decided {
			return nil, 0
		}
		b.decided = o.Tick
		c := &collector{}
		b.br.onTick(b.observe(o), c)
		b.stamp(o, c.acts)
		return c.acts, 0
	}
	return nil, 0
}

// stamp tags every action so its round trip can be measured when its Result comes back.
func (b *bot) stamp(o *core.Obs, acts []core.Action) {
	for i := range acts {
		if acts[i].Tag == "" {
			acts[i].Tag = b.tag()
		}
		b.sent[acts[i].Tag] = o.NowMs
	}
}

func (b *bot) results(o *core.Obs) {
	for _, r := range o.Results {
		if at, ok := b.sent[r.Action.Tag]; ok {
			delete(b.sent, r.Action.Tag)
			if d := float64(o.NowMs - at); d > 0 {
				if b.rttMs <= 0 {
					b.rttMs = d
				} else {
					b.rttMs = (b.rttMs*4 + d) / 5
				}
			}
		}
		switch r.Action.Kind {
		case core.Bid:
			probe := b.probes[r.Action.Tag]
			delete(b.probes, r.Action.Tag)
			switch {
			case r.OK:
				b.stats["bidOK"]++
			case r.Code == "ROUND_EXPIRED" || r.Code == "ROUND_CLOSED" || r.Code == "NO_OPEN_ROUND":
				b.stats["bidLate"]++
				b.safety = math.Min(b.safety+b.p.SafetyUpMs, b.p.SafetyMaxMs)
			case r.Code == "BID_TOO_LOW" || r.Code == "STORE_LIMIT_REACHED" || r.Code == "ALREADY_LEADING":
				if probe || r.Code == "STORE_LIMIT_REACHED" {
					b.safety = math.Max(b.safety-b.p.SafetyDownMs, b.p.SafetyMinMs)
				} else {
					b.stats["bidOutbid"]++
				}
			default:
				b.stats["bidOther"]++
			}
		case core.SetPrice:
			if !r.OK && b.br.prices[r.Action.Store] == r.Action.Price {
				delete(b.br.prices, r.Action.Store) // theirs records a price only once accepted
			}
		}
	}
}

func (b *bot) params(o *core.Obs) gameParams {
	p := defaultGameParams()
	if o.Set.MaxStores > 0 {
		p.MaxStoresPerTeam = o.Set.MaxStores
	}
	if o.Set.StartingBalance > 0 {
		p.StartingBalance = o.Set.StartingBalance
	}
	return p
}

func avgListed(o *core.Obs) float64 {
	if len(o.Suppliers) == 0 {
		return 0
	}
	s := 0.0
	for _, sp := range o.Suppliers {
		s += float64(sp.Price)
	}
	return s / float64(len(o.Suppliers))
}

// holdPrices: afterClose (live/auction.go:291-335) prices a store we just won at ceil(R)+1.
func (b *bot) holdPrices(o *core.Obs) []core.Action {
	if len(o.Suppliers) == 0 {
		return nil
	}
	var acts []core.Action
	for _, m := range o.Mine {
		if _, ok := b.br.prices[m.ID]; ok {
			continue
		}
		h := holdPrice(avgListed(o), b.params(o))
		b.br.prices[m.ID] = h
		acts = append(acts, core.Action{Kind: core.SetPrice, Store: m.ID, Price: h})
	}
	return acts
}

// auctioned: stores whose round has been seen (open or closed) or that have an owner (runner.go:26, 278-281).
func auctioned(o *core.Obs) map[int64]bool {
	a := map[int64]bool{}
	for _, r := range o.Closed {
		a[r.StoreID] = true
	}
	for _, r := range o.Open {
		a[r.StoreID] = true
	}
	for _, s := range o.Stores {
		if s.Owner != "" {
			a[s.ID] = true
		}
	}
	return a
}

// critical (live/auction.go:223-234): no store yet and at most 4 stores not yet auctioned.
func critical(o *core.Obs) bool {
	done := auctioned(o)
	mine, left := 0, 0
	for _, s := range o.Stores {
		if s.Owner == o.Me {
			mine++
		}
		if !done[s.ID] {
			left++
		}
	}
	if len(o.Mine) > mine {
		mine = len(o.Mine)
	}
	return mine == 0 && left <= 4
}

func (b *bot) auction(o *core.Obs) ([]core.Action, int64) {
	var acts []core.Action
	var wake int64
	sawClose := len(o.Closed) > 0
	for _, r := range o.Open {
		st := b.rounds[r.ID]
		if st == nil {
			st = &roundState{coarse: !sawClose}
			b.rounds[r.ID] = st
		}
		if st.done || !r.Open {
			continue
		}
		if !st.seen {
			st.seen = true
			// OpenOnly (live/auction.go:359-399 @13e49ff): one bid of BidAmount when the round opens, no SureWin
			// check, never a snipe; nothing at open = nothing this round. Theirs waits <= 400 ms for the balances
			// first; ours has them already (Obs.Teams). Too close to the deadline (<= 400 ms) it falls back to the
			// normal snipe path, as theirs does (sureWinNow returns false there).
			if b.p.OpenOnly && r.EndsAtMs-o.NowMs-400 > 0 {
				st.done = true
				if amt := b.br.bidAmount(b.view(o, r)); amt > 0 {
					b.stats["openBids"]++
					acts = append(acts, core.Action{Kind: core.Bid, Round: r.ID, Amount: amt})
				}
				continue
			}
			if b.p.SureWinAtOpen && r.EndsAtMs-o.NowMs-400 > 0 {
				v := b.view(o, r)
				if len(v.RivalBalances) > 0 {
					if amt := b.br.bidAmount(v); amt > 0 && sureWin(v, amt) {
						st.done = true
						b.stats["sureWins"]++
						acts = append(acts, core.Action{Kind: core.Bid, Round: r.ID, Amount: amt})
						continue
					}
				}
			}
		}
		lead := b.rtt()/2 + b.safety + b.p.LeadShiftMs
		if st.coarse {
			lead += b.p.CoarseExtraMs + b.p.PollMs/2
		}
		if critical(o) {
			lead += b.p.CriticalExtraMs
		}
		fire := r.EndsAtMs - int64(math.Round(lead))
		if wait := fire - o.NowMs; wait > 0 {
			if wait > 200 {
				fire -= 150 // wake again close to the deadline: values may move
			}
			if wake == 0 || fire < wake {
				wake = fire
			}
			continue
		}
		st.done = true
		v := b.view(o, r)
		amt := b.br.bidAmount(v)
		probe := false
		if amt <= 0 {
			if !b.p.Probe || v.HighBid <= 0 || v.Leader == o.Me {
				continue
			}
			amt, probe = v.HighBid, true
		}
		a := core.Action{Kind: core.Bid, Round: r.ID, Amount: amt, Tag: b.tag()}
		if probe {
			b.probes[a.Tag] = true
			b.stats["probes"]++
		} else {
			b.stats["bids"]++
		}
		acts = append(acts, a)
	}
	return acts, wake
}

// view is their auctionViewLocked (live/auction.go:236-277) with the leaderboard balances attached.
func (b *bot) view(o *core.Obs, r core.Round) auctionView {
	owned := map[string]int{}
	for _, s := range o.Stores {
		if s.Owner != "" {
			owned[s.Owner]++
		}
	}
	done := auctioned(o)
	var remaining []int64
	for _, s := range o.Stores {
		if !done[s.ID] || s.ID == r.StoreID {
			remaining = append(remaining, s.ID)
		}
	}
	stores := b.storeMap(o)
	v := auctionView{StoreID: r.StoreID, HighBid: r.HighBid, Leader: r.Leader, Me: o.Me, Balance: o.Balance,
		MyStores: owned[o.Me], RoundsLeft: len(remaining), TotalStores: len(o.Stores), Remaining: remaining,
		Owned: owned, Participants: participants(o), Zones: zones(o), Stores: stores, Params: b.params(o)}
	if len(o.Teams) > 0 {
		v.RivalBalances = make(map[string]int64, len(o.Teams))
		for _, t := range o.Teams {
			v.RivalBalances[t.Name] = t.Balance
		}
	}
	if b.p.LiveWeak {
		v.WeakTeams = b.weakTeams()
	}
	return v
}

// noteLeads records every change of leader in a round (their onAuctionLocked, live/auction.go:36-40 @13e49ff, runs
// on every auction frame; ours on every call, which the driver makes when a round opens, changes or closes).
func (b *bot) noteLeads(o *core.Obs) {
	for _, r := range o.Open {
		if r.Leader != "" && r.Leader != b.lastLeader[r.ID] {
			b.noteLead(o.Me, r.Leader, r.EndsAtMs, !r.Open, o.NowMs)
		}
		b.lastLeader[r.ID] = r.Leader
	}
	for _, r := range o.Closed {
		if b.closedSeen[r.ID] {
			continue
		}
		b.closedSeen[r.ID] = true
		if r.Winner != "" && r.Winner != b.lastLeader[r.ID] { // a leader first visible in the CLOSED frame
			b.noteLead(o.Me, r.Winner, r.EndsAtMs, true, o.NowMs)
		}
		b.lastLeader[r.ID] = r.Winner
	}
}

// noteLead is their noteLeadLocked (live/auction.go:432-449 @13e49ff): a lead taken > 2 s before the deadline is
// early; one taken < 1 s before it, or only visible once the round closed, is a snipe. Never ourselves.
func (b *bot) noteLead(me, team string, endsAt int64, closed bool, nowMs int64) {
	if team == me {
		return
	}
	left := endsAt - nowMs // ms before the deadline, server clock
	switch {
	case closed || left < 1000:
		b.leadSnipe[team] = true
	case left > 2000:
		b.leadEarly[team] = true
	}
}

// weakTeams is their weakTeamsLocked (live/auction.go:451-470 @13e49ff) without intel (every game here is their
// round 1): the teams that took an early lead and never sniped.
func (b *bot) weakTeams() map[string]bool {
	out := map[string]bool{}
	for t := range b.leadEarly {
		if !b.leadSnipe[t] {
			out[t] = true
		}
	}
	return out
}

func participants(o *core.Obs) []string {
	seen := map[string]bool{}
	var out []string
	for _, t := range o.Teams {
		if !seen[t.Name] {
			seen[t.Name] = true
			out = append(out, t.Name)
		}
	}
	if !seen[o.Me] && o.Me != "" {
		out = append(out, o.Me)
	}
	sort.Strings(out)
	return out
}

func zones(o *core.Obs) []zoneInfo {
	out := make([]zoneInfo, 0, len(o.Zones))
	for _, z := range o.Zones {
		out = append(out, zoneInfo{ID: z.ID, Name: z.Name, Pop: z.Population, Stores: append([]int64(nil), z.Stores...)})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out
}

func (b *bot) storeMap(o *core.Obs) map[int64]*storeInfo {
	m := make(map[int64]*storeInfo, len(o.Stores))
	for _, s := range o.Stores {
		m[s.ID] = &storeInfo{ID: s.ID, Name: s.Name, Shelf: s.Shelf, Zones: append([]int64(nil), s.Zones...),
			Rating: s.Rating, Owner: s.Owner}
	}
	for _, ms := range o.Mine { // their market event: own stores' rating, shelf and owner are private and current
		s := m[ms.ID]
		if s == nil {
			s = &storeInfo{ID: ms.ID}
			m[ms.ID] = s
		}
		s.Rating, s.Owner = ms.Rating, o.Me
		if ms.Shelf > 0 {
			s.Shelf = ms.Shelf
		}
	}
	return m
}

// gameLength: their T estimate (see the file comment).
func (b *bot) gameLength(o *core.Obs, p gameParams) int64 {
	var T int64
	switch {
	case o.Set.MaxContractDur > 0 && p.MaxContractFraction > 0:
		T = int64(math.Round(float64(o.Set.MaxContractDur) / p.MaxContractFraction))
	case o.Set.PlayingTicks > 0:
		T = int64(o.Set.PlayingTicks)
	}
	if b.tGuard > T {
		T = b.tGuard
	}
	if T > 0 && o.Tick >= T {
		b.tGuard = o.Tick + 1
		T = b.tGuard
	}
	return T
}

// observe is their observeLocked (runner.go:743-791).
func (b *bot) observe(o *core.Obs) *obs {
	p := b.params(o)
	x := &obs{Tick: o.Tick, PlayingTicks: b.gameLength(o, p), Me: o.Me, Balance: o.Balance, Params: p,
		Zones: zones(o), Stores: b.storeMap(o), Participants: map[string]bool{}, MyInv: map[int64]int{}}
	for _, n := range participants(o) {
		x.Participants[n] = true
	}
	for _, t := range o.Teams {
		x.Teams = append(x.Teams, teamInfo{Name: t.Name, Score: t.Score, Balance: t.Balance, Revenue: t.Revenue})
	}
	for _, s := range o.Suppliers {
		x.Suppliers = append(x.Suppliers, supplierInfo{ID: s.ID, Name: s.Name, Price: s.Price, Cap: s.Capacity, Used: s.Used})
	}
	for _, m := range o.Mine {
		x.MyInv[m.ID] = m.Stock
	}
	for _, c := range o.Contracts {
		x.Contracts = append(x.Contracts, contract{ID: c.ID, SupplierID: c.SupplierID, StoreID: c.StoreID, Qty: c.Qty,
			OfferedPrice: c.Price, Duration: int64(c.Duration), SubmittedTick: c.EndTick - int64(c.Duration),
			StartTick: c.StartTick, EndTick: c.EndTick, Status: c.Status})
	}
	sort.Slice(x.Contracts, func(i, j int) bool { return x.Contracts[i].ID < x.Contracts[j].ID })
	return x
}

// collector is the brain's Act: every call becomes a core action and is assumed accepted (their live Act
// is synchronous; refusals come back here as Results, see results()).
type collector struct{ acts []core.Action }

func (c *collector) SetPrice(store, price int64) error {
	c.acts = append(c.acts, core.Action{Kind: core.SetPrice, Store: store, Price: price})
	return nil
}

func (c *collector) Submit(sup, store int64, qty int, price, dur int64) error {
	c.acts = append(c.acts, core.Action{Kind: core.Sign, Supplier: sup, Store: store, Qty: qty, Price: price, Dur: int(dur)})
	return nil
}

func (c *collector) Cancel(id int64) error {
	c.acts = append(c.acts, core.Action{Kind: core.Cancel, Contract: id})
	return nil
}
