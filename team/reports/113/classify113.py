"""Card #113: replay the games tails113.py listed, both arms with the bid log, and say what happened in each.

    python3 team/reports/113/classify113.py LOG [LOG ...] [--us spice@bot/params/ladder-sq.json] [--baseline spice]
        [--lo 0.75] [--hi 0] [--rooms allin,control] [--json out.jsonl]

LOG = the text of a tails113.py run (`lab logs <run> > f`). For every GAME line with ratio below --lo (and, with
--hi > 0, above --hi) in the chosen rooms, the us arm's replay line is played again locally with --bid-log
(single-game replays, ~1 s each), then the same game with the baseline entry in our seat. The store customers are the
map's static ones (zone population / stores of the zone, summed over the store's zones; bot/cmd/mapgen builds the
map: variant 1 + game / maps in the suite).

Per game it prints both arms' stores (round, customers, price), every round either arm's spice bid on or won (our top
bid attempt, winner, price), and labels:
  ops          our customers >= 0.9 x the baseline's: the auction is not the loss
  skip         a store the baseline won got no bid from us; outbid: we bid on it and lost (our top bid / the price)
  oneshot      that store went to a rival paying >= 0.5 x the starting cash
  early        we bought, before the baseline's first store, a store it did not buy
  filler       one of our stores has < 0.6 x the customers of the baseline's worse store
  one-store    fewer stores than the baseline; desperate: a store bought in the last 4 rounds of the sale
  unspent      we spent < 0.8 x what the baseline spent on stores
  better-gone  after our first skip, the stores at least as good as the skipped one went to one-shot buyers (count)
Stdlib only.
"""
from __future__ import annotations

import argparse
import json
import re
import subprocess
import sys
import tempfile
from pathlib import Path

REPO = Path(__file__).resolve().parents[3]
SCRATCH = Path(tempfile.gettempdir()) / "c113"
SEAT = "spice-1"
SUITE_LEN = {"finals40": 16, "likely": 8}
ONESHOT = 0.5


_built: set[str] = set()


def build(name: str) -> Path:
    """bot/cmd/<name> from this checkout, built once per process (never a stale binary from another branch)."""
    exe = SCRATCH / name
    if name not in _built:
        SCRATCH.mkdir(parents=True, exist_ok=True)
        subprocess.run(["go", "build", "-o", str(exe), f"./cmd/{name}"], cwd=REPO / "bot", check=True)
        _built.add(name)
    return exe


def static_q(suite: str, mapname: str, game: int) -> dict[str, float]:
    variant = 1 + game // SUITE_LEN[suite]
    d = SCRATCH / f"maps-{suite}-v{variant}"
    f = d / (f"{mapname}.json" if variant == 1 else f"{mapname}.v{variant}.json")
    if not f.exists():
        subprocess.run([str(build("mapgen")), "--suite", suite, "--variant", str(variant), "--dir", str(d)],
                       check=True, capture_output=True)
    m = json.loads(f.read_text())
    q: dict[str, float] = {}
    for z in m["zones"]:
        for s in z["stores"]:
            q[s] = q.get(s, 0) + z["population"] / len(z["stores"])
    return q


def replay(cmd: str, out: Path) -> dict:
    args = cmd.split()
    args[0] = str(build("league"))
    subprocess.run(args + ["--bid-log", "--out", str(out)], cwd=REPO, check=True, capture_output=True)
    return json.loads(out.read_text().splitlines()[0])


def localize(cmd: str, entry: str) -> str:
    """The replay command with `entry` (spice or spice@params) in our seat, params path made local."""
    name, at, path = entry.partition("@")
    if at:
        entry = f"{name}@{(REPO / path).resolve() if not Path(path).is_absolute() else path}"
    return re.sub(r"--lineup=\S+?:1\+", f"--lineup={entry}:1+", cmd, count=1)


def seat(g: dict) -> dict:
    return next(h for h in g["houses"] if h["name"] == SEAT)


def top_bid(r: dict) -> int:
    return max([b.get("a", 0) for b in r.get("log") or [] if b.get("h") == SEAT] or [0])


def tried(r: dict) -> bool:
    return any(b.get("h") == SEAT for b in r.get("log") or [])


def analyse(room: str, gid: int, u: dict, b: dict, q: dict[str, float], start: int) -> dict:
    ru, rb = u["rounds"], b["rounds"]
    n = len(ru)
    wins = lambda rs: [(i, r["store"], q.get(r["store"], 0), r.get("price", 0)) for i, r in enumerate(rs)  # noqa: E731
                       if r.get("winner") == SEAT]
    wu, wb = wins(ru), wins(rb)
    cu, cb = sum(x[2] for x in wu), sum(x[2] for x in wb)
    hu, hb = seat(u), seat(b)
    su, sb = hu["telemetry"]["auctionSpend"], hb["telemetry"]["auctionSpend"]
    labels, notes = [], []
    if cu >= 0.9 * cb:
        labels.append("ops")
    ustores = {x[1] for x in wu}
    first_skip = None
    for i, st, qq, price in wb:
        if st in ustores:
            continue
        r = next((r for r in ru if r["store"] == st), None)
        if r is None:
            continue
        j = ru.index(r)
        held = sum(1 for x in wu if x[0] < j)
        win, pr = r.get("winner") or "-", r.get("price", 0)
        kind = "skip" if not tried(r) else "outbid"
        if held >= 2:
            kind = "full"
        one = win != "-" and pr >= ONESHOT * start
        labels.append(kind + ("-oneshot" if one else ""))
        notes.append(f"{kind} r{j} {st} {qq:.0f}c (base paid {price:,}): our top {top_bid(r):,}, went to {win} at "
                     f"{pr:,}")
        if kind == "skip" and first_skip is None:
            first_skip = (j, qq)
    if wb and wu and wu[0][0] < wb[0][0] and wu[0][1] not in {x[1] for x in wb}:
        labels.append("early")
    if wb and any(x[2] < 0.6 * min(y[2] for y in wb) for x in wu):
        labels.append("filler")
    if len(wu) < len(wb):
        labels.append("one-store" if len(wu) == 1 else "dnq" if not wu else "fewer")
    if any(x[0] >= n - 4 for x in wu) and not any(x[0] >= n - 4 for x in wb):
        labels.append("desperate")
    if su < 0.8 * sb:
        labels.append("unspent")
    if first_skip is not None:
        j0, q0 = first_skip
        later = [r for r in ru[j0 + 1:] if q.get(r["store"], 0) >= q0]
        gone = [r for r in later if r.get("winner") not in (None, "", SEAT) and r.get("price", 0) >= ONESHOT * start]
        if later:
            labels.append(f"better-gone {len(gone)}/{len(later)}")
    return {"room": room, "game": gid, "map": u.get("map"), "us": hu["score"], "base": hb["score"],
            "ratio": hu["score"] / max(1, hb["score"]), "cust_us": cu, "cust_base": cb, "spend_us": su, "spend_base": sb,
            "wins_us": wu, "wins_base": wb, "labels": labels, "notes": notes,
            "rep_us": {k: v for k, v in hu.get("report", {}).items() if k.startswith(("aguard", "av2", "bid"))},
            "rep_base": {k: v for k, v in hb.get("report", {}).items() if k.startswith(("aguard", "av2", "bid"))}}


def show(a: dict, u: dict, b: dict, q: dict[str, float]) -> None:
    fw = lambda ws: "; ".join(f"r{i} {s} {c:.0f}c {p:,}" for i, s, c, p in ws)  # noqa: E731
    print(f"\n== {a['room']} g{a['game']} {a['map']}: us {a['us']:,} vs base {a['base']:,} ({a['ratio'] - 1:+.0%}); "
          f"customers {a['cust_us']:.0f} vs {a['cust_base']:.0f}; spend {a['spend_us']:,} vs {a['spend_base']:,}")
    print(f"   us:   {fw(a['wins_us'])}\n   base: {fw(a['wins_base'])}")
    print(f"   labels: {', '.join(a['labels'])}")
    for x in a["notes"]:
        print(f"   - {x}")
    print(f"   rep us {a['rep_us']}\n   rep base {a['rep_base']}")
    for i, (ru, rb) in enumerate(zip(u["rounds"], b["rounds"])):
        if not (tried(ru) or tried(rb) or ru.get("winner") == SEAT or rb.get("winner") == SEAT):
            continue
        f = lambda r: (f"{'WON' if r.get('winner') == SEAT else 'bid' if tried(r) else ' - '} top {top_bid(r):>6,} "  # noqa: E731
                       f"-> {str(r.get('winner') or '-')[:18]:18s} {r.get('price', 0):>6,}")
        same = "" if ru["store"] == rb["store"] else f" (base: {rb['store']})"
        print(f"   r{i:02d} {ru['store'][:22]:22s} {q.get(ru['store'], 0):4.0f}c | us {f(ru)} | base {f(rb)}{same}")


def main() -> int:
    ap = argparse.ArgumentParser()
    ap.add_argument("logs", nargs="+")
    ap.add_argument("--us", default="spice@bot/params/ladder-sq.json")
    ap.add_argument("--baseline", default="spice")
    ap.add_argument("--lo", type=float, default=0.75)
    ap.add_argument("--hi", type=float, default=0)
    ap.add_argument("--rooms", default="")
    ap.add_argument("--quiet", action="store_true", help="no round table")
    ap.add_argument("--json", default="")
    a = ap.parse_args()
    rooms = set(a.rooms.split(",")) if a.rooms else None
    games = []
    for log in a.logs:
        lines = Path(log).read_text().splitlines()
        suite = next((re.search(r"suite=(\S+)", x).group(1) for x in lines if x.startswith("tails113:")), "finals40")
        for i, line in enumerate(lines):
            m = re.match(r"GAME room=(\S+) g=(\d+) map=(\S+) ratio=([\d.]+)", line)
            if not m:
                continue
            room, gid, ratio = m.group(1), int(m.group(2)), float(m.group(4))
            if rooms and room not in rooms:
                continue
            if not (ratio < a.lo or (a.hi > 0 and ratio > a.hi)):
                continue
            rep = lines[i + 1].split("replay: ", 1)[1].strip()
            games.append((suite, room, gid, rep))
    out = []
    for suite, room, gid, rep in games:
        u = replay(localize(rep, a.us), SCRATCH / "u.jsonl")
        b = replay(localize(rep, a.baseline), SCRATCH / "b.jsonl")
        q = static_q(suite, u["map"], gid)
        an = analyse(room, gid, u, b, q, u["config"]["startingBalance"])
        an["suite"] = suite
        out.append(an)
        if a.quiet:
            print(f"{room} g{gid} {an['ratio'] - 1:+.0%} cust {an['cust_us']:.0f}/{an['cust_base']:.0f}: "
                  f"{', '.join(an['labels'])}")
        else:
            show(an, u, b, q)
    if a.json:
        with open(a.json, "w") as f:
            for x in out:
                f.write(json.dumps(x) + "\n")
    counts: dict[str, int] = {}
    for x in out:
        for lab in {re.sub(r" \d+/\d+$", "", l) for l in x["labels"]}:
            counts[lab] = counts.get(lab, 0) + 1
    print(f"\n{len(out)} games; label counts: " + ", ".join(f"{k} {v}" for k, v in sorted(counts.items(), key=lambda kv: -kv[1])))
    return 0


if __name__ == "__main__":
    sys.exit(main())
