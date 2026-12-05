package client

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
)

// Card #97: the product named in price writes comes from the drills, PRODUCE/STANDARD only until then.

func TestProductOfPicksMostCapacity(t *testing.T) {
	if _, _, _, ok := ProductOf(nil); ok {
		t.Fatal("no drills: no product")
	}
	if _, _, _, ok := ProductOf([]Supplier{{CapacityPerTick: 10}}); ok {
		t.Fatal("drills without a product name: no product")
	}
	ss := []Supplier{
		{ProductCategory: "SPICE", QualityTier: "PURE", CapacityPerTick: 300},
		{ProductCategory: "SPICE", QualityTier: "RAW", CapacityPerTick: 500},
		{ProductCategory: "SPICE", QualityTier: "PURE", CapacityPerTick: 300},
	}
	cat, tier, n, ok := ProductOf(ss)
	if !ok || cat != "SPICE" || tier != "PURE" || n != 2 {
		t.Fatalf("ProductOf = %s/%s n=%d ok=%v, want SPICE/PURE (600 > 500) n=2", cat, tier, n, ok)
	}
}

// fakePricing accepts a price only for the catalog's product, like PricingService.setPrice.
type fakePricing struct {
	mu        sync.Mutex
	cat, tier string
	got       []PricingRequest
}

func (f *fakePricing) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	var req PricingRequest
	_ = json.NewDecoder(r.Body).Decode(&req)
	f.mu.Lock()
	f.got = append(f.got, req)
	f.mu.Unlock()
	w.Header().Set("Content-Type", "application/json")
	if req.ProductCategory != f.cat || req.QualityTier != f.tier {
		w.WriteHeader(http.StatusBadRequest)
		_, _ = w.Write([]byte(`{"error":"Unknown product category and quality tier: ` + req.ProductCategory + "/" + req.QualityTier + `"}`))
		return
	}
	_, _ = w.Write([]byte(`{}`))
}

func TestSetPriceNamesTheProduct(t *testing.T) {
	f := &fakePricing{cat: "SPICE", tier: "PURE"}
	ts := httptest.NewServer(f)
	defer ts.Close()
	c := New(ts.URL, "k")
	if cat, tier := c.Product(); cat != DefaultProductCategory || tier != DefaultQualityTier {
		t.Fatalf("default product %s/%s", cat, tier)
	}
	err := c.SetPrice(context.Background(), 3, 40)
	ae, ok := err.(*APIError)
	if !ok || ae.Status != http.StatusBadRequest {
		t.Fatalf("a price for a product outside the catalog must be refused, got %v", err)
	}
	c.SetProduct("", "PURE") // ignored: incomplete
	c.SetProduct("SPICE", "PURE")
	if err := c.SetPrice(context.Background(), 3, 40); err != nil {
		t.Fatalf("price for the catalog's product refused: %v", err)
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if len(f.got) != 2 || f.got[0].ProductCategory != "PRODUCE" || f.got[1].ProductCategory != "SPICE" ||
		f.got[1].QualityTier != "PURE" || f.got[1].Price != 40 {
		t.Fatalf("requests %+v", f.got)
	}
}
