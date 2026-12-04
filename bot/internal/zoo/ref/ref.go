// Package ref is the organizers' reference bot (spicerush/playbot, internal/strategy/naive.go) as a
// core.Strategy, so that it can play in the simulator and through our live driver. Same knobs as its flags.
//
// Faithful to the original, including its quirks: it bids once (a fixed fraction of its cash, or high bid + 1)
// and never again after one accepted bid; it keeps a single contract alive, on its first store, at the
// supplier's listed price; it sets the price of a store once, when that store first has a contract.
// One difference is optional: the original only acts on tick events, so it signs on tick 1, not tick 0
// (param signAtTick0 = false keeps that).
package ref

import (
	"bytes"
	"encoding/json"
	"fmt"

	"hackitall/bot/internal/core"
)

const Name = "ref"

func init() {
	core.Register(Name, func(params json.RawMessage, seed int64) (core.Strategy, error) { return New(params) })
}

type Params struct {
	BidMultiplier float64 `json:"bidMultiplier"` // fraction of balance to bid
	PriceMargin   float64 `json:"priceMargin"`   // price = supplier price × margin
	ContractQty   int     `json:"contractQty"`   // units per tick
	ContractDur   int     `json:"contractDur"`   // ticks
	MaxContracts  int     `json:"maxContracts"`  // live contracts cap
	SignAtTick0   bool    `json:"signAtTick0"`   // the original waits for the first tick event
}

func DefaultParams() Params {
	return Params{BidMultiplier: 0.3, PriceMargin: 1.2, ContractQty: 10, ContractDur: 20, MaxContracts: 3}
}

type Ref struct {
	p          Params
	leadSeen   map[int64]bool // rounds where we were seen leading ("WonStores" in the original)
	bidRounds  map[int64]bool
	pendingOK  int // bids sent and not refused
	priced     map[int64]bool
	signFails  int   // failed signs on the current tick: try the next supplier
	signTick   int64 // tick of signFails
	signInFlit bool
	startBal   int64 // the original reads its balance at startup and only updates it from tick events
	started    bool
}

func New(raw json.RawMessage) (*Ref, error) {
	p := DefaultParams()
	if len(bytes.TrimSpace(raw)) > 0 && string(raw) != "null" {
		dec := json.NewDecoder(bytes.NewReader(raw))
		dec.DisallowUnknownFields()
		if err := dec.Decode(&p); err != nil {
			return nil, fmt.Errorf("ref params: %w", err)
		}
	}
	return &Ref{p: p, leadSeen: map[int64]bool{}, bidRounds: map[int64]bool{}, priced: map[int64]bool{}}, nil
}

func (r *Ref) Name() string { return Name }

func (r *Ref) Act(o *core.Obs) ([]core.Action, int64) {
	if !r.started {
		r.started, r.startBal = true, o.Balance
	}
	for _, res := range o.Results {
		switch res.Action.Kind {
		case core.Bid:
			if !res.OK {
				r.pendingOK--
				delete(r.bidRounds, res.Action.Round) // the original marks a round only after a successful call
			}
		case core.Sign:
			r.signInFlit = false
			if !res.OK {
				if r.signTick != o.Tick {
					r.signTick, r.signFails = o.Tick, 0
				}
				r.signFails++
			}
		case core.SetPrice:
			if !res.OK {
				delete(r.priced, res.Action.Store)
			}
		}
	}
	for _, rd := range append(append([]core.Round(nil), o.Open...), o.Closed...) {
		if rd.Leader == o.Me && o.Me != "" {
			r.leadSeen[rd.ID] = true
		}
	}
	switch o.Phase {
	case core.Auction:
		return r.auction(o), 0
	case core.Playing:
		if o.Why != core.WhyTick && o.Why != core.WhyAuction && o.Why != core.WhyResults {
			return nil, 0
		}
		if o.Tick == 0 && !r.p.SignAtTick0 {
			return nil, 0
		}
		acts := r.contracts(o)
		return append(acts, r.pricing(o)...), 0
	}
	return nil, 0
}

func (r *Ref) auction(o *core.Obs) []core.Action {
	var acts []core.Action
	for _, rd := range o.Open {
		if rd.Leader == o.Me {
			continue
		}
		if len(r.leadSeen)+r.pendingOK > 0 {
			continue
		}
		if r.bidRounds[rd.ID] {
			continue
		}
		amount := int64(float64(r.startBal) * r.p.BidMultiplier) // no tick events during the auction

		if amount <= rd.HighBid {
			amount = rd.HighBid + 1
		}
		if amount < 1 {
			amount = 1
		}
		acts = append(acts, core.Action{Kind: core.Bid, Round: rd.ID, Amount: amount, Tag: "ref"})
		r.bidRounds[rd.ID] = true
		r.pendingOK++
	}
	return acts
}

// contracts: one live contract at a time (all suppliers sell the same product), on the first store.
func (r *Ref) contracts(o *core.Obs) []core.Action {
	if len(o.Mine) == 0 || len(o.Suppliers) == 0 || r.signInFlit {
		return nil
	}
	alive := 0
	for _, c := range o.Contracts {
		if c.Status == core.Active || c.Status == core.Queued {
			alive++
		}
	}
	if alive > 0 || r.p.MaxContracts <= 0 {
		return nil
	}
	if r.signTick != o.Tick {
		r.signTick, r.signFails = o.Tick, 0
	}
	if r.signFails >= len(o.Suppliers) {
		return nil
	}
	sup := o.Suppliers[r.signFails]
	r.signInFlit = true
	return []core.Action{{Kind: core.Sign, Supplier: sup.ID, Store: o.Mine[0].ID, Qty: r.p.ContractQty,
		Price: sup.Price, Dur: r.p.ContractDur, Tag: "ref"}}
}

// pricing: once per store, when the store has a live contract: supplier price × margin.
func (r *Ref) pricing(o *core.Obs) []core.Action {
	price := map[int64]int64{}
	for _, s := range o.Suppliers {
		price[s.ID] = s.Price
	}
	var acts []core.Action
	for _, ms := range o.Mine {
		if r.priced[ms.ID] {
			continue
		}
		for _, c := range o.Contracts {
			if c.StoreID != ms.ID || (c.Status != core.Active && c.Status != core.Queued) {
				continue
			}
			p := int64(float64(price[c.SupplierID]) * r.p.PriceMargin)
			if p <= 0 {
				continue
			}
			acts = append(acts, core.Action{Kind: core.SetPrice, Store: ms.ID, Price: p, Tag: "ref"})
			r.priced[ms.ID] = true
			break
		}
	}
	return acts
}
