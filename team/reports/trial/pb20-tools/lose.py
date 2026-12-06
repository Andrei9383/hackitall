"""Card #160: spice in a pb20 room, games it wins vs loses (league --out jsonl, lineup spice). usage: python3 -I lose.py s.jsonl"""
import json,sys,statistics as st,collections
G=[json.loads(l) for l in open(sys.argv[1])]
def mean(x): return st.mean(x) if x else float('nan')
rows=[]
r2=collections.defaultdict(list)   # 2-zone rounds: spice max bid / price
for g in G:
    hs=g['houses']; us=[h for h in hs if h['strategy']=='spice'][0]; name=us['name']
    win=min(hs,key=lambda h:h['rank'])
    rd={}
    for i,r in enumerate(g['rounds'],1):
        mine=[b['a'] for b in r.get('log',[]) if b['h']==name and not b.get('code')]
        rd[r['store']]=(i,r)
        if r['zones']==2:
            r2['n'].append(1); r2['bid'].append(1 if mine else 0)
            if mine: r2['ourmax'].append(max(mine)); r2['price'].append(r['price']); r2['won'].append(r['winner']==name)
            r2['allprice'].append(r['price'])
    def info(h):
        srs=h['storeResults']; t=h['telemetry']
        return dict(score=h['score'],rank=h['rank'],units=t['sold'],price=h['revenue']/max(1,t['sold']),
            z2=sum(s['zones']==2 for s in srs),cust=sum(s['customers'] for s in srs),paid=sum(s['paid'] for s in srs),
            rounds=[rd[s['name']][0] for s in srs if s['name'] in rd],ucost=(t['contractSpend']-t['refunds'])/max(1,t['sold']),strat=h['strategy'])
    u=info(us); w=info(win) if win is not us else None
    sec=sorted(hs,key=lambda h:h['rank'])[1] if win is us else None
    rows.append((u,w,info(sec) if sec else None))
def summ(lbl,us_):
    print(f"{lbl:28s} n={len(us_):3d} score {mean([u['score'] for u in us_]):,.0f} units {mean([u['units'] for u in us_]):,.0f} price {mean([u['price'] for u in us_]):.2f} ucost {mean([u['ucost'] for u in us_]):.2f} 2z/game {mean([u['z2'] for u in us_]):.2f} customers {mean([u['cust'] for u in us_]):.0f} paid {mean([u['paid'] for u in us_]):,.0f} buy round {mean([mean(u['rounds']) for u in us_ if u['rounds']]):.1f}")
W=[r[0] for r in rows if r[0]['rank']==1]; L=[r[0] for r in rows if r[0]['rank']>1]; LL=[r[0] for r in rows if r[0]['rank']>=6]
summ('spice, games it wins',W); summ('spice, games it loses',L); summ('spice, rank >= 6',LL)
summ('winner when spice loses',[r[1] for r in rows if r[1]]); summ('runner-up when spice wins',[r[2] for r in rows if r[2]])
print('spice by number of 2-zone stores: ', {k:(len(v), f"rank {mean(v):.2f}", f"P1 {sum(x==1 for x in v)/len(v):.0%}") for k,v in sorted(collections.defaultdict(list,{z:[u['rank'] for u,_,_ in rows if u['z2']==z] for z in (0,1,2)}).items()) if v})
print(f"2-zone rounds/game {len(r2['n'])/len(G):.1f}; spice bids in {mean(r2['bid']):.0%} of them; when it bids: its max {mean(r2['ourmax']):,.0f} (median {st.median(r2['ourmax']):,.0f}), price {mean(r2['price']):,.0f}, won {mean(r2['won']):.0%}; all 2-zone prices mean {mean(r2['allprice']):,.0f} median {st.median(r2['allprice']):,.0f}")
wc=collections.Counter(r[1]['strat'] for r in rows if r[1]); print('winners', wc.most_common())
# winners: how many 2z stores and price
print('winner 2z dist', collections.Counter(r[1]['z2'] for r in rows if r[1]))
