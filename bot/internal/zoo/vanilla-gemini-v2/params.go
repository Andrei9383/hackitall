// Package vanillageminiv2 implements the "vanilla-gemini-v2" strategy,
// an iteration on vanilla-gemini built strictly from public game docs and engine rules.
package vanillageminiv2

import (
	"bytes"
	"encoding/json"
	"fmt"
	"math/rand"

	"hackitall/bot/internal/core"
)

const strategyName = "vanilla-gemini-v2"

func init() {
	core.Register(strategyName, New)
}

// Params configures the vanilla-gemini-v2 strategy. Missing JSON fields take defaults.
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
}

func boolPtr(b bool) *bool { return &b }

func defaultParams() Params {
	return Params{
		SnipeLeadMs:        170,
		BidProfitShare:     0.60,
		SuperStoreShare:    0.78,
		RatingHorizonCap:   180.0,
		RatingHorizonScale: 0.78,
		RivalDrainWeight:   0.50,
		ShelfBufferFrac:    0.15,
		MaxTrancheQty:      75,
		ContestedTick0Prem: 2,
		EnableEarlyCancel:  boolPtr(true),
	}
}

func (p Params) earlyCancelEnabled() bool {
	if p.EnableEarlyCancel == nil {
		return true
	}
	return *p.EnableEarlyCancel
}

type demandObs struct {
	custs      []int
	price      int64
	sold       int
	avail      int
	stockedOut bool
}

type pendingCancel struct {
	price     int64
	qty       int
	dur       int
	startTick int64
	endTick   int64
	tick      int64
}

type storeSnapshot struct {
	stock  int
	rating float64
	price  int64
	custs  []int // customers per zone at the start of the tick
	zones  []int64
	deliv  int // expected active delivery on next tick
}

// Strategy implements core.Strategy and core.Reporter for vanilla-gemini-v2.
type Strategy struct {
	params Params
	seed   int64
	rng    *rand.Rand

	startingBalance int64
	learnedMaxDur   int
	probedMaxDur    bool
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
	myBidRounds      map[int64]bool

	// Playing tick bookkeeping
	lastObsTick         int64
	lastSignTick        int64
	durationRetriedTick int64
	lastBalanceSeen     int64

	// Online calibration
	estD            float64
	estK            float64
	maxResPrice     float64 // upper bound if sold==0 observed
	demandHistory   []demandObs
	estCancelPenPct int
	penCalibrated   bool
	pendingCancels  map[int64]pendingCancel
	prevStores      map[int64]storeSnapshot
	zoneAvgPrice    map[int64]float64
	zoneHasAvg      map[int64]bool
	calProbeDone    bool

	// Supplier queue adaptation
	supPremium     map[int64]int64
	contractSubMap map[int64]int64 // contractID -> submittedTick
	stuckFlagged   map[int64]bool

	// Telemetry counters
	bidsSent       int
	signsSent      int
	cancelsSent    int
	earlyCancels   int
	pricesSent     int
	refusalsSeen   int
	stockoutsSeen  int
	overflowsEst   int
	calibrationHit int

	// Per-Act read-only observation index (cleared before Act returns).
	inAct    bool
	curWorld *worldIndex
}

// New constructs a vanilla-gemini-v2 Strategy from optional JSON parameters and seed.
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
		params:              p,
		seed:                seed,
		rng:                 rand.New(rand.NewSource(seed)),
		estOneWayMs:         115,
		snipeMarginMs:       55,
		probeTick:           -1,
		lastObsTick:         -1,
		lastSignTick:        -1,
		durationRetriedTick: -1,
		estD:                core.DefDemandPerCustomer,
		estK:                core.DefElasticityK,
		estCancelPenPct:     core.DefCancelPenaltyPct,
		pendingCancels:      make(map[int64]pendingCancel),
		prevStores:          make(map[int64]storeSnapshot),
		zoneAvgPrice:        make(map[int64]float64),
		zoneHasAvg:          make(map[int64]bool),
		supPremium:          make(map[int64]int64),
		contractSubMap:      make(map[int64]int64),
		stuckFlagged:        make(map[int64]bool),
		myBidRounds:         make(map[int64]bool),
	}, nil
}

// Name returns the registered strategy name.
func (s *Strategy) Name() string { return strategyName }

// Report exposes diagnostic counters for match telemetry.
func (s *Strategy) Report() map[string]float64 {
	return map[string]float64{
		"bids_sent":      float64(s.bidsSent),
		"signs_sent":     float64(s.signsSent),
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

	durationLimitHit := s.processResults(o)

	var actions []core.Action
	var wakeAt int64

	switch o.Phase {
	case core.Lobby:
		// Wait for auction.
	case core.Auction:
		actions, wakeAt = s.handleAuction(o)
	case core.Playing:
		actions = s.handlePlaying(o, durationLimitHit)
	}

	s.lastBalanceSeen = o.Balance
	return actions, wakeAt
}

func (s *Strategy) processResults(o *core.Obs) bool {
	durationLimitHit := false
	cancelOKCount := 0
	var lastOKCancel pendingCancel
	otherBalChange := false

	for _, res := range o.Results {
		if res.Action.Kind == core.Bid && s.bidInFlightAt > 0 && o.NowMs > s.bidInFlightAt {
			rtt := o.NowMs - s.bidInFlightAt
			oneWay := rtt / 2
			if oneWay < 15 {
				oneWay = 15
			}
			if oneWay > 350 {
				oneWay = 350
			}
			if !s.rttMeasured {
				s.estOneWayMs = oneWay
				s.rttMeasured = true
			} else {
				// Track upper-biased EMA so latency jitter never causes ROUND_EXPIRED.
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
					delete(s.pendingCancels, res.Action.Contract)
				}
			case core.Sign:
				otherBalChange = true
				if res.ContractID > 0 {
					s.contractSubMap[res.ContractID] = o.Tick
				}
			}
			continue
		}

		s.refusalsSeen++
		if res.Action.Kind == core.Cancel {
			delete(s.pendingCancels, res.Action.Contract)
		}
		switch res.Code {
		case "BID_TOO_LOW":
			s.lateSnipersSeen++
		case "ROUND_EXPIRED", "ROUND_CLOSED":
			s.snipeMarginMs += 45
			if s.snipeMarginMs > 400 {
				s.snipeMarginMs = 400
			}
		case "DURATION_LIMIT":
			if res.Limit > 0 && (s.learnedMaxDur == 0 || res.Limit < s.learnedMaxDur) {
				s.learnedMaxDur = res.Limit
			}
			durationLimitHit = true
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

	// Calibrate cancel penalty if a single isolated Cancel succeeded on WhyResults.
	if o.Why == core.WhyResults && !s.penCalibrated && cancelOKCount == 1 && !otherBalChange && s.lastBalanceSeen > 0 {
		gain := o.Balance - s.lastBalanceSeen
		rem := int64(lastOKCancel.dur)
		if lastOKCancel.startTick >= 0 {
			rem = int64(lastOKCancel.dur) - (lastOKCancel.tick - lastOKCancel.startTick)
		}
		if rem > 0 {
			remCost := lastOKCancel.price * int64(lastOKCancel.qty) * rem
			if remCost >= 100 && gain >= 0 && gain <= remCost {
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

	return durationLimitHit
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
