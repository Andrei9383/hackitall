# Rival "raymanandrei/SpiceRush" weak_bot (smart mode), ported to the zoo (card #120)

Zoo names:
- `rayman`: their default "smart" strategy. T comes from the game; their `--playing-ticks` default of 50 is used
  only when the game gives none.
- `rayman-t500`: an operator who passed `--playing-ticks 500`, which changes the auction values.

Code: bot/internal/zoo/rayman. Source: github.com/raymanandrei/SpiceRush, folder weak_bot/ at 46c5025.

## TL;DR

- A weak rival. One house ranks 11.7 (finals40) and 13.2 (likely) of 20, scoring 1.2-1.3 M. Spice scores
  3.3 M.
- **It costs spice nothing measurable.** One copy (T=500, 128 games): finals40 +0.6 % [−1.3, +2.5], likely +0.5 %
  [−1.9, +2.9]. Four copies: +3.0 % [−0.0, +5.9] / +1.1 % [−1.8, +4.0]. Its 4 copies win cheap stores and drain
  the other rivals more than spice.
- No cell has a CI below zero for the default `rayman`. `rayman-t500` shows small costs only at T=400/600 on
  finals40: −3.8 % [−6.5, −1.1] and −3.3 % [−6.3, −0.3].
- On likely maps it ends without a store in 11-16 % of its games (DNQ). Its median rule leaves it the leftovers.
- Not added to the tune rooms: it is weaker than every rival already there.
- Audit: clean. The only network peer is the server URL; there are no dependencies outside the Go standard library.
- Fidelity: 5 sandboxed matches against their original binary: port +9.9 % ± 33 %, same rank (15.4 vs 15.5) and
  the same auction spend (§4).

## 1. Lab cells (spice's paired total-score change vs control; the rayman house's own numbers)

`team/reports/rival-v3/bench.py`, 128 games per room, the #102 seeds (s1 = 102100, g4 = 102400, s1T = 102150),
finals preset with the map visible unless stated. Lab runs #7355-7360, #7374-7375.

| cell | room | spice total [95 % CI] | spice rank (control) | rival rank | rival score | rival DNQ | rival stores | rival paid |
|---|---|---|---|---|---|---|---|---|
| finals40, 1 copy, T500 | rayman | +0.6 % [−1.3, +2.5] | 1.23 (1.30) | 11.68 | 1.28 M | 0 % | 2.00 | 55.6 k |
| | rayman-t500 | −1.2 % [−3.5, +1.2] | 1.29 | 15.32 | 0.96 M | 0 % | 2.00 | 67.3 k |
| likely, 1 copy, T500 | rayman | +0.5 % [−1.9, +2.9] | 1.66 (1.66) | 13.19 | 1.23 M | 10.9 % | 1.72 | 42.0 k |
| | rayman-t500 | −0.9 % [−3.3, +1.6] | 1.76 | 14.52 | 1.11 M | 0 % | 2.00 | 69.2 k |
| finals40, 4 copies, T500 | rayman | +3.0 % [−0.0, +5.9] | 1.12 (1.13) | 11.98 | 1.23 M | 0 % | 2.00 | 25.8 k |
| | rayman-t500 | +2.5 % [+0.0, +4.9] | 1.13 | 14.67 | 0.96 M | 0 % | 2.00 | 64.5 k |
| likely, 4 copies, T500 | rayman | +1.1 % [−1.8, +4.0] | 1.47 (1.42) | 13.46 | 1.12 M | 15.6 % | 1.66 | 14.9 k |
| | rayman-t500 | −2.7 % [−5.8, +0.4] | 1.73 | 14.10 | 1.00 M | 0.4 % | 1.98 | 64.3 k |
| finals40, 1 copy, T400 | rayman / t500 | −1.5 % [−3.7, +0.7] / −3.8 % [−6.5, −1.1] | | 11.8 / 16.1 | | | | |
| finals40, 1 copy, T600 | rayman / t500 | −2.0 % [−4.5, +0.6] / −3.3 % [−6.3, −0.3] | | 10.8 / 14.7 | | | | |
| likely, 1 copy, T400 | rayman / t500 | +0.4 % [−2.2, +3.0] / −0.4 % [−2.8, +2.1] | | 13.1 / 14.9 | | | | |
| likely, 1 copy, T600 | rayman / t500 | +0.5 % [−2.3, +3.3] / +0.4 % [−2.3, +3.0] | | 13.4 / 14.7 | | | | |
| finals40, 1 copy, T500, map hidden | rayman / t500 | +1.4 % [−0.3, +3.2] / +1.0 % [−1.3, +3.4] | 2.52 (2.53) | 13.9 / 14.7 | 1.07 M / 0.99 M | 0 % | 2.00 | 65.7 k / 68.9 k |
| likely, 1 copy, T500, map hidden | rayman / t500 | +2.0 % [−0.8, +4.8] / +2.4 % [−0.1, +4.9] | 2.09 (2.10) | 13.4 / 14.5 | 1.16 M / 1.06 M | 0.8 % / 0 % | 1.91 / 2.00 | 67.6 k / 66.7 k |

`rayman-t500` pays more (64-69 k) for the same two stores, so it is poorer for the rest of the game and ranks lower.
Spice loses a little when it is outbid on a store it wanted, as at T=400/600 on finals40.

## 2. What the bot does

See the package comment of bot/internal/zoo/rayman/rayman.go. In short:

- Auction:
  - values a store at 0.55 × (units/tick × margin × T);
  - gives a store below the median of the unsold stores 35 % of that;
  - holds a working-capital reserve;
  - snipes in the last 600-1200 ms of a round, high + 1, never while leading.
- Pricing:
  - 0.50 × the reservation price alone in a zone, 0.42-0.47 × with rivals;
  - raised so willing demand never exceeds the stock (anti-stockout);
  - a liquidation price on the last tick.
- Supply:
  - one contract per store at a time, 0.55 × max demand, duration 10 % of T;
  - the cheapest drill with room, +1 or +2 when capacity is tight;
  - stuck queued contracts are cancelled.

## 3. Safety audit (read via `gh api` only, never cloned into our repo; built once offline in the sandbox)

- Their commits after the base only add weak_bot/. Module github.com/hackathon/smartbot has no requirements
  beyond the standard library: go.mod has no `require` and there is no go.sum.
- **Network:** only `net/http` to the `--server` base URL (REST plus SSE). No other host, no DNS lookups of its
  own, no telemetry.
- **Files and processes:** no file reads or writes. `os` and `syscall` appear only in cmd/bot/main.go, for the stderr
  logger, exit codes and SIGINT/SIGTERM handling. There is no `os/exec` and no environment read: all input comes
  from flags.
- Nothing in the port makes outside calls: it is core actions only.

## 4. Fidelity: their original vs the port, in the organizers' engine

Run locally on 2026-12-05, never on the lab, with team/reports/rival-fidelity (sandbox.sh match + fidelity.py):
the organizers' game server (local profile), their bot and ours all inside one bubblewrap sandbox (every namespace
unshared: network = loopback only, no home directory, empty /run /var /tmp, cleared environment). Before every match
the probe inside the sandbox printed "TCP/UDP/DNS to the outside all fail". No keys or secrets of ours went in.
Each match: 3 houses of their original, 3 of our port, 14 zoo houses (vanilla-gemini-v3:3, vanilla-opus-v3:3,
vanilla-gemini-v2:2, vanilla-opus-v2:2, spice, sniper, whale, creeper), 20 houses, 500 ms ticks, 6 s rounds,
map visible. "Paid" = starting cash minus cash when PLAYING starts. Up to 7 matches ran at once on an 8-core machine
(load ~10): the original and the port shared that load in every match.
Their binary: weak_bot built offline in the sandbox (`sandbox.sh build-go`), run as `--playing-ticks {T}` (the true
game length); the port with `playingTicks = T`, so both know T.

| match | map, ticks | original: mean score (rank), paid | port: mean score (rank), paid | spice score (rank) |
|---|---|---|---|---|
| m1 | finals40-01, 200 | 426,388 (17.0), 74.5 k | 446,549 (16.0), 72.7 k | 987,112 (2) |
| m2 | finals40-02, 300 | 462,573 (12.7), 76.7 k | 340,249 (18.3), 76.7 k | 995,852 (2) |
| m3 | finals40-03, 300 | 646,846 (17.0), 65.3 k | 853,408 (13.7), 63.0 k | 2,025,665 (1) |
| m4 | finals40-04, 300 | 380,685 (16.0), 73.3 k | 425,697 (15.0), 78.5 k | 1,542,926 (1) |
| m5 | finals40-05, 300 | 304,777 (15.0), 78.7 k | 374,872 (14.0), 80.7 k | 1,160,991 (1) |
| pooled (15 houses each) |  | 444,254 (15.5), 73.7 k | 488,155 (15.4), 74.3 k |  () |

Port minus original per match: +44 k on average (+9.9 %), sd 118 k over 5 matches (about ±33 % at 95 %): no
difference we can see. Every house of both kinds won exactly 2 stores, and the auction spend agrees to within 1 %
(several houses of both kinds paid the identical 62,516 / 74,472 / 81,259: the same snipe at high + 1). Rank is the
same (15.5 vs 15.4). Verdict: the port is a faithful stand-in for their bot; section 1's cost to spice stands.

- Limit: in `match` the untrusted rival shares the sandbox, /out and 127.0.0.1 with the game server, and
  arena.py's local ADMIN_SECRET is readable there, so a malicious rival could tamper with that local match and
  its logs (not with the host or the network). Nothing in the results suggests it did (server-side standings).
