"""Card #107: spice's freeze counters per gauntlet room, us vs baseline, from a gauntlet --out directory.

    python3 team/reports/107/counters.py DIR [--name spice-1] [--ticks 500]

For every room with both {room}-T{T}.jsonl (us) and base-{room}-T{T}.jsonl (baseline), per game means of the
report counters: nosale_ticks, nosale_rescues (#20's rescue fired), nosale_max_streak (max over games), and for us
dumpshield_ticks / runs / destroyed (card #107) and the games with a dump shield. Stdlib only.
"""
from __future__ import annotations

import argparse
import json
from pathlib import Path


def load(path: Path, name: str) -> dict[int, dict]:
    out = {}
    with open(path) as f:
        for line in f:
            if line.strip():
                g = json.loads(line)
                for h in g["houses"]:
                    if h["name"] == name:
                        out[g["game"]] = h.get("report") or {}
    return out


def main() -> int:
    ap = argparse.ArgumentParser()
    ap.add_argument("dir")
    ap.add_argument("--name", default="spice-1")
    ap.add_argument("--ticks", default="500")
    a = ap.parse_args()
    d = Path(a.dir)
    print(f"{'room':30s} games | nosale ticks us/base | rescues us/base | max streak us/base | dump shield ticks runs "
          f"destroyed (games)")
    tot = {"n": 0, "nt_u": 0, "nt_b": 0, "r_u": 0, "r_b": 0, "ds": 0}
    for us in sorted(d.glob(f"*-T{a.ticks}.jsonl")):
        if us.name.startswith("base-"):
            continue
        room = us.name[: -len(f"-T{a.ticks}.jsonl")]
        base = d / f"base-{us.name}"
        if not base.exists():
            continue
        U, B = load(us, a.name), load(base, a.name)
        ks = sorted(U.keys() & B.keys())
        if not ks:
            continue
        n = len(ks)
        m = lambda R, c: sum(R[g].get(c, 0) for g in ks) / n  # noqa: E731
        mx = lambda R, c: max(R[g].get(c, 0) for g in ks)  # noqa: E731
        gds = sum(1 for g in ks if U[g].get("dumpshield_ticks", 0) > 0)
        print(f"{room:30s} {n:5d} | {m(U, 'nosale_ticks'):6.2f} / {m(B, 'nosale_ticks'):6.2f}  | "
              f"{m(U, 'nosale_rescues'):5.3f} / {m(B, 'nosale_rescues'):5.3f} | {mx(U, 'nosale_max_streak'):4.0f} / "
              f"{mx(B, 'nosale_max_streak'):4.0f}        | {m(U, 'dumpshield_ticks'):5.2f} {m(U, 'dumpshield_runs'):5.2f} "
              f"{m(U, 'dumpshield_destroyed'):7.1f} ({gds})")
        tot["n"] += n
        tot["nt_u"] += sum(U[g].get("nosale_ticks", 0) for g in ks)
        tot["nt_b"] += sum(B[g].get("nosale_ticks", 0) for g in ks)
        tot["r_u"] += sum(U[g].get("nosale_rescues", 0) for g in ks)
        tot["r_b"] += sum(B[g].get("nosale_rescues", 0) for g in ks)
        tot["ds"] += sum(U[g].get("dumpshield_ticks", 0) for g in ks)
    if tot["n"]:
        n = tot["n"]
        print(f"{'all rooms':30s} {n:5d} | {tot['nt_u'] / n:6.2f} / {tot['nt_b'] / n:6.2f}  | {tot['r_u'] / n:5.3f} / "
              f"{tot['r_b'] / n:5.3f} |                    | {tot['ds'] / n:5.2f}")
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
