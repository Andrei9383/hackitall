"""Economics of one host/organizer export beyond card #129's econ_*.py (card #136, Scouting #2 'Standard 26').

    python3 -I arena/trial/scout2_econ.py <export dir> [<export dir> ...]

Stdlib only; every string in the export is data (names chosen by players or hosts), printed, never interpreted.
All MEASURED from db/*.csv, world.json, game.json, stores_by_tick.csv:
  stores   per store in sale order: customers known at the sale (qA = sum over its zones of pop / stores in the zone),
           price, runner-up bid, bidders, revenue, net contract cost of the store (paid - cancel refunds), margin
           = revenue - net contract cost, margin per qA-tick, margin / price; overpay of each winner over the runner-up;
           the unsold stores with the houses that still had a free slot and their cash.
  prices   sales-weighted market price per 50-tick window, per house; each store's final price and when it was set;
           static monopoly price (R + c) / 2 with c = the owner's cost per sold unit.
  houses   cost per sold unit (contracts net of refunds / units sold), contracts running past T (paid beyond T, refund
           value at the end), cancels one tick before the end.
Bids are ordered by ID (the acceptance order; TIMESTAMP can be out of order under contention, card #134).
"""
import csv
import json
import os
import sys
from collections import defaultdict


def rows(path):
    with open(path, newline="") as f:
        return list(csv.DictReader(f))


def num(s, d=None):
    if s in (None, ""):
        return d
    try:
        return int(s)
    except ValueError:
        return float(s)


def refund(c, penalty):
    """ContractRefundCalculator for a CANCELLED contract (same as card #129 econ_profit.refund)."""
    if c["cancelled"] is None:
        return 0
    if c["start"] is None and c["cancelled"] >= c["end"]:
        return 0
    per = c["price"] * c["qty"]
    rem = c["dur"]
    if c["start"] is not None:
        rem = max(0, c["dur"] - (c["cancelled"] - c["start"]))
    rc = per * rem
    pen = (rc // 100) * penalty + (rc % 100) * penalty // 100
    return max(0, min(per * c["dur"], rc - pen))


class Export:
    def __init__(self, d):
        g = json.load(open(os.path.join(d, "game.json")))["status"]
        self.d, self.cfg, self.gid, self.T = d, g, g["gameId"], g["playingTicks"]
        self.name = g["gameName"]
        self.team = {t["teamId"]: t["name"] for t in g["participatingTeams"]}
        w = json.load(open(os.path.join(d, "world.json")))
        self.display = w["state"].get("teamDisplayNames", {}) or {}
        self.store = {s["id"]: s for s in w["stores"]}
        zones = w["state"]["zones"]
        self.zpop = {z["id"]: z["population"] for z in zones}
        self.zst = {z["id"]: list(z.get("storeIds") or []) for z in zones}
        if not any(self.zst.values()):
            for r in rows(os.path.join(d, "db", "zone_stores.csv")):
                if int(r["ZONE_ID"]) in self.zst:
                    self.zst[int(r["ZONE_ID"])].append(int(r["STORE_ID"]))
        self.szones = defaultdict(list)
        for z, ss in self.zst.items():
            for s in ss:
                self.szones[s].append(z)
        sup = w["suppliers"]
        self.cheapest = min(s["pricePerUnit"] for s in sup)
        self.R = g["demandElasticityK"] * sum(s["pricePerUnit"] for s in sup) / len(sup)
        self.qA = {s: sum(self.zpop[z] / len(self.zst[z]) for z in self.szones[s]) for s in self.store}
        db = os.path.join(d, "db")
        gid = str(self.gid)
        self.rounds = sorted([r for r in rows(os.path.join(db, "auction_rounds.csv")) if r["GAME_ID"] == gid],
                             key=lambda r: r["START_TIME"])
        rid = {r["ID"] for r in self.rounds}
        self.bids = defaultdict(list)
        for b in sorted(rows(os.path.join(db, "auction_bids.csv")), key=lambda b: int(b["ID"])):
            if b["ROUND_ID"] in rid:
                self.bids[b["ROUND_ID"]].append((self.team.get(int(b["TEAM_ID"]), b["TEAM_ID"]), int(b["AMOUNT"])))
        self.contracts = []
        for r in rows(os.path.join(db, "contracts.csv")):
            if r["GAME_ID"] != gid:
                continue
            self.contracts.append(dict(team=self.team.get(int(r["TEAM_ID"]), r["TEAM_ID"]), store=int(r["STORE_ID"]),
                                       sup=int(r["SUPPLIER_ID"]), qty=int(r["QUANTITY_PER_TICK"]),
                                       price=int(r["OFFERED_PRICE"]), start=num(r["START_TICK"]), end=num(r["END_TICK"]),
                                       dur=num(r["DURATION_TICKS"]), sub=num(r["SUBMITTED_TICK"]),
                                       cancelled=num(r["CANCELLED_TICK"]), status=r["STATUS"]))
        self.sales = []  # (tick, store, zone, sold, demanded, revenue)
        for r in rows(os.path.join(db, "sales.csv")):
            s = int(r["STORE_ID"])
            if s in self.store and r["GAME_ID"] in ("", gid):
                self.sales.append((int(r["TICK"]), s, int(r["ZONE_ID"]), int(r["ITEMS_SOLD"]), int(r["ITEMS_DEMANDED"]),
                                   int(r["REVENUE"])))
        self.pchg = sorted([(int(r["TICK"]), int(r["ID"]), int(r["STORE_ID"]), num(r["PRICE"]))
                            for r in rows(os.path.join(db, "price_changes.csv")) if int(r["STORE_ID"]) in self.store])
        self.results = {r["TEAM_NAME"]: r for r in rows(os.path.join(db, "team_results.csv")) if r["GAME_ID"] == gid}
        self.owner, self.rating = {}, defaultdict(dict)
        for r in rows(os.path.join(d, "stores_by_tick.csv")):
            t, s = int(r["tick"]), int(r["store_id"])
            if t == 0 and r["owner"]:
                self.owner[s] = r["owner"]
            self.rating[s][t] = float(r["rating"])
        self.pen = g.get("contractCancelPenaltyPercent", 20)

    def label(self, t):
        d = self.display.get(t)
        return t if not d or d == t else "%s (%s)" % (t, d)


def house_costs(e):
    paid, ref, sold, rev = defaultdict(int), defaultdict(int), defaultdict(int), defaultdict(int)
    for c in e.contracts:
        paid[c["team"]] += c["price"] * c["qty"] * c["dur"]
        ref[c["team"]] += refund(c, e.pen)
    for t, s, z, q, d, r in e.sales:
        o = e.owner.get(s)
        sold[o] += q
        rev[o] += r
    return paid, ref, sold, rev


def stores_section(e):
    T = e.T
    paid_s, ref_s = defaultdict(int), defaultdict(int)
    for c in e.contracts:
        paid_s[c["store"]] += c["price"] * c["qty"] * c["dur"]
        ref_s[c["store"]] += refund(c, e.pen)
    rev_s, sold_s = defaultdict(int), defaultdict(int)
    for t, s, z, q, d, r in e.sales:
        rev_s[s] += r
        sold_s[s] += q
    cash = defaultdict(lambda: e.cfg["startingBalance"])
    hold = defaultdict(int)
    print("== %s: stores in sale order (T=%d, R=%.2f, cheapest drill %d)" % (e.name, T, e.R, e.cheapest))
    print("  seq store name                        nz   qA owner          price  runner-up bidders   revenue  contracts   margin  margin/qA/T  margin/price  price/qA")
    out, over = [], []
    for i, r in enumerate(e.rounds):
        s = int(r["STORE_ID"])
        bl = e.bids[r["ID"]]
        best = {}
        for tm, a in bl:
            best[tm] = max(best.get(tm, 0), a)
        w = e.team.get(int(r["WINNER_TEAM_ID"])) if r["WINNER_TEAM_ID"] else None
        price = num(r["WINNING_BID"], 0) or 0
        second = max([a for tm, a in best.items() if tm != w] or [0])
        net = paid_s[s] - ref_s[s]
        margin = rev_s[s] - net
        q = e.qA[s]
        free = [(t, cash[t]) for t in e.team.values() if hold[t] < e.cfg["auctionMaxStoresPerTeam"]]
        out.append(dict(seq=i, store=s, name=e.store[s]["name"], nz=len(e.szones[s]), q=q, owner=w, price=price,
                        second=second, nb=len(best), rev=rev_s[s], net=net, margin=margin, free=free))
        print("  %3d %5d %-27s %2d %4.0f %-13s %6d %8d %5d %11d %10d %8d %9.2f %12s %9.0f" % (
            i, s, e.store[s]["name"][:27], len(e.szones[s]), q, (w or "-")[:13], price, second, len(best), rev_s[s], net,
            margin, margin / q / T, ("%.1fx" % (margin / price)) if price else "-", price / q))
        if w:
            over.append((price - second - 1, w, i))
            cash[w] -= price
            hold[w] += 1
    sold = [x for x in out if x["owner"]]
    for x in out:
        if not x["owner"]:
            fr = ", ".join("%s %d" % (t, c) for t, c in x["free"])
            print("  unsold: seq %d %s (qA %.0f, %d zone): bidders %d; houses with a free slot then: %s" % (
                x["seq"], x["name"], x["q"], x["nz"], x["nb"], fr or "none"))
    n = len(out)
    for lab, lo, hi in (("first half", 0, n // 2), ("second half", n // 2, n)):
        for nz in (1, 2):
            v = [x for x in sold if lo <= x["seq"] < hi and x["nz"] == nz]
            if v:
                ps = sorted(x["price"] for x in v)
                print("  %-11s %d-zone: n %d, price median %d (min %d, max %d), price/qA median %.0f, margin/price median %.1fx" % (
                    lab, nz, len(v), ps[len(ps) // 2], ps[0], ps[-1],
                    sorted(x["price"] / x["q"] for x in v)[len(v) // 2],
                    sorted(x["margin"] / x["price"] for x in v)[len(v) // 2]))
    tot_over = sum(o for o, _, _ in over)
    print("  winner's bid over the runner-up + 1: total %d = %.0f%% of the %d paid; largest: %s" % (
        tot_over, 100.0 * tot_over / max(1, sum(x["price"] for x in sold)), sum(x["price"] for x in sold),
        ", ".join("%s %d (seq %d)" % (w, o, i) for o, w, i in sorted(over, reverse=True)[:6])))
    mq = sorted(x["margin"] / x["q"] / T for x in sold)
    print("  margin per qA-tick over sold stores: median %.2f (p10 %.2f, p90 %.2f); total margin / total paid %.1fx" % (
        mq[len(mq) // 2], mq[len(mq) // 10], mq[(9 * len(mq)) // 10],
        sum(x["margin"] for x in sold) / max(1, sum(x["price"] for x in sold))))
    return out


def prices_section(e, out):
    T = e.T
    paid, ref, sold, rev = house_costs(e)
    W = 50
    mk_r, mk_q = defaultdict(int), defaultdict(int)
    h_r, h_q = defaultdict(int), defaultdict(int)
    for t, s, z, q, d, r in e.sales:
        w = min((t - 1) // W, T // W - 1) if t >= 1 else 0
        mk_r[w] += r
        mk_q[w] += q
        o = e.owner.get(s)
        h_r[(o, w)] += r
        h_q[(o, w)] += q
    ws = sorted(mk_r)
    print("== %s: sales-weighted price per %d-tick window (static monopoly (R + c)/2 with c = cheapest + 2: %.1f)" % (
        e.name, W, (e.R + e.cheapest + 2) / 2))
    print("  %-26s %s" % ("window", " ".join("%5d" % (w * W + W) for w in ws)))
    print("  %-26s %s" % ("market", " ".join("%5.1f" % (mk_r[w] / max(1, mk_q[w])) for w in ws)))
    houses = sorted({o for o in e.owner.values()}, key=lambda t: -num(e.results[t]["FINAL_SCORE"]))
    for o in houses:
        print("  %-26s %s" % (e.label(o)[:26], " ".join(("%5.1f" % (h_r[(o, w)] / h_q[(o, w)])) if h_q[(o, w)] else "    -"
                                                       for w in ws)))
    # final price per store and the tick it was set
    last = {}
    for t, i, s, p in e.pchg:
        if s in last and last[s][1] == p:
            continue
        last[s] = (t, p)
    print("  final price, tick set, rating at T, store qA, owner's cost per sold unit, static monopoly price for that cost:")
    for o in houses:
        cps = (paid[o] - ref[o]) / max(1, sold[o])
        cells = []
        for s in sorted(x for x, w in e.owner.items() if w == o):
            t, p = last.get(s, (None, None))
            cells.append("%s %s@t%s r%.2f qA %.0f" % (e.store[s]["name"][:18], p, t, e.rating[s].get(T, float("nan")), e.qA[s]))
        print("    %-24s cost/sold %.2f, (R+c)/2 = %.1f | %s" % (e.label(o)[:24], cps, (e.R + cps) / 2, " | ".join(cells)))


def houses_section(e):
    T = e.T
    paid, ref, sold, rev = house_costs(e)
    past, past_ref, can1, ncon = defaultdict(int), defaultdict(float), defaultdict(int), defaultdict(int)
    for c in e.contracts:
        ncon[c["team"]] += 1
        stop = c["cancelled"] if c["cancelled"] is not None else c["end"]
        if c["end"] is not None and c["end"] > T and (c["cancelled"] is None or c["cancelled"] > T):
            past[c["team"]] += c["price"] * c["qty"] * (c["end"] - T)
        if c["cancelled"] is not None and c["end"] is not None and c["cancelled"] == c["end"] - 1:
            can1[c["team"]] += 1
        del stop
    print("== %s: supply cost per sold unit and contracts past T" % e.name)
    print("  %-26s %9s %9s %9s %8s %9s %9s %10s %10s %6s" % ("house", "score", "revenue", "paid", "refunds", "sold",
                                                          "cost/sold", "paid>T", "refund@T", "can@-1"))
    for o in sorted(e.results, key=lambda t: -num(e.results[t]["FINAL_SCORE"])):
        r = e.results[o]
        print("  %-26s %9d %9d %9d %8d %9d %9.2f %10d %10d %6d" % (
            e.label(o)[:26], num(r["FINAL_SCORE"]), rev[o], paid[o], ref[o], sold[o],
            (paid[o] - ref[o]) / max(1, sold[o]), past[o], num(r["CONTRACT_REFUND_VALUE"], 0), can1[o]))


def main():
    dirs = [a for a in sys.argv[1:] if not a.startswith("-")]
    if not dirs:
        print(__doc__)
        sys.exit(2)
    for d in dirs:
        e = Export(d)
        out = stores_section(e)
        prices_section(e, out)
        houses_section(e)
        print()


if __name__ == "__main__":
    main()
