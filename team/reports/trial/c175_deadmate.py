import json, sys
from pathlib import Path
sys.path.insert(0, str(Path(__file__).resolve().parent))
from c175_stores import games, load_map, ME
from collections import defaultdict
for f in sys.argv[1:]:
    cnt=0; L=0; usdm=0
    for g in games(f):
        H=g['houses']; us=next(h for h in H if h['name']==ME)
        if us['rank']==1: continue
        L+=1
        md=g.get('mapDef') or load_map(g['map'])
        if not md: continue
        best=max((h for h in H if h is not us), key=lambda h:h['score'])
        dead={s['name'] for h in H if h is not us and h['score']<200000 for s in h.get('storeResults',[])}
        zs=defaultdict(set)
        for z in md['zones']:
            for s in z['stores']: zs[s].add(z['name'])
        def touches(h):
            return any(zs[s['name']] & zs[d] for s in h.get('storeResults',[]) for d in dead if d!=s['name'])
        if touches(best): cnt+=1
        if touches(us): usdm+=1
    print(f"{f:26s} losses {L:3d}  winner shares a zone with a dead rival store: {cnt:3d}   we do: {usdm}")
