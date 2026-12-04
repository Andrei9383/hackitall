"""arena/gauntlet.py without Go: lineups, finding "us", pairing, causes and metrics on small synthetic JSONL."""
import json
import sys
from pathlib import Path

import pytest

sys.path.insert(0, str(Path(__file__).resolve().parent.parent / "arena"))
import gauntlet as g  # noqa: E402


def store(name, customers, paid, profit=100_000, rating=4.0, stockout=0, shield=0):
    return {"name": name, "customers": customers, "paid": paid, "profit": profit, "rating": rating,
            "stockoutTicks": stockout, "zeroDemandTicks": shield}


def game(i, score, rank=2, stores=None, us="spice-1", extra=()):
    stores = [store("A", 300, 40_000), store("B", 200, 30_000)] if stores is None else stores
    houses = [{"name": us, "strategy": "spice", "score": score, "rank": rank, "stores": len(stores),
               "storeResults": stores}]
    houses += [{"name": n, "strategy": n.rsplit("-", 1)[0], "score": 1, "rank": 9, "stores": 1} for n in extra]
    return {"game": i, "map": f"m{i}", "replay": f"league --only {i}", "houses": houses}


def write(path, games):
    path.write_text("".join(json.dumps(x) + "\n" for x in games))
    return path


def test_lineups(tmp_path, monkeypatch):
    monkeypatch.chdir(tmp_path)
    (tmp_path / "p.json").write_text("{}")
    assert g.us_entry("spice") == ("spice", "spice")
    assert g.us_entry("spice:1") == ("spice", "spice")
    entry, name = g.us_entry("spice@p.json")
    assert name == "spice" and entry == f"spice@{tmp_path / 'p.json'}"
    ctl = g.lineup("control", "spice")
    assert ctl.startswith("spice:1+vanilla-gemini-v2:5+vanilla-opus-v2:5+")
    assert ctl.endswith("+sniper:1")
    assert "+whale:4+vanilla-opus-v2:1+" in g.lineup("whale", "spice")
    assert f"+spice@{tmp_path / 'p.json'}:4+vanilla-opus-v2:1+" in g.lineup("mirror", "spice@p.json")
    assert g.us_name("spice@p.json:1") == "spice-1"


def test_load_finds_us_and_refuses_duplicate_names(tmp_path):
    ok = write(tmp_path / "a.jsonl", [game(0, 100, extra=["spice-2", "spice-3"]), game(1, 200)])
    recs = g.load(ok, "spice-1")
    assert recs[0]["score"] == 100 and recs[1]["score"] == 200 and not recs[0]["dnq"]
    dup = write(tmp_path / "b.jsonl", [game(0, 100, extra=["spice-1"])])
    with pytest.raises(SystemExit):
        g.load(dup, "spice-1")


def test_pair_and_summary():
    ctl = {0: {"score": 1000, "rank": 1, "dnq": False}, 1: {"score": 2000, "rank": 2, "dnq": False},
           2: {"score": 500, "rank": 3, "dnq": False}}
    room = {0: {"score": 700, "rank": 4, "dnq": False}, 1: {"score": 2200, "rank": 1, "dnq": False},
            3: {"score": 1, "rank": 20, "dnq": True}}
    ps = g.pair(ctl, room)
    assert ps == [(0, pytest.approx(-0.3)), (1, pytest.approx(0.1))]  # game 2 and 3 are not in both rooms
    s = g.summary(room, ps)
    assert s["mean"] == pytest.approx(-0.1)
    assert s["tail"] == 1 and s["worst"][0] == 0
    assert s["dnq"] == pytest.approx(1 / 3) and s["rank"] == pytest.approx(25 / 3)


def test_classify_stores_vs_operations():
    ctl = {"stores": [store("A", 300, 40_000), store("B", 200, 30_000)]}
    junk = {"stores": [store("C", 150, 90_000), store("D", 100, 5_000)]}  # 250 < 0.7 x 500 customers
    cause, detail = g.classify(ctl, junk)
    assert cause == "stores" and "customers 250 vs 500" in detail and "95,000 vs 70,000" in detail
    dnq = {"stores": []}
    assert g.classify(ctl, dnq)[0] == "stores"
    ops = {"stores": [store("A", 300, 40_000, profit=5_000, rating=1.2, stockout=40, shield=3),
                      store("B", 200, 30_000)]}
    cause, detail = g.classify(ctl, ops)
    assert cause == "operations"
    assert "worst store A" in detail and "rating 1.20 vs 4.00" in detail and "stockout ticks 40 vs 0" in detail
    assert "shield ticks 3 vs 0" in detail


def test_metrics_and_report(tmp_path):
    r = lambda score, dnq=False: {"score": score, "rank": 3, "dnq": dnq, "map": "m", "stores": [], "replay": ""}
    results = {
        (500, "control"): {0: r(1000), 1: r(1000)},
        (500, "whale"): {0: r(500), 1: r(1100)},     # mean -0.2, one tail game, worst -0.5
        (500, "pulse"): {0: r(900), 1: r(0, True)},  # mean -0.55, one tail game (-1.0), one DNQ
    }
    m = g.metrics(results)
    assert m["gauntlet_mean_min"] == pytest.approx(-0.55)
    assert m["gauntlet_tail_games"] == 2
    assert m["gauntlet_worst"] == pytest.approx(-1.0)
    assert m["gauntlet_dnq"] == pytest.approx(1 / 6)
    worst = g.worst_games(results)
    assert [(t, room, i) for _, t, room, i in worst] == [(500, "pulse", 1), (500, "whale", 0), (500, "pulse", 0)]
    out = "\n".join(g.report(results, [500], ["whale", "pulse"]))
    assert "LAB_METRIC gauntlet_tail_games=2" in out and "LAB_METRIC gauntlet_worst=-1.0000" in out
    assert "whale" in out and "-20.0%" in out and "stores: customers 0 vs 0" not in out.split("worst games:")[0]


def test_room_labels():
    assert g.label("whale") == "whale"
    assert g.label("jammer@/x/y/late.json") == "jammer@late"
    assert g.stem("jammer@/x/y/late.json", 50) == "jammer@late-T50"
    assert "+jammer@/x/late.json:4+vanilla-opus-v2:1+" in g.lineup("jammer@/x/late.json", "spice")
