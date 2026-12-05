"""Card #94 step 3 (tails): arena/gauntlet.py's 21 rooms with an older spice commit as the baseline, both arms in
one hybrid league binary (team/reports/94/hybrid.py), so the A/B is paired on identical rivals and sim.

    python3 team/reports/94/gauntlet94.py --baseline spice-efde523 --ticks 500 --jitter 10 --games 32 --seed 94600

Every other flag goes to arena/gauntlet.py unchanged (--us defaults to spice, --rooms to all 20 adversary rooms +
control). Read ab_total (and its interval) and the worst rooms: 21 rooms on the same games are ~2 independent rooms
(card #81), so this is for tails, not for the mean. Lab grid values arrive as LAB_PARAM_* like gauntlet.py.
"""
from __future__ import annotations

import os
import re
import sys
from pathlib import Path

HERE = Path(__file__).resolve().parent
sys.path.insert(0, str(HERE.parents[2] / "arena"))
sys.path.insert(0, str(HERE))
import gauntlet as G  # noqa: E402
import hybrid  # noqa: E402


def main() -> int:
    argv = sys.argv[1:] + [x for k, v in sorted(os.environ.items()) if k.startswith("LAB_PARAM_") and k != "LAB_PARAM_CELL"
                           for x in (f"--{k[10:].lower().replace('_', '-')}", v)]
    olds = sorted({m for x in argv for m in re.findall(r"^spice-([0-9a-f]{7,40})$", x)})
    out = Path(os.environ.get("LAB_OUTPUT_DIR") or "/tmp") / f"league-hybrid-{os.getpid()}"
    exe = hybrid.build(olds, out)
    return G.main(argv + ["--league-bin", str(exe)])


if __name__ == "__main__":
    sys.exit(main())
