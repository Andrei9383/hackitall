"""Q2 (card #129): profit decomposition per house, and what drove the final score.

    python3 -I arena/trial/econ_profit.py [export_dir ...] [--csv]

Per house (all MEASURED from the export): auction spend, contract spend (paid up front) and cancel refunds, revenue,
units bought / deliverable / sold / wasted (shelf overflow) / lost in the queue, average buy and sell price, fill rate
(sold / willing demand), store quality (customers per tick at equal ratings), rating path, first sale tick.
Cash identity checked: start - bids - contracts + refunds + revenue == final balance.
"""
import os
import sys
from collections import defaultdict

sys.path.insert(0, os.path.dirname(os.path.abspath(__file__)))  # python3 -I drops the script's directory
from econ_common import pct,  corr, games, ols, spearman


def refund(c, penalty):
    """ContractRefundCalculator.calculate for a CANCELLED contract."""
    if c["cancelled"] is None:
        return 0
    if c["start"] is None and c["cancelled"] >= c["end"]:
        return 0
    per_tick = c["price"] * c["qty"]
    remaining = c["dur"]
    if c["start"] is not None:
        remaining = max(0, c["dur"] - (c["cancelled"] - c["start"]))
    rc = per_tick * remaining
    pen = (rc // 100) * penalty + (rc % 100) * penalty // 100
    return max(0, min(per_tick * c["dur"], rc - pen))


def deliverable(c, T):
    """Ticks on which the contract can deliver: activation tick a, deliveries on a+1 .. end (or the cancel tick)."""
    if c["start"] is None:
        return 0
    last = min(c["end"], T)
    if c["cancelled"] is not None:
        last = min(last, c["cancelled"])
    return max(0, last - c["start"])


def store_quality(g, owned):
    """Customers per tick of each owned store if every OWNED store of a zone had the same rating."""
    q = {}
    for s in owned:
        q[s] = sum(g.zone_pop[z] / max(1, sum(1 for o in g.zone_stores[z] if o in owned)) for z in g.store_zones[s])
    return q


def decompose(g):
    owner = g.owner()
    sales, sbt, T = g.sales(), g.by_tick(), g.T
    quality = store_quality(g, set(owner))
    last_tick = max(t for (t, _) in sbt)
    teams = defaultdict(lambda: defaultdict(float))
    for a in g.auction():
        if a["winner"]:
            teams[a["winner"]]["bids"] += a["bid"]
            teams[a["winner"]]["stores"] += 1
    penalty = g.cfg["contractCancelPenaltyPercent"]
    for c in g.contracts():
        t = teams[c["team"]]
        t["contracts"] += 1
        t["paid"] += c["price"] * c["qty"] * c["dur"]
        t["units_paid"] += c["qty"] * c["dur"]
        t["refund"] += refund(c, penalty)
        d = deliverable(c, T)
        t["units_deliverable"] += c["qty"] * d
        t["deliverable_cost"] += c["qty"] * d * c["price"]
        if c["status"] == "CANCELLED":
            t["cancelled"] += 1
            t["units_cancelled"] += c["qty"] * (c["dur"] - d)
        else:
            t["units_queue_lost"] += c["qty"] * (c["dur"] - d)
            if c["start"] is None:
                t["never_started"] += 1
        t["dur_sum"] += c["dur"]
        t["qty_sum"] += c["qty"]
        t["premium_units"] += c["qty"] * c["dur"] * (c["price"] - g.suppliers[c["supplier"]]["price"])
        if c["status"] in ("ACTIVE", "QUEUED"):  # still live at the end: its refund value is in the score
            rem = c["dur"] if c["start"] is None else max(0, c["dur"] - (T - c["start"]))
            rc = c["price"] * c["qty"] * rem
            t["live_refund_value"] += rc - ((rc // 100) * penalty + (rc % 100) * penalty // 100)
    for (tick, s, z), (sold, dem, rev) in sales.items():
        o = owner.get(s)
        if not o:
            continue
        t = teams[o]
        t["sold"] += sold
        t["willing"] += dem
        t["revenue"] += rev
        if sold and not t["first_sale"]:
            t["first_sale"] = tick
        if sold:
            t["first_sale"] = min(t["first_sale"], tick)
    for s, o in owner.items():
        t = teams[o]
        t["end_stock"] += sbt[(last_tick, s)]["stock"]
        t["quality"] += quality[s]
        t["shelf"] += g.shelf[s]
        rs = [sbt[(k, s)]["rating"] for k in range(1, last_tick + 1)]
        t["rating_mean"] += sum(rs) / len(rs)
        t["rating_end"] += rs[-1]
        t["rating_q1"] += sum(rs[: T // 4]) / (T // 4)
    res = {r["TEAM_NAME"]: r for r in g.db("team_results")}
    out = []
    for name, t in teams.items():
        r = res.get(name)
        if r is None:
            continue
        n = max(1, t["stores"])
        t["rating_mean"] /= n
        t["rating_end"] /= n
        t["rating_q1"] /= n
        t["score"] = int(r["FINAL_SCORE"])
        t["balance"] = int(r["BALANCE"])
        t["cash_check"] = g.cfg["startingBalance"] - t["bids"] - t["paid"] + t["refund"] + t["revenue"] - t["balance"]
        t["overflow"] = t["units_deliverable"] - t["sold"] - t["end_stock"]
        t["sell_price"] = t["revenue"] / t["sold"] if t["sold"] else 0
        t["buy_price"] = t["paid"] / t["units_paid"] if t["units_paid"] else 0
        t["cogs_per_sold"] = (t["paid"] - t["refund"]) / t["sold"] if t["sold"] else 0
        t["fill"] = t["sold"] / t["willing"] if t["willing"] else 0
        t["sold_per_cust"] = t["sold"] / (t["quality"] * T) if t["quality"] else 0
        t["name"] = name
        out.append(t)
    # houses with no store and no contract
    for name, r in res.items():
        if name not in teams:
            out.append(defaultdict(float, name=name, score=int(r["FINAL_SCORE"]), balance=int(r["BALANCE"])))
    out.sort(key=lambda t: -t["score"])
    return out


COLS = [("score", "%8d"), ("stores", "%2d"), ("bids", "%6d"), ("quality", "%6.0f"), ("shelf", "%5d"),
        ("revenue", "%8d"), ("paid", "%8d"), ("refund", "%7d"), ("sold", "%7d"), ("sell_price", "%5.2f"),
        ("buy_price", "%5.2f"), ("cogs_per_sold", "%5.2f"), ("fill", "%5.3f"), ("overflow", "%7d"),
        ("units_queue_lost", "%7d"), ("units_cancelled", "%7d"), ("end_stock", "%5d"), ("contracts", "%4d"),
        ("rating_q1", "%4.2f"), ("rating_mean", "%4.2f"), ("first_sale", "%3d"), ("sold_per_cust", "%5.3f"),
        ("cash_check", "%4d")]
HEAD = {"sell_price": "sellP", "buy_price": "buyP", "cogs_per_sold": "cogs/u", "units_queue_lost": "queueL",
        "units_cancelled": "cancelU", "rating_q1": "rQ1", "rating_mean": "rAvg", "first_sale": "t1",
        "sold_per_cust": "u/cust", "cash_check": "chk", "end_stock": "endSt", "contracts": "ctr"}


def families(g, act):
    """Within a family the code is the same: what separates the clones? And the winner against the median house."""
    for t in act:
        t["ppc"] = (t["score"] - g.cfg["startingBalance"] + t["bids"]) / (t["quality"] * g.T)
    print("  -- profit per customer-tick = (score - start + bids) / (quality x T), best first: " + ", ".join(
        "%s %.1f" % (t["name"].replace("Team ", ""), t["ppc"]) for t in sorted(act, key=lambda t: -t["ppc"])))
    fam = defaultdict(list)
    for t in act:
        fam[g.family(t["name"])].append(t)
    for f, v in sorted(fam.items()):
        if len(v) < 3:
            continue
        q = [t["quality"] for t in v]
        b, r2, _ = ols([[1.0, x] for x in q], [t["score"] for t in v])
        print("     family %s (%d houses): score ~ quality R2 %.2f, slope %.0f; quality %.0f-%.0f; profit per customer-tick "
              "%.1f-%.1f; sell price %.1f-%.1f; cost per sold unit %.2f-%.2f" % (
                  f, len(v), r2, b[1], min(q), max(q), min(t["ppc"] for t in v), max(t["ppc"] for t in v),
                  min(t["sell_price"] for t in v), max(t["sell_price"] for t in v),
                  min(t["cogs_per_sold"] for t in v), max(t["cogs_per_sold"] for t in v)))
    w = max(act, key=lambda t: t["score"])
    mq, mp, mb = pct([t["quality"] for t in act], .5), pct([t["ppc"] for t in act], .5), pct([t["bids"] for t in act], .5)
    mc, bc = pct([t["cogs_per_sold"] for t in act], .5), min(t["cogs_per_sold"] for t in act)
    print("     winner %s against the median house: quality %.0f vs %.0f = %+.0f score at the median profit per "
          "customer-tick (%.2f); its own %.2f (rank %d of %d) = %+.0f; bids %+.0f" % (
              g.label(w["name"]), w["quality"], mq, (w["quality"] - mq) * mp * g.T, mp, w["ppc"],
              1 + sum(1 for t in act if t["ppc"] > w["ppc"]), len(act), (w["ppc"] - mp) * w["quality"] * g.T, mb - w["bids"]))
    print("     winner's cost per sold unit %.2f vs median %.2f and best %.2f: %+.0f / %+.0f score left on the table" % (
        w["cogs_per_sold"], mc, bc, (w["cogs_per_sold"] - mc) * w["sold"], (w["cogs_per_sold"] - bc) * w["sold"]))


def ramp(g, act):
    """The first ticks: cash left after the sale against how fast the shelves fill."""
    owner, sales, sbt, tbt = g.owner(), g.sales(), g.by_tick(), g.teams_by_tick()
    cs = g.contracts()
    print("  -- opening (ticks 1-10): house, cash at tick 0, willing, fill, average price | fill ticks 11-30 | "
          "rating at tick 30 | durations of the contracts signed at ticks 0-1")
    xs, ys = [], []
    for t in act:
        st = [s for s, o in owner.items() if o == t["name"]]

        def agg(a, b):
            D = S = R = 0
            for k in range(a, b + 1):
                for s in st:
                    for z in g.store_zones[s]:
                        q, d, r = sales[(k, s, z)]
                        D += d
                        S += q
                        R += r
            return D, S, R
        D1, S1, R1 = agg(1, 10)
        D2, S2, _ = agg(11, 30)
        cash = tbt[(0, t["name"])]["balance"]
        xs.append(cash)
        ys.append(S1 / max(1, D1))
        print("     %-28s %6d %6d  %.2f  %5.1f | %.3f | %.2f | %s" % (
            g.label(t["name"])[:28], cash, D1, S1 / max(1, D1), R1 / max(1, S1), S2 / max(1, D2),
            sum(sbt[(30, s)]["rating"] for s in st) / len(st),
            sorted(c["dur"] for c in cs if c["team"] == t["name"] and c["sub"] <= 1)[:8]))
    print("     corr(cash after the sale, fill in ticks 1-10) = %+.2f" % corr(xs, ys))


def main():
    csv_out = "--csv" in sys.argv
    pooled = []
    for g in games():
        teams = decompose(g)
        print("== %s (T=%d, reservation %.2f, cheapest drill %d)" % (g.name, g.T, g.reservation, g.min_wholesale))
        widths = [max(len(HEAD.get(c, c)), len(f % 0)) for c, f in COLS]
        print(("%-28s " % "house") + " ".join(HEAD.get(c, c).rjust(w) for (c, _), w in zip(COLS, widths)))
        for t in teams:
            print(("%-28s " % g.label(t["name"])[:28]) + " ".join((f % t[c]).rjust(w) for (c, f), w in zip(COLS, widths)))
        act = [t for t in teams if t["sold"] > 0.2 * max(x["sold"] for x in teams)]  # houses that really traded
        print("  -- drivers among the %d houses that traded (score vs ...):" % len(act))
        y = [t["score"] for t in act]
        for c in ("quality", "shelf", "bids", "sell_price", "cogs_per_sold", "fill", "rating_q1", "rating_mean",
                  "first_sale", "sold_per_cust", "overflow"):
            x = [t[c] for t in act]
            print("     %-14s pearson %+.2f  spearman %+.2f" % (c, corr(x, y), spearman(x, y)))
        # decomposition identity: profit = quality*T * u/cust * (sellP - cogs/u) - bids
        for t in act:
            t["g"] = g.name
            t["margin"] = t["sell_price"] - t["cogs_per_sold"]
            t["T"] = g.T
            t["rel_price"] = t["sell_price"] / g.reservation
        pooled += act
        X = [[1.0, t["quality"], t["margin"], t["sold_per_cust"]] for t in act]
        try:
            beta, r2, se = ols(X, y)
            print("     OLS score ~ 1 + quality + margin + units/customer: R2 %.3f; beta %s; se %s" % (
                r2, ["%.0f" % b for b in beta], ["%.0f" % s for s in se]))
            for c, i in (("quality", 1), ("margin", 2), ("sold_per_cust", 3)):
                xs = [t[c] for t in act]
                m = sum(xs) / len(xs)
                sd = (sum((v - m) ** 2 for v in xs) / len(xs)) ** 0.5
                print("        1 sd of %-14s (%.3g) = %+9.0f score" % (c, sd, beta[i] * sd))
            beta, r2, _ = ols([[1.0, t["quality"]] for t in act], y)
            print("     OLS score ~ quality alone: R2 %.3f, slope %.0f per customer/tick" % (r2, beta[1]))
        except ValueError as e:
            print("     OLS failed:", e)
        families(g, act)
        ramp(g, act)
        if csv_out:
            print("house," + ",".join(c for c, _ in COLS))
            for t in teams:
                print(g.label(t["name"]) + "," + ",".join(str(t[c]) for c, _ in COLS))
    # log-decomposition of score across the two 500-tick games: ln(gross) = ln quality + ln u/cust + ln margin
    import math
    big = [t for t in pooled if t["T"] == 500]
    if big:
        print("== variance decomposition, 500-tick games pooled (%d houses that traded)" % len(big))
        print("   gross = quality x T x units/customer x margin  (score = start + gross - bids), so")
        print("   ln gross = ln quality + ln(units/customer) + ln margin: share of var(ln gross) by covariance")
        lg = [math.log(max(1.0, t["score"] - 100000 + t["bids"])) for t in big]
        parts = {"quality": [math.log(t["quality"]) for t in big],
                 "units/customer": [math.log(t["sold_per_cust"]) for t in big],
                 "margin": [math.log(t["margin"]) for t in big]}
        m = sum(lg) / len(lg)
        var = sum((v - m) ** 2 for v in lg) / len(lg)
        for k, v in parts.items():
            mv = sum(v) / len(v)
            cov = sum((a - mv) * (b - m) for a, b in zip(v, lg)) / len(lg)
            print("     %-15s %5.1f%%   (sd of ln %.3f)" % (k, 100 * cov / var, (sum((a - mv) ** 2 for a in v) / len(v)) ** 0.5))
        print("     sd of ln gross %.3f; bids: mean %.0f, sd %.0f = %.2f%% of the mean score" % (
            var ** 0.5, sum(t["bids"] for t in big) / len(big),
            (sum((t["bids"] - sum(x["bids"] for x in big) / len(big)) ** 2 for t in big) / len(big)) ** 0.5,
            100 * (sum((t["bids"] - sum(x["bids"] for x in big) / len(big)) ** 2 for t in big) / len(big)) ** 0.5
            / (sum(t["score"] for t in big) / len(big))))


if __name__ == "__main__":
    main()
