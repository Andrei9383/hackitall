"""Card #122 (checks of #121): one real-engine match (arena/arena.py) and a per-house profile read from its files.

    python3 team/reports/gpt-bench/fidelity/match.py --seed 1 --ticks 200 \
        --opponents zoo:vanilla-gpt,vanilla-opus-v3,vanilla-gemini-v3
    lab submit 122 --run sim --cmd "python3 team/reports/gpt-bench/fidelity/match.py --seed {seed} --ticks 200 \
        --opponents zoo:vanilla-gpt,vanilla-opus-v3,vanilla-gemini-v3" --grid seed=1..16 --grid fid=llm200

Every argument goes to arena.py unchanged. The lab's grid parameters are removed from arena.py's environment (a
grid name that is not a match setting would become a flag of our bot, e.g. --fid). After the match it prints one
"FIDROW {json}" line per house: rank, score, stores, class, every action and refusal (by code), driver panics,
errors in the bot's stderr, the last phase it saw, bid timing (estimated ms before the deadline when each bid
reached the server = lead - rtt/2), stores won (price, zones, customers), posted prices / reservation price
(3 x average listed supplier price), contracts signed (duration, quantity, offer / listed price) and the final
rating of its stores (last zone-stats event). The rows are what fidelity.md aggregates. Stdlib only.
"""
from __future__ import annotations

import collections
import json
import os
import statistics
import subprocess
import sys
import time
from pathlib import Path

REPO = Path(__file__).resolve().parents[4]
K = 3.0  # demandElasticityK default: the reservation price is K x the average listed supplier price


def q(xs: list[float], p: float) -> float | None:
    if not xs:
        return None
    s = sorted(xs)
    return s[min(len(s) - 1, int(p / 100 * len(s)))]


def kind_of(house: str) -> str:
    head, _, tail = house.rpartition("-")
    return head if tail.isdigit() and head else house


def read_house(f: Path) -> dict:
    """Everything one house's live-driver JSONL log says about its game."""
    acts = collections.Counter()
    refused = collections.Counter()
    panics = 0
    phases = []
    bids = []  # (round, code, arrival ms before the deadline)
    signs = []  # (dur, qty, price, supplier)
    cancels_ok = 0
    prices = []  # (tick, store, price)
    max_dur = 0
    closed = {}  # store name -> (leader, high bid, outcome)
    zone_names = {}  # store name -> zones (auction rounds)
    pops = {}
    zone_members = {}  # zone name -> store names (zone-stats)
    final_rating = {}  # store name -> (owner, rating) from the last zone-stats event
    sup_prices = {}
    probe = None
    for line in f.read_text().splitlines():
        try:
            rec = json.loads(line)
        except json.JSONDecodeError:
            continue
        kind, name, data = rec.get("kind"), rec.get("name"), rec.get("data")
        if kind == "call" and isinstance(data, dict):
            ph = data.get("phase")
            if not phases or phases[-1] != ph:
                phases.append(ph)
            max_dur = max_dur or (data.get("maxDur") or 0)
            if ph == "PLAYING":
                for sid, p in (data.get("prices") or {}).items():
                    prices.append((data.get("tick", 0), sid, p))
        elif kind == "action" and isinstance(data, dict):
            a = data.get("Action") or {}
            acts[name] += 1
            ok = bool(data.get("OK"))
            code = "OK" if ok else (data.get("Code") or (data.get("Msg") or "")[:40] or "?")
            if not ok:
                refused[f"{name}:{code}"] += 1
            if name == "bid":
                tm = data.get("timing") or {}
                arr = None
                if tm.get("endsAtMs"):
                    arr = tm.get("leadMs", 0) - (tm.get("rttMs") or 0) / 2
                bids.append((a.get("Round"), code, arr))
            elif name == "sign" and ok:
                signs.append((a.get("Dur", 0), a.get("Qty", 0), a.get("Price", 0), a.get("Supplier")))
            elif name == "cancel" and ok:
                cancels_ok += 1
        elif kind == "driver" and name == "panic":
            panics += 1
        elif kind == "probe" and isinstance(data, dict):
            probe = data.get("Code") or ("OK" if data.get("OK") else "?")
        elif kind == "event" and isinstance(data, dict):
            if name == "auction":
                if data.get("zoneNames"):
                    zone_names[data.get("storeName")] = data["zoneNames"]
                if str(data.get("status", "")).upper() == "CLOSED":
                    closed[data.get("storeName")] = (data.get("currentLeader"), data.get("currentHighBid") or 0,
                                                     data.get("winOutcome"))
            elif name == "zone-stats":
                for z in data.get("zones") or []:
                    pops[z.get("zoneName")] = z.get("population", 0)
                    zone_members[z.get("zoneName")] = [s.get("storeName") for s in z.get("stores") or []]
                    for s in z.get("stores") or []:
                        final_rating[s.get("storeName")] = (s.get("ownerTeam"), s.get("rating"))
        elif kind == "rest" and name == "game/state" and isinstance(data, dict):
            for z in data.get("zones") or []:
                pops.setdefault(z.get("name"), z.get("population", 0))
        elif kind == "rest" and name == "suppliers" and isinstance(data, list):
            for s in data:
                if isinstance(s, dict) and s.get("pricePerUnit"):
                    sup_prices[s.get("id")] = s["pricePerUnit"]
    return {"acts": acts, "refused": refused, "panics": panics, "phases": phases, "bids": bids, "signs": signs,
            "cancels": cancels_ok, "prices": prices, "maxDur": max_dur, "closed": closed, "zone_names": zone_names,
            "pops": pops, "zone_members": zone_members, "final_rating": final_rating, "sup_prices": sup_prices,
            "probe": probe}


def main() -> int:
    out = Path(os.environ.get("LAB_OUTPUT_DIR") or REPO / "arena-out" / f"gptfid-{time.strftime('%Y%m%d-%H%M%S')}")
    match = out / "match"
    env = {k: v for k, v in os.environ.items() if not k.startswith("LAB_PARAM_") and k not in ("LAB_METRICS", "LAB_OUTPUT_DIR")}
    cmd = [sys.executable, str(REPO / "arena" / "arena.py"), *sys.argv[1:], "--out", str(match)]
    print("[gptfid] " + " ".join(cmd[1:]), flush=True)
    r = subprocess.run(cmd, env=env, stdout=subprocess.PIPE, stderr=subprocess.STDOUT, text=True)
    metrics: dict[str, float] = {}
    for line in r.stdout.splitlines():
        if line.startswith("LAB_METRIC "):
            k, _, v = line[11:].partition("=")
            try:
                metrics[k] = float(v)
            except ValueError:
                pass
        else:
            print(line)
    if r.returncode != 0:
        print(f"LAB_METRIC arena_exit={r.returncode}")
        return 1
    time.sleep(1)

    res = json.loads((match / "results.json").read_text())
    standings = {s["teamName"]: s for s in res["results"]["standings"]}
    logs = {h["name"]: read_house(f) for h in res["houses"] for f in sorted((match / "bots" / h["name"]).glob("*.jsonl"))[:1]}
    # The map as every house saw it (union over the logs): zones, populations, membership, supplier prices.
    pops, members, sup = {}, collections.defaultdict(set), {}
    for lg in logs.values():
        pops.update({k: v for k, v in lg["pops"].items() if k})
        for z, ss in lg["zone_members"].items():
            members[z].update(ss)
        for s, zs in lg["zone_names"].items():
            for z in zs:
                members[z].add(s)
        sup.update(lg["sup_prices"])
    zones_of = collections.defaultdict(list)
    for z, ss in members.items():
        for s in ss:
            zones_of[s].append(z)
    customers = {s: sum(pops.get(z, 0) / max(1, len(members[z])) for z in zs) for s, zs in zones_of.items()}
    reservation = K * statistics.mean(sup.values()) if sup else 0
    closed, final_rating = {}, {}
    for lg in logs.values():
        closed.update(lg["closed"])
        final_rating.update(lg["final_rating"])

    agg = collections.defaultdict(list)
    for h in res["houses"]:
        name, kind = h["name"], h["kind"]
        st = standings.get(name, {})
        lg = logs.get(name)
        blog = match / "bots" / f"{name}.log"
        text = blog.read_text(errors="replace") if blog.exists() else ""
        lines = [x for x in text.splitlines() if x.strip()]
        row = {"house": name, "kind": kind, "rank": st.get("rank"), "score": st.get("finalScore"),
               "cash": st.get("balance"), "revenue": st.get("totalRevenue"), "stores": st.get("ownedStores"),
               "errors": sum(1 for x in lines if "level=ERROR" in x or "panic" in x.lower()),
               "bye": bool(lines) and "msg=bye" in lines[-1],
               "last_log": lines[-1][:200] if lines else "", "reservation": round(reservation, 1)}
        wins = [(s, c[1]) for s, c in closed.items() if c[0] == name]
        row["wins"] = [{"store": s, "paid": p, "zones": len(zones_of.get(s, [])), "customers": round(customers.get(s, 0), 1)}
                       for s, p in wins]
        rt = [r for (o, r) in final_rating.values() if o == name and r is not None]
        row["rating"] = round(statistics.mean(rt), 3) if rt else None
        if lg:
            arr = [b[2] for b in lg["bids"] if b[2] is not None]
            okarr = [b[2] for b in lg["bids"] if b[2] is not None and b[1] == "OK"]
            codes = collections.Counter(b[1] for b in lg["bids"])
            pr = [p for (_, _, p) in lg["prices"]]
            rel = [p / reservation for p in pr if reservation and p > 0]
            durs = [s[0] for s in lg["signs"]]
            qtys = [s[1] for s in lg["signs"]]
            prem = [s[2] / sup[s[3]] for s in lg["signs"] if sup.get(s[3])]
            row.update({
                "acts": dict(lg["acts"]), "refused": dict(lg["refused"]), "panics": lg["panics"], "phases": lg["phases"],
                "probe": lg["probe"], "maxDur": lg["maxDur"],
                "bids": len(lg["bids"]), "bid_codes": dict(codes), "bid_rounds": len({b[0] for b in lg["bids"]}),
                "arr_p10": q(arr, 10), "arr_p50": q(arr, 50), "arr_p90": q(arr, 90), "arr_min": min(arr) if arr else None,
                "ok_arr_p50": q(okarr, 50),
                "price_ticks": len(pr), "price_zero": sum(1 for p in pr if p <= 0),
                "price_rel_mean": round(statistics.mean(rel), 3) if rel else None,
                "price_rel_p10": q(rel, 10), "price_rel_p50": q(rel, 50), "price_rel_p90": q(rel, 90),
                "price_over_res": round(sum(1 for x in rel if x >= 1) / len(rel), 3) if rel else None,
                "signs": len(durs), "dur_p50": q(durs, 50), "dur_max": max(durs) if durs else None,
                "dur_mean": round(statistics.mean(durs), 2) if durs else None,
                "qty_p50": q(qtys, 50), "qty_mean": round(statistics.mean(qtys), 2) if qtys else None,
                "offer_rel_mean": round(statistics.mean(prem), 3) if prem else None,
                "cancels": lg["cancels"],
            })
        print("FIDROW " + json.dumps(row, sort_keys=True), flush=True)
        agg[kind].append(row)

    for kind, rows in agg.items():
        tag = kind.replace("zoo-", "").replace("-", "_")
        metrics[f"{tag}_score"] = round(statistics.mean(r["score"] or 0 for r in rows))
        metrics[f"{tag}_rank"] = round(statistics.mean(r["rank"] or 99 for r in rows), 2)
        metrics[f"{tag}_dnq"] = sum(1 for r in rows if not r["stores"])
        metrics[f"{tag}_refused"] = sum(sum(r.get("refused", {}).values()) for r in rows)
        metrics[f"{tag}_panics"] = sum(r.get("panics", 0) for r in rows)
    for k, v in metrics.items():
        print(f"LAB_METRIC {k}={v:g}")
    if os.environ.get("LAB_METRICS"):
        Path(os.environ["LAB_METRICS"]).write_text(json.dumps(metrics))
    return 0


if __name__ == "__main__":
    sys.exit(main())
