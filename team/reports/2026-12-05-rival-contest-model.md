# Card #86: one per-rival contest model for spice's auction (liveness, one-shot top buyers, hold top-2)

Branch card/86 = card/78 (a37d66c, the depletion ladder) + this card + main (349b578). Code:
`bot/internal/spice/auction_contest.go`, hooks in `auction.go` (observe, hold cap and bid), `auction_guard.go` (liveness
in v2Amount's G, rule 2 reach for topBuyers 2) and `auction_ladder.go` (top buyers after the ladder's cache fill;
`ladderAltPrice` keeps its name and signature). Tests: `auction_contest_test.go`. Presets on top of ladder-sq
(`{"ladderPrice": 2, "rivalCond": 2}`): `bot/params/c86-a.json` (liveRounds 5), `c86-b.json` (topBuyers 1),
`c86-b2.json` (topBuyers 2), `c86-c.json` (holdLosses 2), `c86-c1.json` (holdLosses 1), `c86-abc.json` (a + b1 + c).

Every switch is off by default and the defaults play bit-identically to card/78 (identity check below).

## 1. The cited findings, reproduced

| claim | source | verdict | numbers |
|---|---|---|---|
| ladder-ss prices the 295/298c stores at 15-18k at r22-25 of all-in g20 (seed 41, T=500, finals40), they sell for 88k | saboteur | held | SS ladder 15-17k; sold r26 (allin-3) and r32 (allin-2) at 88,000 each |
| cap 0 on the 235c/242c/206c stores of that game | saboteur | held | cap 0 at r22 (sold for 505), r24 (10,918), r25 (18,591); spice ends with 237 customers (110+128), 1.27M |
| "g20 is one of the ladder's extra tail games" | saboteur | **wrong** | main (default) also ends g20 with 237 customers (1.40M): its v2Cap was 22,006 / 24,589 on the 235c/242c stores, but rule 2 vetoed both. With ladder-sq: 249 customers, 1.12M. The tail is rule 2's in main, v2Cap's in the ladder |
| covaliu g6: SS prices the 237-328c stores at 30.8-32.6k at r09; they sell at ~66k | saboteur | held | 30.3-32.6k; sold 66,014 (305c, r10), 66,008 (280c, r15), 63,527 (328c, r21, after a 3.3k token at r20); covaliu-4 took the 332c at r01 for 66,033; spice bid 43.6k on each, ended with 451c (41.4k + 45.8k) |
| covaliu g30: 351c priced 22.3k at r19, sold 66k | saboteur | held | 22.3k vs 66,0xx at r20. But the 322c priced 18.6k at r28 sold for 18.5k at r38: the ladder is right where no one-shot buyer is left |
| faulty rivals (crash/noserve/timeout) are priced as live: spice wins ~6-7 % of its stores uncontested at 19-27k and overpays 36-38k/game vs control 23.7k | #81 | numbers held, **attribution wrong** | 128 games/room, seed 86000, T=50 (`team/reports/86/auction86.py`, main as us): faulty rooms 6-7 % uncontested at ~19-27k, overpay 36-38k/game, control 23.7k. The **vanilla-gemini-v3 room without faults** (the bot inside every faulty-* wrapper) shows the same: 7 % uncontested at 27.2k, overpay 36.5k/game (crash 36.8k, noserve 36.6k, onestore 36.3k, timeout 38.4k). The rise is gemini-v3 replacing opus-v2, not the faults |
| a liveness discount recovers that overpay | card premise | **small upside** | ground truth from the bid log: of 16-20 uncontested wins per room, every able rival was silent (free slot + cash, no bid in >= 5 eligible rounds) in 0-2. Spice sees leaders and winners only, so it cannot tell "never bid" from "bid and lost" |
| covaliu-notoken costs spice ~14.5 % | #78 run 6248 | held | -14.5 % total vs control at T=500 (seed 78800); covaliu-notoken spice 508 vs 597 customers in control (seed 86000, T=50) |

Discriminator for part (c), seed 86000, 128 games/room, ladder-sq: games with >= 2 rounds lost at >= 1.25x our last bid:
control 0, gta67 0, vanilla-gemini-v3 11, allin 8, covaliu 97, covaliu-notoken 112. Fresh first buys (rival with >= 90 %
of its cash) in control top out at 0.50 of the cash (sniper 46x at 0.50, gemini-v2 0.46-0.56, one at 0.56 in 128
games); covaliu buys at 0.66, allin at 0.88: hence the 0.55 "big buy" share of part (b).

## 2. The model

- **(a) liveness** (`liveRounds` K, `liveFactor` 0.25): a rival with a free slot and the minimum bid in cash for K
  closed rounds, never seen leading or winning one, is dormant: in v2Amount's win probability G its contest chance
  `part` becomes `part x liveFactor`. First lead or win seen restores it for good; a rival seen once is never dormant.
  Only the store on sale: the ladder and rule 2 still count it as a buyer of the stores to come.
- **(b) one-shot top buyers** (`topBuyers` 1/2, `topBuyerCash` 0.9, `topBuyerShare` 0.55): from the room's wins made
  with >= 90 % of the starting cash, the "big" ones (> 55 % of that cash; share s = their median) give p = big /
  (fresh wins + 1). With n rivals still that fresh (free slot, not a big buyer yet), M ~ Binomial(n, p): the j-th best
  store left (expected customers) gets ladder price max(ladder, P(M>=j) x s x cash_j + (1-P(M>=j)) x ladder).
  `topBuyers 2` also feeds rule 2's reach list (a store priced above our ceiling is out of reach).
- **(c) hold top-2** (`holdLosses` N, `holdRatio` 1.25, `holdBudgetFrac` 0.8, `holdMu` 0.05): after N rounds we bid on
  went to a rival at >= 1.25x our last bid, while a rival with a free slot can still pay their median L, a store on
  sale that is one of our two best by v2Pi gets cap max(cap, min(1.05 L, H x pi, 0.8 x the two-slot budget)) and a
  decisive bid of at least that. Rival-agnostic: only closed rounds' prices against our own bids.

RESULTS_PLACEHOLDER
