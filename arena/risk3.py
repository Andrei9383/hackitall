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
        --ticks {ticks} --games 240 --seed 82000" --grid params=default,params/guard-r13.json --grid suite=finals40,likely \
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


def index(G: dict, labels: list[str], seeds: list[int]) -> tuple[list[str], dict]:
    """Score vectors aligned on one house order (US first): V[label][seed] = [scores]."""
    houses = sorted({h for lab in labels for s in seeds for h in G[lab][s][1]} - {"US"})
    order = ["US"] + houses
    V = {lab: {s: [G[lab][s][1].get(h, 0) for h in order] for s in seeds} for lab in labels}
    return order, V


def tournaments(V: dict, maps: dict, labels: list[str], pool: list[int], n: int, rng: random.Random):
    """n bootstrapped 3-round tournaments drawn from the games in pool (3 different maps; rounds 1-2 played with
    default, round 3 with each label on the same game, i.e. paired). Returns [(gap after 2 rounds, {label: place})]."""
    by_map = collections.defaultdict(list)
    for s in pool:
        by_map[maps[s]].append(s)
    ms = sorted(by_map)
    out = []
    d = V["default"]
    for _ in range(n):
        s1, s2, s3 = (rng.choice(by_map[m]) for m in rng.sample(ms, 3))
        tot = [x + y for x, y in zip(d[s1], d[s2])]
        gap2 = tot[0] - max(tot[1:])
        res = {}
        for lab in labels:
            t = [x + y for x, y in zip(tot, V[lab][s3])]
            res[lab] = 1 + sum(1 for x in t[1:] if x > t[0])
        out.append((gap2, res))
    return out


BUCKETS = [("all", -1e18, 1e18), ("z < -1", -1e18, -1), ("-1 <= z < -0.5", -1, -0.5), ("-0.5 <= z < 0", -0.5, 0),
           ("0 <= z < 0.5", 0, 0.5), ("0.5 <= z < 1", 0.5, 1), ("z >= 1", 1, 1e18)]


def stats(T: list, labels: list[str], scale: float) -> dict:
    """{bucket: (n, {label: (P1, P3, P7, points)})}"""
    out = {}
    for name, lo, hi in BUCKETS:
        sel = [r for g, r in T if lo <= g / scale < hi]
        if not sel:
            continue
        cell = {}
        for lab in labels:
            pl = [r[lab] for r in sel]
            n = len(pl)
            cell[lab] = (sum(1 for x in pl if x == 1) / n, sum(1 for x in pl if x <= 3) / n,
                         sum(1 for x in pl if x <= 7) / n, sum(LADDER[x - 1] if x <= 7 else 0 for x in pl) / n)
        out[name] = (len(sel), cell)
    return out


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
        order, V = index(G, labels, seeds)
        maps = {s: G["default"][s][0] for s in seeds}
        print(f"\n=== {suite} T={ticks}: {len(seeds)} paired games on {len(set(maps.values()))} maps; "
              f"labels {', '.join(labels)}")
        print(f"  {'label':<12} {'mean':>9} {'sd':>8} {'p10':>8} {'p50':>8} {'p90':>8} {'rank':>5} {'win%':>5} "
              f"{'sd(us-best)':>11} {'diff vs default ±95%':>21} {'<2 st%':>6}")
        for lab in labels:
            us = [V[lab][s][0] for s in seeds]
            gaps = [V[lab][s][0] - max(V[lab][s][1:]) for s in seeds]
            ranks = [1 + sum(1 for x in V[lab][s][1:] if x > V[lab][s][0]) for s in seeds]
            dm, dci = mean_ci([V[lab][s][0] - V["default"][s][0] for s in seeds])
            q = statistics.quantiles(us, n=10)
            one = sum(1 for s in seeds if G[lab][s][2] < 2) / len(seeds)
            print(f"  {lab:<12} {statistics.fmean(us):9.0f} {statistics.stdev(us):8.0f} {q[0]:8.0f} {q[4]:8.0f} "
                  f"{q[8]:8.0f} {statistics.fmean(ranks):5.2f} {100 * ranks.count(1) / len(ranks):5.1f} "
                  f"{statistics.stdev(gaps):11.0f} {dm:+10.0f} ±{dci:8.0f} {100 * one:6.1f}")
        d = V["default"]
        g1 = [d[s][0] - max(d[s][1:]) for s in seeds]
        best = [max(d[s]) for s in seeds]
        scale = statistics.stdev(g1)
        print(f"  scale = sd(our score - best rival's) per round, default: {scale:.0f} (mean gap {statistics.fmean(g1):+.0f}); "
              f"scale / mean winning score = {scale / statistics.fmean(best):.3f}")
        T = tournaments(V, maps, labels, seeds, a.boot, rng)
        S = stats(T, labels, scale)
        # outer bootstrap over games: resample the game pool, rerun the tournaments, keep the paired differences
        diffs = collections.defaultdict(list)  # (bucket, label, metric) -> [diff]
        for _ in range(a.outer):
            pool = [rng.choice(seeds) for _ in seeds]
            if len({maps[s] for s in pool}) < 3:
                continue
            So = stats(tournaments(V, maps, labels, pool, a.inner, rng), labels, scale)
            for name, (n, cell) in So.items():
                for lab in labels[1:]:
                    for m in range(4):
                        diffs[(name, lab, m)].append(cell[lab][m] - cell["default"][m])
        print(f"  3-round tournaments ({a.boot} draws; rounds 1-2 default, round 3 = label; z = gap after 2 rounds / scale)")
        print(f"  {'standing':<16} {'n':>6} {'label':<12} {'P(1st)':>7} {'P(top3)':>7} {'P(top7)':>7} {'points':>6}"
              f"   {'dP1 [95%]':>20} {'dP3 [95%]':>20} {'dPts [95%]':>18}")

        def ci(name, lab, m):
            v = sorted(diffs.get((name, lab, m), []))
            if len(v) < 20:
                return "-"
            lo, hi = v[int(0.025 * len(v))], v[int(0.975 * len(v)) - 1]
            return f"[{lo:+.3f},{hi:+.3f}]" if m < 3 else f"[{lo:+.1f},{hi:+.1f}]"
        for name, _, _ in BUCKETS:
            if name not in S or S[name][0] < 50:
                continue
            n, cell = S[name]
            for i, lab in enumerate(labels):
                p1, p3, p7, pts = cell[lab]
                extra = ""
                if lab != "default":
                    b = cell["default"]
                    extra = (f"   {p1 - b[0]:+.3f} {ci(name, lab, 0):>13} {p3 - b[1]:+.3f} {ci(name, lab, 1):>13} "
                             f"{pts - b[3]:+5.1f} {ci(name, lab, 3):>12}")
                print(f"  {name if i == 0 else '':<16} {n if i == 0 else '':>6} {lab:<12} {p1:7.3f} {p3:7.3f} {p7:7.3f} "
                      f"{pts:6.1f}{extra}")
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
    z.add_argument("--boot", type=int, default=20000, help="tournaments for the point estimates")
    z.add_argument("--outer", type=int, default=100, help="resamples of the game pool for the intervals")
    z.add_argument("--inner", type=int, default=2000, help="tournaments per resample")
    z.add_argument("--rng-seed", type=int, default=82)
    a = ap.parse_args(argv)
    return run(a) if a.cmd == "run" else analyze(a)


if __name__ == "__main__":
    sys.exit(main())
