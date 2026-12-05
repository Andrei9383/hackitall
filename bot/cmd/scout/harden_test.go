package main

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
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

// forbiddenDep: packages the scout and the report must never link (card #116, widened in #126): our real bot
// and its drivers, the zoo's spice-derived packages, and anything whose path says spice.
func forbiddenDep(dep string) bool {
	if !strings.HasPrefix(dep, "hackitall/bot") {
		return false
	}
	if strings.Contains(strings.ToLower(dep), "spice") {
		return true
	}
	for _, bad := range []string{"/internal/spice", "/internal/live", "/internal/client", "/internal/all", "/internal/sim",
		"/internal/zoo/kit/diverse", "/internal/zoo/rusherspice"} {
		if strings.HasSuffix(dep, bad) || strings.Contains(dep, bad+"/") {
			return true
		}
	}
	return false
}

func goDeps(t *testing.T, pkg string) []string {
	t.Helper()
	goBin, err := exec.LookPath("go")
	if err != nil {
		t.Skip("go not on PATH")
	}
	out, err := exec.Command(goBin, "list", "-deps", pkg).CombinedOutput()
	if err != nil {
		t.Fatalf("go list %s: %v\n%s", pkg, err, out)
	}
	return strings.Fields(string(out))
}

// The scout binary must not contain our real bot: none of these packages may be linked in, whatever strategy
// the whitelist registers (every whitelisted strategy is linked into cmd/scout, so its deps are covered here).
func TestNoSpiceInTheBinary(t *testing.T) {
	for _, pkg := range []string{"hackitall/bot/cmd/scout", "hackitall/bot/cmd/scoutreport"} {
		for _, dep := range goDeps(t, pkg) {
			if forbiddenDep(dep) {
				t.Errorf("%s links %s", pkg, dep)
			}
		}
	}
	for _, dep := range []string{"hackitall/bot/internal/zoo/kit/diverse", "hackitall/bot/internal/zoo/rusherspice",
		"hackitall/bot/internal/spice/x", "hackitall/bot/internal/zoo/nicespicebot"} {
		if !forbiddenDep(dep) {
			t.Errorf("forbiddenDep misses %s", dep)
		}
	}
}

// The release build of the scout carries none of spice's words (card #126 audit): no strategy name, no
// parameter names of spice's known knobs, no params/ paths.
func TestBinaryStrings(t *testing.T) {
	if testing.Short() {
		t.Skip("builds the binary")
	}
	goBin, err := exec.LookPath("go")
	if err != nil {
		t.Skip("go not on PATH")
	}
	bin := filepath.Join(t.TempDir(), "house")
	cmd := exec.Command(goBin, "build", "-trimpath", "-ldflags", "-s -w -buildid=", "-o", bin, ".")
	cmd.Env = append(os.Environ(), "CGO_ENABLED=0")
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("build: %v\n%s", err, out)
	}
	data, err := os.ReadFile(bin)
	if err != nil {
		t.Fatal(err)
	}
	words := []string{"spice", "ladder", "rivalcond", "scalecalibrate", "guard-off", "params/"}
	for _, s := range printable(data, 4) {
		low := strings.ToLower(s)
		for _, w := range words {
			if strings.Contains(low, w) {
				t.Errorf("binary string carries %q: %.120q", w, s)
			}
		}
	}
}

// printable is what strings(1) prints: runs of at least min printable ASCII bytes.
func printable(b []byte, min int) []string {
	var out []string
	start := -1
	for i, c := range b {
		if c >= 0x20 && c < 0x7f || c == '\t' {
			if start < 0 {
				start = i
			}
			continue
		}
		if start >= 0 && i-start >= min {
			out = append(out, string(b[start:i]))
		}
		start = -1
	}
	if start >= 0 && len(b)-start >= min {
		out = append(out, string(b[start:]))
	}
	return out
}

// The Dockerfile copies exactly the packages of this module that the scout links: nothing more (no other zoo
// package, never kit/diverse) and nothing less (the image would not build).
func TestDockerfileCopiesOnlyLinkedPackages(t *testing.T) {
	want := map[string]bool{}
	for _, dep := range goDeps(t, "hackitall/bot/cmd/scout") {
		if rest, ok := strings.CutPrefix(dep, "hackitall/bot/"); ok {
			want[rest] = true
		}
	}
	data, err := os.ReadFile("Dockerfile")
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]bool{}
	for _, line := range strings.Split(string(data), "\n") {
		f := strings.Fields(line)
		if len(f) == 3 && f[0] == "COPY" && f[1] != "go.mod" && !strings.HasPrefix(f[1], "--") {
			src, ok := strings.CutSuffix(f[1], "/*.go")
			if !ok {
				t.Errorf("COPY %s: copy a package's own files (dir/*.go), never a whole directory (subpackages would come too)", f[1])
			}
			if "./"+src+"/" != f[2] {
				t.Errorf("COPY %s %s: the target must mirror the source", f[1], f[2])
			}
			got[src] = true
		}
	}
	for p := range want {
		if !got[p] {
			t.Errorf("Dockerfile does not copy %s (linked)", p)
		}
	}
	for p := range got {
		if !want[p] {
			t.Errorf("Dockerfile copies %s (not linked)", p)
		}
	}
}
