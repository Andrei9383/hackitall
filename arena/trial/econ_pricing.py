"""Q4 (card #129): what price would have maximized each store's profit, given what its rivals really did.

    python3 -I arena/trial/econ_pricing.py [export_dir ...] [--quick]

MEASURED: each house's average selling price against the static monopoly price (R + c) / 2 and against its zones'
sales-weighted average; rating paths; customer share won.

MODELLED (counterfactual, with the engine's formulas that econ_demand.py reproduces to the unit): the whole map is
replayed tick by tick. Every rival keeps its RECORDED price and its recorded fill ratio (sold / willing) of that tick;
one target store follows another price policy with a full shelf from tick 2 (first possible delivery) and unit cost
c = cheapest drill + 2 (the median realized cost per unit sold). Rivals do NOT react: the gain is an upper bound
against rivals that follow the zone average, and exact against rivals with fixed price rules.
Policies: the recorded prices (baseline, same cost and fill assumptions), a constant price, a two-phase price
(p1 until tick tau, then p2), and "x below the zone average of the previous tick".
"""
import os
import sys
from collections import defaultdict

sys.path.insert(0, os.path.dirname(os.path.abspath(__file__)))  # python3 -I drops the script's directory
from econ_common import games, jround, pct


class Replay:
    def __init__(self, g):
        self.g = g
        cfg = g.cfg
        self.cfg = cfg
        sales, sbt = g.sales(), g.by_tick()
        self.owned = sorted(g.owner())
        self.owner = g.owner()
        self.T = g.T
        self.zones = {z: [s for s in g.zone_stores[z] if s in self.owner] for z in g.zone_stores}
        self.zones = {z: m for z, m in self.zones.items() if m}
        self.price = {s: [0.0] * (self.T + 1) for s in self.owned}
        self.fill = {s: [1.0] * (self.T + 1) for s in self.owned}
        self.rec_units = defaultdict(int)
        self.rec_rev = defaultdict(int)
        for s in self.owned:
            for t in range(1, self.T + 1):
                D = S = R = 0
                for z in g.store_zones[s]:
                    q, d, r = sales[(t, s, z)]
                    D += d
                    S += q
                    R += r
                if S > 0:
                    p = R / S
                else:
                    p = sbt[(t, s)]["price"]
                    if p is None:
                        p = 0.0
                    if D == 0 and p < g.reservation:
                        p = 10 ** 6  # nobody was willing: the price in force was at or above the reservation price
                self.price[s][t] = p
                self.fill[s][t] = S / D if D > 0 else 1.0
                self.rec_units[s] += S
                self.rec_rev[s] += R

    def _index(self):
        if hasattr(self, "ix"):
            return
        g = self.g
        self.ix = {s: i for i, s in enumerate(self.owned)}
        self.zl = []  # (population, [store index])
        self.sz = [[] for _ in self.owned]  # store index -> [(zone index)]
        for zi, (z, mem) in enumerate(self.zones.items()):
            self.zl.append((g.zone_pop[z], [self.ix[s] for s in mem]))
            for s in mem:
                self.sz[self.ix[s]].append(zi)
        self.P = [[self.price[s][t] for s in self.owned] for t in range(self.T + 1)]
        self.F = [[self.fill[s][t] for s in self.owned] for t in range(self.T + 1)]

    def run(self, target=None, policy=None, cost=20.0, full_from=2):
        """policy(t, avg_prev) -> price of the target at tick t; None = recorded price and recorded fill."""
        self._index()
        g, cfg = self.g, self.cfg
        n = len(self.owned)
        rating = [cfg["initialRating"]] * n
        Rv, dpc = g.reservation, g.dpc
        tgt, rew, pen, dsc = (cfg["fulfillmentTarget"], cfg["fulfillmentRewardScale"], cfg["stockoutPenaltyScale"],
                              cfg["ratingDeltaScale"])
        lo, hi = cfg["minRating"], cfg["maxRating"]
        profit = units = revenue = 0.0
        avg_prev = None
        path = []
        ti = self.ix[target] if target is not None else -1
        tz = self.sz[ti] if ti >= 0 else []
        zl, sz = self.zl, self.sz
        nz = len(zl)
        floor = __import__("math").floor
        for t in range(1, self.T + 1):
            pt = self.P[t]
            ft = self.F[t]
            if ti >= 0 and policy is not None:
                pt = list(pt)
                ft = list(ft)
                pt[ti] = 10 ** 6 if t < full_from else policy(t, avg_prev, rating[ti])
                ft[ti] = 1.0 if t >= full_from else 0.0
            frac = [max(0.0, 1 - p / Rv) for p in pt]
            will = [None] * n  # per store: list of willing per its zones (same order as sz)
            wz = [[0] * n for _ in range(nz)]
            for zi in range(nz):
                N, mem = zl[zi]
                tot = 0.0
                for i in mem:
                    tot += rating[i]
                row = wz[zi]
                for i in mem:
                    cust = floor(N * rating[i] / tot + 0.5)
                    pool = floor(cust * dpc + 0.5)
                    row[i] = floor(pool * frac[i] + 0.5)
            zu = [0.0] * nz
            zv = [0.0] * nz
            zn = [0] * nz
            SD = [None] * n
            for i in range(n):
                D = 0
                for zi in sz[i]:
                    D += wz[zi][i]
                S = min(D, floor(D * ft[i] + 0.5))
                SD[i] = (S, D)
                if S > 0:
                    k = S / D
                    p = pt[i]
                    for zi in sz[i]:
                        q = wz[zi][i] * k
                        if q > 0:
                            zu[zi] += q
                            zv[zi] += q * p
                            zn[zi] += 1
            for i in range(n):
                S, D = SD[i]
                d = 0.0
                if D > 0:
                    fr = S / D
                    d = (fr - tgt) * rew if fr >= tgt else -(tgt - fr) * pen
                    if S > 0:
                        p = pt[i]
                        for zi in sz[i]:
                            w = wz[zi][i]
                            if w > 0 and zn[zi] >= 2:
                                a = zv[zi] / zu[zi]
                                d += (w / D) * (a - p) / a * dsc
                r = rating[i] + d
                rating[i] = hi if r > hi else lo if r < lo else r
            if ti >= 0:
                S, D = SD[ti]
                units += S
                revenue += S * pt[ti]
                profit += S * (pt[ti] - cost)
                a = [zv[zi] / zu[zi] for zi in tz if zn[zi] >= 2]
                if a:
                    avg_prev = sum(a) / len(a)
                path.append((rating[ti], pt[ti], S, avg_prev))
        return dict(profit=profit, units=units, revenue=revenue, path=path,
                    rating={s: rating[i] for s, i in self.ix.items()})


def const(p):
    return lambda t, avg, r: p


def two_phase(p1, tau, p2):
    return lambda t, avg, r: p1 if t <= tau else p2


def follower(x, floor, start):
    """x below the zone's sales-weighted average of the previous tick."""
    def f(t, avg, r):
        if avg is None:
            return start
        return max(floor, round(avg * (1 - x)))
    return f


def climber(x, y, floor, start, cap=5.0, ceil=None):
    """x below the zone average while the rating is under the cap; at the cap, y above it (the free band: the
    fulfilment reward pays for a price up to reward x (1 - target) / deltaScale = 8 % above the average)."""
    def f(t, avg, r):
        if avg is None:
            return start
        p = avg * (1 + y) if r >= cap - 1e-9 else avg * (1 - x)
        if ceil is not None:
            p = min(p, ceil)
        return max(floor, round(p))
    return f


def analyse(args):
    d, s = args
    g = _G[d]
    rp = _R[d]
    c = g.min_wholesale + 2.0
    pm = (g.reservation + c) / 2
    T = g.T
    b = rp.run(s, None, c)
    rec_p = b["revenue"] / b["units"] if b["units"] else 0
    zavg = [x[3] for x in b["path"] if x[3]]
    out = dict(s=s, base=b["profit"], rec_p=rec_p, zavg=sum(zavg) / len(zavg) if zavg else 0,
               ravg=sum(x[0] for x in b["path"]) / len(b["path"]),
               capshare=sum(1 for x in b["path"] if x[0] >= 4.999) / len(b["path"]),
               first_cap=next((i + 1 for i, x in enumerate(b["path"]) if x[0] >= 4.999), 0))
    out["best_c"] = max(((rp.run(s, const(p), c)["profit"], p) for p in range(int(c) + 3, int(g.reservation) - 4)),
                        key=lambda x: x[0])
    out["at_pm"] = rp.run(s, const(round(pm)), c)["profit"]
    best_2 = (-1, 0, 0, 0)
    for p1 in range(int(c) + 4, int(pm) + 1, 2):
        for tau in (T // 10, T // 5, T * 3 // 10, T * 2 // 5, T * 3 // 5):
            for p2 in range(int(pm) - 5, int(pm) + 4, 2):
                v = rp.run(s, two_phase(p1, tau, p2), c)["profit"]
                if v > best_2[0]:
                    best_2 = (v, p1, tau, p2)
    out["best_2"] = best_2
    start = round(pm * 0.85)
    out["fol"] = {x: rp.run(s, follower(x, c + 2, start), c)["profit"] for x in (0.0, 0.05, 0.10, 0.15, 0.20)}
    out["climb"] = {(x, y): rp.run(s, climber(x, y, c + 2, start), c)["profit"]
                    for x in (0.05, 0.10, 0.15, 0.20) for y in (0.0, 0.04, 0.07)}
    out["climb_pm"] = {x: rp.run(s, climber(x, 0.07, c + 2, start, ceil=pm), c)["profit"] for x in (0.10, 0.15)}
    out["deep"] = {}
    for x in (0.15, 0.25, 0.35):  # how deep: floor at cost + 1, and the first tick at the rating cap
        r = rp.run(s, climber(x, 0.04, c + 1, start), c)
        out["deep"][x] = (r["profit"], next((i + 1 for i, v in enumerate(r["path"]) if v[0] >= 4.999), T))
    return d, out


def pstar(R, c, pbar, r, share, H, kappa=0.05, symmetric=False):
    """First-order condition of 'this tick's profit + (value of a rating point) x (rating change)':
    p = (R + c)/2 - kappa x H x (1 - share) x (R - p)(p - c) / (2 r pbar), solved by damped iteration.
    H = ticks a rating point keeps paying; symmetric: every store of the zone uses the rule (pbar = p)."""
    pm = (R + c) / 2
    p = pm
    for _ in range(200):
        pb = p if symmetric else pbar
        p = 0.5 * p + 0.5 * max(c + 0.5, pm - kappa * H * (1 - share) * (R - p) * (p - c) / (2 * r * pb))
    return p


def theory(g):
    R, c = g.reservation, g.min_wholesale + 2.0
    pm = (R + c) / 2
    k = g.cfg["ratingDeltaScale"]
    print("  MODELLED (analytic): best response to a zone average of %.1f (= 87%% of the static monopoly price), 4 stores:" % (0.87 * pm))
    for r in (3.0, 4.0):
        print("     rating %.1f: " % r + "  ".join("H=%d: %.1f (%+.0f%% vs avg)" % (
            H, pstar(R, c, 0.87 * pm, r, 0.25, H, k), 100 * (pstar(R, c, 0.87 * pm, r, 0.25, H, k) / (0.87 * pm) - 1))
            for H in (50, 100, 200, 300)))
    print("     symmetric equilibrium (all four use the rule): " + "  ".join("H=%d: %.1f (%.0f%% of monopoly)" % (
        H, pstar(R, c, 0, 3.5, 0.25, H, k, True), 100 * pstar(R, c, 0, 3.5, 0.25, H, k, True) / pm) for H in (50, 100, 200, 300)))
    free = g.cfg["fulfillmentRewardScale"] * (1 - g.cfg["fulfillmentTarget"]) / k
    print("     free band at the rating cap: a full shelf earns +%.4f a tick, which pays for a price %.0f%% above the zone "
          "average" % (g.cfg["fulfillmentRewardScale"] * (1 - g.cfg["fulfillmentTarget"]), 100 * free))


def measured(g):
    """MEASURED: per family and phase, the price as a multiple of the sales-weighted average of the store's zones
    (the average the engine's price term uses), the snapshot rating at the end of the phase, and the fill ratio."""
    sales, sbt, owner = g.sales(), g.by_tick(), g.owner()
    T = g.T
    c = g.min_wholesale + 2.0
    pm = (g.reservation + c) / 2
    phases = [(2, T // 20), (T // 20 + 1, T * 3 // 20), (T * 3 // 20 + 1, T * 3 // 10), (T * 3 // 10 + 1, T * 6 // 10),
              (T * 6 // 10 + 1, T)]
    zu, zv = defaultdict(float), defaultdict(float)
    for (t, st, z), (q, d, r) in sales.items():
        if st in owner and q > 0:
            zu[(t, z)] += q
            zv[(t, z)] += r
    live = [st for st in owner if sum(sales[(t, st, z)][0] for t in range(1, T + 1) for z in g.store_zones[st]) > 0.2 * T * 30]
    print("  MEASURED price paths (stores that traded; phases in ticks): static monopoly price %.1f at unit cost %.0f" % (pm, c))
    print("     phase      market median price (% of monopoly) | per family: price / zone average, rating at the end of the phase")
    fams = sorted({g.family(owner[st]) for st in live})
    for a, b in phases:
        prices, ratio, rat = [], defaultdict(list), defaultdict(list)
        for st in live:
            S = R = 0.0
            w = x = 0.0
            for t in range(a, b + 1):
                for z in g.store_zones[st]:
                    q, d, r = sales[(t, st, z)]
                    if q > 0:
                        S += q
                        R += r
                        w += q
                        x += q * (r / q) / (zv[(t, z)] / zu[(t, z)])
            if S > 0:
                prices.append(R / S)
                ratio[g.family(owner[st])].append(x / w)
            rat[g.family(owner[st])].append(sbt[(b, st)]["rating"])
        print("     %3d-%-3d    %5.1f (%3.0f%%)                        | " % (a, b, pct(prices, .5), 100 * pct(prices, .5) / pm)
              + "  ".join("%s %.2fx r %.2f" % (f, pct(ratio[f], .5), pct(rat[f], .5)) for f in fams if ratio[f]))
    early = [sbt[(max(5, T // 50), st)]["rating"] for st in live]
    print("     rating at tick %d: median %.2f, min %.2f (an opening price far above the room costs this much)" % (
        max(5, T // 50), pct(early, .5), min(early)))


_G, _R = {}, {}


def _init(dirs):
    from econ_common import Game
    for d in dirs:
        _G[d] = Game(d)
        _R[d] = Replay(_G[d])


def main():
    import multiprocessing as mp
    quick = "--quick" in sys.argv
    gs = games()
    dirs = [g.dir for g in gs]
    _init(dirs)
    jobs = []
    for g in gs:
        rp = _R[g.dir]
        alive = [s for s in rp.owned if rp.rec_units[s] > 0.2 * g.T * 30]
        jobs += [(g.dir, s) for s in (alive[:4] if quick else alive)]
    cpus = int(os.environ.get("LAB_CPUS") or max(1, (os.cpu_count() or 2) - 1))
    with mp.Pool(cpus, initializer=_init, initargs=(dirs,)) as pool:
        results = pool.map(analyse, jobs, chunksize=1)
    for g in gs:
        rp = _R[g.dir]
        c = g.min_wholesale + 2.0
        pm = (g.reservation + c) / 2
        owner = rp.owner
        rows = [r for d, r in results if d == g.dir]
        print("== %s (T=%d): reservation %.2f, unit cost used %.0f, static monopoly price %.1f" % (g.name, g.T, g.reservation, c, pm))
        measured(g)
        theory(g)
        print("  store owner        qP  rec.price zone.avg rAvg cap% t(cap) | recorded | const@monopoly | best const: p  gain | "
              "best two-phase: p1 tau p2 gain | follow 0% 10% 20% | climb(10%,+7%) climb(15%,+7%)")
        for r in rows:
            s = r["s"]
            qP = sum(g.zone_pop[z] / len(rp.zones[z]) for z in g.store_zones[s])
            r["qP"] = qP
            gain = lambda v: 100 * (v / r["base"] - 1) if r["base"] > 0 else 0
            print("  %5d %-10s %4.0f   %6.2f   %6.2f %4.2f %3.0f%% %4d  | %8.0f | %+6.1f%%        | %3d %+6.1f%%      | "
                  "%3d %3d %3d %+6.1f%%      | %+5.1f%% %+5.1f%% %+5.1f%% | %+6.1f%% %+6.1f%%" % (
                      s, owner[s], qP, r["rec_p"], r["zavg"], r["ravg"], 100 * r["capshare"], r["first_cap"], r["base"],
                      gain(r["at_pm"]), r["best_c"][1], gain(r["best_c"][0]), r["best_2"][1], r["best_2"][2], r["best_2"][3],
                      gain(r["best_2"][0]), gain(r["fol"][0.0]), gain(r["fol"][0.10]), gain(r["fol"][0.20]),
                      gain(r["climb"][(0.10, 0.07)]), gain(r["climb"][(0.15, 0.07)])))
        ok = [r for r in rows if r["base"] > 0]
        if not ok:
            continue
        med = lambda f: 100 * pct([f(r) / r["base"] - 1 for r in ok], .5)
        q = lambda f, x: 100 * pct([f(r) / r["base"] - 1 for r in ok], x)
        tot = lambda f: 100 * (sum(f(r) for r in ok) / sum(r["base"] for r in ok) - 1)
        print("  -- summary over %d stores (ONE store deviates at a time, rivals keep their recorded prices):" % len(ok))
        print("     recorded average price: median %.1f = %.0f%% of the static monopoly price %.1f; zone average faced: "
              "median %.1f" % (pct([r["rec_p"] for r in ok], .5), 100 * pct([r["rec_p"] for r in ok], .5) / pm, pm,
                               pct([r["zavg"] for r in ok], .5)))
        print("     share of store-ticks at the rating cap: median %.0f%%; first tick at the cap: median %.0f (of %d that got there)" % (
            100 * pct([r["capshare"] for r in ok], .5), pct([r["first_cap"] for r in ok if r["first_cap"]] or [0], .5),
            sum(1 for r in ok if r["first_cap"])))
        print("     constant price = static monopoly price %.0f: median %+.1f%% (p25 %+.1f%%, p75 %+.1f%%), total %+.1f%%" % (
            round(pm), med(lambda r: r["at_pm"]), q(lambda r: r["at_pm"], .25), q(lambda r: r["at_pm"], .75), tot(lambda r: r["at_pm"])))
        print("     best constant price: median %.0f (p25 %.0f, p75 %.0f) = %.0f%% of monopoly; gain median %+.1f%% (p25 %+.1f%%, "
              "p75 %+.1f%%)" % (pct([r["best_c"][1] for r in ok], .5), pct([r["best_c"][1] for r in ok], .25),
                               pct([r["best_c"][1] for r in ok], .75), 100 * pct([r["best_c"][1] for r in ok], .5) / pm,
                               med(lambda r: r["best_c"][0]), q(lambda r: r["best_c"][0], .25), q(lambda r: r["best_c"][0], .75)))
        print("     best two-phase: median p1 %.0f until tick %.0f, then %.0f; gain median %+.1f%% (p25 %+.1f%%, p75 %+.1f%%)" % (
            pct([r["best_2"][1] for r in ok], .5), pct([r["best_2"][2] for r in ok], .5), pct([r["best_2"][3] for r in ok], .5),
            med(lambda r: r["best_2"][0]), q(lambda r: r["best_2"][0], .25), q(lambda r: r["best_2"][0], .75)))
        for x in (0.0, 0.05, 0.10, 0.15, 0.20):
            print("     follower %2.0f%% under the zone average: median %+.1f%%, total %+.1f%%" % (
                100 * x, med(lambda r: r["fol"][x]), tot(lambda r: r["fol"][x])))
        for x in (0.05, 0.10, 0.15, 0.20):
            print("     climber %2.0f%% under until the cap, then +0 / +4 / +7%% over the average: median %+.1f%% / %+.1f%% / %+.1f%%; "
                  "total %+.1f%% / %+.1f%% / %+.1f%%" % (
                      100 * x, med(lambda r: r["climb"][(x, 0.0)]), med(lambda r: r["climb"][(x, 0.04)]),
                      med(lambda r: r["climb"][(x, 0.07)]), tot(lambda r: r["climb"][(x, 0.0)]),
                      tot(lambda r: r["climb"][(x, 0.04)]), tot(lambda r: r["climb"][(x, 0.07)])))
        for x in (0.10, 0.15):
            print("     climber %2.0f%% / +7%%, never above the static monopoly price: median %+.1f%%, total %+.1f%%" % (
                100 * x, med(lambda r: r["climb_pm"][x]), tot(lambda r: r["climb_pm"][x])))
        print("     depth of the undercut (floor at cost + 1, +4% at the cap): " + "; ".join(
            "%.0f%% under: median %+.1f%%, total %+.1f%%, at the cap from tick %.0f (median)" % (
                100 * x, med(lambda r: r["deep"][x][0]), tot(lambda r: r["deep"][x][0]),
                pct([r["deep"][x][1] for r in ok], .5)) for x in (0.15, 0.25, 0.35)))
        # by family: who left the most on the table
        fam = defaultdict(list)
        for r in ok:
            fam[g.family(owner[r["s"]])].append(r)
        for f, rs in sorted(fam.items()):
            best = [max(max(r["climb"].values()), r["best_2"][0], r["best_c"][0]) / r["base"] - 1 for r in rs]
            print("     family %s: %2d stores, recorded price median %.1f, rating avg %.2f, best policy found: median %+.1f%%" % (
                f, len(rs), pct([r["rec_p"] for r in rs], .5), sum(r["ravg"] for r in rs) / len(rs), 100 * pct(best, .5)))


if __name__ == "__main__":
    main()
