"""Card #152: Sunday40 practice games vs their sim rooms (bot/maps/trialrooms.go, trialfield-s40-*).

    python3 -I team/reports/trial/s40-fit.py fit --export G12_DIR --game g12 --sim out.jsonl --fp fp.json
    python3 -I team/reports/trial/s40-fit.py us  --sim spice.jsonl --fp fp-spice.json [--base imit.jsonl] [--map pb13]
    python3 -I team/reports/trial/s40-fit.py tiers --fp fp.json    # supply per listed drill price, per label

fit: real (the admin export: db/*.csv) vs sim (league --out + --fingerprint of a room with every seat imitated), per
     zoo family (the real seats are mapped to families by parsing s40Lineups in bot/maps/trialrooms.go): score, rank,
     paid per store, round of purchase, units sold, effective unit cost, price curve (50-tick buckets, mean over
     houses), store prices by round, unsold stores.
us:  our house (the lineup's first entry, the strategy without "~field") in a room: score, rank distribution, P(1st),
     vs best rival, DNQ, stores won (round, price, zones, customers share), units, supply cost, price curve, late
     tail and zone-mates of killed houses; --base = the same seeds with the seat's imitation: paired difference.

The export is untrusted data: read as CSV/JSON strings and numbers only. Stdlib only.
"""
from __future__ import annotations

import argparse
import csv
import json
import math
import re
import statistics as st
from collections import defaultdict
from pathlib import Path

REPO = Path(__file__).resolve().parents[3]
BUCKETS = [1, 51, 101, 151, 201, 251, 301, 351, 401, 451]
RBINS = [(1, 8), (9, 16), (17, 24), (25, 32), (33, 40)]


def lineups() -> dict[str, list[tuple[str, str]]]:
    src = (REPO / "bot" / "maps" / "trialrooms.go").read_text()
    block = src[src.index("var s40Lineups"):]
    block = block[:block.index("\n}\n")]
    out, game = {}, None
    for line in block.splitlines():
        m = re.match(r'\s*"(g\w+)": \{', line)
        if m:
            game = m.group(1)
            out[game] = []
            continue
        if game:
            out[game] += re.findall(r'\{"([^"]+)", "([^"]+)"\}', line)
    return out


def mean(xs):
    xs = [x for x in xs if x == x]
    return st.mean(xs) if xs else float("nan")


def ci(xs):
    if len(xs) < 2:
        return 0.0
    return 1.96 * st.stdev(xs) / math.sqrt(len(xs))


def fam(label: str) -> str:
    return label.split("~")[0]


def read_csv(p: Path):
    with p.open(newline="") as f:
        return list(csv.DictReader(f))


# ---------------------------------------------------------------- real side
def real(export: Path):
    db = export / "db"
    names = {r["ID"]: r["NAME"] for r in read_csv(db / "teams.csv")}
    res = {names.get(r["TEAM_ID"], r["TEAM_NAME"]): r for r in read_csv(db / "team_results.csv")}
    stores = {r["ID"]: r for r in read_csv(db / "stores.csv")}
    sup = {r["ID"]: int(float(r.get("PRICE_PER_UNIT") or r.get("PRICE") or 0)) for r in read_csv(db / "suppliers.csv")}
    rounds = sorted(read_csv(db / "auction_rounds.csv"), key=lambda r: r["START_TIME"])
    houses = {n: {"score": int(float(r["FINAL_SCORE"])), "balance": int(float(r["BALANCE"])),
                  "revenue": int(float(r["TOTAL_REVENUE"])), "inv": int(float(r["INVENTORY_VALUE"] or 0)),
                  "refund": int(float(r["CONTRACT_REFUND_VALUE"] or 0)), "paid": 0, "stores": [], "sold": 0,
                  "bk_rev": [0] * 10, "bk_n": [0] * 10, "q18": 0, "qall": 0} for n, r in res.items()}
    rnd = []
    for i, r in enumerate(rounds, 1):
        w = names.get(r["WINNER_TEAM_ID"] or "", "")
        price = int(float(r["WINNING_BID"] or 0)) if w else 0
        rnd.append((i, stores[r["STORE_ID"]]["NAME"], w, price))
        if w in houses:
            houses[w]["paid"] += price
            houses[w]["stores"].append((i, price))
    owner = {sid: names.get(s["OWNER_ID"] or "", "") for sid, s in stores.items()}
    fine = defaultdict(lambda: [0, 0])
    for s in read_csv(db / "sales.csv"):
        n, rev, t = int(s["ITEMS_SOLD"]), int(float(s["REVENUE"])), int(s["TICK"])
        h = houses.get(owner.get(s["STORE_ID"], ""))
        if not h or n == 0:
            continue
        h["sold"] += n
        b = min((t - 1) // 50, 9)
        h["bk_rev"][b] += rev
        h["bk_n"][b] += n
        fb = 0 if t <= 5 else 1 if t <= 25 else 2 if t <= 50 else 3 + min((t - 51) // 50, 8)
        fine[fb][0] += rev
        fine[fb][1] += n
    for c in read_csv(db / "contracts.csv"):
        h = houses.get(names.get(c["TEAM_ID"], ""))
        if not h:
            continue
        st_, end = int(c["START_TICK"] or 0), int(c["END_TICK"] or 0)
        if c["CANCELLED_TICK"]:
            end = min(end, int(c["CANCELLED_TICK"]))
        d = max(0, end - st_ + 1) if st_ else 0
        q = int(c["QUANTITY_PER_TICK"]) * d
        h["qall"] += q
        if sup.get(c["SUPPLIER_ID"]) == min(sup.values()):
            h["q18"] += q
    for h in houses.values():
        net_contract = 100_000 - h["paid"] + h["revenue"] - h["balance"]
        h["ucost"] = (net_contract - h["refund"] - h["inv"]) / h["sold"] if h["sold"] else float("nan")
        h["share18"] = h["q18"] / h["qall"] if h["qall"] else float("nan")
        h["bk"] = [h["bk_rev"][i] / h["bk_n"][i] if h["bk_n"][i] else None for i in range(10)]
    ranked = sorted(houses, key=lambda n: -houses[n]["score"])
    for i, n in enumerate(ranked, 1):
        houses[n]["rank"] = i
    return houses, rnd, {k: v[0] / v[1] for k, v in sorted(fine.items()) if v[1]}


# ---------------------------------------------------------------- sim side
def load(path):
    return [json.loads(l) for l in open(path) if l.strip()]


def fp_houses(fp_path):
    d = json.load(open(fp_path))
    return {g["game"]: {h["house"]: h for h in g["houses"]} for g in d["games"]}


def ucost(h):
    t = h["telemetry"]
    return (t["contractSpend"] - t["refunds"] - h["refundValue"] - h["stockValue"]) / t["sold"] if t["sold"] else float("nan")


def fit(a):
    houses, rnd, fine = real(Path(a.export))
    ls = lineups()
    seats = ls[a.game] if a.game in ls else [(r, s.replace("killed-", "")) for r, s in ls[a.game.replace("-alive", "")]]
    real_fam = defaultdict(list)
    for real_name, strat in seats:
        real_fam[strat].append(real_name)
    games = load(a.sim)
    fps = fp_houses(a.fp) if a.fp else {}
    sim = defaultdict(lambda: defaultdict(list))
    sim_bk = [[] for _ in range(10)]
    sim_rbins = [[[], 0] for _ in RBINS]
    for g in games:
        strat_of = {h["name"]: fam(h["strategy"]) for h in g["houses"]}
        bought = defaultdict(list)
        for i, r in enumerate(g["rounds"], 1):
            if r.get("winner"):
                bought[r["winner"]].append((i, r["price"]))
            for k, (lo, hi) in enumerate(RBINS):
                if lo <= i <= hi:
                    if r.get("winner"):
                        sim_rbins[k][0].append(r["price"])
                    else:
                        sim_rbins[k][1] += 1
        fh = fps.get(g["game"], {})
        for h in g["houses"]:
            f = strat_of[h["name"]]
            s = sim[f]
            s["score"].append(h["score"])
            s["rank"].append(h["rank"])
            s["sold"].append(h["telemetry"]["sold"])
            s["ucost"].append(ucost(h))
            dv = h["telemetry"]["delivered"] + h["telemetry"]["overflow"]
            if dv:
                s["dprice"].append(h["telemetry"]["deliveryValue"] / dv)
            for i, p in bought[h["name"]]:
                s["paid"].append(p)
                s["round"].append(i)
            b = fh.get(h["name"], {}).get("pricing", {}).get("realized_price_buckets") or []
            for i, v in enumerate(b):
                if v is not None:
                    s.setdefault("bk%d" % i, []).append(v)
                    sim_bk[i].append(v)
    print(f"# {a.game}: real export vs sim ({len(games)} games)\n")
    print("| family (real seats) | real score | sim score ± 95 % | sim/real | real rank | sim rank | paid/store real / sim | buy round real / sim | units real / sim | unit cost real / sim | 18-drill share real |")
    print("|---|---|---|---|---|---|---|---|---|---|---|")
    rows = []
    for f, rs in real_fam.items():
        rh = [houses[n] for n in rs if n in houses]
        rscore = st.mean(h["score"] for h in rh)
        rpaid = [p for h in rh for _, p in h["stores"]]
        rrnd = [i for h in rh for i, _ in h["stores"]]
        s = sim[f]
        rows.append((rscore, f"| {f} ({', '.join(rs)}) | {rscore/1e6:.2f}M | {st.mean(s['score'])/1e6:.2f}M ± {ci(s['score'])/1e6:.2f} | "
                     f"{st.mean(s['score'])/rscore:.2f} | {st.mean(h['rank'] for h in rh):.1f} | {st.mean(s['rank']):.1f} | "
                     f"{st.mean(rpaid) if rpaid else 0:,.0f} / {st.mean(s['paid']) if s['paid'] else 0:,.0f} | "
                     f"{st.mean(rrnd) if rrnd else 0:.0f} / {st.mean(s['round']) if s['round'] else 0:.0f} | "
                     f"{st.mean(h['sold'] for h in rh)/1e3:.0f}k / {st.mean(s['sold'])/1e3:.0f}k | "
                     f"{st.mean(h['ucost'] for h in rh):.2f} / {mean(s['ucost']):.2f} | "
                     f"{st.mean(h['share18'] for h in rh):.2f} |"))
    for _, r in sorted(rows, key=lambda x: -x[0]):
        print(r)
    rs_ = [st.mean(houses[n]["score"] for n in rs) for f, rs in real_fam.items()]
    ss_ = [st.mean(sim[f]["score"]) for f in real_fam]
    print(f"\nSpearman of family scores: {spearman(rs_, ss_):.2f}\n")
    print("Realised price per 50 ticks (mean over houses that sold):\n")
    print("| ticks | " + " | ".join(f"{b}-{b+49}" for b in BUCKETS) + " |")
    print("|---|" + "---|" * 10)
    rb = [[h["bk"][i] for h in houses.values() if h["bk"][i] is not None] for i in range(10)]
    print("| real | " + " | ".join(f"{st.mean(x):.1f}" if x else "-" for x in rb) + " |")
    print("| sim | " + " | ".join(f"{st.mean(x):.1f}" if x else "-" for x in sim_bk) + " |")
    print("\nReal field curve, sales-weighted (t1-5, 6-25, 26-50, then per 50): " +
          ", ".join(f"{v:.1f}" for v in fine.values()) + "\n")
    print("Store prices by round (mean winning bid; unsold per game):\n")
    print("| rounds | real mean | real unsold | sim mean | sim unsold/game |")
    print("|---|---|---|---|---|")
    for k, (lo, hi) in enumerate(RBINS):
        rp = [p for i, _, w, p in rnd if lo <= i <= hi and w]
        ru = sum(1 for i, _, w, _ in rnd if lo <= i <= hi and not w)
        sp, su = sim_rbins[k]
        print(f"| {lo}-{hi} | {st.mean(rp) if rp else 0:,.0f} | {ru} | {st.mean(sp) if sp else 0:,.0f} | {su/len(games):.2f} |")


def spearman(a, b):
    def rk(x):
        o = sorted(range(len(x)), key=lambda i: x[i])
        r = [0] * len(x)
        for k, i in enumerate(o):
            r[i] = k
        return r
    ra, rb = rk(a), rk(b)
    n = len(a)
    return 1 - 6 * sum((x - y) ** 2 for x, y in zip(ra, rb)) / (n * (n * n - 1))


# ---------------------------------------------------------------- us
def us_house(g):
    hs = [h for h in g["houses"] if "~" not in h["strategy"]]
    first = g["replay"].split("--lineup=")[1].split()[0].split("@")[0].split(":")[0]
    return next(h for h in hs if h["strategy"] == first)


def zones_of(map_path):
    m = json.load(open(map_path))
    z = defaultdict(set)
    pop = {}
    for zone in m["zones"]:
        for s in zone["stores"]:
            z[s].add(zone["name"])
        pop[zone["name"]] = (zone["population"], len(zone["stores"]))
    share = {s: sum(pop[zz][0] / pop[zz][1] for zz in zs) for s, zs in z.items()}
    return z, share


def us(a):
    games = load(a.sim)
    base = {g["seed"]: g for g in load(a.base)} if a.base else {}
    fps = fp_houses(a.fp) if a.fp else {}
    zmap, share = zones_of(REPO / "bot" / "maps" / "trial" / (a.map + ".json"))
    top_share = sorted(share.values())[-3]
    sc, ranks, vsb, dnq, win, dbest = [], [], [], 0, 0, []
    paid, rnds, zs, sh, sold, uc, dp, qt, exq, ovf = [], [], [], [], [], [], [], [], [], []
    winners_when_lost = defaultdict(int)
    late_top = [0, 0, 0]  # top-3-share stores sold in rounds >= 30: count, won by us, unsold
    late_us_top3_avail = 0
    o07 = [0, 0, 0]  # Outpost 34 late: count, us, price sum
    nb_kill, nb_all = 0, 0
    bk = [[] for _ in range(10)]
    diffs = []
    for g in games:
        u = us_house(g)
        sc.append(u["score"])
        ranks.append(u["rank"])
        best = max(h["score"] for h in g["houses"] if h is not u)
        vsb.append(u["score"] / best if best else 0)
        dbest.append(u["score"] - best)
        if u["stores"] == 0:
            dnq += 1
        if u["rank"] == 1:
            win += 1
        else:
            w = min(g["houses"], key=lambda h: h["rank"])
            winners_when_lost[fam(w["strategy"])] += 1
        t = u["telemetry"]
        sold.append(t["sold"])
        uc.append(ucost(u))
        if t["delivered"] + t["overflow"]:
            dp.append(t["deliveryValue"] / (t["delivered"] + t["overflow"]))
        qt.append(t["queuedTicks"])
        exq.append(t["expiredInQueue"])
        ovf.append(t["overflow"])
        killed_stores = set()
        for h in g["houses"]:
            if h["strategy"].startswith("killed-"):
                killed_stores |= {s["name"] for s in h.get("storeResults") or []}
        for i, r in enumerate(g["rounds"], 1):
            if r.get("winner") == u["name"]:
                paid.append(r["price"])
                rnds.append(i)
                zs.append(r["zones"])
                sh.append(share[r["store"]])
                mates = {s for zz in zmap[r["store"]] for s in zmap if zz in zmap[s] and s != r["store"]}
                nb_all += 1
                if mates & killed_stores:
                    nb_kill += 1
            if i >= 30 and share[r["store"]] >= top_share:
                late_top[0] += 1
                if r.get("winner") == u["name"]:
                    late_top[1] += 1
                if not r.get("winner"):
                    late_top[2] += 1
        b = fps.get(g["game"], {}).get(u["name"], {}).get("pricing", {}).get("realized_price_buckets") or []
        for i, v in enumerate(b):
            if v is not None:
                bk[i].append(v)
        if g["seed"] in base:
            diffs.append(u["score"] - us_house(base[g["seed"]])["score"])
    n = len(games)
    print(f"games {n}: score {st.mean(sc):,.0f} ± {ci(sc):,.0f}; rank mean {st.mean(ranks):.2f}, median {st.median(ranks)}; "
          f"P(1st) {win/n:.1%}; top-3 {sum(r <= 3 for r in ranks)/n:.1%}; DNQ {dnq}; vs best rival {st.mean(vsb):.3f} ± {ci(vsb):.3f}, us - best rival {st.mean(dbest):+,.0f} ± {ci(dbest):,.0f}")
    hist = defaultdict(int)
    for r in ranks:
        hist[r] += 1
    print("rank histogram: " + " ".join(f"{k}:{hist[k]}" for k in sorted(hist)))
    print("winners of the games we lose: " + ", ".join(f"{k} {v}" for k, v in sorted(winners_when_lost.items(), key=lambda x: -x[1])))
    print(f"stores: {len(paid)/n:.2f}/game, paid {st.mean(paid):,.0f} (median {st.median(paid):,.0f}), buy round mean {st.mean(rnds):.1f} "
          f"(share bought in rounds >= 30: {sum(r >= 30 for r in rnds)/len(rnds):.0%}), 2-zone {sum(z == 2 for z in zs)/len(zs):.0%}, "
          f"customer share {st.mean(sh):.0f} (map mean {st.mean(share.values()):.0f})")
    print(f"units sold {st.mean(sold):,.0f}; effective unit cost {mean(uc):.2f}; contract price per delivered unit "
          f"{st.mean(dp):.2f} (≈ 18-drill share {(21 - st.mean(dp)) / 3:.0%} if only 18/21 drills); queued contract-ticks {st.mean(qt):.1f}; "
          f"expired in queue {st.mean(exq):,.0f}; overflow {st.mean(ovf):,.0f}")
    print(f"late top-3 stores (customer share >= {top_share:.0f}, round >= 30): {late_top[0]/n:.2f}/game, won by us {late_top[1]/max(1,late_top[0]):.0%}, unsold {late_top[2]/max(1,late_top[0]):.0%}")
    if nb_all:
        print(f"our stores sharing a zone with a killed house's store: {nb_kill/nb_all:.0%}")
    print("our realised price per 50 ticks: " + ", ".join(f"{st.mean(x):.1f}" if x else "-" for x in bk))
    if diffs:
        m = st.mean(diffs)
        bs = st.mean(us_house(base[g['seed']])['score'] for g in games if g['seed'] in base)
        print(f"paired vs the seat's imitation ({len(diffs)} games): {m:+,.0f} ± {ci(diffs):,.0f} ({m/bs:+.1%} ± {ci(diffs)/bs:.1%}); imitation mean {bs:,.0f}")


def tiers(fp_path):
    """Per label: contracts per listed drill price from the fingerprint's supply.by_listed (league @ card #152)."""
    d = json.load(open(fp_path))
    agg = defaultdict(lambda: defaultdict(lambda: {"n": 0, "units": 0, "next": [0, 0, 0], "later": [0, 0, 0], "never": [0, 0, 0], "qty": [], "prem": []}))
    houses = defaultdict(int)
    for g in d["games"]:
        for h in g["houses"]:
            lab = fam(h["label"]) if h["label"] != "spice" else "spice"
            houses[lab] += 1
            for k, t in (h["supply"].get("by_listed") or {}).items():
                a = agg[lab][k]
                a["n"] += t["n"]
                a["units"] += t["units"]
                for key, src in (("next", "next_by_size"), ("later", "later_by_size"), ("never", "never_by_size")):
                    a[key] = [x + y for x, y in zip(a[key], t[src])]
                if t["qty_med"] is not None:
                    a["qty"].append(t["qty_med"])
                    a["prem"].append(t["prem_med"])
    print("| label | listed | contracts/house | units share | qty med | offer - list med | next tick (<=20 / 21-60 / >60) | later | never |")
    print("|---|---|---|---|---|---|---|---|---|")
    for lab, ks in sorted(agg.items()):
        tot = sum(a["units"] for a in ks.values()) or 1
        for k, a in sorted(ks.items(), key=lambda x: int(x[0])):
            print(f"| {lab} | {k} | {a['n']/houses[lab]:.0f} | {a['units']/tot:.0%} | {st.median(a['qty']) if a['qty'] else 0:.0f} | "
                  f"{st.median(a['prem']) if a['prem'] else 0:.0f} | {'/'.join(map(str, a['next']))} | {'/'.join(map(str, a['later']))} | {'/'.join(map(str, a['never']))} |")


def main():
    ap = argparse.ArgumentParser()
    sp = ap.add_subparsers(dest="cmd", required=True)
    f = sp.add_parser("fit")
    f.add_argument("--export", required=True)
    f.add_argument("--game", required=True)
    f.add_argument("--sim", required=True)
    f.add_argument("--fp")
    u = sp.add_parser("us")
    u.add_argument("--sim", required=True)
    u.add_argument("--fp")
    u.add_argument("--base")
    u.add_argument("--map", default="s40", help="bot/maps/trial/<map>.json")
    t = sp.add_parser("tiers")
    t.add_argument("--fp", required=True)
    a = ap.parse_args()
    {"fit": fit, "us": us, "tiers": lambda a: tiers(a.fp)}[a.cmd](a)


if __name__ == "__main__":
    main()
