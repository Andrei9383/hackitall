package client

import (
	"bufio"
	"context"
	"fmt"
	"net"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"
)

// Card #65, task 2: bids survive a stale keep-alive connection; Warm leaves a live one.

// staleServer is a raw HTTP/1.1 server. Each connection answers its first request (keep-alive); on a
// connection's second request it reads the request and closes the socket without a byte of response, the way
// a server or proxy that closes an idle connection races the client's next request. Later connections
// answer normally.
type staleServer struct {
	ln       net.Listener
	mu       sync.Mutex
	conns    int
	requests []string // "conn#: METHOD PATH idem=<key>"
	closeOn2 bool     // the first connection drops its second request
	connHdr  string   // extra header on every response (e.g. "Connection: close")
}

func newStaleServer(t *testing.T) *staleServer {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	s := &staleServer{ln: ln, closeOn2: true}
	t.Cleanup(func() { ln.Close() })
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			s.mu.Lock()
			s.conns++
			n := s.conns
			s.mu.Unlock()
			go s.serve(c, n)
		}
	}()
	return s
}

func (s *staleServer) url() string { return "http://" + s.ln.Addr().String() }

func (s *staleServer) serve(c net.Conn, n int) {
	defer c.Close()
	rd := bufio.NewReader(c)
	for i := 1; ; i++ {
		req, err := http.ReadRequest(rd)
		if err != nil {
			return
		}
		if req.Body != nil {
			buf := make([]byte, 4096)
			for {
				if _, err := req.Body.Read(buf); err != nil {
					break
				}
			}
		}
		s.mu.Lock()
		s.requests = append(s.requests, fmt.Sprintf("%d: %s %s idem=%s", n, req.Method, req.URL.Path, req.Header.Get("Idempotency-Key")))
		drop := s.closeOn2 && n == 1 && i == 2
		hdr := s.connHdr
		s.mu.Unlock()
		if drop {
			return // no response at all
		}
		body := `{"teamName":"us","balance":1}`
		extra := ""
		if hdr != "" {
			extra = hdr + "\r\n"
		}
		fmt.Fprintf(c, "HTTP/1.1 200 OK\r\nContent-Type: application/json\r\nContent-Length: %d\r\nDate: %s\r\n%s\r\n%s",
			len(body), time.Now().UTC().Format(http.TimeFormat), extra, body)
		if strings.Contains(hdr, "close") {
			return
		}
	}
}

func (s *staleServer) log() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]string(nil), s.requests...)
}

func TestBidReplayedOnStaleConnection(t *testing.T) {
	s := newStaleServer(t)
	c := New(s.url(), "k")
	ctx := context.Background()
	if _, err := c.Me(ctx); err != nil { // connection 1, back in the pool
		t.Fatal(err)
	}
	if err := c.Bid(ctx, 7, 100); err != nil { // reuses connection 1, which drops it: replayed on connection 2
		t.Fatalf("bid on a stale connection: %v (requests %v)", err, s.log())
	}
	reqs := s.log()
	if len(reqs) != 3 || !strings.HasPrefix(reqs[1], "1: POST /auction/bid idem=") || !strings.HasPrefix(reqs[2], "2: POST /auction/bid idem=") {
		t.Fatalf("requests %v", reqs)
	}
	if k1, k2 := reqs[1][strings.Index(reqs[1], "idem="):], reqs[2][strings.Index(reqs[2], "idem="):]; k1 != k2 || k1 == "idem=" {
		t.Fatalf("the replay must carry the same Idempotency-Key: %q vs %q", k1, k2)
	}
}

// A contract (POST /contracts) is not replayed: paying twice for one would not be harmless.
func TestSignNotReplayed(t *testing.T) {
	s := newStaleServer(t)
	c := New(s.url(), "k")
	ctx := context.Background()
	if _, err := c.Me(ctx); err != nil {
		t.Fatal(err)
	}
	err := c.Sign(ctx, ContractRequest{SupplierId: 1, StoreId: 1, QuantityPerTick: 1, OfferedPrice: 1, DurationTicks: 1})
	if ae, ok := err.(*APIError); !ok || ae.Status != 0 {
		t.Fatalf("sign on a stale connection: %v, want a network error (requests %v)", err, s.log())
	}
	if reqs := s.log(); len(reqs) != 2 || strings.Contains(reqs[1], "idem=x") {
		t.Fatalf("requests %v", reqs)
	}
}

func TestPriceReplayedOnStaleConnection(t *testing.T) {
	s := newStaleServer(t)
	c := New(s.url(), "k")
	ctx := context.Background()
	if _, err := c.Me(ctx); err != nil {
		t.Fatal(err)
	}
	if err := c.SetPrice(ctx, 3, 40); err != nil {
		t.Fatalf("price on a stale connection: %v (requests %v)", err, s.log())
	}
}

// Warm: when the server closes the connection after its answer (Connection: close, e.g. its per-connection
// request limit), a second GET opens the next connection now, not the bid that follows.
func TestWarmOpensTheNextConnection(t *testing.T) {
	s := newStaleServer(t)
	s.closeOn2 = false
	s.connHdr = "Connection: close"
	c := New(s.url(), "k")
	if err := c.Warm(context.Background()); err != nil {
		t.Fatal(err)
	}
	if reqs := s.log(); len(reqs) != 2 || !strings.HasPrefix(reqs[0], "1: GET /teams/me") || !strings.HasPrefix(reqs[1], "2: GET /teams/me") {
		t.Fatalf("requests %v", reqs)
	}
	// A server that keeps the connection: one GET.
	s2 := newStaleServer(t)
	s2.closeOn2 = false
	c2 := New(s2.url(), "k")
	if err := c2.Warm(context.Background()); err != nil {
		t.Fatal(err)
	}
	if reqs := s2.log(); len(reqs) != 1 {
		t.Fatalf("requests %v", reqs)
	}
}
