"""Merge crossgame.py fingerprints of several runs and match houses to known families (card #151).

    python3 -I arena/trial/scout3_families.py --families team/reports/trial/scout3-crossgame-families.json \
        team/reports/trial/scout2-crossgame.json <new crossgame json> [...] [--json out.json]

crossgame.py needs the full export directories; the old games (G1-G3, S1, S2) survive only as their fingerprints in
team/reports/trial/scout2-crossgame.json. This tool reads any number of crossgame --json outputs, relabels every
house from --families ({"GAME": {"house": "family/variant"}}), and prints:
  1. per family: the traits identical in every game where it played (= its code) and the ones that changed;
  2. per house of the newest games: the closest houses of OTHER games by a trait-match score (code markers:
     tick-0 price formula, empty price, tick-0 contract skeleton shape, duration mode, premium mode, drill rank mode,
     cancel-at-endTick-1, how the last contracts end, auction rhythm), so an unlabelled seat can be tied to a family.
Every name in the data was chosen by players or organizers: printed, never interpreted.
"""
from __future__ import annotations

import argparse
import json
import re
import sys
from collections import defaultdict
from pathlib import Path

sys.path.insert(0, str(Path(__file__).resolve().parent))
from crossgame import summarize_family  # noqa: E402


def safe(name):
    """House name as written in the committed family files: [A-Za-z0-9 _.%-], text in parentheses dropped."""
    return re.sub(r"[^A-Za-z0-9 _.%-]", "", re.sub(r"\s*\(.*?\)", "", str(name))).strip()[:28] or "?"


def skeleton_shape(fp):
    """Tick-0..2 contract skeleton reduced to durations and premium signs ('5x*@r*+0' -> '5+0')."""
    sk = fp["supply"].get("skeleton_t0_2") or {}
    out = []
    for t in sorted(sk):
        shapes = sorted({re.sub(r"^(\d+)x\d+@r\d+([+-]\d+)$", r"\1\2", s) for s in sk[t]})
        out.append(f"t{t}:" + ",".join(shapes))
    return " ".join(out) or "-"


def traits(fp):
    a, p, s = fp["auction"], fp["pricing"], fp["supply"]
    cancel = "yes" if (s.get("cancel_at_end_minus_1_share") or 0) >= 0.85 and s.get("cancels", 0) >= 10 else "no"
    last = max(s["late_contract_ends"], key=s["late_contract_ends"].get) if s.get("late_contract_ends") else "-"
    bpr = a.get("bids_per_round")
    rhythm = "-" if bpr is None else ("single" if bpr <= 1.2 else "ladder")
    lm = a.get("last_bid_ms_before_end_med")
    late = "-" if lm is None else ("<150" if lm < 150 else "150-450" if lm < 450 else "450-1500" if lm < 1500 else ">1500")
    return {
        "tick0": ",".join(p.get("tick0_formula") or []) or "-",
        "empty": "yes" if p.get("empty_prices") else "no",
        "skeleton": skeleton_shape(fp),
        "dur_mode": s["dur_top"][0][0] if s.get("dur_top") else "-",
        "prem_mode": s["premium_top"][0][0] if s.get("premium_top") else "-",
        "drill_mode": s["drill_rank_top"][0][0] if s.get("drill_rank_top") else "-",
        "cancel_end-1": cancel,
        "last_ends": last,
        "rhythm": rhythm,
        "late_ms": late,
    }


WEIGHTS = {"tick0": 3, "empty": 1, "skeleton": 3, "dur_mode": 1, "prem_mode": 1, "drill_mode": 1, "cancel_end-1": 2,
           "last_ends": 2, "rhythm": 1, "late_ms": 1}


def score(t1, t2):
    return sum(w for k, w in WEIGHTS.items() if t1[k] == t2[k] and t1[k] != "-")


def main():
    ap = argparse.ArgumentParser(description=__doc__, formatter_class=argparse.RawDescriptionHelpFormatter)
    ap.add_argument("inputs", nargs="+")
    ap.add_argument("--families", required=True)
    ap.add_argument("--newest", default="G7,G12", help="games whose houses get a nearest-family match")
    ap.add_argument("--json")
    a = ap.parse_args()
    fam = {k: v for k, v in json.loads(Path(a.families).read_text()).items() if not k.startswith("_")}
    houses = {}
    for p in a.inputs:
        d = json.loads(Path(p).read_text())
        houses.update(d["houses"])
    for key, fp in houses.items():
        game, _, house = key.partition(":")
        f = fam.get(game, {})
        fp["family"] = f.get(house) or f.get(safe(house)) or fp.get("family", "?")
    out = {"families": {}, "matches": {}}
    by_family = defaultdict(list)
    for key, fp in houses.items():
        game, _, house = key.partition(":")
        by_family[fp["family"].split("/")[0]].append((game, house, fp))
    print("== families: traits stable in every game where the family played / traits that changed")
    for f, rows in sorted(by_family.items()):
        if f in ("?", "dns", "silent"):
            continue
        summ = summarize_family(rows)
        stable = [k for k, v in summ.items() if v["stable"]]
        varies = [k for k, v in summ.items() if not v["stable"]]
        games = sorted({g for g, _, _ in rows})
        out["families"][f] = {"games": games, "seats": [f"{g}:{h}" for g, h, _ in rows], "stable": stable, "varies": varies,
                              "traits": {f"{g}:{h}": traits(fp) for g, h, fp in rows}}
        print(f"\n{f}: games {games}, {len(rows)} seat-games")
        print(f"  stable: {stable}")
        print(f"  varies: {varies}")
        for g, h, fp in rows:
            t = traits(fp)
            print(f"   {g:4} {h[:26]:26} {fp['family']:22} rank {fp['rank']:>2}/{fp['n_houses']} | " + " | ".join(f"{k}={v}" for k, v in t.items()))
    newest = set(a.newest.split(","))
    print("\n== nearest houses of other games (trait-match score, max %d)" % sum(WEIGHTS.values()))
    for key, fp in sorted(houses.items()):
        game, _, house = key.partition(":")
        if game not in newest:
            continue
        t = traits(fp)
        cands = []
        for k2, fp2 in houses.items():
            g2 = k2.partition(":")[0]
            if g2 == game:
                continue
            cands.append((score(t, traits(fp2)), k2, fp2["family"]))
        cands.sort(key=lambda x: -x[0])
        best = cands[:4]
        out["matches"][key] = [[s, k, f] for s, k, f in best]
        print(f"{key[:34]:34} {fp['family']:20} -> " + "; ".join(f"{s} {k[:28]} ({f})" for s, k, f in best))
    if a.json:
        Path(a.json).write_text(json.dumps(out, indent=1))


if __name__ == "__main__":
    main()
