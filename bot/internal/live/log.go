package live

import (
	"bufio"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sync"
	"time"
)

// EventLog writes one JSON object per line: every SSE event received, every action sent and its result,
// REST snapshots and driver notes. One file per game (opened lazily, named after the game and the team).
type EventLog struct {
	dir  string
	mu   sync.Mutex
	f    *os.File
	w    *bufio.Writer
	name string
}

func NewEventLog(dir string) *EventLog { return &EventLog{dir: dir} }

var unsafeName = regexp.MustCompile(`[^A-Za-z0-9._-]+`)

// Open starts the file for a game (no-op when it is already the current one, or without a directory).
func (l *EventLog) Open(game, team string) {
	if l == nil || l.dir == "" {
		return
	}
	name := unsafeName.ReplaceAllString(fmt.Sprintf("%s_%s", game, team), "_") + ".jsonl"
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.name == name {
		return
	}
	l.closeLocked()
	if err := os.MkdirAll(l.dir, 0o755); err != nil {
		return
	}
	f, err := os.OpenFile(filepath.Join(l.dir, name), os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		return
	}
	l.f, l.w, l.name = f, bufio.NewWriterSize(f, 1<<16), name
}

// Write appends one record. data may be a json.RawMessage or any value.
func (l *EventLog) Write(kind, name string, data any) {
	if l == nil {
		return
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.w == nil {
		return
	}
	rec := struct {
		T    int64  `json:"t"`
		Kind string `json:"kind"`
		Name string `json:"name,omitempty"`
		Data any    `json:"data,omitempty"`
	}{time.Now().UnixMilli(), kind, name, data}
	b, err := json.Marshal(rec)
	if err != nil {
		b, _ = json.Marshal(map[string]any{"t": rec.T, "kind": kind, "name": name, "error": err.Error()})
	}
	l.w.Write(b)
	l.w.WriteByte('\n')
}

func (l *EventLog) Flush() {
	if l == nil {
		return
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.w != nil {
		l.w.Flush()
	}
}

func (l *EventLog) Close() {
	if l == nil {
		return
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	l.closeLocked()
}

func (l *EventLog) closeLocked() {
	if l.w != nil {
		l.w.Flush()
		l.f.Close()
	}
	l.f, l.w, l.name = nil, nil, ""
}
