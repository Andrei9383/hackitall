"""Per-team failure profile from one export dir: auction spend, cash after auction, early ramp, price path,
supply premium, cancel habit, zone share vs zone-mates. Usage: python3 -I rivals.py <export_dir>"""
import csv, sys, os, statistics as st
from collections import defaultdict

d = sys.argv[1]
db = os.path.join(d, "db")


def rd(p):
    with open(p, newline="") as f:
        return list(csv.DictReader(f))


teams = {r["ID"]: r["NAME"] for r in rd(f"{db}/teams.csv")}
stores = {r["ID"]: r for r in rd(f"{db}/stores.csv")}
owner = {sid: teams.get(r["OWNER_ID"], "-") for sid, r in stores.items()}
sup = {r["ID"]: int(r["PRICE_PER_UNIT"]) for r in rd(f"{db}/suppliers.csv")}
zs = defaultdict(list)
for r in rd(f"{db}/zone_stores.csv"):
    zs[r["ZONE_ID"]].append(r["STORE_ID"])
tbt = defaultdict(dict)
for r in rd(os.path.join(d, "teams_by_tick.csv")):
    tbt[r["team"]][int(r["tick"])] = r
# sales per store per tick
sold = defaultdict(lambda: defaultdict(int))
dem = defaultdict(lambda: defaultdict(int))
zsold = defaultdict(lambda: defaultdict(int))  # zone -> store -> units
for r in rd(f"{db}/sales.csv"):
    t = int(r["TICK"]); s = r["STORE_ID"]
    sold[s][t] += int(r["ITEMS_SOLD"]); dem[s][t] += int(r["ITEMS_DEMANDED"])
    zsold[r["ZONE_ID"]][s] += int(r["ITEMS_SOLD"])
prices = defaultdict(list)
for r in rd(f"{db}/price_changes.csv"):
    prices[r["STORE_ID"]].append((int(r["TICK"]), int(r["PRICE"])))
con = defaultdict(list)
for r in rd(f"{db}/contracts.csv"):
    con[teams.get(r["TEAM_ID"], r["TEAM_ID"])].append(r)

T = max(max(v) for v in tbt.values())


def price_at(s, t):
    p = None
    for tt, pp in sorted(prices[s]):
        if tt <= t:
            p = pp
    return p


bystore = defaultdict(list)
for sid, o in owner.items():
    bystore[o].append(sid)
rows = []
for tm in sorted(tbt, key=lambda x: -int(tbt[x][T]["score"])):
    b = tbt[tm]
    c1 = int(b.get(1, b[min(b)])["balance"])
    ss = bystore.get(tm, [])
    early = sum(sold[s][t] for s in ss for t in range(1, 21))
    edem = sum(dem[s][t] for s in ss for t in range(1, 21))
    late = sum(sold[s][t] for s in ss for t in range(T - 50, T + 1))
    ldem = sum(dem[s][t] for s in ss for t in range(T - 50, T + 1))
    pp = [price_at(s, t) for s in ss for t in (5, 50, 150, 300, T - 1, T) if price_at(s, t) is not None]
    cs = con[tm]
    prem = [int(r["OFFERED_PRICE"]) - sup[r["SUPPLIER_ID"]] for r in cs]
    durs = [int(r["DURATION_TICKS"]) for r in cs]
    canc = sum(1 for r in cs if r["STATUS"] == "CANCELLED")
    t0 = sum(int(r["QUANTITY_PER_TICK"]) for r in cs if r["SUBMITTED_TICK"] == "0")
    minbal = min(int(b[t]["balance"]) for t in b if t >= 1)
    rows.append((tm, int(b[T]["score"]), c1, minbal, early, edem, late, ldem, pp, prem, durs, canc, len(cs), t0))
print(f"T={T}")
print(f"{'team':22s} {'score':>8s} {'cash1':>6s} {'minbal':>6s} {'fill1-20':>8s} {'fillLast50':>10s} prices(t5,50,150,300,T-1,T per store) prem(med/max) dur(med) canc/n q@t0")
for tm, sc, c1, mb, e, ed, l, ld, pp, prem, durs, canc, n, t0 in rows:
    f1 = f"{e/ed*100:.0f}%" if ed else "-"
    f2 = f"{l/ld*100:.0f}%" if ld else "-"
    pm = f"{st.median(prem):.0f}/{max(prem)}" if prem else "-"
    du = f"{st.median(durs):.0f}" if durs else "-"
    print(f"{tm[:22]:22s} {sc:8d} {c1:6d} {mb:6d} {f1:>8s} {f2:>10s} {pp} {pm} {du} {canc}/{n} {t0}")
print("\nzone shares (units sold over game) per zone: store(owner) share")
for z in sorted(zs, key=int):
    tot = sum(zsold[z].values()) or 1
    parts = [f"{s}({owner.get(s,'-')[:10]}) {zsold[z][s]/tot*100:.0f}%" for s in sorted(zs[z], key=lambda s: -zsold[z][s])]
    print(f"z{z}: " + ", ".join(parts))
