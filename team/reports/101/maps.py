"""Card #101: per-map table of the arms of team/reports/95/run.py runs (saved `lab logs <run>` files).

    python3 team/reports/101/maps.py logs/*.txt [--base base] [--suite supply] [--rooms all]

Reads the same PG95 lines as team/reports/95/analyze.py (its loader). Per (suite, seed, T) and map: the games, then
per arm the mean rank of our house over the room-games of that map, the paired change of total score vs the base
arm with its 95 % interval (rooms pooled per game first, as analyze.py does), and how many of the room-games are
bit-identical to the base arm (same score, rank, contract spend, premium spend: the arm did not change that game).
For the PremSwitch arm the identical share says on which maps the switch fired. Stdlib only.
"""
from __future__ import annotations

import argparse
import sys
from collections import defaultdict
from pathlib import Path

HERE = Path(__file__).resolve().parent
sys.path.insert(0, str(HERE.parent / "95"))
import analyze  # noqa: E402  (team/reports/95/analyze.py: load, pooled, ci)

SAME = ("score", "rank", "tel.contractSpend", "tel.premiumSpend")


def main() -> int:
    ap = argparse.ArgumentParser()
    ap.add_argument("logs", nargs="+")
    ap.add_argument("--base", default="base")
    ap.add_argument("--suite", default="", help="only this suite (prefix match, e.g. supply)")
    ap.add_argument("--rooms", default="all", help="all | room,room: the rooms pooled")
    a = ap.parse_args()
    games, _, runs = analyze.load(a.logs)
    arms = sorted({x for v in games.values() for x in v}, key=lambda x: (x != a.base, x))
    print("arms: " + ", ".join(f"{x} ({len(runs[x])} runs)" for x in arms) + f"; base = {a.base}\n")
    cells = sorted({(k[0], k[1], k[3]) for k in games if k[0].startswith(a.suite)})
    for suite, seed, t in cells:
        keys = [k for k in games if (k[0], k[1], k[3]) == (suite, seed, t)]
        if a.rooms != "all":
            keys = [k for k in keys if k[2] in a.rooms.split(",")]
        bymap = defaultdict(list)
        for k in keys:
            mp = next(iter(games[k].values()))["map"]
            bymap[mp].append(k)
        rooms = sorted({k[2] for k in keys})
        print(f"== {suite} seed {seed} T={t}: rooms {','.join(rooms)}")
        hdr = f"{'map':20s} {'n':>4s}" + "".join(f" {x[:22]:>40s}" for x in arms)
        print(hdr)
        print(f"{'':20s} {'':>4s}" + "".join(f" {'rank | total vs base [95%] | same':>40s}" for _ in arms))
        for mp in sorted(bymap) + ["ALL"]:
            mk = keys if mp == "ALL" else bymap[mp]
            ng = len({k[4] for k in mk})
            line = f"{mp:20s} {ng:4d}"
            for x in arms:
                rows = [games[k][x] for k in mk if x in games[k]]
                if not rows:
                    line += f" {'-':>40s}"
                    continue
                rank = sum(r["rank"] for r in rows) / len(rows)
                if x == a.base:
                    score = sum(r["score"] for r in rows) / len(rows)
                    line += f" {f'{rank:4.1f} | score {score:,.0f}':>40s}"
                    continue
                tot = analyze.ci(analyze.pooled(games, mk, x, a.base))
                same = sum(1 for k in mk if x in games[k] and a.base in games[k] and
                           all(games[k][x].get(f) == games[k][a.base].get(f) for f in SAME))
                line += f" {f'{rank:4.1f} | {tot} | {same}/{len(rows)}':>40s}"
            print(line)
        print()
    return 0


if __name__ == "__main__":
    sys.exit(main())
