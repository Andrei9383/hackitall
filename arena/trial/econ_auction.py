"""Q6 (card #129): the sale as the trial houses played it, and a replay of simple online bidding policies against it.

    python3 -I arena/trial/econ_auction.py [export_dir ...]

MEASURED: per round the winning bid, the runner-up's best bid, the number of bidders, the rivals that could still
bid (a free slot) and their cash; the price per ex-ante customer (qA) by quarter of the sale; each house's bids as a
share of the cash it held.

MODELLED (replay): a 21st house with 100,000 plays an online policy against the recorded bids. It wins a round when
its cap beats the recorded winning bid and pays `pay` x that bid + 1 (pay = 1.0: a perfect last-moment snipe;
1.1: a sealed bid 10 % above the rivals' top). The rivals' bids are NOT re-simulated: the house we displace would
bid again later with its cash intact, so later prices are somewhat higher than replayed (--inflate tests that).
Store value = G x qA x T, G = the game's median gross profit per ex-ante customer-tick (econ_stores.py).
"""
import os
import sys
from collections import defaultdict

sys.path.insert(0, os.path.dirname(os.path.abspath(__file__)))  # python3 -I drops the script's directory
from econ_common import games, pct
from econ_stores import store_table


def best_bids(a):
    best = {}
    for tm, amt, _ in a["bids"]:
        best[tm] = max(best.get(tm, 0), amt)
    return best


def describe(g, rows):
    start = g.cfg["startingBalance"]
    cash = defaultdict(lambda: start)
    have = defaultdict(int)
    teams = [t for t in g.team_name.values()]
    auction = g.auction()
    bidders_seen = set()
    for a in auction:
        bidders_seen |= set(best_bids(a))
    n = len(auction)
    print("  seq   qA  price  2nd  gap%%  bidders | rivals with a free slot (of %d that ever bid): n, median cash, max cash" % len(bidders_seen))
    quarters = defaultdict(list)
    share_first, share_second = defaultdict(list), defaultdict(list)
    for a, r in zip(auction, rows):
        live = [t for t in bidders_seen if have[t] < g.max_stores]
        lc = sorted(cash[t] for t in live)
        bb = best_bids(a)
        for tm, amt in bb.items():
            (share_first if have[tm] == 0 else share_second)[tm].append((amt / cash[tm], r["qA"], a["seq"], tm == a["winner"]))
        if a["winner"]:
            gap = 100.0 * (a["bid"] - r["second"]) / a["bid"]
            quarters[min(3, 4 * a["seq"] // n)].append((a["bid"] / r["qA"], len(bb), gap, a["bid"]))
        print("  %3d %4.0f %6d %6d %4.0f %3d      | %2d  %6d  %6d" % (
            a["seq"], r["qA"], a["bid"], r["second"], 100.0 * (a["bid"] - r["second"]) / a["bid"] if a["bid"] else 0,
            len(bb), len(live), pct(lc, .5) if lc else 0, lc[-1] if lc else 0))
        if a["winner"]:
            cash[a["winner"]] -= a["bid"]
            have[a["winner"]] += 1
    print("  -- price per ex-ante customer by quarter of the sale (winning bid / qA):")
    for q in range(4):
        v = quarters[q]
        if v:
            print("     Q%d: n %2d  median %6.1f  p25 %6.1f  p75 %6.1f | median bidders %.1f | winner's margin over the "
                  "runner-up: median %3.0f%% | median price %6d" % (q + 1, len(v), pct([x[0] for x in v], .5),
                                                                  pct([x[0] for x in v], .25), pct([x[0] for x in v], .75),
                                                                  pct([x[1] for x in v], .5), pct([x[2] for x in v], .5),
                                                                  pct([x[3] for x in v], .5)))
    print("  -- each house's best bid per round as a share of its cash (first store | second store): max share, "
          "and the share on its winning bids")
    for t in sorted(set(share_first) | set(share_second)):
        f, s = share_first.get(t, []), share_second.get(t, [])
        print("     %-28s first: n %2d max %.2f won %-18s | second: n %2d max %.2f won %s" % (
            g.label(t)[:28], len(f), max([x[0] for x in f] or [0]),
            ",".join("%.2f(q%.0f)" % (x[0], x[1]) for x in f if x[3]) or "-", len(s), max([x[0] for x in s] or [0]),
            ",".join("%.2f(q%.0f)" % (x[0], x[1]) for x in s if x[3]) or "-"))


def replay(g, rows, f1, sel, wc, pay=1.0, inflate=1.0, know_future=True, G=None, verbose=False):
    """Online policy:
      holding 0: bid when qA >= sel x (the 2nd best qA among this store and those to come); cap = f1 x (cash - 2 wc)
                 when this is not the last chance, raised to cash - 2 wc - 1 on the best store still for sale if f1 >= 1.
      holding 1: bid when qA >= sel x (the best qA among this store and those to come); cap = cash - wc.
      DNQ safety: with no store and <= 3 rounds left, cap = cash - wc on anything.
    know_future False: the stores to come are unknown (no membership): the reference is the best qA seen so far."""
    cash, held, paid = float(g.cfg["startingBalance"]), [], 0.0
    n = len(rows)
    seen = []
    for i, r in enumerate(rows):
        if len(held) >= g.max_stores:
            break
        q = r["qA"]
        seen.append(q)
        future = sorted([x["qA"] for x in rows[i:]], reverse=True) if know_future else sorted(seen, reverse=True)
        left = n - i
        price = r["price"] * (inflate if i > 0 else 1.0)
        if not held:
            ref = future[1] if len(future) > 1 else future[0]
            want = q >= sel * ref
            cap = f1 * (cash - 2 * wc)
            if left <= 3:
                want, cap = True, cash - wc
        else:
            ref = future[0]
            want = q >= sel * ref
            cap = cash - wc
            if left <= 2:
                want = True
        if not want:
            continue
        cost = pay * price + 1
        if cap >= cost:
            cash -= cost
            paid += cost
            held.append(r)
            if verbose:
                print("        won seq %d qA %.0f for %.0f (recorded winner %s at %d)" % (r["seq"], q, cost, r["owner"], r["price"]))
    qsum = sum(r["qA"] for r in held)
    value = (G or 11.0) * qsum * g.T - paid
    return qsum, paid, len(held), value


def frontier(g, rows, wc, pay):
    """Hindsight: the best pair of stores (bought in sale order) a house with the starting cash could have taken at
    `pay` x the recorded winning bids + 1, when its first store may cost at most f1 x (cash - 2 wc) and both together
    at most cash - 2 wc. Unsold stores cost the minimum bid. Returns {f1: (customers, cost, seq_i, seq_j)}."""
    start = g.cfg["startingBalance"]
    budget = start - 2 * wc
    cost = [pay * r["price"] + 1 if r["owner"] else g.cfg["auctionMinBid"] for r in rows]
    out = {}
    for f1 in (0.4, 0.5, 0.6, 0.7, 0.8, 0.9, 1.0):
        best = (0, 0, -1, -1)
        for i in range(len(rows)):
            if cost[i] > f1 * budget:
                continue
            for j in range(i + 1, len(rows)):
                if cost[i] + cost[j] <= budget:
                    q = rows[i]["qA"] + rows[j]["qA"]
                    if q > best[0] or (q == best[0] and cost[i] + cost[j] < best[1]):
                        best = (q, cost[i] + cost[j], i, j)
        out[f1] = best
    return out


def halves(g, rows):
    """Two-zone stores and the best single-zone stores: price by half of the sale."""
    n = len(rows)
    for lab, sel in (("two-zone stores", [r for r in rows if r["nz"] >= 2]),
                     ("single-zone stores with qA >= 150", [r for r in rows if r["nz"] == 1 and r["qA"] >= 150])):
        for h, name in ((0, "first half"), (1, "second half")):
            v = [r for r in sel if (r["seq"] >= n // 2) == bool(h)]
            sold = [r for r in v if r["owner"]]
            if v:
                print("     %-34s %-11s: n %d (unsold %d), qA median %3.0f, price median %6d (min %6d, max %6d), per customer "
                      "median %5.1f" % (lab, name, len(v), len(v) - len(sold), pct([r["qA"] for r in v], .5),
                                        pct([r["price"] for r in sold] or [0], .5), min([r["price"] for r in sold] or [0]),
                                        max([r["price"] for r in sold] or [0]),
                                        pct([r["price"] / r["qA"] for r in sold] or [0], .5)))


def main():
    args = [a for a in sys.argv[1:] if not a.startswith("--")]
    for g in games(args):
        rows = store_table(g)
        print("== %s (T=%d, max %d stores, %d s rounds)" % (g.name, g.T, g.max_stores, g.cfg["auctionRoundDurationSeconds"]))
        describe(g, rows)
        if g.max_stores < 2:
            continue
        alive = [r for r in rows if r["alive"]]
        G = pct([r["gross"] / (r["qA"] * g.T) for r in alive], .5)
        actual = defaultdict(float)
        for r in rows:
            if r["owner"]:
                actual[r["owner"]] += r["qA"]
        best = sorted(actual.items(), key=lambda kv: -kv[1])
        print("  -- what the houses really got (sum of qA): best %s; median %.0f" % (
            ", ".join("%s %.0f" % (g.label(k)[:26], v) for k, v in best[:4]), pct([v for _, v in best], .5)))
        print("  -- MEASURED: the same kind of store early and late in the sale")
        halves(g, rows)
        print("  -- MODELLED (hindsight): the best pair within the cash, by the cap on the FIRST store "
              "(f1 x (cash - 2 x 6,500)); customers / cost / sale positions")
        for pay in (1.0, 1.1):
            fr = frontier(g, rows, 6500, pay)
            print("     pay %.1fx: " % pay + "  ".join("f1 %.1f: %3.0f/%2.0fk/#%d+#%d" % (f1, v[0], v[1] / 1000, v[2], v[3])
                                                      for f1, v in fr.items()))
        print("  -- MODELLED: replay of a 21st house (value = %.2f x qA x T - paid; wc = cash kept per store)" % G)
        for pay, inflate, know in ((1.0, 1.0, True), (1.1, 1.0, True), (1.1, 1.25, True)):
            print("     pay %.1fx recorded bid, later prices x%.2f, stores to come %s:" % (
                pay, inflate, "known" if know else "UNKNOWN (reference = best seen so far)"))
            print("        f1\\sel " + " ".join("%14s" % ("sel %.2f" % s) for s in (0.5, 0.7, 0.85, 1.0)))
            for f1 in (0.4, 0.5, 0.6, 0.7, 0.8, 0.9, 1.0):
                cells = []
                for sel in (0.5, 0.7, 0.85, 1.0):
                    q, paid, k, val = replay(g, rows, f1, sel, 6500, pay, inflate, know, G)
                    cells.append("%3.0f/%2.0fk/%4.2fM" % (q, paid / 1000, val / 1e6))
                print("        %.1f    " % f1 + " ".join("%14s" % c for c in cells))
        print("     (cell = customers won / paid / value)")
        print("     detail, f1 0.5 sel 0.85 (spice-like) vs f1 0.8 sel 0.85, pay 1.1:")
        for f1 in (0.5, 0.8):
            print("      f1 %.1f:" % f1)
            replay(g, rows, f1, 0.85, 6500, 1.1, 1.0, True, G, verbose=True)


if __name__ == "__main__":
    main()
