"""Card #97 B/E4: spice's DNQ risk and survival bids, room by room, on a map suite.

    python3 team/reports/97/dnq_scan.py [--suite S] [--rooms r,r] [--games 128] [--seed 97800] [--ticks 500]
                                        [--us spice] [--jitter MS --clock-skew MS]

Plays each room's gauntlet lineup (arena/gauntlet.py, spice in seat 1, 20 houses, --preset finals, map visible)
and counts per room: spice's DNQ games, one-store games, games with a desperate full-cap bid (report key
bid_desperate) or a failsafe minimum bid (bid_failsafe), and how many houses of the field went without a store
(how scarce the map is). The store counts per map are printed too. Stdlib only; $LAB_CPUS workers.
"""
from __future__ import annotations

import argparse
import json
import os
import subprocess
import sys
import tempfile
from collections import defaultdict
from pathlib import Path

REPO = Path(__file__).resolve().parents[3]
sys.path.insert(0, str(REPO / "arena"))
import gauntlet  # noqa: E402


def main() -> int:
    ap = argparse.ArgumentParser()
    ap.add_argument("--suite", default="finals40")
    ap.add_argument("--rooms", default="control,covaliu,covaliu-notoken,gta67,gta67-v2")
    ap.add_argument("--games", type=int, default=128)
    ap.add_argument("--seed", type=int, default=97800)
    ap.add_argument("--ticks", type=int, default=500)
    ap.add_argument("--us", default="spice")
    ap.add_argument("--jitter")
    ap.add_argument("--clock-skew")
    argv = sys.argv[1:] + [x for k, v in sorted(os.environ.items()) if k.startswith("LAB_PARAM_")
                           for x in (f"--{k[10:].lower().replace('_', '-')}", v)]
    a = ap.parse_args(argv)
    workers = int(os.environ.get("LAB_CPUS") or 0) or os.cpu_count() or 1
    exe, _ = gauntlet.build_league()
    me = gauntlet.us_name(a.us)
    tmp = Path(tempfile.mkdtemp(prefix="c97-dnq-"))
    print(f"suite {a.suite}, T={a.ticks}, {a.games} games/room from seed {a.seed}, us {a.us}")
    print(f"{'room':16} {'games':>5} {'dnq':>4} {'1store':>6} {'desp':>5} {'fsafe':>5} {'field_dnq/g':>11} "
          f"{'stores/map':>10}")
    tot = defaultdict(int)
    per_map = defaultdict(lambda: defaultdict(int))
    for room in [r.strip() for r in a.rooms.split(",") if r.strip()]:
        out = tmp / f"{room}.jsonl"
        cmd = [str(exe), "--lineup", gauntlet.lineup(room, a.us), "--suite", a.suite, "--preset", "finals",
               "--ticks", str(a.ticks), "--games", str(a.games), "--seed", str(a.seed), "--workers", str(workers),
               "--map-visible", "--out", str(out)]
        if a.jitter:
            cmd += ["--jitter", a.jitter]
        if a.clock_skew:
            cmd += ["--clock-skew", a.clock_skew]
        p = subprocess.run(cmd, cwd=REPO, capture_output=True, text=True)
        if p.returncode != 0:
            raise SystemExit(f"{room}: league failed\n{p.stderr[-2000:]}")
        c = defaultdict(int)
        nstores = set()
        for line in out.open():
            if not line.strip():
                continue
            g = json.loads(line)
            h = gauntlet.find_us(g, me)
            ns = len(g.get("rounds") or [])
            nstores.add(ns)
            st = h.get("stores", 0)
            rep = h.get("report") or {}
            c["games"] += 1
            c["dnq"] += st == 0 or h.get("class") == "DNQ"
            c["one"] += st == 1
            c["desp"] += rep.get("bid_desperate", 0) > 0
            c["fsafe"] += rep.get("bid_failsafe", 0) > 0
            c["field_dnq"] += sum(1 for x in g["houses"] if x.get("stores", 0) == 0)
            m = per_map[g.get("map", "?")]
            m["games"] += 1
            m["dnq"] += st == 0
            m["one"] += st == 1
            m["desp"] += rep.get("bid_desperate", 0) > 0
            m["stores"] = ns
        for k, v in c.items():
            tot[k] += v
        print(f"{room:16} {c['games']:5d} {c['dnq']:4d} {c['one']:6d} {c['desp']:5d} {c['fsafe']:5d} "
              f"{c['field_dnq'] / max(c['games'], 1):11.2f} {','.join(map(str, sorted(nstores))):>10}")
        sys.stdout.flush()
    print(f"{'all rooms':16} {tot['games']:5d} {tot['dnq']:4d} {tot['one']:6d} {tot['desp']:5d} {tot['fsafe']:5d} "
          f"{tot['field_dnq'] / max(tot['games'], 1):11.2f}")
    print("per map (all rooms): games dnq 1store desperate stores")
    for name, m in sorted(per_map.items()):
        print(f"  {name:20} {m['games']:5d} {m['dnq']:4d} {m['one']:5d} {m['desp']:5d} {m['stores']:5d}")
    for k in ("games", "dnq", "one", "desp", "fsafe"):
        print(f"LAB_METRIC {k}={tot[k]}")
    print(f"LAB_METRIC field_dnq_per_game={tot['field_dnq'] / max(tot['games'], 1):.2f}")
    return 0


if __name__ == "__main__":
    sys.exit(main())
