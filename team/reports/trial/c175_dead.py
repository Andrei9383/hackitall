import json, glob, sys
from pathlib import Path
tot=0
for f in sys.argv[1:]:
    n=0; dead=[]; lost=0
    for l in open(f):
        g=json.loads(l); n+=1
        us=next(h for h in g['houses'] if h['name']=='vortex-1')
        z=us['telemetry']['zeroDemandTicks']
        best=max(h['score'] for h in g['houses'] if h is not us)
        if z>=30: dead.append((g['game'], z, us['rank'], us['score']-best))
    L=[d for d in dead if d[2]!=1]
    print(f"{f:28s} deadlock(>=30 zero-demand ticks) {len(dead):3d}  not-1st {len(L):3d}  gaps {sorted(d[3]//1000 for d in L)[:10]}")
