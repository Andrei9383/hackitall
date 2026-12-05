"""One point of the rusher's own tuning (card #99): how good is rusher@{params} as a competitor?

    python3 team/reports/rusher/tune_point.py --share 0.46 --qmin 1.0 --window 0.35 --open 0.6 [--games 96]

Plays the strong 20-house field with ONE rusher (first seat, so the league's metrics are its own) on the finals40
and likely suites, T=500, fixed seeds (every point plays the same games), and prints LAB_METRIC lines:
rush_score (mean final score over both suites), rush_rank, rush_vs_gv2 (its score / vanilla-gemini-v2's, the
brain it plays with), rush_dnq, rush_win_at (median position in the auction of the rounds it won, 0 = first),
rush_paid (mean price per store), rush_cust (customers per house), and spice_score for reference.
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
    for k, d in (("share", 0.42), ("qmin", 1.0), ("qlate", 0.5), ("window", 0.35), ("open", 0.6), ("step", 0.12),
                 ("qfull", 1.5)):
        ap.add_argument("--" + k, type=float, default=d)
    ap.add_argument("--lastms", type=int, default=1200)
    ap.add_argument("--base", default="vanilla-gemini-v2")
    ap.add_argument("--games", type=int, default=96)
    ap.add_argument("--ticks", type=int, default=500)
    ap.add_argument("--seed", type=int, default=99100)
    ap.add_argument("--suites", default="finals40,likely")
    a = ap.parse_args()
    out = Path(os.environ.get("LAB_OUTPUT_DIR") or tempfile.mkdtemp())
    out.mkdir(parents=True, exist_ok=True)
    params = {"base": a.base, "share": a.share, "qMin": a.qmin, "qLate": a.qlate, "window": a.window,
              "open": a.open, "step": a.step, "qFull": a.qfull, "lastMs": a.lastms}
    pf = out / "rusher-point.json"
    pf.write_text(json.dumps(params))
    print("params", json.dumps(params), flush=True)
    rows = []
    for suite in a.suites.split(","):
        jl = out / f"{suite}.jsonl"
        cmd = [sys.executable, str(REPO / "arena/gorun.py"), "league", "--lineup", f"rusher@{pf}:1+{FIELD}",
               "--preset", "finals", "--map-visible", "--suite", suite, "--ticks", str(a.ticks),
               "--games", str(a.games), "--seed", str(a.seed), "--out", str(jl)]
        # gorun.py turns every LAB_PARAM_* (the lab grid) into a league flag: these are ours, not the league's
        env = {k: v for k, v in os.environ.items() if not k.startswith("LAB_PARAM_")}
        r = subprocess.run(cmd, capture_output=True, text=True, env=env)
        if r.returncode:
            print(r.stdout[-3000:], r.stderr[-3000:])
            return r.returncode
        with open(jl) as f:
            rows += [(suite, json.loads(line)) for line in f if line.strip()]
    score, rank, dnq, gv2, spice, at, paid, cust = [], [], [], [], [], [], [], []
    for _, g in rows:
        n = len(g["rounds"]) or 1
        for i, r in enumerate(g["rounds"]):
            if r.get("winner") == "rusher-1":
                at.append(i / n)
                paid.append(r["price"])
        for h in g["houses"]:
            if h["name"] == "rusher-1":
                score.append(h["score"])
                rank.append(h["rank"])
                dnq.append(1 if h["stores"] == 0 else 0)
                cust.append(h["customers"])
            elif h["name"].startswith("vanilla-gemini-v2-"):
                gv2.append(h["score"])
            elif h["name"] == "spice-1":
                spice.append(h["score"])
    m = {"rush_score": st.mean(score), "rush_rank": st.mean(rank), "rush_vs_gv2": st.mean(score) / st.mean(gv2),
         "rush_dnq": st.mean(dnq), "rush_win_at": st.median(at) if at else 1.0,
         "rush_paid": st.mean(paid) if paid else 0, "rush_cust": st.mean(cust), "spice_score": st.mean(spice),
         "games": len(rows)}
    for suite in a.suites.split(","):
        s = [h["score"] for sname, g in rows if sname == suite for h in g["houses"] if h["name"] == "rusher-1"]
        m[f"rush_score_{suite}"] = st.mean(s)
    for k, v in m.items():
        print(f"LAB_METRIC {k}={v:.4f}" if isinstance(v, float) else f"LAB_METRIC {k}={v}")
    return 0


if __name__ == "__main__":
    sys.exit(main())
