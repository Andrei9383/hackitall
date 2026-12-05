"""Map shape statistics: compare the organizers' trial maps with our tuning suites (card #128).

    python3 -I arena/trial/compare.py trial=bot/maps/trial/t40a.json,bot/maps/trial/t40c.json \
        finals40=/tmp/v1/finals40-*.json ...

Each argument is GROUP=comma-separated core.MapDef JSON files (shell globs expand before; a group may repeat).
Prints one row per map and one summary row per group (mean over its maps), markdown tables.

Columns: zones; stores per zone (mean, min-max); share of stores in 1 / 2 / 3+ zones; zone population (min, median,
max, max/min, coefficient of variation); total population; shelf (min-max), shelf / population of the store's
largest zone (mean; 1.00 = the organizers' rule on the trial maps), shelf in ticks of the store's even-split demand
(population / stores of the zone × 1.5); drills (count, price min-max, (max-min)/mean, capacity CV, price-capacity
correlation); cap/d0 = capacity / (population × 1.5), demand at price 0; cap/dR = capacity / demand at 2/3 of the
reservation price (k=3 × mean price): about what houses charge on the trial server (37-42 for a reservation of 63-70).
"""
from __future__ import annotations

import glob
import json
import statistics as st
import sys
from collections import Counter


def corr(xs, ys):
    if len(xs) < 2 or st.pstdev(xs) == 0 or st.pstdev(ys) == 0:
        return 0.0
    mx, my = st.mean(xs), st.mean(ys)
    return sum((x - mx) * (y - my) for x, y in zip(xs, ys)) / (len(xs) * st.pstdev(xs) * st.pstdev(ys))


def stats(m: dict) -> dict:
    zones = [z for z in m["zones"] if z["population"] > 0]
    pops = [z["population"] for z in zones]
    per_zone = [len(z["stores"]) for z in zones]
    zones_of: dict[str, list] = {}
    for z in zones:
        for s in z["stores"]:
            zones_of.setdefault(s, []).append(z)
    k = Counter(len(zones_of.get(s["name"], [])) for s in m["stores"])
    n = len(m["stores"])
    shelf = [s["shelfCapacity"] for s in m["stores"]]
    rel, ticks = [], []
    for s in m["stores"]:
        zs = zones_of.get(s["name"], [])
        if not zs:
            continue
        rel.append(s["shelfCapacity"] / max(z["population"] for z in zs))
        ticks.append(s["shelfCapacity"] / sum(z["population"] / len(z["stores"]) * 1.5 for z in zs))
    prices = [d["pricePerUnit"] for d in m["suppliers"]]
    caps = [d["capacityPerTick"] for d in m["suppliers"]]
    pop = sum(pops)
    d0 = pop * 1.5
    return {
        "zones": len(zones), "spz": st.mean(per_zone), "spz_lo": min(per_zone), "spz_hi": max(per_zone),
        "z1": k.get(1, 0) / n, "z2": k.get(2, 0) / n, "z3": sum(v for kk, v in k.items() if kk >= 3) / n,
        "dead": k.get(0, 0), "pop_lo": min(pops), "pop_med": st.median(pops), "pop_hi": max(pops),
        "pop_ratio": max(pops) / min(pops), "pop_cv": st.pstdev(pops) / st.mean(pops), "pop": pop, "stores": n,
        "shelf_lo": min(shelf), "shelf_hi": max(shelf), "shelf_rel": st.mean(rel), "shelf_ticks": st.mean(ticks),
        "drills": len(prices), "p_lo": min(prices), "p_hi": max(prices),
        "p_spread": (max(prices) - min(prices)) / st.mean(prices), "cap_cv": st.pstdev(caps) / st.mean(caps),
        "pc_corr": corr(prices, caps), "cap_d0": sum(caps) / d0, "cap_dR": sum(caps) / (d0 / 3),
    }


COLS = [("zones", "zones", "{:.0f}"), ("stores", "stores", "{:.0f}"), ("spz", "st/zone", "{:.2f}"),
        ("spz_lo", "min", "{:.0f}"), ("spz_hi", "max", "{:.0f}"), ("z1", "1-zone", "{:.0%}"), ("z2", "2-zone", "{:.0%}"),
        ("z3", "3+", "{:.0%}"), ("pop_lo", "pop min", "{:.0f}"), ("pop_med", "med", "{:.0f}"), ("pop_hi", "max", "{:.0f}"),
        ("pop_ratio", "max/min", "{:.1f}"), ("pop_cv", "CV", "{:.2f}"), ("pop", "people", "{:.0f}"),
        ("shelf_lo", "shelf min", "{:.0f}"), ("shelf_hi", "max", "{:.0f}"), ("shelf_rel", "shelf/zpop", "{:.2f}"),
        ("shelf_ticks", "shelf ticks", "{:.1f}"), ("drills", "drills", "{:.1f}"), ("p_lo", "price min", "{:.1f}"),
        ("p_hi", "max", "{:.1f}"), ("p_spread", "spread", "{:.2f}"), ("cap_cv", "cap CV", "{:.2f}"),
        ("pc_corr", "corr(p,cap)", "{:+.2f}"), ("cap_d0", "cap/d0", "{:.2f}"), ("cap_dR", "cap/dR", "{:.2f}")]


def row(label: str, s: dict) -> str:
    return "| " + label + " | " + " | ".join(f.format(s[k]) for k, _, f in COLS) + " |"


def main() -> None:
    groups: dict[str, list[str]] = {}
    for a in sys.argv[1:]:
        g, _, files = a.partition("=")
        for f in files.split(","):
            groups.setdefault(g, []).extend([p for p in sorted(glob.glob(f)) or [f] if not p.endswith(".config.json")])
    head = "| map | " + " | ".join(h for _, h, _ in COLS) + " |"
    sep = "|---" * (len(COLS) + 1) + "|"
    print("Per map\n\n" + head + "\n" + sep)
    summary = {}
    for g, files in groups.items():
        rows = []
        for f in files:
            m = json.load(open(f))
            s = stats(m)
            rows.append(s)
            print(row(f"{g}: {m['name']}", s))
        summary[g] = (len(rows), {k: st.mean(r[k] for r in rows) for k, _, _ in COLS})
    print("\nPer group (mean over maps)\n\n" + head.replace("| map |", "| group (maps) |") + "\n" + sep)
    for g, (n, s) in summary.items():
        print(row(f"{g} ({n})", s))


if __name__ == "__main__":
    main()
