"""Card #105: where an A/B's difference comes from in a diverse room.

    python3 team/reports/105/breakdown.py <gauntlet out dir> [room ...]

Reads <room>-T<t>.jsonl (us) and base-<room>-T<t>.jsonl (baseline) written by arena/gauntlet.py --baseline, pairs
the games, and prints the total-score change (sum us / sum base - 1, 95 % interval over games) by house count, by
our network class, by the number of spice snapshot seats, and with / without a rusher or covaliu house. One
LAB_METRIC per room: diverse_total_<room>. Stdlib only.
"""
from __future__ import annotations

import json
import sys
from collections import defaultdict
from pathlib import Path


def load(path: Path) -> dict[int, dict]:
    out = {}
    for line in path.read_text().splitlines():
        if line.strip():
            g = json.loads(line)
            out[g["game"]] = g
    return out


def find_us(g: dict) -> dict:
    hs = [h for h in g["houses"] if h["name"] == "spice-1"]
    return hs[0]


def total(pairs: list[tuple[float, float]]) -> tuple[float, float, float, int]:
    n = len(pairs)
    if n == 0:
        return 0.0, 0.0, 0.0, 0
    b = sum(x for _, x in pairs) / n
    d = [u - x for u, x in pairs]
    m = sum(d) / n
    sd = (sum((v - m) ** 2 for v in d) / (n - 1)) ** 0.5 if n > 1 else 0.0
    h = 1.96 * sd / n ** 0.5
    return m / b, (m - h) / b, (m + h) / b, n


def features(g: dict) -> dict[str, str]:
    labels = [h["strategy"] for h in g["houses"] if h["name"] != "spice-1"]
    snaps = sum(1 for s in labels if s.startswith("spice@"))
    room = g.get("room") or {}
    return {
        "houses": str(room.get("houses", len(g["houses"]))),
        "us net class": str(room.get("usNetClass", "?")),
        "spice snapshots": "0-3" if snaps <= 3 else ("4-5" if snaps <= 5 else "6+"),
        "rusher in room": str(any(s.startswith("rusher") for s in labels)),
        "covaliu houses": str(min(3, sum(1 for s in labels if s.startswith("covaliu")))) + ("+" if sum(1 for s in labels if s.startswith("covaliu")) >= 3 else ""),
    }


def main(argv: list[str]) -> int:
    out = Path(argv[0])
    rooms = argv[1:] or sorted({p.name.split("-T")[0] for p in out.glob("diverse-*-T*.jsonl")})
    for room in rooms:
        for us_path in sorted(out.glob(f"{room}-T*.jsonl")):
            base_path = out / ("base-" + us_path.name)
            if not base_path.exists():
                continue
            us, base = load(us_path), load(base_path)
            keys = sorted(us.keys() & base.keys())
            rows = []
            for k in keys:
                a, b = find_us(us[k]), find_us(base[k])
                rows.append((features(base[k]), a["score"], b["score"], a.get("stores", 0), b.get("stores", 0)))
            t, lo, hi, n = total([(a, b) for _, a, b, _, _ in rows])
            print(f"{us_path.stem}: {n} games, total {100 * t:+.1f}% [{100 * lo:+.1f}, {100 * hi:+.1f}]; "
                  f"one-store us/base {sum(1 for r in rows if r[3] == 1)}/{sum(1 for r in rows if r[4] == 1)}, "
                  f"DNQ {sum(1 for r in rows if r[3] == 0)}/{sum(1 for r in rows if r[4] == 0)}")
            for feat in rows[0][0] if rows else []:
                groups = defaultdict(list)
                for f, a, b, _, _ in rows:
                    groups[f[feat]].append((a, b))
                cells = []
                for key in sorted(groups):
                    t, lo, hi, n = total(groups[key])
                    cells.append(f"{key}: {100 * t:+.1f}% [{100 * lo:+.1f}, {100 * hi:+.1f}] n={n}")
                print(f"  by {feat:16s} " + " | ".join(cells))
            print(f"LAB_METRIC diverse_total_{room.replace('-', '_')}={total([(a, b) for _, a, b, _, _ in rows])[0]:.4f}")
    return 0


if __name__ == "__main__":
    sys.exit(main(sys.argv[1:]))
