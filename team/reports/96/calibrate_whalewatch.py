"""Card #96: how often arena/whalewatch.py says ON in rooms with and without the "let the whale overpay" rule.

    python3 team/reports/96/calibrate_whalewatch.py [--games 64] [--seed 96700] [--suite likely] [--ticks 500]

Plays each room once with spice at default params (the flag off, as in round 1) and the league bid log on, then
runs whalewatch on every game from spice's seat. Rooms (20 houses):
  rule4    4 reference bots (early 30 % whales) + 8 rule bots (vanilla-gemini-v3:4, -v2:4) + opus-v2:3 + covaliu
           + gta67 + vanilla-gemini:2
  norule4  the same with the 8 rule bots replaced by vanilla-opus-v3:4 + vanilla-opus-v2:4
  rule4h / norule4h  the same with halfres:2 + filler:2 in place of the 4 reference bots: they bid ~31 % of their
           cash at round open on every round until they own stores (the reference bot fixed), so whale rounds abound
  gemh / opush  spice + halfres:2 + 12 rule bots + opus-v2:5, and the twin with opus bots only: no house that
           answers early whales besides the rule bots' replacements
  field    team/reports/96/gauntlet96.py's expected field (1 reference bot, 6 rule bots)
  nogem    its no-rule twin (1 reference bot, 0 rule bots)
The reference bots all bid on the first round of the sale and stop after one accepted bid, so ref rooms give one
whale round per game: the detector must say OFF there (no evidence). A useful detector says ON often in rule4h and
rarely in norule4h. Stdlib only; $LAB_CPUS workers.
"""
from __future__ import annotations

import argparse
import os
import subprocess
import sys
import tempfile
from pathlib import Path

HERE = Path(__file__).resolve().parent
REPO = HERE.parents[2]
sys.path.insert(0, str(REPO / "arena"))
sys.path.insert(0, str(HERE))
import gauntlet  # noqa: E402
import gauntlet96  # noqa: E402
import whalewatch  # noqa: E402

COMMON = "+covaliu:1+gta67:1+vanilla-gemini:2"
ROOMS = {
    "rule4": "spice:1+ref:4+vanilla-gemini-v3:4+vanilla-gemini-v2:4+vanilla-opus-v2:3" + COMMON,
    "norule4": "spice:1+ref:4+vanilla-opus-v3:4+vanilla-opus-v2:7" + COMMON,
    # halfres / filler bid ~31 % of their cash at round open on every round until they own their stores: the
    # reference bot's whale bid with its "stop after the first accepted bid" quirk fixed (many whale rounds).
    "rule4h": "spice:1+halfres:2+filler:2+vanilla-gemini-v3:4+vanilla-gemini-v2:4+vanilla-opus-v2:3" + COMMON,
    "norule4h": "spice:1+halfres:2+filler:2+vanilla-opus-v3:4+vanilla-opus-v2:7" + COMMON,
    # no covaliu / gta67 / vanilla-gemini v1 / filler (the bots that answer early whales in the rooms above):
    # the rule bots against their silent twins, with two persistent whales.
    "gemh": "spice:1+halfres:2+vanilla-gemini-v3:6+vanilla-gemini-v2:6+vanilla-opus-v2:5",
    "opush": "spice:1+halfres:2+vanilla-opus-v3:6+vanilla-opus-v2:11",
    "field": gauntlet96.EXTRA["field"].format(us="spice"),
    "nogem": gauntlet96.EXTRA["nogem"].format(us="spice"),
}


def main() -> int:
    ap = argparse.ArgumentParser()
    ap.add_argument("--games", type=int, default=64)
    ap.add_argument("--seed", type=int, default=96700)
    ap.add_argument("--suite", default="likely")
    ap.add_argument("--ticks", type=int, default=500)
    ap.add_argument("--rooms", default=",".join(ROOMS))
    a = ap.parse_args(sys.argv[1:])
    workers = int(os.environ.get("LAB_CPUS") or 0) or os.cpu_count() or 1
    exe, _ = gauntlet.build_league()
    tmp = Path(tempfile.mkdtemp(prefix="c96-ww-"))
    for room in a.rooms.split(","):
        out = tmp / f"{room}.jsonl"
        cmd = [str(exe), "--lineup", ROOMS[room], "--suite", a.suite, "--preset", "finals", "--map-visible",
               "--ticks", str(a.ticks), "--games", str(a.games), "--seed", str(a.seed), "--workers", str(workers),
               "--bid-log", "--out", str(out)]
        p = subprocess.run(cmd, cwd=REPO, capture_output=True, text=True)
        if p.returncode != 0:
            raise SystemExit(f"{room}: league failed\n{p.stderr[-2000:]}")
        whalewatch.main(["--league", "--quiet", "--us", "spice-1", str(out)])
        sys.stdout.flush()
    return 0


if __name__ == "__main__":
    sys.exit(main())
