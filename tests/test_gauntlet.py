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


def test_ab_pairing_interval_and_tails(tmp_path):
    # baseline: control 1000 in both games, whale 1000/600; us: control 1100/900, whale 500/660
    files = {
        ("base", "control"): [game(0, 1000), game(1, 1000)],
        ("base", "whale"): [game(0, 1000), game(1, 600, extra=["spice-2"])],
        ("us", "control"): [game(0, 1100), game(1, 900)],
        ("us", "whale"): [game(0, 500, rank=7), game(1, 660, stores=[]), game(2, 1)],  # game 2: not in the baseline
    }
    res = {"us": {}, "base": {}}
    for (side, room), games in files.items():
        res[side][(500, room)] = g.load(write(tmp_path / f"{side}-{room}.jsonl", games), "spice-1")
    us, base = res["us"], res["base"]

    ctl = g.ab_row(us[(500, "control")], base[(500, "control")], base[(500, "control")])
    assert ctl["n"] == 2 and ctl["mean"] == pytest.approx(0.0)
    assert ctl["lo"] == pytest.approx(-g.t95(1) * 0.1) and ctl["hi"] == pytest.approx(g.t95(1) * 0.1)
    assert ctl["us_tail"] == 0 and ctl["base_tail"] == 0

    wh = g.ab_row(us[(500, "whale")], base[(500, "whale")], base[(500, "control")])
    assert wh["n"] == 2 and wh["mean"] == pytest.approx((-0.5 + 0.1) / 2)  # paired on games 0 and 1 only
    assert wh["lo"] == pytest.approx(-0.2 - 12.706 * 0.3) and wh["hi"] == pytest.approx(-0.2 + 12.706 * 0.3)
    # one reference: the baseline's control (1000, 1000): us 500, 660, 1 -> -50 %, -34 %, game 2 has no control
    assert wh["us_tail"] == 2 and wh["base_tail"] == 1  # baseline 600 -> -40 %
    assert wh["us_dnq"] == pytest.approx(1 / 3) and wh["base_dnq"] == 0
    assert wh["us_rank"] == pytest.approx((7 + 2 + 2) / 3)

    m = g.ab_metrics(us, base)
    assert m["ab_mean"] == pytest.approx(-0.1) and m["ab_mean_min"] == pytest.approx(-0.2)
    assert m["ab_tail_us"] == 2 and m["ab_tail_base"] == 1 and m["ab_dnq"] == pytest.approx(1 / 5)
    out = "\n".join(g.ab_report(us, base, [500], ["whale"]))
    assert "LAB_METRIC ab_mean=-0.1000" in out and "LAB_METRIC ab_tail_base=1" in out
    rows = {line.split()[0]: line for line in out.splitlines() if line.startswith(("control", "whale"))}
    assert "+0.0%" in rows["control"] and "-20.0%" in rows["whale"]


def test_interval():
    assert g.interval([]) == (0.0, None, None)
    assert g.interval([0.3]) == (0.3, None, None)
    m, lo, hi = g.interval([0.1] * 8)
    assert (m, lo, hi) == (pytest.approx(0.1), pytest.approx(0.1), pytest.approx(0.1))
    assert g.t95(1) == 12.706 and g.t95(11) == 2.228 and g.t95(500) == 1.96


def test_main_baseline_plays_once_when_identical(tmp_path, monkeypatch, capsys):
    calls = []

    def fake_run(exe, room, t, a, out, workers, us=None, prefix="", tick0="classic"):
        calls.append((str(exe), us, prefix, room))
        score = 1000 if prefix else 1100  # the baseline scores 1000, us 1100, in every room
        return write(out / f"{prefix}{g.stem(room, t)}.jsonl", [game(0, score), game(1, score)])

    monkeypatch.setattr(g, "run_room", fake_run)
    base = ["--rooms", "whale", "--games", "2", "--workers", "1", "--league-bin", "/x/league"]
    g.main(base + ["--out", str(tmp_path / "a"), "--us", "spice", "--baseline", "spice:1"])
    assert len(calls) == 2 and all(p == "" for _, _, p, _ in calls)
    out = capsys.readouterr().out
    assert "played once" in out and "LAB_METRIC ab_mean=0.0000" in out

    calls.clear()
    monkeypatch.setattr(sys, "argv", ["gauntlet.py"] + base + ["--out", str(tmp_path / "b"), "--us", "spice"])
    monkeypatch.setenv("LAB_PARAM_BASELINE", "spice")
    monkeypatch.setenv("LAB_PARAM_BASELINE_LEAGUE_BIN", "/y/league")
    g.main()
    assert sorted((e, p, r) for e, _, p, r in calls) == [("/x/league", "", "control"), ("/x/league", "", "whale"),
                                                        ("/y/league", "base-", "control"), ("/y/league", "base-", "whale")]
    out = capsys.readouterr().out
    assert "baseline league /y/league" in out and "LAB_METRIC ab_mean=0.1000" in out
    assert "LAB_METRIC ab_mean_min=0.1000" in out and "LAB_METRIC gauntlet_mean_min=0.0000" in out


def test_main_without_baseline_has_no_ab(tmp_path, monkeypatch, capsys):
    monkeypatch.setattr(g, "run_room", lambda exe, room, t, a, out, workers, us=None, prefix="", tick0="classic":
                        write(out / f"{g.stem(room, t)}.jsonl", [game(0, 1000)]))
    g.main(["--rooms", "whale", "--games", "1", "--workers", "1", "--league-bin", "/x/league", "--out", str(tmp_path)])
    out = capsys.readouterr().out
    assert "LAB_METRIC gauntlet_mean_min=0.0000" in out and "A/B" not in out and "ab_" not in out


def test_total_change_and_interval():
    base = {0: {"score": 1000}, 1: {"score": 3000}, 2: {"score": 5}}
    us = {0: {"score": 1100}, 1: {"score": 2700}}  # game 2 only in base
    assert g.total_change(base, us) == pytest.approx((3800 - 4000) / 4000)
    tot, lo, hi = g.total_interval([(1100, 1000), (2700, 3000)])
    assert tot == pytest.approx(-100 / 2000)  # mean diff -100 over mean base 2000
    h = g.t95(1) * (((100 + 100) ** 2 + (-300 + 100) ** 2) / 1 / 2) ** 0.5 / 2000
    assert lo == pytest.approx(tot - h) and hi == pytest.approx(tot + h)
    assert g.total_interval([]) == (0.0, None, None)
    assert g.total_interval([(10, 8)])[1] is None


def test_pooled_pairs_sum_rooms_per_game():
    r = lambda s: {"score": s}
    us = {(500, "control"): {0: r(10), 1: r(20)}, (500, "whale"): {0: r(5), 1: r(1), 2: r(9)}, (50, "control"): {0: r(1)}}
    base = {(500, "control"): {0: r(8), 1: r(20)}, (500, "whale"): {0: r(5), 1: r(4)}, (50, "control"): {0: r(2)}}
    assert g.pooled_pairs(us, base, [(500, "control"), (500, "whale")]) == [(15, 13), (21, 24)]
    assert g.pooled_pairs(us, base, sorted(us)) == [(16, 15), (21, 24)]
    assert g.pooled_pairs(us, base, [(200, "control")]) == []


def test_ab_report_total_columns_and_metrics(tmp_path):
    r = lambda s: {"score": s, "rank": 2, "dnq": False, "map": "m", "stores": [], "replay": ""}
    us = {(500, "control"): {0: r(1100), 1: r(900), 2: r(1000)}, (500, "whale"): {0: r(500), 1: r(660), 2: r(1000)}}
    base = {(500, "control"): {0: r(1000), 1: r(1000), 2: r(1000)}, (500, "whale"): {0: r(1000), 1: r(600), 2: r(900)}}
    row = g.ab_row(us[(500, "whale")], base[(500, "whale")], base[(500, "control")])
    assert row["tot"] == pytest.approx((2160 - 2500) / 2500)
    out = "\n".join(g.ab_report(us, base, [500], ["whale"]))
    allrow = [line for line in out.splitlines() if line.startswith("all rooms")][0]
    assert f"{100 * (5160 - 5500) / 5500:+.1f}%" in allrow
    m = g.ab_metrics(us, base)
    assert m["ab_total"] == pytest.approx((5160 - 5500) / 5500) and m["ab_total_t500"] == pytest.approx(m["ab_total"])
    assert m["ab_total_lo"] < m["ab_total"] < m["ab_total_hi"]
    assert "LAB_METRIC ab_total=" in out and "LAB_METRIC ab_total_lo=" in out


def test_network_flags_reach_league(tmp_path, monkeypatch):
    seen = []

    class P:
        returncode, stdout, stderr = 0, "", ""

    monkeypatch.setattr(g.subprocess, "run", lambda cmd, **kw: seen.append(cmd) or P())
    a = g.argparse.Namespace(us="spice", suite="finals40", preset="finals", games=2, seed=1, map_hidden=False,
                             jitter="150", clock_skew="100")
    g.run_room(Path("/x/league"), "control", 50, a, tmp_path, 1)
    cmd = seen[0]
    assert cmd[cmd.index("--jitter") + 1] == "150" and cmd[cmd.index("--clock-skew") + 1] == "100"
    seen.clear()
    a.jitter, a.clock_skew = None, None
    g.run_room(Path("/x/league"), "control", 50, a, tmp_path, 1)
    assert "--jitter" not in seen[0] and "--clock-skew" not in seen[0]


def test_set_and_tick0_flags_reach_league(tmp_path, monkeypatch):
    seen = []

    class P:
        returncode, stdout, stderr = 0, "", ""

    monkeypatch.setattr(g.subprocess, "run", lambda cmd, **kw: seen.append(cmd) or P())
    a = g.argparse.Namespace(us="spice", suite="finals40", preset="finals", games=2, seed=1, map_hidden=False,
                             tick0_window=True, set=["contractCancelPenaltyPercent=100"])
    g.run_room(Path("/x/league"), "control", 50, a, tmp_path, 1, tick0="fast")
    cmd = seen[0]
    assert cmd[cmd.index("--set") + 1] == "contractCancelPenaltyPercent=100"
    assert "--tick0-window" in cmd and cmd[cmd.index("--tick0-fast") + 1] == "us"
    seen.clear()
    g.run_room(Path("/x/league"), "control", 50, a, tmp_path, 1)
    assert "--tick0-window" in seen[0] and "--tick0-fast" not in seen[0]


def test_diverse_rooms_seat_only_us_and_pass_room(tmp_path, monkeypatch):
    seen = []

    class P:
        returncode, stdout, stderr = 0, "", ""

    monkeypatch.setattr(g.subprocess, "run", lambda cmd, **kw: seen.append(cmd) or P())
    assert g.lineup("diverse-finals40", "spice") == "spice:1"
    a = g.argparse.Namespace(us="spice", suite="finals40", preset="finals", games=2, seed=1, map_hidden=False,
                             jitter=None, clock_skew=None)
    g.run_room(Path("/x/league"), "diverse-likely", 500, a, tmp_path, 1)
    cmd = seen[0]
    assert cmd[cmd.index("--room") + 1] == "diverse-likely" and "--suite" not in cmd
    assert cmd[cmd.index("--lineup") + 1] == "spice:1"
    seen.clear()
    g.run_room(Path("/x/league"), "control", 500, a, tmp_path, 1)
    assert "--room" not in seen[0] and seen[0][seen[0].index("--suite") + 1] == "finals40"


def test_diverse_alias_follows_suite():
    assert g.diverse_room("likely") == "diverse-likely"
    assert g.diverse_room("finals40") == "diverse-finals40"
    with pytest.raises(SystemExit):
        g.diverse_room("trap")
