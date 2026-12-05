"""Q3 (card #129): what each store produced (ex post) against what it cost in the auction, and which features known
at auction time predicted it.

    python3 -I arena/trial/econ_stores.py [export_dir ...]

MEASURED per store: revenue, units, contract spend net of refunds (contracts name their store), gross profit, the
auction price, the position in the sale. Features known when the store is on sale: shelf, its zones' populations,
the number of stores in those zones, qA = sum over its zones of population / stores of the zone ("customers per tick
if every store of the zone is bought and all ratings are equal"), and qS = the same counting only the stores sold
so far plus this one plus the stores still to come (what a bot can compute during the sale: here equal to qA).
qP = ex post: population / OWNED stores of the zone (known only after the sale).
"""
import os
import sys
from collections import defaultdict

sys.path.insert(0, os.path.dirname(os.path.abspath(__file__)))  # python3 -I drops the script's directory
from econ_common import corr, games, ols, pct, spearman
from econ_profit import refund


def store_table(g):
    owner = g.owner()
    owned = set(owner)
    sales = g.sales()
    rev, units, willing = defaultdict(int), defaultdict(int), defaultdict(int)
    for (t, s, z), (q, d, r) in sales.items():
        rev[s] += r
        units[s] += q
        willing[s] += d
    cost = defaultdict(int)
    pen = g.cfg["contractCancelPenaltyPercent"]
    for c in g.contracts():
        cost[c["store"]] += c["price"] * c["qty"] * c["dur"] - refund(c, pen)
    sbt = g.by_tick()
    last = max(t for (t, _) in sbt)
    out = []
    auction = g.auction()
    n = len(auction)
    for a in auction:
        s = a["store"]
        zs = g.store_zones[s]
        row = dict(game=g.name, T=g.T, store=s, name=g.store_name[s], seq=a["seq"], seq_frac=a["seq"] / max(1, n - 1),
                   shelf=g.shelf[s], nz=len(zs), pop=sum(g.zone_pop[z] for z in zs),
                   nstores=sum(len(g.zone_stores[z]) for z in zs) / len(zs),
                   qA=sum(g.zone_pop[z] / len(g.zone_stores[z]) for z in zs),
                   qP=sum(g.zone_pop[z] / max(1, sum(1 for o in g.zone_stores[z] if o in owned)) for z in zs),
                   owner=a["winner"], price=a["bid"], nbidders=len({b[0] for b in a["bids"]}),
                   second=sorted({b[0]: 0 for b in a["bids"]} and
                                 [max(x[1] for x in a["bids"] if x[0] == tm) for tm in {b[0] for b in a["bids"]}],
                                 reverse=True)[1:2],
                   revenue=rev[s], units=units[s], cost=cost[s], gross=rev[s] - cost[s],
                   fill=units[s] / willing[s] if willing[s] else 0,
                   rating_mean=sum(sbt[(t, s)]["rating"] for t in range(1, last + 1)) / last if s in owned else 0)
        row["second"] = row["second"][0] if row["second"] else 0
        row["alive"] = bool(a["winner"]) and units[s] > 0.2 * g.T * row["qP"] * 0.3  # the owner really traded
        out.append(row)
    return out


def fit(rows, y, feats, label):
    X = [[1.0] + [r[f] for f in feats] for r in rows]
    Y = [r[y] for r in rows]
    beta, r2, se = ols(X, Y)
    res = [Y[i] - sum(b * x for b, x in zip(beta, X[i])) for i in range(len(Y))]
    mape = sum(abs(e) / max(1.0, Y[i]) for i, e in enumerate(res)) / len(Y)
    print("   %-38s R2 %.3f  MAPE %4.1f%%  %s" % (label, r2, 100 * mape, "  ".join(
        "%s %.4g (se %.2g)" % (n, b, s) for n, b, s in zip(["const"] + feats, beta, se))))
    return beta, r2


def neighbours(g, rows):
    """MEASURED: customers a store really served (snapshot ratings) against its equal share, with its neighbours."""
    owner, sbt, T = g.owner(), g.by_tick(), g.T
    mean_r = {s: sum(sbt[(t, s)]["rating"] for t in range(1, T + 1)) / T for s in owner}
    out = []
    for r in rows:
        s = r["store"]
        if not r["alive"]:
            continue
        got = 0.0
        weak = []
        for z in g.store_zones[s]:
            mem = [m for m in g.zone_stores[z] if m in owner]
            got += sum(g.zone_pop[z] * sbt[(t, s)]["rating"] / sum(sbt[(t, m)]["rating"] for m in mem)
                       for t in range(1, T + 1)) / T
            weak += ["%s %.2f" % (owner[m].replace("Team ", ""), mean_r[m]) for m in mem if m != s and mean_r[m] < 2.0]
        out.append((got / r["qP"], s, r["owner"], r["qP"], got, weak))
    out.sort(reverse=True)
    print("     customers served / equal share (snapshot ratings), the 6 highest, with neighbours whose mean rating is "
          "under 2:")
    for ratio, s, o, q, got, weak in out[:6]:
        print("        store %d (%s): %.0f served against %.0f = %.2fx; weak neighbours: %s" % (
            s, o, got, q, ratio, ", ".join(weak) or "none"))
    w = [x[0] for x in out if x[5]]
    n = [x[0] for x in out if not x[5]]
    if w and n:
        print("        with a weak neighbour: %d stores, median %.2fx; without: %d stores, median %.2fx" % (
            len(w), pct(w, .5), len(n), pct(n, .5)))


def main():
    allrows = []
    for g in games():
        rows = store_table(g)
        allrows += rows
        print("== %s (T=%d): stores in sale order" % (g.name, g.T))
        print("seq store shelf nz  pop  qA   qP  owner       price second bidders   revenue    gross gross/price  fill rAvg")
        for r in rows:
            print("%3d %5d %5d %2d %4d %4.0f %4.0f  %-10s %6d %6d %3d %10d %9d %8s  %.3f %.2f%s" % (
                r["seq"], r["store"], r["shelf"], r["nz"], r["pop"], r["qA"], r["qP"], r["owner"] or "-", r["price"],
                r["second"], r["nbidders"], r["revenue"], r["gross"],
                "%.1fx" % (r["gross"] / r["price"]) if r["price"] > 0 else "-", r["fill"], r["rating_mean"],
                "" if r["alive"] or not r["owner"] else "   (owner did not trade)"))
        alive = [r for r in rows if r["alive"]]
        sold = [r for r in rows if r["owner"]]
        print("  -- value: %d stores whose owner traded" % len(alive))
        for f in ("qA", "qP", "pop", "shelf", "nz", "nstores", "seq", "price"):
            print("     gross vs %-8s pearson %+.2f spearman %+.2f" % (f, corr([r[f] for r in alive], [r["gross"] for r in alive]),
                                                                    spearman([r[f] for r in alive], [r["gross"] for r in alive])))
        fit(alive, "gross", ["qA"], "gross ~ qA")
        fit(alive, "gross", ["qP"], "gross ~ qP (ex post)")
        fit(alive, "gross", ["qA", "shelf"], "gross ~ qA + shelf")
        fit(alive, "gross", ["qA", "nz"], "gross ~ qA + two-zone")
        fit(alive, "gross", ["qA", "seq_frac"], "gross ~ qA + position")
        gq = [r["gross"] / (r["qP"] * g.T) for r in alive]
        print("     gross per (ex-post customer x tick): median %.2f, p10 %.2f, p90 %.2f" % (pct(gq, .5), pct(gq, .1), pct(gq, .9)))
        gq = [r["gross"] / (r["qA"] * g.T) for r in alive]
        print("     gross per (ex-ante customer x tick): median %.2f, p10 %.2f, p90 %.2f" % (pct(gq, .5), pct(gq, .1), pct(gq, .9)))
        print("  -- price: %d stores sold" % len(sold))
        for f in ("qA", "pop", "shelf", "nz", "seq", "nbidders"):
            print("     price vs %-8s pearson %+.2f spearman %+.2f" % (f, corr([r[f] for r in sold], [r["price"] for r in sold]),
                                                                    spearman([r[f] for r in sold], [r["price"] for r in sold])))
        fit(sold, "price", ["qA", "seq_frac"], "price ~ qA + position")
        fit(sold, "price", ["qA", "seq_frac", "nbidders"], "price ~ qA + position + bidders")
        ppc = [r["price"] / r["qA"] for r in sold]
        half = len(rows) // 2
        for lab, sel in (("first half", [r for r in sold if r["seq"] < half]), ("second half", [r for r in sold if r["seq"] >= half])):
            v = [r["price"] / r["qA"] for r in sel]
            print("     price per ex-ante customer, %-11s: n %2d median %6.1f mean %6.1f; median bidders %.1f; "
                  "gross/price median %.0fx" % (lab, len(v), pct(v, .5), sum(v) / max(1, len(v)),
                                                 pct([r["nbidders"] for r in sel], .5),
                                                 pct([r["gross"] / r["price"] for r in sel if r["alive"]] or [0], .5)))
        print("     unsold stores: %s" % (", ".join("seq %d qA %.0f" % (r["seq"], r["qA"]) for r in rows if not r["owner"]) or "none"))
        top = sorted(rows, key=lambda r: -r["qA"])[:8]
        print("     the 8 best stores by qA: " + "; ".join("qA %.0f seq %d %s %d" % (r["qA"], r["seq"], (r["owner"] or "unsold")[5:], r["price"]) for r in top))
        # the distribution of winning bids, and what a given cap would have won
        pr = [r["price"] for r in sold]
        al = [r for r in alive if r["price"] > 0]
        print("     winning bids: mean %.0f, median %.0f, max %d; the room spent %.1f%% of its cash; gross of all stores / "
              "all bids %.1fx; worst store %.1fx" % (
                  sum(pr) / len(pr), pct(pr, .5), max(pr), 100.0 * sum(pr) / (len(g.team_name) * g.cfg["startingBalance"]),
                  sum(r["gross"] for r in al) / sum(r["price"] for r in al), min(r["gross"] / r["price"] for r in al)))
        for lab, sel in (("two-zone", lambda r: r["nz"] >= 2), ("single-zone", lambda r: r["nz"] == 1)):
            for h, hl in ((0, "first half"), (1, "second half")):
                v = [r for r in sold if sel(r) and (r["seq"] >= half) == bool(h)]
                if v:
                    print("     %-11s %-11s: %2d sold; a bid of 43.3k / 52k / 60k / 65k / 71k wins %s of them" % (
                        lab, hl, len(v), " / ".join(str(sum(1 for r in v if r["price"] < c))
                                                    for c in (43300, 52000, 60000, 65000, 71000))))
        neighbours(g, rows)
    big = [r for r in allrows if r["alive"] and r["T"] == 500]
    if big:
        print("== pooled 500-tick games: %d stores" % len(big))
        for r in big:
            r["qA_T"] = r["qA"] * r["T"]
        fit(big, "gross", ["qA"], "gross ~ qA")
        fit(big, "gross", ["qA", "nz"], "gross ~ qA + two-zone")
        fit(big, "gross", ["qP"], "gross ~ qP")


if __name__ == "__main__":
    main()
