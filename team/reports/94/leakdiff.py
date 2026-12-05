"""Card #94 step 4: compare arena/report.py leak tables of the candidate and each baseline (league94.py --leak logs).

    python3 team/reports/94/leakdiff.py logs/7286.txt logs/7287.txt [--cand spice] [--tol 0.03]

For every log and T: the "us" column of each credit leak line (lower is better) for every arm, the candidate minus
the baseline, and that difference as a share of the candidate's mean score. A NEW LEAK is a credit line where the
candidate leaks more than the baseline by more than --tol (3 %) of its score. Lines that are not credits (counts,
percent, prices, ratings, profit/payback, where higher can be better) are shown but never flagged. Stdlib only.
"""
from __future__ import annotations

import argparse
import re
import sys
from pathlib import Path

NOT_CREDITS = ("store profit", "payback", "stores that lost money", "queued contract-ticks", "stockout store-ticks",
               "shield / no-demand", "average sale price", "price vs static", "customers' demand", "rating gap",
               "final rating", "leftover units", "auction spend")


def num(x: str) -> float | None:
    x = x.strip().replace(",", "")
    try:
        return float(x)
    except ValueError:
        return None


def parse(text: str) -> dict:
    """{(T, rooms, suite): {arm: {"score": s, "lines": {line: value}}}}"""
    out: dict = {}
    for block in re.split(r"^===== LEAK ", text, flags=re.M)[1:]:
        m = re.match(r"(\S+) T=(\d+) rooms=(\S+) suite=(\S+) =====", block)
        if not m:
            continue
        arm, t, rooms, suite = m.group(1), int(m.group(2)), m.group(3), m.group(4)
        sm = re.search(r"^\| \*\*[^*]+\*\* \| (\d+) \| ([\d,]+)", block, flags=re.M)  # our (bold) row
        lines = {}
        sec = block.split("## Leak table", 1)[-1].split("## The ", 1)[0]
        for row in sec.splitlines():
            cells = [c.strip() for c in row.strip().strip("|").split("|")]
            if len(cells) >= 2 and cells[0] and not cells[0].startswith(("*", "line", "---")):
                lines[cells[0]] = cells[1]
        out.setdefault((t, rooms, suite), {})[arm] = {"score": num(sm.group(2)) if sm else None,
                                                      "games": int(sm.group(1)) if sm else 0, "lines": lines}
    return out


def main() -> int:
    ap = argparse.ArgumentParser(description=__doc__.split("\n")[0])
    ap.add_argument("logs", nargs="+")
    ap.add_argument("--cand", default="spice")
    ap.add_argument("--tol", type=float, default=0.03)
    a = ap.parse_args()
    flagged = 0
    for p in a.logs:
        for (t, rooms, suite), arms in sorted(parse(Path(p).read_text(errors="replace")).items()):
            c = arms.get(a.cand)
            if not c:
                continue
            for base, b in sorted(arms.items()):
                if base == a.cand:
                    continue
                print(f"\n### leak lines, {suite} T={t}, {c['games']} games ({rooms}): {a.cand} vs {base} "
                      f"(mean score {c['score']:,.0f} vs {b['score']:,.0f})\n")
                print(f"| line | {a.cand} | {base} | diff | diff / {a.cand} score | flag |")
                print("|---|---:|---:|---:|---:|---|")
                for line, v in c["lines"].items():
                    bv = b["lines"].get(line, "—")
                    x, y = num(v), num(bv)
                    credit = x is not None and y is not None and "%" not in v and not line.startswith(NOT_CREDITS)
                    d = (x - y) if x is not None and y is not None else None
                    share = d / c["score"] if credit and c["score"] else None
                    flag = "NEW LEAK" if share is not None and share > a.tol else ""
                    flagged += bool(flag)
                    ds = f"{d:,.0f}" if d is not None and abs(d) >= 10 else (f"{d:.2f}" if d is not None else "—")
                    print(f"| {line} | {v} | {bv} | {ds} | {'' if share is None else f'{100 * share:+.2f}%'} | {flag} |")
    print(f"\nnew leaks > {100 * a.tol:.0f} % of score: {flagged}")
    return 0


if __name__ == "__main__":
    sys.exit(main())
