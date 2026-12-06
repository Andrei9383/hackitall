# Card #181: independent verification of #174 (vortex-c174)

Seed 181100 (fresh), 100 paired games per room (collapse rooms: seed 181200, 200 games). Harness:
`team/reports/trial/c180_place.py` (c174_place.py + new rooms + `--dumpstat`). Runs: league#11052-11069,
dumps#11070-11079, collapse#11119-11120, league2#11121-11134, sim#11080.

## Harness audit (c174_place.py)
- Pairing OK: league game i = seed+i for map, seating, latencies and strategy seeds; arms differ only in our params.
- Our seat runs the file: `strategy@file` is read by league, vortex decodes with DisallowUnknownFields; our house is
  always `vortex-1` (room-swap copies are numbered from 2). base-c179.json == main's vortex-sunday.json.
- P1 / margin / t-CI on paired differences are computed correctly.
- Report problem: the 16-room headline table (batches 1-2) compares against card/174's vortex-sunday, which had NO
  starveNoShield. Only the 6 batch-3 rooms compare against base-c179. safe-b2d.json also lacks starveNoShield.
- Vortex's report has no dump counter: dump rate measured from league --trace (our store price < cheapest supplier).

## Fresh seed, cand = vortex-c174 vs base-c179 (d = paired diff, 95% CI)
| room | base P1/margin | cand P1/margin | dP1 | dMargin | safe-b2d dP1 / dMargin |
|---|---|---|---|---|---|
| pb20 | .88 / +380k | .88 / +524k | +.00 [-.03,+.03] | +143k [+111,+175] | -.02 / +39k |
| pb17 | .77 / +578k | .88 / +1064k | +.11 [+.05,+.17] | +486k [+395,+576] | +.04 / +114k |
| pb13 | .89 / +1060k | .91 / +1400k | +.02 [-.01,+.05] | +341k [+265,+416] | +.00 / +70k |
| s40g12 | .91 / +777k | .94 / +949k | +.03 [-.01,+.07] | +172k [+116,+228] | +.00 / +38k |
| s40g7 | .92 / +663k | .93 / +770k | +.01 [-.02,+.04] | +107k [+73,+140] | +.00 / +21k |
| sv2 | .93 / +834k | .93 / +878k | +.00 [-.04,+.04] | +43k [-5,+92] | -.01 / -5k |
| x-s40g12 | .67 / +265k | .72 / +336k | +.05 [-.01,+.11] | +71k [+34,+108] | +.00 / +9k |
| vtx3-pb20 | .27 / -348k | .30 / -308k | +.03 [-.03,+.09] | +40k [+14,+66] | -.02 / -9k |
| t26 (new) | .93 / +905k | .95 / +1282k | +.02 [-.01,+.05] | +377k [+300,+453] | +.01 / +71k |
| t24 (new) | .88 / +1081k | .96 / +1887k | +.08 [+.03,+.13] | +805k [+696,+915] | +.02 / +144k |
| sunday-finals40 (new) | .95 / +981k | .95 / +1057k | +.00 [-.03,+.03] | +76k [-9,+161] | +.00 / -24k |
| sunday-triallike (new) | .99 / +903k | .99 / +885k | +.00 | -18k [-45,+10] | +.00 / -15k |
| diverse-finals40 (new) | .52 / +21k | .52 / -41k | +.00 [-.06,+.06] | **-62k [-120,-5]** | -.03 / -154k |
| diverse-likely (new) | .46 / -227k | .40 / -217k | -.06 [-.12,+.00] | +9k [-58,+77] | +.01 / -34k |
DNQ 0 and panics 0 in every room and arm.

## Price-follower / counter-dump stress (pb20, s40g12 with rivals swapped)
fol = trial-regular/stefan/andrei-pb20b (pb20) or andrei x3/gta67/teamd (s40) -> creeper/follower (follow price down to
~1.05x cost). cd = delayed-dump-pin + spice dumpShield (bot/params/c180/spice-shield.json).
| room | base P1/margin | cand P1/margin | dP1 | dMargin |
|---|---|---|---|---|
| fol-pb20 | .89 / +660k | .92 / +851k | +.03 [-.00,+.06] | +191k [+149,+234] |
| fol-s40g12 | .93 / +894k | .92 / +1039k | -.01 [-.05,+.03] | +145k [+80,+210] |
| cd-pb20 | .52 / +7k | .52 / +71k | +.00 [-.07,+.07] | +63k [+27,+100] |
| cd-s40g12 | .32 / -331k | .34 / -313k | +.02 [-.06,+.10] | +18k [-44,+80] |
Dump trigger (30 traced games/room): cand prices below cost in 25-30 of 30 games in every room (deep dump <= 0.5x cost
in the same games), ~30-50 store-ticks per game, first around tick 55-80. base: 0-8 of 30 games.

## starveNoShield collapse (scout #631): f40/adversarial and lik/covaliu lineups, 200 games, seed 181200
| arm | f40adv collapses (<10% of winner) | f40adv P1 / margin | likcov collapses | likcov P1 / margin |
|---|---|---|---|---|
| pre179 | 1 | .905 / +941k | 1 | .590 / +128k |
| base-c179 | **8** | .905 / +919k | 0 | .590 / +146k |
| vortex-c174 | 1 | .930 / +1042k | 0 | .585 / +71k |
| c174-nostarve | 1 | .930 / +1038k | 0 | .585 / +61k |
| safe-b2d | 1 | .890 / +971k | 0 | .585 / +84k |
The single remaining collapse (game 76) hits every arm: map/auction, not the PLAYING knobs. Confirms scout: base-c179
collapses 8/200 vs 1/200. likcov: c174 arms lose margin vs pre179 (-57k [-100,-14], nostarve -66k [-98,-35]).
c174-nostarve vs pre179 (seed 181100, 14 rooms) is near-identical to vortex-c174 vs base (often byte-equal scores):
P1 +0.00..+0.11, margin positive everywhere except diverse-finals40 (-26k [-92,+41]); sunday-finals40 +91k [+3,+179].
fastCapProbe+smartDeadRival off: no material difference (within +-0.02 P1, df40 -44k worse).

## Real engine (arena/rehearse.py, 220 ticks, auto + vortex-c174, sim#11080)
Rank 1 in faults, calm and calm-b. Price writes of 1 accepted (3 x price=1, store 42, ticks 34-53: the dump fired
live). 0 PRICE WRITE REFUSED except 7 RATE_LIMITED during the injected 429 burst. Tick event -> strategy call median
106 ms, p95 139 ms. No panics. rehearsal_pass=0 only from no_blind_queue (also failing in the calm match: known
#117 WARN-not-FAIL issue, not #174).

## Recommendation
Adopt c174-nostarve (bot/params/c180/c174-nostarve.json) over base-c179, or vortex-c174 if the team prefers
the reviewed file: in these rooms they are the same bot, both are free of the f40 collapse, and both beat pre179/base.
Do not keep base-c179 (8/200 collapses). Caveats: the gain is in margin; P1 is significant only in pb17/t24. In the
diverse rooms and lik/covaliu the c174 arms are flat or lose margin (df40 -62k, likcov -57k).
