package main

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"hackitall/bot/internal/scoutlog"
)

// The stream reconnects after the server drops it, every event is recorded, and the requests carry nothing
// that tells the scout apart from any Go bot (no Idempotency-Key, Go's default User-Agent).
func TestStreamReconnectsAndHeaders(t *testing.T) {
	var conns atomic.Int32
	bad := make(chan string, 8)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-Api-Key") != "k" {
			bad <- "no api key"
		}
		for h := range r.Header {
			if strings.EqualFold(h, "Idempotency-Key") {
				bad <- "Idempotency-Key sent"
			}
		}
		if ua := r.Header.Get("User-Agent"); !strings.HasPrefix(ua, "Go-http-client/") {
			bad <- "custom User-Agent " + ua
		}
		if r.URL.Path != "/stream" {
			w.Write([]byte(`{"ok":true}`))
			return
		}
		n := conns.Add(1)
		w.Header().Set("Content-Type", "text/event-stream")
		fmt.Fprintf(w, "event: tick\ndata: {\"tick\":%d,\"unknown\":[1]}\n\n", n)
		w.(http.Flusher).Flush()
		if n == 1 {
			return // the server drops the first stream
		}
		<-r.Context().Done()
	}))
	defer srv.Close()
	rec, err := scoutlog.Create(filepath.Join(t.TempDir(), "s.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	a := newAPI(srv.URL, "k", "", 50, rec)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if st, _, err := a.call(ctx, http.MethodPost, "/contracts", map[string]int{"x": 1}, "buy"); err != nil || st != 200 {
		t.Fatalf("call: %d %v", st, err)
	}
	out := make(chan event, 8)
	go a.stream(ctx, out, 8, 20*time.Second)
	var got []string
	opens := 0
	for len(got) < 2 {
		select {
		case ev := <-out:
			if ev.conn { // the (re)connect marker the driver uses to fetch the map and a snapshot again
				opens++
				continue
			}
			got = append(got, string(ev.data))
		case msg := <-bad:
			t.Fatal(msg)
		case <-ctx.Done():
			t.Fatalf("only %d events, %d connections", len(got), conns.Load())
		}
	}
	cancel()
	if conns.Load() < 2 || !strings.Contains(got[1], `"tick":2`) || opens < 2 {
		t.Fatalf("no reconnect: %v (%d connect markers)", got, opens)
	}
	select {
	case msg := <-bad:
		t.Fatal(msg)
	default:
	}
	rec.Close()
}
