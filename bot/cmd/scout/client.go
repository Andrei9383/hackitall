package main

// A minimal HTTP + SSE client written for the scout only (card #116). It deliberately shares nothing with
// bot/internal/client or bot/internal/live (our real bot's driver): no Idempotency-Key, no custom headers, no
// connection tricks, no clock-offset sniping. Requests carry only what the server requires (X-Api-Key, or
// X-Admin-Secret for a recorder run by the host, plus Content-Type on writes) and Go's default User-Agent.

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"hackitall/bot/internal/scoutlog"
)

type api struct {
	base  string
	key   string       // X-Api-Key (player or Spectator team)
	admin string       // X-Admin-Secret (recorder-only, when we host)
	hc    *http.Client // REST
	sc    *http.Client // the stream (no overall timeout; the idle watchdog bounds silence)
	rec   *scoutlog.Writer

	gapMu   sync.Mutex
	gap     time.Duration // minimum spacing between two requests (all kinds)
	lastReq time.Time

	offMu   sync.Mutex
	offs    []int64 // server Date - local midpoint, ms (Date has 1 s resolution)
	offset  int64
	retryAt time.Time // after a 429 on anything: no request before this
}

// Limits against a hostile host (card #116 part 3): it controls every byte we receive.
const (
	maxBody        = 4 << 20          // a REST body is cut here
	maxLine        = 1 << 20          // an SSE line longer than this drops the stream
	maxEvent       = 4 << 20          // ... and so does one event's data
	maxWait        = 60 * time.Second // the longest Retry-After we honour
	maxReconnects  = 500              // stream connections in one run, then the scout gives up
	maxHeaderBytes = 64 << 10
)

var errRedirect = errors.New("redirect refused: never followed")

// newHTTPClient: no redirects (a redirect would carry X-Api-Key to wherever the host points, our tailnet
// included), no proxy from the environment, bounded headers and timeouts.
func newHTTPClient(timeout time.Duration) *http.Client {
	tr := &http.Transport{
		Proxy:                  nil,
		MaxResponseHeaderBytes: maxHeaderBytes,
		TLSHandshakeTimeout:    10 * time.Second,
		ResponseHeaderTimeout:  15 * time.Second,
		IdleConnTimeout:        60 * time.Second,
		MaxIdleConnsPerHost:    4,
		ForceAttemptHTTP2:      true,
	}
	return &http.Client{Timeout: timeout, Transport: tr,
		CheckRedirect: func(*http.Request, []*http.Request) error { return errRedirect }}
}

// checkBase accepts only an http(s) base URL with a host and nothing else (no user info, query or fragment).
func checkBase(raw string) (string, error) {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil {
		return "", fmt.Errorf("bad --url: %w", err)
	}
	if u.Scheme != "http" && u.Scheme != "https" {
		return "", fmt.Errorf("bad --url %q: only http and https", raw)
	}
	if u.Host == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" || u.Opaque != "" {
		return "", fmt.Errorf("bad --url %q: want scheme://host[:port][/path]", raw)
	}
	return strings.TrimRight(u.Scheme+"://"+u.Host+u.EscapedPath(), "/"), nil
}

// allowedPath: the only requests the scout ever sends (the game API). Ids are numbers we format ourselves.
var allowedPath = regexp.MustCompile(`^/(game/state|game/map|suppliers|leaderboard|teams/me|stream|auction/bid|contracts|contracts/\d+|stores/\d+|stores/\d+/pricing|admin/supplier-links)$`)

// allowedWrite: the only writes (card #126 adds the method to the whitelist): a bid, a contract, a cancel, a
// price, and the display name (LOBBY only). Everything else is a GET.
var allowedWrite = map[string]*regexp.Regexp{
	http.MethodPost:   regexp.MustCompile(`^/(auction/bid|contracts)$`),
	http.MethodDelete: regexp.MustCompile(`^/contracts/\d+$`),
	http.MethodPut:    regexp.MustCompile(`^/(stores/\d+/pricing|teams/me)$`),
}

// allowed: a game API path with a method the game API takes there.
func allowed(method, path string) bool {
	if !allowedPath.MatchString(path) {
		return false
	}
	if method == http.MethodGet {
		return true
	}
	re, ok := allowedWrite[method]
	return ok && re.MatchString(path)
}

func newAPI(base, key, admin string, maxRPS float64, rec *scoutlog.Writer) *api {
	gap := time.Duration(float64(time.Second) / maxRPS)
	return &api{base: strings.TrimRight(base, "/"), key: key, admin: admin, rec: rec, gap: gap,
		hc: newHTTPClient(10 * time.Second), sc: newHTTPClient(0)}
}

func (a *api) auth(req *http.Request) {
	if a.admin != "" {
		req.Header.Set("X-Admin-Secret", a.admin)
	} else {
		req.Header.Set("X-Api-Key", a.key)
	}
}

// pace waits until the next request may leave: our own spacing, and the server's Retry-After.
func (a *api) pace(ctx context.Context) error {
	a.gapMu.Lock()
	defer a.gapMu.Unlock()
	next := a.lastReq.Add(a.gap)
	if a.retryAt.After(next) {
		next = a.retryAt
	}
	if d := time.Until(next); d > 0 {
		t := time.NewTimer(d)
		select {
		case <-ctx.Done():
			t.Stop()
			return ctx.Err()
		case <-t.C:
		}
	}
	a.lastReq = time.Now()
	return nil
}

// call sends one request and records it (kind "rest" for reads, "act" for writes). It returns the status
// (0 = transport error), the body, and the transport error.
func (a *api) call(ctx context.Context, method, path string, body any, note string) (int, []byte, error) {
	if !allowed(method, path) {
		return 0, nil, fmt.Errorf("refused: %s %q is not a game API request", method, path)
	}
	if err := a.pace(ctx); err != nil {
		return 0, nil, err
	}
	var reqBody []byte
	var rd io.Reader
	if body != nil {
		reqBody, _ = json.Marshal(body)
		rd = bytes.NewReader(reqBody)
	}
	req, err := http.NewRequestWithContext(ctx, method, a.base+path, rd)
	if err != nil {
		return 0, nil, err
	}
	a.auth(req)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	sent := time.Now()
	resp, err := a.hc.Do(req)
	kind := "rest"
	if method != http.MethodGet {
		kind = "act"
	}
	if err != nil {
		a.rec.Write(scoutlog.Record{Kind: kind, Method: method, Path: path, Req: reqBody, Err: err.Error(),
			Ms: time.Since(sent).Milliseconds(), Note: note})
		return 0, nil, err
	}
	data, rerr := io.ReadAll(io.LimitReader(resp.Body, maxBody+1))
	if len(data) > maxBody {
		data, rerr = data[:maxBody], fmt.Errorf("body over %d bytes: cut", maxBody)
	}
	resp.Body.Close()
	recv := time.Now()
	a.clock(sent, recv, resp.Header.Get("Date"))
	if resp.StatusCode == http.StatusTooManyRequests {
		a.backoff(resp, data)
	}
	r := scoutlog.Record{T: recv.UnixMilli(), Kind: kind, Method: method, Path: path, Status: resp.StatusCode,
		Ms: recv.Sub(sent).Milliseconds(), Req: reqBody, Data: data, Note: note}
	if rerr != nil {
		r.Err = rerr.Error()
	}
	a.rec.Write(r)
	return resp.StatusCode, data, rerr
}

func (a *api) backoff(resp *http.Response, body []byte) {
	wait := 1000 * time.Millisecond
	var e struct {
		RetryAfterMs int64 `json:"retryAfterMs"`
	}
	if json.Unmarshal(body, &e) == nil && e.RetryAfterMs > 0 {
		wait = time.Duration(e.RetryAfterMs) * time.Millisecond
	} else if s, err := strconv.Atoi(resp.Header.Get("Retry-After")); err == nil && s > 0 {
		wait = time.Duration(s) * time.Second
	}
	wait = min(wait, maxWait)
	a.gapMu.Lock()
	a.retryAt = time.Now().Add(wait + 100*time.Millisecond)
	a.gapMu.Unlock()
}

// clock keeps the server clock offset from the Date header (1 s resolution: only offsets beyond 1.5 s are used;
// the decoy's timing is coarse on purpose).
func (a *api) clock(sent, recv time.Time, date string) {
	d, err := http.ParseTime(date)
	if err != nil {
		return
	}
	mid := sent.UnixMilli() + recv.Sub(sent).Milliseconds()/2
	a.offMu.Lock()
	defer a.offMu.Unlock()
	a.offs = append(a.offs, d.UnixMilli()+500-mid)
	if len(a.offs) > 41 {
		a.offs = a.offs[len(a.offs)-41:]
	}
	s := append([]int64(nil), a.offs...)
	sort.Slice(s, func(i, j int) bool { return s[i] < s[j] })
	m := s[len(s)/2]
	if m > 1500 || m < -1500 {
		a.offset = m
	} else {
		a.offset = 0
	}
}

// nowMs is our estimate of the server clock.
func (a *api) nowMs() int64 {
	a.offMu.Lock()
	defer a.offMu.Unlock()
	return time.Now().UnixMilli() + a.offset
}

func (a *api) clockOffset() int64 {
	a.offMu.Lock()
	defer a.offMu.Unlock()
	return a.offset
}

// event is one server-sent event as received.
type event struct {
	name string
	data []byte
	at   int64 // local receive time, epoch ms
	conn bool  // not a server event: the stream (re)connected
}

// errBusy: the server refused the stream (429/503); wait reports how long it asked us to.
type errBusy struct {
	status int
	wait   time.Duration
}

func (e errBusy) Error() string { return fmt.Sprintf("stream refused: HTTP %d", e.status) }

// stream keeps GET /stream open until ctx ends: reconnects with backoff, never more than maxPerMin attempts in
// any 60 s (the server allows 12), drops a silent stream after idle (the server sends a heartbeat every 15 s).
// Every event is recorded with its receive time and handed to out.
func (a *api) stream(ctx context.Context, out chan<- event, maxPerMin int, idle time.Duration) {
	var attempts []time.Time
	backoff := time.Second
	total := 0
	for ctx.Err() == nil {
		if total >= maxReconnects {
			a.rec.Write(scoutlog.Record{Kind: "conn", Event: "gave-up", Note: fmt.Sprintf("%d stream connections", total)})
			return
		}
		total++
		now := time.Now()
		kept := attempts[:0]
		for _, t := range attempts {
			if now.Sub(t) < time.Minute {
				kept = append(kept, t)
			}
		}
		attempts = kept
		if len(attempts) >= maxPerMin {
			wait := time.Minute - now.Sub(attempts[0]) + 100*time.Millisecond
			a.rec.Write(scoutlog.Record{Kind: "conn", Event: "wait", Note: fmt.Sprintf("reconnect budget used, waiting %s", wait.Round(time.Millisecond))})
			if !sleep(ctx, wait) {
				return
			}
			continue
		}
		attempts = append(attempts, time.Now())
		opened := time.Now()
		err := a.streamOnce(ctx, out, idle)
		if ctx.Err() != nil {
			return
		}
		lasted := time.Since(opened)
		note := ""
		if err != nil {
			note = err.Error()
		}
		a.rec.Write(scoutlog.Record{Kind: "conn", Event: "closed", Note: note, Ms: lasted.Milliseconds()})
		if lasted > 30*time.Second {
			backoff = time.Second
		}
		wait := backoff
		var busy errBusy
		if errors.As(err, &busy) && busy.wait > wait {
			wait = min(busy.wait, maxWait)
		}
		if !sleep(ctx, wait) {
			return
		}
		backoff = min(2*backoff, 10*time.Second)
	}
}

func (a *api) streamOnce(ctx context.Context, out chan<- event, idle time.Duration) error {
	sctx, cancel := context.WithCancel(ctx)
	defer cancel()
	req, err := http.NewRequestWithContext(sctx, http.MethodGet, a.base+"/stream", nil)
	if err != nil {
		return err
	}
	a.auth(req)
	req.Header.Set("Accept", "text/event-stream")
	resp, err := a.sc.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
		a.rec.Write(scoutlog.Record{Kind: "conn", Event: "refused", Status: resp.StatusCode, Data: body})
		wait := 5 * time.Second
		if s, err := strconv.Atoi(resp.Header.Get("Retry-After")); err == nil && s > 0 {
			wait = time.Duration(s) * time.Second
		}
		return errBusy{resp.StatusCode, wait}
	}
	a.rec.Write(scoutlog.Record{Kind: "conn", Event: "open"})
	select {
	case out <- event{conn: true, at: scoutlog.NowMs()}:
	case <-sctx.Done():
	}
	var mu sync.Mutex
	last := time.Now()
	go func() { // idle watchdog
		t := time.NewTicker(time.Second)
		defer t.Stop()
		for {
			select {
			case <-sctx.Done():
				return
			case <-t.C:
				mu.Lock()
				silent := time.Since(last)
				mu.Unlock()
				if silent > idle {
					a.rec.Write(scoutlog.Record{Kind: "conn", Event: "idle", Ms: silent.Milliseconds()})
					cancel()
					return
				}
			}
		}
	}()
	return scoutlog.SSELimited(resp.Body, maxLine, maxEvent, func(name string, data []byte) {
		at := scoutlog.NowMs()
		a.rec.Write(scoutlog.Record{T: at, Kind: "sse", Event: name, Data: data})
		select {
		case out <- event{name: name, data: append([]byte(nil), data...), at: at}:
		case <-sctx.Done():
		}
	}, func() {
		mu.Lock()
		last = time.Now()
		mu.Unlock()
	})
}

func sleep(ctx context.Context, d time.Duration) bool {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return false
	case <-t.C:
		return true
	}
}
