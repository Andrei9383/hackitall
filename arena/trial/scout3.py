"""Scout #3 (card #151): per-house tables and hypothesis tests on two practice exports of one map.

    python3 -I arena/trial/scout3.py G7=<export dir> G12=<export dir> [G13=<dir> ...] [--json out.json] [--md out.md]
        [--prior team/reports/trial/scout2-crossgame.json] [--families team/reports/trial/scout3-crossgame-families.json]
        [--section all|houses|auction|pricing|supply|h1|h2|h3|h4|h5|rivals|fingerprint|diff]

Games are given oldest first. --md writes the per-house tables, the neighbour-adjusted scores, the H1 / H2 numbers and
the "what changed" diff as markdown with sanitized house names (ready to paste into a report).

Each KEY=DIR is one admin export in the arena/trial/trialdata.py format (here two 20-house games on "Sunday40").
Sections (all printed by default):
  houses   per-house outcome: units, revenue, realised price, supply cost per sold unit, store spend, rating path
  auction  every round: store, fair share, rank among the stores still for sale, bidders, slots and cash left in the
           room, winner, price, price per fair-share customer; per-house bid style (ladder / sealed, ms before end,
           amount as a fraction of the cash at that moment)
  pricing  per-house price curve (ticks 1..500) vs the zone's sales-weighted average and vs R = 3 x average list price
  supply   durations, qty / shelf, premium, drills, cancel timing (ticks before endTick), tick-0 submit time from
           server.log, effective cost per delivered unit vs list
  h1       units vs price as the source of the score gap (log-variance split, 1st vs 6th decomposition)
  h2       store revenue model: engine share sum_z pop_z * r_i / sum_j r_j and an OLS on pop share, stores per zone,
           zone-mates' ratings, own rating, own price
  h3       the late auction tail (price per fair-share customer vs round index, slots and cash left)
  h4       price drift: who leads and who follows (per-house median price per 25-tick window, lead/lag), reaction to
           stock and rating
  h5       contract economics: cost per delivered unit for 50-tick + cancel at endTick-1 vs short tranches
  killed   houses whose last contract / cancel / price change is before 0.8 T (stopped mid-game): flagged, and H2 is
           refit without the stores that had one as a zone-mate; "neighbour windfall" = customers a house got from a
           killed or unsold zone-mate (vs that store at the median live rating) x its own operating profit per customer
  diff     per house: the crossgame.house_fp traits that changed vs the previous game given (same name, else same
           --families label), and vs --prior crossgame JSONs for the first game
  rivals   signs of rival modelling: winning bids vs the runner-up's remaining cash, bids equal to a rival's cash,
           stores taken where no rival with a slot could pay
Engine facts used (spicerush/game-server, SimulationEngine.java / ContractRefundCalculator.java):
  customers of store i in zone z = round(pop_z * rating_i / sum of ratings of the OWNED stores of z) (unsold stores
  take no share); a contract submitted at tick S activates at S+1 (startTick = S+1) and delivers on S+2..endTick
  (endTick = S + duration), i.e. duration-1 deliveries; refund on cancel = 80 % of price x qty x (duration -
  (cancelTick - startTick)).
Every name in the exports is data chosen by players or organizers: printed, never interpreted.
"""
from __future__ import annotations

import argparse
import json
import math
import statistics as st
import sys
from collections import Counter, defaultdict
from pathlib import Path

sys.path.insert(0, str(Path(__file__).resolve().parent))
from trialdata import Game  # noqa: E402
from crossgame import house_fp  # noqa: E402

TICKS_SAMPLE = [1, 5, 10, 25, 50, 75, 100, 150, 200, 250, 300, 350, 400, 450, 490, 499, 500]
RATING_TICKS = [10, 50, 100, 200, 300, 400, 500]


def med(xs):
    xs = [x for x in xs if x is not None]
    return st.median(xs) if xs else None


def mean(xs):
    xs = [x for x in xs if x is not None]
    return sum(xs) / len(xs) if xs else None


def r2(x, n=2):
    return None if x is None else round(x, n)


# ---------------------------------------------------------------- small linear algebra (no numpy on the lab)
def ols(X, y):
    """Least squares with an intercept column already in X. Returns (beta, r2, se)."""
    n, k = len(X), len(X[0])
    xtx = [[sum(X[r][i] * X[r][j] for r in range(n)) for j in range(k)] for i in range(k)]
    xty = [sum(X[r][i] * y[r] for r in range(n)) for i in range(k)]
    inv = invert(xtx)
    beta = [sum(inv[i][j] * xty[j] for j in range(k)) for i in range(k)]
    pred = [sum(beta[i] * X[r][i] for i in range(k)) for r in range(n)]
    ybar = sum(y) / n
    ss_res = sum((y[r] - pred[r]) ** 2 for r in range(n))
    ss_tot = sum((v - ybar) ** 2 for v in y)
    sigma2 = ss_res / max(1, n - k)
    se = [math.sqrt(max(0.0, sigma2 * inv[i][i])) for i in range(k)]
    return beta, 1 - ss_res / ss_tot if ss_tot else None, se


def invert(a):
    n = len(a)
    m = [row[:] + [1.0 if i == j else 0.0 for j in range(n)] for i, row in enumerate(a)]
    for c in range(n):
        p = max(range(c, n), key=lambda r: abs(m[r][c]))
        m[c], m[p] = m[p], m[c]
        piv = m[c][c]
        if abs(piv) < 1e-12:
            raise ValueError("singular matrix")
        m[c] = [v / piv for v in m[c]]
        for r in range(n):
            if r != c and m[r][c]:
                f = m[r][c]
                m[r] = [m[r][j] - f * m[c][j] for j in range(2 * n)]
    return [row[n:] for row in m]


def corr(xs, ys):
    n = len(xs)
    if n < 3:
        return None
    mx, my = sum(xs) / n, sum(ys) / n
    sx = math.sqrt(sum((x - mx) ** 2 for x in xs))
    sy = math.sqrt(sum((y - my) ** 2 for y in ys))
    if not sx or not sy:
        return None
    return sum((x - mx) * (y - my) for x, y in zip(xs, ys)) / (sx * sy)


# ---------------------------------------------------------------- per-game derived data
class G:
    def __init__(self, key, root):
        self.key = key
        self.g = g = Game(root)
        self.T = g.ticks
        self.R = 3 * g.avg_supplier_price()
        self.cheap = g.cheapest_price()
        self.list_rank = {sid: i + 1 for i, sid in enumerate(sorted(g.suppliers, key=lambda s: (g.suppliers[s]["price"], s)))}
        self.teams = [t for t in g.team_by_id.values()]
        self.stand = {x[1]: x for x in g.standings()}
        self.rank = {t: x[0] for t, x in self.stand.items()}
        self.score = {t: x[2] for t, x in self.stand.items()}
        self.round_of_store = {rd["store"]: rd for rd in g.rounds}
        self.owner = dict(g.owner)
        self.stores_of = defaultdict(list)
        for sid, t in self.owner.items():
            self.stores_of[t].append(sid)
        # price step function per store from price_changes (exact), snap as a fallback
        self.price_at = {}
        for sid in g.stores:
            ch = g.price_changes.get(sid, [])
            arr = [None] * (self.T + 2)
            cur = None
            j = 0
            for t in range(self.T + 2):
                while j < len(ch) and ch[j][0] <= t:
                    cur = ch[j][1]
                    j += 1
                arr[t] = cur
            self.price_at[sid] = arr
        # zone sales-weighted average price per tick (revenue / units over owned stores of the zone)
        zrev = defaultdict(lambda: [0, 0])
        for (t, sid, zid), (so, de, rev) in g.sales_zone.items():
            a = zrev[(t, zid)]
            a[0] += rev
            a[1] += so
        self.zavg = {k: v[0] / v[1] for k, v in zrev.items() if v[1] > 0}
        # rating per (tick, store) from the recorder snapshots
        self.rating = {(t, sid): row["rating"] for (t, sid), row in g.snap.items()}
        self.fair = {sid: g.store_pop_share(sid) for sid in g.stores}
        # houses that stopped acting mid-game (no contract submitted / cancelled and no price change after tick X)
        last = defaultdict(int)
        for c in g.contracts:
            last[c["team"]] = max(last[c["team"]], c["submitted"] or 0, c["cancelled"] or 0)
        for sid, ch in g.price_changes.items():
            o = self.owner.get(sid)
            if o and ch:
                last[o] = max(last[o], ch[-1][0])
        self.last_action = dict(last)
        self.killed = {t: last.get(t, 0) for t in self.teams if last.get(t, 0) < 0.8 * self.T}

    def rating_at(self, sid, t):
        for d in range(0, 6):
            v = self.rating.get((t - d, sid))
            if v is not None:
                return v
        return None

    def balance_before_round(self, team, seq):
        spent = sum(rd["price"] for rd in self.g.rounds if rd["winner"] == team and rd["seq"] < seq)
        return self.g.start_balance - spent

    def wins_before(self, team, seq):
        return sum(1 for rd in self.g.rounds if rd["winner"] == team and rd["seq"] < seq)


# ---------------------------------------------------------------- houses
def contract_refund(c, pen):
    if c["status"] != "CANCELLED" or c["cancelled"] is None:
        return 0
    cost_t = c["price"] * c["qty"]
    if c["start"] is None:
        return 0 if c["cancelled"] >= c["end"] else cost_t * c["dur"] * (100 - pen) // 100
    rem = max(0, c["dur"] - (c["cancelled"] - c["start"]))
    return cost_t * rem * (100 - pen) // 100


def delivered_ticks(c, T):
    """Delivery ticks of a contract (engine: startTick+1 .. endTick, stopped by a cancel or the game end)."""
    if c["start"] is None:
        return 0
    last = c["end"]
    if c["status"] == "CANCELLED" and c["cancelled"] is not None:
        last = min(last, c["cancelled"])
    last = min(last, T)
    return max(0, last - c["start"])


def houses(G_):
    g = G_.g
    out = {}
    units = defaultdict(int)
    rev = defaultdict(int)
    dem = defaultdict(int)
    for (t, sid), (so, de, rv) in g.sales.items():
        o = G_.owner.get(sid)
        if o:
            units[o] += so
            rev[o] += rv
            dem[o] += de
    spend = defaultdict(int)
    refund = defaultdict(int)
    paid_ticks = defaultdict(int)
    deliv = defaultdict(int)
    list_cost = defaultdict(int)
    for c in g.contracts:
        spend[c["team"]] += c["price"] * c["qty"] * c["dur"]
        refund[c["team"]] += contract_refund(c, g.penalty_pct)
        d = delivered_ticks(c, G_.T)
        deliv[c["team"]] += d * c["qty"]
        list_cost[c["team"]] += d * c["qty"] * g.suppliers[c["supplier"]]["price"]
    for t in G_.teams:
        sids = sorted(G_.stores_of.get(t, []))
        st_spend = sum(G_.round_of_store[s]["price"] for s in sids)
        net_supply = spend[t] - refund[t]
        rpath = {}
        for tk in RATING_TICKS:
            rpath[tk] = [r2(G_.rating_at(s, tk)) for s in sids]
        out[t] = {
            "rank": G_.rank.get(t), "score": G_.score.get(t), "stores": [g.stores[s]["name"] for s in sids],
            "fair_share": [round(G_.fair[s]) for s in sids],
            "store_spend": st_spend, "units": units[t], "revenue": rev[t],
            "avg_price": r2(rev[t] / units[t]) if units[t] else None,
            "contract_spend": spend[t], "cancel_refund": refund[t], "net_supply": net_supply,
            "supply_per_sold_unit": r2(net_supply / units[t]) if units[t] else None,
            "delivered_units": deliv[t],
            "eff_cost_per_delivered_vs_list": r2(net_supply / list_cost[t], 3) if list_cost[t] else None,
            "fill": r2(units[t] / dem[t], 3) if dem[t] else None,
            "rating_path": rpath,
        }
    return out


# ---------------------------------------------------------------- auction
def auction(G_):
    g = G_.g
    rounds = []
    sold_before = set()
    bids_by_round = defaultdict(list)
    for b in g.bids:
        bids_by_round[b["round"]].append(b)
    for rd in g.rounds:
        seq = rd["seq"]
        remaining = [s for s in g.stores if s not in sold_before]
        ranked = sorted(remaining, key=lambda s: -G_.fair[s])
        rank_remaining = ranked.index(rd["store"]) + 1
        slots = {}
        cash = {}
        for t in G_.teams:
            w = G_.wins_before(t, seq)
            if w < g.max_stores:
                slots[t] = g.max_stores - w
                cash[t] = G_.balance_before_round(t, seq)
        bl = bids_by_round[rd["id"]]
        bidders = sorted({b["team"] for b in bl})
        top_by_team = {}
        for b in bl:
            top_by_team[b["team"]] = max(top_by_team.get(b["team"], 0), b["amount"])
        runner = sorted(top_by_team.items(), key=lambda kv: -kv[1])
        second = runner[1] if len(runner) > 1 else None
        cash_sorted = sorted(cash.values(), reverse=True)
        rounds.append({
            "seq": seq, "store": g.stores[rd["store"]]["name"], "store_id": rd["store"],
            "zones": len(g.store_zones[rd["store"]]), "fair": round(G_.fair[rd["store"]]),
            "shelf": g.stores[rd["store"]]["shelf"],
            "rank_remaining": rank_remaining, "n_remaining": len(remaining),
            "houses_with_slot": len(slots), "slots_left": sum(slots.values()),
            "cash_with_slot": sum(cash.values()), "max_cash": cash_sorted[0] if cash_sorted else None,
            "second_cash": cash_sorted[1] if len(cash_sorted) > 1 else None,
            "bidders": len(bidders), "n_bids": len(bl), "winner": rd["winner"], "price": rd["price"],
            "per_fair": r2(rd["price"] / G_.fair[rd["store"]]) if rd["price"] and G_.fair[rd["store"]] else None,
            "runner_up": second[0] if second else None, "runner_up_bid": second[1] if second else None,
            "winner_cash": cash.get(rd["winner"]) if rd["winner"] else None,
            "runner_up_cash": cash.get(second[0]) if second else None,
        })
        sold_before.add(rd["store"])
    # per-house bid style
    per = defaultdict(lambda: {"bids": [], "rounds": set()})
    for rd in g.rounds:
        for b in bids_by_round[rd["id"]]:
            bal = G_.balance_before_round(b["team"], rd["seq"])
            ms = rd["end_local"] - b["local"] if rd["end_local"] and b["local"] else None
            per[b["team"]]["bids"].append({"seq": rd["seq"], "store": g.stores[rd["store"]]["name"], "amount": b["amount"],
                                           "ms_before_end": ms, "frac_cash": r2(b["amount"] / bal, 3) if bal else None,
                                           "won": rd["winner"] == b["team"] and rd["price"] == b["amount"]})
            per[b["team"]]["rounds"].add(rd["seq"])
    style = {}
    for t in G_.teams:
        p = per.get(t)
        if not p:
            style[t] = {"n_bids": 0}
            continue
        bpr = Counter(b["seq"] for b in p["bids"])
        last_ms = []
        fracs = []
        for seq in sorted(p["rounds"]):
            bs = [b for b in p["bids"] if b["seq"] == seq]
            last_ms.append(bs[-1]["ms_before_end"])
            fracs.append(max(b["frac_cash"] or 0 for b in bs))
        style[t] = {
            "n_bids": len(p["bids"]), "rounds": sorted(p["rounds"]), "first_round": min(p["rounds"]),
            "bids_per_round": r2(len(p["bids"]) / len(p["rounds"])),
            "ladder_rounds": sum(1 for v in bpr.values() if v > 1), "single_rounds": sum(1 for v in bpr.values() if v == 1),
            "last_bid_ms_med": med(last_ms), "last_bid_ms_min": min(x for x in last_ms if x is not None) if any(x is not None for x in last_ms) else None,
            "max_frac_cash_per_round": fracs,
            "wins": [(b["seq"], b["store"], b["amount"], b["frac_cash"], b["ms_before_end"]) for b in p["bids"] if b["won"]],
        }
    return rounds, style, dict(per)


# ---------------------------------------------------------------- pricing
def pricing(G_):
    g = G_.g
    out = {}
    for t in G_.teams:
        sids = sorted(G_.stores_of.get(t, []))
        curve = {}
        rel = {}
        for tk in TICKS_SAMPLE:
            ps = [G_.price_at[s][tk] for s in sids]
            curve[tk] = ps
            rr = []
            for s in sids:
                p = G_.price_at[s][tk]
                zs = [G_.zavg.get((tk, z)) for z in g.store_zones[s]]
                zs = [z for z in zs if z]
                if p is not None and zs and p < 10 * G_.R:
                    rr.append(round(p / mean(zs), 3))
            rel[tk] = rr
        # windows: median price per 50 ticks as fraction of R
        win = {}
        for a in range(0, G_.T, 50):
            ps = [G_.price_at[s][tk] for s in sids for tk in range(max(1, a), a + 50) if G_.price_at[s][tk] is not None and G_.price_at[s][tk] < 10 * G_.R]
            win[a] = r2(med(ps) / G_.R, 3) if ps else None
        last = {s: [(tk, G_.price_at[s][tk]) for tk in range(G_.T - 5, G_.T + 1)] for s in sids}
        out[t] = {"curve": curve, "vs_zone": rel, "median_over_R_per_50": win,
                  "last_ticks": {g.stores[s]["name"]: [p for _, p in v] for s, v in last.items()},
                  "first_price_under_2R_tick": min((tk for s in sids for tk in range(0, 40) if G_.price_at[s][tk] is not None and G_.price_at[s][tk] < 2 * G_.R), default=None)}
    return out


# ---------------------------------------------------------------- supply
def supply(G_):
    g = G_.g
    out = {}
    # tick-0 submit time from server.log (ms after the PLAYING phase line)
    play0 = None
    for x in g.log:
        if "phase=PLAYING" in x["msg"] or "-> PLAYING" in x["msg"]:
            play0 = x["local"]
            break
    t0_ms = defaultdict(list)
    for x in g.log:
        if x["msg"].startswith("contract submitted") and x["tick"] == 0 and play0 and x["local"]:
            t0_ms[x["team"]].append(x["local"] - play0)
    for t in G_.teams:
        cs = [c for c in g.contracts if c["team"] == t]
        if not cs:
            out[t] = {"n": 0}
            continue
        shelf = {s: g.stores[s]["shelf"] for s in G_.stores_of.get(t, [])}
        canc = [c for c in cs if c["status"] == "CANCELLED"]
        before_end = Counter(c["end"] - c["cancelled"] for c in canc if c["cancelled"] is not None)
        prem = Counter(c["price"] - g.suppliers[c["supplier"]]["price"] for c in cs)
        drills = Counter(G_.list_rank[c["supplier"]] for c in cs)
        durs = Counter(c["dur"] for c in cs)
        qsh = [c["qty"] / shelf[c["store"]] for c in cs if shelf.get(c["store"])]
        out[t] = {
            "n": len(cs), "dur_top": durs.most_common(4), "qty_med": med([c["qty"] for c in cs]),
            "qty_over_shelf_med": r2(med(qsh), 3), "premium_top": prem.most_common(3),
            "drill_rank_top": drills.most_common(3), "cancelled": len(canc),
            "cancel_ticks_before_end_top": before_end.most_common(4),
            "cancel_at_end_minus_1": r2(before_end.get(1, 0) / len(canc), 3) if canc else None,
            "tick0_contracts": [(c["dur"], c["qty"], G_.list_rank[c["supplier"]], c["price"] - g.suppliers[c["supplier"]]["price"]) for c in cs if c["submitted"] == 0],
            "tick0_submit_ms_after_playing": sorted(t0_ms.get(t, []))[:6],
            "past_T": sum(1 for c in cs if c["end"] > G_.T and c["status"] != "CANCELLED"),
        }
    return out


# ---------------------------------------------------------------- hypotheses
def h1(games):
    rows = []
    for G_, H in games:
        for t, h in H.items():
            if h["units"]:
                rows.append((G_.key, t, h["score"], h["units"], h["avg_price"], h["revenue"], h["net_supply"], h["store_spend"]))
    lu = [math.log(r[3]) for r in rows]
    lp = [math.log(r[4]) for r in rows]
    lr = [math.log(r[5]) for r in rows]
    vu, vp, vr = st.pvariance(lu), st.pvariance(lp), st.pvariance(lr)
    cov = sum((a - mean(lu)) * (b - mean(lp)) for a, b in zip(lu, lp)) / len(lu)
    res = {"n": len(rows), "var_log_units": r2(vu, 4), "var_log_price": r2(vp, 4), "var_log_revenue": r2(vr, 4),
           "share_units": r2((vu + cov) / vr, 3), "share_price": r2((vp + cov) / vr, 3),
           "corr_score_units": r2(corr([r[2] for r in rows], [r[3] for r in rows]), 3),
           "corr_score_price": r2(corr([r[2] for r in rows], [r[4] for r in rows]), 3)}
    # top-6 only (the houses that matter)
    top = [r for r in rows if True]
    pairs = []
    for G_, H in games:
        ordered = sorted(H.items(), key=lambda kv: kv[1]["rank"])
        a, b = ordered[0], ordered[5]
        du = a[1]["units"] - b[1]["units"]
        dp = a[1]["avg_price"] - b[1]["avg_price"]
        pairs.append({"game": G_.key, "first": a[0], "sixth": b[0], "d_score": a[1]["score"] - b[1]["score"],
                      "d_revenue": a[1]["revenue"] - b[1]["revenue"],
                      "volume_part": round(du * b[1]["avg_price"]), "price_part": round(dp * b[1]["units"]),
                      "cross": round(du * dp), "d_supply": a[1]["net_supply"] - b[1]["net_supply"],
                      "d_store_spend": a[1]["store_spend"] - b[1]["store_spend"]})
    res["first_vs_sixth"] = pairs
    return res, rows


def store_rows(G_):
    """One row per owned store: realised customers, revenue, and the regressors of H2."""
    g = G_.g
    rows = []
    srev = defaultdict(int)
    sunits = defaultdict(int)
    for (t, sid), (so, de, rv) in g.sales.items():
        srev[sid] += rv
        sunits[sid] += so
    for sid, own in G_.owner.items():
        zs = g.store_zones[sid]
        # time-averaged engine share: sum_z pop_z * r_i / sum_j r_j over owned stores, per tick
        share_t = []
        mates_r = []
        own_r = []
        for tk in range(1, G_.T + 1, 5):
            ri = G_.rating_at(sid, tk)
            if ri is None:
                continue
            sh = 0.0
            mr = []
            for z in zs:
                owned = [s for s in g.zones[z]["stores"] if s in G_.owner]
                tot = sum(G_.rating_at(s, tk) or 0 for s in owned)
                sh += g.zones[z]["pop"] * ri / tot if tot else 0
                mr += [G_.rating_at(s, tk) for s in owned if s != sid]
            share_t.append(sh)
            mates_r.append(mean([x for x in mr if x is not None]) if mr else None)
            own_r.append(ri)
        nstores = mean([len(g.zones[z]["stores"]) for z in zs])
        nowned = mean([len([s for s in g.zones[z]["stores"] if s in G_.owner]) for z in zs])
        mates = sorted({G_.owner[s] for z in zs for s in g.zones[z]["stores"] if s in G_.owner and s != sid})
        killed_mates = sorted(m for m in mates if m in G_.killed)
        unsold_mates = sorted(g.stores[s]["name"] for z in zs for s in g.zones[z]["stores"] if s not in G_.owner)
        ps = [G_.price_at[sid][tk] for tk in range(20, G_.T + 1) if G_.price_at[sid][tk] is not None and G_.price_at[sid][tk] < 10 * G_.R]
        rows.append({"game": G_.key, "store": g.stores[sid]["name"], "owner": own, "owner_rank": G_.rank.get(own),
                     "zones": len(zs), "pop": sum(g.zones[z]["pop"] for z in zs), "fair": round(G_.fair[sid]),
                     "stores_per_zone": r2(nstores), "owned_per_zone": r2(nowned), "shelf": g.stores[sid]["shelf"],
                     "revenue": srev[sid], "units": sunits[sid], "engine_share_mean": r2(mean(share_t), 1),
                     "own_rating_mean": r2(mean(own_r), 3), "mates_rating_mean": r2(mean([x for x in mates_r if x is not None]), 3),
                     "own_rating_end": r2(G_.rating_at(sid, G_.T), 2), "price_med": med(ps), "mates": mates,
                     "price_paid": G_.round_of_store[sid]["price"], "round": G_.round_of_store[sid]["seq"],
                     "killed_mates": killed_mates, "unsold_mates": unsold_mates, "owner_killed": own in G_.killed})
    return rows


def counterfactual(G_, sid, killed_as="median"):
    """Engine customers of store sid per tick, actual vs a world where killed houses' stores keep the median rating of
    the other owned stores of the same tick and unsold zone-mates are owned at that median rating."""
    g = G_.g
    act = cf = 0.0
    n = 0
    for tk in range(1, G_.T + 1, 5):
        live = [G_.rating_at(s, tk) for s in G_.owner if G_.owner[s] not in G_.killed and G_.rating_at(s, tk) is not None]
        medr = med(live)
        ri = G_.rating_at(sid, tk)
        if ri is None or medr is None:
            continue
        for z in g.store_zones[sid]:
            pop = g.zones[z]["pop"]
            owned = [s for s in g.zones[z]["stores"] if s in G_.owner]
            tot = sum(G_.rating_at(s, tk) or 0 for s in owned)
            tot_cf = sum(medr if G_.owner[s] in G_.killed and s != sid else (G_.rating_at(s, tk) or 0) for s in owned)
            tot_cf += medr * sum(1 for s in g.zones[z]["stores"] if s not in G_.owner)
            act += pop * ri / tot if tot else 0
            cf += pop * ri / tot_cf if tot_cf else 0
        n += 1
    return {"customers_actual": r2(act / n, 1), "customers_counterfactual": r2(cf / n, 1),
            "excess": r2((act - cf) / act, 3) if act else None}


def h2(all_rows):
    rows = [r for r in all_rows if r["units"] > 0 and r["price_med"] and r["mates_rating_mean"] is not None]
    if len(rows) < 12:
        return {"n": len(rows)}
    y = [r["revenue"] / 1e6 for r in rows]
    res = {"n": len(rows)}
    # (a) structural: revenue ~ engine share (customers implied by the ratings)
    X = [[1.0, r["engine_share_mean"]] for r in rows]
    b, rsq, se = ols(X, y)
    res["structural"] = {"beta": [r2(v, 5) for v in b], "se": [r2(v, 5) for v in se], "r2": r2(rsq, 3)}
    # (b) reduced form on observables
    names = ["const", "pop/100", "stores_per_zone", "mates_rating", "own_rating", "own_price_med", "zones"]
    X = [[1.0, r["pop"] / 100, r["stores_per_zone"], r["mates_rating_mean"], r["own_rating_mean"], r["price_med"], r["zones"]] for r in rows]
    b, rsq, se = ols(X, y)
    res["reduced"] = {"names": names, "beta": [r2(v, 4) for v in b], "se": [r2(v, 4) for v in se], "r2": r2(rsq, 3), "n": len(rows)}
    # (c) fair share only (what a bidder knows before the auction)
    X = [[1.0, r["fair"]] for r in rows]
    b, rsq, se = ols(X, y)
    res["fair_only"] = {"beta": [r2(v, 5) for v in b], "r2": r2(rsq, 3)}
    # (d) fair share + mates' rating (what neighbour quality adds)
    X = [[1.0, r["fair"], r["mates_rating_mean"]] for r in rows]
    b, rsq, se = ols(X, y)
    res["fair_plus_mates"] = {"beta": [r2(v, 5) for v in b], "se": [r2(v, 5) for v in se], "r2": r2(rsq, 3)}
    X = [[1.0, r["fair"], r["mates_rating_mean"], r["own_rating_mean"]] for r in rows]
    b, rsq, se = ols(X, y)
    res["fair_mates_own"] = {"beta": [r2(v, 5) for v in b], "se": [r2(v, 5) for v in se], "r2": r2(rsq, 3)}
    return res


def h3(G_, rounds):
    sold = [r for r in rounds if r["price"]]
    xs = [r["seq"] for r in sold]
    ys = [r["per_fair"] for r in sold]
    thirds = {}
    n = len(rounds)
    for name, lo, hi in (("r1-13", 1, 13), ("r14-26", 14, 26), ("r27-40", 27, n)):
        sel = [r for r in sold if lo <= r["seq"] <= hi]
        thirds[name] = {"n": len(sel), "price_med": med([r["price"] for r in sel]), "per_fair_med": med([r["per_fair"] for r in sel]),
                        "fair_med": med([r["fair"] for r in sel]), "bidders_med": med([r["bidders"] for r in sel])}
    return {"corr_round_per_fair": r2(corr(xs, ys), 3), "corr_slots_per_fair": r2(corr([r["slots_left"] for r in sold], ys), 3),
            "corr_cash_per_fair": r2(corr([r["cash_with_slot"] for r in sold], ys), 3),
            "corr_bidders_per_fair": r2(corr([r["bidders"] for r in sold], ys), 3), "thirds": thirds,
            "unsold": [(r["seq"], r["store"], r["fair"], r["houses_with_slot"]) for r in rounds if not r["price"]]}


def h4(G_):
    g = G_.g
    out = {}
    W = 25
    for t in G_.teams:
        sids = G_.stores_of.get(t, [])
        series = []
        for a in range(1, G_.T + 1, W):
            ps = [G_.price_at[s][tk] for s in sids for tk in range(a, min(G_.T + 1, a + W)) if G_.price_at[s][tk] is not None and G_.price_at[s][tk] < 10 * G_.R]
            series.append(med(ps))
        out[t] = series
    field = []
    for i, a in enumerate(range(1, G_.T + 1, W)):
        # units-weighted field price per window
        rev = sum(v[2] for (tk, s), v in g.sales.items() if a <= tk < a + W)
        un = sum(v[0] for (tk, s), v in g.sales.items() if a <= tk < a + W)
        field.append(r2(rev / un, 1) if un else None)
    # reaction of each store's price change to its stock (fraction of shelf) and its rating one tick before
    react = {}
    for t in G_.teams:
        ups = downs = 0
        st_up = []
        st_dn = []
        rt_up = []
        rt_dn = []
        for s in G_.stores_of.get(t, []):
            sh = g.stores[s]["shelf"]
            for tk in range(20, G_.T):
                p0, p1 = G_.price_at[s][tk], G_.price_at[s][tk + 1]
                if p0 is None or p1 is None or p0 == p1 or p0 > 10 * G_.R:
                    continue
                snap = g.snap.get((tk, s))
                if not snap or snap["stock"] is None:
                    continue
                if p1 > p0:
                    ups += 1
                    st_up.append(snap["stock"] / sh)
                    rt_up.append(snap["rating"])
                else:
                    downs += 1
                    st_dn.append(snap["stock"] / sh)
                    rt_dn.append(snap["rating"])
        pr = [(G_.price_at[s][tk], G_.rating_at(s, tk)) for s in G_.stores_of.get(t, []) for tk in range(100, G_.T - 10, 5)
              if G_.price_at[s][tk] is not None and G_.price_at[s][tk] < 10 * G_.R and G_.rating_at(s, tk) is not None]
        tk_ = [(G_.price_at[s][tk], tk) for s in G_.stores_of.get(t, []) for tk in range(100, G_.T - 10, 5)
               if G_.price_at[s][tk] is not None and G_.price_at[s][tk] < 10 * G_.R]
        react[t] = {"corr_price_rating": r2(corr(*zip(*pr)), 2) if len(pr) > 5 else None,
                    "corr_price_tick": r2(corr(*zip(*tk_)), 2) if len(tk_) > 5 else None,
                    "ups": ups, "downs": downs, "stock_frac_at_up": r2(med(st_up), 3), "stock_frac_at_down": r2(med(st_dn), 3),
                    "rating_at_up": r2(med(rt_up), 2), "rating_at_down": r2(med(rt_dn), 2)}
    return out, field, react


def lead_lag(G_, series, field_houses):
    """For each house: corr of its window-to-window price change with the field's change one window later / earlier."""
    res = {}
    fs = [mean([series[h][i] for h in field_houses if series[h][i] is not None]) for i in range(len(next(iter(series.values()))))]
    dfs = [None if fs[i] is None or fs[i - 1] is None else fs[i] - fs[i - 1] for i in range(1, len(fs))]
    for h, s in series.items():
        d = [None if s[i] is None or s[i - 1] is None else s[i] - s[i - 1] for i in range(1, len(s))]
        lead = [(d[i], dfs[i + 1]) for i in range(len(d) - 1) if d[i] is not None and dfs[i + 1] is not None]
        lag = [(d[i + 1], dfs[i]) for i in range(len(d) - 1) if d[i + 1] is not None and dfs[i] is not None]
        same = [(d[i], dfs[i]) for i in range(len(d)) if d[i] is not None and dfs[i] is not None]
        res[h] = {"lead": r2(corr(*zip(*lead)), 2) if len(lead) > 3 else None,
                  "lag": r2(corr(*zip(*lag)), 2) if len(lag) > 3 else None,
                  "same": r2(corr(*zip(*same)), 2) if len(same) > 3 else None}
    return res, fs


def h5_table(G_):
    """Per-unit cost of the contract shapes seen, by the engine's rules (duration-1 deliveries, 80 % refund)."""
    rows = []
    for d in (3, 5, 6, 10, 15, 20, 30, 50):
        plain = d / (d - 1)
        canc = (d - 0.8 * 2) / (d - 2) if d > 2 else None
        rows.append({"dur": d, "cost_per_unit_no_cancel_x_list": r2(plain, 4), "cancel_at_end_minus_1_x_list": r2(canc, 4)})
    return rows


def rivals(G_, rounds, per):
    """Winning bids vs the runner-up's cash / bid; bids within 2 % of some rival's remaining cash."""
    g = G_.g
    out = {"win_over_runner": [], "bid_eq_rival_cash": []}
    for r in rounds:
        if r["price"] and r["runner_up_bid"]:
            out["win_over_runner"].append((r["seq"], r["winner"], r["price"], r["runner_up"], r["runner_up_bid"], r2(r["price"] / r["runner_up_bid"], 3), r["runner_up_cash"]))
        if r["price"] and r["houses_with_slot"]:
            # could any other house with a slot have paid more than the price?
            pass
    for t, p in per.items():
        for b in p["bids"]:
            seq = b["seq"]
            for o in G_.teams:
                if o == t or G_.wins_before(o, seq) >= g.max_stores:
                    continue
                c = G_.balance_before_round(o, seq)
                if c and abs(b["amount"] - c) <= max(50, 0.005 * c) and b["amount"] > 2000:
                    out["bid_eq_rival_cash"].append((seq, t, b["amount"], o, c))
    # stores won where the winner's bid exceeded the cash of every other house with a slot
    lock = []
    for r in rounds:
        if not r["price"]:
            continue
        others = [G_.balance_before_round(o, r["seq"]) for o in G_.teams if o != r["winner"] and G_.wins_before(o, r["seq"]) < g.max_stores]
        if others and r["price"] > max(others):
            lock.append((r["seq"], r["store"], r["winner"], r["price"], max(others)))
    out["price_above_all_rival_cash"] = lock
    return out


# ---------------------------------------------------------------- fingerprints and "what changed"
def fp_traits(fp, G_=None):
    a, p, s_ = fp["auction"], fp["pricing"], fp["supply"]
    return {
        "rank": fp.get("rank"), "score": fp.get("score"),
        "tick0": ",".join(p.get("tick0_formula") or []) or "-",
        "empty_price": bool(p.get("empty_prices")),
        "steady_x_R": p.get("steady_x_R"), "late_x_cheapest": p.get("late_x_cheapest"),
        "first_round": a.get("first_round"), "bids_per_round": a.get("bids_per_round"),
        "last_bid_ms_med": a.get("last_bid_ms_before_end_med"),
        "win_fracs": [w["frac_bal"] for w in a.get("wins", [])], "win_pop_share": [w["pop_share"] for w in a.get("wins", [])],
        "store_spend": a.get("store_spend"),
        "dur_mode": s_["dur_top"][0][0] if s_.get("dur_top") else None,
        "premium_mode": s_["premium_top"][0][0] if s_.get("premium_top") else None,
        "drill_rank_mode": s_["drill_rank_top"][0][0] if s_.get("drill_rank_top") else None,
        "cancel_end_minus_1": s_.get("cancel_at_end_minus_1_share"), "qty_med": s_.get("qty_med"),
        "contracts": s_.get("n"), "last_ends": max(s_["late_contract_ends"], key=s_["late_contract_ends"].get) if s_.get("late_contract_ends") else None,
    }


def diff_games(prev, cur, fam=None):
    """Houses (by name, else by family label) of game `cur` vs game `prev`: the traits that changed."""
    out = {}
    fam = fam or {}
    fprev = {x: f for x, f in fam.get(prev["key"], {}).items()}
    fcur = {x: f for x, f in fam.get(cur["key"], {}).items()}
    # family files hold sanitized names (safe()); map them back to the raw names of this run
    fprev = {h: fprev.get(h, fprev.get(safe(h))) for h in prev["traits"] if fprev.get(h, fprev.get(safe(h)))}
    fcur = {h: fcur.get(h, fcur.get(safe(h))) for h in cur["traits"] if fcur.get(h, fcur.get(safe(h)))}
    for h, t in cur["traits"].items():
        base = prev["traits"].get(h)
        how = "same name"
        if base is None and fcur.get(h):
            peers = [x for x, f in fprev.items() if f == fcur[h] and x in prev["traits"]]
            if not peers:  # same family, another variant label
                peers = [x for x, f in fprev.items() if f.split("/")[0] == fcur[h].split("/")[0] and x in prev["traits"]]
            if peers:
                base = prev["traits"][peers[0]]
                how = f"family {fcur[h]} via {safe(peers[0])}"
        if base is None:
            out[h] = {"new": True}
            continue
        ch = {}
        for k, v in t.items():
            b = base.get(k)
            if k in ("score", "store_spend", "contracts"):
                if b and v and abs(v - b) / max(1, abs(b)) > 0.15:
                    ch[k] = [b, v]
            elif isinstance(v, float) or isinstance(b, float):
                if v is not None and b is not None and abs(v - b) > 0.05 * max(1, abs(b)):
                    ch[k] = [b, v]
                elif (v is None) != (b is None):
                    ch[k] = [b, v]
            elif v != b:
                ch[k] = [b, v]
        out[h] = {"vs": how, "changed": ch}
    return out


# ---------------------------------------------------------------- markdown
def safe(name):
    import re
    return re.sub(r"[^A-Za-z0-9 _.%-]", "", re.sub(r"\s*\(.*?\)", "", str(name))).strip()[:28] or "?"


def md_report(J, games):
    L = []
    for G_ in games:
        k = G_.key
        g = J[k]
        L.append(f"\n### {k}: per house (ranked)\n")
        L.append(f"Stopped acting before 0.8 T (artifact, judge neighbour effects without them): "
                 + (", ".join(f"{safe(t)} t{x}" for t, x in g["killed"].items()) or "none") + "\n")
        L.append("| # | house | score | adj. score | stores (fair) | store spend | units | avg price | supply/unit | x list | "
                 "waste % | 1st rd | bids/rd | last bid ms | win frac cash | t0 price | price t100/t300/t499 | dur | prem | drill | "
                 "cancel end-1 | t0 submit ms | rating t100/t300/t500 |")
        L.append("|" + "---|" * 23)
        for t in sorted(g["houses"], key=lambda t: g["houses"][t]["rank"]):
            h, a, p, s_, fp = g["houses"][t], g["auction_style"].get(t, {}), g["pricing"][t], g["supply"][t], g["fingerprint"][t]
            adj = g["neighbour_adjusted"][t]["adjusted_score"]
            cur = p["curve"]
            pr = "/".join(str(med([x for x in cur.get(tk, cur.get(str(tk), [])) if x is not None]) or "-") for tk in (100, 300, 499))
            rp = h["rating_path"]
            rt = "/".join(str(r2(med(rp.get(tk, rp.get(str(tk), [])))) or "-") for tk in (100, 300, 500))
            waste = 100 * (1 - h["units"] / max(1, h["delivered_units"]))
            L.append(f"| {h['rank']} | {safe(t)} | {h['score']:,} | {adj:,} | " + ", ".join(f"{safe(x)} ({f})" for x, f in zip(h["stores"], h["fair_share"]))
                     + f" | {h['store_spend']:,} | {h['units']:,} | {h['avg_price']} | {h['supply_per_sold_unit']} | {h['eff_cost_per_delivered_vs_list']} | "
                     f"{waste:.1f} | {a.get('first_round', '-')} | {a.get('bids_per_round', '-')} | {a.get('last_bid_ms_med', '-')} | "
                     f"{', '.join(str(x) for x in a.get('max_frac_cash_per_round', [])[:4])} | {fp['tick0']} | {pr} | "
                     f"{s_['dur_top'][0][0] if s_.get('dur_top') else '-'} | {s_['premium_top'][0][0] if s_.get('premium_top') else '-'} | "
                     f"{s_['drill_rank_top'][0][0] if s_.get('drill_rank_top') else '-'} | {s_.get('cancel_at_end_minus_1', '-')} | "
                     f"{', '.join(str(x) for x in (s_.get('tick0_submit_ms_after_playing') or [])[:3]) or '-'} | {rt} |")
        L.append(f"\nH2 in {k} alone: all stores R2 (fair + mates + own) {g['h2_game'].get('fair_mates_own', {}).get('r2')}, "
                 f"mates coef {g['h2_game'].get('fair_mates_own', {}).get('beta', [None, None, None])[2]}; "
                 f"stores without a killed zone-mate: n = {g['h2_game_no_killed_mates'].get('n')}"
                 + (f", R2 {g['h2_game_no_killed_mates']['fair_mates_own']['r2']}" if 'fair_mates_own' in g['h2_game_no_killed_mates'] else " (too few to fit)") + "\n")
    for pair, d in J.get("diff", {}).items():
        L.append(f"\n### What changed {pair}\n")
        L.append("| house | matched by | changed traits (before -> after) |")
        L.append("|---|---|---|")
        for h, v in d.items():
            if v.get("new"):
                L.append(f"| {safe(h)} | new | |")
            else:
                ch = "; ".join(f"{k_}: {b} -> {c}" for k_, (b, c) in v["changed"].items() if k_ not in ("win_pop_share",))
                L.append(f"| {safe(h)} | {v['vs']} | {ch.replace('|', '/')} |")
    return "\n".join(L) + "\n"


# ---------------------------------------------------------------- main
def main():
    ap = argparse.ArgumentParser(description=__doc__, formatter_class=argparse.RawDescriptionHelpFormatter)
    ap.add_argument("games", nargs="+", help="KEY=export dir")
    ap.add_argument("--json")
    ap.add_argument("--md", help="write per-house tables, neighbour-adjusted scores and the diff as markdown")
    ap.add_argument("--section", default="all")
    ap.add_argument("--prior", action="append", default=[],
                    help="crossgame.py --json output of earlier games (e.g. team/reports/trial/scout2-crossgame.json); the first "
                         "game given is diffed against the latest earlier seat of the same name or --families label")
    ap.add_argument("--families", help="crossgame-style JSON {GAME: {house: family/variant}} for the diff (optional)")
    a = ap.parse_args()
    games = [G(k, d) for k, d in (x.split("=", 1) for x in a.games)]
    J = {}
    show = (lambda s: a.section in ("all", s))
    allH = []
    all_store_rows = []
    for G_ in games:
        g = G_.g
        print(f"\n######## {G_.key}: {g.name} game {g.game_id}, {len(G_.teams)} houses, {len(g.stores)} stores, T {G_.T}, R {G_.R:.2f}, cheapest {G_.cheap}")
        H = houses(G_)
        allH.append((G_, H))
        rounds, style, per = auction(G_)
        P = pricing(G_)
        S = supply(G_)
        SR = store_rows(G_)
        all_store_rows += SR
        series, field, react = h4(G_)
        top = [t for t in G_.teams if H[t]["units"] > 0 and (H[t]["rating_path"][500] or [0])[0] and min(x or 0 for x in H[t]["rating_path"][500]) > 1]
        LL, fs = lead_lag(G_, series, top)
        RV = rivals(G_, rounds, per)
        FP = {t: fp_traits(house_fp(g, t)) for t in G_.teams}
        CF = {r["store"]: counterfactual(G_, g.store_by_name[r["store"]]) for r in SR}
        # neighbour-adjusted score: remove the customers that came from killed houses / unsold zone-mates,
        # valued at the house's own operating profit per customer
        ADJ = {}
        for t in G_.teams:
            mine = [r for r in SR if r["owner"] == t]
            act = sum(CF[r["store"]]["customers_actual"] or 0 for r in mine)
            cf = sum(CF[r["store"]]["customers_counterfactual"] or 0 for r in mine)
            h = H[t]
            ppc = (h["revenue"] - h["net_supply"]) / act if act else 0
            ADJ[t] = {"customers_actual": r2(act, 1), "customers_cf": r2(cf, 1), "profit_per_customer": round(ppc),
                      "windfall": round((act - cf) * ppc), "adjusted_score": round(h["score"] - (act - cf) * ppc)}
        J[G_.key] = {"houses": H, "auction_rounds": rounds, "auction_style": style, "pricing": P, "supply": S, "stores": SR,
                     "h3": h3(G_, rounds), "h4": {"series_25": series, "field_units_weighted": field, "react": react, "lead_lag": LL},
                     "rivals": RV, "killed": G_.killed, "fingerprint": FP, "counterfactual_stores": CF, "neighbour_adjusted": ADJ,
                     "h2_game": h2(SR), "h2_game_no_killed_mates": h2([r for r in SR if not r["killed_mates"] and not r["owner_killed"]])}
        order = sorted(G_.teams, key=lambda t: G_.rank.get(t, 99))
        print(f"\n== houses that stopped acting before 0.8 T (last contract / cancel / price change tick): {G_.killed}")
        if show("houses"):
            print("\n== houses: rank score | stores (fair share) paid | units rev avg-price | net supply /sold-unit eff/list | rating path t10/50/100/200/300/400/500")
            for t in order:
                h = H[t]
                rp = " ".join("/".join("-" if x is None else f"{x:.1f}" for x in h["rating_path"][k]) for k in RATING_TICKS)
                print(f"{h['rank']:2} {t[:22]:22} {h['score']:>8} | {','.join(h['stores'])} ({','.join(map(str, h['fair_share']))}) {h['store_spend']:>6} | "
                      f"{h['units']:>6} {h['revenue']:>8} {h['avg_price']} | {h['net_supply']:>8} {h['supply_per_sold_unit']} {h['eff_cost_per_delivered_vs_list']} | {rp}")
        if show("auction"):
            print("\n== auction rounds: seq store zones fair(rank/remaining) | slots houses cash maxcash | bidders bids | winner price per-fair | runner-up bid (its cash)")
            for r in rounds:
                print(f"r{r['seq']:2} {r['store']} z{r['zones']} {r['fair']:>4}({r['rank_remaining']}/{r['n_remaining']}) | {r['slots_left']:>2} {r['houses_with_slot']:>2} {r['cash_with_slot']:>8} {r['max_cash']:>7} | "
                      f"{r['bidders']:>2} {r['n_bids']:>3} | {str(r['winner'])[:18]:18} {str(r['price']):>6} {r['per_fair']} | {str(r['runner_up'])[:16]} {r['runner_up_bid']} ({r['runner_up_cash']})")
            print("\n== bid style: first round, bids/round, ladder vs single rounds, last bid ms before end (med/min), max frac of cash per round, wins (seq store amount frac ms)")
            for t in order:
                s = style[t]
                if not s.get("n_bids"):
                    print(f"{t[:22]:22} no bids")
                    continue
                print(f"{t[:22]:22} r{s['first_round']:>2} {s['bids_per_round']:>5} L{s['ladder_rounds']}/S{s['single_rounds']} ms {s['last_bid_ms_med']}/{s['last_bid_ms_min']} "
                      f"frac {[round(x, 2) for x in s['max_frac_cash_per_round']]} wins {s['wins']}")
        if show("pricing"):
            print(f"\n== pricing: price at ticks {TICKS_SAMPLE}")
            for t in order:
                c = P[t]["curve"]
                print(f"{t[:22]:22} " + " ".join("/".join("-" if x is None else str(x) for x in c[k]) for k in TICKS_SAMPLE))
            print("\n== pricing: price / zone sales-weighted average at the same ticks")
            for t in order:
                c = P[t]["vs_zone"]
                print(f"{t[:22]:22} " + " ".join("/".join(f"{x:.2f}" for x in c[k]) or "-" for k in TICKS_SAMPLE))
            print("\n== pricing: median price / R per 50-tick window, last 6 ticks per store")
            for t in order:
                print(f"{t[:22]:22} {[P[t]['median_over_R_per_50'][k] for k in sorted(P[t]['median_over_R_per_50'])]} last {P[t]['last_ticks']}")
        if show("supply"):
            print("\n== supply: n, durations, qty med, qty/shelf, premium, drill rank (1 = cheapest), cancelled, ticks before end at cancel, past T, tick-0 contracts (dur,qty,rank,prem), tick-0 submit ms after PLAYING")
            for t in order:
                s = S[t]
                if not s.get("n"):
                    print(f"{t[:22]:22} none")
                    continue
                print(f"{t[:22]:22} {s['n']:>4} {s['dur_top']} q{s['qty_med']} {s['qty_over_shelf_med']} prem {s['premium_top']} drill {s['drill_rank_top']} canc {s['cancelled']} "
                      f"{s['cancel_ticks_before_end_top']} pastT {s['past_T']} t0 {s['tick0_contracts'][:6]} {s['tick0_submit_ms_after_playing']}")
        if show("h3"):
            print("\n== H3 tail:", json.dumps(J[G_.key]["h3"]))
        if show("h4"):
            print("\n== H4 field units-weighted price per 25 ticks:", field)
            print("   houses' median price per 25 ticks; lead/lag/same corr of window changes vs the field of rated houses")
            for t in order:
                print(f"   {t[:22]:22} {series[t]} {LL[t]} react {react[t]}")
        if show("h2"):
            print("\n== H2 this game (all stores):", json.dumps(J[G_.key]["h2_game"]))
            print("== H2 this game (stores without killed zone-mates):", json.dumps(J[G_.key]["h2_game_no_killed_mates"]))
            print("== neighbour windfall: customers (engine share, mean over ticks) actual vs killed houses' and unsold zone-mates' stores at the median live rating;")
            print("   windfall = extra customers x own operating profit per customer; adjusted = score - windfall")
            for t in sorted(G_.teams, key=lambda t: -ADJ[t]["adjusted_score"]):
                x = ADJ[t]
                print(f"   {t[:22]:22} rank {G_.rank[t]:>2} score {H[t]['score']:>8} | cust {x['customers_actual']} cf {x['customers_cf']} profit/cust {x['profit_per_customer']} windfall {x['windfall']:>8} adjusted {x['adjusted_score']:>8}")
        if show("fingerprint"):
            print("\n== fingerprint (crossgame.house_fp traits)")
            for t in order:
                print(f"   {t[:22]:22} {json.dumps(FP[t])}")
        if show("rivals"):
            print("\n== rivals: winner price / runner-up's top bid")
            for x in RV["win_over_runner"]:
                print("  ", x)
            print("   bids within 0.5 % of a rival's cash (with a slot):", RV["bid_eq_rival_cash"])
            print("   price above the cash of every other house with a slot:", RV["price_above_all_rival_cash"])
    fam = {k: v for k, v in json.loads(Path(a.families).read_text()).items() if not k.startswith("_")} if a.families else {}
    J["diff"] = {}
    if a.prior:
        prior = {}
        pfam = {}
        for pth in a.prior:
            d = json.loads(Path(pth).read_text())
            for gk in d.get("games", {}):
                for key, fp in d["houses"].items():
                    gg, _, h = key.partition(":")
                    if gg == gk:
                        prior[h] = fp_traits(fp)
                        lab = fam.get(gg, {}).get(h) or fam.get(gg, {}).get(safe(h)) or fp.get("family")
                        if lab and lab != "?":
                            pfam[h] = lab
        prev = {"key": "prior", "traits": prior}
        famx = dict(fam)
        famx["prior"] = pfam
        cur = {"key": games[0].key, "traits": J[games[0].key]["fingerprint"]}
        d = diff_games(prev, cur, famx)
        J["diff"][f"prior->{games[0].key}"] = d
        if show("diff"):
            print(f"\n== what changed prior games -> {games[0].key} (latest earlier seat of the same name, else of the same --families label)")
            for h, v in d.items():
                print(f"   {h[:26]:26} " + ("NEW" if v.get("new") else f"[{v['vs']}] " + "; ".join(f"{k}: {b} -> {c}" for k, (b, c) in v["changed"].items())))
    for i in range(1, len(games)):
        # baseline = the latest earlier game in which the same name (else the same family) played
        ptr, pfam, src = {}, {}, {}
        for j in range(i):
            gk = games[j].key
            for h, t in J[gk]["fingerprint"].items():
                ptr[h] = t
                src[h] = gk
                lab = fam.get(gk, {}).get(h) or fam.get(gk, {}).get(safe(h))
                if lab:
                    pfam[h] = lab
                else:
                    pfam.pop(h, None)
        prev = {"key": "earlier", "traits": ptr}
        cur = {"key": games[i].key, "traits": J[games[i].key]["fingerprint"]}
        famx = dict(fam)
        famx["earlier"] = pfam
        d = diff_games(prev, cur, famx)
        for h, v in d.items():
            if not v.get("new"):
                peer = h if v["vs"] == "same name" else None
                if peer is None:
                    peer = next((x for x in ptr if v["vs"].endswith("via " + safe(x))), None)
                v["vs"] += f" ({src.get(peer, '?')})"
        prev["key"] = games[i - 1].key if i == 1 else "+".join(g_.key for g_ in games[:i])
        J["diff"][f"{prev['key']}->{cur['key']}"] = d
        if show("diff"):
            print(f"\n== what changed {prev['key']} -> {cur['key']} (latest earlier seat of the same name, else of the same --families label)")
            for h, v in d.items():
                print(f"   {h[:26]:26} " + ("NEW" if v.get("new") else f"[{v['vs']}] " + "; ".join(f"{k}: {b} -> {c}" for k, (b, c) in v["changed"].items())))
    r1, rows1 = h1(allH)
    r2_ = h2(all_store_rows)
    J["h1"] = r1
    J["h2"] = r2_
    J["h5_table"] = h5_table(games[0])
    if show("h1"):
        print("\n== H1:", json.dumps(r1, indent=1))
    if show("h2"):
        print("\n== H2:", json.dumps(r2_, indent=1))
        print("   stores by revenue (game store owner rank | zones pop fair spz | revenue units | share own-r mates-r | price paid round | mates)")
        for r in sorted(all_store_rows, key=lambda r: -r["revenue"])[:20]:
            print(f"   {r['game']} {r['store']} {r['owner'][:14]:14} {r['owner_rank']:>2} | {r['zones']} {r['pop']} {r['fair']} {r['stores_per_zone']} | {r['revenue']:>8} {r['units']:>6} | "
                  f"{r['engine_share_mean']} {r['own_rating_mean']} {r['mates_rating_mean']} | {r['price_med']} {r['price_paid']} r{r['round']} | {r['mates']}")
    if show("h5"):
        print("\n== H5 engine cost per delivered unit (x list):", J["h5_table"])
    if a.json:
        Path(a.json).write_text(json.dumps(J, indent=1, default=list))
    if a.md:
        Path(a.md).write_text(md_report(J, games))


if __name__ == "__main__":
    main()
