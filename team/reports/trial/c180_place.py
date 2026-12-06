"""Card #181 (verify #174): c174_place.py with extra balanced rooms, price-follower stress rooms and a dump counter.

    python3 team/reports/trial/c180_place.py --scen t26 --games 100 --seed 181100 --arms A,B,C
    python3 team/reports/trial/c180_place.py --dumpstat --scen pb20 --games 30 --seed 181100 --arms B
    python3 team/reports/trial/c180_place.py --pool run1.log ...
"""
from __future__ import annotations

import json
import os
import subprocess
import sys
import tempfile
from pathlib import Path

sys.path.insert(0, str(Path(__file__).resolve().parent))
import c174_place as base  # noqa: E402

DIV = ["--preset", "finals", "--map-visible", "--ticks", "500"]
FOL_PB20 = "trial-regular-pb20=creeper+trial-stefan-pb20=follower+trial-andrei-pb20b=creeper"
CD_PB20 = "trial-regular-pb20=delayed-dump-pin+trial-stefan-pb20=spice@params/c180/spice-shield.json"
FOL_S40 = "trial-andrei=creeper+gta67-v4=follower+trial-teamd-r=creeper"
CD_S40 = "trial-andrei=delayed-dump-pin+trial-teamd-r=spice@params/c180/spice-shield.json"
base.SCEN.update({
    "t26": ("trialfield-scrim-t26", []),
    "t24": ("trialfield-scrim-t24", []),
    "sf40": ("trialfield-sunday-finals40", []),
    "stl": ("trialfield-sunday-triallike", []),
    "df40": ("diverse-finals40", DIV),
    "dlk": ("diverse-likely", DIV),
    "fol-pb20": ("trialfield-pb20", ["--room-swap", FOL_PB20]),
    "cd-pb20": ("trialfield-pb20", ["--room-swap", CD_PB20]),
    "fol-s40g12": ("trialfield-s40-g12", ["--room-swap", FOL_S40]),
    "cd-s40g12": ("trialfield-s40-g12", ["--room-swap", CD_S40]),
})

# Scout's quick4 collapse rooms (origin/card/142:bot/tune/gauntlet/quick4.json), as plain league lineups.
LROOMS = {
    "f40adv": ("kamikaze:2+blitz:2+pebble:2+cornerer:2+unpriced:2+vanilla-gemini-v2:5+vanilla-opus-v2:4", "finals40"),
    "likcov": ("covaliu:2+covaliu-open2:1+covaliu-hard:1+vanilla-gemini-v3:3+vanilla-gemini-v2:3+vanilla-opus-v3:3"
               "+vanilla-opus-v2:3+vanilla-gemini:2+vanilla-opus:1", "likely"),
}
for k in LROOMS:
    base.SCEN[k] = ("l:" + k, [])
_play = base.play


def play(a, league, scen, arm, out):
    room, _ = base.SCEN[scen]
    if not room.startswith("l:"):
        return _play(a, league, scen, arm, out)
    lineup, suite = LROOMS[room[2:]]
    args = [league, "--games", str(a.games), "--seed", str(a.seed), "--out", str(out), "--suite", suite,
            "--preset", "finals", "--ticks", "500", "--map-visible", "--lineup", arm + ":1+" + lineup] + a.extra.split()
    env = {k: v for k, v in os.environ.items() if not k.startswith("LAB_PARAM_")}
    env.setdefault("GOGC", "800")
    r = subprocess.run(args, cwd=base.REPO / "bot", stdout=subprocess.PIPE, stderr=subprocess.STDOUT, text=True, env=env)
    if r.returncode:
        print(" ".join(args)); print(r.stdout[-4000:]); raise SystemExit(r.returncode)


base.play = play


def dumpstat(argv: list[str]) -> int:
    """Runs each arm with --trace and counts our stores' below-cost ticks (price < cheapest supplier price) and
    deep-dump ticks (price <= half of it) per game: vortex's report has no dump counter."""
    import argparse
    ap = argparse.ArgumentParser()
    ap.add_argument("--scen"); ap.add_argument("--arms"); ap.add_argument("--games", type=int, default=30)
    ap.add_argument("--seed", type=int, default=181100); ap.add_argument("--dumpstat", action="store_true")
    known = {o for act in ap._actions for o in act.option_strings}
    env = [(f"--{k[10:].lower().replace('_', '-')}", v) for k, v in sorted(os.environ.items()) if k.startswith("LAB_PARAM_")]
    a = ap.parse_args(argv + [x for o, v in env if o in known for x in (o, v)])
    a.extra = ""
    league = base.build_league()
    tmp = Path(tempfile.mkdtemp(prefix="c180d-"))
    for arm in a.arms.split(","):
        room, extra = base.SCEN[a.scen]
        out = tmp / "d.jsonl"
        args = [league, "--games", str(a.games), "--seed", str(a.seed), "--out", str(out), "--trace",
                "--room", room, "--lineup", arm] + extra
        env2 = {k: v for k, v in os.environ.items() if not k.startswith("LAB_PARAM_")}
        r = subprocess.run(args, cwd=base.REPO / "bot", stdout=subprocess.PIPE, stderr=subprocess.STDOUT, text=True, env=env2)
        if r.returncode:
            print(r.stdout[-3000:]); return r.returncode
        me = base.us_name(arm)
        with out.open() as f:
            for line in f:
                g = json.loads(line)
                i = next(k for k, h in enumerate(g["houses"]) if h["name"] == me)
                mn = g["minPrice"]
                below = deep = 0
                first = None
                for t in g["trace"]:
                    for o, p in zip(t["owner"], t["price"]):
                        if o == i and 0 <= p < mn:
                            below += 1
                            first = t["tick"] if first is None else first
                            if p <= 0.5 * mn:
                                deep += 1
                print("C180DUMP " + json.dumps({"scen": a.scen, "arm": arm, "seed": a.seed, "g": g["game"], "below": below,
                                                "deep": deep, "first": first, "rk": g["houses"][i]["rank"]}))
        out.unlink()
    return 0


if __name__ == "__main__":
    if "--dumpstat" in sys.argv or os.environ.get("LAB_PARAM_DUMPSTAT"):
        sys.exit(dumpstat(sys.argv[1:]))
    sys.exit(base.main())
