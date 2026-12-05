"""Card #96: arena/gauntlet.py with three extra rooms for the whale flag (everything else unchanged).

    python3 team/reports/96/gauntlet96.py --us spice@bot/params/whaleflag-30.json --baseline spice \
        --rooms covaliu,covaliu-notoken,gta67,gta67-v2,gem6,field,nogem --ticks 500 --games 128 --seed 96000

Extra rooms (20 houses each, US = our seat):
  gem6   the gauntlet field with 6 vanilla-gemini-v3 (the bots with the "let the whale overpay" rule) in place of
         the 5 vanilla-opus-v2 and one vanilla-gemini: US + vanilla-gemini-v2:5 + vanilla-gemini-v3:6 +
         vanilla-gemini:2 + vanilla-opus:2 + creeper + profitmax + scavenger + sniper (11 rule bots of 19);
  field  the expected Sunday field of the sabotage analysis: US + covaliu + gta67 + vanilla-gemini-v3:3 +
         vanilla-opus-v3:3 + vanilla-gemini-v2:3 + vanilla-opus-v2:3 + vanilla-gemini:2 + vanilla-opus:2 + ref
         (6 rule bots of 19);
  nogem  the same field with no rule bot (gemini-v2/v3 replaced by opus-v3/v2): what the flag costs if the
         real field has no such rule: US + covaliu + gta67 + vanilla-opus-v3:6 + vanilla-opus-v2:6 +
         vanilla-gemini:2 + vanilla-opus:2 + ref.
Every other room is gauntlet.py's (control and the 4-copy adversary rooms: 5 vanilla-gemini-v2 in each). Judge
by the A/B "total" columns (ab_total). Stdlib only.
"""
from __future__ import annotations

import io
import re
import sys
from pathlib import Path

sys.path.insert(0, str(Path(__file__).resolve().parents[3] / "arena"))
import gauntlet  # noqa: E402

EXTRA = {
    "gem6": "{us}:1+vanilla-gemini-v2:5+vanilla-gemini-v3:6+vanilla-gemini:2+vanilla-opus:2+creeper:1+profitmax:1"
            "+scavenger:1+sniper:1",
    "field": "{us}:1+covaliu:1+gta67:1+vanilla-gemini-v3:3+vanilla-opus-v3:3+vanilla-gemini-v2:3+vanilla-opus-v2:3"
             "+vanilla-gemini:2+vanilla-opus:2+ref:1",
    "nogem": "{us}:1+covaliu:1+gta67:1+vanilla-opus-v3:6+vanilla-opus-v2:6+vanilla-gemini:2+vanilla-opus:2+ref:1",
}


GRID_ONLY = {"--cell", "--v"}  # lab grid names that only label a run (dropped if the lab passes them as flags)


class Tee(io.TextIOBase):
    def __init__(self, out):
        self.out, self.buf = out, io.StringIO()

    def write(self, s):
        self.out.write(s)
        self.buf.write(s)
        return len(s)

    def flush(self):
        self.out.flush()


def room_metrics(text: str) -> list[str]:
    """LAB_METRIC ab_<room>_t<T> / _lo / _hi from the A/B tables' total columns (the run list then shows them)."""
    out, t = [], None
    for line in text.splitlines():
        m = re.match(r"A/B T=(\d+):", line)
        if m:
            t = m.group(1)
            continue
        m = re.match(r"(\S+)\s+[\d,]+\s+[\d,]+\s+.*?([+-]\d+\.\d)%\s+\[([+-]\d+\.\d)%, ([+-]\d+\.\d)%\]\s*$", line)
        if t and m:
            key = re.sub(r"[^A-Za-z0-9]+", "_", m.group(1))
            tot, lo, hi = (float(x) / 100 for x in m.groups()[1:])
            out += [f"LAB_METRIC ab_{key}_t{t}={tot:.4f}", f"LAB_METRIC ab_{key}_t{t}_lo={lo:.4f}",
                    f"LAB_METRIC ab_{key}_t{t}_hi={hi:.4f}"]
    return out


def main(argv: list[str]) -> int:
    clean, it = [], iter(argv)
    for x in it:
        if x in GRID_ONLY:
            next(it, None)
        elif x.split("=", 1)[0] not in GRID_ONLY:
            clean.append(x)
    orig = gauntlet.lineup

    def lineup(room: str, us: str) -> str:
        if room in EXTRA:
            return EXTRA[room].format(us=gauntlet.us_entry(us)[0])
        return orig(room, us)

    gauntlet.lineup = lineup
    tee = Tee(sys.stdout)
    sys.stdout = tee
    try:
        rc = gauntlet.main(clean)
    finally:
        sys.stdout = tee.out
    print("\n".join(room_metrics(tee.buf.getvalue())))
    return rc


if __name__ == "__main__":
    sys.exit(main(sys.argv[1:]))
