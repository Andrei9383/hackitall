"""Card #83: arena/gauntlet.py with hidden game settings overridden (league --set), e.g. the rating scales of
the DB changelog (016-game-params.xml: fulfillmentRewardScale 0.03, stockoutPenaltyScale 0.125).

    python3 team/reports/c83/gauntlet_set.py --set fulfillmentRewardScale=0.03 --set stockoutPenaltyScale=0.125 \
        -- --us spice@bot/params/c83-scalecal.json --baseline spice --rooms whale,sniper --ticks 50,200,500

Everything after -- goes to gauntlet.py unchanged. On the lab, LAB_PARAM_* grid values go to gauntlet.py too.
Builds bot/cmd/league once and points gauntlet at a wrapper that appends the --set flags to every league call.
"""
from __future__ import annotations

import os
import shlex
import stat
import sys
from pathlib import Path

REPO = Path(__file__).resolve().parents[3]
sys.path.insert(0, str(REPO / "arena"))
import toolchain  # noqa: E402
import gauntlet  # noqa: E402


def main() -> int:
    args = sys.argv[1:]
    rest: list[str] = []
    if "--" in args:
        i = args.index("--")
        args, rest = args[:i], args[i + 1:]
    sets: list[str] = []
    while args:
        if args[0] == "--set" and len(args) > 1:
            sets += ["--set", args[1]]
            args = args[2:]
        else:
            raise SystemExit(f"gauntlet_set: unexpected argument {args[0]!r} (gauntlet flags go after --)")
    for k, v in sorted(os.environ.items()):  # lab --grid set=a=1+b=2 -> several --set
        if k == "LAB_PARAM_SET":
            for kv in v.split("+"):
                sets += ["--set", kv.replace(":", "=", 1)]
    d = toolchain.private_bin_dir()
    exe = toolchain.build_go(REPO / "bot", "./cmd/league", d / "league")
    wrapper = d / "league-set"
    wrapper.write_text("#!/bin/sh\nexec " + shlex.quote(str(exe)) + ' "$@" ' + " ".join(shlex.quote(s) for s in sets) + "\n")
    wrapper.chmod(wrapper.stat().st_mode | stat.S_IXUSR | stat.S_IXGRP | stat.S_IXOTH)
    print(f"[gauntlet_set] league {' '.join(sets) or '(no overrides)'}", file=sys.stderr, flush=True)
    argv = rest + ["--league-bin", str(wrapper)]
    argv += [x for k, v in sorted(os.environ.items()) if k.startswith("LAB_PARAM_") and k != "LAB_PARAM_SET"
             for x in (f"--{k[10:].lower().replace('_', '-')}", v)]
    return gauntlet.main(argv)


if __name__ == "__main__":
    sys.exit(main())
