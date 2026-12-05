"""Noise floor, minimum detectable effect and paired TOTAL-score diffs from abdump.py lines (card #81).

    python3 team/reports/noise/analyze.py LOG [LOG ...]          # logs of gauntlet --baseline runs (lab logs <run>)

For every (T, room): n paired games, total diff = sum(us - base) / sum(base) with a 95 % interval (Student t on the
per-game differences, denominator fixed), sigma_rel = sd(us - base) / mean(base), and the minimum detectable
effect MDE(n) = 2.80 x sigma_rel / sqrt(n) (80 % power, 5 % two-sided; n = 7.85 (sigma/delta)^2).
Pooled per T: the rooms share games (same map, seating, seeds), so the unit is the game: D_g = sum over rooms of
(us - base); sigma_pool = sd(D_g) / mean over games of sum over rooms of base. "indep" is what the MDE would be
if the R rooms were independent games (sigma_rel averaged / sqrt(R)); deff = (sigma_pool / indep-sigma)^2.
Stdlib only.
"""
from __future__ import annotations

import math
import re
import sys
from collections import defaultdict

T95 = {1: 12.706, 2: 4.303, 3: 3.182, 4: 2.776, 5: 2.571, 6: 2.447, 7: 2.365, 8: 2.306, 9: 2.262, 10: 2.228,
       12: 2.179, 15: 2.131, 20: 2.086, 25: 2.060, 30: 2.042, 40: 2.021, 60: 2.000, 120: 1.980}
NS = [16, 32, 64, 96, 128]


def t95(df: int) -> float:
    return T95[max(k for k in T95 if k <= df)] if df <= 120 else 1.960


def sd(xs):
    m = sum(xs) / len(xs)
    return math.sqrt(sum((x - m) ** 2 for x in xs) / (len(xs) - 1))


def load(paths):
    """{(T, room): {"us": [(score, rank, stores)], "base": [...]}}"""
    cells = defaultdict(dict)
    for p in paths:
        for line in open(p, errors="replace"):
            m = re.search(r"\bPG (us|base) (\S+) (\d+) (\d+) (\S+)", line)
            if not m:
                continue
            arm, room, t = m.group(1), m.group(2), int(m.group(3))
            games = [tuple(int(v) for v in c.split(":")) for c in m.group(5).split(",")]
            cells[(t, room)][arm] = games
    return cells


def cell_stats(us, base):
    n = min(len(us), len(base))
    d = [us[i][0] - base[i][0] for i in range(n)]
    b = sum(x[0] for x in base[:n]) / n
    md = sum(d) / n
    s = sd(d) if n > 1 else 0.0
    h = t95(n - 1) * s / math.sqrt(n) if n > 1 else 0.0
    return {"n": n, "diff": md / b, "lo": (md - h) / b, "hi": (md + h) / b, "sig": s / b, "base": b,
            "us_rank": sum(x[1] for x in us[:n]) / n, "base_rank": sum(x[1] for x in base[:n]) / n,
            "us_dnq": sum(1 for x in us[:n] if x[2] == 0), "base_dnq": sum(1 for x in base[:n] if x[2] == 0),
            "us_1": sum(1 for x in us[:n] if x[2] == 1), "base_1": sum(1 for x in base[:n] if x[2] == 1),
            "same": sum(1 for x in d if x == 0)}


def pooled(cells, t, rooms):
    n = min(min(len(cells[(t, r)]["us"]), len(cells[(t, r)]["base"])) for r in rooms)
    D = [sum(cells[(t, r)]["us"][g][0] - cells[(t, r)]["base"][g][0] for r in rooms) for g in range(n)]
    B = sum(cells[(t, r)]["base"][g][0] for r in rooms for g in range(n)) / n
    md, s = sum(D) / n, sd(D)
    h = t95(n - 1) * s / math.sqrt(n)
    sig_rooms = [cell_stats(cells[(t, r)]["us"], cells[(t, r)]["base"])["sig"] for r in rooms]
    indep = math.sqrt(sum(x * x for x in sig_rooms) / len(rooms)) / math.sqrt(len(rooms))
    sig = s / B
    return {"n": n, "R": len(rooms), "diff": md / B, "lo": (md - h) / B, "hi": (md + h) / B, "sig": sig,
            "indep": indep, "deff": (sig / indep) ** 2 if indep else float("nan"),
            "pos": sum(1 for r in rooms if cell_stats(cells[(t, r)]["us"], cells[(t, r)]["base"])["diff"] > 0),
            "excl0": sum(1 for r in rooms if (lambda c: c["lo"] > 0 or c["hi"] < 0)(
                cell_stats(cells[(t, r)]["us"], cells[(t, r)]["base"])))}


def mde(sig, n):
    return 2.80 * sig / math.sqrt(n)


def pc(x):
    return f"{100 * x:+.1f}%"


def main(paths):
    cells = load(paths)
    cells = {k: v for k, v in cells.items() if "us" in v and "base" in v}
    ts = sorted({t for t, _ in cells})
    print("| T | room | n | total diff | 95% CI | sigma_rel | MDE n=32 | rank us/base | 1-store us/base | DNQ us/base | identical |")
    print("|---|---|---|---|---|---|---|---|---|---|---|")
    for t in ts:
        rooms = sorted(r for tt, r in cells if tt == t)
        rooms = [r for r in rooms if r == "control"] + [r for r in rooms if r != "control"]
        for r in rooms:
            c = cell_stats(cells[(t, r)]["us"], cells[(t, r)]["base"])
            print(f"| {t} | {r} | {c['n']} | {pc(c['diff'])} | [{pc(c['lo'])}, {pc(c['hi'])}] | {100 * c['sig']:.1f}% | "
                  f"{100 * mde(c['sig'], 32):.1f}% | {c['us_rank']:.2f}/{c['base_rank']:.2f} | {c['us_1']}/{c['base_1']} | "
                  f"{c['us_dnq']}/{c['base_dnq']} | {c['same']} |")
    print()
    print("| T | rooms | games | pooled total diff | 95% CI | rooms > 0 | rooms CI excl. 0 | sigma_room (median) | sigma_pool | indep | deff | "
          + " | ".join(f"MDE room n={n}" for n in NS) + " | " + " | ".join(f"MDE pool n={n}" for n in NS) + " |")
    print("|" + "---|" * (12 + 2 * len(NS)))
    for t in ts:
        rooms = sorted(r for tt, r in cells if tt == t)
        p = pooled(cells, t, rooms)
        sigs = sorted(cell_stats(cells[(t, r)]["us"], cells[(t, r)]["base"])["sig"] for r in rooms)
        med = sigs[len(sigs) // 2]
        print(f"| {t} | {p['R']} | {p['n']} | {pc(p['diff'])} | [{pc(p['lo'])}, {pc(p['hi'])}] | {p['pos']}/{p['R']} | {p['excl0']}/{p['R']} | "
              f"{100 * med:.1f}% | {100 * p['sig']:.1f}% | {100 * p['indep']:.1f}% | {p['deff']:.1f} | "
              + " | ".join(f"{100 * mde(med, n):.1f}%" for n in NS) + " | "
              + " | ".join(f"{100 * mde(p['sig'], n):.1f}%" for n in NS) + " |")


if __name__ == "__main__":
    main(sys.argv[1:])
