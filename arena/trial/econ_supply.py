"""Q5 (card #129): supply on the trial maps: drill capacity against demand, contention, queueing, contract sizes and
durations, what was paid up front, what was wasted.

    python3 -I arena/trial/econ_supply.py [export_dir ...]

All MEASURED from db/contracts.csv, db/sales.csv and stores_by_tick.csv. A contract submitted at tick s with duration d
ends at s + d whatever happens; it activates at START_TICK = a >= s + 1 and delivers on ticks a+1 .. s+d, so it
delivers d - (a - s) times: the first tick is always paid and never delivered, each queued tick costs one more.
"""
import os
import sys
from collections import defaultdict

sys.path.insert(0, os.path.dirname(os.path.abspath(__file__)))  # python3 -I drops the script's directory
from econ_common import games, pct
from econ_profit import deliverable, refund


def main():
    for g in games():
        T = g.T
        cs = g.contracts()
        sales = g.sales()
        owner = g.owner()
        sold_tick = defaultdict(int)
        will_tick = defaultdict(int)
        for (t, s, z), (q, d, r) in sales.items():
            sold_tick[t] += q
            will_tick[t] += d
        cap_total = sum(s["cap"] for s in g.suppliers.values())
        pool = sum(g.zone_pop[z] for z in g.zone_pop if any(s in owner for s in g.zone_stores[z])) * g.dpc
        print("== %s (T=%d): %d drills, capacity %d/tick; demand pool of served zones %d/tick; duration cap %d ticks" % (
            g.name, T, len(g.suppliers), cap_total, pool, int(T * g.cfg["maxContractDurationFraction"])))
        mid = [sold_tick[t] for t in range(T // 5, T + 1)]
        print("   units sold per tick after tick %d: median %d, max %d = %.0f%% / %.0f%% of the drills' capacity" % (
            T // 5, pct(mid, .5), max(mid), 100 * pct(mid, .5) / cap_total, 100 * max(mid) / cap_total))
        # usage per drill per tick (active contracts)
        use = {sid: [0] * (T + 2) for sid in g.suppliers}
        queued = {sid: [0] * (T + 2) for sid in g.suppliers}
        for c in cs:
            if c["start"] is not None:
                last = min(c["end"], T) if c["cancelled"] is None else min(c["end"], c["cancelled"], T)
                for t in range(c["start"], last + 1):
                    use[c["supplier"]][t] += c["qty"]
                for t in range(c["sub"], min(c["start"], T + 1)):
                    queued[c["supplier"]][t] += c["qty"]
            else:
                last = min(c["end"], T) if c["cancelled"] is None else min(c["end"], c["cancelled"], T)
                for t in range(c["sub"], last + 1):
                    queued[c["supplier"]][t] += c["qty"]
        print("   drill  price  capacity | utilization: mean  p90  ticks>=95% | units/tick in the queue: mean | "
              "contracts  queued>1 tick  never started | offers: at list  +1  +2  +3..5  >5 | mean premium paid")
        for sid, s in sorted(g.suppliers.items(), key=lambda kv: kv[1]["price"]):
            u = [use[sid][t] / s["cap"] for t in range(1, T + 1)]
            mine = [c for c in cs if c["supplier"] == sid]
            late = [c for c in mine if c["start"] is not None and c["start"] - c["sub"] > 1]
            never = [c for c in mine if c["start"] is None and c["status"] != "CANCELLED"]
            prem = defaultdict(int)
            for c in mine:
                d = c["price"] - s["price"]
                prem["0" if d == 0 else "1" if d == 1 else "2" if d == 2 else "3-5" if d <= 5 else ">5"] += 1
            units = sum(c["qty"] * c["dur"] for c in mine) or 1
            print("   %5d  %5d  %8d |              %4.2f %4.2f  %4d       |                       %6.0f       | "
                  "%5d      %5d          %5d      |         %5d %4d %4d %5d %4d | %.2f" % (
                      sid, s["price"], s["cap"], sum(u) / len(u), pct(u, .9), sum(1 for v in u if v >= 0.95),
                      sum(queued[sid][1:T + 1]) / T, len(mine), len(late), len(never), prem["0"], prem["1"], prem["2"],
                      prem["3-5"], prem[">5"], sum(c["qty"] * c["dur"] * (c["price"] - s["price"]) for c in mine) / units))
        # per house
        print("   house                        ctr  qty/ctr  dur med (p10-p90)  | wait: mean  %>1 tick | paid units  delivered%  "
              "queue-lost%  cancel-refunded%  overflow% | avg buy  cost/sold | premium/unit | cheapest-drill share")
        pen = g.cfg["contractCancelPenaltyPercent"]
        cheap = sorted(g.suppliers.items(), key=lambda kv: kv[1]["price"])
        cheap_ids = {sid for sid, s in cheap if s["price"] == cheap[0][1]["price"]}
        by = defaultdict(list)
        for c in cs:
            by[c["team"]].append(c)
        sold_by = defaultdict(int)
        for (t, s, z), (q, d, r) in sales.items():
            if s in owner:
                sold_by[owner[s]] += q
        sbt = g.by_tick()
        last_tick = max(t for (t, _) in sbt)
        end_stock = defaultdict(int)
        for s, o in owner.items():
            end_stock[o] += sbt[(last_tick, s)]["stock"]
        res = {r["TEAM_NAME"]: int(r["FINAL_SCORE"]) for r in g.db("team_results")}
        for team in sorted(by, key=lambda t: -res.get(t, 0)):
            m = by[team]
            paid_units = sum(c["qty"] * c["dur"] for c in m)
            deliv = sum(c["qty"] * deliverable(c, T) for c in m)
            canc = sum(c["qty"] * (c["dur"] - deliverable(c, T)) for c in m if c["status"] == "CANCELLED")
            qlost = paid_units - deliv - canc
            paid = sum(c["price"] * c["qty"] * c["dur"] for c in m)
            ref = sum(refund(c, pen) for c in m)
            waits = [c["start"] - c["sub"] for c in m if c["start"] is not None]
            durs = [c["dur"] for c in m]
            overflow = deliv - sold_by[team] - end_stock[team]
            print("   %-28s %4d  %6.0f   %3.0f (%2.0f-%2.0f)        |      %4.2f   %4.1f%%   | %9d    %5.1f%%      %5.1f%%          "
                  "%5.1f%%        %5.1f%% |  %5.2f     %5.2f  |    %5.2f     |   %4.0f%%" % (
                      g.label(team)[:28], len(m), sum(c["qty"] for c in m) / len(m), pct(durs, .5), pct(durs, .1), pct(durs, .9),
                      sum(waits) / max(1, len(waits)), 100.0 * sum(1 for w in waits if w > 1) / max(1, len(waits)),
                      paid_units, 100.0 * deliv / paid_units, 100.0 * qlost / paid_units, 100.0 * canc / paid_units,
                      100.0 * overflow / paid_units, paid / paid_units, (paid - ref) / max(1, sold_by[team]),
                      sum(c["qty"] * c["dur"] * (c["price"] - g.suppliers[c["supplier"]]["price"]) for c in m) / paid_units,
                      100.0 * sum(c["qty"] * c["dur"] for c in m if c["supplier"] in cheap_ids) / paid_units))
        # what a duration really buys: paid unit-ticks that were delivered, by contract duration (not cancelled)
        print("   paid units delivered, by duration (contracts never cancelled; a contract activated at the first chance "
              "delivers d - 1 of its d paid ticks, so the unit costs d / (d - 1) x the offer):")
        for lo, hi in ((1, 5), (6, 15), (16, 30), (31, 10 ** 6)):
            m = [c for c in cs if lo <= c["dur"] <= hi and c["status"] != "CANCELLED" and c["sub"] + c["dur"] <= T]
            if m:
                pu = sum(c["qty"] * c["dur"] for c in m)
                print("      %2d-%-3s ticks: %5d contracts, delivered %.1f%% of the paid units (first-chance bound %.1f%%)" % (
                    lo, hi if hi < 10 ** 6 else "max", len(m), 100.0 * sum(c["qty"] * deliverable(c, T) for c in m) / pu,
                    100.0 * sum(c["qty"] * (c["dur"] - 1) for c in m) / pu))
        end1 = [c for c in cs if c["cancelled"] is not None and c["start"] is not None and c["cancelled"] == c["end"] - 1]
        print("   cancelled one tick before the end (refund of 2 ticks x %.0f%% for 1 lost delivery): %d contracts, by %s" % (
            100 - pen, len(end1), ", ".join("%s %d" % (t, n) for t, n in sorted(
                ((t, sum(1 for c in end1 if c["team"] == t)) for t in {c["team"] for c in end1}), key=lambda x: -x[1])[:6])))
        # queueing by offered price: did the contract start at the first chance (tick after it was submitted)?
        print("   activation by premium over the list price (contracts submitted after tick 0 and at least 3 ticks before the end):")
        print("      drill (price)   premium | contracts  started next tick  waited 2-3  waited >3  never started | "
              "mean wait of those that started")
        for sid, sp in cheap[:3]:
            for d in (0, 1, 2, 3):
                m = [c for c in cs if c["supplier"] == sid and 0 < c["sub"] <= T - 3
                     and (c["price"] - sp["price"] == d if d < 3 else c["price"] - sp["price"] >= 3)]
                if len(m) < 10:
                    continue
                w = [c["start"] - c["sub"] for c in m if c["start"] is not None]
                n = float(len(m))
                print("      %4d (%2d)      %s      | %6d        %5.1f%%          %5.1f%%      %5.1f%%       %5.1f%%      | %.2f" % (
                    sid, sp["price"], "+%d" % d if d < 3 else ">=3", len(m), 100 * sum(1 for x in w if x == 1) / n,
                    100 * sum(1 for x in w if 2 <= x <= 3) / n, 100 * sum(1 for x in w if x > 3) / n,
                    100 * (len(m) - len(w)) / n, sum(w) / max(1, len(w))))
        # tick-0 rush and working capital
        t0 = [c for c in cs if c["sub"] == 0]
        print("   tick 0: %d contracts, %d units/tick asked = %.0f%% of all capacity; on the cheapest drills: %d units/tick asked "
              "for %d of capacity; activated at tick 1: %.0f%% of the tick-0 units" % (
                  len(t0), sum(c["qty"] for c in t0), 100.0 * sum(c["qty"] for c in t0) / cap_total,
                  sum(c["qty"] for c in t0 if c["supplier"] in cheap_ids), sum(g.suppliers[s]["cap"] for s in cheap_ids),
                  100.0 * sum(c["qty"] for c in t0 if c["start"] == 1) / max(1, sum(c["qty"] for c in t0))))
        tbt = g.teams_by_tick()
        print("   cash path of the top 3 (balance at ticks 0, 2, 5, 10, 20, 50): " + "; ".join(
            "%s %s" % (g.label(t)[:22], [tbt[(k, t)]["balance"] for k in (0, 2, 5, 10, 20, 50) if (k, t) in tbt])
            for t in sorted(res, key=lambda t: -res[t])[:3]))
        # stockouts: ticks where a trading store sold less than willing demand
        short = defaultdict(lambda: [0, 0, 0])
        for s, o in owner.items():
            for t in range(1, T + 1):
                D = sum(sales[(t, s, z)][1] for z in g.store_zones[s])
                S = sum(sales[(t, s, z)][0] for z in g.store_zones[s])
                short[o][0] += 1
                if D > S:
                    short[o][1] += 1
                    short[o][2] += D - S
        print("   stockout store-ticks (sold < willing) and units missed: " + "; ".join(
            "%s %d/%d, %d u" % (g.label(t)[:18], short[t][1], short[t][0], short[t][2])
            for t in sorted(res, key=lambda t: -res[t])[:8] if t in short))


if __name__ == "__main__":
    main()
