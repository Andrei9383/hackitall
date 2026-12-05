"""Rival intel v3 (cards #102, #103): what N copies of a rival cost spice, and how good the rival is itself.

    python3 team/reports/rival-v3/bench.py --field strong --copies 1 --rooms covaliu,covaliu-13e4 \
        --suite likely --ticks 500 --games 128 --seed 103100 --out DIR [--jitter 150 --clock-skew 100]

arena/gauntlet.py with another lineup, then team/reports/2026-12-05-rival-covaliu-rooms.py on its output (spice's
paired TOTAL-score change vs the control room on the same games, 95 % interval, DNQ, tails; the rival's own
houses: score, rank, stores, paid). Two fields:

  gauntlet  the gauntlet's field (#75/#89 numbers are comparable): N rival copies replace N of the 5
            vanilla-opus-v2 houses.
  strong    the strong 20-house field of the rusher report (#99), closest to Sunday:
            spice:1 + vanilla-gemini-v3:3 + vanilla-opus-v3:3 + vanilla-gemini-v2:3 + vanilla-opus-v2:4 +
            vanilla-gemini:2 + vanilla-opus:1 + sniper:1 + whale:1 + creeper:1; N rival copies (<= 4) replace N of
            the vanilla-opus-v2 houses.

Stdlib only.
"""
from __future__ import annotations

import subprocess
import sys
from pathlib import Path

HERE = Path(__file__).resolve().parent
REPO = HERE.parents[2]
sys.path.insert(0, str(REPO / "arena"))
import gauntlet  # noqa: E402

STRONG_REST = "vanilla-gemini-v3:3+vanilla-opus-v3:3+vanilla-gemini-v2:3+vanilla-gemini:2+vanilla-opus:1+sniper:1+whale:1+creeper:1"


def main(argv: list[str]) -> int:
    copies, field, rest, out = 4, "gauntlet", [], None
    it = iter(argv)
    for a in it:
        if a == "--copies":
            copies = int(next(it))
        elif a == "--field":
            field = next(it)
        elif a == "--out":
            out = next(it)
            rest += ["--out", out]
        else:
            rest.append(a)
    if field not in ("gauntlet", "strong"):
        raise SystemExit("--field gauntlet|strong")
    if not 1 <= copies <= (5 if field == "gauntlet" else 4):
        raise SystemExit("--copies out of range for the field")
    if not out:
        raise SystemExit("--out DIR is required (the rooms report reads it)")
    orig = gauntlet.lineup

    def lineup(room: str, us: str) -> str:
        entry, _ = gauntlet.us_entry(us)
        if field == "gauntlet":
            if room in (gauntlet.CONTROL, gauntlet.MIRROR):
                return orig(room, us)
            adv = gauntlet.us_entry(room)[0]
            filler = f"+{gauntlet.FILLER}:{5 - copies}" if copies < 5 else ""
            return (f"{entry}:1+vanilla-gemini-v2:5+{adv}:{copies}{filler}+vanilla-gemini:3+vanilla-opus:2+creeper:1"
                    f"+profitmax:1+scavenger:1+sniper:1")
        if room == gauntlet.CONTROL:
            mid = f"{gauntlet.FILLER}:4"
        else:
            adv = gauntlet.us_entry(room)[0]
            mid = f"{adv}:{copies}" + (f"+{gauntlet.FILLER}:{4 - copies}" if copies < 4 else "")
        return f"{entry}:1+{mid}+{STRONG_REST}"

    gauntlet.lineup = lineup
    print(f"[rival-v3] field {field}, {copies} rival copies per room", flush=True)
    rc = gauntlet.main(rest)
    if rc:
        return rc
    r = subprocess.run([sys.executable, str(REPO / "team/reports/2026-12-05-rival-covaliu-rooms.py"), out])
    return r.returncode


if __name__ == "__main__":
    sys.exit(main(sys.argv[1:]))
