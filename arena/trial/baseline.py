"""Baseline of one strategy in a finals room on a map suite (card #128), with 95 % intervals and field statistics.

    python3 arena/trial/baseline.py --mix mixed --suite trial --games 128 --seed 128000
    python3 arena/trial/baseline.py --mix diverse --suite trial --us spice@bot/params/x.json

Plays bot/cmd/league (built by arena/gorun.py) at the finals settings: --preset finals (SEQUENTIAL, 10 s rounds,
2 s ticks, game length hidden), --ticks 500, --map-visible, US + the 19 houses of the mix. --mix diverse uses
league --room diverse-finals40 (a Sunday-like field drawn per game) on --suite instead of its own maps.
Same --seed = same seats, latencies and strategy seeds whatever the suite: suites can be compared game by game.

Prints, for us: mean score, vs_best (our score / best other house's) with a 95 % interval over games, rank, win %,
DNQ %, stores, auction spend, per map. For the field (sim fidelity vs the real trial games): best / 3rd / median
score, the winner's revenue, price paid per store sold (mean, max), unsold stores. Then one TRIALGAME {json} line
per game (for pooled or paired analyses across runs) and LAB_METRIC lines.

MIXES are bot/cmd/tune/rooms.go finalsRooms' opponent mixes (c0e26a2): keep them in step.
"""
from __future__ import annotations

import argparse
import json
import math
import os
import statistics as st
import subprocess
import sys
import tempfile
from collections import defaultdict
from pathlib import Path

REPO = Path(__file__).resolve().parent.parent.parent

MIXES = {
    "mixed": "vanilla-gemini-v3:2+vanilla-gemini-v2:2+vanilla-opus-v3:2+vanilla-opus-v2:2+vanilla-gemini:1+vanilla-opus:1+"
             "sniper:1+whale:1+dumper:1+follower:1+halfres:1+bargain:1+flipper:1+filler:1+ref:1",
    "strong": "vanilla-gemini-v3:4+vanilla-gemini-v2:4+vanilla-opus-v3:4+vanilla-opus-v2:4+vanilla-gemini:2+vanilla-opus:1",
    "shark": "whale:5+sniper:5+filler:5+vanilla-gemini:4",
    "covaliu": "covaliu:2+covaliu-open2:1+covaliu-hard:1+vanilla-gemini-v3:3+vanilla-gemini-v2:3+vanilla-opus-v3:3+"
               "vanilla-opus-v2:3+vanilla-gemini:2+vanilla-opus:1",
    "adversarial": "kamikaze:2+blitz:2+pebble:2+cornerer:2+unpriced:2+vanilla-gemini-v2:5+vanilla-opus-v2:4",
    "selfplay": "spice:19",
    "gta67": "gta67:2+vanilla-gemini-v3:4+vanilla-gemini-v2:3+vanilla-opus-v3:4+vanilla-opus-v2:3+vanilla-gemini:2+vanilla-opus:1",
    "rusher": "rusher:2+vanilla-gemini-v3:4+vanilla-gemini-v2:3+vanilla-opus-v3:4+vanilla-opus-v2:3+vanilla-gemini:2+vanilla-opus:1",
    "ra7van": "ra7van-v2:2+vanilla-gemini-v3:4+vanilla-gemini-v2:3+vanilla-opus-v3:4+vanilla-opus-v2:3+vanilla-gemini:2+vanilla-opus:1",
}

T95 = {1: 12.71, 2: 4.30, 3: 3.18, 4: 2.78, 5: 2.57, 6: 2.45, 7: 2.36, 8: 2.31, 9: 2.26, 10: 2.23, 15: 2.13, 20: 2.09,
       30: 2.04, 60: 2.00}


def ci(xs: list[float]) -> tuple[float, float]:
    """Mean and the half-width of its 95 % interval (Student t)."""
    n = len(xs)
    if n < 2:
        return (xs[0] if xs else float("nan")), float("nan")
    df = n - 1
    t = next((v for k, v in sorted(T95.items()) if df <= k), 1.96)
    return st.mean(xs), t * st.stdev(xs) / math.sqrt(n)


def main() -> int:
    ap = argparse.ArgumentParser(description=__doc__, formatter_class=argparse.RawDescriptionHelpFormatter)
    ap.add_argument("--mix", required=True, help="|".join(list(MIXES) + ["diverse"]) + "|trialfield-<room> (bot/maps/trialrooms.go)")
    ap.add_argument("--suite", required=True, help="league --suite: trial, finals40, triallike, trial-edge, …; room = a trialfield room's maps")
    ap.add_argument("--us", default="spice", help="our lineup entry (strategy[@params.json])")
    ap.add_argument("--games", type=int, default=128)
    ap.add_argument("--seed", type=int, default=128000)
    ap.add_argument("--ticks", type=int, default=500)
    ap.add_argument("--extra", default="", help="more league flags, space-separated")
    a = ap.parse_args()

    out = Path(tempfile.mkdtemp(prefix="trial-baseline-")) / "games.jsonl"
    args = [sys.executable, str(REPO / "arena" / "gorun.py"), "league", "--games", str(a.games),
            "--seed", str(a.seed), "--ticks", str(a.ticks), "--out", str(out)]
    if a.suite != "room":  # "room": a trialfield room's own maps
        args += ["--suite", a.suite]
    if a.mix.startswith("trialfield-"):  # card #131: the room sets its field and settings (no --preset)
        args += ["--room", a.mix, "--lineup", a.us]
    elif a.mix == "diverse":
        args += ["--preset", "finals", "--map-visible", "--room", "diverse-finals40", "--lineup", a.us]
    else:
        args += ["--preset", "finals", "--map-visible", "--lineup", a.us + ":1+" + MIXES[a.mix]]
    args += a.extra.split()
    # gorun turns every LAB_PARAM_* (this run's --grid) into a league flag: ours are not league flags.
    env = {k: v for k, v in os.environ.items() if not k.startswith("LAB_PARAM_") or k == "LAB_PARAM_GOGC"}
    r = subprocess.run(args, cwd=REPO, stdout=subprocess.PIPE, stderr=subprocess.STDOUT, text=True, env=env)
    if r.returncode != 0:
        print(r.stdout[-4000:])
        return r.returncode
    us_strategy = a.us.split("@")[0]
    us_name = us_strategy + "-1"

    rows = []
    for line in out.read_text().splitlines():
        g = json.loads(line)
        hs = sorted(g["houses"], key=lambda h: -h["score"])
        us = next(h for h in g["houses"] if h["name"] == us_name)
        others = [h for h in hs if h is not us]
        paid = [rd.get("price", 0) for rd in g.get("rounds", []) if rd.get("winner")]
        unsold = sum(1 for rd in g.get("rounds", []) if not rd.get("winner"))
        rows.append({
            "game": g["game"], "seed": g["seed"], "map": g["map"], "us": us["score"], "best": others[0]["score"],
            "vs_best": us["score"] / max(1, others[0]["score"]), "rank": 1 + sum(1 for h in others if h["score"] > us["score"]),
            "stores": us["stores"], "dnq": us["stores"] == 0, "auction": us.get("telemetry", {}).get("auctionSpend", 0),
            "rev": us["revenue"], "houses": len(hs), "top1": hs[0]["score"], "top3": hs[min(2, len(hs) - 1)]["score"],
            "median": st.median(h["score"] for h in hs), "top1_rev": hs[0]["revenue"],
            "paid_mean": st.mean(paid) if paid else 0, "paid_max": max(paid) if paid else 0, "unsold": unsold,
        })
    if not rows:
        print("no games")
        return 1

    def summary(rs: list[dict]) -> str:
        vb, vbh = ci([x["vs_best"] for x in rs])
        rk, rkh = ci([x["rank"] for x in rs])
        sc, sch = ci([x["us"] for x in rs])
        return (f"{len(rs):4d} {sc:10.0f} ±{sch:8.0f}  {vb:6.3f} ±{vbh:5.3f}  {rk:5.2f} ±{rkh:4.2f}  "
                f"{100 * st.mean(x['rank'] == 1 for x in rs):5.1f} {100 * st.mean(x['dnq'] for x in rs):5.1f} "
                f"{st.mean(x['stores'] for x in rs):5.2f} {st.mean(x['auction'] for x in rs):8.0f}")

    extra = f" extra={'_'.join(a.extra.split())}" if a.extra.strip() else ""
    print(f"us={a.us} mix={a.mix} suite={a.suite} games={len(rows)} seed={a.seed} ticks={a.ticks}{extra}")
    print("map                     n      score      ±95%   vs_best  ±95%   rank  ±95%   win%  dnq% stores  auction")
    by = defaultdict(list)
    for x in rows:
        by[x["map"]].append(x)
    for m in sorted(by):
        print(f"{m:20s} {summary(by[m])}")
    print(f"{'ALL':20s} {summary(rows)}")
    print("\nfield (sim fidelity)        top1     top3   median  top1 revenue  paid/store  paid max  unsold")
    for m in sorted(by) + ["ALL"]:
        rs = rows if m == "ALL" else by[m]
        print(f"{m:24s} {st.mean(x['top1'] for x in rs):8.0f} {st.mean(x['top3'] for x in rs):8.0f} "
              f"{st.mean(x['median'] for x in rs):8.0f} {st.mean(x['top1_rev'] for x in rs):13.0f} "
              f"{st.mean(x['paid_mean'] for x in rs):11.0f} {st.mean(x['paid_max'] for x in rs):9.0f} "
              f"{st.mean(x['unsold'] for x in rs):7.2f}")
    print()
    for x in rows:
        print("TRIALGAME " + json.dumps({k: (round(v, 4) if isinstance(v, float) else v) for k, v in x.items()},
                                        separators=(",", ":")))
    vb, vbh = ci([x["vs_best"] for x in rows])
    print(f"LAB_METRIC vs_best={vb:.4f}\nLAB_METRIC vs_best_ci={vbh:.4f}")
    print(f"LAB_METRIC rank={st.mean(x['rank'] for x in rows):.3f}")
    print(f"LAB_METRIC win_rate={st.mean(x['rank'] == 1 for x in rows):.4f}")
    print(f"LAB_METRIC dnq_rate={st.mean(x['dnq'] for x in rows):.4f}")
    print(f"LAB_METRIC net_worth={st.mean(x['us'] for x in rows):.0f}")
    return 0


if __name__ == "__main__":
    sys.exit(main())
