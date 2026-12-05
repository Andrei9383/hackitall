"""Card #122 (checks of #121): behaviour profile per strategy from bot/cmd/league --out JSONL (fast simulator).

    league --preset arena --ticks 200 --lineup spice:1+vanilla-gpt:7+vanilla-opus-v3:6+vanilla-gemini-v3:6 \
        --games 400 --seed 1000 --bid-log [--trace] --out sim.jsonl
    python3 team/reports/gpt-bench/fidelity/sim_profile.py sim.jsonl [more.jsonl ...]

Per strategy (every house of it in every game is one sample): score (mean, 95 % CI), rank, DNQ %, stores; bid
attempts per house-game, refusal codes, ms before the deadline when its bids reached the server (p10/p50/p90);
price paid per store and per customer, zones per store, shelf; final rating, stockout store-ticks, overflow /
delivered, refused actions per game; with --trace lines also its posted price / reservation price (p10/p50/p90 over
owned store-ticks with a price) and the share of store-ticks priced at or above the reservation. Stdlib only.
"""
from __future__ import annotations

import collections
import json
import statistics
import sys


def q(xs, p):
    if not xs:
        return float("nan")
    s = sorted(xs)
    return s[min(len(s) - 1, int(p / 100 * len(s)))]


def ci(xs):
    return 1.96 * statistics.stdev(xs) / len(xs) ** 0.5 if len(xs) > 1 else 0.0


def main() -> int:
    d = collections.defaultdict(lambda: collections.defaultdict(list))
    codes = collections.defaultdict(collections.Counter)
    games = 0
    for path in sys.argv[1:]:
        for line in open(path):
            g = json.loads(line)
            games += 1
            hs = g["houses"]
            strat = {h["name"]: h["strategy"] for h in hs}
            nb = collections.Counter()
            for r in g.get("rounds") or []:
                for b in r.get("log") or []:
                    s = strat.get(b["h"], "?")
                    codes[s][b.get("code") or "OK"] += 1
                    d[s]["left"].append(b["left"])
                    nb[b["h"]] += 1
                    if not b.get("code"):
                        d[s]["ok_left"].append(b["left"])
            for h in hs:
                s, t = h["strategy"], h["telemetry"]
                x = d[s]
                x["score"].append(h["score"])
                x["rank"].append(h["rank"])
                x["dnq"].append(1 if h["stores"] == 0 else 0)
                x["stores"].append(h["stores"])
                x["bids"].append(nb[h["name"]])
                x["rating"] += [t["finalRating"]] if h["stores"] else []
                x["rejected"].append(t["rejected"])
                x["panics"].append(t.get("panics", 0))
                x["contract_spend"].append(t["contractSpend"])
                x["queued_ticks"].append(t["queuedTicks"])
                x["expired_q"].append(t["expiredInQueue"])
                if t["delivered"]:
                    x["overflow_rel"].append(t["overflow"] / t["delivered"])
                for st in h.get("storeResults") or []:
                    x["paid"].append(st["paid"])
                    x["zones"].append(st["zones"])
                    x["shelf"].append(st["shelf"])
                    x["customers"].append(st["customers"])
                    if st["customers"]:
                        x["paid_per_cust"].append(st["paid"] / st["customers"])
                    ticks = st["soldTicks"] + st["zeroDemandTicks"] + st["stockoutTicks"]
                    x["stockout"].append(st["stockoutTicks"] / max(1, g["ticks"]))
                    x["fill"].append(st["sold"] / st["willing"] if st["willing"] else float("nan"))
            res = g.get("reservation") or 0
            for tr in g.get("trace") or []:
                for i, owner in enumerate(tr.get("owner") or []):
                    if owner < 0:
                        continue
                    p = tr["price"][i]
                    if p > 0 and res:
                        d[hs[owner]["strategy"]]["price_rel"].append(p / res)
    print(f"{games} games: {', '.join(sys.argv[1:])}")
    cols = ["strategy", "n", "score", "±95%", "rank", "dnq%", "stores", "bids/g", "TOO_LOW%", "EXPIRED",
            "left p10/50/90", "paid/store", "paid/cust", "2-zone%", "cust/store", "rating", "stockout%", "fill%",
            "overflow%", "rej/g", "panics", "price/res p10/50/90", ">=res%"]
    print(" | ".join(cols))
    for s in sorted(d, key=lambda k: -statistics.mean(d[k]["score"])):
        x, c = d[s], codes[s]
        nbids = sum(c.values()) or 1
        pr = x["price_rel"]
        row = [s, len(x["score"]), round(statistics.mean(x["score"])), round(ci(x["score"])),
               f"{statistics.mean(x['rank']):.2f}", f"{100 * statistics.mean(x['dnq']):.1f}",
               f"{statistics.mean(x['stores']):.2f}", f"{statistics.mean(x['bids']):.1f}",
               f"{100 * c['BID_TOO_LOW'] / nbids:.0f}", c["ROUND_EXPIRED"],
               f"{q(x['left'], 10)}/{q(x['left'], 50)}/{q(x['left'], 90)}",
               round(statistics.mean(x["paid"])) if x["paid"] else "-",
               f"{statistics.mean(x['paid_per_cust']):.0f}" if x["paid_per_cust"] else "-",
               f"{100 * sum(1 for z in x['zones'] if z >= 2) / len(x['zones']):.0f}" if x["zones"] else "-",
               f"{statistics.mean(x['customers']):.0f}" if x["customers"] else "-",
               f"{statistics.mean(x['rating']):.2f}" if x["rating"] else "-",
               f"{100 * statistics.mean(x['stockout']):.1f}" if x["stockout"] else "-",
               f"{100 * statistics.mean([f for f in x['fill'] if f == f]):.0f}" if x["fill"] else "-",
               f"{100 * statistics.mean(x['overflow_rel']):.1f}" if x["overflow_rel"] else "-",
               f"{statistics.mean(x['rejected']):.1f}", sum(x["panics"]),
               f"{q(pr, 10):.2f}/{q(pr, 50):.2f}/{q(pr, 90):.2f}" if pr else "-",
               f"{100 * sum(1 for p in pr if p >= 1) / len(pr):.1f}" if pr else "-"]
        print(" | ".join(str(v) for v in row))
    return 0


if __name__ == "__main__":
    sys.exit(main())
