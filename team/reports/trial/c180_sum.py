"""Card #180: pool C174 lines from any number of lab logs (any arm sets) and compare arm pairs on common (seed, game).

    python3 team/reports/trial/c180_sum.py logs/*.log --base params/c180/sunday-pre179.json \
        --vs params/vortex-c174.json,params/c180/c174-nosns.json

Collapse = our score < 20 % of the room median (all arms' scores of that room pooled).
"""
from __future__ import annotations

import argparse
import json
import statistics as st
import sys
from collections import defaultdict
from pathlib import Path

sys.path.insert(0, str(Path(__file__).resolve().parent))
from c174_place import ci  # noqa: E402


def short(arm: str) -> str:
    return arm.split("@")[-1].replace("params/", "").replace(".json", "")


def main() -> int:
    ap = argparse.ArgumentParser()
    ap.add_argument("logs", nargs="+")
    ap.add_argument("--base", required=True)
    ap.add_argument("--vs", required=True)
    a = ap.parse_args()
    d: dict = defaultdict(lambda: defaultdict(dict))
    for f in a.logs:
        for line in Path(f).read_text(errors="replace").splitlines():
            i = line.find("C174 ")
            if i >= 0:
                r = json.loads(line[i + 5:])
                d[r["scen"]][short(r["arm"])][(r["seed"], r["g"])] = r
    base = short(a.base)
    vs = [short(x) for x in a.vs.split(",")]
    print("| room | games | " + base + " P1 / margin / coll | " +
          " | ".join(f"{v}: P1 / margin / coll / dP1 [95%] / dmargin [95%]" for v in vs) + " |")
    print("|" + "---|" * (3 + len(vs)))
    for scen, arms in d.items():
        if base not in arms:
            continue
        med = st.median(r["s"] for x in arms.values() for r in x.values())
        cells = [scen]
        B = arms[base]
        coll = lambda R: sum(r["s"] < 0.2 * med for r in R)  # noqa: E731
        first = True
        for v in vs:
            if v not in arms:
                cells.append("-")
                continue
            keys = sorted(set(B) & set(arms[v]))
            if not keys:
                cells.append("-")
                continue
            if first:
                Rb = [B[k] for k in keys]
                cells += [str(len(keys)), f"{st.mean(r['rk'] == 1 for r in Rb):.2f} / {st.mean(r['mg'] for r in Rb) / 1e3:+.0f}k / {coll(Rb)}"]
                first = False
            Rv = [arms[v][k] for k in keys]
            Rb = [B[k] for k in keys]
            p, ph = ci([(x["rk"] == 1) - (y["rk"] == 1) for x, y in zip(Rv, Rb)])
            m, mh = ci([x["mg"] - y["mg"] for x, y in zip(Rv, Rb)])
            tag = " **+**" if p - ph > 0 else " **-**" if p + ph < 0 else ""
            cells.append(f"n{len(keys)} {st.mean(r['rk'] == 1 for r in Rv):.2f} / {st.mean(r['mg'] for r in Rv) / 1e3:+.0f}k / {coll(Rv)} / "
                         f"{p:+.2f} [{p - ph:+.2f}, {p + ph:+.2f}]{tag} / {m / 1e3:+.0f}k [{(m - mh) / 1e3:+.0f}, {(m + mh) / 1e3:+.0f}]")
        if first:
            continue
        print("| " + " | ".join(cells) + " |")
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
