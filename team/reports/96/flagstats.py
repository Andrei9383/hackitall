"""Card #96: whale-flag counters per room from a gauntlet output directory (the "us" runs, not base-).

    python3 team/reports/96/flagstats.py DIR [--name spice-1]

Per room file: games, flags shown per game, won at the flag (nobody answered), won after a snipe, lost after a
snipe (outbid before our snipe time), lost while the flag led (outbid after our snipe time: the structural risk),
skips by the snipe band, and the mean price of rounds won at the flag. Stdlib only.
"""
from __future__ import annotations

import json
import sys
from pathlib import Path

KEYS = ["whale_flags", "whale_flag_won_at_flag", "whale_flag_won", "whale_flag_lost_after_snipe",
        "whale_flag_lost_held", "whale_skip_snipe_high", "whale_skip_snipe_low"]


def main(argv: list[str]) -> int:
    d = Path(argv[0])
    name = "spice-1"
    if "--name" in argv:
        name = argv[argv.index("--name") + 1]
    print(f"{'room':28s} {'games':>5s} " + " ".join(f"{k.replace('whale_', ''):>14s}" for k in KEYS))
    for f in sorted(d.glob("*.jsonl")):
        if f.name.startswith("base-"):
            continue
        n, tot = 0, {k: 0.0 for k in KEYS}
        for line in open(f):
            if not line.strip():
                continue
            g = json.loads(line)
            hs = [h for h in g["houses"] if h["name"] == name]
            if not hs:
                continue
            n += 1
            rep = hs[0].get("report") or {}
            for k in KEYS:
                tot[k] += rep.get(k, 0)
        if n:
            print(f"{f.stem:28s} {n:5d} " + " ".join(f"{tot[k] / n:14.3f}" for k in KEYS))
    print("(per game)")
    return 0


if __name__ == "__main__":
    sys.exit(main(sys.argv[1:]))
