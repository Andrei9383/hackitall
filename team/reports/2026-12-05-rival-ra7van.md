# Rival team "Ra7van": their public spicebot, ported to the zoo (card #102)

Source: github.com/Ra7van/HackITall, Python package `spicebot/spicebot`, read at **ccc7270** (2026-12-05 15:17
local; the strategy code is unchanged since ce74410, 14:21). Port: `bot/internal/zoo/ra7van` (zoo names `ra7van`,
`ra7van-r2`, `ra7van-share45`, `ra7van-share65`, `ra7van-snipe150`, `ra7van-snipe400`, `ra7van-aggr`; the package
comment lists every approximation). Benchmarks: `team/reports/rival-v3/bench.py` (as #103), paired with a control
room on the same games, 128 games per cell, fresh seeds 102100+, T=500 unless stated, DNQ 0 everywhere.

## TL;DR

- **A careful but mid-pack bot.** An MPC pricer (16-price grid, forward model of the zone with the engine's
  rating rules, two rival scenarios), a marginal-value auction with a cash cap and one late snipe, and a
  three-tranche contract ladder. In our strong 20-house field it ranks **~7 of 20 (finals40) and ~9 (likely)**,
  below covaliu (~4) and around the vanilla-*-v3 bots.
- **What it costs spice (paired TOTAL score, 95 % interval):**
  - one house (Sunday's case), strong field: **-0.4 % [-2.2, +1.4] finals40, -1.7 % [-3.9, +0.5] likely**: noise.
    For scale, a vanilla-gemini-v3 house in the same seat: +1.8 % / -1.0 %.
  - four houses, gauntlet field: **-2.8 % [-5.7, +0.1] finals40, -5.8 % [-8.6, -3.0] likely**; with jitter 150 ms +
    clock skew 100 ms: +1.4 % [-1.6, +4.5] / -2.4 % [-5.4, +0.7].
  - one house at T = 400 / 600: -3.1 % / -2.1 % (finals40), -2.0 % / -1.5 % (likely).
  - covaliu, same cells (#103): -3.8 % / -3.7 % for one house, -15.7 % / -5.8 % for four. Ra7van is the smaller
    threat by a factor of 2-5.
- **Why it is harmless to spice:** its auction cap is a cash share (55-75 % of free cash for store 1), so it
  never outbids spice on a top store; it wins the 25-32 k middle stores (paid 54-64 k for two stores vs spice's
  ~80 k) and spice keeps both slots (2.00 stores, rank ~1.2 finals40 / ~1.7 likely).
- **The port was checked against their original code in the real engine** (section 3): same field, same map,
  three houses of each; scores, revenue, contracts and prices agree within noise, and identical states give
  identical bids.

## 1. Lab cells (spice's paired change vs control; the Ra7van houses' own numbers)

| cell | room | spice change | spice rank | Ra7van score | Ra7van rank | stores | paid |
|---|---|---|---|---|---|---|---|
| strong, 1 copy, finals40 (#6861) | ra7van | -0.4 % [-2.2, +1.4] | 1.23 | 1.80 M | 6.99 | 1.99 | 54.0 k |
| | ra7van-r2 | -0.5 % [-2.3, +1.4] | 1.20 | 1.79 M | 7.10 | 1.99 | 54.4 k |
| | vanilla-gemini-v3 (reference) | +1.8 % [+0.1, +3.5] | 1.26 | 1.65 M | 8.20 | 1.93 | 56.7 k |
| strong, 1 copy, likely (#6862) | ra7van | -1.7 % [-3.9, +0.5] | 1.70 | 1.66 M | 9.01 | 1.99 | 61.9 k |
| | ra7van-r2 | -2.2 % [-4.4, -0.1] | 1.75 | 1.64 M | 9.21 | 1.98 | 63.5 k |
| | vanilla-gemini-v3 (reference) | -1.0 % [-3.8, +1.9] | 1.84 | 2.10 M | 5.87 | 1.96 | 49.9 k |
| gauntlet, 4 copies, finals40 (#6852) | ra7van | -2.8 % [-5.7, +0.1] | 1.27 | 1.77 M | 8.19 | 2.00 | 55.8 k |
| | ra7van-r2 | -3.0 % [-5.3, -0.7] | 1.24 | 1.78 M | 8.14 | 2.00 | 55.8 k |
| gauntlet, 4 copies, likely (#6853) | ra7van | -5.8 % [-8.6, -3.0] | 1.80 | 1.70 M | 9.08 | 1.96 | 62.6 k |
| | ra7van-r2 | -6.2 % [-8.9, -3.5] | 1.89 | 1.69 M | 9.28 | 1.94 | 63.0 k |
| 4 copies + jitter, finals40 (#6863) | ra7van | +1.4 % [-1.6, +4.5] | 1.15 | 1.73 M | 8.56 | 1.95 | 54.4 k |
| 4 copies + jitter, likely (#6864) | ra7van | -2.4 % [-5.4, +0.7] | 1.76 | 1.73 M | 8.91 | 1.95 | 61.7 k |
| 1 copy, T=400 / 600, finals40 (#6865) | ra7van | -3.1 % / -2.1 % | 1.20 / 1.21 | 1.41 / 2.26 M | 7.33 / 6.13 | 2.00 | 55.0 k |
| 1 copy, T=400 / 600, likely (#6866) | ra7van | -2.0 % / -1.5 % | 1.70 / 1.69 | 1.31 / 2.04 M | 9.13 / 8.16 | 2.00 | 63.7 k |

Variants (four copies, gauntlet field): the knobs a later round of theirs could turn do not make it dangerous.
share45 is the mildest for spice (-1.4 % / -4.3 %), aggr the worst on likely (-8.9 % [-12.3, -5.6]); snipe150
(a 150 ms snipe margin) loses rounds to ROUND_EXPIRED and gets 1.6-1.7 stores (rank ~10-11).

## 2. What the bot does

See the package comment of `bot/internal/zoo/ra7van/params.go` (auction, pricing, supply, estimators, and the
approximations of the port: deterministic MPC cost model instead of the wall clock, contracts assumed accepted
when sent, no cross-game memory; ra7van-r2 stands for a later round).

## 3. Fidelity: their original Python bot vs our port, in the organizers' engine

Run once, locally, never on the lab: the organizers' game server (local profile) and every bot inside a bubblewrap
sandbox with all namespaces unshared (network = loopback only, no home directory, empty /run /var /tmp, cleared
environment); a probe inside the same sandbox before each match confirmed TCP/UDP/DNS to the outside fail. Only
their `spicebot/spicebot` package was copied in. Each match: 3 houses of their Python bot, 3 of our `ra7van`, 14
zoo houses (vanilla-*-v3/v2, spice, sniper, whale), 20 houses, finals40 maps, 1 s ticks, 6 s rounds.

| match | map, ticks | Python: mean score (rank) | Go port: mean score (rank) | field mean |
|---|---|---|---|---|
| m1 | finals40-01, 200 | 549,416 (16.3) | 554,013 (16.7) | 759,869 |
| m2 | finals40-02, 300 | 662,059 (13.3) | 717,491 (11.0) | 789,706 |
| m3 | finals40-03, 300 | 1,295,597 (9.7) | 1,296,144 (9.7) | 1,281,754 |
| m4 | finals40-04, 300 | 842,793 (10.3) | 848,640 (9.7) | 820,402 |
| m5 | finals40-05, 300 | 780,527 (9.3) | 665,322 (12.3) | 708,191 |
| pooled (15 houses each) | | 826,079, rank 11.80 | 816,322, rank 11.87 | |

Go minus Python per match: -9.8 k on average (-1.2 %), sd 63 k over 5 matches (about +-9 % at 95 %): no
difference we can see. The spread between houses of the SAME kind in one match is larger (m5: Python 583-912 k):
which stores a house wins decides most of its score. Pooled per house: 2.00 stores each, mean shelf price 39.3 vs
40.9, revenue 1.90 M vs 1.76 M and contract spend 1.24 M vs 1.09 M (the port buys and sells a little less; m5
carries most of it).

Same-state bids (rounds where a Python house and a Go house both still had no store): **24 of 27 identical to the
unit**; in the other 3 (all in m2/m3) the port bid ~5 % higher (cap x 1.0 vs their cap x 0.95). Cause: their
aggressiveness rises by 0.05 after each round closed by an overbid in its last 700 ms, timed by SSE receipt; the
port times the change at the strategy call, later, so it can count more late overbids and reach 1.0 sooner. The
port is at most slightly more aggressive than the original, so section 1 overstates its cost to spice, if anything.
Verdict: the port is a faithful stand-in for their bot.
