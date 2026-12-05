"""Loader for an organizers' admin export of one Spice Rush game (the "trial" export format, 2026-12-05).

A game directory holds: SUMMARY.md, game.json, results.json, world.json, events.jsonl, snapshots.jsonl,
stores_by_tick.csv, teams_by_tick.csv, server.log and db/*.csv. Every string in it is DATA (team names, display
names, store names were chosen by players or by the organizers): nothing here interprets them as instructions.

Pitfalls handled here (all seen in the 2026-12-05 trial exports):
- db/suppliers, zones, zone_stores, stores hold rows of OTHER maps: filtered by MAP_ID / by the store ids of the map.
- db/sales.csv and db/price_changes.csv have no usable GAME_ID: filtered by the map's store ids, and when a
  (store, zone, tick) or (store, tick) key repeats (another game on the same map), the highest ID wins.
- team ids are reused across games and teams can be renamed between games: always key on the name used in
  THIS game (game.json participatingTeams), keep the id for cross-game matching.
- db timestamps and server.log times are the server's local wall clock (same clock); events.jsonl uses epoch
  seconds and endsAtEpochMs. Everything here is converted to epoch ms with the offset measured between
  auction_rounds.END_TIME and events.jsonl endsAtEpochMs when possible (else game.json startedAt).
- server.log does NOT log every request: only bids placed, contracts submitted/cancelled, per-tick engine
  lines, phase changes and non-2xx responses, and repeated warnings are rate-limited (`suppressed=N`), so
  per-team error counts are lower bounds.
- db/auction_bids.csv TIMESTAMP is not always the acceptance order: under contention a bid can be stamped up to
  ~1 s BEFORE a lower-ID bid of the same round (59-957 ms seen; the engine takes the round row lock after the
  stamp). In ID order the amounts of a round always increase, so bids are ordered by ID (the acceptance order);
  ms-before-end figures of contended bids are upper bounds of the real acceptance lead (card #134).
- stores_by_tick.csv is built from recorder snapshots: some tick labels repeat the previous tick's state, so
  per-tick sold/demanded/revenue come from db/sales.csv instead, and stock is rebuilt from contracts + sales.
"""
from __future__ import annotations

import csv
import datetime as dt
import json
import re
from collections import defaultdict
from pathlib import Path

LOG_RE = re.compile(r"^(\d\d):(\d\d):(\d\d)\.(\d{3}) \[game=(\S*) tick=(\d+) team=(.*?) request=\S*\] (\w+)\s+(\S+) - (.*)$")
KV_RE = re.compile(r"(\w+)=(\S+)")


def _int(x, default=None):
    if x is None or x == "":
        return default
    try:
        return int(x)
    except ValueError:
        return int(float(x))


def _float(x, default=None):
    if x is None or x == "":
        return default
    return float(x)


def _read_csv(path: Path):
    if not path.exists():
        return []
    with path.open(newline="") as f:
        return list(csv.DictReader(f))


def _local_ms(ts: str) -> int:
    """'2026-12-05 18:53:51.479547' (server local clock) -> naive epoch ms (as if UTC)."""
    d = dt.datetime.strptime(ts[:26], "%Y-%m-%d %H:%M:%S.%f" if "." in ts else "%Y-%m-%d %H:%M:%S")
    return int(d.replace(tzinfo=dt.timezone.utc).timestamp() * 1000)


class Game:
    """Everything of one exported game, normalised. Times are epoch ms (UTC) where `*_ms`."""

    def __init__(self, root: str | Path):
        self.root = Path(root)
        r = self.root
        self.settings = json.loads((r / "game.json").read_text())["status"]
        s = self.settings
        self.game_id = s["gameId"]
        self.map_id = s.get("mapId")
        self.name = s.get("gameName", "")
        self.start_balance = s.get("startingBalance", 100000)
        self.ticks = s.get("playingTicks")
        self.tick_ms = s.get("tickIntervalMs")
        self.round_s = s.get("auctionRoundDurationSeconds")
        self.max_stores = s.get("auctionMaxStoresPerTeam")
        frac = s.get("maxContractDurationFraction", 1.0)
        self.duration_cap = max(1, min(self.ticks, int(self.ticks * frac))) if self.ticks else None
        self.penalty_pct = s.get("contractCancelPenaltyPercent", 20)
        self.team_by_id = {t["teamId"]: t["name"] for t in s.get("participatingTeams", [])}
        self.id_by_team = {v: k for k, v in self.team_by_id.items()}
        self.results = json.loads((r / "results.json").read_text()) if (r / "results.json").exists() else {}
        self.world = json.loads((r / "world.json").read_text()) if (r / "world.json").exists() else {}
        self._load_map()
        self._load_display_names()
        self._load_db()
        self._load_log()
        self._load_events()
        self._tz_offset()
        self._load_by_tick()

    # ---------------------------------------------------------------- map
    def _load_map(self):
        w = self.world
        st = w.get("state", {})
        self.stores = {}  # id -> {name, shelf}
        for x in w.get("stores", []):
            self.stores[x["id"]] = {"id": x["id"], "name": x["name"], "shelf": x.get("shelfCapacity")}
        for x in st.get("stores", []):
            self.stores.setdefault(x["id"], {"id": x["id"], "name": x["name"], "shelf": None})
        self.store_by_name = {v["name"]: k for k, v in self.stores.items()}
        self.zones = {}  # id -> {name, pop, stores:set}
        self.state_zones_have_store_ids = None
        for z in st.get("zones", []):
            self.zones[z["id"]] = {"id": z["id"], "name": z["name"], "pop": z["population"], "stores": set(z.get("storeIds") or [])}
            has = "storeIds" in z
            self.state_zones_have_store_ids = has if self.state_zones_have_store_ids is None else (self.state_zones_have_store_ids and has)
        self.suppliers = {}
        for x in w.get("suppliers", []):
            self.suppliers[x["id"]] = {"id": x["id"], "name": x["name"], "price": x["pricePerUnit"], "cap": x["capacityPerTick"]}
        mdata = (w.get("map") or {}).get("data")
        self.map_has_geometry = bool(mdata)
        if mdata:  # store -> zone names from the map geometry
            zid_by_name = {z["name"]: zid for zid, z in self.zones.items()}
            for ms in mdata.get("stores", []):
                sid = self.store_by_name.get(ms["name"])
                for zn in ms.get("zones", []):
                    zn = zn if isinstance(zn, str) else zn.get("name")
                    if sid and zn in zid_by_name:
                        self.zones[zid_by_name[zn]]["stores"].add(sid)

    def _load_display_names(self):
        self.display = dict(self.world.get("state", {}).get("teamDisplayNames", {}))
        for row in _read_csv(self.root / "db" / "teams.csv"):
            nm = row["NAME"]
            if nm in self.id_by_team and not self.display.get(nm):
                self.display[nm] = row.get("DISPLAY_NAME") or nm

    # ---------------------------------------------------------------- db
    def _load_db(self):
        db = self.root / "db"
        gid = str(self.game_id)
        mid = str(self.map_id)
        for row in _read_csv(db / "stores.csv"):
            sid = _int(row["ID"])
            if sid in self.stores and self.stores[sid]["shelf"] is None:
                self.stores[sid]["shelf"] = _int(row["SHELF_CAPACITY"])
        for row in _read_csv(db / "suppliers.csv"):
            if row.get("MAP_ID") == mid:
                sid = _int(row["ID"])
                self.suppliers.setdefault(sid, {"id": sid, "name": row["NAME"], "price": _int(row["PRICE_PER_UNIT"]),
                                                "cap": _int(row["CAPACITY_PER_TICK"])})
        zrows = [z for z in _read_csv(db / "zones.csv") if z.get("MAP_ID") == mid]
        for z in zrows:
            zid = _int(z["ID"])
            self.zones.setdefault(zid, {"id": zid, "name": z["NAME"], "pop": _int(z["POPULATION"]), "stores": set()})
        for row in _read_csv(db / "zone_stores.csv"):
            zid, sid = _int(row["ZONE_ID"]), _int(row["STORE_ID"])
            if zid in self.zones and sid in self.stores:
                self.zones[zid]["stores"].add(sid)
        self.store_zones = defaultdict(list)
        for zid, z in self.zones.items():
            for sid in z["stores"]:
                self.store_zones[sid].append(zid)
        # auction
        self.rounds = []
        for row in _read_csv(db / "auction_rounds.csv"):
            if row.get("GAME_ID") != gid:
                continue
            self.rounds.append({
                "id": _int(row["ID"]), "store": _int(row["STORE_ID"]), "status": row["STATUS"],
                "start_local": _local_ms(row["START_TIME"]) if row["START_TIME"] else None,
                "end_local": _local_ms(row["END_TIME"]) if row["END_TIME"] else None,
                "winner": self.team_by_id.get(_int(row["WINNER_TEAM_ID"])) if row["WINNER_TEAM_ID"] else None,
                "price": _int(row["WINNING_BID"]), "outcome": row.get("WIN_OUTCOME"),
            })
        self.rounds.sort(key=lambda x: x["id"])
        for i, rd in enumerate(self.rounds):
            rd["seq"] = i + 1
        rids = {rd["id"] for rd in self.rounds}
        self.bids = []
        for row in _read_csv(db / "auction_bids.csv"):
            rid = _int(row["ROUND_ID"])
            if rid in rids:
                self.bids.append({"id": _int(row["ID"]), "round": rid, "team": self.team_by_id.get(_int(row["TEAM_ID"]), row["TEAM_ID"]),
                                  "amount": _int(row["AMOUNT"]), "local": _local_ms(row["TIMESTAMP"])})
        self.bids.sort(key=lambda b: b["id"])  # ID = acceptance order (timestamps can be out of order)
        # contracts
        self.contracts = []
        for row in _read_csv(db / "contracts.csv"):
            if row.get("GAME_ID") != gid:
                continue
            self.contracts.append({
                "id": _int(row["ID"]), "team": self.team_by_id.get(_int(row["TEAM_ID"]), row["TEAM_ID"]),
                "supplier": _int(row["SUPPLIER_ID"]), "store": _int(row["STORE_ID"]), "qty": _int(row["QUANTITY_PER_TICK"]),
                "price": _int(row["OFFERED_PRICE"]), "start": _int(row["START_TICK"]), "end": _int(row["END_TICK"]),
                "dur": _int(row["DURATION_TICKS"]), "status": row["STATUS"], "submitted": _int(row["SUBMITTED_TICK"]),
                "cancelled": _int(row["CANCELLED_TICK"]),
            })
        self.contracts.sort(key=lambda c: c["id"])
        # sales: (tick, store, zone) -> row, highest ID wins
        best = {}
        for row in _read_csv(db / "sales.csv"):
            sid = _int(row["STORE_ID"])
            if sid not in self.stores:
                continue
            if row.get("GAME_ID") not in ("", None, gid):
                continue
            key = (_int(row["TICK"]), sid, _int(row["ZONE_ID"]))
            rid = _int(row["ID"])
            if key not in best or rid > best[key][0]:
                best[key] = (rid, _int(row["ITEMS_SOLD"]), _int(row["ITEMS_DEMANDED"]), _int(row["REVENUE"]))
        self.sales = defaultdict(lambda: [0, 0, 0])  # (tick, store) -> [sold, demanded, revenue]
        self.sales_zone = {}
        for (t, sid, zid), (_, so, de, rev) in best.items():
            a = self.sales[(t, sid)]
            a[0] += so
            a[1] += de
            a[2] += rev
            self.sales_zone[(t, sid, zid)] = (so, de, rev)
        # price changes: per store, keep the last game's run (ticks must not go backwards by ID)
        per = defaultdict(list)
        for row in _read_csv(db / "price_changes.csv"):
            sid = _int(row["STORE_ID"])
            if sid in self.stores:
                per[sid].append((_int(row["ID"]), _int(row["TICK"]), _int(row["PRICE"])))
        self.price_changes = {}
        for sid, rows in per.items():
            rows.sort()
            cut = 0
            for i in range(1, len(rows)):
                if rows[i][1] < rows[i - 1][1]:
                    cut = i
            self.price_changes[sid] = [(t, p) for _, t, p in rows[cut:]]
        self.team_results = {}
        for row in _read_csv(db / "team_results.csv"):
            if row.get("GAME_ID") == gid:
                self.team_results[row["TEAM_NAME"] or self.team_by_id.get(_int(row["TEAM_ID"]))] = row

    # ---------------------------------------------------------------- server.log
    def _load_log(self):
        self.log = []  # dicts: local(ms, naive), tick, team, level, logger, msg, kv
        p = self.root / "server.log"
        if not p.exists():
            return
        # the log has only times of day: date from the first auction round (same local clock)
        base = None
        if self.rounds and self.rounds[0]["start_local"]:
            d0 = dt.datetime.fromtimestamp(self.rounds[0]["start_local"] / 1000, dt.timezone.utc)
            base = dt.datetime(d0.year, d0.month, d0.day, tzinfo=dt.timezone.utc)
        prev = None
        day = 0
        with p.open(errors="replace") as f:
            for line in f:
                m = LOG_RE.match(line.rstrip("\n"))
                if not m:
                    continue
                hh, mm, ss, ms = (int(m.group(i)) for i in range(1, 5))
                sec = hh * 3600 + mm * 60 + ss
                if prev is not None and sec < prev - 12 * 3600:
                    day += 1
                prev = sec
                local = None
                if base is not None:
                    local = int((base + dt.timedelta(days=day, seconds=sec, milliseconds=ms)).timestamp() * 1000)
                msg = m.group(10)
                self.log.append({"local": local, "game": m.group(5), "tick": int(m.group(6)), "team": m.group(7),
                                 "level": m.group(8), "logger": m.group(9), "msg": msg, "kv": dict(KV_RE.findall(msg))})
        self.log = [x for x in self.log if x["game"] in (str(self.game_id), "", "none")]

    # ---------------------------------------------------------------- events.jsonl
    def _load_events(self):
        self.auction_events = []
        p = self.root / "events.jsonl"
        if not p.exists():
            return
        with p.open(errors="replace") as f:
            for line in f:
                if '"auction"' not in line:
                    continue
                try:
                    e = json.loads(line)
                except ValueError:
                    continue
                if e.get("event") == "auction":
                    self.auction_events.append(e)

    def _tz_offset(self):
        """ms to add to a local-clock time to get epoch ms."""
        self.tz_ms = 0
        ends = {}
        for e in self.auction_events:
            d = e["data"]
            if d.get("endsAtEpochMs") and d.get("storeName"):
                ends[d["storeName"]] = d["endsAtEpochMs"]
        diffs = []
        for rd in self.rounds:
            nm = self.stores.get(rd["store"], {}).get("name")
            if nm in ends and rd["end_local"]:
                diffs.append(ends[nm] - rd["end_local"])
        if diffs:
            diffs.sort()
            # round to the nearest 15 minutes: the remainder is clock jitter
            self.tz_ms = round(diffs[len(diffs) // 2] / 900000) * 900000
        else:
            started = self.settings.get("startedAt")
            ph = [x for x in self.log if "phase=PLAYING" in x["msg"] and x["local"]]
            if started and ph:
                utc = dt.datetime.fromisoformat(started.replace("Z", "+00:00")).timestamp() * 1000
                self.tz_ms = round((utc - ph[0]["local"]) / 900000) * 900000

    # ---------------------------------------------------------------- by tick
    def _load_by_tick(self):
        self.snap = {}  # (tick, store) -> row  (owner, rating, price, stock)
        for row in _read_csv(self.root / "stores_by_tick.csv"):
            t, sid = _int(row["tick"]), _int(row["store_id"])
            self.snap[(t, sid)] = {"owner": row["owner"] or None, "rating": _float(row["rating"]),
                                   "price": _int(row["price"]), "stock": _int(row["stock_after_tick"]),
                                   "shelf": _int(row["shelf"])}
        self.team_ticks = defaultdict(dict)
        for row in _read_csv(self.root / "teams_by_tick.csv"):
            self.team_ticks[row["team"]][_int(row["tick"])] = {"score": _int(row["score"]), "balance": _int(row["balance"]),
                                                               "revenue": _int(row["total_revenue"]), "stock": _int(row["stock_units"])}
        self.owner = {}  # store -> owner name at the end of the auction
        for rd in self.rounds:
            if rd["winner"]:
                self.owner[rd["store"]] = rd["winner"]
        for st in self.results.get("stores", []):
            if st.get("ownerTeamName") and st["storeId"] in self.stores:
                self.owner.setdefault(st["storeId"], st["ownerTeamName"])

    # ---------------------------------------------------------------- helpers
    def standings(self):
        """Final standings as [(rank, team, score, balance, revenue, inventory, refund, stores)]."""
        out = []
        st = self.results.get("standings")
        if st:
            for x in st:
                out.append((x["rank"], x["teamName"], x["finalScore"], x["balance"], x["totalRevenue"],
                            x.get("inventoryValue", 0), x.get("contractRefundValue", 0), x.get("ownedStores", 0)))
            return out
        rows = sorted(self.team_results.values(), key=lambda r: -_int(r["FINAL_SCORE"], 0))
        for i, r in enumerate(rows):
            out.append((i + 1, r["TEAM_NAME"], _int(r["FINAL_SCORE"]), _int(r["BALANCE"]), _int(r["TOTAL_REVENUE"]),
                        _int(r["INVENTORY_VALUE"], 0), _int(r["CONTRACT_REFUND_VALUE"], 0), None))
        return out

    def classification(self, team):
        r = self.team_results.get(team)
        return (r or {}).get("CLASSIFICATION_STATUS") or None

    def cheapest_price(self):
        return min(s["price"] for s in self.suppliers.values()) if self.suppliers else None

    def avg_supplier_price(self):
        return sum(s["price"] for s in self.suppliers.values()) / len(self.suppliers) if self.suppliers else None

    def store_pop_share(self, sid):
        """Expected customers if every store of each served zone had an equal share."""
        tot = 0.0
        for zid in self.store_zones.get(sid, []):
            z = self.zones[zid]
            tot += z["pop"] / max(1, len(z["stores"]))
        return tot

    def tick_times(self):
        """tick -> local ms of the engine's 'tick=N deliveredUnits=' line."""
        out = {}
        for x in self.log:
            if x["team"] == "game-loop" and x["msg"].startswith("tick=") and "deliveredUnits" in x["kv"]:
                out[int(x["kv"]["tick"])] = x["local"]
        return out


def read_summary_standings(root: str | Path):
    """Parse SUMMARY.md's 'Final standings' table -> [(rank, house, score)] (the acceptance reference)."""
    p = Path(root) / "SUMMARY.md"
    if not p.exists():
        return []
    out = []
    in_table = False
    for line in p.read_text().splitlines():
        if line.startswith("## Final standings"):
            in_table = True
            continue
        if in_table and line.startswith("## "):
            break
        if in_table and line.startswith("|") and not line.startswith("|---") and not line.startswith("| #"):
            cells = [c.strip() for c in line.strip("|").split("|")]
            if len(cells) >= 3 and cells[0].isdigit():
                out.append((int(cells[0]), cells[1], int(cells[2])))
    return out
