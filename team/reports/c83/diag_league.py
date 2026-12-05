"""Card #83: demand-learning diagnostics of spice over league games (counts, estimate errors vs the truth).

    python3 team/reports/c83/diag_league.py -- --scenarios --games 256 --seed 83000 --preset finals --map-visible

Plays `--us` (default spice) + the gauntlet control field and prints, per cell (game length, scenario family,
and k / demandPerCustomer bands): selling ticks, share censored (shelf ran dry), floor raises, no-sale ticks and
NoSaleRescue fires per game, games with a rescue, the longest no-sale streak, and the final demand-per-customer
and reservation-price errors against the game's true settings (R = k x average listed supplier price).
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
sys.path.insert(0, str(REPO / "arena"))
sys.path.insert(0, str(Path(__file__).resolve().parent))
import toolchain  # noqa: E402
from paired_league import FIELD, absparams  # noqa: E402


def cells(g: dict) -> list[str]:
    cfg = g["config"]
    out = [f"T={cfg['playingTicks']}"]
    if g["map"].startswith("scenario-"):
        out.append("fam=" + g["map"].rsplit("-", 1)[-1])
    k, d = cfg["demandElasticityK"], cfg["demandPerCustomer"]
    out.append("k=3" if k == 3 else ("k<3" if k < 3 else "k>3"))
    out.append("dpc=1.5" if d == 1.5 else ("dpc<1.5" if d < 1.5 else "dpc>1.5"))
    return out


def line(name: str, rs: list[tuple[dict, dict]]) -> str:
    n = len(rs)
    s = lambda f: sum(r.get(f, 0) for _, r in rs)  # noqa: E731
    sell = max(1, s("learn_selling_ticks"))
    ed = [r.get("dpc", 0) / g["config"]["demandPerCustomer"] - 1 for g, r in rs]
    er = [r.get("reservation", 0) / (g["config"]["demandElasticityK"] * g["wholesale"]) - 1 for g, r in rs]
    return (f"{name:>10} {n:5d} {s('learn_selling_ticks') / n:8.0f} {s('learn_censored_ticks') / sell:7.1%} "
            f"{s('learn_floor_raises') / n:6.2f} {s('nosale_ticks') / n:7.2f} {s('nosale_rescues') / n:7.2f} "
            f"{sum(1 for _, r in rs if r.get('nosale_rescues', 0) > 0):5d} "
            f"{max(r.get('nosale_max_streak', 0) for _, r in rs):5.0f} "
            f"{sum(1 for _, r in rs if r.get('nosale_max_streak', 0) >= 10):5d} "
            f"{st.median(ed):+7.1%} {max(map(abs, ed)):6.1%} {st.median(er):+7.1%} {max(map(abs, er)):6.1%} "
            f"{s('calibrated') / n:5.2f}")


def main() -> int:
    ap = argparse.ArgumentParser()
    ap.add_argument("--us", default="spice")
    ap.add_argument("--field", default=FIELD)
    args, rest = ap.parse_known_args()
    if rest and rest[0] == "--":
        rest = rest[1:]
    rest += [x for k, v in sorted(os.environ.items()) if k.startswith("LAB_PARAM_")
             for x in (f"--{k[10:].lower().replace('_', '-')}", v)]
    d = toolchain.private_bin_dir()
    exe = toolchain.build_go(REPO / "bot", "./cmd/league", d / "league")
    tmp = Path(os.environ.get("LAB_OUTPUT_DIR") or tempfile.mkdtemp())
    tmp.mkdir(parents=True, exist_ok=True)
    out = tmp / "diag.jsonl"
    us = absparams(args.us)
    cmd = [str(exe), "--lineup", f"{us}:1+{args.field}", "--out", str(out)] + rest
    p = subprocess.run(cmd, cwd=REPO, capture_output=True, text=True)
    if p.returncode != 0:
        raise SystemExit(f"league failed: {p.stderr[-2000:]}")
    groups: dict[str, list] = {}
    allr = []
    for ln in out.read_text().splitlines():
        g = json.loads(ln)
        h = next(h for h in g["houses"] if h["strategy"] == us)
        r = h.get("report") or {}
        if not r.get("stores"):
            continue
        allr.append((g, r))
        for c in cells(g):
            groups.setdefault(c, []).append((g, r))
    print(f"diag: us={args.us}; league {' '.join(rest)}  (games with >= 1 store)")
    print(f"{'cell':>10} {'games':>5} {'sell/g':>8} {'cens%':>7} {'floor':>6} {'nos/g':>7} {'resc/g':>7} "
          f"{'g_res':>5} {'maxst':>5} {'st>=10':>5} {'dpc_med':>7} {'|max|':>6} {'R_med':>7} {'|max|':>6} {'calib':>5}")
    for c in sorted(groups):
        print(line(c, groups[c]))
    print(line("all", allr))
    s = lambda f: sum(r.get(f, 0) for _, r in allr)  # noqa: E731
    print(f"LAB_METRIC nosale_ticks_per_game={s('nosale_ticks') / max(1, len(allr)):.3f}")
    print(f"LAB_METRIC nosale_rescues_per_game={s('nosale_rescues') / max(1, len(allr)):.3f}")
    print(f"LAB_METRIC censored_share={s('learn_censored_ticks') / max(1, s('learn_selling_ticks')):.4f}")
    return 0


if __name__ == "__main__":
    sys.exit(main())
