import json,sys,collections
f=sys.argv[1]; want=sys.argv[2].split(",") if len(sys.argv)>2 else None
A=collections.defaultdict(lambda: collections.defaultdict(float)); N=collections.Counter()
for line in open(f):
    g=json.loads(line)
    for h in g["houses"]:
        s=h["strategy"]
        if want and s not in want: continue
        t=h.get("telemetry",{})
        N[s]+=1
        a=A[s]
        a["score"]+=h["score"]; a["rev"]+=h["revenue"]; a["cust"]+=h.get("customers",0); a["stores"]+=h["stores"]
        a["dnq"]+= 1 if h["stores"]==0 else 0
        for k in ["auctionSpend","contractSpend","refunds","cancelPenalty","expiredInQueue","delivered","overflow","sold","willing","stockoutTicks","queuedTicks","finalRating"]:
            a[k]+=t.get(k,0)
print(f"{'strategy':20s} {'n':>4s} {'score':>8s} {'dnq%':>5s} {'st':>4s} {'auc':>6s} {'cust':>5s} {'rev':>8s} {'sold':>7s} {'will':>7s} {'price':>6s} {'ucost':>6s} {'margin':>7s} {'pen':>7s} {'expQ':>6s} {'so_t':>5s} {'q_t':>5s} {'rat':>4s}")
for s in sorted(N,key=lambda s:-A[s]["score"]/N[s]):
    a=A[s]; n=N[s]
    price=a["rev"]/max(1,a["sold"]); uc=(a["contractSpend"]-a["refunds"])/max(1,a["delivered"])
    print(f"{s:20s} {n:4d} {a['score']/n:8.0f} {100*a['dnq']/n:5.1f} {a['stores']/n:4.2f} {a['auctionSpend']/n:6.0f} {a['cust']/n:5.0f} {a['rev']/n:8.0f} {a['sold']/n:7.0f} {a['willing']/n:7.0f} {price:6.2f} {uc:6.2f} {(price-uc)*a['sold']/n:7.0f} {a['cancelPenalty']/n:7.0f} {a['expiredInQueue']/n:6.0f} {a['stockoutTicks']/n:5.1f} {a['queuedTicks']/n:5.0f} {a['finalRating']/n:4.2f}")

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
