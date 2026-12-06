"""Card #153: paired spice score diffs from lab league runs (LAB_GAME lines of `lab logs <run>`).

    python3 -I team/reports/c153/labpair.py BASE_RUNS VAR_RUNS [VAR2_RUNS ...]     # runs: 9556,9557 (comma list)

Spice = the house whose strategy starts with "spice"; games paired by seed. Prints n, mean spice score of the
reference, and per variant: paired diff, 95 % CI (1.96 sigma / sqrt n), and in % of the reference.
"""
from __future__ import annotations

import json
import math
import statistics as st
import subprocess
import sys


def games(runs: str) -> dict[int, int]:
    out = {}
    for r in runs.split(","):
        log = subprocess.run(["lab", "logs", r.strip()], capture_output=True, text=True).stdout
        for line in log.splitlines():
            if not line.startswith("LAB_GAME "):
                continue
            g = json.loads(line[9:])
            us = next(h for h in g["h"] if h["s"].split("@")[0] == "spice")
            out[g["seed"]] = us["sc"]
    return out


def main():
    arms = [(a, games(a)) for a in sys.argv[1:]]
    seeds = sorted(set.intersection(*(set(g) for _, g in arms)))
    ref = arms[0][1]
    m0 = st.mean(ref[s] for s in seeds)
    print(f"n={len(seeds)} reference {arms[0][0]}: spice {m0:,.0f}")
    for name, g in arms[1:]:
        d = [g[s] - ref[s] for s in seeds]
        md, ci = st.mean(d), 1.96 * st.stdev(d) / math.sqrt(len(d))
        print(f"  {name}: {md:+,.0f} ± {ci:,.0f}  ({100 * md / m0:+.2f} % ± {100 * ci / m0:.2f})")


if __name__ == "__main__":
    main()
