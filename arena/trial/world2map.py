"""Convert an organizers' admin game export into our simulator's map format (core.MapDef) and game settings.

    python3 -I arena/trial/world2map.py EXPORT_DIR --name t40a --out bot/maps/trial/t40a.json
    python3 -I arena/trial/world2map.py EXPORT_DIR --name m3 --out bot/maps/trial/m3.json --db-map-id 3   # db only
    (cd bot && go run ./cmd/mapgen --from maps/trial/t40a.json --out maps/trial/t40a)   # the server-upload ZIP

EXPORT_DIR is one game's export (world.json, game.json, db/*.csv). Writes:
  OUT                 core.MapDef: stores (shelf), zones (population, member stores by name), suppliers (price, capacity)
  OUT minus .json + .config.json   {"config": core.GameConfig from game.json, "houses": teams in the game, "source": ...}

Sources, in order of preference, all cross-checked when present:
  world.json map.data (stores with their zone names; only when the map was uploaded with geometry),
  world.json state.zones[].storeIds, db/zones.csv + db/zone_stores.csv filtered by MAP_ID (the db tables hold the
  rows of every map on the server: never read them unfiltered). Suppliers: world.json, checked against
  db/suppliers.csv rows of the same MAP_ID.

The export is untrusted data: names are copied as strings, nothing in it is executed or interpreted.
Stdlib only; run it with python3 -I.
"""
from __future__ import annotations

import argparse
import csv
import json
import sys
from pathlib import Path

CONFIG_KEYS = {  # core.GameConfig JSON name -> game.json status key
    "playingTicks": "playingTicks", "tickIntervalMs": "tickIntervalMs",
    "auctionRoundDurationSeconds": "auctionRoundDurationSeconds", "auctionPollIntervalMs": "auctionPollIntervalMs",
    "auctionBidCooldownMs": "auctionBidCooldownMs", "auctionMaxStoresPerTeam": "auctionMaxStoresPerTeam",
    "auctionMinBid": "auctionMinBid", "auctionMaxBid": "auctionMaxBid", "startingBalance": "startingBalance",
    "contractCancelPenaltyPercent": "contractCancelPenaltyPercent",
    "maxContractDurationFraction": "maxContractDurationFraction", "initialRating": "initialRating",
    "minRating": "minRating", "maxRating": "maxRating", "demandPerCustomer": "demandPerCustomer",
    "fulfillmentTarget": "fulfillmentTarget", "fulfillmentRewardScale": "fulfillmentRewardScale",
    "stockoutPenaltyScale": "stockoutPenaltyScale", "ratingDeltaScale": "ratingDeltaScale",
    "demandElasticityK": "demandElasticityK", "publicStoreVisibility": "publicStoreVisibility",
    "exposeQueuedDemand": "exposeQueuedDemand",
}


def read_csv(path: Path) -> list[dict]:
    if not path.exists():
        return []
    with path.open(newline="") as f:
        return list(csv.DictReader(f))


def convert(src: Path, name: str) -> tuple[dict, dict, list[str]]:
    world = json.loads((src / "world.json").read_text())
    status = json.loads((src / "game.json").read_text())["status"]
    map_id = int(world["map"]["mapId"])
    notes: list[str] = []

    stores = world["stores"]
    by_id = {int(s["id"]): s for s in stores}
    if len(by_id) != len(stores):
        raise SystemExit("duplicate store ids in world.json")
    names = [str(s["name"]) for s in stores]
    if len(set(names)) != len(names):
        raise SystemExit("duplicate store names in world.json")

    # Zones: name -> (population, set of store names), from every source available.
    sources: dict[str, dict[str, tuple[int, frozenset]]] = {}
    data = world["map"].get("data")
    if data:
        zp = {str(z["name"]): int(z["population"]) for z in data["zones"]}
        members: dict[str, set] = {z: set() for z in zp}
        shelf_md = {}
        for s in data["stores"]:
            shelf_md[str(s["name"])] = int(s["shelfCapacity"])
            for z in s["zones"]:
                members[str(z)].add(str(s["name"]))
        sources["map.data"] = {z: (zp[z], frozenset(members[z])) for z in zp}
        for n in names:
            if shelf_md.get(n) != int(next(s for s in stores if s["name"] == n)["shelfCapacity"]):
                raise SystemExit(f"shelf of {n!r} differs between map.data and stores")
    state_zones = world["state"]["zones"]
    if state_zones and all("storeIds" in z for z in state_zones):
        sources["state.zones"] = {str(z["name"]): (int(z["population"]),
                                                   frozenset(str(by_id[int(i)]["name"]) for i in z["storeIds"]))
                                  for z in state_zones}
    dbz = [r for r in read_csv(src / "db" / "zones.csv") if int(r["MAP_ID"]) == map_id]
    if dbz:
        zone_ids = {int(r["ID"]): r for r in dbz}
        mem: dict[int, set] = {i: set() for i in zone_ids}
        for r in read_csv(src / "db" / "zone_stores.csv"):
            zi, si = int(r["ZONE_ID"]), int(r["STORE_ID"])
            if zi in zone_ids:
                if si not in by_id:
                    raise SystemExit(f"db zone {zi} lists store {si}, not in world.json")
                mem[zi].add(str(by_id[si]["name"]))
        sources["db"] = {str(zone_ids[i]["NAME"]): (int(zone_ids[i]["POPULATION"]), frozenset(mem[i]))
                         for i in zone_ids}
    if not sources:
        raise SystemExit("no zone membership in this export")
    first = next(iter(sources))
    for k, v in sources.items():
        if v != sources[first]:
            raise SystemExit(f"zone data differs between {first} and {k}")
    notes.append("zones from " + ", ".join(sources) + " (identical)")
    zones = sources[first]

    # Zone order: as the state lists them (else map.data / db order); member order: the store list's.
    order = [str(z["name"]) for z in state_zones] if state_zones else list(zones)
    order += [z for z in zones if z not in order]
    mapdef_zones = [{"name": z, "population": zones[z][0], "stores": [n for n in names if n in zones[z][1]]}
                    for z in order]

    sups = [{"name": str(s["name"]), "pricePerUnit": int(s["pricePerUnit"]), "capacityPerTick": int(s["capacityPerTick"])}
            for s in world["suppliers"]]
    for s in world["suppliers"]:
        if (s.get("productCategory"), s.get("qualityTier")) != ("PRODUCE", "STANDARD"):
            notes.append(f"supplier {s['name']!r} is {s.get('productCategory')}/{s.get('qualityTier')}")
    dbs = [r for r in read_csv(src / "db" / "suppliers.csv") if int(r["MAP_ID"]) == map_id]
    if dbs:
        a = sorted((str(r["NAME"]), int(r["PRICE_PER_UNIT"]), int(r["CAPACITY_PER_TICK"])) for r in dbs)
        b = sorted((s["name"], s["pricePerUnit"], s["capacityPerTick"]) for s in sups)
        if a != b:
            raise SystemExit("suppliers differ between world.json and db/suppliers.csv")
        notes.append("suppliers checked against db/suppliers.csv")

    mapdef = {"name": name,
              "stores": [{"name": str(s["name"]), "shelfCapacity": int(s["shelfCapacity"])} for s in stores],
              "zones": mapdef_zones, "suppliers": sups}
    served = {n for z in mapdef_zones for n in z["stores"]}
    if served != set(names):
        notes.append(f"{len(set(names) - served)} stores serve no zone")

    cfg = {k: status[v] for k, v in CONFIG_KEYS.items() if v in status}
    cfg["auctionStrategy"] = "SEQUENTIAL"  # not in game.json; the trial auction ran one store at a time (auction_rounds)
    teams = status.get("participatingTeams", [])
    config = {"config": cfg, "houses": len(teams), "activeHouses": sum(1 for t in teams if t.get("active")),
              "source": {"mapId": map_id, "mapName": status.get("mapName"), "gameName": status.get("gameName"),
                         "competitionLabel": status.get("competitionLabel")}}
    return mapdef, config, notes


def convert_db(src: Path, map_id: int, name: str) -> tuple[dict, list[str]]:
    """A map that is only in the db tables (another map on the same server, e.g. one no exported game used):
    zones of MAP_ID, their stores (db/stores.csv has no MAP_ID: a store belongs to the map of its zones), suppliers
    of MAP_ID. Stores and zones in id order."""
    db = src / "db"
    zones = {int(r["ID"]): r for r in read_csv(db / "zones.csv") if int(r["MAP_ID"]) == map_id}
    if not zones:
        raise SystemExit(f"no zones with MAP_ID {map_id} in {db}")
    stores = {int(r["ID"]): r for r in read_csv(db / "stores.csv")}
    mem: dict[int, list[int]] = {i: [] for i in zones}
    for r in read_csv(db / "zone_stores.csv"):
        if int(r["ZONE_ID"]) in zones:
            mem[int(r["ZONE_ID"])].append(int(r["STORE_ID"]))
    ids = sorted({s for v in mem.values() for s in v})
    names = [str(stores[i]["NAME"]) for i in ids]
    if len(set(names)) != len(names):
        raise SystemExit("duplicate store names")
    mapdef = {"name": name,
              "stores": [{"name": str(stores[i]["NAME"]), "shelfCapacity": int(stores[i]["SHELF_CAPACITY"])} for i in ids],
              "zones": [{"name": str(zones[z]["NAME"]), "population": int(zones[z]["POPULATION"]),
                         "stores": [str(stores[i]["NAME"]) for i in sorted(mem[z])]} for z in sorted(zones)],
              "suppliers": [{"name": str(r["NAME"]), "pricePerUnit": int(r["PRICE_PER_UNIT"]),
                             "capacityPerTick": int(r["CAPACITY_PER_TICK"])}
                            for r in sorted(read_csv(db / "suppliers.csv"), key=lambda r: int(r["ID"]))
                            if int(r["MAP_ID"]) == map_id]}
    return mapdef, [f"db only, MAP_ID {map_id} (no game settings: no exported game played it)"]


def main() -> None:
    ap = argparse.ArgumentParser(description=__doc__, formatter_class=argparse.RawDescriptionHelpFormatter)
    ap.add_argument("export", type=Path)
    ap.add_argument("--name", required=True, help="map name (core.MapDef name, map.yaml name)")
    ap.add_argument("--out", type=Path, required=True, help="output core.MapDef JSON")
    ap.add_argument("--db-map-id", type=int, default=0,
                    help="convert another map of the server from the db tables only (no .config.json)")
    a = ap.parse_args()
    if a.db_map_id:
        mapdef, notes = convert_db(a.export, a.db_map_id, a.name)
        config = None
    else:
        mapdef, config, notes = convert(a.export, a.name)
    a.out.parent.mkdir(parents=True, exist_ok=True)
    # Same layout as bot/cmd/mapgen's writeJSON (json.MarshalIndent with one space).
    a.out.write_text(json.dumps(mapdef, indent=1, ensure_ascii=False))
    if config is not None:
        cfg_path = a.out.with_name(a.out.name.removesuffix(".json") + ".config.json")
        cfg_path.write_text(json.dumps(config, indent=1, ensure_ascii=False) + "\n")
    pop = sum(z["population"] for z in mapdef["zones"])
    cap = sum(s["capacityPerTick"] for s in mapdef["suppliers"])
    print(f"{a.out}: {len(mapdef['zones'])} zones, {len(mapdef['stores'])} stores, {len(mapdef['suppliers'])} suppliers, "
          f"population {pop}, capacity {cap} (cap/(pop*1.5) = {cap / (pop * 1.5):.3f}); {'; '.join(notes)}",
          file=sys.stderr)


if __name__ == "__main__":
    main()
