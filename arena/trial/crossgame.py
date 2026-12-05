"""Cross-game fingerprints: the same rival families measured in several admin exports (card #136).

    python3 -I arena/trial/crossgame.py --families team/reports/trial/scout2-crossgame-families.json \
        G1=<export dir> G2=<dir> G3=<dir> S1=<dir> S2=<dir> [--json out.json] [--quiet]

Each KEY=DIR is one organizers'/host admin export (arena/trial/trialdata.py format). --families maps
{"KEY": {"house name in that game": "family/variant label"}}; houses not listed are labelled "?".
For every house of every game the tool measures the traits that identify a bot's code (they don't depend on the map
or the room): the tick-0 price and which closed formula of the drill prices it equals, the "empty" price (a price over
2 x R after tick 0), the contract skeleton of ticks 0-2, duration / premium / drill-rank habits, cancel timing,
how the last contracts end relative to T (trimmed to T, T+1, or past T), a duration probe (POST /contracts 400 at
tick 0, a lower bound: the server rate-limits that warning), the auction rhythm (bids per round, first bid at round
open or late, ms before the end, jump vs raise, answered outbids, repeated amounts, amount = balance - 12,000) and
the price level (steady price / cheapest drill, late price). Then, per family, which traits are identical in every
game where it played (= its real code) and which changed (= another version, a sandbag or a decoy).

R = 3 x the average list price of the drills (the reservation price). ms before end = the round's END_TIME minus the
bid's TIMESTAMP (the host's wall clock: on the rival-hosted scrims it stepped back up to ~1.4 s every ~30 s, card #134,
so a figure can be up to ~1.4 s off in one round of three). Bids are taken in ID order (= acceptance order).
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


def med(xs):
    xs = [x for x in xs if x is not None]
    return st.median(xs) if xs else None


def ceil_to(x, step):
    return int(math.ceil(x / step - 1e-9) * step)


def price_formulas(g: Game):
    """Closed formulas of the drill list prices that rival bots were seen to use as a tick-0 / empty price."""
    prices = [s["price"] for s in g.suppliers.values()]
    avg = sum(prices) / len(prices)
    r = 3 * avg
    cheap = min(prices)
    return {
        "ceil(R)": math.ceil(r - 1e-9),
        "ceil(R)+1": math.ceil(r - 1e-9) + 1,
        "ceil(1.05R)": math.ceil(1.05 * r - 1e-9),
        "ceil(3R)+1": math.ceil(3 * r - 1e-9) + 1,
        "3*ceil(R)": 3 * math.ceil(r - 1e-9),
        "ceil5(3R)": ceil_to(3 * r, 5),
        "9*ceil(avg)": 9 * math.ceil(avg - 1e-9),
        "9*round(avg)": 9 * round(avg),
        "2*cheapest": 2 * cheap,
        "cheapest+2": cheap + 2,
        "999999": 999999,
        "1000000": 1000000,
    }


def match_formula(p, forms):
    hits = [k for k, v in forms.items() if v == p]
    return hits[0] if hits else None


def tw_price(changes, lo, hi):
    """Time-weighted prices per tick in [lo, hi) from a list of (tick, price) changes."""
    out = []
    if not changes:
        return out
    cur = None
    j = 0
    ch = sorted(changes)
    for t in range(lo, hi):
        while j < len(ch) and ch[j][0] <= t:
            cur = ch[j][1]
            j += 1
        if cur is not None:
            out.append(cur)
    return out


def house_fp(g: Game, team: str):
    T = g.ticks
    cap = g.duration_cap
    sup = g.suppliers
    rank = {sid: i for i, sid in enumerate(sorted(sup, key=lambda s: (sup[s]["price"], s)), 1)}
    forms = price_formulas(g)
    prices = [s["price"] for s in sup.values()]
    avg = sum(prices) / len(prices)
    R = 3 * avg
    cheap = min(prices)
    fp = {"team_id": g.id_by_team.get(team), "display": g.display.get(team, team)}
    st_ = {r[1]: r for r in g.standings()}
    if team in st_:
        fp["rank"], fp["score"] = st_[team][0], st_[team][2]
    fp["n_houses"] = len(g.team_by_id)
    fp["classification"] = g.classification(team)

    # ---------------- auction
    rounds = sorted(g.rounds, key=lambda r: r["id"])
    by_round = defaultdict(list)
    for b in sorted(g.bids, key=lambda b: b["id"]):
        by_round[b["round"]].append(b)
    spent = 0
    a = {"bids": 0, "rounds": 0, "first_round": None, "per_round": [], "wins": [], "amounts": Counter(),
         "bal_minus_12k": 0, "open_at_start": 0, "jump": [], "outbid": 0, "answered": 0, "react_ms": [],
         "last_ms": [], "all_ms": [], "first_ms": []}
    for rd in rounds:
        bl = by_round.get(rd["id"], [])
        mine = [b for b in bl if b["team"] == team]
        bal = g.start_balance - spent
        if mine:
            a["rounds"] += 1
            a["bids"] += len(mine)
            if a["first_round"] is None:
                a["first_round"] = rd["seq"]
            end = rd["end_local"]
            start = rd["start_local"]
            ms = [end - b["local"] for b in mine if end and b["local"]]
            a["all_ms"] += ms
            if ms:
                a["last_ms"].append(ms[-1])
                a["first_ms"].append(ms[0])
            if start and mine[0]["local"] and mine[0]["local"] - start < 1000:
                a["open_at_start"] += 1
            high = 0
            last_mine_idx = None
            for i, b in enumerate(bl):
                if b["team"] == team:
                    a["amounts"][b["amount"]] += 1
                    if b["amount"] == bal - 12000:
                        a["bal_minus_12k"] += 1
                    if high > 0:
                        a["jump"].append(b["amount"] / high)
                    last_mine_idx = i
                high = max(high, b["amount"])
            # outbids: a rival bid over one of ours, then did we bid again?
            for i, b in enumerate(bl):
                if b["team"] == team:
                    nxt = next((x for x in bl[i + 1:] if x["team"] != team), None)
                    if nxt is None:
                        continue
                    later_mine = [x for x in bl[bl.index(nxt) + 1:] if x["team"] == team]
                    # count each rival overtake once: only for our latest bid before nxt
                    if any(x["team"] == team for x in bl[i + 1:bl.index(nxt)]):
                        continue
                    a["outbid"] += 1
                    if later_mine:
                        a["answered"] += 1
                        if later_mine[0]["local"] and nxt["local"]:
                            a["react_ms"].append(later_mine[0]["local"] - nxt["local"])
            a["per_round"].append({"r": rd["seq"], "n": len(mine), "amts": [b["amount"] for b in mine],
                                   "ms": ms, "won": rd["winner"] == team, "price": rd["price"], "bal": bal})
        if rd["winner"] == team:
            a["wins"].append({"r": rd["seq"], "price": rd["price"], "frac_bal": round(rd["price"] / bal, 3) if bal else None,
                              "shelf": g.stores[rd["store"]]["shelf"], "pop_share": round(g.store_pop_share(rd["store"]))})
            spent += rd["price"] or 0
    rep = sorted([[k, v] for k, v in a["amounts"].items() if v >= 2], key=lambda kv: -kv[1])
    fp["auction"] = {
        "bids": a["bids"], "rounds": a["rounds"], "n_rounds_total": len(rounds),
        "first_round": a["first_round"],
        "bids_per_round": round(a["bids"] / a["rounds"], 2) if a["rounds"] else None,
        "open_at_round_start_share": round(a["open_at_start"] / a["rounds"], 2) if a["rounds"] else None,
        "first_bid_ms_before_end_med": med(a["first_ms"]),
        "last_bid_ms_before_end_med": med(a["last_ms"]),
        "last_bid_ms_before_end_range": [min(a["last_ms"]), max(a["last_ms"])] if a["last_ms"] else None,
        "raise_ratio_med": round(med(a["jump"]), 3) if a["jump"] else None,
        "outbid": a["outbid"], "answered_share": round(a["answered"] / a["outbid"], 2) if a["outbid"] else None,
        "react_ms_med": med(a["react_ms"]),
        "repeated_amounts": rep[:6],
        "bal_minus_12k_bids": a["bal_minus_12k"],
        "wins": a["wins"],
        "store_spend": spent,
    }

    # ---------------- pricing
    owned = sorted(s for s, o in g.owner.items() if o == team)
    t0 = []
    empties = Counter()
    steady, late = [], []
    nchg = 0
    for s in owned:
        ch = g.price_changes.get(s, [])
        nchg += len(ch)
        if ch:
            first = min(ch)
            if first[0] <= 1:
                t0.append(first[1])
        for t, p in ch:
            if t >= 1 and p >= 2 * R:
                empties[p] += 1
        steady += [p for p in tw_price(ch, 51, max(52, T - 30)) if p < 2 * R]
        late += [p for p in tw_price(ch, max(0, T - 30), T) if p < 2 * R]
    fp["pricing"] = {
        "tick0_prices": sorted(set(t0)),
        "tick0_formula": sorted({match_formula(p, forms) or ("%.2f R" % (p / R)) for p in t0}),
        "empty_prices": [[k, v] for k, v in empties.most_common(3)],
        "steady_med": med(steady), "steady_x_cheapest": round(med(steady) / cheap, 2) if steady else None,
        "steady_x_R": round(med(steady) / R, 3) if steady else None,
        "late_med": med(late), "late_x_cheapest": round(med(late) / cheap, 2) if late else None,
        "changes_per_100_ticks_per_store": round(100 * nchg / (T * len(owned)), 1) if owned and T else None,
    }

    # ---------------- supply
    cs = [c for c in g.contracts if c["team"] == team]
    sk = defaultdict(list)
    for c in cs:
        if c["submitted"] is not None and c["submitted"] <= 2:
            sk[c["submitted"]].append("%dx%d@r%d%+d" % (c["dur"], c["qty"], rank.get(c["supplier"], 0),
                                                        c["price"] - sup[c["supplier"]]["price"]))
    canc = [c for c in cs if c["cancelled"] is not None]
    ends = Counter(c["end"] - T for c in cs if c["end"] is not None and c["end"] >= T - 3)
    late_sub = [c for c in cs if c["submitted"] is not None and c["submitted"] >= T - cap]
    trim = Counter()
    for c in late_sub:
        full = c["submitted"] + c["dur"]
        e = c["end"]
        trim["to_T" if e == T else "to_T+1" if e == T + 1 else "past_T" if e > T + 1 else "before_T"] += 1
    durs = Counter(c["dur"] for c in cs)
    fp["supply"] = {
        "n": len(cs),
        "skeleton_t0_2": {str(k): sorted(v) for k, v in sorted(sk.items())},
        "dur_top": [[k, v] for k, v in durs.most_common(4)],
        "dur_at_cap_share": round(sum(v for k, v in durs.items() if k == cap) / len(cs), 2) if cs else None,
        "premium_top": [[k, v] for k, v in Counter(c["price"] - sup[c["supplier"]]["price"] for c in cs).most_common(3)],
        "drill_rank_top": [[k, v] for k, v in Counter(rank.get(c["supplier"], 0) for c in cs).most_common(3)],
        "qty_med": med([c["qty"] for c in cs]),
        "contracts_per_store_tick": round(len(cs) / (T * max(1, len(owned))), 3) if T else None,
        "cancels": len(canc),
        "cancel_at_end_minus_1_share": round(sum(1 for c in canc if c["cancelled"] == c["end"] - 1) / len(canc), 2) if canc else None,
        "end_minus_T": sorted(ends.items()),
        "late_contract_ends": dict(trim),
        "max_end_minus_T": max((c["end"] - T for c in cs if c["end"] is not None), default=None),
    }

    # ---------------- API
    probe = sum(1 for x in g.log if x["team"] == team and x["tick"] == 0 and x["kv"].get("route") == "/contracts"
                and x["kv"].get("status") == "400")
    fp["api"] = {"contract_400_at_tick0": probe}
    return fp


def summarize_family(rows):
    """rows: list of (game key, house, fp). Returns traits equal in every game vs varying."""
    def vals(f):
        return [(k, h, f(fp)) for k, h, fp in rows]
    traits = {
        "tick0_formula": lambda fp: ",".join(fp["pricing"]["tick0_formula"]) or "-",
        "empty_price": lambda fp: ",".join(str(p) for p, _ in fp["pricing"]["empty_prices"][:1]) or "-",
        "dur_mode": lambda fp: fp["supply"]["dur_top"][0][0] if fp["supply"]["dur_top"] else "-",
        "premium_mode": lambda fp: fp["supply"]["premium_top"][0][0] if fp["supply"]["premium_top"] else "-",
        "cancel_end-1": lambda fp: ("yes" if (fp["supply"]["cancel_at_end_minus_1_share"] or 0) >= 0.85 and fp["supply"]["cancels"] >= 10
                                    else "no"),
        "last_ends": lambda fp: max(fp["supply"]["late_contract_ends"], key=fp["supply"]["late_contract_ends"].get)
        if fp["supply"]["late_contract_ends"] else "-",
        "bids_per_round": lambda fp: fp["auction"]["bids_per_round"],
        "last_bid_ms_med": lambda fp: fp["auction"]["last_bid_ms_before_end_med"],
        "steady_x_cheapest": lambda fp: fp["pricing"]["steady_x_cheapest"],
        "probe_400_t0": lambda fp: fp["api"]["contract_400_at_tick0"],
    }
    out = {}
    for name, f in traits.items():
        v = vals(f)
        distinct = {x[2] for x in v}
        out[name] = {"values": [[k, h, x] for k, h, x in v], "stable": len(distinct) == 1}
    return out


def main(argv=None):
    ap = argparse.ArgumentParser(description=__doc__, formatter_class=argparse.RawDescriptionHelpFormatter)
    ap.add_argument("games", nargs="+", help="KEY=export dir")
    ap.add_argument("--families", required=True)
    ap.add_argument("--json")
    ap.add_argument("--quiet", action="store_true")
    args = ap.parse_args(argv)
    fam = json.loads(Path(args.families).read_text())
    fam = {k: v for k, v in fam.items() if not k.startswith("_")}
    out = {"games": {}, "houses": {}, "families": {}, "variants": {}}
    by_family = defaultdict(list)
    by_variant = defaultdict(list)
    for spec in args.games:
        key, _, path = spec.partition("=")
        g = Game(path)
        forms = price_formulas(g)
        prices = [s["price"] for s in g.suppliers.values()]
        out["games"][key] = {"name": g.name, "label": g.settings.get("competitionLabel"), "map": g.settings.get("mapName"),
                             "ticks": g.ticks, "tick_ms": g.tick_ms, "round_s": g.round_s, "max_stores": g.max_stores,
                             "houses": len(g.team_by_id), "stores": len(g.stores), "drill_prices": sorted(prices),
                             "R": round(3 * sum(prices) / len(prices), 2), "formulas": forms}
        for team in sorted(g.team_by_id.values()):
            fp = house_fp(g, team)
            label = fam.get(key, {}).get(team, "?")
            fp["family"] = label
            out["houses"]["%s:%s" % (key, team)] = fp
            by_family[label.split("/")[0]].append((key, team, fp))
            by_variant[label].append((key, team, fp))
    for f, rows in sorted(by_family.items()):
        out["families"][f] = summarize_family(rows)
    for f, rows in sorted(by_variant.items()):
        if len({k for k, _, _ in rows}) > 1:  # a variant seen in more than one game
            out["variants"][f] = summarize_family(rows)
    if not args.quiet:
        for key, gi in out["games"].items():
            print("%s %s (%s, map %s): %d houses, %d stores, %d x %d ms, R %.2f, drills %s" % (
                key, gi["name"], gi["label"], gi["map"], gi["houses"], gi["stores"], gi["ticks"], gi["tick_ms"], gi["R"], gi["drill_prices"]))
        print()
        for f, rows in sorted(by_family.items()):
            print("== family", f)
            for key, team, fp in rows:
                au, pr, su = fp["auction"], fp["pricing"], fp["supply"]
                print("  %-3s %-13s %-12s rank %s/%s score %s | t0 %s %s empty %s | steady %sx late %sx chg %s" % (
                    key, team, fp["family"], fp.get("rank"), fp["n_houses"], fp.get("score"), pr["tick0_prices"], pr["tick0_formula"],
                    pr["empty_prices"][:1], pr["steady_x_cheapest"], pr["late_x_cheapest"], pr["changes_per_100_ticks_per_store"]))
                print("      auction: %s bids/%s rounds (first r%s of %s), %s/round, open@start %s, last bid %s ms (%s), raise x%s, "
                      "answered %s of %s (%s ms), rep %s, bal-12k %s, wins %s" % (
                          au["bids"], au["rounds"], au["first_round"], au["n_rounds_total"], au["bids_per_round"],
                          au["open_at_round_start_share"], au["last_bid_ms_before_end_med"], au["last_bid_ms_before_end_range"],
                          au["raise_ratio_med"], au["answered_share"], au["outbid"], au["react_ms_med"], au["repeated_amounts"][:3],
                          au["bal_minus_12k_bids"], [(w["r"], w["price"], w["frac_bal"]) for w in au["wins"]]))
                print("      supply: n %s dur %s cap%% %s prem %s drill %s qty %s c/st/t %s cancels %s (end-1 %s) late ends %s max end-T %s probe400 %s" % (
                    su["n"], su["dur_top"][:3], su["dur_at_cap_share"], su["premium_top"][:2], su["drill_rank_top"][:2], su["qty_med"],
                    su["contracts_per_store_tick"], su["cancels"], su["cancel_at_end_minus_1_share"], su["late_contract_ends"],
                    su["max_end_minus_T"], fp["api"]["contract_400_at_tick0"]))
                print("      t0-2: %s" % json.dumps(su["skeleton_t0_2"]))
            s = out["families"][f]
            print("  stable: %s" % ", ".join(k for k, v in s.items() if v["stable"]))
            print("  varies: %s" % ", ".join(k for k, v in s.items() if not v["stable"]))
            for vname, vs in out["variants"].items():
                if vname.split("/")[0] == f and "/" in vname:
                    print("  variant %s (games %s): stable %s | varies %s" % (
                        vname, sorted({k for k, _, _ in by_variant[vname]}),
                        ", ".join(k for k, v in vs.items() if v["stable"]),
                        ", ".join(k for k, v in vs.items() if not v["stable"])))
            print()
    if args.json:
        Path(args.json).write_text(json.dumps(out, indent=1, default=str))


if __name__ == "__main__":
    main()
