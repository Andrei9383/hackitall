// Command scoutreport turns seat logs (bot/cmd/scout, cards #116 and #126) into a markdown profile of every house
// in the room: auction behaviour (stores, order, raises, timing, prices paid), inferred contract prepayments
// (timing, size, cadence, matching drills), revenue, rating trajectories, prices and stock when visible, net
// worth curves and crash signs, a one-screen room summary, and how each rival reacted to our probes (the
// prober's bids, the price and drill windows).
//
//	scoutreport --log scrim.jsonl > scrim.md
//	scoutreport --log a.jsonl,b.jsonl --log c.jsonl --out scrim.md     several seats in the same game: merged
//	scoutreport --log scrim.jsonl --json scrim.json > scrim.md          also the claims as JSON (digest.go)
//
// Go rather than Python so that the parser is unit-tested with the rest of bot/ (go test ./...) and shares the
// record format with the recorder (bot/internal/scoutlog).
package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"os"

	"hackitall/bot/internal/scoutlog"
)

func main() {
	var logs listFlag
	flag.Var(&logs, "log", "seat JSONL log; repeat it or separate with commas for several seats of the same game")
	out := flag.String("out", "", "write the markdown here (default stdout)")
	me := flag.String("me", "", "our team name, when the log does not say (spectator logs)")
	js := flag.String("json", "", "also write the report's claims as JSON here (for arena/trial/scout_vs_host.py --report)")
	flag.Parse()
	logs = append(logs, flag.Args()...)
	if len(logs) == 0 {
		fmt.Fprintln(os.Stderr, "scoutreport: need --log")
		os.Exit(2)
	}
	var all [][]scoutlog.Record
	bad := 0
	for _, p := range logs {
		recs, b, err := scoutlog.ReadFile(p)
		if err != nil {
			fmt.Fprintln(os.Stderr, "scoutreport:", err)
			os.Exit(1)
		}
		all = append(all, recs)
		bad += b
	}
	recs, ours := Merge(all)
	if *me != "" {
		ours = append(ours, Clean(*me))
	}
	room := AnalyzeAs(recs, bad, ours, len(logs))
	md := room.Render()
	if *js != "" {
		b, err := json.MarshalIndent(room.Digest(), "", " ")
		if err == nil {
			err = os.WriteFile(*js, b, 0o644)
		}
		if err != nil {
			fmt.Fprintln(os.Stderr, "scoutreport:", err)
			os.Exit(1)
		}
	}
	if *out == "" {
		fmt.Print(md)
		return
	}
	if err := os.WriteFile(*out, []byte(md), 0o644); err != nil {
		fmt.Fprintln(os.Stderr, "scoutreport:", err)
		os.Exit(1)
	}
}
