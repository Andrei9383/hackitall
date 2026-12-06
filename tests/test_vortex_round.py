"""Card #176: arena/vortex_round.py (between-round kit): field resizing, shift files, tiers, export parsing, the switch rule."""
import json
import sys
from collections import defaultdict
from pathlib import Path

REPO = Path(__file__).resolve().parent.parent
sys.path.insert(0, str(REPO / "arena"))

import vortex_round as vr  # noqa: E402


def test_resize_and_lineup():
    seats = ["trial-a"] * 3 + ["bargain"] * 2 + ["trial-b"]
    assert vr.resize(seats, 6) == seats
    assert len(vr.resize(seats, 19)) == 19
    small = vr.resize(seats, 3)
    assert small == ["trial-a", "trial-a", "bargain"]
    lu = vr.field_lineup(seats, "rooms/r1/shift.json")
    # only trial-* houses take FracShift (the others reject the field)
    assert lu == "trial-a@rooms/r1/shift.json:3+bargain:2+trial-b@rooms/r1/shift.json:1"
    assert vr.field_lineup(seats, None) == "trial-a:3+bargain:2+trial-b:1"


def test_tiers_and_stats():
    mp = {"stores": [{"name": f"S{i}"} for i in range(10)],
          "zones": [{"name": "Z1", "population": 1000, "stores": ["S0", "S1"]},
                    {"name": "Z2", "population": 400, "stores": [f"S{i}" for i in range(2, 10)]}]}
    t = vr.tiers_of(mp)
    assert t["S0"] == 0 and t["S1"] == 0 and sum(v == 0 for v in t.values()) == 2
    assert sum(v == 1 for v in t.values()) == 3 and sum(v == 2 for v in t.values()) == 5
    s = vr.auction_stats({"S0": 80000, "S1": 60000, "S2": 10000}, t, 100000)
    assert abs(s["tier"][0] - 0.7) < 1e-9 and abs(s["tier"][1] - 0.1 / 3) < 1e-9 and s["tier"][2] == 0
    assert s["profile"][:3] == [0.8, 0.6, 0.1] and s["sold"] == 3
    assert vr.loss(s, s) == 0


def test_export_parsing(tmp_path):
    txt = """game20-stores.txt

rnd     st   shelf  nz       pop    share  winner      bid    nbids  nbidders  rev      sold
1       03   670    2        1135   284    Erikobot-1  92000  14     6         3408014  115341
3       00   450    1        440    147    Echipa      14     645    6         3        1764887  59594
4       12   470    1        443    111               2540   6      4         1560229  48194
19      89   350    1        353    88     -           0      0      0         0
zones:  id   pop    nstores
88      583  4      ['74',   '98',  '06',  '10', '11', '12', '13']
"""
    f = tmp_path / "s.txt"
    f.write_text(txt)
    mp = {"stores": [{"name": f"Outpost {n}", "shelfCapacity": 500} for n in (303, 300, 312, 289)], "zones": [], "suppliers": []}
    (tmp_path / "m.json").write_text(json.dumps(mp))
    (tmp_path / "c.json").write_text(json.dumps({"config": {"startingBalance": 100000, "playingTicks": 500}, "houses": 19}))
    o = vr.obs_from_export(str(f), str(tmp_path / "m.json"), str(tmp_path / "c.json"), tmp_path / "out", None)
    assert [(r["store"], r["price"]) for r in o["rounds"]] == [("Outpost 303", 92000), ("Outpost 300", 645),
                                                               ("Outpost 312", 2540), ("Outpost 289", 0)]
    assert o["houses"] == 19 and o["config"]["startingBalance"] == 100000 and (tmp_path / "out" / "map.json").exists()


def _games(data, scen, arm, ranks, stores=2):
    for g, rk in enumerate(ranks):
        data[scen][arm][(1, g)] = {"rk": rk, "mg": 1000 if rk == 1 else -1000, "st": stores, "s": 0}


def test_switch_rule():
    m = {"base": "sunday", "arms": {"sunday": {"what": "", "seat": "--strategy auto --params p/s.json"},
                                    "hot": {"what": "", "seat": "--strategy auto --params p/h.json"},
                                    "cold": {"what": "", "seat": "--strategy auto --params p/c.json"}}}
    n = 100
    data = defaultdict(lambda: defaultdict(dict))
    _games(data, "r1", "sunday", [1] * 30 + [2] * 70)
    _games(data, "r1", "hot", [1] * 70 + [2] * 30)       # +0.40: significant
    _games(data, "r1", "cold", [1] * 75 + [2] * 25)      # +0.45 but loses a guard room
    for room in vr.GUARD:
        _games(data, room, "sunday", [1] * 80 + [2] * 20)
        _games(data, room, "hot", [1] * 80 + [2] * 20)
        _games(data, room, "cold", ([1] * 40 + [2] * 60) if room == "pb20" else [1] * 80 + [2] * 20)
    out = "\n".join(vr.decide(data, ["r1"], m))
    assert "cold      rejected: significant P1 loss in pb20" in out
    assert "RECOMMENDATION: SWITCH to hot" in out
    # a DNQ anywhere rejects
    data["s40g12"]["hot"][(1, 0)]["st"] = 0
    out = "\n".join(vr.decide(data, ["r1"], m))
    assert "RECOMMENDATION: KEEP sunday" in out and "1 DNQ" in out
    # a noisy gain does not switch
    data = defaultdict(lambda: defaultdict(dict))
    _games(data, "r1", "sunday", [1] * 50 + [2] * 50)
    _games(data, "r1", "hot", [2] * 5 + [1] * 45 + [1] * 10 + [2] * 40)  # +10 / -5 games: +0.05, not significant
    out = "\n".join(vr.decide(data, ["r1"], m))
    assert "RECOMMENDATION: KEEP sunday" in out and "no significant scenario gain" in out
    assert n == 100


def test_menu_files():
    m = vr.menu()
    assert m["base"] == "c174"  # card #184: the shipped seat (tag sunday-final)
    assert json.loads((vr.MENU_DIR / "vortex-sunday.json").read_text()) == json.loads((REPO / "bot/params/vortex-sunday.json").read_text())
    for k, arm in m["arms"].items():
        if "@" in arm["lineup"]:
            assert (REPO / "bot" / arm["lineup"].split("@")[1]).exists(), k
        if "--params" in arm["seat"]:
            assert (REPO / "bot" / arm["seat"].split("--params ")[1].split()[0]).exists(), k
        assert "," not in k and "=" not in k  # lab grid values


def test_parse_lines():
    data = defaultdict(lambda: defaultdict(dict))
    n = vr.parse_lines('noise\n2026 x C176 {"scen":"r1","arm":"hot","seed":5,"g":3,"s":1,"rk":2,"mg":-5,"st":2}\nC176 {bad', data)
    assert n == 1 and data["r1"]["hot"][(5, 3)]["rk"] == 2
