# vanilla-gemini-v2

Second-generation autonomous Spice Rush strategy iterating on `vanilla-gemini` (v1), designed strictly from the public competition documentation, game-server engine source (`spicerush/game-server`), and `bot/internal/core` contract.

## What Changed from v1 -> v2 (and Why)

### 1. Supply Engine & Refund-Formula Optimization
- **`EndTick - 1` active cancellation + `EndTick - 2` overlap renewal**: `ContractRefundCalculator` computes `remainingTicks = duration - (tick - startTick)`, which credits queued activation ticks toward the refund. Cancelling an active contract at `EndTick - 1` yields `(1 - pen) * (1 + wait) * P * Q` (i.e. `1.6 * P * Q` at default 20% penalty and 1-tick wait) instead of letting it expire at `EndTick` for 1 final delivery and `0` refund. By signing the replacement contract at `EndTick - 2` whenever affordable drill capacity is free, we achieve zero delivery gap and cut effective unit cost from `d/(d-1)` down to `(d - 1.6)/(d - 2)` (e.g. `1.133x` vs `1.25x` at `d = 5`; `1.014x` vs `1.034x` at `d = 30`). Under supply saturation, early cancel automatically holds active capacity so we never surrender scarce drill slots to rivals.
- **End-of-game `dur = rem + 1` & inventory drawdown**: Instead of clamping `dur` to `remainingTicks` (which expires at tick `T` with `0` refund), signing `dur = min(maxDur, rem + 1)` keeps contracts alive through tick `T` so `ScoringService` credits the `1.6 * P * Q` refund (`-0.6 * P * Q` net cost savings per unit). In the final ticks, shelf buffer is drawn down so unsold inventory (scored at `c_min < effCost`) is minimized, and `EndTick == T` active contracts are cancelled at `T - 1` whenever the cash refund exceeds final-tick sell/inventory value.
- **Zero-cost tick-0 `MaxContractDur` probe**: When `PlayingTicks` and `MaxContractDur` are hidden (`-hide-ticks` or unknown `maxContractDurationFraction`), v1 stayed stuck at `dur = 5` all game. v2 sends one zero-cost `Sign(qty=1, dur=99999)` probe at tick 0; `ContractService` rejects it with `DURATION_LIMIT` before debiting cash or contract budget, letting v2 learn the exact cap and sign optimal contracts on tick 0 itself.
- **Working-capital ramp-up duration**: When post-auction cash cannot cover full demand across all stores at `maxDur` (common in 300-tick+ games where `maxDur = 30`), v2 shortens initial duration (`dur >= 3`) so every owned store gets 100% supply on tick 2 and compounds sales cash into full `maxDur` renewals, instead of starving store #2.
- **Contested drill priority, tranche splitting & penalty calibration**: Estimates the market-clearing supplier price from map population and bids ahead of `+0/+1` rivals on cheap contested drills while bidding `+0` on uncontested drills; splits large orders into tranches (`<= 75`) so partial capacity activates under contention; adapts per-supplier premiums if contracts queue; and calibrates `contractCancelPenaltyPercent` online from isolated cancel balance deltas.

### 2. Auction Strategy & Game-Theoretic Sniping
- **Selective patience & multi-zone super-store hunting**: v1 bought the first two stores that opened, filling its `maxStores` cap with mediocre single-zone stores before 2-zone super-stores opened. v2 normalizes each store's expected customer count against the map's expected owned-store mean (accounting for already-owned stores, closed unsold stores, and expected `buyProb` on surplus maps), skips weak stores early, and reserves budget for high-surplus multi-zone stores.
- **Zone diversification vs. monopoly completion**: Because rating-share `r / (r + R_others)` is strictly concave in `r`, owning two stores in the same contested zone cannibalizes rating gains. v2 discounts overlapping contested zones so slot #2 diversifies into fresh zones, while giving a bonus if a store completes a 100% zone monopoly.
- **RTT-adaptive unanswerable late sniping**: v1's 1200 ms snipe window and `+50` step allowed rivals to react after the 250 ms poll and outbid it. v2 measures its own one-way latency from `Action -> WhyResults` RTT (`estOneWayMs`) and fires at `EndsAt - (estOneWayMs + safetyMarginMs)` (auto-widening margin on `ROUND_EXPIRED`), landing just before close — too late for a poll + rival round-trip. In `ZONE_PARALLEL`, it staggers multi-slot bids by `bidCooldownMs`.
- **Surplus-map & whale discipline + adaptive late-sniper defense**: On surplus maps (`rivalOpenSlots < remainingStores`) or early-round whale bids (e.g. `ref`'s 30% round-1 bid), v2 lets whales overpay rather than burning budget on round 1. If competing late snipers are detected (`BID_TOO_LOW` or outbid on closed rounds), v2 widens anti-DNQ urgency using `zeroStoreRivals`, scales jumps with deterministic seed jitter, and enables 2-stage sniping on super/desperate rounds. Always caps bids at `maxRivalCash + 1`.

### 3. Exact Discrete Pricing, Rating-NPV & Online Calibration
- **Exact integer optimization**: Instead of fixed heuristic blends, v2 evaluates every integer price `p` in `[minCost .. ceil(R)]`, maximizing `immediateProfit(p) + V_rating * (ownRatingGain + rivalDrainEquiv) - overflowLoss(p)`.
  - **Rating-NPV & predatory rival rating drain**: Computes the exact marginal NPV of `+1.0` rating over remaining ticks, including the volume-weighted average-price effect that pushes rival ratings down in contested zones, then harvests high margins once pinned at `maxRating = 5.0` (where `+0.004` fulfillment reward lets a store price up to ~8% above zone average without dropping below 5.0) and uses `minCost` (not `effCost`) as marginal cost on the final selling tick.
- **Online `(demandPerCustomer, demandElasticityK)` & zone-price calibration**: Fits `(d, k)` from exact non-stockout sales via fast 2D search (with an early 1-time 4-credit price probe so two distinct prices are observed immediately), clamps `R <= p` immediately on zero-sale ticks, nudges `(d, k)` up on confirmed stockout rating drops, and infers zone average prices from rating deltas even when `publicStoreVisibility` is false.

## Benchmark Results (`vanilla-gemini-v2` vs `vanilla-gemini` v1)

All runs executed in `bot/` via `go run ./cmd/league` with `-seed 1` (paired seeds):

| Regime | Lineup | Games | v2 Score | v2 Rank | v2 Win% | v2 DNQ% | v2 `vs_best` | v1 Score (in room) |
|---|---|---:|---:|---:|---:|---:|---:|---:|
| Short (50t) | `v2:1, v1:10, ref:9` | 50 | **263,886** | **1.02** | **98.0%** | 0.0% | **1.33** | 120,032 |
| Long (300t) | `v2:1, v1:10, ref:9` | 50 | **1,466,203** | **1.04** | **96.0%** | 0.0% | **1.57** | 564,809 |
| `ZONE_PARALLEL` (50t) | `v2:1, v1:10, ref:9` | 50 | **353,596** | **1.00** | **100.0%** | 0.0% | **1.97** | 124,894 |
| `ZONE_PARALLEL` (300t) | `v2:1, v1:10, ref:9` | 50 | **1,726,334** | **1.00** | **100.0%** | 0.0% | **2.29** | 558,106 |
| `-hide-ticks` (300t) | `v2:1, v1:10, ref:9` | 50 | **1,707,431** | **1.00** | **100.0%** | 0.0% | **3.63** | 230,790 |
| `-scenarios` (random maps/cfg) | `v2:1, v1:10, ref:9` | 50 | **4,836,810** | **1.48** | **76.0%** | 0.0% | **1.95** | 1,853,131 |
| Head-to-head 1v19 (50t) | `v2:1, v1:19` | 50 | **245,873** | **1.00** | **100.0%** | 0.0% | **1.30** | 110,917 |
| Head-to-head 1v19 (300t) | `v2:1, v1:19` | 50 | **1,299,189** | **1.04** | **96.0%** | 0.0% | **1.52** | 358,087 |
| Head-to-head 10v10 (50t) | `v2:10, v1:10` | 50 | **151,679** | **6.10** | **100%\*** | 0.0% | **0.73** | 106,494 (73.4% DNQ) |
| Head-to-head 10v10 (300t) | `v2:10, v1:10` | 50 | **671,786** | **5.96** | **100%\*** | 5.2% | **0.68** | 189,927 (73.4% DNQ) |
| Shifted low `k=1.9` (200t) | `v2:1, v1:10, ref:9` | 25 | **476,855** | **1.00** | **100.0%** | 0.0% | **2.90** | 93,205 |
| Shifted `d=2.2, k=4.2` (200t) | `v2:1, v1:10, ref:9` | 25 | **2,002,147** | **1.00** | **100.0%** | 0.0% | **2.45** | 389,780 |

*\*In 10v10 rooms, 10% per copy × 10 copies = a `vanilla-gemini-v2` house won 100% of games (0% won by v1).*

### Ablation: Early `EndTick - 1` Cancel + Overlap Renewal (`enableEarlyCancel: true` vs `false`)
- **50t**: `252,495` (94% win) vs `225,259` (74% win) -> **+27,236 (+12.1%)**
- **300t**: `1,443,156` (94% win) vs `1,352,682` (86% win) -> **+90,474 (+6.7%)**
- **`-scenarios`**: `4,926,952` (`vs_best 1.89`) vs `4,830,603` (`vs_best 1.79`) -> **+96,349 (+2.0%)**
