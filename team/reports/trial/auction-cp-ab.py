"""Paired A/B of spice variants over many rooms in one run (card #135): total-score change with 95 % intervals,
DNQ, and the slot diagnostics of the auction counterplays (slot 2 left empty while stores went cheap or unsold).

    python3 team/reports/trial/auction-cp-ab.py --variants spice,spice@params/c100-lift75.json \
        --cells trial@mixed,trial@strong,finals40@diverse --games 128 --seed 135000 --ticks 500

Every (cell, T) plays the same games for every variant (same --seed: same maps, seats, latencies and strategy
seeds), so variant k is compared with variant 0 game by game. Cells (comma-separated):

    <suite>@<mix>              league --suite <suite>, us + arena/trial/baseline.py MIXES[<mix>] (19 houses);
                               <mix> = diverse: league --room diverse-finals40 on that suite
    room@<name>                league --room <name> (the lineup is only us; e.g. card #132's trialfield rooms)
    map@<file>@<mix|lineup>    league --map <file> (relative to bot/), us + a mix or a literal lineup (a+b:2+...)
    <label>=<cell>             the same, printed as <label>
    tf-g2, tf-g3-bench, ...    named cells: card #132's trialfield rooms; scrim-tf, scrim-zoo: the scrimmage map
                               t24 (24 stores) with 11 trial imitations or 11 zoo bots (NAMED below)

Settings: --preset finals --map-visible --ticks T (finals as announced, game length hidden), plus --extra; a room@
cell gets only --ticks (a trialfield room sets its own settings).
Params paths are relative to bot/ (league runs there). The league binary is built from this checkout's bot/.

Per cell and variant: mean score, total-score change vs variant 0 with its 95 % interval (Student t over the
per-game differences, as a share of variant 0's total), DNQ games, mean stores and customers, auction spend,
"1st" = games with one store where a store went unsold or for <= --cheap (5 % of the start cash) AFTER our first
win, "0th" = the same before our first win (cheap stores passed while holding none), "c15k" = our stores bought for
<= 15,000 (summed over games), and the report counters of the rules (games where toplift, the slot-2 fill or the
cheap partner set a cap at least once). Pooled rows sum each game's differences over the
cells of a T (cells share the game index), so the interval is over games. LAB_METRIC lines per variant k >= 1:
ab_total_v<k> (+_lo/_hi), ab_dnq_v<k>, ab_slot2_v<k> (the "1st" games), and dnq_v0 for the reference.
"""
from __future__ import annotations

import argparse
import json
import math
import os
import statistics as st
import subprocess
import sys
import tempfile
from collections import defaultdict
from pathlib import Path

REPO = Path(__file__).resolve().parents[3]
sys.path.insert(0, str(REPO / "arena"))
sys.path.insert(0, str(REPO / "arena" / "trial"))
import toolchain  # noqa: E402
from baseline import MIXES  # noqa: E402

T95 = [(1, 12.71), (2, 4.30), (3, 3.18), (4, 2.78), (5, 2.57), (8, 2.31), (10, 2.23), (15, 2.13), (20, 2.09),
       (30, 2.04), (60, 2.00), (120, 1.98)]
COUNTERS = ("aguard_toplift", "aguard_slot2fill", "aguard_cpartner")
# Named variant lists (--variants may be one of these names): slow rooms split over two runs, spice in both.
VSETS = {
    "lift-cp": "spice,spice@params/c100-lift75.json,spice@params/c135-cp.json",
    "fill-all": "spice,spice@params/c135-fill.json,spice@params/c135-all.json",
    "lifts": "spice,spice@params/c100-lift.json,spice@params/c100-lift75.json,spice@params/c135-lift80.json",
    "rules": "spice,spice@params/c100-lift75.json,spice@params/c135-cp-lift75.json,spice@params/c135-fill-lift75.json,"
             "spice@params/c135-all.json",
    "lift": "spice,spice@params/c100-lift75.json",
    "l75-80": "spice,spice@params/c100-lift75.json,spice@params/c135-lift80.json",
    "l80vs75": "spice@params/c100-lift75.json,spice@params/c135-lift80.json",  # reference: lift 0.75
}
TRIAL_ZOO11 = ("trial-ph-bench:1+trial-ph-sniper:1+trial-ph-ladder:1+ra7van-trial:2+trial-diana:2+trial-regular:1+"
               "trial-teamd:1+trial-teame:1+trial-apex:1")
SCRIM_S1 = "trial-andrei:3+trial-moto2:1+trial-moto1:1+trial-regular:3+trial-teamd:1+trial-ph-weak:1+idle:1"
# Scrim #2 (G5, t26, 13 houses; #136): teamA-v2 x3 (no imitation: trial-diana), andrei x3, moto x2, ra7van x2
# (the newer one: ra7van-v2), wildcard1 (no imitation: trial-teame), ph0en1x.
SCRIM_S2 = "trial-diana:3+trial-andrei:3+trial-moto2:1+trial-moto1:1+ra7van-v2:2+trial-teame:1+trial-ph-bench:1"
ZOO11 = "vanilla-gemini-v3:2+vanilla-gemini-v2:2+vanilla-opus-v3:2+vanilla-opus-v2:2+sniper:1+whale:1+covaliu:1"
# Named cells (a --cells entry may be one of these names); the scrimmage rooms are the 24-store, 12-house map of
# card #134 with 11 rivals: trial-server imitations (card #132), the scrimmage's own families (card #138: Andrei x3,
# Moto x2, Diana v2 = Regular's code, ioan = Team D, the decoy, an idle seat), or our zoo.
NAMED = {
    **{f"tf-{r}": f"room@trialfield-{r}" for r in ("g2", "g3", "g2-bench", "g3-bench", "sunday", "sunday-trial",
                                                   "sunday-finals40", "sunday-triallike")},
    "scrim-tf": "map@maps/trial/t24.json@" + TRIAL_ZOO11,
    "scrim-s1": "map@maps/trial/t24.json@" + SCRIM_S1,
    "scrim-zoo": "map@maps/trial/t24.json@" + ZOO11,
    "scrim26-tf": "map@maps/trial/t26.json@" + TRIAL_ZOO11.replace("trial-regular:1", "trial-regular:2"),
    "scrim26-s2": "map@maps/trial/t26.json@" + SCRIM_S2,
}


def tcrit(n: int) -> float:
    return next((v for k, v in T95 if n - 1 <= k), 1.96)


def paired(a: list[float], b: list[float]) -> tuple[float, float]:
    """Total change (sum b - sum a) / sum a and the half-width of its 95 % interval, both as ratios."""
    n = len(a)
    sa = sum(a)
    if n == 0 or sa == 0:
        return float("nan"), float("nan")
    d = [y - x for x, y in zip(a, b)]
    if n < 2:
        return sum(d) / sa, float("nan")
    return sum(d) / sa, tcrit(n) * st.stdev(d) / math.sqrt(n) * n / sa


def split_label(cell: str) -> tuple[str, str]:
    head = cell.split("@")[0]
    if "=" in head:
        label, _, rest = cell.partition("=")
        return label, rest
    return cell, cell


def league_args(cell: str, us: str) -> list[str]:
    parts = split_label(cell)[1].split("@")
    kind = parts[0]
    if kind == "room":
        return ["--room", parts[1], "--lineup", us]
    if kind == "map":
        rest = parts[2]
        lineup = MIXES.get(rest, rest)
        return ["--map", parts[1], "--lineup", us + ":1+" + lineup]
    suite, mix = kind, parts[1]
    if mix == "diverse":
        return ["--suite", suite, "--room", "diverse-finals40", "--lineup", us]
    return ["--suite", suite, "--lineup", us + ":1+" + MIXES[mix]]


def us_name(us: str) -> str:
    return us.split("@")[0] + "-1"


def digest(line: str, name: str, cheap: int) -> dict:
    g = json.loads(line)
    us = next(h for h in g["houses"] if h["name"] == name)
    rep = us.get("report") or {}
    rounds = g.get("rounds") or []
    first = next((i for i, r in enumerate(rounds) if r.get("winner") == name), len(rounds))
    low = [i for i, r in enumerate(rounds) if not r.get("winner") or r.get("price", 0) <= cheap]
    return {
        "game": g["game"], "map": g["map"], "score": us["score"], "stores": us["stores"],
        "cust": us.get("customers", 0), "spend": us.get("telemetry", {}).get("auctionSpend", 0),
        "after": sum(1 for i in low if i > first), "before": sum(1 for i in low if i < first),
        "cheapwin": sum(1 for x in us.get("storeResults") or [] if 0 <= x.get("paid", 0) <= 15000),
        **{c: rep.get(c, 0) for c in COUNTERS},
    }


def main() -> int:
    ap = argparse.ArgumentParser(description=__doc__, formatter_class=argparse.RawDescriptionHelpFormatter)
    ap.add_argument("--variants", required=True, help="lineup entries, comma-separated; the first is the reference")
    ap.add_argument("--cells", required=True)
    ap.add_argument("--games", type=int, default=128)
    ap.add_argument("--seed", type=int, default=135000)
    ap.add_argument("--ticks", default="500", help="comma-separated game lengths")
    ap.add_argument("--cheap", type=int, default=5000, help="a store sold at or under this counts as a leftover")
    ap.add_argument("--extra", default="", help="more league flags, space-separated")
    ap.add_argument("--no-preset", action="store_true", help="do not add --preset finals --map-visible --ticks")
    ap.add_argument("--league-bin", default="")
    a = ap.parse_args()

    variants = VSETS.get(a.variants, a.variants).split(",")
    cells = [c if c not in NAMED else f"{c}={NAMED[c]}" for c in a.cells.split(",")]
    ticks = [int(t) for t in a.ticks.split(",")]
    exe = Path(a.league_bin) if a.league_bin else toolchain.build_go(
        REPO / "bot", "./cmd/league", toolchain.private_bin_dir() / "league-cp")
    tmp = Path(tempfile.mkdtemp(prefix="auction-cp-"))
    env = {k: v for k, v in os.environ.items() if not k.startswith("LAB_PARAM_")}
    env.setdefault("GOGC", "800")

    res: dict[tuple[str, int, int], dict[int, dict]] = {}
    for cell in cells:
        for t in ticks:
            for vi, us in enumerate(variants):
                out = tmp / f"{len(res)}.jsonl"
                args = [str(exe), "--games", str(a.games), "--seed", str(a.seed), "--out", str(out)]
                if split_label(cell)[1].startswith("room@"):
                    args += ["--ticks", str(t)]
                elif not a.no_preset:
                    args += ["--preset", "finals", "--map-visible", "--ticks", str(t)]
                args += league_args(cell, us) + a.extra.split()
                r = subprocess.run(args, cwd=REPO / "bot", stdout=subprocess.PIPE, stderr=subprocess.STDOUT,
                                   text=True, env=env)
                if r.returncode != 0:
                    print(" ".join(args))
                    print(r.stdout[-3000:])
                    return r.returncode
                res[(cell, t, vi)] = {d["game"]: d for d in
                                      (digest(x, us_name(us), a.cheap) for x in out.read_text().splitlines())}
                print(f"[cp] {split_label(cell)[0]} T={t} {us}: {len(res[(cell, t, vi)])} games", flush=True)

    def row(label: str, a0: list[dict], ak: list[dict], k: int) -> str:
        n = len(a0)
        tot, hw = paired([x["score"] for x in a0], [x["score"] for x in ak])
        ctr = " ".join(f"{c.split('_', 1)[1]}={sum(x[c] > 0 for x in ak)}" for c in COUNTERS)
        return (f"{label:34s} v{k} {n:4d} {st.mean(x['score'] for x in ak):10.0f} "
                f"{(f'{100 * tot:+6.2f} ± {100 * hw:5.2f}' if k else '     ref     '):>15s} "
                f"{sum(x['stores'] == 0 for x in ak):3d} {st.mean(x['stores'] for x in ak):5.2f} "
                f"{st.mean(x['cust'] for x in ak):6.1f} {st.mean(x['spend'] for x in ak):7.0f} "
                f"{sum(x['stores'] == 1 and x['after'] > 0 for x in ak):4d} "
                f"{sum(x['stores'] == 1 for x in ak):4d} {sum(x['before'] > 0 and x['stores'] > 0 for x in ak):4d} "
                f"{sum(x['cheapwin'] for x in ak):4d}  {ctr}")

    print("\nvariants: " + "  ".join(f"v{i}={v}" for i, v in enumerate(variants)))
    print(f"games={a.games} seed={a.seed} ticks={a.ticks} cheap<={a.cheap} extra='{a.extra}'")
    hdr = (f"{'cell':34s} var    n      score   total% ± 95%   dnq stores   cust   spend  1st  one  0th  c15k  counters")
    pooled: dict[tuple[int, int], dict[int, list[float]]] = defaultdict(lambda: defaultdict(list))
    base: dict[tuple[int, int], dict[int, list[float]]] = defaultdict(lambda: defaultdict(list))
    agg = defaultdict(lambda: {"dnq": 0, "slot2": 0, "n": 0})
    for t in ticks:
        print(f"\n== T={t}\n{hdr}")
        for cell in cells:
            g0 = res[(cell, t, 0)]
            for k in range(len(variants)):
                gk = res[(cell, t, k)]
                ids = sorted(set(g0) & set(gk))
                a0, ak = [g0[i] for i in ids], [gk[i] for i in ids]
                print(row(split_label(cell)[0], a0, ak, k))
                for i in ids:
                    pooled[(t, k)][i].append(gk[i]["score"])
                    base[(t, k)][i].append(g0[i]["score"])
                agg[k]["dnq"] += sum(x["stores"] == 0 for x in ak)
                agg[k]["slot2"] += sum(x["stores"] == 1 and x["after"] > 0 for x in ak)
                agg[k]["n"] += len(ak)
        for k in range(1, len(variants)):
            ids = sorted(pooled[(t, k)])
            tot, hw = paired([sum(base[(t, k)][i]) for i in ids], [sum(pooled[(t, k)][i]) for i in ids])
            print(f"{'POOLED T=' + str(t):34s} v{k} total {100 * tot:+6.2f} ± {100 * hw:5.2f} %")
    print()
    for k in range(1, len(variants)):
        ids = sorted({(t, i) for t in ticks for i in pooled[(t, k)]})
        tot, hw = paired([sum(base[(t, k)][i]) for t, i in ids], [sum(pooled[(t, k)][i]) for t, i in ids])
        print(f"ALL v{k}: total {100 * tot:+.2f} ± {100 * hw:.2f} %  dnq {agg[k]['dnq']}/{agg[k]['n']} "
              f"slot2-empty {agg[k]['slot2']}  (v0: dnq {agg[0]['dnq']}, slot2-empty {agg[0]['slot2']})")
        print(f"LAB_METRIC ab_total_v{k}={tot:.4f}\nLAB_METRIC ab_total_v{k}_lo={tot - hw:.4f}\n"
              f"LAB_METRIC ab_total_v{k}_hi={tot + hw:.4f}\nLAB_METRIC ab_dnq_v{k}={agg[k]['dnq']}\n"
              f"LAB_METRIC ab_slot2_v{k}={agg[k]['slot2']}")
    print(f"LAB_METRIC dnq_v0={agg[0]['dnq']}\nLAB_METRIC slot2_v0={agg[0]['slot2']}")
    return 0


if __name__ == "__main__":
    sys.exit(main())
