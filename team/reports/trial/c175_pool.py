"""Card #175: pool C172 lines from several lab logs across seeds; paired diffs by (seed, game) for chosen arm pairs.
    python3 team/reports/trial/c175_pool.py LOG... """
import json, math, statistics as st, sys
from collections import defaultdict
sys.path.insert(0, __import__("os").path.dirname(__file__))
from c172_place import ci  # noqa: E402

D = defaultdict(lambda: defaultdict(dict))  # scen -> arm -> (seed, g) -> row
for f in sys.argv[1:]:
    for line in open(f, errors="replace"):
        i = line.find("C172 ")
        if i >= 0:
            r = json.loads(line[i + 5:])
            D[r["scen"]][r["arm"].split("@")[-1].replace("params/", "").replace(".json", "")][(r["seed"], r["g"])] = r
PAIRS = [("c175-snc2k", "vortex-sunday"), ("c175-snc2k-dbr1", "c175-snc2k"), ("c175-dbr1", "vortex-sunday"),
         ("c175-lop85", "vortex-sunday")]
ORDER = ["e-pb17-p25", "e-pb17-p40", "x-pb13", "vtx3-pb20", "x-pb20", "x-s40g12", "pb17", "b60-s40g12", "pb20", "pb20s",
         "pb13", "sv2", "s40g12", "s40g7"]
print("| room | sunday P1 / margin (n) | " + " | ".join(f"{a} - {b}: dP1 [95 %] / dmargin [95 %] (n)" for a, b in PAIRS) + " |")
print("|---" * (2 + len(PAIRS)) + "|")
for s in ORDER:
    if s not in D:
        continue
    B = D[s]["vortex-sunday"]
    cells = [s, f"{st.mean(r['rk'] == 1 for r in B.values()):.2f} / {st.mean(r['mg'] for r in B.values()) / 1000:+.0f}k ({len(B)})"]
    for a, b in PAIRS:
        A, Bb = D[s].get(a, {}), D[s].get(b, {})
        k = sorted(set(A) & set(Bb))
        if not k:
            cells.append("-")
            continue
        p, ph = ci([(A[x]["rk"] == 1) - (Bb[x]["rk"] == 1) for x in k])
        m, mh = ci([A[x]["mg"] - Bb[x]["mg"] for x in k])
        tag = " **+**" if p - ph > 0 else " **-**" if p + ph < 0 else ""
        cells.append(f"{p:+.2f} [{p - ph:+.2f}, {p + ph:+.2f}]{tag} / {m / 1000:+.0f}k [{(m - mh) / 1000:+.0f}, {(m + mh) / 1000:+.0f}] ({len(k)})")
    print("| " + " | ".join(cells) + " |")
