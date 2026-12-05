"""Pool `tune --variants` runs (card #139) and judge each variant against a reference, per game length and room.

    python3 bot/tune/gauntlet/agg.py --runs 8891-8904,8906-8915            # lab run ids (fetched with lab logs)
    python3 bot/tune/gauntlet/agg.py --logs a.log b.log --ref base --md     # local logs; markdown tables
    python3 bot/tune/gauntlet/agg.py --runs ... --ref c131-135 --only all   # one variant against another

Reads the VARIANTS header and the VARIANT_EP lines (one per episode: every variant's score, rank, DNQ) of every log,
drops repeated episodes (same T, seed, room), and pools by game length T. For each T and each group (ALL, every "/"
part of the room names = an axis, every room) and each variant: the change of the TOTAL score against the reference,
(sum v - sum ref) / sum ref, with a 95 % interval from the per-episode differences (Student t), mean rank, DNQ games,
and tails (games below 0.75x the reference in the same episode / the reference below 0.75x the variant).

Acceptance (card #139, decision D17: T=500 decides, 400/600 are checks), per variant against the reference:
  A1  T=500 overall total change with its interval above 0;
  A2  no room at T=500 with its interval entirely below 0 (a significant loss);
  A3  T=400 and T=600 overall not significantly worse (interval not entirely below 0).
--exclude m3 adds ALL-x (every room without "m3" in its name): the total-score change is dominated by any room where
the reference scores far below the variant (trial-m3's super-store), so ALL-x shows the gain elsewhere.
Stdlib only.
"""
from __future__ import annotations

import argparse
import json
import math
import statistics as st
import subprocess
import sys
from collections import defaultdict
from pathlib import Path

T95 = [(1, 12.71), (2, 4.30), (3, 3.18), (4, 2.78), (5, 2.57), (6, 2.45), (7, 2.36), (8, 2.31), (9, 2.26), (10, 2.23),
       (12, 2.18), (15, 2.13), (20, 2.09), (25, 2.06), (30, 2.04), (40, 2.02), (60, 2.00), (120, 1.98)]


def tcrit(df: int) -> float:
    return next((t for k, t in T95 if df <= k), 1.96)


def paired(a: list[float], b: list[float]) -> tuple[float, float]:
    """(sum b - sum a) / sum a and the half-width of its 95 % interval, as ratios (as tune's pairedTotal)."""
    n, sa = len(a), sum(a)
    if n == 0 or sa == 0:
        return float("nan"), float("nan")
    d = [y - x for x, y in zip(a, b)]
    if n < 2:
        return sum(d) / sa, float("nan")
    return sum(d) / sa, tcrit(n - 1) * st.stdev(d) / math.sqrt(n) * n / sa


def expand(spec: str) -> list[int]:
    out = []
    for part in spec.split(","):
        part = part.strip()
        if not part:
            continue
        if "-" in part:
            lo, hi = part.split("-")
            out += list(range(int(lo), int(hi) + 1))
        else:
            out.append(int(part))
    return out


def read_logs(runs: list[int], logs: list[str], cache: Path | None) -> list[tuple[str, str]]:
    texts = []
    for r in runs:
        p = cache / f"{r}.log" if cache else None
        if p and p.exists() and "VARIANT_EP" in p.read_text():
            texts.append((str(r), p.read_text()))
            continue
        out = subprocess.run(["lab", "logs", str(r)], capture_output=True, text=True).stdout
        if p:
            p.write_text(out)
        texts.append((str(r), out))
    for f in logs:
        texts.append((f, Path(f).read_text()))
    return texts


def project(e: dict, have: list[str], keep: list[str]) -> dict:
    """The episode e (variants `have`) reduced to the variants `keep`, in that order."""
    ix = [have.index(k) for k in keep]
    return {**e, "score": [e["score"][i] for i in ix], "rank": [e["rank"][i] for i in ix],
            "dnq": [e["dnq"][i] for i in ix]}


def parse(texts: list[tuple[str, str]], keep: list[str] | None = None) -> tuple[list[str], dict[int, list[dict]], dict]:
    labels: list[str] | None = list(keep) if keep else None
    eps: dict[tuple, dict] = {}
    info: dict[str, list] = defaultdict(list)
    for name, text in texts:
        lab = None
        for line in text.splitlines():
            i = line.find("VARIANTS {")
            if i >= 0:
                h = json.loads(line[i + len("VARIANTS "):])
                lab = h["labels"]
                if keep:
                    missing = [k for k in keep if k not in lab]
                    if missing:
                        print(f"warning: {name}: no {', '.join(missing)}: skipped", file=sys.stderr)
                        lab = None
                        break
                elif labels is None:
                    labels = lab
                elif lab != labels:
                    raise SystemExit(f"{name}: variants {lab} differ from {labels} (pool them with --labels)")
                info["runs"].append({"run": name, **{k: h.get(k) for k in ("seed", "heldout", "ticks", "jitter", "clockSkew", "mapVariant")}})
                continue
            i = line.find("VARIANT_EP {")
            if i >= 0:
                e = json.loads(line[i + len("VARIANT_EP "):])
                if keep:
                    if lab is None:
                        continue
                    e = project(e, lab, keep)
                eps[(e["t"], e["seed"], e["room"])] = e
        if lab is None:
            print(f"warning: {name}: no VARIANTS header (run not finished?)", file=sys.stderr)
    if labels is None:
        raise SystemExit("no VARIANTS header in any log")
    by_t: dict[int, list[dict]] = defaultdict(list)
    for (t, _, _), e in sorted(eps.items()):
        by_t[t].append(e)
    return labels, by_t, info


def keys_of(room: str, exclude: list[str]) -> list[str]:
    parts = room.split("/")
    x = ["ALL-x"] if exclude and not any(p in exclude for p in parts) else []
    return ["ALL"] + x + (["  " + p for p in parts] if len(parts) > 1 else []) + [room]


def stats(eps: list[dict], ref: int, k: int) -> dict:
    a = [float(e["score"][ref]) for e in eps]
    b = [float(e["score"][k]) for e in eps]
    d, hw = paired(a, b)
    return {"n": len(eps), "d": d, "hw": hw, "lo": d - hw, "hi": d + hw,
            "score": st.mean(b) if b else float("nan"), "rank": st.mean(e["rank"][k] for e in eps) if eps else float("nan"),
            "dnq": sum(e["dnq"][k] for e in eps), "tl": sum(y < 0.75 * x for x, y in zip(a, b)),
            "th": sum(x < 0.75 * y for x, y in zip(a, b))}


def fmt_d(s: dict) -> str:
    mark = "*" if s["n"] > 1 and (s["lo"] > 0 or s["hi"] < 0) else " "
    return f"{100 * s['d']:+6.2f} ±{100 * s['hw']:5.2f}{mark}"


def main() -> int:
    ap = argparse.ArgumentParser(description=__doc__, formatter_class=argparse.RawDescriptionHelpFormatter)
    ap.add_argument("--runs", default="", help="lab run ids: 8891-8904,8906")
    ap.add_argument("--logs", nargs="*", default=[])
    ap.add_argument("--cache", default="", help="directory to keep fetched logs in")
    ap.add_argument("--ref", default="", help="reference label (default: the first variant)")
    ap.add_argument("--only", default="", help="comma list of variant labels to report (default: all)")
    ap.add_argument("--primary", type=int, default=500)
    ap.add_argument("--md", action="store_true", help="markdown tables")
    ap.add_argument("--rooms", action="store_true", help="also print every room row (default: ALL + axes + losses)")
    ap.add_argument("--json", default="", help="write every number here")
    ap.add_argument("--labels", default="", help="pool runs with different variant sets: keep these labels (each "
                    "run must have all of them; others are skipped), in this order")
    ap.add_argument("--ranks", action="store_true", help="also print the mean rank and DNQ count per group")
    ap.add_argument("--exclude", default="", help="comma list of room-name parts (e.g. m3): adds an ALL-x row without them")
    a = ap.parse_args()

    excl = [x for x in a.exclude.split(",") if x]
    cache = Path(a.cache) if a.cache else None
    if cache:
        cache.mkdir(parents=True, exist_ok=True)
    keep = [x for x in a.labels.split(",") if x] or None
    labels, by_t, info = parse(read_logs(expand(a.runs), a.logs, cache), keep)
    ref = labels.index(a.ref) if a.ref else 0
    show = [labels.index(x) for x in a.only.split(",")] if a.only else [k for k in range(len(labels)) if k != ref]
    out: dict = {"labels": labels, "ref": labels[ref], "runs": info["runs"], "t": {}}
    print(f"variants: {', '.join(labels)}; reference {labels[ref]}; runs {len(info['runs'])}; "
          f"episodes per T: {', '.join(f'T{t}={len(v)}' for t, v in sorted(by_t.items()))}")
    for t, eps in sorted(by_t.items()):
        groups: dict[str, list[dict]] = defaultdict(list)
        order: list[str] = []
        for e in eps:
            for key in keys_of(e["room"], excl):
                if key not in groups:
                    order.append(key)
                groups[key].append(e)
        rank = lambda key: (0 if key.startswith("ALL") else 1 if key.startswith("  ") else 2)
        order.sort(key=lambda key: (rank(key), key if rank(key) == 2 else ""))
        out["t"][t] = {}
        print(f"\n== T={t}: {len(eps)} episodes, reference {labels[ref]} "
              f"(score {st.mean(e['score'][ref] for e in eps):.0f}, rank {st.mean(e['rank'][ref] for e in eps):.2f}, "
              f"DNQ {sum(e['dnq'][ref] for e in eps)})")
        if a.md:
            print("\n| group | n | " + " | ".join(f"{labels[k]} Δtotal % (95 % CI)" for k in show) + " |")
            print("|---|---|" + "---|" * len(show))
        else:
            print(f"{'group':22s} {'n':>5s}  " + "  ".join(f"{labels[k]:>22s}" for k in show))
        for key in order:
            rows = {k: stats(groups[key], ref, k) for k in show}
            out["t"][t][key.strip()] = {labels[k]: rows[k] for k in show}
            is_room = rank(key) == 2
            loss = any(r["hi"] < 0 for r in rows.values())
            if is_room and not (a.rooms or loss):
                continue
            n = len(groups[key])
            if a.md:
                cells = [f"{100 * r['d']:+.2f} [{100 * r['lo']:+.2f}, {100 * r['hi']:+.2f}]" +
                         (" **loss**" if r["hi"] < 0 else (" win" if r["lo"] > 0 else "")) for r in rows.values()]
                print(f"| {key.strip()} | {n} | " + " | ".join(cells) + " |")
            else:
                print(f"{key:22s} {n:5d}  " + "  ".join(f"{fmt_d(rows[k]):>22s}" for k in show))
        if a.ranks:
            cols = [ref] + show
            print("\nmean rank (DNQ games) per group:")
            print(f"{'group':22s} " + " ".join(f"{labels[k]:>14s}" for k in cols))
            for key in order:
                if rank(key) == 2 and not a.rooms:
                    continue
                g = groups[key]
                print(f"{key:22s} " + " ".join(
                    f"{st.mean(e['rank'][k] for e in g):9.2f} ({sum(e['dnq'][k] for e in g):2d})" for k in cols))
        tl = "  ".join(f"{labels[k]}: rank {stats(eps, ref, k)['rank']:.2f} dnq {stats(eps, ref, k)['dnq']} "
                       f"tails {stats(eps, ref, k)['tl']}/{stats(eps, ref, k)['th']}" for k in show)
        print(f"   ({labels[ref]} rank {st.mean(e['rank'][ref] for e in eps):.2f}; per variant: {tl})")

    # Acceptance.
    print(f"\n== acceptance vs {labels[ref]} (A1: T={a.primary} overall CI > 0; A2: no T={a.primary} room with CI < 0; "
          f"A3: other T overall CI not < 0)")
    out["accept"] = {}
    prim = out["t"].get(a.primary, {})
    for k in show:
        L = labels[k]
        allp = prim.get("ALL", {}).get(L)
        a1 = bool(allp and allp["lo"] > 0)
        losses = [g for g, v in prim.items() if "/" in g and v[L]["hi"] < 0]
        axis_losses = [g for g, v in prim.items() if not g.startswith("ALL") and "/" not in g and v[L]["hi"] < 0]
        allx = prim.get("ALL-x", {}).get(L)
        others = {t: v["ALL"][L] for t, v in out["t"].items() if t != a.primary}
        a3 = all(v["hi"] >= 0 for v in others.values())
        ok = a1 and not losses and a3
        out["accept"][L] = {"A1": a1, "A2_losses": losses, "axis_losses": axis_losses, "A3": a3, "accept": ok,
                            "A1x": bool(allx and allx["lo"] > 0) if allx else None}
        o = "  ".join(f"T{t} {fmt_d(v)}" for t, v in sorted(others.items()))
        xs = f"  ALL-x {fmt_d(allx)}" if allx else ""
        print(f"{L:12s} {'ACCEPT' if ok else 'reject'}  T{a.primary} {fmt_d(allp) if allp else 'n/a'}{xs}  {o}  "
              f"room losses: {', '.join(losses) or '-'}  axis losses: {', '.join(axis_losses) or '-'}")
    if a.json:
        Path(a.json).write_text(json.dumps(out, indent=1))
    return 0


if __name__ == "__main__":
    sys.exit(main())
