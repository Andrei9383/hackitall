"""Gauntlet: how much each kind of rival hurts our bot in the fast simulator, worst games included.

    python3 arena/gauntlet.py --us spice --ticks 500 --games 32
    python3 arena/gauntlet.py --us spice@bot/params/x.json --ticks 500,50 --rooms whale,pulse,mirror

Every room is the same finals-like field (bot/cmd/league, --preset finals --map-visible on the finals40 suite):

    US + vanilla-gemini-v2:5 + MID + vanilla-gemini:3 + vanilla-opus:2 + creeper:1 + profitmax:1 + scavenger:1 + sniper:1

with MID = vanilla-opus-v2:5 in the control room, X:4 + vanilla-opus-v2:1 in the room of adversary X, and 4 more
copies of US + vanilla-opus-v2:1 in the "mirror" room. All rooms play the same games (same --seed and --games:
game i has the same map, seating and seeds), so each game of a room is compared with the same game of the
control room: the paired score change (room - control) / control.

Per room and game length: mean paired change, our mean rank, DNQ rate, games below -25 %, the worst game. Then
the three worst games overall with their cause: "stores" when our stores' customers (population share at the
start) are below 70 % of control's (the auction went wrong: customers and price paid, ours vs control), else
"operations" (rating, stockout ticks and shield ticks of our worst store, vs control). Last, LAB_METRIC lines:
gauntlet_mean_min (the worst room's mean paired change, ratio), gauntlet_tail_games (games below -25 %, summed
over rooms), gauntlet_worst (the worst paired change of any game, ratio), gauntlet_dnq (our DNQ rate over every
game played, control included).

A/B of two variants (--baseline ENTRY, a lineup entry like --us): every room and T is also played with the
baseline in the "us" seat, same games (in the mirror room the 4 copies are copies of the seated variant). After
the usual report for --us, one A/B table per T, the control room included as a row: mean score of us and of the
baseline, the paired change (us - baseline) / baseline per game with its 95 % interval (Student t), mean rank,
DNQ rate and games below -25 % for both, where both tails use one reference: the BASELINE's control score in the
same game. The "total" columns are what the standings use: the change of our TOTAL score, (sum us - sum baseline) /
sum baseline over the games both played, with a 95 % interval from the per-game paired differences. The "all rooms"
row pools every room of that T per game (rooms play the same seeds, so a game's differences are summed over the rooms
before the interval is taken: the interval is over games, not room-games). Then LAB_METRIC lines over every (T, room),
control included: ab_mean (mean of the rooms' paired changes, ratio), ab_mean_min (the worst room's), ab_tail_us and
ab_tail_base (tail games, summed), ab_dnq (our DNQ rate), and ab_total / ab_total_lo / ab_total_hi (total-score
change pooled over every T and room per game, with its 95 % interval) plus ab_total_t<T> per game length. Judge an
A/B by ab_total: the mean of per-game ratios (ab_mean) overweights low-scoring games and overstated a gain 2x (#66). --baseline-league-bin plays the baseline with another league binary (a build of another branch);
when the two entries and binaries are the same the games are played once and the A/B is all zeros.

    python3 arena/gauntlet.py --us spice@bot/params/guard.json --baseline spice --rooms whale,allin,sniper

Diverse rooms (card #105): a room named diverse-finals40 or diverse-likely seats only US and lets the league draw a
Sunday-like field per game (league --room: 15-23 distinct jittered houses from rival ports, strong unknowns, LLM
one-shots and weak/faulty bots, a network class per house; its own suite, finals40 or likely). Judge them by the A/B
rows (us vs the baseline in the same diverse games); their "room vs control" change compares another field (and, for
diverse-likely, other maps), so it is not a paired effect of the room.

    python3 arena/gauntlet.py --us spice@bot/params/x.json --baseline spice --rooms diverse-finals40,diverse-likely
    python3 arena/gauntlet.py --us spice@bot/params/x.json --baseline spice --suite likely --rooms diverse

"diverse" in --rooms is the diverse room of --suite (diverse-finals40 or diverse-likely): control and diverse room then
play the same maps.

--jitter and --clock-skew are passed to the league (network stress for auction-timing changes; default: the
preset's).

--tick0-window (card #104) passes league --tick0-window to every room: the first tick comes 50 ms to one tick
interval after PLAYING starts, so a house's tick-0 contracts can miss it (they then queue behind the ones that made
it). --us-tick0 and --base-tick0 fast|classic (default classic) pick the driver of our seat in each arm: fast = the
opening book (league --tick0-fast us), so --baseline spice --us-tick0 fast is the A/B of the opening book alone
(on the lab: --grid us_tick0=fast,classic). fast needs --tick0-window. With the window the A/B table gets a
"t0% us/base" column (share of games where our seat signed a contract at tick 0) and LAB_METRIC tick0_us and
tick0_base (that share over every game and room); without --baseline the report ends with tick0_us.

    python3 arena/gauntlet.py --us spice --baseline spice --us-tick0 fast --tick0-window --rooms whale

House names are numbered per strategy across the whole lineup (league), so "us" is always <strategy>-1 even
when the same strategy also plays as a rival (mirror room, or --us sniper).

Stdlib only. The league binary is built from bot/ with the arena toolchain unless --league-bin is given.
"""
from __future__ import annotations

import argparse
import concurrent.futures
import json
import os
import re
import shutil
import subprocess
import sys
import tempfile
import time
from pathlib import Path

REPO = Path(__file__).resolve().parent.parent

DEFAULT_ROOMS = ["kamikaze", "unpriced", "blitz", "dumper", "pebble", "cornerer", "filler", "driver", "whale", "sniper",
                 "creeper", "capholder", "follower", "flipper", "allin", "pulse", "oscillator", "warrior", "jammer",
                 "mirror"]
CONTROL = "control"
DIVERSE = ("diverse-finals40", "diverse-likely")  # league --room: a Sunday-like field drawn per game (card #105)
MIRROR = "mirror"
FILLER = "vanilla-opus-v2"  # the strategy an adversary replaces in the room (5 of them in control)
TAIL = -0.25                # a game below this paired change counts in the tail
STORES_SHARE = 0.70         # "stores" cause: our customers below this share of control's


# ---------- lineups ----------

def us_entry(us: str) -> tuple[str, str]:
    """(lineup entry without count, strategy name). A params path is made absolute (league runs in the repo)."""
    entry = us.strip()
    head, sep, tail = entry.rpartition(":")
    if sep and tail.isdigit() and "@" not in tail:
        entry = head
    name, at, path = entry.partition("@")
    if at:
        p = Path(path)
        if not p.is_absolute():
            p = (Path.cwd() / p).resolve()
        entry = f"{name}@{p}"
    return entry, name


def diverse_room(suite: str) -> str:
    """The diverse room that plays `suite`'s maps (--rooms diverse)."""
    room = f"diverse-{suite}"
    if room not in DIVERSE:
        raise SystemExit(f"--rooms diverse: no diverse room plays suite {suite!r} (have {', '.join(DIVERSE)})")
    return room


def lineup(room: str, us: str) -> str:
    entry, _ = us_entry(us)
    if room in DIVERSE:
        return f"{entry}:1"
    if room == CONTROL:
        mid = f"{FILLER}:5"
    elif room == MIRROR:
        mid = f"{entry}:4+{FILLER}:1"
    else:
        mid = f"{us_entry(room)[0]}:4+{FILLER}:1"  # an adversary may carry params: jammer@file.json
    return (f"{entry}:1+vanilla-gemini-v2:5+{mid}+vanilla-gemini:3+vanilla-opus:2+creeper:1+profitmax:1"
            f"+scavenger:1+sniper:1")


# ---------- reading league output ----------

def us_name(us: str) -> str:
    return us_entry(us)[1] + "-1"


def find_us(game: dict, name: str) -> dict:
    hs = [h for h in game["houses"] if h["name"] == name]
    if len(hs) != 1:
        raise SystemExit(f"game {game.get('game')}: {len(hs)} houses named {name!r}; the league binary must number "
                         f"copies across the lineup (bot/cmd/league after card #48): rebuild it or drop --league-bin")
    return hs[0]


def record(game: dict, name: str) -> dict:
    """What the gauntlet needs about us in one game."""
    h = find_us(game, name)
    return {"game": game["game"], "map": game.get("map", ""), "score": h["score"], "rank": h.get("rank", 0),
            "dnq": h.get("stores", 0) == 0 or h.get("class") == "DNQ", "stores": h.get("storeResults") or [],
            "replay": game.get("replay", ""), "tick0": (h.get("telemetry") or {}).get("tick0Signs", 0)}


def load(path: Path | str, name: str) -> dict[int, dict]:
    out = {}
    with open(path) as f:
        for line in f:
            line = line.strip()
            if line:
                g = json.loads(line)
                out[g["game"]] = record(g, name)
    return out


# ---------- analysis ----------

def change(ctl: dict, room: dict) -> float:
    return (room["score"] - ctl["score"]) / max(1, ctl["score"])


def pair(ctl: dict[int, dict], room: dict[int, dict]) -> list[tuple[int, float]]:
    """(game, paired change) for the games both rooms played, worst first."""
    return sorted(((k, change(ctl[k], room[k])) for k in ctl.keys() & room.keys()), key=lambda x: (x[1], x[0]))


def total_change(base: dict[int, dict], us: dict[int, dict]) -> float:
    """(sum us - sum base) / sum base over the games both played."""
    ks = base.keys() & us.keys()
    b = sum(base[k]["score"] for k in ks)
    return (sum(us[k]["score"] for k in ks) - b) / max(1, b)


def summary(recs: dict[int, dict], pairs: list[tuple[int, float]] | None) -> dict:
    n = len(recs)
    s = {"n": n, "rank": sum(r["rank"] for r in recs.values()) / max(1, n),
         "dnq": sum(1 for r in recs.values() if r["dnq"]) / max(1, n),
         "score": sum(r["score"] for r in recs.values()) / max(1, n), "mean": None, "tail": None, "worst": None}
    if pairs is not None:
        s["mean"] = sum(d for _, d in pairs) / len(pairs) if pairs else 0.0
        s["tail"] = sum(1 for _, d in pairs if d < TAIL)
        s["worst"] = pairs[0] if pairs else None
    return s


def worst_store(stores: list[dict]) -> dict | None:
    return min(stores, key=lambda s: s.get("profit", 0)) if stores else None


def classify(ctl: dict, room: dict) -> tuple[str, str]:
    """Why we lost this game against control: ("stores", …) or ("operations", …)."""
    cust = lambda r: sum(s.get("customers", 0) for s in r["stores"])
    paid = lambda r: sum(s.get("paid", 0) for s in r["stores"])
    if cust(room) < STORES_SHARE * cust(ctl):
        return "stores", (f"customers {cust(room)} vs {cust(ctl)}, paid {paid(room):,} vs {paid(ctl):,} "
                          f"({len(room['stores'])} vs {len(ctl['stores'])} stores)")
    w = worst_store(room["stores"])
    if w is None:
        return "operations", "no store"
    same = [s for s in ctl["stores"] if s.get("name") == w.get("name")]
    c = same[0] if same else worst_store(ctl["stores"]) or {}
    return "operations", (f"worst store {w.get('name', '?')}: rating {w.get('rating', 0):.2f} vs {c.get('rating', 0):.2f}, "
                          f"stockout ticks {w.get('stockoutTicks', 0)} vs {c.get('stockoutTicks', 0)}, "
                          f"shield ticks {w.get('zeroDemandTicks', 0)} vs {c.get('zeroDemandTicks', 0)}, "
                          f"profit {w.get('profit', 0):,} vs {c.get('profit', 0):,}")


def metrics(results: dict[tuple[int, str], dict[int, dict]]) -> dict:
    """LAB_METRIC values over every (ticks, room) of results; the control rooms are the keys with room CONTROL."""
    mean_min, tail, worst, dnq, n = None, 0, None, 0, 0
    for (t, room), recs in results.items():
        dnq += sum(1 for r in recs.values() if r["dnq"])
        n += len(recs)
        if room == CONTROL:
            continue
        ps = pair(results[(t, CONTROL)], recs)
        s = summary(recs, ps)
        if ps:
            mean_min = s["mean"] if mean_min is None else min(mean_min, s["mean"])
            worst = ps[0][1] if worst is None else min(worst, ps[0][1])
        tail += s["tail"]
    return {"gauntlet_mean_min": mean_min or 0.0, "gauntlet_tail_games": tail, "gauntlet_worst": worst or 0.0,
            "gauntlet_dnq": dnq / max(1, n)}


def worst_games(results: dict[tuple[int, str], dict[int, dict]], k: int = 3) -> list[tuple[float, int, str, int]]:
    """The k worst (change, ticks, room, game) over every adversary room."""
    out = []
    for (t, room), recs in results.items():
        if room != CONTROL:
            out += [(d, t, room, g) for g, d in pair(results[(t, CONTROL)], recs)]
    return sorted(out)[:k]


def label(room: str) -> str:
    """A room as printed: jammer@/x/late.json -> jammer@late."""
    name, at, path = room.partition("@")
    return f"{name}@{Path(path).stem}" if at else name


def report(results: dict[tuple[int, str], dict[int, dict]], ticks: list[int], rooms: list[str]) -> list[str]:
    lines = []
    for t in ticks:
        ctl = results[(t, CONTROL)]
        cs = summary(ctl, None)
        lines.append(f"T={t}: {cs['n']} games, control: score {cs['score']:,.0f}, rank {cs['rank']:.2f}, "
                     f"dnq {100 * cs['dnq']:.1f}%")
        lines.append(f"{'room':12s} {'mean':>7s} {'total':>7s} {'rank':>6s} {'dnq%':>6s} {'<-25%':>6s}  worst game")
        lines.append(f"{CONTROL:12s} {'':>7s} {'':>7s} {cs['rank']:6.2f} {100 * cs['dnq']:6.1f} {'':>6s}")
        for room in rooms:
            recs = results[(t, room)]
            s = summary(recs, pair(ctl, recs))
            w = ""
            if s["worst"]:
                g, d = s["worst"]
                w = (f"{100 * d:+.0f}% g{g} {recs[g]['map']} ({ctl[g]['score'] / 1e6:.2f}M -> {recs[g]['score'] / 1e6:.2f}M, "
                     f"rank {ctl[g]['rank']} -> {recs[g]['rank']})")
            tot = 100 * total_change(ctl, recs)
            lines.append(f"{label(room):12s} {100 * s['mean']:+6.1f}% {tot:+6.1f}% {s['rank']:6.2f} {100 * s['dnq']:6.1f} "
                         f"{s['tail']:6d}  {w}")
        lines.append("")
    lines.append("worst games:")
    for d, t, room, g in worst_games(results):
        ctl, rec = results[(t, CONTROL)][g], results[(t, room)][g]
        cause, detail = classify(ctl, rec)
        lines.append(f"  T={t} {label(room)} g{g} {rec['map']}: {100 * d:+.0f}% ({ctl['score']:,} -> {rec['score']:,}, "
                     f"rank {ctl['rank']} -> {rec['rank']}); {cause}: {detail}")
        if rec["replay"]:
            lines.append(f"      replay: {rec['replay']}")
    lines.append("")
    lines += metric_lines(metrics(results))
    return lines


def tick0_share(recs) -> float:
    """Share of the games (records) where our seat signed a contract at tick 0."""
    recs = list(recs)
    return sum(1 for r in recs if r.get("tick0", 0) > 0) / max(1, len(recs))


def tick0_metrics(results: dict[tuple[int, str], dict[int, dict]], key: str) -> dict:
    """{key: tick-0 hit rate of our seat over every game of every (T, room)}."""
    return {key: tick0_share(r for recs in results.values() for r in recs.values())}


def metric_lines(m: dict) -> list[str]:
    return [f"LAB_METRIC {k}={v:.4f}" if isinstance(v, float) else f"LAB_METRIC {k}={v}" for k, v in m.items()]


# ---------- A/B against a baseline variant ----------

T95 = {1: 12.706, 2: 4.303, 3: 3.182, 4: 2.776, 5: 2.571, 6: 2.447, 7: 2.365, 8: 2.306, 9: 2.262, 10: 2.228,
       12: 2.179, 15: 2.131, 20: 2.086, 25: 2.060, 30: 2.042, 40: 2.021, 60: 2.000, 120: 1.980}


def t95(df: int) -> float:
    """Two-sided 95 % Student t quantile; between table rows the smaller df (wider interval)."""
    return T95[max(k for k in T95 if k <= df)] if df <= 120 else 1.960


def interval(xs: list[float]) -> tuple[float, float | None, float | None]:
    """(mean, low, high) of the 95 % interval of the mean; no interval below 2 values."""
    n = len(xs)
    if n == 0:
        return 0.0, None, None
    m = sum(xs) / n
    if n < 2:
        return m, None, None
    h = t95(n - 1) * (sum((x - m) ** 2 for x in xs) / (n - 1) / n) ** 0.5
    return m, m - h, m + h


def total_interval(pairs: list[tuple[float, float]]) -> tuple[float, float | None, float | None]:
    """Total-score change of (us, base) score pairs, one per game: (sum us - sum base) / sum base, and the 95 %
    interval of the mean paired difference divided by the mean baseline score (the baseline total taken as fixed)."""
    if not pairs:
        return 0.0, None, None
    bmean = max(1e-9, sum(b for _, b in pairs) / len(pairs))
    m, lo, hi = interval([u - b for u, b in pairs])
    return m / bmean, (None if lo is None else lo / bmean), (None if hi is None else hi / bmean)


def pooled_pairs(us: dict[tuple[int, str], dict[int, dict]], base: dict[tuple[int, str], dict[int, dict]],
                 cells: list[tuple[int, str]]) -> list[tuple[float, float]]:
    """(us, base) score sums per game over the given (T, room) cells: the cells share seeds, so game g's scores are
    summed over the cells first and the interval is taken over games."""
    su, sb = {}, {}
    for c in cells:
        if c not in us or c not in base:
            continue
        for k in us[c].keys() & base[c].keys():
            su[k] = su.get(k, 0) + us[c][k]["score"]
            sb[k] = sb.get(k, 0) + base[c][k]["score"]
    return [(su[k], sb[k]) for k in sorted(su)]


def ab_row(us: dict[int, dict], base: dict[int, dict], base_ctl: dict[int, dict]) -> dict:
    """One room: us vs the baseline on the games both played; tails against the baseline's control."""
    ps = pair(base, us)
    mean, lo, hi = interval([d for _, d in ps])
    su, sb = summary(us, None), summary(base, None)
    tot, tlo, thi = total_interval([(us[k]["score"], base[k]["score"]) for k in us.keys() & base.keys()])
    return {"n": len(ps), "us_score": su["score"], "base_score": sb["score"], "mean": mean, "lo": lo, "hi": hi,
            "tot": tot, "tot_lo": tlo, "tot_hi": thi,
            "us_rank": su["rank"], "base_rank": sb["rank"], "us_dnq": su["dnq"], "base_dnq": sb["dnq"],
            "us_tail": sum(1 for _, d in pair(base_ctl, us) if d < TAIL),
            "base_tail": sum(1 for _, d in pair(base_ctl, base) if d < TAIL),
            "us_t0": tick0_share(us.values()), "base_t0": tick0_share(base.values())}


def ab_metrics(us: dict[tuple[int, str], dict[int, dict]], base: dict[tuple[int, str], dict[int, dict]]) -> dict:
    """LAB_METRIC values of the A/B over every (ticks, room) both played, control rooms included."""
    means, tail_us, tail_base, dnq, n = [], 0, 0, 0, 0
    for (t, room), recs in us.items():
        dnq += sum(1 for r in recs.values() if r["dnq"])
        n += len(recs)
        if (t, room) not in base:
            continue
        r = ab_row(recs, base[(t, room)], base[(t, CONTROL)])
        if r["n"]:
            means.append(r["mean"])
        tail_us += r["us_tail"]
        tail_base += r["base_tail"]
    out = {"ab_mean": sum(means) / len(means) if means else 0.0, "ab_mean_min": min(means) if means else 0.0,
           "ab_tail_us": tail_us, "ab_tail_base": tail_base, "ab_dnq": dnq / max(1, n)}
    cells = sorted(c for c in us if c in base)
    tot, lo, hi = total_interval(pooled_pairs(us, base, cells))
    out.update({"ab_total": tot, "ab_total_lo": lo if lo is not None else tot,
                "ab_total_hi": hi if hi is not None else tot})
    for t in sorted({t for t, _ in cells}):
        out[f"ab_total_t{t}"] = total_interval(pooled_pairs(us, base, [c for c in cells if c[0] == t]))[0]
    return out


def pct(x: float | None) -> str:
    return "n/a" if x is None else f"{100 * x:+.1f}%"


def ab_report(us: dict[tuple[int, str], dict[int, dict]], base: dict[tuple[int, str], dict[int, dict]],
              ticks: list[int], rooms: list[str], tick0: bool = False) -> list[str]:
    """tick0 (--tick0-window): a column with the tick-0 hit rate of our seat per arm, and its LAB_METRICs."""
    lines = []
    for t in ticks:
        lines.append(f"A/B T={t}: {len(us[(t, CONTROL)])} games; change = (us - baseline) / baseline, same games; "
                     f"<-25% against the baseline's control")
        lines.append(f"{'room':12s} {'us score':>10s} {'base score':>10s} {'change':>7s} {'95% interval':>17s} "
                     f"{'rank us/base':>13s} {'dnq% us/base':>13s} {'<-25% us/base':>13s} {'total':>7s} "
                     f"{'95% total':>17s}" + (f" {'t0% us/base':>13s}" if tick0 else ""))
        for room in [CONTROL] + rooms:
            r = ab_row(us[(t, room)], base[(t, room)], base[(t, CONTROL)])
            ci = f"[{pct(r['lo'])}, {pct(r['hi'])}]" if r["lo"] is not None else "n/a"
            rank = f"{r['us_rank']:.2f}/{r['base_rank']:.2f}"
            dnq = f"{100 * r['us_dnq']:.1f}/{100 * r['base_dnq']:.1f}"
            tail = f"{r['us_tail']}/{r['base_tail']}"
            tci = f"[{pct(r['tot_lo'])}, {pct(r['tot_hi'])}]" if r["tot_lo"] is not None else "n/a"
            t0 = " {:>13s}".format(f"{100 * r['us_t0']:.1f}/{100 * r['base_t0']:.1f}") if tick0 else ""
            lines.append(f"{label(room):12s} {r['us_score']:10,.0f} {r['base_score']:10,.0f} {pct(r['mean']):>7s} "
                         f"{ci:>17s} {rank:>13s} {dnq:>13s} {tail:>13s} {pct(r['tot']):>7s} {tci:>17s}{t0}")
        pp = pooled_pairs(us, base, [(t, room) for room in [CONTROL] + rooms])
        tot, lo, hi = total_interval(pp)
        tci = f"[{pct(lo)}, {pct(hi)}]" if lo is not None else "n/a"
        t0 = ""
        if tick0:
            cells = [(t, room) for room in [CONTROL] + rooms]
            su = tick0_share(r for c in cells for r in us[c].values())
            sb = tick0_share(r for c in cells for r in base[c].values())
            t0 = " {:>13s}".format(f"{100 * su:.1f}/{100 * sb:.1f}")
        lines.append(f"{'all rooms':12s} {sum(u for u, _ in pp) / max(1, len(pp)):10,.0f} "
                     f"{sum(b for _, b in pp) / max(1, len(pp)):10,.0f} {'':>7s} {'':>17s} {'':>13s} {'':>13s} "
                     f"{'':>13s} {pct(tot):>7s} {tci:>17s}{t0}   (per game: sum over rooms; interval over games)")
        lines.append("")
    lines += metric_lines(ab_metrics(us, base))
    if tick0:
        lines += metric_lines({**tick0_metrics(us, "tick0_us"), **tick0_metrics(base, "tick0_base")})
    return lines


# ---------- running league ----------

def build_league() -> tuple[Path, Path]:
    sys.path.insert(0, str(REPO / "arena"))
    import toolchain  # noqa: E402
    d = toolchain.private_bin_dir()
    return toolchain.build_go(REPO / "bot", "./cmd/league", d / "league"), d


def stem(room: str, t: int) -> str:
    """File name of a room's output: jammer@/x/late.json -> jammer@late-T500."""
    return re.sub(r"[^A-Za-z0-9@_.-]+", "_", label(room)) + f"-T{t}"


def run_room(exe: Path, room: str, t: int, a, out: Path, workers: int, us: str | None = None, prefix: str = "",
             tick0: str = "classic") -> Path:
    """Play one room with `us` (default --us) in our seat; prefix names the output files (base- for the baseline);
    tick0 is our seat's driver at the start of PLAYING (fast: the opening book, with --tick0-window)."""
    path = out / f"{prefix}{stem(room, t)}.jsonl"
    where = ["--room", room] if room in DIVERSE else ["--suite", a.suite]
    if room in DIVERSE and getattr(a, "room_shares", None):
        where += ["--room-shares", a.room_shares]
    cmd = [str(exe), "--lineup", lineup(room, us or a.us), *where, "--preset", a.preset, "--ticks", str(t),
           "--games", str(a.games), "--seed", str(a.seed), "--workers", str(workers), "--out", str(path)]
    if not a.map_hidden:
        cmd.append("--map-visible")
    if getattr(a, "jitter", None) not in (None, ""):
        cmd += ["--jitter", str(a.jitter)]
    if getattr(a, "clock_skew", None) not in (None, ""):
        cmd += ["--clock-skew", str(a.clock_skew)]
    if getattr(a, "tick0_window", False):
        cmd.append("--tick0-window")
        if tick0 == "fast":
            cmd += ["--tick0-fast", "us"]
    for kv in getattr(a, "set", None) or []:
        cmd += ["--set", kv]
    t0 = time.time()
    p = subprocess.run(cmd, cwd=REPO, capture_output=True, text=True)
    (out / f"{prefix}{stem(room, t)}.txt").write_text(p.stdout + p.stderr)
    if p.returncode != 0:
        raise SystemExit(f"league failed for room {prefix}{label(room)} T={t} ({p.returncode}):\n{p.stderr[-2000:]}\n"
                         f"{' '.join(cmd)}")
    print(f"[gauntlet] {prefix}{label(room)} T={t}: {time.time() - t0:.0f}s", file=sys.stderr, flush=True)
    return path


def main(argv: list[str] | None = None) -> int:
    ap = argparse.ArgumentParser(description=__doc__.split("\n")[0])
    ap.add_argument("--us", default="spice", help="our lineup entry: spice, spice@bot/params/x.json")
    ap.add_argument("--ticks", default="500", help="game lengths, comma-separated (default 500)")
    ap.add_argument("--games", type=int, default=32)
    ap.add_argument("--seed", type=int, default=1)
    ap.add_argument("--rooms", default="all", help="all | room,room (adversary strategies, strategy@params.json, or mirror)")
    ap.add_argument("--league-bin", help="a built bot/cmd/league (default: build it from bot/)")
    ap.add_argument("--workers", type=int, default=0, help="cores in all (default $LAB_CPUS, else all)")
    ap.add_argument("--parallel", type=int, default=2, help="rooms played at once (they share --workers)")
    ap.add_argument("--out", help="directory for the per-room JSONL (default: a temporary directory)")
    ap.add_argument("--suite", default="finals40")
    ap.add_argument("--preset", default="finals")
    ap.add_argument("--map-hidden", action="store_true", help="do not pass --map-visible")
    ap.add_argument("--baseline", help="A/B: also play this lineup entry in our seat and compare room by room")
    ap.add_argument("--baseline-league-bin", help="league binary for the baseline (default: the same as --us)")
    ap.add_argument("--room-shares", help="diverse rooms: league --room-shares, e.g. rival:40+strong:0+llm:40+weak:20")
    ap.add_argument("--jitter", help="league --jitter: ms of random extra delay per message (default: the preset's)")
    ap.add_argument("--clock-skew", help="league --clock-skew: ± ms error of each house's server clock (default: the preset's)")
    ap.add_argument("--tick0-window", nargs="?", const=True, default=False,
                    type=lambda v: v.strip().lower() not in ("", "0", "false", "no", "off"),
                    help="league --tick0-window in every room: the race for tick 0 (also --tick0-window 1/0, for the lab)")
    ap.add_argument("--us-tick0", choices=["fast", "classic"], default="classic",
                    help="our seat's driver at the start of PLAYING: fast = the opening book (league --tick0-fast us)")
    ap.add_argument("--base-tick0", choices=["fast", "classic"], default="classic",
                    help="the same for the baseline's seat (A/B)")
    ap.add_argument("--set", action="append", help="league --set name=value (game setting, repeatable; e.g. "
                    "publicStoreVisibility=true, card #97)")
    if argv is None:  # on the lab every --grid parameter arrives as LAB_PARAM_<NAME> (as in arena/gorun.py)
        argv = sys.argv[1:] + [x for k, v in sorted(os.environ.items()) if k.startswith("LAB_PARAM_")
                               for x in (f"--{k[10:].lower().replace('_', '-')}", v)]
    a = ap.parse_args(argv)
    if not a.tick0_window and (a.us_tick0 == "fast" or (a.baseline and a.base_tick0 == "fast")):
        raise SystemExit("--us-tick0/--base-tick0 fast needs --tick0-window (without it every house makes tick 0)")

    ticks = [int(x) for x in a.ticks.split(",") if x.strip()]
    rooms = DEFAULT_ROOMS if a.rooms == "all" else [r.strip() for r in a.rooms.split(",") if r.strip()]
    rooms = [r for r in rooms if r != CONTROL]
    rooms = [diverse_room(a.suite) if r == "diverse" else r for r in rooms]
    workers = a.workers or int(os.environ.get("LAB_CPUS") or 0) or os.cpu_count() or 1
    par = max(1, min(a.parallel, workers))
    if a.out:
        out = Path(a.out).resolve()
    elif os.environ.get("LAB_OUTPUT_DIR"):
        out = Path(os.environ["LAB_OUTPUT_DIR"]) / "gauntlet"
    else:
        out = Path(tempfile.mkdtemp(prefix="gauntlet-"))
    out.mkdir(parents=True, exist_ok=True)
    print(f"[gauntlet] us={a.us} ticks={ticks} games={a.games} seed={a.seed} rooms={len(rooms)} workers={workers} "
          f"out={out}" + (f" baseline={a.baseline}" if a.baseline else ""), file=sys.stderr, flush=True)

    tmp = None
    exe = Path(a.league_bin).resolve() if a.league_bin else None
    bexe = Path(a.baseline_league_bin).resolve() if a.baseline_league_bin else exe
    same = (bool(a.baseline) and us_entry(a.baseline)[0] == us_entry(a.us)[0] and bexe == exe
            and (a.us_tick0 == a.base_tick0 or not a.tick0_window))
    if exe is None:
        exe, tmp = build_league()
        bexe = bexe or exe
    try:
        jobs = [("", exe, a.us, room, t, a.us_tick0) for t in ticks for room in [CONTROL] + rooms]
        if a.baseline and not same:
            jobs += [("base-", bexe, a.baseline, room, t, a.base_tick0) for t in ticks for room in [CONTROL] + rooms]
        with concurrent.futures.ThreadPoolExecutor(par) as pool:
            futs = {pool.submit(run_room, x, room, t, a, out, max(1, workers // par), us, pre, d0): (pre, t, room)
                    for pre, x, us, room, t, d0 in jobs}
            paths = {futs[f]: f.result() for f in concurrent.futures.as_completed(futs)}
    finally:
        if tmp:
            shutil.rmtree(tmp, ignore_errors=True)
    name = us_name(a.us)
    results = {(t, room): load(p, name) for (pre, t, room), p in paths.items() if not pre}
    net = "".join(f", {k} {v}" for k, v in (("jitter", a.jitter), ("clock skew", a.clock_skew)) if v not in (None, ""))
    if a.tick0_window:
        net += f", tick-0 window (our seat's driver: {a.us_tick0}" + (f", baseline's: {a.base_tick0})" if a.baseline else ")")
    print(f"gauntlet: us={a.us} ({name}), {a.games} games from seed {a.seed}, suite {a.suite}, preset {a.preset}, "
          f"map {'hidden' if a.map_hidden else 'visible'}{net}; paired change = (room - control) / control, "
          f"same games; total = sum room / sum control - 1\n")
    print("\n".join(report(results, ticks, rooms)))
    if a.tick0_window and not a.baseline:
        print(f"tick-0 hit rate of our seat: {100 * tick0_metrics(results, 'x')['x']:.1f}% of the games (every T and room)")
        print("\n".join(metric_lines(tick0_metrics(results, "tick0_us"))))
    if a.baseline:
        bname = us_name(a.baseline)
        base = results if same else {(t, room): load(p, bname) for (pre, t, room), p in paths.items() if pre}
        print(f"\nA/B: us={a.us} ({name}) vs baseline={a.baseline} ({bname})"
              + (f", baseline league {bexe}" if bexe != exe else "")
              + ("; same entry and binary: played once" if same else "") + "\n")
        print("\n".join(ab_report(results, base, ticks, rooms, tick0=bool(a.tick0_window))))
    print(f"\nper-room JSONL: {out}")
    return 0


if __name__ == "__main__":
    sys.exit(main())
