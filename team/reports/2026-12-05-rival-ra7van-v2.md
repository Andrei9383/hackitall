# Rival team "Ra7van" v2: their spicebot at 4847a8f, ported to the zoo (card #118)

Zoo names: `ra7van-v2` (their HEAD 4847a8f, config defaults of deed88b, which their README calls the tuned Sunday
config) and `ra7van-v2-cur` (the same with their previous valuation, configs/trial_cur.json). `ra7van` (#102,
ccc7270) is unchanged: on the same seeds it gives league output identical to main's.
Code: bot/internal/zoo/ra7van (the new behaviour is Params fields, off unless a v2 preset turns them on).

## TL;DR

- v2 costs spice **more than the old ra7van in every map-visible cell**. One copy (strong field, T=500): finals40
  −1.7 % [−3.7, +0.4] vs −0.4 %, likely −2.5 % [−5.2, +0.2] vs −1.7 %. Four copies: finals40 −4.2 % [−7.0, −1.5]
  vs −2.8 %, likely **−8.4 % [−11.6, −5.2]** vs −5.8 %. The v2 house itself is stronger: rank 5.5-6.1 vs 7.0-9.0,
  scoring 1.96-2.02 M vs 1.66-1.80 M, and it pays more for its stores (64-68 k vs 54-62 k).
- With the map hidden, v2 is no worse than the old version for spice: +0.1 % finals40, +2.0 % likely. Without
  zones[].storeIds it often ends with one store (1.52-1.76 stores, rank 12). The organizers' trial server runs an
  engine without storeIds; Sunday's is expected to have them.
- So v2 is added to the finals tune rooms: a new mix `ra7van` = `ra7van-v2:2` + the strong LLM field, weight 1,
  like the gta67 and rusher rooms. This shifts tune scores. bot/cmd/tune/rooms.go and its test have the change.
- Audit: the bot talks only to the game server it is given. Nothing phones home. Details in §3.
- Fidelity: 4 sandboxed matches against their original Python bot: port +2.7 % ± 9 %, same auction spend (§4).

## 1. Lab cells (spice's paired total-score change vs control; the Ra7van house's own numbers)

`team/reports/rival-v3/bench.py`, 128 games per room, the #102 seeds (s1 = 102100, g4 = 102400, s1T = 102150),
finals preset with the map visible unless stated, spice at f6e0b47 (= main a4b68ad for spice). Strong field = 1
rival copy + the strong LLM field; gauntlet = 4 copies. Lab runs #7364-7371.

| cell | room | spice total [95 % CI] | spice rank | rival rank | rival score | rival stores | rival paid |
|---|---|---|---|---|---|---|---|
| finals40, 1 copy, T500 | ra7van | −0.4 % [−2.2, +1.4] | 1.23 | 6.99 | 1.80 M | 1.99 | 54.0 k |
| | ra7van-v2 | −1.7 % [−3.7, +0.4] | 1.26 | 5.51 | 1.96 M | 1.98 | 64.2 k |
| | ra7van-v2-cur | −2.2 % [−4.2, −0.3] | 1.27 | 5.12 | 2.02 M | 1.99 | 64.2 k |
| likely, 1 copy, T500 | ra7van | −1.7 % [−3.9, +0.5] | 1.70 | 9.01 | 1.66 M | 1.99 | 61.9 k |
| | ra7van-v2 | −2.5 % [−5.2, +0.2] | 1.67 | 6.14 | 2.02 M | 1.93 | 68.4 k |
| | ra7van-v2-cur | −1.8 % [−4.4, +0.8] | 1.66 | 6.22 | 2.03 M | 1.91 | 68.2 k |
| finals40, 4 copies, T500 | ra7van | −2.8 % [−5.7, +0.1] | 1.27 | 8.19 | 1.77 M | 2.00 | 55.8 k |
| | ra7van-v2 | −4.2 % [−7.0, −1.5] | 1.26 | 7.11 | 1.94 M | 2.00 | 64.7 k |
| | ra7van-v2-cur | −3.7 % [−6.5, −1.0] | 1.23 | 7.48 | 1.88 M | 2.00 | 64.4 k |
| likely, 4 copies, T500 | ra7van | −5.8 % [−8.6, −3.0] | 1.80 | 9.08 | 1.70 M | 1.96 | 62.6 k |
| | ra7van-v2 | −8.4 % [−11.6, −5.2] | 1.83 | 6.95 | 2.01 M | 1.94 | 68.7 k |
| | ra7van-v2-cur | −9.1 % [−12.3, −5.9] | 1.83 | 7.21 | 1.96 M | 1.93 | 68.4 k |
| finals40, 1 copy, T400 | ra7van / v2 / v2-cur | −3.1 % / −3.5 % [−5.5, −1.4] / −2.3 % | | 7.3 / 5.4 / 5.8 | | | |
| finals40, 1 copy, T600 | ra7van / v2 / v2-cur | −2.1 % / −3.8 % [−6.2, −1.4] / −2.6 % | | 6.1 / 4.9 / 5.0 | | | |
| likely, 1 copy, T400 | ra7van / v2 / v2-cur | −2.0 % / −2.7 % [−5.2, −0.2] / −2.7 % | | 9.1 / 6.1 / 6.3 | | | |
| likely, 1 copy, T600 | ra7van / v2 / v2-cur | −1.5 % / −2.6 % [−5.2, +0.0] / −2.4 % | | 8.2 / 5.4 / 5.5 | | | |
| finals40, 1 copy, T500, map hidden | ra7van | +0.4 % [−1.5, +2.3] | 2.50 | 9.27 | 1.59 M | 2.00 | 57.5 k |
| | ra7van-v2 | +0.1 % [−2.0, +2.2] | 2.58 | 12.42 | 1.25 M | 1.52 | 66.1 k |
| likely, 1 copy, T500, map hidden | ra7van | +1.5 % [−0.9, +3.9] | 2.06 | 11.81 | 1.36 M | 1.97 | 68.4 k |
| | ra7van-v2 | +2.0 % [−0.2, +4.3] | 2.09 | 12.29 | 1.36 M | 1.76 | 70.1 k |

How to read v2 against the old version: each room is paired with the same control games. The gap between rooms is
the difference of their totals, but a CI for that gap needs the per-game rows, which stay on the worker. The gap
points the same way in all 10 map-visible cells, from −0.7 to −2.6 pp, and is largest with four copies on likely.
Spice's rank barely moves: v2 takes score from spice in games spice still wins.

## 2. What changed since #102 (ccc7270 → 4847a8f)

- Auction counter-strategies:
  - value arbitrage against the "sort by shelf + population" crowd (strength 0.8, clamped to [0.6, 1.4]);
  - early-round patience (0.5);
  - bid = the expected best rival bid + 1, from a rival bid model with a prior of 0.6 × balance;
  - monopoly denial (0.3);
  - rivals with little cash count for less (0.85).
- Valuation v2: a store's zone share raised to the power 0.5, and the store's value capped by its shelf.
- Queue-aware supply:
  - a contract stuck QUEUED for 2 ticks is cancelled and bought again elsewhere;
  - its drill counts as crowded for 8 ticks;
  - a queued contract counts as inflow only during its first 2 ticks.
- Every threshold is relative to the starting cash:
  - reserve 6 % per store, at most 35 % in all;
  - supplier premium 4 % of the price;
  - cash floor 2 %.
- Must-win once the house has no store after 40 % of the auction.
- Endgame = 5 % of the game.
- Fallbacks for servers that send no zones[].storeIds: zone membership learned from each round's store.

Left out of the port:
- the rating bounds widened from observed ratings (only matters with custom bounds);
- the product category read from the suppliers (core has one product);
- their cross-game zone cache (memory/<host>__zones.json);
- the `sorter` auction mode (not their default);
- the recorder (a separate tool that never decides anything).

## 3. Safety audit (read via `gh api` only, never cloned or installed)

- **Network:** the bot (spicebot/spicebot) talks only to the server URL it is given, through `requests` in
  transport.py: REST plus the SSE stream. No other host, no telemetry, no update check.
- **Files:**
  - logs in `log_dir`;
  - `memory/` inside the package: rival bid fractions, the learned snipe margin and aggressiveness, and since
    4847a8f a zone-membership cache keyed by the server host;
  - their config JSON.
- **Tools** (match, tournament, suite, chaos, launch_multi, scrimmage, recorder):
  - they start local servers and bots with `subprocess`;
  - they call `requests` against local or given servers only;
  - they read API-key files.
  - Nothing reaches a third party.
- The repo carries a CLAUDE.md written for their agents. It was read as data only.
- **Intel:** commit 4847a8f says the organizers' TRIAL server runs an older engine whose /game/state zones have no
  storeIds. Announced to the team (#359); our live driver already handles both cases (live/world.go).

Nothing in the port makes outside calls: it is core actions only.

## 4. Fidelity: their original vs the port, in the organizers' engine

Run locally on 2026-12-05, never on the lab, with team/reports/rival-fidelity (sandbox.sh match + fidelity.py):
the organizers' game server (local profile), their bot and ours all inside one bubblewrap sandbox (every namespace
unshared: network = loopback only, no home directory, empty /run /var /tmp, cleared environment). Before every match
the probe inside the sandbox printed "TCP/UDP/DNS to the outside all fail". No keys or secrets of ours went in.
Each match: 3 houses of their original, 3 of our port, 14 zoo houses (vanilla-gemini-v3:3, vanilla-opus-v3:3,
vanilla-gemini-v2:2, vanilla-opus-v2:2, spice, sniper, whale, creeper), 20 houses, 500 ms ticks, 6 s rounds,
map visible. "Paid" = starting cash minus cash when PLAYING starts. Up to 7 matches ran at once on an 8-core machine
(load ~10): the original and the port shared that load in every match.
Their package: spicebot/spicebot at 4847a8f, run with the system Python 3.14 and `requests` 2.34 from the read-only
/usr (nothing installed). Because their bot writes `memory/` next to its package, a small launcher of ours copies
the package into the sandbox's own tmpfs per house (`/tmp/r7-<key>`) and runs `python3 -m spicebot --server …
--api-key … --log-dir …` there, with their default config (no `--config` = their tuned Sunday defaults). Every
house starts with an empty memory, as the port does.

| match | map, ticks | original: mean score (rank), paid | port: mean score (rank), paid | spice score (rank) |
|---|---|---|---|---|
| r1 | finals40-11, 300 | 976,117 (7.0), 97.3 k | 924,910 (8.0), 97.5 k | 1,799,623 (1) |
| r2 | finals40-12, 300 | 938,121 (12.7), 77.5 k | 1,017,067 (10.0), 62.6 k | 1,354,574 (2) |
| r3 | finals40-13, 300 | 889,669 (11.7), 97.6 k | 918,631 (9.7), 97.8 k | 1,611,185 (2) |
| r4 | finals40-14, 300 | 1,066,868 (8.7), 97.7 k | 1,114,815 (5.7), 97.6 k | 1,991,366 (1) |
| pooled (12 houses each) |  | 967,694 (10.0), 92.5 k | 993,856 (8.4), 88.9 k |  () |

Port minus original per match: +26 k on average (+2.7 %), sd 56 k over 4 matches (about ±9 % at 95 %): no
difference we can see. Auction spend matches in r1, r3 and r4 to within 0.5 %; in r2 the port paid 15 k less for
the same two stores. One original house won a single store (r1); every port house won two. Verdict: the v2 port
is a faithful stand-in, at most slightly stronger than the original, so section 1 (v2 costs spice more than the
old ra7van) is not an artifact of the port.
