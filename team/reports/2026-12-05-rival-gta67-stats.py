"""Numbers for a rival report (card #76): how a rival's rooms change our score, and what happens to prices in the
zones we share with it. Stdlib only; reads league JSONL files.

    python3 team/reports/2026-12-05-rival-gta67-stats.py rooms DIR [--us spice]
        DIR = a gauntlet --out directory (control-T<T>.jsonl, <room>-T<T>.jsonl). Per T and room, paired with the
        control room on the same games: our total-score change with its 95 % interval, mean paired change, DNQ,
        games below -25 %, mean rank, the 3 worst games and their cause (gauntlet.classify); and how the rival's
        own houses score against the houses they replace in control (vanilla-opus-v2).

    python3 team/reports/2026-12-05-rival-gta67-stats.py zones ROOM.jsonl CONTROL.jsonl [--us spice-1] [--rival gta67]
        Two league runs with --trace on the same seeds (the rival's room and control). Per tick, price / reservation
        and rating of: our stores that share a zone with a rival store, the rival's stores in those zones, our
        other stores; and our stores in the same games of control. A downward spiral shows as our shared-zone price
        falling tick after tick towards cost while control stays put.

    python3 team/reports/2026-12-05-rival-gta67-stats.py pair --room LINEUP --control LINEUP --games 200 --trace-games 24 --seed S --ticks T
        Plays both lineups (finals preset, map visible) into $LAB_OUTPUT_DIR/pair, then rooms + leagueagg + zones.
        Without --room/--control: the gauntlet room of --gauntlet-room and the gauntlet control.
"""
from __future__ import annotations

import argparse
import collections
import json
import sys
from pathlib import Path

sys.path.insert(0, str(Path(__file__).resolve().parents[2] / "arena"))
import gauntlet as G  # noqa: E402


def raw(path: Path) -> dict[int, dict]:
    out = {}
    with open(path) as f:
        for line in f:
            if line.strip():
                g = json.loads(line)
                out[g["game"]] = g
    return out


def fmt_ci(t: float, lo: float | None, hi: float | None) -> str:
    if lo is None:
        return f"{100 * t:+6.1f}%"
    return f"{100 * t:+6.1f}% [{100 * lo:+.1f}, {100 * hi:+.1f}]"


def rooms(a) -> int:
    d = Path(a.dir)
    us = a.us + "-1"
    files = sorted(d.glob("*-T*.jsonl"))
    by_t: dict[int, dict[str, Path]] = collections.defaultdict(dict)
    for p in files:
        stem, _, t = p.stem.rpartition("-T")
        if p.name.startswith("base-") or not t.isdigit():
            continue
        by_t[int(t)][stem] = p
    for t in sorted(by_t):
        if "control" not in by_t[t]:
            continue
        ctl = G.load(by_t[t]["control"], us)
        ctl_raw = raw(by_t[t]["control"])
        cs = G.summary(ctl, None)
        print(f"T={t}: {cs['n']} games; control: us {cs['score']:,.0f}, rank {cs['rank']:.2f}, dnq {100 * cs['dnq']:.1f}%")
        print(f"  {'room':20s} {'total change [95%]':>26s} {'mean':>7s} {'rank':>11s} {'dnq%':>5s} {'<-25%':>5s} "
              f"{'rival score / replaced':>24s} {'rival rank':>10s}")
        for room, p in sorted(by_t[t].items()):
            if room == "control":
                continue
            recs = G.load(p, us)
            ks = sorted(ctl.keys() & recs.keys())
            tot, lo, hi = G.total_interval([(recs[k]["score"], ctl[k]["score"]) for k in ks])
            ps = G.pair(ctl, recs)
            s = G.summary(recs, ps)
            # the rival's houses (strategy name before '@') vs the 4 vanilla-opus-v2 seats they replace in control
            rname = room.split("@")[0]
            rr = raw(p)
            rs, rk, cs4, ck = [], [], [], []
            for k in ks:
                hs = [h for h in rr[k]["houses"] if h["name"].startswith(rname + "-") and h["name"] != us]
                rs += [h["score"] for h in hs]
                rk += [h["rank"] for h in hs]
                opus = sorted((h for h in ctl_raw[k]["houses"] if h["strategy"] == G.FILLER), key=lambda h: h["name"])
                cs4 += [h["score"] for h in opus[:len(hs)]]
                ck += [h["rank"] for h in opus[:len(hs)]]
            mean = lambda xs: sum(xs) / max(1, len(xs))
            print(f"  {room:20s} {fmt_ci(tot, lo, hi):>26s} {100 * s['mean']:+6.1f}% {cs['rank']:5.2f}>{s['rank']:5.2f} "
                  f"{100 * s['dnq']:5.1f} {s['tail']:5d} {mean(rs):>11,.0f} / {mean(cs4):>10,.0f} "
                  f"{mean(rk):5.1f}/{mean(ck):4.1f}")
            print(f"LAB_METRIC total_{rname}_{room.split('@')[-1] if '@' in room else 'base'}_t{t}={tot:.4f}")
            for g, dch in ps[:3]:
                cause, detail = G.classify(ctl[g], recs[g])
                print(f"      worst g{g} {recs[g]['map']}: {100 * dch:+.0f}% ({ctl[g]['score']:,} -> {recs[g]['score']:,}, "
                      f"rank {ctl[g]['rank']} -> {recs[g]['rank']}); {cause}: {detail}")
        print()
    return 0


CHECK = [1, 2, 3, 5, 10, 15, 20, 25, 30, 40, 50, 75, 100, 150, 200, 300, 400, 500]


def game_series(g: dict, us: str, rival: str):
    """Per tick: lists of (price/R, rating, sold) for our shared stores, rival stores in those zones, our other stores."""
    m = g["mapDef"]
    idx = {s["name"]: i for i, s in enumerate(m["stores"])}
    owner = {}
    for h in g["houses"]:
        for sr in h.get("storeResults") or []:
            owner[sr["name"]] = h["name"]
    zones_of = collections.defaultdict(list)
    for zi, z in enumerate(m["zones"]):
        for sn in z["stores"]:
            zones_of[sn].append(zi)
    ours = [sn for sn, o in owner.items() if o == us]
    shared, other, rivals = [], [], set()
    for sn in ours:
        rv = {x for zi in zones_of[sn] for x in m["zones"][zi]["stores"]
              if owner.get(x, "").startswith(rival + "-")}
        (shared if rv else other).append(sn)
        rivals |= rv
    R = g.get("reservation") or 1.0
    cost = g.get("minPrice") or 1
    return idx, shared, other, sorted(rivals), R, cost


def zones(a) -> int:
    room, ctl = raw(Path(a.room)), raw(Path(a.control))
    acc = {k: collections.defaultdict(list) for k in ("us_shared", "rival", "us_other", "ctl_us")}
    rat = {k: collections.defaultdict(list) for k in acc}
    spiral, n_shared, floor_hits, games = 0, 0, 0, 0
    for gi in sorted(room.keys() & ctl.keys()):
        g, c = room[gi], ctl[gi]
        if "trace" not in g or "trace" not in c:
            continue
        games += 1
        idx, shared, other, rivals, R, cost = game_series(g, a.us, a.rival)
        cidx, cshared, cother, _, cR, ccost = game_series(c, a.us, "~none~")
        T = len(g["trace"])
        for name, stores, gg, ix, RR in (("us_shared", shared, g, idx, R), ("rival", rivals, g, idx, R),
                                          ("us_other", other, g, idx, R), ("ctl_us", cshared + cother, c, cidx, cR)):
            for tr in gg["trace"]:
                tk = tr["tick"]
                for sn in stores:
                    i = ix[sn]
                    p = tr["price"][i]
                    if 0 < p < 10 * RR:  # skip unpriced and the 1,000,000 shield
                        acc[name][tk].append(p / RR)
                    rat[name][tk].append(tr["rating"][i])
        # spiral: our shared store priced in the last quarter below 80 % of its median price in ticks 10-25 % of T
        for sn in shared:
            i = idx[sn]
            ps = [(tr["tick"], tr["price"][i]) for tr in g["trace"] if 0 < tr["price"][i] < 10 * R]
            early = sorted(p for t, p in ps if 0.10 * T <= t <= 0.25 * T)
            late = [p for t, p in ps if t >= 0.75 * T]
            if early and late:
                n_shared += 1
                if sum(late) / len(late) < 0.8 * early[len(early) // 2]:
                    spiral += 1
                if min(late) <= 1.10 * cost:
                    floor_hits += 1
    mean = lambda xs: sum(xs) / len(xs) if xs else float("nan")
    print(f"{games} traced games; our stores sharing a zone with {a.rival}: {n_shared} (with early and late prices)")
    print(f"  spiral (late-quarter mean price < 80 % of the early median): {spiral} of {n_shared}; "
          f"priced within 10 % of the cheapest drill late: {floor_hits} of {n_shared}")
    print(f"  mean price / reservation (rating) per tick; n = store-ticks")
    print(f"  {'tick':>5s} {'us shared':>16s} {a.rival + ' there':>16s} {'us other':>16s} {'us in control':>16s}")
    for tk in CHECK:
        if tk not in acc["ctl_us"] and tk not in acc["us_shared"]:
            continue
        cells = []
        for k in ("us_shared", "rival", "us_other", "ctl_us"):
            cells.append(f"{mean(acc[k][tk]):.3f} ({mean(rat[k][tk]):.2f})")
        print(f"  {tk:5d} {cells[0]:>16s} {cells[1]:>16s} {cells[2]:>16s} {cells[3]:>16s}")
    # whole-game sales-free summary: mean over all ticks
    for k in acc:
        allp = [x for v in acc[k].values() for x in v]
        print(f"  all ticks {k:10s}: price/R {mean(allp):.3f}, n {len(allp)}")
    return 0


def pair(a) -> int:
    """Play a rival room and its control (same seeds, same seating order), then print rooms + leagueagg + zones."""
    import os
    import subprocess
    t = int(a.ticks or os.environ.get("LAB_PARAM_TICKS") or 500)
    out = Path(a.out or os.environ.get("LAB_OUTPUT_DIR") or "rivalstats-out") / "pair"
    out.mkdir(parents=True, exist_ok=True)
    room = a.room or G.lineup(a.gauntlet_room, a.us)
    control = a.control or G.lineup(G.CONTROL, a.us)
    exe = Path(a.league_bin) if a.league_bin else G.build_league()[0]
    workers = str(int(os.environ.get("LAB_CPUS") or 0) or os.cpu_count() or 1)

    def play(lineup: str, path: Path, games: int, trace: bool) -> None:
        cmd = [str(exe), "--lineup", lineup, "--suite", a.suite, "--preset", "finals", "--map-visible",
               "--ticks", str(t), "--games", str(games), "--seed", str(a.seed), "--workers", workers, "--out", str(path)]
        if trace:
            cmd.append("--trace")
        p = subprocess.run(cmd, cwd=G.REPO, capture_output=True, text=True)
        if p.returncode != 0:
            raise SystemExit(f"league failed ({p.returncode}): {p.stderr[-2000:]}\n{' '.join(cmd)}")
        if not trace:
            print(p.stdout.split("\nLAB_METRIC")[0])

    print(f"room:    {room}\ncontrol: {control}\nT={t} suite={a.suite} seed={a.seed} games={a.games} traced={a.trace_games}")
    if a.games > 0:
        play(room, out / f"{a.name}-T{t}.jsonl", a.games, False)
        play(control, out / f"control-T{t}.jsonl", a.games, False)
        rooms(argparse.Namespace(dir=str(out), us=a.us))
        subprocess.run([sys.executable, str(G.REPO / "arena" / "leagueagg.py"), str(out / f"{a.name}-T{t}.jsonl")])
    if a.trace_games > 0:
        tr, tc = out / f"trace-{a.name}-T{t}.jsonl", out / f"trace-control-T{t}.jsonl"
        play(room, tr, a.trace_games, True)
        play(control, tc, a.trace_games, True)
        print(f"\n== shared-zone prices, T={t} ==")
        zones(argparse.Namespace(room=str(tr), control=str(tc), us=a.us + "-1", rival=a.rival))
    return 0


def main() -> int:
    ap = argparse.ArgumentParser(description=__doc__.split("\n")[0])
    sub = ap.add_subparsers(dest="cmd", required=True)
    q = sub.add_parser("pair")
    q.add_argument("--room", help="room lineup (else --gauntlet-room)")
    q.add_argument("--control", help="control lineup (else the gauntlet control)")
    q.add_argument("--gauntlet-room", default="gta67", help="adversary of a gauntlet room (gauntlet.lineup)")
    q.add_argument("--name", default="gta67", help="file stem of the room")
    q.add_argument("--rival", default="gta67")
    q.add_argument("--us", default="spice")
    q.add_argument("--suite", default="finals40")
    q.add_argument("--ticks", type=int, default=0, help="default $LAB_PARAM_TICKS, else 500")
    q.add_argument("--games", type=int, default=0)
    q.add_argument("--trace-games", type=int, default=0)
    q.add_argument("--seed", type=int, default=1)
    q.add_argument("--out")
    q.add_argument("--league-bin")
    r = sub.add_parser("rooms")
    r.add_argument("dir")
    r.add_argument("--us", default="spice")
    z = sub.add_parser("zones")
    z.add_argument("room")
    z.add_argument("control")
    z.add_argument("--us", default="spice-1")
    z.add_argument("--rival", default="gta67")
    a = ap.parse_args()
    return {"rooms": rooms, "zones": zones, "pair": pair}[a.cmd](a)


if __name__ == "__main__":
    sys.exit(main())
