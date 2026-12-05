"""One local match with the scout (card #116): a small field of zoo and reference bots, the scout as a decoy
house, a second scout as the Spectator recorder, then scoutreport on both logs.

    python3 arena/scout_match.py                       # ~1.5-2 min; logs and reports in arena-out/scout-<time>/
    python3 arena/scout_match.py --field ref,ref,zoo:rusher,zoo:covaliu --ticks 80 --round-s 3

What it shows: the decoy's live behaviour against the real engine, what the player API exposes about rivals,
and what the spectator key adds. Not a measurement of anything (one match).
"""
from __future__ import annotations

import argparse
import random
import subprocess
import sys
import time
from pathlib import Path

sys.path.insert(0, str(Path(__file__).resolve().parent))
import arena  # noqa: E402  (server start, team creation; registers the process cleanup)
import toolchain  # noqa: E402

REPO = toolchain.REPO


def main() -> int:
    ap = argparse.ArgumentParser(description=__doc__, formatter_class=argparse.RawDescriptionHelpFormatter)
    ap.add_argument("--field", default="zoo:rusher,zoo:covaliu,zoo:gta67,zoo:vanilla-gemini-v2,zoo:vanilla-opus-v2,ref,ref,ref",
                    help="the other houses: ref (organizers' playbot, randomized flags) or zoo:<strategy>")
    ap.add_argument("--ticks", type=int, default=80)
    ap.add_argument("--tick-ms", type=int, default=250)
    ap.add_argument("--round-s", type=int, default=3)
    ap.add_argument("--seed", type=int, default=1)
    ap.add_argument("--decoy", default="", help="decoy params JSON for the scout")
    ap.add_argument("--sandbox", action="store_true",
                    help="run the decoy scout through arena/scout_sandbox.sh (Docker, locked down) instead of the local binary")
    ap.add_argument("--out", default=str(REPO / "arena-out" / ("scout-" + time.strftime("%Y%m%d-%H%M%S"))))
    a = ap.parse_args()

    out = Path(a.out)
    (out / "bots").mkdir(parents=True, exist_ok=True)
    rng = random.Random(a.seed)
    bin_dir = toolchain.private_bin_dir()
    our_bot = toolchain.build_go(REPO / "bot", "./cmd/bot", bin_dir / "bot")
    ref_bot = toolchain.build_go(REPO / "spicerush" / "playbot", "./cmd/bot", bin_dir / "playbot")
    scout = toolchain.build_go(REPO / "bot", "./cmd/scout", bin_dir / "scout")
    report = toolchain.build_go(REPO / "bot", "./cmd/scoutreport", bin_dir / "scoutreport")
    if a.sandbox:
        subprocess.run(["docker", "build", "-q", "-f", "bot/cmd/scout/Dockerfile", "-t", "house:local", "bot"],
                       cwd=REPO, check=True, stdout=subprocess.DEVNULL)
    srv = arena.start_server(out, 2)

    houses = [("decoy", "scout", [])]
    for i, spec in enumerate(x.strip() for x in a.field.split(",") if x.strip()):
        if spec == "ref":
            houses.append((f"ref-{i + 1}", "ref", arena.reference_flags(rng, a.ticks)))
        elif spec.startswith("zoo:"):
            houses.append((f"{spec[4:]}-{i + 1}", "zoo", ["--strategy", spec[4:]]))
        else:
            raise SystemExit(f"unknown field entry {spec!r}")
    rng.shuffle(houses)
    creds = {c["name"]: c for c in srv.call("POST", "/admin/teams/named-bulk", {"names": [h[0] for h in houses]})}
    init = {"name": f"scout match {a.seed}", "tickIntervalMs": a.tick_ms, "playingTicks": a.ticks,
            "auctionRoundDurationSeconds": a.round_s, "startingBalance": 100000,
            "participatingTeamIds": [creds[h[0]]["id"] for h in houses], "auctionStrategy": "SEQUENTIAL"}
    gid = srv.call("POST", "/admin/game/init", init)["gameId"]
    srv.call("POST", f"/admin/game/{gid}/publish")
    arena.log(f"game {gid}: {len(houses)} houses, {a.ticks} ticks x {a.tick_ms} ms, {a.round_s}s rounds")

    scouts = []
    poll = str(max(250, a.tick_ms))  # one snapshot per tick (the default 1000 ms suits the real 2 s ticks)
    for name, kind, flags in houses:
        key = creds[name]["apiKey"]
        env = None
        if kind == "scout" and a.sandbox:
            import os
            url = srv.base.replace("localhost", "host.docker.internal").replace("127.0.0.1", "host.docker.internal")
            cmd = [str(REPO / "arena" / "scout_sandbox.sh"), "--url", url, "--log", "/logs/scout-decoy.jsonl", "--poll-ms", poll]
            env = {"PATH": os.environ.get("PATH", ""), "HOME": os.environ.get("HOME", ""), "SCOUT_KEY": key,
                   "SCOUT_LOG_DIR": str(out), "SCOUT_NO_BUILD": "1"}
            if a.decoy:
                cmd += ["--decoy", a.decoy]
        elif kind == "scout":
            cmd = [str(scout), "--url", srv.base, "--key", key, "--log", str(out / "scout-decoy.jsonl"), "--poll-ms", poll]
            if a.decoy:
                cmd += ["--decoy", a.decoy]
        else:
            exe = ref_bot if kind == "ref" else our_bot
            cmd = [str(exe), "--server", srv.base, "--api-key", key, *flags]
        p = subprocess.Popen(cmd, stdout=open(out / "bots" / f"{name}.log", "w"), stderr=subprocess.STDOUT, env=env)
        arena.PROCS.append(p)
        if kind == "scout":
            scouts.append(p)
    spec = subprocess.Popen([str(scout), "--url", srv.base, "--key", arena.SPECTATOR_KEY, "--spectator", "--poll-ms", poll,
                             "--log", str(out / "scout-spectator.jsonl")],
                            stdout=open(out / "bots" / "spectator.log", "w"), stderr=subprocess.STDOUT)
    arena.PROCS.append(spec)
    scouts.append(spec)

    deadline = time.time() + 60
    while time.time() < deadline:
        lobby = {t["name"]: t for t in srv.call("GET", "/admin/lobby")["teams"]}
        if all(lobby.get(h[0], {}).get("connected") for h in houses):
            break
        time.sleep(0.3)
    time.sleep(1.5)  # the spectator's first snapshot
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
    for p in scouts:
        try:
            p.wait(30)
        except subprocess.TimeoutExpired:
            p.terminate()
    results = srv.call("GET", f"/admin/game/{gid}/results")
    import json
    (out / "results.json").write_text(json.dumps({"houses": [{"name": n, "kind": k, "flags": f} for n, k, f in houses],
                                                  "init": init, "results": results}, indent=1))
    for s in results["standings"]:
        print(f"{s['rank']:>3} {s['teamName']:<22} {s['finalScore']:>9} stores {s['ownedStores']}")
    for log in ("scout-decoy", "scout-spectator"):
        md = out / f"{log}.md"
        with open(md, "w") as f:
            subprocess.run([str(report), "--log", str(out / f"{log}.jsonl")], stdout=f, check=False)
        arena.log(f"report: {md}")
    return 0


if __name__ == "__main__":
    sys.exit(main())
