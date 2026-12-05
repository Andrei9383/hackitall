"""Card #89: arena/gauntlet.py with N copies of the adversary instead of 4 (the 1-copy rooms of the covaliu v2 report).

    python3 team/reports/2026-12-05-rival-covaliu-v2-gauntlet.py --copies 1 --us spice --rooms covaliu,... [gauntlet flags]

Same field, games and pairing as the gauntlet; in an adversary room X:N replaces N of the 5 vanilla-opus-v2 houses
(X:N + vanilla-opus-v2:(5-N)). The control room is unchanged. --copies 4 is exactly arena/gauntlet.py. Stdlib only.
"""
from __future__ import annotations

import sys
from pathlib import Path

sys.path.insert(0, str(Path(__file__).resolve().parent.parent.parent / "arena"))
import gauntlet  # noqa: E402


def main(argv: list[str]) -> int:
    copies = 4
    rest = []
    it = iter(argv)
    for a in it:
        if a == "--copies":
            copies = int(next(it))
        elif a.startswith("--copies="):
            copies = int(a.split("=", 1)[1])
        else:
            rest.append(a)
    if not 1 <= copies <= 5:
        raise SystemExit("--copies must be 1..5")
    orig = gauntlet.lineup

    def lineup(room: str, us: str) -> str:
        if room in (gauntlet.CONTROL, gauntlet.MIRROR):
            return orig(room, us)
        entry, _ = gauntlet.us_entry(us)
        adv = gauntlet.us_entry(room)[0]
        filler = f"+{gauntlet.FILLER}:{5 - copies}" if copies < 5 else ""
        return (f"{entry}:1+vanilla-gemini-v2:5+{adv}:{copies}{filler}+vanilla-gemini:3+vanilla-opus:2+creeper:1"
                f"+profitmax:1+scavenger:1+sniper:1")

    gauntlet.lineup = lineup
    print(f"[v2-gauntlet] {copies} adversary copies per room", flush=True)
    return gauntlet.main(rest)


if __name__ == "__main__":
    sys.exit(main(sys.argv[1:]))
