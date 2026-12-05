"""arena/trial/zoofit.py (card #132) on tiny synthetic inputs: two real profiles and a league --fingerprint file.
Stdlib unittest (pytest runs it too): python3 -m unittest tests/test_zoofit.py"""
import importlib.util
import io
import json
import tempfile
import unittest
from contextlib import redirect_stdout
from pathlib import Path

_SPEC = importlib.util.spec_from_file_location(
    "zoofit", Path(__file__).resolve().parent.parent / "arena" / "trial" / "zoofit.py")
zoofit = importlib.util.module_from_spec(_SPEC)
_SPEC.loader.exec_module(zoofit)


def real_house(rank, score, n_contracts, dur, price, stores=2, spend=80000):
    return {"auction": {"n_bids": 3, "n_rounds_bid": 2, "first_round_bid": 4, "last_bid_t_end_ms_med": 500.0,
                        "max_pct_balance": 0.5, "wins": []},
            "supply": {"n_contracts": n_contracts, "dur_med": dur, "qty_med": 20, "premium_med": 1, "cancels": 3,
                       "fill_ratio": 0.99, "overflow_units": 0},
            "pricing": {"price_med": price, "markup_vs_cheapest": price / 18, "warmup_prices_t0_5": [60, 50],
                        "realized_price_med": price, "price_last30_med": price + 4, "changes_per_100_ticks_per_store": 20.0},
            "outcome": {"rank": rank, "score": score, "revenue": 2 * score, "stores": stores, "store_spend": spend}}


def real_profile(b6):
    houses = {"Team A 1": real_house(3, 1_900_000, 300, 8, 36), "Team A 2": real_house(4, 1_800_000, 280, 8, 37),
              "Team B 2": real_house(1, 2_500_000, 150, 32, 37), "Team C 1": real_house(2, 2_000_000, 180, 50, 38),
              "Team B 6": b6}
    rounds = [{"seq": 1, "store": "S1", "pop_rank": 2, "winner": "Team C 1", "price": 30000},
              {"seq": 2, "store": "S2", "pop_rank": 1, "winner": "Team B 2", "price": 70400},
              {"seq": 3, "store": "S3", "pop_rank": 3, "winner": None, "price": 0}]
    return {"engine": {"supplier_prices": [18, 21, 24]}, "rounds": rounds, "houses": houses}


def sim_house(label, rank, score, dur, price, buckets):
    return {"house": label + "-2", "label": label,
            "outcome": {"rank": rank, "score": score, "revenue": 2 * score, "stores": 2, "store_spend": 70000, "paid_per_store": 35000},
            "auction": {"n_bids": 2, "n_rounds_bid": 2, "first_round_bid": 3, "last_bid_t_end_ms_med": 400.0},
            "supply": {"n_contracts": 200, "dur_med": dur, "cancels": 5, "fill_ratio": 1.0},
            "pricing": {"price_med": price, "first_price": 55, "markup_vs_cheapest": price / 18,
                        "realized_vs_cheapest_buckets": buckets}}


def fingerprint(n_games):
    games = []
    for g in range(n_games):
        houses = [sim_house("trial-diana~field", 4 + g % 2, 1_700_000 + 1000 * g, 8, 36, [1.8] * 10),
                  sim_house("trial-diana", 5, 1_600_000, 8, 35, [1.7] * 9 + [None]),
                  sim_house("trial-ph-bench", 1, 2_600_000, 32, 37, [1.9] * 10),
                  sim_house("ra7van-trial", 2, 2_100_000, 50, 38, [2.0] * 10),
                  sim_house("spice@params/default.json", 3, 2_000_000, 20, 35, [1.85] * 10)]
        games.append({"game": g, "seed": 1 + g, "map": "trial-t40a",
                      "engine": {"cheapest": 18, "unsold_stores": g % 2, "sold_price_mean": 30000 + g},
                      "top_pop": {"top1": [{"winner": "trial-ph-bench", "price": 50000}],
                                  "top3": [{"winner": "trial-ph-bench", "price": 50000}, {"winner": "ra7van-trial", "price": 40000},
                                           {"winner": "", "price": 0}],
                                  "top5": []},
                      "houses": houses})
    return {"tool": "league --fingerprint", "version": 1, "command": "league --room trialfield-g2 | evil", "games": games}


class ZoofitTest(unittest.TestCase):
    def setUp(self):
        self.dir = tempfile.TemporaryDirectory()
        d = Path(self.dir.name)
        dns = {"auction": {"n_bids": 0}, "supply": {"n_contracts": 0}, "pricing": {},
               "outcome": {"rank": 18, "score": 100000, "stores": 0}}
        (d / "g2.json").write_text(json.dumps(real_profile(dns)))
        (d / "g3.json").write_text(json.dumps(real_profile(real_house(5, 1_500_000, 500, 30, 39))))
        (d / "fp.json").write_text(json.dumps(fingerprint(4)))
        (d / "bad.json").write_text("{not json")
        self.d = d

    def tearDown(self):
        self.dir.cleanup()

    def run_main(self, *args):
        buf = io.StringIO()
        with redirect_stdout(buf):
            rc = zoofit.main(["--real-g2", str(self.d / "g2.json"), "--real-g3", str(self.d / "g3.json"), *args])
        return rc, buf.getvalue()

    def test_text_report(self):
        rc, out = self.run_main("--sim", str(self.d / "fp.json"))
        self.assertEqual(rc, 0)
        for want in ("Family rank order", "trial-diana", "trial-ph-bench", "ra7van-trial", "spice@params/default.json",
                     "Who wins the top-pop stores", "Store prices paid", "per 10 % of the game", "Spearman"):
            self.assertIn(want, out)
        # the G2 Team B 6 seat (DNS) is left out; in G3 it is trial-ph-ladder43
        self.assertNotIn("idle", out)
        self.assertIn("trial-ph-ladder43", out)
        # real diana = mean of Team A 1 and A 2 (ranks 3, 4); sim diana = the field house and ours, merged (~field)
        diana = out.split("\ntrial-diana\n")[1]
        rank_row = next(line for line in diana.split("\n") if line.startswith("rank "))
        self.assertIn("3.50", rank_row)
        self.assertIn("1,650,750", diana)  # sim score: per game mean of 1,70g,000 and 1,600,000, then over 4 games

    def test_markdown_and_two_sims(self):
        rc, out = self.run_main("--sim", str(self.d / "fp.json"), "--sim-g3", str(self.d / "fp.json"), "--md")
        self.assertEqual(rc, 0)
        self.assertIn("| metric | real G2 (2) | real G3 (2) | sim | sim G3 | sim/G2 | simG3/G3 |", out)
        self.assertIn("league --room trialfield-g2 \\| evil", out)  # untrusted text cannot break a table
        self.assertIn("| trial-ph-bench | 100.0% | 50,000 |", out.replace("| sim | trial-ph-bench", "| trial-ph-bench"))

    def test_helpers(self):
        self.assertIsNone(zoofit.num(True))
        self.assertIsNone(zoofit.num(float("nan")))
        self.assertEqual(zoofit.norm_label("x~field"), "x")
        self.assertAlmostEqual(zoofit.spearman([1, 2, 3, 4], [10, 20, 30, 40]), 1.0)
        self.assertAlmostEqual(zoofit.spearman([1, 2, 3, 4], [4, 3, 2, 1]), -1.0)
        m, ci, n = zoofit.mean_ci([1.0, 2.0, 3.0, None])
        self.assertEqual((m, n), (2.0, 3))
        self.assertGreater(ci, 0)
        self.assertEqual(zoofit.metric({"outcome": {"store_spend": 90, "stores": 2}}, "outcome", "paid_per_store"), 45)
        self.assertEqual(zoofit.metric({"pricing": {"warmup_prices_t0_5": [61, 50]}}, "pricing", "first_price"), 61)

    def test_bad_input(self):
        rc, _ = self.run_main("--sim", str(self.d / "bad.json"))
        self.assertEqual(rc, 1)
        (self.d / "empty.json").write_text(json.dumps({"games": "nope"}))
        rc, _ = self.run_main("--sim", str(self.d / "empty.json"))
        self.assertEqual(rc, 1)


if __name__ == "__main__":
    unittest.main()
