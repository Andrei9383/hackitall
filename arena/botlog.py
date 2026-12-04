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
    return "\n".join(out)


def main() -> int:
    for p in sys.argv[1:]:
        print(summarize(Path(p)))
    return 0


if __name__ == "__main__":
    sys.exit(main())
