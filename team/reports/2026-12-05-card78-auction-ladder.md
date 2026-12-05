# Card #78: future stores as a depletion ladder, rival bids conditioned on store count / cash share

Branch `card/78`. Flags are default off (`ladderPrice 0`, `rivalCond 0`); `default.json` is not changed on this card.
**Identity with the flags off:** `team/reports/78/identity_check.py` (the #77 check, no new round keys), lab #6247:
main 32be75c vs card/78 2a5b5ec, 32 games from seed 78700 at T=500 in the control, warrior, covaliu (HEAD) and gta67
rooms plus `--scenarios`: every house and every auction round identical 32/32 in every cell, `--trace` identical too,
negative control (control vs warrior lineup) 0/32: **ALL IDENTICAL**.
Code: `bot/internal/spice/auction_ladder.go` (new) and four hooks: `spice.go` (field), `auction.go` (observe and
probe), `auction_guard.go` `v2Worth` (`ladderAltPrice`) and `v2Rivals` (`ladderRivalBid`). Params: `ladderPrice`,
`ladderOrders`, `rivalCond` (end of `params.go`). Tools: `bot/cmd/auctioneval` (offline prediction error),
`team/reports/card78_abpair.py` (mixed rooms), `team/reports/78/tails.py` (per-game replay of tail games with the bid
log), `team/reports/78/confirm_table.py` (per-T tables from gauntlet logs with abdump PG lines).

## 1. Final confirm at T=500 (D17): ladder-sq vs default on fresh seeds

`ladder-sq.json` = `{"ladderPrice": 2, "rivalCond": 2}`. Baseline = spice defaults (main as of 32be75c), same games,
our seat spice-1. Fresh seeds: 78800 (128 games per room) and 78900 (faulty rooms, 64 games); no choice was made on
them (section 2). covaliu = their HEAD 13e49ff (#89), notoken/opentok/zone/maxwant = its variants. Per T, never pooled
over T. Total = sum us / sum base - 1, 95 % interval over games of the paired per-game difference (all rooms: per-game
sum over rooms). Counts are us/base games: DNQ = 0 stores, one-store, tails = below 0.75 x the baseline's control
score of the same game; rank = mean over rooms. The auction is T-blind under the finals preset, so each T replays the
same auctions: the five rows of a table are not independent samples.

#### finals40: control, covaliu, covaliu-notoken, gta67; 128 games per room

| T | all rooms total [95% CI] | control | covaliu | covaliu-notoken | gta67 | rank us/base | DNQ | one-store | tails | run (seed) |
|---|---|---|---|---|---|---|---|---|---|---|
| **500** | **+1.4%** [+0.5, +2.3] | +0.0% [-1.4, +1.5] | +0.9% [-0.1, +1.9] | +1.2% [-0.4, +2.7] | +3.3% [+1.1, +5.6] | 1.69/1.73 | 0/0 | 1/0 | 58/61 | 6274 (78800) |
| 400 | **+1.5%** [+0.6, +2.4] | +0.1% | +1.2% | +0.7% | +4.0% | 1.65/1.74 | 0/0 | 1/0 | 55/58 | 6275 (78800) |
| 600 | **+1.4%** [+0.5, +2.4] | -0.5% | +0.8% | +1.1% | +4.3% | 1.71/1.75 | 0/0 | 1/0 | 60/65 | 6276 (78800) |
| 200 (regression) | +1.8% [+1.0, +2.5] | +0.7% | +1.4% | +1.1% | +3.8% | 1.55/1.59 | 0/0 | 1/0 | 54/59 | 6277 (78800) |
| 50 (regression) | +2.5% [+1.8, +3.2] | +1.8% | +2.3% | +2.4% | +3.6% | 1.53/1.75 | 0/0 | 1/0 | 16/24 | 6278 (78800) |

#### likely: control, covaliu, covaliu-notoken, gta67; 128 games per room

| T | all rooms total [95% CI] | control | covaliu | covaliu-notoken | gta67 | rank us/base | DNQ | one-store | tails | run (seed) |
|---|---|---|---|---|---|---|---|---|---|---|
| **500** | **+6.3%** [+4.2, +8.4] | +4.3% [+1.5, +7.1] | +3.9% [+1.8, +6.1] | +9.9% [+5.8, +14.0] | +7.5% [+4.3, +10.7] | 1.71/2.29 | 0/0 | 2/9 | 32/53 | 6279 (78800) |
| 400 | **+6.7%** [+4.6, +8.8] | +4.9% | +4.2% | +10.4% | +7.8% | 1.69/2.30 | 0/0 | 2/9 | 27/56 | 6280 (78800) |
| 600 | **+6.4%** [+4.3, +8.4] | +4.3% | +4.0% | +9.9% | +7.7% | 1.71/2.26 | 0/0 | 2/9 | 32/51 | 6281 (78800) |
| 200 (regression) | +7.2% [+5.1, +9.2] | +5.4% | +4.7% | +10.7% | +8.4% | 1.68/2.39 | 0/0 | 2/9 | 25/52 | 6282 (78800) |
| 50 (regression) | +10.4% [+8.5, +12.4] | +7.9% | +9.7% | +13.8% | +10.7% | 1.71/2.51 | 0/0 | 2/9 | 8/25 | 6283 (78800) |

#### faulty rivals (#81 zoo), 64 games per room

| suite | T | all rooms total [95% CI] | control | faulty-crash | faulty-noserve | faulty-onestore | faulty-timeout | rank us/base | DNQ | one-store | tails | run (seed) |
|---|---|---|---|---|---|---|---|---|---|---|---|---|
| finals40 | **500** | **+0.3%** [-2.1, +2.6] | +0.7% | -0.3% | -0.3% | -1.2% [-3.6, +1.2] | +2.6% | 1.52/1.49 | 0/0 | 0/0 | 14/13 | 6284 (78900) |
| finals40 | 400 | -0.2% [-2.4, +2.0] | +1.0% | -0.6% | -0.7% | -2.2% | +2.0% | 1.55/1.49 | 0/0 | 0/0 | 13/11 | 6285 (78900) |
| finals40 | 600 | -0.1% [-2.2, +2.0] | +1.6% | -0.8% | -0.7% | -1.1% | +0.8% | 1.51/1.50 | 0/0 | 0/0 | 16/12 | 6286 (78900) |
| likely | **500** | **+7.8%** [+3.6, +12.1] | +5.5% | +9.2% | +10.4% | +8.3% | +5.5% | 1.62/2.10 | 0/0 | 1/3 | 22/30 | 6287 (78900) |
| likely | 400 | +8.2% [+3.9, +12.5] | +5.4% | +9.7% | +10.9% | +8.9% | +5.8% | 1.62/2.08 | 0/0 | 1/3 | 25/31 | 6288 (78900) |
| likely | 600 | +8.3% [+4.0, +12.6] | +6.2% | +9.9% | +10.6% | +8.5% | +6.1% | 1.60/2.07 | 0/0 | 1/3 | 22/27 | 6289 (78900) |

#### covaliu variants (for the mirror question, section 4), T=500, 128 games per room, seeds 78800

| suite | all rooms total [95% CI] | control | covaliu-maxwant | covaliu-opentok | covaliu-zone | rank us/base | DNQ | one-store | tails | run |
|---|---|---|---|---|---|---|---|---|---|---|
| finals40 | +0.5% [-0.4, +1.3] | +0.0% | +1.5% [-0.6, +3.7] | +0.2% [-1.4, +1.8] | +0.1% [-0.6, +0.9] | 1.82/1.82 | 0/0 | 3/0 | 70/70 | 6290 |
| likely | +6.0% [+4.0, +8.1] | +4.3% | +10.1% [+6.6, +13.7] | +6.6% [+3.1, +10.2] | +3.4% [+0.3, +6.5] | 1.79/2.47 | 0/0 | 1/2 | 48/72 | 6291 |

Reading: at T=500 SQ is positive on both suites with intervals above zero (finals40 +1.4 % [+0.5, +2.3], likely
+6.3 % [+4.2, +8.4]), and T=400/600 agree. No DNQ anywhere. Ranks are better or equal in every 128-game table.
On finals40 the gain comes from the rival rooms (gta67 +3.3 %); the plain control room is +0.0 % [-1.4, +1.5] on these
seeds (it was +2.5 % [+0.8, +4.2] at T=500 on seeds 78600, run 6141), so the control-room gain on finals40 is not
established. Faulty rooms on finals40 are flat (+0.3 % [-2.1, +2.6]), with faulty-onestore the one room leaning
negative (-1.2 % at T=500, rank 1.80/1.55). One-store games on finals40: 1/0 (game 56, covaliu-notoken) and 3/0 in
covaliu-opentok (games 8, 24, 56); on likely SQ has fewer (2/9, 1/2, 1/3). Runs 6274-6289 are the same cells as 6248-6263
re-run with abdump for the per-game counts: their totals match the first runs exactly (deterministic).

## 2. Which seeds each choice was made on

| seeds | what ran there | choice made on it |
|---|---|---|
| 78000 (dev) | auctioneval prediction error (96 games per field); 21-room gauntlet S0/SQ/SS/S7, 32 games; network stress; the tail replays of section 3 | ladderPrice 2 (sampled orders) over 1; rivalCond 2 and 3 kept as candidates, 1 (store count), 4, 5 dropped; S7 judged weak |
| 78100 | covaliu (old 8a00) + no-token rooms, 64 games: S0/S6/SQ/SS; `first-budget-075` | S6 dropped; budget 0.75 refuted |
| 78200, 78300 | gta67 rooms; mixed covaliu:2+gta67:2 (abpair) | none (SQ and SS both positive) |
| 78500 | confirm S0/SQ/SS, 32 games | none |
| 78600 | 128-game runs SQ/SS/S7, control+covaliu(8a00)+gta67 | **SQ over SS** (equal means, SS had more 21-room tails on 78000 and over-predicts the open store on likely); S7 dropped. Not fresh for the SQ-vs-SS choice or for SQ's size. |
| 78700 | faulty rooms T=200 SQ/SS; the identity check | none |
| **78800, 78900** | **this confirm: only SQ vs default** (section 1), plus the covaliu-variant rooms and the fresh tail replays | none: fresh for "SQ vs default" |

## 3. Extra tail games in the 21-room gauntlet, from replays

Method: `team/reports/78/tails.py` replays rooms with the bid log for both arms on the same games and prints, per
extra tail game, both arms' stores, customers, money paid and every round either spice seat bid on or won (lab
#6264-6269: SQ likely and SS finals40, seeds 78000, T=50/200/500; #6292-6295 control only; #6302-6303 fresh seeds
78800, T=500). The replay reproduces the gauntlet's counts exactly (e.g. #6025 vs #6266: whale 4/2, sniper 4/1, allin
3/5, jammer 2/3, mirror 10/10).

**Most of the excess is one game counted in most rooms.** The 21 rooms share each game's map and our seat, so a game
where the variant's auction goes wrong against the common part of the lineup is a tail in nearly every room (#81's
"21 rooms are about 2 independent rooms", seen from the tail side):
- SQ likely (24/12, 38/19, 37/25): game 31 (`org-20-tight`) is an SQ tail in 17, 18 and 18 of the 21 rooms at
  T=50/200/500 (control included), never a baseline tail. Without it SQ has **7/12, 20/19, 19/25**.
- SS finals40 (25/13, 37/25, 41/26): game 25 (`finals40-10`) is an SS tail in at least 10, 14 and 15 of the 21 rooms
  (control included). Without it: 15/13, at most 23/25, at most 26/26. The rest of SS's T=50 excess is the mirror room (10/4).
- (Rooms not replayed are counted when they have exactly one variant tail and none for the baseline. The replays show
  game 31 in SQ's control, kamikaze, whale, sniper, allin and jammer rooms at every T, and game 25 in SS's control,
  kamikaze, whale and warrior rooms, driver from T=200.)

**Per game** (T=500 unless noted; prices in each arm of the same game; c = customers):

| game, room | variant | us vs base | what happened | kind |
|---|---|---|---|---|
| g31 `org-20-tight`, control (and 17-18 rooms) | SQ | -45 %; 212c vs 425c | no bid on Viper Salt Shop 212c in round 12 (sold 32.8k; the baseline won it at 59.3k); no bid at all in rounds 13-53 (21 rounds of the game went unsold); then Lantern Bazaar **60c** at 15.9k and Wadi Outfitter 152c at 30.9k in rounds 54-55; slots full when Saffron Exchange 213c sold at 20.0k in round 56 (the baseline's second store). In allin at T=50: one store, paid 92k | skipped a top store, found nothing later, filled on late fillers |
| g17 `org-12`, whale | SQ | -30 %; 247c vs 302c | no bid on Thorn Exchange 90c (19.0k) nor Juniper Bazaar 212c (sold 54.9k; base 64.1k); then Kestrel Trading Post 100c at 25.4k, Sunwake Outfitter 147c at 49.7k | skipped (cap below the price) |
| g24 `org-8`, allin | SQ | -31 %; 217c vs 349c | paid **more** early: Thorn Salt Shop 105c at 30.3k in round 5 (the baseline stopped at 25.9k), Wadi Outfitter 112c at 32.3k (base 23.9k); no slot for Kestrel Outfitter 237c in round 13 | paid more for early mediocre stores |
| g3 `org-20`, sniper | SQ | -29 %; 257c vs 389c | top bid 19.1k on Basalt Waystation 227c, sold at 25.6k (base won it at 74.4k in its arm); ended with 95c at 11.0k + a 162c store at 1 coin | outbid: cap too low |
| g26 `org-16`, sniper | SQ | -25 %; 300c vs 431c | outbid on Saffron Salt Shop 212c (43.7k vs sniper's 50.0k) and Kestrel Depot 219c (22.8k vs 26.3k; base won at 28.7k) | outbid |
| g27 `org-20`, mirror | SQ | -58 %; **one store** 167c vs 339c | outbid in 9 rounds, 6 of them by another SQ copy (by 5 coins to 3.6k: 24,119 vs 24,129, 24,615 vs 24,620) | mirror: copies outbid each other |
| g22 `org-20-renamed`, mirror | SQ | -39 %; **one store** 217c at 93.1k | bids of 8-21k all lost, then all-in 93,113 on the last two stores (a tie lost to an SQ copy, then won) | mirror + late all-in |
| g25 `finals40-10`, control (and 10-15 rooms) | SS | -49 %; 347c vs 662c | no bid on Juniper Outfitter 295c (sold 26.7k; base won at 26,677); outbid on Dune Depot 367c (42.0k vs 46.3k); then Ember Bazaar 297c at 42.0k and Ember Trading Post **50c** at 19.5k | skipped + outbid + filler |
| g26 `finals40-11`, mirror | SS | -76 %; **one store** 194c at 93.4k vs 727c | outbid by SS copies by 8-10 coins three times; then three copies all-in at 93,418 on three consecutive stores | mirror + late all-in |
| g5 `finals40-06`, warrior | SS | -31 %; 480c vs 622c | outbid by 74 coins on Flint Market 317c (39,301 vs 39,375); took Wadi Waystation 175c at 10.5k | outbid |

Fresh seeds 78800, SQ at T=500 (#6302-6303), the same pattern plus a few operations losses:
- finals40 g56 (`finals40-09`), covaliu-opentok, -87 %, rank 20, **one store**: no bid on Sunwake Market 135c, which
  then went **unsold** (the baseline took it at 972); Salt Waystation 320c went to a covaliu-opentok house at 66.0k
  (base 66.0k): saboteur's one-shot top buyer (#257); then six bids 4-9k under vanilla-gemini-v2's prices; then all-in
  96.0k for Saffron Depot **87c**. g56 is also SQ's one-store game in covaliu-notoken (the 1/0 of section 1) and an
  extra tail in maxwant.
- finals40 g8 (`finals40-09`), control, -52 %: bids of 16.7k and 22.5k on Saffron Outfitter 239c and Juniper
  Exchange 238c lost to 22.0k and 23.3k (the baseline won them at 38.4k and 48.3k); ended with 120c + 115c.
- likely g77 (`org-30`), control, -34 %, and finals40 g86, control, -30 %: same customers (385c vs 389c; 597c vs 579c)
  for less or similar money: operations losses after the auction, not auction losses.

Kinds: outbid with a cap under the winning price (g3, g26 sniper, g5, g8, g25, g56), no bid on a top store that then
sold cheaply or went unsold (g31, g17, g25, g56), a filler bought late (g31, g25, g56), paid more early (g24), late
all-in when storeless (g22 and g26 in mirror, g56), operations (g77, g86). **Rule 2:** the bid log cannot show a rule-2 veto, and none of these games needs one: they are the
cap (no bid or a bid under the price) and, in mirror, the copies' identical bids. saboteur's traces (#257, seed 41,
ladder-ss) count one rule-2 veto in a whole all-in game and blame the ladder's cap. The common cause is the one
saboteur found: the room fit / cash-share median prices the future alternatives at the bulk of the market, so the cap
on today's top store sinks below what the one-off top buyers or the vanilla-v2 bidders pay; usually that saving is
right (the means above), in these games the cheap alternative never comes. The liveness / one-shot-buyer model of #86
is the place to fix it; a blunt cap raise is not (`firstStoreBudgetFrac 0.75`: -5.6 %).

## 4. Mirror room and Sunday

The mirror room does not matter for Sunday unless several finalists run our exact valuation. Its losses come from
copies that compute the same cap (bids 5-10 coins apart, 24,119 vs 24,129) and that go all-in in the same rounds when
storeless (three copies at 93,418 in g26). No zoo rival shows that against SQ: at T=500 every covaliu room is >= 0 on
finals40 (HEAD +0.9 %, notoken +1.2 %, opentok +0.2 %, zone +0.1 %, maxwant +1.5 %) and positive on likely (+3.4 % to
+10.1 %). covaliu's ExpectSold is off in all its presets (`bot/internal/zoo/covaliu/params.go`), so we have no zoo bot
with a ladder-like future-store valuation to test; ZonePlan (covaliu-zone) is neutral against SQ (+0.1 % [-0.6, +0.9]
finals40). One caution from the same data: in covaliu-opentok SQ has 3 one-store games against 0 on finals40 (games 8,
24 and 56, 56 above): the one-shot 66k buyers plus vanilla-v2 bidders, not mirroring.

## 5. Recommendation and risks

**Recommendation: SQ (`bot/params/ladder-sq.json`) as the candidate default; it passes D17.** At T=500 on fresh seeds
that no choice was made on: finals40 **+1.4 % [+0.5, +2.3]**, likely **+6.3 % [+4.2, +8.4]** (control + covaliu HEAD +
covaliu-notoken + gta67, 128 games each); T=400 and T=600 agree within 0.4 points; no DNQ; mean rank better
(1.69/1.73, 1.71/2.29); one-store games 1/0 and 2/9. Regression checks: T=200 +1.8 % / +7.2 %, T=50 +2.5 % / +10.4 %.
No room has an interval below zero at T=500. The weakest cells: finals40 control +0.0 % [-1.4, +1.5]; faulty rooms
finals40 +0.3 % [-2.1, +2.6] (faulty-onestore -1.2 % [-3.6, +1.2]); covaliu variants finals40 +0.5 % [-0.4, +1.3].
The default switch is the team's call (default.json unchanged here).

Expected size: about +1.5 % on finals40 at T=500 (seeds 78600: +1.8 %, 78800: +1.4 %), from the rooms with real
rival bidders (gta67 +3.3 %, covaliu +0.9 %); in the plain control room it is 0 to +2.5 % depending on the seed set.
About +6 % on likely.

Why it works: every variant lowers bidCap when it changes a decision (all flips are bid -> skip; SQ cap -2.6k to -5k
on average). The ladder knows that rivals fill their slots and spend their cash as the sale goes on; the room fit stops
the max over noisy per-rival guesses. So spice skips mediocre stores early and pays less (gta67's finding (b)).

Risks:
- The tail games of section 3: skip a top store and never see the cheap alternative, lose a top store to a one-off
  66-88k buyer or to bids a few k above the cap, then buy a filler or go all-in late. On fresh seeds SQ has fewer tails
  than the baseline (58/61 and 32/53 at T=500), but single games reach -50 % to -87 % (g56 covaliu-opentok). #86's
  per-rival model (liveness, one-shot top buyers) is the fix path; a blunt cap raise costs -5.6 %.
- finals40 control is flat on fresh seeds: on finals40 the gain depends on rivals that bid like the zoo.
- faulty-onestore on finals40 leans negative (-1.2 / -2.2 / -1.1 % at T=500/400/600, the same auctions, so one
  observation; rank 1.80 vs 1.55). On likely it is +8.3 %.
- Mirror room: not a Sunday risk (section 4).
- Network stress (dev seeds): SQ +1.6 % [+0.2, +3.0] at finals40 T=500 with jitter 150 ms and clock skew 100 ms (#6201).
- CPU: about +0.17 s CPU per 20-house game in sim, well under 1 ms per auction call.
- `ladderAltPrice` keeps its name and signature; saboteur no longer calls it (note #257).

## 6. Claims checked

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

## 7. What was built (all behind flags)

- `ladderPrice` (C1): 1 = depletion ladder in value order; 2 = the same over `ladderOrders` (48) sampled sale orders,
  the open store first (deterministic local rand seeded by the sale state).
- `rivalCond` (C2): 1 store count; 2 room log-log fit of the top bid on customers; 3 cash share by store-count regime;
  4 inflation; 5 log-log + room phase; 6 a rival's own share of its cash; 7 = 3 for rivals seen leading or winning a
  round, auction v2's bid for idle ones (crashed/idle rivals are not priced at share x untouched cash).
- Params files: `ladder-off/s0/sq/ss/sp/si/s6/s7.json`, `first-budget-075.json` (experiment only).
- Tests: `auction_ladder_test.go` (defaults off, slot/cash depletion, deterministic orders, models 1/3/5/6/7, probe
  changes nothing).

## 8. Prediction error (auctioneval, 96 games per field, T=500, seed 78000; MAE / bias in money)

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


## 9. Development A/B history (seeds 78000-78700; superseded for the decision by section 1)

Variants (params files): S0 = `ladder-s0` (ladder over sampled orders, v2 rival bids); SQ = `ladder-sq` (ladder +
room log-log fit, rivalCond 2); SS = `ladder-ss` (ladder + cash share by store count, rivalCond 3); S7 = `ladder-s7`
(SS for rivals seen bidding only). Baseline = spice defaults, same games. Total = sum us / sum base - 1. Tails = games
below -25 % against the baseline's control (us/base). DNQ 0/0 in every run below.

**9.1 Seeds 78600, 128 games per room, rooms control + covaliu (old 8a00) + gta67 (SQ was chosen over SS on these
runs, section 2):**

| variant | finals40 T=500 / 200 / 50 | finals40 pooled | likely T=500 / 200 / 50 | likely pooled | runs |
|---|---|---|---|---|---|
| SQ | +1.8 / +2.0 / +2.3 % | **+1.87 % [+1.12, +2.62]** | +5.6 / +6.8 / +9.7 % | **+6.16 % [+4.47, +7.85]** | 6139-6144 |
| SS | +1.9 / +1.8 / +2.9 % | **+1.93 % [+1.21, +2.64]** | +6.3 / +7.7 / +11.9 % | **+7.02 % [+5.34, +8.71]** | 6133-6138 |
| S7 | +0.1 / +0.4 / +0.9 % | +0.26 % [-0.22, +0.73] | +4.2 / +5.0 / +6.9 % | +4.54 % [+3.04, +6.04] | 6147-6152 |

Per room, pooled over T (finals40): SQ control +2.29 % [+1.22, +3.35], covaliu +0.71 % [-0.26, +1.69], gta67 +2.50 %
[+0.94, +4.06]; SS control +1.46 % [+0.15, +2.77], covaliu +0.26 % [-0.52, +1.05], gta67 +3.91 % [+2.38, +5.43].
Likely: SQ control +4.81 %, covaliu +4.49 %, gta67 +9.22 %; SS control +4.72 %, covaliu +6.22 %, gta67 +10.19 % (all
intervals above 0). Rank us/base, finals40, T=50/200/500: SQ 1.41/1.63, 1.32/1.41, 1.43/1.50; SS 1.43/1.63, 1.29/1.41, 1.38/1.50.
Tails here (T=50/200/500): SQ 3/5, 13/18, 17/20 (finals40), 6/8, 13/23, 15/20 (likely); SS 4/5, 12/18, 19/20 and 7/8, 13/23, 14/20.

**9.2 Full 21-room gauntlet, dev seeds 78000, 32 games per room (tails and broken rooms):**

| variant | suite | T=500 | T=200 | T=50 | pooled | tails T=500 / 200 / 50 | worst room | runs |
|---|---|---|---|---|---|---|---|---|
| S0 | finals40 | +0.3 % [-0.4, +0.9] | +0.3 % [-0.2, +0.9] | +0.5 % [+0.1, +1.0] | +0.29 % [-0.18, +0.76] | 30/26, 24/25, 14/13 | mirror -1.5 % | 5161, 5160, 5159 |
| S0 | likely | +0.7 % [-3.3, +4.7] | +1.2 % [-2.8, +5.2] | +4.3 % [+0.1, +8.5] | +1.05 % [-1.88, +3.98] | 43/25, 38/19, 26/12 | mirror -5.8 % | 6016, 5163, 5162 |
| SQ | finals40 | +1.0 % [-0.1, +2.2] | +1.1 % [+0.0, +2.3] | +1.9 % [+0.8, +3.0] | **+1.10 % [+0.25, +1.95]** | 29/26, 26/25, 12/13 | mirror -4.2 % | 6059, 6058, 6024 |
| SQ | likely | +5.4 % [-0.4, +11.1] | +6.4 % [+1.1, +11.7] | +10.9 % [+6.7, +15.2] | +5.98 % [+1.82, +10.14] | 37/25, 38/19, 24/12 | mirror -0.2 % | 6025, 6061, 6060 |
| SS | finals40 | +1.2 % [-1.6, +3.9] | +1.4 % [-1.2, +4.1] | +2.4 % [-0.0, +4.9] | +1.30 % [-0.72, +3.32] | 41/26, 37/25, 25/13 | mirror -3.7 % | 6054, 6053, 6052 |
| SS | likely | +6.3 % [+0.4, +12.2] | +7.2 % [+1.7, +12.6] | +11.7 % [+7.3, +16.1] | +6.84 % [+2.57, +11.12] | 33/25, 33/19, 25/12 | mirror -3.2 % | 6057, 6056, 6055 |

Rooms positive / negative, finals40, T=50/200/500: SQ 19/2, 18/3, 19/2; SS 20/1, 17/4, 16/5; S0 20/1, 10/11, 11/10.
The extra tails are mostly one game per variant counted in most rooms, plus the mirror room: section 3.

**9.3 Confirmation (seeds 78500) and network stress (jitter 150 ms, clock skew 100 ms, seeds 78000), 32 games/room:**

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

**9.4 Rival rooms (64 games/room, rooms + control):**

| variant | covaliu + covaliu no-token, seeds 78100, T=50/200/500: finals40 / likely | gta67 + gta67-undercut, seeds 78200, T=50/500: finals40 / likely | mixed covaliu:2+gta67:2 (card78_abpair.py), seeds 78300, T=200: finals40 / likely |
|---|---|---|---|
| S0 | +0.74 % [+0.30, +1.17] / +3.13 % [+1.04, +5.23] | +0.23 % [-0.14, +0.60] / +1.61 % [-2.67, +5.89] | -0.11 % [-0.51, +0.30] / +2.66 % [-2.49, +7.81] |
| S6 | +0.80 % [+0.00, +1.60] / +1.69 % [-0.57, +3.96] | - | - |
| SQ | +1.14 % [+0.30, +1.99] / +5.50 % [+3.30, +7.70] | +2.90 % [+1.10, +4.71] / +7.93 % [+3.19, +12.67] | -0.00 % [-1.49, +1.48] / +6.27 % [+1.04, +11.51] |
| SS | +2.59 % [+1.30, +3.87] / +5.48 % [+2.91, +8.05] | +3.14 % [+0.74, +5.55] / +8.60 % [+3.63, +13.57] | -0.11 % [-1.38, +1.16] / +7.45 % [+2.14, +12.77] |

Runs: covaliu 5816-5839, gta67 6070-6081, mixed 6082-6087. Covaliu's own room alone (finals40, pooled over T): S0
+0.24 %, SQ +0.66 %, SS +2.19 % [+0.62, +3.76]; none recovers the 6-7 % covaliu costs spice against control.

**9.5 Faulty rivals (#81 zoo: faulty-crash, -onestore, -noserve, -timeout rooms + control), seeds 78700, T=200, 64
games:** SQ finals40 +2.13 % [+0.48, +3.78] (every room positive, faulty-timeout +0.4 %), likely +8.68 % [+4.58,
+12.78]; SS finals40 +1.57 % [-0.18, +3.32], likely +10.74 % [+6.39, +15.09]. Tails SQ 15/14 and 11/36. Runs 6226-6229.

**9.6 Raising the first-store budget (the "raise the cap on top targets" idea), `firstStoreBudgetFrac 0.75`,
covaliu rooms + control, seeds 78100, 64 games:** finals40 T=50 -6.1 % [-8.5, -3.6], T=200 -5.5 % [-8.5, -2.5], pooled
**-5.61 % [-8.08, -3.14]** (control -8.3 %, covaliu -6.3 %, no-token -1.7 %); likely T=50 -1.75 % [-3.00, -0.50]
(runs 5886-5889). The 50 % budget guard (#63) is right; covaliu's 66k top-store bids are not worth matching.

## 10. Draft lab note (for the orchestrator to post on #78)

#78 final confirm at T=500 (D17), fresh seeds 78800/78900, ladder-sq vs default, control+covaliu(HEAD)+notoken+gta67
x128: finals40 +1.4% [+0.5, +2.3], likely +6.3% [+4.2, +8.4]; T=400/600 the same; T=200/50 (regression) +1.8/+2.5%
and +7.2/+10.4%. No DNQ, rank better, one-store 1/0 and 2/9; faulty rooms finals40 +0.3% [-2.1, +2.6], likely +7.8%.
Flags off = main, ALL IDENTICAL (#6247). The 21-room tail excess is one game per variant counted in ~17 rooms (SQ:
likely g31 skipped a top store, filled late on a 60c store); mirror is not a Sunday risk. default.json unchanged:
the switch is the team's call. team/reports/2026-12-05-card78-auction-ladder.md
