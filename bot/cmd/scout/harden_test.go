package main

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"os/exec"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"hackitall/bot/internal/scoutlog"
)

func testAPI(t *testing.T, base string) *api {
	t.Helper()
	rec, err := scoutlog.Create(filepath.Join(t.TempDir(), "s.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { rec.Close() })
	return newAPI(base, "secret-key", "", 100, rec)
}

// A hostile host redirects REST calls and the stream to another host (think: our tailnet). The scout follows
// neither, and the other host never sees a request (nor the key).
func TestRefusesRedirects(t *testing.T) {
	var hits atomic.Int32
	other := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		w.Write([]byte(`{}`))
	}))
	defer other.Close()
	for _, code := range []int{301, 302, 303, 307, 308} {
		host := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			http.Redirect(w, r, other.URL+r.URL.Path, code)
		}))
		a := testAPI(t, host.URL)
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		st, _, err := a.call(ctx, http.MethodGet, "/game/state", nil, "")
		if err == nil || !errors.Is(err, errRedirect) || st != 0 {
			t.Errorf("%d: status %d err %v, want the redirect refused", code, st, err)
		}
		if err := a.streamOnce(ctx, make(chan event, 1), time.Second); err == nil || !errors.Is(err, errRedirect) {
			t.Errorf("%d: stream err %v, want the redirect refused", code, err)
		}
		cancel()
		host.Close()
	}
	if n := hits.Load(); n != 0 {
		t.Fatalf("the redirect target got %d requests", n)
	}
}

func TestBaseURL(t *testing.T) {
	ok := map[string]string{"http://h:8080": "http://h:8080", "https://h/api/": "https://h/api", " http://10.0.0.1 ": "http://10.0.0.1"}
	for in, want := range ok {
		if got, err := checkBase(in); err != nil || got != want {
			t.Errorf("%q: %q %v", in, got, err)
		}
	}
	for _, in := range []string{"file:///etc/passwd", "ftp://h", "unix:///var/run/docker.sock", "http://user:pw@h", "http://h/?x=1",
		"http://h/#f", "h:8080", "//h", "javascript:alert(1)", ""} {
		if _, err := checkBase(in); err == nil {
			t.Errorf("%q accepted", in)
		}
	}
}

// Only game API paths leave the scout; ids are numbers.
func TestOnlyGamePaths(t *testing.T) {
	var hits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { hits.Add(1) }))
	defer srv.Close()
	a := testAPI(t, srv.URL)
	for _, p := range []string{"/stores/-3", "/stores/1/../../x", "http://other/", "/admin/game/1/start-auction", "/stores/1?x", ""} {
		if _, _, err := a.call(context.Background(), http.MethodGet, p, nil, ""); err == nil {
			t.Errorf("%q sent", p)
		}
	}
	for _, p := range []string{"/game/state", "/stores/12", "/stores/12/pricing", "/contracts/7"} {
		if _, _, err := a.call(context.Background(), http.MethodGet, p, nil, ""); err != nil {
			t.Errorf("%q refused: %v", p, err)
		}
	}
	if hits.Load() != 4 {
		t.Fatalf("hits %d", hits.Load())
	}
}

// Bodies and stream lines are bounded.
func TestBoundedReads(t *testing.T) {
	big := strings.Repeat("x", maxBody+100)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/stream" {
			w.Header().Set("Content-Type", "text/event-stream")
			w.Write([]byte("event: tick\ndata: " + strings.Repeat("y", maxLine+10) + "\n\n"))
			return
		}
		w.Write([]byte(big))
	}))
	defer srv.Close()
	a := testAPI(t, srv.URL)
	_, data, err := a.call(context.Background(), http.MethodGet, "/game/state", nil, "")
	if len(data) != maxBody || err == nil {
		t.Errorf("body %d bytes, err %v", len(data), err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	if err := a.streamOnce(ctx, make(chan event, 1), time.Second); !errors.Is(err, scoutlog.ErrTooLong) {
		t.Errorf("stream err %v, want ErrTooLong", err)
	}
}

// The scout binary must not contain our real bot: none of these packages may be linked in.
func TestNoSpiceInTheBinary(t *testing.T) {
	goBin, err := exec.LookPath("go")
	if err != nil {
		t.Skip("go not on PATH")
	}
	for _, pkg := range []string{"hackitall/bot/cmd/scout", "hackitall/bot/cmd/scoutreport"} {
		out, err := exec.Command(goBin, "list", "-deps", pkg).CombinedOutput()
		if err != nil {
			t.Fatalf("go list %s: %v\n%s", pkg, err, out)
		}
		for _, dep := range strings.Fields(string(out)) {
			for _, bad := range []string{"/internal/spice", "/internal/live", "/internal/client", "/internal/all", "/internal/sim"} {
				if strings.HasPrefix(dep, "hackitall/bot") && (strings.HasSuffix(dep, bad) || strings.Contains(dep, bad+"/")) {
					t.Errorf("%s links %s", pkg, dep)
				}
			}
		}
	}
}
