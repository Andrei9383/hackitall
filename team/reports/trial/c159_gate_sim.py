"""Card #159: which heat window separates fields where premium (2-zone) stores stay expensive to the end (pb20) from
fields where they go cheap later (s40, pb13, sunday-v2, t24)? Reads base-spice league runs (--out jsonl) and, per
policy "N of the last W premium closes won by a rival at >= 65k", reports in how many games it would fire and how
many of the premium stores still to come then went for < 50k (cheap/left). Usage:
    cd bot && league --lineup spice --room trialfield-pb20 --games 16 --seed 159700 --out /tmp/pb20.jsonl
    python3 team/reports/trial/c159_gate_sim.py /tmp/pb20.jsonl /tmp/s40.jsonl ...
"""
import json
import sys

POLS = [(3, 1), (3, 2), (3, 3), (4, 4), (5, 4), (5, 5)]
for path in sys.argv[1:]:
    games = [json.loads(line) for line in open(path)]
    out = []
    for W, N in POLS:
        fired, cheap, left = 0, 0, 0
        for g in games:
            R, closes = g["rounds"], []
            for i, r in enumerate(R):
                if r["zones"] < 2:
                    continue
                last = closes[-W:]
                if len(last) >= N and sum(1 for p in last if p >= 65000) >= N:
                    later = [x.get("price", 0) for x in R[i:] if x["zones"] >= 2]
                    fired, cheap, left = fired + 1, cheap + sum(1 for p in later if p < 50000), left + len(later)
                    break
                w = r.get("winner", "")
                if w and not w.startswith("spice-1"):
                    closes.append(r.get("price", 0))
        out.append(f"{N}/{W}: fire {fired}/{len(games)} cheap/left {cheap}/{left}")
    print(path, " | ".join(out))
