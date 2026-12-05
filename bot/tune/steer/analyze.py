#!/usr/bin/env python3
"""Card #123 tables from `tune --compare` logs: spice's paired total-score differences between rival variants.

    lab logs <run> | python3 bot/tune/steer/analyze.py

Reads the COMPARE_EPISODES lines (one per room file: per-episode scores of "us" and of the watched houses).
Files whose label ends in -s<N> are tuner seeds of one condition; the condition's score in an episode is the mean
over its seeds (so R_decoy = mean of decoy-s1, decoy-s2). Prints, for ALL, per game length (both suites) and
per suite at T500: each condition's mean, then the pairs  R_decoy − R0,  R_spice − R0,  R_decoy − R_spice
(Δ of spice's total score, 95 % CI of the paired mean, % of the reference) and the watched rival's own Δ.
"""
import json
import math
import re
import sys
from collections import OrderedDict


def mci(x):
    n = len(x)
    m = sum(x) / n
    if n < 2:
        return m, 0.0
    return m, 1.96 * math.sqrt(sum((v - m) ** 2 for v in x) / (n - 1) / n)


def main():
    files = OrderedDict()
    for line in sys.stdin:
        if line.startswith("COMPARE_EPISODES "):
            d = json.loads(line.split(" ", 1)[1])
            files[d["file"]] = d
    if not files:
        sys.exit("no COMPARE_EPISODES lines")
    first = next(iter(files.values()))
    rooms = first["rooms"]
    conds = OrderedDict()  # condition label -> list of files
    for f in files:
        label = f.split("-k", 1)[-1]
        label = label.split("-", 1)[1] if "-" in label else label  # drop the k<k>
        cond = re.sub(r"-s\d+$", "", label)
        conds.setdefault(cond, []).append(files[f])
    n = len(rooms)
    us = {c: [sum(f["us"][k] for f in fs) / len(fs) for k in range(n)] for c, fs in conds.items()}
    w = {c: [sum(f["watch"][k] for f in fs) / len(fs) for k in range(n)] for c, fs in conds.items()}
    groups = OrderedDict([("ALL", list(range(n)))])
    for t in ("T400", "T500", "T600"):
        groups[t] = [k for k, r in enumerate(rooms) if r.endswith("/" + t)]
    for r in sorted(set(rooms)):
        if r.endswith("/T500"):
            groups[r] = [k for k, x in enumerate(rooms) if x == r]
    names = list(conds)
    pairs = []
    for a, b in (("decoy", "R0"), ("spice", "R0"), ("decoy", "spice")):
        if a in conds and b in conds:
            pairs.append((a, b))
    for a in names:  # any other condition (e.g. share0.4) against R0
        if a not in ("R0", "decoy", "spice") and "R0" in conds:
            pairs.append((a, "R0"))
    print("| group | n | " + " | ".join(f"spice @ {c}" for c in names) + " | " +
          " | ".join(f"{a} − {b}" for a, b in pairs) + " |")
    print("|" + "---|" * (2 + len(names) + len(pairs)))
    for g, ks in groups.items():
        if not ks:
            continue
        cells = [f"{mci([us[c][k] for k in ks])[0] / 1e6:.3f}M" for c in names]
        for a, b in pairs:
            m, ci = mci([us[a][k] - us[b][k] for k in ks])
            ref = mci([us[b][k] for k in ks])[0]
            mw, _ = mci([w[a][k] - w[b][k] for k in ks])
            refw = mci([w[b][k] for k in ks])[0] or 1
            star = "*" if abs(m) > ci else ""
            cells.append(f"{100 * m / ref:+.2f}% [{100 * (m - ci) / ref:+.2f}, {100 * (m + ci) / ref:+.2f}]{star} "
                         f"(rival {100 * mw / refw:+.1f}%)")
        print(f"| {g} | {len(ks)} | " + " | ".join(cells) + " |")


if __name__ == "__main__":
    main()
