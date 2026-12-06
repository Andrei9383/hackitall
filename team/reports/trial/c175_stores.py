"""Store-level view: for each game, every store's round, price, winner, pool/tick, op profit, competition."""
import json, sys, statistics as st
from pathlib import Path
from collections import defaultdict
sys.path.insert(0, str(Path(__file__).resolve().parent))
from pathlib import Path
base = Path(__file__).resolve().parents[3] / "bot" / "maps"
_maps = {}
def load_map(name):
    if name not in _maps:
        for c in [base / "trial" / (name.removeprefix("trial-") + ".json"), base / "suite" / (name + ".json")]:
            if c.exists():
                _maps[name] = json.load(open(c)); break
        else:
            _maps[name] = None
    return _maps[name]
ME = "vortex-1"
def games(f):
    for line in open(f):
        yield json.loads(line)
def store_table(g):
    md = g.get("mapDef") or load_map(g["map"]) or {"zones": []}
    zones = {z["name"]: z for z in md["zones"]}
    szones = defaultdict(list)
    for z in md["zones"]:
        for s in z["stores"]:
            szones[s].append(z["name"])
    owner, res = {}, {}
    for h in g["houses"]:
        for s in h.get("storeResults", []):
            owner[s["name"]] = h["name"]; res[s["name"]] = (h, s)
    T = {}
    for i, r in enumerate(g["rounds"]):
        name = r["store"]
        h, s = res.get(name, (None, None))
        comp = 0  # owned zone-mates
        mates = 0
        pop = 0
        if not szones[name]:
            mates = comp = -1
        for z in szones[name]:
            pop += zones[z]["population"]
            for o in zones[z]["stores"]:
                if o != name:
                    mates += 1
                    if o in owner: comp += 1
        mybid = max([b["a"] for b in r.get("log", []) if b["h"] == ME] or [0])
        T[name] = dict(round=i, zones=len(szones[name]), pop=pop, mates=mates, comp=comp, price=r["price"], winner=r.get("winner"),
                       pool=(s["pool"] / g["ticks"]) if s else 0, op=(s["profit"] + s["paid"]) if s else 0,
                       profit=s["profit"] if s else 0, mybid=mybid, bids=r["bids"], second=r.get("second", 0))
    return T
if __name__ == "__main__":
    f, gid = sys.argv[1], int(sys.argv[2])
    for g in games(f):
        if g["game"] != gid: continue
        T = store_table(g)
        us = next(h for h in g["houses"] if h["name"] == ME)
        best = max((h for h in g["houses"] if h["name"] != ME), key=lambda h: h["score"])
        print(f"game {gid} us {us['score']:,} rank {us['rank']}  best {best['name']} {best['score']:,}")
        print("rnd store            z  pop mates comp   price     winner                       pool/t    op_profit  mybid  bids")
        for name, t in sorted(T.items(), key=lambda kv: kv[1]["round"]):
            tag = "<<US" if t["winner"] == ME else ("<<W" if t["winner"] == best["name"] else "")
            print(f"{t['round']:3d} {name:16s} {t['zones']} {t['pop']:5d} {t['mates']:3d} {t['comp']:3d} {t['price']:8d}  {str(t['winner'])[:28]:28s} {t['pool']:7.0f} {t['op']:10,} {t['mybid']:7d} {t['bids']:3d} {tag}")
