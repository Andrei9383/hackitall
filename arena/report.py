#!/usr/bin/env python3
"""Leak report: after a batch of games, where our bot lost credits and who beat it (Markdown).

    python3 arena/report.py games.jsonl [more.jsonl …] [--us spice] [--out team/reports/x.md]
    python3 arena/report.py --compare A.jsonl B.jsonl [--out ab.md]
    python3 arena/report.py arena-out/20261204-*/          (real-engine matches: arena.py's results.json)

Input: the JSON lines of `league --out` (bot/cmd/league: one game per line, with per-house telemetry and per-store
accounts), and/or arena.py output directories (results.json: scores and ranks only, no leak table).
"Us" is the first entry of the league lineup (read from each line's replay command), or --us.

Sections: overall table per strategy; score and rank by scenario family (game length, store scarcity, auction type,
shifted settings, map family, opponent mix); who beats us; the leak table in credits per game for us and for the best
rival strategy (auction, supply, sales, end game); the worst games with the command that replays each one.

--compare pairs the games of A and B by (seed, map) — run both with the same --seed and --games — and prints the
paired difference B − A of every metric with a 95 % confidence interval: for A/B cards and pitch ablations.
"""
from __future__ import annotations

import argparse
import gzip
import json
import math
import re
import shlex
import statistics as st
import sys
from collections import Counter, defaultdict
from pathlib import Path

# Settings the organizers may change that our bot cannot read; a game where any differs from the default is "shifted".
# Server defaults: bot/internal/core/rules.go (Def*) and DefaultGameConfig.
DEFAULTS = {
    "demandPerCustomer": 1.5, "demandElasticityK": 3.0, "contractCancelPenaltyPercent": 20,
    "fulfillmentTarget": 0.8, "fulfillmentRewardScale": 0.02, "stockoutPenaltyScale": 0.05, "ratingDeltaScale": 0.05,
    "initialRating": 3.0, "minRating": 0.5, "maxRating": 5.0, "startingBalance": 100000,
    "maxContractDurationFraction": 0.1,
}


# ---------------------------------------------------------------- loading


def lineup_of(replay: str) -> list[str]:
    """Strategy labels of a league lineup, in order (first = us)."""
    m = re.search(r"--lineup[= ](\S+)", replay or "")
    if not m:
        return []
    out = []
    for part in re.split(r"[+,]", m.group(1).strip("'")):
        label = part.rsplit(":", 1)[0] if re.search(r":\d+$", part) else part
        out.append(label)
    return out


def regenerate(games: list[dict]) -> list[str]:
    """League commands that play these games again (one per distinct run)."""
    runs = defaultdict(list)
    for g in games:
        m = re.match(r"(.*) --seed (-?\d+) --only (\d+)$", g.get("replay", ""))
        if m:
            runs[(m.group(1), int(m.group(2)))].append(int(m.group(3)))
    return [f"{base} --seed {seed} --games {max(ix) + 1} --out games.jsonl" for (base, seed), ix in runs.items()]


def load(paths: list[str], us: str | None) -> tuple[list[dict], str]:
    games = []
    for p in paths:
        path = Path(p)
        if path.is_dir() or path.name == "results.json":
            games.append(load_arena(path / "results.json" if path.is_dir() else path))
            continue
        with (gzip.open(path, "rt") if path.suffix == ".gz" else open(path)) as f:
            for line in f:
                if line.strip():
                    g = json.loads(line)
                    g["source"] = "league"
                    games.append(g)
    if not games:
        sys.exit("report: no games")
    if not us:
        firsts = Counter((lineup_of(g.get("replay", "")) or [None])[0] for g in games)
        firsts.pop(None, None)
        if not firsts:
            sys.exit("report: cannot tell which strategy is us (no replay command in the input): pass --us")
        us = firsts.most_common(1)[0][0]
    return games, us


def load_arena(path: Path) -> dict:
    """arena.py results.json -> the league line shape (no telemetry)."""
    d = json.loads(path.read_text())
    kinds = {h["name"]: h["kind"] for h in d["houses"]}
    houses = []
    for s in d["results"]["standings"]:
        houses.append({"name": s["teamName"], "strategy": kinds.get(s["teamName"], "?"), "score": s["finalScore"],
                       "rank": s["rank"], "stores": s.get("ownedStores", 0), "revenue": s.get("totalRevenue", 0),
                       "class": "" if s.get("ownedStores", 0) else "DNQ"})
    m = re.search(r"seed[=_-]?(\d+)", str(path))
    return {"source": "arena", "game": 0, "seed": int(m.group(1)) if m else 0, "map": path.parent.name,
            "config": {}, "houses": houses, "rounds": [], "replay": f"(arena run {path.parent})"}


# ---------------------------------------------------------------- per-game metrics


def mean(xs):
    xs = [x for x in xs if x is not None]
    return sum(xs) / len(xs) if xs else None


def ci95(xs):
    xs = [x for x in xs if x is not None]
    if len(xs) < 2:
        return None
    return 1.96 * st.stdev(xs) / math.sqrt(len(xs))


def store_metrics(g: dict, h: dict) -> dict:
    """Leak lines (credits, or counts where marked) of one house in one game; None where the input lacks the data."""
    t, rep, sr = h.get("telemetry"), h.get("report") or {}, h.get("storeResults")
    if t is None:
        return {}
    m: dict = {}
    # Auction.
    m["auction_spend"] = t["auctionSpend"]
    comparable = defaultdict(list)  # zones -> prices of every store sold in this game
    for r in g.get("rounds", []):
        if r.get("winner"):
            comparable[r["zones"]].append(r["price"])
    if sr:
        m["auction_overpay"] = sum(max(0, s["paid"] - min(comparable.get(s["zones"], [s["paid"]]))) for s in sr)
        op = sum(s["profit"] + s["paid"] for s in sr)  # store profit before its price
        m["store_operating_profit"] = op
        m["auction_payback"] = op / t["auctionSpend"] if t["auctionSpend"] > 0 else None
        m["stores_losing_money"] = sum(1 for s in sr if s["profit"] < 0)
    # Supply.
    m["cancel_penalty"] = t["cancelPenalty"]
    m["expired_in_queue"] = t["expiredInQueue"]
    delivered_value = t.get("deliveryValue")
    unit_cost = delivered_value / t["delivered"] if delivered_value and t["delivered"] else None
    if unit_cost is None and t["delivered"]:
        unit_cost = (t["contractSpend"] - t["refunds"]) / max(1, t["delivered"])
    m["overflow_destroyed"] = t["overflow"] * unit_cost if unit_cost else 0
    if sr and delivered_value is not None:
        supply = sum(s["supply"] for s in sr)
        tail = sum(s["endRefund"] for s in sr)
        idle = supply - tail - delivered_value - t["expiredInQueue"]
        # supply (net of refunds) already lost the cancel penalties; what remains paid for no delivery:
        m["idle_contract_ticks"] = max(0, idle - t["cancelPenalty"])
    m["queued_ticks#"] = t["queuedTicks"]
    # Sales.
    avg_price = h["revenue"] / t["sold"] if t["sold"] else None
    m["lost_sales_stockout"] = (t["willing"] - t["sold"]) * avg_price if avg_price else 0
    m["stockout_ticks#"] = t["stockoutTicks"]
    m["shield_ticks#"] = t["zeroDemandTicks"]
    m["avg_price"] = avg_price
    R = g.get("reservation")
    if R and avg_price and unit_cost:
        opt = (R + unit_cost) / 2  # static optimum of (p − c)(1 − p/R): ignores ratings and stock
        m["price_vs_static_opt%"] = 100 * (avg_price - opt) / opt
    if sr:
        pool = sum(s["pool"] for s in sr)
        m["priced_out%"] = 100 * (pool - sum(s["willing"] for s in sr)) / pool if pool else None
        gaps = [s["leaderRating"] - s["rating"] for s in sr if s["leaderRating"] > 0]
        m["rating_gap_to_leader"] = mean(gaps)
    m["final_rating"] = t["finalRating"] if h.get("stores") else None
    # End game.
    end_units = sum(s["endStock"] for s in sr) if sr else rep.get("end_stock")
    m["leftover_stock#"] = end_units
    if end_units is not None and unit_cost and g.get("minPrice"):
        m["leftover_writedown"] = end_units * max(0.0, unit_cost - g["minPrice"])
    return m


LEAKS = [  # (key, label, section, "credits" or unit)
    ("auction_spend", "auction spend", "auction", "cr"),
    ("auction_overpay", "overpay vs cheapest store sold with as many zones", "auction", "cr"),
    ("store_operating_profit", "store profit before its price (all stores)", "auction", "cr"),
    ("auction_payback", "payback: store profit before price / price", "auction", "×"),
    ("stores_losing_money", "stores that lost money (incl. price)", "auction", "#"),
    ("cancel_penalty", "cancel penalties", "supply", "cr"),
    ("expired_in_queue", "contracts that expired in a queue", "supply", "cr"),
    ("idle_contract_ticks", "paid contract-ticks with no delivery (queue, activation, tail)", "supply", "cr"),
    ("overflow_destroyed", "units destroyed on a full shelf (at our unit cost)", "supply", "cr"),
    ("queued_ticks#", "queued contract-ticks", "supply", "#"),
    ("lost_sales_stockout", "sales lost to stockouts (at our average price)", "sales", "cr"),
    ("stockout_ticks#", "stockout store-ticks (< target of demand)", "sales", "#"),
    ("shield_ticks#", "shield / no-demand store-ticks", "sales", "#"),
    ("avg_price", "average sale price", "sales", "cr"),
    ("price_vs_static_opt%", "price vs static optimum (R + c)/2", "sales", "±%"),
    ("priced_out%", "customers' demand priced out", "sales", "%"),
    ("rating_gap_to_leader", "rating gap to the zone's best rival store", "sales", "pts"),
    ("final_rating", "final rating", "sales", "pts"),
    ("leftover_stock#", "leftover units at the end", "end", "#"),
    ("leftover_writedown", "leftover stock: cost above its score value", "end", "cr"),
]


def strategy_game(g: dict, label: str) -> dict | None:
    """Mean metrics of a strategy's houses in one game (None: not in this game)."""
    hs = [h for h in g["houses"] if h["strategy"] == label]
    if not hs:
        return None
    qualified = [h["score"] for h in g["houses"] if not h.get("class")]
    rows = []
    for h in hs:
        others = [o["score"] for o in g["houses"] if o is not h and not o.get("class")]
        best = max(others) if others else None
        r = {"score": h["score"], "rank": h["rank"], "win": 1.0 if h["rank"] == 1 else 0.0,
             "dnq": 1.0 if h.get("class") else 0.0, "stores": h.get("stores", 0),
             "vs_best": h["score"] / best if best and best > 0 else None,
             "field_pct": 100 * (sum(1 for q in qualified if q < h["score"]) / max(1, len(qualified) - 1))}
        r.update(store_metrics(g, h))
        rows.append(r)
    out = {}
    for k in rows[0]:
        out[k] = mean([r.get(k) for r in rows])
    return out


# ---------------------------------------------------------------- scenario families


ORDER = ["short (≤100)", "medium (≤300)", "long (>300)", "abundant (< 0.8)", "tight (0.8–1.2)",
         "scarce (demand > 1.2× stores)", "default"]


def families(g: dict, us: str) -> dict[str, list[str]]:
    """Scenario families of a game: family -> its values (settings: one value per shifted setting)."""
    c = g.get("config") or {}
    out = {}
    T = c.get("playingTicks") or g.get("ticks")
    if T:
        out["game length"] = "short (≤100)" if T <= 100 else "medium (≤300)" if T <= 300 else "long (>300)"
    n_stores = len({r["store"] for r in g.get("rounds", [])})
    if n_stores and c.get("auctionMaxStoresPerTeam"):
        s = len(g["houses"]) * c["auctionMaxStoresPerTeam"] / n_stores
        out["store scarcity"] = ("scarce (demand > 1.2× stores)" if s > 1.2 else
                                 "tight (0.8–1.2)" if s >= 0.8 else "abundant (< 0.8)")
    if c.get("auctionStrategy"):
        out["auction"] = c["auctionStrategy"]
    if c:
        shifted = [k for k, v in DEFAULTS.items() if k in c and not math.isclose(float(c[k]), float(v), rel_tol=1e-6)]
        out["settings"] = "default" if not shifted else ["any shifted"] + [f"{k} shifted"
                                                                             for k in sorted(shifted)]
    out["map family"] = re.sub(r"[-_]?\d+(?=[-_]|$)", "", g.get("map") or "?") or "?"
    mix = Counter(h["strategy"] for h in g["houses"] if h["strategy"] != us)
    out["opponents"] = " + ".join(f"{n}×{k}" for k, n in sorted(mix.items(), key=lambda kv: (-kv[1], kv[0])))
    return {k: v if isinstance(v, list) else [v] for k, v in out.items()}


# ---------------------------------------------------------------- formatting


def fmt(v, unit="cr"):
    if v is None:
        return "—"
    if unit in ("×", "pts"):
        return f"{v:.2f}"
    if unit == "%":
        return f"{v:.1f}%"
    if unit == "±%":
        return f"{v:+.1f}%"
    if abs(v) >= 100:
        return f"{v:,.0f}"
    return f"{v:.2f}" if v != int(v) else f"{int(v)}"


def table(head: list[str], rows: list[list[str]]) -> str:
    lines = ["| " + " | ".join(head) + " |", "|" + "|".join("---" if i == 0 else "---:" for i in range(len(head))) + "|"]
    lines += ["| " + " | ".join(str(c) for c in r) + " |" for r in rows]
    return "\n".join(lines)


def summary_row(per_game: list[dict]) -> list[str]:
    s = [p["score"] for p in per_game]
    return [str(len(per_game)), f"{mean(s):,.0f} ± {ci95(s) or 0:,.0f}", f"{mean([p['rank'] for p in per_game]):.2f}",
            f"{100 * mean([p['win'] for p in per_game]):.0f}%", f"{100 * mean([p['dnq'] for p in per_game]):.0f}%",
            fmt(mean([p['vs_best'] for p in per_game]), "×")]


# ---------------------------------------------------------------- report


def report(paths: list[str], us: str | None, worst: int) -> str:
    games, us = load(paths, us)
    labels = sorted({h["strategy"] for g in games for h in g["houses"]})
    per = {lab: [] for lab in labels}  # label -> list of (game, metrics)
    for g in games:
        for lab in labels:
            m = strategy_game(g, lab)
            if m is not None:
                per[lab].append((g, m))
    if not per.get(us):
        sys.exit(f"report: strategy {us!r} is in no game (strategies: {', '.join(labels)})")
    ours = per[us]
    rivals = [lab for lab in labels if lab != us and per[lab]]
    best_rival = min(rivals, key=lambda lab: mean([m["rank"] for _, m in per[lab]])) if rivals else None

    out = [f"# Leak report: {us}", ""]
    srcs = Counter(g["source"] for g in games)
    lineups = Counter(re.search(r"--lineup[= ](\S+)", g.get("replay", "")).group(1)
                      for g in games if re.search(r"--lineup[= ](\S+)", g.get("replay", "")))
    out.append(f"{len(games)} games ({', '.join(f'{n} {k}' for k, n in srcs.items())}) from "
               f"{', '.join('`' + Path(p).name + '`' for p in paths)}.  ")
    for lu, n in lineups.most_common(3):
        out.append(f"Lineup `{lu}` ({n} games).  ")
    for cmd in regenerate(games)[:3]:
        out.append(f"Regenerate (in `bot/`): `{cmd}`  ")
    out.append(f"Us = `{us}`; best rival strategy by mean rank = `{best_rival}`. Scores are final net worth "
               "(credits); ± is a 95 % interval over games; vs best = our score / best other qualified house.")
    out.append("")

    out.append("## Standings by strategy\n")
    rows = []
    for lab in sorted(labels, key=lambda lab: mean([m["rank"] for _, m in per[lab]]) if per[lab] else 99):
        if per[lab]:
            rows.append([("**" + lab + "**") if lab == us else lab] + summary_row([m for _, m in per[lab]]))
    out.append(table(["strategy", "games", "score", "rank", "win", "DNQ", "vs best"], rows))
    out.append("")

    out.append("## Us by scenario family\n")
    out.append("Where we are strong and where we break. Scores of different maps are not comparable "
               "(rich vs poor maps): read rank, win, DNQ and vs best.\n")
    fam = defaultdict(lambda: defaultdict(list))
    for g, m in ours:
        for k, vs in families(g, us).items():
            for v in vs:
                fam[k][v].append(m)
    out.append("A game counts once in each setting it shifts. Families with one value are left out.\n")
    for k in ["game length", "store scarcity", "auction", "settings", "map family", "opponents"]:
        if k not in fam or len(fam[k]) < 2:
            continue
        key = lambda kv: (ORDER.index(kv[0]) if kv[0] in ORDER else 99, kv[0] != "any shifted", -len(kv[1]))  # noqa
        rows = [[v] + summary_row(ms) for v, ms in sorted(fam[k].items(), key=key)[:16]]
        out.append(f"**{k}**\n")
        out.append(table([k, "games", "score", "rank", "win", "DNQ", "vs best"], rows))
        out.append("")

    out.append("## Who beats us\n")
    rows = []
    for lab in rivals:
        above, margins, firsts, n = 0, [], 0, 0
        for g in games:
            mine = [h for h in g["houses"] if h["strategy"] == us]
            theirs = [h for h in g["houses"] if h["strategy"] == lab]
            if not mine or not theirs:
                continue
            n += 1
            top = min(theirs, key=lambda h: h["rank"])
            me = min(mine, key=lambda h: h["rank"])
            if top["rank"] < me["rank"]:
                above += 1
                margins.append(top["score"] - me["score"])
            firsts += any(h["rank"] == 1 for h in theirs)
        rows.append([lab, str(n), f"{100 * above / n:.0f}%", fmt(mean(margins)), f"{100 * firsts / n:.0f}%"])
    rows.sort(key=lambda r: -float(r[2].rstrip("%")))
    out.append(table(["rival strategy", "games together", "its best house above our best",
                      "its lead when above (cr)", "it wins the game"], rows))
    out.append("")

    out.append("## Leak table (per game, per house)\n")
    has_tel = any("auction_spend" in m for _, m in ours)
    if not has_tel:
        out.append("No telemetry in this input (arena results carry scores only): run the same field in the "
                   "simulator (`league --out`) for the leak table.\n")
    else:
        out.append("Credits (cr) per game unless marked: # = count, % = percent, pts = rating points. Lower is better "
                   "for every line except store profit, payback, price and rating. `—` = not in the input. "
                   "\"Static optimum\" maximizes (p − unit cost)·(1 − p/R) with R = k × average supplier price: "
                   "it ignores ratings and stock, so read it as a direction, not a target.\n")
        cols = [us] + ([best_rival] if best_rival else [])
        rows, section = [], None
        for key, label, sec, unit in LEAKS:
            vals = [mean([m.get(key) for _, m in per[c]]) for c in cols]
            if all(v is None for v in vals):
                continue
            if sec != section:
                rows.append([f"*{sec}*"] + [""] * (len(cols) + (1 if best_rival else 0)))
                section = sec
            row = [label] + [fmt(v, unit) for v in vals]
            if best_rival:
                d = None if None in vals else vals[0] - vals[1]
                row.append(fmt(d, "pts" if "%" in unit else unit) if d is not None else "—")
            rows.append(row)
        head = ["line"] + [f"`{c}`" for c in cols] + (["us − rival"] if best_rival else [])
        out.append(table(head, rows))
        out.append("")
        # The biggest credit leaks, in credits, for the red team.
        ranked = sorted(((mean([m.get(k) for _, m in ours]) or 0, lab) for k, lab, sec, u in LEAKS
                         if u == "cr" and k not in ("auction_spend", "store_operating_profit", "avg_price")),
                        reverse=True)
        out.append("Largest credit leaks for us: " + "; ".join(f"{lab} {v:,.0f}" for v, lab in ranked[:4] if v > 0) + ".")
        out.append("")

    out.append(f"## The {worst} worst games for us (by vs best)\n")
    worst_games = sorted(ours, key=lambda gm: (gm[1]["vs_best"] if gm[1]["vs_best"] is not None else -1))[:worst]
    rows = []
    for g, m in worst_games:
        winner = min(g["houses"], key=lambda h: h["rank"])
        fams = families(g, us)
        rows.append([str(g["seed"]), g.get("map", "?"), fams.get("game length", ["?"])[0].split()[0],
                     f"{m['rank']:.0f}", fmt(m["score"]), fmt(m["vs_best"], "×"), f"{winner['strategy']}",
                     f"`{g.get('replay', '')}`"])
    out.append(table(["seed", "map", "length", "our rank", "our score", "vs best", "winner", "replay (in bot/)"], rows))
    out.append("")
    return "\n".join(out)


# ---------------------------------------------------------------- compare


def compare(a_path: str, b_path: str, us_a: str | None, us_b: str | None) -> str:
    ga, us_a = load([a_path], us_a)
    gb, us_b = load([b_path], us_b)
    key = lambda g: (g.get("seed"), g.get("map"))  # noqa: E731
    ma = {key(g): strategy_game(g, us_a) for g in ga}
    mb = {key(g): strategy_game(g, us_b) for g in gb}
    common = [k for k in ma if k in mb and ma[k] is not None and mb[k] is not None]
    if not common:
        sys.exit("compare: no paired games (run A and B with the same --seed, --games and map settings)")
    out = [f"# A/B: `{us_b}` (B) vs `{us_a}` (A)", ""]
    for name, gs in (("A", ga), ("B", gb)):
        for cmd in regenerate(gs)[:1]:
            out.append(f"{name} (in `bot/`): `{cmd}`  ")
    out += [f"A = `{Path(a_path).name}`, B = `{Path(b_path).name}`: {len(common)} paired games (same seed and map; "
           f"{len(ga) - len(common)} of A and {len(gb) - len(common)} of B unpaired). "
           "Δ = B − A, mean over games, ± 95 % interval of the paired difference. "
           "**bold** = the interval excludes 0.", ""]
    metrics = [("score", "score", "cr"), ("rank", "rank", "pts"), ("win", "win rate", "×"), ("dnq", "DNQ rate", "×"),
               ("vs_best", "vs best", "×"), ("field_pct", "field beaten %", "pts")]
    metrics += [(k, lab, u) for k, lab, _, u in LEAKS]
    rows = []
    for k, lab, unit in metrics:
        pairs = [(ma[c].get(k), mb[c].get(k)) for c in common]
        pairs = [(x, y) for x, y in pairs if x is not None and y is not None]
        if len(pairs) < 2:
            continue
        d = [y - x for x, y in pairs]
        m, ci = mean(d), ci95(d)
        sig = ci is not None and m != 0 and abs(m) > ci
        u = "pts" if "%" in unit else unit
        cell = f"{fmt(m, u)} ± {fmt(ci, u)}"
        rows.append([lab, fmt(mean([x for x, _ in pairs]), unit), fmt(mean([y for _, y in pairs]), unit),
                     f"**{cell}**" if sig else cell, f"{100 * sum(1 for x in d if x > 0) / len(d):.0f}%"])
    out.append(table(["metric", "A", "B", "Δ (B − A)", "games B > A"], rows))
    out.append("")
    return "\n".join(out)


def main() -> int:
    ap = argparse.ArgumentParser(description=__doc__, formatter_class=argparse.RawDescriptionHelpFormatter)
    ap.add_argument("inputs", nargs="*", help="league JSONL files and/or arena output directories")
    ap.add_argument("--us", help="our strategy label (default: first entry of the league lineup)")
    ap.add_argument("--us-b", help="with --compare: our label in B (default: B's own lineup)")
    ap.add_argument("--compare", nargs=2, metavar=("A", "B"), help="paired A/B comparison of two league runs")
    ap.add_argument("--worst", type=int, default=5, help="how many worst games to list")
    ap.add_argument("--out", help="write the Markdown here (default: stdout)")
    a = ap.parse_args()
    if a.compare:
        text = compare(a.compare[0], a.compare[1], a.us, a.us_b)
    elif a.inputs:
        text = report(a.inputs, a.us, a.worst)
    else:
        ap.error("give league JSONL files, or --compare A B")
    if a.out:
        Path(a.out).parent.mkdir(parents=True, exist_ok=True)
        Path(a.out).write_text(text + "\n")
        print(f"report: wrote {a.out}", file=sys.stderr)
    else:
        print(text)
    return 0


if __name__ == "__main__":
    sys.exit(main())
