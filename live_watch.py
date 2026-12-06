#!/usr/bin/env python3
"""Live view of our seat during a round: run next to ./sunday.sh run, on the same machine.

    python3 live_watch.py            # follows the newest rounds/rN/*.jsonl, refreshes every 3 s
    python3 live_watch.py rounds/r2  # a given round folder
    TEAM="Our Team Name" python3 live_watch.py   # if our row is not found automatically

Shows: phase/tick, our rank, score and balance vs the leader, our prices, bids won and refused,
failed actions by code (last 60 s and total), and a STALL warning when the log goes quiet.
Read-only: it never talks to the server.
"""
import glob, json, os, sys, time
from collections import Counter, deque

ROOT = os.path.dirname(os.path.abspath(__file__))


def newest_log(folder=None):
    pats = [os.path.join(folder, "*.jsonl")] if folder else [os.path.join(ROOT, "rounds", "r*", "*.jsonl")]
    files = [f for p in pats for f in glob.glob(p)]
    return max(files, key=os.path.getmtime) if files else None


def main():
    folder = sys.argv[1] if len(sys.argv) > 1 else None
    path, fh = None, None
    st = dict(phase="?", tick=0, lb=[], prices={}, balance=None, last=0.0)
    fails, recent = Counter(), deque()
    bids = Counter()
    me = os.environ.get("TEAM")
    while True:
        p = newest_log(folder)
        if p and p != path:
            path, fh = p, open(p)
            st.update(phase="?", tick=0, lb=[], prices={}, balance=None)
            fails.clear(); recent.clear(); bids.clear()
        if fh:
            for line in fh:
                try:
                    d = json.loads(line)
                except ValueError:
                    continue
                st["last"] = time.time()
                k, n, data = d.get("kind"), d.get("name"), d.get("data") or {}
                if k == "event" and n == "tick" and isinstance(data, dict):
                    st["tick"] = data.get("tick", st["tick"]); st["phase"] = data.get("phase", st["phase"])
                    if data.get("leaderboard"):
                        st["lb"] = data["leaderboard"]
                elif k == "call" and isinstance(data, dict):
                    st["phase"] = data.get("phase", st["phase"]); st["tick"] = data.get("tick", st["tick"])
                    if data.get("balance") is not None:
                        st["balance"] = data["balance"]
                    if data.get("prices"):
                        st["prices"] = data["prices"]
                elif k == "action" and isinstance(data, dict):
                    ok, code = data.get("OK"), data.get("Code") or ""
                    if n == "bid":
                        bids["sent"] += 1
                        if not ok:
                            bids[code or "fail"] += 1
                    if not ok:
                        fails[f"{n}:{code or 'fail'}"] += 1
                        recent.append((time.time(), f"{n}:{code or 'fail'}"))
                elif k == "rest" and n == "teams/me" and isinstance(data, dict):
                    me = data.get("teamName") or data.get("name") or me
        while recent and recent[0][0] < time.time() - 60:
            recent.popleft()
        if me is None and st["balance"] is not None:
            hit = [r.get("teamName") for r in st["lb"] if r.get("balance") == st["balance"]]
            if len(hit) == 1:
                me = hit[0]
        if not os.environ.get("NOCLEAR"):
            os.system("clear")
        print(f"log: {path or '(waiting for rounds/rN/*.jsonl)'}")
        quiet = time.time() - st["last"] if st["last"] else 0
        print(f"phase {st['phase']}  tick {st['tick']}  last log line {quiet:.0f}s ago"
              + ("   <<< STALL? check the bot window / network" if st["last"] and quiet > 12 and st["phase"] in ("AUCTION", "PLAYING") else ""))
        lb = sorted(st["lb"], key=lambda r: -(r.get("score") or 0))
        if lb:
            ours = [i for i, r in enumerate(lb) if me and r.get("teamName") == me]
            lead = lb[0]
            print(f"leader: {lead.get('teamName')}  score {lead.get('score')}  balance {lead.get('balance')}")
            if ours:
                i = ours[0]; r = lb[i]
                print(f"US: rank {i+1}/{len(lb)}  score {r.get('score')}  balance {r.get('balance')}  "
                      f"gap to leader {(r.get('score') or 0) - (lead.get('score') or 0)}  status {r.get('classificationStatus')}")
            print("top 5: " + ", ".join(f"{r.get('teamName')} {r.get('score')}" for r in lb[:5]))
        print(f"our balance (bot view): {st['balance']}   prices: {st['prices']}")
        print(f"bids: sent {bids['sent']}  " + "  ".join(f"{k} {v}" for k, v in bids.items() if k != "sent"))
        print(f"failed actions, last 60 s: {dict(Counter(c for _, c in recent))}")
        print(f"failed actions, total:     {dict(fails.most_common(8))}")
        print("\nWorry if: STALL in AUCTION/PLAYING, bid:ROUND_EXPIRED or 429s piling up, balance stuck near 0 with no sales, "
              "or no stores after the auction. Restarts are automatic (sunday.sh loop).")
        if os.environ.get("ONCE"):
            return
        time.sleep(3)


if __name__ == "__main__":
    try:
        main()
    except KeyboardInterrupt:
        pass
