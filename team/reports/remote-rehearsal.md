# Real-engine dress rehearsal across two machines (card #161)

Server + field on `desktop` (Linux, 8 cores, lab worker `desktop-cpu` on the same box), spice on the Mac,
over Tailscale. The organizers' engine is the vendored one (arena build of `arena/toolchain.py`, rules unchanged).
Status: **tooling done, one 120-tick smoke match played (main defaults). The full 500-tick rehearsal waits for the
final Sunday candidate (#153 + #159 + #149 + ...), as the user asked.**

## README: how to run it

From the repo root on the Mac (any tree: it plays THAT tree's `bot/`):

```
# full rehearsal, one arm per run (~25 min each: 75 s lobby + 6 min 50 s auction + 500 x 2 s)
python3 arena/remote/remote.py run --tag full-main --ticks 500 --params bot/params/default.json
python3 arena/remote/remote.py run --tag full-cand --ticks 500 --params bot/params/<sunday-candidate>.json
# smoke (what was run here): --tag smoke --ticks 120
python3 arena/remote/remote.py analyze arena-out/remote-<tag>     # re-read a finished run
python3 arena/remote/remote.py stop                               # kill every spice-remote unit on desktop
# card #162 variants (any run): proxy on the Mac in front of our bot, upstream = the desktop server
python3 arena/remote/remote.py run --tag lat   --ticks 120 --latency 25-75            # + --jitter 0.02:150-400 (default)
python3 arena/remote/remote.py run --tag drift --ticks 120 --clock-drift 0.045:31
python3 arena/remote/remote.py run --tag both  --ticks 120 --latency 25-75 --clock-drift 0.045:31
```

`--latency MIN-MAX` adds MIN..MAX ms each way to every request, response and SSE chunk (in order); `--jitter P:MIN-MAX`
(default `0.02:150-400`, only with --latency) adds a burst of MIN..MAX ms to a share P of messages. `--clock-drift
DRIFT:PERIOD_S` shows our bot the organizers' host clock as #137/#149 measured it (gains 4.5 %, stepped back
DRIFT x PERIOD = 1.4 s every 31 s): Date headers and `endsAtEpochMs` rewritten on that clock, and the proxy answers
ROUND_EXPIRED itself once that clock reaches endsAt (`rehearse.SawClock`; the real engine still runs on true time,
so `us_bids_server` = true-time lead, `us_bids_host_clock` = margin on the emulated host clock, which is the one the
organizers' engine would judge). Both reuse `arena/rehearse.py`'s `Proxy` unchanged (its upstream dial is
redirected to the desktop). `--proxy-seed` fixes delays, step phase and base offset. `serve` now also logs the
engine's lock timer every 5 s through the 75 s lead (`lock_pre_auction`, last sample < 0.5 s before start-auction).

What `run` does: rsync `arena/ bot/ spicerush/` of the working tree to `desktop:~/spice-remote/repo`; start
`remote.py serve` there as ONE transient `systemd-run --user` unit (`spice-remote-<tag>`, `CPUQuota=400%`,
`MemoryMax=6G`: server + 19 field bots die together on `systemctl --user stop`); wait for its `ready.json`;
build our bot here; ICMP ping + `spicebot --check` (no stream) + clock offset between the machines; start spice
exactly as S8 does (`--params`, `--log-dir`, no `--ticks`, under `caffeinate -is`); wait for FINISHED; copy the
remote dir back to `arena-out/remote-<tag>/server/`; stop the unit (also on errors / Ctrl-C) and analyze.

`serve` defaults = competition settings: map `bot/maps/trial/s40.zip` (Sunday40, 40 stores) with its
`.config.json` game settings, SEQUENTIAL, 2,000 ms ticks, 10 s rounds, 100,000 cash, 20 houses. Field =
`--field s40:g12` (practice game 12 seats, read from `s40Lineups` in `bot/maps/trialrooms.go`; spice takes
Diana 2's seat; the 4 `killed-*` seats go silent at tick 230, `faulty-noserve` never serves). `--field zoo:a,b,...`
for any other mix, `--map` for any server ZIP. The server binds only to desktop's Tailscale address. The auction
starts `--lead-s 75` s after every house is connected (S8: start the bot >= 60 s before the auction).

Outputs (`arena-out/remote-<tag>/`): `summary.json` (everything below), `analysis.txt`, `bot.out`, `us/*.jsonl`,
`check.txt`, `meta.json`, `server_bids_us.json`, `server/{server.log,results.json,bots/*}`.

Measured from the server's side: our bids' landing lead = round open (engine log line) + round - "bid placed" line
(server clock, ~2 ms conservative); every engine tick line -> our first contract request landing (server clock);
tick gaps; refusals the server logged (sampled, lower bound); the engine's lock/bid timers (LockProbe). From our
side: auctionstats --live (codes, round trips, landing margin, snipe-shift rule), the clock model's `clock-open`
lines, tick event delivery (receive time + measured offset - engine tick line), ticks never seen, 429 / reconnect
/ ERROR counts in `bot.out`.

Never point it at an organizer or scrimmage server: it creates teams and games with OUR local engine's admin secret.

## Smoke match (2026-12-06 03:55, main 38783b8, params/default.json, 120 ticks)

| | |
|---|---|
| network | ICMP Mac -> desktop over Tailscale p50 5.0 ms, p95 5.8, max 6.3 (before/after the match); HTTP (`--check`) median 8 ms, p95 18 ms, 0 failed |
| clock | desktop - Mac = +0.2 ms (rtt 4.7 ms, 38 samples, persistent ssh session); bot's own Date/round-open estimate 6-17 ms (last 12, unc 10), drift model never on, clamp 0, 0 restarts |
| auction | 40 rounds, 410 s; spice bid in 2 rounds, 2 bids, both OK and won (31,294 + 45,292); 0 ROUND_EXPIRED, 0 BID_TOO_LOW, 0 refused of any kind |
| landing (server clock) | 256 and 202 ms before the deadline (bot's own estimate: lead 253 / 195, answer received 236 / 179 ms before); bid rtt 16-17 ms; auctionstats rule: keep hiddenTargetMs (shift 0) |
| field snipes (localhost) | 74 bids in the last 1.5 s, min lead 89 ms, median 991 ms |
| PLAYING | all 119 tick events seen (0 missed); tick delivery to the Mac p50 8 ms, p95 18, max 37; engine tick -> our first contract landing p50 64 ms, p95 157, max 294; 173 contracts submitted, 155 cancelled, 107 price writes, 0 refused; engine tick gap p50 2,003 ms, max 2,188 |
| faults | 0 x 429, 0 reconnects, 0 ERROR/WARN in bot.out; 1 server WARN for us: `sse.send_failure` heartbeat after FINISHED (our bot had exited: expected); bot exit 0 |
| result | rank 1/20, 688,767 vs field best 544,096 (trial-andrei), field mean 334,667, 2 stores, no DNQ |
| desktop | load ~7 during the match (a lab `league` job at ~390 % CPU next to us); server + field capped at 4 CPUs |

Not compared with a local arena.py run of the same seed (scope cut to the smoke; the field is seeded by strategy,
not by `--seed`, so that comparison needs the same lineup in arena.py: `--opponents zoo:...` with this list).

## Anomalies seen (none affects the bot)

1. **Lock wait max 1,320 ms** in the engine's `game.lock.wait` (LockProbe `srv_lock_max_ms`; p99 worst 126 ms, bid
   request max 238 ms). LockProbe's max is a ~2 min rolling window and its first in-auction sample was taken 0-10 s
   after the auction start, 75-96 s after 20 streams connected (one `/stream` took 611 ms then): most likely the
   lobby connection burst plus a loaded box, not the auction. No bid of anyone was slow in the log
   (request.slow only at 03:55:03, lobby). `serve` now also records the rolling max just before `start-auction`
   (`srv_lock_max_before_auction_ms`): if it already shows ~1.3 s, the stall was the lobby.
2. The first clock measurement in the run (one ssh process per sample) was biased by +93 ms (ssh/python start-up
   inside the sample); replaced by a persistent ssh session (+0.2 ms, rtt 4.7 ms). The smoke's `meta.json` was
   corrected after the match (old values kept as `clock_ssh_midpoint_biased`).
3. The bot's offset estimate errs ~12 ms toward "server ahead", i.e. it sends ~12 ms EARLY: the safe side.
4. 8 PLAYING ticks had no contract request from us (15, 20, 35, 36, 47, 57, 67, 120): the bot saw every tick and
   had nothing to sign (price writes are not in the engine log), not missed ticks.

## Risks for Sunday (from this setup; ranked)

1. **Real network is not Tailscale-LAN.** Here one-way ~4-8 ms; landing margin 179-236 ms. The organizers' server
   over the internet will add tens of ms and jitter: `--check` p95 > 1000 ms = change network (S8); read the
   'auction bids' line after the first auction (S8 SNIPE MARGIN rule). Not new, now measured cross-machine.
2. **Engine lock stalls near a deadline** (anomaly 1): a >= 200 ms lock wait at the last second would turn our
   ~200 ms-lead snipe into ROUND_EXPIRED. 0 seen in the auction here; the full run will tell (in-auction max).
3. **Clock**: steady clocks here (no drift, model off). The drifting-host case is covered by #137/#149 rehearsals
   on localhost (`rehearse.py --clock-saw`), not yet cross-machine.

## Next (when the candidate is final)

- Two 500-tick runs (main defaults, candidate), commands above; then the latency/jitter and drifting-clock variants.
  Proposed card: route our bot through rehearse.py's Proxy (latency/jitter, SawClock) on the Mac side
  (`--proxy 25-75 --clock-saw 0.045:30`), cross-machine.

## Card #162: latency, drifting clock, both (2026-12-06 04:13-04:54, main aff5c65 + #161, params/default.json, 120 ticks)

One smoke match per variant, same field (s40:g12) and settings as above, proxy seed 1. Landing = deadline minus the
"bid placed" line (server clock); host-clock margin = the emulated organizers' clock at the bid's arrival (proxy).

| variant | our bids (OK / refused) | server-logged lead, ms | host-clock margin, ms | late / ROUND_EXPIRED | bot rtt p50 | drift model |
|---|---|---|---|---|---|---|
| latency 25-75 + bursts (69 bursts) | 2 / 0 | 233, 232 | (steady clock) | 0 / 0 | 119 ms | off (0 of 40 rounds) |
| clock drift 0.045:31 | 4 / 2 BID_TOO_LOW | 906, 905, 906, 903 | 499, 496, 497, 496 (all 6 bids: min 491) | 0 / 0 | 9 ms | **on** (37 of 40 rounds, 44,878 ppm, 13 steps of 1.42 s seen, first engaged in the lobby) |
| both | 5 / 2 BID_TOO_LOW | 939, 896, 893, 904, 854 | 536, 489, 489, 495, 445 (all 7: min 445) | 0 / 0 | 126 ms | **on** (37 of 40, 44,878 ppm, step 1.38 s) |

- Refusals: only BID_TOO_LOW (outbid before our bid arrived: the round's price had moved), 0 ROUND_EXPIRED from the
  engine or the emulated host, 0 x 429, 0 reconnects, 0 ticks missed (119/119 in every run). The one 429 the engine
  counted (drift run) was a field seat's bid cooldown, not ours.
- Results: rank 1/20 in all three (600,535 / 667,871 / 663,030 vs field best 503k-560k): smoke only, not a measurement.
- With latency, engine tick -> our first contract landing p50 252-270 ms, p95 496-587, max 924 (vs 64 / 157 / 294 on
  the bare LAN); tick delivery to the Mac p50 69-77 ms, p95 89-217, max 358-391 (the bursts).
- Drift costs lead time by design: on true time our bids land ~0.9 s early, on the host clock ~0.5 s (the model's
  50 ms margin + the round's 450 ms gain it projects + hidden target). Same as #149's real-engine numbers.

**Lock wait right before the auction (answers #161 anomaly 1):** every run shows a 1.1-1.8 s engine lock stall
BEFORE the lead: rolling max 1,119 / 1,759 / 1,538 ms and p99 1,074 / 1,745 / 1,544 ms at the first lead sample, with
no lock acquisition at all during the 75 s lead (count unchanged); the p99 drops to 0 after 45-60 s and the max
stays (the server's ~2 min window), so the max read < 0.5 s before start-auction is still the lobby's. It is game
setup / the 20-stream connection burst, not the auction: in-auction p99 worst 48 / 88 / 50 ms, bid request max
53 / 148 / 106 ms. Caveat for every LockProbe report: `srv_lock_max_ms` of the first in-auction samples is that
lobby value, not an auction stall.

**Risks found:** (1) none from timing at these settings: min host-clock margin 445 ms with 50-150 ms RTT, bursts and
the drifting clock. (2) A lobby lock stall of up to 1.8 s exists on a loaded 4-CPU engine: harmless 75 s before the
auction, but if the organizers start the auction right after the last house connects, round 0-1 bids could meet it
(S8 already: start >= 60 s early). (3) Bursts of 150-400 ms on a bid would still land (lead ~490 ms host clock,
~230 ms on a steady clock); a burst > 230 ms on a steady clock would not: the steady-clock margin is the thin one.
Out dirs: `arena-out/remote-c162-{lat,drift,both}/` (not committed).
