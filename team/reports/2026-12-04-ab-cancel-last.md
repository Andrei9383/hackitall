# A/B: `spice@../team/reports/2026-12-04-nocancel.json` (B) vs `spice` (A)

A (in `bot/`): `league --lineup=spice:1+vanilla-gemini-v2:4+vanilla-opus-v2:4+vanilla-gemini:2+vanilla-opus:2+baseline:2+sniper:1+whale:1+bargain:1+filler:1+dumper:1 --preset=finals --suite=finals40 --ticks=500 --seed 1000 --games 200 --out games.jsonl`  
B (in `bot/`): `league --lineup=spice@../team/reports/2026-12-04-nocancel.json:1+vanilla-gemini-v2:4+vanilla-opus-v2:4+vanilla-gemini:2+vanilla-opus:2+baseline:2+sniper:1+whale:1+bargain:1+filler:1+dumper:1 --preset=finals --suite=finals40 --ticks=500 --seed 1000 --games 200 --out games.jsonl`  
A = `base.jsonl`, B = `nocancel.jsonl`: 200 paired games (same seed and map; 0 of A and 0 of B unpaired). Δ = B − A, mean over games, ± 95 % interval of the paired difference. **bold** = the interval excludes 0.

| metric | A | B | Δ (B − A) | games B > A |
|---|---:|---:|---:|---:|
| score | 2,279,320 | 2,556,007 | **276,686 ± 71,698** | 69% |
| rank | 4.84 | 3.83 | **-1.01 ± 0.33** | 16% |
| win rate | 0.16 | 0.18 | 0.02 ± 0.04 | 5% |
| DNQ rate | 0.00 | 0.00 | 0.00 ± 0.00 | 0% |
| vs best | 0.70 | 0.78 | **0.08 ± 0.02** | 67% |
| field beaten % | 79.76 | 85.11 | **5.34 ± 1.76** | 44% |
| auction spend | 74,310 | 72,992 | **-1,318 ± 489** | 44% |
| overpay vs cheapest store sold with as many zones | 57,018 | 55,252 | **-1,765 ± 662** | 45% |
| store profit before its price (all stores) | 2,253,631 | 2,528,999 | **275,369 ± 71,700** | 68% |
| payback: store profit before price / price | 41.21 | 48.49 | **7.28 ± 3.31** | 75% |
| stores that lost money (incl. price) | 0.01 | 0 | -0.01 ± 0.02 | 0% |
| cancel penalties | 347,898 | 151,608 | **-196,289 ± 32,193** | 2% |
| contracts that expired in a queue | 0 | 0 | 0 ± 0 | 0% |
| paid contract-ticks with no delivery (queue, activation, tail) | 185,039 | 393,209 | **208,169 ± 28,069** | 97% |
| units destroyed on a full shelf (at our unit cost) | 72,128 | 21,594 | **-50,534 ± 22,963** | 28% |
| queued contract-ticks | 455 | 522 | **66.86 ± 15.19** | 75% |
| sales lost to stockouts (at our average price) | 104,949 | 89,131 | **-15,818 ± 7,054** | 32% |
| stockout store-ticks (< target of demand) | 46.76 | 37.70 | **-9.05 ± 2.90** | 26% |
| shield / no-demand store-ticks | 9.38 | 9.37 | -0.01 ± 0.52 | 36% |
| average sale price | 36.22 | 36.80 | **0.58 ± 0.18** | 76% |
| price vs static optimum (R + c)/2 | -17.6% | -16.1% | **1.50 ± 0.45** | 78% |
| customers' demand priced out | 56.0% | 56.5% | **0.57 ± 0.23** | 68% |
| rating gap to the zone's best rival store | -0.04 | 0.05 | **0.09 ± 0.07** | 46% |
| final rating | 4.68 | 4.71 | 0.04 ± 0.04 | 46% |
| leftover units at the end | 487 | 716 | **229 ± 25.46** | 90% |
| leftover stock: cost above its score value | 1,210 | 1,848 | **638 ± 118** | 82% |

