"""Real-engine dress rehearsal across two machines (card #161): the organizers' engine + the field on a remote
Linux host, our bot on this machine, over the network (Tailscale), at competition speed.

    python3 arena/remote/remote.py run --tag smoke --ticks 120                       # one match, ~11 min
    python3 arena/remote/remote.py run --tag full-main --ticks 500 --params bot/params/default.json
    python3 arena/remote/remote.py analyze arena-out/remote-smoke                    # re-read a finished run
    python3 arena/remote/remote.py stop                                              # kill everything remote

`run` (this machine):
  1. rsyncs arena/, bot/, spicerush/ (the working tree, not git) to HOST:~/spice-remote/repo,
  2. starts `remote.py serve` there as a transient systemd --user unit (CPUQuota, killed as one unit),
  3. waits for its ready.json (server URL on the host's Tailscale address, our team key),
  4. builds our bot here, measures ICMP + HTTP round trips (`bot --check`, no stream) and the clock offset
     between the two machines (ssh midpoint, min-RTT sample),
  5. starts our bot exactly as the S8 runbook does (--params, --log-dir; no --ticks), waits for FINISHED,
  6. copies the remote out dir back (server.log, results, field logs) and analyzes (see `analyze`).
  The remote unit is always stopped at the end (also on Ctrl-C / errors).

`serve` (the remote host): reuses arena.py (toolchain jar, team registration, map upload, game settings, the
LockProbe) and rehearse.py's competition defaults: SEQUENTIAL, 2,000 ms ticks, 10 s rounds, 100,000 cash, the
map's .config.json game settings, 20 houses = us + 19 seats of our binary running the zoo strategies of a real
finals-like field (default: Sunday40 practice game 12, `s40Lineups` in bot/maps/trialrooms.go, our bot in
Diana 2's seat). The server binds to the host's Tailscale address only. It starts the auction --lead-s seconds
after every house is connected (S8: start the bot >= 60 s before the auction).

`analyze`: server-side landing of our bids (server.log "auction round N opened" + "bid placed" lines, team in the
MDC: lead = opened + round - placed, server clock), refusals the server logged, our bot's own view
(auctionstats --live: codes, round trips, margins; botlog summary), RTT, clock offset, standings.

Never point this at an organizer or scrimmage server: it creates teams and games with the admin secret of OUR
local engine (spicerush local profile). Stdlib only.
"""
from __future__ import annotations

import argparse
import json
import os
import re
import shlex
import signal
import socket
import statistics
import subprocess
import sys
import time
from pathlib import Path

HERE = Path(__file__).resolve().parent
sys.path.insert(0, str(HERE.parent))
import arena  # noqa: E402  (server helpers, GAME_SETTINGS, LockProbe; registers the process cleanup)
import toolchain  # noqa: E402

REPO = toolchain.REPO
DEFAULT_HOST = "andrei@desktop.tailf33027.ts.net"
REMOTE_ROOT = "spice-remote"  # under the remote $HOME
DEFAULT_MAP = "bot/maps/trial/s40.zip"
US = "us-1"


def log(msg: str) -> None:
    print(f"[remote {time.strftime('%H:%M:%S')}] {msg}", flush=True)


# ---------------------------------------------------------------- the field

def s40_lineup(game: str) -> list[tuple[str, str]]:
    """(real seat, zoo strategy) of one Sunday40 game, read from bot/maps/trialrooms.go (single source)."""
    src = (REPO / "bot" / "maps" / "trialrooms.go").read_text()
    block = re.search(r'var s40Lineups = .*?\n\t"' + re.escape(game) + r'": \{(.*?)\n\t\},', src, re.S)
    if not block:
        raise SystemExit(f"no lineup {game!r} in bot/maps/trialrooms.go s40Lineups")
    return re.findall(r'\{"([^"]+)", "([^"]+)"\}', block.group(1))


def make_field(spec: str, seat: str, n: int) -> list[str]:
    """Zoo strategy names of the n field houses. spec: 's40:<game>' (our bot takes `seat`) or 'zoo:a,b,...'."""
    if spec.startswith("s40:"):
        seats = s40_lineup(spec[4:])
        names = [s for r, s in seats]
        idx = next((i for i, (r, _) in enumerate(seats) if r == seat), None)
        if idx is None:
            raise SystemExit(f"seat {seat!r} not in {spec}")
        names.pop(idx)
    elif spec.startswith("zoo:"):
        names = [x.strip() for x in spec[4:].split(",") if x.strip()]
    else:
        raise SystemExit("--field: s40:<game> or zoo:<strategy>,...")
    return [names[i % len(names)] for i in range(n)]


# ---------------------------------------------------------------- serve (remote host)

def tailscale_ip() -> str:
    try:
        return subprocess.run(["tailscale", "ip", "-4"], capture_output=True, text=True, timeout=10).stdout.split()[0]
    except Exception:  # noqa: BLE001
        raise SystemExit("no Tailscale address (tailscale ip -4); pass --bind") from None


def start_server(out: Path, cpus: int, bind: str, port: int) -> arena.Server:
    """arena.start_server, bound to `bind` (the local profile binds 127.0.0.1) on a fixed or free port."""
    jar, java = toolchain.server_jar(), toolchain.java()
    port = port or arena.free_port()
    cmd = [str(java), "-Xmx1g", "-XX:+UseSerialGC", f"-XX:ActiveProcessorCount={max(1, cpus)}", "-jar", str(jar),
           "--spring.profiles.active=local", f"--server.address={bind}", f"--server.port={port}",
           f"--management.server.port={port}", f"--logging.file.name={out / 'server.log'}"]
    p = subprocess.Popen(cmd, cwd=out, stdout=open(out / "server.out", "w"), stderr=subprocess.STDOUT)
    arena.PROCS.append(p)
    srv = arena.Server(port)
    srv.base = f"http://{bind}:{port}"
    t0 = time.time()
    while time.time() - t0 < 180 and p.poll() is None:
        try:
            if srv.call("GET", "/health", timeout=2)["status"] == "UP":
                log(f"server up on {srv.base} in {time.time() - t0:.1f}s")
                return srv
        except Exception:  # noqa: BLE001
            time.sleep(0.5)
    raise SystemExit("game server failed to start; tail of server.out:\n" + (out / "server.out").read_text()[-2000:])


def pre_lock_sample(probe: "arena.LockProbe") -> dict:
    """One reading of the engine's lock timer: count, total (s), rolling max and p99 (ms)."""
    m = probe._get("/metrics/game.lock.wait")
    out = {"n": m.get("COUNT"), "total": m.get("TOTAL_TIME")}
    if "MAX" in m:
        out["max_ms"] = round(1000 * m["MAX"], 1)
    p = probe._get("/metrics/game.lock.wait.percentile?tag=phi:0.99")
    if "VALUE" in p:
        out["p99_ms"] = round(1000 * p["VALUE"], 2)
    return out


def serve(a) -> int:
    out = Path(a.out).expanduser()
    (out / "bots").mkdir(parents=True, exist_ok=True)
    for f in ("ready.json", "done.json"):
        (out / f).unlink(missing_ok=True)
    signal.signal(signal.SIGTERM, lambda *_: sys.exit(143))
    bind = a.bind or tailscale_ip()

    # Game settings: the map's .config.json, then explicit flags (rehearse.py's competition defaults).
    settings: dict = {}
    map_zip = REPO / a.map if a.map else None
    cfg_file = map_zip.with_suffix(".config.json") if map_zip else None
    if cfg_file and cfg_file.exists():
        c = json.loads(cfg_file.read_text())["config"]
        settings = {v: c[v] for v in arena.GAME_SETTINGS.values() if v in c}
    init_extra = {k: v for k, v in settings.items()}
    t0 = time.time()
    field_bin = toolchain.build_go(REPO / "bot", "./cmd/bot", out / "fieldbot")
    log(f"field binary built in {time.time() - t0:.1f}s")
    srv = start_server(out, a.cpus, bind, a.port)
    map_id = arena.upload_map(srv, map_zip) if map_zip else None

    field = make_field(a.field, a.seat, a.teams - 1)
    houses = [(US, "us")] + [(f"f{i + 1:02d}-{s}", s) for i, s in enumerate(field)]
    creds = {c["name"]: c for c in srv.call("POST", "/admin/teams/named-bulk", {"names": [h[0] for h in houses]})}
    init = {"name": f"remote rehearsal {a.tag}", "tickIntervalMs": a.tick_ms, "playingTicks": a.ticks,
            "auctionRoundDurationSeconds": a.round_s, "startingBalance": a.balance, "auctionStrategy": a.auction,
            "participatingTeamIds": [creds[h[0]]["id"] for h in houses], "mapId": map_id, **init_extra}
    gid = srv.call("POST", "/admin/game/init", init)["gameId"]
    srv.call("POST", f"/admin/game/{gid}/publish")
    st = srv.call("GET", f"/admin/game/{gid}/status")
    log(f"game {gid}: {len(houses)} houses, {a.ticks} ticks x {a.tick_ms} ms, {a.round_s}s rounds, map {st.get('mapName')}")

    for name, strat in houses[1:]:
        cmd = [str(field_bin), "--server", srv.base, "--api-key", creds[name]["apiKey"], "--strategy", strat,
               "--tick0", a.field_tick0, "--log-dir", str(out / "bots" / name)]
        arena.PROCS.append(subprocess.Popen(cmd, stdout=open(out / "bots" / f"{name}.log", "w"), stderr=subprocess.STDOUT))
    ready = {"base": srv.base, "gid": gid, "key": creds[US]["apiKey"], "team": US, "init": init,
             "houses": [{"name": n, "strategy": s} for n, s in houses], "host_time": time.time()}
    tmp = out / "ready.tmp"
    tmp.write_text(json.dumps(ready, indent=1))
    tmp.rename(out / "ready.json")
    log(f"READY {srv.base} (waiting up to {a.connect_timeout}s for every house incl. {US})")

    deadline = time.time() + a.connect_timeout
    while True:
        lobby = {t["name"]: t for t in srv.call("GET", "/admin/lobby")["teams"]}
        missing = [h[0] for h in houses if not lobby.get(h[0], {}).get("connected")]
        if not missing:
            break
        if time.time() > deadline:
            if US in missing:
                raise SystemExit(f"{US} never connected; giving up")
            log(f"field houses not connected: {missing}; starting anyway")
            break
        time.sleep(0.5)
    log(f"all connected; auction in {a.lead_s}s")
    # Card #162: the engine's lock wait in the quiet lead before the auction, as a series (every ~5 s), so a stall
    # from the lobby's connection burst is told apart from one in the auction. MAX/percentiles are the server's
    # rolling ~2 min window; count/total deltas give the mean wait inside each 5 s step.
    probe = arena.LockProbe(srv)
    pre: list[dict] = []
    t_lead = time.time()
    prev = None
    while True:
        m = pre_lock_sample(probe)
        m["t_s"] = round(time.time() - t_lead, 1)
        if prev and m.get("n") is not None and prev.get("n") is not None and m["n"] > prev["n"]:
            m["mean_step_ms"] = round(1000 * (m["total"] - prev["total"]) / (m["n"] - prev["n"]), 3)
        prev = m
        pre.append(m)
        left = a.lead_s - (time.time() - t_lead)
        if left <= 0.3:
            break
        time.sleep(min(5.0, max(0.0, left - 0.3)))
    lock_max_pre = pre[-1].get("max_ms", 0.0)  # sampled < 0.5 s before start-auction
    log(f"lock wait right before the auction: max {lock_max_pre} ms (rolling), p99 {pre[-1].get('p99_ms')} ms, "
        f"series max {[x.get('max_ms') for x in pre]}")
    probe = arena.LockProbe(srv)
    probe.sample(force=True, in_auction=False)
    srv.call("POST", f"/admin/game/{gid}/start-auction")
    t_auction = time.time()
    n_stores = len(srv.call("GET", "/game/state")["stores"])
    limit = n_stores * (a.round_s + 2) + a.ticks * a.tick_ms / 1000 * 2 + 300
    status, playing_at = None, None
    while time.time() - t_auction < limit:
        status = srv.call("GET", f"/admin/game/{gid}/status")["status"]
        if playing_at is None:
            probe.sample(force=status != "AUCTION", in_auction=status == "AUCTION")
        if status == "PLAYING" and playing_at is None:
            playing_at = time.time()
            log(f"auction over in {playing_at - t_auction:.0f}s; playing")
        if status in ("FINISHED", "CANCELLED"):
            break
        time.sleep(0.5)
    log(f"match {status} after {time.time() - t_auction:.0f}s")
    results = srv.call("GET", f"/admin/game/{gid}/results")
    lb = srv.call("GET", "/leaderboard", key=arena.SPECTATOR_KEY)
    rej = {}
    try:  # rate-limit / admission rejections the server counted (game.security.rejections)
        m = srv.call("GET", "/metrics/game.security.rejections", timeout=5)
        rej = {"total": sum(x["value"] for x in m.get("measurements", [])),
               "tags": m.get("availableTags", [])}
    except Exception as e:  # noqa: BLE001  (HTTP 404 = the meter was never created = no rejection at all)
        rej = {"total": 0} if "HTTP 404" in str(e) else {"error": str(e)[:200]}
    (out / "results.json").write_text(json.dumps({"houses": ready["houses"], "init": init, "results": results,
                                                  "leaderboard": lb, "probe": {**probe.metrics(), "srv_lock_max_before_auction_ms": lock_max_pre},
                                                  "lock_pre_auction": pre, "rejections": rej,
                                                  "auction_s": round((playing_at or time.time()) - t_auction, 1),
                                                  "t_auction": t_auction, "t_playing": playing_at,
                                                  "t_finished": time.time()}, indent=1))
    time.sleep(a.linger_s)  # let our bot see FINISHED and exit before the server goes away
    (out / "done.json").write_text(json.dumps({"status": status}))
    return 0


# ---------------------------------------------------------------- run (this machine)

def ssh(host: str, cmd: str, timeout: float = 60, check: bool = True) -> str:
    r = subprocess.run(["ssh", "-o", "ConnectTimeout=10", "-o", "BatchMode=yes", host, cmd],
                       capture_output=True, text=True, timeout=timeout)
    if check and r.returncode != 0:
        raise RuntimeError(f"ssh {cmd[:80]}: exit {r.returncode}: {r.stderr.strip()[:500]}")
    return r.stdout


def clock_offset(host: str, n: int = 40) -> dict:
    """Remote clock minus local clock (ms): one ssh session echoes the host's time.time() per line we send
    (NTP-style midpoint of the min-RTT sample; connection setup is not inside any sample)."""
    code = "import sys,time\nfor _ in sys.stdin: print(repr(time.time()), flush=True)"
    p = subprocess.Popen(["ssh", "-o", "BatchMode=yes", host, f"python3 -u -c {shlex.quote(code)}"],
                         stdin=subprocess.PIPE, stdout=subprocess.PIPE, text=True, bufsize=1)
    samples = []
    try:
        for _ in range(n):
            t0 = time.time()
            p.stdin.write("x\n")
            p.stdin.flush()
            line = p.stdout.readline()
            t1 = time.time()
            if not line:
                break
            samples.append(((float(line) - (t0 + t1) / 2) * 1000, (t1 - t0) * 1000))
            time.sleep(0.05)
    except Exception:  # noqa: BLE001
        pass
    finally:
        p.kill()
    if len(samples) < 3:
        return {}
    samples = samples[2:]  # warm-up
    best = min(samples, key=lambda x: x[1])
    return {"offset_ms": round(best[0], 1), "rtt_ms": round(best[1], 1), "n": len(samples),
            "offset_p50": round(statistics.median(x[0] for x in samples), 1)}


def ping(host: str, n: int = 20) -> dict:
    h = host.split("@")[-1]
    r = subprocess.run(["ping", "-c", str(n), "-i", "0.2", h], capture_output=True, text=True, timeout=60)
    xs = [float(x) for x in re.findall(r"time=([\d.]+) ms", r.stdout)]
    if not xs:
        return {"error": r.stdout[-200:] + r.stderr[-200:]}
    xs.sort()
    return {"n": len(xs), "sent": n, "min": xs[0], "p50": xs[len(xs) // 2], "p95": xs[int(0.95 * (len(xs) - 1))], "max": xs[-1]}


# ---------------------------------------------------------------- latency / drifting clock (card #162)

class UpstreamSocket:
    """Stand-in for the `socket` module inside rehearse.py: its Proxy dials ("127.0.0.1", port); here the server
    is on the remote host, so that one address is redirected (TCP_NODELAY: no Nagle stall on top of the delay)."""

    def __init__(self, host: str, port: int):
        self.host, self.port = host, port

    def __getattr__(self, name):
        return getattr(socket, name)

    def create_connection(self, addr, *args, **kw):
        if tuple(addr) == ("127.0.0.1", self.port):
            addr = (self.host, self.port)
        s = socket.create_connection(addr, *args, **kw)
        s.setsockopt(socket.IPPROTO_TCP, socket.TCP_NODELAY, 1)
        return s


def start_proxy(a, url: str):
    """rehearse.py's Proxy in front of our bot, upstream = the remote server: --latency adds MIN-MAX ms each way
    (every request, response and stream chunk, in order), --jitter P:MIN-MAX extra on a share P of messages
    (bursts), --clock-drift DRIFT:PERIOD_S shows the bot the organizers' host clock (Date headers, endsAtEpochMs,
    ROUND_EXPIRED once that clock reaches endsAt: rehearse.SawClock, cards #137/#149)."""
    import random
    from urllib.parse import urlparse
    import rehearse  # noqa: E402
    u = urlparse(url)
    rehearse.socket = UpstreamSocket(u.hostname, u.port)
    rng = random.Random(a.proxy_seed * 7919)
    lat, spikes, saw = (0.0, 0.0), None, None
    if a.latency:
        lo, hi = (float(x) for x in a.latency.split("-"))
        lat = (lo, hi)
        if a.jitter:
            pr, rng_ms = a.jitter.split(":")
            jlo, jhi = rng_ms.split("-")
            spikes = (float(pr), float(jlo), float(jhi))
    spec = None
    if a.clock_drift:
        d, per = (float(x) for x in a.clock_drift.split(":"))
        # step phase and base offset by seed, as rehearse.py --clock-saw does
        spec = (d, per * 1000, rng.uniform(-300, 300), time.time() * 1000 - rng.uniform(0, per * 1000))
        saw = rehearse.SawClock(*spec)
    px = rehearse.Proxy(u.port, a.proxy_seed * 31 + 5, one_way_ms=lat, spikes=spikes, saw=saw, round_ms=a.round_s * 1000)
    info = {"one_way_ms": lat, "spikes": spikes, "saw": spec, "seed": a.proxy_seed}
    log(f"proxy 127.0.0.1:{px.port} -> {u.hostname}:{u.port} {info}")
    return px, f"http://127.0.0.1:{px.port}", info


def run(a) -> int:
    out = Path(a.out or REPO / "arena-out" / f"remote-{a.tag}")
    out.mkdir(parents=True, exist_ok=True)
    host = a.host
    unit = f"spice-remote-{re.sub(r'[^a-zA-Z0-9-]', '-', a.tag)}"
    home = ssh(host, "echo $HOME").strip()
    rroot = f"{home}/{REMOTE_ROOT}"
    rout = f"{rroot}/out/{a.tag}"
    meta: dict = {"tag": a.tag, "host": host, "unit": unit, "argv": sys.argv}

    log(f"sync -> {host}:{rroot}/repo")
    ssh(host, f"mkdir -p {rroot}/repo {rroot}/out && rm -rf {rout}")
    subprocess.run(["rsync", "-az", "--delete", "--exclude", ".git", "--exclude", "__pycache__", "--exclude", "target",
                    "--exclude", "spicebot", "--exclude", "arena-out", "arena", "bot", "spicerush",
                    f"{host}:{REMOTE_ROOT}/repo/"], cwd=REPO, check=True)
    serve_args = ["--tag", a.tag, "--out", rout, "--ticks", str(a.ticks), "--tick-ms", str(a.tick_ms),
                  "--round-s", str(a.round_s), "--balance", str(a.balance), "--auction", a.auction, "--map", a.map,
                  "--field", a.field, "--seat", a.seat, "--teams", str(a.teams), "--lead-s", str(a.lead_s),
                  "--cpus", str(a.cpus), "--field-tick0", a.field_tick0, "--port", str(a.port)]
    # systemd-run --user: one unit for server + field (stop = everything dies), CPU capped for the lab worker.
    ssh(host, f"systemctl --user stop {unit} 2>/dev/null; systemctl --user reset-failed {unit} 2>/dev/null; "
              f"systemd-run --user --unit={unit} --collect -p CPUQuota={a.cpus * 100}% -p MemoryMax=6G "
              f"--working-directory={rroot}/repo python3 -u arena/remote/remote.py serve "
              + " ".join(shlex.quote(x) for x in serve_args), timeout=60)
    log(f"remote unit {unit} started; waiting for ready.json")
    bot = proxy = None
    try:
        t0 = time.time()
        ready = None
        while time.time() - t0 < 900:
            raw = ssh(host, f"cat {rout}/ready.json 2>/dev/null", check=False)
            if raw.strip():
                ready = json.loads(raw)
                break
            state = ssh(host, f"systemctl --user is-active {unit}", check=False).strip()
            if state not in ("active", "activating"):
                raise SystemExit(f"remote unit {unit} is {state}:\n" + ssh(host, f"journalctl --user -u {unit} -n 40 --no-pager", check=False))
            time.sleep(3)
        if not ready:
            raise SystemExit("remote server not ready in 15 min")
        url, key = ready["base"], ready["key"]
        log(f"server {url}, game {ready['gid']}")
        (out / "ready.json").write_text(json.dumps({k: v for k, v in ready.items() if k != "key"}, indent=1))

        exe = Path(a.bot_bin) if a.bot_bin else toolchain.build_go(REPO / "bot", "./cmd/bot", out / "spicebot")
        meta["bot_rev"] = subprocess.run(["git", "rev-parse", "HEAD"], cwd=REPO, capture_output=True, text=True).stdout.strip()
        meta["bot_dirty"] = bool(subprocess.run(["git", "status", "--porcelain", "-uno", "bot"], cwd=REPO,
                                                capture_output=True, text=True).stdout.strip())
        meta["ping_before"] = ping(host)
        meta["clock_before"] = clock_offset(host)
        meta["remote_tz_s"] = int(ssh(host, "python3 -c 'import time;print(time.localtime().tm_gmtoff)'").strip())
        log(f"ping {meta['ping_before']}  clock {meta['clock_before']}")
        chk = subprocess.run([str(exe), "--server", url, "--api-key", key, "--check"], capture_output=True, text=True, timeout=60)
        (out / "check.txt").write_text(chk.stdout + chk.stderr)
        meta["check_exit"] = chk.returncode
        log(f"--check exit {chk.returncode}: " + " | ".join(l for l in (chk.stdout + chk.stderr).splitlines()
                                                             if re.search(r"round trip|clock|CHECK|PROBLEM", l))[:400])
        bot_url = url
        if a.latency or a.clock_drift:
            proxy, bot_url, meta["proxy"] = start_proxy(a, url)
            chk = subprocess.run([str(exe), "--server", bot_url, "--api-key", key, "--check"], capture_output=True, text=True, timeout=90)
            (out / "check_proxy.txt").write_text(chk.stdout + chk.stderr)
            meta["check_proxy_exit"] = chk.returncode
            log(f"--check via proxy exit {chk.returncode}: " + " | ".join(l for l in (chk.stdout + chk.stderr).splitlines()
                                                                          if re.search(r"round trip|clock|CHECK|PROBLEM", l))[:400])

        cmd = [str(exe), "--server", bot_url, "--api-key", key, "--log-dir", str(out / "us")]
        if a.params:
            pp = Path(a.params)
            cmd += ["--params", str(pp if pp.is_absolute() else (REPO / pp))]
        for kv in a.bot_flag:
            k, _, v = kv.partition("=")
            cmd += [f"--{k}", v] if v else [f"--{k}"]
        (out / "bot.cmd").write_text(" ".join(c if c != key else "<key>" for c in cmd) + "\n")
        prefix = ["caffeinate", "-is"] if sys.platform == "darwin" and Path("/usr/bin/caffeinate").exists() else []
        bot = subprocess.Popen(prefix + cmd, stdout=open(out / "bot.out", "w"), stderr=subprocess.STDOUT)
        arena.PROCS.append(bot)
        meta["bot_started"] = time.time()
        log(f"our bot started (pid {bot.pid}); auction ~{a.lead_s}s after every house connects")

        est = 40 * (a.round_s + 1) + a.ticks * a.tick_ms / 1000 * 1.5 + a.lead_s + 600
        t0, last = time.time(), 0.0
        while time.time() - t0 < est:
            if ssh(host, f"test -f {rout}/done.json && echo y", check=False).strip() == "y":
                break
            if time.time() - last > 60:
                last = time.time()
                tail = (out / "bot.out").read_text(errors="replace").splitlines()[-1:] if (out / "bot.out").exists() else []
                log(f"waiting ({time.time() - t0:.0f}s); bot alive={bot.poll() is None}; " + (tail[0][:160] if tail else ""))
            time.sleep(5)
        try:
            meta["bot_exit"] = bot.wait(40)
        except subprocess.TimeoutExpired:
            meta["bot_exit"] = None
            log("our bot did not exit within 40 s of FINISHED")
        meta["ping_after"] = ping(host)
        meta["clock_after"] = clock_offset(host)
    finally:
        if bot and bot.poll() is None:
            bot.terminate()
        if proxy is not None:
            meta.setdefault("proxy", {})["counts"] = dict(proxy.counts)
            if proxy.saw:
                import rehearse  # noqa: E402
                (out / "saw_bids.json").write_text(json.dumps(proxy.saw_bids, indent=1))
                meta["proxy"]["saw_stats"] = rehearse.saw_stats(proxy.saw_bids)
        ssh(host, f"systemctl --user stop {unit} 2>/dev/null; true", check=False)
        subprocess.run(["rsync", "-az", "--exclude", "fieldbot", f"{host}:{rout}/", str(out / "server") + "/"])
        (out / "meta.json").write_text(json.dumps(meta, indent=1))
    left = ssh(host, f"systemctl --user is-active {unit}; pgrep -u $(id -u) -fa '[s]pice-remote/out|[f]ieldbot|[r]emote.py serve' || true", check=False)
    log(f"remote after stop: {left.strip()}")
    return analyze(out)


def stop(a) -> int:
    out = ssh(a.host, "for u in $(systemctl --user list-units --plain --no-legend 'spice-remote-*' | awk '{print $1}'); do "
                      "systemctl --user stop $u; echo stopped $u; done; pgrep -u $(id -u) -fa '[f]ieldbot|[r]emote.py serve' || true", check=False)
    print(out.strip() or "nothing running")
    return 0


# ---------------------------------------------------------------- analyze

LINE = re.compile(r"^(\d\d):(\d\d):(\d\d)\.(\d{3}) \[game=(\S*) tick=(\S*) team=(.*?) request=\S*\] (\w+)\s+(\S+) - (.*)$")


def pct(xs: list[float], p: float):
    if not xs:
        return None
    s = sorted(xs)
    return round(s[min(len(s) - 1, int(p / 100 * len(s)))], 1)


def server_log(path: Path, round_ms: int, us: str) -> dict:
    """Bids on the server clock: per round the open time (log line) and every 'bid placed' with the team."""
    opened: dict[int, int] = {}
    bids: list[dict] = []
    warn: list[str] = []
    ticks: dict[int, int] = {}
    us_first: dict[int, int] = {}  # PLAYING tick (MDC) -> our first contract request the server logged in it
    us_contracts = {"submitted": 0, "cancelled": 0}
    day = 0
    prev = -1
    for raw in path.read_text(errors="replace").splitlines():
        m = LINE.match(raw)
        if not m:
            continue
        ms = ((int(m[1]) * 60 + int(m[2])) * 60 + int(m[3])) * 1000 + int(m[4])
        if ms < prev - 3_600_000:
            day += 1
        prev = ms
        ms += day * 86_400_000
        team, level, msg = m[7], m[8], m[10]
        if (o := re.match(r"auction round (\d+) opened", msg)):
            opened[int(o[1])] = ms
        elif (b := re.match(r"bid placed: round=(\d+) amount=(\d+)", msg)):
            bids.append({"round": int(b[1]), "amount": int(b[2]), "team": team, "t": ms})
        elif (t := re.match(r"tick=(\d+) deliveredUnits=", msg)):
            ticks[int(t[1])] = ms
        elif team == us and (c := re.match(r"contract (submitted|cancelled):", msg)):
            us_contracts[c[1]] += 1
            if m[6].isdigit():
                us_first.setdefault(int(m[6]), ms)
        if level in ("WARN", "ERROR") and (team == us or "identity=" + us in msg or "429" in msg):
            warn.append(raw[:300])
    for b in bids:
        o = opened.get(b["round"])
        b["lead_ms"] = None if o is None else o + round_ms - b["t"]
    last = {}
    for b in bids:  # the round's final (winning) bid in acceptance order
        last[b["round"]] = b
    ours = [b for b in bids if b["team"] == us]
    snipes = [b["lead_ms"] for b in ours if b["lead_ms"] is not None and b["lead_ms"] < 1500]
    field_snipes = [b["lead_ms"] for b in bids if b["team"] != us and b["lead_ms"] is not None and b["lead_ms"] < 1500]
    gaps = [ticks[k + 1] - ticks[k] for k in sorted(ticks) if k + 1 in ticks]
    react = [us_first[k] - ticks[k] for k in sorted(us_first) if k in ticks and us_first[k] >= ticks[k]]
    acted = set(us_first)
    return {"rounds": len(opened), "bids_all": len(bids), "bids_us": len(ours),
            "us_rounds_bid": len({b["round"] for b in ours}),
            "us_won_last_bid": sum(1 for r, b in last.items() if b["team"] == us),
            "us_lead_snipe_ms": {"n": len(snipes), "min": pct(snipes, 0), "p5": pct(snipes, 5), "p50": pct(snipes, 50), "p95": pct(snipes, 95)},
            "field_lead_snipe_ms": {"n": len(field_snipes), "min": pct(field_snipes, 0), "p50": pct(field_snipes, 50)},
            "us_late": sum(1 for b in ours if b["lead_ms"] is not None and b["lead_ms"] <= 0),
            "us_contracts": us_contracts,
            "us_tick_to_first_request_ms": {"n": len(react), "p50": pct(react, 50), "p95": pct(react, 95),
                                            "max": max(react, default=None), "note": "engine tick line -> our first contract request landing, server clock"},
            "us_ticks_without_request": [k for k in sorted(ticks) if k not in acted][:60],
            "tick_gap_ms": {"n": len(gaps), "p50": pct(gaps, 50), "p99": pct(gaps, 99), "max": max(gaps) if gaps else None},
            "warn_lines": warn[:40], "warn_count": len(warn), "_bids_us": ours, "_ticks": ticks}


def analyze(out: Path) -> int:
    out = Path(out)
    meta = json.loads((out / "meta.json").read_text()) if (out / "meta.json").exists() else {}
    srvdir = out / "server"
    res = json.loads((srvdir / "results.json").read_text()) if (srvdir / "results.json").exists() else None
    summary: dict = {"tag": meta.get("tag"), "bot_rev": meta.get("bot_rev"), "bot_dirty": meta.get("bot_dirty"),
                     "bot_exit": meta.get("bot_exit"), "ping_before": meta.get("ping_before"),
                     "ping_after": meta.get("ping_after"), "clock_before": meta.get("clock_before"),
                     "clock_after": meta.get("clock_after"), "check_exit": meta.get("check_exit")}
    round_ms = (res or {}).get("init", {}).get("auctionRoundDurationSeconds", 10) * 1000
    sl_ticks = None
    if (srvdir / "server.log").exists():
        sl = server_log(srvdir / "server.log", round_ms, US)
        summary["server"] = {k: v for k, v in sl.items() if not k.startswith("_")}
        sl_ticks = sl["_ticks"]
        (out / "server_bids_us.json").write_text(json.dumps(sl["_bids_us"], indent=1))
    if res:
        st = res["results"]["standings"]
        cls = {e["teamName"]: e.get("classificationStatus") for e in res.get("leaderboard", [])}
        me = next((s for s in st if s["teamName"] == US), {})
        field = [s["finalScore"] for s in st if s["teamName"] != US]
        summary["result"] = {"rank": me.get("rank"), "score": me.get("finalScore"), "stores": me.get("ownedStores"),
                             "classification": cls.get(US), "field_best": max(field) if field else None,
                             "field_mean": round(sum(field) / len(field)) if field else None, "houses": len(st),
                             "auction_s": res.get("auction_s")}
        summary["server_probe"] = res.get("probe")
        summary["lock_pre_auction"] = res.get("lock_pre_auction")
        summary["rejections"] = res.get("rejections")
        print(f"\n{'rank':>4} {'house':<28} {'score':>9} {'stores':>6}")
        for s in st:
            print(f"{s['rank']:>4} {s['teamName']:<28} {s['finalScore']:>9} {s['ownedStores']:>6}  {cls.get(s['teamName']) or ''}")
    us_logs = sorted((out / "us").glob("*.jsonl")) if (out / "us").exists() else []
    if us_logs:
        import auctionstats  # noqa: E402
        import botlog  # noqa: E402
        for f in us_logs:
            print(botlog.summarize(f))
        print("\nour bot's view of the auction (auctionstats --live):")
        auctionstats.live_stats(out / "us", US)
        bids = []
        for f in us_logs:
            bids += auctionstats.read_live_log(f)["bids"]
        if bids:
            summary["bot_bids"] = auctionstats.bid_summary(bids)
        ticks_epoch, off = None, None
        if sl_ticks and res and res.get("t_auction"):
            tz = meta.get("remote_tz_s", -time.timezone if not time.localtime(res["t_auction"]).tm_isdst else -time.altzone)
            midnight = ((int(res["t_auction"]) + tz) // 86400) * 86400 - tz
            ticks_epoch = {k: midnight * 1000 + v for k, v in sl_ticks.items()}
            offs = [c["offset_ms"] for c in (meta.get("clock_before"), meta.get("clock_after")) if c and "offset_ms" in c]
            off = sum(offs) / len(offs) if offs else None
        summary["bot_log"] = bot_log_stats(us_logs, ticks_epoch, off)
    bo = out / "bot.out"
    if bo.exists():
        txt = bo.read_text(errors="replace")
        summary["bot_out"] = {k: len(re.findall(p, txt, re.I)) for k, p in
                              {"429": r"\b429\b", "reconnect": r"reconnect|stream (closed|lost|dropped)", "error": r"level=ERROR|\bERROR\b",
                               "warn": r"level=WARN|\bWARN\b", "expired": "ROUND_EXPIRED", "too_low": "BID_TOO_LOW"}.items()}
    if meta.get("proxy"):
        summary["proxy"] = meta["proxy"]
    sb = out / "server_bids_us.json"
    if sb.exists():  # card #162: every bid of ours as the server logged it (lead = deadline - landing, server clock)
        summary["us_bids_server"] = [{"round": b["round"], "amount": b["amount"], "lead_ms": b["lead_ms"]}
                                     for b in json.loads(sb.read_text())]
    if (out / "saw_bids.json").exists():  # the emulated host clock's verdict on each bid (proxy-side)
        summary["us_bids_host_clock"] = [{"round": b["round"], "margin": b["margin"], "real_margin": b["real_margin"],
                                          "refused": b.get("refused"), "code": b.get("code")}
                                         for b in json.loads((out / "saw_bids.json").read_text())]
    (out / "summary.json").write_text(json.dumps(summary, indent=1, default=str))
    print("\nSUMMARY " + json.dumps(summary, indent=1, default=str))
    return 0


def bot_log_stats(files: list[Path], server_ticks: dict[int, int] | None = None, offset_ms: float | None = None) -> dict:
    """Our bot's own event log: kinds, refusals by code, the clock model's lines, and per PLAYING tick
    (a) delivery: tick event received here (local clock + offset = host clock) minus the engine's tick log line,
    (b) reaction: first action answer after the tick event (local clock), (c) ticks never seen as an event."""
    import collections
    kinds, codes, clock = collections.Counter(), collections.Counter(), []
    tick_recv: dict[int, int] = {}
    first_act: dict[int, int] = {}
    cur = None
    for f in files:
        for line in f.read_text(errors="replace").splitlines():
            try:
                r = json.loads(line)
            except ValueError:
                continue
            k = f"{r.get('kind')}/{r.get('name')}"
            kinds[k] += 1
            d = r.get("data") if isinstance(r.get("data"), dict) else {}
            if r.get("kind") == "action" and not d.get("OK", True):
                codes[f"{r.get('name')}:{d.get('Code') or d.get('Status')}"] += 1
            if k == "driver/clock-open":
                clock.append(d)
            if k == "event/tick" and d.get("phase") == "PLAYING" and isinstance(d.get("tick"), int):
                cur = d["tick"]
                tick_recv.setdefault(cur, r["t"])
            elif r.get("kind") == "action" and r.get("name") != "bid" and cur is not None and cur not in first_act:
                first_act[cur] = r["t"] - tick_recv[cur]
    out = {"kinds": dict(kinds.most_common(40)), "refused": dict(codes), "clock_lines": len(clock)}
    if clock:
        offs = [c.get("offset") for c in clock if isinstance(c.get("offset"), (int, float))]
        clamps = [c.get("clamp") for c in clock if isinstance(c.get("clamp"), (int, float))]
        out["clock"] = {"offset_first": offs[0] if offs else None, "offset_last": offs[-1] if offs else None,
                        "offset_min": min(offs, default=None), "offset_max": max(offs, default=None),
                        "clamp_p50": pct([abs(x) for x in clamps], 50), "clamp_max": max((abs(x) for x in clamps), default=None),
                        "unc_last": clock[-1].get("unc"), "rtt_last": clock[-1].get("rtt"),
                        "drift_model_on": sum(1 for c in clock if c.get("model") == 1), "last": clock[-1]}
    if tick_recv:
        ts = sorted(tick_recv)
        missed = [t for t in range(ts[0], ts[-1] + 1) if t not in tick_recv]
        out["ticks"] = {"seen": len(ts), "first": ts[0], "last": ts[-1], "missed": missed[:50], "missed_n": len(missed)}
        re_ = list(first_act.values())
        out["reaction_ms"] = {"n": len(re_), "p50": pct(re_, 50), "p95": pct(re_, 95), "max": max(re_, default=None)}
        if server_ticks and offset_ms is not None:
            dl = [tick_recv[t] + offset_ms - server_ticks[t] for t in ts if t in server_ticks]
            out["delivery_ms"] = {"n": len(dl), "p50": pct(dl, 50), "p95": pct(dl, 95), "max": round(max(dl), 1) if dl else None,
                                  "note": "bot receive (local + ssh-measured offset) - engine tick log line (host clock)"}
    return out


# ---------------------------------------------------------------- CLI

def main() -> int:
    ap = argparse.ArgumentParser(description=__doc__, formatter_class=argparse.RawDescriptionHelpFormatter)
    sub = ap.add_subparsers(dest="cmd", required=True)

    def match_args(p):
        p.add_argument("--tag", default="smoke", help="run name (remote unit, out dirs)")
        p.add_argument("--ticks", type=int, default=500)
        p.add_argument("--tick-ms", type=int, default=2000)
        p.add_argument("--round-s", type=int, default=10)
        p.add_argument("--balance", type=int, default=100000)
        p.add_argument("--auction", default="SEQUENTIAL", choices=["SEQUENTIAL", "ZONE_PARALLEL"])
        p.add_argument("--map", default=DEFAULT_MAP, help="map ZIP (repo-relative; its .config.json settings are used)")
        p.add_argument("--field", default="s40:g12", help="s40:<game> (bot/maps/trialrooms.go) or zoo:<a>,<b>,...")
        p.add_argument("--seat", default="Diana 2", help="the real seat our bot takes in an s40 lineup")
        p.add_argument("--teams", type=int, default=20)
        p.add_argument("--lead-s", type=int, default=75, help="seconds between every house connected and the auction")
        p.add_argument("--cpus", type=int, default=4, help="CPU cap of server + field on the remote host")
        p.add_argument("--field-tick0", default="classic", choices=["classic", "fast"])
        p.add_argument("--port", type=int, default=0, help="server port on the remote host (0 = free)")

    s = sub.add_parser("serve", help="(remote host) server + field; waits for our bot, plays one match")
    match_args(s)
    s.add_argument("--out", required=True)
    s.add_argument("--bind", default="", help="address to bind (default: tailscale ip -4)")
    s.add_argument("--connect-timeout", type=int, default=900)
    s.add_argument("--linger-s", type=int, default=20)

    r = sub.add_parser("run", help="(this machine) start serve on the host, play our bot here, analyze")
    match_args(r)
    r.add_argument("--host", default=DEFAULT_HOST)
    r.add_argument("--params", default="bot/params/default.json", help="our bot's --params ('' = none)")
    r.add_argument("--bot-bin", default="", help="prebuilt bot binary (default: build bot/ of this tree)")
    r.add_argument("--bot-flag", action="append", default=[], metavar="NAME=VALUE", help="extra flag for our bot")
    r.add_argument("--out", default="")
    r.add_argument("--latency", default="", metavar="MIN-MAX",
                   help="proxy in front of our bot adding MIN..MAX ms each way, e.g. 25-75 (rehearse.py's Proxy)")
    r.add_argument("--jitter", default="0.02:150-400", metavar="P:MIN-MAX",
                   help="with --latency: bursts, a share P of messages gets MIN..MAX ms more ('' = none)")
    r.add_argument("--clock-drift", default="", metavar="DRIFT:PERIOD_S",
                   help="show our bot the organizers' host clock: gains DRIFT, stepped back every PERIOD_S "
                        "(measured: 0.045:31 = +4.5 %%, ~1.4 s step every ~31 s; cards #137/#149)")
    r.add_argument("--proxy-seed", type=int, default=1, help="seed of the proxy's delays and the clock's phase/base")

    z = sub.add_parser("analyze", help="re-read a finished run dir")
    z.add_argument("dir")
    k = sub.add_parser("stop", help="stop every spice-remote unit on the host")
    k.add_argument("--host", default=DEFAULT_HOST)

    a = ap.parse_args()
    if a.cmd == "serve":
        return serve(a)
    if a.cmd == "run":
        return run(a)
    if a.cmd == "analyze":
        return analyze(Path(a.dir))
    return stop(a)


if __name__ == "__main__":
    sys.exit(main())
