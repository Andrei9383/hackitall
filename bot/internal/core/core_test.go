package core

import (
	"encoding/json"
	"math"
	"testing"
)

type nop struct{}

func (nop) Name() string               { return "nop" }
func (nop) Act(*Obs) ([]Action, int64) { return nil, 0 }

func TestRegistry(t *testing.T) {
	Register("nop-test", func(json.RawMessage, int64) (Strategy, error) { return nop{}, nil })
	s, err := New("nop-test", nil, 1)
	if err != nil || s.Name() != "nop" {
		t.Fatalf("New: %v %v", s, err)
	}
	if _, err := New("missing", nil, 1); err == nil {
		t.Fatal("unknown strategy must be an error")
	}
}

// The manual's worked example: one zone of 200, two stores rated 3.0, reservation 60.
func TestManualShoppingExample(t *testing.T) {
	c := Customers(200, 3, 6)
	if c != 100 {
		t.Fatalf("customers = %d", c)
	}
	if w := WillingDemand(c, DefDemandPerCustomer, 20, 60); w != 100 {
		t.Fatalf("willing at 20 = %d", w)
	}
	if w := WillingDemand(c, DefDemandPerCustomer, 40, 60); w != 50 {
		t.Fatalf("willing at 40 = %d", w)
	}
	if w := WillingDemand(c, DefDemandPerCustomer, 60, 60); w != 0 {
		t.Fatalf("willing at the reservation price = %d", w)
	}
	if d := FulfillmentDelta(100, 80, 0.8, 0.02, 0.05); d != 0 {
		t.Fatalf("fulfillment at target = %v", d)
	}
	if d := FulfillmentDelta(50, 50, 0.8, 0.02, 0.05); math.Abs(d-0.004) > 1e-12 {
		t.Fatalf("fulfillment at 100%% = %v", d)
	}
	if d := FulfillmentDelta(100, 0, 0.8, 0.02, 0.05); math.Abs(d+0.04) > 1e-12 {
		t.Fatalf("fulfillment at 0%% = %v", d)
	}
}

// The manual's refund example: 10 units at 50 for 5 ticks submitted after tick 10 (endTick 15), active at 11.
func TestManualRefundExample(t *testing.T) {
	if r := Refund(50, 10, 5, 11, 15, 13, 20); r != 1200 {
		t.Fatalf("active, cancelled after tick 13: %d", r)
	}
	if r := Refund(50, 10, 5, -1, 15, 14, 20); r != 2000 {
		t.Fatalf("queued before endTick: %d", r)
	}
	if r := Refund(50, 10, 5, -1, 15, 15, 20); r != 0 {
		t.Fatalf("queued at endTick: %d", r)
	}
	// One delivery left (tick 15), yet two ticks are refunded: 0.8 * 2 * 500.
	if r := Refund(50, 10, 5, 11, 15, 14, 20); r != 800 {
		t.Fatalf("active, cancelled after tick 14: %d", r)
	}
}
