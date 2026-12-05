"""Card #136: `topLiftFrac` replay across exports with card #129's stylised spice (econ_counter.spice()).

    python3 -I arena/trial/scout2_lift.py <export dir> [<export dir> ...]

Needs card #129's arena/trial/econ_*.py next to this file (merge card/129). Prints customers / stores won by the
stylised spice for lift 0-0.90, with every room price as recorded, x1.25 and x0.75 (scout2.md, Economics section 5).
"""
import sys, os, io, contextlib
sys.path.insert(0, os.path.dirname(os.path.abspath(__file__)))
import econ_counter as C
from econ_common import Game
from econ_stores import store_table
for d in sys.argv[1:]:
    g = Game(d)
    with contextlib.redirect_stdout(io.StringIO()):
        rows = store_table(g); tb = C.family_rules(g, rows)
    base = C.sale(g, rows, tb)
    print(g.name, "| as recorded / x1.25 / x0.75")
    for lift in (0.0, 0.65, 0.75, 0.8, 0.85, 0.9):
        cells = []
        for f in (1.0, 1.25, 0.75):
            seq = [dict(s, price=s["price"] * f, vis=s["vis"] * f) for s in base]
            c, k, p, _ = C.spice(seq, f1=0.5, lift=lift, max_stores=g.max_stores, start=100000.0)
            cells.append("%3.0f/%d" % (c, k))
        print("   lift %.2f: %s" % (lift, " ".join(cells)))
