# Card #78: future stores as a depletion ladder, rival bids conditioned on store count / cash share

Branch `card/78`. Flags are default off (`ladderPrice 0`, `rivalCond 0`): with both off spice is bit-exact with main
(same scores in a 2-game check, after the #85 merge and again after the last main sync, 6041ac1). Code: `bot/internal/spice/auction_ladder.go` (new) and four hooks:
`spice.go` (field), `auction.go` (observe and probe), `auction_guard.go` `v2Worth` (`ladderAltPrice`) and `v2Rivals`
(`ladderRivalBid`). Params: `ladderPrice`, `ladderOrders`, `rivalCond` (end of `params.go`). Offline evaluation:
`bot/cmd/auctioneval`. Paired A/B in mixed rooms: `team/reports/card78_abpair.py`.

## Claims checked

| claim | verdict | evidence |
|---|---|---|
| (a) v2Worth prices every alternative at today's top predicted rival bid | holds, with one exception | `auction_guard.go` v2Worth: the `g = S-1-F` lowest-pi alternatives are priced at the minimum bid, the rest at `rs[0].bid` of `v2Rivals` (~l.705-716 before #85; #85 inlined the same loop) |
| (b) a rival's bid = its own median price per customer x customers, else the room's, capped by cash | holds | `v2Rivals` (~l.629-666 before #85) |
| quality-adjusted prices fall over the sale | broadly holds, not monotone | auctioneval part 1: high early (DNQ-fear phase), flat in the middle, collapse at the end |
| condition on each rival's store count (C2) | wrong | the winner's store count does not move the price per customer; model MC predicts worse than M0 (MAE 17.9k vs 16.8k) |
| covaliu's 66k bids can be predicted from its balance | partly | after its first win, its own share x cash (RivalCond 6) predicts its next bid; no learned model predicts the first 66k (no history). Measured: open-store MAE on covaliu's wins M0 15.1k, M6 14.4k (finals40, no-token) |
| raising the cap on our top-two targets wins those stores back | wrong | on the top-2 targets a rival took, v2Worth was above the price in 80-99 % of cases but bidCap (budget guards: 50 % first-store budget) only in 8-57 %. `firstStoreBudgetFrac 0.75` costs **-5.6 % [-8.1, -3.1]** on finals40 (control and covaliu rooms, 64 games, T=50/200) |
| gta67 proposal 2: drop rivals that own all their stores from the forecast | already in v2 for the present | `v2Rivals` skips `maxS - t.Stores <= 0`; the ladder adds the future (rivals fill up along the walk) |
| saboteur: keep rule 2 on with the ladder | consistent | not re-measured here; ladder-ss with rule 2 on > off in his smoke |

## What was built (all behind flags)

- `ladderPrice` (C1): 1 = depletion ladder in value order; 2 = the same over `ladderOrders` (48) sampled sale orders,
  the open store first (deterministic local rand seeded by the sale state).
- `rivalCond` (C2): 1 store count; 2 room log-log fit of the top bid on customers; 3 cash share by store-count regime;
  4 inflation; 5 log-log + room phase; 6 a rival's own share of its cash; 7 = 3 for rivals seen leading or winning a
  round, auction v2's bid for idle ones (crashed/idle rivals are not priced at share x untouched cash).
- Params files: `ladder-off/s0/sq/ss/sp/si/s6/s7.json`, `first-budget-075.json` (experiment only).
- Tests: `auction_ladder_test.go` (defaults off, slot/cash depletion, deterministic orders, models 1/3/5/6/7, probe
  changes nothing).

## Prediction error (auctioneval, 96 games per field, T=500, seed 78000; MAE / bias in money)

All models over-predict the top rival bid. The depletion ladder cuts the bias by about a third; the room fit (SQ) is the
best single predictor on the open store.

| suite | field | run | all: M0 | S0 | SQ | SS | open MAE: M0 | S0 | SQ | SS | bid->skip flips vs M0: S0 / SQ / SS |
|---|---|---|---|---|---|---|---|---|---|---|---|
| finals40 | control | 5876 | 16.8k / +15.3k | 12.2k / +10.4k | 11.0k / +9.6k | 10.6k / +8.1k | 11.8k | 11.6k | 7.5k | 9.7k | 2.4% / 5.8% / 8.8% |
| finals40 | strong | 5877 | 18.0k / +16.8k | 12.0k / +10.0k | 11.8k / +8.9k | 12.0k / +7.4k | 13.6k | 13.4k | 8.8k | 12.0k | 3.4% / 5.5% / 9.4% |
| finals40 | allin | 5878 | 24.2k / +22.0k | 17.1k / +14.0k | 17.3k / +13.2k | 15.8k / +9.2k | 15.7k | 15.5k | 13.3k | 20.2k | 5.6% / 6.0% / 8.9% |
| finals40 | covaliu | 5879 | 23.1k / +21.8k | 17.7k / +16.0k | 17.5k / +15.3k | 16.4k / +12.3k | 14.9k | 14.7k | 11.4k | 16.6k | 4.5% / 5.8% / 9.9% |
| finals40 | covaliu no-token | 6117 | 22.3k / +19.4k | 17.2k / +13.7k | 17.3k / +12.9k | 16.0k / +9.5k | 15.8k | 15.7k | 12.8k | 17.1k | 4.1% / 5.5% / 10.6% |
| finals40 | gta67 | 6118 | 23.0k / +21.3k | 16.3k / +14.2k | 14.4k / +12.7k | 13.7k / +11.1k | 15.5k | 15.2k | 9.1k | 12.0k | 4.9% / 8.6% / 10.9% |
| finals40 | covaliu:2+gta67:2 | 6119 | 24.2k / +22.9k | 17.9k / +16.5k | 17.6k / +16.1k | 15.7k / +12.8k | 14.6k | 14.4k | 11.0k | 14.5k | 4.7% / 6.9% / 10.5% |
| likely | control | 5881 | 14.4k / +10.6k | 8.8k / +5.6k | 8.7k / +5.4k | 9.1k / +5.4k | 12.1k | 12.2k | 9.2k | 14.0k | 7.1% / 8.1% / 9.0% |
| likely | strong | 5882 | 16.7k / +12.9k | 9.6k / +4.6k | 9.7k / +4.3k | 10.4k / +3.5k | 15.3k | 19.0k | 11.3k | 15.0k | 9.4% / 10.1% / 11.3% |
| likely | allin | 5883 | 15.8k / +12.2k | 10.3k / +6.2k | 9.9k / +5.1k | 10.5k / +4.9k | 12.8k | 16.6k | 10.0k | 21.0k | 5.5% / 6.6% / 7.1% |
| likely | covaliu | 5884 | 14.5k / +11.7k | 9.5k / +6.8k | 9.1k / +5.9k | 9.4k / +5.8k | 11.2k | 14.5k | 9.5k | 16.3k | 6.9% / 7.8% / 9.1% |
| likely | covaliu no-token | 6120 | 15.3k / +10.6k | 10.5k / +5.0k | 10.2k / +3.1k | 10.9k / +3.1k | 14.1k | 20.1k | 12.1k | 18.7k | 7.7% / 9.8% / 11.0% |
| likely | gta67 | 6121 | 16.0k / +12.1k | 9.9k / +6.7k | 9.6k / +6.1k | 10.0k / +6.4k | 13.3k | 14.2k | 9.7k | 16.4k | 7.4% / 8.6% / 9.0% |
| likely | covaliu:2+gta67:2 | 6122 | 15.9k / +12.5k | 10.1k / +7.2k | 9.7k / +6.4k | 9.9k / +6.2k | 12.4k | 14.7k | 9.8k | 15.9k | 7.2% / 8.4% / 9.4% |

"all" = every (store, round) prediction made at the first look at each round (the open store and every store still to
come; ~60-150k per field), as MAE / bias. Target = a rival's winning price, the minimum bid if unsold, the top rival bid
seen when spice won (censored). Auctions are T-blind under the finals preset (identical bids at T=50 and T=500, md5
checked), so prediction error does not depend on T; only the score impact does. M6/S6 (own cash share) are 0.4-3.5k better than M0/S0 on "all"
(not shown); SP (log-log + phase) has the lowest bias (+0.3k to +7k) but flips the most decisions; its A/B runs were
cancelled to free the queue (not measured). Decision flips: the share of rounds where the variant's bidCap changes bid/skip against
M0 (all bid -> skip: every variant lowers the cap; mean cap change S0 -1.4k to -3.8k, SS -3.9k to -6.3k).
Top-2 targets a rival took (open store among spice's two highest pi): v2Worth > price in 80-99 %, bidCap > price in
8-57 % (finals40 covaliu no-token: price 61.8k, worth 99.6k, cap 43.7k, cap > price 8 %). The budget guard binds, not
the forecast.


## A/B results (paired total score, 95% CI over games)

Variants (params files): S0 = `ladder-s0` (ladder over sampled orders, v2 rival bids); SQ = `ladder-sq` (ladder +
room log-log fit, rivalCond 2); SS = `ladder-ss` (ladder + cash share by store count, rivalCond 3); S7 = `ladder-s7`
(SS for rivals seen bidding only). Baseline = spice defaults, same games. Total = sum us / sum base - 1. Tails = games
below -25 % against the baseline's control (us/base). DNQ 0/0 in every run below.

**1. Final measurement, fresh seeds 78600, 128 games per room, rooms control + covaliu + gta67 (per #81: the mean
comes from these, the 21-room gauntlet is for tails):**

| variant | finals40 T=50 / 200 / 500 | finals40 pooled | likely T=50 / 200 / 500 | likely pooled | runs |
|---|---|---|---|---|---|
| SQ | +2.3 / +2.0 / +1.8 % | **+1.87 % [+1.12, +2.62]** | +9.7 / +6.8 / +5.6 % | **+6.16 % [+4.47, +7.85]** | 6139-6144 |
| SS | +2.9 / +1.8 / +1.9 % | **+1.93 % [+1.21, +2.64]** | +11.9 / +7.7 / +6.3 % | **+7.02 % [+5.34, +8.71]** | 6133-6138 |
| S7 | +0.9 / +0.4 / +0.1 % | +0.26 % [-0.22, +0.73] | +6.9 / +5.0 / +4.2 % | +4.54 % [+3.04, +6.04] | 6147-6152 |

Per room, pooled over T (finals40): SQ control +2.29 % [+1.22, +3.35], covaliu +0.71 % [-0.26, +1.69], gta67 +2.50 %
[+0.94, +4.06]; SS control +1.46 % [+0.15, +2.77], covaliu +0.26 % [-0.52, +1.05], gta67 +3.91 % [+2.38, +5.43].
Likely: SQ control +4.81 %, covaliu +4.49 %, gta67 +9.22 %; SS control +4.72 %, covaliu +6.22 %, gta67 +10.19 % (all
intervals above 0). Rank us/base, finals40: SQ 1.41/1.63, 1.32/1.41, 1.43/1.50; SS 1.43/1.63, 1.29/1.41, 1.38/1.50.
Tails here: SQ 3/5, 13/18, 17/20 (finals40), 6/8, 13/23, 15/20 (likely); SS 4/5, 12/18, 19/20 and 7/8, 13/23, 14/20.

**2. Full 21-room gauntlet, dev seeds 78000, 32 games per room (tails and broken rooms):**

| variant | suite | T=50 | T=200 | T=500 | pooled | tails T=50 / 200 / 500 | worst room | runs |
|---|---|---|---|---|---|---|---|---|
| S0 | finals40 | +0.5 % [+0.1, +1.0] | +0.3 % [-0.2, +0.9] | +0.3 % [-0.4, +0.9] | +0.29 % [-0.18, +0.76] | 14/13, 24/25, 30/26 | mirror -1.5 % | 5159-5161 |
| S0 | likely | +4.3 % [+0.1, +8.5] | +1.2 % [-2.8, +5.2] | +0.7 % [-3.3, +4.7] | +1.05 % [-1.88, +3.98] | 26/12, 38/19, 43/25 | mirror -5.8 % | 5162, 5163, 6016 |
| SQ | finals40 | +1.9 % [+0.8, +3.0] | +1.1 % [+0.0, +2.3] | +1.0 % [-0.1, +2.2] | **+1.10 % [+0.25, +1.95]** | 12/13, 26/25, 29/26 | mirror -4.2 % | 6024, 6058, 6059 |
| SQ | likely | +10.9 % [+6.7, +15.2] | +6.4 % [+1.1, +11.7] | +5.4 % [-0.4, +11.1] | +5.98 % [+1.82, +10.14] | 24/12, 38/19, 37/25 | mirror -0.2 % | 6060, 6061, 6025 |
| SS | finals40 | +2.4 % [-0.0, +4.9] | +1.4 % [-1.2, +4.1] | +1.2 % [-1.6, +3.9] | +1.30 % [-0.72, +3.32] | 25/13, 37/25, 41/26 | mirror -3.7 % | 6052-6054 |
| SS | likely | +11.7 % [+7.3, +16.1] | +7.2 % [+1.7, +12.6] | +6.3 % [+0.4, +12.2] | +6.84 % [+2.57, +11.12] | 25/12, 33/19, 33/25 | mirror -3.2 % | 6055-6057 |

Rooms positive / negative, finals40: SQ 19/2, 18/3, 19/2; SS 20/1, 17/4, 16/5; S0 20/1, 10/11, 11/10. Most extra tails
of SS are in the mirror room (five SS copies): our seat ends with one store (e.g. finals40-11 g26: 1 vs 2 stores, -64 %
at T=50, -73 % at T=500); a few elsewhere (likely org-8 g0: SS paid 95k for one 84-customer store, -79 %).

**3. Confirmation (seeds 78500) and network stress (jitter 150 ms, clock skew 100 ms, seeds 78000), 32 games/room:**

| variant | cell | total | tails | run |
|---|---|---|---|---|
| S0 | finals40 T=50 (64 games) | +0.6 % [+0.3, +1.0] | 22/26 | 5641 |
| S0 | finals40 T=500 | -0.0 % [-0.3, +0.3] | 31/31 | 6017 |
| S0 | likely T=50 / T=500 | +2.5 % [-0.7, +5.7] / +0.5 % [-3.1, +4.1] | 40/28, 67/41 | 6018, 6019 |
| S0 | stress finals40 T=500 / likely T=50 | +0.2 % [-0.5, +0.9] / +3.8 % [+0.7, +7.0] | 37/36, 16/12 | 6020, 6021 |
| SS | finals40 T=50 / T=500 | +2.5 % [+0.7, +4.4] / +1.2 % [-0.6, +3.0] | 8/14, 29/31 | 6123, 6124 |
| SS | likely T=50 / T=500 | +8.8 % [+4.5, +13.1] / +4.4 % [-0.6, +9.5] | 27/28, 48/41 | 6125, 6126 |
| SS | stress finals40 T=500 / likely T=50 | +2.1 % [-0.7, +4.9] / +10.3 % [+6.0, +14.6] | 46/36, 21/12 | 6127, 6128 |
| SQ | finals40 T=200 / likely T=200 | +1.1 % [-0.3, +2.4] / +5.7 % [+1.6, +9.8] | 19/26, 53/38 | 6205, 6206 |
| SQ | stress finals40 T=500 / likely T=50 | +1.6 % [+0.2, +3.0] / +9.1 % [+4.8, +13.5] | 34/36, 19/12 | 6201, 6202 |
| SS | finals40 T=200 / likely T=200 | +1.6 % [-0.0, +3.3] / +5.0 % [+0.3, +9.8] | 20/26, 51/38 | 6203, 6204 |
| S7 | dev finals40 T=200 / likely T=200 | +0.1 % [-0.8, +0.9] / +2.1 % [-1.2, +5.4] | 27/25, 40/19 | 6153, 6154 |

**4. Rival rooms (64 games/room, rooms + control):**

| variant | covaliu + covaliu no-token, seeds 78100, T=50/200/500: finals40 / likely | gta67 + gta67-undercut, seeds 78200, T=50/500: finals40 / likely | mixed covaliu:2+gta67:2 (card78_abpair.py), seeds 78300, T=200: finals40 / likely |
|---|---|---|---|
| S0 | +0.74 % [+0.30, +1.17] / +3.13 % [+1.04, +5.23] | +0.23 % [-0.14, +0.60] / +1.61 % [-2.67, +5.89] | -0.11 % [-0.51, +0.30] / +2.66 % [-2.49, +7.81] |
| S6 | +0.80 % [+0.00, +1.60] / +1.69 % [-0.57, +3.96] | - | - |
| SQ | +1.14 % [+0.30, +1.99] / +5.50 % [+3.30, +7.70] | +2.90 % [+1.10, +4.71] / +7.93 % [+3.19, +12.67] | -0.00 % [-1.49, +1.48] / +6.27 % [+1.04, +11.51] |
| SS | +2.59 % [+1.30, +3.87] / +5.48 % [+2.91, +8.05] | +3.14 % [+0.74, +5.55] / +8.60 % [+3.63, +13.57] | -0.11 % [-1.38, +1.16] / +7.45 % [+2.14, +12.77] |

Runs: covaliu 5816-5839, gta67 6070-6081, mixed 6082-6087. Covaliu's own room alone (finals40, pooled over T): S0
+0.24 %, SQ +0.66 %, SS +2.19 % [+0.62, +3.76]; none recovers the 6-7 % covaliu costs spice against control.

**4b. Faulty rivals (#81 zoo: faulty-crash, -onestore, -noserve, -timeout rooms + control), seeds 78700, T=200, 64
games:** SQ finals40 +2.13 % [+0.48, +3.78] (every room positive, faulty-timeout +0.4 %), likely +8.68 % [+4.58,
+12.78]; SS finals40 +1.57 % [-0.18, +3.32], likely +10.74 % [+6.39, +15.09]. Tails SQ 15/14 and 11/36. Runs 6226-6229.

**5. Raising the first-store budget (the "raise the cap on top targets" idea), `firstStoreBudgetFrac 0.75`,
covaliu rooms + control, seeds 78100, 64 games:** finals40 T=50 -6.1 % [-8.5, -3.6], T=200 -5.5 % [-8.5, -2.5], pooled
**-5.61 % [-8.08, -3.14]** (control -8.3 %, covaliu -6.3 %, no-token -1.7 %); likely T=50 -1.75 % [-3.00, -0.50]
(runs 5886-5889). The 50 % budget guard (#63) is right; covaliu's 66k top-store bids are not worth matching.


## Recommendation and risks

**Recommendation: SQ (`{"ladderPrice": 2, "rivalCond": 2}`, `bot/params/ladder-sq.json`) as the candidate default,
decided by the orchestrator.** On fresh seeds it is +1.87 % [+1.12, +2.62] on finals40 and +6.16 % [+4.47, +7.85] on
likely (control + covaliu + gta67, 128 games, all three T). It is positive on every seed batch, under network stress, in
the covaliu, gta67 and mixed rooms (mixed finals40 T=200: 0.0 %). SS has the same finals40 mean (+1.93 %) and a little
more on likely (+7.02 %), but it adds tail games in the 21-room gauntlet on finals40 (25/13, 37/25, 41/26 against SQ's
12/13, 26/25, 29/26). SS also over-predicts the open store on likely (MAE 14-21k against SQ's 9-12k). S0 alone (the
ladder without a rival model) is about 0 on finals40 (+0.04 % on confirm seeds). S7 throws the gain away (+0.26 %).

Why it works: every variant lowers bidCap when it changes a decision (all flips are bid -> skip; SQ cap -2.6k to -5k
on average). The ladder knows that rivals fill their slots and spend their cash as the sale goes on. The room fit stops
the max over noisy per-rival guesses. So spice skips mediocre stores early and pays less. This matches gta67's
finding (b): spice filled both slots early on mediocre stores.

Risks:
- Likely suite tails: in the 21-room gauntlet every variant has more games below -25 % on likely (SQ 24/12, 38/19,
  37/25; confirm T=200 53/38), although the mean is +6 %. On the fresh-seed 3-room runs SQ has fewer tails than the
  baseline (6/8, 13/23, 15/20). Worth one look at those games before Sunday.
- Mirror room (5 copies of the variant) is the worst room for all variants (-0.2 to -5.8 %). If several finalists ran the
  same logic, they would undercut each other's assumption that leftovers stay cheap.
- The gain comes from paying less against zoo bidders. A field that bids higher late could leave spice with worse
  stores. Mitigation: the room fit is learned from the rivals' observed wins in the same game. No rival constants.
- Rule 2: saboteur's smoke says keep rule 2 on with the ladder (they add up). guardReachLadder (card/72) calls
  `ladderAltPrice`; its name and signature are unchanged.
- Idle or crashed rivals (#81): SQ, like main, still counts a rival with a free slot and cash as a bidder (at the room
  fit, capped by its cash). In #81's faulty rooms SQ is still +2.1 % on finals40 (all rooms positive), so this is not
  a loss against the baseline. Excluding rivals never seen leading or winning (S7) cost 1.7 points on finals40 in zoo
  rooms: that filter is not the fix.
- CPU: the ladder adds about 0.17 s CPU per 20-house game in sim (0.36 -> 0.70 s for 2 games). That is well under 1 ms
  per auction call, negligible against the 250 ms poll.

Not done: the "raise the cap on the top-two targets" idea is refuted as a blunt budget raise (-5.6 %). A learned,
covaliu-specific counter (predict a sealed sniper's first bid) has no data before that rival's first win. Its later
bids are predicted by RivalCond 6, which is worth little in score (S6 ~ S0).

## Draft lab note (for the orchestrator to post on #78)

#78: every rival-bid model over-predicts; the sampled-order depletion ladder cuts the bias ~1/3, the room log-log fit
(rivalCond 2) predicts the open store best, store-count conditioning is refuted. Fresh seeds 78600, 128 games,
control+covaliu+gta67: ladder-sq +1.87% [+1.12, +2.62] finals40, +6.16% [+4.47, +7.85] likely (ladder-ss +1.93/+7.02%
but more 21-room tails; ladder alone ~0). Covaliu: the 50% first-store budget binds, not the forecast; budget 0.75 =
-5.6% [-8.1, -3.1]. Risks: more likely-suite tails in the 21-room gauntlet, mirror room worst. team/reports/2026-12-05-card78-auction-ladder.md
