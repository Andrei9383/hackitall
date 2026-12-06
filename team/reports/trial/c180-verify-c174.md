# Card #180: independent check of #174 (`bot/params/vortex-c174.json`) before the Sunday finals

**Verdict: ship `bot/params/vortex-c174.json` unchanged as the Sunday params** (`--strategy auto --params
bot/params/vortex-c174.json`). Do not raise the reserve: r6 is neutral and r9 costs pb20 -0.08.
Starting from vortex-sunday *before* #179, it gains or holds in 17 of 20 rooms. It removes every collapse we saw in the
f40 rooms. The "20/20 rooms" claim is overstated, though: on maps from **our copy of the organizers' map generator**
(the `likely` suite: our mapgen copy of the organizers' generator, not real organizer maps) it loses P(1st) in 2 of
5 rooms (lik/strong -0.07, lik/rusher -0.07, both significant) and margin in lik/covaliu (-50k). The cause is
the Bellman pricing group. The conservative fallback `bot/params/c180/b1d.json` has no such loss, but it gives up
most of the gain (details below). `starveNoShield` has almost no effect inside c174 (`c180/c174-nosns.json` gives
the same numbers to within 3k everywhere). If #183 reverts sns, c174 without sns is safe to ship.

## 1. Setup of the claim

- `vortex-c174.json` = the old vortex-sunday plus `starveNoShield 2000` (the same as #179's file) plus the #174
  knobs. It is built on the current Sunday file, not on something else.
- **Default-off equivalence (checked two ways).** With vortex-sunday params, the card branch gives the same scores
  as main, game for game. Empirically: league binaries built from main and from card/180 gave identical vortex
  scores on pb20 (6 games), sv2, b60-s40g12 and pb13 (8 games each). By code reading: the review agent ran 8 more
  games and found that every ungated change is decision-neutral.
- **Baselines** in #174's table are a bit low but within noise of ours. vortex-sunday pb20: 0.845 there, 0.84-0.88
  here and in #175. s40g12: 0.915 there, 0.93-0.95 here and in #175.
- **Seed overlap.** #174's pooled table used seeds 174100 and 174200, the seeds it tuned on (it ablated about 10 knobs
  on them). Only 174300 was fresh. Every number below comes from seeds never used before: 180100, 180200, 180300,
  180400 and 180500.
- The `likely` rooms (lik/*) and the f40 rooms were never in #174's room set.

## 2. Fresh-seed placement (100 paired games per room per seed, T=500, ticks hidden, map visible)

Base = **pre-#179 vortex-sunday** (`git show 7680808:bot/params/vortex-sunday.json`, as asked after #183).
Each cell shows P1 / margin / collapses, then dP1 [95% CI] / dmargin [95% CI] against the base. **+** or **-** marks
a P1 CI that excludes 0. A collapse is a score below 20% of the room median.
Seeds: 180100 for the #174 rooms, 180200 for f40-adv, scrim-t26, v2-sunday and lik-cov, 180300 for the other lik
rooms and f40-cov, and 180400 for the lik ablation. lik-cov pools 2-3 seeds; lik-strong and lik-mixed pool 2.

| room | pre-#179 sunday | vortex-sunday (+sns, #179) | vortex-c174 | b1d (exactBellman only) |
|---|---|---|---|---|
| pb20 | 0.84 / +406k / 0 | 0.86 / +411k / 0 · +0.02 / +5k | 0.89 / +559k / 0 · +0.05 [-0.00,+0.10] / **+153k** | |
| pb20s | 0.87 / +405k / 0 | 0.88 · +0.01 / +6k | 0.88 · +0.01 / **+103k** | |
| pb17 | 0.73 / +510k / 0 | 0.75 · +0.02 / +44k | 0.86 · **+0.13 [+.06,+.20]** / **+456k** | 0.76 · +0.03 / +73k |
| pb13 | 0.88 / +1013k / 0 | 0.88 · 0 / +8k | 0.92 · **+0.04** / **+273k** | |
| s40g12 | 0.93 / +700k / 0 | 0.93 · 0 / 0k | 0.95 · +0.02 / **+130k** | |
| s40g7 | 0.87 / +560k / 0 | 0.87 · 0 / +12k | 0.90 · +0.03 / **+110k** | |
| sv2 | 0.92 / +778k / 0 | 0.93 · +0.01 / +9k | 0.92 · 0.00 / **+45k** | |
| v2-sunday (seed 180200) | 0.90 / +746k / 0 | 0.90 · 0 / +27k | 0.90 · 0.00 / **+62k** | |
| scrim-t26 | 0.93 / +872k / 0 | 0.95 · +0.02 / +25k | 0.97 · **+0.04** / **+362k** | |
| x-pb20 | 0.53 / +45k / 0 | 0.53 · 0 / +1k | 0.58 · +0.05 [-0.00,+0.10] / **+38k** | |
| x-pb13 | 0.33 / -249k / 0 | 0.33 · 0 / +5k | 0.44 · **+0.11 [+.03,+.19]** / **+122k** | 0.35 · +0.02 / +24k |
| x-s40g12 | 0.63 / +174k / 0 | 0.64 · +0.01 / +14k | 0.66 · +0.03 / **+70k** | |
| vtx3-pb20 | 0.34 / -258k / 1 | 0.34 · 0 / +1k / 1 | 0.40 · **+0.06** / **+71k** / 1 (same game: auction loss) | |
| b60-s40g12 | 0.78 / +309k / **2** | 0.94 · **+0.16** / +423k / 0 | 0.95 · **+0.17** / **+602k** / 0 | |
| e-pb17-p25 | 0.57 / +268k / 0 | 0.57 · 0 / +6k | 0.75 · **+0.18 [+.10,+.26]** / **+532k** | 0.59 · +0.02 / +26k |
| f40/adversarial | 0.83 / +718k / **4** | 0.86 · +0.03 / +70k / **5** | 0.94 · **+0.11** / **+281k** / **0** | 0.96 · **+0.13** / **+350k** / **0** |
| f40/covaliu | 0.90 / +575k / **3** | 0.88 · -0.02 / -12k / **3** | 0.92 · +0.02 / +84k / **0** | 0.91 · +0.01 / +87k / **0** |
| lik/covaliu (n=200-300) | 0.65 / +181k / 0 | 0.65 · 0 / +3k | 0.64 · -0.02 [-.05,+.01] / **-50k [-74,-25]** | |
| lik/strong (n=200) | 0.78 / +387k / 0 | 0.79 · +0.01 / +12k | 0.70 · **-0.07 [-.11,-.02]** / **-43k** | 0.79 · +0.01 / **+29k** |
| lik/mixed (n=200) | 0.72 / +518k / 0 | 0.72 · 0 / -1k | 0.69 · -0.01 / +22k | |

Rooms where the only comparison is against **vortex-sunday with sns** (seed 180300), with spice rc2c-fix30 where it
was run:

| room | vortex-sunday (+sns) | vortex-c174 | c174 minus dump |
|---|---|---|---|
| lik/rusher | 0.76 / +319k | 0.69 · **-0.07 [-.12,-.02]** / **-48k** | 0.70 · **-0.06** / -54k |
| lik/ra7van | 0.77 / +357k | 0.76 · -0.01 / -26k | 0.74 · -0.03 / -64k |
| tlike/strong | 0.96 / +1009k / 1 coll | 0.97 · +0.01 / **+81k** / 0 | |
| diverse-likely | 0.38 / -320k | 0.36 · -0.02 / -25k | 0.35 · -0.03 / **-85k** |
| f40/adversarial, spice fix30 arm | 0.86 | c174 0.94 · fix30 0.86 / 0 coll | |
| scrim-t26, spice fix30 arm | 0.95 | c174 0.97 · fix30 0.86 (**-0.09** vs sunday) | |
| lik/covaliu, spice fix30 arm (seed 180200) | 0.66 | c174 0.62 · fix30 0.66 | |

**g67** (#182's rebuild of practice game 67: the newest real field, Sunday40 map; seed 180500, 100 paired games,
played locally with #182's `c182_place.py`): pre-#179 0.92 / +533k / 0. sunday+sns 0.93 · +0.01 / +9k.
**c174 0.94 · +0.02 [-0.02,+0.06] / +141k [+108,+173] / 0**. nobell 0.91 · -0.01 / -9k. b1d 0.94 · +0.02 / +18k.
All arms won the same stores with the same spend (89,841): only the PLAYING phase differs.

**What the table says.**
- **Rooms that are copies of real games or real organizer maps** (pb*, s40*, sv2, scrim, x-*, vtx3, e-*, b60): c174
  is better or equal in every room. The weakest rooms improve the most: x-pb13 +0.11, vtx3-pb20 +0.06, e-pb17-p25
  +0.18, pb17 +0.13.
- **Collapses (now a hard criterion).** c174 has 0 in every room, with or without sns. The pre-#179 baseline
  collapses 4 times in f40/adversarial, 3 in f40/covaliu and 2 in b60. sunday+sns collapses 5 times in
  f40/adversarial and 3 in f40/covaliu. The vtx3-pb20 game 17 and lik/covaliu seed 180400 game 57 entries are auction
  outcomes that every arm shares (score about 200, or 1 store), not PLAYING collapses.
- **For #182's question (pb17 and f40/adversarial, P1 / collapses).** pre-#179: 0.73/0 and 0.83/4. sunday+sns:
  0.75/0 and 0.86/5. c174: **0.86/0 and 0.94/0**. c174 without sns: 0.86/0 and 0.93/0. c174's
  deadlockBreak/cashShadow path gets the pb17 gain without the collapses. On these seeds, sns alone gives pb17 only
  +0.02, not the +0.07 #182 measured.
- **`likely` suite (our mapgen copy of the organizers' generator).** This is the one real regression: lik/strong and
  lik/rusher -0.07 (significant), lik/covaliu -50k margin over 3 seeds. In those games we win the same stores at
  the same price as the baseline, and the PLAYING phase earns 100-500k less than the baseline's (see the lik/strong
  examples in the card notes).
- **Ablation on lik/strong** (dP1 / dmargin vs pre-#179): minus Bellman group -> +0.01 / +18k (fixed); minus buf
  -0.05; minus cap/dead -0.07; minus dump -0.05. The loss comes from `exactBellman + bellman2D + rivalDrain`.
  Dropping only the 2D part and the dump gives **`b1d.json`**: lik/strong +0.01/+29k, f40-adv 0 collapses
  (+0.13), but pb17 only +0.03 and e-pb17-p25 only +0.02. The 2D Bellman and dump cause both the large gains and
  the likely-map losses.


### Worst room first: c174 against b1d

Rooms sorted by the pre-#179 baseline's P1, worst first. The first two columns are P1; the last column says which
candidate wins the room.

| room | base | c174 | b1d | better |
|---|---|---|---|---|
| x-pb13 | 0.33 | **0.44** (+.11 sig) | 0.35 | c174 |
| vtx3-pb20 | 0.34 | **0.40** (+.06 sig) | 0.35 | c174 |
| diverse-likely (base = sunday+sns) | 0.38 | 0.36 (-.02) | **0.38** | b1d (n.s.) |
| x-pb20 | 0.53 | **0.58** | 0.53 | c174 |
| e-pb17-p25 | 0.57 | **0.75** (+.18 sig) | 0.59 | c174 |
| x-s40g12 | 0.63 | 0.66 | 0.66 | tie |
| lik/covaliu | 0.65 | 0.64 (-50k sig) | 0.64 (+29k) | b1d on margin |
| lik/mixed | 0.71 | 0.69 | 0.72 | b1d (n.s.) |
| pb17 | 0.73 | **0.86** (+.13 sig) | 0.76 | c174 |
| lik/rusher (base = sunday+sns) | 0.76 | 0.69 (**-.07 sig**) | 0.74 | b1d |
| lik/strong | 0.77 | 0.70 (**-.07 sig**) | 0.79 | b1d |
| b60-s40g12 | 0.78 | 0.95 | 0.93 | both (+.15-.17) |
| f40/adversarial | 0.83 (4 collapses) | 0.94 (0) | 0.96 (0) | both |
| every room at 0.84 or above (pb20, pb20s, pb13, s40g*, sv2, scrim, f40/cov, g67) | | +0.00..+0.05 P1, **+45k..+362k** | +0.00..+0.02 P1, +13k..+87k | c174 on margin |

c174 wins the 5 worst rooms (3 of them significantly) by +0.05 to +0.18 P1. b1d wins only on the generated-map
rooms, where c174 loses 0.02 to 0.07. Both have 0 collapses everywhere. Judged by placement, with the worst room
first, **c174** is the pick. **b1d** is the zero-regression fallback if the team believes the Sunday maps look more
like our generator's `likely` maps than like the real practice maps (pb*, s40, sunday-v2, g67).

### Raising the cash reserve (scout's "cash cliff", #647): don't

Variants: `c180/c174-r6.json` (minWCReserve/maxWCReserve 6000/10000), `c180/c174-r9.json` (9000/14000) and
`c180/b1d-r6.json`, each against vortex-c174 on the same seeds (100 paired games per room). The reserve changes the
auction, so pairs are noisier: CIs are about +-0.05.
- **r6:** P1 within +-0.04 of c174 in all 16 rooms. The only significant change is s40g12 **-0.04**
  [-0.08,-0.00]. Collapses: 0 everywhere. c174 already had 0, so r6 has nothing to fix.
- **r9:** costs premium-store wins: pb20 **-0.08** [-0.15,-0.01] sig, pb20s **-0.08** sig, e-pb17-p25 -0.08 /
  -297k, x-pb13 -0.06.
- **b1d-r6:** worse than c174 on the worst rooms (x-pb13 -0.11 sig, e-pb17-p25 -0.20 sig) and better only on lik
  (rusher +0.08 sig, strong +0.07).
- I did not reproduce scout's exact replay (pb17 seed 139863919636, jitter/skew 10). It needs the episode generator on
  card/142's cmd/tune, which this branch does not have. With `league --seed 139863919636` in our pb17 room, every
  arm placed rank 1 (c174 4.52M), but that is a different game. Over the 2,000+ c174 games above, collapses = 0.

## 3. Code review for live-only risks (diff origin/main...origin/card/174, bot/internal/vortex)

1. **The supply offer cap is loosened for every store, not only stores that are dumping (confirmed).** At
   `supply.go:1302`, when `DumpFloorFrac>0 && (Bellman2D||RivalDrain>0)`, the most we offer a supplier is raised
   from our selling price to `monopolyPrice` for every contract all game. When rivals bid suppliers up, we can sign
   supply above our own sell price. The sim models supplier contention, and the placement is net positive with it.
   Suggested follow-up, not done here and not needed for Sunday: apply it only when `sr.allowDump` is set.
2. **Hidden game length.** `left` comes from the duration-cap estimate (500). exactBellman drops the 260-tick cap,
   and the dump gate `left >= 160` uses the same estimate. Every room above ran with ticks hidden (trialfield rooms
   and the finals preset set HideTicks), and #174's T300/T700 rooms were positive. Low risk.
3. **smartDeadRival** (`Score <= Balance`) is a sound signal unless the hidden cancel penalty is 100%. In that case
   a rival that sold out can be flagged dead and flap every tick. That flapping also triggers a stale-table bug,
   because the 1D and 2D solvers share `bellTick` (`pricing.go:555/796`). Mid-game only, low impact.
4. **Restart mid-game.** Dump counters and drain calibration are kept only in memory, so a restart gives each store a
   new 50-tick dump budget, worth at most about 8 below-cost ticks before the online check aborts. The dead-rival
   state is rebuilt from the leaderboard.
5. **Cash gates are hardcoded** at 25k/35k/15k and do not scale with the starting balance. Price 1 is legal.
6. **CPU: fine.** A 2D solve takes 3-5.7 ms at a 500-tick horizon and about 1 ms in the endgame. A whole sim game
   with 24 houses takes about 1.5 s.
   **Panics: none found.** Guards cover left<=1, no rivals, no zones and no candidate prices, and `Act` recovers.
   **Cancel storms: none.** bufPipeFix has a 22% deadband. **Tick 0:** dumping waits for tick 6.

## 4. Real engine (remote.py, desktop server and field, our bot on the Mac, latency 25-75 ms, clock drift 0.045:31)

Run `c174-pb20`: 500 ticks, map pb20, field `s40:pb20` with 19 houses, our bot in seat Diana 2,
`--strategy auto --params bot/params/vortex-c174.json`, through the latency and clock-drift proxy. One match only,
so it is a smoke test, not a measurement.

| | vortex-c174 (this run) | vortex-sunday rehearsal (reference) |
|---|---|---|
| result | **rank 1, 2,385,849** vs field best 1,810,678 (trial-andrei-s2): **+575k** | rank 1, 2,189,893 vs 1,917,719: +272k |
| auction | 3 bids, all OK, 2 stores won for 89,397. 0 ROUND_EXPIRED, 0 BID_TOO_LOW. rtt p50 124 ms. Late-bid landing margin p5 307 ms. Drift model on (46,605 ppm) | |
| tick 0 | fast opening book HIT: 3 contracts signed at tick 0 | |
| PLAYING | 0 ticks missed, 0 x 429, 0 reconnects, 0 WARN/ERROR in bot.out except the expected clock-drift notice. 494 signs, 417 cancels, 723 price writes. 4 refusals (sign:NETWORK x3, cancel:NETWORK x1), all from the proxy's injected bursts. Engine lock max 987 ms (rolling window) | |
| cash | balance 10.6k after the auction, then **between 0.3k and 43k until tick 220**, then 108k at tick 230, 506k at 272 and 2.36M at the end | |

Live observation: during the cash-tight phase (ticks 60-210), our log's per-call price snapshots sometimes show price **1** (the dump floor) and then a normal price in the same tick, for example store 33 at ticks 130-210: 1, then 21-30. I did not check which value the engine used at tick close. It looks like the dump gate opening and aborting at cash of 30-40k, close to its 35k gate. Cash recovered and the result was the best of both rehearsals. No panics, the bot exited cleanly (`bye`), and the remote unit was stopped
afterwards.

## Reproduce

```
python3 team/reports/trial/c180_place.py --scen <room> --games 100 --seed 1801x0 \
  --arms vortex@params/c180/sunday-pre179.json,vortex@params/vortex-c174.json      # rooms: c174 set + f40-adv, lik-*, ...
python3 team/reports/trial/c180_sum.py <logs> --base params/c180/sunday-pre179.json --vs params/vortex-c174.json,...
```
Lab runs: league#11029-11045, 11081-11084, 11088-11091, 11135-11159 (11136 was cancelled when a later submit
replaced it, and so were the first ablation runs 11085-11087), and nb runs 11164+. Local runs, with the same league
code: ablations, nobell/b1d, g67.
