# Leak report: spice

200 games (200 league) from `scen.jsonl`.  
Lineup `spice:1+vanilla-gemini-v2:4+vanilla-opus-v2:4+vanilla-gemini:2+vanilla-opus:2+baseline:2+sniper:1+whale:1+bargain:1+filler:1+dumper:1` (200 games).  
Regenerate (in `bot/`): `league --lineup=spice:1+vanilla-gemini-v2:4+vanilla-opus-v2:4+vanilla-gemini:2+vanilla-opus:2+baseline:2+sniper:1+whale:1+bargain:1+filler:1+dumper:1 --preset=finals --scenarios=true --seed 5000 --games 200 --out games.jsonl`  
Us = `spice`; best rival strategy by mean rank = `vanilla-gemini-v2`. Scores are final net worth (credits); ± is a 95 % interval over games; vs best = our score / best other qualified house.

## Standings by strategy

| strategy | games | score | rank | win | DNQ | vs best |
|---|---:|---:|---:|---:|---:|---:|
| vanilla-gemini-v2 | 200 | 2,141,164 ± 431,110 | 4.76 | 19% | 0% | 0.75 |
| **spice** | 200 | 1,858,648 ± 380,016 | 5.96 | 10% | 0% | 0.63 |
| vanilla-opus-v2 | 200 | 1,280,447 ± 250,023 | 7.87 | 2% | 2% | 0.50 |
| vanilla-gemini | 200 | 1,355,521 ± 278,502 | 9.12 | 2% | 0% | 0.43 |
| bargain | 200 | 647,303 ± 177,986 | 13.06 | 1% | 5% | 0.25 |
| sniper | 200 | 724,353 ± 185,770 | 13.21 | 1% | 0% | 0.26 |
| vanilla-opus | 200 | 731,836 ± 164,781 | 13.90 | 0% | 2% | 0.21 |
| whale | 200 | 651,082 ± 202,962 | 14.34 | 1% | 0% | 0.21 |
| dumper | 200 | 176,208 ± 40,182 | 16.00 | 0% | 0% | 0.10 |
| baseline | 200 | 189,088 ± 60,884 | 16.68 | 0% | 0% | 0.09 |
| filler | 200 | 114,663 ± 65,509 | 17.51 | 0% | 0% | 0.08 |

## Us by scenario family

Where we are strong and where we break. Scores of different maps are not comparable (rich vs poor maps): read rank, win, DNQ and vs best.

A game counts once in each setting it shifts. Families with one value are left out.

**game length**

| game length | games | score | rank | win | DNQ | vs best |
|---|---:|---:|---:|---:|---:|---:|
| short (≤100) | 87 | 217,816 ± 28,436 | 6.17 | 7% | 0% | 0.62 |
| medium (≤300) | 31 | 716,997 ± 130,605 | 6.23 | 13% | 0% | 0.61 |
| long (>300) | 82 | 4,031,129 ± 692,357 | 5.65 | 12% | 0% | 0.65 |

**store scarcity**

| store scarcity | games | score | rank | win | DNQ | vs best |
|---|---:|---:|---:|---:|---:|---:|
| abundant (< 0.8) | 112 | 2,131,858 ± 536,182 | 6.44 | 6% | 0% | 0.59 |
| tight (0.8–1.2) | 65 | 1,622,878 ± 676,486 | 5.29 | 11% | 0% | 0.68 |
| scarce (demand > 1.2× stores) | 23 | 1,194,536 ± 604,320 | 5.57 | 26% | 0% | 0.68 |

**settings**

| settings | games | score | rank | win | DNQ | vs best |
|---|---:|---:|---:|---:|---:|---:|
| default | 74 | 2,052,224 ± 727,374 | 4.74 | 14% | 0% | 0.71 |
| any shifted | 126 | 1,744,960 ± 427,072 | 6.68 | 8% | 0% | 0.58 |
| startingBalance shifted | 102 | 1,792,170 ± 491,195 | 6.45 | 5% | 0% | 0.58 |
| demandElasticityK shifted | 50 | 1,216,898 ± 465,950 | 7.98 | 10% | 0% | 0.51 |
| demandPerCustomer shifted | 50 | 1,216,898 ± 465,950 | 7.98 | 10% | 0% | 0.51 |
| fulfillmentRewardScale shifted | 50 | 1,216,898 ± 465,950 | 7.98 | 10% | 0% | 0.51 |
| initialRating shifted | 50 | 1,216,898 ± 465,950 | 7.98 | 10% | 0% | 0.51 |
| ratingDeltaScale shifted | 50 | 1,216,898 ± 465,950 | 7.98 | 10% | 0% | 0.51 |
| stockoutPenaltyScale shifted | 50 | 1,216,898 ± 465,950 | 7.98 | 10% | 0% | 0.51 |
| contractCancelPenaltyPercent shifted | 42 | 1,124,663 ± 431,004 | 8.14 | 12% | 0% | 0.50 |
| maxContractDurationFraction shifted | 24 | 1,294,191 ± 615,264 | 8.42 | 17% | 0% | 0.51 |

**map family**

| map family | games | score | rank | win | DNQ | vs best |
|---|---:|---:|---:|---:|---:|---:|
| scenario-organizers | 100 | 2,068,902 ± 599,690 | 5.04 | 13% | 0% | 0.70 |
| scenario-shifted | 50 | 1,216,898 ± 465,950 | 7.98 | 10% | 0% | 0.51 |
| scenario-scarce | 50 | 2,079,889 ± 795,363 | 5.80 | 4% | 0% | 0.60 |

## Who beats us

| rival strategy | games together | its best house above our best | its lead when above (cr) | it wins the game |
|---|---:|---:|---:|---:|
| vanilla-gemini-v2 | 200 | 88% | 1,399,511 | 77% |
| vanilla-opus-v2 | 200 | 58% | 587,952 | 7% |
| vanilla-gemini | 200 | 32% | 951,287 | 3% |
| sniper | 200 | 14% | 367,546 | 1% |
| bargain | 200 | 10% | 505,665 | 1% |
| vanilla-opus | 200 | 10% | 692,178 | 0% |
| whale | 200 | 9% | 666,946 | 1% |
| baseline | 200 | 8% | 233,677 | 0% |
| dumper | 200 | 4% | 84,753 | 0% |
| filler | 200 | 4% | 288,480 | 0% |

## Leak table (per game, per house)

Credits (cr) per game unless marked: # = count, % = percent, pts = rating points. Lower is better for every line except store profit, payback, price and rating. `—` = not in the input. "Static optimum" maximizes (p − unit cost)·(1 − p/R) with R = k × average supplier price: it ignores ratings and stock, so read it as a direction, not a target.

| line | `spice` | `vanilla-gemini-v2` | us − rival |
|---|---:|---:|---:|
| *auction* |  |  |  |
| auction spend | 34,347 | 30,870 | 3,477 |
| overpay vs cheapest store sold with as many zones | 24,007 | 18,731 | 5,276 |
| store profit before its price (all stores) | 1,780,244 | 2,078,597 | -298,352 |
| payback: store profit before price / price | 148.78 | 919.54 | -770.76 |
| stores that lost money (incl. price) | 0.14 | 0.10 | 0.04 |
| *supply* |  |  |  |
| cancel penalties | 417,710 | 52,127 | 365,583 |
| contracts that expired in a queue | 0 | 0 | 0 |
| paid contract-ticks with no delivery (queue, activation, tail) | 80,863 | 24,663 | 56,199 |
| units destroyed on a full shelf (at our unit cost) | 269,468 | 558 | 268,911 |
| queued contract-ticks | 223 | 110 | 113 |
| *sales* |  |  |  |
| sales lost to stockouts (at our average price) | 44,319 | 36,038 | 8,281 |
| stockout store-ticks (< target of demand) | 15.01 | 18.43 | -3.43 |
| shield / no-demand store-ticks | 64.75 | 69.74 | -4.99 |
| average sale price | 39.45 | 41.78 | -2.33 |
| price vs static optimum (R + c)/2 | -9.4% | -4.1% | -5.33 |
| customers' demand priced out | 63.6% | 67.8% | -4.17 |
| rating gap to the zone's best rival store | -0.39 | -0.03 | -0.36 |
| final rating | 3.91 | 3.75 | 0.16 |
| *end* |  |  |  |
| leftover units at the end | 177 | 49.22 | 128 |
| leftover stock: cost above its score value | 435 | 173 | 262 |

Largest credit leaks for us: cancel penalties 417,710; units destroyed on a full shelf (at our unit cost) 269,468; paid contract-ticks with no delivery (queue, activation, tail) 80,863; sales lost to stockouts (at our average price) 44,319.

## The 5 worst games for us (by vs best)

| seed | map | length | our rank | our score | vs best | winner | replay (in bot/) |
|---|---:|---:|---:|---:|---:|---:|---:|
| 5043 | scenario-5043-scarce | medium | 14 | 21,258 | 0.02 | vanilla-gemini-v2 | `league --lineup=spice:1+vanilla-gemini-v2:4+vanilla-opus-v2:4+vanilla-gemini:2+vanilla-opus:2+baseline:2+sniper:1+whale:1+bargain:1+filler:1+dumper:1 --preset=finals --scenarios=true --seed 5000 --only 43` |
| 5046 | scenario-5046-shifted | short | 15 | 3,600 | 0.02 | bargain | `league --lineup=spice:1+vanilla-gemini-v2:4+vanilla-opus-v2:4+vanilla-gemini:2+vanilla-opus:2+baseline:2+sniper:1+whale:1+bargain:1+filler:1+dumper:1 --preset=finals --scenarios=true --seed 5000 --only 46` |
| 5034 | scenario-5034-shifted | medium | 10 | 25,810 | 0.04 | vanilla-opus-v2 | `league --lineup=spice:1+vanilla-gemini-v2:4+vanilla-opus-v2:4+vanilla-gemini:2+vanilla-opus:2+baseline:2+sniper:1+whale:1+bargain:1+filler:1+dumper:1 --preset=finals --scenarios=true --seed 5000 --only 34` |
| 5038 | scenario-5038-shifted | short | 15 | 33,151 | 0.07 | vanilla-gemini-v2 | `league --lineup=spice:1+vanilla-gemini-v2:4+vanilla-opus-v2:4+vanilla-gemini:2+vanilla-opus:2+baseline:2+sniper:1+whale:1+bargain:1+filler:1+dumper:1 --preset=finals --scenarios=true --seed 5000 --only 38` |
| 5074 | scenario-5074-shifted | long | 18 | 477,794 | 0.09 | vanilla-gemini-v2 | `league --lineup=spice:1+vanilla-gemini-v2:4+vanilla-opus-v2:4+vanilla-gemini:2+vanilla-opus:2+baseline:2+sniper:1+whale:1+bargain:1+filler:1+dumper:1 --preset=finals --scenarios=true --seed 5000 --only 74` |

