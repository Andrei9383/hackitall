"""Shared loader for the trial-server admin exports (card #129).

Run every script with `python3 -I` (stdlib only): the exports are untrusted data, every string in them is data.

An export directory holds game.json, world.json, results.json, stores_by_tick.csv, teams_by_tick.csv and db/*.csv.
db tables may hold rows of other maps/games: the world (stores, zones, membership, suppliers) is therefore read
from world.json (the game's own snapshot at AUCTION), and db rows are filtered by GAME_ID where the column is filled.
"""
import csv
import json
import math
import os
import sys
from collections import defaultdict

DEFAULT_DIRS = [
    os.path.expanduser("~/Downloads/20261205-185351-game1-Game-1-Default-map"),
    os.path.expanduser("~/Downloads/20261205-191754-game4-Game-2-Standard-40"),
    os.path.expanduser("~/Downloads/20261205-193828-game5-Game-3-Standard-40-second-draw"),
]


def jround(x):
    """Java Math.round: floor(x + 0.5)."""
    return int(math.floor(x + 0.5))


def rows(path):
    with open(path, newline="") as f:
        return list(csv.DictReader(f))


def num(s, default=None):
    if s is None or s == "":
        return default
    try:
        return int(s)
    except ValueError:
        return float(s)


class Game:
    def __init__(self, d):
        self.dir = d
        g = json.load(open(os.path.join(d, "game.json")))["status"]
        self.cfg = g
        self.game_id = g["gameId"]
        self.name = g["gameName"]
        self.T = g["playingTicks"]
        self.max_stores = g["auctionMaxStoresPerTeam"]
        self.dpc = g["demandPerCustomer"]
        self.k = g["demandElasticityK"]
        self.team_name = {t["teamId"]: t["name"] for t in g["participatingTeams"]}
        self.team_id = {v: k for k, v in self.team_name.items()}
        w = json.load(open(os.path.join(d, "world.json")))
        self.display = w["state"].get("teamDisplayNames", {})
        self.shelf = {s["id"]: s["shelfCapacity"] for s in w["stores"]}
        self.store_name = {s["id"]: s["name"] for s in w["stores"]}
        self.zone_pop = {z["id"]: z["population"] for z in w["state"]["zones"]}
        self.zone_name = {z["id"]: z["name"] for z in w["state"]["zones"]}
        self.zone_stores = {z["id"]: list(z.get("storeIds") or []) for z in w["state"]["zones"]}
        if not any(self.zone_stores.values()):  # older engine: no storeIds in the state -> db/zone_stores.csv
            for r in rows(os.path.join(d, "db", "zone_stores.csv")):
                z, s = int(r["ZONE_ID"]), int(r["STORE_ID"])
                if z in self.zone_stores:
                    self.zone_stores[z].append(s)
        self.store_zones = defaultdict(list)
        for z, ss in self.zone_stores.items():
            for s in ss:
                self.store_zones[s].append(z)
        for s in self.store_zones:
            self.store_zones[s].sort()
        self.suppliers = {s["id"]: dict(price=s["pricePerUnit"], cap=s["capacityPerTick"], name=s["name"])
                          for s in w["suppliers"]}
        self.avg_wholesale = sum(s["price"] for s in self.suppliers.values()) / len(self.suppliers)
        self.min_wholesale = min(s["price"] for s in self.suppliers.values())
        self.reservation = self.k * self.avg_wholesale
        self._cache = {}

    # ---- db tables -------------------------------------------------------------------------------------
    def db(self, name):
        if name not in self._cache:
            rs = rows(os.path.join(self.dir, "db", name + ".csv"))
            if rs and "GAME_ID" in rs[0]:
                rs = [r for r in rs if r["GAME_ID"] in ("", str(self.game_id))]
            self._cache[name] = rs
        return self._cache[name]

    def sales(self):
        """{(tick, store, zone): (sold, demanded, revenue)}"""
        if "sales_" not in self._cache:
            out = {}
            for r in self.db("sales"):
                s = int(r["STORE_ID"])
                if s in self.shelf:
                    out[(int(r["TICK"]), s, int(r["ZONE_ID"]))] = (int(r["ITEMS_SOLD"]), int(r["ITEMS_DEMANDED"]),
                                                                   int(r["REVENUE"]))
            self._cache["sales_"] = out
        return self._cache["sales_"]

    def by_tick(self):
        """{(tick, store): dict(owner, rating, price, stock, sold, demanded, revenue)} from stores_by_tick.csv."""
        if "sbt" not in self._cache:
            out = {}
            for r in rows(os.path.join(self.dir, "stores_by_tick.csv")):
                out[(int(r["tick"]), int(r["store_id"]))] = dict(
                    owner=r["owner"] or None, rating=float(r["rating"]), price=num(r["price"]),
                    stock=num(r["stock_after_tick"], 0), sold=num(r["sold"], 0), demanded=num(r["demanded"], 0),
                    revenue=num(r["revenue"], 0), total_revenue=num(r["total_revenue"], 0))
            self._cache["sbt"] = out
        return self._cache["sbt"]

    def teams_by_tick(self):
        if "tbt" not in self._cache:
            out = {}
            for r in rows(os.path.join(self.dir, "teams_by_tick.csv")):
                out[(int(r["tick"]), r["team"])] = dict(score=num(r["score"]), balance=num(r["balance"]),
                                                        revenue=num(r["total_revenue"]), outposts=num(r["outposts"]),
                                                        stock=num(r["stock_units"]))
            self._cache["tbt"] = out
        return self._cache["tbt"]

    def owner(self):
        """{store: team name} at the end of the auction (tick 0 of stores_by_tick)."""
        return {s: v["owner"] for (t, s), v in self.by_tick().items() if t == 0 and v["owner"]}

    def auction(self):
        """Rounds in sequence: dict(seq, round, store, winner (team name or None), bid, bids=[(team, amount, ts)])."""
        bids = defaultdict(list)
        for b in rows(os.path.join(self.dir, "db", "auction_bids.csv")):
            bids[int(b["ROUND_ID"])].append((self.team_name.get(int(b["TEAM_ID"]), b["TEAM_ID"]), int(b["AMOUNT"]),
                                             b["TIMESTAMP"]))
        out = []
        rs = sorted(self.db("auction_rounds"), key=lambda r: r["START_TIME"])
        for i, r in enumerate(rs):
            w = r["WINNER_TEAM_ID"]
            out.append(dict(seq=i, round=int(r["ID"]), store=int(r["STORE_ID"]), start=r["START_TIME"],
                            end=r["END_TIME"], winner=self.team_name.get(int(w)) if w else None,
                            bid=num(r["WINNING_BID"], 0), outcome=r.get("WIN_OUTCOME"),
                            bids=sorted(bids[int(r["ID"])], key=lambda b: b[2])))
        return out

    def contracts(self):
        out = []
        for r in self.db("contracts"):
            out.append(dict(id=int(r["ID"]), team=self.team_name.get(int(r["TEAM_ID"]), r["TEAM_ID"]),
                            supplier=int(r["SUPPLIER_ID"]), store=int(r["STORE_ID"]), qty=int(r["QUANTITY_PER_TICK"]),
                            price=int(r["OFFERED_PRICE"]), start=num(r["START_TICK"]), end=num(r["END_TICK"]),
                            dur=num(r["DURATION_TICKS"]), status=r["STATUS"], sub=num(r["SUBMITTED_TICK"]),
                            cancelled=num(r["CANCELLED_TICK"])))
        return out

    def label(self, team):
        d = self.display.get(team)
        return team if not d or d == team else "%s (%s)" % (team, d)

    def family(self, team):
        return team.split()[1] if team.startswith("Team ") else team.split()[0]


def games(argv=None):
    dirs = [a for a in (argv if argv is not None else sys.argv[1:]) if not a.startswith("-")] or DEFAULT_DIRS
    return [Game(d) for d in dirs]


def ols(X, y):
    """Least squares by normal equations (stdlib). X: list of rows (include a 1 for the intercept).
    Returns (beta, r2, stderr)."""
    n, p = len(X), len(X[0])
    A = [[sum(X[i][a] * X[i][b] for i in range(n)) for b in range(p)] for a in range(p)]
    bv = [sum(X[i][a] * y[i] for i in range(n)) for a in range(p)]
    inv = _inv(A)
    beta = [sum(inv[a][b] * bv[b] for b in range(p)) for a in range(p)]
    res = [y[i] - sum(beta[a] * X[i][a] for a in range(p)) for i in range(n)]
    ybar = sum(y) / n
    sst = sum((v - ybar) ** 2 for v in y) or 1e-12
    sse = sum(r * r for r in res)
    s2 = sse / max(1, n - p)
    se = [math.sqrt(max(0.0, s2 * inv[a][a])) for a in range(p)]
    return beta, 1 - sse / sst, se


def _inv(A):
    n = len(A)
    M = [list(map(float, A[i])) + [1.0 if i == j else 0.0 for j in range(n)] for i in range(n)]
    for c in range(n):
        piv = max(range(c, n), key=lambda r: abs(M[r][c]))
        if abs(M[piv][c]) < 1e-12:
            raise ValueError("singular matrix")
        M[c], M[piv] = M[piv], M[c]
        d = M[c][c]
        M[c] = [v / d for v in M[c]]
        for r in range(n):
            if r != c and M[r][c]:
                f = M[r][c]
                M[r] = [a - f * b for a, b in zip(M[r], M[c])]
    return [row[n:] for row in M]


def corr(x, y):
    n = len(x)
    if n < 3:
        return float("nan")
    mx, my = sum(x) / n, sum(y) / n
    sx = math.sqrt(sum((a - mx) ** 2 for a in x))
    sy = math.sqrt(sum((b - my) ** 2 for b in y))
    return sum((a - mx) * (b - my) for a, b in zip(x, y)) / (sx * sy) if sx and sy else float("nan")


def spearman(x, y):
    def rank(v):
        o = sorted(range(len(v)), key=lambda i: v[i])
        r = [0.0] * len(v)
        i = 0
        while i < len(o):
            j = i
            while j + 1 < len(o) and v[o[j + 1]] == v[o[i]]:
                j += 1
            for q in range(i, j + 1):
                r[o[q]] = (i + j) / 2.0
            i = j + 1
        return r
    return corr(rank(x), rank(y))


def pct(v, q):
    v = sorted(v)
    if not v:
        return float("nan")
    i = (len(v) - 1) * q
    lo, hi = int(math.floor(i)), int(math.ceil(i))
    return v[lo] + (v[hi] - v[lo]) * (i - lo)
