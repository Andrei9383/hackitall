# Card #86: one per-rival contest model for spice's auction (liveness, one-shot top buyers, hold top-2)

**Merged as a negative result: the code is NOT on main.** The orchestrator kept only this report, the scripts and the
insights line; the code, tests and presets below live at commit `18af2ff` on branch card/86 (`git show 18af2ff:<path>`).
The scripts in team/reports/86/ expect that commit checked out.

Branch card/86 = card/78 (a37d66c, the depletion ladder) + this card + main (349b578). Code:
`bot/internal/spice/auction_contest.go`, hooks in `auction.go` (observe, hold cap and bid), `auction_guard.go` (liveness
in v2Amount's G, rule 2 reach for topBuyers 2) and `auction_ladder.go` (top buyers after the ladder's cache fill;
`ladderAltPrice` keeps its name and signature). Tests: `auction_contest_test.go`. Presets on top of ladder-sq
(`{"ladderPrice": 2, "rivalCond": 2}`): `bot/params/c86-a.json` (liveRounds 5), `c86-b.json` (topBuyers 1),
`c86-b2.json` (topBuyers 2), `c86-c.json` (holdLosses 2), `c86-cw.json` (holdLosses 2 + holdByWinners),
`c86-c1.json` (holdLosses 1, not measured), `c86-abc.json` (a + b1 + c), `c86-all.json` (a + b2 + c, breakage check).
Diagnostics: `team/reports/86/auction86.py` (who could have contested our stores, from the bid log),
`bot/internal/spice/trace86_test.go` (one game's ladder predictions per round; skipped unless C86_TRACE is set),
`team/reports/86/identity_check.py`.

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

## 3. Identity and breakage

- Defaults = card/78, bit for bit: `team/reports/86/identity_check.py --base a37d66c` (card/78's tip), lab run 6681 at
  349b578: 16 cells (spice default and ladder-sq x control, warrior, covaliu-notoken, allin, faulty-crash, gta67 at
  T=500, suite likely T=200, scenarios), 32 games each, base vs branch and branch vs branch --trace all identical,
  negative control (control vs warrior) differs: `identical=1`. Unit test `TestContestDefaultsOff`: no contest state
  is kept with the defaults. Re-run at 9198dd0 (after holdByWinners), seed 86600: lab run 6706, again all 32 comparisons
  identical, negative control differs, `identical=1`.
- Real engine, every switch on (`c86-all.json`: liveRounds 5, topBuyers 2, holdLosses 2), sim 6695/6696 (seeds 1, 2,
  T=50): both rank 1, 2 stores, no error.

## 4. Results (fast engine, finals40, 128 paired games per room, seeds 86000+)

Rooms: control + covaliu, covaliu-notoken, gta67, faulty-crash, faulty-noserve, faulty-timeout, allin, rusher (4 copies
each replacing vanilla-opus-v2). `ab_total` = paired total-score change over all rooms with its 95 % CI; tails = games
below -25 % against the baseline's control (us/base); DNQ 0 everywhere.

**vs card/78 ladder-sq** (`--baseline spice@bot/params/ladder-sq.json`), T=500, seed 86000:

| part | preset | run | ab_total [95 % CI] | tails us/base | rooms that move (total) |
|---|---|---|---|---|---|
| (a) liveness | c86-a | 6676 | **-0.89 %** [-1.44, -0.34] | 121/97 | allin -2.7 % [-4.6, -0.8], faulty-noserve -1.6 % [-2.9, -0.3], faulty-crash -1.1 %, covaliu-notoken -1.1 %, covaliu -0.8 % (tails 18/10) |
| (b) top buyers, ladder only | c86-b | 6677 | +0.04 % [-0.12, +0.20] | 98/97 | allin +0.8 % [-0.6, +2.2], covaliu-notoken -0.4 % [-0.9, +0.1]; 5 rooms identical |
| (b) + rule 2 reach | c86-b2 | 6678 | **-1.86 %** [-2.49, -1.23] | 147/97 | covaliu -8.0 % [-10.2, -5.8] (tails 37/10), allin -5.2 %, covaliu-notoken -4.0 %, gta67 -2.0 % |
| (c) hold top-2 | c86-c | 6679 | -0.41 % [-0.84, +0.01] | 112/97 | covaliu -4.5 % [-6.8, -2.3] (tails 24/10), covaliu-notoken -0.9 % [-3.5, +1.7] (mean +1.9 %), allin +0.3 % [+0.0, +0.6] |
| (c) held by the winners only | c86-cw | 6693 | +0.14 % [-0.01, +0.28] | 94/97 | faulty-timeout +0.6 % [-0.2, +1.4], covaliu +0.2 % [-0.2, +0.5], allin +0.1 %; fires in few games (2 of 64 covaliu games locally) |
| a + b + c | c86-abc | 6680 | **-1.30 %** [-1.90, -0.70] | 126/97 | covaliu -5.6 % [-7.9, -3.3] (tails 29/10), covaliu-notoken -2.2 %, allin -1.8 %, faulty-noserve -1.4 % |

The two parts that were not negative at T=500, at the other lengths, under latency noise and on the fresh confirm set
(vs ladder-sq; the c86-c follow-ups were cancelled once its T=500 cell was negative):

| preset | cell | run | ab_total [95 % CI] | tails us/base |
|---|---|---|---|---|
| c86-b | T=50, seed 86000 | 6699 | -0.05 % [-0.17, +0.08] | 32/31 |
| c86-b | T=200, seed 86000 | 6700 | +0.02 % [-0.12, +0.16] | 90/90 |
| c86-b | T=500, --jitter 150 --clock-skew 100, seed 86100 | 6703 | -0.08 % [-0.26, +0.10] | 132/131 (allin -0.5 %: its +0.8 % does not survive latency noise) |
| c86-cw | T=50, seed 86000 | 6707 | +0.04 % [-0.03, +0.11] | 30/31 |
| c86-cw | T=200, seed 86000 | 6708 | +0.13 % [+0.00, +0.27] | 86/90 |
| c86-cw | T=500, --jitter 150 --clock-skew 100, seed 86100 | 6710 | -0.01 % [-0.08, +0.05] | 130/131 |
| c86-cw | **T=500, fresh confirm seed 86800** | 6709 | **+0.20 % [+0.00, +0.41]** | 104/115 (faulty-timeout +0.6 %, allin +0.3 %, every room >= 0) |

**vs main** (`--baseline spice`), T=500, seed 86000:

| us | run | ab_total [95 % CI] | tails us/base | notes |
|---|---|---|---|---|
| ladder-sq (card/78) | 6690 | +0.57 % [-0.33, +1.47] | 86/84 | control +2.4 % [+1.0, +3.7]; allin -4.0 % [-6.5, -1.6] (tails 17/7) |
| c86-b | 6691 | +0.61 % [-0.28, +1.49] | 86/84 | allin -3.3 % [-5.5, -1.0] (tails 16/7): part (b) wins back ~0.7 of ladder-sq's 4.0 points in allin, not significant |
| c86-cw | 6711 | +0.71 % [-0.19, +1.60] | 82/84 | control +2.4 % [+1.0, +3.7] (ladder-sq's), allin -4.0 % [-6.4, -1.5] |

## 5. Why each part fails or does nothing (replays and bid logs)

- **(a)** Local bid-log study (auction86.py, 64 games, seed 86000, T=50, c86-a vs ladder-sq): overpay barely moves
  (faulty-crash 32.0k vs 31.8k per game, gemini-v3 30.6k vs 31.6k) but spice loses more rounds after bidding (97 vs 88,
  102 vs 86) and ends with fewer customers (559 vs 570, 554 vs 562). In the allin room the dormant rivals are the
  all-in houses saving their cash for one top store: lost after bidding 92 vs 68, customers 521 vs 544, score -3.6 %.
  A silent rival with a free slot and cash is as often a one-shot buyer waiting as a dead one, and spice cannot tell
  "never bid" from "bid and lost" (it sees leaders and winners only). With 0-2 truly-silent uncontested wins per room
  there was little to win and the shading loses real contests.
- **(b) 1** raises the ladder price of the best stores left (all-in g20: v2Cap on the 235c store 1,216 -> 17,165, on
  the 242c 0 -> 17,054), but rule 2 still vetoes the raise ("a better store is coming": vetoes 6 -> 12 in g20), so the
  game ends as before (249 customers). Over 128 allin games 44 change; the clear auction changes are wins (g105: 396c +
  396c instead of 396c + 100c; g73: 350c + 726c instead of 726c + 70c), the rest is downstream noise (g3: same stores at
  the same prices, score 3.15M vs 2.40M). Net +0.8 % in allin, 0 elsewhere. Rusher's buys stay under the 0.55 share
  (its ceiling is 50k): part (b) never fires there.
- **(b) 2** feeds those prices to rule 2: vetoes fall from 527 to 189 in 64 covaliu games, spice buys earlier and
  cheaper (overpay 35.5k vs 45.4k per game) but with fewer customers (502 vs 553): the veto is right on average even
  when the top stores go to one-shot buyers, because after they fill their slots good stores sell cheaply.
- **(c)** Extra tails are covaliu games. Replays (64 games, T=500, seed 86000): g55 base wins 263c + 316c at 38,974
  each; the hold wins the same 263c store at 62,358 and keeps ~15.6k for the second slot (162c): -39 %. g33, g36, g5
  are the same story (69.3k / 69.3k / 68.7k for a store bought at 43-45k in the base, then a 137-182c second store).
  The four covaliu copies pay 66k once each and are left with ~34k: the "rival that can still pay L" the hold saw was
  a gemini house that never bids that much. In covaliu-notoken it helps in some games (g42 +49 %, 474c -> 665c) and
  costs in others (g29 -24 %): customers +5/game, overpay +2.1k/game at T=50.

## 6. Recommendation

- Do not switch on (a), (b) 1, (b) 2, (c) or a+b+c: (a), (b) 2 and a+b+c lose with CIs below zero at T=500 and raise
  tail games; (b) 1 is inert (+0.0 % at T=50/200/500 and under jitter); (c) loses -0.4 % with covaliu tails 24 vs 10.
- `c86-cw` (hold only while a rival that beat us at >= 1.25x can still pay that price) is the only variant that never
  loses: +0.14 % dev, +0.20 % [+0.00, +0.41] on the fresh confirm set, tails 104 vs 115, every room >= 0; neutral under
  jitter (-0.01 %). It is safe to add on top of ladder-sq (`{"holdLosses": 2, "holdByWinners": true}`), but the gain is
  at the edge of what 128 games resolve; I would not merge it for its own sake.
- Everything stays off by default; the code is inert at the defaults (identity runs 6681, 6706) and leaves hooks for
  later cards. What these numbers say for the next card: ladder-sq's allin loss (-4.0 % [-6.5, -1.6] vs main, run 6690)
  is not a mispriced-alternatives problem part (b) can fix (it wins back ~0.7 points); and rule 2's veto should not be
  loosened against one-shot buyers (b2).
