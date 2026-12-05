"""Card #95: pair the arms of team/reports/95/run.py game by game from saved lab logs and print the tables.

    python3 team/reports/95/analyze.py logs/*.txt [--base base] [--group means=control,covaliu,...]

Each log is `lab logs <run>` of one run.py run: the arm is read from gauntlet's "gauntlet: us=…" line ("spice" =
base, "spice@…/c95-Bs.json" = c95-Bs), the games from its PG95 lines. Games are keyed by (suite, seed, room, T,
game): two arms with the same key played the same game. Every effect is the paired change of TOTAL score,
(sum variant - sum base) / sum base, with a 95 % Student-t interval over per-game differences
(arena/gauntlet.py total_interval); a group of rooms is pooled per game first (the rooms share seeds), so its
interval is over games, not room-games. Tails: games of a non-control room below -25 % of the BASE arm's control
score in the same game (gauntlet's A/B convention), variant vs base; "tails own" against each arm's own control.

Sections: per (suite, seed, T) and variant, the room table and the pooled groups; finals40 games split by the map's
drill capacity / demand (< 1 = tight); the premium telemetry per arm (per game: premium spend and its classes,
share of contract spend, source split from spice's report). Stdlib only.
"""
from __future__ import annotations

import argparse
import re
import sys
from collections import defaultdict
from pathlib import Path

REPO = Path(__file__).resolve().parents[3]
sys.path.insert(0, str(REPO / "arena"))
import gauntlet  # noqa: E402

# Drill capacity / demand of the suite maps (bot/cmd/mapgen --suite list, cap/d column).
CAPD = {"finals40-01": 1.25, "finals40-02": 1.25, "finals40-03": 1.22, "finals40-04": 0.61, "finals40-05": 0.50,
        "finals40-06": 1.83, "finals40-07": 0.75, "finals40-08": 1.16, "finals40-09": 1.16, "finals40-10": 1.05,
        "finals40-11": 1.02, "finals40-12": 1.16, "finals40-13": 1.11, "finals40-14": 1.16, "finals40-15": 0.86,
        "finals40-16": 1.27, "scarce": 0.33, "starved": 0.11, "one-drill-scarce": 0.55, "glut": 4.98}
TAIL = -0.25


def arm_of(entry: str) -> str:
    name, at, path = entry.partition("@")
    return Path(path).stem if at else ("base" if name == "spice" else name)


def load(paths: list[str]):
    """games[(suite, seed, room, T, game)][arm] = row; header fields; runs per arm."""
    games: dict[tuple, dict[str, dict]] = defaultdict(dict)
    fields: list[str] = []
    runs = defaultdict(list)
    for p in paths:
        arm, net = None, ""
        for line in open(p, errors="replace"):
            m = re.match(r"gauntlet: us=(\S+) \(", line)
            if m:
                arm = arm_of(m.group(1))
                net = "jit" if "jitter" in line else ""
                runs[arm].append(Path(p).name)
                continue
            if line.startswith("PG95H "):
                fields = line.split()[1:]
                continue
            if not line.startswith("PG95 "):
                continue
            if arm is None:
                raise SystemExit(f"{p}: PG95 lines before the gauntlet header")
            parts = line.split()
            suite, seed, room, t, g, mp = parts[1:7]
            row = dict(zip(fields, (float(x) for x in parts[7:])))
            row["map"] = mp
            games[(suite + net, int(seed), room, int(t), int(g))][arm] = row
    return games, fields, runs


def ci(pairs_) -> str:
    return fmt(*gauntlet.total_interval(pairs_)) if pairs_ else "-"


def fmt(tot, lo, hi) -> str:
    if lo is None:
        return f"{100 * tot:+.1f}% [n/a]"
    return f"{100 * tot:+.1f}% [{100 * lo:+.1f}, {100 * hi:+.1f}]"


def pairs(games, keys, var, base, field="score"):
    return [(games[k][var][field], games[k][base][field]) for k in keys if var in games[k] and base in games[k]]


def pooled(games, cells, var, base):
    """Per game (suite, seed, T, game): scores summed over the rooms in cells; only games every room has for both."""
    su, sb, cnt = defaultdict(float), defaultdict(float), defaultdict(int)
    for k in cells:
        if var in games[k] and base in games[k]:
            g = (k[0], k[1], k[3], k[4])
            su[g] += games[k][var]["score"]
            sb[g] += games[k][base]["score"]
            cnt[g] += 1
    need = max(cnt.values()) if cnt else 0
    return [(su[g], sb[g]) for g in sorted(su) if cnt[g] == need]


def tails(games, keys, arm, base):
    n = 0
    for k in keys:
        if k[2] == "control" or arm not in games[k]:
            continue
        ck = (k[0], k[1], "control", k[3], k[4])
        if base not in games.get(ck, {}):
            continue
        ref = games[ck][base]["score"]
        if (games[k][arm]["score"] - ref) / max(1.0, ref) < TAIL:
            n += 1
    return n


def main() -> int:
    ap = argparse.ArgumentParser()
    ap.add_argument("logs", nargs="+")
    ap.add_argument("--base", default="base")
    ap.add_argument("--by-room", action="store_true", help="premium telemetry per room too")
    ap.add_argument("--by-map", action="store_true", help="paired change per map")
    ap.add_argument("--group", action="append", default=[],
                    help="name=room,room: a pooled group (default: means = control + the rival rooms)")
    a = ap.parse_args()
    games, fields, runs = load(a.logs)
    groups = {"means": ["control", "covaliu", "covaliu-notoken", "gta67", "gta67-v2"]}
    for gdef in a.group:
        n, _, rooms = gdef.partition("=")
        groups[n] = rooms.split(",")
    arms = sorted({arm for v in games.values() for arm in v})
    variants = [x for x in arms if x != a.base]
    print(f"arms: {', '.join(f'{x} ({len(runs[x])} runs)' for x in arms)}; base = {a.base}\n")

    cells = sorted({(k[0], k[1], k[3]) for k in games})
    for suite, seed, t in cells:
        keys = [k for k in games if (k[0], k[1], k[3]) == (suite, seed, t)]
        rooms = sorted({k[2] for k in keys}, key=lambda r: (r != "control", r))
        ng = len({k[4] for k in keys})
        print(f"== {suite} seed {seed} T={t}: {len(rooms)} rooms x {ng} games")
        hdr = f"{'room':16s}" + "".join(f"{v:>26s}" for v in variants)
        print(hdr)
        for room in rooms:
            rk = [k for k in keys if k[2] == room]
            line = f"{room:16s}"
            for v in variants:
                line += f"{ci(pairs(games, rk, v, a.base)):>26s}"
            print(line)
        for gname, grooms in list(groups.items()) + [("all rooms", rooms)]:
            gk = [k for k in keys if k[2] in grooms]
            if len({k[2] for k in gk}) < 2 and gname != "all rooms":
                continue
            line = f"{'[' + gname + ']':16s}"
            for v in variants:
                line += f"{ci(pooled(games, gk, v, a.base)):>26s}"
            print(line)
        have = {v: any(v in games[k] for k in keys) for v in variants}
        line = f"{'tails<-25%':16s}"
        for v in variants:
            line += f"{f'{tails(games, keys, v, a.base)} vs {tails(games, keys, a.base, a.base)}' if have[v] else '-':>26s}"
        print(line + "  (vs base control)")
        line = f"{'tails own':16s}"
        for v in variants:
            line += f"{f'{tails(games, keys, v, v)} vs {tails(games, keys, a.base, a.base)}' if have[v] else '-':>26s}"
        print(line + "  (vs own control)")
        line = f"{'score base':16s}"
        ctl = [k for k in keys if k[2] == "control" and a.base in games[k]]
        if ctl:
            print(line + f"{sum(games[k][a.base]['score'] for k in ctl) / len(ctl):>26,.0f}  (control mean)")
        print()

    # Map tightness (finals40 / supply): control room and all rooms pooled.
    print("== by drill capacity / demand of the map (cap/d < 1 = tight), every room pooled per game")
    for suite, seed, t in cells:
        keys = [k for k in games if (k[0], k[1], k[3]) == (suite, seed, t)]
        for label, sel in (("tight <1", lambda c: c < 1), ("normal >=1", lambda c: c >= 1)):
            sk = [k for k in keys if any(sel(CAPD.get(games[k][x]["map"], 9)) for x in games[k])]
            if not sk or not any(v in games[k] for k in sk for v in variants):
                continue
            n = len({(k[4]) for k in sk})
            line = f"{suite} seed {seed} T={t} {label:10s} ({n:3d} games)"
            for v in variants:
                line += f"  {v}: {ci(pooled(games, sk, v, a.base))}"
            print(line)
    print()

    if a.by_map:
        print("== by map, every room pooled per game (cap/d from mapgen)")
        for suite, seed, t in cells:
            keys = [k for k in games if (k[0], k[1], k[3]) == (suite, seed, t)]
            maps = sorted({games[k][x]["map"] for k in keys for x in games[k]})
            for mp in maps:
                sk = [k for k in keys if any(games[k][x]["map"] == mp for x in games[k])]
                n = len({k[4] for k in sk})
                line = f"{suite} T={t} {mp:18s} cap/d {CAPD.get(mp, float('nan')):4.2f} ({n:3d} games)"
                for v in variants:
                    line += f"  {v}: {ci(pooled(games, sk, v, a.base))}"
                print(line)
        print()

    # Premium telemetry per arm (per game means of our house; every cell pooled).
    print("== premium telemetry per arm (per game, our house; T and suite as labelled)")
    tcells = [(c, None) for c in cells]
    if a.by_room:
        tcells += [(c, r) for c in cells for r in sorted({k[2] for k in games if (k[0], k[1], k[3]) == c})]
    for (suite, seed, t), room in tcells:
        keys = [k for k in games if (k[0], k[1], k[3]) == (suite, seed, t) and (room is None or k[2] == room)]
        print(f"-- {suite} seed {seed} T={t}" + (f" room {room}" if room else ""))
        print(f"{'arm':12s} {'games':>6s} {'contract':>10s} {'premium':>9s} {'%contr':>7s} {'idle':>6s} {'decis':>6s} "
              f"{'missed':>6s} {'t0':>8s} {'t0dec':>7s} {'bump':>8s} {'busy':>8s} {'offer':>8s} {'missPrem':>8s} "
              f"{'expiredQ':>8s} {'cancelPen':>9s} {'qTicks':>7s} {'fieldPrem/house':>15s}")
        for arm in arms:
            rows = [games[k][arm] for k in keys if arm in games[k]]
            if not rows:
                continue
            n = len(rows)
            m = lambda f: sum(r.get(f, 0) for r in rows) / n
            ps = m("tel.premiumSpend")
            sh = lambda f: (100 * m(f) / ps) if ps else 0
            print(f"{arm:12s} {n:6d} {m('tel.contractSpend'):10,.0f} {ps:9,.0f} "
                  f"{100 * ps / max(1, m('tel.contractSpend')):6.2f}% {sh('tel.premiumIdle'):5.0f}% "
                  f"{sh('tel.premiumDecisive'):5.0f}% {sh('tel.premiumMissed'):5.0f}% {m('tel.premiumT0'):8,.0f} "
                  f"{m('tel.premiumT0Decisive'):7,.0f} {m('rep.premium_bump'):8,.0f} {m('rep.premium_busy'):8,.0f} "
                  f"{m('rep.premium_offer'):8,.0f} {m('rep.premium_miss'):8,.0f} {m('tel.expiredInQueue'):8,.0f} "
                  f"{m('tel.cancelPenalty'):9,.0f} {m('tel.queuedTicks'):7,.0f} {m('field_premium') / 19:15,.0f}")
        print()
    return 0


if __name__ == "__main__":
    sys.exit(main())
