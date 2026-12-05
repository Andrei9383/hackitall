"""Auction statistics of a gauntlet A/B (card #79): total score, tails, contested rounds, snipe landing, drain.

    LEAGUE_BID_LOG=1 python3 arena/gauntlet.py --us spice@bot/params/x.json --baseline spice --out DIR ...
    python3 arena/auctionstats.py DIR [--us spice-1]

Reads the gauntlet's per-room JSONL (ROOM-T<t>.jsonl for --us, base-ROOM-T<t>.jsonl for --baseline), pairs the
two arms game by game (same seed, map and seating) and prints, per (T, room) and pooled over every room and T:

- total: (sum us - sum base) / sum base with a 95 % interval from the per-game paired differences (Student t);
  DNQ games per arm; tails: games where one arm scored below 75 % of the other arm in the same game; mean rank.
- contested rounds (needs the bid log, league --bid-log / $LEAGUE_BID_LOG): rounds where our house attempted a bid
  and at least one rival had a bid ACCEPTED in the last 1000 ms. Our win rate there and the mean price we paid
  on the contested rounds we won; mean price over all our wins.
- landing: median ms before the deadline of our attempts in the last 1.5 s; our ROUND_EXPIRED and BID_TOO_LOW
  refusals per game.
- drain (spice reports drain:<store> for each round it bid early to make a rival pay more): drain bids, rounds we
  won with the drain bid still standing (stuck) and what they cost, and the score change of the rivals that won a
  drained round (same house in the same game, us arm minus base arm).

Last, LAB_METRIC lines (names prefixed as_ so they never collide with the gauntlet's). Stdlib only.

    python3 arena/auctionstats.py --live DIR [--us us-1]

reads instead our bot's own event log from an arena.py / rehearse.py --out DIR (real engine) and prints our bid
results by code, the rounds we won and what we paid, and for each refusal or win how long before the deadline the
answer reached us (endsAtEpochMs - log time: at localhost that is the landing time; through a proxy add the
one-way delay back). Logs of card #97 drivers also carry each bid's round trip and how long before the deadline
it went out (server clock): the script prints round-trip percentiles, the late bids (sent <= 500 ms before the
deadline), their estimated landing margin (lead - (round trip - one-way)) and the decision rule for the snipe
lead (raise hiddenTargetMs by the margin missing to 25 ms, see bot/internal/live/bidstats.go). --all adds the
same over every house's log in DIR (an arena run logs every zoo bot too).
"""
from __future__ import annotations

import argparse
import json
import re
import sys
from collections import defaultdict
from pathlib import Path

T95 = {1: 12.706, 2: 4.303, 3: 3.182, 4: 2.776, 5: 2.571, 6: 2.447, 7: 2.365, 8: 2.306, 9: 2.262, 10: 2.228,
       12: 2.179, 15: 2.131, 20: 2.086, 25: 2.060, 30: 2.042, 40: 2.021, 60: 2.000, 120: 1.980}
CONTEST_MS = 1000
LAND_MS = 1500
TAIL = 0.75


def t95(df: int) -> float:
    return T95[max(k for k in T95 if k <= df)] if df <= 120 else 1.960


def load(path: Path) -> dict[int, dict]:
    out = {}
    with open(path) as f:
        for line in f:
            line = line.strip()
            if line:
                g = json.loads(line)
                out[g["game"]] = g
    return out


def house(g: dict, name: str) -> dict | None:
    for h in g["houses"]:
        if h["name"] == name:
            return h
    return None


def game_stats(g: dict, us: str) -> dict:
    """What one arm did in one game."""
    h = house(g, us) or {}
    s = {"score": h.get("score", 0), "rank": h.get("rank", 0),
         "dnq": h.get("stores", 0) == 0 or h.get("class") == "DNQ",
         "contested": 0, "contested_won": 0, "contested_paid": 0, "wins": 0, "paid": 0,
         "land": [], "expired": 0, "too_low": 0, "logged": False}
    rep = h.get("report") or {}
    s["drain_bids"] = rep.get("drain_bids", 0)
    s["drain_stuck"] = rep.get("drain_stuck", 0)
    s["drain_stuck_paid"] = rep.get("drain_stuck_paid", 0)
    s["drained_stores"] = {k[len("drain:"):] for k in rep if k.startswith("drain:")}
    for r in g.get("rounds", []):
        log = r.get("log") or []
        if log:
            s["logged"] = True
        won = r.get("winner") == us
        if won:
            s["wins"] += 1
            s["paid"] += r.get("price", 0)
        ours = [b for b in log if b["h"] == us]
        for b in ours:
            if b["left"] <= LAND_MS:
                s["land"].append(b["left"])
            if b.get("code") == "ROUND_EXPIRED":
                s["expired"] += 1
            elif b.get("code") == "BID_TOO_LOW":
                s["too_low"] += 1
        if ours and any(b["h"] != us and not b.get("code") and b["left"] <= CONTEST_MS for b in log):
            s["contested"] += 1
            if won:
                s["contested_won"] += 1
                s["contested_paid"] += r.get("price", 0)
    return s


def drained_rivals(g_us: dict, g_base: dict, us: str, stores: set[str]) -> list[tuple[int, int]]:
    """(rival score in us arm, in base arm) for each rival that won a round we drained."""
    out = []
    for r in g_us.get("rounds", []):
        w = r.get("winner")
        if r.get("store") in stores and w and w != us:
            a, b = house(g_us, w), house(g_base, w)
            if a and b:
                out.append((a["score"], b["score"]))
    return out


def total_ci(us: list[int], base: list[int]) -> tuple[float, float | None, float | None]:
    n = len(us)
    sb = sum(base)
    if n == 0 or sb == 0:
        return 0.0, None, None
    d = [a - b for a, b in zip(us, base)]
    m = sum(d) / n
    if n < 2:
        return m * n / sb, None, None
    sd = (sum((x - m) ** 2 for x in d) / (n - 1)) ** 0.5
    h = t95(n - 1) * sd / n ** 0.5 * n / sb
    return m * n / sb, m * n / sb - h, m * n / sb + h


def pct(x: float | None) -> str:
    return "n/a" if x is None else f"{100 * x:+.2f}%"


def median(xs: list[float]) -> float:
    if not xs:
        return 0.0
    c = sorted(xs)
    n = len(c)
    return c[n // 2] if n % 2 else (c[n // 2 - 1] + c[n // 2]) / 2


class Acc:
    def __init__(self):
        self.us, self.base = [], []
        self.a, self.b = defaultdict(float), defaultdict(float)
        self.land_a, self.land_b = [], []
        self.rivals = []
        self.logged = False

    def add(self, sa: dict, sb: dict, rivals: list[tuple[int, int]]):
        self.us.append(sa["score"])
        self.base.append(sb["score"])
        for acc, s in ((self.a, sa), (self.b, sb)):
            for k in ("rank", "contested", "contested_won", "contested_paid", "wins", "paid", "expired", "too_low",
                      "drain_bids", "drain_stuck", "drain_stuck_paid"):
                acc[k] += s[k]
            acc["dnq"] += 1 if s["dnq"] else 0
        self.a["tail"] += 1 if sa["score"] < TAIL * sb["score"] else 0
        self.b["tail"] += 1 if sb["score"] < TAIL * sa["score"] else 0
        self.land_a += sa["land"]
        self.land_b += sb["land"]
        self.rivals += rivals
        self.logged = self.logged or sa["logged"] or sb["logged"]

    def row(self) -> dict:
        n = len(self.us)
        mean, lo, hi = total_ci(self.us, self.base)
        a, b = self.a, self.b
        r = {"n": n, "us": sum(self.us) / max(1, n), "base": sum(self.base) / max(1, n), "total": mean, "lo": lo,
             "hi": hi, "dnq_us": int(a["dnq"]), "dnq_base": int(b["dnq"]), "tail_us": int(a["tail"]),
             "tail_base": int(b["tail"]), "rank_us": a["rank"] / max(1, n), "rank_base": b["rank"] / max(1, n)}
        for tag, x, land in (("us", a, self.land_a), ("base", b, self.land_b)):
            r[f"cwin_{tag}"] = x["contested_won"] / x["contested"] if x["contested"] else None
            r[f"cn_{tag}"] = int(x["contested"])
            r[f"cpaid_{tag}"] = x["contested_paid"] / x["contested_won"] if x["contested_won"] else None
            r[f"paid_{tag}"] = x["paid"] / x["wins"] if x["wins"] else None
            r[f"land_{tag}"] = median(land)
            r[f"expired_{tag}"] = x["expired"] / max(1, n)
            r[f"toolow_{tag}"] = x["too_low"] / max(1, n)
            r[f"drain_{tag}"] = x["drain_bids"] / max(1, n)
            r[f"stuck_{tag}"] = int(x["drain_stuck"])
            r[f"stuckpaid_{tag}"] = x["drain_stuck_paid"] / x["drain_stuck"] if x["drain_stuck"] else None
        if self.rivals:
            ra, rb = [x for x, _ in self.rivals], [y for _, y in self.rivals]
            r["rival_n"] = len(self.rivals)
            r["rival_d"], r["rival_lo"], r["rival_hi"] = total_ci(ra, rb)
        return r


def f0(x: float | None, fmt: str = "{:.0f}") -> str:
    return "n/a" if x is None else fmt.format(x)


def print_row(label: str, r: dict, logged: bool):
    ci = f"[{pct(r['lo'])}, {pct(r['hi'])}]" if r["lo"] is not None else "n/a"
    line = (f"{label:28s} {r['n']:4d} {r['us']:10,.0f} {r['base']:10,.0f} {pct(r['total']):>8s} {ci:>20s} "
            f"{r['dnq_us']:3d}/{r['dnq_base']:<3d} {r['tail_us']:3d}/{r['tail_base']:<3d} "
            f"{r['rank_us']:5.2f}/{r['rank_base']:<5.2f}")
    if logged:
        line += (f" {f0(r['cwin_us'], '{:.3f}')}/{f0(r['cwin_base'], '{:.3f}')} ({r['cn_us']}/{r['cn_base']})"
                 f" {f0(r['cpaid_us'])}/{f0(r['cpaid_base'])} {f0(r['paid_us'])}/{f0(r['paid_base'])}"
                 f" {r['land_us']:.0f}/{r['land_base']:.0f} {r['expired_us']:.2f}/{r['expired_base']:.2f}"
                 f" {r['toolow_us']:.2f}/{r['toolow_base']:.2f}")
    if r["drain_us"] or r["drain_base"]:
        line += (f" | drain {r['drain_us']:.2f}/g stuck {r['stuck_us']} paid {f0(r['stuckpaid_us'])}"
                 + (f" rivals n={r['rival_n']} {pct(r['rival_d'])} [{pct(r['rival_lo'])}, {pct(r['rival_hi'])}]"
                    if r.get("rival_n") else ""))
    print(line)


LATE_LEAD_MS = 500  # bids sent at most this long before the deadline are snipes (card #97)
GUARD_MS = 25       # landing margin the decision rule keeps (bot/internal/live/bidstats.go)


def pctl(xs: list[float], p: float) -> float:
    """Nearest-rank percentile (same as the driver's bidstats.go); 0 for none."""
    if not xs:
        return 0
    c = sorted(xs)
    k = max(0, min(len(c) - 1, -(-int(p * len(c)) // 100) - 1 if p else 0))
    return c[k]


def read_live_log(f: Path) -> dict:
    """One house's bids and closed rounds from its JSONL event log."""
    ends: dict[int, int] = {}
    closed: dict[int, tuple[str, int, str]] = {}
    last_open: dict[int, int] = {}  # round -> local time of the last OPEN event received
    bids = []
    for line in f.open():
        try:
            r = json.loads(line)
        except ValueError:
            continue
        if r.get("kind") == "event" and r.get("name") == "auction":
            a = r.get("data") or {}
            rid = a.get("roundId")
            if a.get("endsAtEpochMs"):
                ends[rid] = a["endsAtEpochMs"]
            if str(a.get("status", "")).upper() == "CLOSED":
                closed[rid] = (a.get("currentLeader") or "", a.get("currentHighBid") or 0, a.get("winOutcome") or "")
            elif rid is not None:
                last_open[rid] = r.get("t", 0)
        elif r.get("kind") == "action" and r.get("name") == "bid":
            x = r.get("data") or {}
            act = x.get("Action") or {}
            code = x.get("Code") or ("OK" if x.get("OK") else "?")
            tm = x.get("timing")  # card #97 drivers: send time, round trip, lead (server clock)
            bids.append({"t": r.get("t", 0), "round": act.get("Round"), "code": code,
                         "rtt": tm.get("rttMs") if tm else None,
                         "lead": tm.get("leadMs") if tm and tm.get("endsAtMs") else None,
                         "left": tm.get("leftMs") if tm and tm.get("endsAtMs") else None})
    for b in bids:  # older logs: no timing; answer ms before the deadline from the log time (localhost only)
        if b["left"] is None and b["round"] in ends:
            b["left_log"] = ends[b["round"]] - b["t"]
    # The last broadcast of each closed round: how long before the deadline it reached us (local clock; at
    # localhost ~ the server's open delay d: a rival this fast could still answer a bid shown in it).
    lastcast = [ends[rid] - t for rid, t in last_open.items() if rid in closed and rid in ends and 0 <= ends[rid] - t <= 2000]
    return {"ends": ends, "closed": closed, "bids": bids, "lastcast": lastcast}


def bid_summary(bids: list[dict]) -> dict:
    """Round trips, late (snipe) bids, landing margin and the decision rule (bidstats.go summarizeBids)."""
    rtt = [b["rtt"] for b in bids if b["rtt"] is not None]
    s = {"bids": len(bids), "timed": len(rtt), "rtt_p50": pctl(rtt, 50), "rtt_p95": pctl(rtt, 95),
         "rtt_max": max(rtt) if rtt else 0, "one_way": pctl(rtt, 10) // 2,
         "expired": sum(1 for b in bids if b["code"] == "ROUND_EXPIRED"),
         "too_low": sum(1 for b in bids if b["code"] == "BID_TOO_LOW")}
    late = [b for b in bids if b["rtt"] is not None and b["lead"] is not None and -LATE_LEAD_MS <= b["lead"] <= LATE_LEAD_MS]
    lr = [b["rtt"] for b in late]
    margins = [b["lead"] - (b["rtt"] - s["one_way"]) for b in late]
    s.update({"late": len(late), "late_p50": pctl(lr, 50), "late_p95": pctl(lr, 95), "late_max": max(lr) if lr else 0,
              "lead_p50": pctl([b["lead"] for b in late], 50), "margin_p5": pctl(margins, 5),
              "min_left": min((b["left"] for b in late), default=0),
              "late_expired": sum(1 for b in late if b["code"] == "ROUND_EXPIRED")})
    need = GUARD_MS - s["margin_p5"] if late else 0
    s["shift"] = -(-need // 5) * 5 if need > 0 else 0
    return s


def print_bid_summary(label: str, s: dict) -> None:
    print(f"  {label}: {s['bids']} bids ({s['timed']} timed), rtt p50 {s['rtt_p50']} p95 {s['rtt_p95']} max {s['rtt_max']} ms,"
          f" one-way ~{s['one_way']} ms; late (sent <= {LATE_LEAD_MS} ms before the deadline) {s['late']}: rtt p50"
          f" {s['late_p50']} p95 {s['late_p95']} max {s['late_max']}, lead p50 {s['lead_p50']}, landing margin p5"
          f" {s['margin_p5']}, least time left at the answer {s['min_left']}; ROUND_EXPIRED {s['expired']}"
          f" (late {s['late_expired']}), BID_TOO_LOW {s['too_low']}")


def live_files(d: Path, us: str) -> list[Path]:
    """Our house's logs (us), or every house's (us = '*', e.g. the zoo bots of an arena run)."""
    if us == "*":
        return sorted(p for p in d.rglob("*.jsonl"))
    return sorted(p for p in d.rglob("*.jsonl") if p.name.endswith(f"_{us}.jsonl"))


def live_stats(d: Path, us: str, all_houses: bool = False) -> int:
    """Real-engine bid results of our house from its JSONL event log (card #79), bid timing (card #97)."""
    files = live_files(d, us)
    if not files:
        print(f"auctionstats: no *_{us}.jsonl under {d}", file=sys.stderr)
        return 1
    codes: dict[str, int] = defaultdict(int)
    late: dict[str, list[int]] = defaultdict(list)  # code -> ms before the deadline the answer arrived (last 1.5 s)
    wins, paid, rounds = 0, 0, 0
    ours = []
    for f in files:
        lg = read_live_log(f)
        rounds += len(lg["closed"])
        for rid, (leader, high, outcome) in lg["closed"].items():
            if leader == us and outcome == "HIGH_BIDDER":
                wins, paid = wins + 1, paid + high
        for b in lg["bids"]:
            codes[b["code"]] += 1
            left = b["left"] if b["left"] is not None else b.get("left_log")
            if left is not None and 0 <= left <= 1500:
                late[b["code"]].append(left)
        ours += lg["bids"]
    print(f"live {d}: {len(files)} log(s), {rounds} closed rounds, won {wins} (paid {paid})")
    for code, n in sorted(codes.items()):
        xs = late.get(code, [])
        print(f"  {code:16s} {n:4d}   in the last 1.5 s: {len(xs):3d}, answer ms before deadline median {median(xs):.0f}"
              f" min {min(xs) if xs else 0}" if xs else f"  {code:16s} {n:4d}")
    s = bid_summary(ours)
    print_bid_summary(us, s)
    print(f"  decision rule: raise hiddenTargetMs by {s['shift']} ms" if s["shift"] else
          "  decision rule: keep hiddenTargetMs (late bids land with margin)" if s["late"] else
          "  decision rule: no timed late bids in the log")
    for code in ("OK", "BID_TOO_LOW", "ROUND_EXPIRED", "ROUND_CLOSED"):
        print(f"LAB_METRIC as_live_{code.lower()}={codes.get(code, 0)}")
    print(f"LAB_METRIC as_live_wins={wins}")
    for k in ("rtt_p50", "rtt_p95", "late", "late_p95", "margin_p5", "shift"):
        print(f"LAB_METRIC as_live_{k}={s[k]}")
    if all_houses:
        every = []
        for f in live_files(d, "*"):
            every += read_live_log(f)["bids"]
        a = bid_summary(every)
        print_bid_summary("every house", a)
        for k in ("rtt_p50", "rtt_p95", "late", "late_p95", "late_max", "margin_p5", "expired", "late_expired"):
            print(f"LAB_METRIC as_all_{k}={a[k]}")
    return 0


def main(argv: list[str] | None = None) -> int:
    ap = argparse.ArgumentParser(description=__doc__.split("\n")[0])
    ap.add_argument("dir")
    ap.add_argument("--us", default="", help="our house name (default spice-1, with --live us-1)")
    ap.add_argument("--live", action="store_true", help="DIR is an arena.py / rehearse.py --out: our bot's own log")
    ap.add_argument("--all", action="store_true", help="with --live: also the bid timing of every house's log")
    a = ap.parse_args(argv)
    d = Path(a.dir)
    if a.live:
        return live_stats(d, a.us or "us-1", a.all)
    a.us = a.us or "spice-1"
    cells: dict[tuple[int, str], Acc] = {}
    pooled, per_t = Acc(), defaultdict(Acc)
    for p in sorted(d.glob("*-T*.jsonl")):
        if p.name.startswith("base-"):
            continue
        m = re.match(r"(.+)-T(\d+)\.jsonl$", p.name)
        bp = d / f"base-{p.name}"
        if not m or not bp.exists():
            continue
        room, t = m.group(1), int(m.group(2))
        ga, gb = load(p), load(bp)
        acc = Acc()
        for k in sorted(ga.keys() & gb.keys()):
            sa, sb = game_stats(ga[k], a.us), game_stats(gb[k], a.us)
            riv = drained_rivals(ga[k], gb[k], a.us, sa["drained_stores"])
            for x in (acc, pooled, per_t[t]):
                x.add(sa, sb, riv)
        cells[(t, room)] = acc
    if not cells:
        print(f"auctionstats: no paired ROOM-T*.jsonl / base-ROOM-T*.jsonl in {d}", file=sys.stderr)
        return 1
    logged = pooled.logged
    hdr = (f"{'cell':28s} {'n':>4s} {'us':>10s} {'base':>10s} {'total':>8s} {'95% interval':>20s} {'dnq':>7s} "
           f"{'tail':>7s} {'rank':>11s}")
    if logged:
        hdr += " cwin us/base (n) cpaid us/base paid us/base land_ms us/base expired/g toolow/g"
    print(hdr)
    for (t, room), acc in sorted(cells.items()):
        print_row(f"T={t} {room}", acc.row(), logged)
    for t, acc in sorted(per_t.items()):
        print_row(f"T={t} pooled", acc.row(), logged)
    r = pooled.row()
    print_row("ALL pooled", r, logged)
    print()
    out = {"as_total": r["total"], "as_total_lo": r["lo"], "as_total_hi": r["hi"], "as_dnq_us": r["dnq_us"],
           "as_dnq_base": r["dnq_base"], "as_tail_us": r["tail_us"], "as_tail_base": r["tail_base"],
           "as_rank_us": r["rank_us"], "as_rank_base": r["rank_base"]}
    if logged:
        out.update({"as_cwin_us": r["cwin_us"], "as_cwin_base": r["cwin_base"], "as_cpaid_us": r["cpaid_us"],
                    "as_cpaid_base": r["cpaid_base"], "as_land_us": r["land_us"], "as_land_base": r["land_base"],
                    "as_expired_us": r["expired_us"], "as_expired_base": r["expired_base"]})
    if r["drain_us"]:
        out.update({"as_drain_per_game": r["drain_us"], "as_drain_stuck": r["stuck_us"],
                    "as_drain_stuck_paid": r["stuckpaid_us"], "as_drain_rival": r.get("rival_d")})
    for k, v in out.items():
        if v is None:
            continue
        print(f"LAB_METRIC {k}={v:.4f}" if isinstance(v, float) else f"LAB_METRIC {k}={v}")
    return 0


if __name__ == "__main__":
    sys.exit(main())
