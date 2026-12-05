"""Pool auction-cp-ab.py runs (card #135) over cells: total-score change per variant with a 95 % interval.

    python3 -I team/reports/trial/auction-cp-agg.py LOG [LOG ...]       # `lab logs <run>` outputs, one run each

Reads every "cell vK n score total% ± hw ..." row (and the variants line), groups cells by T, and pools each
variant over all cells of a group: change = sum of the cells' total differences / sum of variant 0's totals, the
variance the sum of the cells' variances (cells taken as independent: other rooms or maps; normal 1.96). Prints one
table per T with every cell, then the pooled row, then the DNQ / slot diagnostics summed.
"""
from __future__ import annotations

import math
import re
import sys
from collections import defaultdict

ROW = re.compile(r"^(\S+)\s+v(\d+)\s+(\d+)\s+(\d+)\s+(?:([+-]\d+\.\d+) ±\s+(\d+\.\d+)|ref)\s+(\d+)\s+(\d+\.\d+)\s+"
                 r"(\d+\.\d+)\s+(\d+)\s+(\d+)\s+(\d+)\s+(\d+)(?:\s+(\d+))?")


def main() -> None:
    cells = {}  # (T, cell) -> {k: row}
    names = {}
    for path in sys.argv[1:]:
        t = None
        for line in open(path, errors="replace"):
            if line.startswith("variants:"):
                for m in re.finditer(r"v(\d+)=(\S+)", line):
                    names[int(m.group(1))] = m.group(2)
            m = re.match(r"^== T=(\d+)", line)
            if m:
                t = int(m.group(1))
                continue
            m = ROW.match(line)
            if m and t is not None:
                k = int(m.group(2))
                cells.setdefault((t, m.group(1)), {})[k] = {
                    "n": int(m.group(3)), "score": int(m.group(4)),
                    "tot": float(m.group(5)) / 100 if m.group(5) else 0.0,
                    "hw": float(m.group(6)) / 100 if m.group(6) else 0.0,
                    "dnq": int(m.group(7)), "stores": float(m.group(8)), "cust": float(m.group(9)),
                    "slot2": int(m.group(11)), "one": int(m.group(12)), "c15k": int(m.group(14) or 0),
                }
    for k, v in sorted(names.items()):
        print(f"v{k} = {v}")
    for t in sorted({t for t, _ in cells}):
        print(f"\n== T={t}")
        ks = sorted({k for (tt, _), rows in cells.items() if tt == t for k in rows})
        print(f"{'cell':22s} " + " ".join(f"{'v' + str(k):>16s}" for k in ks if k))
        acc = defaultdict(lambda: [0.0, 0.0, 0.0])  # k -> diff, base, var
        diag = defaultdict(lambda: [0, 0, 0, 0])  # k -> dnq, slot2, one, games
        for (tt, c), rows in sorted(cells.items()):
            if tt != t or 0 not in rows:
                continue
            base = rows[0]["n"] * rows[0]["score"]
            out = []
            for k in ks:
                r = rows.get(k)
                if r is None:
                    continue
                d = diag[k]
                d[0] += r["dnq"]
                d[1] += r["slot2"]
                d[2] += r["one"]
                d[3] += r["n"]
                if k == 0:
                    continue
                se = r["hw"] / 1.98 * base
                acc[k][0] += r["tot"] * base
                acc[k][1] += base
                acc[k][2] += se * se
                out.append(f"{100 * r['tot']:+6.2f} ± {100 * r['hw']:4.2f}")
            print(f"{c:22s} " + " ".join(f"{x:>16s}" for x in out))
        pooled = []
        for k in ks:
            if k:
                d, b, var = acc[k]
                pooled.append(f"{100 * d / b:+6.2f} ± {100 * 1.96 * math.sqrt(var) / b:4.2f}")
        print(f"{'POOLED':22s} " + " ".join(f"{x:>16s}" for x in pooled))
        print("dnq / slot2-empty / one-store games: " +
              "  ".join(f"v{k} {diag[k][0]}/{diag[k][1]}/{diag[k][2]} of {diag[k][3]}" for k in ks))


if __name__ == "__main__":
    main()
