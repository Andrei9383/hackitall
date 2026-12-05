"""Aggregate arena/trial/baseline.py runs (card #128): per mix × suite, pooled, paired suite differences, field stats.

    python3 -I arena/trial/agg.py LOG [LOG ...]        # files holding `lab logs <run>` output (one run each)

Each log has the header "us=… mix=… suite=…" and TRIALGAME {json} lines. Runs with the same --seed play the same
seats and strategy seeds in game i whatever the suite, so suite A vs suite B is paired by (mix, game).
"""
from __future__ import annotations

import json
import math
import re
import statistics as st
import sys
from collections import defaultdict

T95 = [(1, 12.71), (2, 4.30), (3, 3.18), (4, 2.78), (5, 2.57), (8, 2.31), (10, 2.23), (15, 2.13), (20, 2.09),
       (30, 2.04), (60, 2.00), (120, 1.98)]


def ci(xs):
    n = len(xs)
    if n < 2:
        return (xs[0] if xs else float("nan")), float("nan")
    t = next((v for k, v in T95 if n - 1 <= k), 1.96)
    return st.mean(xs), t * st.stdev(xs) / math.sqrt(n)


def fmt(xs, f="{:.3f}"):
    m, h = ci(xs)
    return f"{f.format(m)} ± {f.replace('+', '').format(h)}"


def main() -> None:
    runs = defaultdict(list)  # (mix, suite) -> games
    for path in sys.argv[1:]:
        mix = suite = None
        for line in open(path, errors="replace"):
            m = re.search(r"\bmix=(\S+) suite=(\S+) games=", line)
            if m:
                mix, suite = m.group(1), m.group(2)
            if line.startswith("TRIALGAME ") and mix:
                runs[(mix, suite)].append(json.loads(line[10:]))
    mixes = sorted({k[0] for k in runs}, key=lambda m: (m == "diverse", m))
    suites = sorted({k[1] for k in runs}, key=lambda s: ["trial", "finals40", "triallike", "trial-edge"].index(s)
                    if s in ("trial", "finals40", "triallike", "trial-edge") else 9)

    print("## spice vs_best per opponent mix (mean ± 95 % CI over games; rank; win %; DNQ %; stores)\n")
    print("| mix | " + " | ".join(suites) + " |")
    print("|---" * (len(suites) + 1) + "|")
    for mx in mixes:
        cells = []
        for s in suites:
            g = runs.get((mx, s), [])
            if not g:
                cells.append("-")
                continue
            cells.append(f"{fmt([x['vs_best'] for x in g])} · r {st.mean(x['rank'] for x in g):.2f} · "
                         f"w {100 * st.mean(x['rank'] == 1 for x in g):.0f}% · dnq {100 * st.mean(x['dnq'] for x in g):.1f}% · "
                         f"st {st.mean(x['stores'] for x in g):.2f} (n {len(g)})")
        print(f"| {mx} | " + " | ".join(cells) + " |")

    print("\n## pooled over the 8 fixed mixes (diverse apart)\n")
    print("| suite | games | vs_best | rank | win % | DNQ % | stores | our score | top1 | top3 | median | top1 revenue | paid/store | paid max | unsold |")
    print("|---" * 15 + "|")
    for grp, sel in (("fixed mixes", [m for m in mixes if m != "diverse"]), ("diverse", ["diverse"])):
        for s in suites:
            g = [x for mx in sel for x in runs.get((mx, s), [])]
            if not g:
                continue
            print(f"| {s} ({grp}) | {len(g)} | {fmt([x['vs_best'] for x in g])} | {fmt([x['rank'] for x in g], '{:.2f}')} | "
                  f"{100 * st.mean(x['rank'] == 1 for x in g):.1f} | {100 * st.mean(x['dnq'] for x in g):.1f} | "
                  f"{st.mean(x['stores'] for x in g):.2f} | {st.mean(x['us'] for x in g):,.0f} | {st.mean(x['top1'] for x in g):,.0f} | "
                  f"{st.mean(x['top3'] for x in g):,.0f} | {st.mean(x['median'] for x in g):,.0f} | "
                  f"{st.mean(x['top1_rev'] for x in g):,.0f} | {st.mean(x['paid_mean'] for x in g):,.0f} | "
                  f"{st.mean(x['paid_max'] for x in g):,.0f} | {st.mean(x['unsold'] for x in g):.2f} |")

    print("\n## paired: vs_best(suite) - vs_best(finals40), same mix and game (seats, seeds)\n")
    print("| mix | " + " | ".join(s for s in suites if s != "finals40") + " |")
    print("|---" * len(suites) + "|")
    pooled = defaultdict(list)
    for mx in mixes:
        base = {x["game"]: x for x in runs.get((mx, "finals40"), [])}
        cells = []
        for s in suites:
            if s == "finals40":
                continue
            d = [x["vs_best"] - base[x["game"]]["vs_best"] for x in runs.get((mx, s), []) if x["game"] in base]
            if mx != "diverse":
                pooled[s] += d
            cells.append(fmt(d, "{:+.3f}") if d else "-")
        print(f"| {mx} | " + " | ".join(cells) + " |")
    print("| **8 fixed mixes** | " + " | ".join(fmt(pooled[s], "{:+.3f}") if pooled[s] else "-"
                                             for s in suites if s != "finals40") + " |")

    print("\n## per map (pooled over the 8 fixed mixes | diverse)\n")
    print("| map | games | vs_best | rank | win % | DNQ % | stores | games (diverse) | vs_best (diverse) | rank | DNQ % |")
    print("|---" * 11 + "|")
    for s in ("trial", "trial-edge"):
        maps = sorted({x["map"] for (mx, ss), g in runs.items() if ss == s for x in g})
        for mp in maps:
            g = [x for (mx, ss), gg in runs.items() if ss == s and mx != "diverse" for x in gg if x["map"] == mp]
            dv = [x for x in runs.get(("diverse", s), []) if x["map"] == mp]
            row = (f"| {mp} | {len(g)} | {fmt([x['vs_best'] for x in g])} | {st.mean(x['rank'] for x in g):.2f} | "
                   f"{100 * st.mean(x['rank'] == 1 for x in g):.1f} | {100 * st.mean(x['dnq'] for x in g):.1f} | "
                   f"{st.mean(x['stores'] for x in g):.2f} | ")
            row += (f"{len(dv)} | {fmt([x['vs_best'] for x in dv])} | {st.mean(x['rank'] for x in dv):.2f} | "
                    f"{100 * st.mean(x['dnq'] for x in dv):.1f} |" if dv else "- | - | - | - |")
            print(row)


if __name__ == "__main__":
    main()
