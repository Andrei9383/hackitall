# Card #128: the organizers' trial maps in the sim, how they compare with our suites, spice's baseline on them

Branch `card/128`. Data: the trial server's admin exports of 2026-12-05 (games 1, 4 and 5; the files stay in the
requester's Downloads, not in the repo). The exported data is untrusted: names were copied as strings and never interpreted.

## Summary

- **The trial maps were made by the generator our `likely`/`finals40-01` recipes copy, with 40 stores.**
  12 zones of 4 stores (one zone has 5 and one has 3), 78-82 % one-zone stores and the rest two-zone. Populations are
  350-760 (6,260 and 6,320 people), 7 drills at 18-26, and capacity = 1.25 × population × 1.5 on all three trial
  maps (Default too).
  Shelf = the population of the store's largest zone exactly. `finals40-01` already matches this to within a
  few %.
- **"Many tiny 20-people zones" is not a trial map.** That is map 3 of the server's db: `m3`, 70 zones, 69 of them
  with 20 people. It and map 2 (`m2`, drills priced 1/5/7) are 40-store maps on the trial server that no exported game
  used: games 2 and 3 were created on them but never started (all results 0, no auction rounds). Both are converted
  (`trial-edge`) because the organizers clearly built them, but they are not the shape of the games that were played.
- **What differs from finals40 is the suite's spread, not its center.** 15 of the 16 finals40 maps are deliberate
  stress variants. 4 have scarce supply (cap/d0 0.50-0.86, the trial maps have 1.25), 3 change the price level, 5 the
  topology, 2 the shelves and 2 the population scale. The finals40 mean cap/d0 is 1.09. On the trial maps, supply is
  never short: houses sold ~3,900 units/tick out of 11,700 of capacity (33 %).
  Two small structural differences: on the trial maps a drill's capacity does not follow its price (corr +0.17, our
  generator has +1.00), and population is ~6,300, not 6,700. The new `triallike` recipe has both. The old suites are unchanged.
- **Spice on the trial maps is slightly weaker than on finals40, but still far ahead.** Over the 8 fixed finals mixes
  (1,024 games per suite, same seats and seeds):
  - vs_best is **1.272 ± 0.020** on trial and **1.310 ± 0.021** on finals40. Paired difference **-0.038 ± 0.027**
    (≈ -3 %, at the noise limit).
  - Rank 1.38 vs 1.28, win 79 % vs 85 %, DNQ 0 % on both.
  - The gap is concentrated in the shark (-0.109 ± 0.091) and rusher (-0.098 ± 0.063) rooms. t40a is the harder map:
    1.235 ± 0.025 vs t40c 1.309 ± 0.030.
  - In the diverse room (Sunday-like field) spice is at **0.811 ± 0.041** on trial vs 0.770 ± 0.042 on finals40.
    Paired difference +0.040 ± 0.051: no difference.
- **The sim's economy is calibrated on these maps** (section 5). Whole-market sales/tick, average price and
  revenue/tick are within 3-8 % of the real trial games. Store prices paid are within 10 % (31k mean, 77k max). The top
  house is ~10-25 % richer in the sim (3.2M vs 2.55/2.93M) and the median ~20 % poorer (weaker bottom half in our fields).
  Nothing is off by a factor.
- **The real engine accepts all five ZIPs** and plays them (arena, 12 matches; 2 t40a matches timed out on a slow worker).
  On t40a/t40c spice ranked 1st in 6/6 completed real-engine matches, with the field's best at 2.0-3.0M, the same as
  the trial's top houses.
- **New risk found on `m3`: a single super-store** (alone on a 1,040-people zone; the other 39 stores share 1,380
  people). Whoever buys it wins the game with ~6M; everyone else makes < 0.8M. Spice gets it only 29 % of the time
  against the fixed mixes (rank 4.0) and rarely in the diverse room (vs_best 0.23). It loses the store in two ways.
  With no store yet, it stops at ~47k (the store-1 budget cap of 0.50), and the store goes for 42-54k. With both slots
  already filled by crumbs, it cannot bid at all. With exactly one store it bids 85-92k and wins (4/4). It never DNQs.
  See section 4 and recommendation 2.

## 1. What was built

- `arena/trial/world2map.py`: an export directory → `core.MapDef` JSON + `<name>.config.json` (the trial game's
  `core.GameConfig` from game.json, house count). It reads the zones from every source present and requires them to be
  identical: world.json `map.data` (geometry upload), `state.zones[].storeIds`, and db `zones.csv`/`zone_stores.csv`
  filtered by MAP_ID. Suppliers are checked against db `suppliers.csv` of the same MAP_ID. `--db-map-id N` converts a
  map that only exists in the db tables (m2, m3).
  - t40a and t40c: all three zone sources are identical.
  - Default: the db is the only source. The result is identical to `bot/maps/default.json` (stores, zones, membership,
    drills).
  - db-only conversion of map 5 = the world.json conversion of t40c (sets compared).
- `bot/maps/trial/{t40a,t40c,default-trial,m2,m3}.json` + `.zip` (server upload, written by
  `go run ./cmd/mapgen --from <json> --out <base>`, validated with `mapgen.Validate`), plus `*.config.json` for the
  three played maps. `bot/maps/trial.go` embeds them (`maps.Trial()`, `maps.TrialByFile()`).
- `bot/internal/mapgen/trial.go`: suite entries picked **by name or tag only, never by `all`**, so the catalogue,
  `bot/maps/suite` and every result that rotates through `all` are unchanged (tested):
  - `trial` = `trial-t40a`, `trial-t40c` (fixed maps: every variant is the same map; variety comes from seats and seeds);
  - `trial-edge` = `trial-m2`, `trial-m3`; `trial-default` = the trial Default; `trial-all` = all five;
  - `triallike` = `trial-like`, a recipe: `finals40-01` with population 6,300 ± 8 % per variant (zones ± 40 %),
    `ShelfMode: "zonepop-exact"` (shelf = largest zone's population) and `CapMode: "jitter"` (drill capacity 1 ± 20 %,
    independent of price). Both modes are new; the existing modes are untouched.
- `bot/cmd/tune --rooms trial`: finalsRooms' mixes on suite `trial`, T 500.
- `arena/trial/compare.py` (map shape table), `arena/trial/baseline.py` (one mix × suite, vs_best with CIs, field
  stats, `TRIALGAME` lines), `arena/trial/agg.py` (aggregates lab logs; paired by mix and game).
- Tests: `bot/internal/mapgen/trial_test.go` checks:
  - the trial entries validate and are not in `Suite()`;
  - each map's numbers and settings match the export;
  - the trial Default is identical to `default.json`;
  - every trial-like store's shelf equals the population of its largest zone.

  `tests/test_suite.py` checks that the trial ZIPs are fresh and adds them to the server-upload test.
  `cd bot && go test ./...` passes.

## 2. Realism: trial maps vs our suites

`python3 -I arena/trial/compare.py trial=bot/maps/trial/t40a.json,bot/maps/trial/t40c.json finals40=… …` (suites:
variants 1-4 of each map; triallike: variants 1-16). Means over maps:

| group (maps) | zones | st/zone | 1/2/3+-zone stores | zone pop min / med / max | max/min | pop CV | people | shelf / largest zone pop | shelf (ticks of demand) | drills | price min-max | corr(price, cap) | cap/d0 | cap/dR |
|---|---|---|---|---|---|---|---|---|---|---|---|---|---|---|
| **trial (2)** | 12 | 4.00 | 80 / 20 / 0 % | 355 / 525 / 730 | 2.1 | 0.24 | 6,290 | 1.00 | 2.4 | 7 | 18.5-25.0 | +0.17 | 1.25 | 3.75 |
| triallike (16) | 12 | 4.00 | 80 / 20 / 0 % | 346 / 531 / 701 | 2.0 | 0.22 | 6,343 | 1.00 | 2.4 | 7 | 18.7-25.4 | +0.03 | 1.25 | 3.75 |
| finals40-01 (4) | 12 | 4.00 | 80 / 20 / 0 % | 388 / 575 / 710 | 1.9 | 0.19 | 6,700 | 1.00 | 2.4 | 7 | 18.0-25.5 | +1.00 | 1.25 | 3.75 |
| finals40 (64) | 13 | 3.97 | 77 / 22 / 1 % | 357 / 518 / 721 | 2.1 | 0.22 | 6,588 | 1.03 | 2.4 | 7.2 | 18.2-25.9 | +0.77 | **1.09** | 3.26 |
| likely (32) | 18 | 3.89 | 78 / 22 / 0 % | 237 / 358 / 472 | 2.0 | 0.21 | 6,281 | 1.00 | 2.4 | 7 | 18.7-25.3 | +1.00 | 1.25 | 3.75 |
| realistic (96) | 17 | 4.04 | 76 / 21 / 2 % | 261 / 368 / 507 | 2.1 | 0.21 | 5,941 | 1.04 | 2.5 | 7.6 | 18.2-25.3 | +0.86 | 1.23 | 3.69 |
| Default (1) | 8 | 3.62 | 79 / 21 / 0 % | 220 / 320 / 450 | 2.0 | 0.21 | 2,680 | 1.02 | 2.3 | 7 | 18-24 | +1.00 | 1.25 | 3.75 |
| trial-m2 (edge) | 8 | 6.00 | 80 / 20 / 0 % | 60 / 185 / 1,010 | 16.8 | 0.96 | 2,520 | 2.02 | 7.6 | 3 | 1-7 | 0 | 0.75 | 2.24 |
| trial-m3 (edge) | 70 | 1.30 | 35 / 22 / 42 % | 20 / 20 / 1,040 | 52 | 3.50 | 2,420 | 1.24 | 0.8 | 10 | 22-22 | 0 | 1.25 | 3.75 |

cap/d0 = capacity / (population × 1.5), the demand at price 0. cap/dR = capacity / demand at 2/3 of the reservation
price, about what houses charge (real trial: average sale price 36.9 / 39.1 for a reservation of 63 / 69).

Per trial map: t40a has 12 zones (sizes 4×11 + 5), 31 one-zone + 9 two-zone stores, population 350-760, drills
18-24 with capacity 1,421-1,839. t40c has 12 zones (4×11 + 3), 33 + 7 stores, population 360-700, drills 19-26 with
capacity 1,412-2,018.

Findings:
- **The generator reproduces the trial shape.** Zone count, stores per zone, overlap, population spread, shelf rule,
  drill count, price band and cap/d0 all match the organizers' generator recipe (`org()` in suite.go) at 40 stores.
  The "zone population distribution" has no tiny zones: the minimum is 350, and max/min is ~2 like Default's.
- **Differences inside the recipe.**
  - The trial drills' capacity is roughly equal (CV 0.10) and **uncorrelated with price**. On Default (and in our
    generator) cheap drills are smaller. On the trial maps the cheapest drill (18) has 1,760 capacity, as much as the dearest.
  - Total population is 6,260/6,320, not 20 × 335 = 6,700.
  - Shelves have no ±10 % jitter.

  None of this changes much at cap/d0 = 1.25, since supply never binds.
- **finals40 vs trial:** the suite's mean is close, but 15 of its 16 maps are stress tests, so it puts **far more
  weight on supply contention** than the trial did:
  - supply contention: 04/05/07/15 at cap/d0 0.50-0.86;
  - price level: 08 at 28-36, 09 at 12-16, 07 tiered 14-29;
  - topology: 10 metro (pop max/min 6), 11 crossroads, 12 no overlap, 13 duopolies, 14 crowded;
  - shelves: 15 and 16; population scale: 02 and 03.

  Only finals40-01 is the trial shape. Real trial supply use was ~33 % of capacity (3,800-4,000 of 11,700-11,850 units/tick).
- `likely`/`realistic` keep the trial's per-zone shape but have 50-60 stores and 15-18 zones, so their auctions are
  less scarce than a 40-store / 20-house final.
- m2 and m3 are clearly organizer-made edge cases. Their names are server renames ("II", "III", "IV", "VI"). m3 has 4-zone stores and 49
  single-store zones of 20 people. They were never played, but they show that the organizers' generator can produce such maps.

## 3. Spice baseline: trial vs finals40 vs triallike vs trial-edge

`python3 arena/trial/baseline.py --mix M --suite S --games 128 --seed 128000`, on the lab
(`league#7546..#7581` resubmitted, all passed). Settings: `--preset finals --ticks 500 --map-visible`. The lineup is
spice:1 plus finalsRooms' 19-house mixes (bot/cmd/tune/rooms.go), or `--room diverse-finals40` on the suite's maps.
The same seed gives the same seats, latencies and strategy seeds in game i whatever the suite, so suites are
compared game by game. Spice = main at c0e26a2.

vs_best = spice's score / the best other house's, mean ± 95 % CI over 128 games:

| mix | trial | finals40 | triallike | trial-edge |
|---|---|---|---|---|
| mixed | 1.192 ± 0.064 (rank 1.61, win 65 %) | 1.264 ± 0.056 (1.32, 82 %) | 1.251 ± 0.051 | 2.130 ± 0.514 (2.08, 55 %) |
| strong | 1.369 ± 0.051 (1.20, 89 %) | 1.371 ± 0.043 (1.07, 94 %) | 1.368 ± 0.045 | 1.392 ± 0.386 |
| shark | 1.262 ± 0.064 (1.41, 77 %) | 1.371 ± 0.081 (1.22, 84 %) | 1.295 ± 0.054 | 3.739 ± 0.669 |
| covaliu | 1.062 ± 0.042 (2.00, 53 %) | 1.072 ± 0.045 (1.87, 64 %) | 1.091 ± 0.041 | 1.043 ± 0.321 |
| adversarial | 1.431 ± 0.054 (1.09, 93 %) | 1.387 ± 0.069 (1.19, 85 %) | 1.500 ± 0.064 | 1.297 ± 0.316 |
| gta67 | 1.346 ± 0.054 (1.21, 88 %) | 1.366 ± 0.052 (1.24, 88 %) | 1.323 ± 0.046 | 1.961 ± 0.501 |
| rusher | 1.222 ± 0.045 (1.30, 81 %) | 1.319 ± 0.054 (1.19, 88 %) | 1.277 ± 0.042 | 1.844 ± 0.483 |
| ra7van | 1.293 ± 0.045 (1.21, 88 %) | 1.326 ± 0.040 (1.11, 95 %) | 1.274 ± 0.036 | 1.134 ± 0.327 |
| **8 mixes pooled** | **1.272 ± 0.020** (1.38, 79 %) | **1.310 ± 0.021** (1.28, 85 %) | **1.297 ± 0.018** (1.30, 85 %) | 1.818 ± 0.168 (2.82, 48 %) |
| diverse room | **0.811 ± 0.041** (4.79, 18 %) | 0.770 ± 0.042 (4.69, 16 %) | 0.818 ± 0.035 (4.40, 16 %) | 0.461 ± 0.133 (5.12, 8 %) |

DNQ: 0 % in every cell. Stores won: 2.00 everywhere, except 1.97-1.98 in the diverse room.

Paired difference vs finals40 (same mix and game), vs_best:

| mix | trial − finals40 | triallike − finals40 |
|---|---|---|
| mixed | -0.072 ± 0.091 | -0.014 ± 0.075 |
| strong | -0.002 ± 0.066 | -0.004 ± 0.055 |
| shark | **-0.109 ± 0.091** | -0.075 ± 0.100 |
| covaliu | -0.010 ± 0.065 | +0.019 ± 0.061 |
| adversarial | +0.043 ± 0.080 | +0.113 ± 0.101 |
| gta67 | -0.020 ± 0.076 | -0.043 ± 0.069 |
| rusher | **-0.098 ± 0.063** | -0.042 ± 0.069 |
| ra7van | -0.033 ± 0.062 | -0.052 ± 0.050 |
| **8 mixes pooled** | **-0.038 ± 0.027** | -0.012 ± 0.026 |
| diverse | +0.040 ± 0.051 | +0.048 ± 0.050 |

Per map, pooled over the 8 mixes (512 games each) and in the diverse room (64 games each):

| map | vs_best (8 mixes) | rank | win % | vs_best (diverse) | rank |
|---|---|---|---|---|---|
| trial-t40a | 1.235 ± 0.025 | 1.41 | 78.7 | 0.795 ± 0.049 | 4.86 |
| trial-t40c | 1.309 ± 0.030 | 1.35 | 79.5 | 0.826 ± 0.067 | 4.72 |
| trial-m2 | 1.344 ± 0.059 | 1.63 | 65.6 | 0.691 ± 0.067 | 4.16 |
| trial-m3 | 2.291 ± 0.326 | 4.00 | 29.3 | 0.231 ± 0.249 | 6.08 |

Reading:
- On the trial maps spice keeps its margin. Against the fixed mixes it ranks 1.38 on average and wins 79 % of games,
  never DNQ. The pooled loss vs finals40 is -0.038 ± 0.027 vs_best (-2.9 % ± 2.1 % of 1.31): real but at the size we
  call noise-level. The plausible cause is that finals40 is richer in maps where spice's supply and pricing skill pays
  (scarce drills, price tiers), while the trial maps are plain, abundant-supply maps.
- The two rooms where the gap is clear are shark (whale + sniper + filler) and rusher. Both are auction-heavy fields,
  and the trial maps' 40-store, 4-per-zone auction is where they bite.
- **triallike is a good stand-in for the two trial maps** (-0.012 ± 0.026 vs finals40, trial is -0.038). Their
  difference is within one CI, and t40a alone is harder than either (1.235). Use `trial` for the real two maps and
  `triallike` for generalization (a new map per game).
- The diverse room says the same as finals40: 0.81 vs 0.77, +0.040 ± 0.051.
- trial-edge has huge variance: m3 is all-or-nothing (spice's mean vs_best 2.29 comes from a 29 % chance of a ~6M win).

## 4. The m3 super-store (DNQ is fine, the auction is not)

On m3, `Fennec Outfitter VI` serves the 1,040-people zone alone, plus 3 zones of 20 people. Its demand is about
1,090 people-equivalents, against at most 70 for any other store. The house that buys it scores ~6M; everyone else
scores 0.3-0.8M.

16 sim games vs the strong mix (`--bid-log`, seed 128000). Spice's highest bid on that store, by how many stores it
owned when the store came up:

| spice owned before the round | games | spice won it | spice's highest bid | sold for |
|---|---|---|---|---|
| 0 stores | 6 | 1 (round 1, at 47,158) | 39,447-47,158 | 41,833-53,887 |
| 1 store | 4 | 4 | 85,634-92,191 | the same |
| 2 stores (slots full) | 6 | 0 | no bid (store limit) | 50,170-86,501 |

Two separate failures:
- **Store-1 cap.** With no store yet, spice stops at ~47k, the store-1 budget cap of 0.50 (#105), and loses a 6M store
  for 42-54k.
- **Slot discipline.** In 6 of 16 games spice had filled both slots with 20-70-people stores before the super-store
  came up, so it could not bid at all. With the map visible, the bot knows that the dominant store has not been sold yet.

On the real engine (arena, 4 matches) spice won it once (5.93M, rank 1). It lost it 3 times (0.48-0.60M, rank 5-6;
the best house had 3.1-6.1M).

## 5. Sim fidelity on t40a/t40c (sim = diverse room, 128 games; real = trial games 4 and 5)

| | real t40a | real t40c | sim t40a | sim t40c |
|---|---|---|---|---|
| units sold / tick (whole market) | 3,791 | 3,964 | 4,060 | 4,103 |
| average sale price | 36.85 | 39.08 | 33.95 | 36.90 |
| market revenue / tick | 139,682 | 154,915 | 137,754 | 151,278 |

Real values are measured over ticks 50-500; sim values over all 500 ticks (32 local games, diverse room).

| | real t40a | real t40c | sim, trial suite, diverse room | sim, trial suite, 8 fixed mixes |
|---|---|---|---|---|
| top house net worth | 2,549,885 | 2,928,934 | 3,214,467 | 3,426,063 |
| 3rd house | 2,394,013 | 2,522,765 | 2,584,896 | 2,304,647 |
| median house | 1,792,078 | 1,908,540 | 1,461,610 | 1,368,365 |
| top house revenue | 6,364,851 | 7,264,516 | 7,413,172 | 7,693,254 |
| price paid per store (mean) | 29,815 | 33,565 | 31,077 | 26,373 |
| price paid, max | 70,400 | 78,741 | 76,556 | 52,687 |
| unsold stores | 4 | 0 | 3.7 | 1.9 |

The sim's market is calibrated: volume, price and revenue are within 3-8 %, and auction prices within ~10 % in the
diverse room. The sim's top house (usually spice) is ~10-25 % above the real winners. The median house is 20-25 %
below: our fields have a weaker bottom half than the trial's 20 houses. Real-engine arena matches with a zoo field on
t40a/t40c gave a field best of 2.0-3.0M, the same as the trial winners. Nothing is off by a factor.

## Recommendations

1. **Keep tuning on finals40, and add `--suite trial` and `--suite triallike` as the check for "Sunday's most likely
   shape"** (e.g. `arena/trial/baseline.py` or `tune --rooms trial`). A change that gains on finals40 only through
   its scarce-supply maps may not show on Sunday: the trial maps had 3× more capacity than the market used.
2. **New card #131 (proposed): dominant-store handling.** When one unsold store's value dwarfs the rest (e.g. its
   customers > 3× the next best store's), (a) lift the store-1 budget cap for it, and (b) keep a slot free for it,
   i.e. do not buy a second store while it is still to come. On m3 that is a 6M store lost for 42-87k in 11 of 16
   games. Gated on a value ratio, it should cost nothing on normal maps. Measure on `--suite trial-edge` + finals40.
3. Watch shark/rusher fields on 40-store maps: the trial maps cost spice -0.10 vs_best there.
4. To run more real-engine checks on these maps: `lab submit <card> --run sim --grid seed=1..8 --grid
   map=bot/maps/trial/t40a.zip,bot/maps/trial/t40c.zip` (500 ticks need `--ticks 500` in `--cmd`; slow workers can hit
   the 540 s match limit).

## Commands

```sh
cd bot
go run ./cmd/league --lineup spice:1+vanilla-gemini-v3:4+vanilla-gemini-v2:4+vanilla-opus-v3:4+vanilla-opus-v2:4+vanilla-gemini:2+vanilla-opus:1 \
   --suite trial --games 128 --ticks 500 --preset finals --map-visible          # the two trial maps
go run ./cmd/league --room diverse-finals40 --lineup spice --suite trial --games 128 --ticks 500 --preset finals --map-visible
go run ./cmd/league --lineup … --map maps/trial/t40a.json --ticks 500 --preset finals --map-visible   # one map
go run ./cmd/mapgen --suite trial-all,triallike --dir /tmp/trial                 # list / write them
python3 arena/trial/baseline.py --mix shark --suite trial --games 128            # one finals mix, with CIs
lab submit <card> --run league --cmd "python3 arena/trial/baseline.py --mix {mix} --suite {suite} --games 128 --seed 128000" \
   --grid mix=mixed,strong,shark,covaliu,adversarial,gta67,rusher,ra7van,diverse --grid suite=trial,finals40,triallike
python3 -I arena/trial/agg.py logs/*.log                                         # lab logs → the tables above
```
