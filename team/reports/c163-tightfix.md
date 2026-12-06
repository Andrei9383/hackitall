# Card #163: TightFix, the fixes from neon's review of #153 (TightSupply)

**Params file: `bot/params/c163-tight.json`** = `{"tightSupply": true, "tightFix": true}`. Both params are off by
default. Adaptive decay (`"tightDecayMax": 8` on top) was measured and rejected, so it has no params file.
`TightFix false` is #153 as merged. With default params, and with `c153-tight.json`, the build gives identical scores to
main (3 pb20 games x 2 param sets, same scores to the unit).

## Findings: each one checked with a test before any fix

Tests: `bot/internal/spice/tight_test.go`, `TestTightFix*` and `TestTightAdaptiveDecay`. Each test runs the
`c153-tight` behaviour (the bug) and the `c163-tight` behaviour (the fix).

| # | claim (neon, turn 5 part A) | verdict | evidence (test) | fix (TightFix) |
|---|---|---|---|---|
| A1 | several tight tranches missing at the cap on one tick double the avoidance once each | **real** (main has it too) | 5 cap misses on one tick: 48-tick spell, avoidN 5 (main: 3 same-tick misses give a 12-tick spell). The untagged queue a restart sees at once does the same | the spell doubles at most once per drill per tick |
| A2 | pc == listed + 1 (game 20's 19-drills, pc 20): avoidN never resets | **not as stated**; **a related latch is real** | pc = listed + 1: the cap miss arms the learned bump (premium 0 < MaxPremium 2), and its decay resets avoidN after 10 clean ticks. Real latch: a miss at a premium >= MaxPremium (tick 0: listed + Tick0Premium 3, or 4 in sunday-rc2a) never arms a bump, so avoidN never resets. A cap miss 119 clean ticks later got a 24-tick spell | avoidN resets TightMissTicks after the last spell ends without a miss, on every drill |
| A3 | the tight premium freezes while the drill is not tight; it decays one step per call | **real** | bump 3, then 60 ticks not tight, then tight again: offer 20 instead of 18. After 6 ticks with no call: 20 instead of 18 | decay by the ticks elapsed, every drill on every call |
| A4 | an untagged miss (tick 0, a restart) takes the old doubling path | **real**: by design in #153, but the design was wrong | an untagged miss below the cap on a tight drill: 3-tick avoidance plus the learned bump | a miss on a drill listed below pc takes the tight path whether or not the contract was signed as tight (drills at or above pc keep the old path) |
| A5 | maxDur < 10 multiplies the contract count (the server allows 5,000) | **partly real** | pb20, T=500, cap 5 (4 games): main 1,195 contracts/game, c153 2,240, c163 1,280. That is under 5,000 per game, and over 5,000 across 3 games only if the cap spans games (`GameStateService.reset()` deletes every contract, so it probably does not). Cap 10: 707 / 947 / 1,143 | no tight split when the duration cap < TightMinDur (10) |
| A6 | clearingPrice panics with no suppliers | **not real** | `supply()` returns before `cancels()`/`noteMiss` when no drills are in view; Act with no suppliers and a tagged queued contract does not panic | none (documented in the comment) |
| sawtooth | a rival holding a price: decay walks us back under it | **real**, but fixing it costs score | rival fixed at 19 on an 18-drill (pc 22): 34 misses in 100 ticks (c153 and c163) | `tightDecayMax 8`: 13 misses (the period goes 2 -> 4 -> 8 on repeated misses at one offer, and back to 2 after TightMissTicks + period clean ticks). **Rejected**: it scores lower (table below). The premium it keeps is idle most of the time, as in #95 |

## Measurement

Paired total score, lab, same seeds per arm. Each cell is % change ± 95 % CI. League rooms use LAB_GAME lines via
`team/reports/c153/labpair.py`. The gauntlet is card #139's `tune --variants` on `sunday-all.json` (heldout 140,
jitter 10, clock skew 10), pooled with `bot/tune/gauntlet/agg.py`; its harness was in a TEMP commit, reverted. adapt =
c163 + tightDecayMax 8.

| cell | n | c153 vs main | **c163 vs main** | adapt vs main | **c163 vs c153** | adapt vs c153 |
|---|---|---|---|---|---|---|
| trialfield-pb20 | 200 | +0.10 ± 0.11 | +0.08 ± 0.10 | +0.04 ± 0.11 | -0.02 ± 0.04 | -0.06 ± 0.08 |
| trialfield-pb20-stress | 200 | +1.57 ± 0.38 | **+1.66 ± 0.38** | +1.33 ± 0.36 | +0.09 ± 0.17 | -0.23 ± 0.23 |
| s40-g12 stress (#152 room-params) | 200 | +5.93 ± 0.39 | **+6.22 ± 0.39** | +5.26 ± 0.38 | **+0.27 ± 0.25** | -0.63 ± 0.30 |
| trialfield-pb13 | 100 | +2.10 ± 0.39 | **+2.19 ± 0.42** | - | +0.09 ± 0.19 | - |
| gauntlet T=500 | 420 | +2.43 ± 0.63 | **+2.38 ± 0.61** | +2.26 ± 0.60 | -0.04 ± 0.31 | -0.16 ± 0.34 |
| gauntlet T=400 | 140 | +1.65 ± 0.76 | +1.44 ± 0.74 | +1.42 ± 0.64 | -0.21 ± 0.52 | -0.23 ± 0.54 |
| gauntlet T=600 | 140 | +2.56 ± 0.99 | +2.45 ± 0.87 | +2.03 ± 0.83 | -0.11 ± 0.44 | -0.52 ± 0.52 |

Runs: league#9991-10006 (pb20 and pb20-stress), #10015-10017 (pb13), #10104-10111 (s40 stress; #10007-10014
failed on a relative room-params path), tune#10018-10022. Against main, c163 meets D17's gauntlet gate: T=500 interval
above 0, no room with a significant loss, 400/600 not worse. Against c153, two of 36 rooms come out nominally below
zero at n=12 (f40/mixed -2.7 ± 1.7, s1/t24 -0.2 ± 0.2). With 36 rooms that is about what chance alone gives, and the
overall result is flat.

Mechanism, local pb20-stress, 6 games (`ab.py` and the bot's report counters). Per game, drill placements skipped
because a cheap drill was avoided: main 11.7, c153 17.7, **c163 11.7**. Tight misses at the cap: 15.2 -> 13.8.
Contracts: 191 / 281 / 279. Unit cost: 19.09 / 19.06 / 19.07. On pb20 the cheap drills (18-21) are close to pc, so
tight supply buys little there; the gains are in the stress rooms.

Short duration cap (A5), pb20 at T=500, 4 local games per arm, contracts per game. Cap 5: main 1,195, c153 2,240,
c163 1,280. Cap 10: 707 / 947 / 1,143. Scores are equal within noise.

## Recommendation

Use `c163-tight.json` wherever `c153-tight.json` is used now. It fixes the confirmed faults (avoidance doubling once
per contract, the avoidN latch, the frozen premium, untagged misses, the contract count under a short cap) at no
measurable score cost: -0.04 ± 0.31 on the gauntlet, +0.27 ± 0.25 on the s40 stress. It keeps all of #153's gain over
main. Do not ship adaptive decay. The faults bite in rare states the sim produces seldom (restarts, short caps, rivals
parked at one price), so the case for the fix is robustness, not score.
