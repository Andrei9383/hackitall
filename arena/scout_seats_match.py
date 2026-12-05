"""Rehearsal of a multi-seat scrimmage (card #126): our N seats (arena/scout_seats.sh, one house per line of a
seats file) plus a few zoo and reference rivals, on the local server, then scoutreport on the merged seat logs.

    python3 arena/scout_seats_match.py                      # ~2-3 min; everything in arena-out/seats-<time>/
    python3 arena/scout_seats_match.py --no-sandbox         # plain binaries instead of Docker containers
    python3 arena/scout_seats_match.py --seats decoy,prober,dumper-window --field zoo:rusher,ref

One match is a rehearsal of the launch and of the report, not a measurement of anything.
"""
from __future__ import annotations

import argparse
import json
import os
import random
import subprocess
import sys
import time
from pathlib import Path

sys.path.insert(0, str(Path(__file__).resolve().parent))
import arena  # noqa: E402  (server start, team creation; registers the process cleanup)
import toolchain  # noqa: E402

REPO = toolchain.REPO

# Placeholder display names: plausible main-bot names; the real ones are picked by the team on the day.
NAMES = ["Kestrel Prime", "Kestrel v3", "Kestrel Mk2", "Kestrel Nova", "Kestrel Atlas", "Kestrel Zero"]


def main() -> int:
    ap = argparse.ArgumentParser(description=__doc__, formatter_class=argparse.RawDescriptionHelpFormatter)
    ap.add_argument("--seats", default="decoy,prober,dumper-window,cornerer-window,bargain",
                    help="our seats' strategies, one house each")
    ap.add_argument("--field", default="zoo:rusher,zoo:covaliu,zoo:gta67,zoo:vanilla-opus-v2,ref",
                    help="the rivals: ref (organizers' playbot) or zoo:<strategy>")
    ap.add_argument("--ticks", type=int, default=80)
    ap.add_argument("--tick-ms", type=int, default=250)
    ap.add_argument("--round-s", type=int, default=3)
    ap.add_argument("--seed", type=int, default=1)
    ap.add_argument("--no-sandbox", action="store_true", help="run the seats as plain local binaries")
    ap.add_argument("--visible", action="store_true",
                    help="game with public stores and supplier links shown to players (exercises the optional player reads)")
    ap.add_argument("--params-dir", default=str(REPO / "arena" / "seat-params"),
                    help="a seat playing S gets <dir>/S.json as its params file when it exists ('' = none)")
    ap.add_argument("--out", default=str(REPO / "arena-out" / ("seats-" + time.strftime("%Y%m%d-%H%M%S"))))
    a = ap.parse_args()

    out = Path(a.out).resolve()
    (out / "bots").mkdir(parents=True, exist_ok=True)
    rng = random.Random(a.seed)
    bin_dir = toolchain.private_bin_dir()
    our_bot = toolchain.build_go(REPO / "bot", "./cmd/bot", bin_dir / "bot")
    ref_bot = toolchain.build_go(REPO / "spicerush" / "playbot", "./cmd/bot", bin_dir / "playbot")
    report = toolchain.build_go(REPO / "bot", "./cmd/scoutreport", bin_dir / "scoutreport")
    srv = arena.start_server(out, 2)

    seats = [s.strip() for s in a.seats.split(",") if s.strip()]
    ours = [(f"house-{i + 1}", s) for i, s in enumerate(seats)]
    rivals = []
    for i, spec in enumerate(x.strip() for x in a.field.split(",") if x.strip()):
        if spec == "ref":
            rivals.append((f"ref-{i + 1}", "ref", arena.reference_flags(rng, a.ticks)))
        elif spec.startswith("zoo:"):
            rivals.append((f"{spec[4:]}-{i + 1}", "zoo", ["--strategy", spec[4:]]))
        else:
            raise SystemExit(f"unknown field entry {spec!r}")
    names = [n for n, _ in ours] + [n for n, _, _ in rivals]
    creds = {c["name"]: c for c in srv.call("POST", "/admin/teams/named-bulk", {"names": names})}
    init = {"name": f"seats rehearsal {a.seed}", "tickIntervalMs": a.tick_ms, "playingTicks": a.ticks,
            "auctionRoundDurationSeconds": a.round_s, "startingBalance": 100000,
            "participatingTeamIds": [creds[n]["id"] for n in names], "auctionStrategy": "SEQUENTIAL"}
    if a.visible:
        init.update(publicStoreVisibility=True, playerSupplierAssociationsVisibility=True)
    gid = srv.call("POST", "/admin/game/init", init)["gameId"]
    srv.call("POST", f"/admin/game/{gid}/publish")
    arena.log(f"game {gid}: {len(ours)} seats + {len(rivals)} rivals, {a.ticks} ticks x {a.tick_ms} ms, {a.round_s}s rounds")

    seats_file = out / "seats.txt"  # holds keys: stays in arena-out (gitignored)
    def pfile(strategy: str) -> str:
        f = Path(a.params_dir) / f"{strategy}.json" if a.params_dir else None
        return f" {f.resolve()}" if f and f.exists() else ""
    seats_file.write_text("".join(f"{creds[n]['apiKey']} {s} {NAMES[i % len(NAMES)]}{pfile(s)}\n" for i, (n, s) in enumerate(ours)))
    url = srv.base
    cmd = [str(REPO / "arena" / "scout_seats.sh"), "--seats", str(seats_file), "--poll-ms", str(max(250, a.tick_ms))]
    if a.no_sandbox:
        cmd += ["--local", "--url", url]
    else:
        cmd += ["--url", url.replace("localhost", "host.docker.internal").replace("127.0.0.1", "host.docker.internal")]
    env = dict(os.environ, SCOUT_LOG_DIR=str(out / "logs"))
    launcher = subprocess.Popen(cmd, cwd=REPO, env=env, stdout=open(out / "bots" / "seats.log", "w"), stderr=subprocess.STDOUT)
    arena.PROCS.append(launcher)
    for name, kind, flags in rivals:
        exe = ref_bot if kind == "ref" else our_bot
        p = subprocess.Popen([str(exe), "--server", srv.base, "--api-key", creds[name]["apiKey"], *flags],
                             stdout=open(out / "bots" / f"{name}.log", "w"), stderr=subprocess.STDOUT)
        arena.PROCS.append(p)

    deadline = time.time() + 120
    while time.time() < deadline:
        lobby = {t["name"]: t for t in srv.call("GET", "/admin/lobby")["teams"]}
        if all(lobby.get(n, {}).get("connected") for n in names):
            break
        time.sleep(0.5)
    time.sleep(2.0)  # the seats' first snapshot and display names
    lobby = {t["name"]: t for t in srv.call("GET", "/admin/lobby")["teams"]}
    srv.call("POST", f"/admin/game/{gid}/start-auction")
    t0 = time.time()
    limit = 40 * (a.round_s + 1) + a.ticks * a.tick_ms / 1000 * 3 + 120
    status = None
    while time.time() - t0 < limit:
        status = srv.call("GET", f"/admin/game/{gid}/status")["status"]
        if status in ("FINISHED", "CANCELLED"):
            break
        time.sleep(0.5)
    arena.log(f"match {status} after {time.time() - t0:.0f}s")
    try:
        launcher.wait(60)
    except subprocess.TimeoutExpired:
        launcher.terminate()
    results = srv.call("GET", f"/admin/game/{gid}/results")
    (out / "results.json").write_text(json.dumps({"ours": ours, "rivals": rivals, "init": init, "results": results,
                                                  "lobby": lobby}, indent=1))
    strat = dict(ours)
    for s in results["standings"]:
        disp = lobby.get(s["teamName"], {}).get("displayName") or ""
        print(f"{s['rank']:>3} {s['teamName']:<22} {disp:<16} {strat.get(s['teamName'], ''):<16} {s['finalScore']:>9} stores {s['ownedStores']}")
    logs = sorted(str(p) for p in (out / "logs").glob("house-*.jsonl"))
    md = out / "report.md"
    with open(md, "w") as f:
        subprocess.run([str(report), "--log", ",".join(logs)], stdout=f, check=False)
    arena.log(f"report: {md} ({len(logs)} seat logs)")
    return 0


if __name__ == "__main__":
    sys.exit(main())
