"""Per-game forensics of vortex-sunday losses. Usage: analyze.py runs/*.jsonl -> csv + summary."""
import json, sys, csv, statistics as st
from collections import Counter, defaultdict
from pathlib import Path

ME = "vortex-1"
rows = []
_maps = {}
def load_map(name):
    if name not in _maps:
        base = Path(__file__).resolve().parents[3] / "bot" / "maps"
        for c in [base / "trial" / (name.removeprefix("trial-") + ".json"), base / "suite" / (name + ".json"), base / "trial" / (name + ".json")]:
            if c.exists():
                _maps[name] = json.load(open(c)); break
        else:
            _maps[name] = None
    return _maps[name]
for f in sys.argv[1:]:
    scen = Path(f).stem
    for line in open(f):
        g = json.loads(line)
        H = g["houses"]
        us = next(h for h in H if h["name"] == ME)
        others = [h for h in H if h is not us]
        best = max(others, key=lambda h: h["score"])
        md = g.get("mapDef") or load_map(g["map"]) or {"zones": []}
        zpop = {z["name"]: z["population"] for z in md["zones"]}
        szones = defaultdict(list)
        for z in md["zones"]:
            for s in z["stores"]:
                szones[s].append(z["name"])
        rnd = {r["store"]: (i, r) for i, r in enumerate(g["rounds"])}
        sb = g["config"]["startingBalance"]
        def stores(h):
            out = []
            for s in h.get("storeResults", []):
                i, r = rnd.get(s["name"], (-1, {}))
                out.append(dict(s, round=i, zpop=sum(zpop[z] for z in szones[s["name"]]),
                                zn=szones[s["name"]]))
            return out
        ous, wst = stores(us), stores(best)
        def agg(ss, key):
            return sum(s[key] for s in ss)
        # auction: rounds where we bid, and the winner of those
        outbid, outbid_by_w, our_max = [], [], {}
        for i, r in enumerate(g["rounds"]):
            mine = [b for b in r.get("log", []) if b["h"] == ME]
            if mine:
                our_max[i] = max(b["a"] for b in mine)
                if r.get("winner") != ME:
                    outbid.append((i, r["store"], r.get("winner"), r["price"], our_max[i], r["zones"]))
                    if r.get("winner") == best["name"]:
                        outbid_by_w.append(i)
        # winner's stores: did we bid?
        w_rounds = [s["round"] for s in wst]
        w_we_bid = [i for i in w_rounds if i in our_max]
        # overlap: zones shared between our stores and winner's stores
        oz = set(z for s in ous for z in s["zn"]); wz = set(z for s in wst for z in s["zn"])
        tel = us["telemetry"]; wtel = best.get("telemetry", {})
        def rev_per_unit(ss):
            sold = agg(ss, "sold"); return agg(ss, "revenue") / sold if sold else 0
        def cost_per_unit(ss):
            d = agg(ss, "delivered"); return agg(ss, "deliveryValue") / d if d else 0
        sys.path.insert(0, str(Path(__file__).resolve().parent))
        from c175_stores import store_table
        T = store_table(g)
        U = sum(s["profit"] + s["paid"] for s in ous); W = sum(s["profit"] + s["paid"] for s in wst)
        P = max(1, agg(ous, "pool")); Q = max(1, agg(wst, "pool"))
        c_auction = agg(wst, "paid") - agg(ous, "paid")
        c_select = (P - Q) * W / Q
        c_eff = U - P * W / Q
        wcomp = [T[s["name"]]["comp"] for s in wst]; ucomp = [T[s["name"]]["comp"] for s in ous]
        wmates = [T[s["name"]]["mates"] for s in wst]; umates = [T[s["name"]]["mates"] for s in ous]
        comps = {"auction_price": c_auction, "store_selection": c_select, "play_efficiency": c_eff}
        zero = us["telemetry"].get("zeroDemandTicks", 0)
        # dead rivals: houses owning a store that ended with < 200k (never really sold)
        dead_rivals = sum(1 for h in others if h.get("stores", 0) > 0 and h["score"] < 200000)
        if len(ous) == 1:
            mode = "one_store"
        elif zero >= 100:
            mode = "cash_shield_deadlock"
        else:
            mode = min(comps, key=comps.get)
            if mode == "store_selection" and any(c == 0 for c in wcomp):
                mode = "rival_monopoly"
            elif mode == "store_selection":
                # which slot: our weaker store vs winner's weaker store
                mode = "store_selection"
        row = dict(scen=scen, game=g["game"], seed=g["seed"], map=g["map"], ticks=g["ticks"], sb=sb,
                   rank=us["rank"], our=us["score"], best=best["score"], gap=us["score"] - best["score"],
                   winner=best["strategy"], wname=best["name"],
                   n_ours=len(ous), n_w=len(wst),
                   our_paid=agg(ous, "paid"), w_paid=agg(wst, "paid"),
                   cash0=sb - tel.get("auctionSpend", 0), w_cash0=sb - wtel.get("auctionSpend", 0),
                   our_rounds="/".join(str(s["round"]) for s in ous), w_rounds="/".join(str(i) for i in w_rounds),
                   our_zones="/".join(str(s["zones"]) for s in ous), w_zones="/".join(str(s["zones"]) for s in wst),
                   our_prices="/".join(str(s["paid"]) for s in ous), w_prices="/".join(str(s["paid"]) for s in wst),
                   our_cust=agg(ous, "customers"), w_cust=agg(wst, "customers"),
                   our_pool=agg(ous, "pool"), w_pool=agg(wst, "pool"),
                   our_sold=agg(ous, "sold"), w_sold=agg(wst, "sold"),
                   our_willing=agg(ous, "willing"), w_willing=agg(wst, "willing"),
                   our_rev=agg(ous, "revenue"), w_rev=agg(wst, "revenue"),
                   our_profit=agg(ous, "profit"), w_profit=agg(wst, "profit"),
                   our_rpu=round(rev_per_unit(ous), 2), w_rpu=round(rev_per_unit(wst), 2),
                   our_cpu=round(cost_per_unit(ous), 2), w_cpu=round(cost_per_unit(wst), 2),
                   our_fill=round(agg(ous, "sold") / max(1, agg(ous, "willing")), 3),
                   w_fill=round(agg(wst, "sold") / max(1, agg(wst, "willing")), 3),
                   our_capture=round(agg(ous, "sold") / max(1, agg(ous, "pool")), 3),
                   w_capture=round(agg(wst, "sold") / max(1, agg(wst, "pool")), 3),
                   our_stockout=agg(ous, "stockoutTicks"), w_stockout=agg(wst, "stockoutTicks"),
                   our_overflow=agg(ous, "overflow"), w_overflow=agg(wst, "overflow"),
                   our_rating=round(st.mean([s["rating"] for s in ous]), 2) if ous else 0,
                   w_rating=round(st.mean([s["rating"] for s in wst]), 2) if wst else 0,
                   shared_zones=len(oz & wz),
                   n_outbid=len(outbid), outbid_by_winner=len(outbid_by_w), w_stores_we_bid=len(w_we_bid),
                   outbid_detail=";".join(f"r{i}:{w}:{p}>{m}:z{z}" for i, s, w, p, m, z in outbid),
                   panics=us.get("report", {}).get("panics", 0) + tel.get("panics", 0),
                   claim_free=us.get("report", {}).get("claim_free", 0),
                   n_rounds=len(g["rounds"]),
                   our_zero_demand_ticks=zero, dead_rivals=dead_rivals, w_strategy_stores=len(wst),
                   our_comp="/".join(f"{a}of{b}" for a, b in zip(ucomp, umates)), w_comp="/".join(f"{a}of{b}" for a, b in zip(wcomp, wmates)),
                   our_op=U, w_op=W, c_auction=c_auction, c_select=round(c_select), c_eff=round(c_eff), mode=mode,
                   unowned=sum(1 for t in T.values() if t["winner"] is None))
        rows.append(row)

out = Path(sys.argv[0].replace("c175_analyze.py", "c175-all-games.csv"))
with open(out, "w", newline="") as fh:
    w = csv.DictWriter(fh, fieldnames=list(rows[0]))
    w.writeheader(); w.writerows(rows)
by = defaultdict(list)
for r in rows:
    by[r["scen"]].append(r)
for s, R in by.items():
    L = [r for r in R if r["rank"] != 1]
    if L:
        c = Counter(r["mode"] for r in L)
        print("  modes", s, dict(c), " mean comps (losses): auction %.0f select %.0f eff %.0f" % (st.mean(r["c_auction"] for r in L), st.mean(r["c_select"] for r in L), st.mean(r["c_eff"] for r in L)))
    L = [r for r in R if r["rank"] != 1]
    print(f"{s:12s} n={len(R)} P1={sum(r['rank']==1 for r in R)/len(R):.2f} losses={len(L)} meangap(losses)={st.mean([r['gap'] for r in L]) if L else 0:,.0f} "
          f"1store={sum(r['n_ours']==1 for r in R)} winners={Counter(r['winner'] for r in L).most_common(4)}")
