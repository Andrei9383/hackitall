"""Play one SpiceRush match on the real engine and report how our bot did.

    python arena/arena.py --seed 3                    one match, 20 houses: our bot + 19 reference bots
    python arena/arena.py --seed 3 --ticks 200 --us 2 --bot-flag price-margin=1.5

What it does: builds (once per machine, cached) the game server and the Go bots, starts the server on a free
port (local profile, in-memory H2), creates one team per house, configures and publishes a game, starts every
bot as its own process, starts the auction, waits for FINISHED and reads the official results.

On the lab:  lab submit <card> --run sim --grid seed=1..16      (lab.toml runs this file)
Any other --grid parameter that is not a match setting (see MATCH_PARAMS) is passed to OUR bot as a flag:
    lab submit <card> --run sim --grid seed=1..16 --grid price_margin=1.2,1.5   ->  bot --price-margin 1.5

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
MATCH_PARAMS = {"seed", "teams", "us", "ticks", "tick_ms", "round_s", "balance", "auction", "opponents"}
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
    for k, v in sorted(os.environ.items()):
        if k.startswith("LAB_PARAM_") and k[10:].lower() not in MATCH_PARAMS:
            flags += [f"--{k[10:].lower().replace('_', '-')}", v]
    for kv in extra:
        k, _, v = kv.partition("=")
        flags += [f"--{k.lstrip('-')}", v]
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
    # name -> how to build the field. Add new kinds here (e.g. snapshots of our own earlier bots).
    "ref": lambda rng, ticks: ("ref", reference_flags(rng, ticks)),
    "ref-default": lambda rng, ticks: ("ref", []),
}


def main() -> int:
    env = lambda k, d: os.environ.get(f"LAB_PARAM_{k.upper()}", d)  # noqa: E731
    ap = argparse.ArgumentParser(description=__doc__, formatter_class=argparse.RawDescriptionHelpFormatter)
    ap.add_argument("--seed", type=int, default=int(env("seed", 1)), help="opponent settings and team order")
    ap.add_argument("--teams", type=int, default=int(env("teams", 20)), help="houses in the match (slides: ~20)")
    ap.add_argument("--us", type=int, default=int(env("us", 1)), help="copies of our bot among them")
    ap.add_argument("--ticks", type=int, default=int(env("ticks", 50)), help="playingTicks (local default 50)")
    ap.add_argument("--tick-ms", type=int, default=int(env("tick_ms", 200)), help="tick interval (competition: 500+; faster here)")
    ap.add_argument("--round-s", type=int, default=int(env("round_s", 2)), help="auction round seconds (local default 10)")
    ap.add_argument("--balance", type=int, default=int(env("balance", 100000)))
    ap.add_argument("--auction", default=env("auction", "SEQUENTIAL"), choices=["SEQUENTIAL", "ZONE_PARALLEL"])
    ap.add_argument("--opponents", default=env("opponents", "ref"), choices=sorted(OPPONENTS))
    ap.add_argument("--bot-flag", action="append", default=[], metavar="NAME=VALUE", help="extra flag for our bot")
    ap.add_argument("--out", default=os.environ.get("LAB_OUTPUT_DIR") or str(REPO / "arena-out" / time.strftime("%Y%m%d-%H%M%S")))
    a = ap.parse_args()

    out = Path(a.out)
    (out / "bots").mkdir(parents=True, exist_ok=True)
    cpus = int(os.environ.get("LAB_CPUS", "2"))
    rng = random.Random(a.seed)

    t0 = time.time()
    bin_dir = toolchain.tools_dir() / "bin" / f"{os.getpid()}"
    our_bot = toolchain.build_go(REPO / "bot", "./cmd/bot", bin_dir / "bot")
    ref_bot = toolchain.build_go(REPO / "spicerush" / "playbot", "./cmd/bot", bin_dir / "playbot")
    atexit.register(lambda: shutil.rmtree(bin_dir, ignore_errors=True))
    log(f"bots built in {time.time() - t0:.1f}s")

    srv = start_server(out, cpus)

    # Houses: ours first in the name list, then the field; the roster order is shuffled by the seed.
    houses = [(f"us-{i + 1}", "us", bot_flags_from_env_and_args(a.bot_flag)) for i in range(a.us)]
    for i in range(a.teams - a.us):
        kind, flags = OPPONENTS[a.opponents](rng, a.ticks)
        houses.append((f"{kind}-{i + 1}", kind, flags))
    rng.shuffle(houses)
    creds = {c["name"]: c for c in srv.call("POST", "/admin/teams/named-bulk", {"names": [h[0] for h in houses]})}

    game = srv.call("POST", "/admin/game/init", {
        "name": f"arena seed {a.seed}", "tickIntervalMs": a.tick_ms, "playingTicks": a.ticks,
        "auctionRoundDurationSeconds": a.round_s, "startingBalance": a.balance,
        "participatingTeamIds": [creds[h[0]]["id"] for h in houses], "mapId": None, "auctionStrategy": a.auction})
    gid = game["gameId"]
    srv.call("POST", f"/admin/game/{gid}/publish")
    settings = srv.call("GET", f"/admin/game/{gid}/status")
    log(f"game {gid}: {len(houses)} houses, {a.ticks} ticks x {a.tick_ms} ms, {a.round_s}s rounds, map {settings['mapName']}")

    for name, kind, flags in houses:
        exe = our_bot if kind == "us" else ref_bot
        cmd = [str(exe), "--server", srv.base, "--api-key", creds[name]["apiKey"], *flags]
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
                                                  "results": results}, indent=1))
    standings = results["standings"]
    kinds = {n: k for n, k, _ in houses}
    lb = srv.call("GET", "/leaderboard", key=SPECTATOR_KEY)
    cls = {e["teamName"]: e.get("classificationStatus") for e in lb}

    print(f"\n{'rank':>4} {'house':<10} {'score':>9} {'cash':>9} {'revenue':>9} {'stock':>7} {'refund':>7} {'stores':>6}  class")
    for s in standings:
        print(f"{s['rank']:>4} {s['teamName']:<10} {s['finalScore']:>9} {s['balance']:>9} {s['totalRevenue']:>9} "
              f"{s['inventoryValue']:>7} {s['contractRefundValue']:>7} {s['ownedStores']:>6}  {cls.get(s['teamName']) or ''}")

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
    for k, v in metrics.items():
        print(f"LAB_METRIC {k}={v}")
    if os.environ.get("LAB_METRICS"):
        Path(os.environ["LAB_METRICS"]).write_text(json.dumps(metrics))
    return 0


if __name__ == "__main__":
    sys.exit(main())
