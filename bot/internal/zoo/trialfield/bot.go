package trialfield

import (
	"math"
	"sort"
	"strconv"

	"hackitall/bot/internal/core"
	"hackitall/bot/internal/zoo/kit"
)

type step struct {
	at   int64  // server-clock ms at which to send
	kind string // open | mid | final | answer | token | bargain
}

type roundState struct {
	id, store    int64
	endsAt       int64
	firstSeenAt  int64
	slot         int     // stores owned when the round was first seen
	cap          float64 // this round's cap (fraction draws are made once per round)
	steps        []step
	lastLeader   string
	lastHigh     int64
	bids         int
	planned      bool
	answeredHigh int64
}

type bot struct {
	kit.Base
	name string
	p    Params

	rounds map[int64]*roundState
	sent   map[string]int64 // tag -> NowMs when sent (RTT)
	rttMs  float64
	seq    int64

	// map knowledge
	popShare map[int64]float64
	popRank  map[int64]int
	maxShare float64
	maxShelf int
	ranked   bool

	// playing
	decided   int64
	lastPrice map[int64]int64
	priced    map[int64]bool
	stocked   map[int64]bool // the store has had stock at least once (teamd prices 1,000,000 until then)
	oscSign   map[int64]int64
	nSteady   int
	cancelled map[int64]int64 // contract -> tick its cancel was sent (pending only during that tick; the next obs is authoritative)
	lastDone  map[int64]bool  // cancel-at-EndTick-1 decided
	noCancel  map[int64]bool
	apexNext  int64
	crowded   map[int64]int64   // drill -> avoid until this tick
	prevStock map[int64]int     // store -> stock at the last tick
	expDeliv  map[int64]int     // store -> units our contracts were to deliver this tick
	ratio     map[int64]float64 // store -> observed sales / model demand (EMA; censored ticks only raise it)
	stats     map[string]float64
}

func newBot(name string, p Params, seed int64) *bot {
	if p.FracShift != 0 { // card #139: regime-flip rooms
		for _, v := range []*float64{&p.FirstFracLo, &p.FirstFracHi, &p.CapHi, &p.Alpha} {
			if *v > 0 {
				*v = math.Min(1, math.Max(0.01, *v+p.FracShift))
			}
		}
	}
	return &bot{Base: kit.NewBase(seed), name: name, p: p, rounds: map[int64]*roundState{}, sent: map[string]int64{},
		popShare: map[int64]float64{}, popRank: map[int64]int{}, decided: -1, lastPrice: map[int64]int64{},
		priced: map[int64]bool{}, stocked: map[int64]bool{}, oscSign: map[int64]int64{}, cancelled: map[int64]int64{}, lastDone: map[int64]bool{},
		noCancel: map[int64]bool{}, apexNext: -1, crowded: map[int64]int64{}, prevStock: map[int64]int{}, expDeliv: map[int64]int{}, ratio: map[int64]float64{}, stats: map[string]float64{}}
}

func (b *bot) Name() string { return b.name }

func (b *bot) Report() map[string]float64 {
	out := make(map[string]float64, len(b.stats)+1)
	for k, v := range b.stats {
		out[k] = v
	}
	out["rttMs"] = b.rtt()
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
	return "tf" + strconv.FormatInt(b.seq, 10)
}

func (b *bot) Act(o *core.Obs) ([]core.Action, int64) {
	b.Observe(o)
	b.results(o)
	var acts []core.Action
	var wake int64
	switch o.Phase {
	case core.Auction:
		b.rank(o)
		acts, wake = b.auction(o)
	case core.Playing:
		if o.Why != core.WhyTick || o.Tick <= b.decided {
			return nil, 0
		}
		b.decided = o.Tick
		b.rank(o)
		b.learnSales(o)
		acts = append(acts, b.pricing(o)...)
		acts = append(acts, b.supply(o)...)
		for _, m := range o.Mine {
			b.prevStock[m.ID] = m.Stock
			b.expDeliv[m.ID] = b.delivery(o, m.ID, o.Tick+1)
		}
	}
	for i := range acts {
		if acts[i].Tag == "" {
			acts[i].Tag = b.tag()
		}
		b.sent[acts[i].Tag] = o.NowMs
	}
	return acts, wake
}

func (b *bot) results(o *core.Obs) {
	for _, r := range o.Results {
		if at, ok := b.sent[r.Action.Tag]; ok {
			delete(b.sent, r.Action.Tag)
			if d := float64(o.NowMs - at); d > 0 {
				if b.rttMs <= 0 {
					b.rttMs = d
				} else {
					b.rttMs = (4*b.rttMs + d) / 5
				}
			}
		}
		if !r.OK {
			b.stats["refused_"+r.Code]++
			if r.Action.Kind == core.Cancel {
				b.noCancel[r.Action.Contract] = true
			}
		}
	}
}

// rank computes every store's pop share (sum over its zones of population / stores of the zone) and its rank
// (1 = most), from what is known; recomputed until every store's zones are known.
func (b *bot) rank(o *core.Obs) {
	if b.ranked {
		return
	}
	all := len(o.Stores) > 0
	zone := map[int64]core.Zone{}
	for _, z := range o.Zones {
		zone[z.ID] = z
	}
	b.maxShelf = 0
	type sv struct {
		id    int64
		share float64
		shelf int
	}
	var vs []sv
	for _, s := range o.Stores {
		if s.Shelf > b.maxShelf {
			b.maxShelf = s.Shelf
		}
		if !s.ZonesKnown {
			all = false
		}
		sh := 0.0
		for _, zid := range s.Zones {
			if z, ok := zone[zid]; ok && len(z.Stores) > 0 {
				sh += float64(z.Population) / float64(len(z.Stores))
			}
		}
		if !s.ZonesKnown {
			sh = kit.AvgCustomers(o) / 1.2
		}
		vs = append(vs, sv{s.ID, sh, s.Shelf})
	}
	sort.SliceStable(vs, func(i, j int) bool {
		if vs[i].share != vs[j].share {
			return vs[i].share > vs[j].share
		}
		return vs[i].shelf > vs[j].shelf
	})
	b.maxShare = 0
	for i, v := range vs {
		b.popShare[v.id] = v.share
		// ties share the best rank, as the trial profiles count them
		r := i + 1
		if i > 0 && v.share == vs[i-1].share {
			r = b.popRank[vs[i-1].id]
		}
		b.popRank[v.id] = r
		if v.share > b.maxShare {
			b.maxShare = v.share
		}
	}
	b.ranked = all
}

// learnSales compares what each store sold last tick (stock before + our deliveries - stock now) with the demand
// model at the price it held: every real house sized its orders from what it actually sold.
func (b *bot) learnSales(o *core.Obs) {
	for _, m := range o.Mine {
		prev, ok := b.prevStock[m.ID]
		if !ok || m.Price <= 0 {
			continue
		}
		in := min(prev+b.expDeliv[m.ID], m.Shelf)
		sold := float64(max(in-m.Stock, 0))
		model := float64(kit.ExpectedSales(o, m.ID, m.Price))
		if model < 1 {
			continue
		}
		obs := sold / model
		r, had := b.ratio[m.ID]
		if !had {
			r = 1
		}
		if m.Stock == 0 && obs < r {
			continue // sold out: demand was at least this, keep the estimate
		}
		r = 0.7*r + 0.3*obs
		b.ratio[m.ID] = min(max(r, 0.2), 1.5)
	}
}

// need is the store's expected sales per tick at a price: the demand model scaled by what it really sold.
func (b *bot) need(o *core.Obs, m core.MyStore, price int64) float64 {
	r, ok := b.ratio[m.ID]
	if !ok {
		r = 1
	}
	return float64(kit.ExpectedSales(o, m.ID, price)) * r
}

// pendingCancel: a cancel for the contract was sent this tick (a contract still listed a tick later is live).
func (b *bot) pendingCancel(o *core.Obs, id int64) bool {
	t, ok := b.cancelled[id]
	return ok && t >= o.Tick
}

func (b *bot) value(store int64) float64 {
	if b.maxShare <= 0 {
		return 0.5
	}
	return b.popShare[store] / b.maxShare
}

func (b *bot) shelf(o *core.Obs, store int64) int {
	for _, s := range o.Stores {
		if s.ID == store {
			return s.Shelf
		}
	}
	return 0
}

// estT is the game length: told, else 10 x the duration cap (as every trial house that trims assumed), else 500.
func estT(o *core.Obs) int64 {
	if o.Set.PlayingTicks > 0 {
		return int64(o.Set.PlayingTicks)
	}
	if o.Set.MaxContractDur > 0 {
		return int64(math.Round(float64(o.Set.MaxContractDur) / core.DefMaxDurFraction))
	}
	return 500
}

func (b *bot) uniform(lo, hi float64) float64 {
	if hi <= lo {
		return lo
	}
	return lo + (hi-lo)*b.Rng.Float64()
}

func cheapest(o *core.Obs) int64 {
	if len(o.Suppliers) == 0 {
		return 1
	}
	return kit.Cheapest(o).Price
}
