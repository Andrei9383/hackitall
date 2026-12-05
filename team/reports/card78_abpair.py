"""Paired A/B of spice variants in one fixed lineup (card #78): rooms the gauntlet cannot build, e.g. a mixed
covaliu:2+gta67:2 room. Plays the same games twice (same --seed, --games), once with --us and once with
--baseline in the spice seat, and reports the paired total-score change with a 95% interval over games.

    python3 team/reports/card78_abpair.py --us spice@bot/params/ladder-s0.json --baseline spice \
        --room covaliu:2+gta67:2+vanilla-opus-v2:1 --suite finals40 --ticks 200 --games 64 --seed 78300

The lineup is the gauntlet's: US:1+vanilla-gemini-v2:5+ROOM+vanilla-gemini:3+vanilla-opus:2+creeper:1+profitmax:1
+scavenger:1+sniper:1 (ROOM = 5 houses; control = vanilla-opus-v2:5). Lab grid parameters arrive as LAB_PARAM_*.
"""
from __future__ import annotations

import argparse
import json
import math
import os
import subprocess
import sys
import tempfile
from pathlib import Path

REPO = Path(__file__).resolve().parent.parent.parent


def lineup(us: str, room: str) -> str:
    name, at, path = us.partition("@")
    if at:
        us = f"{name}@{(REPO / path).resolve()}"
    return f"{us}:1+vanilla-gemini-v2:5+{room}+vanilla-gemini:3+vanilla-opus:2+creeper:1+profitmax:1+scavenger:1+sniper:1"


def play(us: str, a, out: Path) -> list[dict]:
    cmd = [sys.executable, str(REPO / "arena/gorun.py"), "league", "--lineup", lineup(us, a.room), "--suite", a.suite,
           "--preset", "finals", "--map-visible", "--ticks", str(a.ticks), "--games", str(a.games), "--seed", str(a.seed),
           "--out", str(out)]
    if a.jitter:
        cmd += ["--jitter", str(a.jitter)]
    if a.clock_skew:
        cmd += ["--clock-skew", str(a.clock_skew)]
    env = {k: v for k, v in os.environ.items() if not k.startswith("LAB_PARAM_")}
    p = subprocess.run(cmd, cwd=REPO, env=env, capture_output=True, text=True)
    if p.returncode != 0:
        sys.stderr.write(p.stdout[-2000:] + p.stderr[-4000:])
        raise SystemExit(f"league failed ({p.returncode})")
    return [json.loads(line) for line in out.read_text().splitlines() if line.strip()]


def seat(game: dict) -> dict:
    hs = [h for h in game["houses"] if h["name"] == "spice-1"]
    if len(hs) != 1:
        raise SystemExit(f"game {game['game']}: {len(hs)} houses named spice-1")
    return hs[0]


def main() -> None:
    ap = argparse.ArgumentParser()
    ap.add_argument("--us", required=True)
    ap.add_argument("--baseline", default="spice")
    ap.add_argument("--room", required=True, help="5 houses, e.g. covaliu:2+gta67:2+vanilla-opus-v2:1")
    ap.add_argument("--suite", default="finals40")
    ap.add_argument("--ticks", type=int, default=200)
    ap.add_argument("--games", type=int, default=64)
    ap.add_argument("--seed", type=int, default=78300)
    ap.add_argument("--jitter", type=int, default=0)
    ap.add_argument("--clock-skew", type=int, default=0)
    env = {k[len("LAB_PARAM_"):].lower().replace("_", "-"): v for k, v in os.environ.items() if k.startswith("LAB_PARAM_")}
    argv = sys.argv[1:] + [x for k, v in env.items() for x in (f"--{k}", v)]
    a = ap.parse_args(argv)
    with tempfile.TemporaryDirectory() as d:
        us = {g["game"]: seat(g) for g in play(a.us, a, Path(d) / "us.jsonl")}
        base = {g["game"]: seat(g) for g in play(a.baseline, a, Path(d) / "base.jsonl")}
    keys = sorted(set(us) & set(base))
    du = [us[k]["score"] - base[k]["score"] for k in keys]
    su, sb = sum(us[k]["score"] for k in keys), sum(base[k]["score"] for k in keys)
    n = len(keys)
    mean = sum(du) / n
    sd = math.sqrt(sum((x - mean) ** 2 for x in du) / max(1, n - 1))
    half = 1.96 * sd / math.sqrt(n) * n / sb
    tot = su / sb - 1
    rank = (sum(us[k]["rank"] for k in keys) / n, sum(base[k]["rank"] for k in keys) / n)
    dnq = (sum(us[k]["stores"] == 0 for k in keys), sum(base[k]["stores"] == 0 for k in keys))
    tail = (sum(us[k]["score"] < 0.75 * base[k]["score"] for k in keys), sum(base[k]["score"] < 0.75 * us[k]["score"] for k in keys))
    one = (sum(us[k]["stores"] == 1 for k in keys), sum(base[k]["stores"] == 1 for k in keys))
    print(f"abpair: us={a.us} baseline={a.baseline} room={a.room} suite {a.suite} T={a.ticks} {n} games from seed {a.seed}"
          f"{f', jitter {a.jitter} skew {a.clock_skew}' if a.jitter or a.clock_skew else ''}")
    print(f"total us {su:,.0f} base {sb:,.0f}: {100 * tot:+.2f}% [{100 * (tot - half):+.2f}%, {100 * (tot + half):+.2f}%]; "
          f"rank {rank[0]:.2f}/{rank[1]:.2f}; DNQ {dnq[0]}/{dnq[1]}; one store {one[0]}/{one[1]}; "
          f"games <-25% vs the other {tail[0]}/{tail[1]}")
    print(f"LAB_METRIC ab_total={tot:.4f}")
    print(f"LAB_METRIC ab_total_lo={tot - half:.4f}")
    print(f"LAB_METRIC ab_total_hi={tot + half:.4f}")


if __name__ == "__main__":
    main()
