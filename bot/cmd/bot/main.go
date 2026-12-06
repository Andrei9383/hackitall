// Command bot plays one house on a live server with any registered strategy.
//
//	bot --server http://host:8080 --api-key KEY --strategy ref --params p.json --set priceMargin=1.5 --ticks 200
//	bot --server https://their.server --api-key KEY --check     identity, phase, settings, round trip, clock; exit 1 on a problem
//
// Any other --name value is a parameter override too: --price-margin 1.5 is --set priceMargin=1.5. That keeps
// the reference bot's flags working and lets `lab --grid` pass strategy parameters through arena.py.
package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"log/slog"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	_ "hackitall/bot/internal/all" // every strategy, by name
	"hackitall/bot/internal/core"
	"hackitall/bot/internal/live"
)

type setFlags []string

func (s *setFlags) String() string     { return strings.Join(*s, ",") }
func (s *setFlags) Set(v string) error { *s = append(*s, v); return nil }

func main() {
	fs := flag.NewFlagSet("bot", flag.ExitOnError)
	server := fs.String("server", "http://localhost:8080", "game server base URL")
	apiKey := fs.String("api-key", "", "team API key (required)")
	strategy := fs.String("strategy", defaultStrategy(), "strategy name: "+strings.Join(core.Names(), ", "))
	paramsFile := fs.String("params", "", "JSON parameter file for the strategy (--strategy auto: vortex's)")
	spiceParams := fs.String("spice-params", "", "--strategy auto: spice's parameter file, used if the zones are hidden "+
		"before the auction (\"\" = the built-in copy of bot/params/rc2c-fix30.json)")
	var sets setFlags
	fs.Var(&sets, "set", "override one parameter: key=value (repeatable)")
	ticks := fs.Int("ticks", 0, "game length hint in ticks (0 = unknown)")
	logDir := fs.String("log-dir", "logs", "directory for the JSONL event log (\"\" = none)")
	seed := fs.Int64("seed", 1, "seed for the strategy's random choices")
	logLevel := fs.String("log-level", "info", "debug, info, warn or error")
	exitOnFinish := fs.Bool("exit-on-finish", true, "exit when the game this process saw running finishes")
	clockClamp := fs.Bool("clock-clamp", true, "keep the round-open clock offset within the Date-header bounds (false: "+
		"as before card #65, e.g. if the Date header comes from a proxy with another clock; the log's clock-open clamp shows it)")
	clockDrift := fs.Bool("clock-drift", true, "follow a server clock that drifts or is stepped (card #137; switches on only "+
		"when the round openings show it, the log's clock-open model=1; false: the clock as before card #137)")
	clockDriftMargin := fs.Int64("clock-drift-margin", 50, "with the drift model on, bids land this many ms earlier")
	clockStepSafety := fs.Int64("clock-step-safety", 100, "with --clock-fail-early=false: a step back found by a Date "+
		"header inside the round is applied this many ms short (bids that much earlier in those rounds; 0: none)")
	clockFailEarly := fs.Bool("clock-fail-early", true, "card #149: every residual clock error makes bids early, never "+
		"late (Date-header corrections go to the header's upper bound, the Date floor while the clock is unsteady, "+
		"stale-bound restarts, the steepest-line rate search); false: the drift model as card #137 left it (only the "+
		"parallel-openings merge, the 25 %/s rate clamp and the walk-back over several unconfirmed jumps stay)")
	clockRevert := fs.String("clock-revert", "", "card #149: single fail-early switches to put back as #137 had them, "+
		"comma list: step-known (a Date-caught step = line - known step + --clock-step-safety, not the header's upper "+
		"bound), raise-lo (a server-ahead Date header lifts the line to its lower bound, not its upper), unsteady-floor "+
		"(no Date floor while unsteady / provisional), open-restart, step-floor, restart-tol, rate")
	clockUnsteadyMargin := fs.Int64("clock-unsteady-margin", 500, "before the drift model can decide (first 3 round openings), "+
		"bids land this many ms earlier (and never after the newest Date header's bound) while the Date headers show an "+
		"unsteady server clock (never on a steady one; 0: off)")
	clockDateSteps := fs.Bool("clock-date-steps", true, "with the drift model on, a Date header showing a step back inside "+
		"the round may delay the bid to the stepped clock (false: Date headers only ever make bids earlier)")
	tick0 := fs.String("tick0", "fast", "tick-0 path: fast = sign the opening contracts as soon as the last auction round closes, "+
		"reads in the background (card #104); classic = read everything first, then sign (before card #104)")
	check := fs.Bool("check", false, "check the server and key (identity, phase, auction settings, round trip, clock offset), then exit: 0 = fit to play")
	checkN := fs.Int("check-requests", 20, "--check: requests for the round-trip measurement")
	checkStream := fs.Bool("check-stream", false, "--check: also open /stream for 5 s (replaces the stream of a bot already running with this key)")

	args, extra := splitArgs(fs, os.Args[1:])
	fs.Parse(args)
	sets = append(extra, sets...)

	level := slog.LevelInfo
	_ = level.UnmarshalText([]byte(*logLevel))
	slog.SetDefault(slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: level})))

	if err := live.CheckClockRevert(*clockRevert); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(2)
	}
	if *tick0 != "fast" && *tick0 != "classic" {
		fmt.Fprintln(os.Stderr, "--tick0: want fast or classic")
		os.Exit(2)
	}
	if *apiKey == "" {
		fmt.Fprintln(os.Stderr, "--api-key is required")
		os.Exit(2)
	}
	if *check {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
		problems := runCheck(ctx, *server, *apiKey, *checkN, *checkStream)
		cancel()
		if len(problems) > 0 {
			fmt.Printf("CHECK FAILED: %d problem(s)\n", len(problems))
			os.Exit(1)
		}
		fmt.Println("CHECK OK")
		return
	}
	params, err := buildParams(*paramsFile, sets)
	if err == nil && *strategy == "auto" {
		params, err = autoParams(params, *spiceParams)
	} else if err == nil && *spiceParams != "" {
		err = fmt.Errorf("--spice-params needs --strategy auto")
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(2)
	}
	strat, err := core.New(*strategy, params, *seed)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(2)
	}
	slog.Info("starting", "server", *server, "strategy", *strategy, "params", string(params), "ticks", *ticks, "tick0", *tick0)

	ctx, cancel := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer cancel()
	d := live.New(live.Options{Server: *server, APIKey: *apiKey, Strategy: strat, TicksHint: *ticks,
		LogDir: *logDir, ExitOnFinish: *exitOnFinish, NoClockClamp: !*clockClamp, FastTick0: *tick0 == "fast",
		NoClockDrift: !*clockDrift, ClockDriftMarginMs: *clockDriftMargin, NoClockDateSteps: !*clockDateSteps,
		ClockUnsteadyMarginMs: *clockUnsteadyMargin, ClockStepSafetyMs: stepSafetyOpt(*clockStepSafety),
		NoClockFailEarly: !*clockFailEarly, ClockRevert: *clockRevert})
	if err := d.Run(ctx); err != nil && ctx.Err() == nil {
		slog.Error("driver stopped", "err", err)
		os.Exit(1)
	}
	slog.Info("bye")
}

func defaultStrategy() string {
	for _, n := range core.Names() {
		if n == "spice" {
			return n
		}
	}
	return "ref"
}

// splitArgs keeps the flags fs knows and turns every other --name value (or --name=value) into "name=value"
// overrides, with name converted from kebab-case to camelCase.
func splitArgs(fs *flag.FlagSet, in []string) (known, sets []string) {
	for i := 0; i < len(in); i++ {
		a := in[i]
		if !strings.HasPrefix(a, "-") || a == "-" || a == "--" {
			known = append(known, a)
			continue
		}
		name := strings.TrimLeft(a, "-")
		val, hasVal := "", false
		if j := strings.IndexByte(name, '='); j >= 0 {
			name, val, hasVal = name[:j], name[j+1:], true
		}
		if fs.Lookup(name) != nil || name == "h" || name == "help" {
			known = append(known, a)
			if !hasVal && fs.Lookup(name) != nil && !isBool(fs.Lookup(name)) && i+1 < len(in) {
				i++
				known = append(known, in[i])
			}
			continue
		}
		if !hasVal && i+1 < len(in) {
			i++
			val = in[i]
		}
		sets = append(sets, camel(name)+"="+val)
	}
	return known, sets
}

func isBool(f *flag.Flag) bool {
	b, ok := f.Value.(interface{ IsBoolFlag() bool })
	return ok && b.IsBoolFlag()
}

func camel(s string) string {
	parts := strings.FieldsFunc(s, func(r rune) bool { return r == '-' || r == '_' })
	for i := 1; i < len(parts); i++ {
		if parts[i] != "" {
			parts[i] = strings.ToUpper(parts[i][:1]) + parts[i][1:]
		}
	}
	return strings.Join(parts, "")
}

// buildParams merges the parameter file with the overrides into one JSON object.
func buildParams(file string, sets []string) (json.RawMessage, error) {
	obj := map[string]json.RawMessage{}
	if file != "" {
		b, err := os.ReadFile(file)
		if err != nil {
			return nil, err
		}
		if err := json.Unmarshal(b, &obj); err != nil {
			return nil, fmt.Errorf("%s: %w", file, err)
		}
	}
	for _, kv := range sets {
		k, v, ok := strings.Cut(kv, "=")
		if !ok || k == "" {
			return nil, fmt.Errorf("--set %q: want key=value", kv)
		}
		if json.Valid([]byte(v)) {
			obj[k] = json.RawMessage(v)
		} else {
			b, _ := json.Marshal(v)
			obj[k] = b
		}
	}
	if len(obj) == 0 {
		return nil, nil
	}
	return json.Marshal(obj) // keys sorted: same overrides, same JSON

}

// stepSafetyOpt maps --clock-step-safety to live.Options (0 there means the default; none is < 0).
func stepSafetyOpt(ms int64) int64 {
	if ms <= 0 {
		return -1
	}
	return ms
}

// autoParams wraps the vortex parameters (from --params / --set) and the --spice-params file into the
// {"vortex": .., "spice": ..} object strategy auto reads. Parameters already in that form pass through.
func autoParams(vortex json.RawMessage, spiceFile string) (json.RawMessage, error) {
	obj := map[string]json.RawMessage{}
	if len(vortex) > 0 {
		var probe map[string]json.RawMessage
		if err := json.Unmarshal(vortex, &probe); err != nil {
			return nil, err
		}
		_, hv := probe["vortex"]
		_, hs := probe["spice"]
		_, hf := probe["force"]
		if hv || hs || hf {
			obj = probe
		} else {
			obj["vortex"] = vortex
		}
	}
	if spiceFile != "" {
		b, err := os.ReadFile(spiceFile)
		if err != nil {
			return nil, err
		}
		if !json.Valid(b) {
			return nil, fmt.Errorf("%s: not valid JSON", spiceFile)
		}
		obj["spice"] = json.RawMessage(b)
	}
	if len(obj) == 0 {
		return nil, nil
	}
	return json.Marshal(obj)
}
