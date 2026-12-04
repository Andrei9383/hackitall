"""arena/roundlog.py on a synthetic live-driver log built with the engine's demand formula."""
import json
import sys
from pathlib import Path

sys.path.insert(0, str(Path(__file__).resolve().parent.parent / "arena"))
import roundlog  # noqa: E402


def synthetic_log(path: Path, dpc=1.2, k=2.5):
    recs, t = [], 1_000_000

    def w(kind, name, data):
        nonlocal t
        t += 10
        recs.append({"t": t, "kind": kind, "name": name, "data": data})

    stores = [{"id": 1, "name": "Ours", "owner": None}, {"id": 2, "name": "Theirs", "owner": None},
              {"id": 3, "name": "Empty", "owner": None}]
    state = {"phase": "AUCTION", "gameName": "final-1", "tick": 0, "stores": stores,
             "zones": [{"id": 1, "name": "Z1", "population": 200}, {"id": 2, "name": "Z2", "population": 80}],
             "auctionSettings": {"startingBalance": 100000, "roundDurationSeconds": 10, "pollIntervalMs": 250,
                                 "bidCooldownMs": 500, "maxStoresPerTeam": 2, "minBid": 1, "maxBid": 1000000}}
    w("rest", "game/state", state)
    w("rest", "suppliers", [{"id": 7, "name": "Drill", "pricePerUnit": 20, "capacityPerTick": 500, "usedCapacity": 0}])
    # auction: round 1 we win at 5000 late; round 2 a whale jumps early to 40000; round 3 nobody
    for rid, store, zones, seq in ((1, "Ours", ["Z1"], [("rival", 1000, 8), ("us", 5000, 0.4)]),
                                   (2, "Theirs", ["Z1", "Z2"], [("rival", 2000, 9), ("whale", 40000, 8)]),
                                   (3, "Empty", ["Z2"], [])):
        ends = t + 10_000
        w("auction", None, None)
        recs.pop()
        w("event", "auction", {"roundId": rid, "storeName": store, "shelfCapacity": 1000, "currentHighBid": 0,
                               "currentLeader": None, "endsAtEpochMs": ends, "status": "OPEN", "zoneNames": zones})
        for who, bid, left in seq:
            t = ends - int(left * 1000)
            if who == "us":
                w("action", "bid", {"Action": {"Round": rid, "Amount": bid}, "OK": True})
            w("event", "auction", {"roundId": rid, "storeName": store, "shelfCapacity": 1000, "currentHighBid": bid,
                                   "currentLeader": who, "endsAtEpochMs": ends, "status": "OPEN", "zoneNames": zones})
        t = ends + 50
        last = seq[-1] if seq else (None, 0, 0)
        w("event", "auction", {"roundId": rid, "storeName": store, "shelfCapacity": 1000, "currentHighBid": last[1],
                               "currentLeader": last[0], "endsAtEpochMs": ends, "status": "CLOSED", "zoneNames": zones,
                               "winOutcome": "HIGH_BIDDER" if seq else "NO_BIDS"})
    stores[0]["owner"], stores[1]["owner"] = "us", "whale"
    state = {**state, "phase": "PLAYING", "stores": stores}
    w("rest", "game/state", state)
    w("probe", "duration", {"OK": False, "Code": "DURATION_LIMIT", "Limit": 3})
    contract = {"contractId": 11, "supplierId": 7, "supplierName": "Drill", "storeId": 1, "quantityPerTick": 100,
                "offeredPrice": 20, "durationTicks": 30, "startTick": 0, "endTick": 30, "status": "ACTIVE"}
    stock, prices = 400, [20, 25, 30, 35, 40, 28, 33, 22, 38, 26]
    p_prev = prices[0]
    rev = {"us": 0, "whale": 0, "rival": 0}
    for tick in range(0, 31):
        p = prices[tick % len(prices)]
        if tick > 0:
            got = min(100, 1000 - stock)
            cust = round(200 * 3.0 / 6.0)
            sold = min(stock + got, round(round(cust * dpc) * max(0.0, 1 - p_prev / (k * 20))))
            stock = stock + got - sold
            rev["us"] += sold * p_prev
            rev["whale"] += 900
        board = [{"teamName": n, "score": 100000 + v, "balance": 0, "totalRevenue": v} for n, v in rev.items()]
        phase = "FINISHED" if tick == 30 else "PLAYING"
        w("event", "tick", {"tick": tick, "phase": phase, "leaderboard": board})
        if phase == "FINISHED":
            break
        w("event", "market", {"stores": [{"storeId": 1, "storeName": "Ours", "rating": 3.0, "shelfCapacity": 1000,
                                          "usedShelfSpace": stock, "inventory": [{"quantity": stock}]}]})
        w("event", "contracts", {"contracts": [contract]})
        w("event", "zone-stats", {"zones": [
            {"zoneId": 1, "zoneName": "Z1", "population": 200, "stores": [
                {"storeId": 1, "storeName": "Ours", "rating": 3.0, "ownerTeam": "us"},
                {"storeId": 2, "storeName": "Theirs", "rating": 3.0, "ownerTeam": "whale"}]},
            {"zoneId": 2, "zoneName": "Z2", "population": 80, "stores": [
                {"storeId": 2, "storeName": "Theirs", "rating": 3.0, "ownerTeam": "whale"},
                {"storeId": 3, "storeName": "Empty", "rating": 3.0, "ownerTeam": None}]}]})
        w("rest", "suppliers", [{"id": 7, "name": "Drill", "pricePerUnit": 20, "capacityPerTick": 500, "usedCapacity": 100}])
        w("call", "tick", {"tick": tick, "phase": "PLAYING", "now": t + 5})
        w("action", "price", {"Action": {"Store": 1, "Price": p}, "OK": True})
        p_prev = p
    path.write_text("\n".join(json.dumps(r) for r in recs) + "\n")


def test_roundlog_builds_a_room_the_tuner_reads(tmp_path):
    log = tmp_path / "logs"
    log.mkdir()
    synthetic_log(log / "20261206-100000_final-1_us.jsonl")
    out = tmp_path / "room"
    assert roundlog.main([str(log), "--out", str(out)]) == 0
    room = json.loads((out / "room.json").read_text())
    mp = json.loads((out / "map.json").read_text())
    assert room["ticks"] == [30] and room["houses"] == 3 and room["map"] == str((out / "map.json").resolve())
    assert {s["name"] for s in mp["stores"]} == {"Ours", "Theirs", "Empty"}
    assert {z["name"]: z["stores"] for z in mp["zones"]} == {"Z1": ["Ours", "Theirs"], "Z2": ["Empty", "Theirs"]}
    cfg = room["config"]
    assert cfg["auctionStrategy"] == "SEQUENTIAL" and cfg["auctionMaxStoresPerTeam"] == 2
    assert cfg["maxContractDurationFraction"] == 0.1
    assert abs(cfg["demandPerCustomer"] - 1.2) < 0.06 and abs(cfg["demandElasticityK"] - 2.5) < 0.2
    assert room["mix"].get("whale") == 1  # the early 20x jump
    text = (out / "summary.txt").read_text()
    assert "AUCTION" in text and "DRILLS" in text and "TOP HOUSES" in text
