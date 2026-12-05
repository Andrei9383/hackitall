# Card #113: ladder-sq's left tail in the all-in room

Branch `card/113`, built on main 66feb34 (main 43bcb49 merged in at the end). ladder-sq = `bot/params/ladder-sq.json` = `{"ladderPrice": 2, "rivalCond": 2}`
(card #78). Question for I18 (making it the default): where does its fatter left tail come from (allin room -4.0 %,
17 vs 7 games below -25 %, #86 run 6690), and can a fix remove it without losing the mean gains?

**Short answer.** The card's hypothesis ("the ladder underprices top stores while the all-in houses are dormant") is
**mostly wrong**. The tail comes from **rivalCond 2's room fit** (log price on log customers, one fit for every
rival with no price history of its own). In the all-in room 19 % of the rivals' wins are stores taken for next to
nothing: allin's leftover buys at 1-7 coins, plus vanilla-gemini (v1) and scavenger buying stores at 100-200 coins
that nobody else bid on. In log space these wins drag the fit down: its slope sits at the clamp (1.20) and it
prices a 300-customer store at 10-25 k when contests clear at 35-45 k. Spice's decisive bid (`v2Amount`) then shades
to 20-35 k and loses the store, nearly always to a vanilla-gemini-v2. Less often, the ladder walk's cap falls below
the price.

**Fix.** `ladderFitFloor` / `ladderFitScope` (off by default, main is bit-identical): fit without the wins whose price
per customer is below `floor` x the upper quartile of the rivals' prices per customer. The preset
**`bot/params/ladder-sq-v2.json`** = ladder-sq + `ladderFitFloor 0.1`, `ladderFitScope 1` (the robust fit is used only
for the decisive bid; the ladder walk is unchanged).

Measured on a fresh seed (113200, finals40, T=500, 128 games), the allin room loss vs main **halves**: -4.7 % → -2.2 %.
The A/B vs ladder-sq is +2.6 % [+0.1, +5.0], and the games below -25 % drop from 17 to 9 (main has 6). The mean gains
are kept: likely +8.2 % vs main (ladder-sq +8.0 %), finals40 +0.8 % [+0.1, +1.6] (ladder-sq +0.2 % [-0.7, +1.0]).
Diverse rooms and the one-rusher pair hold.

Applying the robust fit to the walk too (scope 0) removes the rest of the allin loss (-0.6 % [-2.0, +0.8], tails 6 vs
6). But it costs about -3 % in the likely covaliu rooms, so it is not the preset.

Code: `bot/internal/spice/auction_ladder.go` (`ladder.stats(floor)`, `fitLogLog`, `upperQuartile`, `robustFit`,
`rivalBidModel(..., amt)`), `params.go` (`LadderFitFloor`, `LadderFitScope`), `bot/params/default.json` (0, 0). Tests:
`bot/internal/spice/ladderfit_test.go`. The diagnostic test `trace113_test.go` and the variant presets were removed
from the branch after review; they are at commit 3863b18 (see Reproduce). Tools in
`team/reports/113/`: `tails113.py` (lists the games where one entry ends far below the other, with replay commands),
`classify113.py` (replays both arms with `--bid-log` and labels each game), `identity_check.py`.

## 1. The card's claims, checked

| claim | verdict | evidence |
|---|---|---|
| #86 run 6690 (finals40, seed 86000, T=500, 128 games): control +2.4 % [+1.0, +3.7], allin -4.0 % [-6.5, -1.6], tails 17 vs 7 | **held** | Reproduced at 349b578. At current main 66feb34, same seed (lab #7171): control +1.93 % [+0.52, +3.33], allin -3.54 % [-6.14, -0.95], tails 16 vs 6. On a fresh seed 113200 (#7198): allin -4.7 % [-7.2, -2.1], tails 17 vs 6. Seed 113400 (#7206): allin +0.2 % [-2.0, +2.5] in total, but tails 14 vs 10 and allin-mild -2.5 % [-6.2, +1.1], 41 vs 26. |
| #111 runs 7109/7110 (likely, one rusher, seed 78960, 192 games): rusher room +6.76 % [+3.71, +9.80]; games below -25 % of main's control: control 9 vs 0, room 13 vs 10 | **numbers held, reading wrong** | #7172 gives the same numbers. But the gauntlet tail is asymmetric: it counts games below 0.75 x *the baseline's* control score, so main's own control can never be a tail. Symmetric count, same games: ladder-sq < 0.75 x main in **9** control games, main < 0.75 x ladder-sq in **18**. That is variance in both directions with a positive net (+2.94 %), not a left tail. ladder-sq-v2 does not change these 9 games (30.0 M vs 28.9 M; main 43.3 M). |
| #86 g20 (seed 41, finals40, T=500): the ladder priced 295/298-customer stores at 15-18 k at rounds 22-25; they sold to all-in houses for 88 k | **held** (current code, `trace113_test.go`) | At r23-25 ladder-sq prices the 290-312 c stores still to come at 12.7-18.6 k. Kestrel Outfitter (295 c) and Flint Trading Post (298 c) then sell to allin-3 / allin-2 for 88 k at r26 / r32. Meanwhile spice skips Basalt Depot (242 c, sold for 10.9 k at r24, main's cap 24.6 k, ladder-sq's cap 0). Over r20-r24 the fit's slope jumps between 1.20 and 0.47 as wins at 7, 5, 505 and 4 coins come in. Score: main 1.34 M, ladder-sq 1.23 M, **ladder-sq-v2 1.52 M**. |
| #86's switches live on main in `auction_contest*.go` and can be reused | **wrong** | They exist only on commit 18af2ff (card/86). There is no `auction_contest*.go` on main. |
| Hypothesis: "the ladder underprices top stores while the all-in houses are dormant, so spice passes on good current stores" | **mostly wrong** | See section 2. Spice usually did bid, with a cap above the price, and lost to vanilla-gemini-v2. The stores to come are underpriced (g20 is real), but so is every other store, whoever buys it: the room fit is polluted. One-shot buyers taking better stores after a skip: 2 of 12 games. |

## 2. Mechanism (finals40 allin room, seed 86000, #7171, ladder-sq vs main on the same games)

Twelve games where ladder-sq ends below 0.75 x main *in the same game* (9, 14, 18, 25, 40, 56, 63, 77, 84, 89, 104,
105), against 4 the other way. Every one was replayed locally with `--bid-log` (`classify113.py`) and with the
ladder probe (`trace113_test.go`, which prints main's (M0) and ladder-sq's (SQ) cap, worth and bid each round).

Labels (`classify113.py`, 12 games): **unspent 11** (ladder-sq spent 14-57 k on stores vs main's 69-89 k), **outbid
10**, filler 8, desperate 7, one-store 2, skip 2, better-gone 2.

Rounds where ladder-sq bid and lost (trace, 12 games):
- **51 lost rounds**, 37 of them on stores with ≥ 200 customers. **50 went to a vanilla-gemini-v2** (one to vanilla-gemini),
  at 24-41 k. None went to an all-in house.
- In 48 of 51, ladder-sq's cap was above the clearing price. In 40 it was the same cap as main's (the first-store
  budget, ~42-46 k). Main's decisive bid in the same state would have cleared the price in 47 of 51.
- On the ≥ 200-customer stores, the amount we actually bid was a median 0.85 x the price: `v2Amount` shaded it. Example, g9 r34-r39 (330, 395,
  345, 230 c): cap 41,995 for both models. Main bids 41,995; ladder-sq bids 27.7 k / 35.2 k / 35.2 k / 35.1 k and loses
  each to 33-41 k. g9 ends 4.37 M vs main's 5.94 M.
- A second, smaller channel is the walk's cap. In **12 rounds (7 games)**, ladder-sq's cap fell below the price of a
  ≥ 200-customer store that main's bid would have won (g25 r18: cap 8.1 k, store sold for 28.4 k, main bid 42.0 k).

Why the decisive bid shades: under rivalCond 2, `v2Rivals` predicts each rival with no price history from the room
fit `log price = a + b log q`. The fit is OLS over every rival win above 1 coin. In the 12 games:

| | rival wins > 1 coin | below 0.1 x upper-quartile price/customer | by house | fit slope | fit at 300 c | same fit without them |
|---|---|---|---|---|---|---|
| allin room, 12 tail games | 417 | **78 (19 %)** | vanilla-gemini 30, scavenger 24, allin 23, vanilla-gemini-v2 1 | 1.20 (clamp) in 12/12 | 10.0-25.6 k | 40.0-58.0 k |
| control, 2 tail games (37, 118) | 68 | 0 | — | 0.43-0.50 | 32.7-36.4 k | same |

Two things push the near-free wins in. Allin buys its second store at high + 1 (1-7 coins). And once allin has taken
the top quarter of the stores at 54-88 k, the cheap houses (vanilla-gemini v1, scavenger) pick up uncontested stores at
100-200 coins. One 4-coin win weighs as much in the log fit as one 40 k win, so the slope hits its clamp and the
intercept sinks. A contested 300-customer store is then predicted at a quarter of its price. Main's model (each
rival's own median, else the room **median** price per customer) is robust to this, so main bids its cap.

## 3. The fix

`ladderFitFloor` (0 = off) and `ladderFitScope` in `params.go`. In `ladder.stats(floor)` (`auction_ladder.go`), the
fit is computed twice: once over every win (as before), and once without the wins whose price per customer is below
`floor` x the upper quartile of the wins' prices per customer. The upper quartile still works when up to 3/4 of the
wins are leftovers; the median would not. With fewer than 4 wins left, the robust fit is not used and auction v2's
own bid applies. `rivalBidModel(..., amt)` picks the robust fit where `robustFit(amt)` says so:
`ladderFitScope` 0 = everywhere, 1 = the decisive bid only (`ladderRivalBid` → `v2Amount`), 2 = the walk only.

Nothing is keyed on allin. The rule reads only the room's closed prices, and the unit test shows the same set of wins
is kept for any floor from 0.03 to 0.5. In-sample, the 12 tail games total main 40.81 M, ladder-sq 26.04 M, floor 0.05
/ 0.10 / 0.25 (scope 0) 40.16 / 40.16 / 40.03 M, floor 0.10 scope 1 39.22 M. It was also checked against two allin
variants with other constants (section 5.4).

Unit tests (`ladderfit_test.go`): defaults off, ladder-sq.json unchanged, invalid values refused, a scope without a
floor is inert; the robust fit drops the leftovers (8 contested + 6 leftover wins: raw fit far below the market,
robust within 10 %); scope semantics; fewer than 4 contested wins → not used; in a sale world, scope 1 leaves the cap
alone and lifts the decisive bid above the market while the raw fit shades below it. `cd bot && go test ./...` passes.

**Scope fix after review.** As first submitted, `ladderRivalBid` always told `rivalBidModel` "decisive bid", so with
`ladderPrice` 0 scope 1 also moved the cap: there the cap prices the alternatives through `v2Rivals` (v2Cap's
fallback and `ladderPrices` with walk 0), and scope 2 never applied. `v2Rivals` now takes `amt`: `v2Best` (the
decisive bid, also used by the whale flag) passes true, the two cap paths pass false. Nothing changes with floor 0
(`robustFit` ignores `amt`), nor for ladder-sq-v2 (walk 2: its cap never reaches those paths); see the identity run
below. `TestLadderFitScopeWithoutWalk` pins it (ladderPrice 0: scope 1 leaves the cap and the alternatives' prices
as with floor 0; scope 2 moves them; it fails on the old call sites).

## 4. Identity (lab #7189, a496e1e = the code of every later commit on this branch)

`team/reports/113/identity_check.py --base 66feb34 --games 32 --seed 113500 --ticks 500`. Main 66feb34 vs card/113 with
the fix off, for spice's defaults **and** for ladder-sq. Cells: control, warrior, covaliu-notoken, allin,
faulty-crash, gta67, rusher, rusher-mild, rusher-strong (likely), likely T=200, scenarios. Base vs branch identical
32/32 in all 22 cells; branch vs branch `--trace` identical 32/32 in all 22. Negative control (control vs warrior
lineup, same games): 0/32 identical, so the comparison is not vacuous. **ALL IDENTICAL**.
After `lab sync` (merge of main 43bcb49, which brought #96, #102, #106), the check was run again against 43bcb49 (lab
#7219, branch 948cadb, seed 113600): again ALL IDENTICAL, 44 of 44 comparisons at 32/32, negative control 0/32.
After the scope fix and the trim (931f9c7), `identity_check.py --base 3863b18 --us
spice+spice@bot/params/ladder-sq.json+spice@bot/params/ladder-sq-v2.json` (lab #7284, seed 113700): ALL IDENTICAL for
spice's defaults, ladder-sq **and ladder-sq-v2**, every cell 32/32, `--trace` too, negative control 0/32. Every result
above therefore holds for the code as merged.

## 5. Lab cells

Total-score change = sum(us) / sum(base) - 1 over the same games, 95 % interval of the paired mean difference. Tails =
games below 0.75 x the baseline's control score (the gauntlet's definition), shown as us/base. 128 games per room. All
gauntlet cells use the 7-room list control, allin, rusher, covaliu, covaliu-notoken, gta67, faulty-timeout.

### 5.1 Screening, seed 113000, T=500, vs ladder-sq (picks the scope)

| run | variant | suite | control | allin (tails) | covaliu | covaliu-notoken | all rooms |
|---|---|---|---|---|---|---|---|
| 7190 | floor 0.1, scope 0 | finals40 | -0.1 [-0.6, +0.3] | +1.8 [-1.4, +5.0] (11/19) | -0.6 [-1.5, +0.3] | -0.7 [-1.6, +0.2] | +0.1 [-0.5, +0.7] |
| 7191 | floor 0.1, scope 0 | likely | +0.6 [-0.2, +1.5] | +0.9 [-1.5, +3.2] (19/22) | -0.7 [-2.5, +1.0] | -0.8 [-2.4, +0.9] | +0.2 [-0.5, +0.9] |
| 7192 | floor 0.1, scope 1 | finals40 | -0.4 [-1.4, +0.6] | +1.7 [-1.3, +4.8] (13/19) | +0.1 [-0.8, +1.1] | +0.2 [-0.7, +1.1] | +0.4 [-0.1, +0.9] |
| 7193 | floor 0.1, scope 1 | likely | +0.2 [-0.2, +0.5] | +1.4 [-0.7, +3.6] (18/22) | -0.9 [-2.5, +0.8] | -0.8 [-2.4, +0.7] | +0.1 [-0.6, +0.7] |

The two scopes tie at this seed. Scope 1 was picked for the preset because it is the smaller change (the cap and the
walk stay as in ladder-sq). Seed 113200 below confirmed the choice: scope 0 costs about 3 % in the likely covaliu rooms.

### 5.2 Acceptance, seed 113200, T=500 (T=400 in brackets where it matters)

ladder-sq-v2 vs **ladder-sq** (#7194 finals40, #7195 likely):

| room | finals40 | tails | likely | tails |
|---|---|---|---|---|
| control | +0.3 [-0.1, +0.8] | 0/0 | +0.3 [-0.4, +1.0] | 0/0 |
| allin | **+2.6 [+0.1, +5.0]** (T=400 +2.7 [+0.4, +5.1]) | 8/16 | +1.0 [-1.4, +3.4] | 21/26 |
| rusher | +0.1 [-0.3, +0.6] | 27/27 | -0.3 [-1.8, +1.2] | 17/20 |
| covaliu | +0.0 [-0.7, +0.8] | 37/38 | -0.4 [-1.3, +0.4] | 13/15 |
| covaliu-notoken | +0.7 [+0.0, +1.4] | 32/34 | **-1.3 [-2.4, -0.1]** (T=400 -1.3 [-2.6, -0.1]) | 16/14 |
| gta67 | +0.6 [-0.3, +1.5] | 0/2 | +0.6 [-0.4, +1.5] | 3/3 |
| faulty-timeout | +0.3 [-0.3, +0.8] | 12/14 | +1.1 [-0.5, +2.7] | 8/12 |
| all rooms | **+0.7 [+0.2, +1.2]** | | +0.1 [-0.4, +0.7] | |

vs **main** (`--baseline spice`). ladder-sq-v2: #7196 finals40, #7197 likely. ladder-sq for reference: #7198, #7199.
Scope 0 (`c113-f10.json`, at 3863b18): #7213, #7214.

| room | v2 finals40 | tails | ladder-sq finals40 | tails | scope 0 finals40 | tails |
|---|---|---|---|---|---|---|
| control | -0.5 [-1.8, +0.9] | 1/0 | -0.8 [-2.1, +0.5] | 1/0 | -0.9 [-2.2, +0.4] | 1/0 |
| allin | **-2.2 [-3.9, -0.5]** (T=400 -2.0 [-3.8, -0.2]) | **9/6** (T=400 8/5) | -4.7 [-7.2, -2.1] | 17/6 | -0.6 [-2.0, +0.8] | 6/6 |
| rusher | +3.2 [+1.3, +5.2] | 28/32 | +3.1 [+1.2, +4.9] | 27/32 | +2.5 [+0.8, +4.2] | 28/32 |
| covaliu | +0.8 [-0.6, +2.3] | 39/41 | +0.8 [-0.7, +2.3] | 40/41 | +0.5 [-0.8, +1.9] | 40/41 |
| covaliu-notoken | +1.5 [+0.3, +2.7] | 32/41 | +0.8 [-0.5, +2.0] | 35/41 | +0.7 [-0.5, +1.9] | 36/41 |
| gta67 | +3.1 [+0.8, +5.3] | 1/5 | +2.4 [+0.0, +4.9] | 2/5 | +3.1 [+0.8, +5.3] | 1/5 |
| faulty-timeout | +0.4 [-1.7, +2.4] | 12/10 | +0.1 [-2.0, +2.2] | 14/10 | +0.2 [-1.6, +2.0] | 11/10 |
| all rooms | **+0.8 [+0.1, +1.6]** | | +0.2 [-0.7, +1.0] | | +0.8 [+0.0, +1.5] | |

| room | v2 likely | tails | ladder-sq likely | tails | scope 0 likely | tails |
|---|---|---|---|---|---|---|
| control | +8.0 [+4.3, +11.7] | 3/0 | +7.6 [+4.0, +11.3] | 2/0 | +7.7 [+4.1, +11.3] | 2/0 |
| allin | +3.1 [-0.2, +6.5] | 22/23 | +2.1 [-1.6, +5.8] | 27/23 | +2.3 [-1.0, +5.7] | 23/23 |
| rusher | +6.0 [+2.4, +9.5] | 15/15 | +6.3 [+2.9, +9.7] | 15/15 | +6.1 [+2.5, +9.6] | 14/15 |
| covaliu | +9.1 [+4.9, +13.3] | 15/23 | +9.5 [+5.5, +13.6] | 13/23 | +6.6 [+2.7, +10.5] | 16/23 |
| covaliu-notoken | +9.0 [+5.2, +12.9] | 12/27 | +10.5 [+6.6, +14.3] | 11/27 | +7.0 [+3.2, +10.7] | 15/27 |
| gta67 | +9.7 [+6.1, +13.2] | 4/9 | +9.1 [+5.5, +12.6] | 4/9 | +9.6 [+6.0, +13.1] | 4/9 |
| faulty-timeout | +12.4 [+8.2, +16.7] | 6/20 | +11.2 [+6.9, +15.6] | 11/20 | +13.1 [+9.1, +17.1] | 6/20 |
| all rooms | **+8.2 [+5.9, +10.4]** | | +8.0 [+5.6, +10.4] | | +7.5 [+5.3, +9.7] | |

T=400 tells the same story in every cell (finals40 all rooms: v2 +0.9 [+0.2, +1.7], ladder-sq +0.3 [-0.6, +1.1];
likely: v2 +8.1 [+5.8, +10.4], ladder-sq +8.0 [+5.6, +10.4]).

### 5.3 Scope 0 vs ladder-sq, seed 113200 (#7216 finals40, #7217 likely)

finals40: allin **+4.3 [+1.6, +7.0]**, tails 6/16; control -0.1 [-0.5, +0.3]; all rooms +0.6 [+0.1, +1.1].
likely: covaliu **-2.7 [-4.1, -1.2]** (tails 23/15), covaliu-notoken **-3.1 [-4.7, -1.6]** (21/14), all rooms -0.5
[-1.2, +0.3]. T=400 is the same: -2.9 / -3.0. Robust prices in the walk raise the caps everywhere. In the allin room
that is what spice needs. In likely, against covaliu, it overpays: ladder-sq's low walk caps were helping there.

### 5.4 Allin with other constants (finals40, seed 113400, T=500)

Two allin variants made only for this check (at commit 3863b18: `bot/params/zoo/c113-allin-mild.json`: top 15 %, topShare 0.7, leftover
0.2; `c113-allin-wide.json`: top 40 %, topShare 0.6, first 0.9, lead 0.4-1.2 s), plus the stock allin.

| run | us vs base | control | allin-mild (tails) | allin-wide (tails) | allin (tails) | all rooms |
|---|---|---|---|---|---|---|
| 7204 | v2 vs ladder-sq | +0.2 [-0.1, +0.4] | +2.9 [-0.3, +6.0] (36/46) | +0.2 [-0.8, +1.2] (9/9) | +0.8 [-1.0, +2.5] (8/16) | +0.9 [+0.1, +1.7] |
| 7205 | v2 vs main | +2.1 [+0.7, +3.5] | +0.3 [-1.7, +2.2] (31/26) | +0.6 [-0.5, +1.7] (7/8) | +1.0 [-0.6, +2.6] (6/10) | +1.0 [+0.3, +1.8] |
| 7206 | ladder-sq vs main | +1.9 [+0.5, +3.4] | -2.5 [-6.2, +1.1] (41/26) | +0.4 [-0.9, +1.7] (8/8) | +0.2 [-2.0, +2.5] (14/10) | +0.1 [-1.0, +1.2] |

### 5.5 Diverse rooms, seed 113200, T=500 (T=400 in brackets)

| run | us vs base | diverse room total | tails | control total |
|---|---|---|---|---|
| 7200 | v2 vs ladder-sq, diverse-finals40 | +0.9 [-1.8, +3.7] (+1.6 [-1.1, +4.4]) | 80/78 | +0.3 [-0.1, +0.8] |
| 7201 | v2 vs ladder-sq, diverse-likely | -1.1 [-4.2, +2.0] (-0.9 [-4.1, +2.3]) | 72/71 | +0.3 [-0.1, +0.8] |
| 7202 | v2 vs main, diverse-finals40 | +0.6 [-4.7, +5.9] (+2.0 [-3.2, +7.3]) | 86/84 | -0.5 [-1.8, +0.9] |
| 7203 | v2 vs main, diverse-likely | +2.7 [-1.9, +7.2] (+2.4 [-2.0, +6.8]) | 78/82 | -0.5 [-1.8, +0.9] |

### 5.6 One rusher, likely (team/reports/100/pair_ab.py, 192 games, T=500, baseline main)

| run | us | seed | A/B in the rusher room | A/B in control | room vs control (us / main) | tails room/ctl (us; main) |
|---|---|---|---|---|---|---|
| 7207 | ladder-sq-v2 | 78960 | **+5.54 [+2.46, +8.61]** | +3.64 [+0.68, +6.61] | -1.78 [-3.71, +0.14] / -3.55 [-6.10, -0.99] | 13/8; 10/0 |
| (#7172) | ladder-sq | 78960 | +6.76 [+3.71, +9.80] | +2.94 [-0.18, +6.06] | | 13/9; 10/0 |
| 7208 | ladder-sq-v2 | 113300 | **+2.95 [+0.57, +5.33]** | +3.56 [+1.22, +5.89] | -2.34 [-4.18, -0.50] / -1.77 [-4.02, +0.49] | 15/7; 14/0 |
| 7209 | ladder-sq | 113300 | +3.46 [+1.00, +5.92] | +3.44 [+1.11, +5.77] | -1.74 [-3.67, +0.18] / -1.77 | 15/8; 14/0 |

### 5.7 What is left of the allin tail (lab #7215, ladder-sq-v2 vs main, seed 113200, allin room)

Symmetric: v2 < 0.75 x main in 7 games (0, 2, 5, 31, 49, 62, 101); main < 0.75 x v2 in 1. Replays (local, same
games), totals over the 7: main 24.53 M, ladder-sq 21.47 M, v2 17.71 M, scope 0 22.50 M. Scope 0 brings games 0, 5,
31 and 101 back to main's score: what remains is the walk channel. Games 2, 49 and 62 are lost by both scopes but
not by ladder-sq. These numbers are selected on v2's worst games, so they are biased against v2; the paired cells
above are the fair comparison.

## 6. Acceptance, item by item (ladder-sq-v2)

| criterion | result |
|---|---|
| allin vs main CI not below 0, **or** A/B vs ladder-sq in allin excludes 0 with the loss shrinking | **met by the second clause**: vs ladder-sq +2.6 [+0.1, +5.0] (T=400 +2.7 [+0.4, +5.1]); vs main -4.7 → -2.2 [-3.9, -0.5]. The first clause is not met at seed 113200 (it is at seed 113400: +1.0 [-0.6, +2.6]). |
| tails ≤ main's + 2 per room | **missed by one in two cells**: finals40 allin 9 vs 6 (T=400 8 vs 5; ladder-sq 17 vs 6); likely control 3 vs 0 (ladder-sq 2 vs 0; the baseline's control can never be its own tail). Missed by 3 in allin-mild (31 vs 26, limit 28; ladder-sq 41 vs 26). Every other room is met. |
| control A/B vs ladder-sq not below 0 | **met**: finals40 +0.3 [-0.1, +0.8], likely +0.3 [-0.4, +1.0], seed 113400 +0.2 [-0.1, +0.4], seed 113000 -0.4 [-1.4, +0.6] / +0.2 [-0.2, +0.5]. |
| diverse rooms hold | **met**: no cell significant either way (5.5). |
| one-rusher pair holds | **met**: +5.54 % (seed 78960) and +2.95 % (113300) vs main in the rusher room, both CIs above 0; within noise of ladder-sq. |
| fix off = main | **met**: identity check ALL IDENTICAL (section 4). |

## 7. Recommendation for I18

- If the default switches to the ladder, switch to **`ladder-sq-v2.json`**, not `ladder-sq.json`. Same likely gain
  (+8.2 % vs main), better finals40 (+0.8 % [+0.1, +1.6] vs +0.2 %), half the allin loss, about half its tail games.
  Main's behaviour is untouched until someone sets the two parameters.
- **Known costs left:** (a) the allin room on finals40 is still -2.2 % [-3.9, -0.5] vs main at seed 113200, but not at
  seed 113400 (+1.0 %). It comes from the walk's cap, still fed by the polluted fit. (b) likely covaliu-notoken is
  -1.3 % [-2.4, -0.1] vs ladder-sq at seed 113200 (-0.8 % [-2.4, +0.7] at 113000). It is still +9.0 % vs main.
- Scope 0 (robust fit in the walk too) closes (a) but costs -2.7 / -3.1 % in the likely covaliu rooms. Do not use it
  as it is. A follow-up could find out why the walk's low caps pay off against covaliu, then fix the walk on that
  basis instead of with the fit.
- The #111 "control 9 vs 0" tail is an artefact of the asymmetric tail count (18 games go the other way). It should
  not block I18.

## Reproduce

```
cd bot && go test ./...                                   # unit tests, incl. ladderfit_test.go
python3 team/reports/113/identity_check.py --base 66feb34 --games 32 --seed 113500 --ticks 500
python3 team/reports/113/identity_check.py --base 3863b18 \
    --us spice+spice@bot/params/ladder-sq.json+spice@bot/params/ladder-sq-v2.json  # the scope fix changes nothing
python3 arena/gauntlet.py --us spice@bot/params/ladder-sq-v2.json --baseline spice@bot/params/ladder-sq.json \
    --rooms control,allin,rusher,covaliu,covaliu-notoken,gta67,faulty-timeout --suite finals40 --ticks 500,400 \
    --games 128 --seed 113200                             # on the lab: lab submit 113 --run league ...
python3 team/reports/113/tails113.py --us spice@bot/params/ladder-sq.json --baseline spice --rooms allin \
    --suite finals40 --seed 86000 > tails.txt && python3 team/reports/113/classify113.py tails.txt --rooms allin
git checkout 3863b18   # the trace test and the variant presets below live only there
C113_TRACE=1 C113_LINEUP='spice@/abs/bot/params/ladder-sq.json:1+vanilla-gemini-v2:5+allin:4+vanilla-opus-v2:1+vanilla-gemini:3+vanilla-opus:2+creeper:1+profitmax:1+scavenger:1+sniper:1' \
    C113_SEED=41 C113_GAME=20 go test ./internal/spice -run TestTrace113 -v    # (in bot/) the g20 trace
```

Variant files used only for this card, removed from the branch after review and kept at commit 3863b18
(`git show 3863b18:<path>`): `bot/params/c113-f05.json`, `c113-f10.json` (scope 0), `c113-f10-amt.json`
(= ladder-sq-v2), `c113-f10-walk.json` (scope 2), `c113-f25.json`; `bot/params/zoo/c113-allin-mild.json`,
`c113-allin-wide.json`. Scope 0 is `{"ladderPrice": 2, "rivalCond": 2, "ladderFitFloor": 0.1}`.
