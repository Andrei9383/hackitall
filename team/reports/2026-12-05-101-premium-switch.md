# Supply premiums only where priority pays (card #101): a tick-0 map switch, not a per-contract value cap

Question (follow-up of #95): #95 dropped the flat supply premiums (+5.8 % at T=500 on finals40), but on two
supply-stress maps the flat premium is what wins the drill race (`starved` -50 % at T=500, `avg-trap-low` -51 % at
T=50). Can spice pay a premium only where being first is worth it, and keep both?

Short answer: **yes, with the simple design; the "value of priority" design does not work.** `premSwitch`
(`bot/params/c101-switch.json`) reads the map once at the first supply call and keeps the pre-#95 premiums (offer +1,
busy +2, learned up to +6) for the whole game only when supply is the binding constraint: the drills' total capacity
is below what the served population buys at the monopoly price, or the cheap capacity is a sliver (the clearing
drill is further above the cheapest drill than below the reservation price). It fires on exactly 2 of the 84 suite
maps (starved, avg-trap-low), so everywhere else it is **bit-identical to #95's default** (finals40 1024/1024
room-games identical at every T, likely 512/512, the 21 rooms 672/672), and on the two stress maps it recovers as much as the pre-#95
premiums, or more:

| map (rank of 20, mean over 3 rooms) | T | #95 default | **premSwitch** | pre-#95 (c95-pre) |
|---|---|---|---|---|
| starved, seed 98000 | 50 | 10.2 | **8.2** | 8.6 |
| starved, seed 98000 | 500 | 10.6 | **7.3** | 6.5 |
| starved, seed 101600 (fresh) | 50 | 11.1 | **8.4** | 8.7 |
| starved, seed 101600 (fresh) | 500 | 10.9 | **7.9** | 7.9 |
| avg-trap-low, seed 98000 | 50 | 6.3 | **2.8** | 2.9 |
| avg-trap-low, seed 98000 | 500 | 4.5 | **4.0** | 4.5 |
| avg-trap-low, seed 101600 (fresh) | 50 | 6.3 | **2.1** | 2.2 |
| avg-trap-low, seed 101600 (fresh) | 500 | 4.5 | **4.1** | 4.6 |

A dedicated fresh cell on the two maps (64 games per map x 3 rooms, seed 101800) confirms it with tight intervals:
the switch gains +123 % [109, 136] at T=50 and **+35 % [26, 43] at T=500** over #95's default (ranks: starved
10.0 -> 6.9, avg-trap-low 4.8 -> 4.2 at T=500), and is **better than the pre-#95 premiums** on these maps (+9.2 %
[6.0, 12.4] at T=50, +7.3 % [2.1, 12.6] at T=500, same games) because it keeps #95's tick-0 premium (+3 with its own
cap: the tick-0 premium decided 1,637 credits' worth of contracts per game vs 125 with pre-#95's +2). Under network
noise (`--jitter 150 --clock-skew 100`) the same: +42 % [34, 51] at T=500 vs #95, +6.7 % [0.7, 12.6] vs pre-#95.

The per-contract design the card sketched (`premValue`: a premium only while the offer stays below the cheapest
other drill with room, i.e. the price of what we would buy instead) recovers the stress maps less (avg-trap-low T=50
rank 4.0 / 3.1 vs the switch's 2.8 / 2.1) and **loses #95's gain on finals40** (-1.0 % [-1.5, -0.6] at T=500,
-1.3 % at T=600), because on ordinary maps the next drill is a few credits dearer, so the flat premiums pass the cap
and are idle again (premium 126k vs 43k per game, 62 % idle). Its refinement `premValueEvidence` (flat premiums only
when no other drill has room) leaks less but still loses at T=600 (-0.4 % [-0.7, -0.1]; T=500 -0.3 % [-0.6, +0.0]).

**Proposal:** `premSwitch` on by default (f8e0e69, a separate commit). The code commit before it
(5499da4) has the switch behind a flag, off, and plays bit-identically to card #95's head at default params
(team/reports/101/identity_check.py: 352 games, ALL IDENTICAL, the negative control differs); with the default
commit spice plays exactly the measured switch arm.

## 1. Why #95 loses on starved and avg-trap-low

The engine activates queued contracts once per tick, highest offer first, whole quantity or nothing; whoever offers
one credit more is served first, and a premium is prepaid for every tick of the contract. On ordinary maps the room
has more capacity than it buys, so the race is for a few ticks at most and #95 is right that the premium buys
nothing (71 % idle). Two map shapes make the race last the whole game:

- `starved`: the 7 drills make 1,111 units for 6,700 people (capacity / demand 0.11, the suite's "cap/d"; spice's own
  tick-0 estimate, total capacity over the demand at the monopoly price, is 0.35). Every tick the whole room
  queues and the highest offers are served first. The rest of the field pays premiums (38k per house per game at
  T=50 in the stress cell below, vs 16k for #95's spice), so a listed-price offer is served after theirs, and a
  learned premium capped at +2 does not catch up.
- `avg-trap-low`: 3 cheap drills (7-8 credits) hold 12 % of the capacity, the rest is at ~40, just under the
  reservation price (3 x the average listed price = 47). Losing the cheap drills costs ~32 credits a unit; the race
  for them is decided by who offers most there, and #95's learned premium stops at +2.

Which of the three pre-#95 premiums matters (local Mac run, control room, 64 games per map, seed 101900; local
numbers are diagnostics only and are never paired with lab runs):

| arm (local, control room, 64 games/map) | avg-trap-low T=50 | starved T=50 | avg-trap-low T=500 | starved T=500 |
|---|---|---|---|---|
| #95 default (rank) | 7.4 | 10.2 | 4.4 | 13.6 |
| pre-#95 (c95-pre: offer 1, busy 2, max 6, tick 0 +2) | +121 % [105, 136], r 3.1 | +97 % [65, 130], r 8.2 | +13 % [-0, +26], r 3.8 | +468 % [222, 714], r 9.8 |
| premSwitch (offer 1, busy 2, max 6 on flagged maps; tick 0 +3) | +152 % [132, 171], r 2.4 | +150 % [93, 206], r 7.5 | -4 % [-17, +9], r 4.2 | +728 % [378, 1077], r 9.8 |
| maxPremium 6 alone | +155 % [136, 173], r 2.4 | +57 % [32, 83], r 8.8 | +17 % [2, 32], r 3.8 | +29 % [-115, +173], r 13.7 |
| busyPremium 2 alone | -9 % [-21, +3], r 7.8 | +20 % [-5, +44], r 9.8 | -15 % [-27, -4], r 5.1 | +116 % [-53, +285], r 13.3 |
| offerPremium 1 alone | -2 % [-13, +9], r 7.2 | +33 % [13, 52], r 9.1 | -5 % [-16, +6], r 4.6 | +23 % [-115, +160], r 14.0 |
| busy 2 + max 6 | +157 % [141, 173], r 2.2 | +101 % [65, 137], r 8.1 | +18 % [5, 30], r 3.7 | +646 % [323, 970], r 8.8 |

On avg-trap-low the learned cap alone (maxPremium 6 instead of 2) is the whole effect: the race at the cheap drills
is won by learning to outbid the rivals after a miss. On starved at T=500 it takes the learned cap and the busy
premium together (the room is short every tick, so a pre-emptive +2 on a busy drill pays every time); either alone
does nothing. Scores on starved are small (36k at T=500 vs 3-6 M on ordinary maps), hence the huge percentages.

## 2. What changed in the code

`bot/internal/spice/params.go`, `supply.go`; final code commit 5499da4 (flag off by default), default change
f8e0e69 (separate):

- `premSwitch` (bool) with `scarceOfferPremium` 1, `scarceBusyPremium` 2, `scarceMaxPremium` 6 (the pre-#95
  values; c95-pre's tick0Premium 2 is not part of it, the tick-0 premium stays #95's 3 with its own cap). At the
  first supply call with drills in view (`premSwitch()`, once per game), with pc = the clearing price (#95's: the
  listed price of the drill where the served population's demand is covered when everybody buys cheapest first),
  R = the model's reservation price (at tick 0 the prior 3 x the average listed price), N = served population,
  d = demand per customer (the model's, at tick 0 the engine default):
  - scarce: sum(capacity) < N d (R - pc) / (2R), i.e. the room would buy more than all drills make even at the
    monopoly price over the clearing cost ((R + pc) / 2, demand linear in price as in the engine);
  - sliver: pc - minPrice > R - pc, i.e. losing the cheap drill costs more per unit than the margin left at the
    clearing drill.
  If either holds, `offerPrem()` / `busyPrem()` / `maxPrem()` return the Scarce* values for the rest of the game
  (#95's offer, busy and learned-bump code paths are otherwise unchanged). No tuned constants: both thresholds are
  1. Report keys (flag on only): `premium_switch_capdemand`, `premium_switch_sliverratio`, `premium_switch_scarce`,
  `premium_switch_sliver`. `servedPop()` is extracted from `clearingPrice()` (same arithmetic).
- Measured and dropped (negative result, section 4/6; code reproducible at e2d1c36, variant files
  `c101-value.json`, `c101-value-ev.json` there):
  - `premValue`: with the pre-#95 premium sizes, a premium (flat, busy or learned; not the tick-0 one) is paid on a
    contract only while the offer stays below the listed price of the cheapest other drill that still shows room
    for the contract's quantity after what we place this tick (avoided and unprofitable drills do not count):
    offer <= that price - 1; no such drill = the alternative is no supply, the offer is bounded only by the
    profitable price (maxOffer). Applied to the drill order and again per tranche.
  - `premValueEvidence` (with premValue): when another drill qualifies, only the learned premium (raised after a
    miss at that drill: evidence of a crowd) is paid, under the same cap; the flat offer/busy premiums only when
    no other drill has room.
- Variant files: `bot/params/c101-switch.json` `{"premSwitch":true}`; with the default change also
  `bot/params/c101-noswitch.json` `{"premSwitch":false}` (= #95's default).
- Tests: `bot/internal/spice/premswitch_test.go` (switch decision on an ordinary, a starved and a sliver world,
  decided once, premiums in force; flag off = nothing decided or reported). `cd bot && go test ./...` passes.
- Bit-identity of the flag-off code: `team/reports/101/identity_check.py` (a copy of #95's with base = card #95's
  head 80c1343, whose bot/ main has since merged unchanged as 586a9c4, and the negative control c95-pre.json: #95's c95-Bs.json differs from #95's default only in
  tick0Premium, which changes none of the control cells' games): control/warrior/covaliu/gta67/pebble at T=500 and
  T=50 plus the scenarios suite, 32 games each from seed 101900: base vs branch
  identical 352/352, branch vs branch with the explicit default.json identical 352/352, negative control
  (c95-pre) 0/32 identical in each of its 3 cells: ALL IDENTICAL (at 5499da4; also run at 6854f07 and e2d1c36).
- The lab runs below were played at 6854f07 / e80591f (the value code present, inert unless its flags are set). The switch arm plays
  the same games at the final code: local builds of e2d1c36 and 5499da4 with
  c101-switch.json, identical 170/170 games (starved + avg-trap-low T=50 32 and T=500 32, supply T=50 42,
  finals40 T=500 32, likely T=50 32; report keys aside). The default commit plays exactly the switch arm (local:
  new default = 5499da4 + c101-switch.json and f8e0e69 + c101-noswitch.json = 5499da4's default, 108/108 games each
  on starved + avg-trap-low T=50/500, finals40 T=500 and the supply suite; it differs from #95's default in 52 of
  those 108 games, all on the two flagged maps).

## 3. Method and runs

Every arm is a lab run of `team/reports/95/run.py` (arena/gauntlet.py, preset finals, maps visible) at commit
6854f07 (submissions 1-5) or e80591f (6-7, same bot code); the sim is deterministic, so `team/reports/95/analyze.py`
pairs arms game by game. Effects are the **paired change of total score** vs the #95 default (arm "base"),
sum(variant) / sum(base) - 1, 95 % t-interval over games, rooms summed per game first. Ranks and per-map changes:
`team/reports/101/maps.py` (same loader; "same" = room-games where score, rank, contract and premium spend equal the
base arm's). Seeds are fresh (never used before) except the supply cell at 98000, which the card names to compare
with #95's numbers.

| Cell | Seeds | Rooms | T | Lab runs: base / switch / value / value-ev / pre |
|---|---|---|---|---|
| supply (acceptance) | supply suite 98000-98127 | control, baiter, pebble x 128 | 50 / 500 | #6717/#6718, #6721/#6722, #6723/#6724, #6725/#6726, #6719/#6720 |
| supplyF (fresh repeat) | supply suite 101600-101727 | control, baiter, pebble x 128 | 50 / 500 | #6747/#6748, #6751/#6752, #6753/#6754, #6755/#6756, #6749/#6750 |
| main | finals40 101000-101127 | control, covaliu, covaliu-notoken, gta67, gta67-v2, baiter, cornerer, pebble x 128 | 500, 50, 200, 400, 600 | base #6727-#6731, switch #6732-#6736, value #6737-#6741, value-ev #6742-#6746 (T in that order) |
| likely | likely 101200-101327 | control, covaliu, gta67, baiter x 128 | 50 / 500 | #6757/#6758, #6759/#6760, #6761/#6762, #6763/#6764 |
| tails | finals40 101400-101431 | the 20 gauntlet rooms + control x 32 | 50 / 500 | #6765/#6766, #6767/#6768, #6769/#6770, #6771/#6772 |
| stress | starved + avg-trap-low 101800-101927 | control, baiter, pebble x 128 | 50 / 500 | #6799/#6800, #6803/#6804, -, -, #6801/#6802 |
| stressJ (network noise) | as stress, `--jitter 150 --clock-skew 100` | control, baiter, pebble x 128 | 50 / 500 | #6805/#6806, #6809/#6810, -, -, #6807/#6808 |

Reproduce: save `lab logs <run>` of a cell's runs in a folder, then `python3 team/reports/95/analyze.py logs/*.txt`
and `python3 team/reports/101/maps.py logs/*.txt`.

## 4. Results

### Supply suite (14 maps), the acceptance cell and its fresh repeat

Rank of our house (of 20) on the two stress maps: the table at the top. Per-map total score vs #95 default:

| map, seed, T | switch | value | value-ev | pre-#95 |
|---|---|---|---|---|
| starved 98000 T=50 | +52 % [28, 76] | +32 % [10, 54] | +17 % [-13, +46] | +41 % [9, 73] |
| starved 98000 T=500 | +63 % [-23, +149] | +41 % [-7, +90] | +69 % [22, 115] | +99 % [13, 186] |
| starved 101600 T=50 | +94 % [63, 125] | +89 % [57, 120] | +37 % [2, 73] | +87 % [43, 132] |
| starved 101600 T=500 | +98 % [29, 166] | +75 % [-10, +159] | +76 % [9, 143] | +52 % [-26, +129] |
| avg-trap-low 98000 T=50 | +103 % [85, 120] | +74 % [64, 84] | +72 % [60, 85] | +103 % [86, 120] |
| avg-trap-low 98000 T=500 | +15 % [5, 25] | +5 % [-6, +16] | +9 % [-2, +19] | +5 % [-9, +20] |
| avg-trap-low 101600 T=50 | +112 % [93, 132] | +78 % [63, 93] | +76 % [60, 93] | +114 % [87, 141] |
| avg-trap-low 101600 T=500 | +10 % [-10, +30] | +9 % [-11, +28] | +8 % [-13, +29] | +3 % [-21, +27] |
| the other 12 maps | identical (327 of 327 room-games per cell) | mixed | mixed | penny -12 % / -34..-36 % (T=50 / 500), cheap-pebble -7..-10 %, flat-prices and glut -2..-5 %, one-drill -5.5 % |

Starved has 10 games x 3 rooms per cell and scores of 20-330k, so its intervals are wide; the ranks (top table)
move by 2-3 places in all four cells. On the other 12 maps the switch does not fire and its games are the base
games; the pre-#95 premiums there cost what #95 measured (penny -34 % and -36 % at T=500).

Whole suite (all 14 maps, 3 rooms pooled): the suite's total is dominated by `rich` and `avg-trap-high` (scores
15-30 M vs 0.02-0.4 M on starved, penny), so it says little about the stress maps; it is here for completeness.

| Cell | switch | value | value-ev | pre-#95 |
|---|---|---|---|---|
| supply 98000 T=50 | +1.6 % [0.8, 2.5] | +2.3 % [0.9, 3.8] | +2.1 % [0.7, 3.5] | +0.9 % [-0.9, +2.6] |
| supply 98000 T=500 | +0.5 % [0.1, 0.9] | -1.2 % [-2.5, -0.0] | -0.7 % [-1.8, +0.3] | -1.9 % [-3.3, -0.5] |
| supply 101600 T=50 | +1.8 % [0.9, 2.8] | +3.5 % [1.7, 5.4] | +3.1 % [1.5, 4.7] | +2.3 % [0.3, 4.3] |
| supply 101600 T=500 | +0.5 % [0.1, 0.9] | +3.6 % [-0.9, +8.2] | +1.6 % [-0.2, +3.5] | -0.7 % [-3.1, +1.6] |
| tails < -25 % (98000 T=50 / T=500, base 7 / 14) | 2 / 9 | 5 / 10 | 6 / 11 | 4 / 28 |
| tails < -25 % (101600 T=50 / T=500, base 5 / 10) | 2 / 6 | 0 / 9 | 3 / 8 | 1 / 26 |

### The two stress maps alone, fresh seeds, 64 games per map x 3 rooms (control, baiter, pebble)

| Cell | map | rank #95 -> switch (pre-#95) | switch vs #95 | pre-#95 vs #95 | switch vs pre-#95 |
|---|---|---|---|---|---|
| stress T=50 | avg-trap-low | 7.0 -> 2.4 (2.8) | +131 % [124, 139] | +115 % [108, 123] | +7.4 % [4.4, 10.4] |
| stress T=50 | starved | 10.7 -> 7.6 (8.2) | +100 % [82, 119] | +74 % [59, 90] | +14.9 % [5.0, 24.8] |
| stress T=50 | both | 8.9 -> 5.0 (5.5) | **+123 % [109, 136]** | +104 % [91, 117] | **+9.2 % [6.0, 12.4]** |
| stress T=500 | avg-trap-low | 4.8 -> 4.2 (4.3) | +14.0 % [6.4, 21.6] | +5.9 % [-1.2, +13.1] | +7.6 % [1.5, 13.7] |
| stress T=500 | starved | 10.0 -> 6.9 (7.2) | +82 % [62, 102] | +70 % [50, 90] | +7.0 % [-2.6, +16.5] |
| stress **T=500** | both | 7.4 -> 5.6 (5.8) | **+34.7 % [26.3, 43.0]** | +25.4 % [17.2, 33.6] | **+7.3 % [2.1, 12.6]** |
| stressJ T=50 (jitter 150, skew 100) | both | 9.2 -> 5.2 (5.8) | +115 % [101, 129] | +101 % [88, 113] | +7.3 % [4.8, 9.8] |
| stressJ **T=500** | both | 7.5 -> 5.3 (5.6) | **+42.2 % [33.5, 50.9]** | +33.3 % [24.6, 42.0] | +6.7 % [0.7, 12.6] |

Tails < -25 % (vs the base arm's control score): stress T=50 4 switch / 4 pre / 37 base, T=500 28 / 36 / 47; stressJ
T=50 4 / 9 / 43, T=500 25 / 32 / 43. stressJ per map at T=500: avg-trap-low +16.3 % [10.0, 22.5] (rank 4.9 -> 4.2),
starved +102 % [79, 125] (10.2 -> 6.5).

Premium per game on the two maps at T=500: #95 131k, switch 371k, pre-#95 362k; contract spend 2.12 M / 2.62 M /
2.57 M: the premium buys supply (decisive at the first activation pass 23 % vs 8 %, missed 61 % vs 81 %). At T=50 the
tick-0 premium is the difference to pre-#95: 1,637 credits of decisive tick-0 premium per game with the switch (#95's
+3, own cap) vs 125 with pre-#95's +2, for a tick-0 premium spend of 1,978 vs 1,402.

### finals40, 8 rooms x 128 games (main cell), total score vs #95 default [95 % CI]

| Arm | T=50 | T=200 | T=400 | **T=500** | T=600 |
|---|---|---|---|---|---|
| switch | 0.0 % (1024/1024 identical) | 0.0 % (1024/1024) | 0.0 % (1024/1024) | **0.0 % (1024/1024)** | 0.0 % (1024/1024) |
| value | -0.5 % [-0.7, -0.2] | -0.8 % [-1.1, -0.5] | -0.9 % [-1.3, -0.6] | **-1.0 % [-1.5, -0.6]** | -1.3 % [-1.8, -0.9] |
| value-ev | -0.1 % [-0.3, +0.1] | -0.1 % [-0.3, +0.2] | -0.1 % [-0.4, +0.2] | **-0.3 % [-0.6, +0.0]** | -0.4 % [-0.7, -0.1] |

Means (control + covaliu + covaliu-notoken + gta67 + gta67-v2) at T=500: value -0.9 % [-1.3, -0.4], value-ev
-0.3 % [-0.7, +0.1]. Tails < -25 % at T=500: 68 base, 68 switch, 70 value, 68 value-ev. The switch never fires on a
finals40 map (spice's capacity / monopoly-demand estimate 1.53-5.4, sliver ratio <= 0.22; section 5), so its games
are the base games.

Premium per game at T=500 (our house): base 43.2k (bump 42.2k), value 125.9k (busy 91.1k, offer 11.2k, 62 % idle at
the first activation pass vs 43 %), value-ev 49.7k (busy 15.8k). Contract spend is about the same (5.49 M / 5.52 M /
5.51 M): the value cap rarely binds on these maps (the next drill is a few credits dearer than +1/+2), so `value` is
roughly the pre-#95 premiums again, which #95 measured at -5.5 %; the cap gives back four fifths of that loss, not all.

### likely maps (organizer-like), 4 rooms x 128 games, and the 21 gauntlet rooms x 32 games

| Cell | switch | value | value-ev |
|---|---|---|---|
| likely T=50 (all rooms) | 0.0 % (512/512 identical) | -0.4 % [-0.7, -0.1] | -0.0 % [-0.3, +0.2] |
| likely **T=500** (all rooms) | **0.0 % (512/512)** | **-1.3 % [-1.7, -1.0]** | **-0.4 % [-0.6, -0.1]** |
| likely T=500 means (control, covaliu, gta67) | 0.0 % | -1.3 % [-1.6, -0.9] | -0.3 % [-0.6, -0.0] |
| likely tails < -25 % T=50 / T=500 (base 14 / 28) | 14 / 28 | 16 / 32 | 16 / 27 |
| 21 rooms T=50 | 0.0 % (672/672) | -0.4 % [-1.2, +0.3] | -0.1 % [-0.5, +0.3] |
| 21 rooms **T=500** | **0.0 % (672/672)** | **-1.5 % [-2.2, -0.7]** | **-0.5 % [-0.9, -0.1]** |
| 21 rooms tails < -25 % T=50 / T=500 (base 8 / 18) | 8 / 18 | 8 / 20 | 8 / 19 |

## 5. Where the switch fires: all 84 suite maps

Spice's own tick-0 quantities with the flag on (local run, 3 games per map, seed 101700, finals preset; the
quantities depend only on the map and the stores in play, not on float details):

| map | capacity / monopoly demand (scarce if < 1) | sliver ratio (pc - min) / (R - pc) (sliver if > 1) | fires |
|---|---|---|---|
| starved | 0.35-0.36 | 0.14-0.17 | 3/3 (scarce) |
| scarce | 1.07-1.12 | 0.15-0.21 | 0/3 |
| finals40-05 (tightest finals40 map) | 1.56-1.67 | 0.16-0.19 | 0/3 |
| one-drill-scarce | 1.66 | 0.00 | 0/3 |
| real-17 (tightest realistic map) | 1.84-1.89 | 0.15-0.17 | 0/3 |
| ... 77 more maps | 1.96-5.52 | <= 0.43 (wide-spread) | 0 |
| avg-trap-low | 11.7-16.3 | 3.08-4.55 | 3/3 (sliver) |
| glut | 13.8-14.0 | 0.00 | 0/3 |

The margins are wide except for `scarce` (1.07-1.12, just above the threshold). There it does not matter which
premiums are in force: pre-#95 vs #95 on scarce is -2.5 % / -0.9 % (seed 98000, T=50 / 500) and +1.4 % / +3.5 %
(seed 101600), every CI including 0. The second-highest sliver ratio is 0.43 (wide-spread), far from 1.

## 6. Why the per-contract value cap fails

1. **Visible room is not room we get.** The cap compares the offer with the cheapest other drill that shows free
   capacity at signing. On a contested map the rivals sign in the same tick, and the next activation pass hands
   out that room highest offer first; a drill with room now is a drill the whole room is about to queue at. On
   avg-trap-low the alternative to one 7-credit drill is the other 7/8-credit drill, so the cap removes the premium
   exactly where the race is (rank 4.0 / 3.1 at T=50 vs the switch's 2.8 / 2.1).
2. **On ordinary maps the cap does not bind.** The next drill with room is usually 1-4 credits dearer, so +1/+2 pass
   the cap and are prepaid for the whole contract while idle at the pass (finals40: 126k vs 43k premium per game).
   `premValueEvidence` removes the flat premiums where an alternative exists and leaks less, but its learned premium
   is then capped at 6 instead of #95's 2 and still loses -0.4 % at T=600.
3. The value of priority is a property of the map (does the room's demand outrun the cheap capacity for the whole
   game?) more than of one contract; reading it once at tick 0 avoids both problems and cannot leak on maps where
   it does not fire.

## 7. Conclusion and proposal

- **Worth doing: `premSwitch` on by default** (f8e0e69). It meets the card's acceptance:
  - supply suite, 3 rooms x 128, seed 98000 (the acceptance cell): starved rank 10.2 -> 8.2 at T=50 (pre-#95 8.6) and
    10.6 -> 7.3 at T=500 (pre-#95 6.5); avg-trap-low 6.3 -> 2.8 at T=50 (2.9) and 4.5 -> 4.0 at T=500 (4.5). Starved
    at T=500 in this cell is the one place it is behind pre-#95 (switch vs pre-#95 -18 % [-52, +16], 10 games x 3
    rooms, n.s.); on fresh seeds 101600 it ties (7.9 / 7.9) and in the 64-games-per-map cell it is ahead (6.9 vs
    7.2; +7.0 % [-2.6, +16.5]).
  - finals40, 8 rooms x 128 fresh games: 0.0 % at T=50/200/400/500/600, every room-game identical to #95's default;
    likely 512/512 and the 21 rooms 672/672 identical; tails therefore unchanged (main 68 vs 68 at T=500, 21 rooms
    18 vs 18 / 8 vs 8).
  - on the two stress maps together (fresh, 64 games per map x 3 rooms): +34.7 % [26.3, 43.0] at T=500 and +123 %
    at T=50 vs #95, +7.3 % [2.1, 12.6] / +9.2 % [6.0, 12.4] vs the pre-#95 premiums; the same under network noise.
- **Not worth it: the per-contract value cap** (`premValue`): finals40 -1.0 % [-1.5, -0.6] at T=500, likely -1.3 %,
  21 rooms -1.5 %, and it recovers avg-trap-low less than the switch. `premValueEvidence`: -0.3 % [-0.6, +0.0] on
  finals40 at T=500, -0.4 % [-0.7, -0.1] at T=600, likely -0.4 % [-0.6, -0.1], 21 rooms -0.5 % [-0.9, -0.1]. Both
  dropped from the branch (code at e2d1c36).
- **What it does not do:** the other supply maps keep #95's behaviour (the switch does not fire). There pre-#95's
  premiums mostly lose (penny, cheap-pebble, flat-prices, glut, one-drill, two-tier at T=500); `rich` gains +4-5 %
  at T=50 with them (both seeds) and +1..4 % n.s. at T=500, not enough to chase. `scarce` sits just above the
  threshold (1.07-1.12), where the premiums measured neutral.
- **Open:** the decision uses spice's tick-0 priors (demand per customer, reservation 3 x average price; Q6), see the
  notes. Real-engine timing was not tested beyond the sim's jitter cell; the switch only changes premium sizes, not
  when spice acts.

## 8. Notes

- Lab runs only are paired with lab runs; the local numbers (section 1 decomposition, section 5 margins) are
  diagnostics. Local arm64 and lab amd64 builds differ in some games (#95's note).
- `premValue` with an uncapped learned bump (maxPremium 1000, local dev) overpays massively (875k premium per game at
  T=500) and was dropped before the lab.
- What the switch reads is spice's model at tick 0: the engine's default demand per customer and the reservation
  prior (3 x the average listed price). If the organizers change demandPerCustomer or k (open question Q6), the
  decision does not move with them (spice calibrates only later). So: a map spice estimates as ordinary (>= 1.53
  on every finals40/likely/realistic map) is never flagged, whatever the true demand, and plays exactly as #95; a
  truly supply-bound map whose estimate stays above 1 (true demand well above the prior) is missed and also plays
  as #95 does today; a flagged map that is not truly short (true demand below a third of the prior on a
  starved-like map) pays the pre-#95 premiums, which on the `scarce` map (estimate 1.1) measured neutral. The
  sliver test depends only on the prices and R.
