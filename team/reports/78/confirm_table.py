"""Card #78: per-T tables of a paired A/B from gauntlet runs whose logs carry abdump's PG lines.

    python3 team/reports/78/confirm_table.py [--rows] RUN [RUN ...]      (ranges like 6274-6289 work)

Reads `lab logs <run>`, keeps the PG lines (team/reports/noise/abdump.py: per room file, per game score:rank:stores)
and prints, per suite and T (never pooled over T), one markdown table: per room and for all rooms together, the
total change (sum us / sum base - 1, 95 % interval over games of the paired per-game difference), mean rank,
DNQ games (0 stores), one-store games and tail games (below 0.75 x the baseline's control score of the same game),
us/base. --rows: one table per suite and room set instead, one row per T (T=500 first). Stdlib only.
"""
from __future__ import annotations

import math
import re
import subprocess
import sys
from collections import defaultdict


def run_ids(args):
    out = []
    for a in args:
        lo, _, hi = a.partition("-")
        out += list(range(int(lo), int(hi or lo) + 1))
    return out


def parse(rid):
    txt = subprocess.run(["lab", "logs", str(rid)], capture_output=True, text=True).stdout
    m = re.search(r"gauntlet: us=(\S+) .*? (\d+) games from seed (\d+), suite (\S+?),", txt)
    if not m:
        return None
    pg = {}
    for arm, room, t, n, cells in re.findall(r"^PG (us|base) (\S+) (\d+) (\d+) (\S+)$", txt, re.M):
        pg[(arm, room)] = [tuple(int(x) for x in c.split(":")) for c in cells.split(",")]
        T = int(t)
    if not pg:
        return None
    return {"run": rid, "us": m.group(1), "seed": int(m.group(3)), "suite": m.group(4), "T": T, "pg": pg}


def total(us, base):
    d = [u - b for u, b in zip(us, base)]
    n = len(d)
    sb = sum(base)
    mean = sum(d) / n
    sd = math.sqrt(sum((x - mean) ** 2 for x in d) / (n - 1)) if n > 1 else 0.0
    half = 1.96 * sd * n / math.sqrt(n) / sb
    t = sum(d) / sb
    return 100 * t, 100 * (t - half), 100 * (t + half)


def cells(r):
    """Per room (total, lo, hi) and the all-rooms row: total, interval, rank, DNQ, one-store, tails (us, base)."""
    pg = r["pg"]
    rooms = ["control"] + sorted(k[1] for k in pg if k[0] == "us" and k[1] != "control")
    ctrl = [s for s, _, _ in pg[("base", "control")]]
    n = len(ctrl)
    per, su_all, sb_all = {}, [0] * n, [0] * n
    c = defaultdict(lambda: [0.0, 0.0])
    for room in rooms:
        u, b = pg[("us", room)], pg[("base", room)]
        su, sb = [x[0] for x in u], [x[0] for x in b]
        su_all = [a + x for a, x in zip(su_all, su)]
        sb_all = [a + x for a, x in zip(sb_all, sb)]
        per[room] = total(su, sb)
        for i, arm in enumerate((u, b)):
            c["rank"][i] += sum(x[1] for x in arm) / n / len(rooms)
            c["dnq"][i] += sum(1 for x in arm if x[2] == 0)
            c["one"][i] += sum(1 for x in arm if x[2] == 1)
            c["tail"][i] += sum(1 for x, k in zip(arm, ctrl) if x[0] < 0.75 * k)
    return rooms, per, total(su_all, sb_all), c, n


def rows(rs):
    groups = defaultdict(list)
    for r in rs:
        rooms = tuple(cells(r)[0])
        groups[(r["suite"], rooms, r["us"])].append(r)
    for (suite, rooms, us), group in groups.items():
        _, _, _, _, n = cells(group[0])
        print(f"\n#### {suite}: {', '.join(rooms)}; {n} games per room, us={us}\n")
        print("| T | all rooms total [95% CI] | " + " | ".join(rooms) + " | rank us/base | DNQ | one-store | tails | run (seed) |")
        print("|---|---|" + "---|" * len(rooms) + "---|---|---|---|---|")
        for r in group:
            _, per, (t, lo, hi), c, _ = cells(r)
            print(f"| {r['T']} | **{t:+.1f}%** [{lo:+.1f}, {hi:+.1f}] | " + " | ".join(f"{per[x][0]:+.1f}%" for x in rooms)
                  + f" | {c['rank'][0]:.2f}/{c['rank'][1]:.2f} | {c['dnq'][0]:.0f}/{c['dnq'][1]:.0f} | "
                  f"{c['one'][0]:.0f}/{c['one'][1]:.0f} | {c['tail'][0]:.0f}/{c['tail'][1]:.0f} | {r['run']} ({r['seed']}) |")


def table(r):
    pg = r["pg"]
    rooms = ["control"] + sorted(k[1] for k in pg if k[0] == "us" and k[1] != "control")
    ctrl = [s for s, _, _ in pg[("base", "control")]]
    n = len(ctrl)
    print(f"\n#### {r['suite']} T={r['T']} (run {r['run']}, {n} games from seed {r['seed']}, us={r['us']})\n")
    print("| room | total change | 95% CI | rank us/base | DNQ us/base | one-store us/base | tails us/base |")
    print("|---|---|---|---|---|---|---|")
    sum_us, sum_base = [0] * n, [0] * n
    agg = defaultdict(lambda: [0, 0])
    rk = [0.0, 0.0]
    for room in rooms:
        u, b = pg[("us", room)], pg[("base", room)]
        su, sb = [x[0] for x in u], [x[0] for x in b]
        sum_us = [a + x for a, x in zip(sum_us, su)]
        sum_base = [a + x for a, x in zip(sum_base, sb)]
        tot, lo, hi = total(su, sb)
        cells = []
        for k, f in (("rank", None), ("dnq", lambda g: g[2] == 0), ("one", lambda g: g[2] == 1),
                     ("tail", None)):
            if k == "rank":
                ru, rb = sum(x[1] for x in u) / n, sum(x[1] for x in b) / n
                rk[0] += ru
                rk[1] += rb
                cells.append(f"{ru:.2f}/{rb:.2f}")
            elif k == "tail":
                tu = sum(1 for g, c in zip(u, ctrl) if g[0] < 0.75 * c)
                tb = sum(1 for g, c in zip(b, ctrl) if g[0] < 0.75 * c)
                agg[k][0] += tu
                agg[k][1] += tb
                cells.append(f"{tu}/{tb}")
            else:
                cu, cb = sum(1 for g in u if f(g)), sum(1 for g in b if f(g))
                agg[k][0] += cu
                agg[k][1] += cb
                cells.append(f"{cu}/{cb}")
        print(f"| {room} | {tot:+.1f}% | [{lo:+.1f}%, {hi:+.1f}%] | " + " | ".join(cells) + " |")
    tot, lo, hi = total(sum_us, sum_base)
    k = len(rooms)
    print(f"| **all rooms** | **{tot:+.1f}%** | [{lo:+.1f}%, {hi:+.1f}%] | {rk[0] / k:.2f}/{rk[1] / k:.2f} | "
          f"{agg['dnq'][0]}/{agg['dnq'][1]} | {agg['one'][0]}/{agg['one'][1]} | {agg['tail'][0]}/{agg['tail'][1]} |")
    return tot, lo, hi


def main() -> int:
    compact = "--rows" in sys.argv[1:]
    rs = [p for p in (parse(i) for i in run_ids([a for a in sys.argv[1:] if a != "--rows"])) if p]
    order = {500: 0, 400: 1, 600: 2, 200: 3, 50: 4}
    if compact:
        rs.sort(key=lambda r: (r["suite"], r["seed"], order.get(r["T"], 9), r["run"]))
        rows(rs)
        return 0
    rs.sort(key=lambda r: (order.get(r["T"], 9), r["suite"], r["seed"], r["run"]))
    for r in rs:
        table(r)
    return 0


if __name__ == "__main__":
    sys.exit(main())
