"""Whale watch (card #96): between rounds, should spice's whale flag be ON? Reads round 1's auction.

    python3 arena/whalewatch.py LOG.jsonl [LOG2.jsonl ...]      # our live bot's event log(s) (bot --log DIR)
    python3 arena/whalewatch.py --league ROOM.jsonl [--us spice-1]   # league JSONL played with --bid-log (calibration)

The question: do rivals stop bidding on a round once an early high >= 22 % of the starting balance shows up ("let
the whale overpay", the rule zoo vanilla-gemini-v2/v3 carry against the reference bot's 30 % bid)? If they do, a
visible 30 % flag on a store we want anyway takes them out of the round (bot/params/whaleflag-30-hi.json, see
team/reports/2026-12-05-96-whale-flag.md). If they don't, or a late sniper takes flagged-looking rounds, the flag
only hands stores to snipers: keep it OFF.

What it looks at, in the first half of the sale (stores still to come >= max(10, stores / 2), where that rule acts),
only what our log can see: the high bid and leader of each round over time (the server's auction events, about
every 250 ms; a bid overtaken before the next broadcast is never seen) and the winner and price at the close.
  - whale rounds: a rival (never us) held a visible high >= 22 % of the starting balance more than 2 s before
    the deadline (early, like the reference bot's 30 % bid at round open);
  - answered: another rival took the lead after that early high; late take: the store went to another rival with
    a lead first seen in the last second or only in the closing event (a sealed sniper: what kills a held flag).
    Our own bids never count (our snipe on someone's whale round says nothing about the others);
  - control rounds: an early high between 8 % and 22 % of the starting balance (big, but below the rule):
    answered how often?
Quiet whale rounds alone prove nothing: a bot whose cap is below the whale bid (vanilla-opus caps ~22-30k) is just
as silent as one that walks away by rule, and against it a flag only overpays what our hidden snipe would win for
less. The script also looks for "abandoners" (a rival that paid >= the flag, 30 %, on another first-half round but
never touched a whale round while it had a free slot), but caps differ per store, so that does not separate the
rule from low caps either. Calibration (report, 64 games per room): ON in 45 % / 41 % of games with 12 rule bots
and 53 % / 41 % with their 17 opus twins (likely / finals40); OFF in every game of every realistic room (reference
bots give one whale round per game: no evidence; persistent whales next to covaliu / gta67 / filler get sniped).
So ON means "a 30 % flag would have stood unanswered", not "there is a whale rule". Without a rule the flag is not
free (no-rule room with timing noise: -1.2..-1.7 %, report section 3.3), so ON is a gamble, never a sure gain.
Recommendation: ON only with >= 3 whale rounds, at most 1 in 3 answered, none taken late, and >= 1 abandoner;
OFF otherwise. Few whale rounds = no evidence = OFF (the flag is an offense bet, not a default).

Stdlib only. Reads the same live-log records as auctionstats.py's live_stats (card #79: 'event auction' roundId,
currentHighBid, currentLeader, endsAtEpochMs, status, winOutcome), plus game/state and clock-open; the per-team
round profile idea #92 asks for (bids at round open, last-second wins) is what classify() computes per round.
"""
from __future__ import annotations

import argparse
import json
import statistics
import sys
from dataclasses import dataclass, field
from pathlib import Path

WHALE_FRAC = 0.22   # the rule's threshold (vanilla-gemini-v2 auction.go:380, v3 auction.go:458)
CTRL_FRAC = 0.08    # control rounds: early high in [CTRL_FRAC, WHALE_FRAC) x start
EARLY_MS = 2000     # a lead taken more than this before the deadline is early (covaliu's own definition)
LATE_MS = 1000      # a lead first seen less than this before the deadline (or only at the close) is a snipe
FLAG_FRAC = 0.30    # the flag spice would show (bot/params/whaleflag-30-hi.json)
MIN_WHALES = 3
MAX_ANSWERED = 1 / 3


@dataclass
class Round:
    idx: int                      # order in the sale (0 = first)
    store: str
    to_come: int                  # stores not yet on sale when it opened
    q: float | None = None        # customers per store relative to the map average (live log only)
    timeline: list[tuple[int, int, str]] = field(default_factory=list)  # (ms before deadline, high, leader)
    winner: str = ""
    price: int = 0


@dataclass
class Verdict:
    whales: list[dict]
    controls: list[dict]
    on: bool
    reason: str
    abandoners: list[str] = field(default_factory=list)


def first_half(r: Round, n: int) -> bool:
    return r.to_come >= max(10, n // 2)


def classify(r: Round, start: int, us: str) -> dict | None:
    """The round's early high and what followed it (None: no early high worth a look). The anchor is the first
    early high >= WHALE_FRAC x start (a whale round), else the first early high >= CTRL_FRAC x start (a control
    round); answered = someone else led after it."""
    early = [(i, x) for i, x in enumerate(r.timeline) if x[0] > EARLY_MS]
    anchor = next(((i, x) for i, x in early if x[1] >= WHALE_FRAC * start), None) or \
        next(((i, x) for i, x in early if x[1] >= CTRL_FRAC * start), None)
    if anchor is None:
        return None
    i, (left, high, who) = anchor
    if who == us:
        return None
    # Only rivals' moves count: our own snipe on someone's whale round says nothing about the others.
    after = [x for x in r.timeline[i + 1:] if x[2] not in (who, us)]
    answered = bool(after) or (r.winner not in ("", who, us))
    late = False
    if r.winner and r.winner not in (who, us):
        firsts = [x[0] for x in r.timeline[i + 1:] if x[2] == r.winner]
        late = not firsts or max(firsts) < LATE_MS
    return {"idx": r.idx, "store": r.store, "q": r.q, "early": high, "whale": who, "answered": answered,
            "late": late, "winner": r.winner, "price": r.price, "frac": high / start}


def verdict(rounds: list[Round], n: int, start: int, us: str, max_stores: int = 2) -> Verdict:
    whales, controls = [], []
    wins: dict[str, int] = {}
    teams = {x[2] for r in rounds for x in r.timeline} | {r.winner for r in rounds if r.winner}
    teams -= {"", us}
    able: set[str] = set()                 # led a first-half non-whale round at >= the flag
    in_whale: dict[str, int] = {}          # whale rounds the team answered
    free_whales: dict[str, int] = {}       # whale rounds held by someone else while the team had a free slot
    for r in rounds:
        if first_half(r, n):
            c = classify(r, start, us)
            if c is not None and c["frac"] >= WHALE_FRAC:
                whales.append(c)
                i = next(k for k, x in enumerate(r.timeline) if x[1] == c["early"] and x[2] == c["whale"])
                for t in teams - {c["whale"]}:
                    if wins.get(t, 0) < max_stores:
                        free_whales[t] = free_whales.get(t, 0) + 1
                for t in {x[2] for x in r.timeline[i + 1:]} | ({r.winner} if r.winner else set()):
                    if t != c["whale"]:
                        in_whale[t] = in_whale.get(t, 0) + 1
            else:
                if c is not None:
                    controls.append(c)
                able |= {x[2] for x in r.timeline if x[1] >= FLAG_FRAC * start and x[2] not in ("", us)}
        if r.winner:
            wins[r.winner] = wins.get(r.winner, 0) + 1
    abandoners = sorted(t for t in able if in_whale.get(t, 0) == 0 and free_whales.get(t, 0) >= 2)
    v = Verdict(whales, controls, False, "", abandoners)
    if len(whales) < MIN_WHALES:
        v.reason = f"only {len(whales)} whale round(s) in the first half (need {MIN_WHALES}): no evidence, keep OFF"
        return v
    aw = sum(c["answered"] for c in whales) / len(whales)
    late = sum(c["late"] for c in whales)
    if late:
        v.reason = f"{late} whale round(s) taken by a late sniper: a held flag would be sniped too, keep OFF"
    elif aw > MAX_ANSWERED:
        v.reason = f"whale rounds answered {aw:.0%} (> {MAX_ANSWERED:.0%}): rivals fight early whales, keep OFF"
    elif not abandoners:
        v.reason = (f"whale rounds answered {aw:.0%}, but no rival that paid >= {FLAG_FRAC:.0%} elsewhere in the first "
                    f"half stayed out of them: quiet whale rounds = low caps, not a whale rule (the flag would only "
                    f"overpay), keep OFF")
    else:
        v.on = True
        v.reason = (f"whale rounds answered {aw:.0%}, none sniped late, and {len(abandoners)} rival(s) that paid >= "
                    f"{FLAG_FRAC:.0%} elsewhere stayed out of every whale round ({', '.join(abandoners[:4])}): flag ON")
    return v


# ---------- live log ----------

def read_live(paths: list[Path]) -> tuple[list[Round], int, int, str, int]:
    start, n, round_s, offsets, nows, max_s = 0, 0, 0, [], [], 0
    zones: dict[str, tuple[int, int]] = {}  # zone name -> (population, stores in it)
    me = ""
    events: dict[int, list[tuple[int, dict]]] = {}
    for p in paths:
        stem = p.stem
        if "_" in stem and not me:
            me = stem.rsplit("_", 1)[1]
        for line in p.open():
            try:
                rec = json.loads(line)
            except ValueError:
                continue
            kind, name, data, t = rec.get("kind"), rec.get("name"), rec.get("data") or {}, rec.get("t", 0)
            if kind == "rest" and name == "game/state" and isinstance(data, dict):
                a = data.get("auctionSettings") or {}
                start = start or a.get("startingBalance") or 0
                round_s = round_s or a.get("roundDurationSeconds") or 0
                max_s = max_s or a.get("maxStoresPerTeam") or 0
                if data.get("stores"):
                    n = max(n, len(data["stores"]))
                for z in data.get("zones") or []:
                    ids = z.get("storeIds")
                    if ids:
                        zones[z.get("name", "")] = (z.get("population", 0), len(ids))
            elif kind == "driver" and name == "clock-open" and isinstance(data, dict) and "offset" in data:
                offsets.append(data["offset"])
            elif kind == "call" and isinstance(data, dict) and data.get("now"):
                nows.append(data["now"] - t)
            elif kind == "event" and name == "auction" and isinstance(data, dict) and data.get("roundId") is not None:
                events.setdefault(data["roundId"], []).append((t, data))
    offset = int(statistics.median(offsets)) if offsets else int(statistics.median(nows)) if nows else 0
    start = start or 100_000
    order = sorted(events, key=lambda rid: max(d.get("endsAtEpochMs") or 0 for _, d in events[rid]))
    n = max(n, len(order))
    rounds = []
    for k, rid in enumerate(order):
        r = Round(idx=k, store="", to_come=n - k - 1)
        hi = 0
        zs = []
        for t, d in sorted(events[rid], key=lambda x: x[0]):
            r.store = d.get("storeName") or r.store
            zs = d.get("zoneNames") or zs
            ends = d.get("endsAtEpochMs") or 0
            high, who = d.get("currentHighBid") or 0, d.get("currentLeader") or ""
            closed = str(d.get("status", "")).upper() == "CLOSED"
            if high > hi and who:
                r.timeline.append((-1 if closed else ends - (t + offset), high, who))
                hi = high
            if closed and str(d.get("winOutcome", "")).upper() in ("HIGH_BIDDER", "FALLBACK"):
                r.winner, r.price = who, high
        if zones and zs:
            r.q = sum(zones[z][0] / max(1, zones[z][1]) for z in zs if z in zones)
        rounds.append(r)
    qs = [r.q for r in rounds if r.q]
    if qs:
        mean = sum(qs) / len(qs)
        for r in rounds:
            r.q = r.q / mean if r.q else None
    return rounds, n, start, me, max_s or 2


# ---------- league JSONL (calibration) ----------

def read_league_game(g: dict) -> tuple[list[Round], int, int, int]:
    cfg = g.get("config") or {}
    start = cfg.get("startingBalance") or 100_000
    rs = g.get("rounds") or []
    n = len(rs)
    out = []
    for k, x in enumerate(rs):
        r = Round(idx=k, store=x.get("store", ""), to_come=n - k - 1, winner=x.get("winner", ""), price=x.get("price", 0))
        hi = 0
        for b in x.get("log") or []:
            if b.get("code"):
                continue
            if b["a"] > hi:
                r.timeline.append((b["left"], b["a"], b["h"]))
                hi = b["a"]
        out.append(r)
    return out, n, start, cfg.get("auctionMaxStoresPerTeam") or 2


# ---------- report ----------

def report(v: Verdict, n: int, start: int) -> list[str]:
    lines = [f"stores {n}, starting balance {start:,}; first half = stores to come >= {max(10, n // 2)}; whale = early "
             f"high >= {WHALE_FRAC:.0%} ({int(WHALE_FRAC * start):,}), control = {CTRL_FRAC:.0%}..{WHALE_FRAC:.0%}"]
    for label, cs in (("whale rounds", v.whales), ("control rounds", v.controls)):
        ans = sum(c["answered"] for c in cs)
        lines.append(f"{label}: {len(cs)}, answered {ans}, taken late {sum(c['late'] for c in cs)}")
        for c in cs:
            q = f"{c['q']:.2f}" if c["q"] else "  - "
            lines.append(f"  #{c['idx']:<3d} {c['store'][:24]:24s} q {q}  early {c['early']:>7,} ({c['frac']:.0%}) by "
                         f"{c['whale'][:16]:16s} {'answered' if c['answered'] else 'quiet   '} "
                         f"{'LATE ' if c['late'] else ''}-> {c['winner'][:16] or '-'} {c['price']:,}")
    lines.append(f"rivals that paid >= {FLAG_FRAC:.0%} in a first-half non-whale round and stayed out of every whale "
                 f"round (free slot in >= 2): {', '.join(v.abandoners) or 'none'}")
    lines.append(f"RECOMMEND: whale flag {'ON (bot/params/whaleflag-30-hi.json)' if v.on else 'OFF (default)'}: "
                 f"{v.reason}")
    return lines


def main(argv: list[str] | None = None) -> int:
    ap = argparse.ArgumentParser(description=__doc__.split("\n")[0])
    ap.add_argument("paths", nargs="+")
    ap.add_argument("--league", action="store_true", help="paths are league JSONL played with --bid-log")
    ap.add_argument("--us", default="", help="our house (default: from the log file name; league: spice-1)")
    ap.add_argument("--quiet", action="store_true", help="league: only the summary")
    a = ap.parse_args(argv)
    if not a.league:
        rounds, n, start, me, max_s = read_live([Path(p) for p in a.paths])
        if not rounds:
            print("whalewatch: no auction events in the log", file=sys.stderr)
            return 1
        v = verdict(rounds, n, start, a.us or me, max_s)
        print("\n".join(report(v, n, start)))
        print(f"LAB_METRIC whale_on={int(v.on)}")
        return 0
    us = a.us or "spice-1"
    for p in a.paths:
        games, on, whales, nolog = 0, 0, [], 0
        why: dict[str, int] = {}
        for line in open(p):
            if not line.strip():
                continue
            g = json.loads(line)
            rounds, n, start, max_s = read_league_game(g)
            if not any(r.timeline for r in rounds):
                nolog += 1
            v = verdict(rounds, n, start, us, max_s)
            games += 1
            on += v.on
            whales.append(len(v.whales))
            cat = ("ON" if v.on else "no evidence" if "no evidence" in v.reason else "sniped late" if "late" in v.reason
                   else "low caps" if "low caps" in v.reason else "answered")
            why[cat] = why.get(cat, 0) + 1
            if not a.quiet:
                print(f"game {g['game']}: {'ON ' if v.on else 'OFF'} whales {len(v.whales)} controls {len(v.controls)}: "
                      f"{v.reason}")
        if nolog == games:
            print(f"{p}: no bid log (play the league with --bid-log or LEAGUE_BID_LOG=1)", file=sys.stderr)
        print(f"{Path(p).stem}: {games} games, flag ON in {on} ({on / max(1, games):.0%}), whale rounds per game "
              f"{sum(whales) / max(1, games):.1f}; " + ", ".join(f"{k} {n}" for k, n in sorted(why.items())))
    return 0


if __name__ == "__main__":
    sys.exit(main())
