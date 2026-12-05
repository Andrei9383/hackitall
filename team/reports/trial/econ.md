# Trial games: economics and math (card #129)

Data: the three exports of 5 Dec (game 1 "Default map", 300 ticks, 1 store per house, 13 houses; game 2 "T Forty A" and
game 3 "T Forty Std C", 500 ticks, 2 stores per house, 20 houses, 40 stores). Scripts: `arena/trial/econ_*.py`
(`python3 -I arena/trial/econ_<x>.py [export_dir ...]`, stdlib only, the three export folders are the default).
Every number below is tagged **MEASURED** (read from the export) or **MODELLED** (a replay or a formula; the
assumptions are stated). Correction of the card's premise: benchmark_ph0en1x (Team B 2) won game 3 only; game 2 was
won by Team B 1 "ph0en1x 1" (2,549,885 against 2,453,305).

## TL;DR

1. **The engine in the repo is the engine they run** (MEASURED): demand reproduced on 21,999 / 22,000 and 23,498 / 23,500 rows from tick-0 state, rating formula included. Change: none; `spice`'s model needs no correction. Confidence high. Check: `econ_demand.py` on Sunday's first export.
2. **Rank is decided at the auction** (MEASURED): score ~ store customers alone has R2 0.80 / 0.77; 1 sd of customers = +439k / +546k, of margin +171k / +179k; both winners rank 14th of 16 and 12th of 17 on profit per customer. Stores return 21-37x their price; the spread of bids (sd 20.5k) is 1 % of the mean score. Change: treat every auction parameter as "customers per coin", never save cash (already so in v2). Confidence high.
3. **Top stores sold early cost more than `spice` will pay; the same stores sold late cost half** (MEASURED): two-zone stores 57.7k -> 33.9k (g2) and 61.8k -> 21.1k (g3) from first to second half; a 43.3k bid (`firstStoreBudgetFrac` 0.50) wins 0 of 6 early two-zone stores, 7 of 9 late ones. MODELLED replay of a 21st house: cap 0.5 + discipline = 610 customers in g2 (best of the room; winner had 545) and 449 in g3 (4th; winner 542). Change: keep `firstStoreBudgetFrac` 0.50 and `guardDiscipline`; set `topLiftFrac` 0.65-0.75 (`auction_rush.go` `topLift`, now 0; `bot/params/c100-lift.json` and `c100-lift75.json` exist): g2 unchanged, g3 449 -> 465 (518 at 0.75-0.8 if the outbid house does not re-raise; a cap >= 0.9 drops g2 to 420). Gain 0 to +4 % score (+15 % best case). Confidence low-medium (2 sales, no cascade). Check: `league --suite trial` (#128) with rival bids at trial levels, `topLiftFrac` 0 / 0.65 / 0.75, 16 seeds, total score.
4. **Our sim's room under-bids and leaves the cheap drill free** (MEASURED vs the #128 sim runs): real winning bids mean 29.8k / 33.6k, max 70.4k / 78.7k, ph0en1x houses put 55-79 % of cash on store 1; the sim's field pays 23k mean, ~50k max, and lets `spice` buy for 43k + 40k the stores that really went for 70.4k and 55.2k. Real cheapest drills are 94-98 % used. Change: add these bid levels and a cheap-drill squatter (Razvan: +1, 50 ticks) to the zoo before trusting any auction or supply A/B (#82 and #100 were measured against the softer room). Confidence high that the gap exists.
5. **The static monopoly price loses 19-32 % here; undercut-to-the-cap then raise is right and `spice` already does it** (MODELLED single-store replays, rivals at recorded prices): constant (R+c)/2 = -19 % / -32 %; 15 % under the zone average until rating 5, then +4 % = +15 % / +16 % over what the houses really did; going deeper (25-35 %) adds 1.5-3.3 points on paper; +4 % vs +0 % at the cap = +0.1-0.4 points. Exception, game 1 (300 ticks, zones with one owner or a cost-price dumper): the same rule loses 10-18 % and the monopoly price is about right (+3 %). The room is soft (MEASURED): median price 81-88 % of monopoly until tick 300, nobody more than 6 % under its zone. Change: none (`maxUndercut` 0.15, `repHorizonCap` 200, `edgeRiding` off stay). Confidence medium. Check: on the trial maps `spice` reaches rating 5.0 by tick ~180.
6. **Supply is where the winners were weak; `spice`'s contract policy is the cheap one** (MEASURED): a contract delivers d-1 of d paid ticks: <= 5 ticks 68-71 % delivered, 31-50 ticks 97.4 %. B 1 / B 2 paid 22.4-22.7 per sold unit, the Razvan houses 20.0-20.4 (g2) and 21.1-21.3 (g3): 230k-480k per game left on the table. Capacity never binds (sales = 32-37 % of it); only the cheapest drill is full, and there first-chance activation is 72-87 % at +1, 95-99 % at +2, while the next drill at list gives 97-100 %. Change: none (`cancelLast`, longest duration, `busyPremium` 0 with the learned bump up to `maxPremium` 2; a fixed `busyPremium` 2 would pay 21 in g3 where 20 at list was free). 1 coin per unit = ~175k = 6 % of a score, so verify. Confidence medium. Check: `spice`'s cost per sold unit on the trial maps <= cheapest drill + 2.4 with squatters in the room.
7. **The opening is set by the first contract's duration, not by cash kept** (MEASURED): corr(cash at tick 0, fill in ticks 1-10) = -0.44 / -0.53; B 2 starts with 13.6k-14.0k for ~530 customers and fills 100 % from tick 2 (3-tick contracts, opening price 39-44); the big Razvan houses keep 35k, sign 17-tick contracts and fill 54-65 %. Change: none; `workingCapitalTicks` 3 (~6.7k per store) matches the winner's 27 coins per customer; cash kept beyond that is customers not bought. Confidence high. Check: `spice`'s fill in ticks 2-10 >= 95 % on the trial maps.
8. **A store next to a dead house serves 14-19 % more customers than its count says (median; up to +79 %)** (MEASURED): g3 store 168 (122 by equal share) served 219 because both neighbours (Team A 3 / A 4, no supply, rating 0.66) starved; store 178: 182 against 108 (neighbour B 4). The same three houses were weak in both games. Change (optional, rounds 2-3 on Sunday only): count a store owned by a house that was dead in the previous round as 0.2 of a store in `marginalCustomers` (`auction.go`). Gain up to +100 customers on one store (+400k) when it applies. Confidence medium; needs the names entered by hand between rounds.

## Recommended changes, ranked by expected gain x confidence

| # | Change | Where | Expected gain | Confidence | Check before shipping |
|---|--------|-------|---------------|------------|-----------------------|
| 1 | Make the sim's room bid and squat like the trial room (ph0en1x: 55-79 % of cash on store 1, benchmark 70,400 on the best store; Razvan 35,750 flat, <= 29,250 second, +1 on the cheapest drill for 50 ticks) | zoo / `league --suite trial` (#127, #128) | Not a score gain by itself: it decides whether 2 and the earlier #82 / #100 verdicts hold | high | Sim prices per store within 20 % of trial (mean 30-34k, max 70-79k); cheapest drill >= 90 % used |
| 2 | `topLiftFrac` 0 -> 0.65-0.75 (cap 56-65k, only for a store among the best still to come, only when outbid) | `bot/params/default.json` (`c100-lift.json`, `c100-lift75.json`), `auction_rush.go` `topLift` | 0 (g2-like) to +4 % (g3-like); +15 % best case at 0.75 | low-medium | Trial suite with room 1, 16 seeds, paired total score, 0 / 0.65 / 0.75 |
| 3 | Keep as they are: `firstStoreBudgetFrac` 0.50, `guardDiscipline`, `maxUndercut` 0.15, `repHorizonCap` 200, `edgeRiding` false, `busyPremium` 0, `workingCapitalTicks` 3, `cancelLast` | - | Avoids the modelled losses: cap >= 0.9: -31 % customers in g2; static monopoly price: -19..-32 % | medium-high | - |
| 4 | Optional, between rounds: discount zone neighbours owned by houses that were dead in the previous round (rating 0.5-0.7: they take 15-20 % of a normal store's customers) | `auction.go` `marginalCustomers`, a list in the params file | up to +400k on one store when it applies | medium | Unit test on game 3's zone 107: 122 -> about 210 customers |
| 5 | Watch on Sunday's first round, from our own log: cost per sold unit (target <= cheapest + 2.4), first tick at rating 5 (target <= 180), price paid per customer at the sale (target <= 190) | telemetry | Early warning that the room differs | - | `econ_*.py` on the export if we get it |

Nothing in the data argues for a larger change than these. MODELLED: the replay's 610 / 449 customers (cap 0.5,
discipline) at the median store's profit per customer-tick are worth a score of about 3.4M / 2.65M, against the
winners' 2.55M / 2.93M: first in game 2, third in game 3, before any gain from pricing or supply. That holds only if
`spice` behaves in the real room as it does in the sim; the three places where the trial room differs from the sim's
room (higher bids on top stores, a full cheapest drill, softer prices) are what to test tonight.

---

## 1. Demand model (`econ_demand.py`)

**Method.** Closed loop: ratings start at the initial rating and are advanced with the engine's own formulas, using
only the sales rows (price paid, units sold); snapshot ratings are never used. Each row's `ITEMS_DEMANDED` is
predicted as `round(round(round(pop x r_s / sum r) x dpc) x max(0, 1 - p / (k x mean supplier price)))` over the
OWNED stores of the zone (Java `Math.round`).

**MEASURED.**

| | game 1 | game 2 | game 3 |
|---|---|---|---|
| rows (store, zone, tick) | 4,500 | 22,000 | 23,500 |
| `ITEMS_DEMANDED` exact, closed loop | 4,500 | 21,999 | 23,498 |
| units sold split between zones exact (largest remainder) | 3,892 / 3,900 | 17,966 / 18,000 | 19,956 / 20,000 |
| reservation price = 3 x mean wholesale | 65.57 | 62.57 | 68.57 |

- The three misses are rows with zero sales on a tick where the price changed (the price in force cannot be read
  from the export); the split misses are rows where the snapshot stock is one tick late.
- Since customers depend on every store's rating, an exact demand match from tick 0 to tick 500 is also an exact test
  of the rating update: `delta = fulfilment + price`, fulfilment `(f - 0.8) x 0.02` if `f >= 0.8` else
  `-(0.8 - f) x 0.05`, price `sum_z share_z x (avg_z - p) / avg_z x 0.05` with `avg_z` the sales-weighted price of the
  zone and only where at least 2 stores sold, clamp [0.5, 5].
- The rating column of `stores_by_tick.csv` is not a tick-exact record (it differs from the model's rating on 82 % of
  store-ticks by up to 0.06, in both directions): the recorder samples asynchronously. Do not fit anything to it.
- Parameters are the defaults: dpc 1.5, k 3, initial rating 3, target 0.8, scales 0.02 / 0.05 / 0.05.

**Facts confirmed that matter for play.**

- Unsold stores take no customers; game 2 had 4 unsold stores, which raised the neighbours' customers (B2: 462
  customers ex ante, 518 ex post).
- An owned store with an empty shelf still takes its rating share of customers and loses 0.04 per tick unless its
  price is at or above the reservation price (willing demand 0, no penalty). The two no-supply houses (Team A 3 / A 4)
  fell to rating 0.5 within about 100 ticks; Razvan's houses price an empty shelf at 999,999 and lose nothing.
  `spice` does the same (`zeroStockMaxShield`).
- The price paid is the price in force before the tick.
- Score = cash + inventory + refund value of running contracts (MEASURED: the last two are 0-2.1 % of the score).

**Deviation from our understanding: none found.**

## 2. Profit decomposition (`econ_profit.py`)

**Identity (MEASURED, exact for every house).** start - bids - contracts paid + refunds + revenue = final balance.
So `score - start + bids = customers x T x (units sold per customer-tick) x (sell price - cost per sold unit)`, with
customers = sum over the house's stores and zones of pop_z / (owned stores in z).

**MEASURED, houses that traded.**

| game 2 | score | customers | bids | sell price | cost / sold unit | units / customer-tick | profit / customer-tick |
|---|---|---|---|---|---|---|---|
| B 1 (ph0en1x 1) | 2,549,885 | 545 | 92,000 | 37.47 | 22.72 | 0.62 | 9.3 |
| B 2 (benchmark) | 2,453,305 | 518 | 85,960 | 35.84 | 22.43 | 0.69 | 9.4 |
| C 6 (Razvan) | 2,394,013 | 418 | 64,156 | 38.19 | 20.40 | - | 11.3 |
| D 1 | 2,049,749 | 388 | 32,667 | - | 20.82 | - | 10.2 |
| A 5 | - | 212 | - | - | 19.97 | - | 13.8 |

| game 3 | score | customers | bids | sell price | cost / sold unit | units / customer-tick | profit / customer-tick |
|---|---|---|---|---|---|---|---|
| B 2 (benchmark) | 2,928,934 | 542 | 86,420 | 37.37 | 22.66 | 0.72 | 10.8 |
| C 5 (Razvan) | 2,696,109 | 465 | 65,000 | 40.10 | 21.27 | - | 11.4 |
| B 5 | 2,522,765 | 452 | - | - | 22.69 | - | 11.1 |
| C 3 (Razvan) | 2,253,970 | 272 | - | - | 21.16 | 0.87 | 16.3 |
| C 4 (Razvan) | - | 198 | - | - | 21.10 | - | 16.6 |

(The full table for all houses is the script's output; `--csv` gives it as CSV.)

**Regressions (MEASURED data, linear fits).**

- score ~ customers alone: R2 0.80 (game 2, 3,557 per customer), 0.77 (game 3, 3,996 per customer).
- score ~ customers + margin + units per customer: R2 0.975 / 0.988. One standard deviation of customers = +439k /
  +546k; of margin = +171k / +179k; of units per customer = +210k / +203k.
- Share of the variance of ln(gross profit), games 2 and 3 pooled (33 houses): customers 108 %, units per customer
  -11 %, margin 2 %. Bids: mean 65.7k, sd 20.5k = 1.05 % of the mean score.

**Why the winners won.** Store quality only. Against the median house, the game-3 winner's 542 customers (median
322) are worth +1,258k at the median profit per customer-tick; its own efficiency (10.8, rank 12 of 17) costs it
-194k; its bids -21k. Game 2: B1 +898k from customers, -276k from efficiency, -27k from bids. Their cost per sold
unit (22.4-22.7) is the worst of the top houses: at the median unit cost they would have scored +231k to +401k more.

**Why some Razvan variants beat others.** Same code, different stores: within family C, score ~ customers has R2 0.76
(game 2) and 0.83 (game 3), slope 4,771-4,985 per customer; cost per sold unit is the same for all six (19.87-20.40,
21.10-21.27), sell prices within 1.4. Customers range 262-418 (game 2) and 188-465 (game 3) because all six bid the
same flat 35,750 on store 1 (10 of 12 cases) and take whatever that buys. The small-store variants earn more per
customer (16.3-16.6 against 11.4) because of their neighbours, not their play (MEASURED): C 3's store 168 shared its
zone with two stores of the no-supply houses A 3 / A 4 (mean rating 0.66) and served 219 customers per tick against
an equal share of 122; C 4's store 178 sat next to two stores of the broken house B 4 (rating about 1) and served 182
against 108. "Efficiency" differences between houses are partly this.

## 3. Store value (`econ_stores.py`)

**MEASURED.** qA = sum over the store's zones of pop_z / (stores in z), known before the sale (games 2-3 list the
zone members in `world.json`). Gross profit = revenue - units sold x the owner's cost per sold unit.

- Gross per ex-ante customer-tick: median 10.98 (game 2; p10 8.55, p90 14.5), 11.57 (game 3; p10 9.27, p90 15.76).
  Textbook value at the monopoly price, 1.5 x (1 - p_m / R)(p_m - c): 10.9 / 12.4.
- Fits, 500-tick games pooled (70 stores that traded):
  - gross = 152k + 4,655 x qA (R2 0.71);
  - gross = 65k + 3,643 x qA + 207k x (number of zones) (R2 0.73): a two-zone store is worth about 200k more than its
    customers say (se 92k);
  - with ex-post customers: 129k + 4,576 x qP (R2 0.72).
  - Shelf size adds nothing (it equals the population of the largest zone and never binds); sale position adds
    nothing to value once qA is in.
- **Simple valuation: value over the game = 11 x qA x T** (5,500 per customer at T = 500), +200k for a second zone.
- Gross / price paid: median 21x in the first half of the sale, 35-37x in the second; the dearest store (78,741 for
  318 customers) still returned about 20x; the worst deals 5.3x-7.7x (a 108-132 customer store bought for 35-38k by a
  house that ran it badly). Total gross / total paid: 28.4x (game 2), 27.0x (game 3); game 1 (300 ticks, one store
  each, bids 60-86k): 7.8x, worst 4.8x.
- Price paid: game 3 `price = 21.3k + 169 x qA - 29.1k x (position 0..1)`, R2 0.78; game 2 `6.0k + 191 x qA - 14.3k x
  position`, R2 0.47. Price per customer by quarter of the sale: 277 -> 248 -> 188 -> 134 (game 3), 251 -> 209 -> 217
  -> 138 (game 2). Median bidders per round 4 -> 2.

**Compared with `spice`.** `v2Worth` values a store at `H x pi - sk` with H capped at 300 ticks: about 40 % below the
measured value at T = 500, and still roughly 10x any possible bid (if its per-tick profit is near the measured one), so the cap is always the budget
(`firstStoreBudgetFrac x (free - 2 x wc)` = about 43.3k for store 1, `cash - wc` for store 2). The valuation only
orders the stores; ordering by qA is what the data supports (a second zone is worth a little more than qA says).
There is no over-bidding in this data in the sense of price > value: the only way to over-bid is to spend on a
weaker store the cash that a better, later store needed.

**Bargains and misses.**

- Bargains (late): game 3 #35 qA 232 for 21,099; #39 qA 198 for 13,000 (one bidder); #29 qA 217 for 27,756. Game 2
  #28 qA 322 for 36,841; #33 qA 288 for 30,859; #31 qA 212 for 29,250.
- Overpaid relative to the room (first price, fixed bid): game 2 #26 qA 328 for 70,400 with the second bid at
  30,859: the benchmark's fixed 70,400 left 39.5k on the table; with it, its second store could have been #28 (322
  customers, 36,841) or #33 (288, 30,859) instead of a 135-customer one.
- Game 1 (one store each): all 13 houses bought in the first 13 rounds for a median 69.9k; the last 11 stores
  (among them qA 200 and two of qA 152) went unsold. One patient bid would have had the best store for the minimum.

**Neighbours (MEASURED).** Customers really served (snapshot ratings) against the equal share: stores with a
neighbour whose mean rating is under 2 served a median 1.14x (game 2, 10 stores) and 1.19x (game 3, 12 stores) of
their equal share; stores without one 1.01x and 1.05x. Highest: game 3 store 168 1.79x (neighbours A 3, A 4 at 0.66),
store 178 1.69x (two stores of B 4 at about 1.0), store 148 1.51x; game 2 store 134 1.49x, store 129 1.36x. The weak
houses were the same in both games (Team A 3, A 4: one or two 5-tick contracts and nothing after; Team B 4: priced 13-14 %
above its zone and under-supplied, rating about 1). Nothing at auction time reveals this in round 1; from round 2 the list is known.

## 4. Pricing (`econ_pricing.py`)

**MEASURED.**

- Static monopoly price (R + c) / 2 with c = cheapest drill + 2: 41.3 (game 2), 44.8 (game 3). Median store price by
  phase (ticks 2-25, 26-75, 76-150, 151-300, 301-500): game 2 36.4, 35.7, 35.1, 35.8, 38.5 (88, 87, 85, 87, 93 % of
  monopoly); game 3 37.5, 36.4, 36.2, 38.2, 41.8 (84, 81, 81, 85, 93 %).
- Price as a multiple of the store's zone average, and rating, by family:

| family | ticks 2-25 | 26-150 | 151-300 | 301-500 | rating at tick 150 / 300 / 500 (game 2) |
|---|---|---|---|---|---|
| A | 0.98x | 0.94-0.96x | 0.96-0.98x | 1.02x | 4.00 / 4.85 / 5.00 |
| B (ph0en1x) | 1.03-1.12x | 1.04-1.05x | 1.01-1.02x | 0.99-1.01x | 3.13 / 3.64 / 4.65 |
| C (Razvan) | 0.97-1.02x | 0.98-1.03x | 1.00-1.02x | 0.99-1.00x | 3.34 / 3.83 / 4.67 |
| D | 1.19-1.45x | 1.00-1.04x | 0.99-1.01x | 0.97-0.99x | 3.25 / 3.90 / 4.80 |
| E | 0.91-0.98x | 0.97-1.01x | 0.98x | 0.97-0.99x | 3.75 / 4.47 / 5.00 |

  Nobody prices more than 6 % under its zone for long. The room is softer than the equilibrium of the rating game
  (below). Family A, the only one that stays under the average, is at the cap by tick ~300 and then prices 2 % over.
- Opening: rating at tick 10 median 2.99, minimum 2.71. D 1 opens at 1.19-1.45x the average and is at 2.75-2.89 at
  tick 25.

**MODELLED: the best response on paper.** Per tick, a store maximizes `profit + V x d(rating)` where a rating point
is worth about `profit x (1 - share) / r` per tick for H ticks. With demand linear in price the first-order
condition is

    p = (R + c) / 2 - 0.05 x H x (1 - share) x (R - p)(p - c) / (2 x r x avg)

Against a zone average of 87 % of monopoly, 4 stores, rating 3 (game 2 numbers; game 3 the same in relative terms):

| horizon H (ticks a rating point keeps paying) | 50 | 100 | 200 | 300 |
|---|---|---|---|---|
| best price | 37.5 (+4 % vs avg) | 34.3 (-5 %) | 30.0 (-17 %) | 27.5 (-23 %) |
| symmetric equilibrium, % of monopoly | 92 % | 85 % | 72 % | 65 % |

The observed 81-88 % corresponds to H of about 75-100: the room behaves as if a rating point paid for 100 ticks.
With `repHorizonCap` 200 `spice` wants about -17 % and its guard `maxUndercut` 0.15 (floor = 0.85 x rivals' average,
`pricing.go`) is what binds early. At the cap a full shelf earns +0.004 per tick, which pays for a price 8 % above
the zone average.

**MODELLED: counterfactual replays (70 stores, one deviates at a time).** The whole map is replayed tick by tick
with the engine's formulas; rivals keep their recorded prices and fill ratios; the deviating store has a full shelf
from tick 2 and unit cost c. With nobody deviating the replay reproduces recorded units within 0.04 %. Gains are
against the store's own recorded pricing, same cost and shelf assumptions.

| policy | game 2 total (median) | game 3 total (median) |
|---|---|---|
| constant = static monopoly price | -18.9 % (-23.0 %) | -31.8 % (-35.2 %) |
| best constant price per store (34 / 36 = 82 / 80 % of monopoly), chosen in hindsight | median +3.7 % | median -0.5 % |
| always 5 % under the zone average | +10.3 % (+5.9 %) | +9.8 % (+2.4 %) |
| always 10 % under | +1.9 % (+0.1 %) | +3.7 % (-1.8 %) |
| always 15 % / 20 % under | -18.6 % / -50.5 % | -19.9 % / -50.3 % |
| 5 % under until rating 5, then +4 % over | +12.5 % (+8.4 %) | +12.0 % (+4.5 %) |
| 10 % under until rating 5, then +4 % | +14.5 % (+9.7 %) | +14.4 % (+7.1 %) |
| 15 % under until rating 5, then +4 % (`spice`'s regime) | +14.8 % (+8.8 %) | +15.9 % (+8.6 %) |
| 20 % under until rating 5, then +4 % | +15.5 % (+9.3 %) | +17.2 % (+9.4 %) |
| 25 % under until rating 5, then +4 % (floor cost + 1) | +16.1 % (+10.8 %) | +18.4 % (+10.1 %) |
| 35 % under until rating 5, then +4 % (floor cost + 1) | +17.0 % (+12.2 %) | +19.2 % (+11.0 %) |
| best two-phase per store in hindsight (cost + 4 until tick 150, then 38 / 41) | median +13.7 % | median +9.8 % |

- At the cap, +0 % and +4 % over the average are within 0.4 points of each other; +7 % is 1-1.5 points worse.
- First tick at rating 5 (median): 178 at 15 % under, 126 at 25 %, 120 at 35 %.
- Game 1 (300 ticks, one store each, 11 of 24 stores unsold, two houses selling at cost) is the counter-example: the
  constant monopoly price is +3.4 % in total, every "under the average" rule loses (5 % under: -0.7 %; 10-20 % under
  until the cap: -10 to -18 %). Three reasons: the cap is reached at tick ~225 of 300, too late to pay back (in the
  500-tick games at ~178, leaving 320 ticks of harvest; `repHorizonGame` 0.5 is what scales this with T); a zone with
  one owner has no price term to win; and where a neighbour sells at cost the average is not worth following.
- By family, best policy found against own pricing: A +4-5 % (already near), C +7-17 %, B (ph0en1x) +21-24 %,
  D +19-27 %. The winners left the most on the table here too.

**Conclusions for `spice`.**

- Everyone but family A leaves 10-20 % on the table by sitting at the zone average; the profitable deviation is to
  go under it until the cap and never stay under it after.
- Staying under the average after the cap is the expensive mistake (always 15-20 % under: -19 to -50 %).
- The depth of the undercut matters little: 10 % to 35 % under span 14.4-19.2 % in total. `maxUndercut` 0.15 is in the
  flat part; 25-35 % is +1.5 to +3.3 points on paper, with rivals that do not react, and removes the margin if a second
  undercutter is in the zone: not worth it tonight.
- The rule must not be applied blindly: in a zone we own alone, or next to a house selling at cost, the monopoly price
  is right (game 1). `spice` maximizes profit + rating value per tick instead of following the average, which covers
  this; the floor `rivalAvg x (1 - maxUndercut)` is only a guard.
- Riding the free band at the cap (`edgeRiding`) is worth at most +0.4 points on paper: leave it off.
- Limits of the model: rivals do not react. Against rivals that follow the zone average (family A, E) the undercut
  drags the average down and the gain is smaller; the 15-16 % is an upper bound. A second `spice`-like house in the
  same zone would push both toward the symmetric equilibrium (72 % of monopoly at H = 200).

## 5. Supply (`econ_supply.py`)

**MEASURED.**

- Capacity is not scarce: units sold per tick after tick 100: median 3,767 (game 2), 3,979 (game 3) = 32 % / 34 % of
  the drills' capacity (11,742 / 11,855). Game 2 drills 18, 18, 21, 21, 22, 22, 24; game 3 19, 20, 21, 23, 25, 26, 26.
- Only the cheapest drills are full: game 2 both 18-drills mean utilization 0.94-0.95 (>= 95 % full on 236-295 of 500
  ticks), the 21-drills 0.26-0.30, the rest unused. Game 3: 19-drill 0.98 (442 ticks full), 20-drill 0.89, 21-drill
  0.61, 23-drill 0.02. The marginal drill is the 21 one on both maps.
- What a duration buys. A contract submitted at s for d ticks is paid d ticks up front, activates at s + 1 at the
  earliest and delivers on ticks s + 2 .. s + d: d - 1 deliveries, so the delivered unit costs `offer x d / (d - 1)`
  (3 ticks: 1.5x; 5: 1.25x; 17: 1.06x; 30: 1.034x; 50: 1.020x), plus one more tick lost per tick in the queue.
  Delivered share of paid units, contracts never cancelled: <= 5 ticks 67.6 % / 71.0 %; 6-15: 83.7 % / 86.3 %; 16-30:
  95.6 % / 95.9 %; 31-50: 97.4 % / 97.3 %.
- Cancelling one tick before the end returns 2 ticks x 80 % for one lost delivery (paid d - 1.6 for d - 2 deliveries:
  50 ticks -> 1.008x instead of 1.020x). 983 / 795 such cancels, by Team A and Team D 1. `spice` does it (`cancelLast`).
- Queue by offered price. Activation at the first chance, contracts signed after tick 0:

| drill | offer | game 2 | game 3 |
|---|---|---|---|
| cheapest | list | 88 % (9-10 % never start) | 59 % (38 % never) |
| cheapest | +1 | 82-87 % (9-11 % wait 2-3 ticks, 4-6 % never) | 72 % (24 % wait 2-3, 3.5 % never) |
| cheapest | +2 | 98-99 % | 95 % |
| cheapest | +3 or more | - | 99.5 % |
| next drill (21 / 20) | list | 100 % | 97 % |

  Offers at list on the cheapest drill are self-selected (made when capacity is visible), so the first row is not
  what a blind offer at list would get.
- Tick 0: 46 / 56 contracts asking 1,449 / 1,293 units per tick of the cheapest drills against 3,181 / 1,648 of
  capacity: everything signed at tick 0 activated at tick 1, whatever the premium. With one more large buyer game 3's
  19-drill would have been oversubscribed at tick 0, so `tick0Premium` is cheap insurance, not waste.
- Per house (cost per SOLD unit, the number that matters):

| house | contract | drill and offer | delivered | cost / sold unit |
|---|---|---|---|---|
| Razvan (6 houses) | 50 ticks, 9-22 units | cheapest, +1 | 90-96 % | 19.87-20.40 (g2), 21.10-21.27 (g3) |
| Team A 5 (g2) | 50 ticks | 18 at list and 21 at list | 95 % | 19.97 |
| Team D 1 | 50 ticks, cancel at end - 1 | cheapest +1.8 (g2), dearer drills at list (g3) | 93-94 % | 20.82, 20.98 |
| ph0en1x 5 | 30 ticks, 7-8 units | cheapest +2 / +2.9 | 96.6 % | 20.71, 22.69 |
| benchmark (B 2) | 87-94 units, 13-32 ticks, many 3-tick | mixed, list | 83-87 % | 22.43, 22.66 |
| ph0en1x 1 (B 1) | 56-86 units, 32 ticks and 3-tick | mixed, list | 78-85 % | 22.72, 21.88 |

- Best achieved: cheapest drill + 2.0-2.4 per sold unit. The winners paid cheapest + 3.7-4.7.
- Supply never bound the winners: B 2 was short on 6 and 4 of 1,000 store-ticks (19 and 4 units).
- Overflow (delivered above the shelf) is 0-0.4 % of paid units for every serious house but Team D 1 (1.0-2.8 %):
  shelves equal the largest zone's population, several times the per-tick demand.
- Opening: houses that sign 3-tick contracts at tick 0 (B 2 in both games; B 1, Team A 1 / A 2 in game 2) fill 99-100 %
  of demand in ticks 1-10 with 8-14k of cash, at an opening price of 38-44 that keeps demand at what they can buy.
  Razvan's houses keep 35-47k, sign 17-tick contracts for less than their demand, and the largest of them (C 6, C 4
  in game 2; C 5 in game 3) fill 54-65 % and are at rating 2.83-3.00 at tick 30 against 3.13-3.18 for B 2.
  corr(cash at tick 0, fill in ticks 1-10) = -0.44 / -0.53.

**MODELLED: the optimum.**

- Duration: the longest allowed (50 = 10 % of T) for the base load, cancelled at end - 1; a short contract only as a
  bridge when cash is the limit (first ticks) or for the last ticks of the game. Each 3-tick contract pays 50 % more
  per unit: at a 16-coin margin that is 60 % of the margin.
- Opening duration under a cash limit: cash put into a d-tick contract at unit price c comes back as (d - 1) x p / (d x c)
  after d ticks, a growth of ((d - 1) p / (d c))^(1/d) per tick. At p / c = 2 (41 against 20): d = 2: 1.2 %, 3: 11.0 %,
  4: 11.4 %, 5: 10.4 %, 6: 9.3 %, 8: 7.6 % per tick. The fastest way out of the cash limit is 3-5 tick contracts for the
  first ticks only (what B 2 does, and where `minCashDur` 5 and `workingCapitalTicks` 3 sit); after about 10 ticks the
  base load goes to the longest duration.
- Quantity: the per-tick demand at the planned price; up-front payment is `offer x qty x d`, so a 50-tick contract
  for a 250-customer store (about 180 units per tick) costs about 180k: it has to be built up in tranches as cash
  comes in, which is what every 50-tick house does (9-26 units per contract, 150-210 contracts).
- Offer on a full cheapest drill: +1 costs 19 x 50 / (50 - 1.2) + about 0.2 for the 5 % that never start = 19.7; +2
  costs 20.4; the 21-drill at list 21.4. In game 3 the 20-drill at list (20.4, 97 % first chance) equals cheapest + 1
  (20.5, 72 %) and beats cheapest + 2 (21.4). Rule: offer the smallest premium that activates, never more than the
  next uncontested drill's list price minus one.

**Compared with `spice`.** Maximum duration, `cancelLast`, learned premium after a miss (`maxPremium` 2,
`premDecayTicks` 10), offers on drills with visible free capacity: the same policy as the cheapest houses in the
data. In the sim on these maps (#128) `spice` pays 18.89 (T Forty A) and 20.96 (T Forty Std C) per sold unit, which
is below the best real house on the first map (19.87): the sim's cheap drill is less contested than the real one.
`busyPremium` 2 would be wrong on game 3 (`min(busyPremium, pc - price)` = +2 on the 19-drill = 21, when 20 at list
activated 97 % of the time).

## 6. Auction (`econ_auction.py`)

**MEASURED: the price distribution.**

| | game 2 | game 3 |
|---|---|---|
| stores sold / unsold | 36 / 4 | 40 / 0 |
| winning bid mean / median / max | 29.8k / 33.3k / 70.4k | 33.6k / 30.2k / 78.7k |
| cash spent by the room | 53.7 % | 67.1 % |
| two-zone stores, first half | 2 sold, 55.2k-60.3k | 4 sold, 43.9k-78.7k |
| two-zone stores, second half | 6 sold, median 33.9k (29.3k-70.4k), 1 unsold | 3 sold: 13.0k, 21.1k, 70.4k |
| single-zone, qA >= 150, first / second half (median) | 42.9k / 35.8k | 43.8k / 25.2k |
| a 43.3k bid wins: two-zone first / second half | 0 of 2 / 5 of 6 | 0 of 4 / 2 of 3 |
| a 60k bid wins: two-zone first / second half | 1 of 2 / 5 of 6 | 2 of 4 / 2 of 3 |
| a 65k bid wins: two-zone first / second half | 2 of 2 / 5 of 6 | 3 of 4 / 2 of 3 |
| last five rounds | 4 of the last 16 unsold | 21.1k, 10.6k, 16.0k, 13.1k, 13.0k (1-3 bidders) |

- Rivals that still have a free slot: 20 at the start, 14 by mid-sale, 8 at round 30, 1 at the end; their median
  cash 100k -> 64k -> 41k.
- Bid rules visible in the data:
  - benchmark_ph0en1x: exactly 70,400 (0.8 x 88,000) on the single best store of the map, no bid before it (rounds
    26 and 30), then cash minus about 14k on a late store (15,560 / 16,020);
  - other ph0en1x: 55-79 % of cash on store 1, early (55,159; 60,322; 78,741; 64,417; 56,068; 59,208);
  - Razvan: 35,750 flat on store 1, at most 29,250 on store 2;
  - Team A: 88,000 in total (e.g. 48,468 + 39,532), +500 raises;
  - Team D 1: caps of 30,859 and 44,258.
- What the houses got (customers, ex ante): game 2 best 545 (B 1), 462 (B 2); median 282. Game 3 best 542 (B 2), 465,
  452; median 314.

**MODELLED: a 21st house replayed against the recorded bids** (wins a round when its cap exceeds the recorded
winning bid and pays that bid x 1.0 or x 1.1; keeps 6,500 per store; no cascade: the displaced winner does not bid
elsewhere). f1 = cap on store 1 as a share of (cash - 13,000); "selective" = bids only on a store with at least 85 %
of the customers of the best store it can still afford later (the equivalent of `guardDiscipline`).

| cap on store 1 (f1) | game 2 customers (stores) | game 3 customers, pay x1.0 | game 3, pay x1.1 |
|---|---|---|---|
| 0.4 | 478 | 449 (#29 + #35) | 449 |
| 0.5 (`spice` today) | 610 (#28 + #33, 68-74k) | 449 | 449 |
| 0.6-0.7 | 610 | 465 (#17 + #35) | 465 |
| 0.8 | 610 | 518 (#16 + #35) | 465 |
| 0.9 | 420 (#26 at 70k+, then a weak store) | 518 | 375 |
| 1.0 | 420 | 408 | 318 |
| hindsight optimum | 610 | 589 (#30 + #39) | 482 |
| not selective (bids on anything worth 50-70 % of the best) | 328-578 | 342-430 | 318-400 |

Reading:

- Selectivity is worth more than the cap: at any cap, bidding on stores that are not among the best still to come
  costs 30-280 customers. The discipline rule is the most valuable thing in the auction code.
- A 0.5 cap is enough when the best stores are sold late (game 2); it costs 16-69 customers (4-15 %) when good
  stores are sold early and bid up (game 3). 0.6-0.8 for the top stores only is never worse in either game; 0.9 and
  above loses in both once the payment is 10 % higher.
- If later prices rise 25 % (displaced bidders): game 2, 0.5 falls to 478 and 0.6-1.0 keep 610; game 3, 0.5-0.6 keep
  449 and 0.7-1.0 get 465 (script output).
- Value of a customer: 3,557-4,655 score (regressions) to 5,500 (median store). +16 customers = +60-90k; +69 =
  +250-380k.

**Policy for `spice`.**

1. Budget, not value, sets every cap (true in v2). Leave `firstStoreBudgetFrac` at 0.50 for ordinary stores.
2. For a store among the best still to come (`guardWanted`), allow 0.65-0.75 x (cash - 2 x wc), 56-65k:
   `topLiftFrac`. It only fires when someone has already bid above our cap, and pays 10 % over that bid. At 0.70
   (cap about 60.6k) the second store keeps about 26k, which bought a 232-customer store in game 3 (21,099); the late
   two-zone stores of game 2 went for 29-37k. 0.8 (69k) leaves about 17k: a 198-customer store in game 3 (13,000),
   a 135-customer one in game 2 (what the benchmark got).
3. Early or late: late. Do not bid on a store that is not in the best (free slots + 1) of what is still for sale;
   the snipe makes us pay the room's price, and the room's price halves through the sale. Never place the benchmark's
   kind of fixed early bid: it paid 70,400 where 30,860 would have won.
4. DNQ insurance: while stores still for sale exceed the rivals' free slots that have cash, no insurance is needed
   (game 2: 4 stores unsold; game 3: last rounds at 10-21k with 1-3 bidders; game 1: 11 of 24 unsold). With 40 stores
   and 20 x 2 slots the count only gets tight in the last 3-5 rounds: `dnqSafetyRounds` 3 and `guardEndReserve` 5 are
   in the right place. If Sunday's map has fewer stores than slots, the late discount disappears: the rule to use is
   the count, not the round number.
5. Unspent cash is worth nothing: the winners started with 8-14k for 520-545 customers and opened at 99-100 % fill.
   Game 1 is the limit case: every house had 100k for one store and paid a median 69.9k in the first 13 rounds.
   Store 2's cap = cash - working capital (as now).

**Why our sim said otherwise (#82, #100).** In the sim the field pays 23k per store on average and at most about
50k, so a 43k cap already buys the best stores there (`spice` buys, at 43.4k and 39.5k, the two stores that went for
70.4k and 55.2k in the real game 2) and a higher cap cannot gain anything. Against the trial room the 43k cap wins
no early top store. The verdict has to be re-run in a room that bids like the trial room.

## Caveats

- Two 500-tick games, one room: six clones each of two families. Regressions across 33 houses, 70 stores.
- All replays are single-deviation: nobody reacts. Auction replays have no cascade; pricing replays keep rivals'
  prices fixed.
- "Customers" is the equal-rating share; rating differences are inside "units per customer".
- Sunday's maps are new: the levels (prices, drills) will differ; the ratios (price / monopoly, premium / next drill,
  bid / cash, first / second half) are what should carry over.
