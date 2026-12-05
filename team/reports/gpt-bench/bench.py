"""Card #122: vanilla-gpt and the newest rival ports, measured against spice on the same seeds.

    python3 team/reports/gpt-bench/bench.py --field sunday --rooms mix,mix-no-vanilla-gpt \
        --suite likely --ticks 500 --games 128 --seed 122100 --out DIR [--map-hidden] [--jitter 150 --clock-skew 100]

Fields:
  strong | gauntlet  exactly team/reports/rival-v3/bench.py (#102/#118-#120 numbers stay comparable); --copies N.
  sunday             control = the strong 20-house field of #99/#102; room "mix" = one house of each public-rival
                     port next to vanilla-gpt and the LLM bots (MIX below); room "mix-no-<strategy>" = the mix with
                     that one house replaced by vanilla-opus-v2 (its marginal effect inside a Sunday-like field).

After the gauntlet: the rival-v3 rooms report (spice's paired TOTAL-score change vs control, 95 % interval, DNQ,
tails), then a per-strategy table for every room: mean score, rank, stores, auction spend of each strategy's houses.

Stdlib only.
"""
from __future__ import annotations

import json
import statistics
import subprocess
import sys
from collections import defaultdict
from pathlib import Path

HERE = Path(__file__).resolve().parent
REPO = HERE.parents[2]
sys.path.insert(0, str(REPO / "arena"))
import gauntlet  # noqa: E402

STRONG_REST = ("vanilla-gemini-v3:3+vanilla-opus-v3:3+vanilla-gemini-v2:3+vanilla-gemini:2+vanilla-opus:1+sniper:1"
               "+whale:1+creeper:1")
# One house of every public rival we have a port of (newest version), vanilla-gpt, and 12 LLM seats: 20 houses.
MIX_RIVALS = ["vanilla-gpt", "ra7van-v2", "gta67-v3", "covaliu", "rusher", "barbell", "rayman"]
MIX_LLM = "vanilla-gemini-v3:3+vanilla-opus-v3:3+vanilla-gemini-v2:2+vanilla-opus-v2:2+vanilla-gemini:1+vanilla-opus:1"


def mix_lineup(entry: str, room: str) -> str:
    rivals = list(MIX_RIVALS)
    if room.startswith("mix-no-"):
        gone = room[len("mix-no-"):]
        if gone not in rivals:
            raise SystemExit(f"{room}: {gone} is not in the mix ({', '.join(rivals)})")
        rivals = [r if r != gone else "vanilla-opus-v2" for r in rivals]
    elif room != "mix":
        raise SystemExit(f"--field sunday: rooms are mix and mix-no-<strategy>, not {room!r}")
    counts: dict[str, int] = defaultdict(int)
    for r in rivals:
        counts[r] += 1
    llm = MIX_LLM
    if counts.get("vanilla-opus-v2"):  # merge the extra filler into the LLM part's own vanilla-opus-v2 entry
        llm = llm.replace("vanilla-opus-v2:2", f"vanilla-opus-v2:{2 + counts.pop('vanilla-opus-v2')}")
    return f"{entry}:1+" + "+".join(f"{r}:{n}" for r, n in counts.items()) + f"+{llm}"


def per_strategy(out: Path) -> None:
    """Mean score / rank / stores / spend per strategy, every room and game length in out."""
    for p in sorted(out.glob("*-T*.jsonl")):
        if p.name.startswith("base-"):
            continue
        by: dict[str, list[dict]] = defaultdict(list)
        n = 0
        for line in p.read_text().splitlines():
            if not line.strip():
                continue
            g = json.loads(line)
            n += 1
            for h in g.get("houses", []):
                by[h["strategy"].partition("@")[0]].append(h)
        print(f"per strategy: {p.stem} ({n} games)")
        rows = []
        for s, hs in by.items():
            rows.append((statistics.mean(h.get("rank", 0) for h in hs), s, len(hs),
                         statistics.mean(h["score"] for h in hs),
                         statistics.mean(h.get("stores", 0) for h in hs),
                         100 * sum(1 for h in hs if h.get("stores", 0) == 0) / len(hs),
                         statistics.mean((h.get("telemetry") or {}).get("auctionSpend", 0) for h in hs),
                         statistics.mean(h.get("customers", 0) for h in hs)))
        print(f"  {'strategy':20s} {'houses':>6s} {'score':>10s} {'rank':>5s} {'stores':>6s} {'dnq%':>5s} {'paid':>7s} {'cust':>5s}")
        for rank, s, k, score, st, dnq, paid, cust in sorted(rows):
            print(f"  {s:20s} {k:6d} {score:10,.0f} {rank:5.2f} {st:6.2f} {dnq:5.1f} {paid:7.0f} {cust:5.0f}")
        print()


def main(argv: list[str]) -> int:
    field, out, rest, copies = "strong", None, [], 1
    it = iter(argv)
    for a in it:
        if a == "--field":
            field = next(it)
        elif a == "--copies":
            copies = int(next(it))
        elif a == "--out":
            out = next(it)
            rest += ["--out", out]
        else:
            rest.append(a)
    if not out:
        raise SystemExit("--out DIR is required")
    if field in ("strong", "gauntlet"):
        import importlib.util
        spec = importlib.util.spec_from_file_location("rival_bench", REPO / "team/reports/rival-v3/bench.py")
        rival_bench = importlib.util.module_from_spec(spec)
        spec.loader.exec_module(rival_bench)
        rc = rival_bench.main(["--field", field, "--copies", str(copies), "--out", out, *rest])
    elif field == "sunday":
        orig = gauntlet.lineup

        def lineup(room: str, us: str) -> str:
            entry, _ = gauntlet.us_entry(us)
            if room == gauntlet.CONTROL:
                return f"{entry}:1+{gauntlet.FILLER}:4+{STRONG_REST}"
            return mix_lineup(entry, room)

        gauntlet.lineup = lineup
        print(f"[gpt-bench] field sunday: mix = spice + {' + '.join(MIX_RIVALS)} + {MIX_LLM}", flush=True)
        rc = gauntlet.main(rest)
        gauntlet.lineup = orig
        if not rc:
            rc = subprocess.run([sys.executable, str(REPO / "team/reports/2026-12-05-rival-covaliu-rooms.py"),
                                 out]).returncode
    else:
        raise SystemExit("--field strong|gauntlet|sunday")
    if not rc:
        per_strategy(Path(out))
    return rc


if __name__ == "__main__":
    sys.exit(main(sys.argv[1:]))
