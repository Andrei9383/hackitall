"""Build one of our Go commands (bot/cmd/<name>) with the arena toolchain and run it in bot/.

    python3 arena/gorun.py league --lineup spice:1+vanilla-opus:19 --games 2000
    python3 arena/gorun.py tune --generations 30

On the lab every --grid parameter becomes a flag: --grid games=500 -> --games 500, --grid ticks=50,300 -> --ticks …
(a lineup uses + between entries, since the lab splits grid values on commas). $LAB_CPUS sizes the worker pool.
--grid gogc=N sets the GOGC environment variable instead (default here: 800).
"""
from __future__ import annotations

import os
import shutil
import subprocess
import sys
from pathlib import Path

sys.path.insert(0, str(Path(__file__).resolve().parent))
import toolchain  # noqa: E402


def main() -> int:
    if len(sys.argv) < 2:
        print(__doc__)
        return 2
    name, args = sys.argv[1], sys.argv[2:]
    exe = toolchain.build_go(toolchain.REPO / "bot", f"./cmd/{name}", toolchain.private_bin_dir() / name)
    env = dict(os.environ)
    for k, v in sorted(os.environ.items()):
        if k == "LAB_PARAM_GOGC":  # --grid gogc=N sets the Go GC target, not a flag
            env["GOGC"] = v
        elif k.startswith("LAB_PARAM_"):
            args += [f"--{k[10:].lower().replace('_', '-')}", v]
    # The simulator's live heap is tiny (tens of MB), so Go's default GOGC=100 collects constantly and the
    # workers stall: GOGC=800 measured ~1.8x more games/s (card #53). Memory stays far below the job's --mem.
    env.setdefault("GOGC", "800")
    print(f"[gorun] GOGC={env['GOGC']} {name} {' '.join(args)}", flush=True)
    try:
        return subprocess.call([str(exe), *args], cwd=toolchain.REPO / "bot", env=env)
    finally:
        shutil.rmtree(exe.parent, ignore_errors=True)


if __name__ == "__main__":
    sys.exit(main())
