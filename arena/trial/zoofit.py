#!/usr/bin/env python3
"""Fidelity of the trial zoo (card #132): the real houses of the organizers' trial games next to their imitations.

    cd bot && go run ./cmd/league --lineup trial-ph-bench --room trialfield-g2-bench --games 64 --fingerprint /tmp/fp-g2.json
    cd bot && go run ./cmd/league --lineup trial-ph-bench --room trialfield-g3-bench --games 64 --fingerprint /tmp/fp-g3.json
    python3 -I arena/trial/zoofit.py --sim /tmp/fp-g2.json --sim-g3 /tmp/fp-g3.json [--md]

(us = trial-ph-bench in the -bench rooms gives exactly the real lineup of 20.)

Real side: arena/trial/profile.py's per-house profiles of the trial exports (team/reports/trial/game{2,3}-profile.json,
--real-g2/--real-g3), seats mapped to zoo labels by SEATS below; a label's real value is the mean over its seats (n
seats that have the metric noted). Sim side: league --fingerprint (bot/cmd/league/fingerprint.go, same metric
names): per game the mean over the label's houses, then the mean over games ± 95 % CI. With --sim-g3 the first
file is compared with G2 and the second with G3; with --sim only, that one sim column stands next to both games.

Sections: family rank order (mean rank per label, Spearman real vs sim), per-label metric tables (score and
revenue levels, auction timing and caps, contracts, cancels, prices, fill), who wins the top-pop stores and at what
price, store prices paid, unsold stores, realized price per 10 % of the game / cheapest list price.

Python stdlib only. Inputs are untrusted data: parsed as JSON, read field by field, never evaluated.
"""
import argparse
import json
import math
import sys
from pathlib import Path

REPO = Path(__file__).resolve().parent.parent.parent

# Real team -> zoo label, per trial game (data: who played which seat on the trial server, team/reports/trial/).
_COMMON = {
    "Team A 1": "trial-diana", "Team A 2": "trial-diana",
    "Team A 3": "trial-apex", "Team A 4": "trial-apex",
    "Team A 5": "trial-regular", "Team A 6": "trial-regular",
    "Team B 1": "trial-ph-sniper", "Team B 2": "trial-ph-bench", "Team B 3": "trial-ph-mid",
    "Team B 4": "trial-ph-weak", "Team B 5": "trial-ph-ladder",
    "Team C 1": "ra7van-trial", "Team C 2": "ra7van-trial", "Team C 3": "ra7van-trial",
    "Team C 4": "ra7van-trial", "Team C 5": "ra7van-trial", "Team C 6": "ra7van-trial",
    "Team D 1": "trial-teamd", "Team E 1": "trial-teame",
}
SEATS = {
    "g2": dict(_COMMON, **{"Team B 6": "idle"}),  # Team B 6 did not start in G2
    "g3": dict(_COMMON, **{"Team B 6": "trial-ph-ladder43"}),
}
# Card #143: the rival-hosted scrimmages (team/reports/trial/scout{1,2}-profile.json; display name -> zoo label as
# seated in league --room trialfield-scrim-t24 / -t26, bot/maps/trialrooms.go). Our decoy's seat "Yolooo 1" is
# `decoy` (run the fidelity rooms with --lineup decoy); in S1 ph0en1x's decoy is seated as `decoy` too.
SEATS["s1"] = {
    "Andrei 1": "trial-andrei", "Andrei 2": "trial-andrei", "Andrei 3": "trial-andrei",
    "Diana 1": "trial-regular-s1", "Wildcard 2": "trial-regular-s1", "Diana 2": "trial-regular-r",
    "Moto 1": "trial-moto1", "Moto 2": "trial-moto2", "ioan 1": "trial-teamd-s1",
    "EduardNita 1": "decoy", "Yolooo 1": "decoy", "Wildcard 1": "absent",
}
SEATS["s2"] = {
    "Diana 1": "trial-regular-s2", "Wildcard 2": "trial-regular-s2", "Diana 2": "trial-regular-r",
    "Andrei 2": "trial-andrei-s2", "Andrei 1": "trial-andrei", "Andrei 3": "trial-andrei",
    "Moto 2": "trial-moto2-s2", "Moto 1": "trial-moto1", "Ra7van 1": "ra7van-scrim", "Ra7van 2": "ra7van-scrim",
    "Wildcard 1": "trial-wildcard1", "EduardNita 1": "trial-ph-ladder-r", "Yolooo 1": "decoy",
}
EXCLUDED = {"g2": {"Team B 6"}, "g3": set(), "s1": {"Wildcard 1"}, "s2": set()}  # seats left out of the real statistics (DNS)
LABEL_ORDER = ["trial-diana", "trial-apex", "trial-regular", "trial-ph-sniper", "trial-ph-bench", "trial-ph-mid",
               "trial-ph-weak", "trial-ph-ladder", "trial-ph-ladder43", "ra7van-trial", "trial-teamd", "trial-teame"]

# (name shown, section, key, format). Derived keys: outcome.paid_per_store (store_spend / stores) and
# pricing.first_price (the first price set; real: warmup_prices_t0_5[0]).
METRICS = [
    ("rank", "outcome", "rank", "{:.2f}"),
    ("score", "outcome", "score", "{:,.0f}"),
    ("revenue", "outcome", "revenue", "{:,.0f}"),
    ("stores", "outcome", "stores", "{:.2f}"),
    ("store spend", "outcome", "store_spend", "{:,.0f}"),
    ("paid / store", "outcome", "paid_per_store", "{:,.0f}"),
    ("bids", "auction", "n_bids", "{:.1f}"),
    ("rounds bid", "auction", "n_rounds_bid", "{:.1f}"),
    ("first round bid", "auction", "first_round_bid", "{:.1f}"),
    ("bids / round", "auction", "bids_per_round", "{:.2f}"),
    ("bid ms before end (med)", "auction", "bid_t_end_ms_med", "{:,.0f}"),
    ("last bid ms before end (med)", "auction", "last_bid_t_end_ms_med", "{:,.0f}"),
    ("first bid (med)", "auction", "first_bid_med", "{:,.0f}"),
    ("max bid", "auction", "max_bid", "{:,.0f}"),
    ("max bid / balance", "auction", "max_pct_balance", "{:.3f}"),
    ("outbid answered", "auction", "outbid_answered_share", "{:.2f}"),
    ("contracts", "supply", "n_contracts", "{:.0f}"),
    ("duration (med)", "supply", "dur_med", "{:.1f}"),
    ("duration (mode)", "supply", "dur_mode", "{:.1f}"),
    ("qty (med)", "supply", "qty_med", "{:.1f}"),
    ("qty / shelf (med)", "supply", "qty_per_shelf_med", "{:.3f}"),
    ("premium (med)", "supply", "premium_med", "{:.2f}"),
    ("first contract tick", "supply", "first_contract_tick", "{:.1f}"),
    ("re-up lead (med)", "supply", "reup_lead_med", "{:.1f}"),
    ("cancels", "supply", "cancels", "{:.0f}"),
    ("cancels at last tick", "supply", "cancel_last_tick_share", "{:.2f}"),
    ("never started", "supply", "never_started", "{:.1f}"),
    ("paid beyond end", "supply", "paid_beyond_end", "{:,.0f}"),
    ("fill", "supply", "fill_ratio", "{:.3f}"),
    ("stockout ticks", "supply", "stockout_ticks_share", "{:.3f}"),
    ("overflow units", "supply", "overflow_units", "{:,.0f}"),
    ("first price", "pricing", "first_price", "{:,.0f}"),
    ("price (med)", "pricing", "price_med", "{:.1f}"),
    ("price / cheapest", "pricing", "markup_vs_cheapest", "{:.3f}"),
    ("price / zone peers", "pricing", "price_vs_zone_peers_med", "{:.3f}"),
    ("realized price (med)", "pricing", "realized_price_med", "{:.1f}"),
    ("price, ticks T-60..T-30", "pricing", "price_prev30_med", "{:.1f}"),
    ("price, last 30 ticks", "pricing", "price_last30_med", "{:.1f}"),
    ("price changes / 100 ticks / store", "pricing", "changes_per_100_ticks_per_store", "{:.1f}"),
]
BUCKETS = 10


# ------------------------------------------------------------------------------------------------ safe reading
def num(x):
    """A finite number, or None (bools and anything else are not numbers here)."""
    if isinstance(x, bool) or not isinstance(x, (int, float)):
        return None
    return float(x) if math.isfinite(x) else None


def obj(x):
    return x if isinstance(x, dict) else {}


def arr(x):
    return x if isinstance(x, list) else []


def text(x):
    return x if isinstance(x, str) else ""


def metric(house, section, key):
    """A house record's metric (real profile or sim fingerprint: same layout), derived keys included."""
    h = obj(house)
    sec = obj(h.get(section))
    if section == "outcome" and key == "paid_per_store":
        v = num(sec.get("paid_per_store"))
        if v is not None:
            return v
        spend, stores = num(sec.get("store_spend")), num(sec.get("stores"))
        return spend / stores if spend is not None and stores else None
    if section == "pricing" and key == "first_price":
        v = num(sec.get("first_price"))
        if v is not None:
            return v
        warm = arr(sec.get("warmup_prices_t0_5"))
        return num(warm[0]) if warm else None
    return num(sec.get(key))


def mean(xs):
    xs = [x for x in xs if x is not None]
    return sum(xs) / len(xs) if xs else None


def mean_ci(xs):
    xs = [x for x in xs if x is not None]
    if not xs:
        return None, None, 0
    m = sum(xs) / len(xs)
    if len(xs) < 2:
        return m, None, 1
    var = sum((x - m) ** 2 for x in xs) / (len(xs) - 1)
    return m, 1.96 * math.sqrt(var / len(xs)), len(xs)


def load(path):
    with open(path, encoding="utf-8") as f:
        return json.load(f)


def norm_label(label):
    """A sim label as zoofit compares it: a field house that shares our strategy is '<name>~field' in the league."""
    label = text(label)
    return label[:-len("~field")] if label.endswith("~field") else label


# ------------------------------------------------------------------------------------------------ real side
class Real:
    """One real trial game: per label, the seat records (DNS seats excluded)."""

    def __init__(self, data, game):
        self.game = game
        d = obj(data)
        self.houses = obj(d.get("houses"))
        self.rounds = [obj(r) for r in arr(d.get("rounds"))]
        self.engine = obj(d.get("engine"))
        prices = [num(p) for p in arr(self.engine.get("supplier_prices"))]
        prices = [p for p in prices if p is not None]
        self.cheapest = min(prices) if prices else None
        self.by_label = {}
        for team, rec in self.houses.items():
            lab = SEATS[game].get(team)
            if lab is None or team in EXCLUDED[game]:
                continue
            self.by_label.setdefault(lab, []).append(obj(rec))

    def label_of(self, team):
        return SEATS[self.game].get(text(team), text(team) or "")

    def value(self, label, section, key):
        recs = self.by_label.get(label, [])
        vals = [metric(r, section, key) for r in recs]
        have = [v for v in vals if v is not None]
        return (mean(have), len(have), len(recs))

    def top_pop(self, k):
        rs = sorted((r for r in self.rounds if num(r.get("pop_rank")) is not None), key=lambda r: (num(r.get("pop_rank")), num(r.get("seq")) or 0))
        return [(self.label_of(r.get("winner")) if r.get("winner") else "(unsold)", num(r.get("price"))) for r in rs[:k]]

    def store_prices(self):
        """label -> prices of the stores its seats won."""
        out = {}
        for r in self.rounds:
            if r.get("winner"):
                team = text(r.get("winner"))
                if team in EXCLUDED[self.game]:
                    continue
                out.setdefault(self.label_of(team), []).append(num(r.get("price")))
        return out

    def unsold(self):
        return sum(1 for r in self.rounds if not r.get("winner"))

    def sold_mean(self):
        return mean([num(r.get("price")) for r in self.rounds if r.get("winner")])


# ------------------------------------------------------------------------------------------------ sim side
class Sim:
    """A league --fingerprint file: per game, per label, the house records."""

    def __init__(self, data):
        d = obj(data)
        self.games = [obj(g) for g in arr(d.get("games")) if isinstance(g, dict)]
        self.command = text(d.get("command"))
        self.maps = sorted({text(g.get("map")) for g in self.games})
        self.labels = []
        for g in self.games:
            for h in arr(g.get("houses")):
                lab = norm_label(obj(h).get("label"))
                if lab and lab not in self.labels:
                    self.labels.append(lab)

    def houses(self, g, label):
        return [obj(h) for h in arr(g.get("houses")) if norm_label(obj(h).get("label")) == label]

    def per_game(self, label, fn):
        """fn(house) per house -> mean over the label's houses, per game (games without a value are skipped)."""
        out = []
        for g in self.games:
            vals = [fn(h, g) for h in self.houses(g, label)]
            out.append(mean(vals))
        return out

    def value(self, label, section, key):
        return mean_ci(self.per_game(label, lambda h, g: metric(h, section, key)))

    def top_pop(self, k):
        """label -> (stores won among the top-k pop stores, their prices), over all games; and the number of stores."""
        won, total = {}, 0
        for g in self.games:
            for t in arr(obj(g.get("top_pop")).get(f"top{k}")):
                t = obj(t)
                total += 1
                lab = norm_label(t.get("winner")) or "(unsold)"
                won.setdefault(lab, []).append(num(t.get("price")))
        return won, total

    def engine(self, key):
        return mean_ci([num(obj(g.get("engine")).get(key)) for g in self.games])

    def buckets(self, label):
        """Per bucket: mean over games of the label's realized price / cheapest list price."""
        out = []
        for b in range(BUCKETS):
            def f(h, g, b=b):
                xs = arr(obj(h.get("pricing")).get("realized_vs_cheapest_buckets"))
                return num(xs[b]) if b < len(xs) else None
            out.append(mean_ci(self.per_game(label, f)))
        return out


# ------------------------------------------------------------------------------------------------ output
def esc(s):
    return str(s).replace("|", "\\|").replace("\n", " ").replace("\r", " ")


def fmt(v, f="{:.2f}"):
    if v is None:
        return "–"
    try:
        return f.format(v)
    except (ValueError, TypeError):
        return str(v)


def fmt_ci(m, ci, f):
    if m is None:
        return "–"
    return fmt(m, f) + ("" if ci is None else " ± " + fmt(ci, f))


def table(rows, header, md):
    rows = [[esc(c) if md else str(c) for c in r] for r in rows]
    header = [esc(h) if md else h for h in header]
    if md:
        out = ["| " + " | ".join(header) + " |", "|" + "|".join("---" if i == 0 else "---:" for i in range(len(header))) + "|"]
        out += ["| " + " | ".join(r) + " |" for r in rows]
        return "\n".join(out)
    w = [max(len(h), *(len(r[i]) for r in rows)) if rows else len(h) for i, h in enumerate(header)]
    line = lambda r: "  ".join(c.ljust(w[i]) if i == 0 else c.rjust(w[i]) for i, c in enumerate(r))  # noqa: E731
    return "\n".join([line(header), line(["-" * x for x in w])] + [line(r) for r in rows])


def heading(s, md, level=2):
    return ("#" * level + " " + s) if md else ("\n" + s + "\n" + "=" * len(s))


def ranks(vals):
    """Average ranks (1 = smallest) of a list of numbers."""
    order = sorted(range(len(vals)), key=lambda i: vals[i])
    r = [0.0] * len(vals)
    i = 0
    while i < len(order):
        j = i
        while j + 1 < len(order) and vals[order[j + 1]] == vals[order[i]]:
            j += 1
        for k in range(i, j + 1):
            r[order[k]] = (i + j) / 2 + 1
        i = j + 1
    return r


def spearman(xs, ys):
    pairs = [(x, y) for x, y in zip(xs, ys) if x is not None and y is not None]
    if len(pairs) < 3:
        return None
    rx, ry = ranks([p[0] for p in pairs]), ranks([p[1] for p in pairs])
    mx, my = sum(rx) / len(rx), sum(ry) / len(ry)
    sx = math.sqrt(sum((a - mx) ** 2 for a in rx))
    sy = math.sqrt(sum((b - my) ** 2 for b in ry))
    if sx == 0 or sy == 0:
        return None
    return sum((a - mx) * (b - my) for a, b in zip(rx, ry)) / (sx * sy)


def report(real2, real3, sim, sim3, md):
    """The whole comparison as text (Markdown with md)."""
    out = []
    sims = [("sim", sim)] + ([("sim G3", sim3)] if sim3 else [])
    out.append(heading("Trial zoo fidelity: real trial houses vs league --fingerprint", md, 1))
    for name, s in sims:
        out.append(f"- {name}: {len(s.games)} games on {', '.join(s.maps) or '?'}" + (f" (`{esc(s.command)}`)" if md and s.command else ""))
    if sim3:
        out.append("- sim is compared with G2, sim G3 with G3; real = mean over the label's seats (n seats with the metric / seats)")
    else:
        out.append("- one sim column next to both real games; real = mean over the label's seats (n seats with the metric / seats)")
    out.append("- sim = mean over games of the label's per-game mean, ± 95 % CI over games")
    labels = [l for l in LABEL_ORDER if l in real2.by_label or l in real3.by_label or any(l in s.labels for _, s in sims)]
    labels += [l for _, s in sims for l in s.labels if l not in labels]
    seen = set()
    labels = [l for l in labels if not (l in seen or seen.add(l))]

    # -- rank order
    out.append(heading("Family rank order (mean rank per label)", md))
    rows, r2s, r3s, s1, s3 = [], [], [], [], []
    for l in labels:
        a = real2.value(l, "outcome", "rank")
        b = real3.value(l, "outcome", "rank")
        row = [l, fmt(a[0]) + (f" ({a[2]})" if a[2] else ""), fmt(b[0]) + (f" ({b[2]})" if b[2] else "")]
        for _, s in sims:
            m, ci, _ = s.value(l, "outcome", "rank")
            row.append(fmt_ci(m, ci, "{:.2f}"))
        rows.append(row)
        r2s.append(a[0])
        r3s.append(b[0])
        s1.append(sim.value(l, "outcome", "rank")[0])
        s3.append((sim3 or sim).value(l, "outcome", "rank")[0])
    rows.sort(key=lambda r: float(r[3].split()[0]) if r[3] != "–" else 99)
    out.append(table(rows, ["label", "real G2 (seats)", "real G3 (seats)"] + [n for n, _ in sims], md))
    out.append(f"\nSpearman rank correlation of the label means: real G2 vs sim {fmt(spearman(r2s, s1))}, "
               f"real G3 vs {'sim G3' if sim3 else 'sim'} {fmt(spearman(r3s, s3))}")

    # -- per label metrics
    out.append(heading("Per label: real vs sim", md))
    for l in labels:
        out.append(heading(l, md, 3) if md else "\n" + l + "\n" + "-" * len(l))
        rows = []
        for name, section, key, f in METRICS:
            a, b = real2.value(l, section, key), real3.value(l, section, key)
            row = [name, fmt(a[0], f) + (f" ({a[1]}/{a[2]})" if a[2] and a[1] != a[2] else ""),
                   fmt(b[0], f) + (f" ({b[1]}/{b[2]})" if b[2] and b[1] != b[2] else "")]
            for sname, s in sims:
                m, ci, _ = s.value(l, section, key)
                row.append(fmt_ci(m, ci, f))
            # sim / real: sim vs G2 (or both games' mean with one sim), sim G3 vs G3
            ref = a[0] if sim3 else mean([a[0], b[0]])
            m1 = sim.value(l, section, key)[0]
            ratio = [fmt(m1 / ref if (m1 is not None and ref) else None, "{:.2f}")]
            if sim3:
                m3 = sim3.value(l, section, key)[0]
                ratio.append(fmt(m3 / b[0] if (m3 is not None and b[0]) else None, "{:.2f}"))
            rows.append(row + ratio)
        hdr = ["metric", f"real G2 ({len(real2.by_label.get(l, []))})", f"real G3 ({len(real3.by_label.get(l, []))})"]
        hdr += [n for n, _ in sims] + (["sim/G2", "simG3/G3"] if sim3 else ["sim/real"])
        out.append(table(rows, hdr, md))

    # -- top-pop stores
    out.append(heading("Who wins the top-pop stores", md))
    for k in (1, 3, 5):
        r2 = real2.top_pop(k)
        r3 = real3.top_pop(k)
        out.append(f"\ntop-{k} pop stores — real G2: " + ", ".join(f"{w} {fmt(p, '{:,.0f}')}" for w, p in r2)
                   + " · real G3: " + ", ".join(f"{w} {fmt(p, '{:,.0f}')}" for w, p in r3))
        rows = []
        for name, s in sims:
            won, total = s.top_pop(k)
            for lab, prices in sorted(won.items(), key=lambda kv: -len(kv[1])):
                rows.append([name, lab, f"{100 * len(prices) / total:.1f}%" if total else "–", fmt(mean(prices), "{:,.0f}")])
        if rows:
            out.append("")
            out.append(table(rows, ["sim", "winner", f"share of top-{k} stores", "mean price"], md))

    # -- store prices
    out.append(heading("Store prices paid", md))
    p2, p3 = real2.store_prices(), real3.store_prices()
    rows = []
    for l in labels:
        row = [l, fmt(mean(p2.get(l, [])), "{:,.0f}") + (f" ({len(p2[l])})" if p2.get(l) else ""),
               fmt(mean(p3.get(l, [])), "{:,.0f}") + (f" ({len(p3[l])})" if p3.get(l) else "")]
        for _, s in sims:
            m, ci, _ = s.value(l, "outcome", "paid_per_store")
            row.append(fmt_ci(m, ci, "{:,.0f}"))
        rows.append(row)
    out.append(table(rows, ["label", "real G2 (stores)", "real G3 (stores)"] + [n + " paid/store" for n, _ in sims], md))
    rows = [["unsold stores", fmt(real2.unsold(), "{:.0f}"), fmt(real3.unsold(), "{:.0f}")] +
            [fmt_ci(*s.engine("unsold_stores")[:2], "{:.1f}") for _, s in sims],
            ["mean price of stores sold", fmt(real2.sold_mean(), "{:,.0f}"), fmt(real3.sold_mean(), "{:,.0f}")] +
            [fmt_ci(*s.engine("sold_price_mean")[:2], "{:,.0f}") for _, s in sims]]
    out.append("")
    out.append(table(rows, ["game", "real G2", "real G3"] + [n for n, _ in sims], md))

    # -- price levels per bucket
    out.append(heading("Realized price / cheapest list price, per 10 % of the game", md))
    out.append("Real per-bucket prices are not in the profile JSONs: the real columns are realized_price_med and "
               "price_last30_med / cheapest list price (G2 | G3).")
    rows = []
    for l in labels:
        reals = []
        for r in (real2, real3):
            rm, lm = r.value(l, "pricing", "realized_price_med")[0], r.value(l, "pricing", "price_last30_med")[0]
            c = r.cheapest
            reals.append(f"{fmt(rm / c if rm is not None and c else None)}/{fmt(lm / c if lm is not None and c else None)}")
        for name, s in sims:
            bs = s.buckets(l)
            if all(m is None for m, _, _ in bs):
                continue
            rows.append([l, name] + [fmt(m) for m, _, _ in bs] + reals)
    out.append(table(rows, ["label", "sim"] + [f"b{b + 1}" for b in range(BUCKETS)] + ["real G2 med/last30", "real G3 med/last30"], md))
    if md:  # Markdown: every block (heading, list item, paragraph, table) apart
        return "\n\n".join(b.strip("\n") for b in out if b.strip()) + "\n"
    return "\n".join(out) + "\n"


def main(argv=None):
    ap = argparse.ArgumentParser(description=__doc__.split("\n\n")[0])
    ap.add_argument("--real-g2", default=str(REPO / "team" / "reports" / "trial" / "game2-profile.json"))
    ap.add_argument("--real-g3", default=str(REPO / "team" / "reports" / "trial" / "game3-profile.json"))
    ap.add_argument("--sim", required=True, help="league --fingerprint JSON (compared with G2 when --sim-g3 is given)")
    ap.add_argument("--sim-g3", help="league --fingerprint JSON of the G3 room")
    ap.add_argument("--md", action="store_true", help="Markdown tables, ready for a report")
    ap.add_argument("--scrim", action="store_true", help="card #143: compare with the scrimmages instead: real = "
                    "scout1/scout2-profile.json (S1 t24 / S2 t26), --sim = room trialfield-scrim-t24, --sim-g3 = -t26")
    a = ap.parse_args(argv)
    try:
        if a.scrim:
            d = REPO / "team" / "reports" / "trial"
            real2, real3 = Real(load(d / "scout1-profile.json"), "s1"), Real(load(d / "scout2-profile.json"), "s2")
        else:
            real2, real3 = Real(load(a.real_g2), "g2"), Real(load(a.real_g3), "g3")
        sim = Sim(load(a.sim))
        sim3 = Sim(load(a.sim_g3)) if a.sim_g3 else None
    except (OSError, ValueError) as e:
        print(f"zoofit: {e}", file=sys.stderr)
        return 1
    if not sim.games or (sim3 is not None and not sim3.games):
        print("zoofit: no games in the fingerprint file", file=sys.stderr)
        return 1
    out = report(real2, real3, sim, sim3, a.md)
    if a.scrim:
        out = out.replace("real trial houses", "real scrimmage houses").replace("G2", "S1").replace("G3", "S2")
    sys.stdout.write(out)
    return 0


if __name__ == "__main__":
    sys.exit(main())
