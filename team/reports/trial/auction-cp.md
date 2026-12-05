# Auction counterplays: topLiftFrac 0.75, the last slot, the cheap partner (card #135)

Spec: `team/reports/trial/counterplays.md` (card #129), Sunday policy items 1, 3 and 4 (here items 1-3). Every gain
in the spec was MODELLED: a stylised spice replayed against recorded bids, with no cascade. Every number here is
SIMULATED:
- league, finals settings (SEQUENTIAL, 10 s rounds, 2 s ticks, game length hidden, map visible), unless a trialfield
  room sets its own;
- paired games: the same seed gives every variant the same maps, seats, latencies and strategy seeds;
- the change of TOTAL score with a 95 % interval (Student t over per-game differences); under about 3 % per cell is
  noise.

Tools:
- `team/reports/trial/auction-cp-ab.py`: one lab run covers many cells x variants, paired. It has named cells for the
  trialfield rooms of #132 and the scrimmage maps t24 (#134) and t26 (#136).
- `team/reports/trial/auction-cp-agg.py`: pools runs.

## TL;DR

1. **`topLiftFrac` 0.75: make it the default.** Paired total score against main (T=500, 95 % interval):
   - trial-field rooms: **+6.1..+12.4 %** (tf-g2 +7.5 ± 3.1, tf-g3 +6.1 ± 2.8, bench seats +6.5 / +8.8, t24 +12.4 ± 2.7,
     t26 +9.1 ± 2.1);
   - scrimmage fields: **+5.2 ± 2.8** (S1, t24) and **+6.1 ± 2.1** (S2, t26);
   - zoo suites: trial +1.6 ± 0.7 and finals40 +1.0 ± 0.9 (the spec's finals40 test passes);
   - one-seat room: -0.13 ± 0.42 pooled (the spec's lower-bound test there is not met, any loss is < 1 %).

   The gain holds on top of #131 (+9.2 ± 2.0 pooled over 3 rooms). The spec's MODELLED +0..+2.5 % was 2-5x too low:
   the replay had no cascade. DNQ is 0 everywhere. 0.65 is weaker. 0.80 is better in the Andrei/Moto rooms (S1 +10.5,
   S2 +9.4 against main); 0.80 against 0.75, paired: +5.1 ± 2.2 (S1) and +3.1 ± 1.9 (S2), but -0.7..-1.5 in the trial-field rooms and more one-store games. 0.80 is a between-round switch (`c135-lift80.json`), not the default.
2. **Slot 2 never empty: spice already does it.**
   - Two stores in 256/256 games on main in the trial-field scrimmage room (spec pass), 255/256 in S1.
   - Slot 2 stays empty only when spice is poor after a dear first store. That is 1-2 % of diverse-room games, plus one
     S1 game where the working-capital reserve decides.
   - The new `slot2Fill` fixes the poor case, but it is worth nothing measurable. Without its new cash limit
     (`slot2FillWC` 2) it cost 0.3-1.8 %.
   - **Off** (code and presets kept).
3. **Cheap partner: off by default, preset only.** It is +5.2 ± 1.9 % in the S1 field (spec: +98 customers in G4,
   simulated +23) and +2.7 on top of the lift there. It is 0 in the trial fields and t24/t26 trial-field rooms, and
   **-0.7 ± 0.5 / -0.5 ± 0.5** in the one-seat trial / finals40 rooms. There it fills slot 1 with a cheap one-zone store
   where main buys two 43k two-zone stores, the risk the spec itself named. Preset `c135-cp-lift75.json` is for an
   Andrei/Moto-heavy room.
4. **Defaults on card/135 are unchanged** (main behaviour). The best preset for #139 is `bot/params/c100-lift75.json`
   (switch to `c135-lift80.json` in an Andrei/Moto-heavy room; `c135-cp-lift75.json` is the alternative there).

## Rooms (cells)

| cell | what |
|---|---|
| `tf-g2`, `tf-g3` | #132 trialfield: the real trial games G2 / G3 (20 seats, their maps and settings), us in a removed seat |
| `tf-g2-bench`, `tf-g3-bench` | the same, us in the ph0en1x benchmark's seat (it takes the top store at 70.4k in 97-99 % of games) |
| `tf-sunday-trial/-finals40/-triallike` | one house per trial family + 12 vanilla LLM bots, finals settings (the spec's "one-seat" room) |
| `scrim-tf` | t24 (#134, 24 stores, 12 houses) with 11 trial imitations (ph0en1x x3, Razvan x2, Diana x2, Regular, Team D/E, Apex) |
| `scrim-s1` | t24 with the scrimmage #1 families (#138): Andrei x3, Moto 1, Moto 2, Regular x3, Team D, ph0en1x weak, idle |
| `scrim-zoo` | t24 with 11 zoo bots (vanilla Gemini/Opus x8, sniper, whale, covaliu) |
| `scrim26-tf` | t26 (#136, 26 stores, 13 houses) with the 11 trial imitations + one more Regular |
| `scrim26-s2` | t26 with the scrimmage #2 field as near as the zoo has it: teamA-v2 x3 (as trial-diana), Andrei x3, Moto 1, Moto 2, Razvan v2 x2, Wildcard (as trial-teame), ph0en1x benchmark |
| `trial@`, `finals40@`, `triallike@` + mix | the map suites x the 8 zoo mixes of `baseline.py` + `diverse` (diverse-finals40) |

## Item 1: `topLiftFrac` 0 -> 0.75 (no logic change)

Code (`topLift`, `bot/internal/spice/auction_rush.go`): it applies with no store held, when a rival already stands at
or above our cap on a wanted store. The cap then becomes min(1.1 x (standing + 1), 0.75 x (free cash - 2 wc), worth).
At a 100k start with wc about 6.8k, the ceiling is about 64.8k, so it beats a standing bid up to about 58.9k.

### Claims

| spec claim (MODELLED) | simulated | verdict |
|---|---|---|
| lifts only against a standing bid, never the base | rooms without a standing bid above our cap are unchanged (zoo mixes adversarial / covaliu / gta67 / ra7van / strong: +0.00) | **held** |
| beats every visible non-answering store-1 bid up to 59k | ceiling 0.75 x 86.4k = 64.8k, beats a standing bid up to about 58.9k | **held** |
| +16 customers in G3 (+2.5 %), 0 in G2 / G4, +17 in the hot G2 room | tf-g3 +26 customers (+6.1 %); tf-g2 +35 (+7.5 %); bench seats +47 / +42; t24 trial field +57 (+12.4 %); scrimmage #1 field +18 (+5.2 %); t26 trial field +46 (+9.1 %) | **wrong: too low**, 2-5x |
| fallback 0.65 if 0.75 fails on finals40 | 0.75 passes on finals40; 0.65 is weaker wherever the lift matters (see the level table) | not needed |

Why the model was low: the replay had no cascade. In the sim, a store-1 win at 45-60k changes which stores are left
and what the rivals pay for them later. The trial imitations also leave the second-best two-zone store contested in
the 43-60k band: there, a 43.4k cap always loses. An example is `trial-ph-bench`, which takes the top store at 70.4k.

### Numbers: lift 0.75 against main (`c100-lift75.json`)

Paired, T=500 unless marked. Each cell is total % ± its 95 % interval.

| room | cell | lift 0.75 vs main | customers main -> lift |
|---|---|---|---|
| trial field (G2/G3 line-ups, their maps) | tf-g2 | **+7.50 ± 3.07** | 437 -> 473 |
| | tf-g3 | **+6.08 ± 2.78** | 423 -> 449 |
| | tf-g2-bench | **+6.47 ± 3.18** | 477 -> 524 |
| | tf-g3-bench | **+8.79 ± 3.70** | 468 -> 511 |
| trial field on the scrimmage maps (256 games) | scrim-tf (t24) | **+12.43 ± 2.68** | 433 -> 490 |
| | scrim26-tf (t26) | **+9.08 ± 2.10** | 506 -> 552 |
| scrimmage families (256 games) | scrim-s1 (t24, S1 field) | **+5.17 ± 2.76** | 430 -> 448 |
| | scrim26-s2 (t26, S2 field) | **+6.06 ± 2.12** | 454 -> 479 |
| one-seat (1,024 games each) | tf-sunday-trial | **+0.80 ± 0.62** | 468 -> 476 |
| | tf-sunday-finals40 | -0.65 ± 0.87 | 519 -> 516 |
| | tf-sunday-triallike | -0.54 ± 0.67 | 503 -> 501 |
| | the three pooled | -0.13 ± 0.42 | |
| zoo | scrim-zoo (t24) | -0.16 ± 0.64 | 531 -> 532 |
| | trial suite (9 mixes x 128) | **+1.56 ± 0.73** | |
| | finals40 suite | **+0.96 ± 0.86** | |
| | triallike suite | +0.23 ± 0.74 | |
| T=200 (regression check) | trial / finals40 / triallike suites | **+1.65 ± 0.68** / **+0.87 ± 0.73** / -0.06 ± 0.64 | |
| | tf-g3-bench / scrim-tf / tf-sunday-trial | **+8.47 ± 3.64** / **+13.81 ± 3.86** / +1.19 ± 1.48 | |
| on top of #131 (card/131 @0bc8b4d merged, local, 128 games) | tf-g3-bench / scrim-tf / tf-g2 | **+6.15 ± 3.63** / **+13.88 ± 3.97** / **+7.88 ± 3.09** | pooled **+9.24 ± 1.98** |

The suites are flat where no rival stands above our cap: adversarial, covaliu, gta67, ra7van and strong mixes are
+0.00 ± 0.0-0.7. The gains are in diverse (+1.9..+7.4), rusher (+1.5..+3.3) and shark (trial +6.9). The one-seat
pooled cells used seeds 135500 (256 games) and 135900 (768 games), combined by inverse variance.

Pass criteria of the spec:
- **finals40, lower bound >= 0: passed** (T=500 [+0.10, +1.82]; T=200 [+0.14, +1.60]).
- **trialfield, mean > 0: passed** (+6..+12 % in every trial-field room).
- **trialfield one-seat, lower bound >= 0: not met.** The trial map gains (+0.8 ± 0.6); the finals40 and triallike
  maps are -0.5..-0.7 (not significant), pooled -0.13 ± 0.42. There is no gain in that room, and the loss is under
  1 % if it exists.

Spend rises 0.9-1.9k per game. #131 (the dominant store, on by default on its card) does not absorb the lift: the
lift's gain on top of #131 equals its gain on main.

### Lift level

Columns are the lift levels; each cell is total % ± its 95 % interval against main, paired.

| cell (256 games, T=500) | 0.65 (`c100-lift.json`) | 0.75 (`c100-lift75.json`) | 0.80 (`c135-lift80.json`) |
|---|---|---|---|
| scrim-s1 (S1 field) | +1.59 ± 1.15 | +5.17 ± 2.76 | **+10.51 ± 3.23** |
| scrim26-s2 (S2 field) | +5.76 ± 2.08 | +6.06 ± 2.12 | **+9.40 ± 2.67** |
| scrim-tf | +11.80 ± 2.53 | +12.43 ± 2.68 | +12.43 ± 2.68 |
| scrim26-tf | +6.77 ± 1.89 | **+9.08 ± 2.10** | +8.19 ± 2.09 |

- **0.65** is weaker everywhere.
- **0.80** beats 0.75 in the Andrei/Moto rooms. Andrei bids 78-83k visibly and Moto re-snipes at 0.59-0.82 x its
  cash, so a ceiling of 69k instead of 65k wins more of the 59-63k standing bids. It is equal or slightly below 0.75
  in the trial-field rooms.
- Scouting #2 measured Razvan's newer first-store budget up to 55.8k: both levels beat it (55.8k x 1.1 = 61.4k is
  under 0.75's 64.8k ceiling).
- **0.80 against 0.75, paired** (`--variants l80vs75`, reference 0.75, T=500, 256 games per cell, 128 per suite mix):

  | cell | 0.80 vs 0.75 |
  |---|---|
  | scrim-s1 / scrim26-s2 (Andrei/Moto fields) | **+5.07 ± 2.20** / **+3.14 ± 1.91** |
  | scrim-tf / scrim26-tf | 0.00 / **-0.82 ± 0.57** |
  | tf-g2 / tf-g3 / tf-g2-bench / tf-g3-bench | +0.12 ± 0.47 / -0.74 ± 0.93 / -0.16 ± 0.83 / **-1.50 ± 1.12** |
  | tf-sunday-trial / -finals40 / -triallike, scrim-zoo | 0.00 / -0.14 ± 0.28 / 0.00, 0.00 |
  | suites trial / finals40 / triallike (T=500) | +0.11 ± 0.34 / -0.18 ± 0.28 / +0.14 ± 0.31 |
  | the same, T=200 | +0.05 ± 0.30 / -0.24 ± 0.26 / +0.00 ± 0.28 |

  What 0.80 costs:
  - It wins in the two Andrei/Moto fields and loses 0.7-1.5 in the trial-field rooms.
  - Paying more for store 1 leaves less for store 2: games ending with one store go from 4 to 10 of 1,152 in the trial
    suite, 9 to 12 in finals40, 6 to 7 in triallike, and 1 to 2 in tf-sunday-finals40.
  - DNQ stays 0 (`dnq_scan` crowded 0/640, desperate-path entries 370).

  So 0.80 is the between-round switch for a room whose round 1 shows Andrei/Moto-like bidders (visible top-store bids
  at 59-65k, re-snipes), as Scouting #2 proposed. It is not the default.

## Item 2: slot 2 must never stay empty while stores go unsold

### Claims

| spec claim | found | verdict |
|---|---|---|
| the case exists (G4: 5 unsold, G2: 4); unknown whether spice handles it | Spice already handles it. With one store held, main bids on a round that no rival stands on, unless slot discipline (`guardVeto`) expects a better store within reach. Base spice games ending with slot 2 empty: scrim-tf 0/256, scrim26-tf 0/256, scrim26-s2 0/256, scrim-s1 1/256, trialfield G2/G3 rooms 0/512, tf-sunday 0/3,072, scrim-zoo 0/256, suites 0-2 per 1,152. New unit test `TestLastRoundOneStoreBids`: holding one store, last round, no standing bid, main bids (43k or 86k paid). | **held (case exists), spice already covers it** |
| fixing it removes the starred 301 cells (-100 customers each) | The starred cells are the stylised rule's artifact: it "holds out for a better store and never fills slot 2". Spice fills. | **wrong for spice** |
| pass: 2 stores in 16/16 seeds in a trialfield scrimmage room | scrim-tf: main 256/256, every preset 256/256. scrim-s1: 255/256 for every variant. scrim26-tf: main 256/256, lift 0.75 255/256. | **pass** (main already) |

Where slot 2 stays empty:
1. **A poor last slot after a dear first store** (diverse room, 1-2 % of games). `guardReach` judges the stores to come
   reachable from the rivals' shown bids, not from our own cash, so discipline keeps waiting for stores we cannot
   afford. `slot2Fill` fixes exactly this case (unit test `TestFillPoorLastSlot`).
2. **The working-capital limit.** scrim-s1 game 234: store 1 cost 84,228 in round 18 of 24 (failsafe path), leaving
   15.8k. The leftovers sold for 15,000 (x3, 1-2 bidders) and 3,549, all above cash minus 2 working capitals, so no
   rule here changes it. The reserve decides, and that is out of this card's scope.

### The change: `slot2Fill` (off) with `slot2FillWC` 2

`auction_cp.go` `slot2FillOK` / `slot2FillCap`, hooked in `bidCap` and `guardVeto`. It requires all of:
- one store held, exactly one free slot, and no rival leading the round;
- the minimum bid fits the budget (cash - committed - 2 wc);
- every better store still to come is predicted to cost more than that budget: the minimum bid while `guardReach`'s
  slack lasts, otherwise the top rival's predicted bid.

Then it bids the minimum. `slot2FillWC` (added after the first lab batch) limits it further: it applies only while that
budget is at most 2 working capitals.

| variant (T=500) | trial suite | tf-g2 | scrim-tf | scrim-s1 |
|---|---|---|---|---|
| fill, no WC limit, vs main | -0.25 ± 0.22 | -0.90 ± 1.60 | -0.38 ± 0.56 | +0.60 ± 0.68 |
| fill + lift 0.75, no WC limit, vs lift 0.75 | -0.26 | | -0.92 | -1.75 |
| fill + lift 0.75, `slot2FillWC` 2, vs lift 0.75 | | | 0.00 (fires 0x) | 0.00 (fires 1x in 256) |

With 20-35k left after a lifted first store, the predicted prices of the stores to come were too pessimistic, and the
unlimited rule took weak stores early. With the limit it fires only when spice is really poor, which is rare.

## Item 3: cheap partner, no store held (`cheapPartnerFrac` 0.15, `cheapPartnerTol` 0.65)

### The change

`auction_cp.go`: it applies with no store held, maxStores >= 2, more than `dnqSafetyRounds` chances left, and no rival
standing at or above L = 0.15 x (cash - 2 wc). If the store is worth at least 0.65 x the second-best still for sale,
the round is exempt from slot discipline and the cap becomes L. Stores that are already wanted keep their cap. Rounds
the rule takes are kept out of omega (our contested win rate), so cheap wins do not inflate it.

### Claims

| spec claim | simulated | verdict |
|---|---|---|
| +98 customers in G4 (+0.35-0.45M) | scrim-s1 (scrimmage #1 families): +23 customers, +5.19 ± 1.88 %. scrim-tf (t24, trial imitations): +0.12 ± 0.23 | **held in the G4 field, ~3x smaller**; nothing in other fields on the same map |
| 0 in G2 / G3 | tf-g2 +0.57 ± 0.91, tf-g3 -0.20 ± 0.35, tf-g2-bench -0.31 ± 0.59, tf-g3-bench 0.00 | **held** |
| pass: trialfield scrimmage room > 0 at the lower bound | scrim-s1 [+3.3, +7.1] pass; scrim-tf [-0.11, +0.35] fail | **mixed** |
| pass: trialfield and finals40 not below 0 | finals40 suite +0.05 ± 0.21 and trialfield G2/G3 n.s. (pass); tf-sunday-trial -0.71 ± 0.54 and tf-sunday-finals40 -0.52 ± 0.48 | **fail** (small, significant) |
| must not fill slot 1 with a mid store where late top stores go cheap | That is the failure in tf-sunday-trial (15 changed games of 128). It fills slot 1 with a 12.9-25k one-zone store, then buys a mid store where main had two 43k two-zone stores (e.g. 216 + 232 customers -> 162 + 216) | **the risk is real** |

Tried and dropped: `cheapPartnerOpen` (only rounds with no bid at all): scrim-s1 +1.74 ± 1.58, tf-sunday-trial
-0.43 ± 0.54. Not better.

Numbers. `c135-cp.json` is the cheap partner alone against main; `c135-cp-lift75.json` is checked against
`c100-lift75.json` (the same games):

| cell (T=500) | cp vs main | cp + lift 0.75 vs lift 0.75 |
|---|---|---|
| scrim-s1 | **+5.19 ± 1.88** | +2.70 |
| scrim26-s2 | | +0.58 |
| scrim-tf / scrim26-tf | +0.12 ± 0.23 / | +0.16 / +0.09 |
| tf-g2 / tf-g3 / tf-g2-bench / tf-g3-bench | +0.57 ± 0.91 / -0.20 ± 0.35 / -0.31 ± 0.59 / 0.00 | |
| tf-sunday-trial / -finals40 / -triallike | **-0.71 ± 0.54** / **-0.52 ± 0.48** / -0.13 ± 0.48 | |
| scrim-zoo | +0.00 ± 0.33 | |
| suites trial / finals40 / triallike | -0.13 ± 0.30 / +0.05 ± 0.21 / +0.07 ± 0.23 | |
| T=200: suites; tf-sunday-trial | -0.07 ± 0.27 / +0.15 ± 0.20 / +0.20 ± 0.20; -0.69 ± 0.78 | |

The increments over lift 0.75 are differences of two paired means (same games), without their own interval: the rule
fires in 60-90 % of games but changes the outcome in few of them.

## DNQ

- **DNQ 0** in every cell of every run. That is about 90,000 simulated variant-games: every room above, both T, every
  preset.
- `team/reports/97/dnq_scan.py --suite crowded`: 5 rooms x 128 games, T=500, 12 stores per map, about 10 houses
  without a store per game.

| preset | dnq | one store | desperate path | failsafe |
|---|---|---|---|---|
| main | 0/640 | 629 | 569 | 0 |
| `c100-lift75.json` | 0/640 | 636 | 423 | 0 |
| `c135-fill.json` | 0/640 | 629 | 569 | 0 |
| `c135-cp.json` | 0/640 | 629 | 569 | 0 |
| `c135-all.json` | 0/640 | 635 | 426 | 0 |
| `c135-lift80.json` | 0/640 | 636 | 370 | 0 |

The lift takes store 1 before the desperate path is needed: desperate-path entries drop from 569 to 423. The cheap
partner and the fill are identical to main in these rooms (no qualifying round).

## Recommendation

| item | recommendation | file |
|---|---|---|
| 1 `topLiftFrac` | **default 0.75** (flip `TopLiftFrac` in `params.go`, `default.json` and card #100's defaults-off check in `auction_rush_test.go`) | `bot/params/c100-lift75.json`; `c135-lift80.json` as the switch for Andrei/Moto-heavy rooms |
| 2 slot 2 | **off**: spice already fills slot 2; the remaining case is a cash limit | `bot/params/c135-fill.json`, `c135-fill-lift75.json` (with `slot2FillWC` 2) |
| 3 cheap partner | **off by default**; preset for a room dominated by Andrei/Moto-like bidders (S1: +5.2 %, +2.7 on top of the lift) | `bot/params/c135-cp-lift75.json` |

Not done here: the default flip (#139 decides the merge set), and a between-round switch for the cheap partner.

Files:
- code: `bot/internal/spice/auction_cp.go` (new, both rules), hooks in `auction.go` (`bidCap`) and `auction_guard.go`
  (`guardVeto`, omega filter);
- params: `params.go` (`cheapPartnerFrac` 0, `cheapPartnerTol` 0.65, `slot2Fill` false, `slot2FillWC` 2, all = main);
- tests: `auction_cp_test.go`;
- presets: `c135-cp.json`, `c135-cp-lift75.json`, `c135-fill.json`, `c135-fill-lift75.json`, `c135-all.json`,
  `c135-lift80.json`.

