"""Card #80: post-auction cash of our seat (spice-1) in a gauntlet --out directory, ours vs the baseline (base-*).

    python3 team/reports/2026-12-05-working-capital-cash.py <gauntlet --out dir>
"""
import json
import sys
from pathlib import Path

out = Path(sys.argv[1])
for side, files in (("us", [p for p in out.glob("*.jsonl") if not p.name.startswith("base-")]),
                    ("base", list(out.glob("base-*.jsonl")))):
    cash, one, dnq = [], 0, 0
    for p in files:
        for line in p.open():
            g = json.loads(line)
            start = g.get("config", {}).get("startingBalance", 100_000)
            for h in g["houses"]:
                if h["name"] == "spice-1":
                    cash.append(start - h["telemetry"]["auctionSpend"])
                    one += h["stores"] == 1
                    dnq += h["stores"] == 0
    cash.sort()
    if not cash:
        print(f"CASH {side}: no games")
        continue
    print(f"CASH {side}: games={len(cash)} min={cash[0]} p5={cash[len(cash) // 20]} median={cash[len(cash) // 2]} "
          f"below2k={sum(c < 2000 for c in cash)} below5k={sum(c < 5000 for c in cash)} one_store={one} dnq={dnq}")
