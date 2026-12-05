"""What spice paid for its stores vs the least it needed, from abdump.py --auction lines (card #81).

    python3 team/reports/noise/overpay.py LABEL=LOG [LABEL=LOG ...]

Per won round: needed = runner-up bid + 1 (a rival bid) or the minimum bid (nobody else bid); overpay = paid - needed.
"uncontested" = no other house bid. "provable" = what the bidder could know at bid time: rivals' cash and store
counts are public, so paying more than (the richest rival with a free slot) + 1, or more than the minimum bid when
no rival has a free slot and the cash, is money left on the table with certainty. Per room: games, won rounds,
share uncontested, mean paid when uncontested, overpay per game (all rounds / uncontested only / provable) and
as a share of our mean score. Stdlib only.
"""
from __future__ import annotations

import re
import sys
from collections import defaultdict


def main(args):
    rows = defaultdict(lambda: {"au": [], "scores": []})
    for a in args:
        label, _, path = a.partition("=")
        for line in open(path, errors="replace"):
            m = re.search(r"\bAU us (\S+) (\d+) (\d+) (.+?) (\d+) (\d+) (\d+) (\d+) (\d+) (\d+) (\d+)\s*$", line)
            if m:
                room, t, g = m.group(1), int(m.group(2)), int(m.group(3))
                zones, paid, second, bidders, able, cash, mb = (int(m.group(i)) for i in range(5, 12))
                rows[(label, t, room)]["au"].append((g, paid, second, bidders, able, cash, mb))
                continue
            m = re.search(r"\bPG us (\S+) (\d+) (\d+) (\S+)", line)
            if m:
                rows[(label, int(m.group(2)), m.group(1))]["scores"] = [int(c.split(":")[0]) for c in m.group(4).split(",")]
    print("| suite | T | room | games | won | uncontested | no rival able | paid when uncontested (mean) | "
          "overpay/game all | overpay/game uncontested | provable overpay/game | overpay % score | provable % score |")
    print("|" + "---|" * 13)
    for key in sorted(rows, key=lambda k: (k[0], k[1], k[2] != "control", k[2])):
        label, t, room = key
        r = rows[key]
        n = len(r["scores"])
        if not n:
            continue
        au = r["au"]
        mean_score = sum(r["scores"]) / n
        over_all = over_unc = prov = 0
        unc = [x for x in au if x[2] == 0]
        dead = [x for x in au if x[4] == 0]
        for g, paid, second, bidders, able, cash, mb in au:
            need = second + 1 if second > 0 else mb
            over_all += paid - need
            if second == 0:
                over_unc += paid - mb
            cap = cash + 1 if able > 0 else mb
            prov += max(0, paid - max(cap, need))
        pu = sum(x[1] for x in unc) / len(unc) if unc else 0
        print(f"| {label} | {t} | {room} | {n} | {len(au)} | {len(unc)} ({100 * len(unc) / max(1, len(au)):.0f}%) | {len(dead)} | "
              f"{pu:,.0f} | {over_all / n:,.0f} | {over_unc / n:,.0f} | {prov / n:,.0f} | "
              f"{100 * over_all / n / mean_score:.1f}% | {100 * prov / n / mean_score:.2f}% |")


if __name__ == "__main__":
    main(sys.argv[1:])
