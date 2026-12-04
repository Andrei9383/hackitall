package client

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"strconv"
	"strings"
	"time"
)

// Stream reads GET /stream forever, reconnecting with backoff, and sends every event to the returned
// channel (never dropping one). Each successful (re)connect is announced by an event with Name "" first:
// the receiver should refresh its state from REST, the server's snapshot follows on the stream.
// The channel closes when ctx is cancelled.
func (c *Client) Stream(ctx context.Context) <-chan RawEvent {
	ch := make(chan RawEvent, 4096)
	go func() {
		defer close(ch)
		backoff := time.Second
		for ctx.Err() == nil {
			wait, connected, err := c.readStream(ctx, ch)
			if ctx.Err() != nil {
				return
			}
			if connected {
				backoff = time.Second // a stream that worked and then dropped: retry quickly, not 8 s later
			}
			if wait == 0 {
				wait = backoff
				backoff *= 2
				if backoff > 8*time.Second {
					backoff = 8 * time.Second
				}
			} else {
				backoff = time.Second
			}
			slog.Warn("stream: disconnected, reconnecting", "err", err, "in", wait)
			select {
			case <-ctx.Done():
				return
			case <-time.After(wait):
			}
		}
	}()
	return ch
}

// readStream reads one connection. It returns how long to wait before reconnecting (0 = use backoff) and
// whether the stream was established.
func (c *Client) readStream(ctx context.Context, ch chan<- RawEvent) (time.Duration, bool, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.BaseURL+"/stream", nil)
	if err != nil {
		return 0, false, err
	}
	req.Header.Set("Accept", "text/event-stream")
	req.Header.Set("X-Api-Key", c.apiKey)
	hc := &http.Client{} // no timeout: the stream is long-lived
	resp, err := hc.Do(req)
	if err != nil {
		return 0, false, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		var wait time.Duration
		if s, err := strconv.Atoi(resp.Header.Get("Retry-After")); err == nil && s > 0 {
			wait = time.Duration(s) * time.Second
		}
		return wait, false, fmt.Errorf("stream: HTTP %d", resp.StatusCode)
	}
	send := func(ev RawEvent) bool {
		select {
		case ch <- ev:
			return true
		case <-ctx.Done():
			return false
		}
	}
	if !send(RawEvent{Name: "", Data: json.RawMessage(`"connected"`), LocalMs: nowMs()}) {
		return 0, true, ctx.Err()
	}
	sc := bufio.NewScanner(resp.Body)
	sc.Buffer(make([]byte, 64<<10), 16<<20)
	var name string
	var data strings.Builder
	for sc.Scan() {
		line := sc.Text()
		switch {
		case line == "":
			if data.Len() > 0 {
				if !send(RawEvent{Name: name, Data: json.RawMessage(data.String()), LocalMs: nowMs()}) {
					return 0, true, ctx.Err()
				}
			}
			name = ""
			data.Reset()
		case strings.HasPrefix(line, "event:"):
			name = strings.TrimSpace(line[len("event:"):])
		case strings.HasPrefix(line, "data:"):
			if data.Len() > 0 {
				data.WriteByte('\n')
			}
			data.WriteString(strings.TrimPrefix(line[len("data:"):], " "))
		}
	}
	if err := sc.Err(); err != nil {
		return 0, true, err
	}
	return 0, true, fmt.Errorf("stream closed by server")
}
