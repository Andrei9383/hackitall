"""Card #77 step (c): how spice prices in zones it shares with a rival kind, vs the same stores in control.

    python3 team/reports/77/follow_trace.py --rooms warrior,creeper --ticks 500 --games 32 --seed 77000

Plays each room and control (gauntlet lineups, finals preset, map visible) with league --trace on the same games,
then prints, per room, for our stores that share a zone with the room's rival (paired with the same store in the
control game): mean price, premium over the zones' sales-weighted average, mean and final rating, units, profit;
and per rival strategy the follow slope: least squares of its price on the zone average 1-3 ticks earlier
(d log p / d log A over ticks 20..T-20 per store, median over stores; 1 = follows the average, 0 = holds a price).
Stdlib only; uses $LAB_CPUS workers.
"""
from __future__ import annotations

import argparse
import json
import os
import statistics
import subprocess
import sys
import tempfile
from pathlib import Path

REPO = Path(__file__).resolve().parents[3]
sys.path.insert(0, str(REPO / "arena"))
import gauntlet  # noqa: E402


def play(exe, room, us, t, games, seed, workers, out):
    path = Path(out) / f"{room}-T{t}.jsonl"
    cmd = [str(exe), "--lineup", gauntlet.lineup(room, us), "--suite", "finals40", "--preset", "finals",
           "--map-visible", "--ticks", str(t), "--games", str(games), "--seed", str(seed), "--workers", str(workers),
           "--trace", "--out", str(path)]
    p = subprocess.run(cmd, cwd=REPO, capture_output=True, text=True)
    if p.returncode != 0:
        raise SystemExit(p.stderr[-2000:])
    return path


def games_of(path):
    with open(path) as f:
        for line in f:
            if line.strip():
                yield json.loads(line)


def store_rows(g, house):
    """Per store of `house`: summary over the game."""
    names = [s["name"] for s in g["mapDef"]["stores"]]
    zones = g["mapDef"]["zones"]
    ix = {n: i for i, n in enumerate(names)}
    hidx = [i for i, h in enumerate(g["houses"]) if h["name"] == house][0]
    tr = g["trace"]
    last = tr[-1]
    res = g["reservation"]
    sr = {s["name"]: s for s in g["houses"][hidx].get("storeResults") or []}
    out = {}
    for si, o in enumerate(last["owner"]):
        if o != hidx:
            continue
        zs = [zi for zi, z in enumerate(zones) if names[si] in z["stores"]]
        rivals = set()
        for zi in zs:
            for n in zones[zi]["stores"]:
                j = ix[n]
                if j != si and last["owner"][j] >= 0:
                    rivals.add(g["houses"][last["owner"][j]]["strategy"])
        ps, prem, rat = [], [], []
        for t in tr:
            rat.append(t["rating"][si])
            p = t["price"][si]
            if t["sold"][si] > 0 and 0 < p < res:
                ps.append(p)
                avgs = [t["zoneAvg"][zi] for zi in zs if t["zoneAvg"][zi] > 0]
                if avgs:
                    prem.append(p / (sum(avgs) / len(avgs)) - 1)
        s = sr.get(names[si], {})
        out[names[si]] = {"rivals": rivals, "price": sum(ps) / max(1, len(ps)), "prem": sum(prem) / max(1, len(prem)),
                          "rating": sum(rat) / max(1, len(rat)), "end": rat[-1] if rat else 0.0,
                          "sold": s.get("sold", 0), "profit": s.get("profit", 0)}
    return out


def follow_slopes(g, skip=20):
    """Per rival store (not ours) in a single zone with a price term: slope of log price on log zone average, lag 1-3."""
    names = [s["name"] for s in g["mapDef"]["stores"]]
    zones = g["mapDef"]["zones"]
    tr = g["trace"]
    res = g["reservation"]
    last = tr[-1]
    out = {}
    for si, o in enumerate(last["owner"]):
        if o < 0:
            continue
        zs = [zi for zi, z in enumerate(zones) if names[si] in z["stores"]]
        if len(zs) != 1:
            continue
        zi = zs[0]
        xs, ys = [], []
        for k in range(skip, len(tr) - skip):
            p = tr[k]["price"][si]
            a = [tr[k - j]["zoneAvg"][zi] for j in (1, 2, 3)]
            if not (0 < p < res) or min(a) <= 0:
                continue
            xs.append(sum(a) / 3)
            ys.append(p)
        if len(xs) < 30:
            continue
        import math
        lx, ly = [math.log(x) for x in xs], [math.log(y) for y in ys]
        mx, my = sum(lx) / len(lx), sum(ly) / len(ly)
        vx = sum((x - mx) ** 2 for x in lx)
        if vx < 1e-4:
            continue
        b = sum((x - mx) * (y - my) for x, y in zip(lx, ly)) / vx
        out.setdefault(g["houses"][o]["strategy"], []).append(b)
    return out


def main():
    ap = argparse.ArgumentParser()
    ap.add_argument("--rooms", default="warrior")
    ap.add_argument("--us", default="spice")
    ap.add_argument("--ticks", type=int, default=500)
    ap.add_argument("--games", type=int, default=16)
    ap.add_argument("--seed", type=int, default=77000)
    argv = sys.argv[1:] + [x for k, v in sorted(os.environ.items()) if k.startswith("LAB_PARAM_")
                           for x in (f"--{k[10:].lower().replace('_', '-')}", v)]
    a = ap.parse_args(argv)
    workers = int(os.environ.get("LAB_CPUS") or 0) or os.cpu_count() or 1
    exe, tmp = gauntlet.build_league()
    out = tempfile.mkdtemp(prefix="c77-")
    us = gauntlet.us_name(a.us)
    ctl = {g["game"]: store_rows(g, us) for g in games_of(play(exe, "control", a.us, a.ticks, a.games, a.seed, workers, out))}
    for room in [r for r in a.rooms.split(",") if r]:
        slopes = {}
        rows = []
        for g in games_of(play(exe, room, a.us, a.ticks, a.games, a.seed, workers, out)):
            for k, v in follow_slopes(g).items():
                slopes.setdefault(k, []).extend(v)
            rr = store_rows(g, us)
            for st, r in rr.items():
                c = ctl.get(g["game"], {}).get(st)
                if c is None:
                    continue
                rows.append((room.split("@")[0] in r["rivals"], r, c))
        print(f"== room {room} T={a.ticks}, {a.games} games from seed {a.seed}")
        for hit in (True, False):
            sel = [(r, c) for h, r, c in rows if h == hit]
            if not sel:
                continue
            n = len(sel)
            f = lambda key, i: sum(x[i][key] for x in sel) / n
            print(f"  stores {'sharing a zone with' if hit else 'not sharing with'} {room}: {n} paired")
            for key in ("price", "prem", "rating", "end", "sold", "profit"):
                print(f"    {key:7s} room {f(key, 0):12.3f}  control {f(key, 1):12.3f}  diff {f(key, 0) - f(key, 1):+12.3f}")
        print("  follow slope d log p / d log A(lag 1-3), median [quartiles] (n stores):")
        for k in sorted(slopes):
            v = sorted(slopes[k])
            q = statistics.quantiles(v, n=4) if len(v) >= 4 else [v[0], statistics.median(v), v[-1]]
            print(f"    {k:20s} {statistics.median(v):+.2f} [{q[0]:+.2f}, {q[2]:+.2f}] ({len(v)})")
        sys.stdout.flush()


if __name__ == "__main__":
    main()
