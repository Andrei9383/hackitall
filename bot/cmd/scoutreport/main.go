// Command scoutreport turns a scout log (bot/cmd/scout, card #116) into a markdown profile of every house in
// the room: auction behaviour (stores, order, raises, timing, prices paid), inferred contract prepayments
// (timing, size, cadence, matching drills), revenue, rating trajectories, prices and stock when visible, net
// worth curves and crash signs, plus a one-screen room summary.
//
//	scoutreport --log scrim.jsonl > scrim.md
//	scoutreport --log scrim.jsonl --out scrim.md
//
// Go rather than Python so that the parser is unit-tested with the rest of bot/ (go test ./...) and shares the
// record format with the recorder (bot/internal/scoutlog).
package main

import (
	"flag"
	"fmt"
	"os"

	"hackitall/bot/internal/scoutlog"
)

func main() {
	logPath := flag.String("log", "", "scout JSONL log")
	out := flag.String("out", "", "write the markdown here (default stdout)")
	me := flag.String("me", "", "our team name, when the log does not say (spectator logs)")
	flag.Parse()
	if *logPath == "" {
		fmt.Fprintln(os.Stderr, "scoutreport: need --log")
		os.Exit(2)
	}
	recs, bad, err := scoutlog.ReadFile(*logPath)
	if err != nil {
		fmt.Fprintln(os.Stderr, "scoutreport:", err)
		os.Exit(1)
	}
	room := Analyze(recs, bad)
	if *me != "" {
		room.Me = *me
	}
	md := room.Render()
	if *out == "" {
		fmt.Print(md)
		return
	}
	if err := os.WriteFile(*out, []byte(md), 0o644); err != nil {
		fmt.Fprintln(os.Stderr, "scoutreport:", err)
		os.Exit(1)
	}
}
