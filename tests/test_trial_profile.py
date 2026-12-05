"""arena/trial/profile.py on a tiny synthetic game export (same file layout as the organizers' admin export)."""
import importlib.util
import json
from pathlib import Path

# arena/trial/profile.py shares its name with the stdlib profiler: load it by path under another name
_SPEC = importlib.util.spec_from_file_location(
    "trial_profile", Path(__file__).resolve().parent.parent / "arena" / "trial" / "profile.py")
trial_profile = importlib.util.module_from_spec(_SPEC)
_SPEC.loader.exec_module(trial_profile)


def csv_text(header, rows):
    q = lambda v: '"%s"' % v if v != "" else ""  # noqa: E731
    return "\n".join([",".join('"%s"' % h for h in header)] + [",".join(q(v) for v in r) for r in rows]) + "\n"


def make_game(root: Path):
    db = root / "db"
    db.mkdir(parents=True)
    teams = [{"teamId": 1, "name": "Team A 1", "active": True}, {"teamId": 2, "name": "Team A 2", "active": True}]
    status = {"gameId": 7, "gameName": "Tiny", "mapId": 3, "startingBalance": 100000, "tickIntervalMs": 1000,
              "playingTicks": 10, "auctionRoundDurationSeconds": 5, "auctionMaxStoresPerTeam": 1,
              "maxContractDurationFraction": 0.5, "contractCancelPenaltyPercent": 20, "participatingTeams": teams,
              "startedAt": "2026-12-05T10:00:15Z"}
    (root / "game.json").write_text(json.dumps({"status": status}))
    (root / "results.json").write_text(json.dumps({"standings": [
        {"rank": 1, "teamId": 2, "teamName": "Team A 2", "finalScore": 99400, "balance": 99200, "totalRevenue": 1800,
         "inventoryValue": 200, "contractRefundValue": 0, "ownedStores": 1},
        {"rank": 2, "teamId": 1, "teamName": "Team A 1", "finalScore": 99310, "balance": 99310, "totalRevenue": 250,
         "inventoryValue": 0, "contractRefundValue": 0, "ownedStores": 1}],
        "stores": [{"storeId": 101, "storeName": "North", "ownerTeamName": "Team A 2", "rating": 3.1,
                    "inventory": [{"quantity": 20}]},
                   {"storeId": 102, "storeName": "South", "ownerTeamName": "Team A 1", "rating": 2.9, "inventory": []}]}))
    (root / "world.json").write_text(json.dumps({
        "state": {"teamDisplayNames": {"Team A 1": "Razvan_Nord", "Team A 2": "ph0en1x 1"},
                  "stores": [{"id": 101, "name": "North"}, {"id": 102, "name": "South"}],
                  "zones": [{"id": 9, "name": "Basin", "population": 100, "storeIds": [101, 102]}]},
        "stores": [{"id": 101, "name": "North", "shelfCapacity": 50}, {"id": 102, "name": "South", "shelfCapacity": 40}],
        "suppliers": [{"id": 7, "name": "Drill", "pricePerUnit": 10, "capacityPerTick": 100}],
        "map": {"mapId": 3, "data": None}}))
    (root / "SUMMARY.md").write_text("# Tiny\n\n## Final standings\n\n| # | House | Score |\n|---|---|---|\n"
                                     "| 1 | Team A 2 | 99400 |\n| 2 | Team A 1 | 99310 |\n\n## Outposts\n")
    (db / "teams.csv").write_text(csv_text(["ID", "NAME", "DISPLAY_NAME"], [[1, "Team A 1", "Razvan_Nord"], [2, "Team A 2", "ph0en1x 1"]]))
    (db / "suppliers.csv").write_text(csv_text(["ID", "NAME", "PRICE_PER_UNIT", "CAPACITY_PER_TICK", "MAP_ID"],
                                               [[7, "Drill", 10, 100, 3], [8, "Other map", 1, 999, 2]]))
    (db / "zones.csv").write_text(csv_text(["ID", "NAME", "POPULATION", "MAP_ID"], [[9, "Basin", 100, 3], [10, "Elsewhere", 5, 2]]))
    (db / "zone_stores.csv").write_text(csv_text(["ZONE_ID", "STORE_ID"], [[9, 101], [9, 102], [10, 555]]))
    (db / "stores.csv").write_text(csv_text(["ID", "NAME", "SHELF_CAPACITY"], [[101, "North", 50], [102, "South", 40]]))
    (db / "auction_rounds.csv").write_text(csv_text(
        ["ID", "STORE_ID", "STATUS", "START_TIME", "END_TIME", "WINNER_TEAM_ID", "WINNING_BID", "GAME_ID"],
        [[1, 101, "CLOSED", "2026-12-05 12:00:00.000000", "2026-12-05 12:00:05.000000", 2, 1500, 7],
         [2, 102, "CLOSED", "2026-12-05 12:00:05.250000", "2026-12-05 12:00:10.250000", 1, 800, 7],
         [3, 101, "CLOSED", "2026-12-05 11:00:00.000000", "2026-12-05 11:00:05.000000", 1, 5, 6]]))
    (db / "auction_bids.csv").write_text(csv_text(["ID", "ROUND_ID", "TEAM_ID", "AMOUNT", "TIMESTAMP"],
                                                  [[1, 1, 1, 1000, "2026-12-05 12:00:01.000000"],
                                                   [2, 1, 2, 1500, "2026-12-05 12:00:04.000000"],
                                                   [3, 2, 1, 800, "2026-12-05 12:00:09.250000"],
                                                   [4, 3, 1, 5, "2026-12-05 11:00:01.000000"]]))
    (db / "contracts.csv").write_text(csv_text(
        ["ID", "TEAM_ID", "SUPPLIER_ID", "STORE_ID", "QUANTITY_PER_TICK", "OFFERED_PRICE", "START_TICK", "END_TICK",
         "DURATION_TICKS", "STATUS", "GAME_ID", "SUBMITTED_TICK", "CANCELLED_TICK"],
        [[1, 2, 7, 101, 20, 11, 1, 5, 5, "EXPIRED", 7, 0, ""],
         [2, 1, 7, 102, 10, 10, 2, 4, 3, "CANCELLED", 7, 1, 3]]))
    sales = []
    i = 0
    for t in range(1, 11):
        for sid, zone in ((101, 9), (102, 9)):
            i += 1
            if sid == 101 and 2 <= t <= 5:
                sales.append([i, t, sid, zone, 15, 15, 450, ""])
            elif sid == 102 and t == 4:
                sales.append([i, t, sid, zone, 10, 12, 250, ""])
            else:
                sales.append([i, t, sid, zone, 0, 0, 0, ""])
    (db / "sales.csv").write_text(csv_text(["ID", "TICK", "STORE_ID", "ZONE_ID", "ITEMS_SOLD", "ITEMS_DEMANDED", "REVENUE", "GAME_ID"], sales))
    # row 1 belongs to an older game on the same map (its tick goes backwards by ID): it must be dropped
    (db / "price_changes.csv").write_text(csv_text(["ID", "STORE_ID", "PRICE", "TICK"],
                                                   [[1, 101, 99, 9], [2, 101, 30, 0], [3, 102, 25, 0]]))
    (db / "team_results.csv").write_text(csv_text(
        ["GAME_ID", "TEAM_ID", "BALANCE", "TOTAL_REVENUE", "FINAL_SCORE", "INVENTORY_VALUE", "CONTRACT_REFUND_VALUE",
         "TEAM_NAME", "CLASSIFICATION_STATUS"],
        [[7, 1, 99310, 250, 99310, 0, 0, "Team A 1", ""], [7, 2, 99200, 1800, 99400, 200, 0, "Team A 2", ""]]))
    log = [
        "12:00:00.001 [game=7 tick=0 team=admin request=x] INFO  c.h.retail.service.GameService - game auction started: id=7",
        "12:00:01.001 [game=7 tick=0 team=Team A 1 request=a] INFO  c.h.retail.service.AuctionService - bid placed: round=1 amount=1000 store=North",
        "12:00:04.500 [game=7 tick=0 team=Team A 1 request=b] WARN  c.h.r.config.GlobalExceptionHandler - event=rule.BID_TOO_LOW total=1 suppressed=0 code=BID_TOO_LOW status=400",
        "12:00:04.501 [game=7 tick=0 team=Team A 1 request=b] WARN  c.h.r.c.GameRequestContextFilter - event=request.400 total=1 suppressed=0 method=POST route=/auction/bid status=400 elapsedMs=3 phaseStart=AUCTION phaseEnd=AUCTION streamOpen=false",
    ]
    for t in range(1, 11):
        log.append(f"12:00:{14 + t:02d}.000 [game=7 tick={t} team=game-loop request=] INFO  c.h.retail.service.SimulationEngine - "
                   f"tick={t} deliveredUnits=0 activated=0 expired=0 sold=0 revenue=0")
    log.append("12:00:15.120 [game=7 tick=1 team=Team A 1 request=c] INFO  c.h.retail.service.ContractService - "
               "contract submitted: id=2 store=102 supplier=7 qty=10 price=10 dur=3")
    (root / "server.log").write_text("\n".join(log) + "\n")
    (root / "stores_by_tick.csv").write_text(
        "tick,store_id,store,owner,rating,price,stock_after_tick,shelf,sold,demanded,revenue,total_revenue\n"
        "1,101,North,Team A 2,3.0,30,0,50,0,0,0,0\n1,102,South,Team A 1,3.0,25,0,40,0,0,0,0\n")
    (root / "teams_by_tick.csv").write_text("tick,team,score,balance,total_revenue,outposts,stock_units\n1,Team A 1,1,1,0,1,0\n")


def test_tiny_export(tmp_path, capsys):
    make_game(tmp_path)
    g, P = trial_profile.profile(tmp_path)
    assert trial_profile.check(g, P)
    H = P["houses"]
    # db rows of other games/maps are filtered out
    assert len(g.rounds) == 2 and 8 not in g.suppliers and 10 not in g.zones
    assert g.price_changes[101] == [(0, 30)]
    # money identity: start + revenue - stores - contracts + cancel refunds == balance
    assert H["Team A 2"]["outcome"]["identity_residual"] == 0
    assert H["Team A 1"]["outcome"]["identity_residual"] == 0
    assert H["Team A 1"]["supply"]["refunds"] == 160  # 2 remaining ticks x 100 x 0.8
    # stock rebuilt from contracts + sales matches results.json; a 5-tick contract delivers on ticks 2..5
    assert H["Team A 2"]["supply"]["stock_rebuild_final_minus_actual"] == [0]
    assert H["Team A 1"]["supply"]["stockout_ticks_share"] == 0.1 and H["Team A 1"]["supply"]["lost_units"] == 2
    a2, a1 = H["Team A 2"]["auction"], H["Team A 1"]["auction"]
    assert a2["wins"][0]["price"] == 1500 and a2["last_bid_t_end_ms_med"] == 1000
    assert a1["errors"] == {"BID_TOO_LOW": 1} and a1["outbid_events"] == 1 and a1["outbid_answered_share"] == 0
    assert H["Team A 1"]["api"]["submit_latency_ms_med"] == 120
    assert H["Team A 1"]["family"] == "ra7van" and H["Team A 2"]["family"] == "ph0en1x"
    assert P["engine"]["state_zones_have_storeIds"] is True
    trial_profile.print_report(g, P)
    assert "Families" in capsys.readouterr().out


def test_family_override_and_cli(tmp_path):
    make_game(tmp_path / "g")
    out = tmp_path / "p.json"
    rc = trial_profile.main([str(tmp_path / "g"), "--quiet", "--check", "--json", str(out), "--family", "id:1=diana"])
    assert rc == 0
    P = json.loads(out.read_text())
    assert P["houses"]["Team A 1"]["family"] == "diana"


def test_bids_ordered_by_id_not_timestamp(tmp_path):
    """A contended bid can be stamped before a lower-ID bid of its round (card #134): sequence by ID."""
    make_game(tmp_path)
    p = tmp_path / "db" / "auction_bids.csv"
    p.write_text(csv_text(["ID", "ROUND_ID", "TEAM_ID", "AMOUNT", "TIMESTAMP"],
                          [[1, 1, 1, 1000, "2026-12-05 12:00:01.000000"],
                           [2, 1, 2, 1200, "2026-12-05 12:00:02.000000"],
                           [3, 1, 1, 1300, "2026-12-05 12:00:03.000000"],
                           [4, 1, 2, 1500, "2026-12-05 12:00:02.500000"],  # accepted last, stamped before bid 3
                           [5, 2, 1, 800, "2026-12-05 12:00:09.250000"]]))
    g, P = trial_profile.profile(tmp_path)
    assert [b["amount"] for b in g.bids if b["round"] == 1] == [1000, 1200, 1300, 1500]
    a2 = P["houses"]["Team A 2"]["auction"]
    assert a2["inc_mode"] == 200 and a2["ratio_p25"] > 1  # timestamp order would give a raise of 300 and a "raise" below the high
