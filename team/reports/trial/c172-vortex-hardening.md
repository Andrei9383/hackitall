# Card #172: vortex hardening for the Sunday final

Goal: finish first. Every change is judged by P(1st) and margin (our score minus the best rival's), on paired games
(same seeds in every arm, 100 games per room, 95 % intervals), worst room first. DNQ counts as 0.

## Sunday start command

    cd bot && go build -o spicebot ./cmd/bot
    ./spicebot --server https://THEIR_SERVER --api-key OUR_KEY --strategy auto --params params/vortex-sunday.json

`--strategy auto` picks vortex if `/game/state` lists every store's zones at the first auction poll. Otherwise it
plays spice with the built-in copy of `bot/params/rc2c-fix30.json`; `--spice-params FILE` overrides that file.
It decides once, logs `msg="auto strategy" pick=... why=...`, and never switches during the game.
`./spicebot --check` now prints `zones N of M list storeIds: --strategy auto would play vortex|spice`.

## What changed (all in `bot/internal/vortex`, `bot/cmd/bot`, `bot/internal/all`)

| change | default | in vortex-sunday | evidence |
|---|---|---|---|
| `--strategy auto` (vortex if zones known, else spice rc2c-fix30) | - | yes | h-s40g12 and h-pb20: auto is identical to spice game for game (h-s40g12 P1 0.72, vs vortex 0.38). Visible map: auto = vortex. Live engine: pick=vortex, 40 of 40 stores |
| params validation (no 0 / negative sigmas, steps, bufferAdjust...) | always | - | crash guard, `TestC172ParamsValidation` |
| `bellLookup` NaN / negative-index guard | always | - | crash guard, `TestC172BellLookupNaN` |
| `dpCache`: solveRoundDP tables reused while every input is unchanged (input hash) | off | on | identical bids and scores (test plus 2 games on a 66-store map). Hits about 1/3 of calls in sim; live there are more calls (every broadcast plus the snipe wake), so more hits |
| `cashGuard`: auction cash <= start cash minus our closed wins | off | on | no effect in sim (balance always fresh). Protects against a stale leaderboard balance |
| `fixInitLatch` (neon): map tiers recomputed until suppliers are known | off | on | no effect in sim |
| `fixAnyCash` (neon): anyCash decided before the rival loop | off | on | identical in every room (team order in sim never triggers it) |
| `firstLeadMs` 700: cold-RTT first snipe lead (spice DomFirstLeadMs) | 0 | 700 | sim: P1 within ±0.04 everywhere; margin −51k/−55k in s40g12 / x-s40g12 (n.s.). Kept as live insurance (#171: one answer arrived 145 ms late at 450 ms RTT) |
| `anchorFloorFrac` 0.03 (neon 1-credit trap) | 0 | 0.03 | vtx3-pb20 **+0.07 [+0.02, +0.12]**, +134k. Zero elsewhere |
| `despJitter` (neon: all-in desperate bid tied clones) | off | on | neutral everywhere |
| `claimFree0` 12 (one-store endings, see below) | 0 | 12 | over the other flags: x-pb20 **+0.06**, vtx3 +0.04 / **+123k**, pb20 +0.04; x-s40g12 −0.05 [−0.10, +0.00], s40g7 margin −50k (P1 −0.01) |
| `fixDeadEarly` (neon tick-2 all-rivals-dead) | off | **no** | bug confirmed by unit test, but the fix gains nothing in sim (all rooms ±0.01) and x-s40g12 −0.03 [−0.06, +0.00] |
| `lowCashNoShield` 12000 (cash cliff, neon) | 0 | **no** | harmful: sv2 −0.07 P1 / −245k, pb20 −84k vs vortex |

## Placement: vortex-sunday vs vortex (#165) vs spice rc2c-fix30

Batch "final" (league#10683-10695, seed 172100, 100 paired games per room). The vortex column is bit-identical to
the earlier batches on the same seeds. Rooms are sorted by vortex-sunday's P(1st), worst first.

| room (worst sunday P1 first) | fix30 P1 / margin | vortex P1 / margin | vortex-sunday P1 / margin | sunday - fix30: dP1 / dmargin | sunday - vortex: dP1 / dmargin | 1-store fix30/vtx/sun | DNQ | panics sun |
|---|---|---|---|---|---|---|---|---|
| vtx3-pb20 | 0.20 / -437k | 0.23 / -504k | 0.24 / -354k | +0.04 [-0.08, +0.16] / +83k [-69, +236] | +0.01 [-0.09, +0.11] / +150k [+32, +268] | 4/16/6 | 0/0/0 | 0 |
| x-pb13 | 0.38 / -192k | 0.47 / -145k | 0.48 / -79k | +0.10 [-0.02, +0.22] / +113k [-118, +344] | +0.01 [-0.06, +0.08] / +65k [-34, +164] | 0/1/1 | 0/0/0 | 0 |
| x-s40g12 | 0.68 / +210k | 0.67 / +184k | 0.59 / +105k | -0.09 [-0.22, +0.04] / -105k [-249, +38] | -0.08 [-0.17, +0.01] / -79k [-168, +9] | 0/0/0 | 0/0/0 | 0 |
| x-pb20 | 0.40 / -141k | 0.60 / +51k | 0.68 / +141k | +0.28 [+0.16, +0.40] **+** / +282k [+166, +397] | +0.08 [-0.01, +0.17] / +90k [+16, +163] | 1/3/0 | 0/0/0 | 0 |
| pb17 | 0.69 / +376k | 0.80 / +567k | 0.78 / +567k | +0.09 [-0.03, +0.21] / +190k [-2, +383] | -0.02 [-0.08, +0.04] / -0k [-118, +118] | 0/0/0 | 0/0/0 | 0 |
| b60-s40g12 | 0.93 / +829k | 0.83 / +580k | 0.82 / +502k | -0.11 [-0.19, -0.03] **-** / -326k [-518, -134] | -0.01 [-0.06, +0.04] / -77k [-194, +39] | 0/0/0 | 0/0/0 | 0 |
| t300-pb20 | 0.67 / +115k | 0.85 / +219k | 0.86 / +230k | +0.19 [+0.08, +0.30] **+** / +115k [+36, +195] | +0.01 [-0.06, +0.08] / +11k [-44, +66] | 1/2/0 | 0/0/0 | 0 |
| pb13 | 0.87 / +1110k | 0.87 / +1007k | 0.88 / +1014k | +0.01 [-0.07, +0.09] / -96k [-293, +101] | +0.01 [-0.03, +0.05] / +7k [-85, +100] | 0/0/0 | 0/0/0 | 0 |
| pb20s | 0.73 / +225k | 0.89 / +459k | 0.91 / +464k | +0.18 [+0.07, +0.29] **+** / +239k [+109, +369] | +0.02 [-0.05, +0.09] / +5k [-83, +92] | 1/2/0 | 0/0/0 | 0 |
| sv2 | 0.94 / +702k | 0.91 / +722k | 0.91 / +728k | -0.03 [-0.11, +0.05] / +26k [-87, +140] | +0.00 [-0.04, +0.04] / +6k [-50, +61] | 0/0/0 | 0/0/0 | 0 |
| s40g12 | 0.83 / +600k | 0.95 / +895k | 0.93 / +818k | +0.10 [+0.02, +0.18] **+** / +219k [+68, +370] | -0.02 [-0.06, +0.02] / -76k [-150, -2] | 0/0/0 | 0/0/0 | 0 |
| s40g7 | 0.91 / +618k | 0.95 / +719k | 0.93 / +646k | +0.02 [-0.05, +0.09] / +28k [-102, +157] | -0.02 [-0.07, +0.03] / -73k [-133, -13] | 0/0/0 | 0/0/0 | 0 |
| pb20 | 0.73 / +216k | 0.88 / +477k | 0.94 / +496k | +0.21 [+0.11, +0.31] **+** / +280k [+145, +415] | +0.06 [-0.01, +0.13] / +19k [-73, +111] | 1/2/0 | 0/0/0 | 0 |

Reading:
- Against spice rc2c-fix30, vortex-sunday is significantly better in pb20, pb20s, x-pb20, s40g12 and t300-pb20, and
  even in pb13, sv2, s40g7, pb17, x-pb13 and vtx3. It is worse in b60-s40g12 (60k starting cash on a soft map:
  −0.11, the known vortex weakness, also −0.10 for plain vortex) and x-s40g12 (−0.09, n.s.). DNQ 0, panics 0.
- Against vortex (#165): no room loses P(1st) significantly. Gains are x-pb20 +0.08, pb20 +0.06, vtx3 margin
  +150k (significant), and one-store endings 16 to 6 (vtx3) and 2-3 to 0 (pb20 family). Costs are x-s40g12 −0.08
  [−0.17, +0.01] and margin −73k / −76k in s40g7 / s40g12 (P(1st) −0.02). The singles put those costs on
  `firstLeadMs` (x-s40g12 −0.04, s40g12 −51k) and `claimFree0` (x-s40g12 −0.05, s40g7 −50k).
- Worst rooms by P(1st): vortex-sunday 0.24 / 0.48 / 0.59 (vtx3, x-pb13, x-s40g12); vortex 0.23 / 0.47 / 0.60;
  fix30 0.20 / 0.38 / 0.40. **Ship `--strategy auto --params bot/params/vortex-sunday.json`.** If the team weighs
  the s40 maps more than the pb20 family, `--strategy auto` without `--params` is plain vortex plus the crash guards.

## Live engine (arena/remote/remote.py, s40 map, s40:g12 field, 120 ticks, latency 150-250 ms + bursts)

Arm: `--strategy auto --params bot/params/c172/auto-all.json` (all flags, including the two rejected ones; the final
file only drops flags). auto picked vortex at the first auction poll (40 of 40 stores with zones). **Rank 1, 695,230
vs field best 502,408**, 2 stores. 3 bids: 1 BID_TOO_LOW, 2 OK; server-side landing lead 271 / 245 ms; 0
ROUND_EXPIRED. 119 of 119 ticks, 0 x 429, 0 reconnects, 0 errors. It entered PLAYING with 3,500 again (two stores
at 48.5k + 48.0k) and ended with a balance of 680,732. `remote.py stop`: nothing left running.

## Cash cliff

Not a latency bug. The 3,500 left at tick 0 is `minWCReserve` (3,500): the DP bid the whole spendable amount on
slot 2, in sim as well as live. Live it recovered both times (#171 and here). The obvious fix, never shielding
below 12k cash, costs placement (table above), so the reserve is unchanged. `cashGuard` closes the only
latency-specific path, where the balance has not yet caught up with a close.

## CPU per decision

solveRoundDP on a 66-store map (`maps/suite/dead-weight.json`), 20 houses, 1 worker: max 0.9-1.5 ms per call (115
calls per auction). With `dpCache` the snipe wake-up reuses the tables when nothing changed since the last
broadcast. CPU is not a risk.

## One-store endings (item 4)

Diagnosis (all 39 one-store games of #171 replayed locally): the DP's pass value stays optimistic, about 1.0M for
passing against 0.73-0.83M for winning a store at the minimum bid. Meanwhile every premium round clears above
what vortex can pay. Two paths:
- Holding 0 into the desperate rounds (23 of 39): it wins round 36-40 all-in (about 98k), so nothing is left for
  slot 2. Usually rank 17-19.
- Slot 1 won, then no slot 2 (14): it passes free stores while waiting for a premium one, then loses the late
  premium rounds to rivals who hold 0.

Fix: `claimFree0` = 12. While holding 0 with 12 or fewer stores left, claim an unbid round at the base, at snipe
time with jitter. One-store endings dropped (pb20 3 to 0, pb20s 3 to 0, x-pb20 3 to 0, vtx3 13 to 6). The same
claim while holding 1 store (`claimFree1`) costs pb20 −0.125 in local runs, so it was not added.

## Reproduce

    lab submit 172 --run league --cmd "python3 team/reports/trial/c172_place.py --games 100 --seed 172100 \
      --arms spice@params/rc2c-fix30.json,vortex,vortex@params/vortex-sunday.json" --grid scen=pb20,... --cpus 4
    python3 team/reports/trial/c172_place.py --pool <lab logs>
    python3 arena/remote/remote.py run --tag t --ticks 120 --params bot/params/vortex-sunday.json \
      --bot-flag strategy=auto --latency 150-250

Runs: league#10638-10651 (singles; 7 rooms cancelled by a later submit and redone as #10665-10671), #10652-10664
(first candidate), #10672-10682 (claim), #10683-10695 (final).
