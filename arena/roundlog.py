"""After a real round: our bot's live log -> a room model for the tuner + a one-page summary for humans.

    python3 arena/roundlog.py logs/                                   every *.jsonl of the round (restarts included)
    python3 arena/roundlog.py logs/ --standings leaderboard.json --out bot/rooms/r1
    cd bot && go run ./cmd/tune --room rooms/r1/room.json --generations 6 --pop 12 --episodes 32

Input: the JSONL event log the live driver writes (bot --log-dir; bot/internal/live/log.go: every SSE event,
every action and its result, REST snapshots), one file per process start, merged in time order. Optionally the
final standings: GET /leaderboard saved as JSON, or an arena/rehearsal results.json.

Output (in --out, default round-<game>/):
  room.json    a tune Room (bot/cmd/tune/main.go): the opponents' mix (rivals classified by what the log shows
               of them), the game settings we saw or calibrated, the map, the house count and the game length
  map.json     the round's map as core.MapDef (stores + shelves, zones + populations + membership, drills)
  summary.txt  the same text as printed: settings, calibration, auction (price paid per store, when bids came,
               who overbids), zone price levels, drill contention, the top rivals' revenue curves

What a player's log can and cannot show (rivals' prices are hidden unless the game makes them public):
  - demandPerCustomer and k: fitted on our own sales in ticks we did not sell out (sales = willing demand);
    k needs ticks at different prices, else it stays 3 (the default) and only demandPerCustomer is fitted;
    a value goes into room.json only when the fit has enough samples and is plausible.
  - zone price levels: read from /game/state when prices are public, else inferred from our rating changes
    (rating moves by 0.05 x (zone average - our price) / zone average, plus the fulfillment term).
  - rival archetypes: from auction behaviour only (bid timing, jumps, price paid); everything we cannot tell
    apart is split between the vanilla strategies (what most teams run).
"""
from __future__ import annotations

import argparse
import collections
import json
import math
import statistics
import sys
from pathlib import Path

REPO = Path(__file__).resolve().parent.parent
DEF_DPC, DEF_K, DEF_TARGET, DEF_REWARD, DEF_SCALE = 1.5, 3.0, 0.8, 0.02, 0.05
VANILLA = ["vanilla-opus-v2", "vanilla-gemini-v2"]


# ---------------------------------------------------------------- reading

def load(paths: list[str]) -> list[dict]:
    files: list[Path] = []
    for p in map(Path, paths):
        files += sorted(p.glob("*.jsonl")) if p.is_dir() else [p]
    recs = []
    for f in files:
        for line in f.read_text().splitlines():
            try:
                r = json.loads(line)
            except json.JSONDecodeError:
                continue  # a kill -9 can cut the last line
            if isinstance(r, dict):
                r["_file"] = f.name
                recs.append(r)
    recs.sort(key=lambda r: r.get("t", 0))
    if not recs:
        raise SystemExit(f"no log records in {paths}")
    return recs


def load_standings(path: str | None) -> list[dict]:
    """[{teamName, score, revenue, stores, cls}] from /leaderboard JSON or an arena results.json."""
    if not path:
        return []
    d = json.loads(Path(path).read_text())
    if isinstance(d, dict):
        d = (d.get("results") or d).get("standings") or d.get("leaderboard") or []
    out = []
    for e in d:
        out.append({"teamName": e.get("teamName"), "score": e.get("finalScore", e.get("score")),
                    "revenue": e.get("totalRevenue"), "stores": e.get("ownedStores"),
                    "cls": e.get("classificationStatus") or e.get("classification")})
    return out


class Round:
    """Everything the log says, indexed."""

    def __init__(self, recs: list[dict], me: str | None):
        self.recs = recs
        self.game = ""
        self.state: dict | None = None          # last /game/state
        self.states: list[tuple[int, dict]] = []
        self.suppliers: list[dict] = []
        self.sup_by_tick: dict[int, list[dict]] = {}
        self.map_data = None
        self.tick_t: dict[int, int] = {}         # PLAYING tick -> local ms of its tick event
        self.final_tick = None
        self.boards: dict[int, list[dict]] = {}  # tick -> leaderboard
        self.market: dict[int, dict[int, dict]] = collections.defaultdict(dict)   # tick -> store -> state
        self.zstats: dict[int, list[dict]] = {}
        self.contracts: dict[int, dict] = {}     # contract id -> last seen state
        self.cancel_t: dict[int, int] = {}
        self.rounds: dict[int, dict] = {}        # auction round -> {store, zones, shelf, ends, events[], closed}
        self.bids: list[dict] = []               # our bid actions
        self.prices: dict[int, list[tuple[int, int]]] = collections.defaultdict(list)  # store -> [(t, price)]
        self.signs: list[dict] = []
        self.probe_limit = None
        self.offsets: list[int] = []
        self.max_open = 0
        tick = None
        open_rounds: set[int] = set()
        for r in recs:
            kind, name, d, t = r.get("kind"), r.get("name"), r.get("data"), r.get("t", 0)
            if kind == "rest" and name == "game/state" and isinstance(d, dict):
                self.state = d
                self.states.append((t, d))
                self.game = d.get("gameName") or self.game
            elif kind == "rest" and name == "suppliers" and isinstance(d, list):
                self.suppliers = d
                if tick is not None:
                    self.sup_by_tick[tick] = d
            elif kind == "rest" and name == "game/map" and isinstance(d, dict) and d.get("data"):
                self.map_data = d["data"]
            elif kind == "probe" and isinstance(d, dict) and d.get("Limit"):
                self.probe_limit = d["Limit"]
            elif kind == "call" and isinstance(d, dict) and d.get("now"):
                self.offsets.append(d["now"] - t)
            elif kind == "action" and isinstance(d, dict):
                a = d.get("Action") or {}
                if name == "bid":
                    self.bids.append({"t": t, "round": a.get("Round"), "amount": a.get("Amount"), "ok": d.get("OK"),
                                      "code": d.get("Code")})
                elif name == "price" and d.get("OK"):
                    self.prices[a.get("Store")].append((t, a.get("Price", 0)))
                elif name == "sign" and a.get("Tag") != "probe":
                    self.signs.append({"t": t, "tick": tick, "ok": d.get("OK"), "code": d.get("Code"), **a})
                elif name == "cancel" and d.get("OK"):
                    self.cancel_t.setdefault(a.get("Contract"), t)
                if name == "sign" and d.get("Code") == "DURATION_LIMIT" and d.get("Limit"):
                    self.probe_limit = self.probe_limit or d["Limit"]
            elif kind == "event" and isinstance(d, dict):
                if name == "tick":
                    if d.get("phase") == "PLAYING":
                        tick = d.get("tick")
                        self.tick_t.setdefault(tick, t)
                    elif d.get("phase") == "FINISHED":
                        self.final_tick = d.get("tick")
                    if d.get("leaderboard") and d.get("phase") in ("PLAYING", "FINISHED"):
                        self.boards[d.get("tick")] = d["leaderboard"]
                elif name == "market" and tick is not None:
                    for s in d.get("stores") or []:
                        self.market[tick][s.get("storeId")] = s
                elif name == "zone-stats" and tick is not None:
                    self.zstats[tick] = d.get("zones") or []
                elif name == "contracts":
                    for c in d.get("contracts") or []:
                        self.contracts[c.get("contractId")] = c
                    for cid in d.get("cancelled") or []:
                        self.cancel_t.setdefault(cid, t)
                elif name == "auction":
                    rid = d.get("roundId")
                    rd = self.rounds.setdefault(rid, {"store": d.get("storeName"), "zones": d.get("zoneNames") or [],
                                                      "shelf": d.get("shelfCapacity"), "ends": d.get("endsAtEpochMs"),
                                                      "events": [], "closed": None, "first_t": t})
                    rd["ends"] = d.get("endsAtEpochMs") or rd["ends"]
                    ev = rd["events"]
                    if not ev or ev[-1]["bid"] != d.get("currentHighBid") or ev[-1]["leader"] != d.get("currentLeader"):
                        ev.append({"t": t, "bid": d.get("currentHighBid") or 0, "leader": d.get("currentLeader")})
                    if d.get("status") == "OPEN":
                        open_rounds.add(rid)
                    else:
                        open_rounds.discard(rid)
                        rd["closed"] = {"winner": d.get("currentLeader"), "price": d.get("currentHighBid") or 0,
                                        "outcome": d.get("winOutcome")}
                    self.max_open = max(self.max_open, len(open_rounds))
        self.offset = int(statistics.median(self.offsets)) if self.offsets else 0
        self.me = me or self._guess_me(recs)
        if self.final_tick is None and self.tick_t:
            self.final_tick = max(self.tick_t)

    def _guess_me(self, recs: list[dict]) -> str:
        """Our team: owner of the stores we priced, else the leader right after our accepted bids, else the
        file name (<time>_<game>_<team>.jsonl)."""
        votes = collections.Counter()
        if self.state:
            owner = {s.get("id"): s.get("owner") for s in self.state.get("stores") or []}
            for sid in self.prices:
                if owner.get(sid):
                    votes[owner[sid]] += 3
        for b in self.bids:
            if b["ok"] and b["round"] in self.rounds:
                after = [e for e in self.rounds[b["round"]]["events"] if e["t"] >= b["t"]]
                if after and after[0]["leader"]:
                    votes[after[0]["leader"]] += 1
        if votes:
            return votes.most_common(1)[0][0]
        return Path(recs[0]["_file"]).stem.rsplit("_", 1)[-1]

    def server_ms(self, local_ms: int) -> int:
        return local_ms + self.offset


# ---------------------------------------------------------------- analysis

def build_map(R: Round) -> dict:
    st = R.state or {}
    shelf = {rd["store"]: rd["shelf"] for rd in R.rounds.values() if rd.get("shelf")}
    members: dict[str, set] = collections.defaultdict(set)
    for rd in R.rounds.values():
        for z in rd["zones"]:
            members[z].add(rd["store"])
    for zones in R.zstats.values():
        for z in zones:
            for s in z.get("stores") or []:
                members[z.get("zoneName")].add(s.get("storeName"))
    for s in (R.map_data or {}).get("stores") or []:
        shelf.setdefault(s.get("name"), s.get("shelfCapacity"))
        for z in s.get("zones") or []:
            members[z].add(s.get("name"))
    for ms in R.market.values():
        for s in ms.values():
            shelf.setdefault(s.get("storeName"), s.get("shelfCapacity"))
    stores = [{"name": s["name"], "shelfCapacity": shelf.get(s["name"]) or 0} for s in st.get("stores") or []]
    known = [x["shelfCapacity"] for x in stores if x["shelfCapacity"]]
    fill = int(statistics.median(known)) if known else 300
    for x in stores:
        x["shelfCapacity"] = x["shelfCapacity"] or fill
    zones = [{"name": z["name"], "population": z.get("population", 0), "stores": sorted(members.get(z["name"], []))}
             for z in st.get("zones") or []]
    sups = [{"name": s.get("name"), "pricePerUnit": s.get("pricePerUnit"), "capacityPerTick": s.get("capacityPerTick")}
            for s in R.suppliers]
    return {"name": R.game or "observed", "stores": stores, "zones": zones, "suppliers": sups}


def game_length(R: Round) -> tuple[int | None, str]:
    if R.final_tick and any(e for e in R.recs if e.get("kind") == "event" and e.get("name") == "tick"
                            and (e.get("data") or {}).get("phase") == "FINISHED"):
        return R.final_tick, "seen to the end"
    if R.probe_limit:
        return int(round(R.probe_limit / 0.1)), f"duration cap {R.probe_limit} / 0.1 (default fraction)"
    if R.final_tick:
        return R.final_tick, "last tick seen (round not seen to the end)"
    return None, "unknown"


def tick_ms(R: Round) -> int | None:
    ks = sorted(R.tick_t)
    d = [(R.tick_t[b] - R.tick_t[a]) / (b - a) for a, b in zip(ks, ks[1:]) if 0 < b - a <= 2]
    return int(statistics.median(d)) if d else None


def price_at(R: Round, store: int, before_t: int) -> int | None:
    p = None
    for t, v in R.prices.get(store, []):
        if t < before_t:
            p = v
    if p is None:  # set by a process whose log line was lost: the last REST snapshot before
        for t, s in R.states:
            if t >= before_t:
                break
            for x in s.get("stores") or []:
                if x.get("id") == store and x.get("pricing"):
                    p = max(pp.get("price") or 0 for pp in x["pricing"])
    return p


def delivered(R: Round, store: int, tick: int) -> int:
    """Units our contracts tried to deliver to store at tick (before the shelf cap)."""
    q = 0
    tt = R.tick_t.get(tick)
    for cid, c in R.contracts.items():
        s = c.get("startTick")
        if c.get("storeId") != store or s is None or not (s < tick <= c.get("endTick", 0)):
            continue
        ct = R.cancel_t.get(cid)
        if ct is not None and (tt is None or ct < tt):
            continue
        q += c.get("quantityPerTick", 0)
    return q


def customers(R: Round, store: int, tick: int, zone_pop: dict[str, int]) -> tuple[int, list[str], int]:
    """Customers of store at tick (ratings of tick-1 decide the split), its zones, owned stores sharing them."""
    zs = R.zstats.get(tick - 1)
    if not zs:
        return 0, [], 0
    total, zones, rivals = 0, [], 0
    for z in zs:
        owned = [s for s in z.get("stores") or [] if s.get("ownerTeam")]
        mine = [s for s in owned if s.get("storeId") == store]
        if not mine:
            continue
        zones.append(z.get("zoneName"))
        rivals = max(rivals, len(owned))
        rsum = sum(s.get("rating", 0) for s in owned)
        pop = zone_pop.get(z.get("zoneName"), z.get("population", 0))
        if rsum > 0:
            total += int(math.floor(pop * mine[0].get("rating", 0) / rsum + 0.5))
        else:
            total += pop // max(1, len(owned))
    return total, zones, rivals


def calibrate(R: Round) -> dict:
    """Fit demandPerCustomer (and k when our prices varied) on ticks where a store of ours did not sell out."""
    zone_pop = {z["name"]: z.get("population", 0) for z in (R.state or {}).get("zones") or []}
    w = statistics.mean([s["pricePerUnit"] for s in R.suppliers]) if R.suppliers else None
    samples, rating_pts = [], []
    ours = sorted({sid for m in R.market.values() for sid in m})
    for sid in ours:
        for tick in sorted(R.market):
            prev, cur = R.market.get(tick - 1, {}).get(sid), R.market[tick].get(sid)
            if not prev or not cur or tick not in R.tick_t or not w:
                continue
            stock0 = sum(i.get("quantity", 0) for i in prev.get("inventory") or [])
            stock1 = sum(i.get("quantity", 0) for i in cur.get("inventory") or [])
            shelf = cur.get("shelfCapacity") or 0
            got = min(delivered(R, sid, tick), max(0, shelf - stock0))
            sold = stock0 + got - stock1
            p = price_at(R, sid, R.tick_t[tick])
            c, zones, owned = customers(R, sid, tick, zone_pop)
            if stock1 <= 0 or sold < 0 or c <= 0 or not p:
                continue
            x, y = p / w, sold / c
            samples.append((x, y))
            dr = (cur.get("rating") or 0) - (prev.get("rating") or 0)
            if owned >= 2 and 0.55 < (cur.get("rating") or 0) < 4.95 and sold > 0:
                pc = dr - (1 - DEF_TARGET) * DEF_REWARD  # sold == willing: fulfillment 1.0
                den = 1 - pc / DEF_SCALE
                if den > 0.2:
                    rating_pts.append((tuple(sorted(zones)), tick, p, p / den))
    out = {"samples": len(samples), "avgDrillPrice": w, "dpc": None, "k": None, "how": "", "zonePrice": rating_pts}
    if len(samples) < 5:
        out["how"] = f"{len(samples)} usable ticks (need 5): nothing calibrated"
        return out
    xs, ys = [s[0] for s in samples], [s[1] for s in samples]
    if statistics.pstdev(xs) > 0.05:
        mx, my = statistics.mean(xs), statistics.mean(ys)
        b = sum((x - mx) * (y - my) for x, y in samples) / sum((x - mx) ** 2 for x in xs)
        a = my - b * mx
        if b < 0 and a > 0:
            out["dpc"], out["k"] = a, -a / b
            ss = sum((y - (a + b * x)) ** 2 for x, y in samples)
            st = sum((y - my) ** 2 for y in ys) or 1
            out["how"] = f"linear fit on {len(samples)} ticks at prices {min(xs):.2f}..{max(xs):.2f} x drill avg, R2 {1 - ss / st:.2f}"
    if out["dpc"] is None:
        ests = [y / (1 - x / DEF_K) for x, y in samples if x < DEF_K * 0.95]
        if ests:
            out["dpc"] = statistics.median(ests)
            out["how"] = f"{len(ests)} ticks at ~one price ({statistics.median(xs):.2f} x drill avg): k assumed {DEF_K}"
    ok_dpc = out["dpc"] is not None and 0.2 <= out["dpc"] <= 20
    ok_k = out["k"] is not None and 1.2 <= out["k"] <= 12
    out["use"] = {**({"demandPerCustomer": round(out["dpc"], 3)} if ok_dpc else {}),
                  **({"demandElasticityK": round(out["k"], 2)} if ok_k else {})}
    return out


def auction(R: Round) -> dict:
    rows, timing, by_house = [], collections.Counter(), collections.defaultdict(lambda: collections.Counter())
    our_max = collections.defaultdict(int)
    for b in R.bids:
        our_max[b["round"]] = max(our_max[b["round"]], b["amount"] or 0)
    paid = [rd["closed"]["price"] for rd in R.rounds.values() if rd.get("closed") and rd["closed"].get("winner")]
    med = statistics.median(paid) if paid else 0
    for rid, rd in sorted(R.rounds.items(), key=lambda kv: kv[1]["first_t"]):
        cl = rd.get("closed") or {}
        prev_leader, prev_bid = None, 0
        for e in rd["events"]:
            if not e["leader"] or e["bid"] <= prev_bid:
                prev_leader, prev_bid = e["leader"], max(prev_bid, e["bid"])
                continue
            left = (rd["ends"] - R.server_ms(e["t"])) / 1000 if rd["ends"] else None
            bucket = ("?" if left is None else ">5s" if left > 5 else "2-5s" if left > 2 else "1-2s" if left > 1
                      else "0.5-1s" if left > 0.5 else "<0.5s")
            who = "us" if e["leader"] == R.me else "rivals"
            timing[(who, bucket)] += 1
            h = by_house[e["leader"]]
            h["raises"] += 1
            h["late"] += left is not None and left <= 1.5
            h["early"] += left is not None and left > rd_len(R) / 2
            if prev_bid > 0 and e["bid"] >= 2 * prev_bid and e["bid"] - prev_bid > max(1, med) * 0.5:
                h["jumps"] += 1
            if prev_leader and prev_leader != e["leader"] and e["bid"] - prev_bid <= max(2, 0.05 * prev_bid):
                h["small"] += 1
            prev_leader, prev_bid = e["leader"], e["bid"]
        if cl.get("winner"):
            h = by_house[cl["winner"]]
            h["won"] += 1
            h["paid"] += cl["price"]
        rows.append({"round": rid, "store": rd["store"], "zones": len(rd["zones"]), "shelf": rd["shelf"],
                     "winner": cl.get("winner"), "price": cl.get("price"), "outcome": cl.get("outcome"),
                     "ourMax": our_max.get(rid, 0), "raises": max(0, len(rd["events"]) - 1)})
    return {"rows": rows, "timing": timing, "houses": by_house, "median": med, "paid": paid}


def rd_len(R: Round) -> float:
    a = (R.state or {}).get("auctionSettings") or {}
    return a.get("roundDurationSeconds") or 10


# What each auction behaviour is played as in the room (rivals' prices are hidden, so the PLAYING half of a
# rival is a guess: houses we cannot tell apart are spread over the strategies of their group).
GROUPS = {
    "english": {"vanilla-opus-v2": 1.0},                 # many small raises, as soon as outbid
    "sniper": {"sniper": 1.0},                           # leads only in the last 1.5 s, pays above the median
    "late": {"vanilla-gemini-v2": 1.0},                  # late, pays the median or less
    "bargain": {"bargain": 1.0},                         # late and cheap
    "whale": {"whale": 1.0},                             # early, few bids, pays well above the median
    "share": {"halfres": 1 / 3, "filler": 1 / 3, "baseline": 1 / 3},  # one early bid, a share of its cash
    "quiet": {"baseline": 1.0},                          # never led a round
    "mixed": {v: 1 / len(VANILLA) for v in VANILLA},
}


def classify(R: Round, A: dict, houses: list[str]) -> tuple[dict[str, float], dict[str, str]]:
    """Rivals -> behaviour groups (auction only) -> a strategy mix for the tuner's room. Checked on a zoo room
    (rehearsal, seed 1): english = vanilla-opus*, share = halfres/filler/baseline, sniper and whale exact."""
    med = A["median"] or 1
    cls: dict[str, str] = {}
    for h in houses:
        if h == R.me:
            continue
        s = A["houses"].get(h, collections.Counter())
        rel = (s["paid"] / s["won"]) / med if s["won"] else 0
        n = s["raises"]
        if s["small"] >= 5:
            cls[h] = "english"
        elif n == 0:
            cls[h] = "quiet"
        elif s["late"] >= 0.7 * n:
            cls[h] = "sniper" if rel >= 1.1 else "bargain" if s["won"] and rel <= 0.6 else "late"
        elif s["early"] >= 0.7 * n:
            cls[h] = "whale" if rel >= 1.15 or s["jumps"] else "share"
        else:
            cls[h] = "mixed"
    mix = collections.Counter()
    for c in cls.values():
        for strat, w in GROUPS[c].items():
            mix[strat] += w
    if not mix:
        mix = collections.Counter(GROUPS["mixed"])
    return {k: round(v, 3) for k, v in sorted(mix.items())}, cls


def drills(R: Round) -> list[dict]:
    rows = {}
    for s in R.suppliers:
        rows[s.get("id")] = {"name": s.get("name"), "price": s.get("pricePerUnit"), "cap": s.get("capacityPerTick"),
                             "load": [], "signed": 0, "refused": collections.Counter(), "queued": 0, "waits": []}
    for tick, ss in sorted(R.sup_by_tick.items()):
        for s in ss:
            if s.get("id") in rows and s.get("capacityPerTick"):
                rows[s["id"]]["load"].append(s.get("usedCapacity", 0) / s["capacityPerTick"])
    for sg in R.signs:
        r = rows.get(sg.get("Supplier"))
        if not r:
            continue
        if sg["ok"]:
            r["signed"] += 1
        else:
            r["refused"][sg["code"]] += 1
    for c in R.contracts.values():
        r = rows.get(c.get("supplierId"))
        if not r:
            continue
        sub = c.get("endTick", 0) - c.get("durationTicks", 0)
        if c.get("startTick") is not None:
            wait = c["startTick"] - sub - 1
            r["waits"].append(max(0, wait))
            r["queued"] += wait > 0
        elif c.get("status") in ("QUEUED", "CANCELLED", "EXPIRED"):
            r["queued"] += 1
    return list(rows.values())


def revenue_curves(R: Round, top: list[str]) -> dict[str, list[tuple[int, int]]]:
    ks = sorted(R.boards)
    if not ks:
        return {}
    pts = sorted({ks[min(len(ks) - 1, int(len(ks) * f))] for f in (0.25, 0.5, 0.75)} | {ks[-1]})
    out = {}
    for h in top:
        row = []
        for k in pts:
            e = next((x for x in R.boards[k] if x.get("teamName") == h), None)
            row.append((k, e.get("totalRevenue", 0) if e else 0))
        out[h] = row
    return out


# ---------------------------------------------------------------- main

def main(argv: list[str] | None = None) -> int:
    ap = argparse.ArgumentParser(description=__doc__, formatter_class=argparse.RawDescriptionHelpFormatter)
    ap.add_argument("logs", nargs="+", help="JSONL files or directories of the round's log")
    ap.add_argument("--standings", help="final standings: GET /leaderboard JSON or an arena results.json")
    ap.add_argument("--me", help="our team name (default: guessed from the log)")
    ap.add_argument("--out", help="output directory (default round-<game>)")
    ap.add_argument("--map-ref", help="how room.json names map.json (default: relative to bot/ when --out is under "
                                      "bot/, else absolute): tune reads it from its working directory")
    ap.add_argument("--name", help="room name (default: the game name)")
    a = ap.parse_args(argv)

    R = Round(load(a.logs), a.me)
    standings = load_standings(a.standings)
    out = Path(a.out or f"round-{''.join(c if c.isalnum() else '-' for c in R.game) or 'unknown'}")
    out.mkdir(parents=True, exist_ok=True)
    mp = build_map(R)
    (out / "map.json").write_text(json.dumps(mp, indent=1))
    ticks, ticks_how = game_length(R)
    tms = tick_ms(R)
    cal = calibrate(R)
    A = auction(R)
    last_board = R.boards[max(R.boards)] if R.boards else []
    houses = [e.get("teamName") for e in (standings or last_board)] or sorted({e["leader"] for rd in R.rounds.values()
                                                                               for e in rd["events"] if e["leader"]})
    mix, cls = classify(R, A, houses)
    aset = (R.state or {}).get("auctionSettings") or {}
    config = {k: v for k, v in {
        "tickIntervalMs": tms, "auctionRoundDurationSeconds": aset.get("roundDurationSeconds"),
        "auctionStrategy": "ZONE_PARALLEL" if R.max_open > 1 else "SEQUENTIAL",
        "auctionBidCooldownMs": aset.get("bidCooldownMs"), "auctionPollIntervalMs": aset.get("pollIntervalMs"),
        "auctionMaxStoresPerTeam": aset.get("maxStoresPerTeam"), "auctionMinBid": aset.get("minBid"),
        "auctionMaxBid": aset.get("maxBid"), "startingBalance": aset.get("startingBalance"),
        "maxContractDurationFraction": (round(R.probe_limit / ticks, 4) if R.probe_limit and ticks and
                                        ticks_how == "seen to the end" else None),
    }.items() if v}
    visible = any(x.get("owner") and x.get("owner") != R.me and x.get("pricing") is not None
                  for x in (R.state or {}).get("stores") or [])
    config["publicStoreVisibility"] = visible
    config.update(cal.get("use") or {})
    map_path = (out / "map.json").resolve()
    if a.map_ref:
        map_ref = a.map_ref
    elif (REPO / "bot") in map_path.parents:
        map_ref = str(map_path.relative_to(REPO / "bot"))
    else:
        map_ref = str(map_path)
    room = {"name": a.name or R.game or "observed", "mix": mix, "config": config, "map": map_ref,
            "houses": len(houses) or 20, **({"ticks": [ticks]} if ticks else {}), "mapVisible": R.map_data is not None}
    (out / "room.json").write_text(json.dumps(room, indent=1))

    L: list[str] = []
    p = L.append
    me_final = next((s for s in standings if s["teamName"] == R.me), None)
    p(f"ROUND {R.game!r}: us = {R.me}, {len(houses)} houses, {len(mp['stores'])} stores, {len(mp['zones'])} zones, "
      f"{len(mp['suppliers'])} drills")
    p(f"  length {ticks} ticks ({ticks_how}), tick {tms} ms, auction {config.get('auctionStrategy')}, "
      f"{aset.get('roundDurationSeconds')} s rounds, max {aset.get('maxStoresPerTeam')} stores, balance {aset.get('startingBalance')}"
      f", clock offset {R.offset:+d} ms, rival prices {'public' if visible else 'hidden'}")
    if me_final:
        ranked = sorted([s for s in standings if s["score"] is not None], key=lambda s: -s["score"])
        p(f"  result: rank {ranked.index(me_final) + 1}/{len(ranked)}, score {me_final['score']}, revenue {me_final['revenue']}")
    p(f"\nCALIBRATION  {cal['how']}")
    if cal["dpc"] is not None:
        p(f"  demandPerCustomer {cal['dpc']:.3f}" + (f", k {cal['k']:.2f}" if cal["k"] else "") +
          f"  -> room config {cal.get('use') or 'nothing (implausible)'}")

    p(f"\nAUCTION  {len(A['rows'])} rounds, median price paid {A['median']:.0f}, "
      f"p25..p75 {pct(A['paid'], 25):.0f}..{pct(A['paid'], 75):.0f}")
    by_z = collections.defaultdict(list)
    for r in A["rows"]:
        if r["winner"]:
            by_z[r["zones"]].append(r["price"])
    p("  median by zones served: " + ", ".join(f"{z} zone(s) {statistics.median(v):.0f} (n {len(v)})" for z, v in sorted(by_z.items())))
    p(f"  {'store':<24} {'zn':>2} {'shelf':>5} {'winner':<18} {'price':>7} {'our max':>7} {'raises':>6} outcome")
    for r in A["rows"]:
        star = " <- us" if r["winner"] == R.me else ""
        p(f"  {str(r['store'])[:24]:<24} {r['zones']:>2} {r['shelf'] or 0:>5} {str(r['winner'] or '-')[:18]:<18} "
          f"{r['price'] or 0:>7} {r['ourMax']:>7} {r['raises']:>6} {r['outcome'] or ''}{star}")
    order = [">5s", "2-5s", "1-2s", "0.5-1s", "<0.5s", "?"]
    for who in ("rivals", "us"):
        tot = sum(v for (w, _), v in A["timing"].items() if w == who)
        if tot:
            p(f"  when {who} took the lead (s before deadline): " +
              ", ".join(f"{b} {100 * A['timing'][(who, b)] / tot:.0f}%" for b in order if A["timing"][(who, b)]))
    over = [(h, s["paid"] / s["won"]) for h, s in A["houses"].items() if s["won"] and h != R.me and A["median"]
            and s["paid"] / s["won"] >= 1.5 * A["median"]]
    if over:
        p("  overbidders (avg paid >= 1.5x median): " + ", ".join(f"{h} {v:.0f}" for h, v in sorted(over, key=lambda x: -x[1])))

    p("\nZONE PRICE LEVELS")
    if visible:
        for z in mp["zones"]:
            ps = [max(pp.get("price") or 0 for pp in x["pricing"]) for x in (R.state or {}).get("stores") or []
                  if x.get("name") in z["stores"] and x.get("pricing")]
            if ps:
                p(f"  {z['name']:<20} median {statistics.median(ps):.0f} over {len(ps)} stores (public prices)")
    elif cal["zonePrice"]:
        byz = collections.defaultdict(list)
        for zones, tick, ours, avg in cal["zonePrice"]:
            byz[zones].append((tick, ours, avg))
        for zones, pts in byz.items():
            last = pts[len(pts) // 2:]
            p(f"  {'+'.join(zones)[:40]:<40} zone avg ~{statistics.median(x[2] for x in last):.0f} vs ours "
              f"{statistics.median(x[1] for x in last):.0f} (inferred from our rating, 2nd half, {len(last)} ticks)")
    else:
        p("  hidden, and no tick to infer them from")

    p("\nDRILLS  (load = used/capacity per tick, from /suppliers)")
    for d in sorted(drills(R), key=lambda d: d["price"] or 0):
        ld = f"{statistics.mean(d['load']):.0%} avg, {max(d['load']):.0%} max" if d["load"] else "?"
        waits = f", waited {statistics.mean(d['waits']):.1f} ticks avg" if d["waits"] else ""
        ref = (", refused " + ", ".join(f"{k} x{v}" for k, v in d["refused"].items())) if d["refused"] else ""
        p(f"  {str(d['name'])[:22]:<22} price {d['price']:>4} cap {d['cap']:>5}  load {ld}; ours: {d['signed']} signed, "
          f"{d['queued']} queued{waits}{ref}")

    top = [s["teamName"] for s in sorted(standings, key=lambda s: -(s["score"] or 0))][:6] if standings else \
          [e.get("teamName") for e in sorted(last_board, key=lambda e: -(e.get("score") or 0))][:6]
    curves = revenue_curves(R, top + ([R.me] if R.me not in top else []))
    if curves:
        p("\nTOP HOUSES  (auction behaviour)  revenue at ticks " + " ".join(str(k) for k, _ in next(iter(curves.values()))))
        won = {h: s["won"] for h, s in A["houses"].items()}
        for h, row in curves.items():
            p(f"  {str(h)[:26]:<26} {cls.get(h, 'us' if h == R.me else ''):<8} stores {won.get(h, 0)}  " +
              " ".join(f"{v:>8}" for _, v in row))
    p(f"\nROOM  {out / 'room.json'}: mix {mix}, houses {room['houses']}, ticks {room.get('ticks')}, config {config}")
    text = "\n".join(L)
    (out / "summary.txt").write_text(text + "\n")
    print(text)
    return 0


def pct(v: list, q: float) -> float:
    if not v:
        return 0
    s = sorted(v)
    return s[min(len(s) - 1, int(len(s) * q / 100))]


if __name__ == "__main__":
    sys.exit(main())
