import json,sys,math,statistics as st
def pairs(d,room):
    B={(g['seed'],g['game']):g for g in map(json.loads,open(f'{d}/base-{room}-T500.jsonl'))}
    u=lambda x:[h for h in x['houses'] if h['name']=='spice-1'][0]['score']
    for g in map(json.loads,open(f'{d}/{room}-T500.jsonl')):
        yield u(g),u(B[(g['seed'],g['game'])])
room=sys.argv[1]; P=[p for d in sys.argv[2:] for p in pairs(d,room)]
us=[a for a,b in P]; bs=[b for a,b in P]; n=len(P)
tot=sum(us)/sum(bs)-1
# delta method: per-game d_i = us_i - (1+tot) b_i
dd=[a-(1+tot)*b for a,b in P]; se=st.stdev(dd)/math.sqrt(n)/st.mean(bs)
print(f"{room} n={n} total {tot*100:+.2f}% [{(tot-1.97*se)*100:+.2f}, {(tot+1.97*se)*100:+.2f}]")
