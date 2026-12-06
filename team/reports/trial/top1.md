# Card #148: top1SealedCap (win a standout #1 store against a 70.4k sealed bench bid)

Branch `card/148` (on top of #131, merged). Code: `bot/internal/spice/auction_top1.go`, hooks in `auction.go`
(decisive bid, report) and `auction_guard.go` (`v2Worth` -> `v2WorthGate`), tests `auction_top1_test.go`, presets
`bot/params/c148-*.json`, paired A/B driver `team/reports/trial/top1_ab.py`. **Off by default** (`top1Frac 0`):
with it off the auction is the base's, bit for bit (section 4).

## TL;DR

- **The rule as reviewed (`c148-on`, slot-2 test 0.17) is safe but nearly inert**: it fires in 3-9 % of games,
  +1.24 % [+0.30, +2.18] on trialfield-g3 + bench70, n.s. everywhere else. Its slot-2 predictor (the ladder's price
  of the cheapest acceptable second store) blocks ~90 % of the cases where the rule pays and passes the ones that
  fail (its cost/budget ratio is LOWER where slot 2 fails, section 3).
- **The rule pays against one kind of field only.** Against the trial field (a bench bot sealing 70.4k, weak
  others) a top store won at 71.6k leaves enough for a second store: 0 one-store endings in 800 such wins (s100 and g1, T = 400-600; +9.5 % / +8.8 % in those games). Against the vanilla v2/v3
  and finals40 fields the same win mostly loses: s100 won it in 51 games of the v3-bot / finals40 rooms, -2.0 % in them with 22 one-store endings; g1 in 15, 12 of them below the base (-9.5 %). No in-game signal we tried separates the two
  (slot-2 price, cheap stores already seen, guaranteed leftovers, heat): it has to be the operator's call
  between rounds, from what the previous round's auction showed.
- **Recommended switch `c148-g1`** = share 0.835, no slot-2 price test, but >= 1 guaranteed leftover (more stores
  left than the rivals' free slots; `top1MinG 1`): g3 + bench70 +8.67 % [+5.40, +11.94] (T400 +11.77 % [+7.15, +16.38],
  T600 +12.25 % [+7.47, +17.03]). In the rooms where it should stay off it fires in 3-4 % of games instead of 8-12 %
  (`c148-s100`): sunday-v2 -0.08 % [-0.27, +0.11], sniper -0.07 % [-0.17, +0.03]; guardrails all n.s. or exactly 0 (trialfield-g2 +0.80, g3-bench +0.50, scrim-t24 +0.15, t26 0.00, finals40 mixed +0.06 / covaliu -0.42 / ra7van 0.00, likely 0.00; trial-m3 never fires). Price of a
  wrong flip: g3 + bench79 (top store at 79.2k, beyond our cap) -1.69 % [-3.20, -0.18] (s100 -0.93 % [-2.13, +0.28]).
  `c148-s100` has more upside in trial rooms (scrim-t24 +3.31 % win, t26 +0.75 % win) and more downside elsewhere
  (one-store games 8 -> 16 and 4 -> 9 in the sunday-v2 rooms).
- **Softer share 0.65 (`c148-soft`, ~30k kept for slot 2; lab note #467)**: neutral everywhere (g3 + bench70 +0.28 %, bench79 +0.18 %, sunday-v2 -0.01 %, sniper +0.48 %, all n.s.):
  its ~55.7k cap loses the top store to the 70.4k bench (10 wins at 55.7k against 66 losses on g3 + bench70).
- Practice-game maps (card #152): the rule stays off: pb13 and Sunday40 have several premium stores of similar size, so pi_1/pi_3 < 1.25 (standout in 0-2 % of games); s100, g1 and soft all within 0.05 % of the base (n.s.). The concentrate-on-each-premium-store play of lab note #471 is a different rule (follow-up below).
- DNQ 0 in every room (8,982 paired games) and in the crowded dnq_scan (160 games each: base, s100, g1).
  Off = bit-identical (section 4; 7,159 paired games where the gate never opened, 0 with a difference).
- Ship with defaults off; flip `c148-g1`'s keys between rounds only on the evidence listed in section 5.

## 1. The rule

Holding no store with two slots (`maxStores == 2`, nothing owned or led, not desperate, starting cash known), on
the best unsold store by our profit per tick (`v2Pi`, rank 0 among every store not sold, closed or ours), when all of:

1. **standout**: pi_1 / pi_3 >= `top1Standout` (1.25); pi_3 = the third-best unsold store, this one included
   (t40c 1.37 at the start; t40a 1.14, t24 1.02, t26 1.05);
2. **slot-2 affordability**: the cheapest predicted price of an *acceptable* second store (an alternative with
   pi >= `top1AccFrac` x pi_3, 0.5: crumbs at the minimum bid do not count) <= `top1Slot2Frac` x (free - 2 wc).
   The price is v2Worth's own for that alternative: the I18 ladder's `ladderAltPrice` when the ladder is on, else
   the top rival's predicted bid, the minimum bid for a guaranteed leftover;
3. **room heat** (closed and open rounds, v2's log of leaders; names only to count distinct houses): >= K distinct
   rivals won or led a round at >= `top1HeatFrac` (0.48) x the starting cash, K = `top1HeatK` (2), +1 in rooms of
   >= 15 houses; and >= 2 rivals with a free slot still hold >= `top1HeatCash` (0.55) x the starting cash;

Option (`top1CheapN` > 0, default 0; added after the first results, section 3): condition 2 also needs at least
that many closed rounds of an acceptable store (expected customers when last open >= `top1AccFrac` x those of the
third-best unsold store) that went unsold or sold within what a top store won at the floor leaves for slot 2
(free - 2 wc - 0.72 x the starting cash). The count is reported (`top1_on_cheap`) even when it does not gate.
Option (`top1MinG` > 0, default 0; added after the first results): condition 2 also needs at least that many
guaranteed leftovers (v2Worth's g = stores left - 1 - the rivals' free slots: stores that go unsold even if every
rival fills both slots), i.e. a room too small to buy every second store.

then v2Worth's slot-cap share for that store rises from `firstStoreBudgetFrac` 0.50 (or #131's lift, if larger)
to `top1Frac` (0.835), and the decisive bid is at least min(cap, `top1FloorFrac` (0.72) x the starting cash).

Safety, by construction:
- `top1Frac 0` returns before anything is evaluated: no report key, no change (section 4, unit test
  `TestTop1NoOpWhenOff`).
- The slot cap only ever LOWERS v2Worth's `avail` = free - 2 wc - reserve, where reserve = the cheapest
  alternative's predicted price: the cash for slot 2 and both working capitals stay (card #135's `topLiftFrac`
  bypassed that reserve; this rule cannot). The floor is min(cap, 72k), so never above the cap either.
- It acts only on the best unsold store. #131's reserve for a dominant store elsewhere (`domSlot`, the store is not
  the best) is untouched; on the dominant store itself the larger share wins (`max`), so m3's capture cannot drop.
- Never with a store held or a round led (`TestTop1NeverWithStoreHeld`), never with three or more slots, never in
  the desperate path; bidCap's endgame and cash limits (richest rival + 1, MaxBid, free cash) still apply.
- Report keys (on only): `aguard_top1_{top,standout,afford,heat,on,floor}` (stores / rounds where each held),
  `top1_cost2_ratio` (lowest slot-2 cost / budget seen), `top1_won/top1_paid/top1_lost/top1_lost_price/top1_bid`,
  and the sale's state when the rule bids: `top1_on_{left,g,nacc,closed,cheap}`. Simulation only: the live driver
  does not log the strategy's report, so between rounds the switch is judged from the auction log (section 5).

## 2. Gate statistics per room

Share of games where each condition held at least once for the best unsold store (holding no store), the
rule's bid on the top store and its outcome, the change of our total score in the games where it fired, and the
ladder's slot-2 cost / budget ratio in those games. Rows: the reviewed rule (`c148-on`), no slot-2 price test
(`c148-s100`) and the recommended `c148-g1`; the other variants follow.

| room / variant | games | top / standout / afford / heat / on / floor (% of games) | rule's bid: won @ avg paid / lost (winner's avg) | fired games: total score change, customers | cheapest slot-2 cost / budget (median, fired) |
|---|---|---|---|---|---|
| covaliu-finals40/c148-s100 | 100 | 67 / 18 / 67 / 39 / 13 / 1 | 12 @ 70,600 / 0 (0) | +0.9 %, 538 -> 535 | 0.17 |
| covaliu-finals40/c148-g1 | 100 | 67 / 18 / 52 / 39 / 3 / 0 | 3 @ 71,564 / 0 (0) | -12.6 %, 530 -> 475 | 0.22 |
| g3b70/c148-on | 200 | 66 / 66 / 8 / 64 / 7 / 1 | 13 @ 71,576 / 1 (79,200) | +18.3 %, 447 -> 515 | 0.64 |
| g3b70/c148-s100 | 200 | 66 / 66 / 66 / 64 / 64 / 0 | 112 @ 71,576 / 32 (79,200) | +14.6 %, 449 -> 525 | 0.29 |
| g3b70/c148-g1 | 100 | 70 / 70 / 70 / 66 / 66 / 0 | 59 @ 71,576 / 15 (79,200) | +13.1 %, 454 -> 526 | 0.29 |
| g3b79/c148-on | 200 | 66 / 66 / 8 / 65 / 7 / 2 | 8 @ 71,576 / 9 (79,149) | +0.7 %, 448 -> 441 | 0.64 |
| g3b79/c148-s100 | 200 | 66 / 66 / 66 / 65 / 65 / 2 | 33 @ 71,054 / 138 (79,180) | -1.4 %, 455 -> 451 | 0.27 |
| g3b79/c148-g1 | 100 | 70 / 70 / 70 / 67 / 67 / 1 | 15 @ 70,428 / 71 (79,181) | -2.5 %, 459 -> 452 | 0.28 |
| mixed-finals40/c148-s100 | 200 | 48 / 12 / 48 / 4 / 2 / 0 | 3 @ 70,600 / 0 (0) | +3.5 %, 834 -> 779 | 0.41 |
| mixed-finals40/c148-g1 | 200 | 48 / 12 / 47 / 4 / 2 / 0 | 3 @ 70,600 / 0 (0) | +3.5 %, 834 -> 779 | 0.41 |
| mixed-likely/c148-s100 | 100 | 45 / 4 / 45 / 1 / 0 / 0 | 0 @ 0 / 0 (0) | - | - |
| mixed-likely/c148-g1 | 100 | 45 / 4 / 37 / 1 / 0 / 0 | 0 @ 0 / 0 (0) | - | - |
| mixed-trial-m3/c148-s100 | 32 | 56 / 56 / 56 / 0 / 0 / 0 | 0 @ 0 / 0 (0) | - | - |
| ra7van-finals40/c148-s100 | 100 | 48 / 11 / 48 / 0 / 0 / 0 | 0 @ 0 / 0 (0) | - | - |
| ra7van-finals40/c148-g1 | 100 | 48 / 11 / 39 / 0 / 0 / 0 | 0 @ 0 / 0 (0) | - | - |
| trialfield-g2/c148-s100 | 200 | 65 / 48 / 65 / 60 / 46 / 1 | 91 @ 72,497 / 0 (0) | +4.2 %, 451 -> 492 | 0.27 |
| trialfield-g2/c148-g1 | 100 | 62 / 43 / 57 / 54 / 38 / 1 | 38 @ 72,495 / 0 (0) | +2.1 %, 464 -> 498 | 0.28 |
| trialfield-g3-bench/c148-on | 200 | 64 / 64 / 1 / 62 / 1 / 0 | 2 @ 71,576 / 0 (0) | +11.9 %, 418 -> 405 | 0.00 |
| trialfield-g3-bench/c148-s100 | 200 | 64 / 64 / 64 / 62 / 62 / 2 | 109 @ 71,509 / 30 (79,200) | +2.2 %, 483 -> 506 | 0.30 |
| trialfield-g3-bench/c148-g1 | 100 | 70 / 70 / 70 / 67 / 67 / 2 | 61 @ 71,456 / 14 (79,200) | +0.8 %, 490 -> 507 | 0.29 |
| trialfield-pb13/c148-s100 | 100 | 50 / 5 / 50 / 43 / 5 / 1 | 1 @ 71,567 / 0 (0) | -0.4 %, 531 -> 531 | 0.05 |
| trialfield-pb13/c148-g1 | 100 | 50 / 5 / 46 / 43 / 0 / 0 | 0 @ 0 / 0 (0) | - | - |
| trialfield-s40-g12/c148-s100 | 100 | 42 / 0 / 42 / 41 / 0 / 0 | 0 @ 0 / 0 (0) | - | - |
| trialfield-s40-g12/c148-g1 | 100 | 42 / 0 / 38 / 41 / 0 / 0 | 0 @ 0 / 0 (0) | - | - |
| trialfield-s40-g7/c148-s100 | 100 | 58 / 2 / 58 / 57 / 2 / 0 | 2 @ 71,818 / 0 (0) | -1.9 %, 451 -> 461 | 0.14 |
| trialfield-s40-g7/c148-g1 | 100 | 58 / 2 / 54 / 57 / 0 / 0 | 0 @ 0 / 0 (0) | - | - |
| trialfield-scrim-t24/c148-s100 | 200 | 70 / 28 / 70 / 68 / 28 / 16 | 46 @ 71,224 / 5 (82,942) | +12.8 %, 383 -> 430 | 0.12 |
| trialfield-scrim-t24/c148-g1 | 100 | 76 / 27 / 43 / 72 / 7 / 6 | 6 @ 71,340 / 0 (0) | +2.3 %, 384 -> 439 | 0.10 |
| trialfield-scrim-t26/c148-s100 | 200 | 68 / 8 / 68 / 68 / 8 / 0 | 8 @ 64,088 / 1 (70,400) | +10.5 %, 381 -> 410 | 0.27 |
| trialfield-scrim-t26/c148-g1 | 100 | 67 / 4 / 54 / 66 / 0 / 0 | 0 @ 0 / 0 (0) | - | - |
| trialfield-sunday-v2/c148-on | 300 | 51 / 17 / 10 / 14 / 3 / 1 | 5 @ 72,114 / 1 (76,698) | -5.7 %, 368 -> 355 | 0.73 |
| trialfield-sunday-v2/c148-s100 | 300 | 51 / 17 / 51 / 14 / 8 / 1 | 14 @ 71,659 / 3 (77,066) | -3.6 %, 405 -> 402 | 0.18 |
| trialfield-sunday-v2/c148-g1 | 200 | 50 / 18 / 28 / 12 / 3 / 0 | 3 @ 72,209 / 0 (0) | -2.7 %, 416 -> 431 | 0.26 |
| trialfield-sunday-v2-sniper/c148-on | 200 | 52 / 16 / 10 / 23 / 6 / 0 | 4 @ 71,696 / 3 (78,820) | -5.9 %, 388 -> 369 | 0.75 |
| trialfield-sunday-v2-sniper/c148-s100 | 200 | 52 / 16 / 52 / 23 / 12 / 1 | 9 @ 71,063 / 5 (78,514) | -5.1 %, 409 -> 387 | 0.16 |
| trialfield-sunday-v2-sniper/c148-g1 | 200 | 52 / 16 / 32 / 22 / 4 / 0 | 2 @ 72,314 / 2 (78,518) | -1.6 %, 415 -> 404 | 0.17 |

Other variants:

| room / variant | games | top / standout / afford / heat / on / floor (% of games) | rule's bid: won @ avg paid / lost (winner's avg) | fired games: total score change, customers | cheapest slot-2 cost / budget (median, fired) |
|---|---|---|---|---|---|
| covaliu-finals40/c148-g2 | 100 | 67 / 18 / 0 / 39 / 0 / 0 | 0 @ 0 / 0 (0) | - | - |
| g3b70/c148-s30 | 200 | 66 / 66 / 40 / 64 / 40 / 0 | 76 @ 71,576 / 5 (79,200) | +14.3 %, 447 -> 524 | 0.79 |
| g3b70/c148-g2 | 100 | 70 / 70 / 0 / 66 / 0 / 0 | 0 @ 0 / 0 (0) | - | - |
| g3b70/c148-soft | 100 | 70 / 70 / 70 / 66 / 66 / 0 | 10 @ 55,718 / 66 (71,372) | +0.4 %, 454 -> 457 | 0.28 |
| g3b70/c148-obs1 | 50 | 68 / 68 / 8 / 62 / 6 / 0 | 3 @ 71,576 / 0 (0) | +15.5 %, 419 -> 524 | 0.18 |
| g3b70/c148-obs2 | 50 | 68 / 68 / 2 / 62 / 0 / 0 | 0 @ 0 / 0 (0) | - | - |
| g3b70/c148-nogate | 200 | 66 / 66 / 66 / 66 / 66 / 0 | 114 @ 71,576 / 42 (79,200) | +14.0 %, 451 -> 525 | 0.29 |
| g3b79/c148-s30 | 100 | 70 / 70 / 42 / 67 / 41 / 1 | 12 @ 70,142 / 34 (79,173) | -4.5 %, 457 -> 442 | 0.77 |
| g3b79/c148-g2 | 100 | 70 / 70 / 0 / 67 / 0 / 0 | 0 @ 0 / 0 (0) | - | - |
| g3b79/c148-soft | 100 | 70 / 70 / 70 / 67 / 67 / 0 | 13 @ 55,718 / 63 (78,899) | +0.3 %, 459 -> 463 | 0.27 |
| g3b79/c148-obs1 | 50 | 68 / 68 / 10 / 62 / 8 / 0 | 2 @ 67,914 / 2 (79,200) | -3.6 %, 471 -> 462 | 0.15 |
| g3b79/c148-obs2 | 50 | 68 / 68 / 6 / 62 / 2 / 0 | 1 @ 64,251 / 0 (0) | -19.8 %, 601 -> 479 | 0.14 |
| g3b79/c148-nogate | 100 | 70 / 70 / 70 / 70 / 70 / 1 | 15 @ 70,428 / 79 (79,183) | -2.0 %, 461 -> 456 | 0.28 |
| mixed-finals40/c148-obs1 | 200 | 48 / 12 / 2 / 4 / 0 / 0 | 0 @ 0 / 0 (0) | - | - |
| mixed-likely/c148-g2 | 100 | 45 / 4 / 37 / 1 / 0 / 0 | 0 @ 0 / 0 (0) | - | - |
| ra7van-finals40/c148-g2 | 100 | 48 / 11 / 0 / 0 / 0 / 0 | 0 @ 0 / 0 (0) | - | - |
| trialfield-pb13/c148-soft | 100 | 50 / 5 / 50 / 43 / 5 / 0 | 1 @ 55,711 / 0 (0) | -0.0 %, 531 -> 531 | 0.05 |
| trialfield-s40-g12/c148-soft | 100 | 42 / 0 / 42 / 41 / 0 / 0 | 0 @ 0 / 0 (0) | - | - |
| trialfield-s40-g7/c148-soft | 100 | 58 / 2 / 58 / 57 / 2 / 0 | 1 @ 55,906 / 0 (0) | -0.6 %, 451 -> 451 | 0.14 |
| trialfield-sunday-v2/c148-g2 | 200 | 50 / 18 / 0 / 12 / 0 / 0 | 0 @ 0 / 0 (0) | - | - |
| trialfield-sunday-v2/c148-soft | 200 | 50 / 18 / 50 / 12 / 8 / 0 | 3 @ 56,150 / 9 (71,982) | -0.2 %, 406 -> 406 | 0.15 |
| trialfield-sunday-v2/c148-obs1 | 100 | 48 / 19 / 12 / 15 / 3 / 0 | 2 @ 72,664 / 1 (70,400) | -7.7 %, 348 -> 286 | 0.18 |
| trialfield-sunday-v2/c148-obs2 | 100 | 48 / 19 / 10 / 15 / 3 / 0 | 2 @ 72,664 / 1 (70,400) | -7.7 %, 348 -> 286 | 0.18 |
| trialfield-sunday-v2/c148-nogate | 200 | 51 / 18 / 51 / 50 / 18 / 4 | 15 @ 72,050 / 13 (79,337) | -3.8 %, 420 -> 408 | 0.16 |
| trialfield-sunday-v2-sniper/c148-g2 | 200 | 52 / 16 / 0 / 22 / 0 / 0 | 0 @ 0 / 0 (0) | - | - |
| trialfield-sunday-v2-sniper/c148-soft | 200 | 52 / 16 / 52 / 22 / 12 / 0 | 9 @ 56,001 / 5 (78,514) | +4.4 %, 409 -> 428 | 0.16 |
| trialfield-sunday-v2-sniper/c148-obs1 | 100 | 51 / 18 / 8 / 22 / 3 / 0 | 2 @ 72,314 / 0 (0) | -19.3 %, 374 -> 310 | 0.13 |
| trialfield-sunday-v2-sniper/c148-obs2 | 100 | 51 / 18 / 6 / 22 / 3 / 0 | 2 @ 72,314 / 0 (0) | -19.3 %, 374 -> 310 | 0.13 |
| trialfield-sunday-v2-sniper/c148-nogate | 200 | 52 / 16 / 52 / 52 / 16 / 2 | 13 @ 71,292 / 13 (79,267) | -7.3 %, 426 -> 397 | 0.17 |

Reading: standout (pi_1/pi_3 >= 1.25) holds on the t40c-type maps in two thirds of the trial games and on 12-22 %
of the v3-bot rooms' games; heat (>= 2-3 rivals at >= 48k and two rich rivals with a free slot) is on nearly
whenever standout is in the trial rooms, much less in the finals40 rooms (4 %); the reviewed slot-2 test (afford)
passes in 8-10 % of games; `top1MinG 1` passes whenever the room has fewer bidders' slots than stores left.

## 3. Results (paired total score)

All numbers: paired change of our total score, same games in both arms, T = 500 unless the label says T400 /
T600, base `c148-base.json` (section 6). **win** / **LOSS** = the 95 % interval excludes 0. "fired" = games where
the gate was on at least once in the variant arm; every other game has a difference of exactly 0 (last column).

What the rule does when it fires, by the outcome of its bid on the top store (games where it fired; score change
of our total in those games; one-store endings where the base had two), T = 500:

| room | `c148-s100`: rule won the top store | s100: lost it | `c148-g1`: won | g1: lost |
|---|---|---|---|---|
| g3 + bench70 | 112 games, +17.1 % (0) | 16, -2.3 % (to 79.2k) | 59, +15.2 % (0) | 7, -4.9 % |
| g3 + bench79 | 33, -4.3 % (0) | 96, -0.5 % (to 79.2k) | 15, -8.9 % (0) | 52, -0.6 % |
| trialfield-g3-bench | 109, +2.7 % (0) | 12, -1.7 % | 61, +1.3 % (0) | 5, -4.8 % |
| trialfield-g2 | 91, +4.3 % (0) | 0 | 38, +2.1 % (0) | 0 |
| scrim-t24 / t26 | 46 / 8, +15.1 / +19.2 % (0) | 2 / 1 | 6 / 0, +2.6 % (0) | 0 |
| sunday-v2 | 14, **-7.0 % (8)** | 2, 0.0 % | 3, -5.4 % (0) | 0 |
| sunday-v2-sniper | 9, **-14.5 % (5)** | 4, 0.0 % | 2, -7.2 % (0) | 2, 0.0 % |
| sunday-v2, T400 / T600 | 6 / 6, +9.0 / +7.5 % (3 / 3) | 0 | 2 / 2, -27.5 / -31.8 % (2 / 2) | 0 |
| covaliu-finals40 | 12, +0.9 % (3) | 0 | 3, -12.6 % (0) | 0 |

So the effect is decided by what the room does after the top store. Against the trial field the money left after
a ~72k top store (~14k at 100k cash) still buys a second store (0 one-store endings in 800 wins of s100 and g1); in trialfield-sunday-v2 the
vanilla v2/v3 bots buy every acceptable second store at 15-30k after it, and a win ends with one store in more
than half the cases (game 21 of seed 148100: base 43,280 + 29,524 for two stores, 332 customers, 2.43M; the rule
72,000 for the same top store, then outbid for every second store: 227 customers, 1.69M). Over all v3-bot
and finals40 rooms: s100 won the top store in 51 games, -2.0 % in them, 22 one-store endings; g1 in 15, 12 of them
worse than the base (-9.5 %), so the leftover test limits how often it happens, not what happens. The ladder's predicted
slot-2 price does not see this: its median cost/budget ratio in the fired games is LOWER in sunday-v2 (0.16-0.18)
than in g3 + bench70 (0.29), so the reviewed slot-2 test (`c148-on`, 0.17) mostly blocks the good cases.

### 3.1 Target rooms, T = 500

| room / variant | games | total score change % [95 %] | DNQ base/var | one-store games base/var | games where it fired | no-fire games with a difference |
|---|---|---|---|---|---|---|
| g3b70/c148-on | 200 | +1.24 [+0.30, +2.18] **win** | 0/0 | 0/0 | 14 | 0 |
| g3b70/c148-s30 | 200 | +5.66 [+3.64, +7.67] **win** | 0/0 | 0/0 | 80 | 0 |
| g3b70/c148-s100 | 200 | +9.31 [+7.04, +11.59] **win** | 0/0 | 0/0 | 129 | 0 |
| g3b70/c148-g1 | 100 | +8.67 [+5.40, +11.94] **win** | 0/0 | 0/0 | 66 | 0 |
| g3b70/c148-g2 | 100 | +0.00 [+0.00, +0.00] | 0/0 | 0/0 | 0 | 0 |
| g3b70/c148-soft | 100 | +0.28 [-0.75, +1.32] | 0/0 | 0/0 | 66 | 0 |
| g3b70/c148-obs1 | 50 | +0.85 [-0.15, +1.85] | 0/0 | 0/0 | 3 | 0 |
| g3b70/c148-obs2 | 50 | +0.00 [+0.00, +0.00] | 0/0 | 0/0 | 0 | 0 |
| g3b70/c148-nogate | 200 | +9.27 [+7.00, +11.54] **win** | 0/0 | 0/0 | 133 | 0 |
| g3b79/c148-on | 200 | +0.05 [-0.40, +0.50] | 0/0 | 0/0 | 14 | 0 |
| g3b79/c148-s30 | 100 | -1.86 [-3.20, -0.51] **LOSS** | 0/0 | 0/0 | 41 | 0 |
| g3b79/c148-s100 | 200 | -0.93 [-2.13, +0.28] | 0/0 | 0/0 | 130 | 0 |
| g3b79/c148-g1 | 100 | -1.69 [-3.20, -0.18] **LOSS** | 0/0 | 0/0 | 67 | 0 |
| g3b79/c148-g2 | 100 | +0.00 [+0.00, +0.00] | 0/0 | 0/0 | 0 | 0 |
| g3b79/c148-soft | 100 | +0.18 [-0.79, +1.14] | 0/0 | 0/0 | 67 | 0 |
| g3b79/c148-obs1 | 50 | -0.28 [-1.37, +0.81] | 0/0 | 0/0 | 4 | 0 |
| g3b79/c148-obs2 | 50 | -0.50 [-1.49, +0.50] | 0/0 | 0/0 | 1 | 0 |
| g3b79/c148-nogate | 100 | -1.39 [-2.93, +0.15] | 0/0 | 0/0 | 70 | 0 |
| trialfield-g3-bench/c148-on | 200 | +0.09 [-0.07, +0.25] | 0/0 | 0/0 | 2 | 0 |
| trialfield-g3-bench/c148-s100 | 200 | +1.30 [-0.67, +3.28] | 0/0 | 0/0 | 123 | 0 |
| trialfield-g3-bench/c148-g1 | 100 | +0.50 [-2.51, +3.51] | 0/0 | 0/0 | 67 | 0 |
| trialfield-sunday-v2/c148-on | 300 | -0.17 [-0.44, +0.11] | 0/0 | 8/12 | 10 | 0 |
| trialfield-sunday-v2/c148-s100 | 300 | -0.28 [-0.78, +0.22] | 0/0 | 8/16 | 25 | 0 |
| trialfield-sunday-v2/c148-g1 | 200 | -0.08 [-0.27, +0.11] | 0/0 | 0/0 | 6 | 0 |
| trialfield-sunday-v2/c148-g2 | 200 | +0.00 [+0.00, +0.00] | 0/0 | 0/0 | 0 | 0 |
| trialfield-sunday-v2/c148-soft | 200 | -0.01 [-0.05, +0.02] | 0/0 | 0/0 | 16 | 0 |
| trialfield-sunday-v2/c148-obs1 | 100 | -0.19 [-0.45, +0.08] | 0/0 | 0/1 | 3 | 0 |
| trialfield-sunday-v2/c148-obs2 | 100 | -0.19 [-0.45, +0.08] | 0/0 | 0/1 | 3 | 0 |
| trialfield-sunday-v2/c148-nogate | 200 | -0.65 [-1.50, +0.21] | 0/0 | 5/14 | 35 | 0 |
| trialfield-sunday-v2-sniper/c148-on | 200 | -0.36 [-0.84, +0.11] | 0/0 | 4/8 | 13 | 0 |
| trialfield-sunday-v2-sniper/c148-s100 | 200 | -0.56 [-1.13, +0.00] | 0/0 | 4/9 | 23 | 0 |
| trialfield-sunday-v2-sniper/c148-g1 | 200 | -0.07 [-0.17, +0.03] | 0/0 | 1/1 | 9 | 0 |
| trialfield-sunday-v2-sniper/c148-g2 | 200 | +0.00 [+0.00, +0.00] | 0/0 | 1/1 | 0 | 0 |
| trialfield-sunday-v2-sniper/c148-soft | 200 | +0.48 [-0.11, +1.07] | 0/0 | 1/1 | 23 | 0 |
| trialfield-sunday-v2-sniper/c148-obs1 | 100 | -0.53 [-1.28, +0.22] | 0/0 | 0/1 | 3 | 0 |
| trialfield-sunday-v2-sniper/c148-obs2 | 100 | -0.53 [-1.28, +0.22] | 0/0 | 0/1 | 3 | 0 |
| trialfield-sunday-v2-sniper/c148-nogate | 200 | -1.19 [-2.09, -0.29] **LOSS** | 0/0 | 4/12 | 33 | 0 |

### 3.2 T = 400 / 600

| room / variant | games | total score change % [95 %] | DNQ base/var | one-store games base/var | games where it fired | no-fire games with a difference |
|---|---|---|---|---|---|---|
| g3b70-T400/c148-s100 | 100 | +9.84 [+6.62, +13.05] **win** | 0/0 | 0/0 | 65 | 0 |
| g3b70-T400/c148-g1 | 50 | +11.77 [+7.15, +16.38] **win** | 0/0 | 0/0 | 33 | 0 |
| g3b70-T600/c148-s100 | 100 | +10.10 [+6.83, +13.36] **win** | 0/0 | 0/0 | 65 | 0 |
| g3b70-T600/c148-g1 | 50 | +12.25 [+7.47, +17.03] **win** | 0/0 | 0/0 | 33 | 0 |
| g3b79-T400/c148-s100 | 100 | -0.07 [-1.60, +1.46] | 0/0 | 0/0 | 66 | 0 |
| g3b79-T600/c148-s100 | 100 | -0.21 [-1.76, +1.33] | 0/0 | 0/0 | 66 | 0 |
| trialfield-sunday-v2-T400/c148-s100 | 100 | +0.41 [-1.02, +1.83] | 0/0 | 1/4 | 6 | 0 |
| trialfield-sunday-v2-T400/c148-g1 | 50 | -1.02 [-2.46, +0.41] | 0/0 | 0/2 | 2 | 0 |
| trialfield-sunday-v2-T600/c148-s100 | 100 | +0.34 [-1.18, +1.85] | 0/0 | 1/4 | 6 | 0 |
| trialfield-sunday-v2-T600/c148-g1 | 50 | -1.20 [-2.88, +0.49] | 0/0 | 0/2 | 2 | 0 |

### 3.3 Guardrails (no significant loss allowed)

| room / variant | games | total score change % [95 %] | DNQ base/var | one-store games base/var | games where it fired | no-fire games with a difference |
|---|---|---|---|---|---|---|
| covaliu-finals40/c148-s100 | 100 | +0.13 [-1.73, +1.98] | 0/0 | 0/3 | 13 | 0 |
| covaliu-finals40/c148-g1 | 100 | -0.42 [-0.98, +0.14] | 0/0 | 0/0 | 3 | 0 |
| covaliu-finals40/c148-g2 | 100 | +0.00 [+0.00, +0.00] | 0/0 | 0/0 | 0 | 0 |
| mixed-finals40/c148-s100 | 200 | +0.06 [-0.11, +0.24] | 0/0 | 0/0 | 3 | 0 |
| mixed-finals40/c148-g1 | 200 | +0.06 [-0.11, +0.24] | 0/0 | 0/0 | 3 | 0 |
| mixed-finals40/c148-obs1 | 200 | +0.00 [+0.00, +0.00] | 0/0 | 0/0 | 0 | 0 |
| mixed-likely/c148-s100 | 100 | +0.00 [+0.00, +0.00] | 0/0 | 0/0 | 0 | 0 |
| mixed-likely/c148-g1 | 100 | +0.00 [+0.00, +0.00] | 0/0 | 0/0 | 0 | 0 |
| mixed-likely/c148-g2 | 100 | +0.00 [+0.00, +0.00] | 0/0 | 0/0 | 0 | 0 |
| mixed-trial-m3/c148-s100 | 32 | +0.00 [+0.00, +0.00] | 0/0 | 0/0 | 0 | 0 |
| ra7van-finals40/c148-s100 | 100 | +0.00 [+0.00, +0.00] | 0/0 | 0/0 | 0 | 0 |
| ra7van-finals40/c148-g1 | 100 | +0.00 [+0.00, +0.00] | 0/0 | 0/0 | 0 | 0 |
| ra7van-finals40/c148-g2 | 100 | +0.00 [+0.00, +0.00] | 0/0 | 0/0 | 0 | 0 |
| trialfield-g2/c148-s100 | 200 | +1.92 [-0.02, +3.85] | 0/0 | 0/0 | 92 | 0 |
| trialfield-g2/c148-g1 | 100 | +0.80 [-1.47, +3.07] | 0/0 | 0/0 | 38 | 0 |
| trialfield-scrim-t24/c148-s100 | 200 | +3.31 [+0.99, +5.62] **win** | 0/0 | 1/1 | 55 | 0 |
| trialfield-scrim-t24/c148-g1 | 100 | +0.15 [-0.86, +1.16] | 0/0 | 1/1 | 7 | 0 |
| trialfield-scrim-t26/c148-s100 | 200 | +0.75 [+0.04, +1.46] **win** | 0/0 | 2/2 | 17 | 0 |
| trialfield-scrim-t26/c148-g1 | 100 | +0.00 [+0.00, +0.00] | 0/0 | 1/1 | 0 | 0 |

The finals40 rooms and likely: the gate's heat or standout condition is rarely met (finals40 mixed: on in 1.5 % of games; covaliu 3-13 %), all n.s.; trial-m3 (local, 32 games, s100): never on, exactly 0.00 % (g1 adds a condition to s100's gate, so it cannot fire there either).

### 3.4 Practice-game maps (card #152: pb13 = practice game 13, s40 = Sunday40 games 12 / 7)

| room / variant | games | total score change % [95 %] | DNQ base/var | one-store games base/var | games where it fired | no-fire games with a difference |
|---|---|---|---|---|---|---|
| trialfield-pb13/c148-s100 | 100 | -0.02 [-0.07, +0.02] | 0/0 | 0/0 | 5 | 0 |
| trialfield-pb13/c148-g1 | 100 | +0.00 [+0.00, +0.00] | 0/0 | 0/0 | 0 | 0 |
| trialfield-pb13/c148-soft | 100 | -0.00 [-0.01, +0.00] | 0/0 | 0/0 | 5 | 0 |
| trialfield-s40-g12/c148-s100 | 100 | +0.00 [+0.00, +0.00] | 0/0 | 0/0 | 0 | 0 |
| trialfield-s40-g12/c148-g1 | 100 | +0.00 [+0.00, +0.00] | 0/0 | 0/0 | 0 | 0 |
| trialfield-s40-g12/c148-soft | 100 | +0.00 [+0.00, +0.00] | 0/0 | 0/0 | 0 | 0 |
| trialfield-s40-g7/c148-s100 | 100 | -0.04 [-0.71, +0.64] | 0/0 | 0/0 | 2 | 0 |
| trialfield-s40-g7/c148-g1 | 100 | +0.00 [+0.00, +0.00] | 0/0 | 0/0 | 0 | 0 |
| trialfield-s40-g7/c148-soft | 100 | -0.01 [-0.04, +0.01] | 0/0 | 0/0 | 2 | 0 |

Standout (pi_1 / pi_3 >= 1.25) holds in 0-2 % of these games: practice game 13's and Sunday40's premium stores come in groups of similar size (pb13: three two-zone stores of ~350 customers against a median ~120), so the rule, built for ONE standout store, never fires there and costs nothing. Lab note #471 reads game 13 as "concentrate ~0.9 x cash on a premium store when rich rivals with a free slot outnumber the premium stores": that needs its own gate (premium-store count vs rich rivals with a free slot) and is not this rule; proposed as a follow-up, not measured here.

### 3.5 DNQ and one-store games

DNQ = 0 in both arms of every paired game above. Crowded scarce-map scan (`team/reports/97/dnq_scan.py --suite
crowded --games 32`, 5 rooms, 12 stores for 20 houses, T = 500, seed 148500): base, `c148-s100` and `c148-g1` all
160 games, DNQ 0, one store in all 160 (expected: 12 stores for 20 houses), desperate path in 149-153. One-store games in
the paired runs: the table's column (base / variant); they rise only in the sunday-v2 rooms, and `top1MinG 1`
keeps them at the base's level at T = 500 (sunday-v2 0/0, sniper 1/1) but not at T400 / T600 (0 -> 2 of 50 each: the two games where it won the top store).

### 3.6 Variants tried, and why the recommended one

- `c148-on` (as reviewed): safe, small (above). The slot-2 price test is the wrong signal (section 3 intro).
- `c148-s30`: in between (+5.7 % on g3 + bench70) but a significant loss on g3 + bench79 (-1.86 %).
- `c148-s100` (no slot-2 test): the largest gain on g3 + bench70 (+9.3 %), wins on scrim-t24 / t26, but doubles the
  one-store games in the sunday-v2 rooms (n.s. losses -0.28 / -0.56 %).
- `c148-nogate` (standout only): no better than s100 in the trial rooms and a significant loss on
  sunday-v2-sniper (-1.19 %): the heat gate earns its place.
- `c148-obs1/obs2` (slot 2 by cheap acceptable stores already seen): fires in 6-8 % of games, the gain is gone
  (+0.85 % n.s. on g3 + bench70), the sunday-v2 losses stay.
- `c148-soft` (share 0.65): wins the top store (at 55.7k) in only 10 of 76 bids on g3 + bench70; neutral everywhere.
- `c148-g2`: never fires in the trial rooms (g is exactly 1 there when the top store comes up).
- `c148-g1`: keeps s100's gain on g3 + bench70 (+8.7 %), fires 3-4x less often in the v3-bot rooms, but loses
  s100's wins on scrim-t24 / t26 (g = 0 there) and, where it does fire in a v3-bot room, its wins lose too
  (15 wins in the v3-bot / finals40 rooms, 12 below the base): g >= 1 limits the exposure, it does not tell the fields apart. Recommended as the switch
  because a wrong flip costs less; `c148-s100` is the alternative for a room that looks exactly like the trial
  field (cheap second stores, a 70.4k bench snipe on the top store, no field of strong two-store buyers).

## 4. No-op when off

Three independent checks:
- **Cross-binary, defaults:** `league` built from `origin/main` (a7becd2, #131 merged) and from `card/148`, both
  with `--lineup spice` (default params), 12 games each on trialfield-g3 + bench70 (T = 500) and on trial-m3 with
  the mixed field, seed 148900: the per-game output files are **byte-identical** (every house, score, store and
  report key). With `top1Frac 0` nothing in the new code runs (`top1Applies` returns first) and no report key is
  written.
- **Paired runs:** in every A/B below, each game where the gate never opened in the variant arm has a score
  difference of **exactly 0** against the base (the "sanity" count; 0 exceptions over all runs). The variant only
  departs from the base from the first round where the gate is on.
- **Unit tests:** `TestTop1NoOpWhenOff` (bidCap, v2WorthGate, the floor and the report unchanged with
  `top1Frac 0` even with every other top1 knob at its loosest), `TestTop1NeverWithStoreHeld` (a store held, a round
  led, three slots: no change), plus `TestTop1GateConditions`, `TestTop1Heat`, `TestTop1LiftsCapAndFloor`.
  `cd bot && go test ./...` passes.

## 5. Recommended between-round switch

**Default: off.** The rule is a between-round switch for one kind of room, read from the previous round's auction
(S8 step 2, `arena/roundlog.py` summary: prices paid per store vs our max bid, when the bids came).

**Flip it ON for the next round** when the round's auction showed ALL of:
1. the store with the most customers (about 1.25 x or more those of the third best) went to ONE sealed bid in
   the last second, at about 0.66-0.72 x the starting cash (66-72k at 100k): a bench-style bid our cap
   0.835 x (cash - 2 x working capital) beats (71.6k at 100k cash and 7.14k working capital);
2. at least two other houses paid or led at >= 0.48 x the starting cash (the gate's heat; the rule stays
   inert in a cold room anyway);
3. the room left stores unsold or sold the last ones at the minimum (fewer bidders' slots than stores: what
   `top1MinG 1` checks in the game; in a sale where every store found a buyer the rule stays off by itself).

Command (no rebuild; S8's loop reads `params/next.json`): add the keys to `params/next.json`

    "top1Frac": 0.835, "top1Slot2Frac": 1, "top1MinG": 1

or, for a one-off start, append `--set top1Frac=0.835 --set top1Slot2Frac=1 --set top1MinG=1` to the spicebot command.

**Keep it OFF (or flip it back off)** when:
- the top store went for >= ~0.75 x the starting cash (bench79-style): our cap cannot reach it and the rule
  costs money there: `c148-g1` -1.69 % [-3.20, -0.18] (100 games), `c148-s100` -0.93 % [-2.13, +0.28] (200; its 33
  wins at ~71k, when the bench took another store, lose 4.3 %). This is the price of a wrong flip;
- the room bought the second-tier stores at 15-30 % of the cash after the big sale (the vanilla v2/v3 field of
  trialfield-sunday-v2): without the leftover test a win there ends with one store in more than half the cases;
  `top1MinG 1` keeps the rule out of most such sales by itself (on in 3-4 % of the sunday-v2 games, n.s.), but
  not all of them;
- the map's working capital is above ~7.8 % of the cash (2 wc > 15.7k at 100k): the cap 0.835 x (cash - 2 wc)
  falls under 70.4k and cannot beat a bench bid; the rule then only spends more;
- we ended the round it was on with one store.

## 6. Method and commands

Every comparison is paired: `top1_ab.py` plays the base and each variant on the same games (same `--seed` and
`--games`: same map, seats, latencies, clocks; league defaults `--jitter 10 --clock-skew 10`), with spice in the
room's free seat. The headline is the change of our TOTAL score, (sum var - sum base) / sum base, with a 95 %
interval from the per-game differences (Student t), not a mean of per-game ratios. A game where the gate never
opened plays bit for bit the same in both arms: the script checks that every such game has a difference of
exactly 0 ("sanity" line; 0 exceptions in every run below), so the variance comes only from the games where it
fired.

Base = `bot/params/c148-base.json` = the I18 overlay (`ladderPrice 2, rivalCond 2, ladderFitFloor 0.1,
ladderFitScope 1`, main's default since card #147) on main with #131; the runs span commits from before and after
the #147 merge, each run paired within one commit. Variants (`bot/params/`):

| preset | top1 settings (others = defaults) | meaning |
|---|---|---|
| `c148-base.json` | top1Frac 0 | the rule off (I18 on) |
| `c148-on.json` | top1Frac 0.835 | the reviewed rule, all three conditions at their suggested values |
| `c148-s30.json` | + top1Slot2Frac 0.30 | slot-2 test loosened |
| `c148-s100.json` | + top1Slot2Frac 1 | slot-2 test off in practice (standout + heat only): **the recommended switch** |
| `c148-obs1.json` / `c148-obs2.json` | + top1Slot2Frac 1, top1CheapN 1 / 2 | slot-2 test by what the sale showed (>= 1 / 2 cheap acceptable stores) instead of the ladder's prediction |
| `c148-soft.json` | top1Frac 0.65, top1Slot2Frac 1 | softer share (cap ~55.7k at 100k cash: ~30k left for slot 2; lab note #467) |
| `c148-g1.json` / `c148-g2.json` | + top1Slot2Frac 1, top1MinG 1 / 2 | slot-2 test by the room's size (>= 1 / 2 guaranteed leftovers) |
| `c148-nogate.json` | + top1Slot2Frac 1, top1HeatK 0, top1HeatCash 0 | standout only (no heat gate) |
| `c148-on-noi18.json` | top1Frac 0.835, no I18 overlay | for a base without I18 |

Commands (lab; each run = `--games` paired games x (1 + variants); the per-game `T1G` lines of all runs pooled):

```
# targets, T = 500 (seeds 148100-148350, 50-100 games a run)
lab submit 148 --run league --cmd "python3 team/reports/trial/top1_ab.py --room trialfield-g3 \
  --room-params trial-ph-bench=params/zoo/bench{bench}.json --label g3b{bench} --games 50 \
  --var params/c148-g1.json+params/c148-g2.json+params/c148-soft.json" --grid bench=70,79 --grid seed=148100,148150 --cpus 2 --mem 1G
lab submit 148 --run league --cmd "python3 team/reports/trial/top1_ab.py --games 50 --var params/c148-g1.json+..." \
  --grid room=trialfield-sunday-v2,trialfield-sunday-v2-sniper,trialfield-g3-bench --grid seed=148100,148150,148200,148250 --cpus 2 --mem 2G
# T = 400 / 600
lab submit 148 --run league --cmd "python3 team/reports/trial/top1_ab.py ... --var params/c148-g1.json" --grid bench=70 --grid ticks=400,600 --grid seed=148400
# guardrails
lab submit 148 --run league --cmd "python3 team/reports/trial/top1_ab.py --games 50 --var params/c148-g1.json" \
  --grid room=trialfield-g2,trialfield-scrim-t24,trialfield-scrim-t26 --grid seed=148100,148150 --cpus 2 --mem 1G
lab submit 148 --run league --cmd "python3 team/reports/trial/top1_ab.py --games 50 --suite finals40 --var params/c148-s100.json+params/c148-g1.json+params/c148-g2.json" \
  --grid mix=mixed,ra7van,covaliu --grid seed=148100,148150 --cpus 2 --mem 2G
lab submit 148 --run league --cmd "python3 team/reports/trial/top1_ab.py --games 50 --mix mixed --var ..." --grid suite=likely,trial-m3 --grid seed=148100,148150
# practice-game maps (card #152)
lab submit 148 --run league --cmd "python3 team/reports/trial/top1_ab.py --games 50 --var params/c148-g1.json+params/c148-s100.json+params/c148-soft.json" \
  --grid room=trialfield-pb13,trialfield-s40-g12,trialfield-s40-g7 --grid seed=148600,148650 --cpus 2 --mem 2G
# scarce map
lab submit 148 --run league --cmd "python3 team/reports/97/dnq_scan.py --suite crowded --games 32 --us {us} --seed 148500" \
  --grid us=spice@bot/params/c148-base.json,spice@bot/params/c148-s100.json,spice@bot/params/c148-g1.json --cpus 2 --mem 2G
# pool (lab logs <run> > run.log for each run):
python3 team/reports/trial/top1_ab.py --pool *.log
```

Beware: a later `lab submit` with the same grid values replaces the earlier runs even when `--cmd` differs (give
each room its own grid name, as `bench=` above).
