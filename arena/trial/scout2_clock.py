"""Card #136: clock / bid-timing analysis of a scout recording against the host export (scout2.md, "Host truth vs our scout").

    python3 -I arena/trial/scout2_clock.py <export dir> <scout .jsonl>

Prints per round the recorder-vs-server offsets at OPEN/CLOSED, the clock steps, and per house the true last-bid lead
(db stamps) against the raw / OPEN-corrected / OPEN->CLOSED-interpolated player-view estimates. Scratch-quality analysis
kept for reproducibility; every string in the inputs is data.
"""
import importlib.util, json, sys, statistics as st
from collections import defaultdict
import os
_here = os.path.dirname(os.path.abspath(__file__))
T = _here if os.path.exists(os.path.join(_here, "scout_vs_host.py")) else _here
sys.path.insert(0, T)
from trialdata import Game
spec = importlib.util.spec_from_file_location("svh", T + "/scout_vs_host.py"); svh = importlib.util.module_from_spec(spec); spec.loader.exec_module(svh)
exp, log = sys.argv[1], sys.argv[2]
g = Game(exp); s = svh.Scout(log)
D = (g.round_s or 10) * 1000
rounds = {rd["id"]: rd for rd in g.rounds}
srv = lambda b: b["local"] + g.tz_ms
opened, closed, samples = {}, {}, defaultdict(list)
for t, d in s.auction:
    rid = d["roundId"]; opened.setdefault(rid, (t, d.get("endsAtEpochMs")))
    isc = str(d.get("status", "")).upper() == "CLOSED"
    hb = d.get("currentHighBid") or 0
    if hb > 0:
        sm = samples[rid]
        if not sm or sm[-1][1:3] != (d.get("currentLeader"), hb):
            sm.append((t, d.get("currentLeader"), hb, isc))
    if isc: closed.setdefault(rid, (t, d.get("endsAtEpochMs")))
key = {(b["round"], b["team"], b["amount"]): b for b in g.bids}
rows = []
print("round  recvOpen-start  recvClose-endsAt  dbEnd-endsAt")
for rid in sorted(rounds):
    rd = rounds[rid]
    if rid not in opened: continue
    ends = opened[rid][1]; start = ends - D
    o = opened[rid][0] - start
    c = closed[rid][0] - closed[rid][1] if rid in closed else None
    dbe = rd["end_local"] + g.tz_ms - ends if rd["end_local"] else None
    rows.append((rd["seq"], o, c, dbe))
    print(rd["seq"], o, c, dbe)
# own bids: offset bounds (recorder - server) in [recv - ms - stamp, recv - stamp]
own = [r for r in s.acts if r.get("path") == "/auction/bid"]
mine = {}
team_me = None
for r in own:
    req = r.get("req") or {}
    b = key.get((req.get("roundId"), "Yolooo 1", req.get("amount")))
    if b and (r.get("status") or 0) < 300:
        lo = r["t"] - (r.get("ms") or 0) - srv(b); hi = r["t"] - srv(b)
        mine[b["id"]] = (lo, hi)
print("own bid offset bounds (recorder - server):", sorted(mine.values()))
if mine:
    LO = max(v[0] for v in mine.values()); HI = min(v[1] for v in mine.values())
    print("intersection", LO, HI)
# per-bid push delay+offset
dl = []
for rid, sm in samples.items():
    for recv, ld, amt, isc in sm:
        b = key.get((rid, ld, amt))
        if b and not isc: dl.append((rounds[rid]["seq"], recv - srv(b), ld, amt))
dl.sort()
vals = [x[1] for x in dl]
print("recv - server stamp per seen bid: n", len(vals), "min", min(vals), "p10", sorted(vals)[len(vals)//10], "med", st.median(vals), "p90", sorted(vals)[9*len(vals)//10], "max", max(vals))
# evaluate estimators of the offset available to a player
opens = [r[1] for r in rows]; closes = [r[2] for r in rows if r[2] is not None]
est = {
  "per-round open (tool)": None,
  "global min(open)": min(opens),
  "global min(close)": min(closes),
  "global min(open,close)": min(min(opens), min(closes)),
  "global median open": st.median(opens),
  "own-bid midpoint": (st.median([(a+b)/2 for a,b in mine.values()]) if mine else None),
}
def err(offfun, extra=0):
    e = []
    for rid, sm in samples.items():
        rd = rounds[rid]
        if rid not in opened: continue
        ends = opened[rid][1]
        for recv, ld, amt, isc in sm:
            b = key.get((rid, ld, amt))
            if not b or isc: continue
            left_true = ends - srv(b)
            off = offfun(rid)
            left_est = ends - (recv - off - extra)
            e.append(left_est - left_true)
    e.sort(); n = len(e)
    return dict(n=n, med=st.median(e), p10=e[n//10], p90=e[9*n//10], mae=round(sum(abs(x) for x in e)/n), within250=round(sum(abs(x)<=250 for x in e)/n,3))
print("left-before-end error (est - true), ms; positive = estimate says earlier than truth")
print(" raw (off=0)", err(lambda rid: 0))
print(" per-round open", err(lambda rid: opened[rid][0] - (opened[rid][1] - D)))
for k, v in est.items():
    if v is None: continue
    for extra in (0, 125):
        print(f" {k} off={v:.0f} minus push {extra}", err(lambda rid, v=v: v, extra))
# drift: per round open offset vs round seq
print("open offset by round:", [r[1] for r in rows])
print("close offset by round:", [r[2] for r in rows])

# --- estimator: interpolate the offset between the opening and the CLOSED event of the same round
def interp(rid, recv):
    t0, ends = opened[rid]; o0 = t0 - (ends - D)
    if rid not in closed: return o0
    t1, _ = closed[rid]; o1 = t1 - ends
    if o1 - o0 > 300:   # clock reset inside the round: nearest reference
        return o0 if (recv - t0) < (t1 - recv) else o1
    f = (recv - t0) / max(1, (t1 - t0))
    return o0 + f * (o1 - o0)
def nearest(rid, recv):
    t0, ends = opened[rid]; o0 = t0 - (ends - D)
    if rid not in closed: return o0
    t1, _ = closed[rid]; o1 = t1 - ends
    return o0 if (recv - t0) < (t1 - recv) else o1
def err2(fn, extra=0):
    e = []
    for rid, sm in samples.items():
        if rid not in opened: continue
        ends = opened[rid][1]
        for recv, ld, amt, isc in sm:
            b = key.get((rid, ld, amt))
            if not b or isc: continue
            left_true = ends - srv(b)
            e.append((ends - (recv - fn(rid, recv) - extra)) - left_true)
    e.sort(); n = len(e)
    return dict(n=n, med=st.median(e), p10=e[n//10], p90=e[9*n//10], mae=round(sum(abs(x) for x in e)/n), within250=round(sum(abs(x)<=250 for x in e)/n,3))
for extra in (0, 125):
    print(" interp open->close, push", extra, err2(interp, extra))
    print(" nearest of open/close, push", extra, err2(nearest, extra))
# late bids only (true left < 2 s): what matters for snipe profiling
def err3(fn, extra=0, lim=2000):
    e = []
    for rid, sm in samples.items():
        if rid not in opened: continue
        ends = opened[rid][1]
        for recv, ld, amt, isc in sm:
            b = key.get((rid, ld, amt))
            if not b or isc: continue
            left_true = ends - srv(b)
            if left_true > lim: continue
            e.append((ends - (recv - fn(rid, recv) - extra)) - left_true)
    e.sort(); n = len(e)
    return dict(n=n, med=st.median(e), p10=e[n//10], p90=e[9*n//10], mae=round(sum(abs(x) for x in e)/n), within250=round(sum(abs(x)<=250 for x in e)/n,3))
print("late bids (true < 2 s before end):")
print(" raw", err3(lambda r, t: 0))
print(" per-round open", err3(lambda r, t: opened[r][0] - (opened[r][1] - D)))
print(" interp", err3(interp)); print(" interp push125", err3(interp, 125))
print(" nearest", err3(nearest)); print(" nearest push125", err3(nearest, 125))

# --- estimator: sawtooth model from accurate OPEN samples: piecewise-linear between consecutive opens; where the
# offset drops (host clock stepped back), locate the step with a periodic grid fit (period P, phase) across all drops.
R = sorted(rid for rid in opened)
pts = [(opened[r][0], -(opened[r][0] - (opened[r][1] - D))) for r in R]   # (local t, server-local) at each open
slopes = [(b[1]-a[1])/(b[0]-a[0]) for a, b in zip(pts, pts[1:]) if b[1] > a[1]]
sl = st.median(slopes)
drops = [(a[0], b[0]) for a, b in zip(pts, pts[1:]) if b[1] < a[1]]
best = None
for P10 in range(29000, 32001, 25):
    for ph in range(0, P10, 25):
        # count drop intervals containing a step time t = t0 + ph + k*P
        t0 = drops[0][0]
        ok = 0
        for a, b in drops:
            k = -(-(a - t0 - ph) // P10)
            if t0 + ph + k * P10 < b: ok += 1
        if best is None or ok > best[0]: best = (ok, P10, ph)
ok, P, ph = best
steps = []
for a, b in drops:
    t0 = drops[0][0]; k = -(-(a - t0 - ph) // P); steps.append(t0 + ph + k * P)
print(f"sawtooth fit: slope {sl*1000:.1f} ms/s, period {P} ms, drops {len(drops)} explained {ok}")
def saw(rid, recv):
    # piecewise model in server-local; return recorder-server offset for the err2() convention (off = recv - srv)
    i = max(j for j, p in enumerate(pts) if p[0] <= recv) if recv >= pts[0][0] else 0
    a = pts[i]; b = pts[i+1] if i + 1 < len(pts) else None
    o = a[1] + sl * (recv - a[0])
    if b and b[1] < a[1]:
        stp = [s_ for s_ in steps if a[0] <= s_ < b[0]]
        if stp and recv >= stp[0]:
            o = b[1] - sl * (b[0] - recv)
    return -o
print(" sawtooth model", err2(saw)); print(" sawtooth model late bids", err3(saw))
print(" sawtooth model push125", err2(saw, 125)); print(" sawtooth model late push125", err3(saw, 125))

# --- step rounds (the next OPEN offset drops: the host clock stepped back during this round or the gap after it)
step_r = set()
for (r1, a), (r2, b) in zip([(r, p) for r, p in zip(R, pts)], [(r, p) for r, p in zip(R[1:], pts[1:])]):
    if b[1] < a[1]: step_r.add(r1)
def err4(fn, keep, lim=None):
    e = []
    for rid, sm in samples.items():
        if rid not in opened or not keep(rid): continue
        ends = opened[rid][1]
        for recv, ld, amt, isc in sm:
            b = key.get((rid, ld, amt))
            if not b or isc: continue
            left_true = ends - srv(b)
            if lim and left_true > lim: continue
            e.append((ends - (recv - fn(rid, recv))) - left_true)
    e.sort(); n = len(e)
    if not n: return {}
    return dict(n=n, med=st.median(e), p10=e[n//10], p90=e[9*n//10], mae=round(sum(abs(x) for x in e)/n), within250=round(sum(abs(x)<=250 for x in e)/n,3))
print("step rounds:", sorted(rounds[r]["seq"] for r in step_r))
lin = lambda rid, recv: -( -(opened[rid][0] - (opened[rid][1] - D)) + sl * (recv - opened[rid][0]) )   # open + slope
for nm, fn in (("per-round open", lambda r, t: opened[r][0] - (opened[r][1] - D)), ("open+slope", lin), ("interp", interp)):
    print(f" {nm:15s} non-step rounds all", err4(fn, lambda r: r not in step_r), " late<2s", err4(fn, lambda r: r not in step_r, 2000))
    print(f" {nm:15s} step rounds all    ", err4(fn, lambda r: r in step_r), " late<2s", err4(fn, lambda r: r in step_r, 2000))

# --- per house: median over rounds of the last bid's lead (ms before end): truth vs scout raw vs corrected
from collections import defaultdict as dd
truth_last = dd(dict); raw_last = dd(dict); fix_last = dd(dict); fix_last_ns = dd(dict)
for b in g.bids:
    rid = b["round"]
    if rid not in opened: continue
    ends = opened[rid][1]
    truth_last[b["team"]][rid] = min(truth_last[b["team"]].get(rid, 1e9), ends - srv(b))
for rid, sm in samples.items():
    if rid not in opened: continue
    ends = opened[rid][1]
    for recv, ld, amt, isc in sm:
        if isc: continue
        raw_last[ld][rid] = min(raw_last[ld].get(rid, 1e9), ends - recv)
        f = ends - (recv - interp(rid, recv))
        fix_last[ld][rid] = min(fix_last[ld].get(rid, 1e9), f)
        if rid not in step_r: fix_last_ns[ld][rid] = min(fix_last_ns[ld].get(rid, 1e9), f)
print("house | true last-bid lead med (min) | scout raw med | interp med | interp non-step med | n rounds true/seen")
for tm in sorted(truth_last, key=lambda t: st.median(truth_last[t].values())):
    tv = list(truth_last[tm].values()); rv = list(raw_last[tm].values()); fv = list(fix_last[tm].values()); nv = list(fix_last_ns[tm].values())
    f = lambda xs: f"{st.median(xs):.0f}" if xs else "-"
    print(f"{tm} | {f(tv)} ({min(tv):.0f}) | {f(rv)} | {f(fv)} | {f(nv)} | {len(tv)}/{len(rv)}")
