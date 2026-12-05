"""Card #94: the release candidate vs the morning baselines, paired game by game in one league binary.

    python3 team/reports/94/league94.py --arms spice,spice-efde523,spice-00e813d --rooms control,strong \
        --suite finals40 --ticks 500,400,600 --games 192 --seed 94000 [--jitter 150 --clock-skew 200] [--leak]

Builds team/reports/94/hybrid.py's league (this checkout's spice + every spice-<commit> arm; or --league-bin) and
plays every (room, T, arm) on the same games (same --seed/--games: game i has the same map, seating and seeds in
every room and arm). The first arm is the candidate, the others are baselines. Rooms:

  control          the gauntlet's control room (US + vanilla-gemini-v2:5 + vanilla-opus-v2:5 + vanilla-gemini:3 +
                   vanilla-opus:2 + creeper + profitmax + scavenger + sniper)
  strong           card #94's strong room: US + vanilla-gemini-v3:3 + vanilla-opus-v3:3 + vanilla-gemini-v2:3 +
                   vanilla-opus-v2:3 + vanilla-gemini:2 + vanilla-opus:2 + ref + sniper + whale (20 houses)
  strong-cg        the strong room with covaliu:2 + gta67:2 in place of vanilla-opus-v2:3 + ref
  <adversary>      a gauntlet room: 4 copies of the adversary in place of 4 vanilla-opus-v2 of control
                   (covaliu, covaliu-notoken = covaliu@bot/params/zoo/covaliu-notoken.json, gta67, gta67-v2, ...)

Output: one PG94 line per game, room, T and arm (header PG94H), then per T a table of candidate vs each baseline:
total-score change (sum us / sum base - 1) with the 95 % Student-t interval over games of the paired difference, per
room and pooled over rooms (a game's scores summed over the rooms first: the rooms share seeds, so the interval is
over games), tails (games below 0.75 x the baseline's control score of the same game), DNQ, one-store games, rank.
--leak: arena/report.py's leak table for every arm at each T (all rooms of this run pooled).
On the lab the --grid values arrive as LAB_PARAM_* (as in arena/gauntlet.py). Stdlib only.
"""
from __future__ import annotations

import argparse
import concurrent.futures
import json
import os
import re
import subprocess
import sys
import tempfile
import time
from pathlib import Path

REPO = Path(__file__).resolve().parents[3]
HERE = Path(__file__).resolve().parent
sys.path.insert(0, str(REPO / "arena"))
sys.path.insert(0, str(HERE))
import gauntlet as G  # noqa: E402

STRONG = ("vanilla-gemini-v3:3+vanilla-opus-v3:3+vanilla-gemini-v2:3+{mid}+vanilla-gemini:2+vanilla-opus:2+{ref}"
          "sniper:1+whale:1")
ALIASES = {"covaliu-notoken": "covaliu@bot/params/zoo/covaliu-notoken.json"}
TAIL = 0.75
TEL = ["auctionSpend", "contractSpend", "premiumSpend", "cancelPenalty", "expiredInQueue", "refunds", "delivered",
       "overflow", "sold", "willing", "stockoutTicks", "zeroDemandTicks", "queuedTicks", "finalRating", "panics"]
FIELDS = ["score", "rank", "stores", "customers", "paid"] + [f"tel.{k}" for k in TEL]


def us_name(entry: str) -> str:
    return G.us_entry(entry)[1] + "-1"


def lineup(room: str, us: str) -> str:
    entry, _ = G.us_entry(us)
    if room == "strong":
        return f"{entry}:1+" + STRONG.format(mid="vanilla-opus-v2:3", ref="ref:1+")
    if room == "strong-cg":
        return f"{entry}:1+" + STRONG.format(mid="covaliu:2+gta67:2", ref="")
    adv = ALIASES.get(room, room)
    if "@" in adv:
        name, _, path = adv.partition("@")
        adv = f"{name}@{(REPO / path).resolve()}"
    return G.lineup(adv, us)


def flag(argv: list[str], name: str, default: str) -> str:
    for i, x in enumerate(argv):
        if x == name and i + 1 < len(argv):
            return argv[i + 1]
        if x.startswith(name + "="):
            return x.split("=", 1)[1]
    return default


def run_one(exe: Path, room: str, t: int, arm: str, a, out: Path, workers: int) -> Path:
    path = out / f"{re.sub(r'[^A-Za-z0-9_.-]+', '_', room)}-T{t}-{re.sub(r'[^A-Za-z0-9_.-]+', '_', arm)}.jsonl"
    cmd = [str(exe), "--lineup", lineup(room, arm), "--suite", a.suite, "--preset", "finals", "--map-visible",
           "--ticks", str(t), "--games", str(a.games), "--seed", str(a.seed), "--workers", str(workers),
           "--out", str(path)]
    if a.jitter:
        cmd += ["--jitter", str(a.jitter)]
    if a.clock_skew:
        cmd += ["--clock-skew", str(a.clock_skew)]
    env = dict(os.environ)
    env.setdefault("GOGC", "800")
    t0 = time.time()
    p = subprocess.run(cmd, cwd=REPO, capture_output=True, text=True, env=env)
    if p.returncode != 0:
        raise SystemExit(f"league failed: {room} T={t} {arm} ({p.returncode}):\n{p.stderr[-2000:]}\n{' '.join(cmd)}")
    print(f"[league94] {room} T={t} {arm}: {time.time() - t0:.0f}s", file=sys.stderr, flush=True)
    return path


def label(arm: str) -> str:
    """A PG94 arm label: spice@/abs/x/ladder-sq-v2.json -> spice@ladder-sq-v2 (one token)."""
    name, at, p = arm.partition("@")
    return f"{name}@{Path(p).stem}" if at else name


def records(path: Path, arm: str) -> dict[int, dict]:
    name = us_name(arm)
    out = {}
    for line in path.read_text().splitlines():
        if not line.strip():
            continue
        g = json.loads(line)
        h = G.find_us(g, name)
        tel = h.get("telemetry") or {}
        stores = h.get("storeResults") or []
        out[g["game"]] = {"map": g.get("map") or "-", "score": h["score"], "rank": h.get("rank", 0),
                          "stores": h.get("stores", 0), "customers": h.get("customers", 0),
                          "paid": sum(s.get("paid", 0) for s in stores), **{f"tel.{k}": tel.get(k, 0) for k in TEL}}
    return out


def num(v) -> str:
    return f"{v:.2f}" if isinstance(v, float) and v != int(v) else str(int(v or 0))


def pct(x) -> str:
    return "n/a" if x is None else f"{100 * x:+.2f}%"


def cell_rows(res: dict, arms: list[str], rooms: list[str], t: int) -> list[str]:
    cand = arms[0]
    lines = []
    for base in arms[1:]:
        lines.append(f"T={t} {cand} vs {base} (total = sum us / sum base - 1, 95 % CI over games; tails < "
                     f"{TAIL:.2f} x base control; counts us/base)")
        lines.append(f"{'room':16s} {'n':>4s} {'us mean':>11s} {'base mean':>11s} {'total':>8s} {'95% CI':>19s} "
                     f"{'rank':>11s} {'dnq':>7s} {'1-store':>8s} {'tails':>7s}")
        for room in rooms + ["ALL"]:
            if room == "ALL":
                su, sb = {}, {}
                for r in rooms:
                    u, b = res.get((r, t, cand)), res.get((r, t, base))
                    if not u or not b:
                        continue
                    for k in u.keys() & b.keys():
                        su[k] = su.get(k, 0) + u[k]["score"]
                        sb[k] = sb.get(k, 0) + b[k]["score"]
                pp = [(su[k], sb[k]) for k in sorted(su)]
                tot, lo, hi = G.total_interval(pp)
                n = len(pp)
                lines.append(f"{'ALL rooms':16s} {n:4d} {sum(x for x, _ in pp) / max(1, n):11,.0f} "
                             f"{sum(y for _, y in pp) / max(1, n):11,.0f} {pct(tot):>8s} "
                             f"{'[' + pct(lo) + ', ' + pct(hi) + ']':>19s}")
                continue
            u, b, bc = res.get((room, t, cand)), res.get((room, t, base)), res.get(("control", t, base))
            if not u or not b:
                continue
            ks = sorted(u.keys() & b.keys())
            pp = [(u[k]["score"], b[k]["score"]) for k in ks]
            tot, lo, hi = G.total_interval(pp)
            n = len(ks)
            ref = bc or b
            tails = lambda x: sum(1 for k in ks if k in ref and x[k]["score"] < TAIL * ref[k]["score"])
            cnt = lambda x, f: sum(1 for k in ks if f(x[k]))
            lines.append(f"{room:16s} {n:4d} {sum(p for p, _ in pp) / n:11,.0f} {sum(q for _, q in pp) / n:11,.0f} "
                         f"{pct(tot):>8s} {'[' + pct(lo) + ', ' + pct(hi) + ']':>19s} "
                         f"{sum(u[k]['rank'] for k in ks) / n:5.2f}/{sum(b[k]['rank'] for k in ks) / n:5.2f} "
                         f"{cnt(u, lambda r: r['stores'] == 0):3d}/{cnt(b, lambda r: r['stores'] == 0):<3d} "
                         f"{cnt(u, lambda r: r['stores'] == 1):4d}/{cnt(b, lambda r: r['stores'] == 1):<3d} "
                         f"{tails(u):3d}/{tails(b):<3d}")
        lines.append("")
    return lines


def main(argv: list[str] | None = None) -> int:
    ap = argparse.ArgumentParser(description=__doc__.split("\n")[0])
    ap.add_argument("--arms", default="spice,spice-efde523,spice-00e813d", help="first = candidate")
    ap.add_argument("--rooms", default="control,strong")
    ap.add_argument("--suite", default="finals40")
    ap.add_argument("--ticks", default="500")
    ap.add_argument("--games", type=int, default=192)
    ap.add_argument("--seed", type=int, default=94000)
    ap.add_argument("--jitter", type=int, default=0, help="league --jitter (0: the preset's)")
    ap.add_argument("--clock-skew", type=int, default=0, help="league --clock-skew (0: the preset's)")
    ap.add_argument("--league-bin", default="", help="a hybrid league binary (default: build it)")
    ap.add_argument("--parallel", type=int, default=2)
    ap.add_argument("--leak", action="store_true", help="arena/report.py leak table per arm and T")
    ap.add_argument("--cell", default="", help="ignored: labels a lab run")
    if argv is None:
        argv = sys.argv[1:] + [x for k, v in sorted(os.environ.items()) if k.startswith("LAB_PARAM_")
                               and k != "LAB_PARAM_LEAK" for x in (f"--{k[10:].lower().replace('_', '-')}", v)]
        if os.environ.get("LAB_PARAM_LEAK", "").lower() in ("1", "true", "yes"):
            argv.append("--leak")
    a = ap.parse_args(argv)
    arms = [x.strip() for x in a.arms.split(",") if x.strip()]
    rooms = [x.strip() for x in a.rooms.split(",") if x.strip()]
    ticks = [int(x) for x in a.ticks.split(",") if x.strip()]
    workers = int(os.environ.get("LAB_CPUS") or 0) or os.cpu_count() or 1
    par = max(1, min(a.parallel, workers))
    out = Path(os.environ["LAB_OUTPUT_DIR"]) / "l94" if os.environ.get("LAB_OUTPUT_DIR") else \
        Path(tempfile.mkdtemp(prefix="l94-"))
    out.mkdir(parents=True, exist_ok=True)
    if a.league_bin:
        exe = Path(a.league_bin).resolve()
    else:
        import hybrid  # noqa: E402
        olds = [x[len("spice-"):] for x in arms if re.fullmatch(r"spice-[0-9a-f]{7,40}", x)]
        exe = hybrid.build(olds, out / "league-hybrid")
    head = subprocess.run(["git", "rev-parse", "--short", "HEAD"], cwd=REPO, capture_output=True, text=True).stdout.strip()
    print(f"[league94] commit {head} arms={arms} rooms={rooms} suite={a.suite} T={ticks} games={a.games} seed={a.seed} "
          f"jitter={a.jitter or 'preset'} skew={a.clock_skew or 'preset'} workers={workers}", flush=True)
    jobs = [(room, t, arm) for t in ticks for room in rooms for arm in arms]
    with concurrent.futures.ThreadPoolExecutor(par) as pool:
        futs = {pool.submit(run_one, exe, room, t, arm, a, out, max(1, workers // par)): (room, t, arm)
                for room, t, arm in jobs}
        paths = {futs[f]: f.result() for f in concurrent.futures.as_completed(futs)}
    res = {key: records(p, key[2]) for key, p in paths.items()}
    print("PG94H suite seed jitter skew room T game map arm " + " ".join(FIELDS))
    for (room, t, arm) in jobs:
        for k, r in sorted(res[(room, t, arm)].items()):
            print(f"PG94 {a.suite} {a.seed} {a.jitter} {a.clock_skew} {room} {t} {k} {r['map']} {label(arm)} "
                  + " ".join(num(r[f]) for f in FIELDS))
    print()
    for t in ticks:
        print("\n".join(cell_rows(res, arms, rooms, t)))
    if a.leak:
        for t in ticks:
            for arm in arms:
                files = [str(paths[(room, t, arm)]) for room in rooms]
                p = subprocess.run([sys.executable, str(REPO / "arena/report.py"), *files, "--us", G.us_entry(arm)[0]],
                                   cwd=REPO, capture_output=True, text=True)
                print(f"===== LEAK {label(arm)} T={t} rooms={','.join(rooms)} suite={a.suite} =====")
                print(p.stdout if p.returncode == 0 else p.stderr[-2000:])
    print(f"[league94] JSONL in {out}", flush=True)
    return 0


if __name__ == "__main__":
    sys.exit(main())
