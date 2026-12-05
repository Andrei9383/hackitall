"""Card #83: paired A/B of two "us" entries on the same league games (any league flags, e.g. --scenarios).

    python3 team/reports/c83/paired_league.py --a spice@bot/params/c83-scalecal.json --b spice \
        --field vanilla-gemini-v2:5+vanilla-opus-v2:5+vanilla-gemini:3+vanilla-opus:2+creeper:1+profitmax:1+scavenger:1+sniper:1 \
        -- --scenarios --games 256 --seed 83000 --preset finals --map-visible

Prints, per game length found in the games (config.playingTicks) and overall: games, total score of A and B,
paired difference of the total with its 95% interval (normal, per-game differences), rank, DNQ, games where A
is below B by more than 25%. Also LAB_METRIC lines (ab_total, ab_total_lo, ab_total_hi).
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

REPO = Path(__file__).resolve().parents[3]
sys.path.insert(0, str(REPO / "arena"))
import toolchain  # noqa: E402

FIELD = "vanilla-gemini-v2:5+vanilla-opus-v2:5+vanilla-gemini:3+vanilla-opus:2+creeper:1+profitmax:1+scavenger:1+sniper:1"


def lab_params() -> list[str]:
    """Lab --grid values as league flags. The lab splits grid values on commas and at the first '=', so a
    game setting is written set=name:value (several joined with '+'): --grid set=demandElasticityK:4."""
    out: list[str] = []
    for k, v in sorted(os.environ.items()):
        if not k.startswith("LAB_PARAM_"):
            continue
        if k == "LAB_PARAM_SET":
            for kv in v.split("+"):
                out += ["--set", kv.replace(":", "=", 1)]
        else:
            out += [f"--{k[10:].lower().replace('_', '-')}", v]
    return out


def absparams(entry: str) -> str:
    name, sep, path = entry.partition("@")
    if sep and not os.path.isabs(path):
        path = str((REPO / path).resolve())
    return name + (sep + path if sep else "")


def play(exe: Path, us: str, field: str, extra: list[str], out: Path) -> dict[int, dict]:
    cmd = [str(exe), "--lineup", f"{absparams(us)}:1+{field}", "--out", str(out)] + extra
    p = subprocess.run(cmd, cwd=REPO, capture_output=True, text=True)
    if p.returncode != 0:
        raise SystemExit(f"league failed ({p.returncode}): {p.stderr[-2000:]}\n{' '.join(cmd)}")
    res = {}
    for line in out.read_text().splitlines():
        g = json.loads(line)
        h = next(h for h in g["houses"] if h["strategy"] == absparams(us))
        res[g["game"]] = dict(score=h["score"], rank=h["rank"], dnq=h["stores"] == 0, ticks=g["config"]["playingTicks"],
                              family=g["map"].rsplit("-", 1)[-1] if g["map"].startswith("scenario-") else "", report=h.get("report") or {})
    return res


def stats(pairs: list[tuple[dict, dict]]) -> str:
    n = len(pairs)
    a = sum(x["score"] for x, _ in pairs)
    b = sum(y["score"] for _, y in pairs)
    d = [x["score"] - y["score"] for x, y in pairs]
    m = sum(d) / n
    sd = math.sqrt(sum((v - m) ** 2 for v in d) / (n - 1)) if n > 1 else 0
    half = 1.96 * sd / math.sqrt(n) if n > 1 else 0
    bm = b / n if b else 1
    tail = sum(1 for x, y in pairs if y["score"] > 0 and (x["score"] - y["score"]) / y["score"] < -0.25)
    ra = sum(x["rank"] for x, _ in pairs) / n
    rb = sum(y["rank"] for _, y in pairs) / n
    da = sum(x["dnq"] for x, _ in pairs)
    db = sum(y["dnq"] for _, y in pairs)
    return (f"{n:5d} {a / n:12,.0f} {b / n:12,.0f} {m / bm:+7.2%} [{(m - half) / bm:+.2%}, {(m + half) / bm:+.2%}] "
            f"{m:+10,.0f}  rank {ra:.2f}/{rb:.2f}  dnq {da}/{db}  <-25% {tail}"), m / bm, (m - half) / bm, (m + half) / bm


def main() -> int:
    ap = argparse.ArgumentParser()
    ap.add_argument("--a", required=True)
    ap.add_argument("--b", required=True)
    ap.add_argument("--field", default=FIELD)
    args, rest = ap.parse_known_args()
    if rest and rest[0] == "--":
        rest = rest[1:]
    rest += lab_params()
    d = toolchain.private_bin_dir()
    exe = toolchain.build_go(REPO / "bot", "./cmd/league", d / "league")
    tmp = Path(os.environ.get("LAB_OUTPUT_DIR") or tempfile.mkdtemp())
    tmp.mkdir(parents=True, exist_ok=True)
    A = play(exe, args.a, args.field, rest, tmp / "a.jsonl")
    B = play(exe, args.b, args.field, rest, tmp / "b.jsonl")
    keys = sorted(set(A) & set(B))
    print(f"paired league: A={args.a} B={args.b}; league {' '.join(rest)}")
    print(f"{'cell':>14} {'games':>5} {'A mean':>12} {'B mean':>12} {'diff':>7} {'95% interval':>20} {'diff/game':>10}")
    groups: dict[str, list] = {}
    for k in keys:
        groups.setdefault(f"T={A[k]['ticks']}", []).append((A[k], B[k]))
        if A[k]["family"]:
            groups.setdefault(A[k]["family"], []).append((A[k], B[k]))
    for g in sorted(groups):
        print(f"{g:>14} " + stats(groups[g])[0])
    line, m, lo, hi = stats([(A[k], B[k]) for k in keys])
    print(f"{'all':>14} " + line)
    for side, R in (("A", A), ("B", B)):
        tot = {}
        for k in keys:
            for f, v in R[k]["report"].items():
                if f.startswith(("nosale", "learn_")):
                    tot[f] = tot.get(f, 0) + v
        print(f"{side} diagnostics per game: " + "  ".join(f"{f}={v / len(keys):.2f}" for f, v in sorted(tot.items())))
    print(f"LAB_METRIC ab_total={m:.4f}\nLAB_METRIC ab_total_lo={lo:.4f}\nLAB_METRIC ab_total_hi={hi:.4f}")
    return 0


if __name__ == "__main__":
    sys.exit(main())
