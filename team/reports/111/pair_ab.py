"""Card #111 (copy of card #100's pair_ab.py, unchanged below this line): one rival in the strong 20-house field, A/B of two spice entries on the same games.

    python3 team/reports/100/pair_ab.py --us spice@bot/params/c100-x.json [--baseline spice] [--rival rusher]
        [--suite likely] [--ticks 500] [--games 192] [--seed 100000] [--jitter J] [--clock-skew S]

Plays four lineups on the same seeds (finals preset, map visible): the room (us:1 + RIVAL:1 + vanilla-opus-v2:2 + F)
and its control (us:1 + vanilla-opus-v2:3 + F), each with --us and with --baseline in our seat, F = the strong field
of card #99 (team/reports/2026-12-05-rival-rusher.md). Prints, with 95 % intervals over games (total-score change
= sum / sum - 1, interval of the mean paired difference over the baseline's mean):
  - loss vs control for both entries (room vs control, same entry),
  - A/B in the room and in control (us vs baseline, same lineup),
  - diff-in-diff: (room_us - ctl_us) - (room_base - ctl_base), over the baseline's control mean,
  - tails (games below -25 % against the baseline's control), DNQ, rank, customers.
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


def lineups(us: str, rival: str) -> tuple[str, str]:
    entry, _ = G.us_entry(us)
    rent, _ = G.us_entry(rival)
    return (f"{entry}:1+{rent}:1+vanilla-opus-v2:2+{FIELD}", f"{entry}:1+vanilla-opus-v2:3+{FIELD}")


def customers(path: Path, name: str) -> dict[int, float]:
    out = {}
    with open(path) as f:
        for line in f:
            if line.strip():
                g = json.loads(line)
                for h in g["houses"]:
                    if h["name"] == name:
                        out[g["game"]] = h.get("customers", 0)
    return out


def fmt(t, lo, hi) -> str:
    return f"{100 * t:+6.2f}% [{100 * lo:+.2f}, {100 * hi:+.2f}]" if lo is not None else f"{100 * t:+6.2f}%"


def main() -> int:
    ap = argparse.ArgumentParser(description=__doc__.split("\n")[0])
    ap.add_argument("--us", required=True)
    ap.add_argument("--baseline", default="spice")
    ap.add_argument("--rival", default="rusher")
    ap.add_argument("--suite", default="likely")
    ap.add_argument("--ticks", type=int, default=500)
    ap.add_argument("--games", type=int, default=192)
    ap.add_argument("--seed", type=int, default=100000)
    ap.add_argument("--jitter", default="")
    ap.add_argument("--clock-skew", default="")
    ap.add_argument("--out", default="")
    ap.add_argument("--league-bin", default="")
    ap.add_argument("--tag", default="", help="ignored (labels a lab run)")
    argv = sys.argv[1:] + [x for k, v in sorted(os.environ.items()) if k.startswith("LAB_PARAM_")
                           for x in (f"--{k[10:].lower().replace('_', '-')}", v)]
    a = ap.parse_args(argv)
    out = Path(a.out or os.environ.get("LAB_OUTPUT_DIR") or "pair-ab-out") / "pair"
    out.mkdir(parents=True, exist_ok=True)
    exe = Path(a.league_bin) if a.league_bin else G.build_league()[0]
    workers = int(os.environ.get("LAB_CPUS") or 0) or os.cpu_count() or 1
    par = 2
    jobs = {}
    for who, entry in (("us", a.us), ("base", a.baseline)):
        room, ctl = lineups(entry, a.rival)
        jobs[(who, "room")] = room
        jobs[(who, "ctl")] = ctl

    def play(key) -> Path:
        path = out / f"{key[0]}-{key[1]}.jsonl"
        cmd = [str(exe), "--lineup", jobs[key], "--suite", a.suite, "--preset", "finals", "--map-visible",
               "--ticks", str(a.ticks), "--games", str(a.games), "--seed", str(a.seed),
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
    R = {k: G.load(p, nu if k[0] == "us" else nb) for k, p in paths.items()}
    C = {k: customers(p, nu if k[0] == "us" else nb) for k, p in paths.items()}
    ks = sorted(set.intersection(*[set(r) for r in R.values()]))
    s = lambda k, g: R[k][g]["score"]  # noqa: E731
    print(f"room:    {jobs[('us', 'room')]}\ncontrol: {jobs[('us', 'ctl')]}\nbaseline: {a.baseline}")
    print(f"suite={a.suite} T={a.ticks} seed={a.seed} games={len(ks)} jitter={a.jitter or '-'} skew={a.clock_skew or '-'}")
    m = {}
    for who in ("us", "base"):
        t, lo, hi = G.total_interval([(s((who, "room"), g), s((who, "ctl"), g)) for g in ks])
        m[f"loss_{who}"] = (t, lo, hi)
    m["ab_room"] = G.total_interval([(s(("us", "room"), g), s(("base", "room"), g)) for g in ks])
    m["ab_ctl"] = G.total_interval([(s(("us", "ctl"), g), s(("base", "ctl"), g)) for g in ks])
    bmean = sum(s(("base", "ctl"), g) for g in ks) / len(ks)
    dd = [(s(("us", "room"), g) - s(("us", "ctl"), g)) - (s(("base", "room"), g) - s(("base", "ctl"), g)) for g in ks]
    mm, lo, hi = G.interval(dd)
    m["did"] = (mm / bmean, None if lo is None else lo / bmean, None if hi is None else hi / bmean)
    for k, lab in (("loss_base", "baseline: room vs control"), ("loss_us", "us:       room vs control"),
                   ("ab_room", "A/B in the room (us vs baseline)"), ("ab_ctl", "A/B in control (us vs baseline)"),
                   ("did", "diff-in-diff (loss change, over base control)")):
        print(f"  {lab:46s} {fmt(*m[k])}")
    base_ctl = {g: R[("base", "ctl")][g] for g in ks}
    for k in jobs:
        recs = {g: R[k][g] for g in ks}
        tail = sum(1 for _, d in G.pair(base_ctl, recs) if d < G.TAIL)
        sm = G.summary(recs, None)
        cust = sum(C[k].get(g, 0) for g in ks) / len(ks)
        print(f"  {k[0]:4s} {k[1]:4s} score {sm['score']:12,.0f} rank {sm['rank']:.2f} dnq {100 * sm['dnq']:.1f}% "
              f"<-25% vs base ctl {tail:3d} customers {cust:.1f}")
        m[f"tail_{k[0]}_{k[1]}"] = (tail, None, None)
        m[f"dnq_{k[0]}_{k[1]}"] = (sm["dnq"], None, None)
    for k, (t, lo, hi) in m.items():
        print(f"LAB_METRIC {k}={t:.5g}")
        if lo is not None:
            print(f"LAB_METRIC {k}_lo={lo:.5g}")
            print(f"LAB_METRIC {k}_hi={hi:.5g}")
    return 0


if __name__ == "__main__":
    sys.exit(main())
