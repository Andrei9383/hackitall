"""Card #107: A/B of two spice entries against ONE delayed-dump-pin, against one spice clone in the same seat, and in
control (the strong field of cards #99/#106), on the same games.

    python3 team/reports/107/pair_ab.py --us spice@bot/params/c107-shield.json [--baseline spice] \
        [--suite finals40] [--ticks 500,400] [--games 128] [--seed 107000] [--rival delayed-dump-pin] \
        [--jitter J] [--clock-skew S]

Lineups (finals preset, map visible), each played with --us and with --baseline in our seat:
  dump:  us:1 + RIVAL:1 + vanilla-opus-v2:2 + F
  clone: us:1 + delayed-dump-pin@bot/params/zoo/dumppin-off.json:1 + vanilla-opus-v2:2 + F   (spice through the wrapper)
  ctl:   us:1 + vanilla-opus-v2:3 + F
F = team/reports/zoo106/cost.py's field. Prints per T, with 95 % intervals over games (total-score change = sum / sum
- 1; interval of the mean paired difference over the baseline's mean):
  - the A/B in each lineup (us vs baseline),
  - the rival's cost beyond the clone (dump vs clone, same entry) for both entries: card #106's `cost.py --vs-clone`,
  - the diff-in-diff (dump_us - clone_us) - (dump_base - clone_base) over the baseline's clone mean: the part of the
    rival's cost the variant recovers,
  - tails (games below -25 % against the baseline in the same lineup), DNQ, rank, and spice's report counters
    (dumpshield_*, nosale_*) per game for us.
Stdlib only; $LAB_CPUS workers; lab grid parameters arrive as LAB_PARAM_*.
"""
from __future__ import annotations

import argparse
import concurrent.futures
import json
import os
import subprocess
import sys
from pathlib import Path

REPO = Path(__file__).resolve().parents[3]
sys.path.insert(0, str(REPO / "arena"))
import gauntlet as G  # noqa: E402

FIELD = ("vanilla-gemini-v3:3+vanilla-opus-v3:3+vanilla-gemini-v2:3+vanilla-gemini:2+vanilla-opus:2+sniper:1+whale:1"
         "+creeper:1")
CLONE = f"delayed-dump-pin@{REPO / 'bot/params/zoo/dumppin-off.json'}"
COUNTERS = ("dumpshield_ticks", "dumpshield_runs", "dumpshield_probes", "dumpshield_max_run", "dumpshield_destroyed",
            "nosale_ticks", "nosale_rescues", "nosale_max_streak", "shield_ticks", "units_destroyed")


def lineups(us: str, rival: str) -> dict[str, str]:
    entry, _ = G.us_entry(us)
    rent, _ = G.us_entry(rival)
    return {"dump": f"{entry}:1+{rent}:1+vanilla-opus-v2:2+{FIELD}",
            "clone": f"{entry}:1+{CLONE}:1+vanilla-opus-v2:2+{FIELD}",
            "ctl": f"{entry}:1+vanilla-opus-v2:3+{FIELD}"}


def reports(path: Path, name: str) -> dict[int, dict]:
    out = {}
    with open(path) as f:
        for line in f:
            if line.strip():
                g = json.loads(line)
                for h in g["houses"]:
                    if h["name"] == name:
                        out[g["game"]] = h.get("report") or {}
    return out


def fmt(t, lo, hi) -> str:
    return f"{100 * t:+6.2f}% [{100 * lo:+.2f}, {100 * hi:+.2f}]" if lo is not None else f"{100 * t:+6.2f}%"


def main() -> int:
    ap = argparse.ArgumentParser(description=__doc__.split("\n")[0])
    ap.add_argument("--us", required=True)
    ap.add_argument("--baseline", default="spice")
    ap.add_argument("--rival", default="delayed-dump-pin")
    ap.add_argument("--suite", default="finals40")
    ap.add_argument("--ticks", default="500")
    ap.add_argument("--games", type=int, default=128)
    ap.add_argument("--seed", type=int, default=107000)
    ap.add_argument("--jitter", default="")
    ap.add_argument("--clock-skew", default="")
    ap.add_argument("--lineups", default="dump,clone,ctl")
    ap.add_argument("--out", default="")
    ap.add_argument("--league-bin", default="")
    ap.add_argument("--tag", default="", help="ignored (labels a lab run)")
    argv = sys.argv[1:] + [x for k, v in sorted(os.environ.items()) if k.startswith("LAB_PARAM_")
                           for x in (f"--{k[10:].lower().replace('_', '-')}", v)]
    a = ap.parse_args(argv)
    ticks = [int(t) for t in str(a.ticks).replace("+", ",").split(",") if t]
    names = [n for n in a.lineups.replace("+", ",").split(",") if n]
    out = Path(a.out or os.environ.get("LAB_OUTPUT_DIR") or "pair-ab-out") / "pair107"
    out.mkdir(parents=True, exist_ok=True)
    exe = Path(a.league_bin) if a.league_bin else G.build_league()[0]
    workers = int(os.environ.get("LAB_CPUS") or 0) or os.cpu_count() or 1
    par = 2
    jobs = {}
    for t in ticks:
        for who, entry in (("us", a.us), ("base", a.baseline)):
            lu = lineups(entry, a.rival)
            for n in names:
                jobs[(t, who, n)] = lu[n]

    def play(key) -> Path:
        t, who, n = key
        path = out / f"T{t}-{who}-{n}.jsonl"
        cmd = [str(exe), "--lineup", jobs[key], "--suite", a.suite, "--preset", "finals", "--map-visible",
               "--ticks", str(t), "--games", str(a.games), "--seed", str(a.seed),
               "--workers", str(max(1, workers // par)), "--out", str(path)]
        if a.jitter:
            cmd += ["--jitter", str(a.jitter)]
        if a.clock_skew:
            cmd += ["--clock-skew", str(a.clock_skew)]
        p = subprocess.run(cmd, cwd=G.REPO, capture_output=True, text=True)
        if p.returncode != 0:
            raise SystemExit(f"league failed ({p.returncode}): {p.stderr[-2000:]}\n{' '.join(cmd)}")
        return path

    with concurrent.futures.ThreadPoolExecutor(par) as pool:
        paths = dict(zip(jobs, pool.map(play, list(jobs))))
    nu, nb = G.us_name(a.us), G.us_name(a.baseline)
    R = {k: G.load(p, nu if k[1] == "us" else nb) for k, p in paths.items()}
    REP = {k: reports(p, nu if k[1] == "us" else nb) for k, p in paths.items()}
    print(f"us: {a.us}\nbaseline: {a.baseline}\nrival: {a.rival}")
    for n in names:
        print(f"{n:5s}: {jobs[(ticks[0], 'us', n)]}")
    m = {}
    for t in ticks:
        ks = sorted(set.intersection(*[set(R[k]) for k in R if k[0] == t]))
        s = lambda who, n, g: R[(t, who, n)][g]["score"]  # noqa: E731
        print(f"\nsuite={a.suite} T={t} seed={a.seed} games={len(ks)} jitter={a.jitter or '-'} skew={a.clock_skew or '-'}")
        for n in names:
            v = G.total_interval([(s("us", n, g), s("base", n, g)) for g in ks])
            m[f"ab_{n}_t{t}"] = v
            print(f"  A/B in {n:5s} (us vs baseline)                 {fmt(*v)}")
        if "dump" in names and "clone" in names:
            for who in ("base", "us"):
                v = G.total_interval([(s(who, "dump", g), s(who, "clone", g)) for g in ks])
                m[f"cost_{who}_t{t}"] = v
                print(f"  rival cost beyond the clone, {who:4s}             {fmt(*v)}")
            cmean = sum(s("base", "clone", g) for g in ks) / len(ks)
            dd = [(s("us", "dump", g) - s("us", "clone", g)) - (s("base", "dump", g) - s("base", "clone", g)) for g in ks]
            mm, lo, hi = G.interval(dd)
            m[f"did_t{t}"] = (mm / cmean, None if lo is None else lo / cmean, None if hi is None else hi / cmean)
            print(f"  diff-in-diff (cost recovered, over base clone)    {fmt(*m[f'did_t{t}'])}")
        for n in names:
            for who in ("us", "base"):
                recs = {g: R[(t, who, n)][g] for g in ks}
                other = {g: R[(t, 'base' if who == 'us' else 'us', n)][g] for g in ks}
                tail = sum(1 for _, d in G.pair(other, recs) if d < G.TAIL)
                sm = G.summary(recs, None)
                print(f"  {n:5s} {who:4s} score {sm['score']:12,.0f} rank {sm['rank']:.2f} dnq {100 * sm['dnq']:.1f}% "
                      f"<-25% vs other {tail:3d}")
                m[f"dnq_{who}_{n}_t{t}"] = (sm["dnq"], None, None)
            rs = REP[(t, "us", n)]
            tot = {c: sum(rs[g].get(c, 0) for g in ks) for c in COUNTERS}
            mx = {c: max([rs[g].get(c, 0) for g in ks] or [0]) for c in ("dumpshield_max_run", "nosale_max_streak")}
            games_ds = sum(1 for g in ks if rs[g].get("dumpshield_ticks", 0) > 0)
            rb = REP[(t, "base", n)]
            btot = {c: sum(rb[g].get(c, 0) for g in ks) for c in ("nosale_ticks", "nosale_rescues", "units_destroyed")}
            bmx = max([rb[g].get("nosale_max_streak", 0) for g in ks] or [0])
            print(f"        us counters /game: dumpshield ticks {tot['dumpshield_ticks'] / len(ks):.2f} runs "
                  f"{tot['dumpshield_runs'] / len(ks):.2f} probes {tot['dumpshield_probes'] / len(ks):.2f} destroyed "
                  f"{tot['dumpshield_destroyed'] / len(ks):.1f} (games with a dump shield {games_ds}, max run "
                  f"{mx['dumpshield_max_run']:.0f}); nosale ticks {tot['nosale_ticks'] / len(ks):.2f} rescues "
                  f"{tot['nosale_rescues'] / len(ks):.3f} max streak {mx['nosale_max_streak']:.0f} (base "
                  f"{btot['nosale_ticks'] / len(ks):.2f} / {btot['nosale_rescues'] / len(ks):.3f} / {bmx:.0f}); "
                  f"units destroyed {tot['units_destroyed'] / len(ks):.0f} (base {btot['units_destroyed'] / len(ks):.0f})")
            m[f"ds_ticks_{n}_t{t}"] = (tot["dumpshield_ticks"] / len(ks), None, None)
            m[f"rescues_us_{n}_t{t}"] = (tot["nosale_rescues"] / len(ks), None, None)
            m[f"rescues_base_{n}_t{t}"] = (btot["nosale_rescues"] / len(ks), None, None)
    for k, (v, lo, hi) in m.items():
        print(f"LAB_METRIC {k}={v:.5g}")
        if lo is not None:
            print(f"LAB_METRIC {k}_lo={lo:.5g}")
            print(f"LAB_METRIC {k}_hi={hi:.5g}")
    return 0


if __name__ == "__main__":
    sys.exit(main())
