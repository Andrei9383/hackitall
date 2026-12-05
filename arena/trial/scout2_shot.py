"""Card #136: where would a sealed shot aimed at L ms before the end land under spice-like clock estimators?

    python3 -I arena/trial/scout2_shot.py <scout .jsonl> [L=265]

Where would a sealed shot aimed at L ms before the end land, per round, given clock estimators fed by what a
player sees (round OPEN events), when the true server-local offset at the round end lies in
[-(recvClose - endsAt), -(recvClose - endsAt) + 250] (the CLOSED event goes out at the first 250 ms auction tick
after endsAt)?  Uses the recorder as the player's clock."""
import json, sys, statistics as st
log = sys.argv[1]; L = int(sys.argv[2]) if len(sys.argv) > 2 else 265
D = 10000
opened, closed, rtts = {}, {}, []
for line in open(log):
    r = json.loads(line)
    if r.get("kind") == "sse" and r.get("event") == "auction":
        d = r["data"]; rid = d.get("roundId")
        if not rid: continue
        opened.setdefault(rid, (r["t"], d.get("endsAtEpochMs")))
        if str(d.get("status", "")).upper() == "CLOSED": closed.setdefault(rid, (r["t"], d.get("endsAtEpochMs")))
    if r.get("kind") == "rest" and r.get("ms") is not None and r.get("path") in ("/game/state", "/leaderboard"):
        rtts.append(r["ms"])
ow = st.median(rtts) / 2 if rtts else 0
rows = []
opens = []
for rid in sorted(opened):
    t0, ends = opened[rid]
    o_open = (ends - D) + 10 + ow - t0          # spice's ObserveRoundOpen sample (server - local)
    opens.append(o_open)
    if rid not in closed: continue
    t1, _ = closed[rid]
    lo_true = ends - t1                           # server - local at the end, push delay 0
    hi_true = lo_true + 250                       # push delay 250
    est = {
        "spice median15": st.median(opens[-15:]),
        "this round's open": o_open,
    }
    pos = [b - a for a, b in zip(opens[-6:], opens[-5:]) if b - a > 0]
    est["open + drift"] = o_open + (st.median(pos) * D / 10250 if pos else 0)
    rows.append((len(opens), {k: (L - (hi_true - v), L - (lo_true - v)) for k, v in est.items()}))
for k in rows[0][1]:
    lands = [r[1][k] for r in rows]
    late = sum(1 for a, b in lands if b < 0)          # lands after the deadline even with the most favourable delay
    maybe = sum(1 for a, b in lands if a < 0 <= b)
    early = sum(1 for a, b in lands if a > 600)
    print(f"{k:18s} rounds {len(lands)}: surely late {late}, maybe late {maybe}, >600 ms early {early}; landing lead ranges:",
          " ".join(f"{a:.0f}..{b:.0f}" for a, b in lands))
