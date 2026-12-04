"""arena/report.py: leak report and paired A/B comparison on small synthetic league lines."""
import json
import subprocess
import sys
from pathlib import Path

REPO = Path(__file__).resolve().parents[1]
sys.path.insert(0, str(REPO / "arena"))
import report  # noqa: E402

LINEUP = "spice:1+rival:2"


def house(name, strategy, score, rank, cancel=0, stores=1):
    tel = {"auctionSpend": 1000, "contractSpend": 5000, "refunds": 500, "cancelPenalty": cancel, "expiredInQueue": 0,
           "delivered": 400, "overflow": 10, "sold": 380, "willing": 400, "stockoutTicks": 3, "zeroDemandTicks": 1,
           "freeUnits": 0, "queuedTicks": 2, "rejected": 0, "panics": 0, "finalRating": 3.5, "deliveryValue": 4000}
    sr = [{"name": f"{name}-s", "zones": 1, "shelf": 100, "customers": 50, "paid": 1000, "supply": 4500,
           "revenue": score - 100000 + 5500, "endRefund": 0, "stockValue": 0, "endStock": 20, "profit": score - 100000,
           "sold": 380, "willing": 400, "pool": 800, "delivered": 400, "overflow": 10, "deliveryValue": 4000,
           "stockoutTicks": 3, "zeroDemandTicks": 1, "soldTicks": 40, "rating": 3.5, "leaderRating": 4.0}]
    return {"name": name, "strategy": strategy, "score": score, "rank": rank, "stores": stores,
            "class": "" if stores else "DNQ", "revenue": score - 100000 + 5500, "telemetry": tel,
            "storeResults": sr if stores else None}


def game(i, our_score, cancel=0, lineup=LINEUP):
    hs = [house("spice-1", lineup.split("+")[0].rsplit(":", 1)[0], our_score, 0, cancel),
          house("rival-1", "rival", 200000, 0), house("rival-2", "rival", 150000, 0)]
    for r, h in enumerate(sorted(hs, key=lambda h: -h["score"])):
        h["rank"] = r + 1
    return {"game": i, "seed": 10 + i, "map": f"finals40-{i % 3 + 1:02d}",
            "replay": f"league --lineup={lineup} --ticks=500 --seed 10 --only {i}",
            "config": {"playingTicks": 500 if i % 2 else 50, "auctionStrategy": "SEQUENTIAL",
                       "auctionMaxStoresPerTeam": 2, "startingBalance": 100000, "demandPerCustomer": 1.5},
            "houses": hs, "rounds": [{"store": f"S{k}", "zones": 1, "winner": "x", "price": 600 + k, "bids": 2}
                                     for k in range(3)],
            "ticks": 50, "wholesale": 20.0, "minPrice": 15, "reservation": 60.0}


def write(path, games):
    path.write_text("".join(json.dumps(g) + "\n" for g in games))
    return str(path)


def test_report_sections_and_us_from_lineup(tmp_path):
    f = write(tmp_path / "a.jsonl", [game(i, 120000 + 10000 * i, cancel=300) for i in range(8)])
    text = report.report([f], None, worst=3)
    assert text.startswith("# Leak report: spice")
    for section in ("## Standings by strategy", "## Us by scenario family", "## Who beats us", "## Leak table",
                    "The 3 worst games"):
        assert section in text
    assert "--seed 10 --games 8 --out games.jsonl" in text  # regenerate command
    assert "| cancel penalties | 300 |" in text
    assert "overpay vs cheapest store sold with as many zones | 400 |" in text  # paid 1000, cheapest 600
    assert "short (≤100)" in text and "long (>300)" in text
    assert "--only 0`" in text  # worst game (lowest score) with its replay command


def test_compare_pairs_games_and_finds_the_difference(tmp_path):
    a = write(tmp_path / "a.jsonl", [game(i, 120000 + 1000 * (i % 2), cancel=500) for i in range(10)])
    b = write(tmp_path / "b.jsonl", [game(i, 130000 + 1000 * (i % 2), cancel=100,
                                          lineup="spice@x.json:1+rival:2") for i in range(10)])
    text = report.compare(a, b, None, None)
    assert "10 paired games" in text
    assert "| score | 120,500 | 130,500 | **10,000 ± 0** | 100% |" in text
    assert "| cancel penalties | 500 | 100 | **-400 ± 0** | 0% |" in text
    same = report.compare(a, a, None, None)
    assert "| score | 120,500 | 120,500 | 0 ± 0 | 0% |" in same


def test_cli_and_arena_results(tmp_path):
    run = tmp_path / "seed3"
    run.mkdir()
    (run / "results.json").write_text(json.dumps({
        "houses": [{"name": "us-1", "kind": "us", "flags": []}, {"name": "zoo-2", "kind": "zoo-x", "flags": []}],
        "results": {"standings": [
            {"teamName": "zoo-2", "finalScore": 300000, "rank": 1, "ownedStores": 2, "totalRevenue": 9},
            {"teamName": "us-1", "finalScore": 200000, "rank": 2, "ownedStores": 2, "totalRevenue": 8}]}}))
    out = tmp_path / "r.md"
    subprocess.run([sys.executable, str(REPO / "arena" / "report.py"), str(run), "--us", "us", "--out", str(out)],
                   check=True, capture_output=True)
    text = out.read_text()
    assert "No telemetry in this input" in text
    assert "| zoo-x | 1 | 100% |" in text
