"""Card #94: tables from the PG94 lines of team/reports/94/league94.py runs (lab logs saved as files).

    python3 team/reports/94/analyze.py logs/*.txt [--cand spice] [--md]

Pairs every game by (suite, seed, jitter, skew, room, T, game) across arms. Per network cell (jitter/skew), T and
suite: the candidate (first arm, default spice) vs every other arm, per room and over all rooms (a game's scores
summed over its rooms; the interval is over games), plus both suites pooled (a game = suite + game index).
Total = sum us / sum base - 1; 95 % Student-t interval of the mean paired difference over the baseline mean (as
arena/gauntlet.py's total_interval). Tails = games below 0.75 x the baseline's control score in the same game.
A regression is a cell whose interval lies entirely below 0. Stdlib only.
"""
from __future__ import annotations

import argparse
import sys
from collections import defaultdict
from pathlib import Path

sys.path.insert(0, str(Path(__file__).resolve().parents[3] / "arena"))
import gauntlet as G  # noqa: E402

TAIL = 0.75


def load(paths: list[str]) -> tuple[dict, list[str]]:
    """{(suite, seed, jit, skew, room, T, game, arm): row} and the field names."""
    rows, fields = {}, []
    for p in paths:
        for line in Path(p).read_text(errors="replace").splitlines():
            if line.startswith("PG94H "):
                fields = line.split()[1:]
            elif line.startswith("PG94 "):
                v = line.split()[1:]
                rec = dict(zip(fields, v))
                key = (rec["suite"], int(rec["seed"]), int(rec["jitter"]), int(rec["skew"]), rec["room"], int(rec["T"]),
                       int(rec["game"]), rec["arm"])
                rows[key] = {k: (float(x) if k not in ("suite", "room", "map", "arm") else x) for k, x in rec.items()}
    return rows, fields


def pct(x) -> str:
    return "n/a" if x is None else f"{100 * x:+.2f}%"


def ci(lo, hi) -> str:
    return "n/a" if lo is None else f"[{100 * lo:+.2f}, {100 * hi:+.2f}]"


def main() -> int:
    ap = argparse.ArgumentParser(description=__doc__.split("\n")[0])
    ap.add_argument("logs", nargs="+")
    ap.add_argument("--cand", default="spice")
    ap.add_argument("--md", action="store_true", help="Markdown tables")
    ap.add_argument("--summary", action="store_true",
                    help="only the pooled (ALL rooms) rows, one line per cell, and the room cells whose CI reaches 0")
    a = ap.parse_args()
    pooled_rows, room_rows = [], []
    out = print
    if a.summary:
        def out(*_args, **_kw):  # noqa: E306
            return None
    rows, _ = load(a.logs)
    if not rows:
        raise SystemExit("no PG94 lines")
    # A room whose every game is identical (all arms) to an earlier room's is the same room under another name
    # (covaliu-notoken = covaliu since covaliu's port adopted NoTokenBid, #103): drop it, else ALL counts it twice.
    sig = defaultdict(dict)
    for k, r in rows.items():
        sig[(k[0], k[1], k[2], k[3], k[4], k[5])][(k[6], k[7])] = r["score"]
    drop = set()
    for key, v in sorted(sig.items(), key=lambda kv: (kv[0][4] != "control", kv[0][4] != "strong", kv[0][4])):
        for other, w in sig.items():
            if other[:4] + other[5:] == key[:4] + key[5:] and other[4] != key[4] and other not in drop and v == w and \
                    key not in drop and (other[4] < key[4]):
                drop.add(key)
    if drop:
        print("dropped duplicate rooms (identical games to another room): " +
              ", ".join(sorted({f"{d[4]} ({d[0]} T={d[5]} jitter={d[2]})" for d in drop})))
        rows = {k: r for k, r in rows.items() if (k[0], k[1], k[2], k[3], k[4], k[5]) not in drop}
    arms = sorted({k[7] for k in rows})
    bases = [x for x in arms if x != a.cand]
    cells = sorted({(k[2], k[3]) for k in rows})
    sep = " | " if a.md else "  "
    for jit, skew in cells:
        ticks = sorted({k[5] for k in rows if (k[2], k[3]) == (jit, skew)}, key=lambda t: (t != 500, t != 400, t != 600, -t))
        for t in ticks:
            for base in bases:
                out(f"\n### network jitter={jit or 'preset'} skew={skew or 'preset'}, T={t}: {a.cand} vs {base}\n")
                hdr = ["suite", "room", "n", "us mean", "base mean", "total", "95% CI", "rank us/base", "dnq", "1-store",
                       "tails", "worst game"]
                out(("| " if a.md else "") + sep.join(hdr) + (" |" if a.md else ""))
                if a.md:
                    out("|" + "---|" * len(hdr))
                suites = sorted({k[0] for k in rows if (k[2], k[3], k[5]) == (jit, skew, t)})
                pooled = defaultdict(lambda: [0.0, 0.0])
                for suite in suites + ["both"]:
                    rooms = sorted({k[4] for k in rows if (k[2], k[3], k[5]) == (jit, skew, t) and (suite == "both" or k[0] == suite)},
                                   key=lambda r: (r != "control", r != "strong", r))
                    for room in rooms + ["ALL"]:
                        if suite == "both" and room != "ALL":
                            continue
                        units = defaultdict(lambda: [0.0, 0.0])
                        detail = []
                        for k, r in rows.items():
                            if (k[2], k[3], k[5], k[7]) != (jit, skew, t, a.cand):
                                continue
                            if suite != "both" and k[0] != suite:
                                continue
                            if room != "ALL" and k[4] != room:
                                continue
                            kb = k[:7] + (base,)
                            if kb not in rows:
                                continue
                            b = rows[kb]
                            unit = (k[0], k[1], k[6])
                            units[unit][0] += r["score"]
                            units[unit][1] += b["score"]
                            if room != "ALL":
                                kc = (k[0], k[1], k[2], k[3], "control", k[5], k[6], base)
                                ref = rows.get(kc, b)["score"]
                                detail.append((r, b, ref, k[6]))
                        pp = [tuple(v) for _, v in sorted(units.items())]
                        if not pp:
                            continue
                        tot, lo, hi = G.total_interval(pp)
                        n = len(pp)
                        flag = "  <-- REGRESSION" if hi is not None and hi < 0 else ""
                        (pooled_rows if room == "ALL" else room_rows).append((jit, skew, t, base, suite, room, n, tot, lo, hi))
                        if room == "ALL":
                            cols = [suite, "ALL rooms", str(n), f"{sum(x for x, _ in pp) / n:,.0f}",
                                    f"{sum(y for _, y in pp) / n:,.0f}", pct(tot), ci(lo, hi) + flag, "", "", "", "", ""]
                        else:
                            ru = sum(r["rank"] for r, _, _, _ in detail) / n
                            rb = sum(b["rank"] for _, b, _, _ in detail) / n
                            dq = (sum(1 for r, _, _, _ in detail if r["stores"] == 0), sum(1 for _, b, _, _ in detail if b["stores"] == 0))
                            one = (sum(1 for r, _, _, _ in detail if r["stores"] == 1), sum(1 for _, b, _, _ in detail if b["stores"] == 1))
                            tl = (sum(1 for r, _, ref, _ in detail if r["score"] < TAIL * ref),
                                  sum(1 for _, b, ref, _ in detail if b["score"] < TAIL * ref))
                            w = min(detail, key=lambda d: (d[0]["score"] - d[1]["score"]) / max(1, d[1]["score"]))
                            wtxt = f"g{w[3]} {w[0]['map']} {100 * (w[0]['score'] - w[1]['score']) / max(1, w[1]['score']):+.0f}%"
                            cols = [suite, room, str(n), f"{sum(r['score'] for r, _, _, _ in detail) / n:,.0f}",
                                    f"{sum(b['score'] for _, b, _, _ in detail) / n:,.0f}", pct(tot), ci(lo, hi) + flag,
                                    f"{ru:.2f}/{rb:.2f}", f"{dq[0]}/{dq[1]}", f"{one[0]}/{one[1]}", f"{tl[0]}/{tl[1]}", wtxt]
                        out(("| " if a.md else "") + sep.join(cols) + (" |" if a.md else ""))
    if a.summary:
        print(f"{'jitter':>6} {'skew':>5} {'T':>4}  {'baseline':<16}{'suite':<9}{'n':>4}  {'total':>8}  95% CI")
        for jit, skew, t, base, suite, _, n, tot, lo, hi in pooled_rows:
            print(f"{jit or 'preset':>6} {skew or 'preset':>5} {t:>4}  {base:<16}{suite:<9}{n:>4}  {pct(tot):>8}  {ci(lo, hi)}"
                  + ("  <-- REGRESSION" if hi is not None and hi < 0 else ""))
        reg = [r for r in room_rows if r[9] is not None and r[9] < 0]
        near = sorted((r for r in room_rows if r[8] is not None and r[8] < 0), key=lambda r: r[8])
        print(f"\nroom cells: {len(room_rows)}, regressions (CI below 0): {len(reg)}, CI reaching 0: {len(near)}")
        for jit, skew, t, base, suite, room, n, tot, lo, hi in reg + near:
            print(f"  jitter={jit or 'preset'} skew={skew or 'preset'} T={t} vs {base} {suite} {room}: {pct(tot)} {ci(lo, hi)}")
    return 0


if __name__ == "__main__":
    sys.exit(main())
