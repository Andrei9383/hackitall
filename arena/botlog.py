"""Summarize a live-driver JSONL log (bot/internal/live/log.go): what our bot did and what it cost.

    python3 arena/botlog.py arena-out/<time>/bots/us-1/*.jsonl

arena.py prints this for every house of ours at the end of a match, so a lab run's log tells where the money
went even though the run's files cannot be fetched.
"""
from __future__ import annotations

import collections
import json
import sys
from pathlib import Path

KINDS = ["Bid", "SetPrice", "Sign", "Cancel"]


def summarize(path: Path) -> str:
    acts = collections.Counter()
    refused = collections.Counter()
    bids_ok, sign_cost, sign_units, cancels = [], 0, 0, 0
    signs_by_tick = collections.Counter()
    prices_by_tick: dict[int, dict] = {}
    balances: list[tuple[int, int]] = []
    tick = 0
    first_sign_tick = None
    wins = []
    ends: dict[int, int] = {}  # round id -> deadline (server epoch ms)
    bid_timing = collections.Counter()  # (result, ms-before-deadline bucket) for every bid result
    for line in path.read_text().splitlines():
        try:
            rec = json.loads(line)
        except json.JSONDecodeError:
            continue
        kind, name, data = rec.get("kind"), rec.get("name"), rec.get("data") or {}
        if kind == "call":
            tick = data.get("tick", tick)
            if data.get("phase") == "PLAYING":
                balances.append((tick, data.get("balance", 0)))
                prices_by_tick[tick] = data.get("prices") or {}
        elif kind == "action":
            a = data.get("Action") or {}
            acts[name] += 1
            if name == "bid" and a.get("Round") in ends:
                left = ends[a["Round"]] - rec.get("t", 0)
                bucket = "<0" if left < 0 else "0-250" if left < 250 else "250-500" if left < 500 else "500-1000" if left < 1000 else ">1000"
                bid_timing[(data.get("Code") or "OK") if not data.get("OK") else "OK", bucket] += 1
            if not data.get("OK"):
                refused[f"{name}:{data.get('Code') or data.get('Msg', '')[:40]}"] += 1
                continue
            if name == "bid":
                bids_ok.append(a.get("Amount", 0))
            elif name == "sign":
                sign_cost += a.get("Price", 0) * a.get("Qty", 0) * a.get("Dur", 0)
                sign_units += a.get("Qty", 0) * a.get("Dur", 0)
                signs_by_tick[tick] += 1
                if first_sign_tick is None:
                    first_sign_tick = tick
            elif name == "cancel":
                cancels += 1
        if kind == "event" and name == "auction" and isinstance(data, dict) and data.get("roundId") and data.get("endsAtEpochMs"):
            ends[data["roundId"]] = data["endsAtEpochMs"]
        if kind == "event" and name == "auction" and isinstance(data, dict) and data.get("status") == "CLOSED":
            wins.append((data.get("storeName"), data.get("currentLeader"), data.get("currentHighBid"), data.get("winOutcome")))
    out = [f"{path.name}: actions {dict(acts)}"]
    if refused:
        out.append("  refused: " + ", ".join(f"{k} x{v}" for k, v in refused.most_common(8)))
    out.append(f"  accepted bids: {len(bids_ok)} (max {max(bids_ok) if bids_ok else 0})")
    if bid_timing:
        out.append("  bid results by ms before deadline (at result): " +
                   ", ".join(f"{r}@{b}:{n}" for (r, b), n in sorted(bid_timing.items())))
    out.append(f"  contracts signed: cost {sign_cost}, units {sign_units} (avg {sign_cost / max(1, sign_units):.1f}/unit), "
               f"first at tick {first_sign_tick}, cancels {cancels}")
    if balances:
        pts = balances[:: max(1, len(balances) // 10)] + [balances[-1]]
        out.append("  balance by tick: " + " ".join(f"{t}:{b}" for t, b in pts))
    if prices_by_tick:
        ks = sorted(prices_by_tick)
        pts = ks[:: max(1, len(ks) // 8)] + [ks[-1]]
        out.append("  prices by tick: " + " ".join(f"{t}:{list(prices_by_tick[t].values())}" for t in pts))
    out.append(tick0_line(path))
    return "\n".join(out)


PROBE_DUR = 1_000_000  # the live driver's duration probe asks for 10^9 ticks (refused, costs nothing)


def tick0(path: Path) -> dict:
    """The start of PLAYING as one house's log saw it (card #104), local ms after the last round's CLOSED event:
    the tick-0 strategy call (call), the first accepted Sign's answer (sign), the first tick event (tick1); and
    the engine's truth from the first contracts event: live contracts submitted at tick 0 (endTick - duration
    == 0; the duration probe is never accepted and a cancelled penalty probe is not live). hit = any.
    Keys are None when the log does not show the moment (e.g. a restart in PLAYING)."""
    close = call = sign = tick1 = None
    signs_before = 0
    hit_n = hit_qty = None
    fast = None
    book_bal = server_bal = call_bal = call_dur = None
    for line in path.read_text().splitlines():
        try:
            rec = json.loads(line)
        except json.JSONDecodeError:
            continue
        kind, name, data, t = rec.get("kind"), rec.get("name"), rec.get("data") or {}, rec.get("t", 0)
        if kind == "event" and name == "auction" and isinstance(data, dict) and data.get("status") == "CLOSED" and tick1 is None:
            close = t
        elif kind == "driver" and name in ("tick0-fast", "tick0-fast-fallback") and fast is None:
            fast = name == "tick0-fast"
            book_bal = data.get("balance") if fast else None
        elif kind == "driver" and name == "tick0-refresh" and server_bal is None:
            server_bal = data.get("server")
        elif kind == "call" and call is None and data.get("phase") == "PLAYING" and data.get("tick") == 0:
            call, call_bal, call_dur = t, data.get("balance"), data.get("maxDur")
        elif kind == "action" and name == "sign" and data.get("OK") and sign is None:
            if (data.get("Action") or {}).get("Dur", 0) < PROBE_DUR:
                sign = t
        elif kind == "event" and name == "tick" and isinstance(data, dict) and (data.get("tick") or 0) >= 1 and tick1 is None:
            tick1 = t
        elif kind == "event" and name == "contracts" and isinstance(data, dict) and tick1 is not None and hit_n is None:
            cs = [c for c in data.get("contracts") or [] if c.get("endTick", -1) - c.get("durationTicks", 0) == 0]
            hit_n, hit_qty = len(cs), sum(c.get("quantityPerTick", 0) for c in cs)
        if kind == "action" and name == "sign" and data.get("OK") and tick1 is None:
            signs_before += 1
    rel = lambda x: None if x is None or close is None else x - close  # noqa: E731
    return {"close_to_call": rel(call), "close_to_sign": rel(sign), "close_to_tick1": rel(tick1),
            "signs_before_tick1": signs_before, "tick0_contracts": hit_n, "tick0_qty": hit_qty,
            "hit": None if hit_n is None else hit_n > 0, "fast": fast,
            "call_balance": call_bal, "call_maxdur": call_dur, "book_balance": book_bal, "server_balance": server_bal}


def tick0_line(path: Path) -> str:
    k = tick0(path)
    path_kind = {True: "fast", False: "fast->classic", None: "classic"}[k["fast"]]
    return (f"  tick 0 ({path_kind}): ms after the last CLOSED event: call {k['close_to_call']}, first sign answer "
            f"{k['close_to_sign']}, tick 1 {k['close_to_tick1']}; signs answered before tick 1: {k['signs_before_tick1']}; "
            f"engine tick-0 contracts: {k['tick0_contracts']} ({k['tick0_qty']} units/tick) -> "
            f"{'HIT' if k['hit'] else 'miss' if k['hit'] is not None else '?'}; tick-0 call balance {k['call_balance']} "
            f"maxDur {k['call_maxdur']}" + ("" if k["fast"] is not True else
                                           f"; opening-book balance {k['book_balance']}, server read {k['server_balance']}"))


def _kind(house: str) -> str:
    """us-3 -> us, zoo-vanilla-opus-v2-12 -> zoo-vanilla-opus-v2."""
    head, _, tail = house.rpartition("-")
    return head if tail.isdigit() and head else house


def rounds(bots: Path) -> str:
    """Every auction round of a match, merged from every house's log (each log holds its own bids and results):
    per round the bids in send order (house, amount, ms left before the deadline when the result came back,
    result code) and the close (leader, high bid, outcome); then per house kind its bid results by time left.

        python3 arena/botlog.py --rounds arena-out/<time>/bots
    """
    info: dict[int, dict] = {}  # round id -> store, zones, end, close
    bids: dict[int, list] = collections.defaultdict(list)
    first_call: dict[str, dict] = {}
    by_kind = collections.Counter()
    letters: dict[str, str] = {}
    round_ms = 0
    first_seen: dict[tuple, int] = {}  # (house, round) -> ms after the round's start of its first event
    phase = collections.Counter()  # later OPEN events: ms after the start, mod the 250 ms poll (10 ms buckets)
    for f in sorted(bots.glob("*/*.jsonl")):
        house = f.parent.name
        k = _kind(house)
        letters.setdefault(k, "abcdefghijklmnopqrstuvwxyz"[len(letters) % 26])
        short = letters[k] + house.rsplit("-", 1)[-1]
        for line in f.read_text().splitlines():
            try:
                rec = json.loads(line)
            except json.JSONDecodeError:
                continue
            kind, name, data = rec.get("kind"), rec.get("name"), rec.get("data") or {}
            if kind == "rest" and name == "game/state" and isinstance(data, dict) and data.get("auctionSettings"):
                round_ms = round_ms or 1000 * (data["auctionSettings"].get("roundDurationSeconds") or 0)
            if kind == "event" and name == "auction" and isinstance(data, dict) and data.get("roundId"):
                if round_ms and data.get("endsAtEpochMs") and data.get("status") == "OPEN":
                    after = rec.get("t", 0) - (data["endsAtEpochMs"] - round_ms)
                    key = (house, data["roundId"])
                    if key not in first_seen:
                        first_seen[key] = after
                    else:
                        phase[(after % 250) // 10 * 10] += 1
                r = info.setdefault(data["roundId"], {})
                r["store"] = data.get("storeName")
                if data.get("zoneNames"):
                    r["zones"] = len(data["zoneNames"])
                if data.get("endsAtEpochMs"):
                    r["end"] = data["endsAtEpochMs"]
                if data.get("status") == "CLOSED":
                    r["close"] = (data.get("currentLeader"), data.get("currentHighBid"), data.get("winOutcome"))
            elif kind == "call" and data.get("phase") == "AUCTION" and house not in first_call:
                first_call[house] = data
            elif kind == "action" and name == "bid":
                a = data.get("Action") or {}
                code = "OK" if data.get("OK") else (data.get("Code") or "?")
                bids[a.get("Round", 0)].append((rec.get("t", 0), short, k, a.get("Amount", 0), code))
    out = ["auction rounds (bid: house amount@ms-left-at-result code; " +
           ", ".join(f"{v}=<{k}>" for k, v in letters.items()) + ")"]
    for rid in sorted(set(info) | set(bids)):
        r = info.get(rid, {})
        end = r.get("end", 0)
        bl = sorted(bids.get(rid, []))
        leader, high, outcome = r.get("close", (None, 0, "?"))
        parts = []
        for t, short, k, amt, code in bl:
            left = end - t if end else 0
            parts.append(f"{short} {amt}@{left}" + ("" if code == "OK" else " " + code.replace("BID_", "")))
            bucket = "<0" if left < 0 else "0-250" if left < 250 else "250-500" if left < 500 else "500-1000" if left < 1000 else ">1000"
            by_kind[(k, code, bucket)] += 1
        out.append(f"  r{rid} {r.get('store')} z{r.get('zones')}: -> {leader} {high} {outcome} | " + ", ".join(parts))
    out.append("bid results by kind, code, ms left: " + ", ".join(f"{k}:{c}@{b}={n}" for (k, c, b), n in sorted(by_kind.items())))
    if first_seen:
        fs = sorted(first_seen.values())
        out.append(f"first OPEN event of a round, ms after its start (= deadline - round): min {fs[0]} median {fs[len(fs) // 2]} "
                   f"max {fs[-1]}")
    if phase:
        out.append("later OPEN events, ms after the round start mod 250: " +
                   " ".join(f"{k}:{v}" for k, v in sorted(phase.items())))
    seen = set()
    for house, d in sorted(first_call.items()):
        k = _kind(house)
        if k in seen:
            continue
        seen.add(k)
        out.append(f"first AUCTION call of {house}: balance {d.get('balance')} maxDur {d.get('maxDur')} now {d.get('now')}")
    return "\n".join(out)


def main() -> int:
    if sys.argv[1:2] == ["--rounds"]:
        for p in sys.argv[2:]:
            print(rounds(Path(p)))
        return 0
    for p in sys.argv[1:]:
        print(summarize(Path(p)))
    return 0


if __name__ == "__main__":
    sys.exit(main())
