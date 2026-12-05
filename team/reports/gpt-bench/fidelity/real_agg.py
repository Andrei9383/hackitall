"""Card #122: aggregate the FIDROW lines of real-engine matches (match.py) per house kind.

    for r in $(lab runs 122 | grep -o 'sim#[0-9]*' | cut -c5-); do lab logs $r > logs/$r.txt; done
    python3 team/reports/gpt-bench/fidelity/real_agg.py logs/*.txt

Groups by the run's fid= value (read from the '[gptfid]' command line: ticks and opponents) and house kind.
Bid arrival = estimated ms before the deadline when a bid reached the server (lead - rtt/2), median over houses
of each house's median. Stdlib only.
"""
from __future__ import annotations

import collections
import json
import statistics
import sys


def mean(xs):
    xs = [x for x in xs if x is not None]
    return statistics.mean(xs) if xs else float("nan")


def med(xs):
    xs = [x for x in xs if x is not None]
    return statistics.median(xs) if xs else float("nan")


def ci(xs):
    return 1.96 * statistics.stdev(xs) / len(xs) ** 0.5 if len(xs) > 1 else 0.0


def main() -> int:
    groups = collections.defaultdict(list)
    matches = collections.Counter()
    for path in sys.argv[1:]:
        text = open(path, errors="replace").read()
        cmd = next((x for x in text.splitlines() if x.startswith("[gptfid]")), "")
        if not cmd:
            continue
        ticks = cmd.split("--ticks ")[1].split()[0] if "--ticks " in cmd else "50"
        opp = cmd.split("--opponents ")[1].split()[0] if "--opponents " in cmd else "ref"
        label = f"{'llm' if opp.count(',') == 2 else 'mix'}{ticks}"
        rows = [json.loads(x[7:]) for x in text.splitlines() if x.startswith("FIDROW ")]
        if not rows:
            print(f"{path}: no FIDROW lines (failed run?)")
            continue
        matches[label] += 1
        for r in rows:
            groups[(label, r["kind"].replace("zoo-", ""))].append(r)
    for label, n in sorted(matches.items()):
        print(f"{label}: {n} matches")
    cols = ["lineup", "kind", "n", "score", "±95%", "rank", "dnq%", "stores", "bye%", "panics", "errors",
            "refused (non-bid)", "bids/h", "TOO_LOW%", "EXPIRED", "arrival p50 (p10..p90)", "paid/store", "paid/cust",
            "2-zone%", "cust/store", "rating", "price/res p50", ">=res%", "signs/h", "dur p50/mean/max", "qty mean",
            "offer/list", "cancels/h", "maxDur", "probe"]
    print(" | ".join(cols))
    for (label, kind), rows in sorted(groups.items(), key=lambda kv: (kv[0][0], -mean([r["score"] for r in kv[1]]))):
        sc = [r["score"] for r in rows]
        codes = collections.Counter()
        other = collections.Counter()
        for r in rows:
            codes.update(r.get("bid_codes") or {})
            for k, v in (r.get("refused") or {}).items():
                if not k.startswith("bid:"):
                    other[k] += v
        nb = sum(codes.values()) or 1
        wins = [w for r in rows for w in r.get("wins") or []]
        signers = [r for r in rows if r.get("signs")]
        row = [label, kind, len(rows), round(mean(sc)), round(ci(sc)), f"{mean([r['rank'] for r in rows]):.2f}",
               f"{100 * mean([0 if r['stores'] else 1 for r in rows]):.1f}", f"{mean([r['stores'] for r in rows]):.2f}",
               f"{100 * mean([1 if r.get('bye') else 0 for r in rows]):.0f}", sum(r.get("panics", 0) for r in rows),
               sum(r.get("errors", 0) for r in rows), dict(other.most_common(4)) or "-",
               f"{mean([r.get('bids', 0) for r in rows]):.1f}", f"{100 * codes['BID_TOO_LOW'] / nb:.0f}",
               codes["ROUND_EXPIRED"],
               f"{med([r.get('arr_p50') for r in rows]):.0f} ({med([r.get('arr_p10') for r in rows]):.0f}.."
               f"{med([r.get('arr_p90') for r in rows]):.0f})",
               round(mean([w["paid"] for w in wins])) if wins else "-",
               f"{mean([w['paid'] / w['customers'] for w in wins if w['customers']]):.0f}" if wins else "-",
               f"{100 * mean([1 if w['zones'] >= 2 else 0 for w in wins]):.0f}" if wins else "-",
               f"{mean([w['customers'] for w in wins]):.0f}" if wins else "-",
               f"{mean([r.get('rating') for r in rows]):.2f}",
               f"{med([r.get('price_rel_p50') for r in rows]):.2f}",
               f"{100 * mean([r.get('price_over_res') for r in rows]):.1f}",
               f"{mean([r.get('signs', 0) for r in signers]):.0f}" if signers else "-",
               f"{med([r.get('dur_p50') for r in signers]):.0f}/{mean([r.get('dur_mean') for r in signers]):.1f}/"
               f"{max(r.get('dur_max') or 0 for r in signers)}" if signers else "-",
               f"{mean([r.get('qty_mean') for r in signers]):.1f}" if signers else "-",
               f"{mean([r.get('offer_rel_mean') for r in signers]):.3f}" if signers else "-",
               f"{mean([r.get('cancels', 0) for r in signers]):.0f}" if signers else "-",
               ",".join(sorted({str(r.get('maxDur')) for r in signers})) or "-",
               dict(collections.Counter(str(r.get("probe")) for r in rows))]
        print(" | ".join(str(v) for v in row))
    return 0


if __name__ == "__main__":
    sys.exit(main())
