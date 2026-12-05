# Noise floor, minimum detectable effect and faulty rivals (card #81)

2026-12-05, sim = bot/cmd/league (gauntlet.py, preset finals, map visible, length hidden), main f3e04a2 (= d0426ee
for the first runs; #85 made league faster and is bit-exact: run 4939 on d0426ee and 5450 on f3e04a2 give the same
2,688 games to the credit). Seeds: 81100 (A/B re-runs), 81500 (faulty rooms), 81001.. (real engine). Every effect is
the paired change of TOTAL score, (sum us - sum base) / sum base, with a 95 % Student-t interval over per-game
differences. Raw per-game data is in each run's log (`PG`/`AU` lines, team/reports/noise/abdump.py);
team/reports/noise/analyze.py and overpay.py turn logs into the tables below.

## TL;DR

1. **The sim has no noise of its own.** An A/A (same build, same seeds, byte-identical params file; or the wrapper
   with the same seed under another house name) gives exactly 0 in every game. All the spread of an A/B is the
   change itself acting differently game by game.
2. **Butterfly noise is tiny but heavy-tailed.** Re-drawing spice's only random number (1..19 credits added to a
   bid) leaves 74 % of games identical, per-game sigma 0.4 % (T=50) to 1.5 % (T=500), no cell of 63 with an interval
   excluding 0, but a few games flip by 38-80 %.
3. **Real changes have per-game sigma 9-25 % of the score** (#61, which changes few games: 9-13 %; #60/#63, which change the stores we get in most games: 17-25 %).
   A 32-game cell resolves ~5-12 %, 16 games ~6-17 %. The research card's "16 seeds detect ~7 %" assumed sigma 10 %:
   right for a surgical change, 2x optimistic for anything that moves the auction.
4. **The 21 rooms of a gauntlet are not 21 samples.** They share maps, seats and seeds; the design effect is 6-14,
   so 21 rooms x 32 games carry the information of ~2 rooms x 32 games (~50-110 independent games, not 672).
   "21/21 rooms positive" is one observation repeated. **One room x 128 games is 2-3x more precise than 21 rooms x
   32 games at a fifth of the cost.**
5. **Winner's curse is real for #63, absent for #60 and #61.** #61 (+4.1..+4.6 % claimed) re-measures +2.3..+4.7 %;
   #60 auction v2 (+11.3 % at T=500 in #66) re-measures +8.7..+12.3 % at T>=200. #63 claimed +9.6 % (ab_mean) /
   +7.9 % (total, one room): fresh seeds give +2.5..+4.8 % over 21 rooms x 32 games (interval includes 0) and
   +6.2..+8.7 % in control over 128 games; on the likely maps -3.0 % (T=50) to +2.6 % (T=500), not significant.
6. **Real engine A/A** (same commit, same seed, map and roster, two runs): per-seed differences +0.2 %, -6.8 %,
   +3.3 %, +2.0 % (4 pairs; 81005-81008 still running), sigma ~4.5 % per match from timing alone (95 % range
   2.5-17 %), vs exactly 0 in the sim; in one pair our rank went 1 -> 3 with nothing changed.
7. **Faulty rivals**: spice never pays more than it could know was needed (provable overpay 0 in 1,500+ won
   rounds; with no rival able to bid it pays the minimum). But against crashed / one-store / no-serve / timeout bots
   its overpay vs the runner-up bid nearly doubles (21k -> 38-42k per game on finals40), and 8-10 % of its stores
   are won with no rival bid at ~20-25k each: it prices dead rivals as live. Proposal below.

## 1. Claims of the card, checked

| claim (card #81 / research D) | verdict | evidence |
|---|---|---|
| A/A in the sim measures sigma_d | **wrong premise**: the sim is deterministic, A/A = 0 exactly | local: spice@default-aa.json vs spice@default.json and spice-reseed{salt:0} vs spice, 5 rooms x 2 T x 6 games, every game equal; unit test reseed.TestSaltZeroIsSpice |
| 16-seed A/Bs detect only ~0.7 sigma_d (~7 % if sigma_d = 10 %) | **arithmetic right, sigma wrong for most changes** | 2.80/sqrt(16) = 0.70. Measured sigma_d 9-13 % (guard/slot change), 17-25 % (polish, auction v2): 16 games detect 6-9 % or 12-17 % |
| 3 % needs ~87 paired seeds | holds only at sigma 10 %; 300+ games for an auction change | 7.85 (10/3)^2 = 87; at sigma 20 %: 349 |
| best-of-K inflates winners by ~sqrt(2 ln K) SE (2.1 SE at K=10) | **overstated as a point value**: sqrt(2 ln K) is the asymptotic bound; the expected max of 10 iid normals is 1.54 SE | textbook order statistics. Direction confirmed on #63 (tuned on its own seeds): see section 4 |
| re-run the last 3 winning knobs on fresh seeds | done (seeds 81100+, not 101-164: card range) | section 4 |
| LLM bots crash, time out, never serve what they won | **unverifiable for our field**; zoo variants added, effect measured | section 5 |
| spice should bid the minimum on stores no live rival contests | **already true when it can know** (no rival with a slot and cash: it pays 1); not true when rivals are alive on paper but dead in fact | section 5 |

## 2. Sim noise floor

### 2.1 Deterministic A/A

`spice@bot/params/default-aa.json` (byte-identical copy) vs `spice@bot/params/default.json`, and
`spice-reseed@team/reports/noise/salt0.json` (same seed, house name spice-reseed-1) vs `spice`: every game of every
room identical to the credit (local smoke, seed 81950). Neither the params path nor the house name reaches the game.

### 2.2 Butterfly noise (spice-reseed, salt 1, vs spice; finals40, 21 rooms x 32 games; lab 5468-5470)

| T | games | identical | per-game sigma | pooled diff [95 %] | cells with interval excl. 0 | worst game |
|---|---|---|---|---|---|---|
| 50 | 672 | 496 (74 %) | 0.4 % | -0.1 % [-0.2, +0.1] | 0/21 | -38 % |
| 200 | 672 | 495 (74 %) | 1.2 % | +0.0 % [-0.2, +0.3] | 0/21 | -70 % |
| 500 | 672 | 493 (73 %) | 1.5 % | -0.0 % [-0.3, +0.2] | 0/21 | -80 % |

Re-drawing a few credits of one bid changes nothing in three games out of four and almost nothing in most of the
rest, but now and then flips who wins a store, which in a long game is worth most of the score. So the sim is not
chaotic: a measured A/B spread is the change's real game-to-game heterogeneity, and a Student-t interval on it is
honest (0 false positives in 63 cells).

### 2.3 sigma_d of real changes and the minimum detectable effect

sigma_rel = sd(us - base) / mean(base) per game, control room, 128 games (lab 5511-5519); MDE = 2.80 sigma / sqrt(n)
(80 % power, 5 % two-sided).

| change | T | sigma_rel | MDE n=16 | n=32 | n=64 | n=96 | n=128 |
|---|---|---|---|---|---|---|---|
| #61 slot discipline (vs guard-r13) | 50 | 9.1 % | 6.3 % | 4.5 % | 3.2 % | 2.6 % | 2.2 % |
| | 200 | 11.4 % | 8.0 % | 5.6 % | 4.0 % | 3.3 % | 2.8 % |
| | 500 | 13.4 % | 9.4 % | 6.6 % | 4.7 % | 3.8 % | 3.3 % |
| #63 polish (vs polish-63-off) | 50 | 17.0 % | 11.9 % | 8.4 % | 5.9 % | 4.9 % | 4.2 % |
| | 200 | 20.5 % | 14.4 % | 10.1 % | 7.2 % | 5.9 % | 5.1 % |
| | 500 | 20.6 % | 14.4 % | 10.2 % | 7.2 % | 5.9 % | 5.1 % |
| #60 auction v2 (vs auction-v2-off) | 50 | 17.5 % | 12.2 % | 8.6 % | 6.1 % | 5.0 % | 4.3 % |
| | 200 | 22.3 % | 15.6 % | 11.1 % | 7.8 % | 6.4 % | 5.5 % |
| | 500 | 24.1 % | 16.9 % | 11.9 % | 8.4 % | 6.9 % | 6.0 % |

The 21-room runs give the same picture per room (median room sigma 10-15 % for #61, 18-26 % for #60/#63, 14-30 % on
the likely maps). sigma grows with T and with how much the change moves the auction (which stores we end with).

### 2.4 Rooms pooled: the design effect

Pooled over the 21 rooms with the game as the unit (D_g = sum over rooms of us - base). "indep" = what the pooled
sigma would be if the rooms were independent; deff = (sigma_pool / indep)^2; effective rooms = 21 / deff.

| change | suite | T | pooled diff [95 %] | rooms > 0 | sigma_room (median) | sigma_pool | deff | effective rooms |
|---|---|---|---|---|---|---|---|---|
| #63 | finals40 | 50 | +2.5 % [-2.6, +7.7] | 13/21 | 18.4 % | 14.2 % | 12.5 | 1.7 |
| #63 | finals40 | 200 | +4.2 % [-1.7, +10.0] | 21/21 | 20.9 % | 16.2 % | 11.9 | 1.8 |
| #63 | finals40 | 500 | +4.8 % [-1.1, +10.7] | 19/21 | 21.3 % | 16.4 % | 11.1 | 1.9 |
| #63 | likely | 50 | -3.0 % [-6.8, +0.9] | 2/21 | 14.3 % | 10.6 % | 9.3 | 2.3 |
| #63 | likely | 200 | +2.3 % [-2.4, +7.1] | 17/21 | 17.6 % | 13.1 % | 9.5 | 2.2 |
| #63 | likely | 500 | +2.6 % [-2.3, +7.6] | 17/21 | 18.5 % | 13.6 % | 9.0 | 2.3 |
| #61 | finals40 | 50 | +2.3 % [-0.3, +5.0] | 19/21 | 10.2 % | 7.3 % | 9.3 | 2.3 |
| #61 | finals40 | 200 | +3.9 % [+0.7, +7.2] | 19/21 | 13.0 % | 9.0 % | 8.7 | 2.4 |
| #61 | finals40 | 500 | +4.7 % [+1.1, +8.3] | 19/21 | 14.9 % | 9.9 % | 7.3 | 2.9 |
| #61 | likely | 500 | +5.3 % [+1.9, +8.6] | 20/21 | 15.4 % | 9.3 % | 6.1 | 3.4 |
| #60 | finals40 | 50 | +3.5 % [-2.7, +9.8] | 20/21 | 20.8 % | 17.2 % | 14.4 | 1.5 |
| #60 | finals40 | 200 | +10.0 % [+2.8, +17.2] | 21/21 | 24.5 % | 20.0 % | 13.0 | 1.6 |
| #60 | finals40 | 500 | +10.8 % [+3.4, +18.2] | 21/21 | 25.5 % | 20.6 % | 12.0 | 1.7 |
| #60 | likely | 500 | +12.3 % [+3.5, +21.0] | 20/21 | 30.3 % | 24.3 % | 12.4 | 1.7 |

(lab 5450-5467, 21 rooms x 32 games each; the totals equal gauntlet.py's ab_total of #84 to the digit.)

Consequences: the 21-room pooled MDE at 32 games is 7-12 %, barely better than one room at 32 games (9-12 %) and
worse than one room at 128 games (4-6 %). "21/21 rooms positive" (#63 T=200) still has an interval that includes 0.
The rooms are for finding the rival that breaks us (tails, worst games), not for measuring a mean. Example: on the
same 32 games #63's control room shows -2.0 % at T=50; over 128 games the same control room shows +6.2 % [+3.3, +9.1].
ab_mean (mean of per-room ratio means) overstates the total-score effect 1.2-2.5x here (e.g. #60 likely T=500 ab_mean
+30.5 % vs total +12.3 %).

## 3. Real engine A/A

Same commit, same seed (= map finals40-NN, roster order, opponent settings), strong zoo field (gemini-v3, opus-v3,
gemini-v2, opus-v2, gemini, opus, sniper, whale), 200 ticks x 800 ms, 10 s rounds; arm A
params=bot/params/default.json, arm B params=bot/params/default-aa.json (byte-identical).

| seed | map | A net worth | B net worth | B - A | rank A/B | machines A / B |
|---|---|---|---|---|---|---|
| 81001 | finals40-09 | 665,530 | 666,758 | +0.2 % | 1/1 | yolo-cpu / rtx5070-cpu |
| 81002 | finals40-10 | 2,195,725 | 2,047,262 | -6.8 % | 1/1 | rtx5070-cpu / yolo-cpu |
| 81003 | finals40-11 | 1,150,043 | 1,188,223 | +3.3 % | 1/1 | yolo-cpu / yolo-cpu |
| 81004 | finals40-12 | 949,449 | 968,696 | +2.0 % | 1/3 | laptop-cpu / server-1 |

(sim#4972-4977 on d0426ee, sim#6026/6027 on f3e04a2; 81005-81008 are sim#6028-6035, queued after the #75/#76
benchmarks. A fifth, cross-commit pair: sim#4978, seed 81004 on d0426ee, scored 978,132 vs 949,449 on f3e04a2.)
Mean -0.3 %, sigma of the per-seed relative difference 4.5 % (4 pairs: its 95 % range is 2.5-17 %).
Pure timing noise on the engine (MDE from timing alone: 4.4 % at 8 matches, 3.1 % at 16) is therefore of the same order as a surgical change's whole per-game spread in the
sim, and it adds to the change's own heterogeneity: for a real-engine A/B take sigma ~ sqrt(sigma_sim^2 + 5 %^2)
at best. #66's 8 real-engine pairs of a real change (default vs all-v2-off) had sigma 31 %: an 8-match A/B on the
engine resolves ~31 %, 16 matches ~22 %. Use the engine for fidelity and breakage, the sim for effect sizes.

## 4. Re-runs of the three latest wins on fresh seeds (winner's curse)

Current main, only the feature switched off in the baseline (so this is each feature's marginal value on today's
main, not the original context: #61 is now measured with #63 on top, etc.).

| card | claimed (team/insights.md) | fresh seeds, 21 rooms x 32 g, finals40 (T=50 / 200 / 500) | control x 128 g, finals40 | likely | verdict |
|---|---|---|---|---|---|
| #63 polish | +9.60 % ab_mean (#4761); +7.93 % +- 4.21 total (T=500, 1 room, 96 g, seed 41000) | +2.5 / +4.2 / +4.8 % (all intervals include 0) | +6.2 / +8.8 / +8.7 % (all > 0) | -3.0 / +2.3 / +2.6 % (n.s.) | real but ~half the claim on finals40 (pooled estimate ~+4-7 %), unproven on likely maps; T=50 likely leans negative (2/21 rooms positive) |
| #61 slot discipline | total +4.1 / +4.6 / +4.4 % (T=50/200/500), likely +2.4..+6.6 % | +2.3 / +3.9 / +4.7 % (T=200, 500 > 0) | +2.4 / +4.1 / +3.7 % (all > 0) | T=500 +5.3 % [+1.9, +8.6] | holds, no shrinkage |
| #60 auction v2 | +9.91 % ab_mean (#4556), +26.09 % likely (#4554); alone +11.3 % +- 6.4 at T=500 (#66) | +3.5 / +10.0 / +10.8 % (T>=200 > 0) | +4.0 / +10.1 / +8.7 % (all > 0) | T=500 +12.3 % [+3.5, +21.0] | holds as a total; the +26 % likely figure was ab_mean (ab_mean of the same likely run here: +30.5 %, total +12.3 %) |

Shrinkage: #63, the one change tuned and judged on its own seeds (its FirstStoreBudgetFrac was picked as "the exact
peak" over a sweep), lost roughly half its claimed gain; the two changes judged on held-out seeds (#60, #61) kept
theirs. That matches the best-of-K warning in direction; with K ~ 10-20 configurations and SE ~ 2-4 % the expected
inflation is 1.5-1.9 SE = 3-8 %, the size of the gap seen.

One-store games (us / baseline, summed over the 21-room cells, 672 games per T): #63 finals40 0/9, likely 6/9;
#61 finals40 0/0, likely T=500 2/1; #60 finals40 0/12, likely T=500 2/96 (auction v2 is what keeps us at two stores
on the likely maps). DNQ 0 everywhere.

## 5. Faulty rivals (D2)

New zoo strategies (bot/internal/zoo/faulty), each wrapping vanilla-gemini-v3 by default (`{"inner": ...}` to change):
faulty-crash (dies for good during the auction with p=0.3 after a random number of closed rounds, else at a random
fraction of the game), faulty-onestore (never bids again once it owns or leads one store), faulty-noserve (bids,
never prices / signs / cancels), faulty-timeout (each call lost with p ~ U[0.1, 0.6] per game). Gauntlet rooms
(4 copies in place of opus-v2), 64 games, seed 81500, lab 5474/5476/5478 (finals40) and 5479 (likely T=500).

Effect on spice's total score vs control:

| room | finals40 T=50 | T=200 | T=500 | likely T=500 | rank (finals40 T=500, control 1.34) |
|---|---|---|---|---|---|
| faulty-crash | +3.1 % | +7.9 % | +12.2 % | +8.7 % | 1.34 |
| faulty-onestore | +1.5 % | -0.6 % | -0.7 % | +3.8 % | 1.52 |
| faulty-noserve | +13.3 % | +27.8 % | +32.4 % | +18.5 % | 1.44 |
| faulty-timeout | -1.3 % | -3.9 % | -1.2 % | -7.4 % | 1.70 (likely 2.80) |
| sniper | +1.1 % | +1.6 % | +8.4 % | +0.3 % | 1.22 |
| scavenger | +9.2 % | +6.6 % | +9.8 % | +9.2 % | 1.30 |

Crashed and no-serve rivals are free money (their customers come to us). One-store rivals cost us rank, not score
(they skip the second store and beat us on price-paid in short games). Timeout bots are the only faulty kind that
hurts: -7.4 % and rank 2.80 on likely maps at T=500, 3-6 tail games of 64 (a bot that acts on half its calls bids
erratically and keeps some stores alive at odd prices).

What spice paid for its stores (overpay = paid - (runner-up bid + 1), or - minimum bid when nobody else bid;
"provable" = above what public cash and store counts allowed any rival to bid). The auction is the same at every T
(length hidden), so one row per room:

| room (finals40) | won | won with no rival bid | paid then (mean) | overpay / game | of which no-rival rounds | provable overpay | overpay % score T=50 / 500 |
|---|---|---|---|---|---|---|---|
| control | 128 | 1 (1 %) | 15,687 | 21,235 | 245 | 0 | 7.7 % / 0.6 % |
| faulty-crash | 128 | 10 (8 %) | 24,625 | 38,796 | 3,848 | 0 | 13.7 % / 1.1 % |
| faulty-noserve | 128 | 12 (9 %) | 23,588 | 38,261 | 4,423 | 0 | 12.3 % / 0.9 % |
| faulty-onestore | 128 | 12 (9 %) | 20,497 | 37,976 | 3,843 | 0 | 13.6 % / 1.2 % |
| faulty-timeout | 128 | 13 (10 %) | 23,432 | 41,656 | 4,759 | 0 | 15.4 % / 1.3 % |
| sniper | 128 | 1 (1 %) | 9,437 | 25,583 | 147 | 0 | 9.2 % / 0.7 % |
| scavenger | 128 | 1 (1 %) | 12,748 | 34,230 | 199 | 0 | 11.4 % / 1.0 % |

On the likely maps (T=500, 64 games) control already has 23 % of spice's stores won with no rival bid; 14 of those
30 rounds had no rival able to bid and spice paid exactly 1 there, the other 16 cost ~26k each; faulty rooms 14-15 %
no-rival wins at ~23-26k, overpay 41k/game vs 30k in control.

Reading: spice's sealed snipe is priced against a model of every rival with a free slot and cash. When rivals are
alive on paper but never bid (crashed, one-store, timing out, or simply passive), the model still expects them, so
spice bids as if contested: the overpay vs the runner-up nearly doubles (+17-20k per game) and ~4-5k per game goes
on stores nobody else bid on. That is 5-8 % of the score at T=50 and ~0.5 % at T=500; with the T prior weighted to
long games it is worth ~1-2 % of the standings sum, more if the real field has many broken bots.

**Proposal (spice code, out of scope here; for a follow-up card):** a liveness term in v2Rivals / the contest set.
A rival that has had a free slot and the cash for the last K rounds (K ~ 4-6) and has not placed a single bid in
any of them, or that has never bid at all after N rounds, gets its contest probability multiplied down (e.g.
0.25, back to 1 at its next bid); a rival whose two slots are full or whose cash is below base stays excluded as
today. Bids are public (round high bid and leader per poll; closed rounds), so this is observable live. Acceptance:
gauntlet faulty-* rooms + control + sniper/scavenger (passive-then-sniping bots are the risk: a sniper looks dead
until T-0.5 s), 128 games per room, total score; expected +3-5 % at T=50 in faulty rooms and >= 0 in control and
sniper rooms. The risk is exactly the sniper case: keep the sealed-bid floor at the predicted price of rivals that
bid late in earlier rounds, and decay liveness only on rivals that never bid in any round.

## 6. Recommendations

- **Seeds per A/B**: use the table in team/insights.md. Rule of thumb: a change that flips few games (sigma ~10 %)
  needs ~32-56 games per cell to see 5 %, 70-160 to see 3 %; one that changes our stores in most games (sigma ~20 %)
  needs 90-150 to see 5 %, 250-420 to see 3 %. Report the total-score interval, never ab_mean or "rooms positive".
- **Spend games on depth, not rooms**: measure the mean with control (or 2-3 rooms) x 128+ games; run the 21-room
  gauntlet at 32 games only to look for broken rooms and tails. Same compute, 2-3x tighter interval.
- **Fresh seeds for confirmation** of anything tuned (and discount the tuned point ~50 % until confirmed): #63 halved.
- **Which past gains survive**: #60 (auction v2, ~+9-11 % at T>=200) and #61 (slot discipline, ~+4 %) hold; #63
  holds at roughly half its claim on finals40 and is unproven on the likely maps (watch T=50 there).
- **Real engine**: a match-to-match spread of ~5 % from timing alone and ~31 % for a real change: 8-16 engine matches
  confirm direction and breakage, not size. If a usable engine sigma is needed, 8 pairs per arm are enough for a
  +-50 % estimate of sigma (the 16 planned are not worth hours of queue).
- **Zoo**: add faulty-timeout and faulty-noserve to the finals rooms (timeout is the one that hurts us), and treat
  "a rival that has not bid in K rounds" as a feature for the auction (proposal above).

Risks: all sim numbers inherit the zoo's realism; the faulty variants model the failure modes of the paper, not
measured behaviour of Sunday's field. The real-engine A/A rests on 4 pairs so far.

## Files

- bot/internal/zoo/faulty (faulty-crash, -onestore, -noserve, -timeout; tests), bot/internal/zoo/reseed
  (spice-reseed; tests), registered in bot/internal/all/faulty.go and reseed.go.
- bot/internal/sim: RoundResult gains `second` (best bid by a house other than the winner), `bidders`, `able`,
  `ableCash` (other houses with a free slot and >= min bid at the close, and their best cash). Additive JSON only.
- bot/params/default-aa.json (byte-identical copy of default.json for engine A/As).
- team/reports/noise/abdump.py, analyze.py, overpay.py; salt0/2/3.json.
