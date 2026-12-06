"""Card #170: placement table from c168_ab.py runs with several variant arms (labels "<room>@<seed>/<arm>").

    python3 -I team/reports/trial/c170_place.py --base sunday-rc2b --pairs rc2c:sunday-rc2b,rc2c-fixed:rc2c,... <logs>

Pairs arms game by game (room, seed, game index): P(1st) and margin vs the best rival (our score minus the best
rival's), each a paired difference with a 95 % interval (Student t), total score %, DNQ and one-store games, and the
share of games where a card #170 condition was met (aguard_c170_*) in the variant arm. Rooms sorted worst first
(by the reference arm's P(1st)). Stdlib only.
"""
from __future__ import annotations

import argparse
import json
import math
import statistics as st
from collections import defaultdict
from pathlib import Path

T975 = {1: 12.71, 2: 4.30, 3: 3.18, 4: 2.78, 5: 2.57, 6: 2.45, 7: 2.36, 8: 2.31, 9: 2.26, 10: 2.23, 15: 2.13, 20: 2.09,
        30: 2.04, 60: 2.00, 120: 1.98}


def tval(n: int) -> float:
    return next((v for k, v in sorted(T975.items()) if n - 1 <= k), 1.96)


def ci(d: list[float]) -> tuple[float, float]:
    n = len(d)
    m = st.mean(d)
    hw = tval(n) * st.stdev(d) / math.sqrt(n) if n > 1 and st.stdev(d) > 0 else 0.0
    return m, hw


def main() -> int:
    ap = argparse.ArgumentParser()
    ap.add_argument("--base", default="sunday-rc2b")
    ap.add_argument("--pairs", default="rc2c:sunday-rc2b,rc2c-fixed:sunday-rc2b,rc2c-fixed:rc2c,rc2c-fixed-h075:rc2c-fixed")
    ap.add_argument("logs", nargs="+")
    a = ap.parse_args()
    games: dict[tuple, dict[str, dict]] = defaultdict(dict)  # (room, seed, g) -> arm -> {s, st, rk, mg, rep}
    for f in a.logs:
        for line in Path(f).read_text(errors="replace").splitlines():
            i = line.find("C168 ")
            if i < 0:
                continue
            r = json.loads(line[i + 5:])
            lab, _, arm = r["l"].partition("/")
            room, _, seed = lab.partition("@")
            k = (room, seed, r["g"])
            games[k][a.base] = {"s": r["b"], "st": r["bs"], "rk": r["brk"], "mg": r["bmg"], "rep": {}}
            games[k][arm] = {"s": r["v"], "st": r["vs"], "rk": r["vrk"], "mg": r["vmg"], "rep": r["rep"]}
    rooms = sorted({k[0] for k in games})
    pairs = [p.split(":") for p in a.pairs.split(",")]
    print("| room | variant vs ref | n | P(1st) ref -> var (diff [95%]) | margin vs best rival ref -> var (diff [95%]) |"
          " total % [95%] | DNQ ref/var | 1-store ref/var | c170 marks (var) |")
    print("|---|---|---|---|---|---|---|---|---|")
    order = []
    for room in rooms:
        ks = [k for k in games if k[0] == room and a.base in games[k]]
        p1 = st.mean(1.0 if games[k][a.base]["rk"] == 1 else 0.0 for k in ks) if ks else 1
        order.append((p1, room))
    for _, room in sorted(order):
        for var, ref in pairs:
            ks = sorted(k for k in games if k[0] == room and var in games[k] and ref in games[k])
            if len(ks) < 2:
                continue
            R = [games[k][ref] for k in ks]
            V = [games[k][var] for k in ks]
            n = len(ks)
            p_r = [1.0 if x["rk"] == 1 else 0.0 for x in R]
            p_v = [1.0 if x["rk"] == 1 else 0.0 for x in V]
            dp, hp = ci([y - x for x, y in zip(p_r, p_v)])
            dm, hm = ci([y["mg"] - x["mg"] for x, y in zip(R, V)])
            ds, hs = ci([y["s"] - x["s"] for x, y in zip(R, V)])
            mb = st.mean(x["s"] for x in R)
            marks = defaultdict(int)
            for x in V:
                for kk, vv in x["rep"].items():
                    if kk.startswith("aguard_c170_") and vv > 0:
                        marks[kk[12:]] += 1
            mk = " ".join(f"{k} {100 * v / n:.0f}%" for k, v in sorted(marks.items())) or "-"
            print(f"| {room} | {var} vs {ref} | {n} | {st.mean(p_r):.2f} -> {st.mean(p_v):.2f} ({dp:+.2f} [{dp - hp:+.2f}, {dp + hp:+.2f}]) |"
                  f" {st.mean(x['mg'] for x in R) / 1e3:,.0f}k -> {st.mean(x['mg'] for x in V) / 1e3:,.0f}k ({dm / 1e3:+,.0f}k [{(dm - hm) / 1e3:+,.0f}, {(dm + hm) / 1e3:+,.0f}]) |"
                  f" {100 * ds / mb:+.2f} [{100 * (ds - hs) / mb:+.2f}, {100 * (ds + hs) / mb:+.2f}] |"
                  f" {sum(x['st'] == 0 for x in R)}/{sum(x['st'] == 0 for x in V)} | {sum(x['st'] == 1 for x in R)}/{sum(x['st'] == 1 for x in V)} | {mk} |")
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
