# Map suite

We are scored on **3 maps we have never seen** (all different from Default, one per round). Tuning on one map
over-fits it. The map suite has 84 named maps that together cover every way a map can differ.
A bot change is judged on all of them, and the per-map table shows **where** it breaks, not only the mean.
Cards #29, #30, #31, #32. Co-designed with andrei/neon (`bridge-pump`, `one-drill-scarce`, `mixed-density`, the dead-store fix, `real-17`..`real-24`, `finals40-01`..`finals40-16`).

- Code: `bot/internal/mapgen/suite.go` (`Suite()`, `BuildSpec`, `Validate` = the server's upload rules, `Describe`).
- Files: `bot/maps/suite/<name>.json` (simulator, `core.MapDef`) and `<name>.zip` (server upload), variant 1.
  `tests/test_suite.py` checks that they match the generator and that a real server accepts every ZIP.
- Each map is a recipe plus a variant number: `Build(variant)` gives as many random instances as wanted.
  Never tune on variant 1 alone.

## Use it

```sh
cd bot
go run ./cmd/mapgen --suite list                         # the catalogue with numbers (below)
go run ./cmd/league --lineup spice:1,vanilla-opus-v2:5,vanilla-gemini-v2:5,baseline:3,whale:2,sniper:2,filler:2 \
   --suite finals40 --games 160 --ticks 500              # primary Sunday benchmark (40 stores, ~500 ticks; also test 200 & 800)
go run ./cmd/league --lineup spice:1,vanilla-opus-v2:5,vanilla-gemini-v2:5,baseline:3,whale:2,sniper:2,filler:2 \
   --suite realistic,likely --games 240 --ticks 100      # broader store-count variety
go run ./cmd/league --lineup spice:1,baseline:19 --suite likely,trap --games 200   # tags and names mix
go run ./cmd/mapgen --suite hub,supply --variant 4 --dir /tmp/v4   # other instances as files
```

On the real engine (arena): `lab submit <card> --run sim --grid seed=1..4 --grid map=bot/maps/suite/org-20.zip,bot/maps/suite/scarce.zip`.

The two kinds of tool answer different questions. The **league** (fast sim) shows which maps break a strategy.
The **arena** (real engine) confirms one finding on one map. Scores of different maps are not comparable
(`penny` makes 100k, `big-numbers` makes 70M), so compare suite runs by `vs best` (our score / best other
house), rank, win% and the per-map rows. The league prints `LAB_METRIC suite_vs_best`, `likely_vs_best`,
`suite_rank` and `suite_worst_vs_best` for `lab top --metric …`.

Game settings (ticks, max stores, balance, demand parameters) are separate from the map: cross them with
`--ticks` and `--set` (e.g. `--set auctionMaxStoresPerTeam=1`), or use `--scenarios` for random settings.

## Tags

**Tune primarily on `finals40`** (16 diverse **exact 40-store** playable maps at `T = 500`, plus `200`/`800` bounds — organizers confirmed exact 40 stores, max 2/team, SEQUENTIAL, `publicStoreVisibility = false`, `playingTicks ≈ 500`), and cross-check on **`realistic,likely`** (32 maps across varied store counts). Use the other tags as regression checks: a change may not *break* them, but should not be tuned on them.

- **finals40**: 16 diverse, non-extreme playable maps with **exactly 40 stores** each (`scarcity ≈ 1.0` for 20 houses — zero surplus stores). Spans organizer baseline, compact/high-pop scale, mildly & tightly contested supply (`cap/d` 0.50–1.83), 3-tier drills, higher/lower wholesale prices (14 / 34), metro core + suburbs, 3/4-zone crossroads, zero-overlap, duopoly/triopoly (2.6/zone) vs crowded (5.5/zone), tighter (1.35t) & roomy (3.5t) shelves, and 4–12 drills.

- **realistic**: 24 playable maps for a ~20-house room. `real-01`..`real-16` are draws of the generator's knobs
  near Default (14–26 players, 2.5–3.5 stores/player, 3–5 stores/zone, 10–35 % multi-zone, 5–10 drills at
  18/22/26 ± 10–30 %, capacity 0.8–1.5×). `real-17`..`real-24` add broader non-extreme final-round themes:
  mildly contested supply (`cap/d` 0.58–0.72), 3-band tiered drills, higher/lower wholesale prices (14 / 34),
  metro core + suburbs, 3/4-zone crossroads, tighter/roomier shelves (1.35t / 3.5t), and duopoly-leaning
  districts with 12 drills. Like #9's `--scenarios` organizers family, but fixed and named so per-map results
  compare run to run.
- **likely**: the organizers' generator (`generation.json`: 3 stores and 335 people per player, ~4 stores per
  zone, 79/21 % one/two-zone stores, 7 drills at 22 ± 20 %, capacity 1.13 × pop × 1.66, shelf ≈ zone
  population as on Default) for 8–30 players. The finals most likely look like these. `org-8` with a
  20-house room is the case where they reuse the 8-player settings.
- **scale**: houses vs stores, from 4 stores to 240.
- **supply**: drill capacity (9 % to 4×), structure (1 drill, 60 drills, cheap pebble, two tiers), price level (1–3, ~400).
- **topology**: who serves whom: overlap, hubs, duopolies, monopolies, islands, one mega-zone, junk stores.
- **shelf**: shelf sizes not in line with demand.
- **trap**: a map where a natural assumption loses money (see below).
- **robust**: names and numbers that break naive code.

**Trial maps (card #128, `team/reports/trial/maps.md`).** The organizers' trial server (2026-12-05) played two
40-store, 20-house maps generated like Sunday's. They are in `bot/maps/trial/` (`t40a`, `t40c`, `default-trial`, plus
`m2`, `m3`: two odd 40-store maps found in the server's db that no exported game used), as `core.MapDef` JSON, the
trial game's settings (`*.config.json`) and server-upload ZIPs (arena: `--grid map=bot/maps/trial/t40a.zip`).
Converter: `arena/trial/world2map.py`. These tags are picked by name only, never by `all` (the catalogue below is unchanged):
- **trial**: `trial-t40a`, `trial-t40c` (fixed maps, same for every variant). `--suite trial --preset finals --ticks 500 --map-visible`.
- **triallike**: `trial-like`, a generator recipe of the trial shape (a new instance per variant): `finals40-01` with
  ~6,300 people, shelf = largest zone's population exactly, and drill capacity independent of price.
- **trial-edge**: `trial-m2` (3 drills at 1/5/7, 8 zones × 6 stores), `trial-m3` (70 zones, 69 of 20 people, one store alone on 1,040).
- **trial-default**: the trial's Default game (= `default.json`, played with max 1 store, 300 ticks).
- tune: `--rooms trial` (finals mixes on the 2 trial maps, T 500); baseline per mix: `arena/trial/baseline.py`.
- **s40**: `trial-s40`, map 'Sunday40' of two 20-house practice games on a rival's server (card #152, games 7 and 12:
  500 x 2 s ticks, 10 s rounds, max 2): 14 zones (371-664), 40 stores (14 in 2 zones), 7 drills 18-24, cap/d 1.25.
  Rooms `trialfield-s40-g12[-weak|-alive]`, `trialfield-s40-g7[-weak]` (`league --room`); report `team/reports/trial/s40.md`.
- **pb20 / pb17**: `trial-pb20`, `trial-pb17`, maps of practice games 20 and 17 on the same server (card #160, 19 houses,
  every team's latest bot). pb20: 13 zones (353-640), 40 stores (11 in 2 zones), 7 cheap drills 18-21, cap/d 1.25;
  pb17: 12 zones (405-731), 40 stores (10 in 2 zones), drills 18-24. Rooms `trialfield-pb20[-weak]`,
  `trialfield-pb20-stress[-weak]` (real price curves, FreeMargin 0), `trialfield-pb17[-weak]`; report
  `team/reports/trial/pb20.md`.

## Engine facts the suite is built on (checked in the Java code)

- **Reservation price = k × the plain average of drill prices** (`SimulationEngine.simulateShopping`:
  `averagingDouble(Supplier::getPricePerUnit)`), not weighted by capacity. A few tiny cheap drills pull the price
  ceiling down below the big drills' cost (`avg-trap-low`: ceiling ≈ 46 against big drills at 40). A few tiny
  expensive ones push it up 2–3× (`avg-trap-high`).
- **A store that serves no zone is not in the game** (`GameService.resolveMapStores` builds the auction from
  zone members only; found by andrei/neon). Worthless stores must therefore sit in zones with population 0
  (`dead-weight`, `hidden-junk`). Their zone's population is readable in `/game/state`.
- **Names collide across every map on a server** (`MapUploadService.uniqueNames`): a competition map uploaded to a
  server that already holds Default gets `"<name> 2"`. Match nothing by remembered names (`org-20-renamed`).
- The server accepts monopoly zones, zones with population 0, stores in 3+ zones, and 1-unit shelves or
  drills. The organizers' generator avoids monopolies; a hand-made map need not.
- With the organizers' settings the drills supply 1.25× the demand at price 0. Only part of that demand buys
  at a normal price (willing demand falls linearly to 0 at the reservation price), so `likely` maps have a
  supply surplus. `scarce` (0.33×) and `starved` (0.11×) are the real shortages.

## Catalogue

| map | tags | what it is | what it tests |
|---|---|---|---|
| `org-8` | likely | organizers' generator for 8 players: Default-sized (24 stores) but a new draw | a 20-house room on a map made for 8: 24 stores, max 2 each, so the auction is a fight; DNQ risk |
| `org-12` | likely | organizers' generator, 12 players (36 stores) | moderate store scarcity |
| `org-16` | likely | organizers' generator, 16 players (48 stores) | slightly scarce stores |
| `org-20` | likely | organizers' generator, 20 players (60 stores, ~15 zones, 6,700 people) | the most likely final: one map per house count |
| `org-24` | likely | organizers' generator, 24 players (72 stores) | some stores stay cheap or unsold |
| `org-30` | likely | organizers' generator, 30 players (90 stores) | plenty of stores: picking well beats paying more |
| `org-20-renamed` | likely, robust | org-20 with names as a server that already holds Default would rename them ("X 2", Default's own names) | name collisions are renamed on upload: never match stores/zones/drills by a remembered name |
| `org-20-tight` | likely, topology | organizers' generator with 3 stores per zone and 30 % two-zone stores | fewer rivals per zone, more shared shelves |
| `crowded` | scale | 12 stores, ~4 zones, 6,700 people, for a room of 20 | most houses get nothing: DNQ avoidance, bidding wars, 8+ houses with 100k and no store |
| `tiny` | scale | 4 stores, 2 zones, 1 drill | extreme scarcity: 16 of 20 houses DNQ; a bot that waits to snipe may never win |
| `sparse` | scale | 120 stores, 30 zones, 13,400 people, 10 drills | stores go for the minimum bid; store choice matters more than price; long auction (120 rounds) |
| `huge` | scale | 240 stores, 60 zones, 26,800 people, 30 drills | performance: bot loops over stores, zones, drills every tick; long auction |
| `scarce` | supply | org-20 with drills at 27 % of the organizers' capacity (≈ a third of the demand at price 0, about what is willing at a normal price) | queue fights: offer premiums, all-or-nothing activation, stockouts and rating |
| `starved` | supply | org-20 with drills at 9 % of the organizers' capacity | most stores never get stock; prepaid contracts that never activate; cancel/refund logic |
| `glut` | supply | org-20 with 4× the capacity | no queues: the game is pricing and shelves; overflow destruction if over-ordering |
| `one-drill` | supply | org-20 with a single drill (organizers' capacity) | every house in one queue: offered price decides everything; no drill choice |
| `one-drill-scarce` | supply, trap | org-20 with a single drill at 44 % of the organizers' capacity | single all-or-nothing queue that cannot serve everyone: offer escalation, 1-unit pebble blockers, queued money expiring (andrei/neon) |
| `many-small-drills` | supply | org-20 with 60 small drills | orders must be split over many drills; 256 live-contract limit; per-drill loops |
| `cheap-pebble` | supply | org-20 drills plus one drill at ~40 % of the price with tiny capacity | everyone rushes the cheap drill at tick 0; collisions, queued money expiring |
| `avg-trap-low` | supply, trap | six tiny drills at 6–10 and two big drills at 40: the reservation price uses the PLAIN average of drill prices | reservation k×avg ≈ 3×16 = 48, barely above the big drills' 40: once the cheap capacity is gone, selling is break-even or a loss |
| `avg-trap-high` | supply, trap | normal drills plus two tiny drills at 150: the plain average jumps, so the reservation price is ~3× the usual | customers accept very high prices: a bot that caps prices from the cheapest drill leaves money on the table |
| `two-tier` | supply | one cheap drill with a quarter of the capacity, three expensive ones (×1.8) with the rest | who gets the cheap drill wins; renewal overlap and offer premiums on a contested drill |
| `wide-spread` | supply | 9 drills priced 5 to 60 | cost ranking, which drills are worth using at all |
| `flat-prices` | supply | 7 drills all priced exactly 22 | ties everywhere: equal offers have no documented queue order; drill choice by capacity only |
| `penny` | supply, robust | org-20 with drill prices 1–3 | integer rounding: reservation ~6, margins of 1–2 credits, price steps of 1 are 20 % |
| `rich` | supply | org-20 with drill prices ~400 | contracts cost 18× more: 100k buys little stock, auction spend vs working capital, cash-limited ordering |
| `no-overlap` | topology | org-20, every store in exactly one zone | no shared shelves |
| `heavy-overlap` | topology | org-20 with 30 % one-zone, 40 % two-zone, 30 % three-zone stores | shelf shared by several zones, one price and rating for all of them; zone value of multi-zone stores |
| `hub` | topology | org-20 plus two hub stores that serve every zone | a super-store worth far more than the rest: does the bot value it right, and outbid for it? |
| `duopolies` | topology | every zone has exactly 2 stores, every store 1 zone (60 stores, 30 zones) | head-to-head pricing in every zone, rating war with one rival |
| `monopolies` | topology | half the zones have a single store (organizers' generator forbids it; the server accepts it) | a monopoly store's rating has no price term (needs ≥ 2 sellers): price at the monopoly optimum |
| `islands` | topology | every store is alone in its own zone (60 zones) | no competition after the auction: pure monopoly pricing; store value = its zone's population |
| `mega-zone` | topology | one zone with all 40 stores | every owned store competes with every other; zone average price is the whole market |
| `skewed-pop` | topology | org-20 where one zone holds ~half the population | store values differ 10×: the auction must price by zone population, not uniformly |
| `dead-weight` | topology, trap | org-20 plus 6 junk stores (only in zones with population 0) and 3 empty zones among the normal ones | stores worth nothing (no customers ever) or less than they look (a two-zone store whose second zone is empty): never bid on them, never stock them |
| `hidden-junk` | topology, trap | org-12 plus 24 junk stores in zones with population 0 (40 % of the auction is worthless) | the round's zoneNames name a zone whose population is 0 (readable from /game/state): never pay for it; under DNQ pressure a 1-credit junk store does classify you |
| `bridge-pump` | topology, trap | 4 rich core zones (4 stores each) and 8 small feeder zones (2 stores each, ~1:5 population); each feeder shares one bridge store with a core zone | cross-zone rating pump (rating is per store, shared by its zones; the zone average counts stores, not houses): feeder pricing moves the bridge store's rating in the core zone (andrei/neon, I15) |
| `mixed-density` | topology | zones of very different sizes: 2, 3, 6, 8 and 12 stores, population not in proportion | rivals per zone vary 2–12: per-zone competition estimates, store value = population / rivals (andrei/neon) |
| `tiny-shelves` | shelf | org-20 with shelves of ~0.4 ticks of demand (min 10) | stock overflow is destroyed: deliveries must fit the shelf every tick; stockouts → rating |
| `huge-shelves` | shelf | org-20 with shelves of ~15 ticks of demand | stockpiling is possible: end-of-game stock valued at the cheapest drill price |
| `inverse-shelves` | shelf, trap | org-20 where small stores have big shelves and big stores small ones | shelf size is not a proxy for store value |
| `odd-names` | robust | org-12 with unicode, quotes, YAML-special characters, numbers and 100-char names | parsing and name handling (JSON, logs, maps keyed by name) |
| `big-numbers` | robust | org-8 scaled up: 2.7 million people, shelves 100k+, capacities millions | overflow and float precision in demand, money and quantities; quantities beyond int32 in bot maths |
| `minimal` | robust | org-8 shrunk: 8–20 people per zone, shelf ≥ 1, drill capacities of a few units | rounding to zero: zero customers, zero willing demand, 1-unit orders |
| `real-01` | realistic | organizers' generator, 20 players, 59 stores, ~4.4 stores/zone, 13 % multi-zone, 6 drills, capacity ×0.85 | plausible final: tune on these |
| `real-02` | realistic | organizers' generator, 17 players, 52 stores, ~4.5 stores/zone, 29 % multi-zone, 8 drills, capacity ×0.87 | plausible final: tune on these |
| `real-03` | realistic | organizers' generator, 22 players, 72 stores, ~4.9 stores/zone, 25 % multi-zone, 10 drills, capacity ×0.81 | plausible final: tune on these |
| `real-04` | realistic | organizers' generator, 17 players, 57 stores, ~3.9 stores/zone, 18 % multi-zone, 10 drills, capacity ×1.49 | plausible final: tune on these |
| `real-05` | realistic | organizers' generator, 14 players, 36 stores, ~4.0 stores/zone, 11 % multi-zone, 7 drills, capacity ×1.50 | plausible final: tune on these |
| `real-06` | realistic | organizers' generator, 19 players, 51 stores, ~4.4 stores/zone, 19 % multi-zone, 8 drills, capacity ×1.44 | plausible final: tune on these |
| `real-07` | realistic | organizers' generator, 22 players, 63 stores, ~3.4 stores/zone, 21 % multi-zone, 7 drills, capacity ×1.37 | plausible final: tune on these |
| `real-08` | realistic | organizers' generator, 14 players, 42 stores, ~3.5 stores/zone, 34 % multi-zone, 7 drills, capacity ×1.36 | plausible final: tune on these |
| `real-09` | realistic | organizers' generator, 17 players, 54 stores, ~3.9 stores/zone, 36 % multi-zone, 5 drills, capacity ×1.38 | plausible final: tune on these |
| `real-10` | realistic | organizers' generator, 18 players, 59 stores, ~5.0 stores/zone, 18 % multi-zone, 8 drills, capacity ×1.33 | plausible final: tune on these |
| `real-11` | realistic | organizers' generator, 15 players, 38 stores, ~5.0 stores/zone, 19 % multi-zone, 6 drills, capacity ×1.26 | plausible final: tune on these |
| `real-12` | realistic | organizers' generator, 14 players, 36 stores, ~3.3 stores/zone, 22 % multi-zone, 10 drills, capacity ×1.26 | plausible final: tune on these |
| `real-13` | realistic | organizers' generator, 15 players, 42 stores, ~4.0 stores/zone, 24 % multi-zone, 9 drills, capacity ×1.27 | plausible final: tune on these |
| `real-14` | realistic | organizers' generator, 15 players, 43 stores, ~4.9 stores/zone, 33 % multi-zone, 10 drills, capacity ×1.18 | plausible final: tune on these |
| `real-15` | realistic | organizers' generator, 18 players, 56 stores, ~4.8 stores/zone, 18 % multi-zone, 8 drills, capacity ×1.14 | plausible final: tune on these |
| `real-16` | realistic | organizers' generator, 18 players, 58 stores, ~3.5 stores/zone, 25 % multi-zone, 5 drills, capacity ×1.18 | plausible final: tune on these |
| `real-17` | realistic | contested normal supply: 56 stores, ~3.8/zone, 25 % two-zone, 7 drills @ 22 ± 20 %, capacity ×0.52 (cap/d ≈ 0.58) | plausible final with mildly tight supply: cheap drills fill up so offer premiums and overlap renewal matter without starving the map |
| `real-18` | realistic | tiered realistic drills: 60 stores, ~4/zone, 8 drills in 3 bands (2 @ 15, 3 @ 22, 3 @ 30), capacity ×0.65 (cap/d ≈ 0.72) | plausible final with tiered wholesale costs: fighting for cheap drills pays while expensive ones stay profitable |
| `real-19` | realistic | higher wholesale cost: 54 stores, ~3.8/zone, 7 drills @ 34 ± 20 % (R ≈ 102), capacity ×1.05 | plausible final with ~1.5× higher spice cost: contract prepayments press against 100k working capital and auction budget |
| `real-20` | realistic | compact lower-cost town: 44 stores, ~3.5/zone, 4,600 people, 6 drills @ 14 ± 20 % (R ≈ 42), capacity ×1.00 | plausible final with tighter auction (44 stores) and lower operating profit relative to 100k start cash: auction discipline matters |
| `real-21` | realistic | metro core + suburbs: 58 stores, ~4.2/zone, 7,600 people with 3 rich downtown zones (~3–5× outer suburbs), 28 % multi-zone | plausible final with uneven city geography: population-weighted store valuation and selective bidding drive big score spread |
| `real-22` | realistic | crossroads overlap: 56 stores, ~4.5/zone, 55/30/12/3 % 1–4 zone stores, 8 equal-cap drills @ 21 ± 25 %, capacity ×0.90 | plausible final using the generator's 3- and 4-zone crossroads stores: super-store valuation and shared-shelf pricing |
| `real-23` | realistic | tight-normal shelves & few drills: 52 stores, ~3.5/zone, shelves ≈ 1.35 ticks of demand, 4 drills @ 23 ± 18 %, capacity ×0.75 | plausible final with leaner shelves and fewer larger drills: overflow/stockout discipline and chunking under moderate contention |
| `real-24` | realistic | duopoly-leaning & roomy shelves: 50 stores, ~2.5/zone, shelves ≈ 3.5 ticks of demand, 12 drills @ 20 ± 25 %, capacity ×1.15 | plausible final with small 2–3 store zones, roomy shelves for buffering, and many drills to split across |
| `finals40-01` | finals40 | 40-store organizer baseline: ~4/zone, 79/21 % 1/2-zone, 6,700 people, 7 drills @ 22 ± 20 %, capacity ×1.13 | confirmed finals baseline (40 stores, 20 houses => scarcity ≈ 1.0): zero surplus stores, DNQ & bidding balance |
| `finals40-02` | finals40 | 40-store compact population: ~4/zone, 4,700 people (~14p pop scale), 7 drills @ 22 ± 20 %, capacity ×1.13 | 40-store finals with lower population: 100k starting cash matters more relative to operating profit |
| `finals40-03` | finals40 | 40-store high-pop metro: ~4/zone, 8,200 people (~410/house), 7 drills @ 22 ± 20 %, capacity ×1.10 | 40-store finals with heavy demand: operating profit dominates 100k start cash fast; store quality beats thrift |
| `finals40-04` | finals40 | 40-store mildly contested supply: ~3.8/zone, 25 % two-zone, 6,700 people, 7 drills @ 22 ± 20 %, capacity ×0.55 (cap/d ≈ 0.61) | 40-store finals where cheap drills genuinely fill up: offer premiums and overlap renewal matter without starving the map |
| `finals40-05` | finals40 | 40-store tight-contested supply: ~4/zone, 6,400 people, 6 drills @ 21 ± 22 %, capacity ×0.45 (cap/d ≈ 0.50) | 40-store finals under tight-normal drill contention: dynamic offer escalation, tranche sizing, and queue discipline |
| `finals40-06` | finals40 | 40-store abundant supply: ~4/zone, 6,700 people, 8 drills @ 22 ± 20 %, capacity ×1.65 (cap/d ≈ 1.83) | 40-store finals with zero queue friction: pure auction valuation, long-game reputation warfare, and shelf sizing |
| `finals40-07` | finals40 | 40-store tiered drills: ~4/zone, 6,700 people, 8 drills in 3 bands (2 @ 15, 3 @ 22, 3 @ 30), capacity ×0.68 (cap/d ≈ 0.75) | 40-store finals with tiered wholesale costs: winning cheap 15-credit drill slots pays big while 30-credit drills stay profitable |
| `finals40-08` | finals40 | 40-store higher wholesale cost: ~3.8/zone, 6,500 people, 7 drills @ 34 ± 20 % (R ≈ 100), capacity ×1.05 | 40-store finals with ~1.5× higher spice cost: tick-0 duration ramping (maxDur ≈ 50 at T=500) and auction/working-capital tradeoff |
| `finals40-09` | finals40 | 40-store lower wholesale cost: ~3.8/zone, 5,800 people, 6 drills @ 14 ± 20 % (R ≈ 42), capacity ×1.05 | 40-store finals with cheaper spice and tighter margins: auction thrift and low offer premiums |
| `finals40-10` | finals40 | 40-store metro core + suburbs: ~4/zone, 7,200 people with 3 rich downtown zones (~3–5× outer suburbs), 25 % two-zone | 40-store finals with uneven city geography: population-weighted store valuation in a zero-surplus auction |
| `finals40-11` | finals40 | 40-store crossroads overlap: ~4.5/zone, 55/30/12/3 % 1–4 zone stores, 6,700 people, 8 equal-cap drills @ 21 ± 25 %, capacity ×0.92 | 40-store finals with 3- and 4-zone crossroads super-stores: high-value bidding and multi-zone shared-shelf pricing |
| `finals40-12` | finals40 | 40-store clean single-zone: 10 zones × 4 stores, no multi-zone overlap, 6,700 people (PopVar 45 %), 7 drills @ 22 ± 20 % | 40-store finals with zero overlap: pure zone-population valuation and clean per-zone rating competition |
| `finals40-13` | finals40 | 40-store duopoly/triopoly districts: ~2.6/zone (~18 small zones), 18 % two-zone, 6,400 people, 7 drills @ 22 ± 20 %, capacity ×1.00 | 40-store finals with small 2–3 store zones: intense head-to-head rating battles and Rating-Lock Blitz at T=500 |
| `finals40-14` | finals40 | 40-store crowded districts: ~5.5/zone (~9 large zones), 28 % two-zone, 6,800 people, 8 drills @ 22 ± 20 %, capacity ×1.05 | 40-store finals with 5–6 rivals per zone: weaker single-store zone-average influence and slower rating leverage |
| `finals40-15` | finals40 | 40-store tighter shelves & few drills: ~3.8/zone, shelves ≈ 1.35 ticks of demand, 4 drills @ 23 ± 18 %, capacity ×0.78 | 40-store finals with leaner shelves and 4 big drills: overflow/stockout discipline and chunking under moderate contention |
| `finals40-16` | finals40 | 40-store roomy shelves & many drills: ~3.5/zone, shelves ≈ 3.5 ticks of demand, 12 random-cap drills @ 20 ± 30 %, capacity ×1.15 | 40-store finals with roomy shelves for buffering and 12 varied drills to rank and split across |

## Numbers (variant 1)

`cap/d` = drill capacity / demand at price 0. `avg×3` = the reservation price at k = 3. `multi` = stores in 2+ zones. `mono` = zones with one store. `dead` = stores with no customers.

```
map                tags             zones stores  drl  people capacity cap/d     price   avg×3 multi  mono  dead     shelves
org-8              likely               7     24    7    2680     5027  1.25   18–24        62     5     0     0   250–590  
org-12             likely              11     36    7    4020     7539  1.25   18–26        66     8     0     0   230–520  
org-16             likely              15     48    7    5360    10055  1.25   18–26        66    10     0     0   250–480  
org-20             likely              18     60    7    6700    12569  1.25   18–25        65    13     0     0   240–550  
org-24             likely              22     72    7    8040    15080  1.25   21–25        69    15     0     0   220–520  
org-30             likely              27     90    7   10050    18851  1.25   18–26        61    19     0     0   210–530  
org-20-renamed     likely,robust       18     60    7    6700    12567  1.25   18–26        64    13     0     0   210–480  
org-20-tight       likely,topology     26     60    7    6700    12569  1.25   18–26        68    18     0     0   150–360  
crowded            scale                4     12    7    6700    12568  1.25   18–26        62     3     0     0  1190–2250 
tiny               scale                2      4    1    1200     2251  1.25   22–22        66     0     0     0   550–650  
sparse             scale               36    120   10   13400    25136  1.25   18–26        65    25     0     0   240–580  
huge               scale               73    240   30   26800    50273  1.25   17–27        66    50     0     0   210–520  
scarce             supply              18     60    7    6700     3336  0.33   18–26        64    13     0     0   260–560  
starved            supply              18     60    7    6700     1111  0.11   18–24        63    13     0     0   240–520  
glut               supply              18     60    7    6700    50050  4.98   20–26        70    13     0     0   230–540  
one-drill          supply              18     60    1    6700    12568  1.25   22–22        66    13     0     0   230–530  
one-drill-scarce   supply,trap         18     60    1    6700     5561  0.55   22–22        66    13     0     0   250–600  
many-small-drills  supply              18     60   60    6700    12577  1.25   18–26        66    13     0     0   220–490  
cheap-pebble       supply              18     60    8    6700    12567  1.25    9–25        60    13     0     0   250–540  
avg-trap-low       supply,trap         18     60    8    6700    12566  1.25    7–42        47    13     0     0   220–500  
avg-trap-high      supply,trap         18     60    9    6700    12567  1.25   20–157      150    13     0     0   240–490  
two-tier           supply              18     60    4    6700    12568  1.25   15–32        81    13     0     0   240–560  
wide-spread        supply              18     60    9    6700    12568  1.25   25–48       113    13     0     0   250–540  
flat-prices        supply              18     60    7    6700    12565  1.25   22–22        66    13     0     0   250–520  
penny              supply,robust       18     60    7    6700    12567  1.25    1–3          6    13     0     0   240–540  
rich               supply              18     60    7    6700    12568  1.25  345–435     1215    13     0     0   240–540  
no-overlap         topology            15     60    7    6700    12569  1.25   20–26        69     0     0     0   280–670  
heavy-overlap      topology            30     60    7    6700    12569  1.25   18–25        64    42     0     0   140–300  
hub                topology            18     62    7    6700    12567  1.25   18–26        63    15     0     0   240–1500 
duopolies          topology            30     60    7    6700    12567  1.25   20–25        67     0     0     0   140–330  
monopolies         topology            40     60    7    6700    12568  1.25   20–25        68     0    20     0   100–240  
islands            topology            60     60    7    6700    12568  1.25   18–26        68     0    60     0    67–160  
mega-zone          topology             1     40    7    6700    12568  1.25   18–26        66     0     0     0   570–600  
skewed-pop         topology            18     60    7    6700    12567  1.25   18–26        69    13     0     0   140–2330 
dead-weight        topology,trap       24     66    7    6700    12568  1.25   19–26        68    13     0    13   230–500  
hidden-junk        topology,trap       18     60    7    4020     7540  1.25   18–22        61     8     0    24   260–550  
bridge-pump        topology,trap       12     32    7    6955    13047  1.25   19–25        66     8     0     0   200–1420 
mixed-density      topology            10     52    7    8998    16881  1.25   23–26        74     8     0     0   380–1460 
tiny-shelves       shelf               18     60    7    6700    12569  1.25   18–26        69    13     0     0    33–150  
huge-shelves       shelf               18     60    7    6700    12567  1.25   18–25        67    13     0     0  1080–5680 
inverse-shelves    shelf,trap          18     60    7    6700    12569  1.25   21–24        69    13     0     0   190–1060 
odd-names          robust              11     36    7    4020     7541  1.25   20–25        68     8     0     0   260–520  
big-numbers        robust               7     24    7 2680000  5027144  1.25   18–25        63     5     0     0 293430–497780
minimal            robust               7     24    7     100      187  1.25   18–24        65     5     0     0    11–18   
real-01            realistic           15     59    6    6300     8871  0.94   19–25        66     8     0     0   310–540  
real-02            realistic           15     52    8    5457     7850  0.96   21–25        67    15     0     0   270–490  
real-03            realistic           18     72   10    6710     9048  0.90   19–27        67    18     0     0   240–520  
real-04            realistic           18     57   10    6273    15483  1.65   24–30        82    10     0     0   230–480  
real-05            realistic           10     36    7    4480    11124  1.66   15–19        51     4     0     0   330–580  
real-06            realistic           14     51    8    5928    14186  1.60   17–28        70    10     0     0   270–590  
real-07            realistic           23     63    7    6490    14782  1.52   19–27        72    13     0     0   200–420  
real-08            realistic           17     42    7    4214     9526  1.51   22–29        77    14     0     0   180–330  
real-09            realistic           20     54    5    5270    12076  1.53   15–21        54    20     0     0   180–420  
real-10            realistic           15     59    8    6876    15140  1.47   17–24        59    11     0     0   290–610  
real-11            realistic            9     38    6    5955    12426  1.39   15–22        56     7     0     0   490–850  
real-12            realistic           13     36   10    4872    10148  1.39   16–20        56     8     0     0   210–520  
real-13            realistic           14     42    9    4845    10183  1.40   20–24        65    10     0     0   260–450  
real-14            realistic           12     43   10    5085     9924  1.30   20–33        80    14     0     0   330–540  
real-15            realistic           14     56    8    6372    12093  1.27   15–19        52    10     0     0   340–660  
real-16            realistic           22     58    5    5652    11104  1.31   19–24        65    15     0     0   170–400  
real-17            realistic           18     56    7    6700     5784  0.58   18–24        64    14     0     0   230–520  
real-18            realistic           18     60    8    6700     7229  0.72   14–33        71    13     0     0   270–560  
real-19            realistic           18     54    7    6400    11154  1.16   27–41       100    13     0     0   230–540  
real-20            realistic           15     44    6    4600     7635  1.11   12–15        40     9     0     0   230–400  
real-21            realistic           18     58    7    7600    11986  1.05   18–24        63    16     0     0   150–1360 
real-22            realistic           20     56    8    6800    10160  1.00   18–26        63    25     0     0   190–430  
real-23            realistic           18     52    4    6600     8216  0.83   20–22        63    11     0     0   130–510  
real-24            realistic           24     50   12    6400    12218  1.27   17–24        64     9     0     0   300–1500 
finals40-01        finals40            12     40    7    6700    12568  1.25   18–25        64     8     0     0   410–750  
finals40-02        finals40            12     40    7    4700     8816  1.25   19–26        69     8     0     0   260–530  
finals40-03        finals40            13     40    7    8200    14975  1.22   19–25        64    10     0     0   430–890  
finals40-04        finals40            13     40    7    6700     6117  0.61   18–25        65    10     0     0   330–690  
finals40-05        finals40            12     40    6    6400     4782  0.50   17–24        66     9     0     0   350–740  
finals40-06        finals40            12     40    8    6700    18352  1.83   18–26        63     9     0     0   370–830  
finals40-07        finals40            12     40    8    6700     7560  0.75   14–29        69     9     0     0   400–750  
finals40-08        finals40            13     40    7    6500    11328  1.16   28–36        94    10     0     0   330–670  
finals40-09        finals40            13     40    6    5800    10110  1.16   12–16        43     8     0     0   320–580  
finals40-10        finals40            13     40    7    7200    11354  1.05   19–26        66    10     0     0   180–1280 
finals40-11        finals40            14     40    8    6700    10232  1.02   17–26        64    18     0     0   310–690  
finals40-12        finals40            10     40    7    6700    11677  1.16   18–26        67     0     0     0   380–940  
finals40-13        finals40            18     40    7    6400    10624  1.11   18–25        68     7     0     0   270–480  
finals40-14        finals40             9     40    8    6800    11853  1.16   19–26        72    11     0     0   500–1030 
finals40-15        finals40            13     40    4    6600     8546  0.86   22–27        71     9     0     0   150–680  
finals40-16        finals40            14     40   12    6600    12599  1.27   15–21        56     9     0     0   490–1600 
```

## Relation to #9 (map + scenario generator)

#9 made `mapgen.Generate` (the organizers' generator) and `--scenarios` (a random map and random game settings
per seed). The suite reuses Generate's settings, names and ZIP writer, and adds:
- named, fixed maps, so a per-map table compares across runs;
- shapes #9's generator cannot make: 3-zone stores, hubs, monopolies, junk stores, mixed zone sizes, drill groups
  (the plain-average trap), shelf modes;
- shelves calibrated on Default (≈ zone population; #9 clamps 200–600);
- a check that the real server accepts every map;
- the league's per-map / per-tag report.
