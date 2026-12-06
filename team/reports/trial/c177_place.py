"""Card #177: c172_place.py plus escalation / Sunday-unknown scenarios (rivals bid hotter than practice game 20).

    python3 team/reports/trial/c177_place.py --scen e-pb20-p25 --games 100 --seed 177100 \
        --arms vortex@params/vortex-sunday.json,vortex,spice@params/rc2c-fix30.json
    python3 team/reports/trial/c177_place.py --pool run1.log ...
"""
from __future__ import annotations

import sys
from pathlib import Path

sys.path.insert(0, str(Path(__file__).resolve().parent))
import c172_place as base  # noqa: E402

PB17_TRIAL = ["trial-regular-pb20", "trial-andrei", "trial-andrei-s2", "trial-sniper-pb20", "trial-regular-s2",
              "trial-andrei-pb20pi"]


def esc(names: list[str], v: int) -> list[str]:
    rel = f"params/c177/shift-p{v}.json"
    return ["--room-params", "+".join(f"{n}={rel}" for n in names)]



for v in (15, 25, 40):
    base.SCEN[f"e-pb20-p{v}"] = ("trialfield-pb20", esc(base.PB20_TRIAL, v))
    base.SCEN[f"e-pb20s-p{v}"] = ("trialfield-pb20-stress", esc(base.PB20S_TRIAL, v))
    base.SCEN[f"e-pb17-p{v}"] = ("trialfield-pb17", esc(PB17_TRIAL, v))
S40G12_TRIAL = ["trial-regular-s2", "trial-andrei", "trial-teamd-r", "trial-andrei-s2", "trial-moto2-s2", "trial-moto1",
                "trial-regular-s1"]
for v in (15, 25):
    base.SCEN[f"e-s40g12-p{v}"] = ("trialfield-s40-g12", esc(S40G12_TRIAL, v))
base.SCEN["b80-pb20"] = ("trialfield-pb20", ["--set", "startingBalance=80000"])
base.SCEN["b80-s40g12"] = ("trialfield-s40-g12", ["--set", "startingBalance=80000"])
base.SCEN["t200-pb20"] = ("trialfield-pb20", ["--ticks", "200"])
base.SCEN["t200-s40g12"] = ("trialfield-s40-g12", ["--ticks", "200"])

if __name__ == "__main__":
    raise SystemExit(base.main())
