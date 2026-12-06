"""Sunday rehearsal: our bot at the real server speed, with the faults a real round can throw at it.

    python3 arena/rehearse.py --seed 1                  ~10 min: three matches at once, same seed
    lab submit <card> --run sim --cmd "python3 arena/rehearse.py --seed {seed}" --grid seed=1..3 --cpus 6 --mem 6G --time 30m

Three matches run side by side on three servers with the same seed, map and field: "faults", "calm" and "calm-b"
(the second undisturbed one measures how far two identical real matches drift apart). 20 houses:
ours (spice) + 19 of our binary running zoo strategies (--opponents), on a 40-store map (--map, like the finals),
2,000 ms ticks, 10 s auction rounds, SEQUENTIAL, 40 PLAYING ticks (--ticks; our bot is not told the length).
In both matches our bot talks to the server through a proxy that adds 25-75 ms each way (50-150 ms round trip,
jittered). In "faults" the rehearsal also
  1. kills our bot (SIGKILL) during the auction (15-50 % into it, by seed) and restarts it 2 s later,
  2. kills it again during PLAYING (tick 15 %),
  3. force-closes its SSE stream (the proxy cuts the socket; tick 30 %),
  4. opens a second stream with our key (the server replaces our stream with it; tick 45 %),
  5. answers 30 % of its REST requests with HTTP 429 (Retry-After: 1) for 8 s (tick 60 %).
The engine is the vendored one; the arena build only lowers its minimum tick (unused here).

Checks (the faults match; the calm match is the reference):
  owns_stores     we own at least one store at the end
  priced_stock    never a REST poll where one of our stores has stock and no price
  priced_first    every store we supply is priced (> 0) before its first delivery, never set to 0 (from the log:
                  the engine delivers and sells in the same tick, so a poll alone cannot see a free tick)
  no_blind_queue  no contract left QUEUED after the bot saw it queued and had a tick call, without a cancel
                  attempt (a refused cancel, e.g. 429, counts as an attempt; a dead or blind bot has no call)
  clean_exit      our bot exits with status 0 within 30 s of FINISHED
  recovered       after every fault the bot acts again (seconds to its next strategy call are printed)
  score_gap       faults >= mean(calm, calm-b) x (1 - max(--gap-tol 3 %, |calm - calm-b| / mean)): only a loss
                  counts, and timing alone moves an identical match by tens of % in 40 ticks. WARN, not FAIL,
                  unless --strict-score: it measures what a restart costs the strategy, not the operations
  room_for_tune   arena/roundlog.py turns the faults log into room.json and a tiny `tune --room` run accepts it
Metrics: rehearsal_pass (1 = every check passed), score_gap, net_worth (faults), net_worth_calm, rank, rank_calm,
recover_* (seconds), roundlog_s / tune_*_s (between-rounds timings). Files: $LAB_OUTPUT_DIR/{faults,calm}/...
--dump-log prints our faults-match log and results.json into the run's log (gzip+base64, LOGB64/RESB64 lines).
"""
from __future__ import annotations

import argparse
import atexit
import base64
import collections
import email.utils
import gzip
import json
import os
import queue
import random
import shlex
import shutil
import signal
import socket
import subprocess
import sys
import threading
import time
import urllib.request
from pathlib import Path

sys.path.insert(0, str(Path(__file__).resolve().parent))
import arena  # noqa: E402  (server start, team setup, zoo field; registers the process cleanup)
import botlog  # noqa: E402
import toolchain  # noqa: E402

REPO = toolchain.REPO
DEFAULT_ZOO = "zoo:vanilla-opus-v2,vanilla-gemini-v2,vanilla-opus,whale,sniper,filler,halfres,baseline"
FAULTS = ["kill-auction", "kill-playing", "drop-sse", "second-stream", "http-429"]
DEFAULT_MAP = "bot/maps/suite/finals40-01.zip"  # 40 stores, like the finals (organizers, 2026-12-04)


def log(msg: str) -> None:
    print(f"[rehearse {time.strftime('%H:%M:%S')}] {msg}", flush=True)


# ---------------------------------------------------------------- the proxy

class SawClock:
    """Card #137: the scrimmage host's clock, as our bot saw it: it gains `drift` (0.045 = 4.5 %) on true time
    and is stepped back to `base` every `period_ms` (step = drift x period: 1.35 s for 4.5 % and 30 s).
    H(E) = E + sigma(E), sigma(E) = base + drift x ((E - e0) mod period), E = this machine's clock (the engine's).

    The engine on that host stamped a round opened at true time E_open with endsAt = H(E_open) + round, and the
    round was over for a bid arriving at E once H had reached that endsAt (ROUND_EXPIRED). Here the real engine
    runs on true time, so the proxy shows endsAt = H(E_open) + round in the SSE events and answers a bid itself with
    ROUND_EXPIRED once H reached it. Bounded by the real engine: when H reaches endsAt after the real deadline (a
    step back inside the round) the real engine refuses first: those bids are counted apart (host_ok_refused)."""

    def __init__(self, drift: float, period_ms: float, base_ms: float, e0_ms: float):
        self.drift, self.period, self.base, self.e0 = drift, period_ms, base_ms, e0_ms

    def sigma(self, e: float) -> float:
        return self.base + self.drift * ((e - self.e0) % self.period)

    def h(self, e: float) -> float:
        return e + self.sigma(e)

    def ends_shown(self, ends_real: int, round_ms: int) -> int:
        start = ends_real - round_ms
        return int(round(self.h(start))) + round_ms

    def h_max(self, a: float, b: float) -> float:
        """The highest H on [a, b]: at b or just before a step back inside it (H only rises between steps)."""
        best = self.h(b)
        k = (a - self.e0) // self.period + 1  # the first step after a
        while self.e0 + k * self.period <= b:
            best = max(best, self.h(self.e0 + k * self.period - 1e-3))
            k += 1
        return best


class SseRewriter:
    """Card #137: the stream response, rewritten as it arrives: its Date header and the events' endsAtEpochMs on
    the host clock. Chunked bodies are decoded and re-chunked (one chunk per batch of whole lines), so an event
    split across chunks or reads is rewritten whole."""

    def __init__(self, proxy: "Proxy"):
        self.px = proxy
        self.buf = bytearray()  # raw bytes not consumed yet
        self.text = bytearray()  # decoded body bytes not emitted yet (an incomplete line)
        self.head_done, self.chunked, self.left, self.done, self.ended = False, False, 0, False, False

    def feed(self, data: bytes) -> bytes:
        if self.ended:
            return b""
        self.buf += data
        out = bytearray()
        if not self.head_done:
            if b"\r\n\r\n" not in self.buf:
                return b""
            i = self.buf.index(b"\r\n\r\n") + 4
            head = bytes(self.buf[:i])
            del self.buf[:i]
            self.head_done = True
            self.chunked = b"chunked" in head.lower()
            out += self.px.redate(head)
        if not self.chunked:
            self.text += self.buf
            self.buf.clear()
        while self.chunked and not self.done:
            if self.left == 0:
                j = self.buf.find(b"\r\n")
                if j < 0:
                    break
                size = int(bytes(self.buf[:j]).split(b";")[0].strip() or b"0", 16)
                del self.buf[:j + 2]
                if size == 0:
                    self.done = True
                    break
                self.left = size + 2  # the data and its CRLF
            take = min(self.left, len(self.buf))
            if take == 0:
                break
            piece = bytes(self.buf[:take])
            del self.buf[:take]
            keep = max(0, take - max(0, take - (self.left - 2)))  # drop the trailing CRLF of the chunk
            self.text += piece[:keep]
            self.left -= take
        cut = self.text.rfind(b"\n") + 1
        if self.done:
            cut = len(self.text)
        if cut:
            body = self.px.rewrite_sse(bytes(self.text[:cut]))
            del self.text[:cut]
            out += (b"%x\r\n" % len(body) + body + b"\r\n") if self.chunked else body
        if self.done:
            out += b"0\r\n\r\n"
            self.ended = True
        return bytes(out)


class Proxy:
    """HTTP/1.1 proxy for one bot: delays every request and response (and every SSE chunk, in order), can cut
    the SSE streams, and can answer a share of REST requests with 429."""

    def __init__(self, upstream_port: int, seed: int, one_way_ms=(25, 75), spikes=None, saw=None, round_ms=10_000):
        self.up = upstream_port
        self.saw: SawClock | None = saw
        self.round_ms = round_ms
        self.ends: dict[int, int] = {}  # roundId -> the real engine's endsAt (from the SSE events)
        self.saw_bids: list[dict] = []  # per bid: round, margin on the host clock, who refused it
        self.rng = random.Random(seed)
        self.lat = one_way_ms
        self.spikes = spikes  # (probability, min ms, max ms): a share of messages gets this much extra delay
        self.p429 = 0.0
        self.streams: list[tuple[socket.socket, socket.socket]] = []
        self.counts = collections.Counter()
        self.lock = threading.Lock()
        self.ls = socket.socket()
        self.ls.setsockopt(socket.SOL_SOCKET, socket.SO_REUSEADDR, 1)
        self.ls.bind(("127.0.0.1", 0))
        self.ls.listen(64)
        self.port = self.ls.getsockname()[1]
        threading.Thread(target=self._accept, daemon=True).start()

    def delay(self) -> float:
        with self.lock:
            d = self.rng.uniform(*self.lat)
            if self.spikes and self.rng.random() < self.spikes[0]:
                d += self.rng.uniform(self.spikes[1], self.spikes[2])
                self.counts["spikes"] += 1
            return d / 1000

    def now_date(self) -> bytes:
        t = time.time()
        if self.saw:
            t = self.saw.h(t * 1000) / 1000
        return email.utils.formatdate(t, usegmt=True).encode()

    def redate(self, resp: bytes) -> bytes:
        """The Date header of a response, on the host clock (card #137)."""
        if not self.saw:
            return resp
        i = resp.find(b"\r\n\r\n")
        head = resp[:i]
        j = head.lower().find(b"\r\ndate:")
        if j < 0:
            return resp
        k = head.find(b"\r\n", j + 2)
        k = len(head) if k < 0 else k
        return head[:j] + b"\r\nDate: " + self.now_date() + head[k:] + resp[i:]

    def rewrite_sse(self, data: bytes) -> bytes:
        """endsAtEpochMs in whole lines of the stream's (de-chunked) events, on the host clock."""
        out, pos = bytearray(), 0
        for m in ENDS_RE.finditer(data):
            real = int(m.group(1))
            line_start = data.rfind(b"\n", 0, m.start()) + 1
            line_end = data.find(b"\n", m.end())
            rid = RID_RE.search(data, line_start, line_end if line_end >= 0 else len(data))
            if rid:
                with self.lock:
                    self.ends[int(rid.group(1))] = real
            out += data[pos:m.start(1)] + str(self.saw.ends_shown(real, self.round_ms)).encode()
            pos = m.end(1)
        out += data[pos:]
        return bytes(out)

    def saw_bid(self, body: bytes) -> dict | None:
        """Card #137: a bid arriving now (it was just delayed): its margin on the host clock, and whether the host
        would already have closed the round (then the proxy answers ROUND_EXPIRED itself)."""
        try:
            rid = int(json.loads(body or b"{}").get("roundId"))
        except (ValueError, TypeError, AttributeError):
            return None
        with self.lock:
            real = self.ends.get(rid)
        if real is None:
            return None
        e = time.time() * 1000
        shown = self.saw.ends_shown(real, self.round_ms)
        hmax = self.saw.h_max(real - self.round_ms, e)
        rec = {"round": rid, "t": int(e), "margin": round(shown - hmax), "margin_now": round(shown - self.saw.h(e)),
               "real_margin": round(real - e), "host_expired": hmax >= shown}
        with self.lock:
            self.saw_bids.append(rec)
        return rec

    def roll429(self) -> bool:
        with self.lock:
            return self.p429 > 0 and self.rng.random() < self.p429

    def drop_streams(self) -> int:
        with self.lock:
            live, self.streams = self.streams, []
        for pair in live:
            for s in pair:
                try:
                    s.shutdown(socket.SHUT_RDWR)
                except OSError:
                    pass
                s.close()
        return len(live)

    def _accept(self) -> None:
        while True:
            try:
                c, _ = self.ls.accept()
            except OSError:
                return
            threading.Thread(target=self._client, args=(c,), daemon=True).start()

    def _client(self, c: socket.socket) -> None:
        u = None
        cbuf, ubuf = bytearray(), bytearray()
        try:
            while True:
                head = read_head(c, cbuf)
                if head is None:
                    return
                line, hdrs = parse_head(head)
                body = read_exact(c, cbuf, int(hdrs.get("content-length", "0") or 0))
                path = line.split(" ")[1] if " " in line else ""
                if path.startswith("/stream"):
                    self._stream(c, head + body)
                    return
                time.sleep(self.delay())
                if self.roll429():
                    self.counts["429"] += 1
                    msg = b'{"code":"REQUEST_LIMIT","error":"Too many requests; retry shortly"}'
                    c.sendall(b"HTTP/1.1 429 \r\nContent-Type: application/json\r\nRetry-After: 1\r\nX-Limit-Budget: requests\r\n"
                              b"Date: " + self.now_date() + b"\r\n"
                              b"Content-Length: " + str(len(msg)).encode() + b"\r\n\r\n" + msg)
                    continue
                bid = self.saw_bid(body) if self.saw and line.startswith("POST /auction/bid") else None
                if bid and bid["host_expired"]:  # the host's clock had reached endsAt: its engine refuses
                    self.counts["saw_expired"] += 1
                    bid["refused"] = "proxy"
                    msg = b'{"code":"ROUND_EXPIRED","error":"Auction round has expired"}'
                    time.sleep(self.delay())
                    c.sendall(b"HTTP/1.1 409 \r\nContent-Type: application/json\r\nDate: " + self.now_date() + b"\r\n"
                              b"Content-Length: " + str(len(msg)).encode() + b"\r\n\r\n" + msg)
                    continue
                if u is None:
                    u = socket.create_connection(("127.0.0.1", self.up))
                u.sendall(head + body)
                resp, closing = read_response(u, ubuf, line.startswith("HEAD "))
                self.counts["requests"] += 1
                if bid is not None:
                    status = resp[9:12]
                    bid["status"] = status.decode("latin-1")
                    if status != b"200":
                        bid["refused"] = "engine"
                        bid["code"] = (ERR_RE.search(resp) or [None, b"?"])[1].decode("latin-1")
                resp = self.redate(resp)
                time.sleep(self.delay())
                c.sendall(resp)
                if closing:
                    return
        except (OSError, ValueError):
            pass
        finally:
            for s in (c, u):
                if s is not None:
                    try:
                        s.close()
                    except OSError:
                        pass

    def _stream(self, c: socket.socket, request: bytes) -> None:
        time.sleep(self.delay())
        u = socket.create_connection(("127.0.0.1", self.up))
        with self.lock:
            self.streams.append((c, u))
        self.counts["streams"] += 1
        u.sendall(request)
        q: queue.Queue = queue.Queue()

        def reader() -> None:
            sse = SseRewriter(self) if self.saw else None
            try:
                while True:
                    data = u.recv(65536)
                    if not data:
                        break
                    if sse:  # card #137: endsAt and Date on the host clock
                        data = sse.feed(data)
                        if not data:
                            continue
                    q.put((time.time() + self.delay(), data))
            except OSError:
                pass
            q.put((time.time(), None))

        def client_eof() -> None:  # the bot hung up: close the upstream side too
            try:
                while c.recv(4096):
                    pass
            except OSError:
                pass
            try:
                u.shutdown(socket.SHUT_RDWR)
            except OSError:
                pass

        threading.Thread(target=reader, daemon=True).start()
        threading.Thread(target=client_eof, daemon=True).start()
        last = 0.0
        try:
            while True:
                at, data = q.get()
                at = max(at, last)  # keep the order: a later chunk never overtakes an earlier one
                last = at
                if at > time.time():
                    time.sleep(at - time.time())
                if data is None:
                    break
                c.sendall(data)
        except OSError:
            pass
        finally:
            with self.lock:
                self.streams = [p for p in self.streams if p[0] is not c]
            for s in (c, u):
                try:
                    s.close()
                except OSError:
                    pass


ENDS_RE = __import__("re").compile(rb'"endsAtEpochMs"\s*:\s*(\d+)')
RID_RE = __import__("re").compile(rb'"roundId"\s*:\s*(\d+)')
ERR_RE = __import__("re").compile(rb'"code"\s*:\s*"([A-Z_]+)"')


def saw_stats(bids: list[dict], zone_ms: int = 2000) -> dict:
    """Card #137: our bids on the emulated host clock. zone = bids aimed at the deadline (margin < zone_ms)."""
    zone = sorted(b["margin"] for b in bids if b["margin"] < zone_ms)
    q = lambda f: zone[min(len(zone) - 1, int(f * len(zone)))] if zone else 0  # noqa: E731
    return {"bids": len(bids), "zone": len(zone), "host_late": sum(1 for b in bids if b["host_expired"]),
            "host_ok_refused": sum(1 for b in bids if not b["host_expired"] and b.get("refused") == "engine"
                                   and b.get("code") in ("ROUND_EXPIRED", "ROUND_CLOSED", "NO_OPEN_ROUND")),
            "p10": q(0.1), "p50": q(0.5), "p90": q(0.9), "min": zone[0] if zone else 0}


def read_head(s: socket.socket, buf: bytearray) -> bytes | None:
    while b"\r\n\r\n" not in buf:
        data = s.recv(65536)
        if not data:
            return None
        buf += data
    i = buf.index(b"\r\n\r\n") + 4
    head = bytes(buf[:i])
    del buf[:i]
    return head


def read_exact(s: socket.socket, buf: bytearray, n: int) -> bytes:
    while len(buf) < n:
        data = s.recv(65536)
        if not data:
            raise ValueError("connection closed mid-body")
        buf += data
    out = bytes(buf[:n])
    del buf[:n]
    return out


def read_line(s: socket.socket, buf: bytearray) -> bytes:
    while b"\r\n" not in buf:
        data = s.recv(65536)
        if not data:
            raise ValueError("connection closed mid-chunk")
        buf += data
    i = buf.index(b"\r\n") + 2
    line = bytes(buf[:i])
    del buf[:i]
    return line


def parse_head(head: bytes) -> tuple[str, dict]:
    lines = head.decode("latin-1").split("\r\n")
    hdrs = {}
    for ln in lines[1:]:
        if ":" in ln:
            k, v = ln.split(":", 1)
            hdrs[k.strip().lower()] = v.strip()
    return lines[0], hdrs


def read_response(u: socket.socket, buf: bytearray, head_only: bool) -> tuple[bytes, bool]:
    """One whole response (head + body, as received) and whether the server closes the connection after it."""
    head = read_head(u, buf)
    if head is None:
        raise ValueError("upstream closed")
    line, hdrs = parse_head(head)
    status = int(line.split(" ")[1])
    closing = hdrs.get("connection", "").lower() == "close"
    if head_only or status in (204, 304) or 100 <= status < 200:
        return head, closing
    if "chunked" in hdrs.get("transfer-encoding", "").lower():
        out = bytearray(head)
        while True:
            size_line = read_line(u, buf)
            out += size_line
            size = int(size_line.split(b";")[0].strip(), 16)
            if size == 0:
                while True:  # trailers, then the empty line
                    t = read_line(u, buf)
                    out += t
                    if t == b"\r\n":
                        return bytes(out), closing
            out += read_exact(u, buf, size + 2)
    if "content-length" in hdrs:
        return head + read_exact(u, buf, int(hdrs["content-length"])), closing
    rest = bytearray(buf)
    buf.clear()
    while True:
        data = u.recv(65536)
        if not data:
            return head + bytes(rest), True
        rest += data


# ---------------------------------------------------------------- one match

class Match:
    def __init__(self, label: str, a, out: Path, faults: bool, our_bot: Path):
        self.label, self.a, self.out, self.faults, self.our_bot = label, a, out, faults, our_bot
        self.events: list[dict] = []  # faults injected: {name, t (epoch ms), tick, ...}
        self.violations: list[str] = []
        self.polls = 0
        self.finished_at = None
        self.exit_code = None
        self.error = None
        self.results = None
        self.us = "us-1"
        self.us_bot = None  # our bot's binary when it differs from the field's (--bot-ref)
        self.n_matches = 1

    def note(self, name: str, **kw) -> None:
        ev = {"name": name, "t": int(time.time() * 1000), **kw}
        self.events.append(ev)
        log(f"{self.label}: {name} {kw if kw else ''}")

    # setup: server, teams, game, bots
    def setup(self, field: list[tuple[str, list[str]]], houses_order: list[int]) -> None:
        a, out = self.a, self.out
        (out / "bots").mkdir(parents=True, exist_ok=True)
        self.srv = arena.start_server(out, max(1, int(os.environ.get("LAB_CPUS", "6")) // self.n_matches))
        houses = [(self.us, "us", list(a.bot_flag_list))] + [(f"{k}-{i + 1}", k, f) for i, (k, f) in enumerate(field)]
        houses = [houses[i] for i in houses_order]
        self.houses = houses
        self.creds = {c["name"]: c for c in self.srv.call("POST", "/admin/teams/named-bulk", {"names": [h[0] for h in houses]})}
        self.key = self.creds[self.us]["apiKey"]
        game = self.srv.call("POST", "/admin/game/init", {
            "name": f"rehearsal {self.label} seed {a.seed}", "tickIntervalMs": a.tick_ms, "playingTicks": a.ticks,
            "auctionRoundDurationSeconds": a.round_s, "startingBalance": a.balance,
            "participatingTeamIds": [self.creds[h[0]]["id"] for h in houses], "auctionStrategy": a.auction,
            "mapId": arena.upload_map(self.srv, REPO / a.map) if a.map else None})
        self.gid = game["gameId"]
        self.srv.call("POST", f"/admin/game/{self.gid}/publish")
        saw = SawClock(*a.saw_spec) if a.saw_spec else None  # card #137: the same host clock in every match
        self.proxy = Proxy(int(self.srv.base.rsplit(":", 1)[1]), a.seed * 31 + {"faults": 7, "calm": 3}.get(self.label, 5),
                           spikes=a.spike_spec, saw=saw, round_ms=a.round_s * 1000)
        self.procs: dict[str, subprocess.Popen] = {}
        for name, kind, flags in houses:
            if kind == "us":
                self.us_cmd = [str(self.us_bot or self.our_bot), "--server", f"http://127.0.0.1:{self.proxy.port}", "--api-key", self.key,
                               "--log-dir", str(out / "bots" / name), *flags]
                self.start_us()
            else:
                cmd = [str(self.our_bot), "--server", self.srv.base, "--api-key", self.creds[name]["apiKey"],
                       "--log-dir", "", *flags]
                p = subprocess.Popen(cmd, stdout=open(out / "bots" / f"{name}.log", "w"), stderr=subprocess.STDOUT)
                arena.PROCS.append(p)
                self.procs[name] = p

    def start_us(self) -> None:
        p = subprocess.Popen(self.us_cmd, stdout=open(self.out / "bots" / f"{self.us}.log", "a"), stderr=subprocess.STDOUT)
        arena.PROCS.append(p)
        self.procs[self.us] = p

    def kill_us(self, down_s: float) -> None:
        p = self.procs[self.us]
        p.send_signal(signal.SIGKILL)
        p.wait()
        time.sleep(down_s)
        self.start_us()

    def wait_connected(self, timeout=90) -> None:
        deadline = time.time() + timeout
        while time.time() < deadline:
            lobby = {t["name"]: t for t in self.srv.call("GET", "/admin/lobby")["teams"]}
            if all(lobby.get(h[0], {}).get("connected") for h in self.houses):
                return
            time.sleep(0.3)
        log(f"{self.label}: not every house connected; starting anyway")

    def second_stream(self, hold_s: float) -> None:
        def run():
            req = urllib.request.Request(self.srv.base + "/stream", headers={"X-Api-Key": self.key, "Accept": "text/event-stream"})
            got = 0
            t0 = time.time()
            try:
                with urllib.request.urlopen(req, timeout=hold_s + 2) as r:
                    while time.time() - t0 < hold_s:
                        line = r.readline()
                        if not line:
                            break
                        got += 1
            except Exception as e:  # noqa: BLE001
                self.note("second-stream-end", err=str(e)[:80], lines=got, held_s=round(time.time() - t0, 1))
                return
            self.note("second-stream-end", lines=got, held_s=round(time.time() - t0, 1))
        threading.Thread(target=run, daemon=True).start()

    def our_stores(self) -> list[int]:
        st = self.srv.call("GET", "/game/state", key=self.key)
        return [s["id"] for s in st["stores"] if s.get("owner") == self.us]

    # the match itself
    def play(self, start_evt: threading.Event) -> None:
        try:
            self._play(start_evt)
        except Exception as e:  # noqa: BLE001
            self.error = repr(e)
            log(f"{self.label}: ERROR {e!r}")

    def _play(self, start_evt: threading.Event) -> None:
        a = self.a
        self.wait_connected()
        start_evt.wait()
        self.srv.call("POST", f"/admin/game/{self.gid}/start-auction")
        self.t_auction = time.time()
        self.note("auction-start")
        plan = {  # fault -> PLAYING tick (the auction kill goes by time)
            "kill-playing": max(2, round(a.ticks * 0.15)), "drop-sse": max(4, round(a.ticks * 0.3)),
            "second-stream": max(6, round(a.ticks * 0.45)), "http-429": max(8, round(a.ticks * 0.6)),
        }
        # The auction kill: somewhere in the first half of the auction (by seed), while rounds are being fought.
        n_stores = len(self.srv.call("GET", "/game/state")["stores"])
        kill_auction_at = random.Random(a.seed).uniform(0.15, 0.5) * n_stores * a.round_s
        done: set[str] = set()
        stores: list[int] = []
        stores_at = 0.0
        p429_until = 0.0
        playing_at = None
        limit = n_stores * (a.round_s + 2) + a.ticks * a.tick_ms / 1000 * 2 + 300
        while time.time() - self.t_auction < limit:
            status = self.srv.call("GET", f"/admin/game/{self.gid}/status")["status"]
            tick = self.srv.call("GET", "/game/state")["tick"]  # the admin status' currentTick is stale while PLAYING
            now = time.time()
            if (status == "AUCTION" and self.faults and "kill-auction" in a.fault_set and "kill-auction" not in done
                    and now - self.t_auction > kill_auction_at):
                done.add("kill-auction")
                self.note("kill-auction", tick=-1)
                self.kill_us(2.0)
                self.note("restarted", after="kill-auction")
            if status == "PLAYING":
                if playing_at is None:
                    playing_at = now
                    self.note("playing", auction_s=round(now - self.t_auction, 1))
                if self.faults:
                    for name, at in [(n, x) for n, x in plan.items() if n in a.fault_set]:
                        if name not in done and tick >= at:
                            done.add(name)
                            if name == "kill-playing":
                                self.note(name, tick=tick)
                                self.kill_us(2.0)
                                self.note("restarted", after=name)
                            elif name == "drop-sse":
                                self.note(name, tick=tick, cut=self.proxy.drop_streams())
                            elif name == "second-stream":
                                self.note(name, tick=tick)
                                self.second_stream(6.0)
                            elif name == "http-429":
                                self.note(name, tick=tick, p=0.3, seconds=8)
                                self.proxy.p429, p429_until = 0.3, now + 8
                if p429_until and now > p429_until:
                    self.proxy.p429, p429_until = 0.0, 0.0
                    self.note("http-429-end", injected=self.proxy.counts["429"])
                if now - stores_at > 5:
                    try:
                        stores, stores_at = self.our_stores(), now
                    except Exception:  # noqa: BLE001
                        pass
                for sid in stores:
                    try:
                        sd = self.srv.call("GET", f"/stores/{sid}", key=self.key)
                    except Exception:  # noqa: BLE001
                        continue
                    self.polls += 1
                    stock = sum(i["quantity"] for i in sd.get("inventory") or [])
                    price = max([p["price"] for p in sd.get("pricing") or []] or [0])
                    if stock > 0 and price <= 0:
                        self.violations.append(f"tick {tick}: store {sd['name']} has {stock} units and no price")
            if status in ("FINISHED", "CANCELLED"):
                self.finished_at = time.time()
                self.note("finished", status=status, tick=tick)
                break
            time.sleep(0.4)
        else:
            raise RuntimeError(f"match did not finish within {limit:.0f}s")
        p = self.procs[self.us]
        try:
            self.exit_code = p.wait(30)
        except subprocess.TimeoutExpired:
            self.exit_code = None
        self.results = self.srv.call("GET", f"/admin/game/{self.gid}/results")
        (self.out / "results.json").write_text(json.dumps({"houses": [{"name": n, "kind": k, "flags": f} for n, k, f in self.houses],
                                                           "results": self.results, "faults": self.events}, indent=1))

    def standing(self) -> dict:
        for s in self.results["standings"]:
            if s["teamName"] == self.us:
                return s
        return {}


# ---------------------------------------------------------------- log analysis

def bid_stats(recs: list[dict]) -> dict:
    """Our bids' outcomes: accepted, refused, and refused because the round had closed (sent too late)."""
    st = collections.Counter()
    for r in recs:
        if r.get("kind") == "action" and r.get("name") == "bid":
            d = r.get("data") or {}
            st["ok" if d.get("OK") else "refused"] += 1
            if not d.get("OK") and d.get("Code") in ("ROUND_EXPIRED", "ROUND_CLOSED", "NO_OPEN_ROUND"):
                st["expired"] += 1
    return st


def load_log(d: Path) -> list[dict]:
    """Every record of every JSONL file our bot wrote (one file per process start), in time order."""
    recs = []
    for f in sorted(d.glob("*.jsonl")):
        for line in f.read_text().splitlines():
            try:
                r = json.loads(line)
            except json.JSONDecodeError:
                continue
            r["_file"] = f.name
            recs.append(r)
    recs.sort(key=lambda r: r.get("t", 0))
    return recs


def tick_calls(recs: list[dict]) -> set[int]:
    """PLAYING ticks at which our bot's strategy was called (ticks it was alive and could act)."""
    return {(r.get("data") or {}).get("tick") for r in recs
            if r.get("kind") == "call" and r.get("name") == "tick" and (r.get("data") or {}).get("phase") == "PLAYING"}


def queue_violations(recs: list[dict], max_ticks: int) -> list[str]:
    """Blind queues: contracts the bot saw QUEUED after their first activation chance, then had max_ticks
    strategy calls to cancel them, and never tried.

    A contract submitted during tick s (s = endTick - durationTicks) misses its first activation at tick s+1; the
    bot sees that in tick s+1's contracts event and should cancel it at that tick's call (or the drill activates
    it). A cancel that was tried counts even when the server refused it (e.g. 429). A call counts only when the
    process making it had already received the contracts event showing the contract queued (a restarted bot or a
    cut stream has not seen it yet), and only when it came before the next tick's event (a tick whose events
    arrive late, e.g. in the snapshot after a reconnect, is decided too late to act on)."""
    seen: dict[int, dict[str, int]] = {}   # contract -> log file (process) -> time it first saw it queued
    tried: dict[int, int] = {}              # contract -> time of the first cancel attempt
    calls: list[tuple[int, str, int]] = []  # (t, file, tick) of every PLAYING tick call
    tick_t: dict[int, int] = {}
    for r in recs:
        if r.get("kind") == "event" and r.get("name") == "tick" and (r.get("data") or {}).get("phase") == "PLAYING":
            tick_t.setdefault(r["data"].get("tick"), r.get("t", 0))
    tick, bad = 0, {}
    for r in recs:
        kind, name, d, t, f = r.get("kind"), r.get("name"), r.get("data") or {}, r.get("t", 0), r.get("_file", "")
        if kind == "event" and name == "tick" and isinstance(d, dict):
            tick = d.get("tick", tick)
        elif kind == "call" and d.get("phase") == "PLAYING":
            if name == "tick" and t < tick_t.get((d.get("tick") or 0) + 1, 1 << 62):
                calls.append((t, f, d.get("tick")))
            for act in d.get("actions") or []:
                if act.get("Kind") == 3:  # core.Cancel: decided now, sent by the worker a moment later
                    tried.setdefault(act.get("Contract"), t)
        elif kind == "action" and name == "cancel":
            tried.setdefault((d.get("Action") or {}).get("Contract"), t)
        elif kind == "event" and name == "contracts" and isinstance(d, dict):
            for c in d.get("contracts") or []:
                cid = c.get("contractId")
                s = c.get("endTick", 0) - c.get("durationTicks", 0)
                if c.get("status") != "QUEUED" or tick < s + 1 or cid in bad:
                    continue
                first = seen.setdefault(cid, {})
                chances = sum(1 for ct, cf, ck in calls if cf in first and ct > first[cf] and ck < tick)
                first.setdefault(f, t)
                if chances >= max_ticks and not (cid in tried and tried[cid] < t):
                    bad[cid] = (f"contract {cid} ({c.get('supplierName')}, submitted tick {s}) still QUEUED at tick {tick} "
                                f"after {chances} strategy calls that saw it queued, no cancel tried")
    return list(bad.values())


def pricing_violations(recs: list[dict], me: str, tick_ms: int) -> tuple[list[str], dict]:
    """Every store of ours priced (> 0) before its first delivery, and never set to 0.

    First delivery of a store = the tick after the first activation of one of our contracts for it (the engine
    delivers, then sells, in the same tick: an unpriced store gives that tick's stock away, and a REST poll never
    sees it). "Priced" = an accepted price action, or a REST snapshot showing our store with a price, logged
    before the bot received that tick's event (log times are local; tick times come from the tick events,
    extrapolated with the tick interval for ticks the bot did not see)."""
    tick_t: dict[int, int] = {}
    priced: dict[int, int] = {}
    first_start: dict[int, int] = {}
    names: dict[int, str] = {}
    bad: list[str] = []
    for r in recs:
        kind, name, d, t = r.get("kind"), r.get("name"), r.get("data") or {}, r.get("t", 0)
        if kind == "event" and name == "tick" and isinstance(d, dict) and d.get("phase") == "PLAYING":
            tick_t.setdefault(d.get("tick", -1), t)
        elif kind == "event" and name == "contracts" and isinstance(d, dict):
            for c in d.get("contracts") or []:
                if c.get("startTick") is not None:
                    sid = c.get("storeId")
                    first_start[sid] = min(first_start.get(sid, 1 << 30), c["startTick"])
        elif kind == "action" and name == "price" and d.get("OK"):
            a = d.get("Action") or {}
            if a.get("Price", 0) <= 0:
                bad.append(f"store {a.get('Store')} priced at {a.get('Price')}")
            else:
                priced.setdefault(a.get("Store"), t)
        elif kind == "rest" and name == "game/state" and isinstance(d, dict):
            for st in d.get("stores") or []:
                names[st.get("id")] = st.get("name")
                if st.get("owner") == me and any((p.get("price") or 0) > 0 for p in st.get("pricing") or []):
                    priced.setdefault(st.get("id"), t)
    known = sorted(tick_t.items())

    def when(n: int) -> int | None:
        if n in tick_t:
            return tick_t[n]
        if not known:
            return None
        m, tm = min(known, key=lambda kv: abs(kv[0] - n))
        return tm + (n - m) * tick_ms

    info = {}
    for sid, s in sorted(first_start.items()):
        due = when(s + 1)
        p = priced.get(sid)
        info[sid] = (s + 1, None if p is None or due is None else (due - p) / 1000)
        if p is None:
            bad.append(f"store {names.get(sid, sid)}: first delivery at tick {s + 1}, never priced")
        elif due is not None and p >= due:
            bad.append(f"store {names.get(sid, sid)}: first delivery at tick {s + 1}, priced {(p - due) / 1000:.1f}s after it")
    return bad, info


def recovery(recs: list[dict], events: list[dict]) -> list[tuple[str, str, float | None, str]]:
    """(fault, at, seconds until the bot acted again, note) for every fault injected."""
    rows = []
    for ev in events:
        name, t = ev["name"], ev["t"]
        if name not in ("kill-auction", "kill-playing", "drop-sse", "second-stream", "http-429"):
            continue
        at = "auction" if name == "kill-auction" else f"tick {ev.get('tick')}"
        after = [r for r in recs if r.get("t", 0) > t]
        note, secs = "", None
        if name.startswith("kill"):
            files = sorted({r["_file"] for r in after if r.get("_file")})
            new = [r for r in after if r.get("_file") in files[:1]] if files else []
            calls = [r for r in new if r.get("kind") == "call" and (name == "kill-auction" or r.get("name") == "tick")]
            if calls:
                secs = (calls[0]["t"] - t) / 1000
                note = f"new process, first {'call' if name == 'kill-auction' else 'tick call'} at tick {(calls[0].get('data') or {}).get('tick')}"
                if name == "kill-auction":
                    bids = [r for r in new if r.get("kind") == "action" and r.get("name") == "bid"]
                    note += f", {len(bids)} bids after restart"
            else:
                note = "the restarted bot never acted"
        elif name in ("drop-sse", "second-stream"):
            conn = [r for r in after if r.get("kind") == "driver" and r.get("name") == "connected"]
            if conn:
                tc = conn[0]["t"]
                calls = [r for r in after if r.get("kind") == "call" and r.get("name") == "tick" and r["t"] >= tc]
                secs = ((calls[0]["t"] if calls else tc) - t) / 1000
                note = f"stream back after {(tc - t) / 1000:.1f}s"
            else:
                note = "no reconnect"
        elif name == "http-429":
            end = t + 8000
            limited = [r for r in after if r.get("kind") == "action" and r["t"] <= end + 2000 and (r.get("data") or {}).get("Code") == "RATE_LIMITED"]
            ok_after = [r for r in after if r.get("kind") == "action" and r["t"] > end and (r.get("data") or {}).get("OK")]
            ticks_in = [r for r in after if r.get("kind") == "call" and r.get("name") == "tick" and r["t"] <= end]
            secs = ((ok_after[0]["t"] - end) / 1000) if ok_after else None
            note = f"{len(limited)} actions refused 429, {len(ticks_in)} tick calls during the burst"
            if not ok_after:
                note += ", no accepted action after it"
        rows.append((name, at, secs, note))
    return rows


def room_check(m: "Match", bin_dir: Path, timings: dict) -> tuple[bool, str]:
    """The between-rounds pipeline on this match's log: roundlog.py -> room.json -> a tiny `tune --room` run
    (it must accept the room and play it). Prints the summary; records how long each step took."""
    out = m.out / "room"
    t0 = time.time()
    r = subprocess.run([sys.executable, str(REPO / "arena" / "roundlog.py"), str(m.out / "bots" / m.us),
                        "--standings", str(m.out / "results.json"), "--out", str(out)], capture_output=True, text=True)
    timings["roundlog_s"] = round(time.time() - t0, 1)
    print("\n" + r.stdout + r.stderr[-3000:])
    if r.returncode != 0:
        return False, f"roundlog.py exit {r.returncode}"
    print("ROOM_JSON " + json.dumps(json.loads((out / "room.json").read_text())))
    t0 = time.time()
    tune = toolchain.build_go(REPO / "bot", "./cmd/tune", bin_dir / "tune")
    timings["tune_build_s"] = round(time.time() - t0, 1)
    t0 = time.time()
    cmd = [str(tune), "--room", str(out / "room.json"), "--generations", "1", "--pop", "4", "--episodes", "8",
           "--heldout", "8", "--out", str(out / "tuned.json"), "--workers", os.environ.get("LAB_CPUS", "4")]
    r = subprocess.run(cmd, cwd=REPO / "bot", capture_output=True, text=True)
    timings["tune_tiny_s"] = round(time.time() - t0, 1)
    tail = (r.stdout + r.stderr)[-2500:].replace("LAB_METRIC ", "tune: ")  # not this run's metrics
    print("$ tune " + " ".join(cmd[1:]) + "\n" + tail)
    if r.returncode != 0:
        return False, f"tune --room exit {r.returncode}"
    return True, f"roundlog {timings['roundlog_s']}s, tune build {timings['tune_build_s']}s, tiny tune {timings['tune_tiny_s']}s"


def dump(tag: str, raw: bytes) -> None:
    """Print a file into the run's log (the lab keeps logs, not files): gzip, base64, 4,000 chars per line.
    Rebuild: grep '^TAG ' log | cut -d' ' -f2 | tr -d '\\n' | base64 -d | gunzip."""
    b = base64.b64encode(gzip.compress(raw, 9)).decode()
    for i in range(0, len(b), 4000):
        print(f"{tag} {b[i:i + 4000]}")


# ---------------------------------------------------------------- main

def main() -> int:
    env = lambda k, d: os.environ.get(f"LAB_PARAM_{k.upper()}", d)  # noqa: E731
    ap = argparse.ArgumentParser(description=__doc__, formatter_class=argparse.RawDescriptionHelpFormatter)
    ap.add_argument("--seed", type=int, default=int(env("seed", 1)))
    ap.add_argument("--teams", type=int, default=int(env("teams", 20)))
    ap.add_argument("--ticks", type=int, default=int(env("ticks", 40)))
    ap.add_argument("--tick-ms", type=int, default=int(env("tick_ms", 2000)))
    ap.add_argument("--round-s", type=int, default=int(env("round_s", 10)))
    ap.add_argument("--balance", type=int, default=int(env("balance", 100000)))
    ap.add_argument("--auction", default=env("auction", "SEQUENTIAL"), choices=["SEQUENTIAL", "ZONE_PARALLEL"])
    ap.add_argument("--opponents", default=env("opponents", DEFAULT_ZOO), help="zoo:<strategy>,… (our binary)")
    ap.add_argument("--gap-tol", type=float, default=float(env("gap_tol", 0.03)))
    ap.add_argument("--queue-ticks", type=int, default=1, help="a contract may stay QUEUED this many ticks")
    ap.add_argument("--map", default=env("map", DEFAULT_MAP), help="map ZIP (server upload format; '' = the server's Default)")
    ap.add_argument("--no-calm", action="store_true", help="skip the undisturbed reference match")
    ap.add_argument("--faults", default=env("faults", ",".join(FAULTS)), help="faults to inject (comma list of "
                    + ", ".join(FAULTS) + "; lab grid values use + between names)")
    ap.add_argument("--strict-score", action="store_true", help="score_gap also gates rehearsal_pass (else WARN)")
    ap.add_argument("--no-noise", action="store_true", help="skip the second undisturbed match (noise floor)")
    ap.add_argument("--no-room", action="store_true", help="skip roundlog.py + the tiny tune run on the faults log")
    ap.add_argument("--dump-log", action="store_true", help="print our faults-match log and results gzip+base64 (LOGB64 lines)")
    ap.add_argument("--spikes", default=env("spikes", ""), metavar="P:MIN-MAX",
                    help="latency spikes on our bot's proxy: each message (request, response, stream chunk) is delayed "
                         "MIN..MAX ms more with probability P, e.g. 0.05:300-800 (stream chunks stay in order)")
    ap.add_argument("--clock-saw", default=env("clock_saw", ""), metavar="DRIFT:PERIOD_S",
                    help="card #137: our bot sees a server clock gaining DRIFT (e.g. 0.045) and stepped back every PERIOD_S "
                         "seconds (the scrimmage host: 0.045:30): Date headers, endsAt and ROUND_EXPIRED follow it")
    ap.add_argument("--bot-ref", default=env("bot_ref", ""), metavar="COMMIT",
                    help="build our bot (only ours: the field stays on the working tree) from this commit, to compare")
    ap.add_argument("--bot-flag", action="append", default=[], metavar="NAME=VALUE", help="extra flag for our bot")
    ap.add_argument("--out", default=os.environ.get("LAB_OUTPUT_DIR") or str(REPO / "arena-out" / ("rehearse-" + time.strftime("%Y%m%d-%H%M%S"))))
    a = ap.parse_args()
    a.spike_spec = None
    if a.spikes:
        try:
            p, rng_ms = a.spikes.split(":")
            lo, hi = rng_ms.split("-")
            a.spike_spec = (float(p), float(lo), float(hi))
        except ValueError:
            raise SystemExit(f"--spikes {a.spikes!r}: want P:MIN-MAX, e.g. 0.05:300-800")
    a.saw_spec = None
    if a.clock_saw:
        try:
            d, per = (float(x) for x in a.clock_saw.split(":"))
        except ValueError:
            raise SystemExit(f"--clock-saw {a.clock_saw!r}: want DRIFT:PERIOD_S, e.g. 0.045:30")
        r = random.Random(a.seed * 7919)  # the step phase and the base offset, by seed
        a.saw_spec = (d, per * 1000, r.uniform(-300, 300), time.time() * 1000 - r.uniform(0, per * 1000))
    a.fault_set = {f.strip() for f in a.faults.replace("+", ",").split(",") if f.strip() and f.strip() != "none"}
    if a.fault_set - set(FAULTS):
        raise SystemExit(f"unknown faults {sorted(a.fault_set - set(FAULTS))}; have {FAULTS}")
    # Our bot's flags: --bot-flag, plus any lab grid parameter that is neither ours nor a match setting.
    own = {"seed", "teams", "ticks", "tick_ms", "round_s", "balance", "auction", "opponents", "gap_tol", "map", "faults",
           "spikes", "bot_ref", "clock_saw"}
    saved = {k: os.environ.pop(k) for k in list(os.environ) if k.startswith("LAB_PARAM_") and k[10:].lower() in own}
    a.bot_flag_list = arena.bot_flags_from_env_and_args(a.bot_flag)
    os.environ.update(saved)
    if not a.opponents.startswith("zoo:"):
        raise SystemExit("--opponents must be zoo:<strategy>,… (the rehearsal runs only our binary)")

    out = Path(a.out)
    out.mkdir(parents=True, exist_ok=True)
    bin_dir = toolchain.private_bin_dir()
    atexit.register(lambda: shutil.rmtree(bin_dir, ignore_errors=True))
    our_bot = toolchain.build_go(REPO / "bot", "./cmd/bot", bin_dir / "bot")
    us_bot = None
    if a.bot_ref:
        src = bin_dir / "ref-src"
        src.mkdir()
        subprocess.run(f"git -C {shlex.quote(str(REPO))} archive {shlex.quote(a.bot_ref)} bot | tar -x -C {shlex.quote(str(src))}",
                       shell=True, check=True)
        us_bot = toolchain.build_go(src / "bot", "./cmd/bot", bin_dir / "bot-ref")
        log(f"our bot built from {a.bot_ref}; the field from the working tree")
    rng = random.Random(a.seed)
    field = arena.make_field(a.opponents, a.teams - 1, rng, a.ticks)
    order = list(range(a.teams))
    rng.shuffle(order)

    matches = [Match("faults", a, out / "faults", True, our_bot)]
    if not a.no_calm:
        matches.append(Match("calm", a, out / "calm", False, our_bot))
        if not a.no_noise:  # a second undisturbed match: how far two identical real matches drift apart
            matches.append(Match("calm-b", a, out / "calm-b", False, our_bot))
    for m in matches:
        m.n_matches = len(matches)
        m.us_bot = us_bot
    t0 = time.time()
    setups = [threading.Thread(target=m.setup, args=(field, order)) for m in matches]
    for t in setups:
        t.start()
    for t in setups:
        t.join()
    log(f"{len(matches)} servers and {a.teams * len(matches)} bots up in {time.time() - t0:.0f}s; "
        f"{a.ticks} ticks x {a.tick_ms} ms, {a.round_s}s rounds, {a.auction}")
    go = threading.Event()
    threads = [threading.Thread(target=m.play, args=(go,)) for m in matches]
    for t in threads:
        t.start()
    time.sleep(1)
    go.set()
    for t in threads:
        t.join()

    fm = matches[0]
    calm = matches[1] if len(matches) > 1 else None
    calm_b = matches[2] if len(matches) > 2 else None
    for m in matches:
        if m.error:
            print(f"{m.label}: {m.error}")
    if any(m.error for m in matches):
        print("LAB_METRIC rehearsal_pass=0")
        return 1

    recs = load_log(fm.out / "bots" / fm.us)
    me = fm.standing()
    checks: list[tuple[str, bool, str]] = []
    # score_gap measures what the faults cost the strategy (a restart mid-PLAYING loses spice's in-memory state);
    # it gates rehearsal_pass only with --strict-score. Everything else is operational and always gates.
    gating = {"owns_stores", "priced_stock", "priced_first", "no_blind_queue", "clean_exit", "recovered",
              "room_for_tune"} | ({"score_gap"} if a.strict_score else set())
    checks.append(("owns_stores", me.get("ownedStores", 0) > 0, f"{me.get('ownedStores', 0)} stores"))
    checks.append(("priced_stock", not fm.violations,
                   f"{fm.polls} polls, {len(fm.violations)} violations" + (f": {fm.violations[0]}" if fm.violations else "")))
    pv, pinfo = pricing_violations(recs, fm.us, a.tick_ms)
    lead = [v for v in pinfo.values() if v[1] is not None]
    checks.append(("priced_first", not pv and bool(pinfo),
                   f"{len(pinfo)} stores supplied, priced {min(x[1] for x in lead) if lead else 0:.1f}s+ before first delivery"
                   + (f"; {len(pv)} violations: {pv[0]}" if pv else "") + ("" if pinfo else "; no store was ever supplied")))
    qv = queue_violations(recs, a.queue_ticks)
    checks.append(("no_blind_queue", not qv, f"{len(qv)} contracts" + (f": {qv[0]}" if qv else "")))
    checks.append(("clean_exit", fm.exit_code == 0, f"exit code {fm.exit_code}"))
    rows = recovery(recs, fm.events)
    worst = max([r[2] for r in rows if r[2] is not None] or [0])
    checks.append(("recovered", all(r[2] is not None for r in rows) and len(rows) == len(a.fault_set),
                   f"{len(rows)}/{len(a.fault_set)} faults, slowest {worst:.1f}s"))
    gap, noise = None, None
    if calm:
        # Only a loss counts, and two undisturbed matches of the same seed already differ (timing decides auction
        # ties, queue order and who sells first): the faults match fails when it is below the undisturbed
        # reference by more than max(--gap-tol, the drift between the two undisturbed matches).
        calm_scores = [m.standing()["finalScore"] for m in (calm, calm_b) if m]
        ref = sum(calm_scores) / len(calm_scores)
        gap = (me["finalScore"] - ref) / max(1, ref)
        noise = abs(calm_scores[0] - calm_scores[-1]) / max(1, ref)
        tol = max(a.gap_tol, noise)
        checks.append(("score_gap", gap >= -tol,
                       f"faults {me['finalScore']} vs undisturbed {'/'.join(map(str, calm_scores))}: {gap:+.1%} "
                       f"(fail below -{tol:.1%} = max(tol {a.gap_tol:.0%}, drift between undisturbed {noise:.1%})); "
                       f"stores {me['ownedStores']} vs {calm.standing()['ownedStores']}"))
        cq = queue_violations(load_log(calm.out / "bots" / calm.us), a.queue_ticks)
        if cq or calm.violations:
            print(f"note: the calm match too has {len(cq)} queue and {len(calm.violations)} price violations (strategy, not faults)")
    timings: dict[str, float] = {}
    if not a.no_room:
        ok, detail = room_check(fm, bin_dir, timings)
        checks.append(("room_for_tune", ok, detail))

    print(f"\n{'fault':<14} {'at':<10} {'acts again':>10}  note")
    for name, at, secs, note in rows:
        print(f"{name:<14} {at:<10} {('%.1fs' % secs) if secs is not None else 'NEVER':>10}  {note}")
    print(f"\n{'check':<15} result  detail")
    for name, ok, detail in checks:
        verdict = "PASS" if ok else "FAIL" if name in gating else "WARN"
        print(f"{name:<15} {verdict:<6}  {detail}")
    for m in matches:
        print(f"\n[{m.label}] standings")
        for s in m.results["standings"][:6] + [s for s in m.results["standings"] if s["teamName"] == m.us and s["rank"] > 6]:
            print(f"  {s['rank']:>3} {s['teamName']:<18} {s['finalScore']:>9} stores {s['ownedStores']}")
        for f in sorted((m.out / "bots" / m.us).glob("*.jsonl")):
            print(botlog.summarize(f))
    print(f"\nproxy (faults): {dict(fm.proxy.counts)}")
    if a.dump_log:
        dump("LOGB64", "\n".join(json.dumps({k: v for k, v in r.items() if k != "_file"}) for r in recs).encode())
        dump("RESB64", (fm.out / "results.json").read_bytes())

    passed = all(ok for name, ok, _ in checks if name in gating)
    metrics = {"rehearsal_pass": int(passed), "net_worth": me.get("finalScore", 0), "rank": me.get("rank", 0),
               "stores": me.get("ownedStores", 0), "auction_s": round(next((e["auction_s"] for e in fm.events if e["name"] == "playing"), 0), 1)}
    if calm:
        metrics.update({"score_gap": round(gap, 4), "score_noise": round(noise, 4),
                        "net_worth_calm": calm.standing()["finalScore"], "rank_calm": calm.standing()["rank"]})
        if calm_b:
            metrics["net_worth_calm_b"] = calm_b.standing()["finalScore"]
    metrics.update(timings)
    for m in matches:  # how our bids fared in each match (spiky latency: --spikes)
        tag = m.label.replace("-", "_")
        st = bid_stats(load_log(m.out / "bots" / m.us))
        metrics.update({f"bids_ok_{tag}": st["ok"], f"bids_refused_{tag}": st["refused"], f"bids_expired_{tag}": st["expired"],
                        f"stores_{tag}": m.standing().get("ownedStores", 0)})
        print(f"[{m.label}] our bids: {st['ok']} accepted, {st['refused']} refused ({st['expired']} too late); "
              f"proxy {dict(m.proxy.counts)}")
        if m.proxy.saw:
            ss = saw_stats(m.proxy.saw_bids)
            metrics.update({f"saw_{k}_{tag}": v for k, v in ss.items()})
            print(f"[{m.label}] host clock: {ss}")
            (m.out / "saw_bids.json").write_text(json.dumps(m.proxy.saw_bids))
            opens = [(r.get("t", 0), r.get("data") or {}) for r in load_log(m.out / "bots" / m.us) if r.get("name") == "clock-open"]
            if opens:
                print(f"[{m.label}] clock-open (last): {opens[-1][1]}")
            # The bot's clock error at each bid: its estimate of the server clock when it sent the bid minus the
            # host clock then (same machine: local = true time). > 0 = estimate ahead (early bids); the drift
            # model runs --clock-drift-margin (50 ms) ahead on purpose.
            sent_err = collections.defaultdict(list)
            bid_clock = {}  # card #149: the clock's state as the bid went out (src: where the estimate came from)
            for r in load_log(m.out / "bots" / m.us):
                if r.get("kind") == "action" and r.get("name") == "bid":
                    d = r.get("data") or {}
                    tm = d.get("timing") or {}
                    if tm.get("sentMs") and tm.get("srvSentMs"):
                        rid = (d.get("Action") or {}).get("Round")
                        sent_err[rid].append(round(tm["srvSentMs"] - m.proxy.saw.h(tm["sentMs"])))
                        if d.get("clock"):
                            bid_clock[rid] = d["clock"]
            errs = [e for v in sent_err.values() for e in v]
            if errs:
                metrics[f"saw_clock_err_p50_{tag}"] = sorted(errs)[len(errs) // 2]
                print(f"[{m.label}] clock error at our bids (estimate - host clock, ms): {sorted(errs)}")
            for b in m.proxy.saw_bids:  # every bid, with the bot's clock state at its round's opening
                st = next((d for t, d in reversed(opens) if t <= b["t"]), {})
                ce = sent_err.get(b["round"]) or ["?"]
                print(f"[{m.label}] saw-bid round {b['round']} margin {b['margin']} (now {b['margin_now']}, real "
                      f"{b['real_margin']}) {b.get('refused', 'ok')} {b.get('code', '')} clock_err {ce} | clock r{st.get('round')} "
                      f"model {st.get('model')} ppm {st.get('driftPpm')} pairs {st.get('pairs')} steps {st.get('steps')} "
                      f"jump {st.get('jump')} pending {st.get('pending')} anch {st.get('anch')} restarts {st.get('restarts')} "
                      f"rtt {st.get('rtt')} off {st.get('offset')}"
                      + (lambda k: f" | at send src {k.get('src')} anch {k.get('anch')} prov {k.get('prov')} sig {k.get('sig')} "
                         f"model {k.get('model')}" if k else "")(bid_clock.get(b["round"])))
    if any(m.proxy.saw for m in matches):
        allb = [b for m in matches for b in m.proxy.saw_bids]
        metrics.update({f"saw_{k}": v for k, v in saw_stats(allb).items()})
    for name, _, secs, _ in rows:
        if secs is not None:
            metrics[f"recover_{name.replace('-', '_')}"] = round(secs, 2)
    for k, v in metrics.items():
        print(f"LAB_METRIC {k}={v}")
    if os.environ.get("LAB_METRICS"):
        Path(os.environ["LAB_METRICS"]).write_text(json.dumps(metrics))
    return 0 if passed else 1


if __name__ == "__main__":
    sys.exit(main())
