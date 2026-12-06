"""Card #160: auction detail of spice in a room (league --bid-log --out jsonl). usage: python3 -I auc.py sb.jsonl"""
import json,sys,statistics as st,collections
G=[json.loads(l) for l in open(sys.argv[1])]
z2=collections.defaultdict(list); ours=[]; cheap2=0; n2=0; zw=collections.Counter(); sp_bids=collections.Counter()
for g in G:
    us=[h for h in g['houses'] if h['strategy']=='spice'][0]['name']
    for i,r in enumerate(g['rounds'],1):
        mine=[b for b in r.get('log',[]) if b['h']==us]
        if r['zones']==2:
            n2+=1; z2[(i-1)//8].append(r.get('price',0))
            if 0<r.get('price',0)<50000: cheap2+=1
            zw[r.get('winner','').rsplit('-',1)[0] if r.get('winner','') else '-']+=1
        if r.get('winner','')==us:
            ours.append((i,r['zones'],r.get('price',0),r.get('second',0),min(b['left'] for b in mine if not b.get('code'))))
        if mine: sp_bids[(r['zones'], r.get('winner','')==us)]+=1
print('2-zone price by round octile (mean/median/n):', {k*8+1:(round(st.mean(v)),round(st.median(v)),len(v)) for k,v in sorted(z2.items())})
print(f'2-zone stores sold < 50k: {cheap2/len(G):.2f}/game of {n2/len(G):.1f}')
print('2-zone winners per game:', [(k,round(v/len(G),2)) for k,v in zw.most_common()])
o1=[o for o in ours if o[1]==1]; o2=[o for o in ours if o[1]==2]
for lbl,o in (('1-zone',o1),('2-zone',o2)):
    if o: print(f'spice won {lbl}: {len(o)/len(G):.2f}/game, round mean {st.mean(x[0] for x in o):.1f}, paid median {st.median(x[2] for x in o):,.0f}, second median {st.median(x[3] for x in o):,.0f}, overpay median {st.median(x[2]-x[3] for x in o):,.0f}, lead ms median {st.median(x[4] for x in o):.0f}')
print('rounds spice bid in (zones, won):', dict(sp_bids))
