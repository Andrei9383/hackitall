"""Play one SpiceRush match on the real engine and report how our bot did.

    python arena/arena.py --seed 3                    one match, 20 houses: our bot + 19 reference bots
    python arena/arena.py --seed 3 --ticks 200 --us 2 --bot-flag price-margin=1.5

What it does: builds (once per machine, cached) the game server and the Go bots, starts the server on a free
port (local profile, in-memory H2), creates one team per house, configures and publishes a game, starts every
bot as its own process, starts the auction, waits for FINISHED and reads the official results.

On the lab:  lab submit <card> --run sim --grid seed=1..16      (lab.toml runs this file)
Any other --grid parameter that is not a match setting (see MATCH_PARAMS) is passed to OUR bot as a flag:
    lab submit <card> --run sim --grid seed=1..16 --grid price_margin=1.2,1.5   ->  bot --price-margin 1.5
    a parameter named set_<name> becomes --set <camelName>=<value> (a field of our strategy's parameters):
    --grid set_reputation_weight=0,1   ->  bot --set reputationWeight=1

Maps and settings (also as --grid names):
    --scenario 7          a generated map + game settings (bot/cmd/mapgen; the house count too, unless --teams is given)
    --map path.zip        any map in the server's upload format
    --demand-per-customer 1.2 --auction-max-stores-per-team 3 …   every other game setting (GAME_SETTINGS below)
    --hint-ticks          tell our binary's bots the game length (--ticks); off by default, as in the finals
Opponents:
    --opponents ref                  reference bots with randomized settings (default)
    --opponents zoo:whale,filler     our bot binary running those strategies (--strategy), dealt in turn

Metrics (LAB_METRIC lines + $LAB_METRICS JSON): net_worth (the score), profit, rank, stores, field_mean,
field_best, lead (net_worth - field_best). Files in $LAB_OUTPUT_DIR (else arena-out/): results.json,
server.log, one log per bot.

The opponent field is a guess: reference bots with randomized settings (as if every other team had tuned the
example bot). Replace or extend it as we learn what the other houses do (see OPPONENTS below).
"""
from __future__ import annotations

import argparse
import atexit
import json
import os
import random
import shutil
import signal
import socket
import subprocess
import sys
import time
import urllib.error
import urllib.request
from pathlib import Path

sys.path.insert(0, str(Path(__file__).resolve().parent))
import toolchain  # noqa: E402

REPO = toolchain.REPO
ADMIN_SECRET = "changeme-local"
SPECTATOR_KEY = "spectator00000000000000000000000"  # seeded by the local profile
# --grid / LAB_PARAM_* names that configure the match; every other parameter is a flag for our bot.
# Game settings without a short name above: grid/flag name -> POST /admin/game/init field.
GAME_SETTINGS = {
    "auction_poll_interval_ms": "auctionPollIntervalMs", "auction_bid_cooldown_ms": "auctionBidCooldownMs",
    "auction_max_stores_per_team": "auctionMaxStoresPerTeam", "auction_min_bid": "auctionMinBid",
    "auction_max_bid": "auctionMaxBid", "contract_cancel_penalty_percent": "contractCancelPenaltyPercent",
    "max_contract_duration_fraction": "maxContractDurationFraction", "initial_rating": "initialRating",
    "min_rating": "minRating", "max_rating": "maxRating", "demand_per_customer": "demandPerCustomer",
    "fulfillment_target": "fulfillmentTarget", "fulfillment_reward_scale": "fulfillmentRewardScale",
    "stockout_penalty_scale": "stockoutPenaltyScale", "rating_delta_scale": "ratingDeltaScale",
    "demand_elasticity_k": "demandElasticityK", "public_store_visibility": "publicStoreVisibility",
    "expose_queued_demand": "exposeQueuedDemand",
}
MATCH_PARAMS = {"seed", "teams", "us", "ticks", "tick_ms", "round_s", "balance", "auction", "opponents",
                "scenario", "map", "hint_ticks", "field_tick0"} | set(GAME_SETTINGS)
PROCS: list[subprocess.Popen] = []


def log(msg: str) -> None:
    print(f"[arena {time.strftime('%H:%M:%S')}] {msg}", flush=True)


def cleanup() -> None:
    for p in PROCS:
        if p.poll() is None:
            p.terminate()
    deadline = time.time() + 5
    for p in PROCS:
        try:
            p.wait(max(0.1, deadline - time.time()))
        except subprocess.TimeoutExpired:
            p.kill()


atexit.register(cleanup)
signal.signal(signal.SIGTERM, lambda *_: sys.exit(143))


class Server:
    def __init__(self, port: int):
        self.base = f"http://127.0.0.1:{port}"

    def call(self, method: str, path: str, body=None, timeout=10, key: str | None = None):
        data = json.dumps(body).encode() if body is not None else None
        auth = {"X-Api-Key": key} if key else {"X-Admin-Secret": ADMIN_SECRET}
        req = urllib.request.Request(self.base + path, data=data, method=method,
                                     headers={**auth, "Content-Type": "application/json"})
        try:
            with urllib.request.urlopen(req, timeout=timeout) as r:
                raw = r.read()
                return json.loads(raw) if raw else None
        except urllib.error.HTTPError as e:
            raise RuntimeError(f"{method} {path}: HTTP {e.code} {e.read().decode(errors='replace')[:500]}") from None


def free_port() -> int:
    with socket.socket() as s:
        s.bind(("127.0.0.1", 0))
        return s.getsockname()[1]


def start_server(out: Path, cpus: int) -> Server:
    jar, java = toolchain.server_jar(), toolchain.java()
    for attempt in range(3):
        port = free_port()
        cmd = [str(java), "-Xmx768m", "-XX:+UseSerialGC", "-XX:TieredStopAtLevel=1", f"-XX:ActiveProcessorCount={max(1, cpus)}",
               "-jar", str(jar), "--spring.profiles.active=local", f"--server.port={port}",
               f"--management.server.port={port}", f"--logging.file.name={out / 'server.log'}"]
        p = subprocess.Popen(cmd, cwd=out, stdout=open(out / "server.out", "w"), stderr=subprocess.STDOUT)
        PROCS.append(p)
        srv = Server(port)
        t0 = time.time()
        while time.time() - t0 < 120 and p.poll() is None:
            try:
                if srv.call("GET", "/health", timeout=2)["status"] == "UP":
                    log(f"server up on :{port} in {time.time() - t0:.1f}s")
                    return srv
            except Exception:
                time.sleep(0.3)
        p.kill()
        log(f"server did not start (attempt {attempt + 1}); tail of server.out:\n" + (out / "server.out").read_text()[-2000:])
    raise SystemExit("game server failed to start")


def bot_flags_from_env_and_args(extra: list[str]) -> list[str]:
    flags: list[str] = []
    def add(name: str, v: str) -> None:
        name = name.lstrip("-").replace("-", "_")
        if name.startswith("set_"):
            parts = name[4:].split("_")
            flags.extend(["--set", parts[0] + "".join(p.title() for p in parts[1:]) + "=" + v])
        else:
            flags.extend([f"--{name.replace('_', '-')}", v])
    for k, v in sorted(os.environ.items()):
        if k.startswith("LAB_PARAM_") and k[10:].lower() not in MATCH_PARAMS:
            add(k[10:].lower(), v)
    for kv in extra:
        k, _, v = kv.partition("=")
        add(k, v)
    return flags


def reference_flags(rng: random.Random, ticks: int) -> list[str]:
    """A reference bot as another team might have tuned it (the shipped defaults sign 20-tick contracts,
    which the server refuses in games shorter than 200 ticks)."""
    cap = max(1, int(ticks * 0.1))
    return ["--bid-multiplier", f"{rng.uniform(0.05, 0.5):.3f}",
            "--price-margin", f"{rng.uniform(1.1, 2.5):.3f}",
            "--contract-qty", str(rng.choice([10, 20, 40, 80, 150])),
            "--contract-dur", str(rng.randint(min(cap, max(2, cap // 2)), cap)),
            "--max-contracts", str(rng.randint(1, 4))]


OPPONENTS = {
    # name -> how to build the field. "zoo:a,b,…" (strategies of our bot binary) is handled in make_field().
    "ref": lambda rng, ticks: ("ref", reference_flags(rng, ticks)),
    "ref-default": lambda rng, ticks: ("ref", []),
}


def make_field(spec: str, n: int, rng: random.Random, ticks: int, field_tick0: str = "classic") -> list[tuple[str, list[str]]]:
    """(kind, flags) for each of the n opponents. Kind "ref" runs the organizers' playbot; "zoo-<name>" runs
    our bot binary with --strategy <name> and --tick0 field_tick0: the field keeps the classic tick-0 path of
    before card #104 unless asked (a fixed field, whatever our binary's default)."""
    if spec.startswith("zoo:"):
        names = [x.strip() for x in spec[4:].split(",") if x.strip()]
        if not names:
            raise SystemExit("--opponents zoo: needs at least one strategy name")
        return [(f"zoo-{names[i % len(names)]}", ["--strategy", names[i % len(names)], "--tick0", field_tick0])
                for i in range(n)]
    if spec not in OPPONENTS:
        raise SystemExit(f"unknown --opponents {spec!r} (have {sorted(OPPONENTS)} or zoo:<name>,…)")
    return [OPPONENTS[spec](rng, ticks) for _ in range(n)]


def playing_window(server_log: Path) -> int | None:
    """ms from the PLAYING switch to the first PLAYING tick, from the engine's log lines ("all auction rounds
    closed; phase=PLAYING" and "tick=1 deliveredUnits="), None if either is missing."""
    import re
    start = first = None
    try:
        lines = server_log.read_text(errors="replace").splitlines()
    except OSError:
        return None
    def ms(line: str) -> int | None:
        m = re.match(r"(?:\d{4}-\d\d-\d\d[ T])?(\d\d):(\d\d):(\d\d)[.,](\d{3})", line)
        return None if not m else ((int(m[1]) * 60 + int(m[2])) * 60 + int(m[3])) * 1000 + int(m[4])
    for line in lines:
        if start is None and "all auction rounds closed; phase=PLAYING" in line:
            start = ms(line)
        elif start is not None and "tick=1 deliveredUnits=" in line:
            first = ms(line)
            break
    if start is None or first is None:
        return None
    return (first - start) % 86_400_000


def scenario_files(seed: int, out: Path) -> tuple[Path, dict]:
    """Generate a scenario with bot/cmd/mapgen: the upload ZIP and its game settings."""
    exe = toolchain.build_go(REPO / "bot", "./cmd/mapgen", out / "mapgen-bin")
    base = out / f"scenario-{seed}"
    subprocess.run([str(exe), "--scenario", str(seed), "--out", str(base)], check=True, stdout=subprocess.DEVNULL)
    return base.with_suffix(".zip"), json.loads(Path(str(base) + ".config.json").read_text())


def upload_map(srv: "Server", path: Path) -> int:
    """POST /admin/map/upload (multipart, field "file") → map id."""
    boundary = f"----arena{random.getrandbits(64):x}"
    body = (f"--{boundary}\r\nContent-Disposition: form-data; name=\"file\"; filename=\"{path.name}\"\r\n"
            f"Content-Type: application/zip\r\n\r\n").encode() + path.read_bytes() + f"\r\n--{boundary}--\r\n".encode()
    req = urllib.request.Request(srv.base + "/admin/map/upload", data=body, method="POST",
                                 headers={"X-Admin-Secret": ADMIN_SECRET, "Content-Type": f"multipart/form-data; boundary={boundary}"})
    try:
        with urllib.request.urlopen(req, timeout=30) as r:
            return int(json.loads(r.read())["mapId"])
    except urllib.error.HTTPError as e:
        raise RuntimeError(f"map upload: HTTP {e.code} {e.read().decode(errors='replace')[:500]}") from None


def main() -> int:
    env = lambda k, d: os.environ.get(f"LAB_PARAM_{k.upper()}", d)  # noqa: E731
    ap = argparse.ArgumentParser(description=__doc__, formatter_class=argparse.RawDescriptionHelpFormatter)
    ap.add_argument("--seed", type=int, default=int(env("seed", 1)), help="opponent settings and team order")
    ap.add_argument("--teams", type=int, default=int(env("teams", 0)), help="houses in the match (default 20, or the scenario's)")
    ap.add_argument("--us", type=int, default=int(env("us", 1)), help="copies of our bot among them")
    ap.add_argument("--ticks", type=int, default=int(env("ticks", 50)), help="playingTicks (local default 50)")
    ap.add_argument("--tick-ms", type=int, default=int(env("tick_ms", 200)), help="tick interval (competition: 500+; faster here)")
    ap.add_argument("--round-s", type=int, default=int(env("round_s", 2)), help="auction round seconds (local default 10)")
    ap.add_argument("--balance", type=int, default=int(env("balance", 100000)))
    ap.add_argument("--auction", default=env("auction", "SEQUENTIAL"), choices=["SEQUENTIAL", "ZONE_PARALLEL"])
    ap.add_argument("--opponents", default=env("opponents", "ref"), help="ref | ref-default | zoo:<strategy>,<strategy>,…")
    ap.add_argument("--scenario", type=int, default=int(env("scenario", -1)), help="generated map + settings (bot/cmd/mapgen)")
    ap.add_argument("--map", default=env("map", ""), help="map ZIP in the server's upload format")
    for name in GAME_SETTINGS:
        ap.add_argument("--" + name.replace("_", "-"), default=env(name, None), help=argparse.SUPPRESS)
    ap.add_argument("--hint-ticks", action="store_true", default=env("hint_ticks", "") in ("1", "true", "yes"),
                    help="tell every bot of our binary the game length (--ticks playingTicks); default off: the finals "
                         "may not announce it, and the bot then learns it from the contract duration cap")
    ap.add_argument("--field-tick0", default=env("field_tick0", "classic"), choices=["classic", "fast"],
                    help="tick-0 path of the zoo field (our binary's --tick0; card #104): classic by default")
    ap.add_argument("--bot-flag", action="append", default=[], metavar="NAME=VALUE", help="extra flag for our bot")
    ap.add_argument("--out", default=os.environ.get("LAB_OUTPUT_DIR") or str(REPO / "arena-out" / time.strftime("%Y%m%d-%H%M%S")))
    a = ap.parse_args()

    out = Path(a.out)
    (out / "bots").mkdir(parents=True, exist_ok=True)
    cpus = int(os.environ.get("LAB_CPUS", "2"))
    rng = random.Random(a.seed)
    game_settings: dict = {}
    map_zip = Path(a.map) if a.map else None
    explicit = {k for k in ("ticks", "tick_ms", "round_s", "balance", "auction") if f"LAB_PARAM_{k.upper()}" in os.environ
                or any(arg.startswith(f"--{k.replace('_', '-')}") for arg in sys.argv[1:])}
    if a.scenario >= 0:
        map_zip, sc = scenario_files(a.scenario, out)
        c = sc["config"]
        if "ticks" not in explicit:
            a.ticks = c["playingTicks"]
        if "round_s" not in explicit:
            a.round_s = min(a.round_s, c["auctionRoundDurationSeconds"])  # the arena keeps auctions short
        if "balance" not in explicit:
            a.balance = c["startingBalance"]
        if "auction" not in explicit:
            a.auction = c["auctionStrategy"]
        game_settings = {v: c[v] for v in GAME_SETTINGS.values() if v in c and v not in ("auctionPollIntervalMs", "auctionBidCooldownMs")}
        if not a.teams:
            a.teams = sc["houses"]
        log(f"scenario {a.scenario} ({sc['family']}): {sc['houses']} houses, {a.ticks} ticks, {a.auction}")
    a.teams = a.teams or 20
    for name, field_name in GAME_SETTINGS.items():
        v = getattr(a, name)
        if v is not None:
            game_settings[field_name] = json.loads(v) if v not in ("true", "false") else v == "true"

    t0 = time.time()
    bin_dir = toolchain.private_bin_dir()
    our_bot = toolchain.build_go(REPO / "bot", "./cmd/bot", bin_dir / "bot")
    ref_bot = toolchain.build_go(REPO / "spicerush" / "playbot", "./cmd/bot", bin_dir / "playbot")
    atexit.register(lambda: shutil.rmtree(bin_dir, ignore_errors=True))
    log(f"bots built in {time.time() - t0:.1f}s")

    srv = start_server(out, cpus)
    map_id = upload_map(srv, map_zip) if map_zip else None

    # Houses: ours first in the name list, then the field; the roster order is shuffled by the seed.
    houses = [(f"us-{i + 1}", "us", bot_flags_from_env_and_args(a.bot_flag)) for i in range(a.us)]
    for i, (kind, flags) in enumerate(make_field(a.opponents, a.teams - a.us, rng, a.ticks, a.field_tick0)):
        houses.append((f"{kind}-{i + 1}", kind, flags))
    rng.shuffle(houses)
    creds = {c["name"]: c for c in srv.call("POST", "/admin/teams/named-bulk", {"names": [h[0] for h in houses]})}

    init = {
        "name": f"arena seed {a.seed}", "tickIntervalMs": a.tick_ms, "playingTicks": a.ticks,
        "auctionRoundDurationSeconds": a.round_s, "startingBalance": a.balance,
        "participatingTeamIds": [creds[h[0]]["id"] for h in houses], "mapId": map_id, "auctionStrategy": a.auction,
        **game_settings}
    game = srv.call("POST", "/admin/game/init", init)
    gid = game["gameId"]
    srv.call("POST", f"/admin/game/{gid}/publish")
    settings = srv.call("GET", f"/admin/game/{gid}/status")
    log(f"game {gid}: {len(houses)} houses, {a.ticks} ticks x {a.tick_ms} ms, {a.round_s}s rounds, map {settings['mapName']}")

    for name, kind, flags in houses:
        exe = ref_bot if kind == "ref" else our_bot
        cmd = [str(exe), "--server", srv.base, "--api-key", creds[name]["apiKey"], *flags]
        if exe == our_bot:  # the live driver's JSONL event log, kept with the match
            cmd += ["--log-dir", str(out / "bots" / name)]
            if a.hint_ticks:
                cmd += ["--ticks", str(a.ticks)]
        (out / "bots" / f"{name}.cmd").write_text(" ".join(c if c != creds[name]["apiKey"] else "<key>" for c in cmd) + "\n")
        PROCS.append(subprocess.Popen(cmd, stdout=open(out / "bots" / f"{name}.log", "w"), stderr=subprocess.STDOUT))

    # Wait until every house is identified and streaming (the lobby's "connected").
    deadline = time.time() + 60
    while True:
        lobby = {t["name"]: t for t in srv.call("GET", "/admin/lobby")["teams"]}
        ready = [h[0] for h in houses if lobby.get(h[0], {}).get("connected")]
        if len(ready) == len(houses):
            break
        if time.time() > deadline:
            log(f"only {len(ready)}/{len(houses)} houses connected; starting anyway")
            break
        time.sleep(0.3)

    srv.call("POST", f"/admin/game/{gid}/start-auction")
    t_auction = time.time()
    store_count = len(srv.call("GET", "/game/state")["stores"])
    limit = store_count * (a.round_s + 1) + a.ticks * a.tick_ms / 1000 * 3 + 120
    status, playing_at = None, None
    while time.time() - t_auction < limit:
        status = srv.call("GET", f"/admin/game/{gid}/status")["status"]
        if status == "PLAYING" and playing_at is None:
            playing_at = time.time()
            log(f"auction over in {playing_at - t_auction:.0f}s; playing")
        if status in ("FINISHED", "CANCELLED"):
            break
        time.sleep(0.5)
    else:
        raise SystemExit(f"match did not finish within {limit:.0f}s (status {status})")
    log(f"match {status} after {time.time() - t_auction:.0f}s")

    results = srv.call("GET", f"/admin/game/{gid}/results")
    (out / "results.json").write_text(json.dumps({"houses": [{"name": n, "kind": k, "flags": f} for n, k, f in houses],
                                                  "init": init, "results": results}, indent=1))
    standings = results["standings"]
    kinds = {n: k for n, k, _ in houses}
    lb = srv.call("GET", "/leaderboard", key=SPECTATOR_KEY)
    cls = {e["teamName"]: e.get("classificationStatus") for e in lb}

    print(f"\n{'rank':>4} {'house':<10} {'score':>9} {'cash':>9} {'revenue':>9} {'stock':>7} {'refund':>7} {'stores':>6}  class")
    for s in standings:
        print(f"{s['rank']:>4} {s['teamName']:<10} {s['finalScore']:>9} {s['balance']:>9} {s['totalRevenue']:>9} "
              f"{s['inventoryValue']:>7} {s['contractRefundValue']:>7} {s['ownedStores']:>6}  {cls.get(s['teamName']) or ''}")

    import botlog  # noqa: E402  (what our bot did, from its event log: the run's files cannot be fetched)
    for name, kind, _ in houses:
        if kind == "us":
            for f in sorted((out / "bots" / name).glob("*.jsonl")):
                print(botlog.summarize(f))

    # Tick 0 (card #104): who got contracts in before the first PLAYING tick, from every log of our binary.
    t0 = {}
    for name, kind, _ in houses:
        for f in sorted((out / "bots" / name).glob("*.jsonl")):
            t0[name] = botlog.tick0(f)
    window = playing_window(out / "server.log")
    if t0:
        hits = {n: k["hit"] for n, k in t0.items() if k["hit"] is not None}
        print(f"\ntick 0: first PLAYING tick {window} ms after PLAYING began (server log); engine tick-0 contracts per "
              f"house: " + ", ".join(f"{n}={'Y' if h else 'n'}" for n, h in sorted(hits.items())))

    ours = [s for s in standings if kinds.get(s["teamName"]) == "us"]
    field = [s["finalScore"] for s in standings if kinds.get(s["teamName"]) != "us"]
    me = ours[0]
    metrics = {
        "net_worth": me["finalScore"], "profit": me["finalScore"] - a.balance, "rank": me["rank"],
        "stores": me["ownedStores"], "revenue": me["totalRevenue"],
        "field_mean": round(sum(field) / len(field)) if field else 0, "field_best": max(field) if field else 0,
        "lead": me["finalScore"] - (max(field) if field else 0),
        "auction_s": round((playing_at or time.time()) - t_auction, 1),
    }
    if window is not None:
        metrics["tick0_window_ms"] = window
    us_t0 = t0.get(me["teamName"], {})
    if us_t0.get("hit") is not None:
        metrics["tick0_us"] = int(us_t0["hit"])
        for k in ("close_to_call", "close_to_sign", "close_to_tick1"):
            if us_t0.get(k) is not None:
                metrics[f"tick0_{k}_ms"] = us_t0[k]
    field_hits = [k["hit"] for n, k in t0.items() if kinds.get(n) != "us" and k["hit"] is not None]
    if field_hits:
        metrics["tick0_field"] = round(sum(field_hits) / len(field_hits), 3)
    for kind in sorted({k for _, k, _ in houses if k != "us"}):
        scores = [s["finalScore"] for s in standings if kinds.get(s["teamName"]) == kind]
        if scores:
            metrics[f"mean_{kind.replace('-', '_')}"] = round(sum(scores) / len(scores))
    for k, v in metrics.items():
        print(f"LAB_METRIC {k}={v}")
    if os.environ.get("LAB_METRICS"):
        Path(os.environ["LAB_METRICS"]).write_text(json.dumps(metrics))
    return 0


if __name__ == "__main__":
    sys.exit(main())
