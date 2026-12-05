# vanilla-gemini-v3

Third-generation autonomous Spice Rush strategy iterating on `vanilla-gemini-v2`, built strictly from public game documentation (`spicerush/docs/GAME_MANUAL.md`), engine semantics (`spicerush/game-server`), and the `bot/internal/core` contract.

## 1. Root-Cause Diagnosis of `vanilla-gemini-v2`

Running telemetry diagnostics (`--out` JSONL + `--trace`) on `vanilla-gemini-v2` across `Default`, `finals40`, `--preset arena`, `10v10` / `20x` self-play, shifted `contractCancelPenaltyPercent`, and shifted `demandElasticityK` uncovered five structural leaks:

1. **Auction DNQ & Unsold-Store Cascade (`21%` DNQ in 2s `arena`, `21–32%` in `finals40 10v10/20x`, `45%` in `Default 20x`)**:
   - In 2-second `arena` rounds, v2 disabled 2-stage sniping (`RoundSeconds >= 4`) and dropped `snipeLead` to `80 ms`, causing simultaneous snipers to collide on `BID_TOO_LOW` with no time to re-bid.
   - On `finals40` (`--map-visible`), aggressive selective patience caused all v2 houses to skip ~14 stores into `NO_BIDS`, shrinking 40 stores to ~26 sold stores for 40 team slots.
   - In sniper-contested super-store rounds (`HighBid == 0`), v2's timid sealed-bid jumps (`room/18` to `room/6`) lost 2-zone super-stores (`~200–320` customers) by narrow margins.
2. **T=50 `1.30x` Supply Waste (`EndTick - 2` Overlap Collision)**:
   - At `T=50` (`maxDur = 5`), v2 renewed contracts at `EndTick - 2`, while its own active contract (and rivals' contracts) still occupied the cheapest drills. Renewals either shifted to `+4` credit drills or queued for `w = 2` ticks (`2` deliveries for `2.6` net paid ticks = `1.30x` cost instead of `1.133x`), leaking `28k–75k` credits in 50-tick games.
3. **Tick-0 All-In Cash Trap & High-Penalty Bankruptcy (`pen = 50% / 100%`)**:
   - Without knowing `contractCancelPenaltyPercent` on Tick 0, v2 committed up to 96% of post-auction cash into long `dur = 20` contracts on contested cheap drills. When a Tick-0 contract queued behind rivals, v2 had no liquid cash for 19 ticks and then lost 100% at `pen = 100%` (`score = 31`, `175` zero-demand ticks).
   - Furthermore, v2 only calibrated `estCancelPenPct` on an isolated single-cancel `WhyResults` with no concurrent `Sign` actions.
4. **High-`k` (`k = 4.0`) Rating Death Spiral & Stockout Lock-In**:
   - Whenever `availNext == 0` (Tick 1 or any delivery gap), v2 priced at `ceil(3.0 * avgCost)` (`~63`). When true `k = 4.0` (`res = 84`), customers still had positive willing demand on an empty shelf, inflicting `-0.04` rating loss every tick.
   - On subsequent selling ticks, v2's `fitDemandParams` ignored stocked-out ticks, leaving stores trapped in repeated stockouts (up to 123 stockout ticks on a single store, crashing rating to `0.59`).
5. **Hidden-`T` Endgame & Multi-Zone Pricing Approximations**:
   - Under `--hide-ticks` / `--preset finals`, v2 forced `est >= tick + 15` even before `maxDur * 10`, preventing endgame margin harvesting and shelf drawdown on ticks `35..49` of 50-tick games.
   - Multi-zone pricing lumped all served zones into a single average and hardcoded `* 2.5` for rival rating share rather than computing per-zone volume-weighted averages and exact rival rating sums.

## 2. What Changed in `vanilla-gemini-v3`

### A. Auction Engine (`auction.go`)
- **Whale-Filtered Market-Clearing Sealed-Bid Sniping**: Tracks `roundLastHighBid` and `roundEarlyHighBid` (scaled by `RoundSeconds` for both 10s `finals` and 2s `arena` rounds) to detect late snipers on *every* closed round (even rounds we didn't bid on) while filtering out passive early whale blowouts (e.g. `ref`'s 30% round-1 bid). Computes median `paidPerCust` across genuine market-clearing rounds and anchors sealed-bid snipes on mega/super stores to win high-customer 2-zone stores decisively without overpaying.
- **T-Invariant Hidden-Horizon Valuation**: Uses grounded `T_auction = 75` when `PlayingTicks` is hidden, preventing auction overpays that hurt short (`T=50`) or low-elasticity (`k=2.0`) games while remaining competitive for long games (`T=200/500`).
- **Scarcity-Aware Qualification & Anti-Unsold Bargain Rule**: Preserves early patience on balanced `--map-visible` maps (`finals40`) to hunt two 2-zone super-stores, while automatically triggering `isBargain` (`HighBid == 0` cheap pickup) when `scarcity >= 1.08` or late in the auction, eliminating unsold-store cascades in `10v10` and `20x` self-play.
- **2-Stage Anti-DNQ Desperate Bidding (Works on 2s `arena` & 10s `finals`)**: Enables 2-stage bidding (`Stage 1` market-anchored claim + `Stage 2` knockout if outbid) even on 2-second rounds (`RoundSeconds >= 2`) whenever `owned == 0` approaches DNQ danger, scaling smoothly with `unopened` stores and preserving healthy working-capital reserve (`>= 16%` while `unopened >= 2`).

### B. Supply Engine (`supply.go`)
- **Simultaneous Tick-0 `MaxContractDur` + Exact `CancelPenaltyPercent` Probes**: Fires `probe-dur` (`dur = 99999`, zero cost) and `probe-pen` (`dur = 2`, `remCost >= 200` for exact integer-rounding resolution, costing only ~43 credits at 20% pen) on Tick 0, cancels `probe-pen` immediately on Result 1, and calibrates exact `estCancelPenPct` via exact balance-delta accounting `(o.Balance - lastBalanceSeen) + acceptedSignSpend` (works even when combined with concurrent `Sign` actions).
- **`EndTick - 1` Cancel + Same-Tick Freed-Slot Renewal**: When `earlyCancelWorthwhile(dur)` holds, only overlaps at `EndTick - 2` if an equally cheap or cheaper drill already has free capacity. Otherwise holds a 1-tick shelf buffer (capped by `shelf - targetDem`, tapered cleanly near known or soft `maxDur * 10` end), cancels at `EndTick - 1` (recovering `(1 - pen) * (1 + w) * P * Q` and immediately freeing capacity on the cheap drill), and signs the renewal on that exact freed cheap drill in the same `Act` call — eliminating `w = 2` double-waits and expensive drill switching.
- **Tick-0 Working-Capital Protection, Effective-Offer Drill Sorting & Low-Stock Bridge Guard**: Caps Tick-0 duration/spend (`<= 65%` cash, or `<= 50%` and `dur <= 8` when `pen >= 40%`), sorts drills by empirical effective offer (`sup.Price + supPremium`) without clamping learned `supPremium` below rival bids on tight maps, adds a chronic-overflow cancel guard (critical for shifted low `demandPerCustomer`), and triggers a single short `bridge-v3` contract only when an existing queued contract is stuck `>= 2` ticks and shelf stock is genuinely low (`< targetDem`).

### C. Pricing & Online Calibration (`pricing.go`, `world.go`)
- **Zero-Stock `1,000,000` Protection**: Whenever `availNext <= 0`, sets `Price = 1,000,000` (maximum legal price) so `willingDemand == 0` under *any* `demandElasticityK`, completely eliminating empty-shelf rating loss when `k = 4.0+`.
- **Stockout-Inverting `(estD, estK)` Calibration & Upward Probe**: Inverts negative rating deltas on unexpected stockouts to immediately push `estK` upward and fires a single upward price probe to obtain an exact non-stockout reading, locking onto true `(d, k)` by ticks 3–5 with low-bias regularization (`0.04`).
- **Per-Zone Rating-NPV & Contested-Fraction `zoneAvgPrice` Inference**: Evaluates proportional multi-zone stock splits, exact zone rival rating sums (`rRiv`), volume-weighted zone averages, and predatory rival rating drain *per zone*, and normalizes inferred `priceDelta` by `contestedFrac` on mixed monopoly/contested 2-zone stores.
- **Soft Hidden-`T` Horizon**: Tapers `remAfterNext` and shelf buffer cleanly toward `maxDur * 10` while `o.Tick < maxDur * 10`, expanding smoothly only if the game continues past `maxDur * 10`.

## 3. Paired Ablation Evidence (`--seed 1`, 48 games each, `v3@params:1, v2:10, ref:9`)

| Ablated Feature | Regime | Full `v3` | Ablated | Feature Gain | Key Telemetry Shift |
|---|---|---:|---:|---:|---|
| `enableMarketSnipe` | `finals40`, T=200 | 1,375,408 (rk 3.54) | 1,068,723 (rk 6.25) | **+306,685 (+28.7%)** | Wins 2-zone super-stores cleanly |
| `enableMarketSnipe` | Default, T=50 | 205,101 (rk 1.50) | 187,690 (rk 3.04) | **+17,411 (+9.3%)** | Rank 3.04 → 1.50 |
| `enableZeroStockMax` | Default, T=200, `k=4.0` | 1,093,734 (rk 2.04) | 1,075,537 | **+18,198 (+1.7%)** | Stockout ticks `2.0 → 0.0` |
| `enablePenProbe` | Default, T=200, `pen=100` | 698,599 (rk 1.23) | 692,291 | **+6,307 (+0.9%)** | Exact `pen=100` on Tick 0 (`c/d 1.12x → 1.10x`) |
| `enablePenProbe` | Default, T=200, `pen=50` | 636,678 (rk 1.79) | 631,603 | **+5,075 (+0.8%)** | Exact `pen=50` on Tick 0 (`c/d 1.09x → 1.08x`) |
| `enableSameTickRen` | Default, T=50 | 205,101 (rk 1.50) | 203,703 (rk 1.69) | **+1,398 (+0.7%)** | Rank 1.69 → 1.50 |
| Refined `BridgeSupply` (2-tick + low-stock) | Default, T=200, `pen=100` | 703,059 (rk 1.25) | 695,349 (rk 1.35) | **+7,710 (+1.1%)** | `zD 4.1 → 2.5` without T=500 over-bridging |

## 4. Full Benchmark Results (`--seed 1`, ticks hidden)

All runs executed via `/tmp/league` (`GOGC=800`) on the exact target scoreboard lineups, plus self-play and extra map suites:

| Regime | Lineup | Games | `v3` Score | `v3` Rank | `v3` DNQ% | `v3` Stores | `v3` `vs_best` | `v2` Score (in room) | `v2` DNQ% | Mystery `M` Target |
|---|---|---:|---:|---:|---:|---:|---:|---:|---:|---:|
| Default, T=50, `--preset finals` | `v3:1,v2:10,ref:9` | 64 | **206,663** | **1.62** | **0.0%** | 2.00 | **0.97** | 145,198 | 2.0% | 183,490 (rk 2.55) |
| Default, T=200, `--preset finals` | `v3:1,v2:10,ref:9` | 64 | **654,830** | **2.58** | **0.0%** | 2.00 | **0.88** | 484,579 | 2.0% | 527,226 (rk 5.48) |
| Default, T=500, `--preset finals` | `v3:1,v2:10,ref:9` | 48 | **1,415,476** | **3.29** | **0.0%** | 2.00 | **0.83** | 1,108,101 | 2.1% | 1,152,360 (rk 5.92) |
| Default, T=50, `--preset arena` (2s) | `v3:1,v2:10,ref:9` | 64 | **223,189** | **1.58** | **0.0%** | 2.00 | **0.94** | 153,047 | 23.3% | 193,459 (rk 3.27) |
| Default, T=200, `--preset arena` (2s) | `v3:1,v2:10,ref:9` | 48 | **777,986** | **2.48** | **0.0%** | 2.00 | **0.85** | 460,948 | 22.7% | 618,692 (rk 4.65) |
| `finals40`, T=50, `--preset finals --map-visible` | `v3:1,v2:10,ref:9` | 64 | **374,275** | **1.91** | **0.0%** | 2.00 | **0.88** | 237,408 | 0.0% | 300,207 (rk 4.00) |
| `finals40`, T=200, `--preset finals --map-visible` | `v3:1,v2:10,ref:9` | 64 | **1,352,940** | **3.58** | **0.0%** | 2.00 | **0.78** | 1,087,816 | 0.0% | 1,068,010 (rk 6.70) |
| `finals40`, T=500, `--preset finals --map-visible` | `v3:1,v2:10,ref:9` | 48 | **3,182,272** | **3.85** | **0.0%** | 2.00 | **0.74** | 2,546,083 | 0.0% | 2,528,914 (rk 6.35) |
| `finals40` 10v10 H2H, T=500, `--map-visible` | `v3:10,v2:10` | 32 | **1,798,505** | **8.11** | **0.0%** | 2.00 | **0.64** | 1,078,245 | 36.6% | 1,516,206 (rk 10.27) |
| Default 10v10 H2H, T=50, `--preset finals` | `v3:10,v2:10` | 64 | **153,146** | **6.58** | **0.6%** | 1.53 | **0.79** | 111,780 | 57.7% | 100,861 (rk 11.50, 28.1% DNQ) |
| Default, T=200, `cancelPenalty=50` | `v3:1,v2:10,ref:9` | 48 | **637,126** | **1.83** | **0.0%** | 2.00 | **0.92** | 405,582 | 2.1% | 491,868 (rk 4.19) |
| Default, T=200, `cancelPenalty=100` | `v3:1,v2:10,ref:9` | 48 | **703,059** | **1.25** | **0.0%** | 2.00 | **0.96** | 214,188 | 2.1% | 484,842 (rk 2.96) |
| Default, T=200, `k=2.0` | `v3:1,v2:10,ref:9` | 48 | **291,510** | **2.65** | **0.0%** | 2.00 | **0.89** | 230,934 | 2.1% | 253,376 (rk 4.88) |
| Default, T=200, `k=4.0` | `v3:1,v2:10,ref:9` | 48 | **1,092,258** | **1.88** | **0.0%** | 2.00 | **0.90** | 679,321 | 2.1% | 834,902 (rk 3.96) |
| `--scenarios` (random maps+settings) | `v3:1,v2:10,ref:9` | 64 | **3,576,355** | **3.39** | **0.0%** | 2.03 | **0.79** | 2,674,230 | 0.0% | 2,138,073 (rk 6.22) |

### Extra Robustness & Self-Play Suites (`--seed 1`, `--preset finals`)

| Regime | Lineup | Games | `v3` Score | `v3` Rank | `v3` DNQ% | `v3` Stores | `v3` `vs_best` | `v2` Score (in room) |
|---|---|---:|---:|---:|---:|---:|---:|---:|
| `20x v3` self-play (`finals40`, T=50, `--map-visible`) | `v3:20` | 32 | **200,614** | 10.50 | **4.7%** | 1.68 | 0.66 | — (v2 20x: 32.5% DNQ) |
| `20x v3` self-play (`finals40`, T=200, `--map-visible`) | `v3:20` | 32 | **641,263** | 10.50 | **4.7%** | 1.68 | 0.60 | — (v2 20x: 32.5% DNQ) |
| `20x v3` self-play (Default, T=50) | `v3:20` | 32 | **128,480** | 10.50 | **4.8%** | 1.20 | 0.71 | — (v2 20x: 45.5% DNQ) |
| `--suite realistic`, T=50, `--map-visible` | `v3:1,v2:10,ref:9` | 48 | **335,148** | **2.35** | **0.0%** | 2.00 | **0.88** | 220,584 |
| `--suite realistic`, T=200, `--map-visible` | `v3:1,v2:10,ref:9` | 48 | **1,271,835** | **3.48** | **0.0%** | 2.00 | **0.78** | 994,255 |
| `--suite supply,topology,shelf`, T=200, `--map-visible` | `v3:1,v2:10,ref:9` | 64 | **2,210,443** | **4.09** | **0.0%** | 2.00 | **0.75** | 1,599,277 |
| `ZONE_PARALLEL` (Default, T=200) | `v3:1,v2:10,ref:9` | 48 | **1,097,496** | **1.00** | **0.0%** | 2.00 | **1.00** | 463,859 (10.0% DNQ) |
