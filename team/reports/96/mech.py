"""Card #96: pair every flagged round of a gauntlet A/B (bid log on) with the same round of the baseline game.

    python3 team/reports/96/mech.py ROOM      (run inside the gauntlet --out dir: ROOM-T500.jsonl + base-ROOM-T500.jsonl)
"""
import json,sys,collections
room=sys.argv[1]
V=[json.loads(l) for l in open(f'{room}-T500.jsonl')]
B=[json.loads(l) for l in open(f'base-{room}-T500.jsonl')]
B={(g['seed'],g['game']):g for g in B}
agg=collections.Counter(); n=0
for g in V:
    b=B[(g['seed'],g['game'])]; n+=1
    us=lambda x:[h for h in x['houses'] if h['name']=='spice-1'][0]
    dv=us(g)['score']-us(b)['score']
    for i,r in enumerate(g['rounds']):
        fl=[e for e in r.get('log',[]) if e['h']=='spice-1' and not e.get('code') and e['left']>5000]
        if not fl: continue
        rb=b['rounds'][i] if i<len(b['rounds']) else None
        same = rb and rb['store']==r['store']
        agg['flagged']+=1
        agg['won_v']+= r['winner']=='spice-1'
        if same:
            agg['won_b']+= rb['winner']=='spice-1'
            agg['price_v']+=r['price']; agg['price_b']+=rb['price']
            if r['winner']!='spice-1' and rb['winner']!='spice-1': agg['both_lost']+=1; agg['rival_extra']+=r['price']-rb['price']
            if r['winner']=='spice-1' and rb['winner']=='spice-1': agg['both_won']+=1; agg['our_extra']+=r['price']-rb['price']
            if r['winner']=='spice-1' and rb['winner']!='spice-1': agg['gained']+=1
            if r['winner']!='spice-1' and rb['winner']=='spice-1': agg['lost']+=1
        else: agg['diverged']+=1
    agg['dscore']+=dv
    sv=us(g); sb=us(b)
    agg['stores_v']+=sv['stores']; agg['stores_b']+=sb['stores']
    agg['spend_v']+=sv['telemetry']['auctionSpend']; agg['spend_b']+=sb['telemetry']['auctionSpend']
print(room,'games',n,{k:(round(v/n,3) if k in('dscore','stores_v','stores_b','spend_v','spend_b') else v) for k,v in agg.items()})
if agg['both_lost']: print('  rival pays extra per both-lost flagged round', agg['rival_extra']/agg['both_lost'])
if agg['both_won']: print('  we pay extra per both-won flagged round', agg['our_extra']/agg['both_won'])
