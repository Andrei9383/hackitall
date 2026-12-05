"""Sunday standings: every house's net worth per finished round and the cumulative standings (the sum the judges use).

    python3 arena/standings.py team/rounds/r1 team/rounds/r2            one argument per round, in order
    python3 arena/standings.py team/rounds/r1 team/rounds/r2 --rounds 3  + the round-3 risk call (z and the rule)
    python3 arena/standings.py --fetch $URL --key-file ~/spice.key --save team/rounds/r1/leaderboard.json

A round is a directory (every *.jsonl our bot wrote there, restarts included, plus leaderboard.json if present),
one .jsonl file, or one .json file (GET /leaderboard saved, or an arena results.json).

Where the numbers come from (checked in the engine, card #82): the server's last `tick` event of a game has
phase FINISHED and carries the full leaderboard (teamName, score = net worth, balance, totalRevenue,
classificationStatus), and our live driver writes every SSE event to its JSONL log (bot/internal/live/log.go)
before acting on it. So the log of a round our bot saw to the end already holds the official final board.
If the bot was not connected at the end, the fallback is GET /leaderboard (one read-only request with our key,
far under the 1,000 req/s limit), saved with --fetch/--save: it is computed live and is final once the game is
FINISHED, but only until the organizers publish the next game (publication zeroes balances). Without either,
the last PLAYING board of the log is used and the round is marked PARTIAL.

DNS/DNQ/DSQ houses rank below every classified house in a round (team/brief.md); how the judges combine that
over three rounds is not published, so the cumulative table sorts by the sum and shows the classifications.
"""
from __future__ import annotations

import argparse
import json
import math
import re
import sys
import urllib.request
from pathlib import Path

# Per-round spread of (our score - best rival's), as a fraction of the round's winning net worth: measured in
# card #82 (team/reports/2026-12-05-sunday-risk.md) at 0.16-0.24 over finals40/likely x T=50/200/500, so the
# scale follows the game length (a fixed 1.0M, rival covaliu's guess, is right only near T=500).
SCALE_FRAC = 0.20
UNSAFE = re.compile(r"[^A-Za-z0-9._-]+")


class Board:
    def __init__(self, entries: list[dict], source: str, tick=None, final: bool = True, game: str = ""):
        self.entries, self.source, self.tick, self.final, self.game = entries, source, tick, final, game


def norm(e: dict) -> dict:
    return {"team": e.get("teamName"), "score": e.get("finalScore", e.get("score")), "balance": e.get("balance"),
            "revenue": e.get("totalRevenue"), "cls": e.get("classificationStatus") or e.get("classification") or ""}


def read_json_board(path: Path) -> Board:
    d = json.loads(path.read_text())
    if isinstance(d, dict):  # arena results.json, or a wrapped board
        d = (d.get("results") or d).get("standings") or d.get("leaderboard") or []
    return Board([norm(e) for e in d], f"{path.name} (GET /leaderboard)")


def read_logs(files: list[Path]) -> tuple[Board | None, Board | None, set[str]]:
    """(final board from a FINISHED tick, last PLAYING board, our team name candidates from file names)."""
    final = last = None
    last_key = final_key = (-1, -1)
    mine: set[str] = set()
    game = ""
    for f in files:
        stem = f.stem  # <time>_<game>_<team>, unsafe characters replaced by _
        mine.add(stem)
        for line in f.read_text(errors="replace").splitlines():
            try:
                r = json.loads(line)
            except json.JSONDecodeError:
                continue  # a kill -9 can cut the last line
            if not isinstance(r, dict):
                continue
            d = r.get("data")
            if r.get("kind") == "rest" and r.get("name") == "game/state" and isinstance(d, dict):
                game = d.get("gameName") or game
            if r.get("kind") != "event" or r.get("name") != "tick" or not isinstance(d, dict):
                continue
            lb = d.get("leaderboard")
            if not lb:
                continue
            key = (d.get("tick") or 0, r.get("t") or 0)
            if d.get("phase") == "FINISHED" and key >= final_key:
                final, final_key = Board([norm(e) for e in lb], f"{f.name} (FINISHED tick {d.get('tick')})",
                                         d.get("tick"), True, game), key
            elif d.get("phase") == "PLAYING" and key >= last_key:
                last, last_key = Board([norm(e) for e in lb], f"{f.name} (PLAYING tick {d.get('tick')})",
                                       d.get("tick"), False, game), key
    return final, last, mine


def load_round(arg: str) -> tuple[Board, list[str], set[str]]:
    p = Path(arg)
    warn: list[str] = []
    if p.is_dir():
        files, saved = sorted(p.glob("*.jsonl")), p / "leaderboard.json"
        saved = saved if saved.exists() else None
    elif p.suffix == ".jsonl":
        files, saved = [p], None
    else:
        files, saved = [], p
    final, last, mine = read_logs(files) if files else (None, None, set())
    fetched = read_json_board(saved) if saved else None
    if final and fetched:
        a = {e["team"]: e["score"] for e in final.entries}
        b = {e["team"]: e["score"] for e in fetched.entries}
        diff = [t for t in a if t in b and a[t] != b[t]]
        if diff or set(a) != set(b):
            warn.append(f"log FINISHED board and {saved.name} disagree on {len(diff)} scores / "
                        f"{len(set(a) ^ set(b))} teams; using the log (the server's own final broadcast)")
    board = final or fetched or last
    if board is None:
        raise SystemExit(f"{arg}: no leaderboard found (no tick event with a leaderboard, no leaderboard.json)")
    if board is last:
        warn.append(f"PARTIAL: no final board; last PLAYING board at tick {last.tick}. Save GET /leaderboard "
                    f"(--fetch) before the next game is published")
    return board, warn, mine


def guess_me(boards: list[Board], stems: set[str]) -> str | None:
    teams = {e["team"] for b in boards for e in b.entries if e["team"]}
    hits = [t for t in teams if any(s.endswith("_" + UNSAFE.sub("_", t)) for s in stems)]
    return max(hits, key=len) if hits else None


def fmt(v) -> str:
    return f"{v:,}" if isinstance(v, int) else "-"


def report(boards: list[Board], me: str | None, rounds_total: int | None, scale: float | None) -> list[str]:
    L: list[str] = []
    p = L.append
    for i, b in enumerate(boards, 1):
        ranked = sorted(b.entries, key=lambda e: (bool(e["cls"]), -(e["score"] or 0)))
        p(f"ROUND {i}{' ' + b.game if b.game else ''}: {len(ranked)} houses, source {b.source}"
          f"{'' if b.final else '  [PARTIAL]'}")
        p(f"  {'#':>3} {'house':<24} {'net worth':>12} {'cash':>12} {'revenue':>12}  class")
        for k, e in enumerate(ranked, 1):
            mark = " <- us" if e["team"] == me else ""
            p(f"  {k:>3} {str(e['team'])[:24]:<24} {fmt(e['score']):>12} {fmt(e['balance']):>12} "
              f"{fmt(e['revenue']):>12}  {e['cls']}{mark}")
        p("")
    teams = sorted({e["team"] for b in boards for e in b.entries if e["team"]})
    per = {t: [] for t in teams}
    cls = {t: [] for t in teams}
    for b in boards:
        got = {e["team"]: e for e in b.entries}
        for t in teams:
            e = got.get(t)
            per[t].append(e["score"] if e and e["score"] is not None else 0)
            cls[t].append(e["cls"] if e else "absent")
    tot = {t: sum(per[t]) for t in teams}
    order = sorted(teams, key=lambda t: -tot[t])
    lead = tot[order[0]] if order else 0
    p(f"CUMULATIVE after {len(boards)} round(s) (sum of net worth)")
    p(f"  {'#':>3} {'house':<24} {'total':>12} {'gap to 1st':>12} " + " ".join(f"{'r' + str(i):>11}"
                                                                          for i in range(1, len(boards) + 1)) + "  classes")
    for k, t in enumerate(order, 1):
        c = ",".join(x for x in cls[t] if x)
        mark = " <- us" if t == me else ""
        p(f"  {k:>3} {t[:24]:<24} {fmt(tot[t]):>12} {fmt(tot[t] - lead):>12} " +
          " ".join(f"{fmt(v):>11}" for v in per[t]) + f"  {c}{mark}")
    if me and me in tot and len(order) > 1:
        best_rival = max((t for t in teams if t != me), key=lambda t: tot[t])
        gap = tot[me] - tot[best_rival]
        place = 1 + sum(1 for t in teams if t != me and tot[t] > tot[me])
        third = sorted((tot[t] for t in teams if t != me), reverse=True)[:3]
        p(f"\nUS ({me}): place {place}, total {fmt(tot[me])}, gap to best rival ({best_rival}) {gap:+,}"
          + (f", gap to 3rd-best rival {tot[me] - third[2]:+,}" if len(third) == 3 else ""))
        if rounds_total:
            left = rounds_total - len(boards)
            if left > 0:
                how = "--scale"
                if not scale:
                    wins = [max(e["score"] or 0 for e in b.entries) for b in boards if b.entries]
                    scale = SCALE_FRAC * sum(wins) / len(wins)
                    how = f"{SCALE_FRAC} x mean winning net worth per round"
                z = gap / (scale * math.sqrt(left))
                p(f"  z = gap / (scale x sqrt(rounds left)) = {gap:+,} / ({scale:,.0f} x sqrt({left})) = {z:+.2f}"
                  f"  (scale = {how})")
                p("  round-3 rule (card #82): keep params/default.json whatever z is; the risk presets measured did "
                  "not raise P(1st) or P(top-3) in any standing (team/reports/2026-12-05-sunday-risk.md)")
    return L


def fetch(url: str, key: str, save: str | None) -> int:
    req = urllib.request.Request(url.rstrip("/") + "/leaderboard", headers={"X-Api-Key": key})
    with urllib.request.urlopen(req, timeout=15) as r:
        body = r.read()
    data = json.loads(body)
    if save:
        Path(save).parent.mkdir(parents=True, exist_ok=True)
        Path(save).write_bytes(body)
        print(f"saved {len(data)} entries to {save}")
    else:
        print(json.dumps(data, indent=1))
    return 0


def main(argv: list[str] | None = None) -> int:
    ap = argparse.ArgumentParser(description=__doc__, formatter_class=argparse.RawDescriptionHelpFormatter)
    ap.add_argument("rounds", nargs="*", help="one per finished round, in order: directory, .jsonl or .json")
    ap.add_argument("--me", help="our team name (default: from the log file names)")
    ap.add_argument("--rounds", dest="total", type=int, help="rounds in the competition (3): prints the round-3 call")
    ap.add_argument("--scale", type=float, help="per-round spread for z (default: %s x the mean winning net worth "
                                                "of the rounds given)" % SCALE_FRAC)
    ap.add_argument("--fetch", metavar="URL", help="GET URL/leaderboard once (read-only) instead of reading rounds")
    ap.add_argument("--key-file", help="file holding our API key (for --fetch)")
    ap.add_argument("--save", help="with --fetch: write the JSON here (e.g. team/rounds/r1/leaderboard.json)")
    a = ap.parse_args(argv)
    if a.fetch:
        if not a.key_file:
            ap.error("--fetch needs --key-file")
        return fetch(a.fetch, Path(a.key_file).expanduser().read_text().strip(), a.save)
    if not a.rounds:
        ap.error("give one argument per finished round (or --fetch)")
    boards, stems = [], set()
    for arg in a.rounds:
        b, warn, mine = load_round(arg)
        boards.append(b)
        stems |= mine
        for w in warn:
            print(f"WARNING {arg}: {w}", file=sys.stderr)
    me = a.me or guess_me(boards, stems)
    print("\n".join(report(boards, me, a.total, a.scale)))
    return 0


if __name__ == "__main__":
    sys.exit(main())
