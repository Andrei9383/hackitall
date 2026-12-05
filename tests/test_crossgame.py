"""arena/trial/crossgame.py (card #136): price formulas and a run on the tiny synthetic export of test_trial_profile."""
import json
import sys
from pathlib import Path
from types import SimpleNamespace

ROOT = Path(__file__).resolve().parent.parent
sys.path.insert(0, str(ROOT / "arena" / "trial"))
sys.path.insert(0, str(ROOT / "tests"))
import crossgame as cg  # noqa: E402
from test_trial_profile import make_game  # noqa: E402


def drills(*prices):
    return SimpleNamespace(suppliers={i: {"price": p, "cap": 100} for i, p in enumerate(prices)})


def test_tick0_formulas_of_the_five_exports():
    # Team A's tick-0 price is ceil(3R)+1 in all five 2026-12-05 games; 3*ceil(R) fails on the last one (204 != 205)
    cases = [((18, 19, 22, 23, 23, 24, 24), 198), ((18, 18, 21, 21, 22, 22, 24), 189), ((19, 20, 21, 23, 25, 26, 26), 207),
             ((18, 20, 23, 24, 25, 26, 26), 210), ((20, 20, 23, 23, 23, 24, 25), 205)]
    for prices, seen in cases:
        f = cg.price_formulas(drills(*prices))
        assert f["ceil(3R)+1"] == seen, (prices, f)
    f = cg.price_formulas(drills(20, 20, 23, 23, 23, 24, 25))
    assert f["3*ceil(R)"] == 204 and f["ceil(R)+1"] == 69 and f["ceil(R)"] == 68
    assert cg.match_formula(205, f) == "ceil(3R)+1" and cg.match_formula(12345, f) is None


def test_run_on_tiny_export(tmp_path):
    make_game(tmp_path / "g")
    fam = tmp_path / "fam.json"
    fam.write_text(json.dumps({"_about": "x", "X": {"Team A 1": "fa/v1", "Team A 2": "fb"}}))
    out = tmp_path / "out.json"
    cg.main(["--families", str(fam), "X=%s" % (tmp_path / "g"), "--json", str(out), "--quiet"])
    d = json.loads(out.read_text())
    assert set(d["houses"]) == {"X:Team A 1", "X:Team A 2"}
    h = d["houses"]["X:Team A 1"]
    assert h["family"] == "fa/v1" and {"auction", "pricing", "supply", "api"} <= set(h)
    assert set(d["families"]) == {"fa", "fb"}
    assert d["games"]["X"]["houses"] == 2
