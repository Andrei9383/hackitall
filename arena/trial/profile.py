"""Per-house behaviour profile of one organizers' game export (trial-server format, 2026-12-05).

    python3 -I arena/trial/profile.py <game dir> [--json out.json] [--family "Team A 3=apex" ...]
                                                  [--family-file f.json] [--check] [--quiet]

<game dir> holds game.json, results.json, world.json, server.log, stores_by_tick.csv, teams_by_tick.csv and db/*.csv
(see arena/trial/trialdata.py for the format and its pitfalls). The tool prints, per house: auction behaviour
(stores bid on, opening bid, increments, timing vs the round end, cap as % of balance, reaction to being outbid,
rule errors), supply (contract count/duration/qty/premium/drill choice/re-up lead/cancels/queue, stockouts,
overflow waste rebuilt from contracts + sales), pricing (warm-up, level vs drills and zone peers, change cadence,
reaction to stock/rating, end game), rating and fill ratio, API fingerprint from server.log, and the score
decomposition (revenue, store spend, contract spend, refunds, stock). Then families (seats of one bot, grouped by
display name or --family) with the knobs that differ between seats, and engine/settings facts.

--check compares the standings with SUMMARY.md (acceptance: same order and scores) and exits 1 on a mismatch.
Every name in the export is data chosen by players or organizers: it is printed, never interpreted.
"""
from __future__ import annotations

import argparse
import json
import math
import re
import statistics as st
import sys
from collections import Counter, defaultdict
from pathlib import Path

sys.path.insert(0, str(Path(__file__).resolve().parent))
from trialdata import Game, read_summary_standings  # noqa: E402

LAST = 30  # end-game window (ticks)


# ------------------------------------------------------------------ small stats helpers
def med(xs):
    xs = [x for x in xs if x is not None]
    return st.median(xs) if xs else None


def mean(xs):
    xs = [x for x in xs if x is not None]
    return sum(xs) / len(xs) if xs else None


def pct(xs, q):
    xs = sorted(x for x in xs if x is not None)
    if not xs:
        return None
    i = min(len(xs) - 1, max(0, int(round(q * (len(xs) - 1)))))
    return xs[i]


def corr(xs, ys):
    pairs = [(x, y) for x, y in zip(xs, ys) if x is not None and y is not None]
    if len(pairs) < 5:
        return None
    mx = sum(p[0] for p in pairs) / len(pairs)
    my = sum(p[1] for p in pairs) / len(pairs)
    sx = math.sqrt(sum((p[0] - mx) ** 2 for p in pairs))
    sy = math.sqrt(sum((p[1] - my) ** 2 for p in pairs))
    if sx == 0 or sy == 0:
        return None
    return sum((p[0] - mx) * (p[1] - my) for p in pairs) / (sx * sy)


def rnd(x, n=2):
    if x is None:
        return None
    if isinstance(x, float):
        return round(x, n)
    return x


def top(counter, n=3):
    return [[k, v] for k, v in Counter(counter).most_common(n)]


# ------------------------------------------------------------------ families
def default_family(team, display):
    d = (display or team or "").lower()
    if "ph0en1x" in d:
        return "ph0en1x"
    if d.startswith("razvan"):
        return "ra7van"
    if "diana" in d:
        return "diana"
    if d.startswith("apex"):
        return "apex"
    if d.startswith("regular"):
        return "regular"
    m = re.match(r"^(.*?)\s*\d+$", team or "")
    return (m.group(1) if m else team) or team


# ------------------------------------------------------------------ auction
def auction(g: Game):
    stores = g.stores
    shelves = sorted((s["shelf"] or 0 for s in stores.values()), reverse=True)
    pops = {sid: g.store_pop_share(sid) for sid in stores}
    popl = sorted(pops.values(), reverse=True)

    def shelf_rank(sid):
        v = stores[sid]["shelf"] or 0
        return 1 + sum(1 for x in shelves if x > v)

    def pop_rank(sid):
        return 1 + sum(1 for x in popl if x > pops[sid] + 1e-9)

    by_round = defaultdict(list)
    for b in g.bids:
        by_round[b["round"]].append(b)
    rounds = []
    spent_before = defaultdict(int)  # team -> store spend of rounds closed before the current one
    wins_before = defaultdict(int)
    per_team = defaultdict(lambda: {"bids": [], "rounds": {}, "wins": [], "outbid": [], "after_max": 0})
    for rd in g.rounds:
        sid = rd["store"]
        bl = sorted(by_round[rd["id"]], key=lambda b: b["id"])  # acceptance order (trialdata: stamps can be early)
        high, leader = 0, None
        for i, b in enumerate(bl):
            tm = b["team"]
            bal = g.start_balance - spent_before[tm]
            rec = {"seq": rd["seq"], "amount": b["amount"], "prev": high, "inc": b["amount"] - high if high else None,
                   "ratio": b["amount"] / high if high else None, "t_start": b["local"] - rd["start_local"],
                   "t_end": rd["end_local"] - b["local"], "pct_bal": b["amount"] / bal if bal > 0 else None,
                   "first_in_round": tm not in per_team[tm]["rounds"] or False}
            if g.max_stores and wins_before[tm] >= g.max_stores:
                per_team[tm]["after_max"] += 1
            pt = per_team[tm]
            pt["bids"].append(rec)
            r = pt["rounds"].setdefault(rd["seq"], {"seq": rd["seq"], "store": sid, "bids": [], "first_t": rec["t_start"],
                                                    "first_amount": b["amount"], "first_prev": high})
            r["bids"].append(rec)
            if leader and leader != tm:  # leader got outbid: when (if) does it answer?
                nxt = next((x for x in bl[i + 1:] if x["team"] == leader), None)
                per_team[leader]["outbid"].append(None if nxt is None else nxt["local"] - b["local"])
            high, leader = b["amount"], tm
        for tm, pt in per_team.items():
            if rd["seq"] in pt["rounds"]:
                pt["rounds"][rd["seq"]] = dict(pt["rounds"][rd["seq"]])
                pt["rounds"][rd["seq"]].update({"max": max(x["amount"] for x in pt["rounds"][rd["seq"]]["bids"]),
                                                "last_t_end": pt["rounds"][rd["seq"]]["bids"][-1]["t_end"]})
        if rd["winner"]:
            w = rd["winner"]
            bal = g.start_balance - spent_before[w]
            per_team[w]["wins"].append({"seq": rd["seq"], "store": stores[sid]["name"], "shelf": stores[sid]["shelf"],
                                        "shelf_rank": shelf_rank(sid), "pop_share": rnd(pops[sid], 1), "pop_rank": pop_rank(sid),
                                        "price": rd["price"], "pct_balance": rnd(rd["price"] / bal, 3) if bal else None,
                                        "per_shelf_unit": rnd(rd["price"] / stores[sid]["shelf"], 1) if stores[sid]["shelf"] else None})
            spent_before[w] += rd["price"] or 0
            wins_before[w] += 1
        rounds.append({"seq": rd["seq"], "store_id": sid, "store": stores[sid]["name"], "shelf": stores[sid]["shelf"],
                       "shelf_rank": shelf_rank(sid), "pop_share": rnd(pops[sid], 1), "pop_rank": pop_rank(sid),
                       "zones": [g.zones[z]["name"] for z in g.store_zones.get(sid, [])],
                       "winner": rd["winner"], "price": rd["price"], "n_bids": len(bl), "n_bidders": len({b["team"] for b in bl}),
                       "dur_ms": (rd["end_local"] - rd["start_local"]) if rd["start_local"] and rd["end_local"] else None})
    # rule errors from server.log, assigned to the round open at that time
    errs = defaultdict(Counter)
    expired_late = defaultdict(list)
    attempts = defaultdict(list)  # team -> local ms of every bid attempt seen (placed + rejected)
    for b in g.bids:
        attempts[b["team"]].append(b["local"])
    for x in g.log:
        ev = x["kv"].get("event", "")
        if x["team"] in g.id_by_team and ev.startswith("rule.") and x["tick"] == 0:
            code = ev[5:]
            errs[x["team"]][code] += 1
            if x["local"]:
                attempts[x["team"]].append(x["local"])
            if code == "ROUND_EXPIRED" and x["local"]:
                ended = [rd["end_local"] for rd in g.rounds if rd["end_local"] and rd["end_local"] <= x["local"]]
                if ended:
                    expired_late[x["team"]].append(x["local"] - max(ended))
        if x["team"] in g.id_by_team and ev == "limit.auction_bid.cooldown":
            errs[x["team"]]["COOLDOWN_429"] += 1
    out = {}
    for tm in g.id_by_team:
        pt = per_team.get(tm)
        if not pt or not pt["bids"]:
            out[tm] = {"n_bids": 0, "rounds_bid": [], "errors": dict(errs[tm]), "wins": []}
            continue
        rs = list(pt["rounds"].values())
        raises = [b for b in pt["bids"] if b["prev"]]
        incs = [b["inc"] for b in raises]
        inc_mode = Counter(incs).most_common(1)[0] if incs else (None, 0)
        ratios = [b["ratio"] for b in raises]
        opens = [b["amount"] for b in pt["bids"] if not b["prev"]]
        firsts = [r["first_amount"] for r in rs]
        first_vs_prev = [r["first_amount"] / r["first_prev"] for r in rs if r["first_prev"]]
        gaps = []
        at = sorted(attempts[tm])
        for a, b2 in zip(at, at[1:]):
            if b2 - a < 5000:
                gaps.append(b2 - a)
        ob = pt["outbid"]
        answered = [x for x in ob if x is not None]
        bid_seqs = sorted(pt["rounds"])
        store_ids = [pt["rounds"][s]["store"] for s in bid_seqs]
        maxes = [r["max"] for r in rs]
        pct_bal = [b["pct_bal"] for b in pt["bids"]]
        if inc_mode[0] is not None and inc_mode[1] >= max(3, 0.5 * len(incs)):
            pattern = f"fixed step +{inc_mode[0]}"
        elif ratios and len(ratios) >= 3 and (pct(ratios, 0.75) - pct(ratios, 0.25)) < 0.03:
            pattern = f"multiplicative x{med(ratios):.3f}"
        elif incs:
            pattern = "mixed"
        else:
            pattern = "single bids"
        out[tm] = {
            "n_bids": len(pt["bids"]), "rounds_bid": bid_seqs, "n_rounds_bid": len(bid_seqs),
            "bids_per_round": rnd(len(pt["bids"]) / len(bid_seqs), 2),
            "store_shelf_rank_med": med([rounds[s - 1]["shelf_rank"] for s in bid_seqs]),
            "store_pop_rank_med": med([rounds[s - 1]["pop_rank"] for s in bid_seqs]),
            "first_round_bid": bid_seqs[0], "stores_bid": [g.stores[s]["name"] for s in store_ids],
            "open_bids": opens[:8], "open_bid_med": med(opens),
            "first_bid_med": med(firsts), "first_bid_vs_high_med": rnd(med(first_vs_prev), 3),
            "first_bid_t_from_start_ms_med": med([r["first_t"] for r in rs]),
            "inc_mode": inc_mode[0], "inc_mode_share": rnd(inc_mode[1] / len(incs), 2) if incs else None,
            "inc_med": med(incs), "ratio_med": rnd(med(ratios), 3), "ratio_p25": rnd(pct(ratios, 0.25), 3),
            "ratio_p75": rnd(pct(ratios, 0.75), 3), "pattern": pattern,
            "bid_t_end_ms_med": med([b["t_end"] for b in pt["bids"]]),
            "last_bid_t_end_ms_med": med([r["last_t_end"] for r in rs]),
            "last_bid_t_end_ms_min": min(r["last_t_end"] for r in rs),
            "max_bid": max(maxes), "max_bid_med": med(maxes), "max_pct_balance": rnd(max(p for p in pct_bal if p is not None), 3),
            "outbid_events": len(ob), "outbid_answered_share": rnd(len(answered) / len(ob), 2) if ob else None,
            "outbid_reaction_ms_med": med(answered),
            "attempt_gap_ms_min": min(gaps) if gaps else None, "attempt_gap_ms_med": med(gaps),
            "bids_after_max_stores": pt["after_max"],
            "errors": dict(errs[tm]), "round_expired_late_ms": expired_late[tm],
            "wins": pt["wins"],
        }
    return rounds, out


# ------------------------------------------------------------------ supply + stock rebuild
def refund(c, at_tick, penalty_pct):
    cost_tick = c["price"] * c["qty"]
    if c["start"] is None and at_tick >= c["end"]:
        return 0
    remaining = c["dur"] if c["start"] is None else max(0, c["dur"] - (at_tick - c["start"]))
    rem_cost = cost_tick * remaining
    pen = (rem_cost // 100) * penalty_pct + (rem_cost % 100) * penalty_pct // 100
    return max(0, min(cost_tick * c["dur"], rem_cost - pen))


def rebuild_stock(g: Game):
    """Engine order per tick: deliveries of ACTIVE contracts (capped by free shelf), queue activation, expiry, sales.
    A contract activated at START delivers on ticks START+1 .. min(END, CANCELLED)."""
    T = g.ticks
    exp = defaultdict(lambda: defaultdict(int))
    exp_cost = defaultdict(lambda: defaultdict(int))
    for c in g.contracts:
        if c["start"] is None:
            continue
        last = c["end"] if c["cancelled"] is None else min(c["end"], c["cancelled"])
        for t in range(c["start"] + 1, min(last, T) + 1):
            exp[c["store"]][t] += c["qty"]
            exp_cost[c["store"]][t] += c["qty"] * c["price"]
    res = {}
    for sid in g.stores:
        if sid not in g.owner:
            continue
        shelf = g.stores[sid]["shelf"] or 0
        stock, rows, neg = 0, {}, 0
        for t in range(1, T + 1):
            e = exp[sid].get(t, 0)
            deliv = min(e, max(0, shelf - stock))
            waste = e - deliv
            stock += deliv
            so, de, rev = g.sales.get((t, sid), (0, 0, 0))
            stock -= so
            if stock < 0:
                neg += 1
                stock = 0
            unit = exp_cost[sid].get(t, 0) / e if e else 0
            rows[t] = {"exp": e, "deliv": deliv, "waste": waste, "waste_cost": waste * unit, "stock": stock,
                       "sold": so, "dem": de, "rev": rev}
        res[sid] = {"rows": rows, "neg_ticks": neg, "final": stock}
    return res


def supply(g: Game, stock):
    T, cap = g.ticks, g.duration_cap
    sup = g.suppliers
    prices = sorted({s["price"] for s in sup.values()})
    cheapest = prices[0] if prices else None
    out = {}
    by_team = defaultdict(list)
    for c in g.contracts:
        by_team[c["team"]].append(c)
    final_inv = {}
    for s in g.results.get("stores", []):
        final_inv[s["storeId"]] = sum(i.get("quantity", 0) for i in s.get("inventory", []))
    for tm in g.id_by_team:
        cs = by_team.get(tm, [])
        my_stores = [sid for sid, o in g.owner.items() if o == tm]
        d = {"stores": [g.stores[s]["name"] for s in my_stores], "n_contracts": len(cs)}
        if cs:
            durs = [c["dur"] for c in cs]
            prem = [c["price"] - sup[c["supplier"]]["price"] for c in cs if c["supplier"] in sup]
            rank = [prices.index(sup[c["supplier"]]["price"]) + 1 for c in cs if c["supplier"] in sup]
            qshelf = [c["qty"] / g.stores[c["store"]]["shelf"] for c in cs if g.stores[c["store"]]["shelf"]]
            qdelay = [c["start"] - c["submitted"] for c in cs if c["start"] is not None]
            gross = sum(c["price"] * c["qty"] * c["dur"] for c in cs)
            refunds = sum(refund(c, c["cancelled"], g.penalty_pct) for c in cs if c["status"] == "CANCELLED" and c["cancelled"] is not None)
            cancels = [c for c in cs if c["status"] == "CANCELLED"]
            # re-up lead: live coverage left on the store when a new contract is submitted
            leads, cadence = [], []
            per_store = defaultdict(list)
            for c in cs:
                per_store[c["store"]].append(c)
            for sid, lst in per_store.items():
                lst.sort(key=lambda c: (c["submitted"], c["id"]))
                subs = sorted({c["submitted"] for c in lst})
                cadence += [b - a for a, b in zip(subs, subs[1:])]
                for i, c in enumerate(lst):
                    live = [p["end"] if p["cancelled"] is None else min(p["end"], p["cancelled"]) for p in lst[:i]
                            if p["submitted"] < c["submitted"]]
                    live = [e for e in live if e > c["submitted"]]
                    leads.append(max(live) - c["submitted"] if live else 0)
            per_tick = Counter(c["submitted"] for c in cs)
            first = min(c["submitted"] for c in cs)
            last = max(c["submitted"] for c in cs)
            beyond = sum(max(0, c["end"] - T) * c["qty"] * c["price"] for c in cs
                         if c["status"] != "CANCELLED" and c["start"] is not None)
            d.update({
                "status": dict(Counter(c["status"] for c in cs)),
                "dur_med": med(durs), "dur_mode": Counter(durs).most_common(1)[0][0], "dur_top": top(durs),
                "dur_at_cap_share": rnd(sum(1 for x in durs if x == cap) / len(durs), 2), "dur_cap": cap,
                "qty_med": med([c["qty"] for c in cs]), "qty_top": top([c["qty"] for c in cs]),
                "qty_per_shelf_med": rnd(med(qshelf), 3),
                "premium_med": med(prem), "premium_top": top(prem), "premium_mean": rnd(mean(prem), 2),
                "offer_minus_cheapest_med": med([c["price"] - cheapest for c in cs]) if cheapest else None,
                "supplier_rank_top": top(rank, 4), "n_suppliers_used": len({c["supplier"] for c in cs}),
                "contracts_per_store_tick": rnd(len(cs) / max(1, len(my_stores)) / T, 3),
                "max_contracts_one_tick": max(per_tick.values()),
                "queue_delay_med": med(qdelay), "queue_delay_gt1_share": rnd(sum(1 for q in qdelay if q > 1) / len(qdelay), 2) if qdelay else None,
                "never_started": sum(1 for c in cs if c["start"] is None),
                "reup_lead_med": med(leads), "reup_lead_p90": pct(leads, 0.9), "submit_cadence_med": med(cadence),
                "cancels": len(cancels), "cancel_remaining_med": med([c["end"] - c["cancelled"] for c in cancels if c["cancelled"] is not None]),
                "cancel_last_tick_share": rnd(sum(1 for c in cancels if c["cancelled"] is not None and c["end"] - c["cancelled"] <= 1) / len(cancels), 2) if cancels else None,
                "gross_spend": gross, "refunds": refunds, "net_contract_spend": gross - refunds,
                "first_contract_tick": first, "last_contract_tick": last,
                "contracts_last30": sum(1 for c in cs if c["submitted"] > T - LAST),
                "paid_beyond_end": beyond,
            })
        # stock-side metrics over the team's stores
        ticks = st_ticks = stockout = lost = full = 0
        waste = waste_cost = sold = dem = expd = 0
        mism = []
        for sid in my_stores:
            s = stock.get(sid)
            if not s:
                continue
            shelf = g.stores[sid]["shelf"] or 1
            for t, r in s["rows"].items():
                ticks += 1
                sold += r["sold"]
                dem += r["dem"]
                expd += r["exp"]
                waste += r["waste"]
                waste_cost += r["waste_cost"]
                if r["dem"] > r["sold"]:
                    stockout += 1
                    lost += r["dem"] - r["sold"]
                if r["stock"] + r["sold"] >= 0.98 * shelf:
                    full += 1
            if sid in final_inv:
                mism.append(s["final"] - final_inv[sid])
            st_ticks += s["neg_ticks"]
        d.update({
            "sold": sold, "demanded": dem, "fill_ratio": rnd(sold / dem, 3) if dem else None,
            "stockout_ticks_share": rnd(stockout / ticks, 3) if ticks else None, "lost_units": lost,
            "planned_units_per_tick": rnd(expd / max(1, ticks), 1), "sold_per_tick": rnd(sold / max(1, ticks), 1),
            "shelf_full_ticks_share": rnd(full / ticks, 3) if ticks else None,
            "overflow_units": waste, "overflow_cost": round(waste_cost),
            "stock_rebuild_final_minus_actual": mism, "stock_rebuild_neg_ticks": st_ticks,
        })
        out[tm] = d
    return out


# ------------------------------------------------------------------ pricing
def pricing(g: Game, stock):
    T = g.ticks
    cheapest = g.cheapest_price()
    avgp = g.avg_supplier_price()
    # effective price for sales of tick t = last change made at tick < t
    eff = {}
    for sid, ch in g.price_changes.items():
        if sid not in g.owner:
            continue
        cur, j, row = None, 0, {}
        for t in range(1, T + 1):
            while j < len(ch) and ch[j][0] < t:
                cur = ch[j][1]
                j += 1
            row[t] = cur
        eff[sid] = row
    out = {}
    for tm in g.id_by_team:
        my = [sid for sid, o in g.owner.items() if o == tm]
        if not my:
            out[tm] = {}
            continue
        changes, warm, levels, last_lv, mid_lv, peer_ratio, realized = [], [], [], [], [], [], []
        up_after_out, up_n, down_after_full, down_n, steps = 0, 0, 0, 0, []
        cps, cst, crt = [], [], []
        for sid in my:
            ch = g.price_changes.get(sid, [])
            changes.append(len(ch))
            warm += [p for t, p in ch if t <= 5]
            shelf = g.stores[sid]["shelf"] or 1
            srows = stock.get(sid, {}).get("rows", {})
            prev_p = None
            for t, p in ch:
                if prev_p is not None and p != prev_p and 1 <= t <= T:
                    steps.append(abs(p - prev_p) / prev_p if prev_p else None)
                    r = srows.get(t)
                    if r:
                        if p > prev_p:
                            up_n += 1
                            up_after_out += r["dem"] > r["sold"]
                        else:
                            down_n += 1
                            down_after_full += (r["stock"] >= 0.5 * shelf)
                prev_p = p
            for t in range(1, T + 1):
                p = eff.get(sid, {}).get(t)
                if p is None:
                    continue
                levels.append(p)
                if t > T - LAST:
                    last_lv.append(p)
                elif T - 2 * LAST < t <= T - LAST:
                    mid_lv.append(p)
                peers = [eff[o][t] for z in g.store_zones.get(sid, []) for o in g.zones[z]["stores"]
                         if o != sid and o in eff and eff[o].get(t)]
                if peers:
                    peer_ratio.append(p / (sum(peers) / len(peers)))
                r = srows.get(t - 1)
                snap = g.snap.get((t - 1, sid))
                cps.append(p)
                cst.append(r["stock"] / shelf if r else None)
                crt.append(snap["rating"] if snap else None)
            for t in range(1, T + 1):
                so, de, rev = g.sales.get((t, sid), (0, 0, 0))
                if so:
                    realized.append(rev / so)
        lv = med(levels)
        out[tm] = {
            "price_changes": sum(changes), "changes_per_100_ticks_per_store": rnd(sum(changes) / len(my) / T * 100, 1),
            "warmup_prices_t0_5": warm[:10], "price_med": lv, "price_p10": pct(levels, 0.1), "price_p90": pct(levels, 0.9),
            "markup_vs_cheapest": rnd(lv / cheapest, 3) if lv and cheapest else None,
            "markup_vs_avg_supplier": rnd(lv / avgp, 3) if lv and avgp else None,
            "price_vs_zone_peers_med": rnd(med(peer_ratio), 3), "realized_price_med": rnd(med(realized), 1),
            "price_last30_med": med(last_lv), "price_prev30_med": med(mid_lv),
            "step_rel_med": rnd(med(steps), 3), "up_moves": up_n, "down_moves": down_n,
            "up_when_stockout_share": rnd(up_after_out / up_n, 2) if up_n else None,
            "down_when_half_full_share": rnd(down_after_full / down_n, 2) if down_n else None,
            "corr_price_stock": rnd(corr(cps, cst), 2), "corr_price_rating": rnd(corr(cps, crt), 2),
        }
    return out


# ------------------------------------------------------------------ rating
def rating(g: Game, stock):
    T = g.ticks
    marks = [1, 10, 50, 100, T // 2, T]
    out = {}
    for tm in g.id_by_team:
        my = [sid for sid, o in g.owner.items() if o == tm]
        if not my:
            out[tm] = {}
            continue
        traj = {}
        for m in marks:
            vals = []
            for sid in my:
                for dt_ in (0, 1, -1, 2, -2):
                    s = g.snap.get((m + dt_, sid))
                    if s and s["rating"] is not None:
                        vals.append(s["rating"])
                        break
            traj[m] = rnd(mean(vals), 2)
        fin = [s["rating"] for s in g.results.get("stores", []) if s.get("ownerTeamName") == tm]

        def fill(a, b):
            so = sum(stock[sid]["rows"][t]["sold"] for sid in my if sid in stock for t in range(a, b + 1) if t in stock[sid]["rows"])
            de = sum(stock[sid]["rows"][t]["dem"] for sid in my if sid in stock for t in range(a, b + 1) if t in stock[sid]["rows"])
            return rnd(so / de, 3) if de else None
        out[tm] = {"rating_at": traj, "rating_final": [rnd(x, 2) for x in fin],
                   "fill_first50": fill(1, 50), "fill_mid": fill(51, T - LAST), "fill_last30": fill(T - LAST + 1, T)}
    return out


# ------------------------------------------------------------------ API fingerprint
def api(g: Game):
    tt = g.tick_times()
    out = {}
    per = defaultdict(lambda: {"requests": Counter(), "rules": Counter(), "contract_lat": [], "submits": Counter(),
                               "cancels": 0, "sse": Counter(), "slow": []})
    for x in g.log:
        tm = x["team"]
        if tm not in g.id_by_team:
            continue
        p = per[tm]
        ev = x["kv"].get("event", "")
        if ev.startswith("request."):
            kv = x["kv"]
            key = "%s %s %s @%s" % (kv.get("method", "?"), kv.get("route", "?"), kv.get("status", "?"), kv.get("phaseStart", "?"))
            if ev == "request.slow":
                p["slow"].append((x["kv"].get("route"), int(x["kv"].get("elapsedMs", 0))))
            else:
                p["requests"][key] += 1
        elif ev.startswith("rule."):
            p["rules"][ev[5:] + ("@tick0" if x["tick"] == 0 else "@tick>0")] += 1
        elif ev.startswith("sse."):
            p["sse"][ev] += 1
        elif x["msg"].startswith("contract submitted"):
            p["submits"][x["tick"]] += 1
            if x["tick"] in tt and x["local"] and tt[x["tick"]]:
                p["contract_lat"].append(x["local"] - tt[x["tick"]])
        elif x["msg"].startswith("contract cancelled"):
            p["cancels"] += 1
    for tm in g.id_by_team:
        p = per[tm]
        lat = p["contract_lat"]
        periodic = None
        err_ticks = sorted({x["tick"] for x in g.log if x["team"] == tm and x["kv"].get("event", "").startswith("request.4") and x["tick"] > 0})
        if len(err_ticks) >= 4:
            periodic = top([b - a for a, b in zip(err_ticks, err_ticks[1:])], 2)
        out[tm] = {
            "non2xx": dict(p["requests"]), "rule_errors": dict(p["rules"]), "sse": dict(p["sse"]), "slow": p["slow"][:5],
            "contract_submits": sum(p["submits"].values()), "ticks_with_submits": len(p["submits"]),
            "submit_latency_ms_med": med(lat), "submit_latency_ms_p10": pct(lat, 0.1), "submit_latency_ms_p90": pct(lat, 0.9),
            "cancels_logged": p["cancels"], "playing_error_tick_gaps": periodic,
        }
    return out


# ------------------------------------------------------------------ outcome
def outcome(g: Game, auc, sup):
    res = {}
    for rank, tm, score, bal, rev, inv, ref, nst in g.standings():
        spend = sum(w["price"] for w in auc.get(tm, {}).get("wins", []))
        s = sup.get(tm, {})
        gross, refunds = s.get("gross_spend", 0), s.get("refunds", 0)
        resid = g.start_balance + rev - spend - gross + refunds - bal
        res[tm] = {"rank": rank, "score": score, "balance": bal, "revenue": rev, "inventory_value": inv,
                   "contract_refund_value": ref, "stores": nst, "store_spend": spend, "contract_gross": gross,
                   "cancel_refunds": refunds, "gross_margin": rev - gross + refunds,
                   "identity_residual": resid, "classification": g.classification(tm)}
    return res


# ------------------------------------------------------------------ engine facts
def engine(g: Game, rounds):
    tt = g.tick_times()
    ts = [tt[k] for k in sorted(tt) if tt[k]]
    gaps = [b - a for a, b in zip(ts, ts[1:])]
    starts = [rd["start_local"] for rd in g.rounds]
    ends = [rd["end_local"] for rd in g.rounds]
    between = [s2 - e1 for e1, s2 in zip(ends, starts[1:]) if s2 and e1]
    seq_ids = [r["store_id"] for r in rounds]
    sh = [r["shelf"] for r in rounds]
    ph = [x for x in g.log if "phase=PLAYING" in x["msg"] or "auction started" in x["msg"] or "-> FINISHED" in x["msg"]]
    return {
        "game": g.name, "game_id": g.game_id, "map_id": g.map_id, "ticks": g.ticks, "tick_ms": g.tick_ms,
        "round_s": g.round_s, "max_stores": g.max_stores, "duration_cap": g.duration_cap,
        "n_stores": len(g.stores), "n_zones": len(g.zones), "n_suppliers": len(g.suppliers),
        "supplier_prices": sorted(s["price"] for s in g.suppliers.values()),
        "supplier_capacity_total": sum(s["cap"] for s in g.suppliers.values()),
        "shelf_total": sum(s["shelf"] or 0 for s in g.stores.values()),
        "population_total": sum(z["pop"] for z in g.zones.values()),
        "state_zones_have_storeIds": g.state_zones_have_store_ids, "map_has_geometry": g.map_has_geometry,
        "n_rounds": len(g.rounds), "unsold_stores": sum(1 for r in rounds if not r["winner"]),
        "round_dur_ms_med": med([r["dur_ms"] for r in rounds]), "gap_between_rounds_ms_med": med(between),
        "gap_between_rounds_ms_max": max(between) if between else None,
        "auction_total_s": rnd((ends[-1] - starts[0]) / 1000, 1) if starts and ends else None,
        "sequence_corr_store_id": rnd(corr(list(range(len(seq_ids))), seq_ids), 2),
        "sequence_corr_shelf": rnd(corr(list(range(len(sh))), sh), 2),
        "tick_gap_ms_med": med(gaps), "tick_gap_ms_p05": pct(gaps, 0.05), "tick_gap_ms_p95": pct(gaps, 0.95),
        "tick_gaps_lt_half": sum(1 for x in gaps if g.tick_ms and x < g.tick_ms / 2),
        "tick_gaps_gt_1_5": sum(1 for x in gaps if g.tick_ms and x > 1.5 * g.tick_ms),
        "playing_wall_s": rnd((ts[-1] - ts[0]) / 1000, 1) if ts else None,
        "phase_lines": [x["msg"][:110] for x in ph][:4],
        "tz_offset_ms": g.tz_ms,
    }


# ------------------------------------------------------------------ families
def families(g: Game, houses, fam_map):
    fams = defaultdict(list)
    for tm in g.id_by_team:
        f = fam_map.get(tm) or fam_map.get(f"id:{g.id_by_team[tm]}") or default_family(tm, g.display.get(tm))
        houses[tm]["family"] = f
        fams[f].append(tm)
    knobs = [("auction", "open_bid_med"), ("auction", "first_bid_med"), ("auction", "max_bid"), ("auction", "max_pct_balance"),
             ("auction", "inc_mode"), ("auction", "ratio_med"), ("auction", "last_bid_t_end_ms_med"), ("auction", "n_rounds_bid"),
             ("supply", "dur_med"), ("supply", "qty_med"), ("supply", "qty_per_shelf_med"), ("supply", "premium_med"),
             ("supply", "reup_lead_med"), ("supply", "cancels"), ("supply", "fill_ratio"), ("supply", "overflow_units"),
             ("pricing", "price_med"), ("pricing", "markup_vs_cheapest"), ("pricing", "changes_per_100_ticks_per_store"),
             ("pricing", "price_vs_zone_peers_med"), ("pricing", "warmup_prices_t0_5")]
    out = {}
    for f, seats in sorted(fams.items()):
        seats.sort(key=lambda t: houses[t]["outcome"].get("rank", 99))
        table = {}
        differs = []
        for sec, k in knobs:
            vals = {t: houses[t].get(sec, {}).get(k) for t in seats}
            table[f"{sec}.{k}"] = vals
            nums = [v for v in vals.values() if isinstance(v, (int, float))]
            if len(nums) >= 2 and max(nums) != min(nums):
                m = abs(mean(nums)) or 1
                if (max(nums) - min(nums)) / m > 0.1:
                    differs.append(f"{sec}.{k}")
        out[f] = {"seats": seats, "best": seats[0], "scores": {t: houses[t]["outcome"].get("score") for t in seats},
                  "display": {t: g.display.get(t) for t in seats}, "team_ids": {t: g.id_by_team[t] for t in seats},
                  "knobs": table, "knobs_that_differ": differs}
    return out


# ------------------------------------------------------------------ main
def profile(root, fam_map=None):
    g = Game(root)
    rounds, auc = auction(g)
    stock = rebuild_stock(g)
    sup = supply(g, stock)
    pri = pricing(g, stock)
    rat = rating(g, stock)
    ap = api(g)
    outc = outcome(g, auc, sup)
    houses = {}
    for tm in g.id_by_team:
        houses[tm] = {"team_id": g.id_by_team[tm], "display": g.display.get(tm), "auction": auc.get(tm, {}),
                      "supply": sup.get(tm, {}), "pricing": pri.get(tm, {}), "rating": rat.get(tm, {}),
                      "api": ap.get(tm, {}), "outcome": outc.get(tm, {})}
    fams = families(g, houses, fam_map or {})
    return g, {"engine": engine(g, rounds), "standings": [list(x) for x in g.standings()], "rounds": rounds,
               "houses": houses, "families": fams}


def fmt(v):
    if v is None:
        return "-"
    if isinstance(v, float):
        return f"{v:.3g}" if abs(v) < 100 else f"{v:.0f}"
    if isinstance(v, (list, tuple)):
        return "[" + ",".join(fmt(x) for x in v) + "]"
    if isinstance(v, dict):
        return "{" + ",".join(f"{k}:{fmt(x)}" for k, x in v.items()) + "}"
    return str(v)


def print_report(g, P):
    e = P["engine"]
    print(f"# {e['game']} (game {e['game_id']}, map {e['map_id']}): {e['ticks']} ticks x {e['tick_ms']} ms, "
          f"rounds {e['round_s']} s, max {e['max_stores']} stores, contract cap {e['duration_cap']} ticks")
    print(f"  stores {e['n_stores']} (shelf total {e['shelf_total']}), zones {e['n_zones']} (pop {e['population_total']}), "
          f"drills {e['n_suppliers']} prices {e['supplier_prices']} cap {e['supplier_capacity_total']}/tick")
    print(f"  /game/state zones[].storeIds: {e['state_zones_have_storeIds']}; map geometry: {e['map_has_geometry']}; "
          f"rounds {e['n_rounds']} (unsold {e['unsold_stores']}), round {e['round_dur_ms_med']} ms, gap {e['gap_between_rounds_ms_med']} ms "
          f"(max {e['gap_between_rounds_ms_max']}), auction {e['auction_total_s']} s")
    print(f"  tick gap ms med {e['tick_gap_ms_med']} p05 {e['tick_gap_ms_p05']} p95 {e['tick_gap_ms_p95']} "
          f"(<half {e['tick_gaps_lt_half']}, >1.5x {e['tick_gaps_gt_1_5']}); playing wall {e['playing_wall_s']} s")
    H = P["houses"]
    print("\n## Standings and score decomposition")
    print(f"{'#':>2} {'house':<10} {'family':<9} {'score':>9} {'revenue':>9} {'stores$':>7} {'contr$':>8} {'refund':>6} "
          f"{'margin':>8} {'inv':>6} {'cref':>6} resid")
    for rank, tm, *_ in P["standings"]:
        o = H[tm]["outcome"]
        print(f"{rank:>2} {tm:<10} {H[tm]['family'][:9]:<9} {o['score']:>9} {o['revenue']:>9} {o['store_spend']:>7} "
              f"{o['contract_gross']:>8} {o['cancel_refunds']:>6} {o['gross_margin']:>8} {o['inventory_value']:>6} "
              f"{o['contract_refund_value']:>6} {o['identity_residual']}{'  ' + o['classification'] if o['classification'] else ''}")
    print("\n## Auction (per house)")
    for tm in sorted(H, key=lambda t: H[t]["outcome"].get("rank", 99)):
        a = H[tm]["auction"]
        if not a.get("n_bids"):
            print(f"- {tm}: no bids; errors {fmt(a.get('errors'))}")
            continue
        wins = "; ".join(f"r{w['seq']} {w['store']} shelf {w['shelf']} (#{w['shelf_rank']}, pop#{w['pop_rank']}) "
                         f"{w['price']} = {w['pct_balance']:.0%} bal" for w in a["wins"])
        print(f"- {tm}: {a['n_bids']} bids in {a['n_rounds_bid']} rounds (first r{a['first_round_bid']}, shelf rank med "
              f"{a['store_shelf_rank_med']}, pop rank med {a['store_pop_rank_med']}); open med {a['open_bid_med']} first med "
              f"{a['first_bid_med']} (x{fmt(a['first_bid_vs_high_med'])} of high) at +{a['first_bid_t_from_start_ms_med']} ms; "
              f"{a['pattern']} (inc med {a['inc_med']}, ratio {a['ratio_p25']}-{a['ratio_p75']}); last bid {a['last_bid_t_end_ms_med']} ms "
              f"before end (min {a['last_bid_t_end_ms_min']}); max {a['max_bid']} = {a['max_pct_balance']:.0%} bal; outbid {a['outbid_events']}x "
              f"answered {fmt(a['outbid_answered_share'])} in {a['outbid_reaction_ms_med']} ms; gap min {a['attempt_gap_ms_min']} ms; "
              f"after-max bids {a['bids_after_max_stores']}; errors {fmt(a['errors'])}")
        print(f"    wins: {wins or 'none'}")
    print("\n## Supply")
    print(f"{'house':<10} {'n':>4} {'dur':>4} {'@cap':>4} {'qty':>4} {'q/sh':>5} {'prem':>4} {'drill':<12} {'qdel':>4} {'lead':>4} "
          f"{'cad':>4} {'canc':>4} {'cLast':>5} {'plan/t':>6} {'sold/t':>6} {'fill':>5} {'so%':>5} {'full%':>5} {'waste':>6} {'last':>4} {'L30':>3}")
    for tm in sorted(H, key=lambda t: H[t]["outcome"].get("rank", 99)):
        s = H[tm]["supply"]
        if not s.get("n_contracts"):
            print(f"{tm:<10} {0:>4}")
            continue
        print(f"{tm:<10} {s['n_contracts']:>4} {fmt(s['dur_med']):>4} {fmt(s['dur_at_cap_share']):>4} {fmt(s['qty_med']):>4} "
              f"{fmt(s['qty_per_shelf_med']):>5} {fmt(s['premium_med']):>4} {fmt(s['supplier_rank_top'][:2]):<12} {fmt(s['queue_delay_med']):>4} "
              f"{fmt(s['reup_lead_med']):>4} {fmt(s['submit_cadence_med']):>4} {s['cancels']:>4} {fmt(s['cancel_last_tick_share']):>5} "
              f"{fmt(s['planned_units_per_tick']):>6} {fmt(s['sold_per_tick']):>6} {fmt(s['fill_ratio']):>5} {fmt(s['stockout_ticks_share']):>5} "
              f"{fmt(s['shelf_full_ticks_share']):>5} {s['overflow_units']:>6} {s['last_contract_tick']:>4} {s['contracts_last30']:>3}")
    print("\n## Pricing and rating")
    print(f"{'house':<10} {'warm-up t0-5':<22} {'med':>4} {'p10':>4} {'p90':>4} {'xchp':>5} {'peer':>5} {'chg/100':>7} {'step':>5} "
          f"{'upSO':>5} {'dnF':>5} {'cStk':>5} {'cRat':>5} {'L30':>4} {'r@10':>5} {'r@50':>5} {'rEnd':>10} {'fillL30':>7}")
    for tm in sorted(H, key=lambda t: H[t]["outcome"].get("rank", 99)):
        p, r = H[tm]["pricing"], H[tm]["rating"]
        if not p:
            continue
        print(f"{tm:<10} {fmt(p['warmup_prices_t0_5'][:5]):<22} {fmt(p['price_med']):>4} {fmt(p['price_p10']):>4} {fmt(p['price_p90']):>4} "
              f"{fmt(p['markup_vs_cheapest']):>5} {fmt(p['price_vs_zone_peers_med']):>5} {fmt(p['changes_per_100_ticks_per_store']):>7} "
              f"{fmt(p['step_rel_med']):>5} {fmt(p['up_when_stockout_share']):>5} {fmt(p['down_when_half_full_share']):>5} "
              f"{fmt(p['corr_price_stock']):>5} {fmt(p['corr_price_rating']):>5} {fmt(p['price_last30_med']):>4} "
              f"{fmt(r['rating_at'].get(10)):>5} {fmt(r['rating_at'].get(50)):>5} {fmt(r['rating_final']):>10} {fmt(r['fill_last30']):>7}")
    print("\n## API fingerprint (server.log: only non-2xx, bids, contracts are logged; warnings are rate-limited)")
    for tm in sorted(H, key=lambda t: H[t]["outcome"].get("rank", 99)):
        a = H[tm]["api"]
        print(f"- {tm}: submits {a['contract_submits']} over {a['ticks_with_submits']} ticks, latency after tick med "
              f"{a['submit_latency_ms_med']} ms (p10 {a['submit_latency_ms_p10']}, p90 {a['submit_latency_ms_p90']}); non-2xx "
              f"{fmt(a['non2xx'])}; rules {fmt(a['rule_errors'])}{'; error tick gaps ' + fmt(a['playing_error_tick_gaps']) if a['playing_error_tick_gaps'] else ''}"
              f"{'; sse ' + fmt(a['sse']) if a['sse'] else ''}{'; slow ' + fmt(a['slow']) if a['slow'] else ''}")
    print("\n## Families")
    for f, d in P["families"].items():
        seats = ", ".join("%s (%s)" % (t, d["scores"][t]) for t in d["seats"])
        print(f"- {f}: seats {seats}; best {d['best']}")
        for k in d["knobs_that_differ"]:
            print(f"    {k}: " + ", ".join(f"{t}={fmt(v)}" for t, v in d["knobs"][k].items()))


def check(g, P):
    ref = read_summary_standings(g.root)
    mine = [(r, tm, sc) for r, tm, sc, *_ in P["standings"]]
    if not ref:
        print("check: no SUMMARY.md standings to compare", file=sys.stderr)
        return True
    ok = [(t, s) for _, t, s in ref] == [(t, s) for _, t, s in mine] and [r for r, _, _ in ref] == [r for r, _, _ in mine]
    print(f"check: standings vs SUMMARY.md: {'OK' if ok else 'MISMATCH'} ({len(ref)} rows)")
    if not ok:
        for a, b in zip(ref, mine):
            if a != b:
                print(f"  SUMMARY {a} vs export {b}")
    return ok


def main(argv=None):
    ap = argparse.ArgumentParser(description=__doc__, formatter_class=argparse.RawDescriptionHelpFormatter)
    ap.add_argument("game_dir")
    ap.add_argument("--json", help="write the full profile as JSON")
    ap.add_argument("--family", action="append", default=[], help='"House name=family" or "id:3=family" (repeatable)')
    ap.add_argument("--family-file", help="JSON object {house or id:N: family}")
    ap.add_argument("--check", action="store_true", help="compare standings with SUMMARY.md, exit 1 on mismatch")
    ap.add_argument("--quiet", action="store_true", help="no text report")
    a = ap.parse_args(argv)
    fam = {}
    if a.family_file:
        fam.update(json.loads(Path(a.family_file).read_text()))
    for item in a.family:
        k, _, v = item.partition("=")
        fam[k.strip()] = v.strip()
    g, P = profile(a.game_dir, fam)
    if not a.quiet:
        print_report(g, P)
    if a.json:
        Path(a.json).write_text(json.dumps(P, indent=1, default=str))
    ok = check(g, P) if a.check else True
    return 0 if ok else 1


if __name__ == "__main__":
    sys.exit(main())
