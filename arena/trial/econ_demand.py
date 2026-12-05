"""Q1 (card #129): replay the engine's demand, sales and rating formulas on the trial exports and report residuals.

    python3 -I arena/trial/econ_demand.py [export_dir ...]

Formulas checked (SimulationEngine.simulateShopping / updateRatings), per tick t, with ratings as of the end of t-1:
  customers(s,z) = round(pop_z * r_s / sum of r over OWNED stores of z)
  pool(s,z)      = round(customers * demandPerCustomer)
  willing(s,z)   = round(pool * max(0, 1 - price_s / (k * mean supplier price)))      = ITEMS_DEMANDED
  sold(s,.)      = largest-remainder proportional split of min(stock, sum willing)   = ITEMS_SOLD
  rating'        = clamp(r + fulfil + price), fulfil = (f-0.8)*0.02 if f >= 0.8 else -(0.8-f)*0.05, f = sold/willing,
                   price = sum_z (sold_sz / sold_s) * (avg_z - p_s)/avg_z * 0.05, avg_z = sales-weighted mean price of
                   the zone, only where >= 2 stores sold in z.
"""
import os
import sys
from collections import defaultdict

sys.path.insert(0, os.path.dirname(os.path.abspath(__file__)))  # python3 -I drops the script's directory
from econ_common import games, jround, pct


def alloc(stock, demand):
    out = [0] * len(demand)
    tot = sum(demand)
    if tot == 0 or stock == 0:
        return out
    avail = min(stock, tot)
    left = avail
    rem = []
    for i, d in enumerate(demand):
        n = avail * d
        out[i] = n // tot
        left -= out[i]
        rem.append(n % tot)
    order = sorted(range(len(demand)), key=lambda i: (-rem[i], i))
    for i in range(left):
        out[order[i]] += 1
    return out


def check(g):
    cfg = g.cfg
    sales, sbt = g.sales(), g.by_tick()
    owner = g.owner()
    owned = set(owner)
    ticks = sorted({t for (t, _, _) in sales})
    n = dict(rows=0, dem_exact=0, dem_checked=0, sold_exact=0, sold_checked=0, rat_checked=0)
    dem_res, rat_res, price_lag = [], [], defaultdict(int)
    worst = []
    for t in ticks:
        zone_sold = defaultdict(list)  # zone -> [(store, qty, price)]
        pred_dem = {}
        for z, members in g.zone_stores.items():
            mem = [s for s in members if s in owned]
            if not mem:
                continue
            tot = sum(sbt[(t - 1, s)]["rating"] for s in mem)
            for s in mem:
                key = (t, s, z)
                if key not in sales:
                    continue
                sold, dem, rev = sales[key]
                n["rows"] += 1
                r = sbt[(t - 1, s)]["rating"]
                cust = jround(g.zone_pop[z] * r / tot) if tot > 0 else g.zone_pop[z] // len(mem)
                pool = jround(cust * g.dpc)
                # price in force: revenue/sold is exact when something sold; else the snapshots
                if sold > 0:
                    p = rev / sold
                    for lag, name in ((0, "same"), (1, "prev")):
                        q = sbt[(t - lag, s)]["price"]
                        if q is not None and abs(q - p) < 1e-9:
                            price_lag[name] += 1
                    cands = [p]
                else:
                    cands = [sbt[(t - lag, s)]["price"] for lag in (0, 1)]
                    cands = [0 if c is None else c for c in cands]
                preds = [jround(pool * max(0.0, 1 - c / g.reservation)) for c in cands]
                n["dem_checked"] += 1
                best = min(preds, key=lambda v: abs(v - dem))
                pred_dem[(s, z)] = best
                if best == dem:
                    n["dem_exact"] += 1
                else:
                    worst.append((abs(best - dem), t, s, z, dem, best, r, cands))
                dem_res.append(dem - best)
                if sold > 0:
                    zone_sold[z].append((s, sold, rev / sold))
        # sold allocation and rating, per store
        avg = {}
        for z, lst in zone_sold.items():
            if len(lst) >= 2:
                units = sum(q for _, q, _ in lst)
                avg[z] = sum(q * p for _, q, p in lst) / units
        for s in owned:
            zs = [z for z in g.store_zones[s] if (t, s, z) in sales]
            if not zs:
                continue
            dem = [sales[(t, s, z)][1] for z in zs]
            sold = [sales[(t, s, z)][0] for z in zs]
            stock_after = sbt[(t, s)]["stock"]
            stock_before = stock_after + sum(sold)  # after this tick's deliveries
            pred = alloc(stock_before, dem)
            n["sold_checked"] += 1
            if pred == sold:
                n["sold_exact"] += 1
            D, S = sum(dem), sum(sold)
            r0, r1 = sbt[(t - 1, s)]["rating"], sbt[(t, s)]["rating"]
            if D > 0:
                f = S / D
                tgt = cfg["fulfillmentTarget"]
                fd = (f - tgt) * cfg["fulfillmentRewardScale"] if f >= tgt else -(tgt - f) * cfg["stockoutPenaltyScale"]
            else:
                fd = 0.0
            pd = 0.0
            if S > 0:
                for z, q in zip(zs, sold):
                    if q > 0 and z in avg:
                        p = sales[(t, s, z)][2] / q
                        pd += (q / S) * (avg[z] - p) / avg[z] * cfg["ratingDeltaScale"]
            want = min(cfg["maxRating"], max(cfg["minRating"], r0 + fd + pd))
            n["rat_checked"] += 1
            rat_res.append(r1 - want)
    return n, dem_res, rat_res, price_lag, sorted(worst, reverse=True)[:5]


def closed_loop(g):
    """The same formulas with the MODEL's own ratings (3.0 at tick 0, updated every tick from the sales rows only):
    the snapshots' ratings are not used, so a late snapshot cannot produce a residual."""
    cfg = g.cfg
    sales, sbt = g.sales(), g.by_tick()
    owned = set(g.owner())
    rating = {s: cfg["initialRating"] for s in owned}
    ticks = sorted({t for (t, _, _) in sales})
    exact = total = unknown_price = 0
    max_res = 0
    for t in ticks:
        zone_sold = defaultdict(list)
        for z, members in g.zone_stores.items():
            mem = [s for s in members if s in owned]
            if not mem:
                continue
            tot = sum(rating[s] for s in mem)
            for s in mem:
                sold, dem, rev = sales[(t, s, z)]
                cust = jround(g.zone_pop[z] * rating[s] / tot) if tot > 0 else g.zone_pop[z] // len(mem)
                pool = jround(cust * g.dpc)
                if sold > 0:
                    cands = [rev / sold]
                    zone_sold[z].append((s, sold, rev / sold))
                else:
                    cands = [0 if c is None else c for c in (sbt[(t - lag, s)]["price"] for lag in (0, 1))]
                    if len(set(cands)) > 1:
                        unknown_price += 1
                preds = [jround(pool * max(0.0, 1 - c / g.reservation)) for c in cands]
                best = min(preds, key=lambda v: abs(v - dem))
                total += 1
                exact += best == dem
                max_res = max(max_res, abs(best - dem))
        avg = {z: sum(q * p for _, q, p in l) / sum(q for _, q, _ in l) for z, l in zone_sold.items() if len(l) >= 2}
        for s in owned:
            zs = g.store_zones[s]
            dem = [sales[(t, s, z)][1] for z in zs]
            sold = [sales[(t, s, z)][0] for z in zs]
            D, S = sum(dem), sum(sold)
            fd = 0.0
            if D > 0:
                f = S / D
                tgt = cfg["fulfillmentTarget"]
                fd = (f - tgt) * cfg["fulfillmentRewardScale"] if f >= tgt else -(tgt - f) * cfg["stockoutPenaltyScale"]
            pd = 0.0
            if S > 0:
                for z, q in zip(zs, sold):
                    if q > 0 and z in avg:
                        pd += (q / S) * (avg[z] - sales[(t, s, z)][2] / q) / avg[z] * cfg["ratingDeltaScale"]
            rating[s] = min(cfg["maxRating"], max(cfg["minRating"], rating[s] + fd + pd))
    end = max(abs(rating[s] - sbt[(ticks[-1], s)]["rating"]) for s in owned)
    return exact, total, max_res, unknown_price, end


def main():
    for g in games():
        ex, tot, mx, unk, end = closed_loop(g)
        print("== %s: CLOSED LOOP (model ratings from tick 0, no snapshot ratings): ITEMS_DEMANDED exact %d / %d "
              "(%.4f%%), max |residual| %d; rows with sold=0 and a price change that tick: %d; "
              "max |model rating - snapshot rating| at the last tick: %.2e" % (
                  g.name, ex, tot, 100.0 * ex / tot, mx, unk, end))
        n, dem_res, rat_res, lag, worst = check(g)
        print("   open loop (snapshot ratings, late snapshots show as residuals): %s (T=%d, reservation %.3f = %g x mean wholesale %.3f)" % (g.name, g.T, g.reservation, g.k,
                                                                         g.avg_wholesale))
        print("  store-zone-tick rows: %d" % n["rows"])
        print("  ITEMS_DEMANDED exact: %d / %d (%.3f%%); residual mean %.4f, max |res| %d" % (
            n["dem_exact"], n["dem_checked"], 100.0 * n["dem_exact"] / max(1, n["dem_checked"]),
            sum(dem_res) / max(1, len(dem_res)), max(map(abs, dem_res)) if dem_res else 0))
        print("  ITEMS_SOLD split exact (stock = stock_after + sold): %d / %d" % (n["sold_exact"], n["sold_checked"]))
        a = sorted(abs(r) for r in rat_res)
        print("  rating update: n=%d, |residual| median %.2e, p99 %.2e, max %.2e, exact(<1e-9) %.3f%%" % (
            len(a), pct(a, 0.5), pct(a, 0.99), a[-1] if a else 0, 100.0 * sum(1 for v in a if v < 1e-9) / max(1, len(a))))
        print("  unit price paid equals the snapshot price of: same tick %d rows, previous tick %d rows" % (
            lag["same"], lag["prev"]))
        for w in worst:
            print("    worst demand miss: |d|=%d tick %d store %d zone %d observed %d predicted %d rating %.3f prices %s" % w)


if __name__ == "__main__":
    main()
