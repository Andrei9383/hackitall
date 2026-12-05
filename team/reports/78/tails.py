"""Card #78: what happened in the extra tail games of a spice variant (games where the variant ends below -25 % of the
baseline's control score and the baseline, same room and game, does not).

    python3 team/reports/78/tails.py --us spice@bot/params/ladder-sq.json --suite likely --ticks 200 --seed 78000 \
        --games 32 --rooms whale,sniper,allin,jammer,mirror,kamikaze [--max 10]

Plays the gauntlet's lineups (control is always played) for --us and --baseline on the same games, with the bid log,
and prints per room the tail counts (us/base) and the game ids, then for the worst extra-tail games: score, stores,
customers, auction spend of both arms, every auction round either arm's spice bid on or won (its top bid, winner,
price), and tags: one-store, dnq, paid-more, skipped (a store the baseline bought and the variant never bid on),
outbid (bid and lost), nothing-later (no win after the variant's last skip of a store the baseline bought).
Stdlib only; $LAB_CPUS workers. Lab grid parameters arrive as LAB_PARAM_* (--tag is accepted and ignored).
"""
from __future__ import annotations

import argparse
import json
import os
import subprocess
import sys
import tempfile
from pathlib import Path

REPO = Path(__file__).resolve().parents[3]
sys.path.insert(0, str(REPO / "arena"))
import gauntlet  # noqa: E402
import toolchain  # noqa: E402

SEAT = "spice-1"


def play(exe: Path, lineup: str, a, out: Path, workers: int) -> dict[int, dict]:
    cmd = [str(exe), "--lineup", lineup, "--games", str(a.games), "--seed", str(a.seed), "--workers", str(workers),
           "--map-visible", "--suite", a.suite, "--preset", "finals", "--ticks", str(a.ticks), "--bid-log", "--out", str(out)]
    p = subprocess.run(cmd, cwd=REPO, capture_output=True, text=True)
    if p.returncode != 0:
        raise SystemExit(f"league failed:\n{p.stderr[-2000:]}")
    games = {}
    for line in out.read_text().splitlines():
        if line.strip():
            g = json.loads(line)
            games[g["game"]] = g
    out.unlink()
    return games


def seat(g: dict) -> dict:
    return next(h for h in g["houses"] if h["name"] == SEAT)


def our_bid(r: dict) -> int:
    """Our top bid attempt in the round (accepted or refused)."""
    return max([b.get("a", 0) for b in r.get("log") or [] if b.get("h") == SEAT] or [0])


def tried(r: dict) -> bool:
    return any(b.get("h") == SEAT for b in r.get("log") or [])


def detail(room: str, gid: int, u: dict, b: dict, ctrl: float) -> None:
    hu, hb = seat(u), seat(b)
    pu, pb = hu["telemetry"]["auctionSpend"], hb["telemetry"]["auctionSpend"]
    print(f"\nTAIL {room} g{gid} {u.get('map')}: us {hu['score']:,} ({hu['score'] / ctrl - 1:+.0%} vs base control "
          f"{ctrl:,.0f}) rank {hu['rank']}, {hu['stores']} stores, {hu['customers']} customers, paid {pu:,} | base "
          f"{hb['score']:,} rank {hb['rank']}, {hb['stores']} stores, {hb['customers']} customers, paid {pb:,}")
    for arm, h in (("us", hu), ("base", hb)):
        print(f"  {arm} stores: " + "; ".join(f"{s['name']} z{s['zones']} {s['customers']} cust paid {s['paid']:,}"
                                             for s in h.get("storeResults") or []))
    tags = set()
    if hu["stores"] == 0:
        tags.add("dnq")
    if hu["stores"] < hb["stores"]:
        tags.add("one-store" if hu["stores"] == 1 else "fewer-stores")
    if pu > pb and hu["customers"] < hb["customers"]:
        tags.add("paid-more")
    last_skip, won_after = None, False
    unsold = 0
    for i, (ru, rb) in enumerate(zip(u["rounds"], b["rounds"])):
        wu, wb = ru.get("winner") == SEAT, rb.get("winner") == SEAT
        if not ru.get("winner"):
            unsold += 1
        if not (tried(ru) or tried(rb) or wu or wb):
            continue
        if wb and not tried(ru):
            tags.add("skipped")
            last_skip, won_after = i, False
        if tried(ru) and not wu and our_bid(ru) > 0:
            tags.add("outbid")
        if wu and last_skip is not None:
            won_after = True
        print(f"  r{i:02d} {ru['store'][:22]:22s} z{ru['zones']} | us: {'WON' if wu else 'bid' if tried(ru) else '-  '} "
              f"top {our_bid(ru):>6,} winner {str(ru.get('winner'))[:20]:20s} {ru.get('price', 0):>7,} | base: "
              f"{'WON' if wb else 'bid' if tried(rb) else '-  '} top {our_bid(rb):>6,} winner "
              f"{str(rb.get('winner'))[:20]:20s} {rb.get('price', 0):>7,}")
    if last_skip is not None and not won_after and hu["stores"] < hb["stores"]:
        tags.add("nothing-later")
    print(f"  unsold rounds (us arm): {unsold}; tags: {', '.join(sorted(tags)) or '-'}")


def main() -> int:
    ap = argparse.ArgumentParser()
    ap.add_argument("--us", required=True)
    ap.add_argument("--baseline", default="spice")
    ap.add_argument("--suite", default="finals40")
    ap.add_argument("--ticks", type=int, default=200)
    ap.add_argument("--seed", type=int, default=78000)
    ap.add_argument("--games", type=int, default=32)
    ap.add_argument("--rooms", default="mirror")
    ap.add_argument("--max", type=int, default=10)
    ap.add_argument("--tag", default="")
    argv = sys.argv[1:] + [x for k, v in sorted(os.environ.items()) if k.startswith("LAB_PARAM_")
                           for x in (f"--{k[10:].lower().replace('_', '-')}", v)]
    a = ap.parse_args(argv)
    workers = int(os.environ.get("LAB_CPUS") or 0) or 1
    exe = toolchain.build_go(REPO / "bot", "./cmd/league", toolchain.private_bin_dir() / "league-tails")
    rooms = ["control"] + [r for r in a.rooms.split(",") if r and r != "control"]
    tmp = Path(tempfile.mkdtemp(prefix="c78-tails-"))
    res = {}
    for room in rooms:
        for arm, who in (("us", a.us), ("base", a.baseline)):
            res[(room, arm)] = play(exe, gauntlet.lineup(room, who), a, tmp / f"{room}-{arm}.jsonl", workers)
    ctrl = {g: seat(x)["score"] for g, x in res[("control", "base")].items()}
    print(f"tails: us={a.us} baseline={a.baseline} suite {a.suite} T={a.ticks} {a.games} games from seed {a.seed}; "
          f"tail = below 0.75 x the baseline's control score, same game")
    extra = []
    for room in rooms:
        us, base = res[(room, "us")], res[(room, "base")]
        tu = sorted(g for g in us if seat(us[g])["score"] < 0.75 * ctrl[g])
        tb = sorted(g for g in base if seat(base[g])["score"] < 0.75 * ctrl[g])
        ex = [g for g in tu if g not in tb]
        print(f"{room:12s} tails us {len(tu):2d} {tu}  base {len(tb):2d} {tb}  extra {ex}")
        extra += [(seat(us[g])["score"] / max(1, seat(base[g])["score"]), room, g) for g in ex]
    extra.sort()
    seen = set()
    shown = 0
    for ratio, room, g in extra:
        if shown >= a.max:
            break
        key = (room == "mirror", g)
        if key in seen and room != "mirror":
            continue  # the same game in another room: shown once (rooms share maps and seats)
        seen.add(key)
        detail(room, g, res[(room, "us")][g], res[(room, "base")][g], ctrl[g])
        shown += 1
    return 0


if __name__ == "__main__":
    sys.exit(main())
