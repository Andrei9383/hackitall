# Scouting #3 (card #151): practice games 7 and 12 on map Sunday40 (T = 500)

Two admin exports of 20-house practice games on map "Sunday40": 14 zones (population 6,701), 40 stores, drills
18/18/21/21/21/21/24 (R = 3 x average list price = 61.71, cheapest 18), 500 ticks x 2 s, 10 s rounds, max 2 stores,
start cash 100,000, cancel penalty 20 %, contract cap 50 ticks, public store visibility off. **G7** = game 7 and
**G12** = game 12. Our bot played in neither game. Late addition: **G13** = game 13 "practice base" on a new
map (section "Game 13"). Sections 1-3 use G7 + G12 unless they say otherwise.

Sources and tools (all rerunnable, see "How to rerun"):
- `arena/trial/scout3.py` (new): per-house tables, H1-H5, rival tests, kill detection, neighbour windfall,
  crossgame fingerprints and the "what changed" diff. It writes the appendix tables of this report (`--md`).
- `arena/trial/scout3_families.py` (new): merges crossgame fingerprints of any runs (the old G1-G3 / S1 / S2
  survive only in `scout2-crossgame.json`) and matches every new seat to known families.
- `arena/trial/profile.py --check` passed on both games. `arena/trial/crossgame.py` ran on G7 + G12.
- The engine code I checked: `SimulationEngine.simulateShopping` / `processDeliveries` / `processSupplierQueue`,
  `ContractRefundCalculator`, `ScoringService`, `SupplierContractRepository.activateIfQueued`.

MEASURED = read from an export. **guess** = an inference. "ms before end" = round END_TIME - bid TIMESTAMP on the
same server clock.

**Artifact.** In G12, five houses stopped every request at ticks 228-231: Q Jumper, Echipa 13, Echipa 14,
Rival Leader and Sniper (killed, per server.log). Their stores then decayed to rating 0.5. The script finds them on
its own (last contract, cancel or price change before 0.8 T). Every neighbour figure below is either from G7, the
clean game, or corrected for the kill.

## Engine facts these numbers rest on (from the code)

- Customers of store i in zone z = round(pop_z x rating_i / sum of the ratings of the **owned** stores in z).
  Unsold stores take no share. **Price does not change the share**: it only sets demand per customer,
  1.5 x (1 - p/R). It may also feed the rating; I did not check that formula here.
- A contract submitted at tick S starts at S+1 and delivers on ticks S+2 to S+dur, so you pay for dur ticks and get
  dur-1 deliveries. The refund on a cancel is 80 % x price x qty x (dur - (cancelTick - startTick)).

  Cost per delivered unit, as a multiple of the list price:

  | contract | cost per delivered unit |
  |---|---|
  | 50-tick, cancelled at endTick-1 | 1.008 |
  | 50-tick, no cancel | 1.020 |
  | 10-tick | 1.111 |
  | 5-tick | 1.25 |
  | 3-tick | 1.5 |

- Both 18-drills (capacity 1,490 + 1,589 = 3,079 per tick) run at 95-100 % from tick ~100 to the end in both
  games (MEASURED). The field sells 4,176 per tick (G7) and 4,295 per tick (G12), so about 1,100 per tick comes from
  the 21-drills. Nobody ever used the 24-drill. Contracts that never activated: 183 in G7, 377 in G12.

## TL;DR (the 10 findings)

1. **Volume, not price, separates the houses (H1 held).** Across 40 house-games, var(log units) = 0.246 and
   var(log price) = 0.0054: units explain 102 % of the log-revenue variance. corr(score, units) = 0.915,
   corr(score, price) = -0.015. G12, Diana 2 (1st) vs Stefan 1 (6th): +821k score, of which volume +1.84M,
   price -17k, extra supply cost -988k. Every rated house realised 32.6-35.2 a unit.
2. **G12's winner was mostly lucky with neighbours.** Diana 2's Outpost 12 (fair share 273) averaged 438 engine
   customers, 34 % above what it would have had if its killed and unsold neighbours had kept the median live rating.
   Removing that windfall cuts Diana 2 from 2.77M to about 1.83M, which would place it 6th. Corrected, the top three are
   Ioan 1 2.124M, Andrei 70% 2.124M and Andrei 5% 1.958M. In G7 the windfall comes only from the two unsold stores:
   Ioan 1 +252k, Octabot +191k, Nutmeg +160k.
3. **"Nutmeg, Clove, Anise, Andreea" in G7 run Andrei's code. The four "Andrei x%" seats in G12 run it too.**
   - Markers: tick-0 price ceil(1.1R) = 68; the same burst of 5-tick contracts at tick 0; 50-tick contracts cancelled
     at endTick-1 and ending at T+1; premium 0 on drill rank 2; 27-62 ms latency.
   - The same price timetable on every seat: ceil(R/2) + floor(t/100) = 31, 32, 33, 34, 35.
   - Trait match score Clove vs Andrei 30%: 16/16.
   - In G7 this family took 1st, 2nd, 7th and 10th; in G12 2nd, 4th, 5th and 8th.
   - Sumac, Cardamom, Fennel and Mace are house bots: they reappear in G13 as Bot 8, 1, 2 and 3 (Bot 2 = Fennel spent exactly 61,450 at the same bid fractions).
4. **Andrei's "%" is not a cash fraction and not bid shading.**
   - It rises with the share of rounds in which a ladder seat ends with a late snipe: 70% 0.31, 30% 0.18, 20% 0.14.
   - It runs opposite to store spend: 70% spent 48k, the others 88-92k.
   - Only 70% kept its late price rises: +1 every ~20 ticks from t361 up to 40 at t475. The other seats' rises were
     probes that reverted within 1-10 ticks.
   - Best guess: a late-aggression knob. Unresolved.
5. **Diana (Team A) changed between S2 and G12, and Diana 2 won G12 (2.77M).**
   - All three seats now bid once per round, 118-660 ms before the end. The bid is the visible high x 1.38, up to
     0.79-0.85 x cash.
   - Supply moved to the cheapest drill at +1.
   - Price: ceil(3R)+1 = 187 at tick 0, down to 27 (0.44R) from t25 to t125, then a ramp to 40-41 (the 55 -> 27 -> 40
     of H4). Diana 2 raised Outpost 12 to 49 for the last two ticks.
   - G13 (new map) confirms it: Diana finished 1st, 2nd and 4th with the same schedule, which is mostly
     time-based (trough 1.5 x cheapest, end (R + cheapest)/2, time alone R² 0.92-0.94). The cap is up to
     0.88-0.92 x cash.
6. **No cheap auction tail in the clean game (H3 partly).** The median price per fair-share customer by third of the
   rounds was 227 / 190 / 178 in G7 and 237 / 190 / 68 in G12. Cheapness follows the number of bidders
   (corr 0.19 in G7, 0.33 in G12), not the round index (-0.01, -0.07).
   G12's tail was cash-starved: in r37 Outpost 34 (fair 283) sold for 15,515 with 2 bidders and 4 houses holding a
   slot. Only 3 stores went unsold in the two games.
7. **Every top seat uses 50-tick contracts and cancels at endTick-1 (H5 held).** Andrei 70% cancelled 431 of 432
   contracts at endTick-1, Diana 2 378 of 394. They paid 1.02-1.07 x list per delivered unit. Short or no-cancel
   supply cost more: Moto1 (15-tick) 1.16, Q Jumper (+3) 1.18.
8. **The field's price follows schedules, not rivals (H4 partly).**
   - The units-weighted field price went 35.5 -> 30.4 (t75-100) -> 38.3 in G12 and 35.7 -> 32.0 -> 38.0 in G7.
   - corr(price, tick) is 0.8-0.99 for the rated houses. Andrei follows a fixed timetable; Diana runs a time and
     rating ramp.
   - The 55 -> 27 -> 40 drift is Diana's alone.
9. **No rival modelling found.**
   - Bids that land within 0.5 % of a rival's cash occur at chance rate. G7: 7 observed vs 6.4 when the amounts
     are shuffled (95th percentile 10). G12: 2 vs 1.2 (95th percentile 4).
   - No winning bid exceeded every slotted rival's cash.
   - Sibling seats bid each other up: Andrei 30% vs 70% to 83,282 on Outpost 15.
10. **Late timing beats almost everyone except Stefan.**
    - Andrei's ladder is done 7-9 s before the end, with an occasional snipe at 240-500 ms.
    - Diana, Ioan and Byte bid at 120-500 ms. Stefan bids at 1-112 ms (G12 Stefan 1: 23 ms).
    - G12 r12: Diana 2's 84,863 at 265 ms took Outpost 12 over Andrei 20%'s 73,940. A bid of 85k or more sent after
      ~240 ms would have taken the best store of the game.
    - In G13 Diana did exactly this three times: sealed 88-91k bids at 138-496 ms beat Andrei's finished ladder
      (81-83k) on the three top stores (fair share 346-351).

## Game 13 "practice base" (new map, added late): Diana's playbook and price schedule

- **Map.** practice-base-20261218: 12 zones, 40 stores, drills 18/19/22/22/22/23/24 (R = 64.29, one 18-drill).
  20 houses, T = 500.
- **Stops.** The script flags only Bot 7 (no action after t60, final score 19k). Erikobot-1 and -2 stopped at t479
  and t488, after 0.8 T. No mass kill.
- **Ranking, raw and neighbour-adjusted:**

  | house | rank | score | adjusted |
  |---|---|---|---|
  | Diana 1 | 1 | 2.53M | 1.96M |
  | Diana 2 | 2 | 2.32M | 1.90M |
  | Andrei | 3 | 1.97M | 1.68M |
  | Diana 3 | 4 | 1.94M | 1.75M |

  Diana is still on top after the correction. Here the windfall comes from 4 unsold stores and Bot 7.
- **H1 again.** 1st vs 6th (Diana 1 vs Bot 2): +1.13M score, of which volume +4.19M and price -317k. Pooled over
  60 house-games: units 106 % of the log-revenue variance, price -6 %.

**Diana's auction in G13 is the counter of finding 10, done by a rival.** Each Diana seat placed one sealed bid on
one of the top three fair-share stores, a 2-zone store (fair share 351 / 348 / 346). Andrei's ladder was the
runner-up every time, and it had stopped ~7.6 s before the end:

| round | store (fair share) | winner, bid, ms before end, fraction of cash | runner-up |
|---|---|---|---|
| r9 | Outpost 57 (348) | Diana 3, 91,358, 496 ms, 0.92 | Andrei 82,719 |
| r10 | Outpost 56 (351) | Diana 1, 88,039, 217 ms, 0.88 | Andrei 82,415 |
| r20 | Outpost 46 (346) | Diana 2, 88,088, 138 ms, 0.88 | Andrei 81,024 |

- Second stores went uncontested for 3,752 and 3,777 (one bidder; fair 127 / 120). Diana 3 bought its second store
  first, in r3, for 534.
- The cap went up again: 0.79-0.85 x cash in G12, 0.88-0.92 in G13.
- Andrei ended with Outpost 69 (fair 274) at 88,029 in r28.
- Auction tail in G13: price per fair customer by third of the rounds was 78 / 160 / 133, with 4 stores unsold.
  The early rounds were the cheap ones; cheapness tracks bidders (corr 0.52).

**Diana's price schedule: the same shape and levels in G12 and G13, but not identical per store.** The coordinator
asked me to confirm or refute this; part of it holds, part does not.

- **Not identical across stores.**
  - All six Diana stores showed the same price on only 29 % of ticks in G12 and 6 % in G13.
  - The usual spread between them is 1-4 (up to 8).
  - In the first ~30 ticks the stores differ by up to 10 (and one store sat at 194 at t1 in G13).
- **The same levels on both maps, although R differs (61.71 vs 64.29):**

  | phase | G12 | G13 | fits |
  |---|---|---|---|
  | opening, t1 to t10-30 | 53-57 (~0.9R) | 59-64 (~0.95R) | |
  | trough | 27 from t~50 to t~175 | 27 from t~50 to t~175 | 1.5 x cheapest drill = 27 (cheapest = 18 on both maps; a fixed 27 fits equally well) |
  | end | 40 | 41 | (R + cheapest)/2 = 39.9 / 41.1 |

  Last 1-2 ticks: one or two stores jump to 46-50 (G12 49, G13 46 and 50).
- **Mostly time-based.** OLS on the six Diana stores, ticks 125-490 every 5 ticks, n = 444 per game:

  | model | G12 | G13 |
  |---|---|---|
  | time only: slope per 100 ticks | +4.02 (se 0.05) | +4.15 (se 0.06) |
  | time only: R² | 0.942 | 0.920 |
  | + own rating: coefficient per point | +1.96 (se 0.27) | +0.58 (se 0.20) |
  | + own rating: R² | 0.948 | 0.922 |
  | + zone sales-weighted average at t-1: coefficient | 0.48 | 0.23 |
  | + zone sales-weighted average at t-1: R² | 0.959 | 0.937 |

  The zone average contains Diana's own sales, so its small gain is partly circular.
- **Rating only shifts the ramp a little.** In G12 the seat that reached rating 5 first was at 40 by t350, while the
  others were at 36-37. In G13 ratings stayed at 3.3-4.5, and the ramp still reached 41 by t490.
- **Fitted schedule** (max error about ±2 after t50):
  - t < 0.35 T: 1.5 x cheapest;
  - then linear to (R + cheapest)/2 at ~0.95 T;
  - +1 to +9 on the last 1-2 ticks.

  The opening phase lasts longer on a map where its rating falls (G13: ratings 2.2 at t50).
- **Supply in G13.** 50-tick contracts (54-58 %) on the single 18-drill at premium 0 (64 %) or +1 (35 %).
  Cancels: at endTick-1 on 80-83 %, and ~7 % cancelled 4 ticks after they start.

**Who the "Bot N" seats are.** They are G7's "... House" seats under new names. The "X House" seats are therefore
house bots, not a team (guess at who runs them). Matches:

| G13 seat | G7 seat | evidence |
|---|---|---|
| Bot 2 | Fennel House | the same store spend, 61,450, and the same bid fractions 0.357 / 0.400; match 13/16 |
| Bot 1 | Cardamom House | t0 1,000,000; token bids |
| Bot 3 | Mace House | sealed 70,000 = 0.70 x cash, ~320-345 ms |
| Bot 8 | Sumac House | t0 1,000,000 |

Bots 4-7 are new. Erikobot-2 is closest to the trial's Team E (12/16).

**What changed G7 -> G12 -> G13 for the families that matter** (the full table is in the appendix):

| family | what changed |
|---|---|
| Diana | single sealed shots throughout. Store-1 cap 0.79-0.85 -> 0.88-0.92 x cash. Premium +1 -> 0/+1 (the map has one 18-drill). The same price schedule. Rank 1/12/13 -> 1/2/4 |
| Andrei | 4 seats (sweep) -> 1 seat ("Andrei", ladder, the 30% / Clove-like variant: match 16/16 with Clove, Nutmeg and Andrei 30%). Ladder still done ~7.6 s out. Store spend 88.5k. Rank 3 |
| Stefan | unchanged code: sealed 0.78-0.81 x cash at 26 / 89 ms. In G13 each Stefan seat bought only one store; drill rank 1 -> 2 |
| Byte | G12 50-tick with cancel -> G13 24/36-tick with premium +2/+3, cancel 0.5 / 0.0; Byte M3 Pro 2 laddered (4.78 bids/round, 4.1 s out); ranks 7/15 -> 11/13 |

## 1. Families: who is who, and what changed since scout2

Families were matched with `scout3_families.py` on top of the G1-S2 fingerprints, using a trait-match score out of
16. Code markers are the traits that stay the same in every game a family plays:

- tick-0 price formula
- the contract skeleton for ticks 0-2
- duration, premium and drill-rank modes
- cancel at endTick-1
- how the last contracts end

| family | seats in G7 (rank) | seats in G12 (rank) | markers | change vs earlier games |
|---|---|---|---|---|
| andrei / ladder | Nutmeg House (1), Clove House (2), Andreea (7) | Andrei 70% (2), Andrei 30% (4), Andrei 20% (8) | t0 ceil(1.1R); tick-0 burst of 5-tick contracts at +0 on drill rank 2; 50-tick, cancel at endTick-1, ends T+1; 27-62 ms latency; price ceil(R/2)+floor(t/100) | S1/S2: t0 1.05-1.11R, premium +1, 1-tick qty. Now premium 0, qty 5-16, store spend 48-92k (S1 27k), a x1.5 jump ladder |
| andrei / sealed | Anise House (10) | Andrei 5% (5) | same code; one bid per round 338-345 ms out, the same amount repeated until it wins (Anise 75,422 x3; 5% 62,513 x2 then 29,232 x2) | new mode |
| teamA v3 (Diana) | - | Diana 2 (1), Diana 3 (12), Diana 1 (13) | t0 ceil(3R)+1 = 187; contracts trimmed to T; cancel at endTick-1; ~250 ms latency | S2: Diana 2 laddered, store-1 caps 0.63-0.71, drill rank 3 at +0. Now single shots at 0.79-0.85, drill rank 1 at +1, a 27 trough |
| teamD (Ioan) | Ioan 1 (3), Ioan 2 (9) | Ioan 1 (3), Ioan 2 (14) | price 1,000,000 at tick 0; first contracts at tick 1; 50-tick, cancel at endTick-1; 385-472 ms latency; stock held at 0-3 % of shelf | S1: ~0.07 x cash bids 4-6 s out on 13 rounds. Now 0.45-0.65 x cash at 245-417 ms on 2-5 rounds. G12 Ioan 1 moved to the 21-drills (rank 5) |
| stefan | Stefan 1 (4), Stefan 2 (20) | Stefan 1 (6), Stefan 2 (11) | t0 ceil(R)+1 = 63; one sealed bid 1-112 ms out in r2-r6 at 0.69-0.95 x cash; keeps bidding after 2 stores (STORE_LIMIT_REACHED) | new. G7 Stefan 2 priced 63 (> R, so no demand) until t~250: a bug, rank 20 |
| byte | Byte M3 Pro (5) | Byte M3 Pro (7), Byte M3 Pro 2 (15) | t0 124 = 2.01R; first store for 905-26,596 in r1-r4, second 0.56-0.83 x cash | G7 3-tick contracts -> G12 50-tick |
| octabot | Octabot (11) | Octabot 4 (9), Octabot 3 (10) | t0 0.53-0.60R; 30-tick contracts, no cancels, drill rank 5; x1.06 raises | G12 bought cheaper stores (47-49k vs 93k) |
| moto | Moto1 (13) | - | t0 0.60R, 15-tick contracts, fixed +800 raises | S2 Moto 1: 3-tick, t0 ceil(R) |
| filler (guess: one operator) | Rival Leader (12), Sniper (16), Echipa 13 (17), Q Jumper (18), Echipa 14 (19) | the same five, 16-20, killed at t228-231 | t0 ceil(R) = 62; repeated amounts (Rival Leader 11,578 / 17,399 / 1,500); G7 prices 39-42 = 1.05-1.2 x zone | G12: single bids, 5-tick contracts, then killed |
| house bots (G13 'Bot N'; one machine) | Sumac (6), Fennel (8), Cardamom (14), Mace (15) | - | 21-33 ms latency; a STREAM_RECONNECT_LIMIT storm in server.log shared with Andreea; Sumac/Cardamom t0 1,000,000, Fennel/Mace t0 0.52-0.53R | no match >= 12/16 with any known seat |

The per-house trait diff (G7 -> G12 by name, and prior games -> G7 by family) is the last table of the appendix.

## 2. Hypotheses

### H1: volume drives the score. HELD

| measure | value |
|---|---|
| var(log units), 40 house-games | 0.2463 |
| var(log price) | 0.0054 |
| share of the log-revenue variance from units | 1.022 |
| share from price | -0.022 |
| corr(score, units) | 0.915 |
| corr(score, price) | -0.015 |

1st vs 6th in each game:

| game | 1st vs 6th | Δ score | Δ revenue from volume | Δ revenue from price | Δ supply cost |
|---|---|---|---|---|---|
| G7 | Nutmeg vs Sumac | +823k | +1.53M | -206k | +457k |
| G12 | Diana 2 vs Stefan 1 | +821k | +1.84M | -17k | +988k |

The houses that rank high are the ones that sell more units: they have more customers (rating x a good zone) and keep
the stock to serve them. Stock-outs were rare for the top seats (waste 0.0-0.4 %). Andreea and Mace over-bought:
16 % of their delivered stock was never sold.

### H2: neighbour quality drives store revenue. PARTLY (true in the engine; the effect of rated rivals is small)

- **Structural.** Store revenue ~ the engine share averaged over ticks: R² 0.952 (n = 77 stores), ~11,360 per
  customer.
- **Pooled OLS on revenue (M).**
  - Fair share alone: R² 0.679.
  - Adding zone-mates' mean rating: R² 0.743, coefficient -0.616M per rating point (se 0.144).
  - Adding own rating too: R² 0.892. Own rating +0.479M (se 0.048), mates -0.373M (se 0.097).
  - Own median price: -0.0135M per unit of price (se 0.012), not significant.
- **G7 alone (clean).** With own rating in the model, mates come out at -0.194M (se 0.176): not significant. The
  rating of rival-owned neighbours barely matters once your own rating is known.
- **G12 alone.** Mates at -0.620M (se 0.106), driven by the killed houses: only 11 stores had no killed zone-mate,
  too few to refit.
- **What matters is empty or dead neighbours.** An unsold store takes no share; a killed store decays to 0.5.
  The table below compares, for each store, its engine customers with those it would have had if those neighbours
  had kept the median live rating:

| game | store (owner) | customers | counterfactual | excess |
|---|---|---|---|---|
| G12 | Outpost 12 (Diana 2) | 438 | 292 | +34 % |
| G12 | Outpost 10 (Diana 2) | 152 | 96 | +37 % |
| G12 | Outpost 13 (Diana 3) | 152 | 96 | +37 % |
| G7 | Outpost 11 (Ioan 1) | 355 | 297 | +16 % |
| G7 | Outpost 17 (Octabot) | 198 | 142 | +28 % |
| G7 | Outpost 07 (Nutmeg) | 267 | 234 | +12 % |

  Windfall in score terms (extra customers x the house's own operating profit per customer, about 4.5k):

  | game | house | windfall |
  |---|---|---|
  | G12 | Diana 2 | 945k |
  | G12 | Andrei 70% | 224k |
  | G12 | Andrei 30% | 214k |
  | G12 | Diana 3 | 252k |
  | G7 | Ioan 1 | 252k |
  | G7 | Octabot | 191k |
  | G7 | Nutmeg | 160k |

- **Diana 2 did not choose this.** When it bought Outpost 12 (r12), only Sniper's Outpost 36 was sold among the
  neighbours; the kill came at t231. It was luck.

### H3: cheap auction tail (40 stores for 20 x 2 slots). PARTLY

| game | r1-13: price per fair customer / bidders | r14-26 | r27-40 | unsold |
|---|---|---|---|---|
| G7 | 227 / 7 | 190 / 4 | 178 / 2.5 | Outpost 10 (r23, fair 93), Outpost 28 (r25, fair 126), with 12 houses holding slots |
| G12 | 237 / 5 | 190 / 4 | 68 / 2 | Outpost 07 (r40, fair 200): only Echipa 14 had a slot, and it never bid above 108 |

- Correlation of price per fair customer with:

  | variable | G7 | G12 |
  |---|---|---|
  | round index | -0.013 | -0.067 |
  | bidders | 0.19 | 0.33 |
  | slots left | 0.02 | 0.07 |
  | cash left | 0.01 | 0.10 |

- The tail is cheap only when the room is out of cash. G12 r37 Outpost 34 (fair 283, the best store still for sale):
  4 houses with a slot, 2 bidders. Andrei 70% won it at 15,515 over Andrei 30%'s 11,525; 30% had 16,718 left.
- The tail does not get cheaper just because it is late. G7's last third still sold at 178 per fair customer.
- Overpays exist: Diana 1 paid 78,962 for Outpost 19 (fair 117) and Diana 3 79,179 for Outpost 13 (fair 93), i.e.
  673 and 854 per fair customer, pushed by Q Jumper's visible 57k bids.

### H4: price drift 55 -> 27 -> 40. PARTLY (Diana only; the field drifts by schedule)

- Field price per 25 ticks, weighted by units:

  | game | start | low (t75-100) | end |
  |---|---|---|---|
  | G7 | 35.7 | 32.0 | 38.0 |
  | G12 | 35.5 | 30.4 | 38.3 |

- Price rises with time for almost every rated house: corr(median price, tick) over t100-490 is 0.8-0.99.
  - Andrei: 31 -> 35 by the timetable, plus probes of +2 to +23 that revert within 1-10 ticks.
  - Diana: 27 at t25-125, then +1 every ~12-25 ticks to 40-41. The seat that reached rating 5 first ramped first.
  - Stefan and Byte: ~0.95-1.05 x the zone average, ending at 39-42.
  - Octabot: flat 36, then 40 for the last ~40 ticks.
  - Ioan: tracks the zone average with the most changes (24-55 per 100 ticks per store).
- Lead/lag: Diana's window changes lead the field (corr 0.80-0.81), but that is their shared time ramp
  (same-window corr 0.99), not others following them.
- I found no reaction to rivals' prices.
- Diana's price ups come at rating 4.05 and stock 14 % of shelf; its downs at rating 3.1 and stock 2 %.
- End-game: top houses finish at 40 = (R + cost)/2 = (61.71 + 19)/2 = 40.4, the one-tick profit maximum for linear
  demand (guess at the reason). Diana 2 went to 49 and Sumac to 53/63 for the last 1-2 ticks.

### H5: 50-tick sign and cancel at endTick-1. HELD

| house | contracts cancelled at endTick-1 | paid per delivered unit (x list) |
|---|---|---|
| Andrei 70% | 431 / 432 | 1.024 |
| Clove | 0.994 | 1.022 |
| Nutmeg | 0.90 | 1.029 |
| Diana 2 | 378 / 394 | 1.073 |
| Ioan 1 (G12) | 232 / 236 | 1.023 |
| Stefan 1 | 0.98-0.99 | 1.068-1.075 |
| Octabot (30-tick, no cancel) | 0 | 1.044-1.09 |
| Moto1 (15-tick) | 0 | 1.162 |
| Q Jumper (+3 premium) | - | 1.18 |
| G12 Sniper, Echipa 14 (5-tick, killed) | 0 | 1.25-1.29 |

The engine bound is 1.008 for 50-tick + cancel at endTick-1. What the best houses pay above it is premium (+1) and
spill onto the 21-drills: G12 Ioan 1 bought on drill rank 5 and paid 21.4 a unit, against 19.1-19.5 for the houses
that got the 18-drills.

### Rival modelling. NOT FOUND

- Of all bids above 2,000, those within 0.5 % (or 50) of some slotted rival's cash:

  | game | observed | expected (shuffled amounts, 200 permutations) | 95th percentile |
  |---|---|---|---|
  | G7 | 7 | 6.4 | 10 |
  | G12 | 2 | 1.2 | 4 |

  Chance level.
- No winning bid exceeded every rival's remaining cash ("stores taken where no rival could pay": none).
- Andrei's seats bid each other up: 30% vs 70% on Outpost 15 (r15) to 83,282; 20% vs 70% on Outpost 04 (r17) to
  69,209.
- Andrei's ladder steps x1.5 over the visible high, e.g. Rival Leader's fixed 11,578 -> 17,367 and 17,399 -> 26,099.
  It reacts to the visible bid, not to a model of the rival.

## 3. Andrei's "%" (70 / 30 / 20 / 5)

All four G12 seats are one code. 5% runs the sealed mode; the other three run the ladder.

- **Not a cash fraction.** Store-1 wins came at 0.33 (70%), 0.83 (30%), 0.69 (20%) and 0.63 (5%) of cash.
- **Not a (1 - p) bid shading.** On Outpost 12 (r12), 70% stopped below 62,578 while 20% reached 73,940. A ratio of
  at least 0.85 is far from the 0.375 that (1 - 0.7)/(1 - 0.2) would give.
  - Caps are store-specific: 30% stayed under 31.7k on Outpost 29 (r8) but went to 83.3k or more on Outpost 15 (r15).
- **Monotone in the label:**
  - share of a seat's rounds that end with a bid under 700 ms: 0.31 / 0.18 / 0.14 for 70 / 30 / 20 %;
  - store spend: 48.3k / 87.8k / 91.2k / 91.7k for 70 / 30 / 20 / 5 %;
  - first win: r27 (70%), r15 (30%), r17 (20%), r8 (5%);
  - only 70% kept its late price rises (t361 35 -> t475 40 on both stores). The others probed +2 to +23 and reverted
    within 1-10 ticks.
- **Verdict.** Unresolved. Best guess: a "late aggression" knob, i.e. the chance of a late snipe and of keeping a
  price rise, with the lower values spending early. Either way it is a sweep over one knob: Andrei was tuning on
  this room.
- **Test.** In the zoo, give the andrei/ladder imitation a snipe probability in {0.14, 0.18, 0.31} and a
  keep-raise rule from 0.7 T. Check whether its spend, first-win round and late price match the G12 seats.
  It only matters if we expect Andrei's best seat on Sunday. 70% finished 2nd (2.35M), and 2.12M after the
  windfall correction, level with the best.

## 4. What spice should copy or counter (ranked)

Each test is a zoo room built from `profiles-scout3.json` (andrei ladder + sealed, teamA v3, teamD, stefan, byte,
octabot, filler), map Sunday40 or the Sunday preset, T = 500, run with
`lab submit <card> --run sim --grid seed=1..16`. Report the paired total-score difference with a CI, not a ratio
mean.

1. **Counter: our decisive bid on the store we want most must land after ~240 ms and above 0.92 x the richest
   single-shot rival's cash.**
   - Evidence: Andrei's ladder ends 7-9 s out (snipes 240-500 ms); Diana shoots at 118-660 ms at up to 0.85 x cash;
     Ioan at 245-417 ms; Byte at 145-330 ms. Only Stefan is later (1-112 ms).
   - Outpost 12 went for 84,863 at 265 ms; it produced 4.86M revenue.
   - In G13 Diana took the top three stores this way (88-91k, at 138-496 ms, over Andrei's 81-83k).
   - Test: spice `snipeLeadMs` at 350 (default) vs 200 vs 120 in a room with teamA v3, andrei ladder and stefan
     imitations. Measure store-1 fair share won and total score.
2. **Copy: price for volume.**
   - Evidence: H1; the top seats realise 33-34 = 0.54R; every winner runs ~0.5R (31) through t100-300 and ends at
     ~0.65R (40).
   - Diana's schedule, the winner in G12 and G13: 1.5 x cheapest until 0.35 T, then linear to (R + cheapest)/2.
   - Test: log spice's realised price / R and units in the same room. If its mean is above 0.57R, try the Andrei
     timetable ceil(R/2) + floor(t/100) as the price ceiling.
3. **Copy: end the game at max((R + c)/2, the price where demand = the stock left).**
   - Evidence: the top seats sit at 40 = (61.71 + 19)/2 at the end; Diana 2 went to 49 and Sumac to 53/63 in the
     last 1-2 ticks.
   - Test: an end-game price rule for the last 0.05 T, paired seeds.
4. **Copy: hold the 18-drills from tick 0-1 and keep them with 50-tick contracts cancelled at endTick-1.**
   - Evidence: both 18s are full all game. The holders pay 19.0-19.5 a unit; Ioan 1 on the 21s paid 21.4
     (about 2 x 185k = 370k lost).
   - Spice already has `cancelLast`. The question is `offerPremium` 0 vs 1 against a teamA v3 seat that offers +1
     on the 18s (Diana, Stefan and Byte all do).
   - Test: offerPremium 0 / 1 (and tick0Premium) with 3 teamA v3 + 1 stefan seats. Measure our cost per delivered
     unit and units sold.
5. **Copy: value a store by its expected customers given who will own its zone-mates.**
   - Evidence: H2. Unsold or dead neighbours were worth +12-37 % customers. In the clean game, rival-owned
     neighbours' ratings matter little once own rating is known (G7 mates coefficient -0.19M, se 0.18).
   - Test: in sim, score each auction choice by the engine share at the end of the auction (unsold mates count 0).
     Compare with the current store value on 16 seeds.
6. **Counter: keep a funded slot for a cash-starved tail, but only when the room is out of cash.**
   - Evidence: G12 r37 Outpost 34 (fair 283) went for 15,515 with 2 bidders and 4 slotted houses. In G7 the last
     third still cost 178 per fair customer.
   - Test: a rule "from round 30, if at most 4 houses have a slot and the second-richest has under 25k, bid on the
     best remaining store". Run it in a room where 16 of 20 seats fill early.
7. **Counter Stefan by avoiding it, not by out-timing it.**
   - Evidence: it fires 0.69-0.95 x cash at 1-112 ms in its first 2-6 rounds and then stops.
   - Test: a per-rival memory (learn.go) that skips a round where a closed-round profile shows a 0.7+ sealed
     sniper on 2-zone stores.
8. **Exploit, risky: Diana's 1.38 x visible-high rule.**
   - Evidence: a visible bid on a store Diana wants, placed before ~500 ms, makes it pay 1.38 x that bid. Diana 1
     and Diana 3 paid ~79k for stores of fair share 93-117.
   - Test only if 1-7 are done. In sim, a visible 0.4 x cash bid at 2 s on a rival-favoured store we do not want;
     measure Diana's store spend and our risk of winning it.
9. **Ignore: the fillers.** In G7 they bid ladders at x1.03-1.2, priced 1.05-1.2 x the zone and ended at 0.5-2.4
   rating. In a zoo they only add unsold-like neighbours, which favours whoever sits next to them.

## How to rerun on the next exports (minutes)

```
# 1) per-house tables, H1-H5, rivals, kill flags, windfall, fingerprints, diff (oldest game first)
python3 -I arena/trial/scout3.py G7=<dir> G12=<dir> G13=<new dir> \
    --prior team/reports/trial/scout2-crossgame.json \
    --families team/reports/trial/scout3-crossgame-families.json \
    --json out/scout3.json --md out/tables.md > out/scout3.txt
#    --section diff|houses|auction|pricing|supply|h1|h2|h3|h4|h5|rivals|fingerprint prints one part only
# 2) family match of the new seats against every earlier game
python3 -I arena/trial/crossgame.py --json out/cross.json G7=<dir> G12=<dir> G13=<new dir>
python3 -I arena/trial/scout3_families.py --families team/reports/trial/scout3-crossgame-families.json \
    --newest G13 team/reports/trial/scout2-crossgame.json out/cross.json --json out/fam.json
```

- **Speed.** About 4 s per pair of games.
- **New seats.** Add them to `scout3-crossgame-families.json` (sanitized names) once matched; the diff then follows
  a family across a rename.
- **Kill detection.** Automatic: any house whose last contract, cancel or price change comes before 0.8 T.
- **H2 refit.** It is refitted without stores that had a killed zone-mate. The neighbour windfall column puts every
  score on a "no dead or unsold neighbours" basis.

## Appendix: per-house tables (generated by `scout3.py --md`)

Column meanings:

| column | meaning |
|---|---|
| adj. score | score minus the neighbour windfall |
| supply/unit | net supply spend (after refunds) per sold unit |
| x list | net supply per delivered unit / list price |
| waste | delivered units never sold |
| last bid ms | median ms before the end of the house's last bid in a round |
| win frac cash | the house's largest bid per round as a fraction of its cash, for its first 4 rounds |
| t0 price | as a formula of R |
| dur / prem / drill | modal contract duration, premium and drill rank |
| cancel end-1 | share of cancels made at endTick-1 |
| t0 submit ms | ms after PLAYING of the tick-0 contracts, from server.log |

### G7: per house (ranked)

Stopped acting before 0.8 T (artifact, judge neighbour effects without them): none

| # | house | score | adj. score | stores (fair) | store spend | units | avg price | supply/unit | x list | waste % | 1st rd | bids/rd | last bid ms | win frac cash | t0 price | price t100/t300/t499 | dur | prem | drill | cancel end-1 | t0 submit ms | rating t100/t300/t500 |
|---|---|---|---|---|---|---|---|---|---|---|---|---|---|---|---|---|---|---|---|---|---|---|
| 1 | Nutmeg House | 2,530,504 | 2,370,363 | Outpost 07 (200), Outpost 22 (244) | 75,128 | 176,680 | 33.13 | 19.04 | 1.029 | 0.4 | 2 | 9.38 | 3638 | 0.127, 0.151, 0.137, 0.5 | 1.10 R | 31.0/33.0/35.0 | 50 | 0 | 2 | 0.9 | 90, 98, 104 | 3.45/4.45/5.0 |
| 2 | Clove House | 2,201,259 | 2,201,259 | Outpost 02 (250), Outpost 23 (113) | 92,690 | 152,822 | 33.16 | 18.91 | 1.022 | 0.2 | 1 | 8.29 | 3639.0 | 0.231, 0.119, 0.145, 0.112 | 1.10 R | 31.0/33.0/35.0 | 50 | 0 | 2 | 0.994 | 87, 96, 102 | 3.56/4.66/5.0 |
| 3 | Ioan 1 | 2,169,679 | 1,917,419 | Outpost 01 (126), Outpost 11 (264) | 53,548 | 159,390 | 33.75 | 20.43 | 1.123 | 0.0 | 30 | 1.0 | 409 | 0.084, 0.451, 0.493 | 1000000 | 31.0/32.5/41.5 | 50 | 2 | 1 | 0.982 | - | 3.32/4.34/4.92 |
| 4 | Stefan 1 | 1,997,842 | 1,997,842 | Outpost 19 (117), Outpost 34 (283) | 94,884 | 151,681 | 32.82 | 19.74 | 1.075 | 0.2 | 3 | 1.0 | 112.0 | 0.764, 0.783 | ceil(R)+1 | 30.0/33.5/40.0 | 50 | 1 | 1 | 0.984 | 119 | 3.47/4.57/5.0 |
| 5 | Byte M3 Pro | 1,743,864 | 1,743,864 | Outpost 12 (273), Outpost 37 (117) | 87,259 | 124,914 | 35.2 | 21.61 | 1.128 | 0.7 | 4 | 1.0 | 317.5 | 0.266, 0.826 | 2.01 R | 31.5/36.0/40.5 | 3 | 1 | 1 | 0.968 | 345, 347, 348 | 3.24/3.95/4.16 |
| 6 | Sumac House | 1,707,251 | 1,707,251 | Outpost 04 (233), Outpost 40 (149) | 88,000 | 132,671 | 34.68 | 21.92 | 1.06 | 0.0 | 2 | 1.0 | 1742.5 | 0.593, 0.66, 0.589, 0.541 | 1000000 | 30.0/36.0/58.0 | 40 | 0 | 3 | 0.789 | - | 3.5/4.42/4.57 |
| 7 | Andreea | 1,652,610 | 1,535,754 | Outpost 33 (106), Outpost 36 (259) | 71,271 | 153,209 | 33.06 | 22.55 | 1.026 | 16.1 | 1 | 9.38 | 3859.5 | 0.263, 0.348, 0.395, 0.04 | 1.10 R | 31.0/55.0/33.0 | 50 | 0 | 2 | 0.938 | - | 3.53/4.57/5.0 |
| 8 | Fennel House | 1,576,010 | 1,576,010 | Outpost 27 (118), Outpost 32 (134) | 61,450 | 104,026 | 34.84 | 20.25 | 1.095 | 0.9 | 19 | 1.0 | 991.5 | 0.357, 0.4 | 0.53 R | 33.0/35.0/39.0 | 50 | 1 | 1 | None | - | 3.66/4.73/5.0 |
| 9 | Ioan 2 | 1,573,647 | 1,454,496 | Outpost 13 (93), Outpost 26 (240) | 54,565 | 103,856 | 34.76 | 20.06 | 1.11 | 0.3 | 21 | 1.0 | 416 | 0.456, 0.052, 0.165, 0.165 | 1000000 | 35.0/34.5/35.0 | 50 | 1 | 2 | 0.96 | - | 3.0/3.31/4.05 |
| 10 | Anise House | 1,408,158 | 1,408,158 | Outpost 29 (264) | 75,422 | 98,389 | 33.04 | 19.04 | 1.024 | 0.1 | 2 | 1.0 | 341.5 | 0.754, 0.754, 0.754, 0.557 | 1.10 R | 31/33/35 | 50 | 0 | 2 | 0.953 | 92, 100, 105 | 3.39/4.25/5.0 |
| 11 | Octabot | 1,374,081 | 1,183,372 | Outpost 17 (126), Outpost 25 (258) | 93,000 | 125,084 | 33.55 | 22.63 | 1.09 | 0.0 | 1 | 1.53 | 767 | 0.3, 0.624, 0.047, 0.053 | 0.53 R | 27.0/33.5/40.0 | 30 | 0 | 5 | 0.0 | 555, 592 | 2.48/3.41/4.32 |
| 12 | Rival Leader | 1,320,739 | 1,320,739 | Outpost 05 (107), Outpost 09 (224) | 65,859 | 91,801 | 37.6 | 23.78 | 1.064 | 6.3 | 1 | 3.18 | 2165 | 0.189, 0.167, 0.281, 0.044 | ceil(R) | 34.0/40.5/40.5 | 50 | 1 | 5 | 1.0 | - | 3.19/3.51/3.58 |
| 13 | Moto1 | 1,299,779 | 1,299,779 | Outpost 06 (149), Outpost 14 (166) | 60,081 | 86,875 | 36.01 | 21.56 | 1.162 | 2.5 | 6 | 1.0 | 2547 | 0.191, 0.512, 0.39, 0.51 | 0.60 R | 35.0/38.0/40.5 | 15 | 1 | 2 | 0.0 | - | 3.1/3.12/3.35 |
| 14 | Cardamom House | 1,296,789 | 1,296,789 | Outpost 20 (127), Outpost 21 (127) | 4,246 | 85,649 | 33.48 | 19.49 | 1.069 | 1.1 | 4 | 1.0 | 466 | 0.053, 0.079, 0.033, 0.021 | 1000000 | 30.0/34.0/39.0 | 49 | 0 | 1 | None | - | 3.21/4.17/5.0 |
| 15 | Mace House | 973,488 | 973,488 | Outpost 35 (254) | 70,000 | 113,645 | 33.79 | 25.65 | 1.087 | 16.2 | 2 | 1.0 | 342.5 | 0.7, 0.7, 0.7, 0.7 | 0.52 R | 32/33/39 | 24 | 0 | 3 | 0.0 | - | 3.51/4.76/5.0 |
| 16 | Sniper | 915,529 | 783,082 | Outpost 16 (126), Outpost 38 (107) | 7,375 | 45,138 | 40.2 | 22.11 | 1.062 | 0.9 | 2 | 3.71 | 3037.0 | 0.162, 0.025, 0.022, 0.002 | ceil(R) | 40.5/39.5/39.5 | 50 | 1 | 5 | 1.0 | - | 2.54/1.79/1.83 |
| 17 | Echipa 13 | 875,667 | 875,667 | Outpost 03 (118), Outpost 31 (149) | 74,016 | 46,974 | 40.33 | 22.4 | 1.061 | 0.9 | 1 | 3.36 | 3140 | 0.325, 0.314, 0.104, 0.004 | ceil(R) | 41.0/40.0/41.5 | 50 | 1 | 6 | 1.0 | - | 2.56/2.1/2.29 |
| 18 | Q Jumper | 773,972 | 773,972 | Outpost 24 (118), Outpost 39 (113) | 11,849 | 33,582 | 41.64 | 21.29 | 1.18 | 0.2 | 1 | 4.0 | 3980 | 0.001, 0.001, 0.007, 0.031 | ceil(R) | 40.0/41.0/40.5 | 50 | 3 | 2 | 1.0 | - | 2.51/1.55/1.44 |
| 19 | Echipa 14 | 748,456 | 748,456 | Outpost 08 (134), Outpost 18 (120) | 14,052 | 37,142 | 40.21 | 22.43 | 1.059 | 2.4 | 1 | 2.83 | 1689.5 | 0.285, 0.245, 0.7, 0.026 | ceil(R) | 40.0/40.5/39.5 | 50 | 1 | 5 | 1.0 | - | 2.47/1.44/0.96 |
| 20 | Stefan 2 | 743,536 | 743,536 | Outpost 15 (270), Outpost 30 (106) | 99,467 | 64,328 | 32.88 | 21.54 | 1.156 | 0.5 | 2 | 1.0 | 28.5 | 0.953, 0.886 | ceil(R)+1 | 63.0/27.5/39.0 | 2 | 1 | 1 | 0.967 | - | 3.0/3.1/4.71 |

H2 in G7 alone: all stores R2 (fair + mates + own) 0.879, mates coef -0.19411; stores without a killed zone-mate: n = 38, R2 0.879


### G12: per house (ranked)

Stopped acting before 0.8 T (artifact, judge neighbour effects without them): Echipa 13 t231, Echipa 14 t231, Sniper t231, Q Jumper t231, Rival Leader t228

| # | house | score | adj. score | stores (fair) | store spend | units | avg price | supply/unit | x list | waste % | 1st rd | bids/rd | last bid ms | win frac cash | t0 price | price t100/t300/t499 | dur | prem | drill | cancel end-1 | t0 submit ms | rating t100/t300/t500 |
|---|---|---|---|---|---|---|---|---|---|---|---|---|---|---|---|---|---|---|---|---|---|---|
| 1 | Diana 2 | 2,771,469 | 1,826,883 | Outpost 10 (93), Outpost 12 (273) | 90,161 | 195,832 | 33.44 | 19.37 | 1.073 | 0.2 | 5 | 1.0 | 265 | 0.648, 0.849, 0.329, 0.339 | ceil(3R)+1 | 27.0/35.0/45.0 | 50 | 1 | 1 | 0.959 | 175, 203, 222 | 3.42/4.49/5.0 |
| 2 | Andrei 70% | 2,347,888 | 2,123,874 | Outpost 14 (166), Outpost 34 (283) | 48,255 | 159,304 | 33.82 | 19.5 | 1.024 | 0.2 | 8 | 3.38 | 7881 | 0.379, 0.426, 0.587, 0.275 | 1.10 R | 31.0/33.0/40.0 | 50 | 0 | 2 | 0.998 | 52, 59, 65 | 3.18/3.68/4.7 |
| 3 | Ioan 1 | 2,236,690 | 2,123,970 | Outpost 25 (258), Outpost 26 (240) | 78,748 | 185,293 | 33.34 | 21.4 | 1.023 | 0.1 | 9 | 1.0 | 246 | 0.599, 0.586, 0.486 | 1000000 | 29.0/33.0/38.0 | 50 | 0 | 5 | 0.983 | - | 3.23/4.51/5.0 |
| 4 | Andrei 30% | 2,161,774 | 1,947,647 | Outpost 15 (270), Outpost 27 (118) | 87,768 | 149,177 | 33.39 | 19.1 | 1.026 | 0.2 | 8 | 2.12 | 8926 | 0.307, 0.391, 0.325, 0.626 | 1.10 R | 31.0/33.0/35.0 | 50 | 0 | 2 | 0.989 | 50, 57, 64 | 3.29/3.91/4.92 |
| 5 | Andrei 5% | 2,019,823 | 1,958,476 | Outpost 29 (264), Outpost 40 (149) | 91,745 | 146,563 | 33.47 | 19.85 | 1.048 | 0.2 | 5 | 1.0 | 340.0 | 0.625, 0.625, 0.78, 0.78 | 1.10 R | 31.0/33.0/35.0 | 50 | 0 | 2 | 0.836 | 54, 62, 66 | 3.15/4.1/5.0 |
| 6 | Stefan 1 | 1,950,846 | 1,879,677 | Outpost 16 (126), Outpost 35 (254) | 93,243 | 141,137 | 33.56 | 19.88 | 1.068 | 0.3 | 5 | 1.0 | 23.5 | 0.692, 0.78 | ceil(R)+1 | 30.5/33.5/40.0 | 50 | 1 | 1 | 0.992 | 85, 86 | 3.52/4.47/5.0 |
| 7 | Byte M3 Pro | 1,839,688 | 1,696,925 | Outpost 21 (127), Outpost 22 (244) | 57,006 | 125,326 | 35.01 | 20.9 | 1.086 | 0.6 | 4 | 1.0 | 231.0 | 0.015, 0.563 | 2.01 R | 30.5/37.0/41.0 | 50 | 1 | 1 | 0.907 | 341, 343, 344 | 3.41/3.79/3.99 |
| 8 | Andrei 20% | 1,797,938 | 1,646,847 | Outpost 04 (233), Outpost 32 (134) | 91,231 | 124,325 | 33.47 | 19.2 | 1.044 | 0.4 | 5 | 3.0 | 8393 | 0.319, 0.317, 0.5, 0.739 | 1.10 R | 32.0/33.0/35.0 | 50 | 0 | 2 | 0.82 | 56, 63, 66 | 2.96/3.56/4.68 |
| 9 | Octabot 4 | 1,683,295 | 1,585,367 | Outpost 02 (250), Outpost 17 (126) | 48,656 | 110,916 | 36.38 | 21.67 | 1.044 | 0.0 | 1 | 1.2 | 720.5 | 0.008, 0.001, 0.013, 0.281 | 0.60 R | 36.5/36.0/40.0 | 30 | 0 | 5 | 0.0 | 154, 180 | 3.04/3.2/3.97 |
| 10 | Octabot 3 | 1,644,139 | 1,492,672 | Outpost 03 (118), Outpost 11 (264) | 46,605 | 107,573 | 36.51 | 21.76 | 1.045 | 0.2 | 1 | 1.6 | 213 | 0.008, 0.279, 0.001, 0.462 | 0.60 R | 36.0/36.0/40.0 | 30 | 0 | 5 | 0.0 | 656, 695 | 2.83/2.62/3.19 |
| 11 | Stefan 2 | 1,429,089 | 1,429,089 | Outpost 06 (149), Outpost 08 (134) | 87,501 | 105,367 | 33.07 | 19.72 | 1.069 | 0.3 | 5 | 1.0 | 109 | 0.663, 0.448, 0.773 | ceil(R)+1 | 31.0/33.5/40.0 | 50 | 1 | 1 | 0.985 | 88, 89 | 3.5/4.41/5.0 |
| 12 | Diana 3 | 1,270,715 | 1,018,924 | Outpost 13 (93), Outpost 18 (120) | 93,750 | 95,796 | 32.58 | 19.4 | 1.075 | 0.1 | 22 | 1.14 | 495 | 0.494, 0.792, 0.273, 0.349 | ceil(3R)+1 | 27.0/34.5/40.5 | 50 | 1 | 1 | 0.957 | 175, 204, 222 | 3.54/4.62/5.0 |
| 13 | Diana 1 | 1,202,082 | 1,151,769 | Outpost 19 (117), Outpost 33 (106) | 80,401 | 88,406 | 32.68 | 19.33 | 1.072 | 0.1 | 22 | 1.0 | 320 | 0.79, 0.27, 0.355, 0.348 | ceil(3R)+1 | 27.0/34.0/41.0 | 50 | 1 | 1 | 0.986 | 156, 176, 199 | 3.54/4.91/5.0 |
| 14 | Ioan 2 | 1,119,853 | 1,070,811 | Outpost 31 (149), Outpost 39 (113) | 68,282 | 74,131 | 35.09 | 20.48 | 1.121 | 1.5 | 35 | 1.0 | 287.0 | 0.654, 0.083 | 1000000 | 35.5/35.5/35.5 | 50 | 2 | 2 | 0.961 | - | 2.91/3.07/4.07 |
| 15 | Byte M3 Pro 2 | 1,062,186 | 1,026,175 | Outpost 30 (106), Outpost 37 (117) | 20,060 | 74,155 | 33.98 | 21.04 | 1.075 | 1.1 | 1 | 1.0 | 215 | 0.007, 0.009, 0.011, 0.272 | 2.01 R | 30.0/36.5/41.0 | 50 | 1 | 1 | 0.914 | 340, 342, 345 | 3.51/3.84/4.3 |
| 16 | Q Jumper | 592,383 | 517,170 | Outpost 01 (126), Outpost 05 (107) | 14,519 | 45,255 | 33.03 | 21.83 | 1.182 | 1.9 | 1 | 1.09 | 404 | 0.001, 0.001, 0.001, 0.001 | ceil(R) | 33.0/33.5/33.5 | 50 | 3 | 2 | 1.0 | - | 3.11/1.86/0.5 |
| 17 | Echipa 13 | 575,227 | 575,227 | Outpost 23 (113), Outpost 28 (126) | 11,731 | 46,907 | 32.24 | 21.86 | 1.113 | 0.7 | 1 | 1.3 | 499.5 | 0.001, 0.001, 0.001, 0.612 | ceil(R) | 31.5/32.5/32.5 | 50 | 0 | 2 | 0.0 | - | 3.55/2.55/0.5 |
| 18 | Rival Leader | 279,064 | 244,779 | Outpost 09 (224), Outpost 38 (107) | 62,105 | 79,146 | 28.98 | 25.93 | 1.221 | 13.1 | 5 | 1.4 | 9648.0 | 0.58, 0.58, 0.174, 0.551 | ceil(R) | 28.0/29.5/29.5 | 6 | 2 | 2 | 1.0 | - | 3.59/2.53/0.5 |
| 19 | Sniper | 115,111 | 108,230 | Outpost 24 (118), Outpost 36 (259) | 72,897 | 67,480 | 30.79 | 29.48 | 1.245 | 14.7 | 2 | 1.12 | 9579.0 | 0.001, 0.001, 0.001, 0.648 | ceil(R) | 28.0/30.5/30.5 | 5 | 0 | 5 | 0.0 | - | 3.27/1.66/0.5 |
| 20 | Echipa 14 | 24,280 | 24,280 | Outpost 20 (127) | 50 | 25,629 | 30.44 | 33.39 | 1.287 | 23.7 | 1 | 1.0 | 9700 | 0.001, 0.001, 0.001, 0.001 | ceil(R) | 29/31/31 | 5 | 0 | 2 | 0.0 | - | 3.59/1.95/0.5 |

H2 in G12 alone: all stores R2 (fair + mates + own) 0.933, mates coef -0.61994; stores without a killed zone-mate: n = 11 (too few to fit)


### G13: per house (ranked)

Stopped acting before 0.8 T (artifact, judge neighbour effects without them): Bot 7 t60

| # | house | score | adj. score | stores (fair) | store spend | units | avg price | supply/unit | x list | waste % | 1st rd | bids/rd | last bid ms | win frac cash | t0 price | price t100/t300/t499 | dur | prem | drill | cancel end-1 | t0 submit ms | rating t100/t300/t500 |
|---|---|---|---|---|---|---|---|---|---|---|---|---|---|---|---|---|---|---|---|---|---|---|
| 1 | Diana 1 | 2,532,588 | 1,958,651 | Outpost 52 (127), Outpost 56 (351) | 91,791 | 205,074 | 32.34 | 20.06 | 1.078 | 0.9 | 10 | 1.0 | 798 | 0.88, 0.282, 0.289, 0.275 | ceil(3R)+1 | 27.0/32.0/46.0 | 50 | 0 | 1 | 0.835 | 143, 160 | 2.5/3.46/3.79 |
| 2 | Diana 2 | 2,322,022 | 1,895,038 | Outpost 46 (346), Outpost 67 (120) | 91,865 | 184,635 | 32.63 | 20.16 | 1.085 | 0.7 | 12 | 1.0 | 373.0 | 0.066, 0.066, 0.881, 0.317 | ceil(3R)+1 | 27.5/33.5/43.5 | 50 | 0 | 1 | 0.809 | 164, 180, 200 | 2.42/3.73/4.02 |
| 3 | Andrei | 1,967,968 | 1,681,714 | Outpost 8 (104), Outpost 69 (274) | 88,521 | 132,423 | 35.11 | 20.43 | 1.045 | 0.2 | 2 | 6.9 | 7231.5 | 0.393, 0.827, 0.824, 0.728 | 1.10 R | 32.0/34.0/42.0 | 50 | 0 | 2 | 0.921 | 153, 174, 198 | 2.87/3.42/4.13 |
| 4 | Diana 3 | 1,942,699 | 1,745,570 | Outpost 57 (348), Outpost 64 (101) | 91,892 | 162,606 | 32.11 | 20.25 | 1.089 | 0.6 | 3 | 1.0 | 427.5 | 0.005, 0.918 | ceil(3R)+1 | 27.5/32.0/41.0 | 50 | 0 | 1 | 0.801 | 139, 160, 180 | 2.54/3.81/4.35 |
| 5 | Stefan 1 | 1,529,364 | 1,529,364 | Outpost 70 (281) | 77,827 | 119,910 | 32.98 | 20.56 | 1.071 | 0.6 | 16 | 1.0 | 26 | 0.778 | ceil(R)+1 | 31/34/41 | 50 | 1 | 2 | 0.978 | 71, 79 | 3.64/4.53/5.0 |
| 6 | Bot 2 | 1,401,414 | 1,237,815 | Outpost 71 (150), Outpost 72 (104) | 61,450 | 88,424 | 35.92 | 20.66 | 1.103 | 0.7 | 18 | 1.0 | 973.0 | 0.357, 0.4 | 0.53 R | 34.0/36.0/41.0 | 50 | 1 | 1 | None | 126, 150 | 3.25/3.46/4.03 |
| 7 | Stefan 2 | 1,395,370 | 1,207,230 | Outpost 5 (296) | 81,067 | 135,027 | 30.59 | 20.53 | 1.064 | 0.4 | 2 | 1.0 | 89 | 0.811 | ceil(R)+1 | 29/27/41 | 50 | 1 | 2 | 0.993 | 71, 72 | 3.31/3.78/4.61 |
| 8 | Erikobot-2 | 1,358,551 | 1,060,422 | Outpost 2 (178), Outpost 43 (94) | 71,615 | 117,545 | 34.47 | 23.18 | 1.052 | 0.6 | 12 | 1.2 | 738 | 0, 0.14, 0.716, 0.289 | 0.53 R | 33.0/33.5/41.0 | 30 | 0 | 4 | 0.0 | 235 | 3.23/3.33/4.3 |
| 9 | Bot 1 | 1,229,364 | 1,229,364 | Outpost 3 (150), Outpost 49 (87) | 4,375 | 88,716 | 32.94 | 20.18 | 1.101 | 1.5 | 3 | 1.56 | 449 | 0.002, 0.002, 0.002, 0.001 | 1000000 | 28.0/31.5/41.5 | 49 | 0 | 1 | 1.0 | 174, 194, 219 | 3.09/4.53/5.0 |
| 10 | Echipa 14 | 1,097,828 | 854,833 | Outpost 7 (173), Outpost 47 (94) | 59,655 | 127,313 | 31.89 | 23.63 | 1.131 | 0.4 | 1 | 3.5 | 1054.5 | 0.595, 0.004, 0.003, 0.001 | ceil(R) | 28.0/30.5/41.5 | 50 | 0 | 2 | 0.0 | - | 3.12/4.17/4.92 |
| 11 | Byte M3 Pro | 1,024,010 | 1,024,010 | Outpost 42 (167), Outpost 55 (87) | 21,136 | 103,543 | 30.78 | 21.73 | 1.166 | 0.4 | 12 | 1.0 | 187.5 | 0.143, 0.08 | 2.01 R | 27.5/31.5/41.0 | 24 | 2 | 1 | 0.5 | - | 3.25/3.97/4.57 |
| 12 | Bot 5 | 1,006,007 | 912,040 | Outpost 45 (104), Outpost 54 (237) | 78,880 | 136,708 | 33.53 | 26.51 | 1.22 | 3.8 | 2 | 1.0 | 1473 | 0.76, 0.76, 0.76, 0.76 | 0.50 R | 32.0/33.0/39.0 | 8 | 0 | 3 | 0.0 | 114, 138 | 3.42/4.09/5.0 |
| 13 | Byte M3 Pro 2 | 1,001,544 | 872,232 | Outpost 9 (170), Outpost 66 (127) | 84,171 | 136,572 | 29.96 | 22.77 | 1.223 | 0.3 | 10 | 4.78 | 4133 | 0, 0, 0.568, 0.413 | 2.01 R | 27.5/28.5/41.0 | 36 | 3 | 1 | 0.0 | - | 3.2/4.14/4.53 |
| 14 | Bot 4 | 967,758 | 664,400 | Outpost 48 (221) | 65,000 | 108,514 | 34.56 | 25.99 | 1.09 | 14.7 | 9 | 6.0 | 6723 | 0.634, 0.632, 0.65, 0.528 | 0.51 R | 33/34/51 | 20 | 0 | 2 | 0.0 | 111 | 3.31/3.56/4.18 |
| 15 | Bot 8 | 960,007 | 960,007 | Outpost 53 (101), Outpost 58 (150) | 43,482 | 72,228 | 35.73 | 23.26 | 1.096 | 0.0 | 1 | 1.0 | 1472 | 0.452, 0.367, 0.107 | 1000000 | 31.0/38.0/48.0 | 40 | 0 | 3 | 0.674 | 172, 193 | 3.34/3.3/3.46 |
| 16 | Erikobot-1 | 827,359 | 720,902 | Outpost 63 (173), Outpost 65 (167) | 33,230 | 104,997 | 33.44 | 26.24 | 1.162 | 7.9 | 16 | 1.0 | 171 | 0.77, 0.141, 0.222 | 0.47 R | 31.0/34.0/42.0 | 30 | 1 | 2 | 0.0 | - | 3.13/2.12/2.14 |
| 17 | Echipa 13 | 826,159 | 826,159 | Outpost 6 (101), Outpost 59 (87) | 600 | 74,214 | 32.54 | 22.79 | 1.13 | 0.9 | 1 | 2.8 | 654 | 0.021, 0.802, 0.002, 0.004 | ceil(R) | 28.0/35.0/42.5 | 50 | 0 | 2 | 0.0 | - | 3.44/4.67/5.0 |
| 18 | Bot 3 | 773,512 | 773,512 | Outpost 60 (180) | 70,000 | 58,069 | 34.9 | 22.24 | 1.129 | 0.9 | 33 | 1.0 | 320.0 | 0.7, 0.7 | 0.51 R | 33/35/41 | 24 | 0 | 1 | 0.0 | 105 | 3.14/3.24/3.82 |
| 19 | Bot 6 | 72,262 | 72,262 | Outpost 44 (170), Outpost 51 (167) | 77,500 | 183,191 | 26.0 | 26.02 | 1.192 | 3.8 | 1 | 6.57 | 5529.0 | 0.55, 0.533, 0.55, 0.456 | 0.40 R | 26.0/26.0/26.0 | 8 | 0 | 3 | 0.0 | 120, 145 | 3.75/5.0/5.0 |
| 20 | Bot 7 | 19,463 | 23,052 | Outpost 62 (178), Outpost 68 (293) | 43,084 | 2,441 | 43.05 | 58.4 | 2.825 | 0.0 | 2 | 4.38 | 7123.0 | 0.288, 0.005, 0.005, 0.385 | 0.59 R | 51.0/51.0/51.0 | 2 | 0 | 3 | None | 187 | 0.5/0.5/0.5 |

H2 in G13 alone: all stores R2 (fair + mates + own) 0.923, mates coef -0.49925; stores without a killed zone-mate: n = 27, R2 0.934


### What changed prior->G7

| house | matched by | changed traits (before -> after) |
|---|---|---|
| Stefan 1 | new | |
| Stefan 2 | new | |
| Moto1 | family moto/m1 via Moto 1 | score: 508113 -> 1299779; tick0: ceil(R) -> 0.60 R; steady_x_R: 0.517 -> 0.6; first_round: 10 -> 6; last_bid_ms_med: 848.5 -> 2547; win_fracs: [0.796] -> [0.383, 0.353]; store_spend: 79602 -> 60081; dur_mode: 3 -> 15; premium_mode: 0 -> 1; drill_rank_mode: 5 -> 2; cancel_end_minus_1: 0.5 -> 0.0; qty_med: 95 -> 15.0 |
| Octabot | new | |
| Sumac House | new | |
| Anise House | family andrei/sealed via Andrei 1 | tick0: 1.11 R -> 1.10 R; first_round: 1 -> 2; bids_per_round: 4.09 -> 1.0; last_bid_ms_med: 1935 -> 341.5; win_fracs: [0.093, 0.192] -> [0.754]; store_spend: 26695 -> 75422; premium_mode: 1 -> 0; qty_med: 1.0 -> 16.0; contracts: 118 -> 244 |
| Clove House | family andrei/ladder via Andrei 1 | rank: 10 -> 2; score: 1440152 -> 2201259; tick0: 1.11 R -> 1.10 R; bids_per_round: 4.09 -> 8.29; last_bid_ms_med: 1935 -> 3639.0; win_fracs: [0.093, 0.192] -> [0.545, 0.84]; store_spend: 26695 -> 92690; premium_mode: 1 -> 0; qty_med: 1.0 -> 12; contracts: 118 -> 537 |
| Nutmeg House | family andrei/ladder via Andrei 1 | rank: 10 -> 1; score: 1440152 -> 2530504; tick0: 1.11 R -> 1.10 R; first_round: 1 -> 2; bids_per_round: 4.09 -> 9.38; last_bid_ms_med: 1935 -> 3638; win_fracs: [0.093, 0.192] -> [0.487, 0.515]; store_spend: 26695 -> 75128; premium_mode: 1 -> 0; qty_med: 1.0 -> 16; contracts: 118 -> 531 |
| Cardamom House | new | |
| Fennel House | new | |
| Mace House | new | |
| Ioan 1 | family teamD/ioan via ioan 1 | rank: 8 -> 3; score: 1362655 -> 2169679; late_x_cheapest: 2.33 -> 2.17; first_round: 2 -> 30; last_bid_ms_med: 4662 -> 409; win_fracs: [0.071, 0.042] -> [0.084, 0.493]; store_spend: 10998 -> 53548; premium_mode: 0 -> 2; drill_rank_mode: 2 -> 1; qty_med: 7.0 -> 10.0; contracts: 136 -> 246 |
| Ioan 2 | family teamD/ioan via ioan 1 | rank: 8 -> 9; score: 1362655 -> 1573647; late_x_cheapest: 2.33 -> 1.94; first_round: 2 -> 21; last_bid_ms_med: 4662 -> 416; win_fracs: [0.071, 0.042] -> [0.456, 0.165]; store_spend: 10998 -> 54565; premium_mode: 0 -> 1; qty_med: 7.0 -> 19.0; contracts: 136 -> 108 |
| Echipa 13 | new | |
| Echipa 14 | new | |
| Sniper | new | |
| Q Jumper | new | |
| Rival Leader | new | |
| Byte M3 Pro | new | |
| Andreea | family andrei/ladder via Andrei 1 | rank: 10 -> 7; tick0: 1.11 R -> 1.10 R; bids_per_round: 4.09 -> 9.38; last_bid_ms_med: 1935 -> 3859.5; win_fracs: [0.093, 0.192] -> [0.677, 0.11]; store_spend: 26695 -> 71271; premium_mode: 1 -> 0; qty_med: 1.0 -> 16.0; contracts: 118 -> 414 |

### What changed G7->G12

| house | matched by | changed traits (before -> after) |
|---|---|---|
| Stefan 1 | same name (G7) | rank: 4 -> 6; first_round: 3 -> 5; last_bid_ms_med: 112.0 -> 23.5; win_fracs: [0.764, 0.783] -> [0.692, 0.78]; qty_med: 15.0 -> 13 |
| Stefan 2 | same name (G7) | rank: 20 -> 11; score: 743536 -> 1429089; steady_x_R: 0.737 -> 0.519; first_round: 2 -> 5; last_bid_ms_med: 28.5 -> 109; win_fracs: [0.953, 0.886] -> [0.448, 0.773]; dur_mode: 2 -> 50; qty_med: 14 -> 10 |
| Ioan 1 | same name (G7) | first_round: 30 -> 9; last_bid_ms_med: 409 -> 246; win_fracs: [0.084, 0.493] -> [0.586, 0.486]; store_spend: 53548 -> 78748; premium_mode: 2 -> 0; drill_rank_mode: 1 -> 5; qty_med: 10.0 -> 13 |
| Ioan 2 | same name (G7) | rank: 9 -> 14; score: 1573647 -> 1119853; first_round: 21 -> 35; last_bid_ms_med: 416 -> 287.0; win_fracs: [0.456, 0.165] -> [0.654, 0.083]; store_spend: 54565 -> 68282; premium_mode: 1 -> 2; qty_med: 19.0 -> 6.0 |
| Echipa 13 | same name (G7) | score: 875667 -> 575227; steady_x_R: 0.648 -> 0.519; late_x_cheapest: 2.28 -> 1.81; bids_per_round: 3.36 -> 1.3; last_bid_ms_med: 3140 -> 499.5; win_fracs: [0.325, 0.615] -> [0.081, 0.04]; store_spend: 74016 -> 11731; premium_mode: 1 -> 0; drill_rank_mode: 6 -> 2; cancel_end_minus_1: 1.0 -> 0.0; qty_med: 13 -> 20.0; contracts: 73 -> 60; last_ends: to_T+1 -> None |
| Echipa 14 | same name (G7) | rank: 19 -> 20; score: 748456 -> 24280; steady_x_R: 0.648 -> 0.502; late_x_cheapest: 2.28 -> 1.72; bids_per_round: 2.83 -> 1.0; last_bid_ms_med: 1689.5 -> 9700; win_fracs: [0.086, 0.06] -> [0.001]; store_spend: 14052 -> 50; dur_mode: 50 -> 5; premium_mode: 1 -> 0; drill_rank_mode: 5 -> 2; cancel_end_minus_1: 1.0 -> 0.0; qty_med: 19 -> 37; contracts: 43 -> 165; last_ends: to_T+1 -> None |
| Sniper | same name (G7) | rank: 16 -> 19; score: 915529 -> 115111; steady_x_R: 0.648 -> 0.486; late_x_cheapest: 2.28 -> 1.69; bids_per_round: 3.71 -> 1.12; last_bid_ms_med: 3037.0 -> 9579.0; win_fracs: [0.037, 0.038] -> [0.648, 0.23]; store_spend: 7375 -> 72897; dur_mode: 50 -> 5; premium_mode: 1 -> 0; cancel_end_minus_1: 1.0 -> 0.0; qty_med: 18 -> 53; contracts: 47 -> 273; last_ends: to_T+1 -> None |
| Q Jumper | same name (G7) | rank: 18 -> 16; score: 773972 -> 592383; steady_x_R: 0.681 -> 0.535; late_x_cheapest: 2.33 -> 1.86; bids_per_round: 4.0 -> 1.09; last_bid_ms_med: 3980 -> 404; win_fracs: [0.073, 0.049] -> [0.06, 0.091]; store_spend: 11849 -> 14519; qty_med: 11.0 -> 17.0; last_ends: to_T+1 -> None |
| Rival Leader | same name (G7) | rank: 12 -> 18; score: 1320739 -> 279064; steady_x_R: 0.632 -> 0.47; late_x_cheapest: 2.31 -> 1.64; first_round: 1 -> 5; bids_per_round: 3.18 -> 1.4; last_bid_ms_med: 2165 -> 9648.0; win_fracs: [0.585, 0.177] -> [0.514, 0.22]; dur_mode: 50 -> 6; premium_mode: 1 -> 2; drill_rank_mode: 5 -> 2; qty_med: 22 -> 76.0; contracts: 91 -> 110; last_ends: to_T+1 -> None |
| Byte M3 Pro | same name (G7) | rank: 5 -> 7; empty_price: True -> False; last_bid_ms_med: 317.5 -> 231.0; win_fracs: [0.266, 0.826] -> [0.015, 0.563]; store_spend: 87259 -> 57006; dur_mode: 3 -> 50; cancel_end_minus_1: 0.97 -> 0.91; qty_med: 24.0 -> 17; contracts: 354 -> 229 |
| Octabot 3 | family octabot/a via Octabot (G7) | rank: 11 -> 10; score: 1374081 -> 1644139; tick0: 0.53 R -> 0.60 R; last_bid_ms_med: 767 -> 213; win_fracs: [0.029, 0.928] -> [0.008, 0.462]; store_spend: 93000 -> 46605; contracts: 465 -> 169; last_ends: to_T -> before_T |
| Octabot 4 | family octabot/a via Octabot (G7) | rank: 11 -> 9; score: 1374081 -> 1683295; tick0: 0.53 R -> 0.60 R; bids_per_round: 1.53 -> 1.2; last_bid_ms_med: 767 -> 720.5; win_fracs: [0.029, 0.928] -> [0.013, 0.48]; store_spend: 93000 -> 48656; qty_med: 13 -> 16; contracts: 465 -> 143; last_ends: to_T -> before_T |
| Byte M3 Pro 2 | family byte/a via Byte M3 Pro (G7) | rank: 5 -> 15; score: 1743864 -> 1062186; empty_price: True -> False; first_round: 4 -> 1; last_bid_ms_med: 317.5 -> 215; win_fracs: [0.266, 0.826] -> [0.009, 0.193]; store_spend: 87259 -> 20060; dur_mode: 3 -> 50; cancel_end_minus_1: 0.97 -> 0.91; qty_med: 24.0 -> 10.0; contracts: 354 -> 130 |
| Diana 1 | new | |
| Diana 2 | new | |
| Diana 3 | new | |
| Andrei 70% | family andrei/ladder via Clove House (G7) | late_x_cheapest: 1.94 -> 2.22; first_round: 1 -> 8; bids_per_round: 8.29 -> 3.38; last_bid_ms_med: 3639.0 -> 7881; win_fracs: [0.545, 0.84] -> [0.327, 0.231]; store_spend: 92690 -> 48255; qty_med: 12 -> 14; contracts: 537 -> 453 |
| Andrei 30% | family andrei/ladder via Clove House (G7) | rank: 2 -> 4; first_round: 1 -> 8; bids_per_round: 8.29 -> 2.12; last_bid_ms_med: 3639.0 -> 8926; win_fracs: [0.545, 0.84] -> [0.833, 0.268]; qty_med: 12 -> 5 |
| Andrei 20% | family andrei/ladder via Clove House (G7) | rank: 2 -> 8; score: 2201259 -> 1797938; first_round: 1 -> 5; bids_per_round: 8.29 -> 3.0; last_bid_ms_med: 3639.0 -> 8393; win_fracs: [0.545, 0.84] -> [0.692, 0.715]; cancel_end_minus_1: 0.99 -> 0.82; qty_med: 12 -> 14.0 |
| Andrei 5% | family andrei/sealed via Anise House (G7) | rank: 10 -> 5; score: 1408158 -> 2019823; first_round: 2 -> 5; win_fracs: [0.754] -> [0.625, 0.78]; store_spend: 75422 -> 91745; cancel_end_minus_1: 0.95 -> 0.84; contracts: 244 -> 635 |

### What changed G7+G12->G13

| house | matched by | changed traits (before -> after) |
|---|---|---|
| Stefan 1 | same name (G12) | rank: 6 -> 5; score: 1950846 -> 1529364; first_round: 5 -> 16; last_bid_ms_med: 23.5 -> 26; win_fracs: [0.692, 0.78] -> [0.778]; store_spend: 93243 -> 77827; drill_rank_mode: 1 -> 2; qty_med: 13 -> 22.0; contracts: 273 -> 152 |
| Stefan 2 | same name (G12) | rank: 11 -> 7; steady_x_R: 0.519 -> 0.467; first_round: 5 -> 2; last_bid_ms_med: 109 -> 89; win_fracs: [0.448, 0.773] -> [0.811]; drill_rank_mode: 1 -> 2; qty_med: 10 -> 21; contracts: 231 -> 155 |
| Andrei | family andrei/ladder via Clove House (G7) | rank: 2 -> 3; late_x_cheapest: 1.94 -> 2.28; first_round: 1 -> 2; bids_per_round: 8.29 -> 6.9; last_bid_ms_med: 3639.0 -> 7231.5; win_fracs: [0.545, 0.84] -> [0.88, 0.041]; cancel_end_minus_1: 0.99 -> 0.92; qty_med: 12 -> 16 |
| Echipa 13 | same name (G12) | score: 575227 -> 826159; late_x_cheapest: 1.81 -> 2.28; bids_per_round: 1.3 -> 2.8; last_bid_ms_med: 499.5 -> 654; win_fracs: [0.081, 0.04] -> [0.004, 0.002]; store_spend: 11731 -> 600; qty_med: 20.0 -> 15; contracts: 60 -> 91; last_ends: None -> to_T |
| Echipa 14 | same name (G12) | rank: 20 -> 10; score: 24280 -> 1097828; late_x_cheapest: 1.72 -> 2.28; bids_per_round: 1.0 -> 3.5; last_bid_ms_med: 9700 -> 1054.5; win_fracs: [0.001] -> [0.595, 0.005]; store_spend: 50 -> 59655; dur_mode: 5 -> 50; qty_med: 37 -> 29; last_ends: None -> to_T |
| Byte M3 Pro | same name (G12) | rank: 7 -> 11; score: 1839688 -> 1024010; steady_x_R: 0.583 -> 0.467; first_round: 4 -> 12; last_bid_ms_med: 231.0 -> 187.5; win_fracs: [0.015, 0.563] -> [0.143, 0.08]; store_spend: 57006 -> 21136; dur_mode: 50 -> 24; premium_mode: 1 -> 2; cancel_end_minus_1: 0.91 -> 0.5; qty_med: 17 -> 14; last_ends: to_T+1 -> before_T |
| Byte M3 Pro 2 | same name (G12) | rank: 15 -> 13; empty_price: False -> True; steady_x_R: 0.567 -> 0.436; first_round: 1 -> 10; bids_per_round: 1.0 -> 4.78; last_bid_ms_med: 215 -> 4133; win_fracs: [0.009, 0.193] -> [0.144, 0.815]; store_spend: 20060 -> 84171; dur_mode: 50 -> 36; premium_mode: 1 -> 3; cancel_end_minus_1: 0.91 -> 0.0; qty_med: 10.0 -> 16; contracts: 130 -> 289; last_ends: to_T+1 -> to_T |
| Diana 1 | same name (G12) | rank: 13 -> 1; score: 1202082 -> 2532588; first_round: 22 -> 10; last_bid_ms_med: 320 -> 798; win_fracs: [0.79, 0.068] -> [0.88, 0.314]; premium_mode: 1 -> 0; cancel_end_minus_1: 0.99 -> 0.83; qty_med: 11.0 -> 13.0; contracts: 246 -> 572 |
| Diana 2 | same name (G12) | rank: 1 -> 2; score: 2771469 -> 2322022; first_round: 5 -> 12; last_bid_ms_med: 265 -> 373.0; win_fracs: [0.849, 0.35] -> [0.881, 0.317]; premium_mode: 1 -> 0; cancel_end_minus_1: 0.96 -> 0.81; qty_med: 14 -> 13.0; contracts: 439 -> 540 |
| Diana 3 | same name (G12) | rank: 12 -> 4; score: 1270715 -> 1942699; steady_x_R: 0.535 -> 0.482; first_round: 22 -> 3; bids_per_round: 1.14 -> 1.0; last_bid_ms_med: 495 -> 427.5; win_fracs: [0.792, 0.7] -> [0.005, 0.918]; premium_mode: 1 -> 0; cancel_end_minus_1: 0.96 -> 0.8; qty_med: 10.0 -> 13; contracts: 306 -> 471 |
| Erikobot-1 | new | |
| Erikobot-2 | new | |
| Bot 1 | family spicehouse/cardamom via Cardamom House (G7) | rank: 14 -> 9; steady_x_R: 0.535 -> 0.451; late_x_cheapest: 2.11 -> 2.28; first_round: 4 -> 3; bids_per_round: 1.0 -> 1.56; last_bid_ms_med: 466 -> 449; win_fracs: [0.042, 0.0] -> [0.0, 0.044]; cancel_end_minus_1: None -> 1.0 |
| Bot 2 | family spicehouse/fennel via Fennel House (G7) | rank: 8 -> 6; late_x_cheapest: 2.17 -> 2.28; first_round: 19 -> 18; qty_med: 16.0 -> 15.0 |
| Bot 3 | family spicehouse/mace via Mace House (G7) | rank: 15 -> 18; score: 973488 -> 773512; tick0: 0.52 R -> 0.51 R; late_x_cheapest: 2.17 -> 2.28; first_round: 2 -> 33; last_bid_ms_med: 342.5 -> 320.0; drill_rank_mode: 3 -> 1; qty_med: 74 -> 28.5; last_ends: to_T+1 -> before_T |
| Bot 4 | new | |
| Bot 5 | new | |
| Bot 6 | new | |
| Bot 7 | new | |
| Bot 8 | family spicehouse/sumac via Sumac House (G7) | rank: 6 -> 15; score: 1707251 -> 960007; empty_price: True -> False; first_round: 2 -> 1; last_bid_ms_med: 1742.5 -> 1472; win_fracs: [0.604, 0.697] -> [0.367, 0.107]; store_spend: 88000 -> 43482; cancel_end_minus_1: 0.79 -> 0.67; qty_med: 82 -> 71.0 |
