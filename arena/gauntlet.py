"""Gauntlet: how much each kind of rival hurts our bot in the fast simulator, worst games included.

    python3 arena/gauntlet.py --us spice --ticks 500 --games 32
    python3 arena/gauntlet.py --us spice@bot/params/x.json --ticks 500,50 --rooms whale,pulse,mirror

Every room is the same finals-like field (bot/cmd/league, --preset finals --map-visible on the finals40 suite):

    US + vanilla-gemini-v2:5 + MID + vanilla-gemini:3 + vanilla-opus:2 + creeper:1 + profitmax:1 + scavenger:1 + sniper:1

with MID = vanilla-opus-v2:5 in the control room, X:4 + vanilla-opus-v2:1 in the room of adversary X, and 4 more
copies of US + vanilla-opus-v2:1 in the "mirror" room. All rooms play the same games (same --seed and --games:
game i has the same map, seating and seeds), so each game of a room is compared with the same game of the
control room: the paired score change (room - control) / control.

Per room and game length: mean paired change, our mean rank, DNQ rate, games below -25 %, the worst game. Then
the three worst games overall with their cause: "stores" when our stores' customers (population share at the
start) are below 70 % of control's (the auction went wrong: customers and price paid, ours vs control), else
"operations" (rating, stockout ticks and shield ticks of our worst store, vs control). Last, LAB_METRIC lines:
gauntlet_mean_min (the worst room's mean paired change, ratio), gauntlet_tail_games (games below -25 %, summed
over rooms), gauntlet_worst (the worst paired change of any game, ratio), gauntlet_dnq (our DNQ rate over every
game played, control included).

House names are numbered per strategy across the whole lineup (league), so "us" is always <strategy>-1 even
when the same strategy also plays as a rival (mirror room, or --us sniper).

Stdlib only. The league binary is built from bot/ with the arena toolchain unless --league-bin is given.
"""
from __future__ import annotations

import argparse
import concurrent.futures
import json
import os
import re
import shutil
import subprocess
import sys
import tempfile
import time
from pathlib import Path

REPO = Path(__file__).resolve().parent.parent

DEFAULT_ROOMS = ["kamikaze", "unpriced", "blitz", "dumper", "pebble", "cornerer", "filler", "driver", "whale", "sniper",
                 "creeper", "capholder", "follower", "flipper", "allin", "pulse", "oscillator", "warrior", "jammer",
                 "mirror"]
CONTROL = "control"
MIRROR = "mirror"
FILLER = "vanilla-opus-v2"  # the strategy an adversary replaces in the room (5 of them in control)
TAIL = -0.25                # a game below this paired change counts in the tail
STORES_SHARE = 0.70         # "stores" cause: our customers below this share of control's


# ---------- lineups ----------

def us_entry(us: str) -> tuple[str, str]:
    """(lineup entry without count, strategy name). A params path is made absolute (league runs in the repo)."""
    entry = us.strip()
    head, sep, tail = entry.rpartition(":")
    if sep and tail.isdigit() and "@" not in tail:
        entry = head
    name, at, path = entry.partition("@")
    if at:
        p = Path(path)
        if not p.is_absolute():
            p = (Path.cwd() / p).resolve()
        entry = f"{name}@{p}"
    return entry, name


def lineup(room: str, us: str) -> str:
    entry, _ = us_entry(us)
    if room == CONTROL:
        mid = f"{FILLER}:5"
    elif room == MIRROR:
        mid = f"{entry}:4+{FILLER}:1"
    else:
        mid = f"{us_entry(room)[0]}:4+{FILLER}:1"  # an adversary may carry params: jammer@file.json
    return (f"{entry}:1+vanilla-gemini-v2:5+{mid}+vanilla-gemini:3+vanilla-opus:2+creeper:1+profitmax:1"
            f"+scavenger:1+sniper:1")


# ---------- reading league output ----------

def us_name(us: str) -> str:
    return us_entry(us)[1] + "-1"


def find_us(game: dict, name: str) -> dict:
    hs = [h for h in game["houses"] if h["name"] == name]
    if len(hs) != 1:
        raise SystemExit(f"game {game.get('game')}: {len(hs)} houses named {name!r}; the league binary must number "
                         f"copies across the lineup (bot/cmd/league after card #48): rebuild it or drop --league-bin")
    return hs[0]


def record(game: dict, name: str) -> dict:
    """What the gauntlet needs about us in one game."""
    h = find_us(game, name)
    return {"game": game["game"], "map": game.get("map", ""), "score": h["score"], "rank": h.get("rank", 0),
            "dnq": h.get("stores", 0) == 0 or h.get("class") == "DNQ", "stores": h.get("storeResults") or [],
            "replay": game.get("replay", "")}


def load(path: Path | str, name: str) -> dict[int, dict]:
    out = {}
    with open(path) as f:
        for line in f:
            line = line.strip()
            if line:
                g = json.loads(line)
                out[g["game"]] = record(g, name)
    return out


# ---------- analysis ----------

def change(ctl: dict, room: dict) -> float:
    return (room["score"] - ctl["score"]) / max(1, ctl["score"])


def pair(ctl: dict[int, dict], room: dict[int, dict]) -> list[tuple[int, float]]:
    """(game, paired change) for the games both rooms played, worst first."""
    return sorted(((k, change(ctl[k], room[k])) for k in ctl.keys() & room.keys()), key=lambda x: (x[1], x[0]))


def summary(recs: dict[int, dict], pairs: list[tuple[int, float]] | None) -> dict:
    n = len(recs)
    s = {"n": n, "rank": sum(r["rank"] for r in recs.values()) / max(1, n),
         "dnq": sum(1 for r in recs.values() if r["dnq"]) / max(1, n),
         "score": sum(r["score"] for r in recs.values()) / max(1, n), "mean": None, "tail": None, "worst": None}
    if pairs is not None:
        s["mean"] = sum(d for _, d in pairs) / len(pairs) if pairs else 0.0
        s["tail"] = sum(1 for _, d in pairs if d < TAIL)
        s["worst"] = pairs[0] if pairs else None
    return s


def worst_store(stores: list[dict]) -> dict | None:
    return min(stores, key=lambda s: s.get("profit", 0)) if stores else None


def classify(ctl: dict, room: dict) -> tuple[str, str]:
    """Why we lost this game against control: ("stores", …) or ("operations", …)."""
    cust = lambda r: sum(s.get("customers", 0) for s in r["stores"])
    paid = lambda r: sum(s.get("paid", 0) for s in r["stores"])
    if cust(room) < STORES_SHARE * cust(ctl):
        return "stores", (f"customers {cust(room)} vs {cust(ctl)}, paid {paid(room):,} vs {paid(ctl):,} "
                          f"({len(room['stores'])} vs {len(ctl['stores'])} stores)")
    w = worst_store(room["stores"])
    if w is None:
        return "operations", "no store"
    same = [s for s in ctl["stores"] if s.get("name") == w.get("name")]
    c = same[0] if same else worst_store(ctl["stores"]) or {}
    return "operations", (f"worst store {w.get('name', '?')}: rating {w.get('rating', 0):.2f} vs {c.get('rating', 0):.2f}, "
                          f"stockout ticks {w.get('stockoutTicks', 0)} vs {c.get('stockoutTicks', 0)}, "
                          f"shield ticks {w.get('zeroDemandTicks', 0)} vs {c.get('zeroDemandTicks', 0)}, "
                          f"profit {w.get('profit', 0):,} vs {c.get('profit', 0):,}")


def metrics(results: dict[tuple[int, str], dict[int, dict]]) -> dict:
    """LAB_METRIC values over every (ticks, room) of results; the control rooms are the keys with room CONTROL."""
    mean_min, tail, worst, dnq, n = None, 0, None, 0, 0
    for (t, room), recs in results.items():
        dnq += sum(1 for r in recs.values() if r["dnq"])
        n += len(recs)
        if room == CONTROL:
            continue
        ps = pair(results[(t, CONTROL)], recs)
        s = summary(recs, ps)
        if ps:
            mean_min = s["mean"] if mean_min is None else min(mean_min, s["mean"])
            worst = ps[0][1] if worst is None else min(worst, ps[0][1])
        tail += s["tail"]
    return {"gauntlet_mean_min": mean_min or 0.0, "gauntlet_tail_games": tail, "gauntlet_worst": worst or 0.0,
            "gauntlet_dnq": dnq / max(1, n)}


def worst_games(results: dict[tuple[int, str], dict[int, dict]], k: int = 3) -> list[tuple[float, int, str, int]]:
    """The k worst (change, ticks, room, game) over every adversary room."""
    out = []
    for (t, room), recs in results.items():
        if room != CONTROL:
            out += [(d, t, room, g) for g, d in pair(results[(t, CONTROL)], recs)]
    return sorted(out)[:k]


def label(room: str) -> str:
    """A room as printed: jammer@/x/late.json -> jammer@late."""
    name, at, path = room.partition("@")
    return f"{name}@{Path(path).stem}" if at else name


def report(results: dict[tuple[int, str], dict[int, dict]], ticks: list[int], rooms: list[str]) -> list[str]:
    lines = []
    for t in ticks:
        ctl = results[(t, CONTROL)]
        cs = summary(ctl, None)
        lines.append(f"T={t}: {cs['n']} games, control: score {cs['score']:,.0f}, rank {cs['rank']:.2f}, "
                     f"dnq {100 * cs['dnq']:.1f}%")
        lines.append(f"{'room':12s} {'mean':>7s} {'rank':>6s} {'dnq%':>6s} {'<-25%':>6s}  worst game")
        lines.append(f"{CONTROL:12s} {'':>7s} {cs['rank']:6.2f} {100 * cs['dnq']:6.1f} {'':>6s}")
        for room in rooms:
            recs = results[(t, room)]
            s = summary(recs, pair(ctl, recs))
            w = ""
            if s["worst"]:
                g, d = s["worst"]
                w = (f"{100 * d:+.0f}% g{g} {recs[g]['map']} ({ctl[g]['score'] / 1e6:.2f}M -> {recs[g]['score'] / 1e6:.2f}M, "
                     f"rank {ctl[g]['rank']} -> {recs[g]['rank']})")
            lines.append(f"{label(room):12s} {100 * s['mean']:+6.1f}% {s['rank']:6.2f} {100 * s['dnq']:6.1f} {s['tail']:6d}  {w}")
        lines.append("")
    lines.append("worst games:")
    for d, t, room, g in worst_games(results):
        ctl, rec = results[(t, CONTROL)][g], results[(t, room)][g]
        cause, detail = classify(ctl, rec)
        lines.append(f"  T={t} {label(room)} g{g} {rec['map']}: {100 * d:+.0f}% ({ctl['score']:,} -> {rec['score']:,}, "
                     f"rank {ctl['rank']} -> {rec['rank']}); {cause}: {detail}")
        if rec["replay"]:
            lines.append(f"      replay: {rec['replay']}")
    lines.append("")
    for k, v in metrics(results).items():
        lines.append(f"LAB_METRIC {k}={v:.4f}" if isinstance(v, float) else f"LAB_METRIC {k}={v}")
    return lines


# ---------- running league ----------

def build_league() -> tuple[Path, Path]:
    sys.path.insert(0, str(REPO / "arena"))
    import toolchain  # noqa: E402
    d = toolchain.private_bin_dir()
    return toolchain.build_go(REPO / "bot", "./cmd/league", d / "league"), d


def stem(room: str, t: int) -> str:
    """File name of a room's output: jammer@/x/late.json -> jammer@late-T500."""
    return re.sub(r"[^A-Za-z0-9@_.-]+", "_", label(room)) + f"-T{t}"


def run_room(exe: Path, room: str, t: int, a, out: Path, workers: int) -> Path:
    path = out / f"{stem(room, t)}.jsonl"
    cmd = [str(exe), "--lineup", lineup(room, a.us), "--suite", a.suite, "--preset", a.preset, "--ticks", str(t),
           "--games", str(a.games), "--seed", str(a.seed), "--workers", str(workers), "--out", str(path)]
    if not a.map_hidden:
        cmd.append("--map-visible")
    t0 = time.time()
    p = subprocess.run(cmd, cwd=REPO, capture_output=True, text=True)
    (out / f"{stem(room, t)}.txt").write_text(p.stdout + p.stderr)
    if p.returncode != 0:
        raise SystemExit(f"league failed for room {label(room)} T={t} ({p.returncode}):\n{p.stderr[-2000:]}\n{' '.join(cmd)}")
    print(f"[gauntlet] {label(room)} T={t}: {time.time() - t0:.0f}s", file=sys.stderr, flush=True)
    return path


def main(argv: list[str] | None = None) -> int:
    ap = argparse.ArgumentParser(description=__doc__.split("\n")[0])
    ap.add_argument("--us", default="spice", help="our lineup entry: spice, spice@bot/params/x.json")
    ap.add_argument("--ticks", default="500", help="game lengths, comma-separated (default 500)")
    ap.add_argument("--games", type=int, default=32)
    ap.add_argument("--seed", type=int, default=1)
    ap.add_argument("--rooms", default="all", help="all | room,room (adversary strategies, strategy@params.json, or mirror)")
    ap.add_argument("--league-bin", help="a built bot/cmd/league (default: build it from bot/)")
    ap.add_argument("--workers", type=int, default=0, help="cores in all (default $LAB_CPUS, else all)")
    ap.add_argument("--parallel", type=int, default=2, help="rooms played at once (they share --workers)")
    ap.add_argument("--out", help="directory for the per-room JSONL (default: a temporary directory)")
    ap.add_argument("--suite", default="finals40")
    ap.add_argument("--preset", default="finals")
    ap.add_argument("--map-hidden", action="store_true", help="do not pass --map-visible")
    if argv is None:  # on the lab every --grid parameter arrives as LAB_PARAM_<NAME> (as in arena/gorun.py)
        argv = sys.argv[1:] + [x for k, v in sorted(os.environ.items()) if k.startswith("LAB_PARAM_")
                               for x in (f"--{k[10:].lower().replace('_', '-')}", v)]
    a = ap.parse_args(argv)

    ticks = [int(x) for x in a.ticks.split(",") if x.strip()]
    rooms = DEFAULT_ROOMS if a.rooms == "all" else [r.strip() for r in a.rooms.split(",") if r.strip()]
    rooms = [r for r in rooms if r != CONTROL]
    workers = a.workers or int(os.environ.get("LAB_CPUS") or 0) or os.cpu_count() or 1
    par = max(1, min(a.parallel, workers))
    if a.out:
        out = Path(a.out).resolve()
    elif os.environ.get("LAB_OUTPUT_DIR"):
        out = Path(os.environ["LAB_OUTPUT_DIR"]) / "gauntlet"
    else:
        out = Path(tempfile.mkdtemp(prefix="gauntlet-"))
    out.mkdir(parents=True, exist_ok=True)
    print(f"[gauntlet] us={a.us} ticks={ticks} games={a.games} seed={a.seed} rooms={len(rooms)} workers={workers} "
          f"out={out}", file=sys.stderr, flush=True)

    tmp = None
    exe = Path(a.league_bin).resolve() if a.league_bin else None
    if exe is None:
        exe, tmp = build_league()
    try:
        jobs = [(room, t) for t in ticks for room in [CONTROL] + rooms]
        with concurrent.futures.ThreadPoolExecutor(par) as pool:
            futs = {pool.submit(run_room, exe, room, t, a, out, max(1, workers // par)): (t, room) for room, t in jobs}
            paths = {futs[f]: f.result() for f in concurrent.futures.as_completed(futs)}
    finally:
        if tmp:
            shutil.rmtree(tmp, ignore_errors=True)
    name = us_name(a.us)
    results = {k: load(p, name) for k, p in paths.items()}
    print(f"gauntlet: us={a.us} ({name}), {a.games} games from seed {a.seed}, suite {a.suite}, preset {a.preset}, "
          f"map {'hidden' if a.map_hidden else 'visible'}; paired change = (room - control) / control, same games\n")
    print("\n".join(report(results, ticks, rooms)))
    print(f"\nper-room JSONL: {out}")
    return 0


if __name__ == "__main__":
    sys.exit(main())
