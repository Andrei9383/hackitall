"""Round-3 risk presets (card #82): do they change P(1st) / P(top-3) over a 3-round tournament?

    python3 arena/risk3.py run --params params/x.json --suite finals40 --ticks 500 --games 240 --seed 82000
        plays a league (bot/cmd/league) with spice[@params] as the first house and prints one compact line per game:
        RG <label> <suite> <ticks> <seed> <map> <house>=<score>/<stores> ...   (our house is named US)
    python3 arena/risk3.py analyze logs/*.txt [--boot 20000]
        reads RG lines (lab logs saved to files), pairs games by (suite, ticks, seed) and prints, per suite and T:
        per-game score distribution of each label vs default, and bootstrapped 3-round tournaments
        (3 games on different maps; every house sums its 3 scores) with P(1st), P(top-3), P(top-7) and expected
        ladder points, unconditional and conditional on our standing after rounds 1-2.

On the lab (a run per label x suite x T):
    lab submit 82 --run league --cpus 16 --mem 6G --cmd "python3 arena/risk3.py run --params {params} --suite {suite} \
        --ticks {ticks} --games 240 --seed 82000" --grid params=default,params/risk-low.json --grid suite=finals40,likely \
        --grid ticks=50,200,500
"""
from __future__ import annotations

import argparse
import collections
import json
import math
import os
import random
import statistics
import subprocess
import sys
import tempfile
from pathlib import Path

sys.path.insert(0, str(Path(__file__).resolve().parent))

FIELD = ("vanilla-gemini-v3:3+vanilla-opus-v3:3+vanilla-gemini-v2:3+vanilla-opus-v2:3+vanilla-gemini:2+"
         "vanilla-opus:2+ref:1+sniper:1+whale:1")
LADDER = [100, 90, 80, 70, 60, 50, 40]  # competition points for places 1..7 (team/brief.md)


# ---------------------------------------------------------------- run

def run(a) -> int:
    import toolchain  # only needed here (builds the Go league with the arena toolchain)
    exe = toolchain.build_go(toolchain.REPO / "bot", "./cmd/league", toolchain.private_bin_dir() / "league")
    us = "spice" if a.params in ("", "default") else f"spice@{a.params}"
    label = a.label or (Path(a.params).stem if a.params not in ("", "default") else "default")
    env = {k: v for k, v in os.environ.items() if not k.startswith("LAB_PARAM_")}
    env.setdefault("GOGC", "800")
    with tempfile.TemporaryDirectory() as td:
        out = Path(td) / "games.jsonl"
        cmd = [str(exe), "--lineup", f"{us}:1+{a.field}", "--preset", "finals", "--map-visible", "--suite", a.suite,
               "--ticks", str(a.ticks), "--games", str(a.games), "--seed", str(a.seed), "--out", str(out)]
        if os.environ.get("LAB_CPUS"):
            cmd += ["--workers", os.environ["LAB_CPUS"]]
        print("[risk3]", " ".join(cmd), flush=True)
        rc = subprocess.call(cmd, cwd=toolchain.REPO / "bot", env=env, stdout=subprocess.DEVNULL)
        if rc != 0:
            print(f"[risk3] league exit {rc}")
            return rc
        for line in out.read_text().splitlines():
            print(rg_line(json.loads(line), label, a.suite, a.ticks))
    return 0


def rg_line(g: dict, label: str, suite: str, ticks: int) -> str:
    hs = []
    for h in g["houses"]:
        name = "US" if str(h["strategy"]).split("@")[0] == "spice" else h["name"]
        hs.append(f"{name}={h['score']}/{h['stores']}")
    return f"RG {label} {suite} {ticks} {g['seed']} {g['map']} " + " ".join(hs)


# ---------------------------------------------------------------- analyze

def parse(paths: list[str]) -> dict:
    """{(suite, ticks): {label: {seed: (map, {house: score}, our stores)}}}"""
    D: dict = collections.defaultdict(lambda: collections.defaultdict(dict))
    for p in paths:
        for line in Path(p).read_text(errors="replace").splitlines():
            i = line.find("RG ")
            if i < 0:
                continue
            f = line[i:].split()
            if len(f) < 7:
                continue
            label, suite, ticks, seed, mp = f[1], f[2], int(f[3]), int(f[4]), f[5]
            sc, st = {}, 0
            for tok in f[6:]:
                name, v = tok.split("=")
                s, n = v.split("/")
                sc[name] = int(s)
                if name == "US":
                    st = int(n)
            D[(suite, ticks)][label][seed] = (mp, sc, st)
    return D


def place(us: float, rivals: list[float]) -> int:
    return 1 + sum(1 for r in rivals if r > us)


def mean_ci(v: list[float]) -> tuple[float, float]:
    if len(v) < 2:
        return (v[0] if v else 0.0), 0.0
    return statistics.fmean(v), 1.96 * statistics.stdev(v) / math.sqrt(len(v))


def tournaments(G: dict, labels: list[str], seeds: list[int], n: int, rng: random.Random):
    """Yield (gap after 2 rounds, scale-free per-label outcome dict) for n bootstrapped 3-round tournaments.
    Rounds 1-2 are played with default; round 3 with each label on the same game (paired)."""
    by_map = collections.defaultdict(list)
    for s in seeds:
        by_map[G["default"][s][0]].append(s)
    maps = sorted(by_map)
    for _ in range(n):
        m3 = rng.sample(maps, 3)
        s1, s2, s3 = (rng.choice(by_map[m]) for m in m3)
        tot = collections.Counter()
        for s in (s1, s2):
            for h, v in G["default"][s][1].items():
                tot[h] += v
        gap2 = tot["US"] - max(v for h, v in tot.items() if h != "US")
        res = {}
        for lab in labels:
            t = tot.copy()
            for h, v in G[lab][s3][1].items():
                t[h] += v
            res[lab] = place(t["US"], [v for h, v in t.items() if h != "US"])
        yield gap2, res


def analyze(a) -> int:
    D = parse(a.logs)
    rng = random.Random(a.rng_seed)
    for key in sorted(D):
        G = D[key]
        if "default" not in G:
            continue
        labels = ["default"] + sorted(lab for lab in G if lab != "default")
        seeds = sorted(set.intersection(*(set(G[lab]) for lab in labels)))
        if len(seeds) < 10:
            continue
        suite, ticks = key
        print(f"\n=== {suite} T={ticks}: {len(seeds)} paired games, labels {', '.join(labels)}")
        # per-game distribution
        print(f"  {'label':<22} {'mean':>9} {'sd':>8} {'p10':>8} {'p50':>8} {'p90':>8} {'rank':>5} {'win%':>5} "
              f"{'1st-2nd gap sd':>14} {'diff vs def':>18} {'1store%':>7}")
        for lab in labels:
            us = [G[lab][s][1]["US"] for s in seeds]
            gaps = [G[lab][s][1]["US"] - max(v for h, v in G[lab][s][1].items() if h != "US") for s in seeds]
            ranks = [place(G[lab][s][1]["US"], [v for h, v in G[lab][s][1].items() if h != "US"]) for s in seeds]
            d = [G[lab][s][1]["US"] - G["default"][s][1]["US"] for s in seeds]
            dm, dci = mean_ci(d)
            q = statistics.quantiles(us, n=10)
            one = sum(1 for s in seeds if G[lab][s][2] < 2) / len(seeds)
            print(f"  {lab:<22} {statistics.fmean(us):9.0f} {statistics.stdev(us):8.0f} {q[0]:8.0f} {q[4]:8.0f} "
                  f"{q[8]:8.0f} {statistics.fmean(ranks):5.2f} {100 * ranks.count(1) / len(ranks):5.1f} "
                  f"{statistics.stdev(gaps):14.0f} {dm:+9.0f} ±{dci:7.0f} {100 * one:7.1f}")
        # per-round scale: sd of (us - best rival) in one game, default
        g1 = [G["default"][s][1]["US"] - max(v for h, v in G["default"][s][1].items() if h != "US") for s in seeds]
        scale = statistics.stdev(g1)
        print(f"  per-round scale (sd of our score - best rival's, default): {scale:.0f}; mean {statistics.fmean(g1):+.0f}")
        # tournaments
        T = list(tournaments(G, labels, seeds, a.boot, rng))
        print(f"  3-round tournaments ({a.boot} bootstrap draws, rounds 1-2 default, round 3 = label):")
        buckets = [("all", -1e18, 1e18), ("z<-1", -1e18, -1), ("-1<=z<-0.5", -1, -0.5), ("-0.5<=z<0", -0.5, 0),
                   ("0<=z<0.5", 0, 0.5), ("0.5<=z<1", 0.5, 1), ("z>=1", 1, 1e18)]
        print(f"  {'standing after 2 (z = gap/scale)':<34} {'n':>6} " +
              " ".join(f"{lab[:14]:>30}" for lab in labels))
        print(f"  {'':<34} {'':>6} " + " ".join(f"{'P1   P3   P7   pts':>30}" for _ in labels))
        for name, lo, hi in buckets:
            sel = [r for g, r in T if lo <= g / scale < hi]
            if len(sel) < 30:
                continue
            cells = []
            for lab in labels:
                pl = [r[lab] for r in sel]
                p1 = sum(1 for x in pl if x == 1) / len(pl)
                p3 = sum(1 for x in pl if x <= 3) / len(pl)
                p7 = sum(1 for x in pl if x <= 7) / len(pl)
                pts = statistics.fmean(LADDER[x - 1] if x <= 7 else 0 for x in pl)
                cells.append(f"{p1:5.3f} {p3:5.3f} {p7:5.3f} {pts:6.1f}")
            print(f"  {name:<34} {len(sel):6d} " + " ".join(f"{c:>30}" for c in cells))
        # paired differences in P(1st) by bucket, with a bootstrap-free binomial-ish SE on the paired indicator
        for lab in labels[1:]:
            parts = []
            for name, lo, hi in buckets:
                sel = [r for g, r in T if lo <= g / scale < hi]
                if len(sel) < 30:
                    continue
                d1 = [(r[lab] == 1) - (r["default"] == 1) for r in sel]
                d3 = [(r[lab] <= 3) - (r["default"] <= 3) for r in sel]
                parts.append(f"{name}: dP1 {statistics.fmean(d1):+.3f} dP3 {statistics.fmean(d3):+.3f}")
            print(f"  {lab} - default: " + "; ".join(parts))
    print("\nNote: bootstrap draws reuse the same games, so CIs of the P(...) are set by the number of distinct round-3 "
          "games (see n paired games), not by --boot.")
    return 0


def main(argv: list[str] | None = None) -> int:
    ap = argparse.ArgumentParser(description=__doc__, formatter_class=argparse.RawDescriptionHelpFormatter)
    sub = ap.add_subparsers(dest="cmd", required=True)
    r = sub.add_parser("run")
    r.add_argument("--params", default="default", help="params file relative to bot/, or default")
    r.add_argument("--label", default="")
    r.add_argument("--suite", default="finals40")
    r.add_argument("--ticks", type=int, default=50)
    r.add_argument("--games", type=int, default=240)
    r.add_argument("--seed", type=int, default=82000)
    r.add_argument("--field", default=FIELD)
    z = sub.add_parser("analyze")
    z.add_argument("logs", nargs="+")
    z.add_argument("--boot", type=int, default=20000)
    z.add_argument("--rng-seed", type=int, default=82)
    a = ap.parse_args(argv)
    return run(a) if a.cmd == "run" else analyze(a)


if __name__ == "__main__":
    sys.exit(main())
