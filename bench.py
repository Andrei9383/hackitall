"""Benchmark runner for card #33: runs bot/cmd/league via toolchain.go() across named presets."""
from __future__ import annotations

import argparse
import os
import subprocess
import sys
from pathlib import Path

REPO = Path(__file__).resolve().parent
sys.path.insert(0, str(REPO / "arena"))
import toolchain  # noqa: E402

MIXED15 = (
    "spice:2,vanilla-gemini-v2:2,vanilla-opus-v2:2,vanilla-gemini:2,vanilla-opus:2,"
    "sniper:1,whale:1,dumper:1,follower:1,halfres:1,bargain:1,flipper:1,filler:1,baseline:1,ref:1"
)
SHARK = "spice:4,vanilla-gemini-v2:4,vanilla-opus-v2:4,vanilla-gemini:4,vanilla-opus:4"

SUITE_GAMES = {
    "finals40": 160,   # 16 maps x 10 variants
    "realistic": 240,  # 24 maps x 10 variants
    "likely": 160,     # 8 maps x 20 variants
    "all": 168,        # 84 maps x 2 variants
}

SETTING_FLAGS = {
    "hide_ticks": ["--hide-ticks"],
    "map_visible": ["--map-visible"],
    "bal_50k": ["--set", "startingBalance=50000"],
    "bal_200k": ["--set", "startingBalance=200000"],
    "k_22": ["--set", "demandElasticityK=2.2"],
    "k_40": ["--set", "demandElasticityK=4.0"],
    "pen_50": ["--set", "contractCancelPenaltyPercent=50"],
    "pub_vis": ["--set", "publicStoreVisibility=true"],
}

LINEUP_PRESETS = {
    "mixed15": MIXED15,
    "mixed15_gem2": (
        "vanilla-gemini-v2:2,spice:2,vanilla-opus-v2:2,vanilla-gemini:2,vanilla-opus:2,"
        "sniper:1,whale:1,dumper:1,follower:1,halfres:1,bargain:1,flipper:1,filler:1,baseline:1,ref:1"
    ),
    "mixed15_opus2": (
        "vanilla-opus-v2:2,spice:2,vanilla-gemini-v2:2,vanilla-gemini:2,vanilla-opus:2,"
        "sniper:1,whale:1,dumper:1,follower:1,halfres:1,bargain:1,flipper:1,filler:1,baseline:1,ref:1"
    ),
    "mixed15_gem1": (
        "vanilla-gemini:2,spice:2,vanilla-gemini-v2:2,vanilla-opus-v2:2,vanilla-opus:2,"
        "sniper:1,whale:1,dumper:1,follower:1,halfres:1,bargain:1,flipper:1,filler:1,baseline:1,ref:1"
    ),
    "shark": SHARK,
    "h2h_spice_gem2": "spice:10,vanilla-gemini-v2:10",
    "h2h_spice_opus2": "spice:10,vanilla-opus-v2:10",
    "h2h_spice_gem1": "spice:10,vanilla-gemini:10",
    "h2h_gem2_opus2": "vanilla-gemini-v2:10,vanilla-opus-v2:10",
    "h2h_gem2_gem1": "vanilla-gemini-v2:10,vanilla-gemini:10",
    "h2h_opus2_gem1": "vanilla-opus-v2:10,vanilla-gemini:10",
}


def main() -> int:
    ap = argparse.ArgumentParser()
    ap.add_argument("--lineup", default="mixed15")
    ap.add_argument("--suite", default="finals40")
    ap.add_argument("--ticks", type=int, default=500)
    ap.add_argument("--setting", default="default")
    ap.add_argument("--games", type=int, default=0)
    ap.add_argument("--seed", type=int, default=1)
    args = ap.parse_args()

    lineup = LINEUP_PRESETS.get(args.lineup, args.lineup)
    cmd = [str(toolchain.go()), "run", "./cmd/league", "--lineup", lineup, "--seed", str(args.seed)]

    if args.setting == "scenarios":
        games = args.games or 200
        cmd += ["--scenarios", "--games", str(games)]
    else:
        games = args.games or SUITE_GAMES.get(args.suite, 160)
        cmd += ["--suite", args.suite, "--games", str(games), "--ticks", str(args.ticks)]
        if args.setting != "default":
            if args.setting not in SETTING_FLAGS:
                raise SystemExit(f"unknown setting preset: {args.setting}")
            cmd += SETTING_FLAGS[args.setting]

    print(f"[bench] lineup={args.lineup} suite={args.suite} ticks={args.ticks} setting={args.setting} games={games}", flush=True)
    env = toolchain.go_env()
    if "LAB_CPUS" in os.environ:
        cmd += ["--workers", os.environ["LAB_CPUS"]]
    return subprocess.run(cmd, cwd=REPO / "bot", env=env).returncode


if __name__ == "__main__":
    raise SystemExit(main())
