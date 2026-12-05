"""Print a gauntlet run's per-game results as compact lines, so `lab logs <run>` carries the raw data (card #81).

    python3 team/reports/noise/abdump.py <gauntlet out dir> [--us X] [--baseline Y] [--auction]

PG <arm> <room> <T> <n> score:rank:stores,...        one line per room file, games in order (arm: us | base)
AU <arm> <room> <T> <game> <store> <zones> <price> <second> <bidders> <able> <ableCash> <minBid>
                                                     with --auction: every auction round our house won
--us/--baseline default to $LAB_PARAM_US / $LAB_PARAM_BASELINE (as gauntlet.py reads them), else spice.
Stdlib only.
"""
from __future__ import annotations

import argparse
import json
import os
import re
import sys
from pathlib import Path


def us_name(entry: str) -> str:
    head, sep, tail = entry.strip().rpartition(":")
    if sep and tail.isdigit() and "@" not in tail:
        entry = head
    return entry.strip().partition("@")[0] + "-1"


def main() -> int:
    ap = argparse.ArgumentParser()
    ap.add_argument("dir")
    ap.add_argument("--us", default=os.environ.get("LAB_PARAM_US", "spice"))
    ap.add_argument("--baseline", default=os.environ.get("LAB_PARAM_BASELINE", ""))
    ap.add_argument("--auction", action="store_true")
    a = ap.parse_args()
    for path in sorted(Path(a.dir).glob("*.jsonl")):
        stem = path.stem
        arm = "us"
        if stem.startswith("base-"):
            arm, stem = "base", stem[5:]
        m = re.match(r"(.*)-T(\d+)$", stem)
        if not m:
            continue
        room, t = m.group(1), int(m.group(2))
        name = us_name(a.baseline if arm == "base" else a.us)
        games = []
        with open(path) as f:
            for line in f:
                if line.strip():
                    games.append(json.loads(line))
        games.sort(key=lambda g: g["game"])
        cells = []
        for g in games:
            h = [x for x in g["houses"] if x["name"] == name]
            if len(h) != 1:
                print(f"abdump: {path.name} game {g['game']}: {len(h)} houses named {name}", file=sys.stderr)
                return 1
            h = h[0]
            cells.append(f"{h['score']}:{h.get('rank', 0)}:{h.get('stores', 0)}")
            if a.auction:
                mb = g.get("config", {}).get("auctionMinBid", 1)
                for r in g.get("rounds") or []:
                    if r.get("winner") == name:
                        print(f"AU {arm} {room} {t} {g['game']} {r['store']} {r.get('zones', 0)} {r.get('price', 0)} "
                              f"{r.get('second', 0)} {r.get('bidders', 0)} {r.get('able', 0)} {r.get('ableCash', 0)} {mb}")
        print(f"PG {arm} {room} {t} {len(cells)} {','.join(cells)}")
    return 0


if __name__ == "__main__":
    sys.exit(main())
