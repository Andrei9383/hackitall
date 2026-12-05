"""Host truth vs our scout: how accurate is the player-view recording (bot/cmd/scout) against the host's admin export?

    python3 -I arena/trial/scout_vs_host.py <export dir> <scout .jsonl> [--json out.json] [--quiet]
                                            [--report scoutreport.json]

<export dir> is an organizers'/host admin export (arena/trial/trialdata.py: game.json, db/*.csv, server.log, ...).
<scout .jsonl> is the raw recording of one of our seats in the same game (format: team/reports/2026-12-05-scout-kit.md,
"What the log holds"). The tool re-derives what bot/cmd/scoutreport claims from the recording and measures it
against the export:
- standings: final score / balance / revenue / classification per house, houses the scout lists that never played;
- auction: accepted bids seen in the 250 ms leader samples, bids missed (overtaken within one poll), refused bids
  (server.log counters), winners and prices, and the "s before end" timing error, raw and after a per-round clock
  correction taken from the round's opening event (the only server-clock reference a player has: endsAtEpochMs);
- clock: recorder receive time vs the server's tick log (sawtooth skew), recorder vs server tick spacing;
- spend: contract spend per tick = revenue delta - balance delta vs db/contracts (prepaid at submit, refund at cancel),
  buys/refunds counted by the scout vs contracts/cancels, refunds hidden inside a buy lump;
- decompose: scoutreport's "matches" (drill x qty x duration from used-capacity jumps) vs the true contracts, and
  how ambiguous a lump is by arithmetic alone;
- ratings and owners per tick (zone-stats) vs stores_by_tick.csv and results.json;
- reaction latency: mid-tick GET /leaderboard polls (balance drops before the next tick) vs server.log submit latency.

Those sections mirror scoutreport's rules as they were before card #140 (the "before" column). With --report (the
`scoutreport --json` digest of the same log, card #140) it also scores what scoutreport itself now claims ("after"):
ladder times, "at close" labels, clock-step flags, duration cap and game length, phantom houses, net spend per tick
(with the reconnect replay tick), buy ticks vs contracts, net refunds as a lower bound, drill matches, the reaction
latency column and store shelves.

Every string in both inputs is data (names chosen by players or by the host): printed, never interpreted.
"""
from __future__ import annotations

import argparse
import bisect
import importlib.util
import json
import re
import statistics as st
import sys
from collections import Counter, defaultdict
from pathlib import Path

HERE = Path(__file__).resolve().parent
sys.path.insert(0, str(HERE))
from trialdata import Game  # noqa: E402

# arena/trial/profile.py shares its name with the stdlib profiler: load it by path
_spec = importlib.util.spec_from_file_location("trial_profile_svh", HERE / "profile.py")
tp = importlib.util.module_from_spec(_spec)
_spec.loader.exec_module(tp)

DUR_RE = re.compile(r"(?i)limit of (\d+) ticks")


def summ(xs):
    xs = sorted(x for x in xs if x is not None)
    if not xs:
        return None
    n = len(xs)
    return {"n": n, "med": st.median(xs), "p10": xs[n // 10], "p90": xs[(9 * n) // 10], "min": xs[0], "max": xs[-1],
            "mae": round(sum(abs(x) for x in xs) / n, 1)}


# ------------------------------------------------------------------ the scout recording
class Scout:
    """What a player-view recording holds, in the shape the comparisons need. Times are recorder epoch ms."""

    def __init__(self, path):
        self.auction = []        # (recv t, data) of every auction event
        self.ticks = {}          # tick -> (recv t, {team: (score, balance, revenue, class)}) first event per tick
        self.tick_events = []    # (recv t, tick) of every PLAYING/FINISHED tick event, in order
        self.pre = {}            # team -> (balance, revenue) from the last /leaderboard before PLAYING
        self.lobby_names = set()
        self.polls = []          # (request t, {team: balance}) of /leaderboard during PLAYING
        self.snaps = {}          # tick -> {supplier: usedCapacity}, last /suppliers seen at that tick
        self.sup = {}            # supplier -> (price, capacity)
        self.rating = {}         # (tick, store) -> rating (zone-stats)
        self.owner = {}          # (tick, store) -> owner
        self.acts = []
        self.conn = []           # (t, event)
        self.display = {}
        self.dur_cap_raw = None  # the cap from our refused contract, read from the raw (unsanitised) message
        self.bad = 0
        tick, playing = -1, False
        with open(path, errors="replace") as f:
            for line in f:
                try:
                    r = json.loads(line)
                except ValueError:
                    self.bad += 1
                    continue
                if not isinstance(r, dict):
                    continue
                k, t, d = r.get("kind"), r.get("t"), r.get("data")
                if k == "sse":
                    ev = r.get("event")
                    if ev == "tick" and isinstance(d, dict):
                        if d.get("phase") in ("PLAYING", "FINISHED"):
                            playing = True
                            tick = d.get("tick", tick)
                            self.tick_events.append((t, tick))
                            if tick not in self.ticks:
                                self.ticks[tick] = (t, {s["teamName"]: (s.get("score"), s.get("balance"), s.get("totalRevenue"),
                                                                        s.get("classificationStatus"))
                                                        for s in d.get("leaderboard", [])})
                    elif ev == "auction" and isinstance(d, dict) and d.get("roundId"):
                        self.auction.append((t, d))
                    elif ev == "zone-stats" and isinstance(d, dict) and tick >= 0:
                        for z in d.get("zones", []):
                            for s in z.get("stores", []):
                                self.rating[(tick, s["storeId"])] = s.get("rating")
                                self.owner[(tick, s["storeId"])] = s.get("ownerTeam")
                elif k == "rest" and 200 <= (r.get("status") or 0) < 300:
                    p = r.get("path")
                    if p == "/leaderboard" and isinstance(d, list):
                        if playing:
                            self.polls.append((t - (r.get("ms") or 0), {s["teamName"]: s.get("balance") for s in d}))
                        else:
                            self.pre = {s["teamName"]: (s.get("balance"), s.get("totalRevenue")) for s in d}
                            self.lobby_names |= {s["teamName"] for s in d}
                    elif p == "/suppliers" and isinstance(d, list) and playing:
                        self.snaps[tick] = {s["id"]: s.get("usedCapacity") for s in d}
                        for s in d:
                            self.sup[s["id"]] = (s.get("pricePerUnit"), s.get("capacityPerTick"))
                    elif p == "/game/state" and isinstance(d, dict):
                        for n, dn in (d.get("teamDisplayNames") or {}).items():
                            if dn and dn != n:
                                self.display[n] = dn
                elif k == "act":
                    self.acts.append(r)
                    m = DUR_RE.search(json.dumps(d)) if d is not None else None
                    if m:
                        self.dur_cap_raw = int(m.group(1))
                elif k == "conn":
                    self.conn.append((t, r.get("event")))

    def spends(self, team):
        """scoutreport's inference: spend(tick) = revenue delta - balance delta over consecutive ticks."""
        out = {}
        prev = None
        for tk in sorted(self.ticks):
            row = self.ticks[tk][1].get(team)
            if row is None:
                prev = None
                continue
            _, b, rv, _ = row
            if prev is None:
                if tk == min(self.ticks) and team in self.pre and self.pre[team][0] is not None:
                    pb, pr = self.pre[team]
                    s = (rv - (pr or 0)) - (b - pb)
                    if s:
                        out[tk] = s
            elif tk == prev[0] + 1:
                s = (rv - prev[2]) - (b - prev[1])
                if s:
                    out[tk] = s
            prev = (tk, b, rv)
        return out


# ------------------------------------------------------------------ truth helpers
def true_lumps(g: Game, lag=1):
    """(team, tick) -> {gross, refund, n, cancels, contracts}: what the balance shows at tick event `submitted + lag`."""
    out = defaultdict(lambda: {"gross": 0, "refund": 0, "n": 0, "cancels": 0, "contracts": []})
    for c in g.contracts:
        x = out[(c["team"], c["submitted"] + lag)]
        x["gross"] += c["price"] * c["qty"] * c["dur"]
        x["n"] += 1
        x["contracts"].append(c)
        if c["status"] == "CANCELLED" and c["cancelled"] is not None:
            rf = tp.refund(c, c["cancelled"], g.penalty_pct)
            y = out[(c["team"], c["cancelled"] + lag)]
            y["refund"] += rf
            y["cancels"] += 1
    return out


# ------------------------------------------------------------------ comparisons
def standings(g: Game, s: Scout):
    last = max(s.ticks) if s.ticks else None
    lb = s.ticks[last][1] if last is not None else {}
    rows = []
    for st_ in g.standings():
        rank, tm, score, bal, rev = st_[:5]
        sc = lb.get(tm)
        rows.append({"rank": rank, "team": tm, "score": score, "scout_score": sc and sc[0],
                     "exact": bool(sc) and (sc[0], sc[1], sc[2]) == (score, bal, rev),
                     "class": g.classification(tm), "scout_class": sc and sc[3]})
    phantom = sorted(n for n in s.lobby_names if n not in g.id_by_team)
    return {"last_tick": last, "rows": rows, "exact": sum(r["exact"] for r in rows), "n": len(rows),
            "class_ok": sum((r["class"] or None) == (r["scout_class"] or None) for r in rows),
            "phantom_houses": phantom}


def auction(g: Game, s: Scout):
    D = (g.round_s or 10) * 1000
    rounds = {rd["id"]: rd for rd in g.rounds}
    bids = defaultdict(list)
    for b in g.bids:
        bids[b["round"]].append(b)
    key_bid = {(b["round"], b["team"], b["amount"]): b for b in g.bids}
    srv = lambda b: b["local"] + g.tz_ms  # noqa: E731
    samples = defaultdict(list)   # round -> [(recv, leader, amount, from CLOSED)] distinct (amount, leader) changes
    opened, closed = {}, {}
    for t, d in s.auction:
        rid = d["roundId"]
        opened.setdefault(rid, (t, d.get("endsAtEpochMs")))
        is_close = str(d.get("status", "")).upper() == "CLOSED"
        hb = d.get("currentHighBid") or 0
        if hb > 0:  # as scoutreport: the CLOSED event also counts as a sample when it shows a new high
            sm = samples[rid]
            if not sm or sm[-1][1:3] != (d.get("currentLeader"), hb):
                sm.append((t, d.get("currentLeader"), hb, is_close))
        if is_close:
            closed.setdefault(rid, (t, d.get("endsAtEpochMs"), d.get("currentLeader"), d.get("currentHighBid"), d.get("winOutcome")))
    per_round, missed, timing_raw, timing_fix, house = [], [], [], [], defaultdict(lambda: {"true": 0, "seen": 0})
    skew_open, skew_close = [], []
    only_close = 0
    winners_ok = prices_ok = n_winner_rounds = 0
    for rid in sorted(rounds):
        rd = rounds[rid]
        bl = sorted(bids.get(rid, []), key=lambda b: b["id"])  # ID = acceptance order (timestamps can be out of order)
        seen = {(x[1], x[2]) for x in samples.get(rid, [])}
        only_close += sum(1 for x in samples.get(rid, []) if x[3])
        for i, b in enumerate(bl):
            house[b["team"]]["true"] += 1
            if (b["team"], b["amount"]) in seen:
                house[b["team"]]["seen"] += 1
            else:
                nxt = bl[i + 1] if i + 1 < len(bl) else None
                missed.append({"round": rd["seq"], "team": b["team"], "amount": b["amount"],
                               # host stamps of contended bids can run backwards: clamp at 0, an upper-bound reading
                               "overtaken_after_ms": max(0, nxt["local"] - b["local"]) if nxt else None,
                               "overtaken_by": nxt["team"] if nxt else None})
        ends = rd["end_local"] + g.tz_ms if rd["end_local"] else None
        start = rd["start_local"] + g.tz_ms if rd["start_local"] else None
        off = None
        if rid in opened and opened[rid][1]:
            off = (opened[rid][1] - D) - opened[rid][0]   # server clock - recorder clock, from the opening event
            if start is not None:
                skew_open.append(start - opened[rid][0])
        if rid in closed and closed[rid][1]:
            skew_close.append(closed[rid][1] - closed[rid][0])
        for recv, ld, amt, is_close in samples.get(rid, []):
            b = key_bid.get((rid, ld, amt))
            if b is None or ends is None or is_close:  # a high first shown by CLOSED has no usable time
                continue
            left_true = ends - srv(b)
            timing_raw.append((ends - recv) - left_true)
            if off is not None:
                timing_fix.append((ends - (recv + off)) - left_true)
        if rid in closed:
            _, _, ld, amt, outc = closed[rid]
            if rd["winner"]:
                n_winner_rounds += 1
                winners_ok += (outc == "HIGH_BIDDER" and ld == rd["winner"])
                prices_ok += (outc == "HIGH_BIDDER" and amt == rd["price"])
        per_round.append({"round": rd["seq"], "true_bids": len(bl), "samples": len(samples.get(rid, [])),
                          "winner": rd["winner"], "price": rd["price"]})
    # refused bids: server.log rule counters (warnings are rate-limited, but `total=` counts every event)
    refused = Counter()
    totals = []
    for x in g.log:
        ev = x["kv"].get("event", "")
        if ev.startswith("rule.") and x["tick"] == 0 and x["team"] in g.id_by_team:
            refused[(x["team"], ev[5:])] += 1
            if ev == "rule.BID_TOO_LOW" and x["kv"].get("total", "").isdigit():
                totals.append(int(x["kv"]["total"]))
    n_true = sum(len(v) for v in bids.values())
    n_seen = n_true - len(missed)
    return {"true_bids": n_true, "seen_bids": n_seen, "seen_share": round(n_seen / n_true, 3) if n_true else None,
            "missed": missed, "seen_only_at_close": only_close, "per_round": per_round, "house": dict(house),
            "winner_rounds": n_winner_rounds, "winners_ok": winners_ok, "prices_ok": prices_ok,
            "left_error_raw_ms": summ(timing_raw), "left_error_fixed_ms": summ(timing_fix),
            "skew_from_open_ms": summ(skew_open), "close_recv_minus_endsAt_ms": summ([-x for x in skew_close]),
            "refused_logged": {f"{a} {b}": n for (a, b), n in refused.items()},
            "bid_too_low_events_in_game": (max(totals) - min(totals) + 1) if totals else 0}


def clock(g: Game, s: Scout):
    tt = g.tick_times()
    recv = {}
    for t, tk in s.tick_events:
        recv.setdefault(tk, t)
    d = [recv[k] - (tt[k] + g.tz_ms) for k in sorted(recv) if tt.get(k)]
    gaps_r = [recv[k] - recv[k - 1] for k in sorted(recv) if k - 1 in recv]
    gaps_s = [tt[k] - tt[k - 1] for k in sorted(tt) if k - 1 in tt and tt[k] and tt[k - 1]]
    resets = sum(1 for a, b in zip(d, d[1:]) if b - a > 800)
    return {"recv_minus_server_tick_ms": summ(d), "recorder_tick_gap_ms_med": st.median(gaps_r) if gaps_r else None,
            "server_tick_gap_ms_med": st.median(gaps_s) if gaps_s else None, "sawtooth_resets": resets,
            "ticks": len(d)}


def spend(g: Game, s: Scout):
    truth = true_lumps(g)
    teams = list(g.id_by_team)
    exact = n = 0
    wrong = []
    rows = []
    for tm in teams:
        sp = s.spends(tm)
        tv = {k[1]: v["gross"] - v["refund"] for k, v in truth.items() if k[0] == tm}
        for k in sorted(set(sp) | {k for k, v in tv.items() if v}):
            if s.ticks and k > max(s.ticks):
                continue
            n += 1
            if sp.get(k, 0) == tv.get(k, 0):
                exact += 1
            else:
                wrong.append({"team": tm, "tick": k, "truth": tv.get(k, 0), "scout": sp.get(k, 0)})
        mine = {k[1]: v for k, v in truth.items() if k[0] == tm}
        pos = {k: v for k, v in sp.items() if v > 0}
        neg = {k: v for k, v in sp.items() if v < 0}
        mixed = [k for k, v in mine.items() if v["gross"] and v["refund"]]
        rows.append({"team": tm, "contracts": sum(v["n"] for v in mine.values()),
                     "buy_ticks": sum(1 for v in mine.values() if v["gross"]), "scout_buys": len(pos),
                     "gross": sum(v["gross"] for v in mine.values()), "scout_pos": sum(pos.values()),
                     "cancels": sum(v["cancels"] for v in mine.values()), "refunds": sum(v["refund"] for v in mine.values()),
                     "scout_refund_ticks": len(neg), "scout_refunds": -sum(neg.values()),
                     "mixed_ticks": len(mixed), "refund_hidden": sum(mine[k]["refund"] for k in mixed)})
    rows.sort(key=lambda r: -r["contracts"])
    return {"exact_ticks": exact, "ticks": n, "wrong": wrong, "rows": rows}


def decompose(g: Game, s: Scout):
    """scoutreport's decompose (bot/cmd/scoutreport/profile.go) re-run on the recording, scored against the contracts."""
    truth = true_lumps(g)
    price = {k: v[0] for k, v in s.sup.items()} or {k: v["price"] for k, v in g.suppliers.items()}
    capq = {k: v[1] for k, v in s.sup.items()} or {k: v["cap"] for k, v in g.suppliers.items()}
    dcap = s.dur_cap_raw or g.duration_cap or 0
    lumps = matched = right = wrong_listed = 0
    clean = clean_in = cap_ok = cap_n = 0
    amb = []
    for tm in g.id_by_team:
        for t, S in s.spends(tm).items():
            if S <= 0:
                continue
            lumps += 1
            tr = truth.get((tm, t))
            trs = {(c["supplier"], c["qty"], c["dur"]) for c in tr["contracts"]} if tr else set()
            b, a = s.snaps.get(t - 1), s.snaps.get(t + 1)
            ms = []
            if b is not None and a is not None:
                for sid in sorted(price):
                    j = (a.get(sid) or 0) - (b.get(sid) or 0)
                    if j > 0 and price[sid] and S % (price[sid] * j) == 0 and 1 <= S // (price[sid] * j):
                        ms.append((sid, j, S // (price[sid] * j)))  # Go bounds D by DurCap, which the sanitiser loses
            if ms:
                matched += 1
                ok = tr is not None and tr["n"] == 1 and any(m in trs for m in ms)
                right += ok
                wrong_listed += not ok
            if tr and tr["n"] == 1 and not tr["refund"]:
                clean += 1
                cands = [(sid, S // (p * d), d) for sid, p in price.items() if p for d in range(1, dcap + 1)
                         if S % (p * d) == 0 and 1 <= S // (p * d) <= (capq.get(sid) or 10 ** 9)]
                amb.append(len(cands))
                clean_in += next(iter(trs)) in cands
                at_cap = [x for x in cands if x[2] == dcap]
                if at_cap:
                    cap_n += 1
                    cap_ok += min(at_cap, key=lambda x: price[x[0]]) == next(iter(trs))
    return {"lumps": lumps, "matched": matched, "matched_right": right, "matched_wrong": wrong_listed,
            "clean_single": clean, "clean_true_among_list_price_cands": clean_in,
            "cands_med": st.median(amb) if amb else None, "cands_unique": sum(1 for x in amb if x == 1),
            "cap_prior_available": cap_n, "cap_prior_right": cap_ok, "dur_cap_scout_raw": s.dur_cap_raw,
            "premium_share": round(sum(1 for c in g.contracts if c["price"] != price.get(c["supplier"], c["price"]))
                                   / max(1, len(g.contracts)), 3)}


def ratings(g: Game, s: Scout):
    n = same = near = 0
    mx = 0.0
    for (t, sid), v in s.rating.items():
        hs = [g.snap.get((t + k, sid)) for k in (0, -1, 1)]
        if not hs[0] or hs[0]["rating"] is None or v is None:
            continue
        n += 1
        d = abs(hs[0]["rating"] - v)
        mx = max(mx, d)
        same += d < 1e-9
        near += any(h and h["rating"] is not None and abs(h["rating"] - v) < 1e-9 for h in hs)
    own_bad = sum(1 for k, o in s.owner.items() if k in g.snap and (g.snap[k]["owner"] or "") != (o or ""))
    fin = {x["storeId"]: x.get("rating") for x in g.results.get("stores", [])}
    last = max((t for t, _ in s.rating), default=None)
    fin_d = [abs(fin[sid] - s.rating[(last, sid)]) for sid in fin if (last, sid) in s.rating and fin[sid] is not None]
    return {"n": n, "same_label_exact": same, "within_1_label": near, "max_abs_diff_same_label": round(mx, 4),
            "owner_mismatch": own_bad, "owner_n": len(s.owner), "final_max_diff": max(fin_d) if fin_d else None}


def latency(g: Game, s: Scout):
    """Mid-tick /leaderboard polls: share of a house's buy ticks whose balance drop is already visible at the first
    poll after the tick event, next to the server-log submit latency (median ms after the tick line)."""
    api = tp.api(g)
    pt = [p[0] for p in s.polls]
    order = sorted(s.ticks)
    first_delay = []
    vis = defaultdict(lambda: [0, 0])
    for a, b in zip(order, order[1:]):
        if b != a + 1:
            continue
        t0, lb0 = s.ticks[a]
        t1, lb1 = s.ticks[b]
        j = bisect.bisect_right(pt, t0)
        win = []
        while j < len(s.polls) and s.polls[j][0] < t1:
            win.append(s.polls[j])
            j += 1
        if not win:
            continue
        first_delay.append(win[0][0] - t0)
        for tm, row in lb0.items():
            b0 = row[1]
            drops = [p for p in win if (p[1].get(tm) if p[1].get(tm) is not None else b0) < b0]
            if not drops:
                continue
            vis[tm][0] += 1
            vis[tm][1] += drops[0] is win[0]
    rows = []
    for tm, (n, v) in vis.items():
        if tm not in g.id_by_team:
            continue
        rows.append({"team": tm, "drop_ticks": n, "visible_at_first_poll": round(v / n, 2),
                     "server_latency_med_ms": api.get(tm, {}).get("submit_latency_ms_med")})
    rows.sort(key=lambda r: -r["visible_at_first_poll"])
    xs = [r["visible_at_first_poll"] for r in rows if r["server_latency_med_ms"] is not None]
    ys = [r["server_latency_med_ms"] for r in rows if r["server_latency_med_ms"] is not None]
    return {"first_poll_delay_ms": summ(first_delay), "rows": rows, "corr_visible_vs_latency": tp.corr(xs, ys)}


def go_clean(x: str, n=32):
    """bot/cmd/scoutreport Clean(): [A-Za-z0-9 _.-] only, spaces collapsed, cut to 32 runes."""
    out, space = [], False
    for ch in x:
        if len(out) >= n:
            break
        if ch in " \t":
            if not space and out:
                out.append(" ")
            space = True
            continue
        if ch.isascii() and (ch.isalnum() or ch in "_.-"):
            out.append(ch)
            space = False
    return "".join(out).rstrip(" ")


def score_report(g: Game, s: Scout, rep, A=None, P=None, Dd=None, S=None):
    """Score scoutreport's own --json digest against the export. A/P/Dd/S: the mirror's before-numbers."""
    srv = lambda b: b["local"] + g.tz_ms  # noqa: E731
    rounds = {rd["id"]: rd for rd in g.rounds}
    key_bid = {(b["round"], b["team"], b["amount"]): b for b in g.bids}
    err, err_step, err_nostep, at_close, at_close_true_left, by_timing = [], [], [], 0, [], Counter()
    range_miss = []  # step rounds: distance from the true value to the shown range (0 = inside)
    raw_step, raw_nostep = [], []  # the uncorrected endsAt - receive time, split the same way (the "before")
    ends_ev = {}
    for _, d in s.auction:
        ends_ev.setdefault(d["roundId"], d.get("endsAtEpochMs"))
    unmatched = 0
    for ro in rep.get("rounds") or []:
        rd = rounds.get(ro["id"])
        if rd is None or not rd["end_local"]:
            continue
        ends = rd["end_local"] + g.tz_ms
        for o in ro.get("obs") or []:
            b = key_bid.get((ro["id"], o["leader"], o["amount"]))
            if b is None:
                unmatched += 1
                continue
            left_true = ends - srv(b)
            if o["atClose"]:
                at_close += 1
                at_close_true_left.append(left_true)
                continue
            e = o["left"] - left_true
            err.append(e)
            if ends_ev.get(ro["id"]) and o.get("t"):
                (raw_step if ro["clockStep"] else raw_nostep).append(ends_ev[ro["id"]] - o["t"] - left_true)
            if o.get("hi", 0) > o.get("lo", 0):
                range_miss.append(max(0, o["lo"] - left_true, left_true - o["hi"]))
            (err_step if ro["clockStep"] else err_nostep).append(e)
            by_timing[ro["timing"]] += 1
    step_rounds = sum(1 for ro in rep.get("rounds") or [] if ro["clockStep"] and ro.get("obs"))
    # duration cap and game length
    before_cap = None
    for a in s.acts:
        d = a.get("data")
        m = DUR_RE.search(go_clean(d.get("error", "")) if isinstance(d, dict) else go_clean(json.dumps(d)))
        if m:
            before_cap = int(m.group(1))
    lo, hi = (rep.get("gameTicks") or [0, 0])[:2]
    # houses
    in_game = set(g.id_by_team)
    lobby = set(s.lobby_names) | set(s.display)
    true_phantoms = sorted(n for n in lobby if n not in in_game)
    profiled_not_in_game = sorted(n for n in rep.get("houses") or [] if n not in in_game)
    # spends
    truth = true_lumps(g)
    last = max(s.ticks) if s.ticks else 0
    replay = set(rep.get("replayTicks") or [])
    exact = n = unknown = 0
    wrong = []
    rows = []
    lower_bound_ok = True
    for tm in sorted(in_game):
        sp = {x["Tick"]: x["Amount"] for x in (rep.get("spends") or {}).get(tm) or []}
        tv = {k[1]: v["gross"] - v["refund"] for k, v in truth.items() if k[0] == tm}
        for k in sorted(set(sp) | {k for k, v in tv.items() if v}):
            if k > last:
                continue
            if k not in sp and (k in replay or k - 1 in replay):
                unknown += 1  # scoutreport says it cannot tell (around a replayed tick)
                continue
            n += 1
            if sp.get(k, 0) == tv.get(k, 0):
                exact += 1
            else:
                wrong.append({"team": tm, "tick": k, "truth": tv.get(k, 0), "scout": sp.get(k, 0)})
        mine = {k[1]: v for k, v in truth.items() if k[0] == tm}
        refunds = sum(v["refund"] for v in mine.values())
        rep_ref = -sum(v for v in sp.values() if v < 0)
        lower_bound_ok &= rep_ref <= refunds
        rows.append({"team": tm, "contracts": sum(v["n"] for v in mine.values()),
                     "buy_ticks": sum(1 for v in mine.values() if v["gross"]),
                     "report_buy_ticks": sum(1 for v in sp.values() if v > 0),
                     "refunds": refunds, "report_net_refunds": rep_ref})
    # latency
    api = tp.api(g)
    lat = []
    for tm, l in (rep.get("latency") or {}).items():
        sv = api.get(tm, {}).get("submit_latency_ms_med")
        if sv is None:
            continue
        lat.append({"team": tm, "ms": l["Ms"], "below": l["Below"], "above": l["Above"], "n": l["N"], "fit": round(l["Fit"], 2),
                    "server_med": sv, "server_p10": api[tm].get("submit_latency_ms_p10"), "server_p90": api[tm].get("submit_latency_ms_p90")})
    # the drop shows with a house's FIRST payment of the tick: its first submit per tick is the fairer truth
    tt = g.tick_times()
    first = defaultdict(dict)
    for x in g.log:
        if x["team"] in in_game and x["msg"].startswith("contract submitted") and tt.get(x["tick"]) and x["local"]:
            d = x["local"] - tt[x["tick"]]
            f = first[x["team"]]
            f[x["tick"]] = min(d, f.get(x["tick"], d))
    for x in lat:
        v = sorted(first[x["team"]].values())
        x["server_first_med"] = st.median(v) if v else None
    lat.sort(key=lambda x: x["server_med"])
    exact_rows = [x for x in lat if not x["below"] and not x["above"]]
    # shelves
    shelf_bad = sorted(int(sid) for sid, sh in (rep.get("shelves") or {}).items()
                       if int(sid) in g.stores and g.stores[int(sid)].get("shelf") not in (None, sh))
    out = {
        "timing": {"after_ms": summ(err), "after_no_step_ms": summ(err_nostep), "after_step_rounds_ms": summ(err_step),
                   "before_ms": A and A["left_error_raw_ms"], "step_rounds_flagged": step_rounds, "by_timing": dict(by_timing),
                   "before_no_step_ms": summ(raw_nostep), "before_step_rounds_ms": summ(raw_step),
                   "step_range_miss_ms": summ(range_miss), "step_range_inside": sum(1 for x in range_miss if x == 0),
                   "step_range_within_250": sum(1 for x in range_miss if x <= 250),
                   "at_close_labels": at_close, "at_close_true_left_ms": sorted(at_close_true_left), "unmatched_obs": unmatched,
                   "before_at_close_shown_with_a_time": A and A["seen_only_at_close"]},
        "duration_cap": {"truth": g.duration_cap, "before": before_cap, "after": rep.get("durCap") or None,
                         "game_ticks_truth": g.ticks, "after_game_ticks": [lo, hi] if lo else None,
                         "game_ticks_ok": bool(lo) and g.ticks is not None and lo <= g.ticks <= hi},
        "houses": {"true_phantoms": true_phantoms, "before_profiled_phantoms": S and S["phantom_houses"],
                   "after_profiled_not_in_game": profiled_not_in_game, "after_phantoms_named": rep.get("phantoms") or []},
        "spend": {"after_exact": exact, "after_ticks": n, "after_unknown_replay": unknown, "after_wrong": wrong,
                  "before_exact": P and P["exact_ticks"], "before_ticks": P and P["ticks"],
                  "contracts": sum(r["contracts"] for r in rows), "true_buy_ticks": sum(r["buy_ticks"] for r in rows),
                  "report_buy_ticks": sum(r["report_buy_ticks"] for r in rows),
                  "true_refunds": sum(r["refunds"] for r in rows), "report_net_refunds": sum(r["report_net_refunds"] for r in rows),
                  "net_refunds_lower_bound_every_house": lower_bound_ok, "rows": rows,
                  "drill_matches_before": Dd and {"printed": Dd["matched"], "right": Dd["matched_right"], "wrong": Dd["matched_wrong"]},
                  "drill_matches_after": 0},
        "latency": {"rows": lat, "corr_all": tp.corr([x["ms"] for x in lat], [x["server_med"] for x in lat]),
                    "corr_resolved": tp.corr([x["ms"] for x in exact_rows], [x["server_med"] for x in exact_rows]),
                    "resolved_minus_server_med_ms": summ([x["ms"] - x["server_med"] for x in exact_rows]),
                    "corr_all_first": tp.corr([x["ms"] for x in lat], [x["server_first_med"] for x in lat]),
                    "below_ok": sum(1 for x in lat if x["below"] and (x["server_first_med"] or 0) <= x["ms"] + 50),
                    "below_n": sum(1 for x in lat if x["below"]),
                    "above_ok": sum(1 for x in lat if x["above"] and (x["server_first_med"] or 0) >= x["ms"]),
                    "above_n": sum(1 for x in lat if x["above"])},
        "shelves": {"n": len(rep.get("shelves") or {}), "wrong": shelf_bad},
    }
    return out


def print_report_score(Q):
    T, C, H, P, L = Q["timing"], Q["duration_cap"], Q["houses"], Q["spend"], Q["latency"]
    print("\n# scoutreport --json vs host truth (before = the mirror above, after = scoutreport's own claims)\n")
    print(f"## 1. 's before end' error (scout - true, ms)\n- before (raw receive time): {_f(T['before_ms'])}")
    print(f"- after (per-round open/close clock correction): {_f(T['after_ms'])}")
    print(f"  - rounds without a clock step: {_f(T['after_no_step_ms'])} (before {_f(T['before_no_step_ms'])})")
    print(f"  - the {T['step_rounds_flagged']} rounds flagged 'clock step': {_f(T['after_step_rounds_ms'])} (before "
          f"{_f(T['before_step_rounds_ms'])}); the shown range "
          f"holds the true value {T['step_range_inside']}/{T['after_step_rounds_ms'] and T['after_step_rounds_ms']['n']}, within 250 ms "
          f"{T['step_range_within_250']}; miss {_f(T['step_range_miss_ms'])}")
    print(f"- timing references used: {T['by_timing']}; 'at close' labels {T['at_close_labels']} (true ms before end "
          f"{T['at_close_true_left_ms']}); before, these were shown with a time: {T['before_at_close_shown_with_a_time']}; "
          f"observations with no matching accepted bid: {T['unmatched_obs']}")
    print(f"\n## 2. Duration cap / game length: truth cap {C['truth']}, before {C['before']}, after {C['after']}; "
          f"game ticks truth {C['game_ticks_truth']}, after {C['after_game_ticks']} (ok {C['game_ticks_ok']})")
    print(f"\n## 3. Supply\n- net spend per tick: before {P['before_exact']}/{P['before_ticks']} exact, after "
          f"{P['after_exact']}/{P['after_ticks']} exact, {P['after_unknown_replay']} truth lumps left unknown around a replayed tick")
    for w in P["after_wrong"][:8]:
        print(f"  - wrong: {w['team']} tick {w['tick']}: truth {w['truth']} scout {w['scout']}")
    print(f"- buy ticks: report {P['report_buy_ticks']} vs true buy ticks {P['true_buy_ticks']} ({P['contracts']} contracts); "
          f"labelled 'buy ticks', not contracts")
    print(f"- net refunds: report {P['report_net_refunds']} vs true refunds {P['true_refunds']}; lower bound for every house: "
          f"{P['net_refunds_lower_bound_every_house']}")
    print(f"- drill matches: before {P['drill_matches_before']}, after {P['drill_matches_after']} (dropped)")
    print(f"\n## 4. Reaction latency column: corr with the server's first submit per tick {_f(L['corr_all_first'])}, with all submits {_f(L['corr_all'])} (all rows), "
          f"{_f(L['corr_resolved'])} (resolved rows); resolved - server median {_f(L['resolved_minus_server_med_ms'])}; "
          f"'<' rows consistent with the first-submit median {L['below_ok']}/{L['below_n']}, '>' rows {L['above_ok']}/{L['above_n']}")
    for x in L["rows"]:
        mark = "<" if x["below"] else ">" if x["above"] else "~"
        print(f"- {x['team']:<14} report {mark}{x['ms']:.0f} ms (n {x['n']}, fit {x['fit']})  server: first submit med "
              f"{x['server_first_med']}, all submits med {x['server_med']} (p10 {x['server_p10']}, p90 {x['server_p90']})")
    print(f"\n## 5. Houses: true phantoms {H['true_phantoms']}; before profiled {H['before_profiled_phantoms']}; after profiled "
          f"but not in the game {H['after_profiled_not_in_game'] or '-'}, named as phantoms {H['after_phantoms_named']}")
    print(f"- store shelves in the report: {Q['shelves']['n']} stores, wrong {Q['shelves']['wrong'] or 'none'}")


def compare(root, scout_path):
    g, s = Game(root), Scout(scout_path)
    return g, {"standings": standings(g, s), "auction": auction(g, s), "clock": clock(g, s), "spend": spend(g, s),
               "decompose": decompose(g, s), "ratings": ratings(g, s), "latency": latency(g, s),
               "reconnects": sum(1 for _, e in s.conn if e == "open"), "unreadable": s.bad}


# ------------------------------------------------------------------ output
def _f(x):
    if isinstance(x, dict):
        return " ".join(f"{k}={_f(v)}" for k, v in x.items())
    if isinstance(x, float):
        return f"{x:.2f}" if abs(x) < 100 else f"{x:.0f}"
    return str(x)


def print_report(R):
    S = R["standings"]
    print(f"# Host truth vs scout ({R['reconnects']} stream connections, {R['unreadable']} unreadable lines)\n")
    print(f"## Standings at tick {S['last_tick']}: {S['exact']}/{S['n']} houses exact (score, balance, revenue); "
          f"classification {S['class_ok']}/{S['n']}; listed by the scout but not in the game: {S['phantom_houses'] or '-'}")
    A = R["auction"]
    print(f"\n## Auction: {A['seen_bids']}/{A['true_bids']} accepted bids seen ({A['seen_share']}); winners "
          f"{A['winners_ok']}/{A['winner_rounds']}, prices {A['prices_ok']}/{A['winner_rounds']}; "
          f"BID_TOO_LOW events in the game {A['bid_too_low_events_in_game']} (none visible to a player)")
    print(f"- bids first shown by the CLOSED event (no usable time): {A['seen_only_at_close']}")
    print(f"- 's before end' error (scout - true, ms), raw:   {_f(A['left_error_raw_ms'])}")
    print(f"- after the per-round opening-event correction: {_f(A['left_error_fixed_ms'])}")
    print(f"- server start - recorder receive of the opening event (ms): {_f(A['skew_from_open_ms'])}")
    print(f"- CLOSED received - endsAt (ms, recorder clock vs server clock): {_f(A['close_recv_minus_endsAt_ms'])}")
    for m in A["missed"]:
        print(f"- missed: r{m['round']} {m['team']} {m['amount']} (overtaken {m['overtaken_after_ms']} ms later by {m['overtaken_by']})")
    print("- per house bids seen/true: " + ", ".join(f"{t} {v['seen']}/{v['true']}" for t, v in sorted(A["house"].items())))
    print("- refused bids in server.log (rate-limited lower bounds): " + (", ".join(f"{k} {v}" for k, v in A["refused_logged"].items()) or "-"))
    C = R["clock"]
    print(f"\n## Clock: recorder receive - server tick log (ms): {_f(C['recv_minus_server_tick_ms'])}; "
          f"tick gap med recorder {C['recorder_tick_gap_ms_med']} vs server {C['server_tick_gap_ms_med']}; "
          f"sawtooth resets {C['sawtooth_resets']} in {C['ticks']} ticks")
    P = R["spend"]
    print(f"\n## Spend per tick (revenue delta - balance delta) vs contracts: {P['exact_ticks']}/{P['ticks']} ticks exact")
    for w in P["wrong"][:12]:
        print(f"- {w['team']} tick {w['tick']}: truth {w['truth']} scout {w['scout']}")
    print(f"{'house':<14}{'contr':>6}{'buyT':>6}{'sBuys':>6}{'gross':>9}{'scoutPos':>9}{'canc':>5}{'refund':>8}"
          f"{'sRefT':>6}{'sRefund':>8}{'mixed':>6}{'hidden':>8}")
    for r in P["rows"]:
        print(f"{r['team']:<14}{r['contracts']:>6}{r['buy_ticks']:>6}{r['scout_buys']:>6}{r['gross']:>9}{r['scout_pos']:>9}"
              f"{r['cancels']:>5}{r['refunds']:>8}{r['scout_refund_ticks']:>6}{r['scout_refunds']:>8}{r['mixed_ticks']:>6}"
              f"{r['refund_hidden']:>8}")
    Dd = R["decompose"]
    print(f"\n## Decompose (scoutreport 'matches'): {Dd['matched']}/{Dd['lumps']} buy lumps get a match; right "
          f"{Dd['matched_right']}, wrong {Dd['matched_wrong']}. Clean single-contract lumps {Dd['clean_single']}: true "
          f"triple among list-price candidates {Dd['clean_true_among_list_price_cands']}, candidates median {Dd['cands_med']}, "
          f"unique {Dd['cands_unique']}; D=cap prior available {Dd['cap_prior_available']}, right {Dd['cap_prior_right']}; "
          f"contracts above list price {Dd['premium_share']}; duration cap in our refusal (raw) {Dd['dur_cap_scout_raw']}")
    G = R["ratings"]
    print(f"\n## Ratings: {G['same_label_exact']}/{G['n']} exact at the same tick label, {G['within_1_label']} within one label, "
          f"max diff {G['max_abs_diff_same_label']}; owners wrong {G['owner_mismatch']}/{G['owner_n']}; final vs results.json max diff {G['final_max_diff']}")
    La = R["latency"]
    print(f"\n## Reaction latency from mid-tick /leaderboard polls: first poll {_f(La['first_poll_delay_ms'])} ms after the tick event; "
          f"corr(visible at first poll, server latency) {_f(La['corr_visible_vs_latency'])}")
    for r in La["rows"]:
        print(f"- {r['team']:<14} buy ticks {r['drop_ticks']:>4}  visible at first poll {r['visible_at_first_poll']:.2f}  server latency med {r['server_latency_med_ms']} ms")


def main(argv=None):
    ap = argparse.ArgumentParser(description=__doc__, formatter_class=argparse.RawDescriptionHelpFormatter)
    ap.add_argument("export")
    ap.add_argument("scout")
    ap.add_argument("--json")
    ap.add_argument("--quiet", action="store_true")
    ap.add_argument("--report", help="scoutreport --json digest of the same log: score scoutreport's own claims")
    a = ap.parse_args(argv)
    g, R = compare(a.export, a.scout)
    if a.report:
        R["report"] = score_report(g, Scout(a.scout), json.loads(Path(a.report).read_text()),
                                   R["auction"], R["spend"], R["decompose"], R["standings"])
    if not a.quiet:
        print_report(R)
        if a.report:
            print_report_score(R["report"])
    if a.json:
        Path(a.json).write_text(json.dumps(R, indent=1, default=str))
    return 0


if __name__ == "__main__":
    sys.exit(main())
