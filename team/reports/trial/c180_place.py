"""Card #180: c174_place.py plus the #139 gauntlet rooms where plain vortex lost to spice (sunday-all.json on card/142).

    python3 team/reports/trial/c180_place.py --scen f40-adv --games 100 --seed 180200 \
        --arms vortex@params/vortex-sunday.json,vortex@params/vortex-c174.json,spice@params/rc2c-fix30.json
    python3 team/reports/trial/c174_place.py --pool run1.log ...   (pooling only knows c174 scenarios; use c180_place.py --pool)
"""
from __future__ import annotations

import os
import subprocess
import sys
from pathlib import Path

sys.path.insert(0, str(Path(__file__).resolve().parent))
import c174_place as base  # noqa: E402

# name -> (suite, lineup) ; preset finals, map visible, T=500 (as arena/gauntlet.py plays them)
GROOMS = {
    "f40/adversarial": ("finals40", "kamikaze:2+blitz:2+pebble:2+cornerer:2+unpriced:2+vanilla-gemini-v2:5+vanilla-opus-v2:4"),
    "lik/covaliu": ("likely", "covaliu:2+covaliu-open2:1+covaliu-hard:1+vanilla-gemini-v3:3+vanilla-gemini-v2:3"
                              "+vanilla-opus-v3:3+vanilla-opus-v2:3+vanilla-gemini:2+vanilla-opus:1"),
    "lik/strong": ("likely", "vanilla-gemini-v3:4+vanilla-gemini-v2:4+vanilla-opus-v3:4+vanilla-opus-v2:4+vanilla-gemini:2+vanilla-opus:1"),
    "lik/mixed": ("likely", "vanilla-gemini-v3:2+vanilla-gemini-v2:2+vanilla-opus-v3:2+vanilla-opus-v2:2+vanilla-gemini:1"
                            "+vanilla-opus:1+sniper:1+whale:1+dumper:1+follower:1+halfres:1+bargain:1+flipper:1+filler:1+ref:1"),
    "f40/covaliu": ("finals40", "covaliu:2+covaliu-open2:1+covaliu-hard:1+vanilla-gemini-v3:3+vanilla-gemini-v2:3"
                                "+vanilla-opus-v3:3+vanilla-opus-v2:3+vanilla-gemini:2+vanilla-opus:1"),
    "lik/rusher": ("likely", "rusher:2+vanilla-gemini-v3:4+vanilla-gemini-v2:3+vanilla-opus-v3:4+vanilla-opus-v2:3+vanilla-gemini:2+vanilla-opus:1"),
    "lik/ra7van": ("likely", "ra7van-v2:2+vanilla-gemini-v3:4+vanilla-gemini-v2:3+vanilla-opus-v3:4+vanilla-opus-v2:3+vanilla-gemini:2+vanilla-opus:1"),
    "tlike/strong": ("triallike", "vanilla-gemini-v3:4+vanilla-gemini-v2:4+vanilla-opus-v3:4+vanilla-opus-v2:4+vanilla-gemini:2+vanilla-opus:1"),
}
base.SCEN["lik-rusher"] = ("g:lik/rusher", [])
base.SCEN["lik-ra7van"] = ("g:lik/ra7van", [])
base.SCEN["tlike-strong"] = ("g:tlike/strong", [])
base.SCEN["div-likely"] = ("d:diverse-likely", [])
base.SCEN["lik-strong"] = ("g:lik/strong", [])
base.SCEN["lik-mixed"] = ("g:lik/mixed", [])
base.SCEN["f40-cov"] = ("g:f40/covaliu", [])
base.SCEN["f40-adv"] = ("g:f40/adversarial", [])
base.SCEN["lik-cov"] = ("g:lik/covaliu", [])
base.SCEN["scrim-t26"] = ("trialfield-scrim-t26", [])
base.SCEN["v2-sunday"] = ("trialfield-sunday-v2", [])

_play = base.play


def play(a, league: str, scen: str, arm: str, out: Path) -> None:
    room, extra = base.SCEN[scen]
    if room.startswith("d:"):
        args = [league, "--games", str(a.games), "--seed", str(a.seed), "--out", str(out), "--room", room[2:],
                "--preset", "finals", "--lineup", arm, "--ticks", "500", "--map-visible"]
    elif room.startswith("g:"):
        suite, lineup = GROOMS[room[2:]]
        args = [league, "--games", str(a.games), "--seed", str(a.seed), "--out", str(out), "--suite", suite,
                "--preset", "finals", "--lineup", f"{arm}:1+{lineup}", "--ticks", "500", "--map-visible"]
    else:
        return _play(a, league, scen, arm, out)
    args += extra + a.extra.split()
    env = {k: v for k, v in os.environ.items() if not k.startswith("LAB_PARAM_")}
    env.setdefault("GOGC", "800")
    r = subprocess.run(args, cwd=base.REPO / "bot", stdout=subprocess.PIPE, stderr=subprocess.STDOUT, text=True, env=env)
    if r.returncode != 0:
        print(" ".join(args))
        print(r.stdout[-4000:])
        raise SystemExit(r.returncode)


base.play = play

if __name__ == "__main__":
    raise SystemExit(base.main())
