"""Collect the ablation runs of a card (team/pitch/run-ablation.sh) into tables and charts for the pitch.

    python3 team/pitch/ablation.py 115            -> team/pitch/ablation.md, ablation.png, field.png

Reads `lab show <card>` and the logs of its passed league runs:
- gauntlet A/B runs (param baseline=spice@bot/params/ablation/X.json): the T=500 A/B table, rows control, the diverse
  room and "all rooms" (both pooled per game). The change is (sum spice - sum spice-without-X) / sum spice-without-X,
  i.e. what component X adds to spice's TOTAL score, with the 95 % interval over games (gauntlet.py's "total" columns);
- field runs (param lineup=...): league's per-strategy table (mean score, rank, win %, DNQ %).
Runs with a suite parameter are the main grid; gauntlet runs without one are the network-stress cells (jitter 150 ms,
clock skew +-200 ms, finals40). Charts need matplotlib.
"""
from __future__ import annotations

import re
import subprocess
import sys
from concurrent.futures import ThreadPoolExecutor
from pathlib import Path

OUT = Path(__file__).resolve().parent

# off-file -> (component, cards, group); order = the order of the pitch
COMPONENTS = {
    "auction-v2-off": ("Auction v2: hidden-window snipe + sealed-bid optimizer", "#60", "auction"),
    "snipe-tail-off": ("Tail-aware snipe lead (network jitter)", "#65", "auction"),
    "guard-off": ("Auction guard, rules 1-3 (slot panic, room price, slot discipline)", "#57 #61 #72", "auction"),
    "slot-discipline-off": ("Slot discipline alone (rule 2)", "#61", "auction"),
    "polish-off": ("Slot-1 budget guard, rank-aware snipers, tick-0 cash guard", "#63", "auction"),
    "reputation-off": ("Reputation pricing (price = monopoly - value of rating)", "#20", "pricing"),
    "pricing-v2-off": ("Pricing v2: soft horizon, censored ratings, joint own zones", "#59", "pricing"),
    "supply-v2-off": ("Supply v2: overflow sizing, penalty probe, queue visibility", "#56", "supply"),
    "supply-tactics-off": ("Cancel at endTick-1 + last contracts past T", "#21", "supply"),
    "premiums-off": ("No flat supply premiums (pre-#95 premiums back)", "#95", "supply"),
    "premswitch-off": ("Scarce-map premium switch", "#101", "supply"),
    "all-off": ("Every component above switched off", "all", "all"),
}

AB_ROW = re.compile(r"^(?P<room>all rooms|\S+)\s+(?P<us>[\d,]+)\s+(?P<base>[\d,]+)\s+(?P<rest>.*)$")
TOTAL = re.compile(r"([+-]?\d+\.\d)%\s+\[([+-]?\d+\.\d)%, ([+-]?\d+\.\d)%\]")
RANK = re.compile(r"(\d+\.\d+)/(\d+\.\d+)")
LEAGUE_ROW = re.compile(r"^(\S+)\s+(\d+)\s+(\d+)\s+(\d+)\s+([\d.]+)\s+([\d.]+)\s+([\d.]+)\s+([\d.]+)\s+(\d+)\s+([\d.]+)\s+([\d.]+)\s*$")


def sh(*args: str) -> str:
    return subprocess.run(args, capture_output=True, text=True, timeout=120).stdout


def runs(card: str) -> list[tuple[str, dict]]:
    out = []
    for line in sh("lab", "show", card).splitlines():
        m = re.match(r"^\s+league#(\d+) .* passed on \S+ \S+ (.*)$", line)
        if m:
            params = dict(re.findall(r"(\w+)=(\S+)", m[2]))
            out.append((m[1], params))
    return out


def parse_ab(log: str, t: int = 500) -> dict:
    """{room: {us, base, total, lo, hi, rank_us, rank_base}} from the A/B T=<t> table of a gauntlet log."""
    rows, on = {}, False
    for line in log.splitlines():
        if line.startswith(f"A/B T={t}:"):
            on = True
            continue
        if on and (not line.strip() or line.startswith("LAB_METRIC") or line.startswith("A/B T=")):
            if rows:
                break
            continue
        if not on or line.startswith("room "):
            continue
        m = AB_ROW.match(line)
        if not m:
            continue
        tot = TOTAL.findall(m["rest"])
        if not tot:
            continue
        total, lo, hi = map(float, tot[-1])
        rk = RANK.search(m["rest"])
        rows[m["room"]] = dict(us=int(m["us"].replace(",", "")), base=int(m["base"].replace(",", "")), total=total,
                               lo=lo, hi=hi, rank_us=float(rk[1]) if rk and m["room"] != "all rooms" else None,
                               rank_base=float(rk[2]) if rk and m["room"] != "all rooms" else None)
    return rows


def parse_field(log: str) -> list[dict]:
    rows, seen = [], set()
    for line in log.splitlines():
        m = LEAGUE_ROW.match(line)
        if m and m[1] != "strategy" and m[1] not in seen:
            seen.add(m[1])
            rows.append(dict(strategy=m[1], n=int(m[2]), score=int(m[3]), ci=int(m[4]), rank=float(m[5]),
                             win=float(m[6]), dnq=float(m[7]), stores=float(m[8])))
        if line.startswith("per suite map"):
            break
    return rows


def pct(x: float) -> str:
    return f"{x:+.1f} %"


def fmt_m(x: float) -> str:
    return f"{x / 1e6:.2f} M"


# ---------------- charts (matplotlib) ----------------

def bar_chart(path: Path, title: str, labels: list[str], series: list[tuple[str, str, list]], note: str,
              unit: str = "%") -> None:
    """Horizontal bars with 95 % whiskers. series: (name, colour, [(value, lo, hi) or None per label])."""
    import matplotlib
    matplotlib.use("Agg")
    import matplotlib.pyplot as plt

    n, k = len(labels), len(series)
    h = 0.8 / k
    fig, ax = plt.subplots(figsize=(11, 0.55 * n * max(1, k * 0.7) + 1.6), dpi=150)
    for j, (name, colour, s) in enumerate(series):
        for i, c in enumerate(s):
            if not c:
                continue
            val, lo, hi = c
            y = i + (j - (k - 1) / 2) * h
            ax.barh(y, val, height=h * 0.9, color=colour, label=name if i == next(ii for ii, cc in enumerate(s) if cc) else None)
            ax.errorbar(val, y, xerr=[[val - lo], [hi - val]], fmt="none", ecolor="#111", elinewidth=1, capsize=3)
            ax.text(hi if val >= 0 else lo, y, f"  {val:+.1f}  " if unit == "%" else f"  {val:.2f}  ",
                    va="center", ha="left" if val >= 0 else "right", fontsize=8, color="#333")
    ax.set_yticks(range(n))
    ax.set_yticklabels(labels, fontsize=9)
    ax.invert_yaxis()
    ax.axvline(0, color="#333", linewidth=0.8)
    ax.grid(axis="x", color="#e5e5e5")
    ax.set_axisbelow(True)
    ax.set_xlabel(f"change of spice's total score, {unit}" if unit == "%" else unit)
    fig.suptitle(title, fontsize=13, x=0.01, ha="left", fontweight="bold")
    fig.text(0.01, 0.005, note, fontsize=8, color="#555")
    for side in ("top", "right"):
        ax.spines[side].set_visible(False)
    ax.legend(loc="lower right", fontsize=9, frameon=False)
    fig.tight_layout(rect=(0, 0.03, 1, 0.97))
    fig.savefig(path)
    plt.close(fig)


def field_chart(path: Path, title: str, suites: dict[str, list[dict]], note: str) -> None:
    """Mean score per strategy for each suite, sorted by the first suite."""
    first = next(iter(suites.values()))
    order = [r["strategy"] for r in sorted(first, key=lambda r: -r["score"])]
    series = []
    for (name, rows), colour in zip(suites.items(), ["#2563eb", "#f59e0b"]):
        by = {r["strategy"]: r for r in rows}
        series.append((name, colour, [(by[s]["score"] / 1e6, (by[s]["score"] - by[s]["ci"]) / 1e6,
                                       (by[s]["score"] + by[s]["ci"]) / 1e6) if s in by else None for s in order]))
    bar_chart(path, title, order, series, note, unit="mean final net worth per house, millions")


def main() -> None:
    card = sys.argv[1] if len(sys.argv) > 1 else "115"
    rs = runs(card)
    with ThreadPoolExecutor(8) as ex:
        logs = dict(zip([r for r, _ in rs], ex.map(lambda r: sh("lab", "logs", r), [r for r, _ in rs])))
    ab, net, field = {}, {}, {}
    for rid, p in rs:
        if "baseline" in p:
            key = Path(p["baseline"].split("@", 1)[1]).stem
            rows = parse_ab(logs[rid])
            if not rows:
                continue
            if "suite" in p:
                ab[(key, p["suite"])] = (rid, rows)
            else:
                net[key] = (rid, rows)
        elif "lineup" in p and "suite" in p:
            field[p["suite"]] = (rid, parse_field(logs[rid]))

    md = [f"# Ablation of spice at T=500 (card #{card})", "",
          "Generated by `python3 team/pitch/ablation.py " + card + "` from the card's lab runs (`team/pitch/run-ablation.sh`).",
          "Worth of a component = paired change of spice's TOTAL score when it is on vs off, "
          "(sum spice - sum spice-without-it) / sum spice-without-it, 128 games per room, the same games for both arms, "
          "T=500 hidden, preset finals, map visible, seeds 31000+. Interval: 95 % Student t over games. "
          "\"pooled\" = control + diverse room summed per game (they share seeds: count it as one sample of 128 games, not two).", ""]
    hdr = "| component | cards | finals40 pooled | likely pooled | finals40 control | finals40 diverse | likely control | likely diverse | runs |"
    md += ["## Each component switched off alone", "", hdr, "|" + "---|" * 9]

    def cell(rows: dict, room_prefix: str) -> str:
        r = next((v for k, v in rows.items() if k.startswith(room_prefix)), None)
        return f"{pct(r['total'])} [{r['lo']:+.1f}, {r['hi']:+.1f}]" if r else "-"

    for key, (name, cards, _) in COMPONENTS.items():
        f = ab.get((key, "finals40"))
        l = ab.get((key, "likely"))
        if not f and not l:
            md.append(f"| {name} | {cards} | (pending) | | | | | | |")
            continue
        fr, lr = (f[1] if f else {}), (l[1] if l else {})
        md.append(f"| {name} | {cards} | **{cell(fr, 'all rooms')}** | **{cell(lr, 'all rooms')}** | {cell(fr, 'control')} | "
                  f"{cell(fr, 'diverse')} | {cell(lr, 'control')} | {cell(lr, 'diverse')} | "
                  f"{', '.join(x[0] for x in (f, l) if x)} |")
    if net:
        md += ["", "## Network stress (finals40, jitter 150 ms, clock skew +-200 ms)", "",
               "| component | pooled | control | diverse | run |", "|---|---|---|---|---|"]
        for key, (rid, rows) in net.items():
            md.append(f"| {COMPONENTS[key][0]} | **{cell(rows, 'all rooms')}** | {cell(rows, 'control')} | "
                      f"{cell(rows, 'diverse')} | {rid} |")
        md += ["", "The diverse room draws each house's network class itself (league --room), so --jitter / --clock-skew "
               "reach only the control room: read the control column (the diverse column repeats the default-network run)."]
    if field:
        md += ["", "## Spice in one field with the rival ports and the strongest zoo bots (20 houses, T=500, 128 games)", ""]
        for suite, (rid, rows) in field.items():
            md += [f"**{suite}** (lab run {rid})", "", "| strategy | houses | mean score | 95 % | mean rank | win % | DNQ % |",
                   "|---|---|---|---|---|---|---|"]
            for r in sorted(rows, key=lambda r: r["rank"]):
                md.append(f"| {r['strategy']} | {r['n']} | {fmt_m(r['score'])} | ±{r['ci'] / 1e6:.2f} | {r['rank']:.2f} | "
                          f"{r['win']:.1f} | {r['dnq']:.1f} |")
            md.append("")
    (OUT / "ablation.md").write_text("\n".join(md) + "\n")

    # chart: the single components; all-off is off-scale (in the note), slot-discipline-off duplicates guard-off when
    # rules 1 and 3 change nothing, premswitch-off is 0 by design on these maps (it fires on scarce maps only)
    def same(a: str, b: str) -> bool:
        tot = lambda k, s: {room: r["total"] for room, r in ab.get((k, s), (0, {}))[1].items()}
        return all(tot(a, s) == tot(b, s) for s in ("finals40", "likely"))
    skip = {"all-off"} | ({"slot-discipline-off"} if same("guard-off", "slot-discipline-off") else set())
    skip |= {k for k in ("premswitch-off",) if all(r["total"] == 0 and r["lo"] == 0 and r["hi"] == 0
                                                   for s in ("finals40", "likely") for r in ab.get((k, s), (0, {}))[1].values())}
    keys = [k for k in COMPONENTS if k not in skip and ((k, "finals40") in ab or (k, "likely") in ab)]
    keys.sort(key=lambda k: -max((ab.get((k, s), (0, {}))[1].get("all rooms", {}).get("total", -99) for s in ("finals40", "likely"))))
    allf = {s: ab.get(("all-off", s), (0, {}))[1].get("all rooms") for s in ("finals40", "likely")}
    all_note = "; everything off: " + ", ".join(f"{s} {r['total']:+.0f} %" for s, r in allf.items() if r) if any(allf.values()) else ""
    if keys:
        series = []
        for suite, colour in (("finals40", "#2563eb"), ("likely", "#f59e0b")):
            s = []
            for k in keys:
                rows = ab.get((k, suite), (None, {}))[1]
                r = rows.get("all rooms")
                s.append((r["total"], r["lo"], r["hi"]) if r else None)
            series.append((suite + " maps", colour, s))
        labels = [f"{COMPONENTS[k][0]} ({COMPONENTS[k][1]})" if COMPONENTS[k][1] != "all" else COMPONENTS[k][0] for k in keys]
        bar_chart(OUT / "ablation.png", "What each spice component adds to the total score (T=500)", labels, series,
                  "spice vs spice with that one component off, the same 128 games x (control + diverse room), whiskers: 95 % interval"
                  + all_note)
    if field:
        field_chart(OUT / "field.png", "Spice vs the rival ports and the strongest zoo bots (20 houses, T=500)",
                    {s + " maps": rows for s, (_, rows) in field.items()},
                    "128 games per suite, the same field on finals40 and likely maps; whiskers: 95 % interval")
    print((OUT / "ablation.md").read_text())


if __name__ == "__main__":
    main()
