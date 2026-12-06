"""Card #172 (copy of c171_place.py): placement of whole strategies (not just spice parameter files) as our seat, paired on the same games.

    python3 team/reports/trial/c171_place.py --scen pb20 --games 100 --seed 171100 \
        --arms "spice@params/c171-rc2c.json,vortex,spice@params/sunday-rc2b.json"
    python3 team/reports/trial/c171_place.py --pool run1.log run2.log ...     (pool C172 lines by scenario)
    python3 team/reports/trial/c171_place.py --list                          (the scenarios)

The first arm is the base: every other arm is compared with it game by game (same --seed and --games, so game i has
the same map, seats, latencies and clocks in every arm). Per arm: P(1st), margin = our score minus the best rival's,
rank, DNQ (no store), one-store games, total score; per variant: paired differences with a 95 % interval (Student t).
On the lab every --grid name is read as a flag (LAB_PARAM_SCEN -> --scen). Stdlib only.
"""
from __future__ import annotations

import argparse
import json
import math
import os
import statistics as st
import subprocess
import sys
import tempfile
from collections import defaultdict
from pathlib import Path

REPO = Path(__file__).resolve().parents[3]
sys.path.insert(0, str(REPO / "arena"))

T975 = {1: 12.71, 2: 4.30, 3: 3.18, 4: 2.78, 5: 2.57, 6: 2.45, 7: 2.36, 8: 2.31, 9: 2.26, 10: 2.23, 15: 2.13, 20: 2.09,
        30: 2.04, 60: 2.00, 120: 1.98}

PB20_TRIAL = ["trial-regular-pb20", "trial-andrei-pb20z", "trial-stefan-pb20", "trial-andrei-pb20b", "trial-andrei-pb20pi",
              "trial-erik-pb20", "trial-sniper-pb20", "trial-regular-s2", "trial-andrei-s2"]
PB20S_TRIAL = [s + "-pb20s" for s in PB20_TRIAL]
SHIFT_DIR = REPO / "bot" / "params" / "c171"


def shift(names: list[str], v: float) -> list[str]:
    """--room-params giving every trial-* field strategy FracShift v (card #139's regime-flip rooms)."""
    tag = f"{'m' if v < 0 else 'p'}{abs(round(v * 100)):02d}"
    rel = f"params/c171/shift-{tag}.json"
    return ["--room-params", "+".join(f"{n}={rel}" for n in names)]


# scenario -> (room or "x:<exploit room>", extra league flags)
SCEN: dict[str, tuple[str, list[str]]] = {
    "x-pb13": ("x:exploit-pb13", []), "x-s40g12": ("x:exploit-s40-g12", []), "x-pb20": ("x:exploit-pb20", []),
    "pb20": ("trialfield-pb20", []), "pb20s": ("trialfield-pb20-stress", []), "pb17": ("trialfield-pb17", []),
    "pb13": ("trialfield-pb13", []), "s40g12": ("trialfield-s40-g12", []), "s40g7": ("trialfield-s40-g7", []),
    "sv2": ("trialfield-sunday-v2", []),
    # three vortex houses in the pb20 field (Diana 1, Diana 2, Sniper)
    "vtx3-pb20": ("trialfield-pb20", ["--room-swap", "trial-regular-pb20=vortex+trial-sniper-pb20=vortex"]),
    # card #139's regime flips (bot/tune/gauntlet/flip.json on card/142): field bids shifted, or 3 spice copycats
    "f-pb20-m20": ("trialfield-pb20", shift(PB20_TRIAL, -0.2)),
    "f-pb20-p08": ("trialfield-pb20", shift(PB20_TRIAL, 0.08)),
    "f-pb20-cold": ("trialfield-pb20", shift(PB20_TRIAL, -0.4)),
    "f-pb20s-m20": ("trialfield-pb20-stress", shift(PB20S_TRIAL, -0.2)),
    "f-pb20s-p08": ("trialfield-pb20-stress", shift(PB20S_TRIAL, 0.08)),
    "f-pb20-copy3": ("trialfield-pb20", ["--room-swap", "trial-regular-pb20=spice+trial-sniper-pb20=spice"]),
    "f-s40g12-copy3": ("trialfield-s40-g12", ["--room-swap", "trial-andrei=spice"]),
    "f-pb13-copy3": ("trialfield-pb13", ["--room-swap", "trial-andrei-s2=spice"]),
    # zones hidden before the auction (only per auction round): the old-engine case
    "h-pb20": ("trialfield-pb20", ["--map-visible=false"]),
    "h-s40g12": ("trialfield-s40-g12", ["--map-visible=false"]),
    "h-pb13": ("trialfield-pb13", ["--map-visible=false"]),
    # unknown settings
    "b60-pb20": ("trialfield-pb20", ["--set", "startingBalance=60000"]),
    "b60-s40g12": ("trialfield-s40-g12", ["--set", "startingBalance=60000"]),
    "b150-pb20": ("trialfield-pb20", ["--set", "startingBalance=150000"]),
    "b150-s40g12": ("trialfield-s40-g12", ["--set", "startingBalance=150000"]),
    "t300-pb20": ("trialfield-pb20", ["--ticks", "300"]),
    "t300-s40g12": ("trialfield-s40-g12", ["--ticks", "300"]),
    "t700-pb20": ("trialfield-pb20", ["--ticks", "700"]),
    "t700-s40g12": ("trialfield-s40-g12", ["--ticks", "700"]),
}


def tval(n: int) -> float:
    return next((v for k, v in sorted(T975.items()) if n - 1 <= k), 1.96)


def ci(d: list[float]) -> tuple[float, float]:
    n = len(d)
    m = st.mean(d)
    hw = tval(n) * st.stdev(d) / math.sqrt(n) if n > 1 and st.stdev(d) > 0 else 0.0
    return m, hw


def build_league() -> str:
    import toolchain  # noqa: E402
    exe = toolchain.private_bin_dir() / "league"
    toolchain.build_go(REPO / "bot", "./cmd/league", exe)
    return str(exe)


def us_name(arm: str) -> str:
    return arm.split("@")[0] + "-1"


def play(a, league: str, scen: str, arm: str, out: Path) -> None:
    room, extra = SCEN[scen]
    args = [league, "--games", str(a.games), "--seed", str(a.seed), "--out", str(out)]
    if room.startswith("x:"):
        rooms = {r["name"]: r for r in json.loads((REPO / "bot/params/zoo/exploit-rooms.json").read_text())}
        r = rooms[room[2:]]
        args += ["--suite", r["suite"], "--lineup", arm + ":1+" + r["lineup"], "--ticks", str(r["ticks"][0])]
        if r.get("mapVisible"):
            args.append("--map-visible")
        if r.get("hideTicks"):
            args.append("--hide-ticks")
        for k, v in r.get("config", {}).items():
            args += ["--set", f"{k}={str(v).lower() if isinstance(v, bool) else v}"]
    else:
        args += ["--room", room, "--lineup", arm]
    args += extra + a.extra.split()
    env = {k: v for k, v in os.environ.items() if not k.startswith("LAB_PARAM_")}
    env.setdefault("GOGC", "800")
    r = subprocess.run(args, cwd=REPO / "bot", stdout=subprocess.PIPE, stderr=subprocess.STDOUT, text=True, env=env)
    if r.returncode != 0:
        print(" ".join(args))
        print(r.stdout[-4000:])
        raise SystemExit(r.returncode)


def rows_of(path: Path, arm: str) -> dict[int, dict]:
    me = us_name(arm)
    out = {}
    for line in path.read_text().splitlines():
        g = json.loads(line)
        us = next(h for h in g["houses"] if h["name"] == me)
        best = max(h["score"] for h in g["houses"] if h is not us)
        tel = us.get("telemetry") or {}
        rep = us.get("report") or {}
        out[g["game"]] = {"m": g["map"], "s": us["score"], "rk": us.get("rank", 0), "mg": us["score"] - best,
                          "st": us["stores"], "sp": tel.get("auctionSpend", 0),
                          "pn": tel.get("panics", 0) + rep.get("panics", 0)}
    return out


def summarize(scen: str, by_arm: dict[str, dict[int, dict]], arms: list[str]) -> list[str]:
    base = arms[0]
    games = sorted(set.intersection(*(set(by_arm[x]) for x in arms)))
    n = len(games)
    lines = [f"== {scen}: {n} paired games, base {base}"]
    for x in arms:
        R = [by_arm[x][g] for g in games]
        lines.append(f"  {x:40s} P1 {st.mean(r['rk'] == 1 for r in R):.3f}  margin {st.mean(r['mg'] for r in R):+11,.0f}  "
                     f"rank {st.mean(r['rk'] for r in R):5.2f}  score {st.mean(r['s'] for r in R):11,.0f}  "
                     f"DNQ {sum(r['st'] == 0 for r in R)}  1-store {sum(r['st'] == 1 for r in R)}  "
                     f"spend {st.mean(r['sp'] for r in R):7,.0f}  panics {sum(r['pn'] for r in R)}")
    B = [by_arm[base][g] for g in games]
    for x in arms[1:]:
        V = [by_arm[x][g] for g in games]
        p, ph = ci([(v["rk"] == 1) - (b["rk"] == 1) for b, v in zip(B, V)])
        m, mh = ci([v["mg"] - b["mg"] for b, v in zip(B, V)])
        s, sh = ci([v["s"] - b["s"] for b, v in zip(B, V)])
        sb = st.mean(b["s"] for b in B)
        lines.append(f"  {x} - base: P1 {p:+.3f} [{p - ph:+.3f}, {p + ph:+.3f}]  margin {m:+,.0f} [{m - mh:+,.0f}, {m + mh:+,.0f}]"
                     f"  score {100 * s / sb:+.2f} % [{100 * (s - sh) / sb:+.2f}, {100 * (s + sh) / sb:+.2f}]")
    return lines


def md_rows(scen: str, by_arm: dict[str, dict[int, dict]], arms: list[str]) -> list[str]:
    base = arms[0]
    games = sorted(set.intersection(*(set(by_arm[x]) for x in arms)))
    B = [by_arm[base][g] for g in games]
    cells = [scen, str(len(games))]
    for x in arms:
        R = [by_arm[x][g] for g in games]
        cells.append(f"{st.mean(r['rk'] == 1 for r in R):.2f} / {st.mean(r['mg'] for r in R) / 1000:+.0f}k"
                     f"{' DNQ' + str(sum(r['st'] == 0 for r in R)) if any(r['st'] == 0 for r in R) else ''}")
    for x in arms[1:]:
        V = [by_arm[x][g] for g in games]
        p, ph = ci([(v["rk"] == 1) - (b["rk"] == 1) for b, v in zip(B, V)])
        m, mh = ci([v["mg"] - b["mg"] for b, v in zip(B, V)])
        tag = " **+**" if p - ph > 0 else " **-**" if p + ph < 0 else ""
        cells.append(f"{p:+.2f} [{p - ph:+.2f}, {p + ph:+.2f}]{tag} / {m / 1000:+.0f}k [{(m - mh) / 1000:+.0f}, {(m + mh) / 1000:+.0f}]")
    return ["| " + " | ".join(cells) + " |"]


def main() -> int:
    ap = argparse.ArgumentParser(description=__doc__, formatter_class=argparse.RawDescriptionHelpFormatter)
    ap.add_argument("--scen", default="pb20")
    ap.add_argument("--arms", default="spice@params/rc2c-fix30.json,vortex,vortex@params/vortex-sunday.json")
    ap.add_argument("--games", type=int, default=100)
    ap.add_argument("--seed", type=int, default=172100)
    ap.add_argument("--extra", default="", help="more league flags, space-separated")
    ap.add_argument("--league-bin")
    ap.add_argument("--pool", nargs="*")
    ap.add_argument("--list", action="store_true")
    known = {o for act in ap._actions for o in act.option_strings}
    env = [(f"--{k[10:].lower().replace('_', '-')}", v) for k, v in sorted(os.environ.items()) if k.startswith("LAB_PARAM_")]
    a = ap.parse_args(sys.argv[1:] + [x for o, v in env if o in known for x in (o, v)])
    if a.list:
        for k, (room, extra) in SCEN.items():
            print(f"{k:16s} {room:28s} {' '.join(extra)}")
        return 0
    if a.pool is not None:
        data: dict[str, dict[str, dict[int, dict]]] = defaultdict(lambda: defaultdict(dict))
        order: dict[str, list[str]] = {}
        for f in a.pool:
            for line in Path(f).read_text(errors="replace").splitlines():
                i = line.find("C172 ")
                if i < 0:
                    continue
                r = json.loads(line[i + 5:])
                key = r["scen"] + ("" if r.get("seed") is None else "")
                data[key][r["arm"]][(r["seed"], r["g"])] = r
                order.setdefault(key, r["arms"])
        md = []
        for scen in SCEN:
            if scen not in data:
                continue
            arms = [x for x in order[scen] if x in data[scen]]
            print("\n".join(summarize(scen, data[scen], arms)))
            md += md_rows(scen, data[scen], arms)
        arms = next(iter(order.values()))
        print("\n| scenario | games | " + " | ".join(f"{x} P1 / margin" for x in arms) + " | " +
              " | ".join(f"{x} - {arms[0]}: dP1 [95 %] / dmargin [95 %]" for x in arms[1:]) + " |")
        print("|" + "---|" * (2 + 2 * len(arms) - 1))
        print("\n".join(md))
        return 0
    arms = [x for x in a.arms.split(",") if x]
    league = a.league_bin or build_league()
    tmp = Path(tempfile.mkdtemp(prefix="c172-"))
    by_arm = {}
    for i, arm in enumerate(arms):
        play(a, league, a.scen, arm, tmp / f"arm{i}.jsonl")
        by_arm[arm] = rows_of(tmp / f"arm{i}.jsonl", arm)
    print("\n".join(summarize(a.scen, by_arm, arms)))
    for arm in arms:
        for g, r in sorted(by_arm[arm].items()):
            print("C172 " + json.dumps({"scen": a.scen, "arm": arm, "arms": arms, "seed": a.seed, "g": g, **r},
                                       separators=(",", ":")))
    return 0


if __name__ == "__main__":
    sys.exit(main())
