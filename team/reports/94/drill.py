"""Card #94 step 6: restart drill of the S8 runbook loop on the real engine (local, macOS zsh + caffeinate).

    python3 team/reports/94/drill.py [--out DIR] [--ticks 40] [--tick-ms 2000] [--map bot/maps/suite/finals40-01.zip]

Two back-to-back games on one local server, our bot run ONLY by the S8 loop line (the zsh-safe "FIX" form, copied
verbatim; ~/spice.key -> the drill's key file), 19 zoo houses of our binary (strong field). In game 1 our bot is
killed with SIGKILL once mid-auction (35 % into it); nobody touches the loop afterwards. The drill only plays the
organizers' part (create, publish, start each game; a 20 s break between games) and restarts the zoo field.

Workspace (like the laptop): DIR/bot/spicebot (built from this checkout, as S8: go build -o spicebot ./cmd/bot),
DIR/bot/params/default.json, DIR/team/rounds/rN/{bot.out,*.jsonl}, DIR/loop.out (the loop's "exit rc round n").
Checks: the killed process is restarted by the loop into the same round folder and acts again; game 1 ends with us
owning stores; the loop sees exit 0 and moves to round 2 by itself; the new process joins game 2's lobby by itself
and plays it; exit 0 after game 2. Stdlib only.
"""
from __future__ import annotations

import argparse
import json
import os
import random
import re
import shutil
import signal
import subprocess
import sys
import time
from pathlib import Path

REPO = Path(__file__).resolve().parents[3]
sys.path.insert(0, str(REPO / "arena"))
import arena  # noqa: E402
import toolchain  # noqa: E402

FIELD = "zoo:vanilla-gemini-v3,vanilla-opus-v3,vanilla-gemini-v2,vanilla-opus-v2,vanilla-gemini,vanilla-opus,sniper,whale"
# S8, "FIX to the loop line above" (version 17 of the section), verbatim; only ~/spice.key is replaced.
S8_LOOP = ('cd bot && cp params/default.json params/next.json && n=1; while true; do mkdir -p ../team/rounds/r$n; '
           'caffeinate -is ./spicebot --server $URL --api-key $(cat ~/spice.key) --params params/next.json '
           '--log-dir ../team/rounds/r$n >> ../team/rounds/r$n/bot.out 2>&1; rc=$?; echo "exit $rc round $n"; '
           '[ $rc -eq 0 ] && n=$((n+1)); sleep 2; done')


def log(msg: str) -> None:
    print(f"[drill {time.strftime('%H:%M:%S')}] {msg}", flush=True)


def spicebot_pids(base: str) -> list[int]:
    """PIDs of ./spicebot processes talking to this server (not caffeinate, whose argv starts with caffeinate)."""
    out = subprocess.run(["ps", "-axo", "pid=,command="], capture_output=True, text=True).stdout
    return [int(l.split(None, 1)[0]) for l in out.splitlines()
            if re.match(r"\s*\d+\s+\./spicebot --server " + re.escape(base) + r"\b", l)]


def wait(cond, timeout: float, what: str, every: float = 0.5):
    t0 = time.time()
    while time.time() - t0 < timeout:
        v = cond()
        if v:
            return v
        time.sleep(every)
    raise SystemExit(f"drill FAIL: timeout ({timeout:.0f}s) waiting for {what}")


def main() -> int:
    ap = argparse.ArgumentParser(description=__doc__.split("\n")[0])
    ap.add_argument("--out", default=str(REPO / "arena-out" / ("drill94-" + time.strftime("%Y%m%d-%H%M%S"))))
    ap.add_argument("--ticks", type=int, default=40)
    ap.add_argument("--tick-ms", type=int, default=2000)
    ap.add_argument("--round-s", type=int, default=10)
    ap.add_argument("--map", default="bot/maps/suite/finals40-01.zip")
    ap.add_argument("--kill-at", type=float, default=0.35, help="share of game 1's auction before the SIGKILL")
    ap.add_argument("--break-s", type=float, default=20)
    ap.add_argument("--seed", type=int, default=94)
    a = ap.parse_args()
    if shutil.which("zsh") is None or shutil.which("caffeinate") is None:
        raise SystemExit("the drill needs zsh and caffeinate (macOS), like the Sunday laptop")
    W = Path(a.out).resolve()
    (W / "bot" / "params").mkdir(parents=True, exist_ok=True)
    (W / "team" / "rounds").mkdir(parents=True, exist_ok=True)
    (W / "field").mkdir(exist_ok=True)
    head = subprocess.run(["git", "rev-parse", "--short", "HEAD"], cwd=REPO, capture_output=True, text=True).stdout.strip()
    log(f"workspace {W}, checkout {head}")
    t0 = time.time()
    subprocess.run([str(toolchain.go()), "build", "-o", str(W / "bot" / "spicebot"), "./cmd/bot"], cwd=REPO / "bot",
                   env=toolchain.go_env(), check=True)
    shutil.copy(REPO / "bot" / "params" / "default.json", W / "bot" / "params" / "default.json")
    zoo_bin = W / "field" / "bot"
    shutil.copy(W / "bot" / "spicebot", zoo_bin)
    log(f"spicebot built in {time.time() - t0:.1f}s")

    srv = arena.start_server(W, 4)
    map_id = arena.upload_map(srv, REPO / a.map)
    rng = random.Random(a.seed)
    field = arena.make_field(FIELD, 19, rng, a.ticks)
    houses = [("us-1", "us", [])] + [(f"{k}-{i + 1}", k, f) for i, (k, f) in enumerate(field)]
    rng.shuffle(houses)
    creds = {c["name"]: c for c in srv.call("POST", "/admin/teams/named-bulk", {"names": [h[0] for h in houses]})}
    key_file = W / "spice.key"
    key_file.write_text(creds["us-1"]["apiKey"] + "\n")
    loop = S8_LOOP.replace("~/spice.key", str(key_file))
    env = dict(os.environ, URL=srv.base)
    loop_out = open(W / "loop.out", "w")
    lp = subprocess.Popen(["zsh", "-c", loop], cwd=W, env=env, stdout=loop_out, stderr=subprocess.STDOUT,
                          start_new_session=True)
    arena.PROCS.append(lp)
    (W / "loop.cmd").write_text(loop.replace(creds["us-1"]["apiKey"], "<key>") + "\n")
    log(f"S8 loop started (pid {lp.pid}) with URL={srv.base}")
    loop_lines = lambda: (W / "loop.out").read_text().splitlines()

    results = []
    for game_no in (1, 2):
        init = {"name": f"drill94 game {game_no}", "tickIntervalMs": a.tick_ms, "playingTicks": a.ticks,
                "auctionRoundDurationSeconds": a.round_s, "startingBalance": 100000,
                "participatingTeamIds": [creds[h[0]]["id"] for h in houses], "mapId": map_id,
                "auctionStrategy": "SEQUENTIAL"}
        gid = srv.call("POST", "/admin/game/init", init)["gameId"]
        srv.call("POST", f"/admin/game/{gid}/publish")
        log(f"game {game_no} (id {gid}) published: {len(houses)} houses, {a.ticks} ticks x {a.tick_ms} ms")
        procs = []
        for name, kind, flags in houses:
            if kind == "us":
                continue
            cmd = [str(zoo_bin), "--server", srv.base, "--api-key", creds[name]["apiKey"], *flags]
            p = subprocess.Popen(cmd, stdout=open(W / "field" / f"{name}-g{game_no}.log", "w"), stderr=subprocess.STDOUT)
            procs.append(p)
            arena.PROCS.append(p)

        def connected():
            lobby = {t["name"]: t for t in srv.call("GET", "/admin/lobby")["teams"]}
            return all(lobby.get(h[0], {}).get("connected") for h in houses)
        t_pub = time.time()
        wait(connected, 120, f"every house (ours via the loop) connected to game {game_no}")
        log(f"game {game_no}: all 20 houses connected {time.time() - t_pub:.1f}s after publish (ours started by the loop)")
        srv.call("POST", f"/admin/game/{gid}/start-auction")
        t_auc = time.time()
        n_stores = len(srv.call("GET", "/game/state")["stores"])
        kill = None
        if game_no == 1:
            time.sleep(a.kill_at * n_stores * a.round_s)
            pids = spicebot_pids(srv.base)
            if len(pids) != 1:
                raise SystemExit(f"drill FAIL: expected one spicebot process, found {pids}")
            os.kill(pids[0], signal.SIGKILL)
            kill = time.time()
            log(f"game 1: SIGKILL our bot (pid {pids[0]}) {kill - t_auc:.0f}s into the auction "
                f"(store {int(kill - t_auc) // a.round_s + 1} of {n_stores})")
            new = wait(lambda: [p for p in spicebot_pids(srv.base) if p != pids[0]], 30, "the loop to restart our bot")
            t_new = time.time()
            def back():
                lobby = {t["name"]: t for t in srv.call("GET", "/admin/lobby")["teams"]}
                return lobby.get("us-1", {}).get("connected")
            wait(back, 30, "our restarted bot to reconnect", 0.1)
            log(f"game 1: loop restarted our bot (pid {new[0]}) {t_new - kill:.1f}s after the kill, connected "
                f"{time.time() - kill:.1f}s after it")
            kill = {"pid": pids[0], "at_s": round(kill - t_auc), "restart_s": round(t_new - kill, 1),
                    "connected_s": round(time.time() - kill, 1)}
        status = wait(lambda: (s := srv.call("GET", f"/admin/game/{gid}/status")["status"]) in ("FINISHED", "CANCELLED") and s,
                      n_stores * (a.round_s + 2) + a.ticks * a.tick_ms / 1000 * 3 + 300, f"game {game_no} to finish", 1)
        res = srv.call("GET", f"/admin/game/{gid}/results")
        st = sorted(res["standings"], key=lambda s: s["rank"])
        me = [s for s in st if s["teamName"] == "us-1"][0]
        log(f"game {game_no} {status}: us rank {me['rank']}/{len(st)}, score {me['finalScore']:,}, stores {me['ownedStores']}; "
            f"best other {max(s['finalScore'] for s in st if s['teamName'] != 'us-1'):,}")
        want = f"exit 0 round {game_no}"
        wait(lambda: want in loop_lines(), 60, f"the loop line '{want}' (clean exit after FINISHED)")
        t_exit = time.time()
        log(f"game {game_no}: loop printed '{want}'")
        results.append({"game": game_no, "status": status, "rank": me["rank"], "score": me["finalScore"],
                        "stores": me["ownedStores"], "kill": kill, "standings": st})
        for p in procs:
            try:
                p.wait(30)
            except subprocess.TimeoutExpired:
                p.kill()
        if game_no == 1:
            wait(lambda: spicebot_pids(srv.base), 30, "the loop to start the round-2 process")
            log(f"round-2 process up {time.time() - t_exit:.1f}s after exit 0; break {a.break_s:.0f}s before game 2")
            time.sleep(a.break_s)

    time.sleep(3)
    os.killpg(lp.pid, signal.SIGTERM)
    for pid in spicebot_pids(srv.base):
        os.kill(pid, signal.SIGTERM)
    lines = loop_lines()
    rounds = sorted(p.name for p in (W / "team" / "rounds").iterdir())
    starts = {r: (W / "team" / "rounds" / r / "bot.out").read_text().count("identified") for r in rounds}
    jsonl = {r: len(list((W / "team" / "rounds" / r).glob("*.jsonl"))) for r in rounds}
    checks = {
        "killed_restarted_same_folder": bool(lines) and re.fullmatch(r"exit [1-9][0-9]* round 1", lines[0]) is not None
        and starts.get("r1", 0) >= 2,
        "game1_stores": results[0]["stores"] >= 1,
        "game1_exit0_next_round": "exit 0 round 1" in lines,
        "game2_joined_by_loop": results[1]["status"] == "FINISHED" and starts.get("r2", 0) >= 1,
        "game2_stores": results[1]["stores"] >= 1,
        "game2_exit0": "exit 0 round 2" in lines,
        "rounds_folders": rounds[:2] == ["r1", "r2"],
    }
    summary = {"checkout": head, "loop_lines": lines, "round_folders": rounds, "identified_per_folder": starts,
               "jsonl_per_folder": jsonl, "results": [{k: v for k, v in r.items() if k != "standings"} for r in results],
               "checks": checks, "pass": all(checks.values())}
    (W / "drill.json").write_text(json.dumps({**summary, "standings": [r["standings"] for r in results]}, indent=1))
    print(json.dumps(summary, indent=1))
    print("DRILL PASS" if summary["pass"] else "DRILL FAIL")
    return 0 if summary["pass"] else 1


if __name__ == "__main__":
    sys.exit(main())
