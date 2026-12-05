"""Counterplay design (card #129): rival bid rules as measured, and what a spice-like bidder should do against them.

    python3 -I arena/trial/econ_counter.py [export_dir ...]

MEASURED
  - every house's final bid per round with its features: store customers (qA), slots held, cash, amount, amount per
    customer, share of cash, ms before the round's end, whether the bid was visible 175 ms before the end (where
    spice's sealed bid lands) and whether it won; per-family summaries.
MODELLED
  - replay of a stylised spice (wanted rule, store-1 limit, pays its limit on a contested round, topLift, a
    dominant-store rule, a cheap-partner rule) against the recorded sales, no cascade (the house we beat does not
    bid again), as recorded and with the top store at 79,200 / every price x1.25 / x0.75; the hindsight best pair.
  - the opening: cash growth by first-contract duration, and the unit cost of the +0 / +1 / +2 offers on a full drill.
"""
import datetime
import os
import sys
from collections import defaultdict

sys.path.insert(0, os.path.dirname(os.path.abspath(__file__)))  # python3 -I drops the script's directory
from econ_common import games, pct
from econ_stores import store_table

WC = 6500.0          # cash kept per store for the first contracts (spice: workingCapitalTicks 3)
SPICE_MS = 175.0     # spice's sealed bid lands about this long before the round's end (hiddenTargetMs)


def ts(x):
    x = x.replace("T", " ").replace("Z", "")
    if "." in x:
        a, b = x.split(".")
        return datetime.datetime.strptime(a + "." + (b + "000000")[:6], "%Y-%m-%d %H:%M:%S.%f")
    return datetime.datetime.strptime(x, "%Y-%m-%d %H:%M:%S")


def bids_table(g, rows):
    """One row per (round, house): its last bid, with what it knew and held."""
    byseq = {r["seq"]: r for r in rows}
    cash = defaultdict(lambda: float(g.cfg["startingBalance"]))
    hold = defaultdict(int)
    out = []
    n = len(rows)
    for a in g.auction():
        r = byseq[a["seq"]]
        end = ts(a["end"])
        last, cnt = {}, defaultdict(int)
        for t, amt, when in a["bids"]:
            last[t] = (amt, (end - ts(when)).total_seconds() * 1000.0)
            cnt[t] += 1
        for t, (amt, ms) in last.items():
            before = max([x for tt, x, w in a["bids"] if tt != t and (end - ts(w)).total_seconds() * 1000.0 > ms] or [0])
            out.append(dict(team=t, seq=a["seq"], pos=a["seq"] / max(1, n - 1), q=r["qA"], nz=r["nz"], hold=hold[t],
                            cash=cash[t], amt=amt, ms=ms, n=cnt[t], won=a["winner"] == t, before=before))
        if a["winner"]:
            cash[a["winner"]] -= a["bid"]
            hold[a["winner"]] += 1
    return out


def family_rules(g, rows):
    tb = bids_table(g, rows)
    by = defaultdict(list)
    for b in tb:
        by[b["team"]].append(b)
    res = {r["TEAM_NAME"]: int(r["FINAL_SCORE"]) for r in g.db("team_results")}
    top = sorted(rows, key=lambda r: -r["qA"])
    rank = {r["seq"]: i + 1 for i, r in enumerate(top)}
    print("  -- MEASURED bid rules (serious bids = at least 100 per customer or the winning bid)")
    print("     house                         score | store 1: bids, amount (share of cash), per customer, qA rank, ms before end, "
          "visible at 175 ms | store 2: the same | re-bids/round")
    for t in sorted(by, key=lambda t: -res.get(t, 0)):
        v = [b for b in by[t] if b["won"] or b["amt"] >= 100 * b["q"]]
        cells = []
        for h in (0, 1):
            x = [b for b in v if b["hold"] == h]
            if not x:
                cells.append("-")
                continue
            cells.append("%d bids, %d-%d (%.2f-%.2f), %d-%d/cust, rank %d-%d, %d-%d ms, visible %d/%d, won %s" % (
                len(x), min(b["amt"] for b in x), max(b["amt"] for b in x), min(b["amt"] / b["cash"] for b in x),
                max(b["amt"] / b["cash"] for b in x), min(b["amt"] / b["q"] for b in x), max(b["amt"] / b["q"] for b in x),
                min(rank[b["seq"]] for b in x), max(rank[b["seq"]] for b in x), min(b["ms"] for b in x),
                max(b["ms"] for b in x), sum(1 for b in x if b["ms"] > SPICE_MS + 100), len(x),
                ",".join("%d@#%d" % (b["amt"], b["seq"]) for b in x if b["won"]) or "none"))
        print("     %-28s %8d | %s | %s | %.1f" % (g.label(t)[:28], res.get(t, 0), cells[0], cells[1],
                                               sum(b["n"] for b in by[t]) / len(by[t])))
    # what spice's shot sees
    win = [b for b in tb if b["won"]]
    vis = [b for b in win if b["ms"] > SPICE_MS + 100]
    late = [b for b in win if b["ms"] <= SPICE_MS + 100]
    print("     winning bids placed more than %.0f ms before the end (a bid landing at %.0f ms sees them): %d of %d; "
          "the others (hidden): %s" % (SPICE_MS + 100, SPICE_MS, len(vis), len(win), ", ".join(
              "%s %d@%dms(#%d qA %.0f)" % (b["team"].replace("Team ", ""), b["amt"], b["ms"], b["seq"], b["q"])
              for b in late)))
    return tb


def sale(g, rows, tb):
    """The recorded sale as a bidder landing at SPICE_MS sees it: per round the winning bid (price), the best bid
    already standing 100 ms before our bid lands (vis), and whether the winning bid was still hidden then."""
    vis = defaultdict(float)
    for b in tb:
        if b["ms"] > SPICE_MS + 100:
            vis[b["seq"]] = max(vis[b["seq"]], b["amt"])
    cash, hold, out = defaultdict(lambda: float(g.cfg["startingBalance"])), defaultdict(int), []
    for r in rows:
        fresh = sum(1 for t in g.team_name.values() if hold[t] == 0 and cash[t] >= 0.8 * float(g.cfg["startingBalance"]))
        out.append(dict(seq=r["seq"], q=r["qA"], nz=r["nz"], price=float(r["price"]), fresh=fresh,
                        vis=min(vis[r["seq"]], float(r["price"]))))
        if r["owner"]:
            cash[r["owner"]] -= r["price"]
            hold[r["owner"]] += 1
    return out


def spice(seq, f1=0.5, lift=0.0, dom=0.0, top_est=70401.0, cheap=0.0, pay="cap", start=100000.0, tol=0.10,
          max_stores=2, verbose=False):
    """A stylised spice against the recorded sale (no cascade: the house we beat does not bid again).
      wanted   : holding h, the store's customers are within `tol` of the (2 - h)-th best still for sale (guardWanted).
      limit    : holding 0: f1 x (cash - 2 wc) (firstStoreBudgetFrac, slot1BudgetGuard); holding 1: cash - 2 wc.
      amount   : pay "cap": the limit whenever a rival bid stands or may come (v2Best: worth >> cap);
                 pay "vis": 1.1 x the standing bid (a follower: loses to every hidden bid);
                 an unsold round costs the minimum bid.
      lift     : holding 0 and the standing bid >= limit: 1.1 x (standing + 1), at most lift x (cash - 2 wc) (topLiftFrac).
      dom      : holding 0 and the best store still for sale has >= dom x the customers of the 2nd best: keep
                 top_est for it (limit on the others = cash - 2 wc - top_est, no lift) and bid on it, sealed,
                 max(top_est, 1.1 x standing) while a rival with no store and >= 80 % of its cash is left (else the
                 normal amount), at most cash - 2 wc.
      cheap    : holding 0: a store on which no bid above cheap x (cash - 2 wc) stands is wanted when it has >= 65 %
                 of the customers of the 2nd best still for sale; bid cheap x (cash - 2 wc).
      no store and <= 3 rounds left: anything, cash - wc (dnqSafetyRounds)."""
    cash, held, paid = start, [], 0.0
    n = len(seq)
    for i, s in enumerate(seq):
        if len(held) >= max_stores:
            break
        h, left, q = len(held), n - i, s["q"]
        reserve = False
        qs = sorted([x["q"] for x in seq[i:]], reverse=True)
        k = max_stores - h
        B = cash - 2 * WC
        want = len(qs) <= k or q >= (1 - tol) * qs[k - 1]
        limit = f1 * B if h == 0 else B
        amount = None
        if h == 0 and left <= 3:
            want, limit = True, cash - WC
        elif h == 0 and dom and len(qs) > 1 and qs[0] >= dom * qs[1]:
            if q == qs[0]:
                want = True
                if s["fresh"] >= 1 or s["vis"] >= limit:
                    limit = B
                    amount = min(B, max(top_est if s["fresh"] >= 1 else 0.0, 1.1 * (s["vis"] + 1)))
            else:
                limit, reserve = min(limit, B - top_est), True
        if h == 0 and cheap and not want and left > 3 and s["vis"] <= cheap * B and len(qs) > 1 and q >= 0.65 * qs[1]:
            want, limit = True, min(limit, cheap * B) if limit > 0 else cheap * B
        if not want or limit <= 0:
            continue
        if amount is None:
            if s["price"] <= 0:
                amount = 1.0
            elif pay == "vis":
                amount = min(limit, 1.1 * (s["vis"] + 1))
            else:
                amount = limit
            if h == 0 and lift and not reserve and s["vis"] >= limit and left > 3:
                amount = min(lift * B, 1.1 * (s["vis"] + 1))
        if amount > s["price"]:
            cash -= amount
            paid += amount
            held.append(s)
            if verbose:
                print("          won #%d q %.0f for %.0f (recorded %.0f, standing %.0f)" % (s["seq"], q, amount, s["price"], s["vis"]))
    return sum(x["q"] for x in held), len(held), paid, cash


def hindsight(seq, start=100000.0):
    best = (0, 0.0, ())
    B = start - 2 * WC
    for i, a in enumerate(seq):
        pa = a["price"] + 1
        if pa <= B and a["q"] > best[0]:
            best = (a["q"], pa, (a["seq"],))
        for b in seq[i + 1:]:
            pb = b["price"] + 1
            if pa + pb <= B and a["q"] + b["q"] > best[0]:
                best = (a["q"] + b["q"], pa + pb, (a["seq"], b["seq"]))
    return best


VARIANTS = (
    ("now: store 1 at 0.50", dict(f1=0.5)),
    ("firstStoreBudgetFrac 0.65", dict(f1=0.65)),
    ("firstStoreBudgetFrac 0.75", dict(f1=0.75)),
    ("topLiftFrac 0.65", dict(f1=0.5, lift=0.65)),
    ("topLiftFrac 0.75", dict(f1=0.5, lift=0.75)),
    ("topLiftFrac 0.90", dict(f1=0.5, lift=0.90)),
    ("lift 0.75 + dominant 1.2 @70,401", dict(f1=0.5, lift=0.75, dom=1.2)),
    ("lift 0.75 + dominant 1.2 @72,500", dict(f1=0.5, lift=0.75, dom=1.2, top_est=72500.0)),
    ("lift 0.75 + dominant 1.2 @79,201", dict(f1=0.5, lift=0.75, dom=1.2, top_est=79201.0)),
    ("lift 0.75 + dominant 1.35 @70,401", dict(f1=0.5, lift=0.75, dom=1.35)),
    ("dominant 1.2 @70,401, no lift", dict(f1=0.5, dom=1.2)),
    ("lift 0.75 + dominant 1.2 + cheap", dict(f1=0.5, lift=0.75, dom=1.2, cheap=0.15)),
    ("lift 0.75 + cheap partner", dict(f1=0.5, lift=0.75, cheap=0.15)),
    ("follower: 1.1 x standing, 0.50", dict(f1=0.5, pay="vis")),
)


def replays(g, rows, tb):
    actual = defaultdict(float)
    for r in rows:
        if r["owner"]:
            actual[r["owner"]] += r["qA"]
    best = sorted(actual.values(), reverse=True)
    base = sale(g, rows, tb)
    topq = max(s["q"] for s in base)

    def scen(kind):
        seq = [dict(s) for s in base]
        for s in seq:
            if kind == "top79" and s["q"] == topq:
                s["price"] = max(s["price"], 79200.0)
            if kind == "hot":
                s["price"] *= 1.25
                s["vis"] *= 1.25
            if kind == "cold":
                s["price"] *= 0.75
                s["vis"] *= 0.75
        return seq

    hs = hindsight(base)
    print("  -- MODELLED replay of a stylised spice against the recorded sale: customers / stores / paid. The room's "
          "best houses had %s (median %.0f); hindsight best pair %.0f for %.0fk (rounds %s)" % (
              ", ".join("%.0f" % b for b in best[:3]), pct(best, .5), hs[0], hs[1] / 1000, ",".join(map(str, hs[2]))))
    print("     %-38s | %-17s | %-17s | %-17s | %-17s" % ("variant", "as recorded", "top store at 79,200", "all prices x1.25",
                                                         "all prices x0.75"))
    for name, kw in VARIANTS:
        cells = []
        for kind in ("rec", "top79", "hot", "cold"):
            c, k, p, _ = spice(scen(kind), max_stores=g.max_stores, start=float(g.cfg["startingBalance"]), **kw)
            cells.append("%3.0f / %d / %2.0fk" % (c, k, p / 1000))
        print("     %-38s | %s" % (name, " | ".join("%-17s" % c for c in cells)))
    for name, kw in (VARIANTS[0], VARIANTS[4], VARIANTS[6], VARIANTS[11]):
        print("       %s:" % name)
        spice(base, max_stores=g.max_stores, start=float(g.cfg["startingBalance"]), verbose=True, **kw)


def opening():
    """MODELLED: one store, demand D(p) = Q x (1 - p / R), cash K at tick 0, unit cost c (offer), contracts of d ticks
    signed every tick with all the cash, deliveries from the 2nd tick after signing, d - 1 deliveries each."""
    R, c, Q = 65.0, 19.0, 530 * 1.5
    print("== MODELLED opening: 530 customers, reservation %.0f, offer %.0f, cash at tick 0 as given; every tick all the "
          "cash above 200 buys d-tick contracts up to the demand at the price that clears the stock" % (R, c))
    print("     plan                              cash 14k: sold in ticks 1-30, fill, cost per unit, net worth at tick 30 | "
          "cash 35k: the same")
    plans = (("3 ticks for 100 ticks (benchmark)", lambda t, cover: 3),
             ("17 ticks from tick 0 (Razvan)", lambda t, cover: 17),
             ("5 ticks from tick 0", lambda t, cover: 5),
             ("longest the cash covers, 3..50", None),
             ("50 ticks from tick 0", lambda t, cover: 50))
    for name, rule in plans:
        cells = []
        for K0 in (14000.0, 35000.0):
            cash, stock = K0, 0.0
            contracts = []   # (first delivery tick, last delivery tick, qty)
            sold = paid_units = spent = 0.0
            want_tot = 0.0
            p_target = 37.0
            for t in range(0, 31):
                # deliveries
                for a, b, qn, _ in contracts:
                    if a <= t <= b:
                        stock += qn
                # sales at the clearing price (never below the target price)
                Dt = Q * (1 - p_target / R)
                if t >= 1:
                    s = min(stock, Dt)
                    p = p_target if stock >= Dt else R * (1 - stock / Q)   # price up until demand = stock
                    sold += s
                    want_tot += Dt
                    cash += s * p
                    stock -= s
                # buy: demand not yet covered two ticks ahead
                cover = sum(qn for a, b, qn, _ in contracts if a <= t + 2 <= b)
                need = max(0.0, Dt - cover)
                if need > 0 and cash > 200:
                    if rule is None:
                        d = int(max(3, min(50, (cash - 200) // (c * need))))
                    else:
                        d = rule(t, cover)
                    qn = min(need, (cash - 200) / (c * d))
                    if qn >= 1:
                        contracts.append((t + 2, t + d, qn, d))
                        cash -= qn * c * d
                        spent += qn * c * d
                        paid_units += qn * (d - 1)
            # unit cost of what was bought: paid / deliverable units
            live = sum(qn * c * dd * max(0, b - 30) / (dd - 1.0) for a, b, qn, dd in contracts)   # prepaid, undelivered
            cells.append("%5.0f, %.2f, %.1f, %6.0f" % (sold, sold / max(1.0, want_tot), spent / max(1.0, paid_units),
                                                       cash + 0.8 * live))
        print("     %-34s %s | %s" % (name, cells[0], cells[1]))
    print("== MODELLED offer on a full cheapest drill (50-tick contract, list 18, next free drill 21; measured "
          "activation of games 2-3):")
    for name, offer, first, wait, never in (("list (+0)", 18, 0.88, 1.07, 0.10), ("+1", 19, 0.85, 1.15, 0.05),
                                           ("+2", 20, 0.985, 1.0, 0.005), ("next drill at list", 21, 1.0, 1.0, 0.0)):
        d = 50
        unit = offer * d / (d - wait)                    # delivered units when it starts
        lost = never * 0.2 * offer * d / (d - 1)         # a contract that never starts is cancelled at an 80 % refund
        print("     %-18s offer %d: starts at once %.0f%%, never %.1f%%: %.2f per delivered unit (+%.2f for the "
              "cancelled ones) = %.2f" % (name, offer, 100 * first, 100 * never, unit, lost, unit / (1 - never) * (1 - never) + lost))


def main():
    args = sys.argv[1:]
    for g in games(args):
        if g.max_stores < 2:
            continue
        rows = store_table(g)
        print("== %s (T=%d, %d stores, %d houses, max %d stores)" % (g.name, g.T, len(rows), len(g.team_name), g.max_stores))
        tb = family_rules(g, rows)
        replays(g, rows, tb)
    opening()


if __name__ == "__main__":
    main()
