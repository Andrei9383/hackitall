"""arena/trial/scout_vs_host.py on the tiny synthetic export of test_trial_profile plus a matching scout recording."""
import json
import sys
from pathlib import Path

ROOT = Path(__file__).resolve().parent.parent
sys.path.insert(0, str(ROOT / "arena" / "trial"))
sys.path.insert(0, str(ROOT / "tests"))
import scout_vs_host as svh  # noqa: E402
from test_trial_profile import csv_text, make_game  # noqa: E402

SKEW = 600  # the host's clock runs this far ahead of the recorder's


def epoch(hms_ms):
    """'12:00:04.000' on the fixture's day -> naive epoch ms (trialdata: server local clock, tz offset 0 here)."""
    import datetime as dt
    d = dt.datetime.strptime("2026-12-05 " + hms_ms, "%Y-%m-%d %H:%M:%S.%f").replace(tzinfo=dt.timezone.utc)
    return int(d.timestamp() * 1000)


def make_export(root: Path):
    make_game(root)
    # one more accepted bid in round 1, overtaken 50 ms later: a player never sees it
    (root / "db" / "auction_bids.csv").write_text(csv_text(["ID", "ROUND_ID", "TEAM_ID", "AMOUNT", "TIMESTAMP"], [
        [1, 1, 1, 1000, "2026-12-05 12:00:01.000000"],
        [2, 1, 1, 1200, "2026-12-05 12:00:03.950000"],
        [3, 1, 2, 1500, "2026-12-05 12:00:04.000000"],
        [4, 2, 1, 800, "2026-12-05 12:00:09.250000"],
        [5, 3, 1, 5, "2026-12-05 11:00:01.000000"]]))


def make_scout(path: Path):
    recs = []

    def add(t, **kw):
        recs.append(dict(t=t - SKEW, **kw))

    def auction(t, rid, store, ends, high, leader, status="OPEN", outcome=None):
        add(t, kind="sse", event="auction", data={"roundId": rid, "storeName": store, "shelfCapacity": 50,
                                                  "currentHighBid": high, "currentLeader": leader, "endsAtEpochMs": ends,
                                                  "status": status, "zoneNames": ["Basin"], "winOutcome": outcome})
    # LOBBY/AUCTION leaderboard: a registered house that never plays is listed too
    add(epoch("11:59:59.000"), kind="rest", path="/leaderboard", status=200, ms=5, data=[
        {"teamName": "Team A 1", "balance": 100000, "totalRevenue": 0},
        {"teamName": "Team A 2", "balance": 100000, "totalRevenue": 0},
        {"teamName": "Ghost 1", "balance": 0, "totalRevenue": 0}])
    e1, e2 = epoch("12:00:05.000"), epoch("12:00:10.250")
    auction(epoch("12:00:00.050"), 1, "North", e1, 0, None)
    auction(epoch("12:00:01.100"), 1, "North", e1, 1000, "Team A 1")
    auction(epoch("12:00:04.120"), 1, "North", e1, 1500, "Team A 2")  # 1200 was overtaken within the poll
    auction(epoch("12:00:05.030"), 1, "North", e1, 1500, "Team A 2", "CLOSED", "HIGH_BIDDER")
    auction(epoch("12:00:05.300"), 2, "South", e2, 0, None)
    auction(epoch("12:00:09.400"), 2, "South", e2, 800, "Team A 1")
    auction(epoch("12:00:10.280"), 2, "South", e2, 800, "Team A 1", "CLOSED", "HIGH_BIDDER")
    add(epoch("12:00:12.000"), kind="rest", path="/leaderboard", status=200, ms=5, data=[
        {"teamName": "Team A 1", "balance": 99200, "totalRevenue": 0},
        {"teamName": "Team A 2", "balance": 98500, "totalRevenue": 0}])
    # PLAYING: balance(k) = after-auction cash - contracts signed before tick k + refunds before k + revenue to k
    sales = {"Team A 2": {t: 450 for t in range(2, 6)}, "Team A 1": {4: 250}}
    gross = {"Team A 2": {0: 1100}, "Team A 1": {1: 300}}
    refunds = {"Team A 1": {3: 160}}
    start = {"Team A 1": 99200, "Team A 2": 98500}
    for k in range(1, 11):
        tick_t = epoch(f"12:00:{14 + k:02d}.000") + 40  # 40 ms after the server's tick line
        lb = []
        for tm in ("Team A 1", "Team A 2"):
            rev = sum(v for t, v in sales[tm].items() if t <= k)
            bal = start[tm] + rev - sum(v for t, v in gross[tm].items() if t < k) + sum(v for t, v in refunds.get(tm, {}).items() if t < k)
            inv = 200 if (tm, k) == ("Team A 2", 10) else 0  # results.json: Team A 2 ends with 200 of stock value
            lb.append({"teamName": tm, "score": bal + inv, "balance": bal, "totalRevenue": rev, "classificationStatus": None})
        add(tick_t, kind="sse", event="tick", data={"tick": k, "phase": "PLAYING", "leaderboard": lb})
        add(tick_t + 5, kind="sse", event="zone-stats", data={"zones": [{"zoneId": 9, "zoneName": "Basin", "stores": [
            {"storeId": 101, "storeName": "North", "rating": 3.0, "ownerTeam": "Team A 2"},
            {"storeId": 102, "storeName": "South", "rating": 3.0, "ownerTeam": "Team A 1"}]}]})
        used = (20 if 1 <= k <= 4 else 0) + (10 if k == 2 else 0)
        add(tick_t + 20, kind="rest", path="/suppliers", status=200, ms=3,
            data=[{"id": 7, "name": "Drill", "pricePerUnit": 10, "capacityPerTick": 100, "usedCapacity": used}])
        if k == 1:  # Team A 1 signs at tick 1, 120 ms after the tick line: a poll at +200 ms sees the drop
            lb2 = [{"teamName": x["teamName"], "balance": x["balance"] - (300 if x["teamName"] == "Team A 1" else 0)} for x in lb]
            add(tick_t + 160, kind="rest", path="/leaderboard", status=200, ms=2, data=lb2)
    add(epoch("12:00:15.500"), kind="act", path="/contracts", method="POST", status=400, ms=9,
        req={"durationTicks": 1000}, data={"error": "Contract duration must not exceed the limit of 5 ticks"})
    path.write_text("\n".join(json.dumps(r) for r in recs) + "\nnot json\n")


def test_scout_vs_host(tmp_path, capsys):
    make_export(tmp_path / "g")
    make_scout(tmp_path / "s.jsonl")
    g, R = svh.compare(tmp_path / "g", tmp_path / "s.jsonl")
    S = R["standings"]
    assert S["exact"] == 2 and S["n"] == 2 and S["phantom_houses"] == ["Ghost 1"]
    A = R["auction"]
    assert A["true_bids"] == 4 and A["seen_bids"] == 3
    assert A["missed"] == [{"round": 1, "team": "Team A 1", "amount": 1200, "overtaken_after_ms": 50, "overtaken_by": "Team A 2"}]
    assert A["winners_ok"] == 2 and A["prices_ok"] == 2
    # raw timing is off by about the skew; the opening-event correction brings it to the poll delay
    assert 400 <= A["left_error_raw_ms"]["med"] <= 600
    assert abs(A["left_error_fixed_ms"]["med"]) <= 120
    assert A["bid_too_low_events_in_game"] == 1
    P = R["spend"]
    assert P["exact_ticks"] == P["ticks"] == 3 and not P["wrong"]
    row = {r["team"]: r for r in P["rows"]}["Team A 1"]
    assert row["cancels"] == 1 and row["refunds"] == 160 and row["scout_refunds"] == 160
    assert R["decompose"]["dur_cap_scout_raw"] == 5
    assert R["ratings"]["owner_mismatch"] == 0
    assert R["unreadable"] == 1
    lat = {r["team"]: r for r in R["latency"]["rows"]}
    assert lat["Team A 1"]["visible_at_first_poll"] == 1.0 and lat["Team A 1"]["server_latency_med_ms"] == 120
    svh.print_report(R)
    out = capsys.readouterr().out
    assert "Host truth vs scout" in out and "missed: r1 Team A 1 1200" in out


def test_cli_json(tmp_path):
    make_export(tmp_path / "g")
    make_scout(tmp_path / "s.jsonl")
    out = tmp_path / "r.json"
    assert svh.main([str(tmp_path / "g"), str(tmp_path / "s.jsonl"), "--quiet", "--json", str(out)]) == 0
    assert json.loads(out.read_text())["auction"]["seen_share"] == 0.75


def test_score_report(tmp_path, capsys):
    """--report: scoutreport's own --json digest (card #140) scored against the export."""
    make_export(tmp_path / "g")
    make_scout(tmp_path / "s.jsonl")
    # true ms before the end: round 1 bids at 01.000 and 04.000 (end 05.000) -> 4000 and 1000; round 2 at 09.250 -> 1000
    digest = {"durCap": 5, "gameTicks": [50, 59], "replayTicks": [], "phantoms": ["Ghost 1"], "houses": ["Team A 2", "Team A 1"],
              "rounds": [{"id": 1, "index": 0, "timing": "open+close", "clockStep": 0, "obs": [
                  {"leader": "Team A 1", "amount": 1000, "t": 0, "left": 4050, "atClose": False, "lo": 0, "hi": 0},
                  {"leader": "Team A 2", "amount": 1500, "t": 0, "left": 900, "atClose": False, "lo": 0, "hi": 0}]},
                  {"id": 2, "index": 1, "timing": "open+close", "clockStep": -1400, "obs": [
                      {"leader": "Team A 1", "amount": 800, "t": 0, "left": 1500, "atClose": False, "lo": 900, "hi": 2300}]}],
              "spends": {"Team A 2": [{"Tick": 1, "Amount": 1100}], "Team A 1": [{"Tick": 2, "Amount": 300}, {"Tick": 4, "Amount": -160}]},
              "latency": {}, "shelves": {}}
    rep = tmp_path / "rep.json"
    rep.write_text(json.dumps(digest))
    out = tmp_path / "r.json"
    assert svh.main([str(tmp_path / "g"), str(tmp_path / "s.jsonl"), "--report", str(rep), "--json", str(out)]) == 0
    Q = json.loads(out.read_text())["report"]
    T = Q["timing"]
    assert T["after_no_step_ms"]["n"] == 2 and T["after_no_step_ms"]["mae"] == 75.0
    assert T["after_step_rounds_ms"]["n"] == 1 and T["step_range_inside"] == 1 and T["step_rounds_flagged"] == 1
    C = Q["duration_cap"]
    assert C["before"] is None and C["after"] == 5  # the 32-character Clean() cut the number off
    P = Q["spend"]
    assert P["after_exact"] == P["after_ticks"] == 3 and P["net_refunds_lower_bound_every_house"]
    assert P["report_buy_ticks"] == 2 and P["drill_matches_after"] == 0
    H = Q["houses"]
    assert H["true_phantoms"] == ["Ghost 1"] and H["after_profiled_not_in_game"] == [] and H["after_phantoms_named"] == ["Ghost 1"]
    text = capsys.readouterr().out
    assert "scoutreport --json vs host truth" in text and "Duration cap / game length: truth cap" in text


def test_go_clean_cuts_the_cap():
    msg = "Contract duration must not exceed the limit of 50 ticks"
    assert svh.go_clean(msg) == "Contract duration must not excee"
    assert svh.go_clean("a  [b](c)  d") == "a bc d"
