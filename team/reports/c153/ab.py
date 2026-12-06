"""Card #153: paired A/B of spice on the same league games (same room, same seeds), with supply metrics.

    python3 -I team/reports/c153/ab.py BASE.jsonl[:BASE_FP.json] VAR.jsonl[:VAR_FP.json] [VAR2.jsonl ...]

Each argument is a league --out file (optionally ":" + its --fingerprint file). Games are paired by seed; the first
house whose strategy is "spice" is us. Prints, per arm: spice score, paired total-score diff vs the first arm with
a 95 % CI (Student-t ~ 1.96 sigma / sqrt n: the sim has no noise of its own, team/insights.md #81), effective unit
cost ((contract spend - refunds - end refund value - end stock value) / units sold, as s40-fit.py), the share of
activated units on the cheapest listed drill price (fingerprint supply.by_listed), queued contract-ticks, stockout
ticks, contracts signed, premium spend.
"""
from __future__ import annotations

import json
import math
import statistics as st
import sys


def load(arg):
    path, _, fp = arg.partition(":")
    games = {}
    for line in open(path):
        g = json.loads(line)
        us = next(h for h in g["houses"] if h["strategy"].split("@")[0] == "spice")
        games[g["seed"]] = {"g": g, "us": us}
    if fp:
        d = json.load(open(fp))
        for fg in d["games"]:
            if fg["seed"] not in games:
                continue
            name = games[fg["seed"]]["us"]["name"]
            h = next((h for h in fg["houses"] if h["house"] == name), None)
            if h:
                games[fg["seed"]]["fp"] = h
    return games


def ci(xs):
    return 1.96 * st.stdev(xs) / math.sqrt(len(xs)) if len(xs) > 1 else float("nan")


def metrics(e):
    us = e["us"]
    t = us["telemetry"]
    r = us.get("report") or {}
    m = {
        "score": us["score"],
        "ucost": (t["contractSpend"] - t["refunds"] - us["refundValue"] - us["stockValue"]) / t["sold"] if t["sold"] else float("nan"),
        "queued": t["queuedTicks"],
        "stockout": t["stockoutTicks"],
        "contracts": r.get("contracts_signed", float("nan")),
        "prem": t.get("premiumSpend", 0),
        "sold": t["sold"],
        "rank": us["rank"],
    }
    fp = e.get("fp")
    if fp:
        bl = fp["supply"].get("by_listed") or {}
        units = {int(k): v["units"] for k, v in bl.items()}
        tot = sum(units.values())
        lo = int(e["g"]["minPrice"])
        m["cheap"] = units.get(lo, 0) / tot if tot else float("nan")
        m["live_max"] = fp["supply"].get("max_contracts_one_tick", float("nan"))
        m["n_contracts"] = fp["supply"].get("n_contracts", float("nan"))
    return m


def mean(xs):
    xs = [x for x in xs if x == x]
    return st.mean(xs) if xs else float("nan")


def main():
    arms = [(a, load(a)) for a in sys.argv[1:]]
    seeds = sorted(set.intersection(*(set(g) for _, g in arms)))
    base = arms[0][1]
    bs = [base[s]["us"]["score"] for s in seeds]
    print(f"paired games: {len(seeds)}")
    print("| arm | spice score | diff vs first (95 % CI) | diff % | unit cost | cheapest-tier share | queued ticks | stockout ticks | contracts | premium | rank |")
    print("|---|---|---|---|---|---|---|---|---|---|---|")
    for name, g in arms:
        ms = [metrics(g[s]) for s in seeds]
        d = [g[s]["us"]["score"] - base[s]["us"]["score"] for s in seeds]
        md = mean(d)
        pct = 100 * md / mean(bs)
        cip = 100 * ci(d) / mean(bs) if len(d) > 1 else float("nan")
        def col(k, f="{:.2f}"):
            v = mean([m.get(k, float("nan")) for m in ms])
            return f.format(v) if v == v else "-"
        print(f"| {name.split('/')[-1]} | {mean([m['score'] for m in ms]):,.0f} | {md:+,.0f} ± {ci(d) if len(d) > 1 else 0:,.0f} | "
              f"{pct:+.2f} ± {cip:.2f} | {col('ucost')} | {col('cheap', '{:.1%}')} | {col('queued', '{:.1f}')} | {col('stockout', '{:.1f}')} | "
              f"{col('contracts', '{:.0f}')} | {col('prem', '{:,.0f}')} | {col('rank')} |")


if __name__ == "__main__":
    main()
