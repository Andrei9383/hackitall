package scoutlog

import (
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

type ev struct{ name, data string }

func parse(t *testing.T, in string) []ev {
	t.Helper()
	var out []ev
	if err := SSE(strings.NewReader(in), func(n string, d []byte) { out = append(out, ev{n, string(d)}) }, nil); err != io.EOF {
		t.Fatalf("SSE: %v", err)
	}
	return out
}

func TestSSEFraming(t *testing.T) {
	in := ": heartbeat comment\n" +
		"event: tick\ndata: {\"tick\":1}\n\n" +
		"event:auction\ndata:{\"roundId\":2}\n\n" + // no space after the colon
		"data: line one\ndata: line two\n\n" + // no event name, multi-line data
		"event: zone-stats\r\ndata: {}\r\n\r\n" + // CRLF
		"id: 7\nretry: 1000\nevent: x\n\n" + // no data: not dispatched
		"event: tail\ndata: {\"unterminated\":true}\n" // EOF without the blank line: not dispatched
	got := parse(t, in)
	want := []ev{{"tick", `{"tick":1}`}, {"auction", `{"roundId":2}`}, {"message", "line one\nline two"}, {"zone-stats", "{}"}}
	if len(got) != len(want) {
		t.Fatalf("got %d events %v, want %v", len(got), got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("event %d: got %+v, want %+v", i, got[i], want[i])
		}
	}
}

func TestSSEUnknownFieldsDecode(t *testing.T) {
	// A payload with fields we never heard of still decodes into the typed view.
	got := parse(t, "event: auction\ndata: {\"roundId\":3,\"storeName\":\"A\",\"currentHighBid\":500,\"currentLeader\":\"x\",\"brandNew\":{\"deep\":[1,2]},\"status\":\"CLOSED\",\"winOutcome\":\"HIGH_BIDDER\"}\n\n")
	if len(got) != 1 {
		t.Fatalf("got %v", got)
	}
	var a Auction
	if err := json.Unmarshal([]byte(got[0].data), &a); err != nil {
		t.Fatal(err)
	}
	if a.RoundID != 3 || a.HighBid != 500 || a.Leader != "x" || a.WinOutcome != "HIGH_BIDDER" {
		t.Errorf("decoded %+v", a)
	}
}

func TestWriterAndReader(t *testing.T) {
	path := filepath.Join(t.TempDir(), "log.jsonl")
	w, err := Create(path)
	if err != nil {
		t.Fatal(err)
	}
	w.Write(Record{T: 1, Kind: "sse", Event: "tick", Data: Safe([]byte(`{"tick":5}`))})
	w.Write(Record{T: 2, Kind: "sse", Event: "weird", Data: Safe([]byte(`not json {`))})
	w.Write(Record{T: 3, Kind: "rest", Path: "/suppliers", Status: 200, Data: Safe(nil)})
	if w.Lines() != 3 {
		t.Errorf("lines %d", w.Lines())
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	// A torn last line (crash mid-write) and a garbage line are skipped, not fatal.
	f, _ := os.OpenFile(path, os.O_APPEND|os.O_WRONLY, 0)
	f.WriteString("garbage\n{\"t\":4,\"kind\":\"ss")
	f.Close()
	recs, bad, err := ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if len(recs) != 3 || bad != 2 {
		t.Fatalf("recs %d bad %d", len(recs), bad)
	}
	var s string
	if json.Unmarshal(recs[1].Data, &s) != nil || s != "not json {" {
		t.Errorf("invalid JSON should be kept as a string, got %s", recs[1].Data)
	}
	var tk Tick
	if json.Unmarshal(recs[0].Data, &tk) != nil || tk.Tick != 5 {
		t.Errorf("tick record %s", recs[0].Data)
	}
}

func TestSSELimits(t *testing.T) {
	long := "event: x\ndata: " + strings.Repeat("a", 200) + "\n\n"
	if err := SSELimited(strings.NewReader(long), 100, 0, func(string, []byte) {}, nil); err != ErrTooLong {
		t.Errorf("long line: %v", err)
	}
	many := "event: x\n" + strings.Repeat("data: "+strings.Repeat("b", 50)+"\n", 10) + "\n"
	if err := SSELimited(strings.NewReader(many), 100, 300, func(string, []byte) {}, nil); err != ErrTooLong {
		t.Errorf("big event: %v", err)
	}
	n := 0
	if err := SSELimited(strings.NewReader("event: x\ndata: ok\n\n"), 100, 300, func(string, []byte) { n++ }, nil); err != io.EOF || n != 1 {
		t.Errorf("small event: %v, %d", err, n)
	}
	// No limit: a line longer than the read buffer still parses.
	huge := "event: x\ndata: " + strings.Repeat("c", 200000) + "\n\n"
	var got int
	SSE(strings.NewReader(huge), func(_ string, d []byte) { got = len(d) }, nil)
	if got != 200000 {
		t.Errorf("unlimited long line: %d", got)
	}
}
