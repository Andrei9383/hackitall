"""Card #182: c177_place.py plus game-67-like rooms (bot/rooms/g67, fitted from the practice game 67 export) and
dead-house rooms (practice g67 ph0en1x 2/3 / g13 Bot 6-7: houses that win stores and never stock; zoo `idle`).

    python3 team/reports/trial/c182_place.py --scen g67d --games 50 --seed 182100 \
        --arms vortex@params/vortex-sunday.json,vortex@params/c182/dead.json
    python3 team/reports/trial/c182_place.py --pool run1.log ...
"""
from __future__ import annotations

import json
import os
import subprocess
import sys
from pathlib import Path

sys.path.insert(0, str(Path(__file__).resolve().parent))
import c177_place  # noqa: E402,F401  (registers e-* scenarios)
import c172_place as base  # noqa: E402

REPO = base.REPO
sys.path.insert(0, str(REPO / "arena"))
import vortex_round as vr  # noqa: E402


def scen_room(name: str, swap: dict[str, str] | None = None) -> tuple[str, list[str]]:
    return (f"s:{name}:{json.dumps(swap or {}, separators=(',', ':'))}", [])


base.SCEN["g67"] = scen_room("g67")
base.SCEN["g67d"] = scen_room("g67", {"bargain": "idle"})            # 2 dead houses, like ph0en1x 2/3
base.SCEN["pb20d"] = ("trialfield-pb20", ["--room-swap", "bargain=idle"])
base.SCEN["s40g12d"] = ("trialfield-s40-g12", ["--room-swap", "trial-moto1=idle"])

_play = base.play


def play(a, league: str, scen: str, arm: str, out: Path) -> None:
    room, extra = base.SCEN[scen]
    if not room.startswith("s:"):
        return _play(a, league, scen, arm, out)
    _, name, swap = room.split(":", 2)
    swap = json.loads(swap)
    sc = json.loads((REPO / "bot/rooms" / name / "scenario.json").read_text())
    sc["field"] = [swap.get(s, s) for s in sc["field"]]
    args = [league] + vr.scen_args(sc, arm) + ["--games", str(a.games), "--seed", str(a.seed), "--out", str(out)]
    args += extra + a.extra.split()
    env = {k: v for k, v in os.environ.items() if not k.startswith("LAB_PARAM_")}
    env.setdefault("GOGC", "800")
    r = subprocess.run(args, cwd=REPO / "bot", stdout=subprocess.PIPE, stderr=subprocess.STDOUT, text=True, env=env)
    if r.returncode != 0:
        print(" ".join(args))
        print(r.stdout[-4000:])
        raise SystemExit(r.returncode)


base.play = play

if __name__ == "__main__":
    raise SystemExit(base.main())
