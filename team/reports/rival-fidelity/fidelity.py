"""One fidelity match inside the sandbox (sandbox.sh match): a rival's original bot vs our port of it.

    sandbox.sh match OUT --tag m1 --map org-20 --ticks 300 --orig 3 --orig-cmd "/their/bot --server {server} \
        --api-key {key} --playing-ticks {ticks}" --port rayman --port-set playingTicks={ticks} \
        --field vanilla-gemini-v3:3,vanilla-opus-v3:3,vanilla-gemini-v2:2,vanilla-opus-v2:2,spice:1,sniper:1,whale:1,creeper:1

Runs only inside the bubblewrap sandbox: it refuses to start unless TCP, UDP and DNS to the outside all fail.
Houses: --orig copies of the original (their command, {server} {key} {ticks} filled in), --orig copies of our port
(our bot binary, --strategy PORT), and the zoo field (our bot binary). Same game for all, the organizers' engine
(local profile). Writes OUT/<tag>/results.json and prints per kind: mean score, mean rank, stores, revenue and
auction spend (starting cash minus cash when PLAYING starts, read from the leaderboard).
Stdlib only.
"""
from __future__ import annotations

import argparse
import json
import os
import random
import socket
import subprocess
import sys
import time
from pathlib import Path

sys.path.insert(0, "/stage/arena")
import toolchain  # noqa: E402
import arena  # noqa: E402

toolchain.server_jar = lambda: Path("/stage/game-server.jar")
# sandbox.sh binds the toolchain's JDK (toolchain.java_home()) read-only at /jdk and names its java here.
toolchain.java = lambda: Path(os.environ.get("FIDELITY_JAVA") or "/usr/bin/java")


def probe_offline() -> list[str]:
    """Everything that reached the outside (must be empty)."""
    leaks = []
    for host, port in (("1.1.1.1", 443), ("8.8.8.8", 53), ("140.82.112.3", 443)):  # Cloudflare, Google DNS, github
        try:
            with socket.create_connection((host, port), timeout=3):
                leaks.append(f"tcp {host}:{port}")
        except OSError:
            pass
    try:
        s = socket.socket(socket.AF_INET, socket.SOCK_DGRAM)
        s.settimeout(3)
        # a DNS query for example.com
        q = bytes.fromhex("abcd01000001000000000000076578616d706c6503636f6d0000010001")
        s.sendto(q, ("8.8.8.8", 53))
        s.recvfrom(512)
        leaks.append("udp 8.8.8.8:53")
    except OSError:
        pass
    for name in ("github.com", "api.anthropic.com"):
        try:
            socket.getaddrinfo(name, 443)
            leaks.append(f"dns {name}")
        except OSError:
            pass
    return leaks


def main() -> int:
    ap = argparse.ArgumentParser()
    ap.add_argument("--out", required=True)
    ap.add_argument("--tag", required=True)
    ap.add_argument("--map", default="", help="a bot/maps/suite name (staged as /stage/maps/NAME.zip); empty = default map")
    ap.add_argument("--ticks", type=int, default=300)
    ap.add_argument("--tick-ms", type=int, default=1000)
    ap.add_argument("--round-s", type=int, default=6)
    ap.add_argument("--balance", type=int, default=100000)
    ap.add_argument("--seed", type=int, default=1)
    ap.add_argument("--orig", type=int, default=3)
    ap.add_argument("--orig-cmd", required=True)
    ap.add_argument("--port", required=True)
    ap.add_argument("--port-set", action="append", default=[])
    ap.add_argument("--field", required=True, help="strategy:n,… (our binary)")
    a = ap.parse_args()

    leaks = probe_offline()
    if leaks:
        raise SystemExit(f"SANDBOX NOT OFFLINE, refusing to run their code: {leaks}")
    print(f"[fid] offline probe: TCP/UDP/DNS to the outside all fail", flush=True)

    out = Path(a.out) / a.tag
    (out / "bots").mkdir(parents=True, exist_ok=True)
    rng = random.Random(a.seed)
    houses: list[tuple[str, str, list[str]]] = []
    for i in range(a.orig):
        houses.append((f"orig-{i + 1}", "orig", []))
        houses.append((f"port-{i + 1}", "port", ["--strategy", a.port] + [x for s in a.port_set for x in ("--set", s.format(ticks=a.ticks))]))
    for spec in a.field.split(","):
        name, _, n = spec.partition(":")
        for i in range(int(n or 1)):
            houses.append((f"{name}-{i + 1}", name, ["--strategy", name]))
    rng.shuffle(houses)

    srv = arena.start_server(out, 2)
    map_id = arena.upload_map(srv, Path(f"/stage/maps/{a.map}.zip")) if a.map else None
    creds = {c["name"]: c for c in srv.call("POST", "/admin/teams/named-bulk", {"names": [h[0] for h in houses]})}
    init = {"name": f"fidelity {a.tag}", "tickIntervalMs": a.tick_ms, "playingTicks": a.ticks,
            "auctionRoundDurationSeconds": a.round_s, "startingBalance": a.balance,
            "participatingTeamIds": [creds[h[0]]["id"] for h in houses], "mapId": map_id, "auctionStrategy": "SEQUENTIAL"}
    gid = srv.call("POST", "/admin/game/init", init)["gameId"]
    srv.call("POST", f"/admin/game/{gid}/publish")
    for name, kind, flags in houses:
        key = creds[name]["apiKey"]
        if kind == "orig":
            cmd = a.orig_cmd.format(server=srv.base, key=key, ticks=a.ticks).split()
        else:
            cmd = ["/stage/ourbot", "--server", srv.base, "--api-key", key, "--log-dir", str(out / "bots" / name), *flags]
        (out / "bots" / f"{name}.cmd").write_text(" ".join(c if c != key else "<key>" for c in cmd) + "\n")
        arena.PROCS.append(subprocess.Popen(cmd, stdout=open(out / "bots" / f"{name}.log", "w"), stderr=subprocess.STDOUT))
    deadline = time.time() + 60
    while time.time() < deadline:
        lobby = {t["name"]: t for t in srv.call("GET", "/admin/lobby")["teams"]}
        if all(lobby.get(h[0], {}).get("connected") for h in houses):
            break
        time.sleep(0.3)
    srv.call("POST", f"/admin/game/{gid}/start-auction")
    t0 = time.time()
    paid: dict[str, int] = {}
    stores = len(srv.call("GET", "/game/state")["stores"])
    limit = stores * (a.round_s + 1) + a.ticks * a.tick_ms / 1000 * 3 + 120
    status = None
    while time.time() - t0 < limit:
        status = srv.call("GET", f"/admin/game/{gid}/status")["status"]
        if status == "PLAYING" and not paid:
            lb = srv.call("GET", "/leaderboard", key=arena.SPECTATOR_KEY)
            paid = {e["teamName"]: a.balance - e["balance"] for e in lb}
            print(f"[fid] auction over after {time.time() - t0:.0f}s", flush=True)
        if status in ("FINISHED", "CANCELLED"):
            break
        time.sleep(0.5)
    res = srv.call("GET", f"/admin/game/{gid}/results")
    kinds = {n: k for n, k, _ in houses}
    (out / "results.json").write_text(json.dumps({"houses": [{"name": n, "kind": k, "flags": f} for n, k, f in houses],
                                                  "init": init, "paid_at_playing": paid, "results": res}, indent=1))
    st = res["standings"]
    print(f"[fid] {a.tag}: map {a.map or 'default'}, {a.ticks} ticks, status {status}")
    print(f"{'kind':<20} {'n':>2} {'score':>10} {'rank':>5} {'stores':>6} {'revenue':>9} {'paid':>7}")
    for kind in ["orig", "port"] + sorted({k for k in kinds.values()} - {"orig", "port"}):
        rows = [s for s in st if kinds.get(s["teamName"]) == kind]
        if not rows:
            continue
        m = lambda f: sum(f(r) for r in rows) / len(rows)  # noqa: E731
        print(f"{kind:<20} {len(rows):>2} {m(lambda r: r['finalScore']):>10.0f} {m(lambda r: r['rank']):>5.1f} "
              f"{m(lambda r: r['ownedStores']):>6.2f} {m(lambda r: r['totalRevenue']):>9.0f} "
              f"{m(lambda r: paid.get(r['teamName'], 0)):>7.0f}")
    print(f"field mean {sum(s['finalScore'] for s in st) / len(st):.0f}")
    for s in sorted(st, key=lambda s: s["rank"]):
        if kinds.get(s["teamName"]) in ("orig", "port"):
            print(f"  {s['teamName']:<10} rank {s['rank']:>2} score {s['finalScore']:>9} stores {s['ownedStores']} "
                  f"revenue {s['totalRevenue']} paid {paid.get(s['teamName'], 0)}")
    return 0


if __name__ == "__main__":
    sys.exit(main())
