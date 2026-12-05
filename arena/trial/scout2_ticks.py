"""Card #136: recorder tick receipt vs the host server.log tick stamps (the stepped host clock).

    python3 -I arena/trial/scout2_ticks.py <export dir> <scout .jsonl>
"""
import importlib.util, sys
import os
_here = os.path.dirname(os.path.abspath(__file__))
T = _here if os.path.exists(os.path.join(_here, "scout_vs_host.py")) else _here
sys.path.insert(0, T)
from trialdata import Game
spec = importlib.util.spec_from_file_location("svh", T + "/scout_vs_host.py"); svh = importlib.util.module_from_spec(spec); spec.loader.exec_module(svh)
g = Game(sys.argv[1]); s = svh.Scout(sys.argv[2])
tt = g.tick_times(); recv = {}
for t, tk in s.tick_events: recv.setdefault(tk, t)
ks = [k for k in sorted(recv) if tt.get(k) and k-1 in recv and tt.get(k-1)]
print("tick  recvGap  srvGap  offset(recv-srv)")
for k in ks[:60]:
    print(k, recv[k]-recv[k-1], tt[k]-tt[k-1], recv[k]-(tt[k]+g.tz_ms))
# coincidence of recorder offset resets and server short gaps
res = [k for k in ks if (recv[k]-(tt[k]+g.tz_ms)) - (recv[k-1]-(tt[k-1]+g.tz_ms)) > 800]
short = [k for k in ks if tt[k]-tt[k-1] < 1000]
longg = [k for k in ks if tt[k]-tt[k-1] > 3000]
rlong = [k for k in ks if recv[k]-recv[k-1] > 3000]
print("offset resets at", res[:40]); print("server short gaps at", short[:40]); print("server long gaps at", longg[:40]); print("recorder long gaps", rlong[:40])
tot_r = recv[ks[-1]] - recv[ks[0]-1]; tot_s = tt[ks[-1]] - tt[ks[0]-1]
print("total span recorder", tot_r, "server", tot_s, "ratio", tot_r/tot_s, "ticks", ks[-1]-ks[0]+1)
