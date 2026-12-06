"""Card #166: placement table from c166_ab.py logs (C159 lines), any two arms paired per game.

    python3 -I team/reports/trial/c166_place.py --ref c159-w5 run1.log run2.log ...

A run played the base arm (e.g. params/default.json = main) once and several --var arms on the same games; each
C159 line is one game of one var arm (label room/variant, "b"/"v" scores, "bmg"/"vmg" = our score minus the best
rival's, "brk"/"vrk" = rank). Arms are compared per (room, seed, game): every variant against --ref (and against
the base arm, "main"). Prints P(1st) ref -> var with the paired difference's 95 % interval, the margin vs the best
rival (mean, paired difference with its interval), total-score change % and DNQ, worst room first.
"""
import argparse, json, math, statistics as st, sys
from collections import defaultdict

T = 1.98


def ci(d):
    m = st.mean(d)
    h = T * st.stdev(d) / math.sqrt(len(d)) if len(d) > 1 and st.stdev(d) > 0 else 0.0
    return m, m - h, m + h


def main():
    ap = argparse.ArgumentParser()
    ap.add_argument("--ref", default="c159-w5")
    ap.add_argument("logs", nargs="+")
    a = ap.parse_args()
    arms = defaultdict(dict)  # (room, arm) -> {(seed, game): (score, margin, rank, stores)}
    for f in a.logs:
        seed = None
        for line in open(f, errors="replace"):
            if line.startswith("== ") and " seed " in line:
                seed = line.split(" seed ")[1].split(",")[0]
            i = line.find("C159 ")
            if i < 0:
                continue
            r = json.loads(line[i + 5:])
            room, _, var = r["l"].partition("/")
            key = (seed, r["g"])
            arms[(room, "main")][key] = (r["b"], r["bmg"], r["brk"], r["bs"])
            arms[(room, var)][key] = (r["v"], r["vmg"], r["vrk"], r["vs"])
    rooms = sorted({k[0] for k in arms})
    out = []
    for room in rooms:
        pairs = [(var, a.ref) for (rm, var) in arms if rm == room and var not in (a.ref, "main")]
        pairs += [(a.ref, "main")] if (room, a.ref) in arms else []
        for var, refname in sorted(pairs):
            rows, refrows = arms[(room, var)], arms.get((room, refname))
            if not refrows:
                continue
            ks = sorted(set(rows) & set(refrows))
            if len(ks) < 2 or var == refname:
                continue
            p1 = ci([(rows[k][2] == 1) - (refrows[k][2] == 1) for k in ks])
            mg = ci([rows[k][1] - refrows[k][1] for k in ks])
            ts = ci([rows[k][0] - refrows[k][0] for k in ks])
            mb = st.mean(refrows[k][0] for k in ks)
            out.append((p1[0], room, var, refname, len(ks),
                        st.mean(refrows[k][2] == 1 for k in ks), st.mean(rows[k][2] == 1 for k in ks), p1,
                        st.mean(refrows[k][1] for k in ks), st.mean(rows[k][1] for k in ks), mg,
                        100 * ts[0] / mb, 100 * ts[1] / mb, 100 * ts[2] / mb,
                        sum(refrows[k][3] == 0 for k in ks), sum(rows[k][3] == 0 for k in ks)))
    print("| room | variant vs ref | n | P(1st) ref -> var [diff 95 %] | margin vs best rival ref -> var [diff 95 %] | total % [95 %] | DNQ ref/var |")
    print("|---|---|---|---|---|---|---|")
    for o in sorted(out, key=lambda o: (o[2], o[3], o[0])):
        _, room, var, refn, n, pr, pv, p1, mr, mv, mg, t, tl, th, dr, dv = o
        print(f"| {room} | {var} vs {refn} | {n} | {pr:.2f} -> {pv:.2f} [{p1[1]:+.2f}, {p1[2]:+.2f}] | "
              f"{mr / 1e3:+.0f}k -> {mv / 1e3:+.0f}k [{mg[1] / 1e3:+.0f}k, {mg[2] / 1e3:+.0f}k] | {t:+.1f} [{tl:+.1f}, {th:+.1f}] | {dr}/{dv} |")


if __name__ == "__main__":
    sys.exit(main())
