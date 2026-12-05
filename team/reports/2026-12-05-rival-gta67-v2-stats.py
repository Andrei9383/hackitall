"""Numbers for the GTA67 v2 report (card #88): paired rooms against one control, several rivals per run.

    python3 team/reports/2026-12-05-rival-gta67-v2-stats.py cells --suite likely --ticks 500 --games 192 --seed 88000 \
        --copies 1 --rivals gta67,gta67-v2-auc,gta67-v2 [--jitter 150 --clock-skew 100] [--field gauntlet|strong]

Field "gauntlet" (arena/gauntlet.py): spice:1 + vanilla-gemini-v2:5 + MID + vanilla-gemini:3 + vanilla-opus:2 + creeper:1
+ profitmax:1 + scavenger:1 + sniper:1, MID = vanilla-opus-v2:5 in control and X:copies + vanilla-opus-v2:(5 - copies)
in the room of X. Field "strong" (card #76's strong league): spice:1 + MID + vanilla-gemini-v3:3 + vanilla-opus-v3:3 +
vanilla-gemini-v2:3 + vanilla-opus-v2:3 + vanilla-gemini:2 + vanilla-opus:2 + sniper:1, MID = vanilla-opus-v2:2 in
control and X:copies + vanilla-opus-v2:(2 - copies) in the room.

Every room plays the same games as control (same --seed and --games: same maps, seating, seeds; only the lineup
changes). Per room: spice's TOTAL-score change sum(room) / sum(control) - 1 with a 95 % interval over games
(gauntlet.total_interval), DNQ games, games below -25 %, mean rank, what spice paid for its stores and their customers
(room vs control), the rival's own score and rank against the vanilla-opus-v2 seats it replaces, and the rival's
auction counters (final shots, ms left at the final shot, refused bids, market-cap binds). Stdlib only.
"""
from __future__ import annotations

import argparse
import json
import os
import subprocess
import sys
from pathlib import Path

sys.path.insert(0, str(Path(__file__).resolve().parents[2] / "arena"))
import gauntlet as G  # noqa: E402

FILLER = "vanilla-opus-v2"


def lineup(field: str, rival: str | None, copies: int) -> str:
    if field == "strong":
        mid = f"{FILLER}:2" if rival is None else (f"{rival}:{copies}" + (f"+{FILLER}:{2 - copies}" if copies < 2 else ""))
        return (f"spice:1+{mid}+vanilla-gemini-v3:3+vanilla-opus-v3:3+vanilla-gemini-v2:3+vanilla-opus-v2:3"
                f"+vanilla-gemini:2+vanilla-opus:2+sniper:1")
    mid = f"{FILLER}:5" if rival is None else f"{rival}:{copies}+{FILLER}:{5 - copies}"
    return (f"spice:1+vanilla-gemini-v2:5+{mid}+vanilla-gemini:3+vanilla-opus:2+creeper:1+profitmax:1"
            f"+scavenger:1+sniper:1")


def absolute(entry: str) -> str:
    name, at, path = entry.partition("@")
    if not at:
        return entry
    p = Path(path)
    return f"{name}@{p if p.is_absolute() else (G.REPO / p).resolve()}"


def games(path: Path) -> dict[int, dict]:
    out = {}
    with open(path) as f:
        for line in f:
            if line.strip():
                g = json.loads(line)
                out[g["game"]] = g
    return out


def spice(g: dict) -> dict:
    return G.find_us(g, "spice-1")


def mean(xs):
    return sum(xs) / len(xs) if xs else float("nan")


def cells(a) -> int:
    t = int(a.ticks or os.environ.get("LAB_PARAM_TICKS") or 500)
    out = Path(a.out or os.environ.get("LAB_OUTPUT_DIR") or "gta67v2-out") / "cells"
    out.mkdir(parents=True, exist_ok=True)
    exe = Path(a.league_bin) if a.league_bin else G.build_league()[0]
    workers = str(int(os.environ.get("LAB_CPUS") or 0) or os.cpu_count() or 1)
    rivals = [absolute(r.strip()) for r in a.rivals.split(",") if r.strip()]

    def play(lu: str, path: Path) -> None:
        cmd = [str(exe), "--lineup", lu, "--suite", a.suite, "--preset", "finals", "--map-visible", "--ticks", str(t),
               "--games", str(a.games), "--seed", str(a.seed), "--workers", workers, "--out", str(path)]
        if a.jitter:
            cmd += ["--jitter", str(a.jitter)]
        if a.clock_skew:
            cmd += ["--clock-skew", str(a.clock_skew)]
        p = subprocess.run(cmd, cwd=G.REPO, capture_output=True, text=True)
        if p.returncode != 0:
            raise SystemExit(f"league failed ({p.returncode}): {p.stderr[-2000:]}\n{' '.join(cmd)}")

    net = f"jitter {a.jitter or 'preset'} skew {a.clock_skew or 'preset'}"
    print(f"field={a.field} suite={a.suite} T={t} games={a.games} seed={a.seed} copies={a.copies} {net}")
    print(f"control: {lineup(a.field, None, a.copies)}")
    ctl_path = out / f"control-T{t}.jsonl"
    play(lineup(a.field, None, a.copies), ctl_path)
    ctl = games(ctl_path)
    cs = [spice(g) for g in ctl.values()]
    print(f"control: spice mean {mean([h['score'] for h in cs]):,.0f}, rank {mean([h['rank'] for h in cs]):.2f}, "
          f"DNQ {sum(1 for h in cs if h.get('stores', 0) == 0)}, paid {mean([h['telemetry']['auctionSpend'] for h in cs]):,.0f}, "
          f"customers {mean([h['customers'] for h in cs]):.0f}\n")
    tag = f"{a.suite}_c{a.copies}_t{t}" + ("_jit" if a.jitter else "")
    for rv in rivals:
        name = rv.split("@")[0]
        label = name + ("@" + Path(rv.split("@")[1]).stem if "@" in rv else "")
        lu = lineup(a.field, rv, a.copies)
        path = out / f"{label.replace('@', '_')}-T{t}.jsonl"
        play(lu, path)
        room = games(path)
        ks = sorted(ctl.keys() & room.keys())
        pairs = [(spice(room[k])["score"], spice(ctl[k])["score"]) for k in ks]
        tot, lo, hi = G.total_interval(pairs)
        ch = [(r - c) / c for r, c in pairs if c > 0]
        rs = [spice(room[k]) for k in ks]
        dnq = sum(1 for h in rs if h.get("stores", 0) == 0)
        tail = sum(1 for x in ch if x < G.TAIL)
        rank_c = mean([spice(ctl[k])["rank"] for k in ks])
        rank_r = mean([h["rank"] for h in rs])
        paid_c = mean([spice(ctl[k])["telemetry"]["auctionSpend"] for k in ks])
        paid_r = mean([h["telemetry"]["auctionSpend"] for h in rs])
        cust_c = mean([spice(ctl[k])["customers"] for k in ks])
        cust_r = mean([h["customers"] for h in rs])
        # the rival's houses vs the vanilla-opus-v2 seats they replace in control
        rsc, rrk, osc, ork, rep = [], [], [], [], {}
        for k in ks:
            hs = [h for h in room[k]["houses"] if h["strategy"].split("@")[0] == name and h["name"] != "spice-1"]
            rsc += [h["score"] for h in hs]
            rrk += [h["rank"] for h in hs]
            op = sorted((h for h in ctl[k]["houses"] if h["strategy"] == FILLER), key=lambda h: h["name"])[:len(hs)]
            osc += [h["score"] for h in op]
            ork += [h["rank"] for h in op]
            for h in hs:
                for kk, v in (h.get("report") or {}).items():
                    rep[kk] = rep.get(kk, 0.0) + v
        nh = max(1, len(rsc))
        shots = rep.get("last_shots", 0.0)
        lo_s = "" if lo is None else f" [{100 * lo:+.1f}, {100 * hi:+.1f}]"
        print(f"{label}: TOTAL {100 * tot:+.1f}%{lo_s} n={len(ks)} | DNQ {dnq} | <-25% {tail} | rank {rank_c:.2f}>{rank_r:.2f}"
              f" | spice paid {paid_r:,.0f} vs {paid_c:,.0f}, customers {cust_r:.0f} vs {cust_c:.0f}")
        print(f"    rival score {mean(rsc):,.0f} (rank {mean(rrk):.1f}) vs replaced {FILLER} {mean(osc):,.0f} "
              f"(rank {mean(ork):.1f}); per house: bids {rep.get('bids', 0) / nh:.1f}, refused "
              f"{rep.get('bids_refused', 0) / nh:.1f}, final shots {shots / nh:.2f} at {rep.get('last_shot_left_ms', 0) / max(1, shots):.0f}"
              f" ms left, rtt {rep.get('rtt_ms', 0) / nh:.0f} ms, market cap binds {rep.get('market_cap_binds', 0) / nh:.1f},"
              f" rival-cash binds {rep.get('rival_cap_binds', 0) / nh:.1f}")
        worst = sorted(((r - c) / c, k) for (r, c), k in zip(pairs, ks) if c > 0)[:2]
        for d, k in worst:
            cause, detail = G.classify(G.record(ctl[k], "spice-1"), G.record(room[k], "spice-1"))
            print(f"    worst g{k} {room[k].get('map', '')}: {100 * d:+.0f}%; {cause}: {detail}")
        key = f"{label.replace('@', '_').replace('-', '_')}_{tag}"
        print(f"LAB_METRIC total_{key}={tot:.4f}")
        if lo is not None:
            print(f"LAB_METRIC lo_{key}={lo:.4f}")
            print(f"LAB_METRIC hi_{key}={hi:.4f}")
        print(f"LAB_METRIC dnq_{key}={dnq}")
    return 0


def main() -> int:
    ap = argparse.ArgumentParser(description=__doc__.split("\n")[0])
    sub = ap.add_subparsers(dest="cmd", required=True)
    c = sub.add_parser("cells")
    c.add_argument("--rivals", default="gta67,gta67-v2-auc,gta67-v2")
    c.add_argument("--copies", type=int, default=1)
    c.add_argument("--field", default="gauntlet", choices=["gauntlet", "strong"])
    c.add_argument("--suite", default="finals40")
    c.add_argument("--ticks", type=int, default=0, help="default $LAB_PARAM_TICKS, else 500")
    c.add_argument("--games", type=int, default=96)
    c.add_argument("--seed", type=int, default=88000)
    c.add_argument("--jitter", type=int, default=0)
    c.add_argument("--clock-skew", type=int, default=0)
    c.add_argument("--out")
    c.add_argument("--league-bin")
    argv = sys.argv[1:]
    # on the lab every --grid parameter arrives as LAB_PARAM_<NAME> (ticks is read above)
    known = {"SUITE", "COPIES", "FIELD", "GAMES", "SEED", "JITTER", "CLOCK_SKEW", "RIVALS"}  # others (job=...) are labels
    argv += [x for k, v in sorted(os.environ.items()) if k.startswith("LAB_PARAM_") and k[10:] in known
             for x in (f"--{k[10:].lower().replace('_', '-')}", v)]
    a = ap.parse_args(argv)
    return {"cells": cells}[a.cmd](a)


if __name__ == "__main__":
    sys.exit(main())
