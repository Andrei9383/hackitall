package client

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

// Client sends REST requests for one team.
type Client struct {
	BaseURL string
	apiKey  string
	http    *http.Client
	stream  *http.Client // GET /stream only: a fresh connection per stream (see streamTransport)

	// OnResponse, when set, is called after every HTTP response with the local send and receive times
	// (epoch ms) and the server's Date header: the driver estimates the server clock from it.
	OnResponse func(sentMs, recvMs int64, date time.Time)

	streamIdle atomic.Int64 // ns, see SetStreamIdle

	productMu       sync.Mutex
	productCategory string // what SetPrice names (card #97): read from /suppliers, DefaultProduct* until then
	qualityTier     string
}

// The product the local engine's catalog defines (spicerush/game-server/.../config/products.yaml). The
// server refuses a price for a product outside its catalog (PricingService.setPrice), and a store without
// a price sells for free: SetPrice names the product the drills sell (SetProduct), this only until then.
const (
	DefaultProductCategory = "PRODUCE"
	DefaultQualityTier     = "STANDARD"
)

// SetProduct sets the product SetPrice names; empty values keep the current one.
func (c *Client) SetProduct(category, tier string) {
	if category == "" || tier == "" {
		return
	}
	c.productMu.Lock()
	c.productCategory, c.qualityTier = category, tier
	c.productMu.Unlock()
}

// Product is the product SetPrice names.
func (c *Client) Product() (category, tier string) {
	c.productMu.Lock()
	defer c.productMu.Unlock()
	if c.productCategory == "" {
		return DefaultProductCategory, DefaultQualityTier
	}
	return c.productCategory, c.qualityTier
}

// DefaultStreamIdle is three of the server's default heartbeat periods (security.streamHeartbeatMs, 15 s).
const DefaultStreamIdle = 45 * time.Second

// SetStreamIdle sets how long a stream may stay silent (no event, not even a heartbeat) before it is dropped
// and reopened; it also bounds the wait for a stream's response head. 0 = DefaultStreamIdle. It applies from
// the next line read (the driver tightens it while ticks are due).
func (c *Client) SetStreamIdle(d time.Duration) { c.streamIdle.Store(int64(d)) }

func (c *Client) idleLimit() time.Duration {
	if v := c.streamIdle.Load(); v > 0 {
		return time.Duration(v)
	}
	return DefaultStreamIdle
}

func New(baseURL, apiKey string) *Client {
	return &Client{
		BaseURL: strings.TrimRight(baseURL, "/"),
		apiKey:  apiKey,
		http:    &http.Client{Timeout: 10 * time.Second, Transport: transport()},
		stream:  &http.Client{Transport: streamTransport()}, // no overall timeout: the stream is long-lived
	}
}

// transport keeps enough idle connections for the driver's parallel requests (8 at a time): with Go's
// default of 2 per host, every parallel batch would open (and handshake) new connections.
func transport() http.RoundTripper {
	t := http.DefaultTransport.(*http.Transport).Clone()
	t.MaxIdleConns = 64
	t.MaxIdleConnsPerHost = 32
	return t
}

// streamTransport never reuses a connection. When the server ends a stream cleanly (it completes the old
// stream when another client opens /stream with our key, or at the stream lifetime), the HTTP/1.1 connection
// looks reusable, and the next GET /stream went out on it. Behind a proxy that pipes the stream until the
// server closes the socket (arena/rehearse.py; any byte-level relay), nobody reads that request: the bot
// waited forever, blind (card #64). Before card #55 the stream shared http.DefaultTransport's pool with REST,
// whose traffic usually took or evicted that connection first.
func streamTransport() http.RoundTripper {
	t := http.DefaultTransport.(*http.Transport).Clone()
	t.DisableKeepAlives = true
	t.ResponseHeaderTimeout = 10 * time.Second
	return t
}

// APIError is a refused request (HTTP status >= 400) or a transport failure (Status 0).
type APIError struct {
	Status  int
	Body    ErrorBody
	RetryMs int64 // from retryAfterMs or the Retry-After header
	Err     error // transport error
}

func (e *APIError) Error() string {
	if e.Status == 0 {
		return fmt.Sprintf("network: %v", e.Err)
	}
	msg := e.Body.Error
	if msg == "" && len(e.Body.Errors) > 0 {
		for k, v := range e.Body.Errors {
			msg += k + ": " + v + "; "
		}
	}
	return fmt.Sprintf("HTTP %d %s %s", e.Status, e.Body.Code, msg)
}

// Message is the server's human-readable reason.
func (e *APIError) Message() string {
	if e.Body.Error != "" {
		return e.Body.Error
	}
	var parts []string
	for k, v := range e.Body.Errors {
		parts = append(parts, k+": "+v)
	}
	if len(parts) > 0 {
		return strings.Join(parts, "; ")
	}
	if e.Err != nil {
		return e.Err.Error()
	}
	return ""
}

func nowMs() int64 { return time.Now().UnixMilli() }

// Do sends one request. body is marshalled as JSON when not nil; out is filled from a 2xx JSON body when not nil.
// raw receives the response body when not nil (for logging).
func (c *Client) Do(ctx context.Context, method, path string, body, out any, raw *[]byte) error {
	_, err := c.do(ctx, method, path, body, out, raw, false)
	return err
}

var idemSeq atomic.Int64

// idempotencyKey is unique per request of this process.
func idempotencyKey() string {
	return fmt.Sprintf("%x-%d", processStart, idemSeq.Add(1))
}

var processStart = time.Now().UnixNano()

// do sends one request (see Do) and reports whether the server asked to close the connection after it.
// replayable adds an Idempotency-Key header: Go's transport then resends the request on a new connection when
// a reused keep-alive connection fails before any byte of the response (the server or a proxy closed it while
// idle; the request never reached the server). Without it Go replays only GET/HEAD, and a POST that hit a
// stale connection failed with EOF (card #65). Only for requests whose repetition is harmless: a bid (a copy
// is refused: not above our own high bid, or the bid cooldown) and a price (the same price again).
func (c *Client) do(ctx context.Context, method, path string, body, out any, raw *[]byte, replayable bool) (closing bool, err error) {
	var rd io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			return false, err
		}
		rd = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(ctx, method, c.BaseURL+path, rd)
	if err != nil {
		return false, err
	}
	req.Header.Set("X-Api-Key", c.apiKey)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if replayable {
		req.Header.Set("Idempotency-Key", idempotencyKey())
	}
	sent := nowMs()
	resp, err := c.http.Do(req)
	if err != nil {
		return false, &APIError{Err: err}
	}
	defer resp.Body.Close()
	closing = resp.Close
	data, err := io.ReadAll(io.LimitReader(resp.Body, 16<<20))
	recv := nowMs()
	if c.OnResponse != nil {
		if d, derr := http.ParseTime(resp.Header.Get("Date")); derr == nil {
			c.OnResponse(sent, recv, d)
		}
	}
	if raw != nil {
		*raw = data
	}
	if err != nil {
		return closing, &APIError{Err: err}
	}
	if resp.StatusCode >= 400 {
		e := &APIError{Status: resp.StatusCode}
		_ = json.Unmarshal(data, &e.Body)
		e.RetryMs = e.Body.RetryAfterMs
		if e.RetryMs == 0 {
			if s, err := strconv.Atoi(resp.Header.Get("Retry-After")); err == nil {
				e.RetryMs = int64(s) * 1000
			}
		}
		return closing, e
	}
	if out != nil && len(bytes.TrimSpace(data)) > 0 {
		if err := json.Unmarshal(data, out); err != nil {
			return closing, fmt.Errorf("%s %s: decode: %w", method, path, err)
		}
	}
	return closing, nil
}

func (c *Client) Me(ctx context.Context) (*TeamInfo, error) {
	var v TeamInfo
	return &v, c.Do(ctx, http.MethodGet, "/teams/me", nil, &v, nil)
}

func (c *Client) GameState(ctx context.Context) (*GameState, error) {
	var v GameState
	return &v, c.Do(ctx, http.MethodGet, "/game/state", nil, &v, nil)
}

func (c *Client) Store(ctx context.Context, id int64) (*StoreDetail, error) {
	var v StoreDetail
	return &v, c.Do(ctx, http.MethodGet, fmt.Sprintf("/stores/%d", id), nil, &v, nil)
}

func (c *Client) Suppliers(ctx context.Context) ([]Supplier, error) {
	var v []Supplier
	return v, c.Do(ctx, http.MethodGet, "/suppliers", nil, &v, nil)
}

func (c *Client) Leaderboard(ctx context.Context) ([]LeaderboardEntry, error) {
	var v []LeaderboardEntry
	return v, c.Do(ctx, http.MethodGet, "/leaderboard", nil, &v, nil)
}

func (c *Client) Map(ctx context.Context) (*GameMap, error) {
	var v GameMap
	return &v, c.Do(ctx, http.MethodGet, "/game/map", nil, &v, nil)
}

func (c *Client) Bid(ctx context.Context, roundId, amount int64) error {
	_, err := c.do(ctx, http.MethodPost, "/auction/bid", BidRequest{RoundId: roundId, Amount: amount}, nil, nil, true)
	return err
}

// Warm makes sure a live keep-alive connection is in the pool for the next request (card #65): a cheap
// GET /teams/me, and a second one when the server announced it would close the connection after the first
// (Connection: close, e.g. at its per-connection request limit), so the second opens the next connection now.
func (c *Client) Warm(ctx context.Context) error {
	closing, err := c.do(ctx, http.MethodGet, "/teams/me", nil, nil, nil, false)
	if err == nil && closing {
		_, err = c.do(ctx, http.MethodGet, "/teams/me", nil, nil, nil, false)
	}
	return err
}

func (c *Client) Sign(ctx context.Context, r ContractRequest) error {
	return c.Do(ctx, http.MethodPost, "/contracts", r, nil, nil)
}

func (c *Client) Cancel(ctx context.Context, contractId int64) error {
	return c.Do(ctx, http.MethodDelete, fmt.Sprintf("/contracts/%d", contractId), nil, nil, nil)
}

func (c *Client) SetPrice(ctx context.Context, storeId, price int64) error {
	cat, tier := c.Product()
	_, err := c.do(ctx, http.MethodPut, fmt.Sprintf("/stores/%d/pricing", storeId),
		PricingRequest{ProductCategory: cat, QualityTier: tier, Price: price}, nil, nil, true)
	return err
}

// ProductOf picks the product to price from the drills' list (card #97): the (category, tier) with the most
// capacity per tick; ok = false when no drill names one. n is the number of distinct products listed (the
// local engine has one; with several, one price per store cannot fit them all and the caller should warn).
func ProductOf(ss []Supplier) (category, tier string, n int, ok bool) {
	type key struct{ c, t string }
	capBy := map[key]int{}
	var order []key
	for _, s := range ss {
		if s.ProductCategory == "" || s.QualityTier == "" {
			continue
		}
		k := key{s.ProductCategory, s.QualityTier}
		if _, seen := capBy[k]; !seen {
			order = append(order, k)
		}
		capBy[k] += max(s.CapacityPerTick, 1)
	}
	if len(order) == 0 {
		return "", "", 0, false
	}
	best := order[0]
	for _, k := range order[1:] {
		if capBy[k] > capBy[best] {
			best = k
		}
	}
	return best.c, best.t, len(order), true
}
