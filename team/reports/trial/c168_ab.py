"""Card #168 (copy of card #159's c159_ab.py, reading the harvest rule's report keys; --xroom plays a room of
bot/params/zoo/exploit-rooms.json): paired A/B of two spice
parameter files in one room (same games: same --seed and --games, so game i has
the same map, seats, latencies and clocks in both arms), and the top-1 gate's statistics.

    python3 team/reports/trial/c159_ab.py --label g3b70 --room trialfield-g3 \
        --room-params trial-ph-bench=params/zoo/bench70.json --games 200 --seed 148100 \
        --base params/default.json --var params/c159-on.json [--ticks 400]
    python3 team/reports/trial/c159_ab.py --label f40mixed --mix mixed --suite finals40 ...   (tune's finals mixes)
    python3 team/reports/trial/c168_ab.py --pool run1.log run2.log ...                      (pool C168 lines by label)

On the lab every --grid name is read as a flag of this script (LAB_PARAM_ROOM -> --room). Prints a summary and one
"C168 {json}" line per game (pool them with --pool). The headline is the paired change of our TOTAL score,
(sum var - sum base) / sum base, with a 95 % interval from the per-game differences (Student t), not a mean of
per-game ratios. Games where the gate never opened must give a difference of exactly 0 (sanity check printed).
Stdlib only; the league binary is built from bot/ with the arena toolchain unless --league-bin is given.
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

MIXES = {  # arena/trial/baseline.py MIXES (tune's finals rooms)
    "mixed": "vanilla-gemini-v3:2+vanilla-gemini-v2:2+vanilla-opus-v3:2+vanilla-opus-v2:2+vanilla-gemini:1+vanilla-opus:1+"
             "sniper:1+whale:1+dumper:1+follower:1+halfres:1+bargain:1+flipper:1+filler:1+ref:1",
    "strong": "vanilla-gemini-v3:4+vanilla-gemini-v2:4+vanilla-opus-v3:4+vanilla-opus-v2:4+vanilla-gemini:2+vanilla-opus:1",
    "covaliu": "covaliu:2+covaliu-open2:1+covaliu-hard:1+vanilla-gemini-v3:3+vanilla-gemini-v2:3+vanilla-opus-v3:3+"
               "vanilla-opus-v2:3+vanilla-gemini:2+vanilla-opus:1",
    "ra7van": "ra7van-v2:2+vanilla-gemini-v3:4+vanilla-gemini-v2:3+vanilla-opus-v3:4+vanilla-opus-v2:3+vanilla-gemini:2+vanilla-opus:1",
}
T975 = {1: 12.71, 2: 4.30, 3: 3.18, 4: 2.78, 5: 2.57, 6: 2.45, 7: 2.36, 8: 2.31, 9: 2.26, 10: 2.23, 15: 2.13, 20: 2.09,
        30: 2.04, 60: 2.00, 120: 1.98}
GATE = ["floor", "sweep", "patience", "on"]


def tval(n: int) -> float:
    return next((v for k, v in sorted(T975.items()) if n - 1 <= k), 1.96)


def build_league() -> str:
    import toolchain  # noqa: E402
    exe = toolchain.private_bin_dir() / "league"
    toolchain.build_go(REPO / "bot", "./cmd/league", exe)
    return str(exe)


def play(a, league: str, params: str, out: Path) -> None:
    us = f"spice@{params}"
    args = [league, "--games", str(a.games), "--seed", str(a.seed), "--out", str(out)]
    if a.ticks:
        args += ["--ticks", str(a.ticks)]
    if not a.xroom and a.room.startswith("exploit-"):
        a.xroom = a.room
    if a.xroom:
        rooms = {r["name"]: r for r in json.loads((REPO / "bot/params/zoo/exploit-rooms.json").read_text())}
        r = rooms[a.xroom]
        args += ["--suite", r["suite"], "--lineup", us + ":1+" + r["lineup"]]
        if not a.ticks:
            args += ["--ticks", str(r["ticks"][0])]
        if r.get("mapVisible"):
            args.append("--map-visible")
        if r.get("hideTicks"):
            args.append("--hide-ticks")
        for k, v in r.get("config", {}).items():
            args += ["--set", f"{k}={str(v).lower() if isinstance(v, bool) else v}"]
    elif a.room:
        args += ["--room", a.room, "--lineup", us]
        if a.room_params:
            args += ["--room-params", a.room_params]
        if a.suite:
            args += ["--suite", a.suite]
    else:  # tune's finals rooms: the finals preset, map visible, T = 500 unless --ticks says otherwise
        args += ["--preset", "finals", "--map-visible", "--suite", a.suite, "--lineup", us + ":1+" + MIXES[a.mix]]
        if not a.ticks:
            args += ["--ticks", "500"]
    args += a.extra.split()
    env = {k: v for k, v in os.environ.items() if not k.startswith("LAB_PARAM_")}
    env.setdefault("GOGC", "800")
    r = subprocess.run(args, cwd=REPO / "bot", stdout=subprocess.PIPE, stderr=subprocess.STDOUT, text=True, env=env)
    if r.returncode != 0:
        print(r.stdout[-4000:])
        raise SystemExit(r.returncode)


def rows_of(path: Path) -> dict[int, dict]:
    out = {}
    for line in path.read_text().splitlines():
        g = json.loads(line)
        us = next(h for h in g["houses"] if h["name"] == "spice-1")
        rep = us.get("report") or {}
        z2 = [r for r in g.get("rounds", []) if r.get("winner") == "spice-1" and r.get("zones", 0) >= 2]
        best = max((h["score"] for h in g["houses"] if h is not us), default=0)
        rz = {}
        for r in g.get("rounds", []):
            if r.get("zones", 0) >= 2 and r.get("winner") and r.get("winner") != "spice-1":
                rz[r["winner"]] = rz.get(r["winner"], 0) + 1
        out[g["game"]] = {"m": g["map"], "s": us["score"], "st": us["stores"], "c": us["customers"], "rk": us.get("rank", 0),
                          "mg": us["score"] - best,
                          "rep": {k: round(v, 3) for k, v in rep.items() if "harv" in k},
                          "spend": (us.get("telemetry") or {}).get("auctionSpend", 0),
                          "z2": len(z2), "x22": sum(1 for c in rz.values() if c >= 2), "z2hi": sum(1 for r in z2 if r.get("price", 0) >= 60_000)}
    return out


def pair(label: str, base: dict[int, dict], var: dict[int, dict]) -> list[dict]:
    rows = []
    for gi in sorted(set(base) & set(var)):
        b, v = base[gi], var[gi]
        rows.append({"l": label, "g": gi, "m": b["m"], "b": b["s"], "v": v["s"], "bs": b["st"], "vs": v["st"],
                     "bc": b["c"], "vc": v["c"], "rep": v["rep"], "bsp": b["spend"], "vsp": v["spend"],
                     "bz2": b["z2"], "vz2": v["z2"], "bx22": b["x22"], "vx22": v["x22"], "bz2hi": b["z2hi"], "vz2hi": v["z2hi"],
                     "brk": b["rk"], "vrk": v["rk"], "bmg": b["mg"], "vmg": v["mg"]})
    return rows


def gate(r: dict, k: str) -> bool:
    if k == "on":
        return any(r["rep"].get("aguard_harv_" + x, 0) > 0 for x in ("floor", "sweep", "patience"))
    return r["rep"].get("aguard_harv_" + k, 0) > 0


def summary(rows: list[dict]) -> str:
    n = len(rows)
    if n == 0:
        return "no games"
    d = [r["v"] - r["b"] for r in rows]
    sb = sum(r["b"] for r in rows)
    mb = sb / n
    md = st.mean(d)
    hw = tval(n) * st.stdev(d) / math.sqrt(n) if n > 1 else float("nan")
    tot = 100 * md / mb
    lo, hi = 100 * (md - hw) / mb, 100 * (md + hw) / mb
    fired = [r for r in rows if gate(r, "on")]
    quiet = [r for r in rows if not gate(r, "on")]
    won = sum(r["rep"].get("conc_won", 0) for r in rows)
    lost = sum(r["rep"].get("conc_lost", 0) for r in rows)
    paid = sum(r["rep"].get("conc_paid", 0) for r in rows)
    lostp = sum(r["rep"].get("conc_lost_price", 0) for r in rows)
    out = [f"n={n} base={mb:,.0f} var={sb / n + md:,.0f} total {tot:+.2f} % [{lo:+.2f}, {hi:+.2f}]"
           f"{' WIN' if lo > 0 else ' LOSS' if hi < 0 else ''}",
           f"  DNQ base/var {sum(r['bs'] == 0 for r in rows)}/{sum(r['vs'] == 0 for r in rows)}; one-store games "
           f"{sum(r['bs'] == 1 for r in rows)}/{sum(r['vs'] == 1 for r in rows)}; customers {st.mean(r['bc'] for r in rows):.1f}"
           f" -> {st.mean(r['vc'] for r in rows):.1f}",
           f"  store spend {st.mean(r.get('bsp', 0) for r in rows):,.0f} -> {st.mean(r.get('vsp', 0) for r in rows):,.0f}; "
           f"2-zone stores won per game {st.mean(r.get('bz2', 0) for r in rows):.2f} -> {st.mean(r.get('vz2', 0) for r in rows):.2f}"
           f" (of them at >= 60k: {st.mean(r.get('bz2hi', 0) for r in rows):.2f} -> {st.mean(r.get('vz2hi', 0) for r in rows):.2f})",
           f"  rivals holding two 2-zone stores per game {st.mean(r.get('bx22', 0) for r in rows):.2f} -> {st.mean(r.get('vx22', 0) for r in rows):.2f}",
           rank_line(rows),
           "  gate (share of games, var arm): " + ", ".join(
               f"{k} {100 * sum(gate(r, k) for r in rows) / n:.1f} %" for k in GATE)]
    if fired:
        fd = [r["v"] - r["b"] for r in fired]
        fb = st.mean(r["b"] for r in fired)
        fhw = tval(len(fd)) * st.stdev(fd) / math.sqrt(len(fd)) if len(fd) > 1 else float("nan")
        out.append(f"  fired games {len(fired)}: score {100 * st.mean(fd) / fb:+.2f} % [{100 * (st.mean(fd) - fhw) / fb:+.2f}, "
                   f"{100 * (st.mean(fd) + fhw) / fb:+.2f}], customers {st.mean(r['bc'] for r in fired):.1f} -> "
                   f"{st.mean(r['vc'] for r in fired):.1f}; top store won {won:.0f} (avg paid {paid / won if won else 0:,.0f}),"
                   f" lost {lost:.0f} (winner paid avg {lostp / lost if lost else 0:,.0f})")
    nz = sum(1 for r in quiet if r["v"] != r["b"])
    out.append(f"  sanity: {len(quiet)} games without the gate on, {nz} with a score difference (must be 0)")
    return "\n".join(out)


def rank_line(rows: list[dict]) -> str:
    """Rank mean and P(1st), base -> var, each paired difference with a 95 % interval (Student t)."""
    rr = [r for r in rows if r.get("brk") and r.get("vrk")]
    n = len(rr)
    if n < 2:
        return "  rank: n/a"
    out = []
    if all("bmg" in r for r in rr):  # our score minus the best rival's, per game
        b = [r["bmg"] for r in rr]
        v = [r["vmg"] for r in rr]
        d = [y - x for x, y in zip(b, v)]
        hw = tval(n) * st.stdev(d) / math.sqrt(n) if st.stdev(d) > 0 else 0.0
        out.append(f"margin vs best rival {st.mean(b):,.0f} -> {st.mean(v):,.0f} ({st.mean(d):+,.0f} [{st.mean(d) - hw:+,.0f}, {st.mean(d) + hw:+,.0f}])")
    for name, f in (("rank", lambda r, k: r[k]), ("P(1st)", lambda r, k: 1.0 if r[k] == 1 else 0.0)):
        b = [f(r, "brk") for r in rr]
        v = [f(r, "vrk") for r in rr]
        d = [y - x for x, y in zip(b, v)]
        hw = tval(n) * st.stdev(d) / math.sqrt(n) if st.stdev(d) > 0 else 0.0
        out.append(f"{name} {st.mean(b):.2f} -> {st.mean(v):.2f} ({st.mean(d):+.2f} [{st.mean(d) - hw:+.2f}, {st.mean(d) + hw:+.2f}])")
    return "  " + "; ".join(out)


def md_row(label: str, rows: list[dict]) -> str:
    """One markdown table row: label | n | total change [95 %] | gate shares | won/lost, paid | customers | DNQ, 1-store."""
    n = len(rows)
    d = [r["v"] - r["b"] for r in rows]
    mb = st.mean(r["b"] for r in rows)
    md = st.mean(d)
    hw = tval(n) * st.stdev(d) / math.sqrt(n) if n > 1 else float("nan")
    lo, hi = 100 * (md - hw) / mb, 100 * (md + hw) / mb
    tag = " **win**" if lo > 0 else " **LOSS**" if hi < 0 else ""
    sh = "/".join(f"{100 * sum(gate(r, k) for r in rows) / n:.0f}" for k in ["prem", "heat", "scarce", "on"])
    won = sum(r["rep"].get("conc_won", 0) for r in rows)
    lost = sum(r["rep"].get("conc_lost", 0) for r in rows)
    paid = sum(r["rep"].get("conc_paid", 0) for r in rows)
    lostp = sum(r["rep"].get("conc_lost_price", 0) for r in rows)
    fired = [r for r in rows if gate(r, "on")]
    cust = (f"{st.mean(r['bc'] for r in fired):.0f} -> {st.mean(r['vc'] for r in fired):.0f}" if fired else "-")
    return (f"| {label} | {n} | {100 * md / mb:+.2f} [{lo:+.2f}, {hi:+.2f}]{tag} | {sh} | {won:.0f} @ "
            f"{paid / won if won else 0:,.0f} / {lost:.0f} (to {lostp / lost if lost else 0:,.0f}) | {cust} | "
            f"{sum(r['bs'] == 0 for r in rows)}/{sum(r['vs'] == 0 for r in rows)}, "
            f"{sum(r['bs'] == 1 for r in rows)}/{sum(r['vs'] == 1 for r in rows)} | "
            f"{st.mean(r.get('bsp', 0) for r in rows):,.0f} -> {st.mean(r.get('vsp', 0) for r in rows):,.0f} |")


def main() -> int:
    ap = argparse.ArgumentParser(description=__doc__, formatter_class=argparse.RawDescriptionHelpFormatter)
    ap.add_argument("--label", default="")
    ap.add_argument("--room", default="")
    ap.add_argument("--xroom", default="", help="a room of bot/params/zoo/exploit-rooms.json")
    ap.add_argument("--room-params", default="")
    ap.add_argument("--mix", default="")
    ap.add_argument("--suite", default="")
    ap.add_argument("--games", type=int, default=100)
    ap.add_argument("--seed", type=int, default=168000)
    ap.add_argument("--ticks", type=int, default=0)
    ap.add_argument("--base", default="params/c168-base.json")
    ap.add_argument("--var", default="params/c168-h1.json")
    ap.add_argument("--extra", default="", help="more league flags, space-separated")
    ap.add_argument("--league-bin")
    ap.add_argument("--analyze", nargs=2, metavar=("BASE_JSONL", "VAR_JSONL"))
    ap.add_argument("--pool", nargs="*")
    known = {o for act in ap._actions for o in act.option_strings}
    env = [(f"--{k[10:].lower().replace('_', '-')}", v) for k, v in sorted(os.environ.items()) if k.startswith("LAB_PARAM_")]
    argv = sys.argv[1:] + [x for o, v in env if o in known for x in (o, v)]  # other grid names: only in --cmd {name}
    a = ap.parse_args(argv)
    if a.pool is not None:
        by = defaultdict(list)
        for f in a.pool:
            for line in Path(f).read_text(errors="replace").splitlines():
                i = line.find("C168 ")
                if i >= 0:
                    r = json.loads(line[i + 5:])
                    by[r["l"]].append(r)
        for lab in sorted(by):
            print(f"== {lab}\n{summary(by[lab])}")
        print("\n| room / variant | games | total score change % [95 %] | standout/afford/heat/on % of games |"
              " conc bids won @ avg price / lost (to) | customers, fired games | DNQ, 1-store (base/var) | store spend base -> var |")
        print("|---|---|---|---|---|---|---|---|")
        for lab in sorted(by):
            print(md_row(lab, by[lab]))
        return 0
    label = a.label or a.room or a.xroom or f"{a.mix}-{a.suite}"
    if a.ticks:
        label += f"-T{a.ticks}"
    if a.analyze:
        sets = [(label, pair(label, rows_of(Path(a.analyze[0])), rows_of(Path(a.analyze[1]))))]
    else:
        # --var a.json+b.json: several variants against one base arm (the base is played once)
        league = a.league_bin or build_league()
        tmp = Path(tempfile.mkdtemp(prefix="c168-ab-"))
        play(a, league, a.base, tmp / "base.jsonl")
        base = rows_of(tmp / "base.jsonl")
        sets = []
        vs = [x for x in a.var.split("+") if x]
        for i, var in enumerate(vs):
            play(a, league, var, tmp / f"var{i}.jsonl")
            lab = label if len(vs) == 1 else f"{label}/{Path(var).stem}"
            sets.append((lab, pair(lab, base, rows_of(tmp / f"var{i}.jsonl"))))
    for lab, rows in sets:
        print(f"== {lab} (base {a.base}, var {a.var}, seed {a.seed}, games {a.games})\n{summary(rows)}")
        if rows:
            d = [r["v"] - r["b"] for r in rows]
            print(f"LAB_METRIC ab_total={st.mean(d) / st.mean(r['b'] for r in rows):.5f}")
    for lab, rows in sets:
        for r in rows:
            print("C168 " + json.dumps(r, separators=(",", ":")))
    return 0


if __name__ == "__main__":
    sys.exit(main())
