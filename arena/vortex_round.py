"""Card #176: between-round kit. Round N's live log -> a league scenario of that round -> the seat menu played on it
(paired, on the lab) -> keep vortex-sunday unless an alternative is significantly better (strict rule below).

    # 1. scenario from the round (local, ~1-2 min: fits the rivals' aggression on fast auction-only games)
    python3 arena/vortex_round.py build team/rounds/r1 --name r1
    # 2. commit bot/rooms/r1 on the round card and run the menu there (the build prints this exact command)
    git add bot/rooms/r1 && git commit -m "round r1 scenario" -q
    lab submit <card> --run league --cmd "python3 arena/vortex_round.py play" --grid scen=r1 \
        --grid arm=sunday,vortex,fix30,hot,cold,premhot,premcold --grid shard=0,1,2,3 --cpus 4 --mem 6G
    # 3. wait for the runs and decide (reads the lab logs; guard rooms come from the menu's cache)
    python3 arena/vortex_round.py pool --card <card> --scen r1 --wait

    python3 arena/vortex_round.py build-export --stores g20-stores.txt --map bot/maps/trial/pb20.json \
        --config bot/maps/trial/pb20.config.json --name g20        (an admin export instead of our live log)
    python3 arena/vortex_round.py fitcheck --scen r1 --games 32 (fit quality of a built scenario, local)

Scenario (bot/rooms/<name>/): map.json (the round's map, core.MapDef), obs.json (what the round showed: start cash,
houses, length, settings, the price paid for every store), shift.json ({"FracShift": x}), scenario.json (the league
flags: map, settings, the rival field and the fit). The rival field is one of the trialfield rooms' fields (the
practice-game imitations: pb20, pb17, pb13, s40-g12, s40-g7, sunday-v2), resized to the round's house count, with
every trial-* house's first-store caps shifted by FracShift; the (field, shift) pair is the one whose simulated
clearing prices (auction-only games, same map, settings and seat) are closest to the observed ones: per store tier
(stores ranked by customers per store: top 20 %, next 30 %, bottom 50 %) and over the whole sorted price profile.

Switch rule (pool): keep the base seat (menu.json "base", vortex-sunday) unless an alternative
  (1) gains P(1st) on the round scenario with the 95 % paired interval above 0,
  (2) loses P(1st) significantly (95 % interval below 0) in no guard room (pb20, s40g12, sv2) and no earlier
      round scenario given with --scen, and
  (3) has 0 DNQ (no store) in every game of every room.
Among the alternatives that pass, the largest scenario gain wins. Stdlib only.
"""
from __future__ import annotations

import argparse
import json
import math
import os
import re
import statistics as st
import subprocess
import sys
import tempfile
import time
from collections import defaultdict
from pathlib import Path

REPO = Path(__file__).resolve().parent.parent
BOT = REPO / "bot"
MENU_DIR = BOT / "params" / "vortex-menu"
ROOMS = BOT / "rooms"
sys.path.insert(0, str(REPO / "arena"))

# field templates: trialfield rooms whose field (the practice-game imitations) a round's rivals are fitted to
TEMPLATES = ["pb20", "pb17", "pb13", "s40-g12", "s40-g7", "sunday-v2"]
SHIFTS = [-0.3, -0.2, -0.15, -0.1, -0.05, 0.0, 0.05, 0.1, 0.15]
# guard rooms: standard rooms an alternative seat must not lose in (the menu is fixed, so they are cached)
GUARD = {"pb20": ["--room", "trialfield-pb20"], "s40g12": ["--room", "trialfield-s40-g12"],
         "sv2": ["--room", "trialfield-sunday-v2"]}
GUARD_CACHE = MENU_DIR / "guard.json"
SEED = 176000
TIERS = (0.2, 0.3, 0.5)  # top / mid / low share of the stores, by customers per store
T975 = {1: 12.71, 2: 4.30, 3: 3.18, 4: 2.78, 5: 2.57, 6: 2.45, 7: 2.36, 8: 2.31, 9: 2.26, 10: 2.23, 15: 2.13, 20: 2.09,
        30: 2.04, 60: 2.00, 120: 1.98}


# ---------------------------------------------------------------- shared

def menu() -> dict:
    return json.loads((MENU_DIR / "menu.json").read_text())


def build_league() -> str:
    import toolchain  # noqa: E402
    exe = toolchain.private_bin_dir() / "league"
    toolchain.build_go(BOT, "./cmd/league", exe)
    return str(exe)


def run_league(league: str, args: list[str]) -> str:
    env = {k: v for k, v in os.environ.items() if not k.startswith("LAB_PARAM_")}
    env.setdefault("GOGC", "800")
    r = subprocess.run([league] + args, cwd=BOT, stdout=subprocess.PIPE, stderr=subprocess.STDOUT, text=True, env=env)
    if r.returncode != 0:
        raise SystemExit("league failed: " + " ".join(args) + "\n" + r.stdout[-3000:])
    return r.stdout


def store_values(mp: dict) -> dict[str, float]:
    """Customers per store if every zone splits evenly between its stores."""
    v = {s["name"]: 0.0 for s in mp["stores"]}
    for z in mp["zones"]:
        ss = z.get("stores") or []
        for s in ss:
            if s in v:
                v[s] += (z.get("population") or 0) / len(ss)
    return v


def tiers_of(mp: dict) -> dict[str, int]:
    v = store_values(mp)
    names = sorted(v, key=lambda s: (-v[s], s))
    n = len(names)
    cut1 = max(1, round(TIERS[0] * n))
    cut2 = max(cut1 + 1, round((TIERS[0] + TIERS[1]) * n))
    return {s: 0 if i < cut1 else 1 if i < cut2 else 2 for i, s in enumerate(names)}


def auction_stats(prices: dict[str, float], tiers: dict[str, int], cash: float, houses_two: int | None = None) -> dict:
    """prices: store -> price paid (0 = unsold). Tier means and the sorted profile, as shares of the start cash."""
    tm = []
    for t in range(3):
        xs = [prices.get(s, 0) / cash for s, ti in tiers.items() if ti == t]
        tm.append(st.mean(xs) if xs else 0.0)
    prof = sorted((prices.get(s, 0) / cash for s in tiers), reverse=True)
    out = {"tier": tm, "profile": prof, "spend": sum(prices.values()) / cash,
           "sold": sum(1 for s in tiers if prices.get(s, 0) > 0)}
    if houses_two is not None:
        out["two"] = houses_two
    return out


def mean_stats(stats: list[dict]) -> dict:
    n = len(stats)
    out = {"tier": [st.mean(s["tier"][t] for s in stats) for t in range(3)],
           "profile": [st.mean(s["profile"][k] for s in stats) for k in range(len(stats[0]["profile"]))],
           "spend": st.mean(s["spend"] for s in stats), "sold": st.mean(s["sold"] for s in stats), "n": n}
    if all("two" in s for s in stats):
        out["two"] = st.mean(s["two"] for s in stats)
    out["tierSd"] = [st.pstdev([s["tier"][t] for s in stats]) for t in range(3)]
    return out


def loss(obs: dict, sim: dict) -> float:
    te = [sim["tier"][t] - obs["tier"][t] for t in range(3)]
    pe = [a - b for a, b in zip(sim["profile"], obs["profile"])]
    rm = math.sqrt(st.mean(e * e for e in pe)) if pe else 0
    return 2 * te[0] ** 2 + te[1] ** 2 + 0.5 * te[2] ** 2 + rm ** 2


def profile_rmse(obs: dict, sim: dict) -> float:
    pe = [a - b for a, b in zip(sim["profile"], obs["profile"])]
    return math.sqrt(st.mean(e * e for e in pe)) if pe else 0


# ---------------------------------------------------------------- observations

def obs_from_live(logs: list[str], leaderboard: str | None, me: str | None, out: Path) -> dict:
    import roundlog  # noqa: E402
    R = roundlog.Round(roundlog.load(logs), me)
    mp = roundlog.build_map(R)
    ticks, how = roundlog.game_length(R)
    aset = (R.state or {}).get("auctionSettings") or {}
    standings = roundlog.load_standings(leaderboard)
    last_board = R.boards[max(R.boards)] if R.boards else []
    houses = [e.get("teamName") for e in (standings or last_board)]
    if not houses:
        houses = sorted({e["leader"] for rd in R.rounds.values() for e in rd["events"] if e["leader"]} | {R.me})
    visible = False
    for _, s in R.states:
        if any(z.get("storeIds") for z in s.get("zones") or []):
            visible = True
            break
    leaders = {e["leader"] for rd in R.rounds.values() for e in rd["events"] if e["leader"]}
    rev = {e.get("teamName"): e.get("totalRevenue") or 0 for e in last_board}
    rev.update({s["teamName"]: s["revenue"] or 0 for s in standings if s.get("revenue") is not None})
    # houses that never led a round and sold nothing: not connected (they are seated as "absent")
    absent = [h for h in houses if h != R.me and h not in leaders and not rev.get(h)]
    rows, wins = [], defaultdict(int)
    for rid, rd in sorted(R.rounds.items(), key=lambda kv: kv[1]["first_t"]):
        cl = rd.get("closed") or {}
        w = cl.get("winner")
        rows.append({"store": rd["store"], "price": (cl.get("price") or 0) if w else 0, "winner": w})
        if w:
            wins[w] += 1
    cfg = {"startingBalance": aset.get("startingBalance"), "auctionMaxStoresPerTeam": aset.get("maxStoresPerTeam"),
           "auctionRoundDurationSeconds": aset.get("roundDurationSeconds"), "tickIntervalMs": roundlog.tick_ms(R),
           "auctionStrategy": "ZONE_PARALLEL" if R.max_open > 1 else "SEQUENTIAL",
           "auctionMinBid": aset.get("minBid"), "auctionBidCooldownMs": aset.get("bidCooldownMs")}
    try:  # demandPerCustomer / k fitted on our own sales (only plausible values; else the engine defaults stay)
        cfg.update(roundlog.calibrate(R).get("use") or {})
    except Exception as e:  # noqa: BLE001 - a calibration problem must not stop the kit
        print(f"calibration skipped: {e}")
    out.mkdir(parents=True, exist_ok=True)
    (out / "map.json").write_text(json.dumps(mp, indent=1))
    return {"name": out.name, "source": "live log " + " ".join(logs), "me": R.me, "houses": len(houses) or 20,
            "ticks": ticks or 500, "ticksHow": how, "mapVisible": visible,
            "config": {k: v for k, v in cfg.items() if v}, "rounds": rows,
            "twoStoreHouses": sum(1 for h, n in wins.items() if n >= 2 and h != R.me), "absent": len(absent)}


def obs_from_export(stores_txt: str, map_file: str, config_file: str, out: Path, houses: int | None) -> dict:
    """An organizer admin export (Library practice-gameNN/*-stores.txt) on a map we already have."""
    mp = json.loads(Path(map_file).read_text())
    cfgf = json.loads(Path(config_file).read_text())
    cfg = cfgf.get("config", cfgf)
    names = {int(re.sub(r"\D", "", s["name"]) or 0) % 100: s["name"] for s in mp["stores"]}
    rows = []
    for line in Path(stores_txt).read_text().splitlines():
        t = line.split()
        if t and t[0].startswith("zones"):
            break
        if len(t) < 8 or not t[0].isdigit() or not t[1].isdigit():
            continue
        st_id = int(t[1])
        price = 0 if "-" in t[6:] else int(t[-5])
        rows.append({"store": names[st_id], "price": price, "winner": None})
    out.mkdir(parents=True, exist_ok=True)
    (out / "map.json").write_text(json.dumps(mp, indent=1))
    keep = ["startingBalance", "auctionMaxStoresPerTeam", "auctionRoundDurationSeconds", "tickIntervalMs",
            "auctionStrategy", "auctionMinBid", "auctionBidCooldownMs"]
    return {"name": out.name, "source": f"admin export {stores_txt}", "me": None,
            "houses": houses or cfgf.get("houses") or 20, "ticks": cfg.get("playingTicks", 500), "ticksHow": "export",
            "mapVisible": True, "config": {k: cfg[k] for k in keep if cfg.get(k)}, "rounds": rows, "twoStoreHouses": None}


# ---------------------------------------------------------------- scenario + fit

def template_seats(league: str, tpl: str) -> list[str]:
    out = run_league(league, ["--room", "trialfield-" + tpl, "--room-lineup"]).strip().splitlines()[-1]
    seats = []
    for part in out.split("+"):
        name, _, n = part.rpartition(":")
        seats += [name] * int(n)
    return seats


def resize(seats: list[str], n: int) -> list[str]:
    """n seats spread evenly over the template (repeats when n is larger)."""
    if n <= 0:
        return []
    return [seats[int(i * len(seats) / n) % len(seats)] for i in range(n)]


def field_lineup(seats: list[str], shift_ref: str | None) -> str:
    """lineup entries for the field, merged in order of first appearance; trial-* houses get the shift file."""
    order, cnt = [], defaultdict(int)
    for s in seats:
        if s not in cnt:
            order.append(s)
        cnt[s] += 1
    parts = []
    for s in order:
        e = s + (f"@{shift_ref}" if shift_ref and s.startswith("trial-") else "")
        parts.append(f"{e}:{cnt[s]}")
    return "+".join(parts)


def scen_args(sc: dict, arm_lineup: str, shift_ref: str | None = "default") -> list[str]:
    ref = sc.get("shiftFile") if shift_ref == "default" else shift_ref
    lineup = arm_lineup + ":1+" + field_lineup(sc["field"], ref if sc.get("shift") else None)
    a = ["--map", sc["map"], "--lineup", lineup, "--ticks", str(sc["ticks"]), "--hide-ticks",
         f"--map-visible={'true' if sc.get('mapVisible', True) else 'false'}"]
    for k, v in sc["sets"].items():
        a += ["--set", f"{k}={str(v).lower() if isinstance(v, bool) else v}"]
    return a


def sim_auction(league: str, sc: dict, arm_lineup: str, games: int, seed: int, tiers: dict, cash: float,
                us: str, tmp: Path) -> dict:
    f = tmp / "fit.jsonl"
    a = scen_args(sc, arm_lineup) + ["--games", str(games), "--seed", str(seed), "--out", str(f)]
    a[a.index("--ticks") + 1] = "10"  # the auction does not depend on the game length (hidden from every house)
    run_league(league, a)
    stats = []
    for line in f.read_text().splitlines():
        g = json.loads(line)
        prices = {r["store"]: (r["price"] if r.get("winner") else 0) for r in g.get("rounds") or []}
        two = sum(1 for h in g["houses"] if h["stores"] >= 2 and h["name"] != us)
        stats.append(auction_stats(prices, tiers, cash, two))
    return mean_stats(stats)


def fmt_stats(s: dict) -> str:
    t = s["tier"]
    two = f", 2-store rivals {s['two']:.1f}" if s.get("two") is not None else ""
    return (f"tiers top/mid/low {t[0]:.3f} / {t[1]:.3f} / {t[2]:.3f} x cash, spend {s['spend']:.2f} x cash, "
            f"sold {s['sold']:.1f}{two}")


def build(a, obs: dict) -> int:
    t0 = time.time()
    out = ROOMS / a.name
    m = menu()
    base_lineup = m["arms"][m["base"]]["lineup"]
    us = base_lineup.split("@")[0] + "-1"
    league = a.league_bin or build_league()
    mp = json.loads((out / "map.json").read_text())
    tiers = tiers_of(mp)
    cfg = obs["config"]
    cash = float(cfg.get("startingBalance") or 100000)
    prices = {r["store"]: r["price"] for r in obs["rounds"]}
    missing = [s for s in tiers if s not in prices]
    o = auction_stats(prices, tiers, cash, obs.get("twoStoreHouses"))
    (out / "obs.json").write_text(json.dumps(obs, indent=1))
    shift_file = out / "shift.json"
    shift_ref = str(shift_file.relative_to(BOT))
    sets = {k: v for k, v in cfg.items()}
    n_field = max(1, int(obs["houses"]) - 1)
    n_absent = min(int(obs.get("absent") or 0), n_field - 1)
    sc0 = {"name": a.name, "map": str((out / "map.json").relative_to(BOT)), "ticks": int(obs["ticks"]),
           "mapVisible": bool(obs["mapVisible"]), "sets": sets, "houses": int(obs["houses"]), "shiftFile": shift_ref}
    tmp = Path(tempfile.mkdtemp(prefix="c176-"))
    L = []
    p = L.append
    p(f"ROUND {a.name}: {obs['source']}")
    p(f"  houses {obs['houses']}, length {obs['ticks']} ({obs['ticksHow']}), map {len(mp['stores'])} stores / "
      f"{len(mp['zones'])} zones, zones visible before the auction: {obs['mapVisible']}, settings {sets}")
    if missing:
        p(f"  WARNING: {len(missing)} stores of the map have no auction round in the log (counted as unsold)")
    p(f"OBSERVED  {fmt_stats(o)}")
    p("  top prices x cash: " + " ".join(f"{x:.2f}" for x in o["profile"][:12]))
    if not obs["mapVisible"]:
        p("  WARNING: zones were hidden before the auction: --strategy auto plays spice rc2c-fix30 whatever the "
          "vortex params; only the fix30 arm (spice) matters, keep the seat unless fix30 wins by the rule.")

    seats_of = {t: template_seats(league, t) for t in TEMPLATES}
    fits = []

    def try_fit(tpl: str, shift: float, games: int) -> dict:
        shift_file.write_text(json.dumps({"FracShift": shift}) + "\n")
        sc = dict(sc0, field=resize(seats_of[tpl], n_field - n_absent) + ["absent"] * n_absent, shift=shift, template=tpl)
        s = sim_auction(league, sc, base_lineup, games, a.seed + 900, tiers, cash, us, tmp)
        r = {"template": tpl, "shift": shift, "loss": loss(o, s), "rmse": profile_rmse(o, s), "sim": s, "sc": sc}
        fits.append(r)
        return r

    stage1 = sorted((try_fit(t, 0.0, a.fit_games) for t in TEMPLATES), key=lambda r: r["loss"])
    for r in stage1:
        p(f"  fit {r['template']:<10} shift {r['shift']:+.2f}: loss {r['loss']:.4f}, profile rmse {r['rmse']:.3f}; {fmt_stats(r['sim'])}")
    for r in stage1[:a.top]:
        for sh in SHIFTS:
            if sh != 0:
                try_fit(r["template"], sh, a.fit_games)
    best = min(fits, key=lambda r: r["loss"])
    # confirm the winner on fresh seeds with more games (the reported fit quality)
    shift_file.write_text(json.dumps({"FracShift": best["shift"]}) + "\n")
    conf = sim_auction(league, best["sc"], base_lineup, a.confirm_games, a.seed + 5000, tiers, cash, us, tmp)
    te = [conf["tier"][t] - o["tier"][t] for t in range(3)]
    p("FITS (template, shift: loss) " + ", ".join(f"{r['template']} {r['shift']:+.2f}: {r['loss']:.4f}"
                                                  for r in sorted(fits, key=lambda r: r["loss"])[:8]))
    p(f"BEST  field {best['template']} resized to {n_field - n_absent} rivals"
      + (f" + {n_absent} absent (never led a round, no revenue)" if n_absent else "")
      + f", FracShift {best['shift']:+.2f} on its trial-* houses")
    p(f"  simulated ({conf['n']} games): {fmt_stats(conf)}")
    p(f"  error sim - observed: tiers {te[0]:+.3f} / {te[1]:+.3f} / {te[2]:+.3f} x cash, profile rmse "
      f"{profile_rmse(o, conf):.3f} x cash, spend {conf['spend'] - o['spend']:+.2f} x cash")
    p("  sim top prices x cash: " + " ".join(f"{x:.2f}" for x in conf["profile"][:12]))
    sc = dict(best["sc"])
    sc["fit"] = {"observed": {k: o[k] for k in ("tier", "spend", "sold")}, "simulated": {k: conf[k] for k in ("tier", "spend", "sold", "tierSd")},
                 "tierError": te, "profileRmse": profile_rmse(o, conf), "loss": loss(o, conf),
                 "candidates": [{"template": r["template"], "shift": r["shift"], "loss": round(r["loss"], 5)} for r in fits]}
    (out / "scenario.json").write_text(json.dumps(sc, indent=1) + "\n")
    p(f"WROTE {out.relative_to(REPO)}/: map.json obs.json shift.json scenario.json fit.txt  ({time.time() - t0:.0f} s)")
    arms = ",".join(m["arms"])
    p("\nNEXT (commit the scenario on the round card, run the menu on the lab, then decide):")
    p(f"  git add bot/rooms/{a.name} && git commit -qm 'round {a.name}: scenario (card #176 kit)'")
    p(f"  lab submit {a.card} --run league --cmd \"python3 arena/vortex_round.py play\" --grid scen={a.name} "
      f"--grid arm={arms} --grid shard=0,1,2,3 --cpus 4 --mem 6G")
    p(f"  python3 arena/vortex_round.py pool --card {a.card} --scen {a.name} --wait")
    text = "\n".join(L)
    (out / "fit.txt").write_text(text + "\n")
    print(text)
    return 0


# ---------------------------------------------------------------- play (a lab job)

def us_name(lineup: str) -> str:
    return lineup.split("@")[0] + "-1"


def play(a) -> int:
    m = menu()
    arm = m["arms"][a.arm]
    league = a.league_bin or build_league()
    seed = a.seed + a.shard * a.games
    tmp = Path(tempfile.mkdtemp(prefix="c176-"))
    f = tmp / "out.jsonl"
    if a.scen in GUARD:
        args = GUARD[a.scen] + ["--lineup", arm["lineup"]]
    else:
        sc = json.loads((ROOMS / a.scen / "scenario.json").read_text())
        lineup = arm["lineup"]
        if not sc.get("mapVisible", True) and lineup.split("@")[0] == "vortex":
            # zones hidden before the auction: live, --strategy auto plays spice; the sim does the same
            vp = json.loads((BOT / lineup.split("@")[1]).read_text()) if "@" in lineup else {}
            af = tmp / "auto.json"
            af.write_text(json.dumps({"vortex": vp}))
            lineup = f"auto@{af}"
        arm = dict(arm, lineup=lineup)
        args = scen_args(sc, arm["lineup"])
        if any(s.split("@")[0] == arm["lineup"].split("@")[0] for s in sc["field"]):
            raise SystemExit(f"field has a {arm['lineup']} house: our seat's name would be ambiguous")
    run_league(league, args + ["--games", str(a.games), "--seed", str(seed), "--out", str(f)])
    me = us_name(arm["lineup"])
    p1 = []
    for line in f.read_text().splitlines():
        g = json.loads(line)
        u = next(h for h in g["houses"] if h["name"] == me)
        best = max(h["score"] for h in g["houses"] if h is not u)
        r = {"scen": a.scen, "arm": a.arm, "seed": seed, "g": g["game"], "s": u["score"], "rk": u.get("rank", 0),
             "mg": u["score"] - best, "st": u["stores"]}
        p1.append(r["rk"] == 1)
        print("C176 " + json.dumps(r, separators=(",", ":")))
    print(f"LAB_METRIC p1={st.mean(p1):.4f}")
    return 0


# ---------------------------------------------------------------- pool + decision

def tval(n: int) -> float:
    return next((v for k, v in sorted(T975.items()) if n - 1 <= k), 1.96)


def ci(d: list[float]) -> tuple[float, float]:
    n = len(d)
    m = st.mean(d)
    hw = tval(n) * st.stdev(d) / math.sqrt(n) if n > 1 and st.stdev(d) > 0 else 0.0
    return m, hw


def parse_lines(text: str, data: dict) -> int:
    n = 0
    for line in text.splitlines():
        i = line.find("C176 ")
        if i < 0:
            continue
        try:
            r = json.loads(line[i + 5:])
        except json.JSONDecodeError:
            continue
        data[r["scen"]][r["arm"]][(r["seed"], r["g"])] = r
        n += 1
    return n


def lab_runs(card: str) -> list[tuple[int, str, str]]:
    out = subprocess.run(["lab", "show", str(card)], capture_output=True, text=True).stdout
    runs = []
    for line in out.splitlines():
        mm = re.match(r"\s*league#(\d+) \[sub \d+\] (\w+)(.*)$", line)
        if mm:
            runs.append((int(mm.group(1)), mm.group(2), mm.group(3)))
    return runs


def grid_of(rest: str) -> dict[str, str]:
    return dict(kv.split("=", 1) for kv in rest.split() if "=" in kv)


def decide(data: dict, scens: list[str], m: dict) -> list[str]:
    base = m["base"]
    rooms = [s for s in scens if s in data] + [g for g in GUARD if g in data and g not in scens]
    L = []
    p = L.append
    verdict = {}
    for room in rooms:
        arms = [x for x in m["arms"] if x in data[room]]
        if base not in arms:
            p(f"== {room}: no {base} games, skipped")
            continue
        p(f"== {room}{' (round scenario)' if room in scens else ' (guard)'}")
        for x in arms:
            games = sorted(set(data[room][base]) & set(data[room][x]))
            if not games:
                continue
            B = [data[room][base][g] for g in games]
            V = [data[room][x][g] for g in games]
            p1 = st.mean(v["rk"] == 1 for v in V)
            dnq = sum(v["st"] == 0 for v in V)
            one = sum(v["st"] == 1 for v in V)
            line = (f"  {x:<9} n {len(games):3d}  P1 {p1:.2f}  margin {st.mean(v['mg'] for v in V) / 1000:+6.0f}k  "
                    f"rank {st.mean(v['rk'] for v in V):5.2f}  DNQ {dnq}  1-store {one}")
            if x != base:
                d, h = ci([(v["rk"] == 1) - (b["rk"] == 1) for b, v in zip(B, V)])
                dm, hm = ci([v["mg"] - b["mg"] for b, v in zip(B, V)])
                tag = " **+**" if d - h > 0 else " **-**" if d + h < 0 else ""
                line += f"  | vs {base}: dP1 {d:+.2f} [{d - h:+.2f}, {d + h:+.2f}]{tag}  dmargin {dm / 1000:+.0f}k [{(dm - hm) / 1000:+.0f}, {(dm + hm) / 1000:+.0f}]"
                verdict.setdefault(x, {"gain": None, "lose": [], "dnq": 0, "n": 0})
                if room == scens[0]:
                    verdict[x]["gain"] = (d, d - h, len(games))
                elif d + h < 0:
                    verdict[x]["lose"].append(room)
            if x != base or True:
                verdict.setdefault(x, {"gain": None, "lose": [], "dnq": 0, "n": 0})
                verdict[x]["dnq"] += dnq
            p(line)
    p("")
    missing = [g for g in GUARD if g not in data]
    if missing:
        p(f"WARNING: no games in guard room(s) {', '.join(missing)}: the guard part of the rule is incomplete")
    if verdict.get(base, {}).get("dnq"):
        p(f"WARNING: the base seat {base} had {verdict[base]['dnq']} DNQ games: look at the scenario before the next round")
    ok = []
    for x, v in verdict.items():
        if x == base:
            continue
        why = []
        if v["gain"] is None:
            why.append("not played on the round scenario")
        elif v["gain"][1] <= 0:
            why.append(f"no significant scenario gain (dP1 {v['gain'][0]:+.2f}, low end {v['gain'][1]:+.2f})")
        if v["lose"]:
            why.append("significant P1 loss in " + ", ".join(v["lose"]))
        if v["dnq"]:
            why.append(f"{v['dnq']} DNQ")
        if why:
            p(f"  {x:<9} rejected: " + "; ".join(why))
        else:
            ok.append((v["gain"][0], x))
            p(f"  {x:<9} PASSES: scenario dP1 {v['gain'][0]:+.2f} (low end {v['gain'][1]:+.2f}), no guard loss, DNQ 0")
    pick = max(ok)[1] if ok else base
    arm = m["arms"][pick]
    p(f"\nRECOMMENDATION: {'SWITCH to ' + pick if pick != base else 'KEEP ' + base} ({arm['what']})")
    p(f"  seat: ./spicebot --server $URL --api-key $(cat ~/spice.key) {arm['seat']} --log-dir ../team/rounds/r<N+1>")
    if "--params" in arm["seat"]:
        pf = arm["seat"].split("--params ")[1].split()[0]
        p(f"  loop file: cd bot && cp {pf} params/next.json   (if the S8 loop reads params/next.json; "
          f"{'it also needs --strategy spice' if 'spice' in arm['seat'] else 'with --strategy auto'})")
    return L


def pool(a) -> int:
    m = menu()
    scens = a.scen.split(",")
    data: dict = defaultdict(lambda: defaultdict(dict))
    if GUARD_CACHE.exists() and not a.no_cache:
        c = json.loads(GUARD_CACHE.read_text())
        for r in c["games"]:
            data[r["scen"]][r["arm"]][(r["seed"], r["g"])] = r
    for f in a.logs or []:
        parse_lines(Path(f).read_text(errors="replace"), data)
    if a.card:
        want = len(m["arms"]) * a.shards
        t0 = time.time()
        while True:
            runs = [r for r in lab_runs(a.card) if grid_of(r[2]).get("scen") in scens]
            mine = [r for r in runs if grid_of(r[2]).get("scen") == scens[0]]
            done = [r for r in mine if r[1] in ("passed", "failed", "cancelled")]
            print(f"[{time.time() - t0:4.0f} s] round runs on #{a.card}: {len(done)}/{max(want, len(mine))} finished "
                  f"({sum(r[1] == 'passed' for r in mine)} passed, {sum(r[1] == 'failed' for r in mine)} failed)", flush=True)
            if not a.wait or (len(mine) >= want and len(done) == len(mine)) or time.time() - t0 > a.timeout:
                break
            time.sleep(30)
        fetched = set()
        cache_dir = REPO / ".lab-out" / "c176"
        cache_dir.mkdir(parents=True, exist_ok=True)
        for rid, status, rest in runs:
            if status != "passed" or rid in fetched:
                continue
            cf = cache_dir / f"{rid}.log"
            txt = cf.read_text() if cf.exists() else ""
            for _ in range(3):  # lab logs can come back short right after a run ends: retry
                if txt.count("C176 ") and "LAB_METRIC p1=" in txt:
                    break
                txt = subprocess.run(["lab", "logs", str(rid)], capture_output=True, text=True).stdout
            if "LAB_METRIC p1=" in txt:
                cf.write_text(txt)
            else:
                print(f"WARNING: run {rid} ({rest.strip()}) passed but its log has no complete C176 output: "
                      f"rerun pool, or lab logs {rid}")
            parse_lines(txt, data)
            fetched.add(rid)
    if a.save_cache:
        games = [r for room in GUARD if room in data for arm in data[room] for r in data[room][arm].values()]
        GUARD_CACHE.write_text(json.dumps({"note": "card #176: menu arms on the guard rooms, seed %d, built by "
                                                   "vortex_round.py pool --save-cache" % SEED, "games": games},
                                          separators=(",", ":")) + "\n")
        print(f"wrote {GUARD_CACHE.relative_to(REPO)}: {len(games)} games")
    print("\n".join(decide(data, scens, m)))
    return 0


def fitcheck(a) -> int:
    sc = json.loads((ROOMS / a.scen / "scenario.json").read_text())
    obs = json.loads((ROOMS / a.scen / "obs.json").read_text())
    m = menu()
    lineup = m["arms"][m["base"]]["lineup"]
    league = a.league_bin or build_league()
    mp = json.loads((BOT / sc["map"]).read_text())
    tiers = tiers_of(mp)
    cash = float(obs["config"].get("startingBalance") or 100000)
    o = auction_stats({r["store"]: r["price"] for r in obs["rounds"]}, tiers, cash, obs.get("twoStoreHouses"))
    s = sim_auction(league, sc, lineup, a.games, a.seed + 7000, tiers, cash, us_name(lineup), Path(tempfile.mkdtemp()))
    print(f"observed : {fmt_stats(o)}\nsimulated: {fmt_stats(s)}  ({s['n']} games, sd per tier "
          + " / ".join(f"{x:.3f}" for x in s["tierSd"]) + f")\nprofile rmse {profile_rmse(o, s):.3f}, loss {loss(o, s):.4f}")
    return 0


def main(argv: list[str] | None = None) -> int:
    ap = argparse.ArgumentParser(description=__doc__, formatter_class=argparse.RawDescriptionHelpFormatter)
    sub = ap.add_subparsers(dest="cmd", required=True)
    for name in ("build", "build-export"):
        b = sub.add_parser(name)
        if name == "build":
            b.add_argument("logs", nargs="+", help="the round's live log folder(s) or *.jsonl (team/rounds/rN)")
            b.add_argument("--leaderboard", help="GET /leaderboard saved as JSON (house count; optional)")
            b.add_argument("--me", help="our team name (default: guessed from the log)")
        else:
            b.add_argument("--stores", required=True, help="an admin export's *-stores.txt (Library practice-gameNN)")
            b.add_argument("--map", required=True, help="the export's map as core.MapDef")
            b.add_argument("--config", required=True, help="the export's settings (bot/maps/trial/*.config.json)")
            b.add_argument("--houses", type=int)
        b.add_argument("--name", required=True, help="scenario name (bot/rooms/<name>), e.g. r1")
        b.add_argument("--card", default="<card>", help="card the menu runs on (printed in the next commands)")
        b.add_argument("--fit-games", type=int, default=10)
        b.add_argument("--confirm-games", type=int, default=24)
        b.add_argument("--top", type=int, default=2, help="templates whose shift grid is searched")
        b.add_argument("--seed", type=int, default=SEED)
        b.add_argument("--league-bin")
    pl = sub.add_parser("play")
    pl.add_argument("--scen", required=False)
    pl.add_argument("--arm", required=False)
    pl.add_argument("--shard", type=int, default=0)
    pl.add_argument("--games", type=int, default=50)
    pl.add_argument("--seed", type=int, default=SEED)
    pl.add_argument("--league-bin")
    po = sub.add_parser("pool")
    po.add_argument("--scen", required=True, help="the round scenario first, then earlier rounds (comma-separated)")
    po.add_argument("--card")
    po.add_argument("--logs", nargs="*")
    po.add_argument("--wait", action="store_true", help="poll the lab until every run of the round scenario finished")
    po.add_argument("--shards", type=int, default=4, help="shards per arm submitted (--grid shard=0..N-1)")
    po.add_argument("--timeout", type=float, default=1200)
    po.add_argument("--no-cache", action="store_true", help="ignore the guard cache (guard rooms run live instead)")
    po.add_argument("--save-cache", action="store_true", help="write the guard rooms' games to the menu's guard.json")
    fc = sub.add_parser("fitcheck")
    fc.add_argument("--scen", required=True)
    fc.add_argument("--games", type=int, default=32)
    fc.add_argument("--seed", type=int, default=SEED)
    fc.add_argument("--league-bin")
    argv = list(sys.argv[1:] if argv is None else argv)
    if argv and argv[0] == "play":  # on the lab every --grid name arrives as LAB_PARAM_<NAME>
        for k, v in sorted(os.environ.items()):
            if k.startswith("LAB_PARAM_") and k[10:].lower() in ("scen", "arm", "shard", "games", "seed"):
                argv += [f"--{k[10:].lower()}", v]
    a = ap.parse_args(argv)
    if a.cmd == "build":
        out = ROOMS / a.name
        return build(a, obs_from_live(a.logs, a.leaderboard, a.me, out))
    if a.cmd == "build-export":
        out = ROOMS / a.name
        return build(a, obs_from_export(a.stores, a.map, a.config, out, a.houses))
    if a.cmd == "play":
        if not a.scen or not a.arm:
            raise SystemExit("play needs --scen and --arm (or LAB_PARAM_SCEN / LAB_PARAM_ARM)")
        return play(a)
    if a.cmd == "pool":
        return pool(a)
    return fitcheck(a)


if __name__ == "__main__":
    sys.exit(main())
