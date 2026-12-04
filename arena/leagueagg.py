"""Per-strategy table of a league JSONL file (go run ./cmd/league ... --out f.jsonl).

usage: python3 arena/leagueagg.py f.jsonl [strategy,strategy...]
Columns: score, rank (mean), vs_best (score / best other house in the game, mean), dnq%, stores, auction spend,
customers, revenue, units sold / willing, price, unit cost ((contract spend - refunds) / delivered), margin,
cancel penalty, expired in queue, stockout ticks, queued ticks, final rating. A second table lists the strategy
report counters that explain supply (cancels, refused cancels and signs, stockouts by cause).
"""
import collections
import json
import sys

f = sys.argv[1]
want = sys.argv[2].split(",") if len(sys.argv) > 2 else None
A = collections.defaultdict(lambda: collections.defaultdict(float))
R = collections.defaultdict(lambda: collections.defaultdict(float))
N = collections.Counter()
TEL = ["auctionSpend", "contractSpend", "refunds", "cancelPenalty", "expiredInQueue", "delivered", "overflow", "sold",
       "willing", "stockoutTicks", "queuedTicks", "finalRating", "rejected"]
REP = ["cancels", "cancel_refused", "sign_refused", "sign_nofunds", "contracts_signed", "pen_est", "pen_known",
       "so_start", "so_queued", "so_lastcancel", "so_end", "so_other", "queued_ticks_t0", "offer_escalations",
       "cancel_queued", "cancel_last", "guard_kept"]
for line in open(f):
    g = json.loads(line)
    houses = g["houses"]
    for h in houses:
        s = h["strategy"]
        if want and s not in want:
            continue
        t = h.get("telemetry", {})
        N[s] += 1
        a = A[s]
        a["score"] += h["score"]
        a["rev"] += h["revenue"]
        a["cust"] += h.get("customers", 0)
        a["stores"] += h["stores"]
        a["rank"] += h.get("rank", 0)
        best = max([o["score"] for o in houses if o is not h] or [1])
        a["vsb"] += h["score"] / best if best > 0 else 0
        a["dnq"] += 1 if h["stores"] == 0 else 0
        for k in TEL:
            a[k] += t.get(k, 0)
        rep = h.get("report") or {}
        if rep:
            R[s]["n"] += 1
            for k in REP:
                R[s][k] += rep.get(k, 0)

print(f"{'strategy':20s} {'n':>4s} {'score':>8s} {'rank':>5s} {'vsbest':>6s} {'dnq%':>5s} {'st':>4s} {'auc':>6s} "
      f"{'cust':>5s} {'rev':>8s} {'sold':>7s} {'will':>7s} {'price':>6s} {'ucost':>6s} {'margin':>7s} {'pen':>7s} "
      f"{'expQ':>6s} {'so_t':>5s} {'q_t':>5s} {'rat':>4s}")
for s in sorted(N, key=lambda s: -A[s]["score"] / N[s]):
    a = A[s]
    n = N[s]
    price = a["rev"] / max(1, a["sold"])
    uc = (a["contractSpend"] - a["refunds"]) / max(1, a["delivered"])
    print(f"{s:20s} {n:4d} {a['score']/n:8.0f} {a['rank']/n:5.2f} {a['vsb']/n:6.3f} {100*a['dnq']/n:5.1f} "
          f"{a['stores']/n:4.2f} {a['auctionSpend']/n:6.0f} {a['cust']/n:5.0f} {a['rev']/n:8.0f} {a['sold']/n:7.0f} "
          f"{a['willing']/n:7.0f} {price:6.2f} {uc:6.2f} {(price-uc)*a['sold']/n:7.0f} {a['cancelPenalty']/n:7.0f} "
          f"{a['expiredInQueue']/n:6.0f} {a['stockoutTicks']/n:5.1f} {a['queuedTicks']/n:5.0f} {a['finalRating']/n:4.2f}")

if R:
    print()
    print("report counters per house (strategies with a report):")
    print(f"{'strategy':20s} " + " ".join(f"{k[:9]:>9s}" for k in REP))
    for s in sorted(R, key=lambda s: -A[s]["score"] / N[s]):
        r = R[s]
        n = max(1, r["n"])
        if not any(r[k] for k in REP):
            continue
        print(f"{s:20s} " + " ".join(f"{r[k]/n:9.1f}" for k in REP))

# Auction by decile of the sale (card #19): for each strategy, the share of its wins, the mean price paid and the
# mean zones of the stores it won, per tenth of the auction's rounds; then who wins the multi-zone stores.
D=collections.defaultdict(lambda: [collections.Counter(), collections.defaultdict(float), collections.defaultdict(float)])
Z=collections.defaultdict(collections.Counter); ZP=collections.defaultdict(float)
for line in open(f):
    g=json.loads(line); rounds=g.get("rounds") or []
    for i,r in enumerate(rounds):
        w=(r.get("winner") or "").rsplit("-",1)[0] or "(unsold)"
        z=min(3,r.get("zones",1)); Z[z][w]+=1; ZP[(z,w)]+=r.get("price",0)
        if w=="(unsold)" or (want and w not in want): continue
        d=min(9,i*10//max(1,len(rounds))); D[w][0][d]+=1; D[w][1][d]+=r.get("price",0); D[w][2][d]+=r.get("zones",1)
print("\nwins by auction decile: share% @ mean price / mean zones")
for s in sorted(D,key=lambda s:-A[s]["score"]/max(1,N[s])):
    c,p,z=D[s]; tot=sum(c.values()) or 1
    print(f"{s:20s}", " ".join(f"{100*c[d]/tot:3.0f}%@{p[d]/max(1,c[d])/1000:4.1f}k/{z[d]/max(1,c[d]):.1f}" for d in range(10)))
print("\nstores by zones served: winner:count@mean price")
for z in sorted(Z):
    n=sum(Z[z].values())
    print(f"zones={z} n={n}:", ", ".join(f"{w}:{c}@{ZP[(z,w)]/c/1000:.0f}k" for w,c in Z[z].most_common(8)))
