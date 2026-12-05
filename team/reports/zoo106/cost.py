"""What one copy of a zoo rival costs spice (card #106): the rival-rusher pair command for one bot.

    python3 team/reports/zoo106/cost.py --bot delayed-dump-pin [--params bot/params/zoo/x.json] --suite likely --ticks 500
    python3 team/reports/zoo106/cost.py --bot barbell --vs-clone      (control: a spice clone in the rival's seat)

Room = spice:1 + BOT:1 + vanilla-opus-v2:2 + F, control = spice:1 + vanilla-opus-v2:3 + F (the strong field of
team/reports/2026-12-05-rival-rusher.md), same seeds, finals preset, map visible. Prints the rooms table (spice's
paired TOTAL change with its 95 % interval, mean change, rank, DNQ, games < -25 %, the rival's own score and rank)
and the league table of the room. Stdlib only.
"""
from __future__ import annotations

import argparse
import os
import subprocess
import sys
from pathlib import Path

REPO = Path(__file__).resolve().parents[3]
F = ("vanilla-gemini-v3:3+vanilla-opus-v3:3+vanilla-gemini-v2:3+vanilla-gemini:2+vanilla-opus:2+sniper:1+whale:1+"
     "creeper:1")


def main() -> int:
    ap = argparse.ArgumentParser()
    ap.add_argument("--bot", required=True)
    ap.add_argument("--params", help="parameter file (repo-relative)")
    ap.add_argument("--suite", default="finals40")
    ap.add_argument("--ticks", type=int, default=500)
    ap.add_argument("--games", type=int, default=128)
    ap.add_argument("--seed", type=int, default=106700)
    ap.add_argument("--vs-clone", action="store_true",
                    help="control = a spice clone in the rival's seat (delayed-dump-pin with dump and pin off: spice "
                         "through the wrapper), so the change is what the family adds beyond a second spice")
    a = ap.parse_args()
    entry = a.bot + (f"@{REPO / a.params}" if a.params else "")
    room = f"spice:1+{entry}:1+vanilla-opus-v2:2+{F}"
    control = f"spice:1+vanilla-opus-v2:3+{F}"
    if a.vs_clone:
        control = f"spice:1+delayed-dump-pin@{REPO / 'bot/params/zoo/dumppin-off.json'}:1+vanilla-opus-v2:2+{F}"
    env = {k: v for k, v in os.environ.items() if not k.startswith("LAB_PARAM_")}
    cmd = [sys.executable, str(REPO / "team/reports/2026-12-05-rival-gta67-stats.py"), "pair", "--room", room,
           "--control", control, "--name", a.bot, "--rival", a.bot, "--suite", a.suite, "--ticks", str(a.ticks),
           "--games", str(a.games), "--seed", str(a.seed)]
    print(" ".join(cmd), flush=True)
    return subprocess.run(cmd, env=env).returncode


if __name__ == "__main__":
    sys.exit(main())
