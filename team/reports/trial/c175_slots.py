from pathlib import Path
import json, sys, statistics as st
sys.path.insert(0, str(Path(__file__).resolve().parent))
from c175_stores import store_table, games, ME
for f in sys.argv[1:]:
    W = []; L = []
    for g in games(f):
        T = store_table(g)
        us = next(h for h in g["houses"] if h["name"] == ME)
        best = max((h for h in g["houses"] if h["name"] != ME), key=lambda h: h["score"])
        def sl(h):
            S = sorted([T[s["name"]] for s in h.get("storeResults", [])], key=lambda t: -t["op"])
            return S
        a, b = sl(us), sl(best)
        rec = dict(game=g["game"], gap=us["score"] - best["score"],
                   u1=a[0]["op"] if a else 0, u2=a[1]["op"] if len(a) > 1 else 0,
                   w1=b[0]["op"] if b else 0, w2=b[1]["op"] if len(b) > 1 else 0,
                   upaid=sum(t["price"] for t in a), wpaid=sum(t["price"] for t in b),
                   uz="/".join(str(t["zones"]) for t in a), wz="/".join(str(t["zones"]) for t in b),
                   ucomp="/".join(f'{t["comp"]}of{t["mates"]}' for t in a), wcomp="/".join(f'{t["comp"]}of{t["mates"]}' for t in b),
                   unowned=sum(1 for t in T.values() if t["winner"] is None))
        (W if us["rank"] == 1 else L).append(rec)
    name = Path(f).stem
    for lab, R in (("WIN", W), ("LOSS", L)):
        if not R: continue
        m = lambda k: st.mean(r[k] for r in R)
        print(f"{name:10s} {lab:4s} n={len(R):3d} u1 {m('u1'):9,.0f} u2 {m('u2'):9,.0f} | w1 {m('w1'):9,.0f} w2 {m('w2'):9,.0f} | upaid {m('upaid'):7,.0f} wpaid {m('wpaid'):7,.0f} gap {m('gap'):9,.0f} unowned {m('unowned'):.1f}")
    for r in L:
        print("   ", r)
