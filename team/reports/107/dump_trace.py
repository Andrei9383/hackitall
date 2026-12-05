"""Card #107 step 1: follow one of spice's stores tick by tick in a traced league game (league --only N --trace).

    python3 team/reports/107/dump_trace.py GAME.jsonl [--house spice-1] [--store NAME] [--from 0] [--to 500] [--every 1]

For each of the house's stores (or --store): per tick, the zone's sales-weighted average price (each zone of the store),
our price, units sold / willing, the price term of our rating change, our rating and stock, and, for every other store
in those zones, its strategy, price and units sold. The game's cheapest listed drill price (minPrice, the value of a
unit left on the shelf) and the reservation price head the table. Stdlib only.
"""
from __future__ import annotations

import argparse
import json


def main() -> int:
    ap = argparse.ArgumentParser()
    ap.add_argument("path")
    ap.add_argument("--house", default="spice-1")
    ap.add_argument("--store", default="")
    ap.add_argument("--from", dest="t0", type=int, default=0)
    ap.add_argument("--to", dest="t1", type=int, default=10 ** 9)
    ap.add_argument("--every", type=int, default=1)
    ap.add_argument("--summary", action="store_true", help="only the per-phase summary lines")
    a = ap.parse_args()
    g = json.loads(open(a.path).readline())
    names = [s["name"] for s in g["mapDef"]["stores"]]
    zones = g["mapDef"]["zones"]
    houses = g["houses"]
    hidx = [i for i, h in enumerate(houses) if h["name"] == a.house][0]
    tr = g["trace"]
    last = tr[-1]
    print(f"game {g['game']} map {g['map']} seed {g['seed']}  wholesale {g['wholesale']:.1f} minPrice {g['minPrice']} "
          f"reservation {g['reservation']:.1f}  {a.house}: score {houses[hidx]['score']:,} rank {houses[hidx]['rank']}")
    for si, o in enumerate(last["owner"]):
        if o != hidx or (a.store and names[si] != a.store):
            continue
        zs = [zi for zi, z in enumerate(zones) if names[si] in z["stores"]]
        others = sorted({names.index(n) for zi in zs for n in zones[zi]["stores"]} - {si})
        print(f"\n== {names[si]} (zones {', '.join(zones[zi]['name'] + ' pop ' + str(zones[zi]['population']) for zi in zs)})")
        for j in others:
            oj = last["owner"][j]
            print(f"   rival store {names[j]}: {houses[oj]['name'] if oj >= 0 else '-'}")
        hdr = "tick " + " ".join(f"avg{k}" for k in range(len(zs))) + "  price sold/will  pdelta  rating  stock | " + \
            " | ".join(f"{names[j][:14]} p/sold" for j in others)
        if not a.summary:
            print(hdr)
        prev = None
        for k, t in enumerate(tr):
            tick = t["tick"]
            if tick < a.t0 or tick > a.t1:
                prev = t
                continue
            if (tick - a.t0) % a.every == 0 and not a.summary:
                avgs = " ".join(f"{t['zoneAvg'][zi]:6.1f}" for zi in zs)
                dr = t["rating"][si] - (prev["rating"][si] if prev else 3.0)
                oth = " | ".join(f"{t['price'][j]:>6}/{t['sold'][j]:<4}" for j in others)
                print(f"{tick:4d} {avgs}  {t['price'][si]:>6} {t['sold'][si]:>4}/{t['willing'][si]:<4} {t['priceDelta'][si]:+7.3f} "
                      f"{t['rating'][si]:5.2f}({dr:+.3f}) {t['stock'][si] if 'stock' in t and len(t['stock']) > si else '':>5} | {oth}")
            prev = t
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
