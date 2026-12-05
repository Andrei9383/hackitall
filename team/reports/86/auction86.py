"""Card #86: what spice pays in the auction, per room, and which rivals could have contested its stores.

    python3 team/reports/86/auction86.py --us spice@bot/params/ladder-sq.json --rooms control,faulty-crash \
        --games 64 --seed 86000 [--baseline spice] [--k 5] [--ticks 50]

Plays the gauntlet lineups (arena/gauntlet.py: control + 4 copies of each adversary) with the bid log and reports,
per room and arm, over the rounds our house won:
  won, uncontested (no other house bid), mean paid when uncontested, overpay per game (paid - runner-up - 1, or
  paid - min bid when uncontested), and for the uncontested wins how many had every able rival "silent" (a rival
  with a free slot and the cash that had not placed one bid, in any earlier round, during at least --k rounds in
  which it could have: the rivals card #86 part (a) would discount; ground truth from the bid log, which is more
  than spice sees: it sees leaders and winners only).
Then per room the "one-shot top buyers" (part b): rival wins at >= 50 % of the cash held before, how many came from a
house with 0 stores and >= 90 % of its starting cash that had not bid before, and spice's customers.
The auction is the same at every T under the finals preset (length hidden), so --ticks only sets the score.
Stdlib only; $LAB_CPUS workers. Lab grid parameters arrive as LAB_PARAM_*.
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
import toolchain  # noqa: E402


def play(exe: Path, lineup: str, a, out: Path, workers: int) -> list[dict]:
    cmd = [str(exe), "--lineup", lineup, "--games", str(a.games), "--seed", str(a.seed), "--workers", str(workers),
           "--map-visible", "--suite", a.suite, "--preset", "finals", "--ticks", str(a.ticks), "--bid-log", "--out", str(out)]
    if a.jitter:
        cmd += ["--jitter", str(a.jitter)]
    if a.clock_skew:
        cmd += ["--clock-skew", str(a.clock_skew)]
    p = subprocess.run(cmd, cwd=REPO, capture_output=True, text=True)
    if p.returncode != 0:
        raise SystemExit(f"league failed:\n{p.stderr[-2000:]}")
    games = [json.loads(x) for x in out.read_text().splitlines() if x.strip()]
    out.unlink()
    return sorted(games, key=lambda g: g["game"])


def analyse(games: list[dict], us: str, k: int) -> dict:
    st = defaultdict(float)
    st['_gbig'] = {}
    for g in games:
        cfg = g.get("config", {})
        sb = cfg.get("startingBalance", 100_000)
        mb = cfg.get("auctionMinBid", 1) or 1
        maxs = cfg.get("auctionMaxStoresPerTeam", 2)
        names = [h["name"] for h in g["houses"]]
        cash = {n: sb for n in names}
        stores = {n: 0 for n in names}
        bid_ever = set()
        eligible = defaultdict(int)  # rounds closed while it had a free slot and the cash, before its first bid
        me = next(h for h in g["houses"] if h["name"] == us)
        st["games"] += 1
        st["score"] += me["score"]
        st["customers"] += me.get("customers", 0)
        for r in g.get("rounds") or []:
            able = [n for n in names if n != us and stores[n] < maxs and cash[n] >= mb]
            silent = [n for n in able if n not in bid_ever and eligible[n] >= k]
            w, price, second = r.get("winner"), r.get("price", 0), r.get("second", 0)
            if w == us:
                st["won"] += 1
                need = second + 1 if second > 0 else mb
                st["overpay"] += price - need
                if second == 0:
                    st["unc"] += 1
                    st["unc_paid"] += price
                    st["unc_over"] += price - mb
                    if able and len(silent) == len(able):
                        st["unc_all_silent"] += 1
                    elif silent:
                        st["unc_some_silent"] += 1
                    if not able:
                        st["unc_noable"] += 1
            elif w:
                ours = max([b.get("a", 0) for b in r.get("log") or [] if b.get("h") == us] or [0])
                if ours > 0:
                    st["lost"] += 1
                    if price >= 1.25 * ours:
                        st["lost_big"] += 1
                        g_big = st.setdefault("_gbig", {})
                        g_big[g["game"]] = g_big.get(g["game"], 0) + 1
                before = cash[w]
                if before > 0 and price >= 0.5 * before:
                    st["big"] += 1
                    if stores[w] == 0 and before >= 0.9 * sb and w not in bid_ever:
                        st["big_fresh_silent"] += 1
                    elif stores[w] == 0 and before >= 0.9 * sb:
                        st["big_fresh"] += 1
            for b in r.get("log") or []:
                bid_ever.add(b.get("h"))
            for n in able:
                if n not in bid_ever:
                    eligible[n] += 1
            if w:
                cash[w] -= price
                stores[w] += 1
    return st


def main() -> int:
    ap = argparse.ArgumentParser()
    ap.add_argument("--us", default="spice")
    ap.add_argument("--baseline", default="")
    ap.add_argument("--rooms", default="control")
    ap.add_argument("--suite", default="finals40")
    ap.add_argument("--ticks", type=int, default=50)
    ap.add_argument("--seed", type=int, default=86000)
    ap.add_argument("--games", type=int, default=64)
    ap.add_argument("--k", type=int, default=5)
    ap.add_argument("--jitter", default="")
    ap.add_argument("--clock-skew", default="")
    ap.add_argument("--tag", default="")
    argv = sys.argv[1:] + [x for k, v in sorted(os.environ.items()) if k.startswith("LAB_PARAM_")
                           for x in (f"--{k[10:].lower().replace('_', '-')}", v)]
    a = ap.parse_args(argv)
    workers = int(os.environ.get("LAB_CPUS") or 0) or os.cpu_count() or 1
    exe = toolchain.build_go(REPO / "bot", "./cmd/league", toolchain.private_bin_dir() / "league-a86")
    tmp = Path(tempfile.mkdtemp(prefix="c86-auc-"))
    arms = [("us", a.us)] + ([("base", a.baseline)] if a.baseline else [])
    print(f"auction86: suite {a.suite} T={a.ticks} {a.games} games from seed {a.seed}, k={a.k}")
    print("| arm | room | games | score | customers/game | won | uncontested | all able silent | some silent | no rival able "
          "| paid when unc. | overpay/game | of which unc. | rival wins >=50% cash | of which fresh+silent | fresh, had bid "
          "| lost after bidding | lost at >=1.25x our bid | games with >=2 such |")
    print("|" + "---|" * 19)
    for room in [r for r in a.rooms.split(",") if r]:
        for arm, who in arms:
            games = play(exe, gauntlet.lineup(room, who), a, tmp / f"{room}-{arm}.jsonl", workers)
            s = analyse(games, gauntlet.us_name(who), a.k)
            n = max(1, s["games"])
            unc = s["unc"]
            print(f"| {arm} | {room} | {int(n)} | {s['score'] / n:,.0f} | {s['customers'] / n:.0f} | {int(s['won'])} | "
                  f"{int(unc)} ({100 * unc / max(1, s['won']):.0f}%) | {int(s['unc_all_silent'])} | {int(s['unc_some_silent'])} | "
                  f"{int(s['unc_noable'])} | {s['unc_paid'] / max(1, unc):,.0f} | {s['overpay'] / n:,.0f} | {s['unc_over'] / n:,.0f} | "
                  f"{int(s['big'])} | {int(s['big_fresh_silent'])} | {int(s['big_fresh'])} | {int(s['lost'])} | "
                  f"{int(s['lost_big'])} | {sum(1 for v in s.get('_gbig', {}).values() if v >= 2)} |", flush=True)
    return 0


if __name__ == "__main__":
    sys.exit(main())
