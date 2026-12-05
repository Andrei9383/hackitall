package main

import (
	"fmt"
	"math"
	"sort"
	"strings"
)

// Profile is the per-team digest the markdown is written from (also what the tests check).
type Profile struct {
	Name, Display string
	Us            bool
	// auction
	RoundsBid int
	Bids      int
	Raises    []float64 // observed raises over the previous high
	FirstLeft []float64 // ms before the end of its first observed bid, per round
	LastLeft  []float64 // ms before the end of its last observed bid, per round
	LateBids  int       // observed bids in the last 1000 ms of a round
	MaxBids   []RoundMax
	Won       []Win
	// supply
	Buys     []Spend // positive spends
	Refunds  []Spend // negative spends
	FirstBuy int64
	// money
	FinalScore, FinalBal, FinalRev int64
	Rank                           int
	RevPerTick                     float64
	RevLastQ                       float64
	Class                          string
	Flags                          []string
	Curve                          []TickVal
	StoresOwned                    []int64
}

type RoundMax struct {
	Round  int
	Store  string
	Shelf  int
	Zones  int
	Amount int64
	Won    bool
}

type Win struct {
	Round  int
	Store  string
	Shelf  int
	Zones  int
	Price  int64 // 0 = unknown (fallback)
	Of     int   // rounds in the auction
	Method string
}

type TickVal struct {
	Tick int64
	V    int64
}

// Profiles digests every team of the room, best final score first.
func (r *Room) Profiles() []*Profile {
	names := map[string]bool{}
	for n := range r.Teams {
		names[n] = true
	}
	for _, ro := range r.Rounds {
		for _, o := range ro.Obs {
			if o.Leader != "" {
				names[o.Leader] = true
			}
		}
	}
	var out []*Profile
	for n := range names {
		out = append(out, r.profile(n))
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].FinalScore != out[j].FinalScore {
			return out[i].FinalScore > out[j].FinalScore
		}
		return out[i].Name < out[j].Name
	})
	for i, p := range out {
		p.Rank = i + 1
	}
	return out
}

func (r *Room) lastTick() int64 {
	if len(r.Ticks) == 0 {
		return -1
	}
	return r.Ticks[len(r.Ticks)-1]
}

func (r *Room) profile(name string) *Profile {
	t := r.team(name)
	p := &Profile{Name: name, Display: t.Display, Us: r.us(name), Class: t.Class, FirstBuy: -1}
	// auction
	for _, ro := range r.Rounds {
		var mine []BidObs
		for _, o := range ro.Obs {
			if o.Leader == name {
				mine = append(mine, o)
				if o.Raise > 0 {
					p.Raises = append(p.Raises, float64(o.Raise))
				}
				if o.Left < 1000 {
					p.LateBids++
				}
			}
		}
		won := ro.Winner == name
		if len(mine) > 0 {
			p.RoundsBid++
			p.Bids += len(mine)
			p.FirstLeft = append(p.FirstLeft, float64(mine[0].Left))
			p.LastLeft = append(p.LastLeft, float64(mine[len(mine)-1].Left))
			p.MaxBids = append(p.MaxBids, RoundMax{Round: ro.Index + 1, Store: ro.Store, Shelf: ro.Shelf, Zones: len(ro.Zones),
				Amount: mine[len(mine)-1].Amount, Won: won})
		}
		if won {
			p.Won = append(p.Won, Win{Round: ro.Index + 1, Store: ro.Store, Shelf: ro.Shelf, Zones: len(ro.Zones), Price: ro.Price,
				Of: len(r.Rounds), Method: ro.Outcome})
		}
	}
	// fallback wins: the round's store ended up with this owner
	for _, ro := range r.Rounds {
		if ro.Closed && ro.Outcome == "FALLBACK" && ro.Winner == "" {
			if id, ok := r.storeByNm[ro.Store]; ok && r.Stores[id].Owner == name {
				p.Won = append(p.Won, Win{Round: ro.Index + 1, Store: ro.Store, Shelf: ro.Shelf, Zones: len(ro.Zones),
					Of: len(r.Rounds), Method: "FALLBACK"})
			}
		}
	}
	// supply
	for _, s := range t.Spends {
		if s.Amount > 0 {
			p.Buys = append(p.Buys, s)
			if p.FirstBuy < 0 {
				p.FirstBuy = s.Tick
			}
		} else {
			p.Refunds = append(p.Refunds, s)
		}
	}
	// money
	if lt := r.lastTick(); lt >= 0 {
		p.FinalScore, p.FinalBal, p.FinalRev = t.Score[lt], t.Balance[lt], t.Revenue[lt]
	}
	var revs []float64
	var lastQ []float64
	q := r.Ticks
	for i := 1; i < len(q); i++ {
		if q[i] != q[i-1]+1 {
			continue
		}
		a, okA := t.Revenue[q[i-1]]
		b, okB := t.Revenue[q[i]]
		if okA && okB {
			revs = append(revs, float64(b-a))
			if i >= len(q)*3/4 {
				lastQ = append(lastQ, float64(b-a))
			}
		}
	}
	p.RevPerTick, p.RevLastQ = mean(revs), mean(lastQ)
	if n := len(q); n > 0 {
		for k := 0; k <= 8; k++ {
			tk := q[min(n-1, k*(n-1)/8)]
			if v, ok := t.Score[tk]; ok && (len(p.Curve) == 0 || p.Curve[len(p.Curve)-1].Tick != tk) {
				p.Curve = append(p.Curve, TickVal{tk, v})
			}
		}
	}
	for id := range t.StoresAt {
		p.StoresOwned = append(p.StoresOwned, id)
	}
	for id, s := range r.Stores {
		if s.Owner == name && !containsID(p.StoresOwned, id) {
			p.StoresOwned = append(p.StoresOwned, id)
		}
	}
	sort.Slice(p.StoresOwned, func(i, j int) bool { return p.StoresOwned[i] < p.StoresOwned[j] })
	p.Flags = r.flags(p, t, revs)
	return p
}

// flags: signs of a crash, a disconnect or a broken bot.
func (r *Room) flags(p *Profile, t *Team, revs []float64) []string {
	var f []string
	if p.Class != "" {
		f = append(f, p.Class)
	}
	// The lobby flag is a one-time snapshot (the recorder may poll before the bots connect): only a sign
	// together with no activity at all.
	if c, ok := r.Lobby[p.Name]; ok && !c && p.RoundsBid == 0 && len(t.Spends) == 0 {
		f = append(f, "not connected in the lobby and never acted")
	}
	if len(r.Ticks) > 0 && len(p.StoresOwned) > 0 {
		run, worst := 0, 0
		for _, d := range revs {
			if d == 0 {
				run++
				worst = max(worst, run)
			} else {
				run = 0
			}
		}
		if worst >= 10 {
			f = append(f, fmt.Sprintf("no sales for %d ticks in a row", worst))
		}
		if len(p.Buys) == 0 {
			f = append(f, "never paid for a contract (no stock, or the cash drops were hidden)")
		}
	}
	for _, id := range p.StoresOwned {
		s := r.Stores[id]
		unpriced := 0
		for tk, pr := range s.Price {
			if pr < 0 && s.OwnerAt[tk] == p.Name {
				unpriced++
			}
		}
		if unpriced > 0 {
			f = append(f, fmt.Sprintf("%s unpriced (sells for free) at %d ticks", s.Name, unpriced))
		}
		if peak, trough, last, ok := ratingDrawdown(s.Rating, s.OwnerAt, p.Name); ok && (peak-trough >= 1.5 || last <= 1.0) {
			f = append(f, fmt.Sprintf("%s rating collapse (peak %.2f, later low %.2f, last %.2f)", s.Name, peak, trough, last))
		}
	}
	return f
}

func k(v int64) string {
	if v == 0 {
		return "0"
	}
	if math.Abs(float64(v)) >= 1e6 {
		return fmt.Sprintf("%.2fM", float64(v)/1e6)
	}
	return fmt.Sprintf("%.1fk", float64(v)/1e3)
}

func fms(v float64) string {
	if math.IsNaN(v) {
		return "-"
	}
	return fmt.Sprintf("%.1fs", v/1000)
}

func fnum(v float64) string {
	if math.IsNaN(v) {
		return "-"
	}
	return fmt.Sprintf("%.0f", v)
}

func (r *Room) share(v int64) string {
	if r.Start <= 0 || v <= 0 {
		return ""
	}
	return fmt.Sprintf(" (%.0f%%)", 100*float64(v)/float64(r.Start))
}

func label(p *Profile) string {
	s := p.Name
	if p.Display != "" {
		s += " (" + p.Display + ")"
	}
	if p.Us {
		s += " **[us]**"
	}
	return s
}

// Render writes the markdown report: the room on one screen, then one section per team.
func (r *Room) Render() string {
	var b strings.Builder
	ps := r.Profiles()
	w := func(format string, a ...any) { fmt.Fprintf(&b, format, a...) }
	title := r.Game
	if title == "" {
		title = "scrimmage"
	}
	w("%s\n\n", Untrusted)
	w("# Scout report: %s\n\n", title)
	w("Recorder mode **%s**%s; %d records (%d unreadable), %.0f s, %d stream connection(s); %d auction rounds, %d PLAYING ticks seen; starting cash %s, auction poll %d ms.\n\n",
		r.Mode, func() string {
			var ours []string
			for n := range r.Ours {
				ours = append(ours, n)
			}
			sort.Strings(ours)
			s := ""
			if r.Logs > 1 {
				s = fmt.Sprintf(", %d seat logs merged", r.Logs)
			}
			if len(ours) > 0 {
				s += ", we were " + strings.Join(ours, ", ")
			}
			return s
		}(), r.Records, r.Bad, float64(r.SpanMs)/1000, r.Reconnects, len(r.Rounds), len(r.Ticks), k(r.Start), r.PollMs)
	w("Visible to this viewer: rivals' prices **%v**, rivals' stock **%v**, store revenue **%v**, drill links **%v**, queued demand **%v**.",
		r.Visible.Prices, r.Visible.Inventory, r.Visible.Revenue, r.Visible.Suppliers, r.Visible.Queued)
	if r.DurCap > 0 {
		w(" Contract duration cap %d ticks (game ≈ %d ticks).", r.DurCap, r.DurCap*10)
	}
	w("\n\n")
	r.renderReads(&b)

	w("## Room summary\n\n")
	w("| # | house | stores won (round/of, price) | final score | rev/tick (last ¼) | contract buys (n, median, first tick) | flags |\n")
	w("|---|---|---|---|---|---|---|\n")
	for _, p := range ps {
		var won []string
		for _, x := range p.Won {
			pr := "?"
			if x.Price > 0 {
				pr = k(x.Price) + r.share(x.Price)
			}
			won = append(won, fmt.Sprintf("%s %d/%d %s", x.Store, x.Round, x.Of, pr))
		}
		var sizes []float64
		for _, s := range p.Buys {
			sizes = append(sizes, float64(s.Amount))
		}
		buys := "-"
		if len(p.Buys) > 0 {
			buys = fmt.Sprintf("%d, %s, t%d", len(p.Buys), k(int64(median(sizes))), p.FirstBuy)
		}
		w("| %d | %s | %s | %s | %s (%s) | %s | %s |\n", p.Rank, label(p), strings.Join(won, "; "), k(p.FinalScore),
			fnum(p.RevPerTick), fnum(p.RevLastQ), buys, strings.Join(p.Flags, "; "))
	}
	w("\n")
	r.renderAuction(&b)
	r.renderProbes(&b)
	r.renderLinks(&b)
	for _, p := range ps {
		r.renderTeam(&b, p)
	}
	if len(r.Actions) > 0 {
		w("## Our own writes (%d)\n\n", len(r.Actions))
		shown := 0
		for _, a := range r.Actions {
			if shown >= 40 {
				w("- … %d more\n", len(r.Actions)-shown)
				break
			}
			w("- %s %s %s → %d %s\n", a.Note, a.Method, a.Req, a.Status, a.Resp)
			shown++
		}
		w("\n")
	}
	w("## How to read this\n\n")
	w("- Auction bids are the stream's samples: the server sends a round's high bid and leader only when they changed since its last poll (every %d ms here), so a bid overtaken within one poll is invisible, and timings are receive times (± one poll).\n", r.PollMs)
	w("- Contract buys are inferred: a cash drop between two ticks that revenue does not explain is prepaid contracts (a rise is a cancellation refund). Matches name drills whose used capacity rose by a quantity that divides the amount at the listed price; an offer above the listed price or two contracts in one tick leave it blank.\n")
	w("- Ratings are from zone-stats (every tick). Prices and stock only appear when the game shows them (publicStoreVisibility, or a spectator/admin recorder).\n")
	return b.String()
}

func (r *Room) renderAuction(b *strings.Builder) {
	if len(r.Rounds) == 0 {
		return
	}
	fmt.Fprintf(b, "## Auction, round by round\n\n| round | store (shelf, zones) | price | winner | bid ladder (leader amount @ s before end) |\n|---|---|---|---|---|\n")
	for _, ro := range r.Rounds {
		var steps []string
		for i, o := range ro.Obs {
			if i >= 12 {
				steps = append(steps, fmt.Sprintf("… +%d", len(ro.Obs)-12))
				break
			}
			steps = append(steps, fmt.Sprintf("%s %s @%.1f", o.Leader, k(o.Amount), float64(o.Left)/1000))
		}
		win := ro.Winner
		if win == "" {
			win = strings.ToLower(ro.Outcome)
		}
		fmt.Fprintf(b, "| %d | %s (%d, %d) | %s | %s | %s |\n", ro.Index+1, ro.Store, ro.Shelf, len(ro.Zones), k(ro.Price), win,
			strings.Join(steps, " → "))
	}
	fmt.Fprintln(b)
}

func (r *Room) renderTeam(b *strings.Builder, p *Profile) {
	w := func(format string, a ...any) { fmt.Fprintf(b, format, a...) }
	w("## %d. %s\n\n", p.Rank, label(p))
	// auction
	if p.RoundsBid > 0 || len(p.Won) > 0 {
		w("**Auction.** Led %d bid(s) in %d round(s); raises over the previous high: median %s, min %s, max %s; first lead at median %s before the end, last at %s; %d lead(s) in the last second.\n",
			p.Bids, p.RoundsBid, fnum(median(p.Raises)), fnum(minf(p.Raises)), fnum(maxf(p.Raises)), fms(median(p.FirstLeft)), fms(median(p.LastLeft)), p.LateBids)
		if len(p.MaxBids) > 0 {
			var xs []string
			for _, m := range p.MaxBids {
				mark := ""
				if m.Won {
					mark = " won"
				}
				xs = append(xs, fmt.Sprintf("r%d %s (shelf %d, %dz) %s%s%s", m.Round, m.Store, m.Shelf, m.Zones, k(m.Amount), r.share(m.Amount), mark))
			}
			w("Highest lead per round: %s.\n", strings.Join(xs, "; "))
		}
		if len(p.Won) > 0 {
			var xs []string
			total := int64(0)
			for _, x := range p.Won {
				pr := "price unknown (fallback)"
				if x.Price > 0 {
					pr = k(x.Price) + r.share(x.Price)
					total += x.Price
				}
				xs = append(xs, fmt.Sprintf("%s in round %d of %d (%.0f%% into the auction) for %s", x.Store, x.Round, x.Of,
					100*float64(x.Round)/math.Max(1, float64(x.Of)), pr))
			}
			w("Won: %s. Paid %s%s in all.\n", strings.Join(xs, "; "), k(total), r.share(total))
		}
		w("\n")
	} else {
		w("**Auction.** Never seen leading a round.\n\n")
	}
	// supply
	if len(p.Buys) > 0 {
		var gaps, sizes []float64
		for i, s := range p.Buys {
			sizes = append(sizes, float64(s.Amount))
			if i > 0 {
				gaps = append(gaps, float64(s.Tick-p.Buys[i-1].Tick))
			}
		}
		total := 0.0
		for _, s := range sizes {
			total += s
		}
		w("**Supply (inferred prepayments).** %d buys, %s in all; median %s, largest %s; first at tick %d; median gap %s ticks.",
			len(p.Buys), k(int64(total)), k(int64(median(sizes))), k(int64(maxf(sizes))), p.FirstBuy, fnum(median(gaps)))
		if len(p.Refunds) > 0 {
			rt := int64(0)
			for _, s := range p.Refunds {
				rt -= s.Amount
			}
			w(" %d refund(s) (cancellations) worth %s.", len(p.Refunds), k(rt))
		}
		w("\n")
		var xs []string
		for i, s := range p.Buys {
			if i >= 16 {
				xs = append(xs, fmt.Sprintf("… +%d", len(p.Buys)-16))
				break
			}
			m := ""
			if len(s.Matches) > 0 {
				m = " [" + strings.Join(s.Matches, " | ") + "]"
			}
			xs = append(xs, fmt.Sprintf("t%d %s%s", s.Tick, k(s.Amount), m))
		}
		w("Buys: %s.\n", strings.Join(xs, "; "))
		if drills := r.drillsOf(p.Name); drills != "" {
			w("Drills it holds ACTIVE contracts with (supplier visibility): %s.\n", drills)
		}
		w("\n")
	} else if len(r.Ticks) > 0 {
		w("**Supply.** No cash drop beyond revenue seen.\n\n")
	}
	// stores
	for _, id := range p.StoresOwned {
		s := r.Stores[id]
		w("- **%s** (shelf %d, zones %s): %s\n", s.Name, s.Shelf, r.zoneNames(s.Zones), r.storeLine(s, p.Name))
	}
	if len(p.StoresOwned) > 0 {
		w("\n")
	}
	// money
	if len(p.Curve) > 0 {
		var xs []string
		for _, c := range p.Curve {
			xs = append(xs, fmt.Sprintf("t%d %s", c.Tick, k(c.V)))
		}
		w("**Net worth.** %s. Revenue %s/tick (last quarter %s); final cash %s, revenue %s.\n\n",
			strings.Join(xs, " → "), fnum(p.RevPerTick), fnum(p.RevLastQ), k(p.FinalBal), k(p.FinalRev))
	}
	if len(p.Flags) > 0 {
		w("**Flags.** %s.\n\n", strings.Join(p.Flags, "; "))
	}
}

func (r *Room) zoneNames(ids []int64) string {
	var xs []string
	for _, id := range ids {
		if n, ok := r.ZoneName[id]; ok {
			xs = append(xs, n)
		} else {
			xs = append(xs, fmt.Sprint(id))
		}
	}
	if len(xs) == 0 {
		return "?"
	}
	return strings.Join(xs, "+")
}

// storeLine: rating trajectory while owned, prices and stock when visible, price vs the zone's visible average.
func (r *Room) storeLine(s *StoreInfo, owner string) string {
	var ticks []int64
	for tk := range s.Rating {
		if s.OwnerAt[tk] == owner {
			ticks = append(ticks, tk)
		}
	}
	sort.Slice(ticks, func(i, j int) bool { return ticks[i] < ticks[j] })
	var parts []string
	if len(ticks) > 0 {
		first, last := s.Rating[ticks[0]], s.Rating[ticks[len(ticks)-1]]
		lo, hi := 9.0, 0.0
		falling := 0
		for i, tk := range ticks {
			v := s.Rating[tk]
			lo, hi = math.Min(lo, v), math.Max(hi, v)
			if i > 0 && v < s.Rating[ticks[i-1]] {
				falling++
			}
		}
		trend := "flat"
		switch {
		case last-first > 0.2:
			trend = "rising (sells most of what is asked: priced at or below the zone, stocked)"
		case first-last > 0.2:
			trend = "falling (stockouts or priced above the zone)"
		}
		parts = append(parts, fmt.Sprintf("rating %.2f → %.2f (min %.2f, max %.2f, fell at %d of %d ticks): %s",
			first, last, lo, hi, falling, len(ticks), trend))
	}
	if len(s.Price) > 0 {
		var pt []int64
		for tk := range s.Price {
			pt = append(pt, tk)
		}
		sort.Slice(pt, func(i, j int) bool { return pt[i] < pt[j] })
		changes, lo, hi := 0, int64(math.MaxInt64), int64(0)
		var seq []string
		for i, tk := range pt {
			v := s.Price[tk]
			if v > 0 {
				lo, hi = min(lo, v), max(hi, v)
			}
			if i == 0 || v != s.Price[pt[i-1]] {
				changes++
				if len(seq) < 10 {
					seq = append(seq, fmt.Sprintf("t%d:%d", tk, v))
				}
			}
		}
		if hi > 0 {
			parts = append(parts, fmt.Sprintf("price %d..%d, %d change(s) [%s]%s", lo, hi, changes-1, strings.Join(seq, " "), r.vsZone(s, pt)))
		}
	}
	if len(s.Stock) > 0 {
		var xs []float64
		zero := 0
		for _, v := range s.Stock {
			xs = append(xs, float64(v))
			if v == 0 {
				zero++
			}
		}
		fill := ""
		if s.Shelf > 0 {
			fill = fmt.Sprintf(" (%.0f%% of the shelf)", 100*mean(xs)/float64(s.Shelf))
		}
		var st []int64
		for tk := range s.Stock {
			st = append(st, tk)
		}
		sort.Slice(st, func(i, j int) bool { return st[i] < st[j] })
		var seq []string
		for i, tk := range st { // at most 12 points, evenly spread
			if len(st) <= 12 || i*12/len(st) != (i-1)*12/len(st) {
				seq = append(seq, fmt.Sprintf("t%d:%d", tk, s.Stock[tk]))
			}
		}
		parts = append(parts, fmt.Sprintf("stock mean %.0f%s, empty at %d of %d snapshots [%s]", mean(xs), fill, zero, len(xs), strings.Join(seq, " ")))
	}
	if len(parts) == 0 {
		return "no per-store data"
	}
	return strings.Join(parts, "; ")
}

// vsZone compares a store's visible price with the plain mean of the other visible prices in its zones.
func (r *Room) vsZone(s *StoreInfo, ticks []int64) string {
	var diffs []float64
	for _, tk := range ticks {
		own := s.Price[tk]
		if own <= 0 {
			continue
		}
		var others []float64
		for _, o := range r.Stores {
			if o.ID == s.ID || !shareZone(o.Zones, s.Zones) {
				continue
			}
			if v, ok := o.Price[tk]; ok && v > 0 {
				others = append(others, float64(v))
			}
		}
		if len(others) > 0 {
			diffs = append(diffs, float64(own)/mean(others)-1)
		}
	}
	if len(diffs) == 0 {
		return ""
	}
	return fmt.Sprintf("; vs its zones' other prices %+.0f%% (median)", 100*median(diffs))
}

func shareZone(a, b []int64) bool {
	for _, x := range a {
		if containsID(b, x) {
			return true
		}
	}
	return false
}

func (r *Room) drillsOf(team string) string {
	count := map[int64]int{}
	for _, sn := range r.SupSnaps {
		for id, ts := range sn.Teams {
			for _, t := range ts {
				if t == team {
					count[id]++
				}
			}
		}
	}
	if len(count) == 0 {
		return ""
	}
	var ids []int64
	for id := range count {
		ids = append(ids, id)
	}
	sort.Slice(ids, func(i, j int) bool { return ids[i] < ids[j] })
	var xs []string
	for _, id := range ids {
		name := fmt.Sprint(id)
		if s, ok := r.Suppliers[id]; ok {
			name = fmt.Sprintf("%s (%d)", s.Name, s.Price)
		}
		xs = append(xs, fmt.Sprintf("%s ×%d snapshots", name, count[id]))
	}
	return strings.Join(xs, ", ")
}

func minf(xs []float64) float64 {
	if len(xs) == 0 {
		return math.NaN()
	}
	m := xs[0]
	for _, x := range xs {
		m = math.Min(m, x)
	}
	return m
}

func maxf(xs []float64) float64 {
	if len(xs) == 0 {
		return math.NaN()
	}
	m := xs[0]
	for _, x := range xs {
		m = math.Max(m, x)
	}
	return m
}

// ratingDrawdown walks a store's ratings in tick order while owner holds it and returns the largest
// peak-to-later-trough fall (peak, the low after it), the last rating, and whether any tick counted.
// A rating that only climbs has peak == trough, so it is never called a collapse.
func ratingDrawdown(rating map[int64]float64, ownerAt map[int64]string, owner string) (peak, trough, last float64, ok bool) {
	ticks := make([]int64, 0, len(rating))
	for tk := range rating {
		if ownerAt[tk] == owner {
			ticks = append(ticks, tk)
		}
	}
	if len(ticks) == 0 {
		return 0, 0, 0, false
	}
	sort.Slice(ticks, func(i, j int) bool { return ticks[i] < ticks[j] })
	runPeak := rating[ticks[0]]
	peak, trough = runPeak, runPeak
	for _, tk := range ticks {
		v := rating[tk]
		runPeak = math.Max(runPeak, v)
		if runPeak-v > peak-trough {
			peak, trough = runPeak, v
		}
		last = v
	}
	return peak, trough, last, true
}
