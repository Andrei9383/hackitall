// Package vanillageminiv3 implements the "vanilla-gemini-v3" strategy,
// a third-generation Spice Rush bot iterating on vanilla-gemini-v2 strictly
// from public game rules, engine semantics, and bot/internal/core.
package vanillageminiv3

import (
	"bytes"
	"encoding/json"
	"fmt"
	"math/rand"

	"hackitall/bot/internal/core"
)

const strategyName = "vanilla-gemini-v3"

func init() {
	core.Register(strategyName, New)
}

// Params configures the vanilla-gemini-v3 strategy. Missing JSON fields take defaults.
type Params struct {
	SnipeLeadMs        int64   `json:"snipeLeadMs"`
	BidProfitShare     float64 `json:"bidProfitShare"`
	SuperStoreShare    float64 `json:"superStoreShare"`
	RatingHorizonCap   float64 `json:"ratingHorizonCap"`
	RatingHorizonScale float64 `json:"ratingHorizonScale"`
	RivalDrainWeight   float64 `json:"rivalDrainWeight"`
	ShelfBufferFrac    float64 `json:"shelfBufferFrac"`
	MaxTrancheQty      int     `json:"maxTrancheQty"`
	ContestedTick0Prem int64   `json:"contestedTick0Prem"`
	EnableEarlyCancel  *bool   `json:"enableEarlyCancel"`
	EnablePenProbe     *bool   `json:"enablePenProbe"`
	EnableBridgeSupply *bool   `json:"enableBridgeSupply"`
	EnableSameTickRen  *bool   `json:"enableSameTickRen"`
	EnableZeroStockMax *bool   `json:"enableZeroStockMax"`
	EnableMarketSnipe  *bool   `json:"enableMarketSnipe"`
}

func boolPtr(b bool) *bool { return &b }

func defaultParams() Params {
	return Params{
		SnipeLeadMs:        185,
		BidProfitShare:     0.62,
		SuperStoreShare:    0.82,
		RatingHorizonCap:   200.0,
		RatingHorizonScale: 0.80,
		RivalDrainWeight:   0.52,
		ShelfBufferFrac:    0.25,
		MaxTrancheQty:      75,
		ContestedTick0Prem: 3,
		EnableEarlyCancel:  boolPtr(true),
		EnablePenProbe:     boolPtr(true),
		EnableBridgeSupply: boolPtr(true),
		EnableSameTickRen:  boolPtr(true),
		EnableZeroStockMax: boolPtr(true),
		EnableMarketSnipe:  boolPtr(true),
	}
}

func (p Params) earlyCancelEnabled() bool {
	return p.EnableEarlyCancel == nil || *p.EnableEarlyCancel
}

func (p Params) penProbeEnabled() bool {
	return p.EnablePenProbe == nil || *p.EnablePenProbe
}

func (p Params) bridgeSupplyEnabled() bool {
	return p.EnableBridgeSupply == nil || *p.EnableBridgeSupply
}

func (p Params) sameTickRenEnabled() bool {
	return p.EnableSameTickRen == nil || *p.EnableSameTickRen
}

func (p Params) zeroStockMaxEnabled() bool {
	return p.EnableZeroStockMax == nil || *p.EnableZeroStockMax
}

func (p Params) marketSnipeEnabled() bool {
	return p.EnableMarketSnipe == nil || *p.EnableMarketSnipe
}

type demandObs struct {
	custs      []int
	price      int64
	sold       int
	avail      int
	stockedOut bool
	obsDelta   float64
}

type pendingCancel struct {
	price     int64
	qty       int
	dur       int
	startTick int64
	endTick   int64
	tick      int64
	isProbe   bool
}

type storeSnapshot struct {
	stock         int
	rating        float64
	price         int64
	custs         []int
	zones         []int64
	contestedFrac float64
	deliv         int
}

// Strategy implements core.Strategy and core.Reporter for vanilla-gemini-v3.
type Strategy struct {
	params Params
	seed   int64
	rng    *rand.Rand

	startingBalance int64
	learnedMaxDur   int
	probedMaxDur    bool
	probedPen       bool
	penProbeID      int64
	penProbeCancel  bool
	penProbeDone    bool
	probeTick       int64

	// Auction state
	lastBidMs        int64
	bidCooldownUntil int64
	lastBidRound     int64
	lastBidAmount    int64
	estOneWayMs      int64
	snipeMarginMs    int64
	rttMeasured      bool
	bidInFlightAt    int64
	lateSnipersSeen  int
	closedTracked    int
	myBidRounds       map[int64]bool
	roundLastHighBid  map[int64]int64
	roundEarlyHighBid map[int64]int64
	bidTooLowRound    int64
	bidTooLowAmt      int64

	// Playing tick bookkeeping
	lastObsTick         int64
	lastSignTick        int64
	resultsRetriedTick  int64
	resultsRetryCount   int
	lastBalanceSeen     int64
	lastBalanceValid    bool

	// Online calibration
	estD               float64
	estK               float64
	maxResPrice        float64
	demandHistory      []demandObs
	estCancelPenPct    int
	penCalibrated      bool
	pendingCancels     map[int64]pendingCancel
	prevStores         map[int64]storeSnapshot
	zoneAvgPrice       map[int64]float64
	zoneHasAvg         map[int64]bool
	calProbeDone       bool
	needUpwardProbe    bool
	consecStockouts    map[int64]int

	// Supplier queue adaptation
	supPremium     map[int64]int64
	contractSubMap map[int64]int64
	stuckFlagged   map[int64]bool
	stuckTicks     map[int64]int

	// Telemetry counters
	bidsSent       int
	signsSent      int
	cancelsSent    int
	earlyCancels   int
	bridgeSigns    int
	pricesSent     int
	refusalsSeen   int
	stockoutsSeen  int
	overflowsEst   int
	calibrationHit int

	// Per-Act read-only observation index (cleared before Act returns).
	inAct    bool
	curWorld *worldIndex
}

// New constructs a vanilla-gemini-v3 Strategy from optional JSON parameters and seed.
func New(raw json.RawMessage, seed int64) (core.Strategy, error) {
	p := defaultParams()
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) > 0 && string(trimmed) != "null" {
		dec := json.NewDecoder(bytes.NewReader(trimmed))
		dec.DisallowUnknownFields()
		if err := dec.Decode(&p); err != nil {
			return nil, fmt.Errorf("%s: invalid params: %w", strategyName, err)
		}
	}
	return &Strategy{
		params:             p,
		seed:               seed,
		rng:                rand.New(rand.NewSource(seed)),
		estOneWayMs:        110,
		snipeMarginMs:      75,
		probeTick:          -1,
		lastObsTick:        -1,
		lastSignTick:       -1,
		resultsRetriedTick: -1,
		estD:               core.DefDemandPerCustomer,
		estK:               core.DefElasticityK,
		estCancelPenPct:    core.DefCancelPenaltyPct,
		pendingCancels:     make(map[int64]pendingCancel),
		prevStores:         make(map[int64]storeSnapshot),
		zoneAvgPrice:       make(map[int64]float64),
		zoneHasAvg:         make(map[int64]bool),
		consecStockouts:    make(map[int64]int),
		supPremium:         make(map[int64]int64),
		contractSubMap:     make(map[int64]int64),
		stuckFlagged:       make(map[int64]bool),
		stuckTicks:         make(map[int64]int),
		myBidRounds:        make(map[int64]bool),
		roundLastHighBid:   make(map[int64]int64),
		roundEarlyHighBid:  make(map[int64]int64),
	}, nil
}

// Name returns the registered strategy name.
func (s *Strategy) Name() string { return strategyName }

// Report exposes diagnostic counters for match telemetry.
func (s *Strategy) Report() map[string]float64 {
	return map[string]float64{
		"bids_sent":      float64(s.bidsSent),
		"signs_sent":     float64(s.signsSent),
		"bridge_signs":   float64(s.bridgeSigns),
		"cancels_sent":   float64(s.cancelsSent),
		"early_cancels":  float64(s.earlyCancels),
		"prices_sent":    float64(s.pricesSent),
		"refusals_seen":  float64(s.refusalsSeen),
		"stockouts_seen": float64(s.stockoutsSeen),
		"est_d":          s.estD,
		"est_k":          s.estK,
		"est_pen_pct":    float64(s.estCancelPenPct),
	}
}

// Act processes the latest observation and returns actions plus an optional wake-up timer.
func (s *Strategy) Act(o *core.Obs) ([]core.Action, int64) {
	if o == nil || o.Phase == core.Finished {
		return nil, 0
	}
	s.inAct = true
	s.curWorld = nil
	defer func() {
		s.inAct = false
		s.curWorld = nil
	}()

	if s.startingBalance == 0 {
		if o.Set.StartingBalance > 0 {
			s.startingBalance = o.Set.StartingBalance
		} else if o.Balance > 0 {
			s.startingBalance = o.Balance
		} else {
			s.startingBalance = 100_000
		}
	}
	if o.Set.MaxContractDur > 0 {
		if s.learnedMaxDur == 0 || o.Set.MaxContractDur < s.learnedMaxDur {
			s.learnedMaxDur = o.Set.MaxContractDur
		}
	}

	ev := s.processResults(o)

	var actions []core.Action
	var wakeAt int64

	switch o.Phase {
	case core.Lobby:
		// Wait for auction.
	case core.Auction:
		actions, wakeAt = s.handleAuction(o, ev)
	case core.Playing:
		actions = s.handlePlaying(o, ev)
	}

	s.lastBalanceSeen = o.Balance
	s.lastBalanceValid = true
	return actions, wakeAt
}

type resultEvents struct {
	durationLimitHit bool
	penProbeSigned   bool
	penProbeCalDone  bool
	bidTooLow        bool
}

func (s *Strategy) processResults(o *core.Obs) resultEvents {
	var ev resultEvents
	cancelOKCount := 0
	var lastOKCancel pendingCancel
	var acceptedSignSpend int64
	hasNonCancelNonSign := false

	for _, res := range o.Results {
		if res.Action.Kind == core.Bid && s.bidInFlightAt > 0 && o.NowMs > s.bidInFlightAt {
			rtt := o.NowMs - s.bidInFlightAt
			oneWay := rtt / 2
			if oneWay < 5 {
				oneWay = 5
			}
			if oneWay > 350 {
				oneWay = 350
			}
			if !s.rttMeasured {
				s.estOneWayMs = oneWay
				s.rttMeasured = true
			} else {
				// Track upper-biased EMA so latency jitter does not cause ROUND_EXPIRED.
				if oneWay > s.estOneWayMs {
					s.estOneWayMs = (s.estOneWayMs + 3*oneWay) / 4
				} else {
					s.estOneWayMs = (3*s.estOneWayMs + oneWay) / 4
				}
			}
			s.bidInFlightAt = 0
		}

		if res.OK {
			switch res.Action.Kind {
			case core.Cancel:
				if pc, ok := s.pendingCancels[res.Action.Contract]; ok {
					cancelOKCount++
					lastOKCancel = pc
					if pc.isProbe {
						s.penProbeDone = true
						ev.penProbeCalDone = true
					}
					delete(s.pendingCancels, res.Action.Contract)
				}
			case core.Sign:
				acceptedSignSpend += res.Action.Price * int64(res.Action.Qty) * int64(res.Action.Dur)
				if res.ContractID > 0 {
					s.contractSubMap[res.ContractID] = o.Tick
					if res.Action.Tag == "probe-pen" {
						s.penProbeID = res.ContractID
						ev.penProbeSigned = true
					}
				}
			case core.Bid:
				hasNonCancelNonSign = true
			}
			continue
		}

		s.refusalsSeen++
		if res.Action.Kind == core.Cancel {
			if pc, ok := s.pendingCancels[res.Action.Contract]; ok && pc.isProbe {
				s.penProbeDone = true
				ev.penProbeCalDone = true
			}
			delete(s.pendingCancels, res.Action.Contract)
		}
		if res.Action.Kind == core.Sign && res.Action.Tag == "probe-pen" {
			s.penProbeDone = true
		}

		switch res.Code {
		case "BID_TOO_LOW":
			s.lateSnipersSeen++
			ev.bidTooLow = true
			s.bidTooLowRound = res.Action.Round
			if res.Action.Amount > s.bidTooLowAmt {
				s.bidTooLowAmt = res.Action.Amount
			}
		case "ROUND_EXPIRED", "ROUND_CLOSED":
			s.snipeMarginMs += 40
			if s.snipeMarginMs > 400 {
				s.snipeMarginMs = 400
			}
		case "DURATION_LIMIT":
			if res.Limit > 0 && (s.learnedMaxDur == 0 || res.Limit < s.learnedMaxDur) {
				s.learnedMaxDur = res.Limit
			}
			ev.durationLimitHit = true
		case "RATE_LIMITED", "BID_RATE_LIMITED":
			retry := res.RetryMs
			if retry <= 0 {
				retry = s.bidCooldownMs(o)
			}
			if o.NowMs > 0 {
				until := o.NowMs + retry
				if until > s.bidCooldownUntil {
					s.bidCooldownUntil = until
				}
			}
		}
	}

	// Exact cancel penalty calibration on WhyResults (works even when combined with accepted Signs!).
	if o.Why == core.WhyResults && !s.penCalibrated && cancelOKCount == 1 && !hasNonCancelNonSign && s.lastBalanceValid {
		gain := (o.Balance - s.lastBalanceSeen) + acceptedSignSpend
		rem := int64(lastOKCancel.dur)
		if lastOKCancel.startTick >= 0 {
			rem = int64(lastOKCancel.dur) - (lastOKCancel.tick - lastOKCancel.startTick)
		}
		if rem > 0 {
			remCost := lastOKCancel.price * int64(lastOKCancel.qty) * rem
			if remCost >= 50 && gain >= 0 && gain <= remCost {
				pen := int((float64(remCost-gain)/float64(remCost))*100.0 + 0.5)
				if pen < 0 {
					pen = 0
				}
				if pen > 100 {
					pen = 100
				}
				s.estCancelPenPct = pen
				s.penCalibrated = true
			}
		}
	}

	return ev
}

func minInt(a, b int) int {
	if a < b {
		return a
	}
	return b
}

func maxInt(a, b int) int {
	if a > b {
		return a
	}
	return b
}

func minInt64(a, b int64) int64 {
	if a < b {
		return a
	}
	return b
}

func maxInt64(a, b int64) int64 {
	if a > b {
		return a
	}
	return b
}
