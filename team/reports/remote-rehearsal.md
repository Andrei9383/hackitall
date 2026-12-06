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
```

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
