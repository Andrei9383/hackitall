package main

// --fingerprint (card #132): behaviour statistics of every house in every game, with the metric names of
// arena/trial/profile.py's per-house profiles of the organizers' trial games (team/reports/trial/game{2,3}-profile.json),
// so that arena/trial/zoofit.py can put the zoo imitations next to the real houses.
//
// Sources, all read after the fact or passed through untouched (a run with --fingerprint plays the same games as
// one without it):
//   - a recorder around each house's strategy: Act passes the observation through and returns the strategy's
//     actions unchanged; it reads the results of earlier actions (accepted Signs with their contract id, Cancels,
//     SetPrices, refused codes) and the house's live contracts (submit = EndTick - Duration, StartTick);
//   - the round log (sim.Options.BidLog): every accepted bid with its arrival in ms before the deadline;
//   - the tick trace (sim.Options.Trace): per store and tick the owner, the price in force, units sold and wanted;
//   - the house results (score, revenue, store list with overflow).
// The log and the trace are forced on for the run and dropped from the --out lines unless asked for.

import (
	"bufio"
	"encoding/json"
	"fmt"
	"math"
	"os"
	"sort"
	"strconv"
	"strings"

	"hackitall/bot/internal/core"
	"hackitall/bot/internal/sim"
)

// ---------------------------------------------------------------------------------------------------- recorder

// recorder wraps one house's strategy: what it asked for and what the server accepted.
type recorder struct {
	inner core.Strategy

	storeNames map[int64]string
	sups       map[int64]int64 // supplier id -> listed price
	contracts  map[int64]*fpContract
	cancelAsk  map[int64]int64 // contract -> tick at which the house last asked to cancel it
	cancelled  map[int64]int64 // contract -> tick of the accepted cancel (the tick it was asked at)
	prices     []fpPriceChange // accepted SetPrices that changed the store's price, in order
	cur        map[int64]int64 // store -> last accepted price
	priceSets  int
	bidResults int
	bidErr     map[string]int
	signErr    map[string]int
	priceErr   map[string]int
	cancelErr  map[string]int
}

type fpContract struct {
	id, store, supplier int64
	qty, dur            int
	price, listed       int64
	submit, start, end  int64 // start -1: never seen active
}

type fpPriceChange struct {
	tick, store, price int64
}

func newRecorder(s core.Strategy) *recorder {
	return &recorder{inner: s, storeNames: map[int64]string{}, sups: map[int64]int64{}, contracts: map[int64]*fpContract{},
		cancelAsk: map[int64]int64{}, cancelled: map[int64]int64{}, cur: map[int64]int64{},
		bidErr: map[string]int{}, signErr: map[string]int{}, priceErr: map[string]int{}, cancelErr: map[string]int{}}
}

func (r *recorder) Name() string { return r.inner.Name() }

// Report passes the strategy's counters through (nil when it has none: the same --out line as without the wrapper).
func (r *recorder) Report() map[string]float64 {
	if rep, ok := r.inner.(core.Reporter); ok {
		return rep.Report()
	}
	return nil
}

func (r *recorder) Act(o *core.Obs) ([]core.Action, int64) {
	r.observe(o)
	acts, wake := r.inner.Act(o)
	for _, a := range acts {
		if a.Kind == core.Cancel {
			r.cancelAsk[a.Contract] = o.Tick
		}
	}
	return acts, wake
}

func refusal(res core.Result) string {
	if res.Code != "" {
		return res.Code
	}
	return "REFUSED"
}

// observe reads an observation before the strategy sees it (it never writes to it).
func (r *recorder) observe(o *core.Obs) {
	if len(r.storeNames) == 0 {
		for _, s := range o.Stores {
			r.storeNames[s.ID] = s.Name
		}
	}
	for _, s := range o.Suppliers {
		r.sups[s.ID] = s.Price
	}
	for _, res := range o.Results {
		a := res.Action
		switch a.Kind {
		case core.Bid:
			r.bidResults++
			if !res.OK {
				r.bidErr[refusal(res)]++
			}
		case core.SetPrice:
			if !res.OK {
				r.priceErr[refusal(res)]++
				continue
			}
			r.priceSets++
			if old, ok := r.cur[a.Store]; !ok || old != a.Price {
				r.prices = append(r.prices, fpPriceChange{tick: o.Tick, store: a.Store, price: a.Price})
				r.cur[a.Store] = a.Price
			}
		case core.Sign:
			if !res.OK {
				r.signErr[refusal(res)]++
				continue
			}
			if _, ok := r.contracts[res.ContractID]; !ok {
				r.contracts[res.ContractID] = &fpContract{id: res.ContractID, store: a.Store, supplier: a.Supplier, qty: a.Qty,
					dur: a.Dur, price: a.Price, listed: r.sups[a.Supplier], submit: o.Tick, start: -1, end: o.Tick + int64(a.Dur)}
			}
		case core.Cancel:
			if !res.OK {
				r.cancelErr[refusal(res)]++
				continue
			}
			t, ok := r.cancelAsk[a.Contract]
			if !ok {
				t = o.Tick
			}
			r.cancelled[a.Contract] = t
		}
	}
	for _, c := range o.Contracts {
		x := r.contracts[c.ID]
		if x == nil {
			x = &fpContract{id: c.ID, start: -1, listed: r.sups[c.SupplierID]}
			r.contracts[c.ID] = x
		}
		x.store, x.supplier, x.qty, x.dur, x.price = c.StoreID, c.SupplierID, c.Qty, c.Duration, c.Price
		x.end, x.submit = c.EndTick, c.EndTick-int64(c.Duration)
		if c.StartTick >= 0 && x.start < 0 {
			x.start = c.StartTick
		}
	}
}

// ---------------------------------------------------------------------------------------------------- output types

type fpFile struct {
	Tool    string    `json:"tool"`
	Version int       `json:"version"`
	Command string    `json:"command"`
	Room    string    `json:"room,omitempty"`
	Seed    int64     `json:"seed"`
	Games   []*fpGame `json:"games"`
}

type fpGame struct {
	Game   int                `json:"game"`
	Seed   int64              `json:"seed"`
	Map    string             `json:"map"`
	Engine fpEngine           `json:"engine"`
	Rounds []fpRound          `json:"rounds"`
	TopPop map[string][]fpTop `json:"top_pop"` // top1, top3, top5: the stores of best pop rank, who won them, at what price
	Houses []*fpHouse         `json:"houses"`
}

type fpEngine struct {
	Ticks          int      `json:"ticks"`
	TickMs         int64    `json:"tick_ms"`
	RoundS         int      `json:"round_s"`
	MaxStores      int      `json:"max_stores"`
	DurationCap    int      `json:"duration_cap"`
	Houses         int      `json:"houses"`
	NStores        int      `json:"n_stores"`
	NZones         int      `json:"n_zones"`
	NSuppliers     int      `json:"n_suppliers"`
	SupplierPrices []int64  `json:"supplier_prices"`
	Cheapest       int64    `json:"cheapest"`
	AvgSupplier    float64  `json:"avg_supplier"`
	Reservation    float64  `json:"reservation"`
	NRounds        int      `json:"n_rounds"`
	UnsoldStores   int      `json:"unsold_stores"`
	SoldPriceMean  *float64 `json:"sold_price_mean"`
	SoldPriceMed   *float64 `json:"sold_price_med"`
}

type fpRound struct {
	Seq         int     `json:"seq"`
	Store       string  `json:"store"`
	Shelf       int     `json:"shelf"`
	ShelfRank   int     `json:"shelf_rank"`
	PopShare    float64 `json:"pop_share"`
	PopRank     int     `json:"pop_rank"`
	Zones       int     `json:"zones"`
	Winner      string  `json:"winner"` // label of the winner ("" = unsold)
	WinnerHouse string  `json:"winner_house"`
	Price       int64   `json:"price"`
	NBids       int     `json:"n_bids"` // accepted bids
	NBidders    int     `json:"n_bidders"`
	Attempts    int     `json:"attempts"` // every attempt that reached the open round, refused ones included
}

type fpTop struct {
	Seq     int    `json:"seq"`
	Store   string `json:"store"`
	PopRank int    `json:"pop_rank"`
	Winner  string `json:"winner"`
	Price   int64  `json:"price"`
}

type fpHouse struct {
	House   string    `json:"house"`
	Label   string    `json:"label"`
	Outcome fpOutcome `json:"outcome"`
	Auction fpAuction `json:"auction"`
	Supply  fpSupply  `json:"supply"`
	Pricing fpPricing `json:"pricing"`
}

type fpOutcome struct {
	Rank                int      `json:"rank"`
	Score               int64    `json:"score"`
	Balance             int64    `json:"balance"`
	Revenue             int64    `json:"revenue"`
	InventoryValue      int64    `json:"inventory_value"`
	ContractRefundValue int64    `json:"contract_refund_value"`
	Stores              int      `json:"stores"`
	StoreSpend          int64    `json:"store_spend"`
	PaidPerStore        *float64 `json:"paid_per_store"`
	ContractGross       int64    `json:"contract_gross"`
	CancelRefunds       int64    `json:"cancel_refunds"`
	FinalRating         float64  `json:"final_rating"`
	Classification      *string  `json:"classification"`
}

type fpWin struct {
	Seq        int      `json:"seq"`
	Store      string   `json:"store"`
	Shelf      int      `json:"shelf"`
	ShelfRank  int      `json:"shelf_rank"`
	PopShare   float64  `json:"pop_share"`
	PopRank    int      `json:"pop_rank"`
	Price      int64    `json:"price"`
	PctBalance *float64 `json:"pct_balance"`
}

type fpAuction struct {
	NBids                   int            `json:"n_bids"`   // accepted bids (the real profiles count the bids table)
	Attempts                int            `json:"attempts"` // bid results received, refused ones included
	RoundsBid               []int          `json:"rounds_bid"`
	NRoundsBid              int            `json:"n_rounds_bid"`
	BidsPerRound            *float64       `json:"bids_per_round"`
	FirstRoundBid           *int           `json:"first_round_bid"`
	StoreShelfRankMed       *float64       `json:"store_shelf_rank_med"`
	StorePopRankMed         *float64       `json:"store_pop_rank_med"`
	OpenBidMed              *float64       `json:"open_bid_med"`
	FirstBidMed             *float64       `json:"first_bid_med"`
	FirstBidVsHighMed       *float64       `json:"first_bid_vs_high_med"` // its first bid of a round / the high bid it raised
	FirstBidTFromStartMsMed *float64       `json:"first_bid_t_from_start_ms_med"`
	IncMode                 *int64         `json:"inc_mode"`
	IncMed                  *float64       `json:"inc_med"`
	RatioMed                *float64       `json:"ratio_med"`
	Pattern                 string         `json:"pattern,omitempty"`
	BidTEndMsMed            *float64       `json:"bid_t_end_ms_med"`      // ms before the deadline, every accepted bid
	LastBidTEndMsMed        *float64       `json:"last_bid_t_end_ms_med"` // per round bid in: its last accepted bid
	LastBidTEndMsMin        *int64         `json:"last_bid_t_end_ms_min"`
	MaxBid                  *int64         `json:"max_bid"`
	MaxBidMed               *float64       `json:"max_bid_med"`
	MaxPctBalance           *float64       `json:"max_pct_balance"` // bid / (starting balance - stores won so far)
	OutbidEvents            int            `json:"outbid_events"`
	OutbidAnsweredShare     *float64       `json:"outbid_answered_share"`
	OutbidReactionMsMed     *float64       `json:"outbid_reaction_ms_med"`
	BidsAfterMaxStores      int            `json:"bids_after_max_stores"`
	Errors                  map[string]int `json:"errors"`
	Wins                    []fpWin        `json:"wins"`
}

type fpSupply struct {
	NContracts            int            `json:"n_contracts"`
	Status                map[string]int `json:"status,omitempty"`
	DurMed                *float64       `json:"dur_med"`
	DurMode               *int64         `json:"dur_mode"`
	DurTop                [][2]int64     `json:"dur_top,omitempty"`
	DurAtCapShare         *float64       `json:"dur_at_cap_share"`
	DurCap                int            `json:"dur_cap"`
	QtyMed                *float64       `json:"qty_med"`
	QtyTop                [][2]int64     `json:"qty_top,omitempty"`
	QtyPerShelfMed        *float64       `json:"qty_per_shelf_med"`
	PremiumMed            *float64       `json:"premium_med"` // offered - listed price of the drill
	PremiumTop            [][2]int64     `json:"premium_top,omitempty"`
	PremiumMean           *float64       `json:"premium_mean"`
	OfferMinusCheapestMed *float64       `json:"offer_minus_cheapest_med"`
	NSuppliersUsed        int            `json:"n_suppliers_used"`
	ContractsPerStoreTick *float64       `json:"contracts_per_store_tick"`
	MaxContractsOneTick   int            `json:"max_contracts_one_tick"`
	QueueDelayMed         *float64       `json:"queue_delay_med"`
	NeverStarted          int            `json:"never_started"`
	ReupLeadMed           *float64       `json:"reup_lead_med"`
	SubmitCadenceMed      *float64       `json:"submit_cadence_med"`
	Cancels               int            `json:"cancels"`
	CancelRemainingMed    *float64       `json:"cancel_remaining_med"`
	CancelLastTickShare   *float64       `json:"cancel_last_tick_share"` // cancels issued at EndTick-1 or later
	FirstContractTick     *int64         `json:"first_contract_tick"`
	LastContractTick      *int64         `json:"last_contract_tick"`
	ContractsLast30       int            `json:"contracts_last30"`
	PaidBeyondEnd         int64          `json:"paid_beyond_end"`
	ContractsBeyondT      int            `json:"contracts_beyond_T"` // contracts (any status) with EndTick > playingTicks
	Tick0Contracts        int            `json:"tick0_contracts"`
	Tick0Durs             []int          `json:"tick0_durs"`
	Tick0Qty              []int          `json:"tick0_qty"`
	Sold                  int64          `json:"sold"`
	Demanded              int64          `json:"demanded"`
	FillRatio             *float64       `json:"fill_ratio"`
	StockoutTicksShare    *float64       `json:"stockout_ticks_share"` // store-ticks with demand > sold
	LostUnits             int64          `json:"lost_units"`
	OverflowUnits         int64          `json:"overflow_units"`
	SignErrors            map[string]int `json:"sign_errors,omitempty"`
	// ByListed (card #152): the contracts per listed drill price ("18", "21", ...): how many, the units that
	// reached activation (qty x active ticks, until the end or the cancel), and per order size (qty <= 20, 21-60,
	// > 60) how many started the tick after signing, later, or never.
	ByListed     map[string]*fpTier `json:"by_listed,omitempty"`
	CancelErrors map[string]int     `json:"cancel_errors,omitempty"`
}

type fpTier struct {
	N         int      `json:"n"`
	Units     int64    `json:"units"`
	QtyMed    *float64 `json:"qty_med"`
	PremMed   *float64 `json:"prem_med"`
	NextBySz  [3]int   `json:"next_by_size"`  // started at submit+1 (tick-0 signs: at tick 1)
	LaterBySz [3]int   `json:"later_by_size"` // started later
	NeverBySz [3]int   `json:"never_by_size"` // never active (cancelled in the queue or expired there)
	qty, prem []int64
}

type fpPricing struct {
	PriceChanges              int            `json:"price_changes"` // accepted SetPrices that changed the price
	PriceSets                 int            `json:"price_sets"`    // every accepted SetPrice
	ChangesPer100             *float64       `json:"changes_per_100_ticks_per_store"`
	WarmupPricesT0to5         []int64        `json:"warmup_prices_t0_5"`
	FirstPrice                *int64         `json:"first_price"`
	FirstPriceTick            *int64         `json:"first_price_tick"`
	PriceMed                  *float64       `json:"price_med"` // price in force at ticks 1..T, over its stores
	PriceP10                  *float64       `json:"price_p10"`
	PriceP90                  *float64       `json:"price_p90"`
	MarkupVsCheapest          *float64       `json:"markup_vs_cheapest"`
	MarkupVsAvgSupplier       *float64       `json:"markup_vs_avg_supplier"`
	PriceVsZonePeersMed       *float64       `json:"price_vs_zone_peers_med"`
	RealizedPriceMed          *float64       `json:"realized_price_med"`
	PriceLast30Med            *float64       `json:"price_last30_med"`
	PricePrev30Med            *float64       `json:"price_prev30_med"`
	UpMoves                   int            `json:"up_moves"`
	DownMoves                 int            `json:"down_moves"`
	BucketTicks               []int          `json:"bucket_ticks,omitempty"`           // first tick of each of the 10 buckets
	RealizedPriceBuckets      []*float64     `json:"realized_price_buckets,omitempty"` // revenue / sold per bucket
	RealizedVsCheapestBuckets []*float64     `json:"realized_vs_cheapest_buckets,omitempty"`
	SetErrors                 map[string]int `json:"set_errors,omitempty"`
}

// ---------------------------------------------------------------------------------------------------- small stats

func fptr(x float64) *float64 {
	if math.IsNaN(x) || math.IsInf(x, 0) {
		return nil
	}
	x = math.Round(x*10000) / 10000
	return &x
}

func iptr(x int64) *int64 { return &x }

// medianOf is Python's statistics.median (the mean of the two middle values for an even count); nil if empty.
func medianOf(xs []float64) *float64 {
	if len(xs) == 0 {
		return nil
	}
	s := append([]float64(nil), xs...)
	sort.Float64s(s)
	n := len(s)
	if n%2 == 1 {
		return fptr(s[n/2])
	}
	return fptr((s[n/2-1] + s[n/2]) / 2)
}

// pctOf is profile.py's pct: the element at round(q × (n-1)) of the sorted values.
func pctOf(xs []float64, q float64) *float64 {
	if len(xs) == 0 {
		return nil
	}
	s := append([]float64(nil), xs...)
	sort.Float64s(s)
	i := int(math.Round(q * float64(len(s)-1)))
	i = min(len(s)-1, max(0, i))
	return fptr(s[i])
}

func meanOf(xs []float64) *float64 {
	if len(xs) == 0 {
		return nil
	}
	s := 0.0
	for _, x := range xs {
		s += x
	}
	return fptr(s / float64(len(xs)))
}

// topOf is Counter(xs).most_common(n): by count, ties in order of first appearance.
func topOf(xs []int64, n int) [][2]int64 {
	cnt := map[int64]int64{}
	var order []int64
	for _, x := range xs {
		if cnt[x] == 0 {
			order = append(order, x)
		}
		cnt[x]++
	}
	sort.SliceStable(order, func(a, b int) bool { return cnt[order[a]] > cnt[order[b]] })
	var out [][2]int64
	for i := 0; i < len(order) && i < n; i++ {
		out = append(out, [2]int64{order[i], cnt[order[i]]})
	}
	return out
}

func toF(xs []int64) []float64 {
	out := make([]float64, len(xs))
	for i, x := range xs {
		out[i] = float64(x)
	}
	return out
}

func share(a, b int) *float64 {
	if b == 0 {
		return nil
	}
	return fptr(float64(a) / float64(b))
}

// ---------------------------------------------------------------------------------------------------- one game

type fpBid struct {
	seq             int
	amount, prev    int64
	tStart, tEnd    int64
	pctBal          float64
	hasPrev, hasBal bool
}

type fpRoundBids struct {
	seq, store         int
	bids               []fpBid
	firstT             int64
	firstAmt, firstPrv int64
}

type fpHouseAuction struct {
	bids    []fpBid
	rounds  map[int]*fpRoundBids
	seqs    []int
	outbid  []int64 // reaction ms, -1 = not answered
	after   int
	wins    []fpWin
	hasBids bool
}

// fingerprintGame computes every house's statistics of one game. r.Houses[i].Strategy holds the house's label and
// recs[i] its recorder (houses in seat order of the run).
func fingerprintGame(gi int, seed int64, mapName string, m core.MapDef, cfg core.GameConfig, r *sim.Result, recs []*recorder) *fpGame {
	T := int(r.Ticks)
	if T <= 0 {
		T = cfg.PlayingTicks
	}
	// The map as the profiles see it: shelf rank and pop rank (1 = largest) over every store.
	nameIdx := map[string]int{}
	for i, s := range m.Stores {
		nameIdx[s.Name] = i
	}
	zoneStores := make([][]int, len(m.Zones))
	storeZones := make([][]int, len(m.Stores))
	for zi, z := range m.Zones {
		seen := map[int]bool{}
		for _, sn := range z.Stores {
			if si, ok := nameIdx[sn]; ok && !seen[si] {
				seen[si] = true
				zoneStores[zi] = append(zoneStores[zi], si)
				storeZones[si] = append(storeZones[si], zi)
			}
		}
	}
	pop := make([]float64, len(m.Stores))
	for zi, z := range m.Zones {
		for _, si := range zoneStores[zi] {
			pop[si] += float64(z.Population) / float64(len(zoneStores[zi]))
		}
	}
	shelfRank := func(si int) int {
		k := 1
		for _, s := range m.Stores {
			if s.ShelfCapacity > m.Stores[si].ShelfCapacity {
				k++
			}
		}
		return k
	}
	popRank := func(si int) int {
		k := 1
		for _, p := range pop {
			if p > pop[si]+1e-9 {
				k++
			}
		}
		return k
	}
	storeInfo := func(name string) (si, shelf, srank int, ps float64, prank int) {
		si, ok := nameIdx[name]
		if !ok {
			return -1, 0, 0, 0, 0
		}
		return si, m.Stores[si].ShelfCapacity, shelfRank(si), math.Round(pop[si]*10) / 10, popRank(si)
	}
	cheapest, avgSup := r.MinPrice, r.Wholesale
	var supPrices []int64
	for _, s := range m.Suppliers {
		supPrices = append(supPrices, s.PricePerUnit)
	}
	sort.Slice(supPrices, func(a, b int) bool { return supPrices[a] < supPrices[b] })

	label := map[string]string{}
	hidx := map[string]int{}
	for i, h := range r.Houses {
		label[h.Name] = h.Strategy
		hidx[h.Name] = i
	}
	// Store ids (as the strategies see them) -> map index, from any recorder's first observation.
	idIdx := map[int64]int{}
	for _, rc := range recs {
		for id, n := range rc.storeNames {
			if si, ok := nameIdx[n]; ok {
				idIdx[id] = si
			}
		}
		if len(idIdx) > 0 {
			break
		}
	}

	g := &fpGame{Game: gi, Seed: seed, Map: mapName, TopPop: map[string][]fpTop{}}
	g.Engine = fpEngine{Ticks: T, TickMs: cfg.TickIntervalMs, RoundS: cfg.AuctionRoundDurationSeconds,
		MaxStores: cfg.AuctionMaxStoresPerTeam, DurationCap: cfg.MaxContractDuration(), Houses: len(r.Houses),
		NStores: len(m.Stores), NZones: len(m.Zones), NSuppliers: len(m.Suppliers), SupplierPrices: supPrices,
		Cheapest: cheapest, AvgSupplier: math.Round(avgSup*100) / 100, Reservation: math.Round(r.Reservation*100) / 100,
		NRounds: len(r.Rounds)}

	// ---- auction: the accepted bids of each round in arrival order (profile.py's auction()).
	roundMs := int64(cfg.AuctionRoundDurationSeconds) * 1000
	per := map[string]*fpHouseAuction{}
	ha := func(h string) *fpHouseAuction {
		if per[h] == nil {
			per[h] = &fpHouseAuction{rounds: map[int]*fpRoundBids{}}
		}
		return per[h]
	}
	spentBefore, winsBefore := map[string]int64{}, map[string]int{}
	var soldPrices []float64
	for i, rd := range r.Rounds {
		seq := i + 1
		si, shelf, srank, ps, prank := storeInfo(rd.Store)
		var acc []sim.BidLog
		for _, b := range rd.Log {
			if b.Code == "" {
				acc = append(acc, b)
			}
		}
		bidders := map[string]bool{}
		high, leader := int64(0), ""
		for k, b := range acc {
			bidders[b.House] = true
			bal := cfg.StartingBalance - spentBefore[b.House]
			rec := fpBid{seq: seq, amount: b.Amount, prev: high, hasPrev: high > 0, tStart: roundMs - b.LeftMs, tEnd: b.LeftMs}
			if bal > 0 {
				rec.pctBal, rec.hasBal = float64(b.Amount)/float64(bal), true
			}
			if cfg.AuctionMaxStoresPerTeam > 0 && winsBefore[b.House] >= cfg.AuctionMaxStoresPerTeam {
				ha(b.House).after++
			}
			p := ha(b.House)
			p.hasBids = true
			p.bids = append(p.bids, rec)
			rb := p.rounds[seq]
			if rb == nil {
				rb = &fpRoundBids{seq: seq, store: si, firstT: rec.tStart, firstAmt: b.Amount, firstPrv: high}
				p.rounds[seq] = rb
				p.seqs = append(p.seqs, seq)
			}
			rb.bids = append(rb.bids, rec)
			if leader != "" && leader != b.House { // the leader got outbid: does it answer, how fast?
				react := int64(-1)
				for _, x := range acc[k+1:] {
					if x.House == leader {
						react = b.LeftMs - x.LeftMs
						break
					}
				}
				ha(leader).outbid = append(ha(leader).outbid, react)
			}
			high, leader = b.Amount, b.House
		}
		fr := fpRound{Seq: seq, Store: rd.Store, Shelf: shelf, ShelfRank: srank, PopShare: ps, PopRank: prank, Zones: rd.Zones,
			Winner: label[rd.Winner], WinnerHouse: rd.Winner, Price: rd.Price, NBids: len(acc), NBidders: len(bidders), Attempts: len(rd.Log)}
		if rd.Winner != "" {
			w := rd.Winner
			bal := cfg.StartingBalance - spentBefore[w]
			win := fpWin{Seq: seq, Store: rd.Store, Shelf: shelf, ShelfRank: srank, PopShare: ps, PopRank: prank, Price: rd.Price}
			if bal > 0 {
				win.PctBalance = fptr(float64(rd.Price) / float64(bal))
			}
			ha(w).wins = append(ha(w).wins, win)
			spentBefore[w] += rd.Price
			winsBefore[w]++
			soldPrices = append(soldPrices, float64(rd.Price))
		} else {
			g.Engine.UnsoldStores++
		}
		g.Rounds = append(g.Rounds, fr)
	}
	g.Engine.SoldPriceMean, g.Engine.SoldPriceMed = meanOf(soldPrices), medianOf(soldPrices)
	byPop := append([]fpRound(nil), g.Rounds...)
	sort.SliceStable(byPop, func(a, b int) bool { return byPop[a].PopRank < byPop[b].PopRank })
	for _, k := range []int{1, 3, 5} {
		key := fmt.Sprintf("top%d", k)
		g.TopPop[key] = []fpTop{}
		for i := 0; i < k && i < len(byPop); i++ {
			x := byPop[i]
			g.TopPop[key] = append(g.TopPop[key], fpTop{Seq: x.Seq, Store: x.Store, PopRank: x.PopRank, Winner: x.Winner, Price: x.Price})
		}
	}

	// ---- per house
	for i, h := range r.Houses {
		var rc *recorder
		if i < len(recs) {
			rc = recs[i]
		}
		fh := &fpHouse{House: h.Name, Label: h.Strategy}
		// outcome
		o := fpOutcome{Rank: h.Rank, Score: h.Score, Balance: h.Balance, Revenue: h.Revenue, InventoryValue: h.StockValue,
			ContractRefundValue: h.RefundValue, Stores: h.Stores, StoreSpend: h.Tel.AuctionSpend, ContractGross: h.Tel.ContractSpend,
			CancelRefunds: h.Tel.Refunds, FinalRating: math.Round(h.Tel.FinalRating*1000) / 1000}
		if h.Stores > 0 {
			o.PaidPerStore = fptr(float64(h.Tel.AuctionSpend) / float64(h.Stores))
		}
		if h.Class != "" {
			c := h.Class
			o.Classification = &c
		}
		fh.Outcome = o
		fh.Auction = auctionStats(ha(h.Name), g.Rounds, rc)
		owned := []int{}
		var overflow int64
		for _, sr := range h.StoreList {
			if si, ok := nameIdx[sr.Name]; ok {
				owned = append(owned, si)
			}
			overflow += sr.Overflow
		}
		fh.Supply = supplyStats(rc, T, cfg, cheapest, m, idIdx, len(owned))
		fh.Supply.OverflowUnits = overflow
		stockStats(&fh.Supply, r.Trace, owned, T)
		fh.Pricing = pricingStats(rc, r.Trace, owned, storeZones, zoneStores, idIdx, T, cheapest, avgSup)
		g.Houses = append(g.Houses, fh)
	}
	return g
}

func auctionStats(p *fpHouseAuction, rounds []fpRound, rc *recorder) fpAuction {
	a := fpAuction{RoundsBid: []int{}, Errors: map[string]int{}, Wins: p.wins}
	if a.Wins == nil {
		a.Wins = []fpWin{}
	}
	if rc != nil {
		a.Attempts = rc.bidResults
		for k, v := range rc.bidErr {
			a.Errors[k] = v
		}
	}
	if !p.hasBids {
		return a
	}
	sort.Ints(p.seqs)
	a.NBids, a.RoundsBid, a.NRoundsBid = len(p.bids), p.seqs, len(p.seqs)
	a.BidsPerRound = fptr(float64(len(p.bids)) / float64(len(p.seqs)))
	first := p.seqs[0]
	a.FirstRoundBid = &first
	var srank, prank, firsts, firstVsHigh, firstT, maxes, lastT, opens, incs, ratios, tEnd, pct []float64
	var incsI []int64
	lastMin := int64(math.MaxInt64)
	for _, s := range p.seqs {
		rb := p.rounds[s]
		if s-1 < len(rounds) {
			srank = append(srank, float64(rounds[s-1].ShelfRank))
			prank = append(prank, float64(rounds[s-1].PopRank))
		}
		firsts = append(firsts, float64(rb.firstAmt))
		if rb.firstPrv > 0 {
			firstVsHigh = append(firstVsHigh, float64(rb.firstAmt)/float64(rb.firstPrv))
		}
		firstT = append(firstT, float64(rb.firstT))
		mx := int64(0)
		for _, b := range rb.bids {
			mx = max(mx, b.amount)
		}
		maxes = append(maxes, float64(mx))
		lt := rb.bids[len(rb.bids)-1].tEnd
		lastT = append(lastT, float64(lt))
		lastMin = min(lastMin, lt)
	}
	for _, b := range p.bids {
		tEnd = append(tEnd, float64(b.tEnd))
		if b.hasBal {
			pct = append(pct, b.pctBal)
		}
		if !b.hasPrev {
			opens = append(opens, float64(b.amount))
			continue
		}
		incsI = append(incsI, b.amount-b.prev)
		incs = append(incs, float64(b.amount-b.prev))
		ratios = append(ratios, float64(b.amount)/float64(b.prev))
	}
	a.StoreShelfRankMed, a.StorePopRankMed = medianOf(srank), medianOf(prank)
	a.OpenBidMed, a.FirstBidMed, a.FirstBidTFromStartMsMed = medianOf(opens), medianOf(firsts), medianOf(firstT)
	a.FirstBidVsHighMed = medianOf(firstVsHigh)
	if len(incsI) > 0 {
		t := topOf(incsI, 1)
		a.IncMode = iptr(t[0][0])
		switch { // profile.py's pattern
		case float64(t[0][1]) >= math.Max(3, 0.5*float64(len(incsI))):
			a.Pattern = fmt.Sprintf("fixed step +%d", t[0][0])
		case len(ratios) >= 3 && *pctOf(ratios, 0.75)-*pctOf(ratios, 0.25) < 0.03:
			a.Pattern = fmt.Sprintf("multiplicative x%.3f", *medianOf(ratios))
		default:
			a.Pattern = "mixed"
		}
	} else {
		a.Pattern = "single bids"
	}
	a.IncMed, a.RatioMed = medianOf(incs), medianOf(ratios)
	a.BidTEndMsMed, a.LastBidTEndMsMed, a.LastBidTEndMsMin = medianOf(tEnd), medianOf(lastT), iptr(lastMin)
	mx := int64(0)
	for _, v := range maxes {
		mx = max(mx, int64(v))
	}
	a.MaxBid, a.MaxBidMed = iptr(mx), medianOf(maxes)
	if len(pct) > 0 {
		best := pct[0]
		for _, v := range pct {
			best = math.Max(best, v)
		}
		a.MaxPctBalance = fptr(best)
	}
	a.OutbidEvents = len(p.outbid)
	var answered []float64
	for _, x := range p.outbid {
		if x >= 0 {
			answered = append(answered, float64(x))
		}
	}
	a.OutbidAnsweredShare = share(len(answered), len(p.outbid))
	a.OutbidReactionMsMed = medianOf(answered)
	a.BidsAfterMaxStores = p.after
	return a
}

func supplyStats(rc *recorder, T int, cfg core.GameConfig, cheapest int64, m core.MapDef, idIdx map[int64]int, nStores int) fpSupply {
	s := fpSupply{DurCap: cfg.MaxContractDuration(), Tick0Durs: []int{}, Tick0Qty: []int{}}
	if rc == nil {
		return s
	}
	s.SignErrors, s.CancelErrors = rc.signErr, rc.cancelErr
	if len(s.SignErrors) == 0 {
		s.SignErrors = nil
	}
	if len(s.CancelErrors) == 0 {
		s.CancelErrors = nil
	}
	var cs []*fpContract
	for _, c := range rc.contracts {
		if c.dur > 0 {
			cs = append(cs, c)
		}
	}
	sort.Slice(cs, func(a, b int) bool { return cs[a].id < cs[b].id })
	s.NContracts = len(cs)
	if len(cs) == 0 {
		return s
	}
	cancelledAt := func(c *fpContract) int64 {
		if t, ok := rc.cancelled[c.id]; ok {
			return t
		}
		return -1
	}
	s.Status = map[string]int{}
	var durs, qtys, prem []int64
	var qshelf, qdelay, offerCheap []float64
	sups := map[int64]bool{}
	perTick := map[int64]int{}
	first, last := cs[0].submit, cs[0].submit
	atCap := 0
	for _, c := range cs {
		durs = append(durs, int64(c.dur))
		qtys = append(qtys, int64(c.qty))
		prem = append(prem, c.price-c.listed)
		offerCheap = append(offerCheap, float64(c.price-cheapest))
		if si, ok := idIdx[c.store]; ok && m.Stores[si].ShelfCapacity > 0 {
			qshelf = append(qshelf, float64(c.qty)/float64(m.Stores[si].ShelfCapacity))
		}
		if c.start >= 0 {
			qdelay = append(qdelay, float64(c.start-c.submit))
		} else {
			s.NeverStarted++
		}
		if c.dur == s.DurCap {
			atCap++
		}
		sups[c.supplier] = true
		perTick[c.submit]++
		first, last = min(first, c.submit), max(last, c.submit)
		if c.submit > int64(T-30) {
			s.ContractsLast30++
		}
		if c.end > int64(T) {
			s.ContractsBeyondT++
		}
		if c.submit == 0 {
			s.Tick0Contracts++
			s.Tick0Durs = append(s.Tick0Durs, c.dur)
			s.Tick0Qty = append(s.Tick0Qty, c.qty)
		}
		ct := cancelledAt(c)
		switch {
		case ct >= 0:
			s.Status["CANCELLED"]++
		case c.start < 0 && c.end > int64(T):
			s.Status["QUEUED"]++
		case c.start >= 0 && c.end > int64(T):
			s.Status["ACTIVE"]++
		default:
			s.Status["EXPIRED"]++
		}
		if ct < 0 && c.start >= 0 && c.end > int64(T) {
			s.PaidBeyondEnd += (c.end - int64(T)) * int64(c.qty) * c.price
		}
	}
	s.DurMed, s.DurTop = medianOf(toF(durs)), topOf(durs, 3)
	s.DurMode = iptr(s.DurTop[0][0])
	s.DurAtCapShare = share(atCap, len(cs))
	s.QtyMed, s.QtyTop, s.QtyPerShelfMed = medianOf(toF(qtys)), topOf(qtys, 3), medianOf(qshelf)
	s.PremiumMed, s.PremiumTop, s.PremiumMean = medianOf(toF(prem)), topOf(prem, 3), meanOf(toF(prem))
	s.OfferMinusCheapestMed = medianOf(offerCheap)
	s.NSuppliersUsed = len(sups)
	s.ContractsPerStoreTick = fptr(float64(len(cs)) / float64(max(1, nStores)) / float64(max(1, T)))
	for _, n := range perTick {
		s.MaxContractsOneTick = max(s.MaxContractsOneTick, n)
	}
	s.QueueDelayMed = medianOf(qdelay)
	s.ByListed = map[string]*fpTier{}
	for _, c := range cs {
		k := strconv.FormatInt(c.listed, 10)
		t := s.ByListed[k]
		if t == nil {
			t = &fpTier{}
			s.ByListed[k] = t
		}
		t.N++
		t.qty, t.prem = append(t.qty, int64(c.qty)), append(t.prem, c.price-c.listed)
		sz := 0
		if c.qty > 60 {
			sz = 2
		} else if c.qty > 20 {
			sz = 1
		}
		switch {
		case c.start < 0:
			t.NeverBySz[sz]++
		case c.start <= max(c.submit+1, 1):
			t.NextBySz[sz]++
		default:
			t.LaterBySz[sz]++
		}
		if c.start >= 0 {
			end := c.end
			if ct := cancelledAt(c); ct >= 0 && ct < end {
				end = ct
			}
			if end > c.start {
				t.Units += int64(c.qty) * (end - c.start)
			}
		}
	}
	for _, t := range s.ByListed {
		t.QtyMed, t.PremMed = medianOf(toF(t.qty)), medianOf(toF(t.prem))
	}
	s.FirstContractTick, s.LastContractTick = iptr(first), iptr(last)
	// re-up lead: live coverage left on the store when a new contract is submitted; cadence between submit ticks
	byStore := map[int64][]*fpContract{}
	var storeOrder []int64
	for _, c := range cs {
		if byStore[c.store] == nil {
			storeOrder = append(storeOrder, c.store)
		}
		byStore[c.store] = append(byStore[c.store], c)
	}
	var leads, cadence []float64
	for _, st := range storeOrder {
		lst := byStore[st]
		sort.SliceStable(lst, func(a, b int) bool {
			if lst[a].submit != lst[b].submit {
				return lst[a].submit < lst[b].submit
			}
			return lst[a].id < lst[b].id
		})
		var subs []int64
		for _, c := range lst {
			if len(subs) == 0 || subs[len(subs)-1] != c.submit {
				subs = append(subs, c.submit)
			}
		}
		for k := 1; k < len(subs); k++ {
			cadence = append(cadence, float64(subs[k]-subs[k-1]))
		}
		for k, c := range lst {
			best := int64(-1)
			for _, p := range lst[:k] {
				if p.submit >= c.submit {
					continue
				}
				e := p.end
				if ct := cancelledAt(p); ct >= 0 {
					e = min(e, ct)
				}
				if e > c.submit {
					best = max(best, e)
				}
			}
			if best >= 0 {
				leads = append(leads, float64(best-c.submit))
			} else {
				leads = append(leads, 0)
			}
		}
	}
	s.ReupLeadMed, s.SubmitCadenceMed = medianOf(leads), medianOf(cadence)
	var rem []float64
	lastTick := 0
	for _, c := range cs {
		if ct := cancelledAt(c); ct >= 0 {
			s.Cancels++
			rem = append(rem, float64(c.end-ct))
			if c.end-ct <= 1 {
				lastTick++
			}
		}
	}
	s.CancelRemainingMed = medianOf(rem)
	s.CancelLastTickShare = share(lastTick, s.Cancels)
	return s
}

// stockStats: sold, wanted, stockouts over the house's stores and ticks 1..T (from the trace).
func stockStats(s *fpSupply, trace []sim.TickTrace, owned []int, T int) {
	ticks, stockout := 0, 0
	for _, tr := range trace {
		if tr.Tick < 1 || tr.Tick > int64(T) {
			continue
		}
		for _, si := range owned {
			if si >= len(tr.Sold) || si >= len(tr.Willing) {
				continue
			}
			ticks++
			so, de := int64(tr.Sold[si]), int64(tr.Willing[si])
			s.Sold += so
			s.Demanded += de
			if de > so {
				stockout++
				s.LostUnits += de - so
			}
		}
	}
	if s.Demanded > 0 {
		s.FillRatio = fptr(float64(s.Sold) / float64(s.Demanded))
	}
	s.StockoutTicksShare = share(stockout, ticks)
}

func pricingStats(rc *recorder, trace []sim.TickTrace, owned []int, storeZones, zoneStores [][]int, idIdx map[int64]int,
	T int, cheapest int64, avgSup float64) fpPricing {
	p := fpPricing{WarmupPricesT0to5: []int64{}}
	if rc != nil {
		p.PriceSets = rc.priceSets
		if len(rc.priceErr) > 0 {
			p.SetErrors = rc.priceErr
		}
	}
	if len(owned) == 0 {
		return p
	}
	isMine := map[int]bool{}
	for _, si := range owned {
		isMine[si] = true
	}
	// price changes per store, store-major as profile.py lists them
	if rc != nil {
		bySt := map[int][]fpPriceChange{}
		for _, c := range rc.prices {
			if si, ok := idIdx[c.store]; ok && isMine[si] {
				bySt[si] = append(bySt[si], c)
			}
		}
		for k, c := range rc.prices {
			if si, ok := idIdx[c.store]; ok && isMine[si] {
				p.FirstPrice, p.FirstPriceTick = iptr(rc.prices[k].price), iptr(c.tick)
				break
			}
		}
		for _, si := range owned {
			ch := bySt[si]
			p.PriceChanges += len(ch)
			for k, c := range ch {
				if c.tick <= 5 {
					p.WarmupPricesT0to5 = append(p.WarmupPricesT0to5, c.price)
				}
				if k > 0 && c.price != ch[k-1].price && c.tick >= 1 {
					if c.price > ch[k-1].price {
						p.UpMoves++
					} else {
						p.DownMoves++
					}
				}
			}
		}
		if len(p.WarmupPricesT0to5) > 10 {
			p.WarmupPricesT0to5 = p.WarmupPricesT0to5[:10]
		}
		p.ChangesPer100 = fptr(float64(p.PriceChanges) / float64(len(owned)) / float64(max(1, T)) * 100)
	}
	const nb = 10
	rev, sold := make([]float64, nb), make([]float64, nb)
	var levels, last30, prev30, peerRatio, realized []float64
	for _, tr := range trace {
		t := int(tr.Tick)
		if t < 1 || t > T {
			continue
		}
		b := (t - 1) * nb / T
		for _, si := range owned {
			if si >= len(tr.Price) || si >= len(tr.Sold) {
				continue
			}
			pr, so := tr.Price[si], tr.Sold[si]
			if so > 0 {
				up := math.Max(0, float64(pr)) // never set (-1) sells for free
				realized = append(realized, up)
				rev[b] += up * float64(so)
				sold[b] += float64(so)
			}
			if pr < 0 {
				continue
			}
			levels = append(levels, float64(pr))
			if t > T-30 {
				last30 = append(last30, float64(pr))
			} else if t > T-60 {
				prev30 = append(prev30, float64(pr))
			}
			var peers []float64
			for _, zi := range storeZones[si] {
				for _, o := range zoneStores[zi] {
					if o != si && o < len(tr.Price) && o < len(tr.Owner) && tr.Owner[o] >= 0 && tr.Price[o] > 0 {
						peers = append(peers, float64(tr.Price[o]))
					}
				}
			}
			if len(peers) > 0 {
				if mp := *meanOf(peers); mp > 0 {
					peerRatio = append(peerRatio, float64(pr)/mp)
				}
			}
		}
	}
	p.PriceMed, p.PriceP10, p.PriceP90 = medianOf(levels), pctOf(levels, 0.1), pctOf(levels, 0.9)
	if p.PriceMed != nil && cheapest > 0 {
		p.MarkupVsCheapest = fptr(*p.PriceMed / float64(cheapest))
	}
	if p.PriceMed != nil && avgSup > 0 {
		p.MarkupVsAvgSupplier = fptr(*p.PriceMed / avgSup)
	}
	p.PriceVsZonePeersMed, p.RealizedPriceMed = medianOf(peerRatio), medianOf(realized)
	p.PriceLast30Med, p.PricePrev30Med = medianOf(last30), medianOf(prev30)
	if len(trace) > 0 && T > 0 {
		for b := 0; b < nb; b++ {
			p.BucketTicks = append(p.BucketTicks, (b*T+nb-1)/nb+1)
			if sold[b] > 0 {
				p.RealizedPriceBuckets = append(p.RealizedPriceBuckets, fptr(rev[b]/sold[b]))
				if cheapest > 0 {
					p.RealizedVsCheapestBuckets = append(p.RealizedVsCheapestBuckets, fptr(rev[b]/sold[b]/float64(cheapest)))
				} else {
					p.RealizedVsCheapestBuckets = append(p.RealizedVsCheapestBuckets, nil)
				}
			} else {
				p.RealizedPriceBuckets = append(p.RealizedPriceBuckets, nil)
				p.RealizedVsCheapestBuckets = append(p.RealizedVsCheapestBuckets, nil)
			}
		}
	}
	return p
}

// ---------------------------------------------------------------------------------------------------- output

func writeFingerprint(path string, f *fpFile) error {
	out, err := os.Create(path)
	if err != nil {
		return err
	}
	w := bufio.NewWriter(out)
	enc := json.NewEncoder(w)
	if err := enc.Encode(f); err != nil {
		out.Close()
		return err
	}
	if err := w.Flush(); err != nil {
		out.Close()
		return err
	}
	return out.Close()
}

// fpAgg averages a metric over every house of a label (every game), skipping the houses where it is undefined.
type fpAgg struct{ sum, n float64 }

func (a *fpAgg) add(x *float64) {
	if x != nil {
		a.sum += *x
		a.n++
	}
}

func (a *fpAgg) addI(x int64) { a.sum += float64(x); a.n++ }

func (a fpAgg) str(format string) string {
	if a.n == 0 {
		return "-"
	}
	return fmt.Sprintf(format, a.sum/a.n)
}

func i2f(x *int) *float64 {
	if x == nil {
		return nil
	}
	v := float64(*x)
	return &v
}

// printFingerprintSummary prints the per-label means over houses and games, labels in `order` first.
func printFingerprintSummary(games []*fpGame, order []string) {
	type row struct {
		n                                                                 int
		rank, score, rev, stores, paid, fill, markup, dur, qty, prem, ctr fpAgg
		canc, chg, lastBid, rounds, firstRound, maxPctB                   fpAgg
	}
	rows := map[string]*row{}
	var labels []string
	get := func(l string) *row {
		if rows[l] == nil {
			rows[l] = &row{}
			labels = append(labels, l)
		}
		return rows[l]
	}
	for _, l := range order {
		get(l)
	}
	type topAgg struct {
		n     int
		price float64
	}
	top := map[string]*topAgg{}
	var topOrder []string
	topN := 0
	for _, g := range games {
		if g == nil {
			continue
		}
		for _, h := range g.Houses {
			r := get(h.Label)
			r.n++
			r.rank.addI(int64(h.Outcome.Rank))
			r.score.addI(h.Outcome.Score)
			r.rev.addI(h.Outcome.Revenue)
			r.stores.addI(int64(h.Outcome.Stores))
			r.paid.add(h.Outcome.PaidPerStore)
			r.fill.add(h.Supply.FillRatio)
			r.markup.add(h.Pricing.MarkupVsCheapest)
			r.dur.add(h.Supply.DurMed)
			r.qty.add(h.Supply.QtyMed)
			r.prem.add(h.Supply.PremiumMed)
			r.ctr.addI(int64(h.Supply.NContracts))
			r.canc.addI(int64(h.Supply.Cancels))
			r.chg.add(h.Pricing.ChangesPer100)
			r.lastBid.add(h.Auction.LastBidTEndMsMed)
			r.rounds.addI(int64(h.Auction.NRoundsBid))
			r.firstRound.add(i2f(h.Auction.FirstRoundBid))
			r.maxPctB.add(h.Auction.MaxPctBalance)
		}
		if t := g.TopPop["top1"]; len(t) > 0 {
			topN++
			w := t[0].Winner
			if w == "" {
				w = "(unsold)"
			}
			if top[w] == nil {
				top[w] = &topAgg{}
				topOrder = append(topOrder, w)
			}
			top[w].n++
			top[w].price += float64(t[0].Price)
		}
	}
	fmt.Printf("\nfingerprint: mean per house over houses and games (- = undefined for every house of the label)\n")
	fmt.Printf("%-28s %5s %6s %9s %9s %5s %7s %5s %6s %5s %5s %5s %6s %6s %6s %7s %5s %5s %5s\n", "label", "n", "rank", "score",
		"revenue", "strs", "paid/st", "fill", "px/chp", "dur", "qty", "prem", "ctr/g", "canc/g", "chg100", "lastbid", "rds", "1st", "maxb%")
	for _, l := range labels {
		r := rows[l]
		if r.n == 0 {
			continue
		}
		maxb := "-"
		if r.maxPctB.n > 0 {
			maxb = fmt.Sprintf("%.0f", 100*r.maxPctB.sum/r.maxPctB.n)
		}
		fmt.Printf("%-28s %5d %6s %9s %9s %5s %7s %5s %6s %5s %5s %5s %6s %6s %6s %7s %5s %5s %5s\n", l, r.n, r.rank.str("%.2f"),
			r.score.str("%.0f"), r.rev.str("%.0f"), r.stores.str("%.2f"), r.paid.str("%.0f"), r.fill.str("%.3f"), r.markup.str("%.2f"),
			r.dur.str("%.1f"), r.qty.str("%.0f"), r.prem.str("%.1f"), r.ctr.str("%.0f"), r.canc.str("%.0f"), r.chg.str("%.1f"),
			r.lastBid.str("%.0f"), r.rounds.str("%.1f"), r.firstRound.str("%.1f"), maxb)
	}
	if topN > 0 {
		sort.SliceStable(topOrder, func(a, b int) bool { return top[topOrder[a]].n > top[topOrder[b]].n })
		var parts []string
		for _, w := range topOrder {
			t := top[w]
			parts = append(parts, fmt.Sprintf("%s %.0f%% (%.0f)", w, 100*float64(t.n)/float64(topN), t.price/float64(t.n)))
		}
		fmt.Printf("top-pop store (pop rank 1) won by: %s\n", strings.Join(parts, " · "))
	}
}
