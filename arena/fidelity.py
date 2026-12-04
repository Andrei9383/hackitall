"""Check the fast simulator against the real engine: play a real match, replay it in the simulator, compare.

    python3 arena/fidelity.py --seed 3            one check (odd seeds: Default map; even seeds: a generated scenario)
    lab submit <card> --run sim --cmd "python3 arena/fidelity.py --seed {seed}" --grid seed=1..8

The match (arena.py) has only houses running our binary (their live-driver logs are the record): spice plus a
mix of zoo strategies. bot/cmd/replay rebuilds the map and the auction outcome from the logs, replays every
accepted action after the same tick and in the server's order, and compares every tick: balances, scores,
ratings of every store, stock of every owned store. Prints the divergences and LAB_METRIC divergences=N
(0 = the simulator reproduced the match exactly).
"""
from __future__ import annotations

import argparse
import os
import subprocess
import sys
import time
from pathlib import Path

sys.path.insert(0, str(Path(__file__).resolve().parent))
import toolchain  # noqa: E402

REPO = toolchain.REPO
MIX = "zoo:vanilla-opus,baseline,whale,filler,dumper,halfres,follower,sniper,bargain,flipper"


def main() -> int:
    env = lambda k, d: os.environ.get(f"LAB_PARAM_{k.upper()}", d)  # noqa: E731
    ap = argparse.ArgumentParser(description=__doc__, formatter_class=argparse.RawDescriptionHelpFormatter)
    ap.add_argument("--seed", type=int, default=int(env("seed", 1)))
    ap.add_argument("--teams", type=int, default=int(env("teams", 8)))
    ap.add_argument("--ticks", type=int, default=int(env("ticks", 50)))
    ap.add_argument("--tick-ms", type=int, default=int(env("tick_ms", 500)), help="slower than the arena: fewer actions near a tick boundary")
    ap.add_argument("--scenario", type=int, default=int(env("scenario", -2)), help="-2: by seed parity, -1: Default map")
    ap.add_argument("--opponents", default=env("opponents", MIX))
    ap.add_argument("--out", default=os.environ.get("LAB_OUTPUT_DIR") or str(REPO / "arena-out" / f"fidelity-{time.strftime('%Y%m%d-%H%M%S')}"))
    a = ap.parse_args()

    scenario = a.scenario if a.scenario != -2 else (a.seed if a.seed % 2 == 0 else -1)
    out = Path(a.out)
    match = out / "match"
    cmd = [sys.executable, str(REPO / "arena" / "arena.py"), "--seed", str(a.seed), "--teams", str(a.teams),
           "--ticks", str(a.ticks), "--tick-ms", str(a.tick_ms), "--opponents", a.opponents, "--out", str(match)]
    if scenario >= 0:
        cmd += ["--scenario", str(scenario)]
    # The arena must not see our grid parameters (they would become bot flags).
    clean = {k: v for k, v in os.environ.items() if not k.startswith("LAB_PARAM_") and k not in ("LAB_METRICS", "LAB_OUTPUT_DIR")}
    print("[fidelity] " + " ".join(cmd[1:]), flush=True)
    r = subprocess.run(cmd, env=clean, stdout=subprocess.PIPE, stderr=subprocess.STDOUT, text=True)
    (out / "arena.txt").write_text(r.stdout)
    if r.returncode != 0:
        print(r.stdout[-4000:])
        print("LAB_METRIC divergences=-1")
        return 1
    print("\n".join(line for line in r.stdout.splitlines() if not line.startswith("LAB_METRIC")))
    time.sleep(1)  # bots flush their logs when the game finishes

    exe = toolchain.build_go(REPO / "bot", "./cmd/replay", toolchain.tools_dir() / "bin" / f"{os.getpid()}" / "replay")
    rr = subprocess.run([str(exe), "--match", str(match)], stdout=subprocess.PIPE, stderr=subprocess.STDOUT, text=True)
    print(rr.stdout)
    (out / "replay.txt").write_text(rr.stdout)
    if not any(line.startswith("LAB_METRIC divergences=") for line in rr.stdout.splitlines()):
        print("LAB_METRIC divergences=-1")
    return 0 if rr.returncode == 0 else 1


if __name__ == "__main__":
    sys.exit(main())
