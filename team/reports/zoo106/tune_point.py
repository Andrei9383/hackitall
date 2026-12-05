"""One point of a zoo family's own tuning (card #106): how good is BOT@{params} as a competitor?

    python3 team/reports/zoo106/tune_point.py --bot barbell --kv snipeShare=0.7 --kv anchorShare=0.12 [--games 96]

Plays the strong 20-house field with ONE copy of the bot (first seat, so its house is <bot>-1) on the finals40 and
likely suites, T=500, fixed seeds (every point plays the same games), and prints LAB_METRIC lines: own_score (mean
final score over both suites), own_rank, own_vs_gv2 (its score / vanilla-gemini-v2's), own_dnq, own_stores,
own_paid (auction spend), spice_score (the spice house in the same games), plus per-suite own scores.
--kv values are JSON literals (numbers, true/false) or plain strings. Same field as team/reports/rusher/tune_point.py.
Stdlib only.
"""
from __future__ import annotations

import argparse
import json
import os
import statistics as st
import subprocess
import sys
import tempfile
from pathlib import Path

REPO = Path(__file__).resolve().parents[3]
FIELD = ("spice:1+vanilla-gemini-v3:3+vanilla-opus-v3:3+vanilla-gemini-v2:3+vanilla-opus-v2:2+vanilla-gemini:2+"
         "vanilla-opus:2+sniper:1+whale:1+creeper:1")


def main() -> int:
    ap = argparse.ArgumentParser()
    ap.add_argument("--bot", required=True)
    ap.add_argument("--kv", action="append", default=[], help="param=value (repeatable)")
    ap.add_argument("--games", type=int, default=96)
    ap.add_argument("--ticks", type=int, default=500)
    ap.add_argument("--seed", type=int, default=106100)
    ap.add_argument("--suites", default="finals40,likely")
    a = ap.parse_args()
    out = Path(os.environ.get("LAB_OUTPUT_DIR") or tempfile.mkdtemp())
    out.mkdir(parents=True, exist_ok=True)
    params = {}
    for kv in a.kv:
        k, _, v = kv.partition("=")
        try:
            params[k] = json.loads(v)
        except json.JSONDecodeError:
            params[k] = v
    pf = out / f"{a.bot}-point.json"
    pf.write_text(json.dumps(params))
    print("params", json.dumps(params), flush=True)
    me = a.bot + "-1"
    rows = []
    for suite in a.suites.split(","):
        jl = out / f"{suite}.jsonl"
        cmd = [sys.executable, str(REPO / "arena/gorun.py"), "league", "--lineup", f"{a.bot}@{pf}:1+{FIELD}",
               "--preset", "finals", "--map-visible", "--suite", suite, "--ticks", str(a.ticks),
               "--games", str(a.games), "--seed", str(a.seed), "--out", str(jl)]
        env = {k: v for k, v in os.environ.items() if not k.startswith("LAB_PARAM_")}
        r = subprocess.run(cmd, capture_output=True, text=True, env=env)
        if r.returncode:
            print(r.stdout[-3000:], r.stderr[-3000:])
            return r.returncode
        with open(jl) as f:
            rows += [(suite, json.loads(line)) for line in f if line.strip()]
    score, rank, dnq, gv2, spice, paid, stores = [], [], [], [], [], [], []
    for _, g in rows:
        for h in g["houses"]:
            if h["name"] == me:
                score.append(h["score"])
                rank.append(h["rank"])
                dnq.append(1 if h["stores"] == 0 else 0)
                stores.append(h["stores"])
                paid.append(h["telemetry"].get("auctionSpend", 0))
            elif h["name"].startswith("vanilla-gemini-v2-"):
                gv2.append(h["score"])
            elif h["name"] == "spice-1":
                spice.append(h["score"])
    m = {"own_score": st.mean(score), "own_rank": st.mean(rank), "own_vs_gv2": st.mean(score) / st.mean(gv2),
         "own_dnq": st.mean(dnq), "own_stores": st.mean(stores), "own_paid": st.mean(paid),
         "spice_score": st.mean(spice), "games": len(rows)}
    for suite in a.suites.split(","):
        s = [h["score"] for sname, g in rows if sname == suite for h in g["houses"] if h["name"] == me]
        m[f"own_score_{suite}"] = st.mean(s)
    for k, v in m.items():
        print(f"LAB_METRIC {k}={v:.4f}" if isinstance(v, float) else f"LAB_METRIC {k}={v}")
    return 0


if __name__ == "__main__":
    sys.exit(main())
