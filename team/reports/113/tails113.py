"""Card #113: list the games where one spice entry ends far below another in the same game (ladder-sq vs main).

    python3 team/reports/113/tails113.py --us spice@bot/params/ladder-sq.json [--baseline spice] \
        --mode gauntlet --rooms allin [--suite finals40] [--ticks 500] [--games 128] [--seed 86000]
    python3 team/reports/113/tails113.py --us spice@bot/params/ladder-sq.json --mode pair [--rival rusher] \
        --suite likely --games 192 --seed 78960

mode gauntlet: the gauntlet's lineups (arena/gauntlet.py: control is always played) for --us and --baseline on the
same games. mode pair: team/reports/100/pair_ab.py's lineups (the strong field with one --rival, and its control).
Per room it prints the total change, the gauntlet's tails (below 0.75 x the BASELINE's control score of the same
game; the baseline's control can never be its own tail) and the symmetric ones (us below 0.75 x the baseline in
the same room and game, and the baseline below 0.75 x us), then one GAME line per game whose us/base ratio is
below --show-lo or above --show-hi: scores, both arms' stores (customers / price paid) and the league replay
command of the us arm. The games are then replayed locally with --bid-log (team/reports/113/classify113.py).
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


def pair_lineups(us: str, rival: str) -> dict[str, str]:
    entry, _ = G.us_entry(us)
    rent, _ = G.us_entry(rival)
    return {"room": f"{entry}:1+{rent}:1+vanilla-opus-v2:2+{FIELD}", "control": f"{entry}:1+vanilla-opus-v2:3+{FIELD}"}


def load(path: Path, name: str) -> dict[int, dict]:
    out = {}
    with open(path) as f:
        for line in f:
            if line.strip():
                g = json.loads(line)
                h = next(x for x in g["houses"] if x["name"] == name)
                out[g["game"]] = {"score": h["score"], "rank": h.get("rank", 0), "map": g.get("map", ""),
                                  "stores": [(s.get("name", "?"), s.get("customers", 0), s.get("paid", 0))
                                             for s in h.get("storeResults") or []],
                                  "spend": (h.get("telemetry") or {}).get("auctionSpend", 0),
                                  "replay": g.get("replay", "")}
    return out


def main() -> int:
    ap = argparse.ArgumentParser(description=__doc__.split("\n")[0])
    ap.add_argument("--us", required=True)
    ap.add_argument("--baseline", default="spice")
    ap.add_argument("--mode", default="gauntlet", choices=["gauntlet", "pair"])
    ap.add_argument("--rooms", default="allin")
    ap.add_argument("--rival", default="rusher")
    ap.add_argument("--suite", default="finals40")
    ap.add_argument("--ticks", type=int, default=500)
    ap.add_argument("--games", type=int, default=128)
    ap.add_argument("--seed", type=int, default=86000)
    ap.add_argument("--show-lo", type=float, default=0.85)
    ap.add_argument("--show-hi", type=float, default=1.25)
    ap.add_argument("--out", default="")
    ap.add_argument("--tag", default="", help="ignored (labels a lab run)")
    argv = sys.argv[1:] + [x for k, v in sorted(os.environ.items()) if k.startswith("LAB_PARAM_")
                           for x in (f"--{k[10:].lower().replace('_', '-')}", v)]
    a = ap.parse_args(argv)
    out = Path(a.out or os.environ.get("LAB_OUTPUT_DIR") or "tails113-out") / "tails113"
    out.mkdir(parents=True, exist_ok=True)
    exe = G.build_league()[0]
    workers = int(os.environ.get("LAB_CPUS") or 0) or os.cpu_count() or 1
    par = 2
    jobs = {}
    for arm, entry in (("us", a.us), ("base", a.baseline)):
        if a.mode == "pair":
            for room, lu in pair_lineups(entry, a.rival).items():
                jobs[(room, arm)] = lu
        else:
            for room in ["control"] + [r for r in a.rooms.split("+") if r and r != "control"]:
                jobs[(room, arm)] = G.lineup(room, entry)

    def play(key) -> Path:
        path = out / f"{key[0]}-{key[1]}.jsonl".replace("/", "_")
        cmd = [str(exe), "--lineup", jobs[key], "--suite", a.suite, "--preset", "finals", "--map-visible",
               "--ticks", str(a.ticks), "--games", str(a.games), "--seed", str(a.seed),
               "--workers", str(max(1, workers // par)), "--out", str(path)]
        p = subprocess.run(cmd, cwd=G.REPO, capture_output=True, text=True)
        if p.returncode != 0:
            raise SystemExit(f"league failed ({p.returncode}): {p.stderr[-2000:]}\n{' '.join(cmd)}")
        return path

    with concurrent.futures.ThreadPoolExecutor(par) as pool:
        paths = dict(zip(jobs, pool.map(play, list(jobs))))
    nu, nb = G.us_name(a.us), G.us_name(a.baseline)
    R = {k: load(p, nu if k[1] == "us" else nb) for k, p in paths.items()}
    rooms = sorted({k[0] for k in jobs}, key=lambda r: (r != "control", r))
    bctl = R[("control", "base")]
    print(f"tails113: us={a.us} baseline={a.baseline} mode={a.mode} suite={a.suite} T={a.ticks} seed={a.seed} "
          f"games={a.games}")
    for room in rooms:
        us, base = R[(room, "us")], R[(room, "base")]
        ks = sorted(us.keys() & base.keys() & bctl.keys())
        tot, lo, hi = G.total_interval([(us[g]["score"], base[g]["score"]) for g in ks])
        t_us = [g for g in ks if us[g]["score"] < 0.75 * bctl[g]["score"]]
        t_base = [g for g in ks if base[g]["score"] < 0.75 * bctl[g]["score"]]
        s_loss = [g for g in ks if us[g]["score"] < 0.75 * base[g]["score"]]
        s_win = [g for g in ks if base[g]["score"] < 0.75 * us[g]["score"]]
        ci = f"[{100 * lo:+.2f}, {100 * hi:+.2f}]" if lo is not None else ""
        print(f"ROOM {room}: total {100 * tot:+.2f}% {ci}; tails vs base ctl us {len(t_us)} {t_us} base {len(t_base)} "
              f"{t_base}; symmetric: us<0.75 base {len(s_loss)} {s_loss}, base<0.75 us {len(s_win)} {s_win}")
    for room in rooms:
        us, base = R[(room, "us")], R[(room, "base")]
        for g in sorted(us.keys() & base.keys()):
            u, b = us[g], base[g]
            r = u["score"] / max(1, b["score"])
            if a.show_lo <= r <= a.show_hi:
                continue
            fs = lambda x: " ; ".join(f"{n} {c}c {p:,}" for n, c, p in x["stores"])  # noqa: E731
            print(f"GAME room={room} g={g} map={u['map']} ratio={r:.3f} us={u['score']:,} base={b['score']:,} "
                  f"basectl={bctl[g]['score']:,} | us: {fs(u)} (spend {u['spend']:,}) | base: {fs(b)} "
                  f"(spend {b['spend']:,})")
            print(f"  replay: {u['replay']}")
    return 0


if __name__ == "__main__":
    sys.exit(main())
