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


def _cgroup_mem_limit_bytes() -> int | None:
    """Return the container cgroup memory limit in bytes, or None if unlimited/unavailable."""
    for path in ("/sys/fs/cgroup/memory.max", "/sys/fs/cgroup/memory/memory.limit_in_bytes"):
        try:
            raw = Path(path).read_text().strip()
        except OSError:
            continue
        if not raw or raw == "max":
            continue
        try:
            val = int(raw)
        except ValueError:
            continue
        if 128 * 1024 * 1024 <= val < (1 << 50):
            return val
    return None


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
    # The simulator's live heap is tiny on simple rooms, so Go's default GOGC=100 collects constantly and
    # workers stall: GOGC=800 measured ~1.8x more games/s (card #53). Cap with GOMEMLIMIT at 80% of the
    # cgroup limit so heavy rooms (e.g. finals + v3 bots) trigger GC before hitting the OOM killer (#69).
    env.setdefault("GOGC", "800")
    if "GOMEMLIMIT" not in env:
        if limit := _cgroup_mem_limit_bytes():
            env["GOMEMLIMIT"] = f"{int(limit * 0.80)}B"
    lim_tag = f" GOMEMLIMIT={env['GOMEMLIMIT']}" if "GOMEMLIMIT" in env else ""
    print(f"[gorun] GOGC={env['GOGC']}{lim_tag} {name} {' '.join(args)}", flush=True)
    try:
        return subprocess.call([str(exe), *args], cwd=toolchain.REPO / "bot", env=env)
    finally:
        shutil.rmtree(exe.parent, ignore_errors=True)


if __name__ == "__main__":
    sys.exit(main())
