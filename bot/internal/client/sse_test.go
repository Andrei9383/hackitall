package client

import (
	"bufio"
	"context"
	"fmt"
	"io"
	"net"
	"strings"
	"sync"
	"testing"
	"time"
)

// rawStreamServer is a TCP server that speaks just enough HTTP/1.1 to serve GET /stream, the way the game
// server does behind a byte-forwarding proxy (arena/rehearse.py): a chunked text/event-stream response. Each
// accepted /stream request is handed to the test, which writes the events and decides how the stream ends.
type rawStreamServer struct {
	ln      net.Listener
	streams chan *rawStream
	mu      sync.Mutex
	heads   int // /stream request heads received
}

type rawStream struct {
	conn net.Conn
	rd   *bufio.Reader
}

func newRawStreamServer(t *testing.T) *rawStreamServer {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	s := &rawStreamServer{ln: ln, streams: make(chan *rawStream, 16)}
	t.Cleanup(func() { ln.Close() })
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			t.Cleanup(func() { c.Close() })
			go s.serve(c)
		}
	}()
	return s
}

func (s *rawStreamServer) url() string { return "http://" + s.ln.Addr().String() }

func (s *rawStreamServer) nHeads() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.heads
}

// serve reads one request head per connection and hands the connection over: what happens to anything the
// client sends later on it is up to the test (a real proxy may never read it again).
func (s *rawStreamServer) serve(c net.Conn) {
	rd := bufio.NewReader(c)
	line, err := rd.ReadString('\n')
	if err != nil {
		return
	}
	for {
		h, err := rd.ReadString('\n')
		if err != nil {
			return
		}
		if h == "\r\n" {
			break
		}
	}
	if !strings.HasPrefix(line, "GET /stream") {
		fmt.Fprint(c, "HTTP/1.1 404 Not Found\r\nContent-Length: 0\r\n\r\n")
		return
	}
	s.mu.Lock()
	s.heads++
	s.mu.Unlock()
	s.streams <- &rawStream{conn: c, rd: rd}
}

func (r *rawStream) head() {
	fmt.Fprint(r.conn, "HTTP/1.1 200 \r\nContent-Type: text/event-stream\r\nTransfer-Encoding: chunked\r\n\r\n")
}

func (r *rawStream) event(name, data string) {
	body := fmt.Sprintf("event:%s\ndata:%s\n\n", name, data)
	fmt.Fprintf(r.conn, "%x\r\n%s\r\n", len(body), body)
}

// end finishes the response cleanly (the last chunk), as the server does when it completes an emitter (stream
// replaced by another client with our key, or its lifetime is up), and keeps the socket open, swallowing
// whatever the client sends on it: what the rehearsal proxy does, since it pipes a stream until the server
// closes the upstream socket.
func (r *rawStream) end() {
	fmt.Fprint(r.conn, "0\r\n\r\n")
	go io.Copy(io.Discard, r.rd)
}

func nextStream(t *testing.T, s *rawStreamServer, within time.Duration) *rawStream {
	t.Helper()
	select {
	case st := <-s.streams:
		return st
	case <-time.After(within):
		t.Fatalf("no new GET /stream within %v (%d so far)", within, s.nHeads())
	}
	return nil
}

func nextEvent(t *testing.T, ch <-chan RawEvent, within time.Duration) RawEvent {
	t.Helper()
	select {
	case ev, ok := <-ch:
		if !ok {
			t.Fatal("stream channel closed")
		}
		return ev
	case <-time.After(within):
		t.Fatalf("no event within %v", within)
	}
	return RawEvent{}
}

// A stream the server ends cleanly is reopened on a fresh connection. Reusing the old keep-alive connection
// sent the new GET /stream into a socket nobody reads any more: the bot never reconnected (rehearsal fault
// "second-stream", card #64).
func TestStreamReconnectsAfterCleanEnd(t *testing.T) {
	s := newRawStreamServer(t)
	c := New(s.url(), "k")
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	ch := c.Stream(ctx)

	st := nextStream(t, s, 2*time.Second)
	st.head()
	if ev := nextEvent(t, ch, 2*time.Second); ev.Name != "" {
		t.Fatalf("first event %q, want the connect marker", ev.Name)
	}
	st.event("tick", `{"tick":1}`)
	if ev := nextEvent(t, ch, 2*time.Second); ev.Name != "tick" {
		t.Fatalf("event %q, want tick", ev.Name)
	}
	st.end()

	st2 := nextStream(t, s, 4*time.Second) // backoff after a working stream: 1 s
	st2.head()
	if ev := nextEvent(t, ch, 2*time.Second); ev.Name != "" {
		t.Fatalf("event %q after the reconnect, want the connect marker", ev.Name)
	}
	st2.event("tick", `{"tick":2}`)
	if ev := nextEvent(t, ch, 2*time.Second); ev.Name != "tick" || string(ev.Data) != `{"tick":2}` {
		t.Fatalf("event %q %s, want tick 2", ev.Name, ev.Data)
	}
}

// A stream that goes silent (no event, no heartbeat, no FIN: a half-open connection) is dropped and reopened.
func TestStreamReconnectsWhenSilent(t *testing.T) {
	s := newRawStreamServer(t)
	c := New(s.url(), "k")
	c.SetStreamIdle(300 * time.Millisecond)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	ch := c.Stream(ctx)

	st := nextStream(t, s, 2*time.Second)
	st.head()
	nextEvent(t, ch, 2*time.Second) // connect marker
	// Events keep it alive past the idle limit...
	for i := range 4 {
		time.Sleep(150 * time.Millisecond)
		st.event("heartbeat", "{}")
		nextEvent(t, ch, time.Second)
		if s.nHeads() != 1 {
			t.Fatalf("reconnected while events flowed (after %d)", i)
		}
	}
	// ...silence does not.
	st2 := nextStream(t, s, 3*time.Second)
	st2.head()
	if ev := nextEvent(t, ch, 2*time.Second); ev.Name != "" {
		t.Fatalf("event %q, want the connect marker", ev.Name)
	}
}

// A reconnect whose response never comes (server or proxy stuck) is abandoned and retried.
func TestStreamRetriesWhenNoResponse(t *testing.T) {
	s := newRawStreamServer(t)
	c := New(s.url(), "k")
	c.SetStreamIdle(300 * time.Millisecond) // also bounds the wait for the response head
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	ch := c.Stream(ctx)

	nextStream(t, s, 2*time.Second) // never answered
	st := nextStream(t, s, 4*time.Second)
	st.head()
	if ev := nextEvent(t, ch, 2*time.Second); ev.Name != "" {
		t.Fatalf("event %q, want the connect marker", ev.Name)
	}
}
