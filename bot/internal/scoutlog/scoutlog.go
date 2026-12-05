// Package scoutlog is the file format of the scrimmage recorder (bot/cmd/scout) and its reader
// (bot/cmd/scoutreport), card #116: one JSON object per line, every payload kept verbatim (json.RawMessage), so
// fields the server adds later are never lost and never break parsing.
//
// Record kinds:
//
//	meta  what the recorder is (mode, url host, team), and notes (phase changes, errors)
//	conn  the event stream: open / closed / error, with the reason
//	sse   one server-sent event: Event = its name (tick, auction, zone-stats, market, contracts, heartbeat, ...)
//	rest  one GET: Path, Status, Ms = round trip, Data = the response body
//	act   one of our writes: Path, Req = the body sent, Status, Data = the response body, Note = the action tag
//
// T is the local receive time in epoch ms (for act/rest: when the response arrived; Ms is the round trip).
package scoutlog

import (
	"bufio"
	"bytes"
	"encoding/json"
	"io"
	"os"
	"strings"
	"sync"
	"time"
)

// Record is one line of the log.
type Record struct {
	T      int64           `json:"t"`
	Kind   string          `json:"kind"`
	Event  string          `json:"event,omitempty"`
	Path   string          `json:"path,omitempty"`
	Method string          `json:"method,omitempty"`
	Status int             `json:"status,omitempty"`
	Ms     int64           `json:"ms,omitempty"`
	Req    json.RawMessage `json:"req,omitempty"`
	Data   json.RawMessage `json:"data,omitempty"`
	Err    string          `json:"err,omitempty"`
	Note   string          `json:"note,omitempty"`
}

// Writer appends records to a file, one per line, safe for concurrent use. Every record is flushed at once:
// a crash or a kill loses at most the line being written.
type Writer struct {
	mu sync.Mutex
	f  *os.File
	w  *bufio.Writer
	n  int64
}

// Create opens (appends to) the log file.
func Create(path string) (*Writer, error) {
	f, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644)
	if err != nil {
		return nil, err
	}
	return &Writer{f: f, w: bufio.NewWriterSize(f, 1<<16)}, nil
}

// NowMs is the local clock in epoch ms.
func NowMs() int64 { return time.Now().UnixMilli() }

// Write appends one record (T = now when zero). Data that is not valid JSON is stored as a JSON string.
func (w *Writer) Write(r Record) {
	if w == nil {
		return
	}
	if r.T == 0 {
		r.T = NowMs()
	}
	r.Data = Safe(r.Data)
	r.Req = Safe(r.Req)
	line, err := json.Marshal(r)
	if err != nil {
		return
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	w.w.Write(line)
	w.w.WriteByte('\n')
	w.w.Flush()
	w.n++
}

// Lines is how many records were written.
func (w *Writer) Lines() int64 {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.n
}

// Close flushes and closes the file.
func (w *Writer) Close() error {
	if w == nil {
		return nil
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	w.w.Flush()
	return w.f.Close()
}

// Safe returns raw unchanged when it is valid JSON, else the bytes as a JSON string (nil stays nil).
func Safe(raw []byte) json.RawMessage {
	t := bytes.TrimSpace(raw)
	if len(t) == 0 {
		return nil
	}
	if json.Valid(t) {
		return json.RawMessage(t)
	}
	s, _ := json.Marshal(string(raw))
	return s
}

// SSE reads a text/event-stream and calls fn for every complete event (name "message" when the server gave
// none). It follows the WHATWG rules the server's encoder (Spring SseEmitter) needs: "field:value" with an
// optional space after the colon, data lines joined with "\n", comments (":...") and id/retry ignored, an event
// dispatched on a blank line. It returns the reader's error (io.EOF when the stream ended cleanly).
// onLine, when not nil, is called for every line read (the caller's idle watchdog).
func SSE(r io.Reader, fn func(name string, data []byte), onLine func()) error {
	br := bufio.NewReaderSize(r, 1<<16)
	var name string
	var data []byte
	has := false
	for {
		line, err := br.ReadString('\n')
		if len(line) > 0 && onLine != nil {
			onLine()
		}
		if err != nil && len(line) == 0 {
			return err
		}
		line = strings.TrimRight(line, "\r\n")
		if line == "" {
			if has {
				if name == "" {
					name = "message"
				}
				fn(name, data)
			}
			name, data, has = "", nil, false
		} else if !strings.HasPrefix(line, ":") {
			field, value, _ := strings.Cut(line, ":")
			value = strings.TrimPrefix(value, " ")
			switch field {
			case "event":
				name = value
			case "data":
				if has {
					data = append(data, '\n')
				}
				data = append(data, value...)
				has = true
			}
		}
		if err != nil {
			return err
		}
	}
}

// Read parses a log, skipping lines that are not records (a truncated last line, garbage); bad counts them.
func Read(r io.Reader) (recs []Record, bad int, err error) {
	sc := bufio.NewScanner(r)
	sc.Buffer(make([]byte, 1<<20), 64<<20)
	for sc.Scan() {
		b := bytes.TrimSpace(sc.Bytes())
		if len(b) == 0 {
			continue
		}
		var rec Record
		if json.Unmarshal(b, &rec) != nil || rec.Kind == "" {
			bad++
			continue
		}
		recs = append(recs, rec)
	}
	return recs, bad, sc.Err()
}

// ReadFile is Read on a file.
func ReadFile(path string) ([]Record, int, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, 0, err
	}
	defer f.Close()
	return Read(f)
}
