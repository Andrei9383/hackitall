package live

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"hackitall/bot/internal/client"
	"hackitall/bot/internal/core"
)

// Card #97: the driver prices the product the drills sell, alarms on refused price writes, and logs the
// game's visibility settings.

type catalogServer struct {
	mu     sync.Mutex
	cat    string
	prices []client.PricingRequest
}

func (s *catalogServer) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	switch {
	case r.Method == http.MethodGet && r.URL.Path == "/suppliers":
		fmt.Fprintf(w, `[{"id":5,"name":"S","productCategory":%q,"qualityTier":"PURE","pricePerUnit":18,"capacityPerTick":500,"usedCapacity":40,"queuedQuantity":0}]`, s.cat)
	case r.Method == http.MethodPut && strings.HasSuffix(r.URL.Path, "/pricing"):
		var req client.PricingRequest
		_ = json.NewDecoder(r.Body).Decode(&req)
		s.mu.Lock()
		s.prices = append(s.prices, req)
		s.mu.Unlock()
		if req.ProductCategory != s.cat || req.QualityTier != "PURE" {
			w.WriteHeader(http.StatusBadRequest)
			fmt.Fprint(w, `{"error":"Unknown product category and quality tier"}`)
			return
		}
		fmt.Fprint(w, `{}`)
	default:
		w.WriteHeader(http.StatusNotFound)
		fmt.Fprint(w, `{"error":"not here"}`)
	}
}

func TestDriverPricesTheDrillsProductAndAlarms(t *testing.T) {
	s := &catalogServer{cat: "SPICE"}
	ts := httptest.NewServer(s)
	defer ts.Close()
	dir := t.TempDir()
	d := New(Options{Server: ts.URL, APIKey: "k", Strategy: &recStrategy{}, LogDir: dir})
	d.w.Me = "us"
	d.log.Open("g", "us")
	ctx := context.Background()

	// Before /suppliers: the default product, refused by this catalog -> alarm.
	r := d.sendOne(ctx, core.Action{Kind: core.SetPrice, Store: 3, Price: 40})
	if r.OK || d.priceFails.Load() != 1 {
		t.Fatalf("refused price: ok=%v fails=%d", r.OK, d.priceFails.Load())
	}
	// The per-tick /suppliers answer names the product: the next price write uses it.
	ss, err := d.c.Suppliers(ctx)
	if err != nil {
		t.Fatal(err)
	}
	d.onSuppliers(ctx, supResult{tick: 1, seq: 1, ss: ss})
	if cat, tier := d.c.Product(); cat != "SPICE" || tier != "PURE" {
		t.Fatalf("product %s/%s after /suppliers", cat, tier)
	}
	if r := d.sendOne(ctx, core.Action{Kind: core.SetPrice, Store: 3, Price: 40}); !r.OK {
		t.Fatalf("price after sync refused: %+v", r)
	}
	if d.priceFails.Load() != 1 {
		t.Fatalf("fails = %d, want 1", d.priceFails.Load())
	}
	// Settings: rival prices visible and queued demand exposed are both detected.
	gs := &client.GameState{Stores: []client.StateStore{{Id: 1, Owner: "rival", Pricing: &[]client.PriceEntry{}}}}
	d.noteSettings(gs, ss, true)
	if !strings.Contains(d.settingsSeen, "publicStoreVisibility=true exposeQueuedDemand=true") {
		t.Fatalf("settings line %q", d.settingsSeen)
	}
	d.noteSettings(&client.GameState{Stores: []client.StateStore{{Id: 1, Owner: "rival"}}}, nil, false)
	if !strings.Contains(d.settingsSeen, "publicStoreVisibility=false exposeQueuedDemand=unknown") {
		t.Fatalf("settings line %q", d.settingsSeen)
	}
	d.log.Close()
	files, _ := filepath.Glob(filepath.Join(dir, "*.jsonl"))
	if len(files) != 1 {
		t.Fatalf("log files %v", files)
	}
	b, _ := os.ReadFile(files[0])
	for _, want := range []string{`"name":"price-fail"`, `"name":"product"`, `"name":"settings"`} {
		if !strings.Contains(string(b), want) {
			t.Errorf("event log lacks %s", want)
		}
	}
}

func TestBidActionLogCarriesTiming(t *testing.T) {
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusConflict)
		fmt.Fprint(w, `{"code":"ROUND_EXPIRED","error":"Auction round has expired"}`)
	}))
	defer ts.Close()
	dir := t.TempDir()
	d := New(Options{Server: ts.URL, APIKey: "k", Strategy: &recStrategy{}, LogDir: dir})
	d.log.Open("g", "us")
	d.bids.Load().setEnd(9, d.clock.Now()+150)
	r := d.sendOne(context.Background(), core.Action{Kind: core.Bid, Round: 9, Amount: 100})
	if r.OK || r.Code != "ROUND_EXPIRED" {
		t.Fatalf("result %+v", r)
	}
	s := d.bids.Load().takeReport()
	if s == nil || s.Bids != 1 || s.Expired != 1 || s.Late != 1 || s.LateExp != 1 {
		t.Fatalf("summary %+v", s)
	}
	d.log.Close()
	files, _ := filepath.Glob(filepath.Join(dir, "*.jsonl"))
	b, _ := os.ReadFile(files[0])
	var rec struct {
		Data struct {
			Code   string
			Timing bidTiming `json:"timing"`
		} `json:"data"`
	}
	if err := json.Unmarshal([]byte(strings.SplitN(string(b), "\n", 2)[0]), &rec); err != nil {
		t.Fatal(err)
	}
	if rec.Data.Code != "ROUND_EXPIRED" || rec.Data.Timing.Code != "ROUND_EXPIRED" || rec.Data.Timing.EndsAtMs == 0 ||
		rec.Data.Timing.LeadMs <= 0 || rec.Data.Timing.LeadMs > 150 {
		t.Fatalf("logged bid %+v", rec.Data)
	}
}
