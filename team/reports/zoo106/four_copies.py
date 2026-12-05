"""Four copies of each zoo family against spice (card #106): arena/gauntlet.py rooms + the paired TOTAL table.

    python3 team/reports/zoo106/four_copies.py --suite finals40 [--ticks 500,400] [--games 128] [--seed 106900]

Room X = spice:1 + X:4 + vanilla-opus-v2:1 in gauntlet.py's field; control = spice + vanilla-opus-v2:5; mirror =
4 spice clones. Prints team/reports/2026-12-05-rival-gta67-stats.py's rooms table (total change with 95 % interval).
"""
from __future__ import annotations

import argparse
import os
import subprocess
import sys
import tempfile
from pathlib import Path

REPO = Path(__file__).resolve().parents[3]
ROOMS = "barbell,rusher-spice,drill-cartel,delayed-dump-pin,mirror"


def main() -> int:
    ap = argparse.ArgumentParser()
    ap.add_argument("--suite", default="finals40")
    ap.add_argument("--ticks", default="500,400")
    ap.add_argument("--games", type=int, default=128)
    ap.add_argument("--seed", type=int, default=106900)
    ap.add_argument("--rooms", default=ROOMS)
    a = ap.parse_args()
    out = Path(os.environ.get("LAB_OUTPUT_DIR") or tempfile.mkdtemp()) / "g"
    env = {k: v for k, v in os.environ.items() if not k.startswith("LAB_PARAM_")}
    g = [sys.executable, str(REPO / "arena/gauntlet.py"), "--rooms", a.rooms, "--games", str(a.games), "--ticks",
         a.ticks, "--suite", a.suite, "--seed", str(a.seed), "--out", str(out)]
    print(" ".join(g), flush=True)
    r = subprocess.run(g, env=env)
    if r.returncode:
        return r.returncode
    s = [sys.executable, str(REPO / "team/reports/2026-12-05-rival-gta67-stats.py"), "rooms", str(out)]
    return subprocess.run(s, env=env).returncode


if __name__ == "__main__":
    sys.exit(main())
