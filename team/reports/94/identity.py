"""Card #94: are two (league binary, entry) arms the same player? Plays the same games with both and compares every
house of every game (score, rank, stores, customers; our seat by position in the lineup, rivals by name).

    python3 team/reports/94/identity.py --a BIN_A:spice --b BIN_B:spice-efde523 --room control --games 32 \
        --ticks 500 --suite finals40 --seed 94900 [--jitter J --clock-skew S]

Prints ALL IDENTICAL or the number of games that differ (and the first few differences); exit 0 either way.
Used for: (1) the hybrid's spice-<commit> == the old binary's spice (hybrid build is faithful and the sim/rivals
did not change for that room), (2) the hybrid's spice == a plain build of this checkout, (3) a negative control
(spice vs spice-<commit> must differ). Stdlib only.
"""
from __future__ import annotations

import argparse
import json
import subprocess
import sys
import tempfile
from pathlib import Path

sys.path.insert(0, str(Path(__file__).resolve().parent))
import league94 as L  # noqa: E402


def play(binary: str, entry: str, a, out: Path) -> dict[int, dict]:
    cmd = [binary, "--lineup", L.lineup(a.room, entry), "--suite", a.suite, "--preset", "finals", "--map-visible",
           "--ticks", str(a.ticks), "--games", str(a.games), "--seed", str(a.seed), "--out", str(out)]
    if a.jitter:
        cmd += ["--jitter", str(a.jitter)]
    if a.clock_skew:
        cmd += ["--clock-skew", str(a.clock_skew)]
    subprocess.run(cmd, check=True, capture_output=True, text=True, cwd=L.REPO)
    us = L.us_name(entry)
    games = {}
    for line in out.read_text().splitlines():
        if line.strip():
            g = json.loads(line)
            games[g["game"]] = {("US" if h["name"] == us else h["name"]):
                                (h["score"], h.get("rank"), h.get("stores"), h.get("customers")) for h in g["houses"]}
    return games


def main() -> int:
    ap = argparse.ArgumentParser(description=__doc__.split("\n")[0])
    ap.add_argument("--a", required=True, help="BINARY:ENTRY")
    ap.add_argument("--b", required=True, help="BINARY:ENTRY")
    ap.add_argument("--room", default="control")
    ap.add_argument("--suite", default="finals40")
    ap.add_argument("--ticks", type=int, default=500)
    ap.add_argument("--games", type=int, default=32)
    ap.add_argument("--seed", type=int, default=94900)
    ap.add_argument("--jitter", type=int, default=0)
    ap.add_argument("--clock-skew", type=int, default=0)
    a = ap.parse_args()
    with tempfile.TemporaryDirectory() as d:
        ga = play(*a.a.rsplit(":", 1), a, Path(d) / "a.jsonl")
        gb = play(*a.b.rsplit(":", 1), a, Path(d) / "b.jsonl")
    diff = [k for k in sorted(ga) if ga[k] != gb.get(k)]
    usdiff = [k for k in sorted(ga) if ga[k].get("US") != gb.get(k, {}).get("US")]
    head = f"identity {a.room} {a.suite} T={a.ticks} seed={a.seed} games={len(ga)}: {a.a} vs {a.b}:"
    if not diff and len(ga) == len(gb):
        print(head, "ALL IDENTICAL (every house of every game)")
    else:
        print(head, f"{len(diff)} games differ ({len(usdiff)} in our seat)")
        for k in diff[:3]:
            print(f"  g{k}: US {ga[k].get('US')} vs {gb[k].get('US')}")
    return 0


if __name__ == "__main__":
    sys.exit(main())
