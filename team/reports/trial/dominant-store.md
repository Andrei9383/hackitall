# Card #131: a dominant store in the auction (the trial map m3 super-store)

Branch `card/131`. Code: `bot/internal/spice/auction_dominant.go` (+ hooks in `auction.go` and `auction_guard.go`
`v2Worth`), tests `auction_dominant_test.go`. **The rule is on by default** (`DefaultParams` = `bot/params/c131-dom-gl.json`, ramp rho
1.25..4); `bot/params/c131-off.json` turns it off (= main before this card). Other presets: `c131-dom-lead.json`
(the same with the ramp from rho 2: the conservative fallback), `c131-dom.json` (ramp 2..4, no early first bid),
`c131-dom-x.json` (rho 4..8), `c131-dom-g.json` (1.25..4, no early first bid), ablations in `bot/params/exp-131/`.

## TL;DR

- **What it fixes.** On a map with one store worth several times any other (trial map m3: one store alone on a
  1,040-people zone), main spice wins that store in 26.6 % of games over the 8 finals mixes, 14 % in the diverse
  room and **0 of 32 in the trial-field imitation (#132)**. The store's owner scores ~6M, everyone else 0.3-0.8M.
- **The rule** (zone populations only, no rival names): rho = spice's profit/tick from the best unsold store /
  the next best. From rho 1.25 to 4, a graded ramp: that store's share of the cash rises 0.50 -> 0.95, cash is kept for
  it, the last slot is kept for it (rho >= 3, never with no store), its bid is the cap, and, on strong dominance
  only (rho >= 3, review #425), the first bid on it fires 700 ms early while no RTT is known.
- **m3:** capture 26.6 % -> 100 % (8 mixes), 14 % -> ~70 % (diverse), 0 -> 32 of 32 (trial field). Score
  **+243 % ± 18** (8 mixes), **+731..+1036 %** in the trial-field rooms, at both 70,400 and 79,200 for the benchmark's
  top bid. In that room the ladder seats already pay 79,200 for the super-store; spice wins it at 89.6-94k.
- **Elsewhere: no measured loss, some gains** (default, ramp from 1.25; section 3.6). finals40 / trial over 3
  seeds +0.5 / +0.3 / -0.0 and +0.6 / +0.2 / +0.0 (each CI ± 0.3-0.4), trial-field rooms on their own maps +0.1..+0.8
  (noise), **trialfield-g3-bench +3.7 % ± 2.2 and +4.1 % ± 2.3** (two seeds; win 60 -> 71 %), g2-bench +1.1 / +0.7,
  topology +2.6 % ± 1.5, map hidden +3.4 % (finals40) / +6.4 % (trial). The ramp from rho 2 (`c131-dom-lead`) is
  an exact no-op off m3 (+0.00 % in every cell). T=200, jitter 150 / skew 100 and the hidden map keep the m3 gain
  (+164..+221 %).
- **No DNQ added** in ~21,000 games: 0 / 0 in every cell, except 1 / 1 (the same game, main and rule) in the
  hidden-map diverse room on trial-edge. Crowded scan (640 games) 0 / 0. Trial-edge scan: 5 of 640 games end
  with one store (main 0).
- **Decision: on by default, ramp from rho 1.25** (commit `6b2a232`). `c131-dom-lead.json` (ramp from 2) is the
  fallback if the integration gauntlet (#139) finds a loss from the wider ramp. The check run is not submitted.
- It does **not** address the t40 top store that the benchmark wins at 70,400 (#132's finding): that store is not
  dominant (rho 1.02 / 1.23). Bidding over 70.4k there is store-1 cap policy (#135's `topLiftFrac`). Where the
  bench seat is ours (no 70.4k bidder), the wider ramp is what wins the +4 % in g3-bench.

## 1. The problem, re-measured

`league --suite trial-m3`, strong mix, 16 games, seed 128000, `--bid-log` (card #128's setup) gives exactly card
#128's table: spice captured the super-store (Fennec Outfitter VI, alone on the 1,040-people zone; every other store
reaches at most 70 people) in 5 of 16 games:

| spice owned before the round | games | won it | spice's highest bid | sold for |
|---|---|---|---|---|
| 0 stores | 6 | 1 | 39,447-47,158 | 41,833-53,887 |
| 1 store | 4 | 4 | 85,634-92,191 | the same |
| 2 stores (both slots full) | 6 | 0 | no bid possible | 50,170-86,501 |

Its owner scores ~6M, everyone else 0.3-0.8M. Over the 8 fixed finals mixes (512 m3 games, seed 131000) main
captured it in 26.6 % of games, in the diverse room in 14.1 %.

There were three causes, not two. The third is the main one in the early rounds:
1. **Store-1 cap.** With no store yet, `v2Worth`'s first-store budget (`FirstStoreBudgetFrac` 0.50 of the cash for two
   stores) stops spice at ~47k.
2. **Slots full.** In 6 of 16 games both slots held 20-70-people stores when the super-store came up. Guard rule 2
   (discipline) does not veto them: on m3, 40 stores for 40 slots, `later = S-1-F < 0`, so waiting is never "safe".
3. **The sealed-bid optimizer shades the bid.** Early in the sale `v2Amount` predicts the rivals' bids from the
   room's price per customer, which it learned on 200-coin crumbs. For a 1,090-customer store it expects bids of
   ~5k. So even under a higher cap it sent 39-40k (games 12 and 14) and lost to 42-49k bids placed 60-120 ms later.

## 2. The rule

**Dominance** of the best unsold store (not ours, not closed): `rho = v2Pi(best) / v2Pi(next best)`. `v2Pi` is
spice's own expected profit per tick from a store: marginal customers (overlap with our stores, expected rivals per
zone), shelf-capped, x `ValueRealization`. Only the best unsold store can have `rho > 1`. The rule reads the
stores' zones and populations, nothing about the rivals. The ramp `t(rho)` is 0 at `rho <= domRatioLo` (1.25), 1 at
`rho >= domRatioHi` (4), linear between: a graded lift, not a cliff. At rho 1.5 the share is 0.54 and the bid
floor 9 % of the way to the cap; at rho 2, 0.62 and 27 %.

| param (proposal) | where | what |
|---|---|---|
| `domLiftMax` 0.95 | `v2Worth`, 2+ free slots | the dominant store's share of the cash for the free slots rises from `firstStoreBudgetFrac` (0.50) to 0.95 with `t`. While it is unsold, any other store may take at most `1 - share` (cash kept for it, also where main has no slot cap) |
| `domKeepRatio` 3 | candidate loop, beside guard rule 2 | holding >= 1 store with one free slot left: no bid on another store while an unsold store with `rho >= 3` is still to come. Never with no store owned |
| `domFullBid` true | decisive bid, after `v2Amount` / `sealFloor` | on the dominant store, bid at least `base + t x (cap - base)`: at `t = 1`, the cap |
| `domFirstLeadMs` 700, `domLeadRatio` 3 | snipe time | on the dominant store with rho >= 3 (review #425; the m3 super-store is at rho 18), while no bid round trip has been measured yet, fire at least 700 ms before the deadline |
| `domRatioLo` 1.25, `domRatioHi` 4 | everywhere above | the ramp. Sections 3.1-3.5 measure it from 2 (`c131-dom-lead`), section 3.6 from 1.25 (the default) |

With every switch at 0/false the auction is main's, bit for bit (`TestDomNoOpBalanced`, and every normal-map cell
below is +0.00 %).

**DNQ safety.** A lifted bid on the dominant store costs nothing unless it wins a store. The slot keeping only acts
with a store owned. The reserve (smaller store-1 caps while the dominant store is to come) is the only part that
lowers a no-store bid. There, `bidCap`'s endgame floor (DNQSafetyRounds+2 rounds before the end) and the desperate
path override it unchanged. Measured: no DNQ added in any cell or in the crowded scan (section 3.5).

**Working capital.** Winning at 89.6-94k leaves ~6-10k cash. The super-store owner then had 1-3 stockout ticks at
the start and scored 5.6-6.2M, against 5.95-6.2M for rivals that paid ~50k. The bootstrap from low cash works
(the trial winner opened with 14k).

## 3. Results

Sections 3.1-3.5: every number is a paired total-score difference of `spice@params/c131-dom-lead.json` (the ramp
from rho 2) against main (the rule off). Section 3.6: the default (ramp from 1.25) against the rule off, same seeds, mean ± 95 % CI, in % of main's mean score. DNQ = games with no store, main / rule. 128
games per mix and cell, so the 8 mixes pool to n = 1,024. Runs: `lab show 131`, harness `arena/trial/baseline.py`.

### 3.1 The 8 finals mixes and the diverse room (T = 500, map visible)

| suite (seed) | 8 mixes pooled | diverse room | DNQ | per map |
|---|---|---|---|---|
| finals40 (131000) | +0.00 % ± 0.00 | -0.0 ± 0.0 | 0 / 0 | |
| likely (131000) | -0.00 % ± 0.00 | +0.0 ± 0.0 | 0 / 0 | |
| triallike (131000) | +0.00 % ± 0.00 | +0.0 ± 0.0 | 0 / 0 | |
| trial (131000) | +0.22 % ± 0.28 | +0.6 ± 1.1 | 0 / 0 | t40a +0.00 ± 0.01, t40c +0.40 ± 0.52 |
| **trial-edge (131000)** | **+204.1 % ± 18.9** | **+222 ± 60** (win 13 -> 47 %) | 0 / 0 | **m3 +243.3 ± 17.8**, m2 +0.16 ± 0.36 |
| topology (131000) | +1.59 % ± 1.23 | +2.7 ± 5.3 | 0 / 0 | |
| finals40 (131900, fresh) | -0.01 % ± 0.02 | +0.2 ± 0.3 | 0 / 0 | |
| trial (131900, fresh) | -0.00 % ± 0.00 | +0.0 ± 0.0 | 0 / 0 | |
| triallike (131900, fresh) | +0.00 % ± 0.00 | +0.0 ± 0.0 | 0 / 0 | |

### 3.2 Robustness: T = 200, network noise, map hidden

| cell | trial | finals40 | trial-edge | m3 | m2 | DNQ |
|---|---|---|---|---|---|---|
| T = 200 (131000) | +0.19 ± 0.25 | +0.00 ± 0.00 | +179.1 ± 16.0 | +220.8 ± 15.6 | -0.07 ± 0.27 | 0 / 0 |
| `--jitter 150 --clock-skew 100` (131100) | +0.03 ± 0.05 | | +183.0 ± 16.4 (diverse +202 ± 60) | +214.3 ± 14.2 | +0.04 ± 0.33 | 0 / 0 |
| `--map-visible=false` (131200) | +0.69 ± 0.54 | +0.95 ± 0.52 | +122.6 ± 16.2 (diverse +97 ± 49) | +163.8 ± 20.4 | +2.1 ± 2.7 | 0 / 0 (diverse 1 / 1) |

### 3.3 The trial field (#132's imitation of the real trial-server houses)

`baseline.py --mix trialfield-<room> --suite room|trial-edge`: 19 imitation houses, the trial game's settings. The
benchmark seat (`trial-ph-bench`) bids `Alpha x (100,000 - 12,000)` on the top store: 70,400 as measured, or 79,200
with `league --room-params trial-ph-bench=params/zoo/bench79.json` (Fable's sensitivity case). Seed 131300.

| room (our seat) | maps | bench 70,400 | bench 79,200 | DNQ |
|---|---|---|---|---|
| trialfield-g2 (apex seat) | t40a | +0.00 % ± 0.00 | +0.00 % ± 0.00 | 0 / 0 |
| trialfield-g3 (apex seat) | t40c | -0.04 % ± 0.07 | -0.03 % ± 0.07 | 0 / 0 |
| trialfield-sunday | trial, finals40, triallike | -0.00 % ± 0.01 | +0.00 % ± 0.00 | 0 / 0 |
| trialfield-g2 | **m3** (m2) | **+864 % ± 30** (+0.65 ± 1.7) | **+1036 % ± 8** (+0.53 ± 0.8) | 0 / 0 |
| trialfield-g3 | **m3** (m2) | **+876 % ± 28** (+1.6 ± 3.0) | **+888 % ± 28** (+2.9 ± 2.8) | 0 / 0 |
| trialfield-sunday | **m3** (m2) | **+731 % ± 23** (+0.00) | **+732 % ± 23** (+0.00) | 0 / 0 |
| trialfield-g2-bench (our seat = the benchmark's, so no 70.4k bidder) | t40a | +0.02 % ± 0.04 | (no bench) | 0 / 0 |
| trialfield-g3-bench (same) | t40c | -0.04 % ± 0.08 | (no bench) | 0 / 0 |
| trialfield-g2-bench | **m3** (m2) | **+293 % ± 33** (+0.94 ± 1.5) | | 0 / 0 |
| trialfield-g3-bench | **m3** (m2) | **+621 % ± 39** (+1.9 ± 3.5) | | 0 / 0 |

Win rate on m3 in those rooms goes from 0-1.6 % to 100 %. Who takes the super-store (trialfield-g3, m3, 32 games
each, local `league --out`):

| bench bid | main: super-store won | its buyers, main | price | rule: won | price |
|---|---|---|---|---|---|
| 70,400 | 0 / 32 | ph-ladder43 23, ph-ladder 6, bench 2, diana 1 | median 79,200 | 32 / 32 | 89,600 |
| 79,200 | 0 / 32 | ph-ladder43 16, bench 15, ph-ladder 1 | median 79,200 (70,400-79,200) | 32 / 32 | 89,600-94,303 |

The ladder seats (`Alpha` 0.9) already pay 79,200 for it. So the 79.2k case is the room as measured, and the
rule wins it with 10-15k to spare. It would lose to a room that bids over ~90-94k for one store (the spice clones of
the diverse room do, at 92.9-94.3k). No real trial house was seen above 83,574.

### 3.4 What each part is worth (m3, 8 mixes, 512 games, seed 131000)

| variant | m3 score | super-store captured |
|---|---|---|
| main | | 26.6 % |
| `domFullBid` alone | +8.8 % ± 4.3 | 29.9 % |
| lift alone (`domLiftMax` 0.95) | +54 % ± 12 | 46 % |
| keep alone (`domKeepRatio` 3) | +147 % ± 18 | 68.6 % |
| lift + keep | +218 % ± 18 | 92.2 % |
| lift capped at 0.80 + keep + full bid (`exp-131/max80.json`) | +211 % | 92.2 % |
| all (`c131-dom.json`) | +243 % ± 18 | 100 % |
| all + first bid 700 ms early (`c131-dom-lead.json`) | +243 % ± 18 | 100 % (diverse room: +222 % vs +195 %) |

The slot keeping is the largest part, as Fable's note #392 predicted (both slots full in 44-65 % of games). The
early first bid matters only where seats have 150-300 ms one-way latency (the diverse room): there, spice's first
bid on the super-store, sent with no RTT measured yet, arrived after the deadline (ROUND_EXPIRED).

### 3.5 DNQ scans (`team/reports/97/dnq_scan.py`, 5 gauntlet rooms x 128 games, T = 500, seed 131500)

| suite | DNQ main / rule | games with one store, main / rule |
|---|---|---|
| crowded | 0 / 0 | 635 / 636 of 640 (the suite is built for one store) |
| trial-edge | 0 / 0 | 0 / 5 of 640 |

The 5 one-store games on trial-edge are the cost of keeping the last slot: on m3 the super-store comes up and is
won, or comes up late with little left on sale. The scan prints counts only, so this was not checked game by game.
The trial-edge score cells (n = 1,024 per seed) include such games and are +204 %.

### 3.6 The default: the ramp from rho 1.25 (`c131-dom-gl.json`) against the rule off

On m3 it is the same rule as the ramp from 2 (rho there is ~10). Off m3 it also lifts stores of rho 1.25-4 a little.
`c131-dom-g` = the same without the early first bid (identical off the diverse room).

| cell | seed | default vs off | DNQ |
|---|---|---|---|
| finals40, 8 mixes | 131000 / 131900 / 131950 | +0.54 ± 0.40 / +0.32 ± 0.34 / -0.03 ± 0.35 | 0 / 0 |
| trial, 8 mixes | 131000 / 131900 / 131950 | +0.63 ± 0.40 / +0.17 ± 0.27 / +0.04 ± 0.27 | 0 / 0 |
| triallike, likely, 8 mixes | 131000 / 131900 | +0.05 ± 0.09, +0.08 ± 0.09 / +0.36 ± 0.28 | 0 / 0 |
| topology, 8 mixes | 131950 | **+2.59 ± 1.50** (the ramp from 2: +1.59 ± 1.23, seed 131000) | 0 / 0 |
| T = 200: finals40, trial | 131000 | +0.50 ± 0.38, +0.70 ± 0.37 | 0 / 0 |
| map hidden: finals40, trial | 131200 | **+3.35 ± 1.02, +6.40 ± 1.17** (the ramp from 2: +0.95, +0.69) | 0 / 0 |
| trialfield-g2 / -g3 / -sunday (bench present), own maps | 131300 / 131350 | +0.31 ± 0.83, +0.27 ± 0.80, +0.81 ± 1.04 / +0.60 ± 0.74, +0.31 ± 1.21, +0.06 ± 0.45 | 0 / 0 |
| **trialfield-g3-bench** (our seat = the benchmark's), t40c | 131300 / 131350 | **+3.72 ± 2.24 / +4.05 ± 2.33** (win 64 -> 72 %, 60 -> 71 %) | 0 / 0 |
| trialfield-g2-bench, t40a | 131300 / 131350 | +1.07 ± 0.81 / +0.73 ± 0.87 | 0 / 0 |
| trial-edge, every room and seed | | as the ramp from 2 (m3 +293..+1036 %, m2 -0.3..+6 %) | 0 / 0 |
| DNQ scans crowded / trial-edge | 131500 | DNQ 0 / 0; one-store games 636 / 5 of 640 (the ramp from 2: 636 / 5) | |

No cell is significantly negative (the worst mix-level number, covaliu -1.0 ± 1.0 on seed 131950, is +0.3..+2.5
on the other seeds). The gain over the ramp from 2 comes where no rival takes the best store at a fixed high price:
the trial room with our seat in place of the 70.4k benchmark, topologies with hubs, and the hidden map.

## 4. What was rejected, and why

- **A flat store-1 lift** (`firstStoreBudgetFrac` 0.70+ everywhere): Fable measured finals40 -1.3..-5.6 % (#392),
  and #129's counterplays measured -93 customers in G2 for 0.75. The lift here is keyed on rho, and rho is ~1 on
  every normal map.
- **A cliff** (one threshold): a store at rho 2.5 would get all or nothing. The ramp from 2 to 4 grades the share
  and the bid floor. The keep rule is binary, but only from rho 3 and only with a store already held.
- **Lift capped at 0.80**: -32 points on m3 against 0.95 (+211 % vs +243 %), the same capture with keep. Cheaper
  wins would leave more cash, but 80 % loses the auction to the 79.2k ladders of the trial field.
- **Fable's R2** (0.65 of the cash for the best store, 0 stores held): it fixes only the no-store case. Keep alone
  is worth 3x more, and 0.65 x 100k is below the 79.2k the trial field pays.
- **`c131-dom-x`** (rho 4..8, keep at 6): identical to the ramp from 2 on every cell measured (m3 rho is ~10+),
  and it gives up the gains of section 3.6.
- **The ramp from 2 (`c131-dom-lead`) as the default**: an exact no-op off m3, the safest choice, and the first
  candidate. Section 3.6 found the ramp from 1.25 better where it matters (g3-bench +4 % on two seeds, topology,
  map hidden) and never worse, so it became the default. `c131-dom-lead` stays as the fallback.
- **Bidding the t40 top store over 70,400** (#132: the benchmark takes it in 97-99 % of games): not dominance,
  rho0 is 1.02 on t40a and 1.23 on t40c. #129 found the lift pays only against a standing bid. It belongs to the
  store-1 cap policy (#135's `topLiftFrac` 0.75), and this rule leaves it alone (the trial-field cells above are
  0.00 %).

## 5. Caveats and follow-ups

- The m3 evidence is one map. The rule only needs a store whose zone nobody else serves. The topology suite
  (hubs, skewed populations, dead stores) reaches rho 5-10 late in the sale and gains +1.6 % ± 1.2 there, so it
  generalizes without harm, but no second real map like m3 has been seen.
- Low cash after winning: 6-10k left at 89.6-94k. The owner then has 1-3 stockout ticks at the start, and still
  scores 5.6-6.2M. Measured with 100k starting cash only. With less cash the share scales, and #125's
  `SlotEndRounds` (3+ stores) switches the rule off (`!slotEnd`).
- **Interaction with #135** (slot 2 never empty, cheap partner, `topLiftFrac` 0.75): both change `v2Worth`'s
  store-1 budget. Whichever merges second must re-run the trial-edge and trialfield cells.
- Card #141 (hidden map): the default already contains dom-g's hidden-map gain (+3.4 % / +6.4 %). #141 remains
  to find why the hidden map needs it and whether a map-hidden rule gains more.

## 6. Commands

```
# 8 mixes + diverse (suite in trial, finals40, triallike, likely, trial-edge, topology; T via --ticks)
lab submit 131 --run league --cmd "python3 arena/trial/baseline.py --mix {mix} --suite {suite} --us {us} --games 128 --seed {seed}" \
  --grid mix=mixed,strong,shark,covaliu,adversarial,gta67,rusher,ra7van,diverse --grid suite=trial-edge \
  --grid us=spice@params/c131-off.json,spice --grid seed=131000
# trial field (rooms: trialfield-g2, -g3, -sunday, -g2-bench, -g3-bench; suite room = the room's maps)
lab submit 131 --run league --cmd "python3 arena/trial/baseline.py --mix {mix} --suite {suite} --us {us} --games 128 --seed {seed} \
  --extra=--room-params=trial-ph-bench=params/zoo/bench{bench}.json" --grid mix=trialfield-g3 --grid suite=room,trial-edge \
  --grid bench=70,79 --grid us=spice@params/c131-off.json,spice --grid seed=131300
# DNQ
lab submit 131 --run league --cmd "python3 team/reports/97/dnq_scan.py --suite crowded --us {us} --seed 131500" --grid us=spice@bot/params/c131-off.json,spice
```

Since `6b2a232`, `spice` (default) is the rule with the ramp from 1.25 and `c131-off.json` is main before it. The
runs of sections 3.1-3.5 used the pre-flip commits (`spice` = off). Section 3.6 used `c131-off.json` vs
`c131-dom-gl.json` (seeds 131950, 131350) and `spice` vs `c131-dom-g.json` (the others, pre-flip).

## 7. Review #425 and the independent review (neon), after the #139 gauntlet

The #139 gauntlet measured the default (`c131-dom-gl`) at +8.84 % [6.7, 11.0], no room significantly negative.
Review #425 asked to gate the early first bid. Commit `2ae37a3`:

- **Gate:** `domFirstLeadMs` fires only at rho >= `domLeadRatio` (new param, default 3 = `domKeepRatio`). The m3
  super-store's rho is 18.05 in every game (it is the best store from round 1, sold in round 3-37 of 40), so any gate
  up to 18 keeps its capture. Below 3 the early bid never changed a game: the ramp from 2 with and without it was
  identical off m3. `c131-dom-lead.json` pins 2. Unit test `TestDomLeadRatio`: rho 1.50 and 2.50 keep main's snipe
  time, rho 3.17 fires 700 ms early, and a measured RTT always gives main's time.
- **Tests back to main's.** `TestAuctionWaitsThenBidsLateWithinCap` (its store has rho 2.00) is main's again,
  unchanged. `TestWhaleFlagAtRoundOpen`: its store 1 really is dominant (1,000 people alone, rho 4.2), so the test
  says so and expects the 700 ms lead instead of turning the rule off.
- **Local paired check** (64 games per cell, seed 131400, the gated default against `0bc8b4d` and against the
  ungated lead): trialfield-g3-bench +0.04 % ± 0.06 (62 of 64 games identical), diverse room finals40 +0.04 ± 0.38,
  diverse room m3 identical in 64 of 64 games (the lead fires in the same 30). DNQ 0.

Neon's four claims, checked:

- **(a) Gate at rho 3:** adopted. Evidence above (m3 rho 18).
- **(b) The slot-2 reserve caps the lift** (`v2Worth`: `avail = free - wc x (holding+1) - reserve - (k-1) x wc`; the
  lifted slot cap only lowers `avail`): **the mechanism is real, and intended.** `reserve` is the predicted price of
  the cheapest store for slot 2. The lift removes main's 50 % store-1 cap, not the guarantee of a second store. On
  m3 the reserve is crumbs and spice pays 89.6-94.3k. Where slot 2 costs ~30k, the lift stops near 57k. Lifting
  past it would trade a second store for the first: a new, unmeasured rule, not in this card.
- **(c) `domKeep` keeps a slot without checking that we can win the dominant store:** the check is indeed absent,
  but **the failure it predicts was not found.** The 5 one-store games of the trial-edge scan (640 games, replayed
  locally with `--out`) are all m3 games where spice **won** the super-store at 89,600 (rounds 3-30) and scored
  5.84-5.86M. The single store comes from the ~10k left after the win; `domKeep` did not act in 3 of the 5. In the
  forced-loss games below, spice kept 2 stores in 64 of 64.
- **(d) Losing the dominant store late leaves us empty-handed:** **refuted.** Forced loss: trialfield-g3 on m3 with
  the benchmark bidding its whole 100,000 on the super-store (`--room-params trial-ph-bench=bench100.json`,
  `{"Alpha": 1.0, "Reserve": 0}`), 64 games: the benchmark takes it in 57. Spice: DNQ 0, 2 stores in 64 of 64, also
  in the 13 games where the super-store is sold in round 34-37 of 40. Rule off in the same games: 2 stores in 64,
  mean score 0.54M against 1.10M with the rule.
