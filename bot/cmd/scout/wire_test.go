package main

import (
	"strings"
	"testing"

	"hackitall/bot/internal/scoutlog"
)

// wireText is everything one request puts on the wire that the host can read: method, path, query, every
// header (names and values) and the body.
func wireText(r fakeReq) string {
	var b strings.Builder
	b.WriteString(r.Method + " " + r.Path + "?" + r.Query + "\n")
	for k, vs := range r.Header {
		b.WriteString(k + ": " + strings.Join(vs, ",") + "\n")
	}
	b.WriteString(r.Body)
	return b.String()
}

// auditWire fails the test if any request carries a give-away word (case-insensitive).
func auditWire(t *testing.T, reqs []fakeReq) {
	t.Helper()
	for _, r := range reqs {
		if w := leaks(wireText(r)); w != "" {
			t.Errorf("request carries %q:\n%s", w, wireText(r))
		}
	}
}

func countReq(reqs []fakeReq, method, prefix string) int {
	n := 0
	for _, r := range reqs {
		if r.Method == method && strings.HasPrefix(r.Path, prefix) {
			n++
		}
	}
	return n
}

func metaNotes(recs []scoutlog.Record, event string) []string {
	var out []string
	for _, r := range recs {
		if r.Kind == "meta" && r.Event == event {
			out = append(out, r.Note)
		}
	}
	return out
}

// A whole run against a fake game (display name, auction, prices, contracts): no request says scout, decoy,
// probe, sandbag, test or hackitall, in any case, anywhere (path, query, headers, body). The display name
// that was taken falls back to the first suffix.
func TestNoGiveawayOnTheWire(t *testing.T) {
	t.Parallel()
	g := newFakeGame(t)
	recs := runFake(t, g, options{display: "Taken Name", fallbacks: "II,v2"})
	reqs := g.requests()
	auditWire(t, reqs)
	for _, want := range []struct{ m, p string }{{"PUT", "/teams/me"}, {"POST", "/auction/bid"}, {"PUT", "/stores/"}, {"POST", "/contracts"}, {"GET", "/stream"}} {
		if countReq(reqs, want.m, want.p) == 0 {
			t.Errorf("no %s %s: the run did not exercise it", want.m, want.p)
		}
	}
	g.mu.Lock()
	shown := g.display
	g.mu.Unlock()
	if shown != "Taken Name II" {
		t.Errorf("display name %q, want the first fallback", shown)
	}
	notes := strings.Join(metaNotes(recs, "display-name"), " | ")
	if !strings.Contains(notes, "taken Taken Name") || !strings.Contains(notes, "set Taken Name II") {
		t.Errorf("display-name log: %s", notes)
	}
}

// The give-away scan itself: it must catch every word in any case, and pass ordinary game traffic.
func TestLeaks(t *testing.T) {
	for _, s := range []string{"SCOUT", "my-Decoy", "x-probe-1", "SandBag", "TeSt", "HackItAll v3", "/scout-logs/"} {
		if leaks(s) == "" {
			t.Errorf("%q passed", s)
		}
	}
	for _, s := range []string{`{"roundId":3,"amount":6000}`, "Go-http-client/1.1", "/stores/12/pricing", "Dune Riders v3"} {
		if w := leaks(s); w != "" {
			t.Errorf("%q flagged %q", s, w)
		}
	}
}

func TestDisplayNames(t *testing.T) {
	for _, bad := range []string{"", "   ", "a\u202Eb", "tab\there", strings.Repeat("x", 41), "Scout One", "our decoy",
		"prober", "Sandbagger", "test bot", "Hackitall", "---", "two  spaces", "emoji \U0001F600"} {
		if _, err := validName(bad); err == nil {
			t.Errorf("%q accepted", bad)
		}
	}
	for in, want := range map[string]string{"  Dune Riders v3 ": "Dune Riders v3", "K-9 (prime)": "K-9 (prime)", strings.Repeat("y", 40): strings.Repeat("y", 40)} {
		if got, err := validName(in); err != nil || got != want {
			t.Errorf("%q: %q %v", in, got, err)
		}
	}
	cands, dropped := nameCandidates("Atlas", []string{"II", " v2 ", "", "test", "II"})
	if strings.Join(cands, "|") != "Atlas|Atlas II|Atlas v2" || len(dropped) != 1 {
		t.Errorf("candidates %q dropped %q", cands, dropped)
	}
	long := strings.Repeat("z", 40)
	cands, _ = nameCandidates(long, []string{"X"})
	if len(cands) != 2 || len(cands[1]) != 40 || !strings.HasSuffix(cands[1], " X") {
		t.Errorf("long-name fallback %q", cands)
	}
}

// Outside LOBBY the scout does not ask (the engine would refuse it) and logs why; the run goes on.
func TestDisplayNameTooLate(t *testing.T) {
	t.Parallel()
	g := newFakeGame(t)
	g.lobby = 0
	recs := runFake(t, g, options{display: "Late Comer"})
	if n := countReq(g.requests(), "PUT", "/teams/me"); n != 0 {
		t.Errorf("%d display-name requests outside LOBBY", n)
	}
	notes := strings.Join(metaNotes(recs, "display-name"), " | ")
	if !strings.Contains(notes, "skipped: joined in AUCTION") {
		t.Errorf("display-name log: %s", notes)
	}
}

func TestClassifyName(t *testing.T) {
	cases := []struct {
		st   int
		body string
		want nameOutcome
	}{
		{200, `{}`, nameSet},
		{409, `{"code":"DISPLAY_NAME_TAKEN","error":"x"}`, nameTaken},
		{409, `{"error":"Display names can only be changed in the lobby"}`, nameStop},
		{400, `{"error":"Display names must contain at most 40 characters"}`, nameInvalid},
		{401, `{"error":"bad key"}`, nameStop},
		{0, ``, nameStop},
	}
	for _, c := range cases {
		if got := classifyName(c.st, []byte(c.body), nil); got != c.want {
			t.Errorf("%d %s: %v want %v", c.st, c.body, got, c.want)
		}
	}
}

// Writes go only to the endpoints that take them.
func TestWriteMethods(t *testing.T) {
	ok := [][2]string{{"PUT", "/teams/me"}, {"PUT", "/stores/3/pricing"}, {"POST", "/auction/bid"}, {"POST", "/contracts"},
		{"DELETE", "/contracts/9"}, {"GET", "/teams/me"}, {"GET", "/game/state"}}
	bad := [][2]string{{"PUT", "/game/state"}, {"POST", "/teams/me"}, {"DELETE", "/stores/3"}, {"PATCH", "/teams/me"},
		{"POST", "/stores/3/pricing"}, {"PUT", "/contracts/4"}, {"DELETE", "/contracts"}, {"POST", "/stream"}}
	for _, c := range ok {
		if !allowed(c[0], c[1]) {
			t.Errorf("%s %s refused", c[0], c[1])
		}
	}
	for _, c := range bad {
		if allowed(c[0], c[1]) {
			t.Errorf("%s %s allowed", c[0], c[1])
		}
	}
}
