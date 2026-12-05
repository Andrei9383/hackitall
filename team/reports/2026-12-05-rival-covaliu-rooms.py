"""Card #75: per-room numbers for the covaliu gauntlet that arena/gauntlet.py does not print.

    python3 arena/gauntlet.py --us spice --rooms covaliu,... --out DIR ... && python3 team/reports/2026-12-05-rival-covaliu-rooms.py DIR

For every game length and room (control included) in DIR (the gauntlet's per-room JSONL):
  - spice (house spice-1): total-score change vs control over the same games, (sum room - sum control) / sum control,
    with a 95 % interval from the per-game paired differences (Student t); DNQ count, games below -25 %, mean rank,
    mean stores, mean auction spend (price paid), mean customers;
  - the adversary's houses (strategy name of the room): mean score, mean rank, DNQ rate, stores, auction spend,
    and the covaliu port's report counters (accepted bids, late bids, probes, sure wins) when present.
LAB_METRIC lines: cov_total_<room>_t<T> (ratio), cov_lo_..., cov_hi_..., cov_dnq_... (spice DNQ games).
Stdlib only.
"""
from __future__ import annotations

import json
import math
import re
import statistics
import sys
from collections import defaultdict
from pathlib import Path

T95 = {1: 12.706, 2: 4.303, 3: 3.182, 4: 2.776, 5: 2.571, 6: 2.447, 7: 2.365, 8: 2.306, 9: 2.262, 10: 2.228,
       12: 2.179, 15: 2.131, 20: 2.086, 25: 2.060, 30: 2.042, 40: 2.021, 60: 2.000, 120: 1.980}


def tcrit(df: int) -> float:
    if df <= 0:
        return float("nan")
    keys = sorted(T95)
    for k in keys:
        if df <= k:
            return T95[k]
    return 1.96


def load(path: Path) -> dict[int, dict]:
    out = {}
    for line in path.read_text().splitlines():
        if line.strip():
            g = json.loads(line)
            out[g["game"]] = g
    return out


def us(g: dict) -> dict | None:
    return next((h for h in g["houses"] if h["name"] == "spice-1"), None)


def label(strategy: str) -> str:
    """covaliu@/x/covaliu-p2.json -> covaliu@covaliu-p2 (the gauntlet's room label)."""
    name, at, path = strategy.partition("@")
    return f"{name}@{Path(path).stem}" if at else name


def main() -> int:
    d = Path(sys.argv[1])
    files = sorted(p for p in d.glob("*-T*.jsonl") if not p.name.startswith("base-"))
    by_t: dict[int, dict[str, dict[int, dict]]] = defaultdict(dict)
    for p in files:
        m = re.match(r"(.+)-T(\d+)\.jsonl$", p.name)
        if m:
            by_t[int(m.group(2))][m.group(1)] = load(p)
    metrics, raw = [], []
    for t in sorted(by_t):
        rooms = by_t[t]
        ctl = rooms.get("control")
        if not ctl:
            continue
        print(f"T={t}")
        print(f"{'room':22s} {'n':>3s} {'total':>7s} {'95% CI':>17s} {'dnq':>4s} {'<-25%':>5s} {'rank':>5s} {'stores':>6s} "
              f"{'paid':>7s} {'cust':>5s} | {'adv n':>5s} {'adv score':>10s} {'adv rank':>8s} {'adv dnq%':>8s} "
              f"{'adv st':>6s} {'adv paid':>8s} {'ok/late/probe/sure per house':>28s}")
        for name in ["control"] + sorted(k for k in rooms if k != "control"):
            recs = rooms[name]
            games = sorted(g for g in ctl.keys() & recs.keys() if us(ctl[g]) and us(recs[g]))
            if not games:
                continue
            u = [us(recs[g]) for g in games]
            c = [us(ctl[g]) for g in games]
            diffs = [a["score"] - b["score"] for a, b in zip(u, c)]
            base = sum(b["score"] for b in c)
            n = len(games)
            tot = sum(diffs) / base if base else 0.0
            half = tcrit(n - 1) * statistics.stdev(diffs) / math.sqrt(n) / (base / n) if n > 1 and base else 0.0
            dnq = sum(1 for h in u if h.get("stores", 0) == 0)
            tail = sum(1 for a, b in zip(u, c) if (a["score"] - b["score"]) / max(1, b["score"]) < -0.25)
            rank = statistics.mean(h.get("rank", 0) for h in u)
            stores = statistics.mean(h.get("stores", 0) for h in u)
            paid = statistics.mean(h["telemetry"]["auctionSpend"] for h in u)
            cust = statistics.mean(h.get("customers", 0) for h in u)
            ah = [h for g in games for h in recs[g]["houses"] if label(h["strategy"]) == name and name != "control"]
            row = f"{name:22s} {n:3d} {100 * tot:+6.1f}% "
            row += f"[{100 * (tot - half):+6.1f},{100 * (tot + half):+6.1f}]%" if name != "control" else f"{'':>17s}"
            row += f" {dnq:4d} {tail:5d} {rank:5.2f} {stores:6.2f} {paid:7.0f} {cust:5.0f}"
            if ah:
                k = len(ah)
                rep = lambda key: sum((h.get("report") or {}).get(key, 0) for h in ah) / k  # noqa: E731
                row += (f" | {k:5d} {statistics.mean(h['score'] for h in ah):10,.0f} "
                        f"{statistics.mean(h.get('rank', 0) for h in ah):8.2f} "
                        f"{100 * sum(1 for h in ah if h.get('stores', 0) == 0) / k:8.1f} "
                        f"{statistics.mean(h.get('stores', 0) for h in ah):6.2f} "
                        f"{statistics.mean(h['telemetry']['auctionSpend'] for h in ah):8.0f} "
                        f"{rep('bidOK'):6.1f}/{rep('bidLate'):4.1f}/{rep('probes'):5.1f}/{rep('sureWins'):4.2f}")
            print(row)
            if name != "control":
                raw.append(f"RAW t={t} room={name} n={n} sum_diff={sum(diffs)} sum_diff2={sum(x * x for x in diffs)} "
                           f"sum_base={base} dnq={dnq} tail={tail}")
                key = re.sub(r"[^A-Za-z0-9]+", "_", name)
                metrics += [f"LAB_METRIC cov_total_{key}_t{t}={tot:.4f}", f"LAB_METRIC cov_lo_{key}_t{t}={tot - half:.4f}",
                            f"LAB_METRIC cov_hi_{key}_t{t}={tot + half:.4f}", f"LAB_METRIC cov_dnq_{key}_t{t}={dnq}"]
        print()
    print("\n".join(raw))  # exact sums: runs over disjoint seeds pool by adding them
    print("\n".join(metrics))
    return 0


if __name__ == "__main__":
    sys.exit(main())
